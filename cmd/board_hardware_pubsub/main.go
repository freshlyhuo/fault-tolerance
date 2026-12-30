package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/acoinfo/vsoa/protocol"
	vsoaserver "github.com/acoinfo/vsoa/server"
)

type payload struct {
	Component string                 `json:"component"`
	Timestamp int64                  `json:"timestamp"`
	Values    map[string]interface{} `json:"values"`
}

type scenarioStep struct {
	Name                string
	Payload             payload
	RepeatIncrementKeys []string
	RepeatCycle         bool
}

type queuedPayload struct {
	Name string
	Body payload
}

type simulationRuntime struct {
	mu                sync.Mutex
	seq               uint64
	stepSeq           uint64
	queued            []queuedPayload
	overlays          map[string]map[string]interface{}
	targetByComponent map[string]payload
	lastByComponent   map[string]payload
	metricNextDue     map[string]map[string]time.Time
	warmupRemaining   map[string]uint
}

type instructionEffect struct {
	Component string
	Values    map[string]interface{}
}

type repairFeedbackRequest struct {
	InstructionID string `json:"instruction_id"`
	CommandName   string `json:"command_name"`
}

type repairFeedbackResponse struct {
	OK            bool                   `json:"ok"`
	Applied       bool                   `json:"applied"`
	InstructionID string                 `json:"instruction_id,omitempty"`
	Component     string                 `json:"component,omitempty"`
	Values        map[string]interface{} `json:"values,omitempty"`
	Error         string                 `json:"error,omitempty"`
}

type samplingSchedule struct {
	Periods       map[string]time.Duration
	MetricPeriods map[string]map[string]time.Duration
	Tick          time.Duration
	Source        string
}

const defaultRepairFeedbackURL = "/hardware/repair-feedback"

var sampleDurationPattern = regexp.MustCompile(`(?i)([0-9]+(?:\.[0-9]+)?)\s*(ms|毫秒|s|sec|secs|second|seconds|秒|min|mins|minute|minutes|分钟|m)`)

var repairInstructionEffects = map[string]instructionEffect{
	"K50032":  {Component: "power", Values: map[string]interface{}{"TMEZD01095cjb_BatteryVoltage": 25.0, "TMEZD01096cjb_BusVoltage": 25.0}},
	"K50166":  {Component: "power", Values: map[string]interface{}{"TMEZD01095cjb_BatteryVoltage": 25.0, "TMEZD01096cjb_BusVoltage": 25.0, "TMEZD01011cjb_CPUVoltage": 3.3, "TMEZD01100cjb_ThermalRefVoltage": 5.0}},
	"K500037": {Component: "comm", Values: commRecoveredValues(11)},
	"K50004":  {Component: "power", Values: map[string]interface{}{"Communication_power_status": 0}},
	"K50003":  {Component: "power", Values: map[string]interface{}{"Communication_power_status": 1}},
	"K52002":  {Component: "power", Values: map[string]interface{}{"GNSSA_power_status": 0}},
	"K50001":  {Component: "power", Values: map[string]interface{}{"GNSSA_power_status": 1}},
	"K52130":  {Component: "power", Values: map[string]interface{}{"GNSSB_power_status": 1}},
	"K51002":  {Component: "power", Values: map[string]interface{}{"Gyroscope_power_status": 0}},
	"K51001":  {Component: "power", Values: map[string]interface{}{"Gyroscope_power_status": 1}},
	"K51004":  {Component: "power", Values: map[string]interface{}{"MEMS_power_status": 0}},
	"K51003":  {Component: "power", Values: map[string]interface{}{"MEMS_power_status": 1}},
	"K51006":  {Component: "power", Values: map[string]interface{}{"StarTrackerl_power_status": 0, "StarTracker1_power_status": 0, "StarTracker2_power_status": 0}},
	"K51005":  {Component: "power", Values: map[string]interface{}{"StarTrackerl_power_status": 1, "StarTracker1_power_status": 1, "StarTracker2_power_status": 1}},
	"K51008":  {Component: "power", Values: map[string]interface{}{"MomentumWheel_power_status": 0}},
	"K51007":  {Component: "power", Values: map[string]interface{}{"MomentumWheel_power_status": 1}},
	"K50011":  {Component: "thermal", Values: map[string]interface{}{"TMEZD01121_PlatformHeater": true}},
	"K50132":  {Component: "thermal", Values: map[string]interface{}{"TMEZD01254_BatteryHeater": true}},
	"K50005":  {Component: "thermal", Values: map[string]interface{}{"TMEZD01115_TankHeater": true}},
	"K52519":  {Component: "comm", Values: map[string]interface{}{"TMEZD01155_SwitchState": 1}},
	"K50502":  {Component: "comm", Values: map[string]interface{}{"TMEZD01167_TelemetryEncryptStatus": 1}},
	"K50504":  {Component: "comm", Values: map[string]interface{}{"TMEZD01168_TelemetryEncryptStatus": 1}},
	"K55502":  {Component: "comm", Values: commRecoveredValues(12)},
	"K53029":  {Component: "momentum_wheel", Values: map[string]interface{}{"SendCmd_K53029": 1, "TMEGNC2029_WheelSpeedX": 100, "TMEGNC2030_WheelSpeedY": 100, "TMEGNC2031_WheelSpeedZ": 100}},
}

var additionalRepairInstructionEffects = map[string][]instructionEffect{
	"K50166": {
		{Component: "thermal", Values: normalThermalPayload().Values},
	},
	"K50003": {
		{Component: "comm", Values: commRecoveredValues(12)},
	},
	"K50001": {
		{Component: "attitude_orbit_control", Values: attitudeOrbitCounterPayload(nil).Values},
		{Component: "power", Values: map[string]interface{}{"TMEZD01247_LoadCurrent": 1.0}},
	},
	"K51001": {
		{Component: "attitude_orbit_control", Values: attitudeOrbitCounterPayload(nil).Values},
		{Component: "power", Values: map[string]interface{}{"TMEZD01247_LoadCurrent": 1.0}},
	},
	"K51003": {
		{Component: "attitude_orbit_control", Values: attitudeOrbitCounterPayload(nil).Values},
	},
	"K51005": {
		{Component: "attitude_orbit_control", Values: attitudeOrbitCounterPayload(nil).Values},
	},
	"K51007": {
		{Component: "momentum_wheel", Values: momentumTelemetryPayload(0, 0, 0, 0, 0).Values},
		{Component: "power", Values: map[string]interface{}{"TMEZD01247_LoadCurrent": 1.0}},
	},
}

