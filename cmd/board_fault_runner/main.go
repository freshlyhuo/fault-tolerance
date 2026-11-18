package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	defaultAppDir              = "/apps/fault_tolerance"
	defaultPubSubAddr          = "127.0.0.1:6551"
	defaultPubSubURL           = "/hardware/metrics"
	defaultRepairContainerAddr = "127.0.0.1:4551"
	defaultThresholdConfig     = "./thresholds.json"
	defaultDiagnosisConfig     = "./fault-diagnosis/configs/fault_trees_multi_template.json"
	defaultRecoveryPlanConfig  = "./fault-recovery/configs/recovery_plan_mapping_template.json"
	defaultSamplingConfig      = "./docs/sampling.md"
	longSamplingTestTimeout    = 4 * time.Minute
	longSamplingDrainTimeout   = 90 * time.Second
)

var (
	e2eDurationPattern       = regexp.MustCompile(`\bduration_ms=([0-9]+)\b`)
	diagnosisAccuracyPattern = regexp.MustCompile(`\bcorrect=([0-9]+)\s+total=([0-9]+)\b`)
)

type runMetrics struct {
	Plans            int
	DurationMs       int64
	CorrectDiagnoses int64
	TotalDiagnoses   int64
}

type managedProcess struct {
	cmd  *exec.Cmd
	done chan struct{}

	waitErr error
}

type config struct {
	PlanOnly             bool
	AppDir               string
	Scenario             string
	Runs                 int
	PubSubAddr           string
	PubSubURL            string
	PublishInterval      time.Duration
	SamplingConfig       string
	RepairContainerAddr  string
	ExitAfterDiagnoses   int
	RecoveryDrainTimeout time.Duration
	TestTimeout          time.Duration
	LogDir               string
	ThresholdConfig      string
	StartupDelay         time.Duration
	ListScenarios        bool

	testTimeoutConfigured  bool
	drainTimeoutConfigured bool
}

func main() {
	cfg := parseFlags()
	if err := run(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "[board-test] failed: %v\n", err)
		os.Exit(1)
	}
}

func parseFlags() config {
	cfg := config{}
	flag.StringVar(&cfg.AppDir, "app-dir", envDefault("APP_DIR", defaultAppDir), "board application directory")
	flag.StringVar(&cfg.Scenario, "scenario", envDefault("BOARD_TEST_SCENARIO", "s-001"), "test scenario")
	flag.IntVar(&cfg.Runs, "runs", envIntDefault("BOARD_TEST_RUNS", 3), "number of repeated runs")
	flag.StringVar(&cfg.PubSubAddr, "pubsub-addr", envDefault("PUBSUB_ADDR", defaultPubSubAddr), "hardware PubSub address")
	flag.StringVar(&cfg.PubSubURL, "pubsub-url", envDefault("PUBSUB_URL", defaultPubSubURL), "hardware PubSub URL")
	flag.DurationVar(&cfg.PublishInterval, "publish-interval", envDurationDefault("PUBLISH_INTERVAL", 2*time.Second), "publisher interval")
	flag.StringVar(&cfg.SamplingConfig, "sampling-config", envDefault("BOARD_SAMPLING_CONFIG", defaultSamplingConfig), "sampling period config file")
	flag.StringVar(&cfg.RepairContainerAddr, "repair-addr", envDefault("FR_REPAIR_CONTAINER_ADDR", defaultRepairContainerAddr), "repair container VSOA address")
	flag.IntVar(&cfg.ExitAfterDiagnoses, "exit-after-diagnoses", envIntDefault("EXIT_AFTER_DIAGNOSES", 1), "diagnosis count before exit")
	flag.DurationVar(&cfg.RecoveryDrainTimeout, "recovery-drain-timeout", envDurationDefault("RECOVERY_DRAIN_TIMEOUT", 45*time.Second), "recovery drain timeout")
	flag.DurationVar(&cfg.TestTimeout, "timeout", envDurationDefault("TEST_TIMEOUT", 120*time.Second), "integration test timeout")
	flag.StringVar(&cfg.LogDir, "log-dir", envDefault("LOG_DIR", ""), "log directory")
	flag.StringVar(&cfg.ThresholdConfig, "threshold-config", envDefault("HM_THRESHOLD_CONFIG", defaultThresholdConfig), "health monitor threshold config")
	flag.DurationVar(&cfg.StartupDelay, "startup-delay", envDurationDefault("BOARD_TEST_STARTUP_DELAY", time.Second), "publisher startup delay")
	flag.BoolVar(&cfg.ListScenarios, "list", false, "list scenarios and exit")
	flag.BoolVar(&cfg.PlanOnly, "plan-only", false, "simulate telemetry and print recovery plans without executing repairs")
	flag.Parse()

	flagsSet := make(map[string]bool)
	flag.Visit(func(f *flag.Flag) {
		flagsSet[f.Name] = true
	})
	cfg.testTimeoutConfigured = flagsSet["timeout"] || strings.TrimSpace(os.Getenv("TEST_TIMEOUT")) != ""
	cfg.drainTimeoutConfigured = flagsSet["recovery-drain-timeout"] || strings.TrimSpace(os.Getenv("RECOVERY_DRAIN_TIMEOUT")) != ""

	if flag.NArg() > 0 {
		cfg.Scenario = strings.TrimSpace(flag.Arg(0))
	}
	if cfg.LogDir == "" {
		cfg.LogDir = filepath.Join(cfg.AppDir, "logs")
	}
	applyScenarioTimeoutDefaults(&cfg)
	return cfg
}

