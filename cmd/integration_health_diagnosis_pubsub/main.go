package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	diagnosisConfig "fault-diagnosis/pkg/config"
	diagnosisConfigRPC "fault-diagnosis/pkg/configrpc"
	diagnosisEngine "fault-diagnosis/pkg/engine"
	diagnosisModels "fault-diagnosis/pkg/models"
	diagnosisReceiver "fault-diagnosis/pkg/receiver"
	diagnosisUtils "fault-diagnosis/pkg/utils"
	recoveryConfigRPC "fault-tolerance/fault-recovery/pkg/configrpc"
	recovery "fault-tolerance/fault-recovery/pkg/recovery"
	"fault-tolerance/pkg/confighub"
	"fault-tolerance/pkg/configsub"
	"fault-tolerance/pkg/configsync"
	"fault-tolerance/pkg/runtimeconfig"
	"go.uber.org/zap"
	healthBusiness "health-monitor/pkg/business"
	healthConfigRPC "health-monitor/pkg/configrpc"
	"health-monitor/pkg/datacenter"
	healthPubSub "health-monitor/pkg/pubsub"
	healthState "health-monitor/pkg/state"
)

func main() {
	configSubscription := configsub.RegisterFlags(flag.CommandLine)
	dataCenter := datacenter.RegisterFlags(flag.CommandLine)
	configOnly := flag.Bool("config-only", false, "仅测试配置更新和上电检查；关闭遥测采集、仿真修复反馈及诊断数量验收")
	diagnosisConfigPath := flag.String("diagnosis-config", "./fault-diagnosis/configs/fault_trees_multi_template.json", "故障树配置文件路径")
	hardwarePubSubAddr := flag.String("hardware-pubsub-addr", healthPubSub.DefaultAddress, "硬件指标VSOA发布订阅服务地址")
	hardwarePubSubURL := flag.String("hardware-pubsub-url", healthPubSub.DefaultURL, "硬件指标VSOA发布订阅URL")
	hardwarePubSubPassword := flag.String("hardware-pubsub-password", "", "硬件指标VSOA发布订阅服务密码")
	receiverBuffer := flag.Int("receiver-buffer", 500, "故障诊断内存接收队列大小")
	exitAfterDiagnoses := flag.Int("exit-after-diagnoses", 1, "收到多少条诊断结果后自动退出，0表示不自动退出")
	recoveryPlanConfig := flag.String("recovery-plan-config", "", "故障修复方案配置文件路径，空值使用默认路径")
	recoveryQueueSize := flag.Int("recovery-queue-size", 200, "故障修复接收/执行队列大小")
	recoveryDrainTimeout := flag.Duration("recovery-drain-timeout", 15*time.Second, "自动退出前等待故障修复执行的时间")
	simRepairFeedback := flag.Bool("sim-repair-feedback", true, "容器指令成功后通知硬件仿真发布器刷新测试状态")
	simRepairFeedbackURL := flag.String("sim-repair-feedback-url", defaultRepairFeedbackURL, "硬件仿真修复反馈RPC URL")
	simRepairFeedbackTimeout := flag.Duration("sim-repair-feedback-timeout", 500*time.Millisecond, "硬件仿真修复反馈RPC超时时间")
	timeout := flag.Duration("timeout", 30*time.Second, "测试超时时间，0表示不启用超时；config-only模式默认不超时")
	logLevel := flag.String("log-level", "info", "诊断日志级别 (debug/info/warn/error)")
	scenario := flag.String("scenario", "", "当前测试场景，用于输出端到端修复时间")
	planOnly := flag.Bool("plan-only", false, "仅输出匹配的修复计划，不调用修复容器或执行复检")
	flag.Parse()
	if *configOnly {
		dataCenter.Enabled = false
		*planOnly = true
		*exitAfterDiagnoses = 0
		timeoutSet := false
		flag.Visit(func(f *flag.Flag) {
			if f.Name == "timeout" {
				timeoutSet = true
			}
		})
		if !timeoutSet {
			*timeout = 0
		}
	}
	if *planOnly || dataCenter.Enabled {
		*simRepairFeedback = false
	}

	logger, err := diagnosisUtils.NewLogger(*logLevel)
	if err != nil {
		fmt.Fprintf(os.Stderr, "创建诊断日志失败: %v\n", err)
		os.Exit(1)
	}
	defer logger.Sync()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if *timeout > 0 {
		var timeoutCancel context.CancelFunc
		ctx, timeoutCancel = context.WithTimeout(ctx, *timeout)
		defer timeoutCancel()
	}

	diagnosis, err := runtimeconfig.NewDiagnosis(*diagnosisConfigPath, logger)
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化故障诊断失败: %v\n", err)
		os.Exit(1)
	}
	perf := newScenarioPerfTracker(*scenario)
	alertByBasicEvent, err := loadAlertByBasicEvent(*diagnosisConfigPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "加载故障树告警映射失败: %v\n", err)
		os.Exit(1)
	}
	perf.SetAlertByBasicEvent(alertByBasicEvent)

	alertReceiver := diagnosisReceiver.NewChannelReceiver(*receiverBuffer, logger)
	alertReceiver.SetHandler(func(alert *diagnosisModels.AlertEvent) {
		perf.ObserveAlert(alert)
		diagnosis.ProcessAlert(alert)
	})
	if err := alertReceiver.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "启动故障诊断告警接收器失败: %v\n", err)
		os.Exit(1)
	}
	defer alertReceiver.Stop()

	stateManager, err := healthState.NewStateManager()
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化健康监测状态管理器失败: %v\n", err)
		os.Exit(1)
	}
	defer stateManager.Close()

	recoveryRegistry, err := recovery.LoadPlanRegistry(*recoveryPlanConfig)
	if err != nil {
		fmt.Fprintf(os.Stderr, "初始化故障修复方案失败: %v\n", err)
		os.Exit(1)
	}
	var containerClient recovery.ContainerClient = recovery.NewVSOAContainerClientFromEnv()
	if *simRepairFeedback {
		containerClient = newRepairFeedbackContainerClient(containerClient, repairFeedbackOptions{
			Address:  *hardwarePubSubAddr,
			URL:      *simRepairFeedbackURL,
			Password: *hardwarePubSubPassword,
			Timeout:  *simRepairFeedbackTimeout,
		})
	}
	recoverySvc := recovery.NewRecoveryServiceWithHealthMonitorState(
		recoveryRegistry,
		containerClient,
		stateManager,
		recovery.NewInMemoryStateManager(),
		recovery.RecoveryServiceConfig{
			PlanOnly:     *planOnly,
			QueueSize:    *recoveryQueueSize,
			OnPlanStart:  perf.ObserveRecoveryPlanStart,
			OnPlanFinish: perf.ObserveRecoveryPlanFinish,
		},
	)
	recoverySvc.Start(ctx)

	recoveryReceive := recovery.NewReceiveService(recoverySvc.ReceiveConfig(*recoveryQueueSize))
	recoveryReceive.Start(ctx)

	var diagnosisCount int32
	var exitScheduled int32
	diagnosis.SetCallback(func(result *diagnosisModels.DiagnosisResult, alertByBasicEvent map[string]string) {
		perf.SetAlertByBasicEvent(alertByBasicEvent)
		count := atomic.AddInt32(&diagnosisCount, 1)
		perf.ObserveDiagnosis(result)
		printDiagnosis(result, int(count))
		if *planOnly {
			event, err := recovery.NormalizeDiagnosisEvent(convertToRecoveryDiagnosis(result, alertByBasicEvent))
			if err == nil {
				err = recoverySvc.SubmitNormalized(event)
			}
			if err != nil {
				fmt.Fprintf(os.Stderr, "输出修复计划失败: %v\n", err)
			}
			if *exitAfterDiagnoses > 0 && int(count) >= *exitAfterDiagnoses {
				cancel()
			}
			return
		}
		if err := recoveryReceive.Submit(convertToRecoveryDiagnosis(result, alertByBasicEvent)); err != nil {
			fmt.Fprintf(os.Stderr, "提交故障修复接收层失败: %v\n", err)
		}
		if perf.RecoveryConfirmed() {
			cancel()
			return
		}
		if *exitAfterDiagnoses > 0 && int(count) >= *exitAfterDiagnoses && atomic.CompareAndSwapInt32(&exitScheduled, 0, 1) {
			go func() {
				if *recoveryDrainTimeout > 0 {
					time.Sleep(*recoveryDrainTimeout)
				}
				cancel()
			}()
		}
	})

	dispatcher := healthBusiness.NewDispatcher(stateManager)
	dispatcher.SetDiagnosisReceiver(diagnosisReceiver.NewReceiverWrapper(alertReceiver))

	configUpdates := confighub.NewConfigHubServerWithServices("",
		healthConfigRPC.NewRuntimeConfigService(),
		diagnosisConfigRPC.NewRuntimeConfigServiceWithUpdater(diagnosis),
		recoveryConfigRPC.NewRuntimeConfigServiceWithUpdater(runtimeconfig.NewRecovery(*recoveryPlanConfig, recoverySvc)),
	)
	if err := configsync.StartSubscriptions(ctx, *configSubscription, configUpdates.HandlePublishPayload); err != nil {
		fmt.Fprintf(os.Stderr, "启动配置订阅失败: %v\n", err)
		os.Exit(1)
	}

	if !*configOnly && dataCenter.Enabled {
		stop, err := datacenter.Start(ctx, *dataCenter, dispatcher, func(err error) {
			fmt.Fprintf(os.Stderr, "[数据中心] 采集失败，下周期重试: %v\n", err)
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "启动数据中心采集失败: %v\n", err)
			os.Exit(1)
		}
		defer stop()
	} else if !*configOnly {
		pubsubClient := healthPubSub.NewClient(healthPubSub.Option{
			Address:  *hardwarePubSubAddr,
			URL:      *hardwarePubSubURL,
			Password: *hardwarePubSubPassword,
		}, dispatcher)
		if err := pubsubClient.Start(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "启动健康监测PubSub客户端失败: %v\n", err)
			os.Exit(1)
		}
		defer pubsubClient.Close()
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(sigCh)
	fmt.Println("========== 软件容错测试 ==========")
	if *configOnly {
		fmt.Println("运行模式: config-only（仅配置更新和上电检查）")
	} else if *planOnly {
		fmt.Println("运行模式: plan-only（只输出计划，未执行修复）")
	}
	fmt.Printf("故障树配置: %s\n", *diagnosisConfigPath)
	fmt.Printf("故障码处置程序映射配置: %s\n", recovery.ResolvePlanConfigPath(*recoveryPlanConfig))
	if *configOnly {
		fmt.Println("遥测采集: 已关闭（硬件PubSub及数据中心）")
		fmt.Println("仿真修复反馈: 已关闭")
		if *timeout > 0 {
			fmt.Printf("配置测试时长: %s\n", *timeout)
		} else {
			fmt.Println("配置测试时长: 不限，按 Ctrl+C 停止")
		}
	} else if dataCenter.Enabled {
		fmt.Printf("数据中心: %s，实例=%s，周期=%s\n", dataCenter.Address, dataCenter.Instance, dataCenter.Interval)
	} else {
		fmt.Printf("硬件PubSub: %s %s\n", *hardwarePubSubAddr, *hardwarePubSubURL)
	}
	if *simRepairFeedback {
		fmt.Printf("仿真修复反馈: %s %s\n", *hardwarePubSubAddr, *simRepairFeedbackURL)
	}
	if strings.TrimSpace(*scenario) != "" {
		fmt.Printf("测试场景: %s\n", *scenario)
	}
	if *configOnly {
		fmt.Println("等待配置更新与上电一致性检查...")
	} else {
		fmt.Printf("自动退出诊断数: %d\n", *exitAfterDiagnoses)
		fmt.Println("等待硬件指标、告警和诊断结果...")
	}
	fmt.Println("================================================")

	select {
	case <-ctx.Done():
		if ctx.Err() == context.DeadlineExceeded && !*configOnly {
			fmt.Fprintf(os.Stderr, "FAIL: 等待诊断结果超时，已收到 %d 条诊断\n", atomic.LoadInt32(&diagnosisCount))
			os.Exit(1)
		}
	case sig := <-sigCh:
		fmt.Printf("\n收到退出信号: %s\n", sig)
		cancel()
	}
	if *configOnly {
		fmt.Println("配置测试模式已结束")
		return
	}

	if *exitAfterDiagnoses > 0 && atomic.LoadInt32(&diagnosisCount) < int32(*exitAfterDiagnoses) {
		fmt.Fprintf(os.Stderr, "FAIL: 诊断结果数量不足，got=%d want=%d\n", atomic.LoadInt32(&diagnosisCount), *exitAfterDiagnoses)
		os.Exit(1)
	}
	if *planOnly {
		perf.PrintPlanOnlySummary()
	} else {
		perf.PrintSummary()
	}
	fmt.Printf("PASS: 已输出 %d 条诊断结果\n", atomic.LoadInt32(&diagnosisCount))
}