func main() {
	addr := flag.String("addr", "127.0.0.1:6551", "VSOA发布订阅测试服务监听地址")
	url := flag.String("url", "/hardware/metrics", "发布硬件指标的URL")
	feedbackURL := flag.String("feedback-url", defaultRepairFeedbackURL, "修复容器指令成功后的仿真反馈RPC URL")
	samplingConfig := flag.String("sampling-config", envDefault("BOARD_SAMPLING_CONFIG", "./docs/sampling.md"), "采样周期说明文件，支持Markdown表格或普通文本")
	interval := flag.Duration("interval", 2*time.Second, "发布周期")
	scenario := flag.String("scenario", "s-001", "测试场景，使用 -list 查看")
	warmupCount := flag.Uint("warmup-count", 2, "正式场景前发布正常供电遥测的次数")
	repeat := flag.Bool("repeat", true, "场景发布完成后是否循环发布")
	waitClient := flag.Bool("wait-client", true, "等待首个VSOA客户端连接后再开始发布场景")
	clientReadyDelay := flag.Duration("client-ready-delay", 500*time.Millisecond, "首个客户端连接后等待订阅完成的时间")
	list := flag.Bool("list", false, "列出可用场景后退出")
	flag.Parse()

	if *list {
		printScenarios()
		return
	}

	steps, err := scenarioSteps(*scenario)
	if err != nil {
		log.Fatal(err)
	}
	schedule := loadSamplingSchedule(*samplingConfig, *interval)

	srv := vsoaserver.NewServer("board-hardware-pubsub-scenarios", vsoaserver.Option{AutoAuth: true})
	runtime := newSimulationRuntime()
	publishTrigger := make(chan struct{}, 100)
	feedbackPath := normalizeServicePath(*feedbackURL)
	firstClientReady := make(chan struct{})
	var firstClientOnce sync.Once

	if *waitClient {
		srv.OnClient(func(clientUid uint32) (bool, error) {
			log.Printf("Vsoa client[%d] connected!", clientUid)
			firstClientOnce.Do(func() { close(firstClientReady) })
			return true, nil
		})
	} else {
		close(firstClientReady)
	}

	if err := srv.Publish(*url, publishTrigger, func(req *protocol.Message, _ *protocol.Message) {
		body, stepName, ok := runtime.popPayload()
		if !ok {
			req.Param = nil
			req.Data = nil
			return
		}

		body.Timestamp = time.Now().Unix()
		data, err := json.Marshal(body)
		if err != nil {
			log.Printf("marshal payload: %v", err)
			return
		}
		req.Param = nil
		req.Data = data
		log.Printf("publish seq=%d scenario=%s step=%s component=%s", runtime.sequence(), *scenario, stepName, body.Component)
	}); err != nil {
		log.Fatalf("register publisher %s: %v", *url, err)
	}

	if err := srv.On(feedbackPath, protocol.RpcMethodSet, func(req *protocol.Message, res *protocol.Message) {
		resp := runtime.handleRepairFeedback(req)
		res.Param = encodeJSON(resp)
		res.Data = nil
	}); err != nil {
		log.Fatalf("register feedback rpc %s: %v", feedbackPath, err)
	}

	stopPublisher := make(chan struct{})
	go func() {
		select {
		case <-firstClientReady:
		case <-stopPublisher:
			return
		}
		if *clientReadyDelay > 0 {
			timer := time.NewTimer(*clientReadyDelay)
			select {
			case <-timer.C:
			case <-stopPublisher:
				timer.Stop()
				return
			}
		}
		log.Printf("[publisher] start scenario scheduler after client ready")
		samplingScheduler(runtime, publishTrigger, stopPublisher, schedule, *warmupCount, steps, *repeat)
	}()

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(*addr)
	}()

	fmt.Printf("板上硬件遥测场景发布器已启动: %s URL=%s feedback=%s sampling=%s scenario=%s repeat=%v warmup=%d\n",
		*addr, *url, feedbackPath, schedule.String(), *scenario, *repeat, *warmupCount)
	fmt.Println("按 Ctrl+C 停止")

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	select {
	case sig := <-sigCh:
		fmt.Printf("\n收到退出信号: %s\n", sig)
	case err := <-errCh:
		if err != nil {
			log.Printf("server exited: %v", err)
		}
	}

	close(stopPublisher)
	if err := srv.Close(); err != nil {
		log.Printf("close server: %v", err)
	}
}

func newSimulationRuntime() *simulationRuntime {
	return &simulationRuntime{
		overlays:          make(map[string]map[string]interface{}),
		targetByComponent: make(map[string]payload),
		lastByComponent:   make(map[string]payload),
		metricNextDue:     make(map[string]map[string]time.Time),
		warmupRemaining:   make(map[string]uint),
	}
}

func (r *simulationRuntime) enqueueNextPayload(component string, warmupCount uint, steps []scenarioStep, repeat bool, schedule samplingSchedule, now time.Time) bool {
	body, stepName, ok := r.nextPayloadForComponent(component, warmupCount, steps, repeat)
	if !ok {
		return false
	}
	body = r.samplePayload(body, schedule, now, strings.HasPrefix(stepName, "warmup_normal_"))
	r.mu.Lock()
	r.queued = append(r.queued, queuedPayload{Name: stepName, Body: body})
	r.mu.Unlock()
	return true
}

func (r *simulationRuntime) popPayload() (payload, string, bool) {
	if r == nil {
		return payload{}, "", false
	}
	r.mu.Lock()
	if len(r.queued) > 0 {
		item := r.queued[0]
		r.queued = r.queued[1:]
		r.seq++
		r.mu.Unlock()
		return item.Body, item.Name, true
	}
	r.mu.Unlock()
	return payload{}, "", false
}

func (r *simulationRuntime) nextPayloadForComponent(component string, warmupCount uint, steps []scenarioStep, repeat bool) (payload, string, bool) {
	component = normalizeComponentName(component)
	if component == "" {
		return payload{}, "", false
	}

	r.mu.Lock()
	if _, exists := r.warmupRemaining[component]; !exists {
		r.warmupRemaining[component] = warmupCount
	}
	if r.warmupRemaining[component] > 0 {
		remaining := r.warmupRemaining[component]
		r.warmupRemaining[component]--
		r.mu.Unlock()
		body := warmupPayloadForComponent(component, remaining)
		r.applyOverlays(&body)
		r.rememberTargetPayload(body)
		return body, "warmup_normal_" + component, true
	}
	r.mu.Unlock()

	if step, repeatIndex, ok := r.currentStepForComponent(component, steps, repeat); ok {
		body := materializePayload(step, repeatIndex)
		r.applyOverlays(&body)
		r.rememberTargetPayload(body)
		return body, step.Name, true
	}

	body, ok := r.targetPayloadForComponent(component)
	if !ok {
		body = basePayloadForComponent(component)
	}
	r.applyOverlays(&body)
	r.rememberTargetPayload(body)
	return body, "steady_" + component, true
}