func run(cfg config) error {
	appDir, err := filepath.Abs(cfg.AppDir)
	if err != nil {
		return err
	}
	cfg.AppDir = appDir
	cfg.LogDir = absMaybe(cfg.LogDir, appDir)

	if cfg.ListScenarios {
		return runListScenarios(cfg)
	}
	if strings.TrimSpace(cfg.Scenario) == "" {
		return errors.New("scenario is empty")
	}
	if cfg.Runs < 1 {
		return fmt.Errorf("runs must be >= 1, got %d", cfg.Runs)
	}
	if err := os.MkdirAll(cfg.LogDir, 0o755); err != nil {
		return fmt.Errorf("create log dir %s: %w", cfg.LogDir, err)
	}

	fmt.Printf("[board-test] app_dir=%s\n", cfg.AppDir)
	fmt.Printf("[board-test] scenario=%s\n", cfg.Scenario)
	fmt.Printf("[board-test] runs=%d\n", cfg.Runs)
	fmt.Printf("[board-test] pubsub=%s%s repair=%s\n", cfg.PubSubAddr, cfg.PubSubURL, cfg.RepairContainerAddr)
	fmt.Printf("[board-test] thresholds=%s\n", cfg.ThresholdConfig)
	fmt.Printf("[board-test] sampling=%s\n", cfg.SamplingConfig)
	fmt.Printf("[board-test] timeout=%s recovery_drain_timeout=%s\n", cfg.TestTimeout, cfg.RecoveryDrainTimeout)

	var totalDuration int64
	var totalCorrect int64
	var totalDiagnoses int64
	durations := make([]int64, 0, cfg.Runs)
	for runNo := 1; runNo <= cfg.Runs; runNo++ {
		metrics, err := runOnce(cfg, runNo)
		if err != nil {
			return err
		}
		totalDuration += metrics.DurationMs
		totalCorrect += metrics.CorrectDiagnoses
		totalDiagnoses += metrics.TotalDiagnoses
		durations = append(durations, metrics.DurationMs)
	}

	if cfg.PlanOnly {
		fmt.Println("[board-test] plan-only completed: plans printed; no repairs executed")
		return nil
	}
	avg := float64(totalDuration) / float64(cfg.Runs)
	fmt.Printf("[board-test] completed scenario=%s runs=%d\n", cfg.Scenario, cfg.Runs)
	fmt.Printf("[board-test] e2e_recovery_time_avg_calc=%s\n", durationAverageFormula(durations, totalDuration))
	fmt.Printf("[board-test] e2e_recovery_time_avg_ms=%.2f\n", avg)
	if totalDiagnoses > 0 {
		accuracy := float64(totalCorrect) / float64(totalDiagnoses) * 100
		fmt.Printf("[board-test] diagnosis_accuracy_total=%d/%d\n", totalCorrect, totalDiagnoses)
		fmt.Printf("[board-test] diagnosis_accuracy=%.2f%%\n", accuracy)
	} else {
		fmt.Println("[board-test] diagnosis_accuracy=NA")
	}
	return nil
}