func displayConfigPath(path string) string {
	if strings.TrimSpace(path) == "" {
		return "(default)"
	}
	return path
}

func newDiagnosisEngine(configPath string, logger *zap.Logger) (*diagnosisEngine.MultiDiagnosisEngine, error) {
	loader := diagnosisConfig.NewLoader(configPath)
	faultTrees, err := loader.LoadFaultTrees()
	if err != nil {
		return nil, fmt.Errorf("加载故障树配置失败: %w", err)
	}

	eng, err := diagnosisEngine.NewMultiDiagnosisEngine(faultTrees, logger)
	if err != nil {
		return nil, fmt.Errorf("创建多故障树诊断引擎失败: %w", err)
	}
	return eng, nil
}

func loadAlertByBasicEvent(configPath string) (map[string]string, error) {
	loader := diagnosisConfig.NewLoader(configPath)
	faultTrees, err := loader.LoadFaultTrees()
	if err != nil {
		return nil, fmt.Errorf("加载故障树配置失败: %w", err)
	}
	out := make(map[string]string)
	for _, faultTree := range faultTrees {
		if faultTree == nil {
			continue
		}
		for _, basicEvent := range faultTree.BasicEvents {
			if basicEvent.EventID == "" || basicEvent.AlertID == "" {
				continue
			}
			out[basicEvent.EventID] = basicEvent.AlertID
		}
	}
	return out, nil
}