func (r *simulationRuntime) currentStepForComponent(component string, steps []scenarioStep, repeat bool) (scenarioStep, uint64, bool) {
	if len(steps) == 0 {
		return scenarioStep{}, 0, false
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	step, repeatIndex, ok := stepForSeqLocked(r.stepSeq, steps, repeat)
	if !ok {
		return scenarioStep{}, 0, false
	}
	if normalizeComponentName(step.Payload.Component) != component {
		return scenarioStep{}, 0, false
	}
	r.stepSeq++
	return step, repeatIndex, true
}

func stepForSeqLocked(seq uint64, steps []scenarioStep, repeat bool) (scenarioStep, uint64, bool) {
	idx := int(seq)
	if idx >= len(steps) {
		if !repeat {
			return scenarioStep{}, 0, false
		}
		if shouldCycleRepeat(steps) {
			repeatIndex := uint64(idx / len(steps))
			idx %= len(steps)
			return steps[idx], repeatIndex, true
		}
		repeatIndex := uint64(idx - len(steps) + 1)
		idx = len(steps) - 1
		return steps[idx], repeatIndex, true
	}
	return steps[idx], 0, true
}

func (r *simulationRuntime) rememberPayload(body payload) {
	if r == nil {
		return
	}
	component := normalizeComponentName(body.Component)
	r.mu.Lock()
	r.lastByComponent[component] = clonePayload(body)
	r.mu.Unlock()
}

func (r *simulationRuntime) rememberTargetPayload(body payload) {
	if r == nil {
		return
	}
	component := normalizeComponentName(body.Component)
	r.mu.Lock()
	r.targetByComponent[component] = clonePayload(body)
	r.mu.Unlock()
}

func (r *simulationRuntime) targetPayloadForComponent(component string) (payload, bool) {
	if r == nil {
		return payload{}, false
	}
	r.mu.Lock()
	body, ok := r.targetByComponent[normalizeComponentName(component)]
	r.mu.Unlock()
	if !ok {
		return payload{}, false
	}
	return clonePayload(body), true
}

func (r *simulationRuntime) lastPayloadForComponent(component string) (payload, bool) {
	if r == nil {
		return payload{}, false
	}
	r.mu.Lock()
	body, ok := r.lastByComponent[normalizeComponentName(component)]
	r.mu.Unlock()
	if !ok {
		return payload{}, false
	}
	return clonePayload(body), true
}

func (r *simulationRuntime) samplePayload(desired payload, schedule samplingSchedule, now time.Time, forceFull bool) payload {
	if r == nil || desired.Values == nil {
		return desired
	}
	component := normalizeComponentName(desired.Component)
	if forceFull {
		out := clonePayload(desired)
		r.mu.Lock()
		r.lastByComponent[component] = clonePayload(out)
		r.mu.Unlock()
		return out
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	out := payload{
		Component: desired.Component,
		Timestamp: desired.Timestamp,
		Values:    map[string]interface{}{},
	}
	for key, value := range desired.Values {
		if shouldAlwaysPublishMetric(component, key) || r.metricDueLocked(component, key, schedule, now) {
			out.Values[key] = value
		}
	}
	r.lastByComponent[component] = clonePayload(out)
	return out
}

func (r *simulationRuntime) metricDueLocked(component, metric string, schedule samplingSchedule, now time.Time) bool {
	period := schedule.MetricPeriod(component, metric)
	if period <= 0 {
		return true
	}
	if r.metricNextDue[component] == nil {
		r.metricNextDue[component] = make(map[string]time.Time)
	}
	nextDue := r.metricNextDue[component][metric]
	if nextDue.IsZero() || !now.Before(nextDue) {
		if nextDue.IsZero() {
			nextDue = now
		}
		for !nextDue.After(now) {
			nextDue = nextDue.Add(period)
		}
		r.metricNextDue[component][metric] = nextDue
		return true
	}
	return false
}

func shouldAlwaysPublishMetric(component, metric string) bool {
	if normalizeComponentName(component) != "comm" {
		return false
	}
	switch metric {
	case "TMEZD01004cjb_InstructionCount",
		"O1_ReceiveDeviceResponseCount",
		"O1_ReceiveTelemetryResponseCount",
		"O1_ReceiveRemoteControlResponseCount",
		"TMEZD01150_ReceiveCTACount",
		"Com_SoftwareRecInstructionCount",
		"Com_CorrectRecInstructionCount",
		"Com_CommandSeriaPortCount",
		"Com_No_telemetry_count",
		"TMEZD01046_CheckErrorCount",
		"TMEZD01047_FrameHeaderErrorCount",
		"TMEZD01048_FrameLengthErrorCount",
		"TMEZD01052_ResetCount":
		return true
	default:
		return false
	}
}

func isCommNormalCounterMetric(component, metric string) bool {
	if normalizeComponentName(component) != "comm" {
		return false
	}
	switch metric {
	case "TMEZD01004cjb_InstructionCount",
		"O1_ReceiveDeviceResponseCount",
		"O1_ReceiveTelemetryResponseCount",
		"O1_ReceiveRemoteControlResponseCount",
		"TMEZD01150_ReceiveCTACount",
		"Com_SoftwareRecInstructionCount",
		"Com_CorrectRecInstructionCount",
		"Com_CommandSeriaPortCount":
		return true
	default:
		return false
	}
}

func (r *simulationRuntime) sequence() uint64 {
	if r == nil {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.seq
}

func (r *simulationRuntime) handleRepairFeedback(req *protocol.Message) repairFeedbackResponse {
	var in repairFeedbackRequest
	body := messageBody(req)
	if len(body) > 0 {
		if err := json.Unmarshal(body, &in); err != nil {
			return repairFeedbackResponse{OK: false, Error: fmt.Sprintf("decode repair feedback failed: %v", err)}
		}
	}
	instructionID := strings.TrimSpace(in.InstructionID)
	if instructionID == "" {
		instructionID = strings.TrimSpace(in.CommandName)
	}
	return r.applyRepairInstruction(instructionID)
}

func (r *simulationRuntime) applyRepairInstruction(instructionID string) repairFeedbackResponse {
	instructionID = strings.TrimSpace(instructionID)
	if instructionID == "" {
		return repairFeedbackResponse{OK: false, Error: "instruction_id is empty"}
	}
	effects := repairEffectsForInstruction(instructionID)
	if len(effects) == 0 {
		return repairFeedbackResponse{OK: true, Applied: false, InstructionID: instructionID}
	}

	var firstComponent string
	var firstValues map[string]interface{}
	for _, effect := range effects {
		component := normalizeComponentName(effect.Component)
		if component == "" {
			continue
		}
		stepPayload := basePayloadForComponent(component)
		for key, value := range effect.Values {
			stepPayload.Values[key] = value
		}

		r.mu.Lock()
		if r.overlays[component] == nil {
			r.overlays[component] = make(map[string]interface{})
		}
		for key, value := range effect.Values {
			r.overlays[component][key] = value
		}
		r.targetByComponent[component] = stepPayload
		r.mu.Unlock()

		if firstComponent == "" {
			firstComponent = component
			firstValues = effect.Values
		}
	}
	if firstComponent == "" {
		return repairFeedbackResponse{OK: true, Applied: false, InstructionID: instructionID}
	}

	return repairFeedbackResponse{
		OK:            true,
		Applied:       true,
		InstructionID: instructionID,
		Component:     firstComponent,
		Values:        cloneValues(firstValues),
	}
}

func repairEffectsForInstruction(instructionID string) []instructionEffect {
	var effects []instructionEffect
	if effect, ok := repairInstructionEffects[instructionID]; ok {
		effects = append(effects, effect)
	}
	effects = append(effects, additionalRepairInstructionEffects[instructionID]...)
	return effects
}

func (r *simulationRuntime) applyOverlays(body *payload) {
	if r == nil || body == nil || body.Values == nil {
		return
	}
	r.mu.Lock()
	r.applyOverlaysLocked(body)
	r.mu.Unlock()
}

func (r *simulationRuntime) applyOverlaysLocked(body *payload) {
	if r == nil || body == nil || body.Values == nil {
		return
	}
	component := normalizeComponentName(body.Component)
	overlay := r.overlays[component]
	for key, value := range overlay {
		if isCommNormalCounterMetric(component, key) {
			current := body.Values[key]
			currentCount, currentOK := numericAsUint64(current)
			overlayCount, overlayOK := numericAsUint64(value)
			if currentOK && overlayOK {
				if currentCount <= overlayCount {
					value = incrementNumeric(value, 1)
				} else {
					value = current
				}
				overlay[key] = value
			}
		}
		body.Values[key] = value
	}
}

func numericAsUint64(value interface{}) (uint64, bool) {
	switch v := value.(type) {
	case uint:
		return uint64(v), true
	case uint8:
		return uint64(v), true
	case uint16:
		return uint64(v), true
	case uint32:
		return uint64(v), true
	case uint64:
		return v, true
	case int:
		if v < 0 {
			return 0, false
		}
		return uint64(v), true
	case int8:
		if v < 0 {
			return 0, false
		}
		return uint64(v), true
	case int16:
		if v < 0 {
			return 0, false
		}
		return uint64(v), true
	case int32:
		if v < 0 {
			return 0, false
		}
		return uint64(v), true
	case int64:
		if v < 0 {
			return 0, false
		}
		return uint64(v), true
	case float32:
		if v < 0 {
			return 0, false
		}
		return uint64(v), true
	case float64:
		if v < 0 {
			return 0, false
		}
		return uint64(v), true
	default:
		return 0, false
	}
}

func basePayloadForComponent(component string) payload {
	switch normalizeComponentName(component) {
	case "power":
		return normalPowerPayload()
	case "comm":
		return commInstructionCountPayload(10)
	case "momentum_wheel":
		return momentumTelemetryPayload(0, 0, 0, 0, 0)
	case "attitude_orbit_control":
		return attitudeOrbitCounterPayload(nil)
	default:
		return payload{Component: component, Values: map[string]interface{}{}}
	}
}

func warmupPayloadForComponent(component string, remaining uint) payload {
	switch normalizeComponentName(component) {
	case "comm":
		const scenarioSeedCount uint32 = 10
		count := uint32(1)
		if remaining < uint(scenarioSeedCount) {
			count = scenarioSeedCount - uint32(remaining)
		}
		return commInstructionCountPayload(count)
	default:
		return basePayloadForComponent(component)
	}
}

func normalizeComponentName(component string) string {
	component = strings.TrimSpace(strings.ToLower(component))
	component = strings.ReplaceAll(component, "-", "_")
	component = strings.ReplaceAll(component, " ", "_")
	return component
}

func normalizeServicePath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return defaultRepairFeedbackURL
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return path
}

func cloneValues(in map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{}, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func messageBody(req *protocol.Message) []byte {
	if req == nil {
		return nil
	}
	if len(req.Param) > 0 {
		return req.Param
	}
	return req.Data
}

func encodeJSON(v interface{}) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		return []byte(`{"ok":false,"error":"marshal response failed"}`)
	}
	return data
}

func loadSamplingSchedule(path string, fallback time.Duration) samplingSchedule {
	if fallback <= 0 {
		fallback = time.Second
	}
	periods := defaultSamplingPeriods(fallback)
	metricPeriods := make(map[string]map[string]time.Duration)
	source := "fallback"

	path = strings.TrimSpace(path)
	if path != "" {
		if data, err := os.ReadFile(path); err == nil {
			if parsedMetrics := parseMetricSamplingPeriods(string(data)); len(parsedMetrics) > 0 {
				metricPeriods = parsedMetrics
				for component, period := range componentPeriodsFromMetricPeriods(parsedMetrics) {
					periods[component] = period
				}
				source = path
			} else {
				log.Printf("[sampling] no sampling periods parsed from %s; use fallback %s", path, fallback)
			}
		} else if !os.IsNotExist(err) {
			log.Printf("[sampling] read %s failed: %v; use fallback %s", path, err, fallback)
		} else {
			log.Printf("[sampling] %s not found; use fallback %s", path, fallback)
		}
	}

	return samplingSchedule{
		Periods:       periods,
		MetricPeriods: metricPeriods,
		Tick:          scheduleTick(periods),
		Source:        source,
	}
}

func defaultSamplingPeriods(period time.Duration) map[string]time.Duration {
	return map[string]time.Duration{
		"power":                  period,
		"thermal":                period,
		"comm":                   period,
		"attitude_orbit_control": period,
		"momentum_wheel":         period,
	}
}

func parseSamplingPeriods(text string) map[string]time.Duration {
	return componentPeriodsFromMetricPeriods(parseMetricSamplingPeriods(text))
}

func parseMetricSamplingPeriods(text string) map[string]map[string]time.Duration {
	out := make(map[string]time.Duration)
	metricPeriods := make(map[string]map[string]time.Duration)
	for _, line := range strings.Split(text, "\n") {
		component, ok := componentFromSamplingLine(line)
		if !ok {
			continue
		}
		period, ok := durationFromSamplingLine(line)
		if !ok || period <= 0 {
			continue
		}
		metric := samplingFirstField(line)
		if metric == "" {
			metric = "*"
		}
		componentMetrics := metricPeriods[component]
		if componentMetrics == nil {
			componentMetrics = make(map[string]time.Duration)
			metricPeriods[component] = componentMetrics
		}
		componentMetrics[metric] = period
		if existing, exists := out[component]; !exists || period < existing {
			out[component] = period
		}
	}
	return metricPeriods
}

func componentPeriodsFromMetricPeriods(metricPeriods map[string]map[string]time.Duration) map[string]time.Duration {
	out := make(map[string]time.Duration)
	for component, metrics := range metricPeriods {
		for _, period := range metrics {
			if period <= 0 {
				continue
			}
			if existing, exists := out[component]; !exists || period < existing {
				out[component] = period
			}
		}
	}
	return out
}

func componentFromSamplingLine(line string) (string, bool) {
	firstField := samplingFirstField(line)
	if firstField == "" {
		return "", false
	}
	if component := componentForMetricName(firstField); component != "" {
		return component, true
	}

	normalized := strings.ToLower(firstField)
	normalized = strings.ReplaceAll(normalized, "_", "")
	normalized = strings.ReplaceAll(normalized, "-", "")

	aliases := []struct {
		component string
		names     []string
	}{
		{component: "attitude_orbit_control", names: []string{"attitudeorbitcontrol", "attitudeorbit", "aoc", "gnss", "陀螺", "mems", "星敏", "姿态", "轨控", "姿轨"}},
		{component: "momentum_wheel", names: []string{"momentumwheel", "momentum", "actuator", "动量轮", "飞轮"}},
		{component: "thermal", names: []string{"thermal", "temperature", "heater", "热控", "温度", "加热"}},
		{component: "comm", names: []string{"comm", "communication", "communicator", "通信"}},
		{component: "power", names: []string{"power", "battery", "busvoltage", "电源", "供电", "电压", "蓄电池", "母线"}},
	}
	for _, item := range aliases {
		for _, name := range item.names {
			if strings.Contains(normalized, strings.ToLower(name)) {
				return item.component, true
			}
		}
	}
	return "", false
}

func samplingFirstField(line string) string {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return ""
	}
	if strings.Contains(line, "|") {
		parts := strings.Split(line, "|")
		for _, part := range parts {
			part = strings.TrimSpace(part)
			if part == "" || strings.Contains(part, "---") {
				continue
			}
			return part
		}
		return ""
	}
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return ""
	}
	return strings.TrimSpace(fields[0])
}