func applyScenarioTimeoutDefaults(cfg *config) {
	if cfg == nil || !longSamplingScenario(cfg.Scenario) {
		return
	}
	if !cfg.testTimeoutConfigured && cfg.TestTimeout > 0 && cfg.TestTimeout < longSamplingTestTimeout {
		cfg.TestTimeout = longSamplingTestTimeout
	}
	if !cfg.drainTimeoutConfigured && cfg.RecoveryDrainTimeout > 0 && cfg.RecoveryDrainTimeout < longSamplingDrainTimeout {
		cfg.RecoveryDrainTimeout = longSamplingDrainTimeout
	}
}

func longSamplingScenario(scenario string) bool {
	switch normalizeScenarioName(scenario) {
	case "s-005", "s-006", "s-007", "s-008", "s-009", "s-010":
		return true
	default:
		return false
	}
}

func normalizeScenarioName(scenario string) string {
	scenario = strings.TrimSpace(strings.ToLower(scenario))
	scenario = strings.ReplaceAll(scenario, "_", "-")
	switch scenario {
	case "s001":
		return "s-001"
	case "s002":
		return "s-002"
	case "s003":
		return "s-003"
	case "s004":
		return "s-004"
	case "s005":
		return "s-005"
	case "s006":
		return "s-006"
	case "s007":
		return "s-007"
	case "s008":
		return "s-008"
	case "s009":
		return "s-009"
	case "s010":
		return "s-010"
	default:
		return scenario
	}
}

func runOnce(cfg config, runNo int) (runMetrics, error) {
	publisherLog := filepath.Join(cfg.LogDir, fmt.Sprintf("board-publisher-%s-run%d.log", cfg.Scenario, runNo))
	integrationLog := filepath.Join(cfg.LogDir, fmt.Sprintf("integration-%s-run%d.log", cfg.Scenario, runNo))

	fmt.Printf("[board-test] run=%d publisher_log=%s\n", runNo, publisherLog)
	fmt.Printf("[board-test] run=%d integration_log=%s\n", runNo, integrationLog)

	publisher, publisherFile, err := startPublisher(cfg, publisherLog)
	if err != nil {
		return runMetrics{}, err
	}
	defer publisherFile.Close()
	defer stopProcess(publisher)

	time.Sleep(cfg.StartupDelay)
	if exited, err := publisher.exited(); exited {
		return runMetrics{}, fmt.Errorf("publisher exited during startup: %w\npublisher log tail:\n%s",
			err, tailFile(publisherLog, 20))
	}

	if err := runIntegration(cfg, integrationLog); err != nil {
		stopProcess(publisher)
		return runMetrics{}, fmt.Errorf("run=%d integration failed: %w", runNo, err)
	}
	stopProcess(publisher)

	metrics, err := extractRunMetricsMode(integrationLog, cfg.PlanOnly)
	if err != nil {
		return runMetrics{}, fmt.Errorf("run=%d %w", runNo, err)
	}
	if cfg.PlanOnly {
		fmt.Printf("[board-test] run=%d plans=%d executed=false\n", runNo, metrics.Plans)
	} else {
		fmt.Printf("[board-test] run=%d e2e_recovery_time_ms=%d\n", runNo, metrics.DurationMs)
	}
	if metrics.TotalDiagnoses > 0 {
		accuracy := float64(metrics.CorrectDiagnoses) / float64(metrics.TotalDiagnoses) * 100
		fmt.Printf("[board-test] run=%d diagnosis_accuracy=%d/%d %.2f%%\n",
			runNo, metrics.CorrectDiagnoses, metrics.TotalDiagnoses, accuracy)
	}
	return metrics, nil
}