func printDiagnosis(diagnosis *diagnosisModels.DiagnosisResult, index int) {
	status := "FIRING"
	if diagnosis.Metadata != nil {
		if v, ok := diagnosis.Metadata["status"].(string); ok && v != "" {
			status = v
		}
	}

	fmt.Println("\n" + strings.Repeat("=", 72))
	fmt.Printf("[故障诊断结果 #%d] status=%s\n", index, status)
	fmt.Println(strings.Repeat("=", 72))
	fmt.Printf("诊断ID:   %s\n", diagnosis.DiagnosisID)
	fmt.Printf("故障树ID: %s\n", diagnosis.FaultTreeID)
	fmt.Printf("顶层事件: %s (%s)\n", diagnosis.TopEventID, diagnosis.TopEventName)
	fmt.Printf("故障码:   %s\n", diagnosis.FaultCode)
	fmt.Printf("故障原因: %s\n", diagnosis.FaultReason)
	fmt.Printf("诊断源:   %s\n", diagnosis.Source)
	fmt.Printf("触发路径: %v\n", diagnosis.TriggerPath)
	fmt.Printf("基本事件: %v\n", diagnosis.BasicEvents)
	fmt.Println(strings.Repeat("=", 72))
}

func convertToRecoveryDiagnosis(diagnosis *diagnosisModels.DiagnosisResult, alertByBasicEvent map[string]string) recovery.DiagnosisResult {
	metadata := make(map[string]interface{}, len(diagnosis.Metadata)+1)
	for key, value := range diagnosis.Metadata {
		metadata[key] = value
	}
	if alertIDs := alertIDsForBasicEvents(diagnosis.BasicEvents, alertByBasicEvent); len(alertIDs) > 0 {
		metadata["alert_ids"] = alertIDs
	}
	result := recovery.DiagnosisResult{
		DiagnosisID:  diagnosis.DiagnosisID,
		FaultTreeID:  diagnosis.FaultTreeID,
		TopEventID:   diagnosis.TopEventID,
		TopEventName: diagnosis.TopEventName,
		FaultCode:    diagnosis.FaultCode,
		FaultReason:  diagnosis.FaultReason,
		Source:       diagnosis.Source,
		Timestamp:    diagnosis.Timestamp,
		TriggerPath:  diagnosis.TriggerPath,
		BasicEvents:  diagnosis.BasicEvents,
		Metadata:     metadata,
	}
	if result.Metadata == nil {
		result.Metadata = map[string]interface{}{}
	}
	if _, ok := result.Metadata["status"]; !ok {
		result.Metadata["status"] = recovery.EventStatusFiring
	}
	return result
}

func alertIDsForBasicEvents(basicEvents []string, alertByBasicEvent map[string]string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, eventID := range basicEvents {
		alertID := strings.TrimSpace(alertByBasicEvent[eventID])
		if alertID == "" || seen[alertID] {
			continue
		}
		seen[alertID] = true
		out = append(out, alertID)
	}
	return out
}