func componentForMetricName(metric string) string {
	metric = strings.TrimSpace(metric)
	if metric == "" {
		return ""
	}
	switch metric {
	case "TMEZD01095cjb_BatteryVoltage",
		"TMEZD01096cjb_BusVoltage",
		"TMEZD01011cjb_CPUVoltage",
		"TMEZD01100cjb_ThermalRefVoltage",
		"TMEZD01247_LoadCurrent",
		"Communication_power_status",
		"GNSSA_power_status",
		"GNSSB_power_status",
		"Gyroscope_power_status",
		"MEMS_power_status",
		"StarTrackerl_power_status",
		"StarTracker1_power_status",
		"StarTracker2_power_status",
		"MomentumWheel_power_status":
		return "power"
	case "TMEZD01066-TMEZD01075_ThermalTemps",
		"TMEZD01084_BatteryTemp1",
		"TMEZD01085_BatteryTemp2",
		"PlatformHeatingSwitch_ExpectedState",
		"PlatformThermalTemp",
		"BatteryHeatingSwitch_ExpectedState",
		"BatteryThermalTemp",
		"TankHeatingSwitch_ExpectedState",
		"TankThermalTemp",
		"TMEZD01121_PlatformHeater",
		"TMEZD01254_BatteryHeater",
		"TMEZD01115_TankHeater":
		return "thermal"
	case "O1_ReceiveDeviceResponseCount",
		"O1_ReceiveTelemetryResponseCount",
		"O1_ReceiveRemoteControlResponseCount",
		"Com_No_telemetry_count",
		"Com_SoftwareRecInstructionCount",
		"Com_CorrectRecInstructionCount",
		"Com_CommandSeriaPortCount",
		"TMEZD01004cjb_InstructionCount",
		"Com_ExpectedState",
		"TMEZD01046_CheckErrorCount",
		"TMEZD01047_FrameHeaderErrorCount",
		"TMEZD01048_FrameLengthErrorCount",
		"TMEZD01052_ResetCount",
		"transmission_channel_ExpectedState",
		"TMEZD01155_SwitchState",
		"TMEZD01150_ReceiveCTACount",
		"TMEZD01145_SNR",
		"TMEZD01147_ReceiveRSSI",
		"Communication_Telemetry_ExpectedState",
		"TMEZD01167_TelemetryEncryptStatus",
		"Communicator_RemoteControl_ExpectedState",
		"TMEZD01168_TelemetryEncryptStatus":
		return "comm"
	case "MomentumWheel_No_telemetry_count",
		"MomentumWheel_ExpectedState",
		"SendCmd_K53029",
		"TMEGNC2029_WheelSpeedX",
		"TMEGNC2030_WheelSpeedY",
		"TMEGNC2031_WheelSpeedZ",
		"wheel_speed_tolerance",
		"TMEZD01013_CheckErrorCount",
		"TMEZD01014_FrameHeaderErrorCount",
		"TMEZD01015_FrameLengthErrorCount",
		"TMEZD01016_ResetCount",
		"MomentumWheel_SoftwareRecInstructionCount",
		"MomentumWheel_CorrectRecInstructionCount",
		"MomentumWheel_CommandSeriaPortCount":
		return "momentum_wheel"
	default:
		if strings.HasPrefix(metric, "GNSS") ||
			strings.HasPrefix(metric, "Gyroscope") ||
			strings.HasPrefix(metric, "MEMS") ||
			strings.HasPrefix(metric, "StarTrackerl") ||
			strings.HasPrefix(metric, "StarTracker1_") ||
			strings.HasPrefix(metric, "StarTracker2_") ||
			strings.HasPrefix(metric, "TMEZD0102") ||
			strings.HasPrefix(metric, "TMEZD0103") ||
			strings.HasPrefix(metric, "TMEZD0104") {
			return "attitude_orbit_control"
		}
	}
	return ""
}