func startPublisher(cfg config, logPath string) (*managedProcess, *os.File, error) {
	logFile, err := os.Create(logPath)
	if err != nil {
		return nil, nil, fmt.Errorf("create publisher log: %w", err)
	}
	cmd := exec.Command(
		fileInAppDir(cfg.AppDir, "board-hardware-pubsub-sylixos"),
		"-addr", cfg.PubSubAddr,
		"-url", cfg.PubSubURL,
		"-interval", cfg.PublishInterval.String(),
		"-sampling-config", cfg.SamplingConfig,
		"-scenario", cfg.Scenario,
		"-warmup-count", "3",
		"-repeat=true",
	)
	cmd.Dir = cfg.AppDir
	cmd.Env = commandEnv(cfg)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		logFile.Close()
		return nil, nil, fmt.Errorf("start publisher: %w", err)
	}
	proc := &managedProcess{cmd: cmd, done: make(chan struct{})}
	go func() {
		proc.waitErr = cmd.Wait()
		close(proc.done)
	}()
	return proc, logFile, nil
}

func runIntegration(cfg config, logPath string) error {
	logFile, err := os.Create(logPath)
	if err != nil {
		return fmt.Errorf("create integration log: %w", err)
	}
	defer logFile.Close()

	ctx := context.Background()
	cancel := func() {}
	if cfg.TestTimeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, cfg.TestTimeout+5*time.Second)
	}
	defer cancel()

	cmd := exec.CommandContext(
		ctx,
		fileInAppDir(cfg.AppDir, "integration-health-diagnosis-pubsub-sylixos"),
		"-plan-only="+strconv.FormatBool(cfg.PlanOnly),
		"-hardware-pubsub-addr", cfg.PubSubAddr,
		"-hardware-pubsub-url", cfg.PubSubURL,
		"-diagnosis-config", defaultDiagnosisConfig,
		"-recovery-plan-config", defaultRecoveryPlanConfig,
		"-scenario", cfg.Scenario,
		"-exit-after-diagnoses", strconv.Itoa(cfg.ExitAfterDiagnoses),
		"-recovery-drain-timeout", cfg.RecoveryDrainTimeout.String(),
		"-timeout", cfg.TestTimeout.String(),
	)
	cmd.Dir = cfg.AppDir
	cmd.Env = commandEnv(cfg)
	cmd.Stdout = io.MultiWriter(os.Stdout, logFile)
	cmd.Stderr = io.MultiWriter(os.Stdout, logFile)
	if err := cmd.Run(); err != nil {
		return err
	}
	return nil
}

