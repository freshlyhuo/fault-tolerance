package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"fault-tolerance/pkg/confighub"
	"fault-tolerance/pkg/configsub"
	"fault-tolerance/pkg/configsync"
	"health-monitor/pkg/business"
	"health-monitor/pkg/configrpc"
	"health-monitor/pkg/datacenter"
	"health-monitor/pkg/pubsub"
	"health-monitor/pkg/state"
)

func main() {
	configSubscription := configsub.RegisterFlags(flag.CommandLine)
	dataCenter := datacenter.RegisterFlags(flag.CommandLine)
	// 命令行参数
	enableConfigRPC := flag.Bool("enable-config-rpc", true, "是否启用VSOA配置RPC服务")
	configRPCAddr := flag.String("config-rpc-addr", "127.0.0.1:3001", "VSOA配置RPC服务监听地址")
	enableHardwarePubSub := flag.Bool("enable-hardware-pubsub", true, "是否启用硬件指标VSOA发布订阅客户端")
	hardwarePubSubAddr := flag.String("hardware-pubsub-addr", pubsub.DefaultAddress, "硬件指标VSOA发布订阅服务地址")
	hardwarePubSubURL := flag.String("hardware-pubsub-url", pubsub.DefaultURL, "硬件指标VSOA发布订阅URL")
	hardwarePubSubPassword := flag.String("hardware-pubsub-password", "", "硬件指标VSOA发布订阅服务密码")
	flag.Parse()

	fmt.Printf("========== 健康监控系统启动 ==========\n")
	fmt.Println("存储模式: 纯内存缓存")
	if *enableConfigRPC {
		fmt.Printf("配置RPC服务: 已启用 (%s)\n", *configRPCAddr)
	} else {
		fmt.Println("配置RPC服务: 未启用")
	}
	if dataCenter.Enabled {
		fmt.Printf("指标采集: 数据中心 %s，实例=%s，周期=%s\n", dataCenter.Address, dataCenter.Instance, dataCenter.Interval)
	} else {
		fmt.Println("硬件指标采集: 发布订阅方式（旧RPC采样入口已移除）")
	}
	fmt.Println("ECSM微服务监测: 已移除")
	fmt.Println("======================================")
	fmt.Println()

	// 创建 context，用于优雅关闭
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 0. 初始化状态管理器
	fmt.Println("初始化状态管理器...")
	sm, err := state.NewStateManager()
	if err != nil {
		fmt.Printf("❌ 初始化状态管理器失败: %v\n", err)
		os.Exit(1)
	}
	defer sm.Close()
	configUpdates := confighub.NewConfigHubServerWithServices("", configrpc.NewRuntimeConfigService(), nil, nil)
	if err := configsync.StartSubscriptions(ctx, *configSubscription, configUpdates.HandlePublishPayload, configrpc.DefaultModuleName); err != nil {
		fmt.Printf("配置订阅启动失败: %v\n", err)
		os.Exit(1)
	}

	// 1. 启动配置RPC服务。硬件指标采集改由发布订阅链路接入，不再注册旧RPC采样路由。
	var hubRPC *confighub.ConfigHubServer
	if *enableConfigRPC {
		fmt.Printf("启动配置RPC服务 (%s)...\n", *configRPCAddr)
		hubRPC = confighub.NewConfigHubServerWithServices(*configRPCAddr, configrpc.NewRuntimeConfigService(), nil, nil)
		if err := hubRPC.Start(); err != nil {
			fmt.Printf("❌ 配置RPC服务启动失败: %v\n", err)
			os.Exit(1)
		}
		go func() {
			select {
			case err := <-hubRPC.Errors():
				fmt.Printf("⚠️  配置RPC服务异常退出: %v\n", err)
			case <-ctx.Done():
			}
		}()
	}

	fmt.Println()

	// 2. 监听系统信号，优雅退出
	dispatcher := business.NewDispatcher(sm)
	if dataCenter.Enabled {
		stop, err := datacenter.Start(ctx, *dataCenter, dispatcher, func(err error) {
			fmt.Fprintf(os.Stderr, "[数据中心] 采集失败，下周期重试: %v\n", err)
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "启动数据中心采集失败: %v\n", err)
			os.Exit(1)
		}
		defer stop()
	}
	var hardwarePubSub *pubsub.Client
	if *enableHardwarePubSub && !dataCenter.Enabled {
		hardwarePubSub = pubsub.NewClient(pubsub.Option{
			Address:  *hardwarePubSubAddr,
			URL:      *hardwarePubSubURL,
			Password: *hardwarePubSubPassword,
		}, dispatcher)
		if err := hardwarePubSub.Start(ctx); err != nil {
			fmt.Printf("❌ 硬件指标PubSub客户端启动失败: %v\n", err)
			os.Exit(1)
		}
	} else {
		fmt.Println("硬件指标PubSub客户端: 未启用")
	}
	fmt.Println()

	fmt.Println("✅ 系统运行中，按 Ctrl+C 停止")
	fmt.Println()
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	<-sigChan
	fmt.Println("\n收到退出信号，正在关闭...")
	cancel()
	if hubRPC != nil {
		if err := hubRPC.Close(); err != nil {
			fmt.Printf("⚠️  配置RPC服务关闭失败: %v\n", err)
		}
	}
	if hardwarePubSub != nil {
		if err := hardwarePubSub.Close(); err != nil {
			fmt.Printf("⚠️  硬件指标PubSub客户端关闭失败: %v\n", err)
		}
	}
	time.Sleep(time.Second)
	fmt.Println("系统已停止")
}