func durationFromSamplingLine(line string) (time.Duration, bool) {
	match := sampleDurationPattern.FindStringSubmatch(line)
	if len(match) != 3 {
		return 0, false
	}
	value, err := strconv.ParseFloat(match[1], 64)
	if err != nil || value <= 0 {
		return 0, false
	}
	switch strings.ToLower(match[2]) {
	case "ms", "毫秒":
		return time.Duration(value * float64(time.Millisecond)), true
	case "s", "sec", "secs", "second", "seconds", "秒":
		return time.Duration(value * float64(time.Second)), true
	case "m", "min", "mins", "minute", "minutes", "分钟":
		return time.Duration(value * float64(time.Minute)), true
	default:
		return 0, false
	}
}

func scheduleTick(periods map[string]time.Duration) time.Duration {
	min := time.Second
	first := true
	for _, period := range periods {
		if period <= 0 {
			continue
		}
		if first || period < min {
			min = period
			first = false
		}
	}
	if min > time.Second {
		return time.Second
	}
	if min < 50*time.Millisecond {
		return 50 * time.Millisecond
	}
	return min
}

func (s samplingSchedule) Components() []string {
	components := make([]string, 0, len(s.Periods))
	for component := range s.Periods {
		components = append(components, component)
	}
	sort.Strings(components)
	return components
}

func (s samplingSchedule) String() string {
	var parts []string
	for _, component := range s.Components() {
		parts = append(parts, fmt.Sprintf("%s=%s", component, s.Periods[component]))
	}
	return fmt.Sprintf("%s [%s]", s.Source, strings.Join(parts, ","))
}

func (s samplingSchedule) MetricPeriod(component, metric string) time.Duration {
	component = normalizeComponentName(component)
	if metrics := s.MetricPeriods[component]; metrics != nil {
		if period := metrics[metric]; period > 0 {
			return period
		}
		if period := metrics["*"]; period > 0 {
			return period
		}
	}
	return s.Periods[component]
}