func runListScenarios(cfg config) error {
	cmd := exec.Command(fileInAppDir(cfg.AppDir, "board-hardware-pubsub-sylixos"), "-list")
	cmd.Dir = cfg.AppDir
	cmd.Env = commandEnv(cfg)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func extractRunMetrics(logPath string) (runMetrics, error) {
	return extractRunMetricsMode(logPath, false)
}

func extractRunMetricsMode(logPath string, planOnly bool) (runMetrics, error) {
	file, err := os.Open(logPath)
	if err != nil {
		return runMetrics{}, err
	}
	defer file.Close()

	metrics := runMetrics{DurationMs: -1}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.Contains(line, "[recovery][plan-only]") && strings.Contains(line, "executed=false plan=") {
			metrics.Plans++
		}
		if strings.Contains(line, "[perf][e2e_recovery_time]") {
			match := e2eDurationPattern.FindStringSubmatch(line)
			if len(match) == 2 {
				value, err := strconv.ParseInt(match[1], 10, 64)
				if err == nil {
					metrics.DurationMs = value
				}
			}
		}
		if strings.Contains(line, "[perf][diagnosis_accuracy]") {
			match := diagnosisAccuracyPattern.FindStringSubmatch(line)
			if len(match) == 3 {
				correct, correctErr := strconv.ParseInt(match[1], 10, 64)
				total, totalErr := strconv.ParseInt(match[2], 10, 64)
				if correctErr == nil && totalErr == nil {
					metrics.CorrectDiagnoses = correct
					metrics.TotalDiagnoses = total
				}
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return runMetrics{}, err
	}
	if planOnly {
		if metrics.Plans == 0 {
			return metrics, fmt.Errorf("no recovery plans printed in %s", logPath)
		}
		return metrics, nil
	}
	if metrics.DurationMs < 0 {
		return runMetrics{}, fmt.Errorf("missing e2e duration in %s", logPath)
	}
	return metrics, nil
}

func durationAverageFormula(durations []int64, total int64) string {
	if len(durations) == 0 {
		return "NA"
	}
	avg := float64(total) / float64(len(durations))
	if len(durations) > 10 {
		return fmt.Sprintf("%d/%d=%.2f ms", total, len(durations), avg)
	}
	parts := make([]string, 0, len(durations))
	for _, duration := range durations {
		parts = append(parts, strconv.FormatInt(duration, 10))
	}
	return fmt.Sprintf("(%s)/%d=%.2f ms", strings.Join(parts, "+"), len(durations), avg)
}

func (p *managedProcess) exited() (bool, error) {
	if p == nil {
		return true, nil
	}
	select {
	case <-p.done:
		if p.waitErr == nil {
			return true, errors.New("process exited")
		}
		return true, p.waitErr
	default:
		return false, nil
	}
}

func stopProcess(proc *managedProcess) {
	if proc == nil || proc.cmd == nil || proc.cmd.Process == nil {
		return
	}
	select {
	case <-proc.done:
		return
	default:
	}
	_ = proc.cmd.Process.Kill()
	<-proc.done
}

func tailFile(path string, maxLines int) string {
	if maxLines <= 0 {
		return ""
	}
	file, err := os.Open(path)
	if err != nil {
		return fmt.Sprintf("(read %s failed: %v)", path, err)
	}
	defer file.Close()

	lines := make([]string, maxLines)
	count := 0
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		lines[count%maxLines] = scanner.Text()
		count++
	}
	if err := scanner.Err(); err != nil {
		return fmt.Sprintf("(scan %s failed: %v)", path, err)
	}
	if count == 0 {
		return "(empty)"
	}
	start := 0
	n := count
	if count > maxLines {
		start = count % maxLines
		n = maxLines
	}
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, lines[(start+i)%maxLines])
	}
	return strings.Join(out, "\n")
}

func commandEnv(cfg config) []string {
	env := os.Environ()
	env = setEnv(env, "FR_REPAIR_CONTAINER_ADDR", cfg.RepairContainerAddr)
	env = setEnv(env, "HM_THRESHOLD_CONFIG", cfg.ThresholdConfig)
	return env
}

func setEnv(env []string, key, value string) []string {
	prefix := key + "="
	for i, item := range env {
		if strings.HasPrefix(item, prefix) {
			env[i] = prefix + value
			return env
		}
	}
	return append(env, prefix+value)
}

func envDefault(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

func envIntDefault(key string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func envDurationDefault(key string, fallback time.Duration) time.Duration {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func fileInAppDir(appDir, name string) string {
	return filepath.Join(appDir, name)
}

func absMaybe(path, base string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(base, path)
}