func samplingScheduler(
	runtime *simulationRuntime,
	trigger chan struct{},
	stop <-chan struct{},
	schedule samplingSchedule,
	warmupCount uint,
	steps []scenarioStep,
	repeat bool,
) {
	components := activeScenarioComponents(schedule, steps)
	nextDue := make(map[string]time.Time)
	now := time.Now()
	for _, component := range components {
		nextDue[component] = now
	}

	publishDue := func(t time.Time) {
		for _, component := range components {
			period := schedule.Periods[component]
			if period <= 0 {
				continue
			}
			dueAt := nextDue[component]
			if t.Before(dueAt) {
				continue
			}
			if runtime.enqueueNextPayload(component, warmupCount, steps, repeat, schedule, t) {
				triggerPublish(trigger)
			}
			for !dueAt.After(t) {
				dueAt = dueAt.Add(period)
			}
			nextDue[component] = dueAt
		}
	}

	publishDue(now)
	ticker := time.NewTicker(schedule.Tick)
	defer ticker.Stop()
	for {
		select {
		case t := <-ticker.C:
			publishDue(t)
		case <-stop:
			return
		}
	}
}

func activeScenarioComponents(schedule samplingSchedule, steps []scenarioStep) []string {
	all := schedule.Components()
	if len(steps) == 0 {
		return all
	}

	active := make(map[string]bool)
	for _, step := range steps {
		component := normalizeComponentName(step.Payload.Component)
		if component != "" {
			active[component] = true
		}
	}
	if len(active) == 0 {
		return all
	}

	var out []string
	for _, component := range all {
		if active[component] {
			out = append(out, component)
			delete(active, component)
		}
	}
	for component := range active {
		out = append(out, component)
	}
	sort.Strings(out)
	return out
}

func triggerPublish(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func envDefault(key, fallback string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	return value
}

func printScenarios() {
	fmt.Println("可用场景:")
	for _, name := range []string{
		"s-001  蓄电池电压异常 -> TREE-003 / RP-003",
		"s-002  AD模块异常 -> TREE-003 / RP-004",
		"s-003  热控开关打开异常 -> TREE-005 / RP-008",
		"s-004  CAN指令接收异常 -> TREE-002 / RP-002",
		"s-005  故障计数异常 -> TREE-012 / RP-015",
		"s-006  GNSS遥测异常 -> TREE-018 / RP-023",
		"s-007  陀螺仪遥测异常 -> TREE-020 / RP-024",
		"s-008  MEMS遥测异常 -> TREE-021 / RP-025",
		"s-009  星敏遥测异常 -> TREE-023 / RP-026",
		"s-010  动量轮转速异常 -> TREE-026 / RP-029",
	} {
		fmt.Printf("  %s\n", name)
	}
}

func nextStep(seq uint64, warmupCount uint, steps []scenarioStep, repeat bool) (scenarioStep, uint64, bool) {
	if seq <= uint64(warmupCount) {
		return scenarioStep{Name: "warmup_normal_power", Payload: normalPowerPayload()}, 0, true
	}

	idx := int(seq - uint64(warmupCount) - 1)
	if idx >= len(steps) {
		if !repeat {
			return scenarioStep{}, 0, false
		}
		if shouldCycleRepeat(steps) {
			repeatIndex := uint64(idx / len(steps))
			idx %= len(steps)
			return steps[idx], repeatIndex, true
		}
		repeatIndex := uint64(idx - len(steps) + 1)
		idx = len(steps) - 1
		return steps[idx], repeatIndex, true
	}
	return steps[idx], 0, true
}

func shouldCycleRepeat(steps []scenarioStep) bool {
	for _, step := range steps {
		if step.RepeatCycle {
			return true
		}
	}
	return false
}

func scenarioSteps(name string) ([]scenarioStep, error) {
	switch strings.TrimSpace(strings.ToLower(name)) {
	case "s-001", "s001":
		return []scenarioStep{
			{Name: "battery_bus_voltage_fault_rp003", Payload: powerBatteryFaultPayload()},
		}, nil
	case "s-002", "s002":
		return []scenarioStep{
			{Name: "battery_bus_cpu_voltage_fault_rp004", Payload: powerADFaultPayload()},
		}, nil
	case "s-003", "s003":
		return []scenarioStep{
			{Name: "platform_heater_expected_on_actual_off_rp008", Payload: thermalHeaterFaultPayload("platform")},
		}, nil
	case "s-004", "s004":
		return []scenarioStep{
			{Name: "comm_instruction_counter_seed", Payload: commInstructionCountPayload(10)},
			{Name: "comm_instruction_counter_not_increased_rp002", Payload: commInstructionCountPayload(10)},
		}, nil
	case "s-005", "s005":
		return []scenarioStep{
			{Name: "comm_counter_seed", Payload: commFaultCounterPayload(10, 0, 0, 0, 0, 0)},
			{Name: "comm_no_telemetry_and_error_counter_increase_rp015", Payload: commFaultCounterPayload(11, 1, 1, 0, 0, 0), RepeatIncrementKeys: commTelemetryFaultRepeatCounterKeys()},
		}, nil
	case "s-006", "s006":
		return []scenarioStep{
			{Name: "aoc_counter_seed", Payload: attitudeOrbitCounterPayload(nil)},
			{Name: "gnss_no_telemetry_and_error_counter_increase_rp023", Payload: attitudeOrbitCounterPayload(map[string]int{
				"GNSS_No_telemetry_count":    1,
				"TMEZD01041_CheckErrorCount": 1,
			})},
			{Name: "gnssa_power_status_off_for_recheck", Payload: powerWithDeviceStatus("GNSSA_power_status", false)},
		}, nil
	case "s-007", "s007":
		return []scenarioStep{
			{Name: "aoc_counter_seed", Payload: attitudeOrbitCounterPayload(nil)},
			{Name: "gyro_no_telemetry_and_error_counter_increase_rp024", Payload: attitudeOrbitCounterPayload(map[string]int{
				"Gyroscope_No_telemetry_count": 1,
				"TMEZD01021_CheckErrorCount":   1,
			})},
			{Name: "gyroscope_power_status_off_for_recheck", Payload: powerWithDeviceStatus("Gyroscope_power_status", false)},
		}, nil
	case "s-008", "s008":
		return []scenarioStep{
			{Name: "aoc_counter_seed", Payload: attitudeOrbitCounterPayload(nil)},
			{Name: "mems_no_telemetry_and_error_counter_increase_rp025", Payload: attitudeOrbitCounterPayload(map[string]int{
				"MEMS_No_telemetry_count":    1,
				"TMEZD01025_CheckErrorCount": 1,
			})},
			{Name: "mems_power_status_off_for_recheck", Payload: powerWithDeviceStatus("MEMS_power_status", false)},
		}, nil
	case "s-009", "s009":
		return []scenarioStep{
			{Name: "aoc_counter_seed", Payload: attitudeOrbitCounterPayload(nil)},
			{Name: "startracker_no_telemetry_and_error_counter_increase_rp026", Payload: attitudeOrbitCounterPayload(map[string]int{
				"StarTracker1_No_telemetry_count": 1,
				"StarTracker2_No_telemetry_count": 1,
				"TMEZD01033_CheckErrorCount":      1,
			})},
			{Name: "startracker_power_status_off_for_recheck", Payload: powerWithDeviceStatus("StarTracker1_power_status", false)},
		}, nil
	case "s-010", "s010":
		return []scenarioStep{
			{Name: "momentum_power_status_off", Payload: powerWithMomentumStatus(false), RepeatCycle: true},
			{Name: "momentum_speed_fault_rp029", Payload: momentumSpeedFaultPayload(), RepeatCycle: true},
		}, nil
	default:
		return nil, fmt.Errorf("unknown scenario %q; run with -list", name)
	}
}

func materializePayload(step scenarioStep, repeatIndex uint64) payload {
	body := clonePayload(step.Payload)
	if repeatIndex == 0 {
		return body
	}
	for _, key := range step.RepeatIncrementKeys {
		if value, ok := body.Values[key]; ok {
			body.Values[key] = incrementNumeric(value, repeatIndex)
		}
	}
	return body
}

func clonePayload(in payload) payload {
	out := payload{
		Component: in.Component,
		Timestamp: in.Timestamp,
		Values:    make(map[string]interface{}, len(in.Values)),
	}
	for key, value := range in.Values {
		out.Values[key] = value
	}
	return out
}

func incrementNumeric(value interface{}, delta uint64) interface{} {
	switch v := value.(type) {
	case uint:
		return v + uint(delta)
	case uint8:
		return v + uint8(delta)
	case uint16:
		return v + uint16(delta)
	case uint32:
		return v + uint32(delta)
	case uint64:
		return v + delta
	case int:
		return v + int(delta)
	case int8:
		return v + int8(delta)
	case int16:
		return v + int16(delta)
	case int32:
		return v + int32(delta)
	case int64:
		return v + int64(delta)
	case float32:
		return v + float32(delta)
	case float64:
		return v + float64(delta)
	default:
		return value
	}
}

func normalPowerPayload() payload {
	return payload{
		Component: "power",
		Values: map[string]interface{}{
			"TMEZD01095cjb_BatteryVoltage":    25.0,
			"TMEZD01096cjb_BusVoltage":        25.0,
			"TMEZD01011cjb_CPUVoltage":        3.3,
			"TMEZD01100cjb_ThermalRefVoltage": 5.0,
			"TMEZD01247_LoadCurrent":          1.0,
			"Communication_power_status":      0,
			"GNSSA_power_status":              0,
			"GNSSB_power_status":              0,
			"Gyroscope_power_status":          0,
			"MEMS_power_status":               0,
			"StarTrackerl_power_status":       0,
			"StarTracker1_power_status":       0,
			"StarTracker2_power_status":       0,
			"MomentumWheel_power_status":      0,
		},
	}
}

func powerBatteryFaultPayload() payload {
	p := normalPowerPayload()
	p.Values["TMEZD01095cjb_BatteryVoltage"] = 18.5
	p.Values["TMEZD01096cjb_BusVoltage"] = 18.0
	return p
}

func powerADFaultPayload() payload {
	p := powerBatteryFaultPayload()
	p.Values["TMEZD01011cjb_CPUVoltage"] = 2.4
	return p
}

func powerThermalRefFaultPayload() payload {
	p := normalPowerPayload()
	p.Values["TMEZD01100cjb_ThermalRefVoltage"] = 3.8
	return p
}

func powerLoadCurrentFaultPayload() payload {
	p := normalPowerPayload()
	p.Values["TMEZD01247_LoadCurrent"] = 0.0
	return p
}

func powerWithMomentumStatus(on bool) payload {
	p := normalPowerPayload()
	if on {
		p.Values["MomentumWheel_power_status"] = 1
	} else {
		p.Values["MomentumWheel_power_status"] = 0
	}
	return p
}

func powerWithCommunicationStatus(on bool) payload {
	p := normalPowerPayload()
	if on {
		p.Values["Communication_power_status"] = 1
	} else {
		p.Values["Communication_power_status"] = 0
	}
	return p
}

func powerWithDeviceStatus(metricName string, on bool) payload {
	p := normalPowerPayload()
	if on {
		p.Values[metricName] = 1
	} else {
		p.Values[metricName] = 0
	}
	return p
}

func normalThermalPayload() payload {
	values := map[string]interface{}{
		"TMEZD01084_BatteryTemp1":   20.0,
		"TMEZD01085_BatteryTemp2":   20.0,
		"PlatformThermalTemp":       20.0,
		"BatteryThermalTemp":        20.0,
		"TankThermalTemp":           20.0,
		"TMEZD01121_PlatformHeater": false,
		"TMEZD01254_BatteryHeater":  false,
		"TMEZD01115_TankHeater":     false,
	}
	for i := 0; i < 10; i++ {
		values[fmt.Sprintf("TMEZD%05dcjb_ThermalTemp", 1066+i)] = 20.0
	}
	return payload{Component: "thermal", Values: values}
}

func thermalTemperatureFaultPayload() payload {
	p := normalThermalPayload()
	p.Values["TMEZD01066cjb_ThermalTemp"] = 65.0
	return p
}

func thermalHeaterFaultPayload(which string) payload {
	p := normalThermalPayload()
	switch strings.ToLower(which) {
	case "platform":
		p.Values["PlatformHeatingSwitch_ExpectedState"] = 1
		p.Values["TMEZD01121_PlatformHeater"] = 0
	case "battery":
		p.Values["BatteryHeatingSwitch_ExpectedState"] = 1
		p.Values["TMEZD01254_BatteryHeater"] = 0
	case "tank":
		p.Values["TankHeatingSwitch_ExpectedState"] = 1
		p.Values["TMEZD01115_TankHeater"] = 0
	}
	return p
}

func momentumSpeedFaultPayload() payload {
	return payload{
		Component: "momentum_wheel",
		Values: map[string]interface{}{
			"SendCmd_K53029":                   1,
			"TMEGNC2029_WheelSpeedX":                      125,
			"TMEGNC2030_WheelSpeedY":                      100,
			"TMEGNC2031_WheelSpeedZ":                      100,
			"MomentumWheel_No_telemetry_count": 0,
			"TMEZD01013_CheckErrorCount":       0,
			"TMEZD01014_FrameHeaderErrorCount": 0,
			"TMEZD01015_FrameLengthErrorCount": 0,
			"TMEZD01016_ResetCount":            0,
		},
	}
}

func momentumTelemetryPayload(noTelemetry, checkErr, headerErr, lengthErr, reset uint32) payload {
	return payload{
		Component: "momentum_wheel",
		Values: map[string]interface{}{
			"SendCmd_K53029":                   0,
			"TMEGNC2029_WheelSpeedX":                      100,
			"TMEGNC2030_WheelSpeedY":                      100,
			"TMEGNC2031_WheelSpeedZ":                      100,
			"MomentumWheel_No_telemetry_count": noTelemetry,
			"TMEZD01013_CheckErrorCount":       checkErr,
			"TMEZD01014_FrameHeaderErrorCount": headerErr,
			"TMEZD01015_FrameLengthErrorCount": lengthErr,
			"TMEZD01016_ResetCount":            reset,
		},
	}
}

func commInstructionCountPayload(count uint32) payload {
	return payload{
		Component: "comm",
		Values: map[string]interface{}{
			"TMEZD01004cjb_InstructionCount":           count,
			"O1_ReceiveDeviceResponseCount":            count,
			"O1_ReceiveTelemetryResponseCount":         count,
			"O1_ReceiveRemoteControlResponseCount":     count,
			"TMEZD01150_ReceiveCTACount":               count,
			"Com_SoftwareRecInstructionCount":          count,
			"Com_CorrectRecInstructionCount":           count,
			"Com_CommandSeriaPortCount":                count,
			"TMEZD01046_CheckErrorCount":               0,
			"TMEZD01047_FrameHeaderErrorCount":         0,
			"TMEZD01048_FrameLengthErrorCount":         0,
			"TMEZD01052_ResetCount":                    0,
			"Com_No_telemetry_count":                   0,
			"TMEZD01155_SwitchState":                   1,
			"TMEZD01167_TelemetryEncryptStatus":        1,
			"TMEZD01168_TelemetryEncryptStatus":        1,
			"TMEZD01145_SNR":                           40,
			"TMEZD01147_ReceiveRSSI":                   40,
			"Communication_Telemetry_ExpectedState":    1,
			"Communicator_RemoteControl_ExpectedState": 1,
		},
	}
}

func commRecoveredValues(count uint32) map[string]interface{} {
	values := commInstructionCountPayload(count).Values
	values["TMEZD01046_CheckErrorCount"] = uint16(0)
	values["TMEZD01047_FrameHeaderErrorCount"] = uint16(0)
	values["TMEZD01048_FrameLengthErrorCount"] = uint16(0)
	values["TMEZD01052_ResetCount"] = uint16(0)
	values["Com_No_telemetry_count"] = uint32(0)
	values["TMEZD01145_SNR"] = uint8(40)
	values["TMEZD01147_ReceiveRSSI"] = int16(40)
	return values
}

func commNormalCounterKeys() []string {
	return []string{
		"TMEZD01004cjb_InstructionCount",
		"O1_ReceiveDeviceResponseCount",
		"O1_ReceiveTelemetryResponseCount",
		"O1_ReceiveRemoteControlResponseCount",
		"TMEZD01150_ReceiveCTACount",
		"Com_SoftwareRecInstructionCount",
		"Com_CorrectRecInstructionCount",
		"Com_CommandSeriaPortCount",
	}
}

func commReceiveCmdStalledPayload(receiveCmd, normalCount uint32) payload {
	p := commInstructionCountPayload(normalCount)
	p.Values["TMEZD01004cjb_InstructionCount"] = receiveCmd
	return p
}

func commTelemetryFaultRepeatCounterKeys() []string {
	return append(commNormalCounterKeys(),
		"Com_No_telemetry_count",
		"TMEZD01046_CheckErrorCount",
	)
}

func commRFLinkRepeatCounterKeys() []string {
	return []string{
		"TMEZD01004cjb_InstructionCount",
		"O1_ReceiveDeviceResponseCount",
		"O1_ReceiveTelemetryResponseCount",
		"O1_ReceiveRemoteControlResponseCount",
		"TMEZD01150_ReceiveCTACount",
	}
}

func commFaultCounterPayload(receiveCmd, noTelemetry uint32, checkErr, headerErr, lengthErr, reset uint16) payload {
	p := commInstructionCountPayload(receiveCmd)
	p.Values["Com_No_telemetry_count"] = noTelemetry
	p.Values["TMEZD01046_CheckErrorCount"] = checkErr
	p.Values["TMEZD01047_FrameHeaderErrorCount"] = headerErr
	p.Values["TMEZD01048_FrameLengthErrorCount"] = lengthErr
	p.Values["TMEZD01052_ResetCount"] = reset
	return p
}

func commSwitchStateFaultPayload(which string) payload {
	p := commInstructionCountPayload(10)
	switch strings.ToLower(which) {
	case "transmit":
		p.Values["transmission_channel_ExpectedState"] = 1
		p.Values["TMEZD01155_SwitchState"] = 0
	case "telemetry_encrypt":
		p.Values["Communication_Telemetry_ExpectedState"] = 1
		p.Values["TMEZD01167_TelemetryEncryptStatus"] = 0
	case "remote_encrypt":
		p.Values["Communicator_RemoteControl_ExpectedState"] = 1
		p.Values["TMEZD01168_TelemetryEncryptStatus"] = 0
	}
	return p
}

func commRFLinkPayload(baseCount, softwareRec, correctRec, serialPort uint32, snr uint8) payload {
	p := commInstructionCountPayload(baseCount)
	p.Values["Com_SoftwareRecInstructionCount"] = softwareRec
	p.Values["Com_CorrectRecInstructionCount"] = correctRec
	p.Values["Com_CommandSeriaPortCount"] = serialPort
	p.Values["TMEZD01145_SNR"] = snr
	return p
}

func attitudeOrbitCounterPayload(overrides map[string]int) payload {
	keys := []string{
		"GNSS_No_telemetry_count",
		"TMEZD01041_CheckErrorCount",
		"TMEZD01042_FrameHeaderErrorCount",
		"TMEZD01043_FrameLengthErrorCount",
		"TMEZD01044_ResetCount",
		"Gyroscope_No_telemetry_count",
		"TMEZD01021_CheckErrorCount",
		"TMEZD01022_FrameHeaderErrorCount",
		"TMEZD01023_FrameLengthErrorCount",
		"TMEZD01024_ResetCount",
		"MEMS_No_telemetry_count",
		"TMEZD01025_CheckErrorCount",
		"TMEZD01026_FrameHeaderErrorCount",
		"TMEZD01027_FrameLengthErrorCount",
		"TMEZD01028_ResetCount",
		"StarTrackerl_No_telemetry_count",
		"StarTracker1_No_telemetry_count",
		"StarTracker2_No_telemetry_count",
		"TMEZD01033_CheckErrorCount",
		"TMEZD01034_FrameHeaderErrorCount",
		"TMEZD01035_FrameLengthErrorCount",
		"TMEZD01036_ResetCount",
		"TMEZD01037_CheckErrorCount",
		"TMEZD01038_FrameHeaderErrorCount",
		"TMEZD01039_FrameLengthErrorCount",
		"TMEZD01040_ResetCount",
	}
	values := make(map[string]interface{}, len(keys))
	for _, key := range keys {
		values[key] = 0
	}
	for key, value := range overrides {
		values[key] = value
	}
	return payload{Component: "attitude_orbit_control", Values: values}
}
