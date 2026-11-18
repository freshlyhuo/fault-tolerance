package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/acoinfo/vsoa/protocol"
)

func TestRepairFeedbackAppliesOnNextPowerSamplingCycleAfterK50004(t *testing.T) {
	runtime := newSimulationRuntime()
	runtime.rememberPayload(powerWithCommunicationStatus(true))

	resp := runtime.applyRepairInstruction("K50004")
	if !resp.OK || !resp.Applied {
		t.Fatalf("feedback should be applied: %#v", resp)
	}

	if _, _, ok := runtime.popPayload(); ok {
		t.Fatal("repair feedback should not publish immediately")
	}

	body, stepName, ok := runtime.nextPayloadForComponent("power", 0, nil, true)
	if !ok {
		t.Fatal("expected next power sampling payload")
	}
	if stepName != "steady_power" {
		t.Fatalf("step mismatch: %s", stepName)
	}
	if body.Component != "power" {
		t.Fatalf("feedback should publish power payload: %s", body.Component)
	}
	if got := body.Values["Communication_power_status"]; got != 0 {
		t.Fatalf("Communication_power_status should be off after K50004: got=%#v", got)
	}

	regular := powerWithCommunicationStatus(true)
	runtime.applyOverlays(&regular)
	if got := regular.Values["Communication_power_status"]; got != 0 {
		t.Fatalf("overlay should keep Communication_power_status off: got=%#v", got)
	}
}

func TestRepairFeedbackRPCAcceptsCommandName(t *testing.T) {
	runtime := newSimulationRuntime()
	reqBody, err := json.Marshal(map[string]string{"command_name": "K51008"})
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	req := protocol.NewMessage()
	req.Param = reqBody

	resp := runtime.handleRepairFeedback(req)
	if !resp.OK || !resp.Applied {
		t.Fatalf("feedback should be applied: %#v", resp)
	}
	if _, _, ok := runtime.popPayload(); ok {
		t.Fatal("repair feedback should not publish immediately")
	}
	body, _, ok := runtime.nextPayloadForComponent("power", 0, nil, true)
	if !ok {
		t.Fatal("expected next power sampling payload")
	}
	if got := body.Values["MomentumWheel_power_status"]; got != 0 {
		t.Fatalf("MomentumWheel_power_status should be off after K51008: got=%#v", got)
	}
}

func TestRepairFeedbackAppliesVoltageRecoveryAfterK50032(t *testing.T) {
	runtime := newSimulationRuntime()
	runtime.rememberPayload(powerBatteryFaultPayload())

	resp := runtime.applyRepairInstruction("K50032")
	if !resp.OK || !resp.Applied {
		t.Fatalf("feedback should be applied: %#v", resp)
	}

	body, stepName, ok := runtime.nextPayloadForComponent("power", 0, nil, true)
	if !ok {
		t.Fatal("expected next power sampling payload")
	}
	if stepName != "steady_power" {
		t.Fatalf("step mismatch: %s", stepName)
	}
	if got := body.Values["TMEZD01095cjb_BatteryVoltage"]; got != 25.0 {
		t.Fatalf("battery voltage should recover after K50032: got=%#v", got)
	}
	if got := body.Values["TMEZD01096cjb_BusVoltage"]; got != 25.0 {
		t.Fatalf("bus voltage should recover after K50032: got=%#v", got)
	}
}

func TestRepairFeedbackK50166RecoversADRelatedTelemetry(t *testing.T) {
	runtime := newSimulationRuntime()
	runtime.rememberPayload(powerADFaultPayload())
	runtime.rememberPayload(thermalTemperatureFaultPayload())

	resp := runtime.applyRepairInstruction("K50166")
	if !resp.OK || !resp.Applied {
		t.Fatalf("feedback should be applied: %#v", resp)
	}

	power, _, ok := runtime.nextPayloadForComponent("power", 0, nil, true)
	if !ok {
		t.Fatal("expected next power sampling payload")
	}
	if got := power.Values["TMEZD01011cjb_CPUVoltage"]; got != 3.3 {
		t.Fatalf("CPU voltage should recover after K50166: got=%#v", got)
	}
	if got := power.Values["TMEZD01095cjb_BatteryVoltage"]; got != 25.0 {
		t.Fatalf("battery voltage should recover after K50166: got=%#v", got)
	}

	thermal, _, ok := runtime.nextPayloadForComponent("thermal", 0, nil, true)
	if !ok {
		t.Fatal("expected next thermal sampling payload")
	}
	if got := thermal.Values["TMEZD01066cjb_ThermalTemp"]; got != 20.0 {
		t.Fatalf("thermal telemetry should recover after K50166: got=%#v", got)
	}
}

func TestRepairFeedbackK50003AlsoRecoversCommTelemetryFaults(t *testing.T) {
	runtime := newSimulationRuntime()
	runtime.rememberPayload(commFaultCounterPayload(11, 1, 1, 0, 0, 0))

	resp := runtime.applyRepairInstruction("K50003")
	if !resp.OK || !resp.Applied {
		t.Fatalf("feedback should be applied: %#v", resp)
	}

	comm, _, ok := runtime.nextPayloadForComponent("comm", 0, nil, true)
	if !ok {
		t.Fatal("expected next comm sampling payload")
	}
	if got := comm.Values["Com_No_telemetry_count"]; got != uint32(0) {
		t.Fatalf("no telemetry count should recover after K50003: got=%#v", got)
	}
	if got := comm.Values["TMEZD01046_CheckErrorCount"]; got != uint16(0) {
		t.Fatalf("check error count should recover after K50003: got=%#v", got)
	}
	if got := comm.Values["TMEZD01004cjb_InstructionCount"]; got != uint32(13) {
		t.Fatalf("normal comm counters should advance after K50003: got=%#v", got)
	}
}

func TestRepairFeedbackK50003DoesNotFreezeCommNormalCounters(t *testing.T) {
	runtime := newSimulationRuntime()
	resp := runtime.applyRepairInstruction("K50003")
	if !resp.OK || !resp.Applied {
		t.Fatalf("feedback should be applied: %#v", resp)
	}

	first := commFaultCounterPayload(12, 2, 2, 0, 0, 0)
	runtime.applyOverlays(&first)
	second := commFaultCounterPayload(12, 2, 2, 0, 0, 0)
	runtime.applyOverlays(&second)

	if got := first.Values["Com_No_telemetry_count"]; got != uint32(0) {
		t.Fatalf("first no telemetry count should stay recovered: got=%#v", got)
	}
	if got := second.Values["Com_No_telemetry_count"]; got != uint32(0) {
		t.Fatalf("second no telemetry count should stay recovered: got=%#v", got)
	}
	if got := first.Values["TMEZD01046_CheckErrorCount"]; got != uint16(0) {
		t.Fatalf("first check error count should stay recovered: got=%#v", got)
	}
	if got := second.Values["TMEZD01046_CheckErrorCount"]; got != uint16(0) {
		t.Fatalf("second check error count should stay recovered: got=%#v", got)
	}
	if got := first.Values["TMEZD01004cjb_InstructionCount"]; got != uint32(13) {
		t.Fatalf("first normal counter should advance: got=%#v", got)
	}
	if got := second.Values["TMEZD01004cjb_InstructionCount"]; got != uint32(14) {
		t.Fatalf("second normal counter should keep advancing: got=%#v", got)
	}
	if got := second.Values["O1_ReceiveDeviceResponseCount"]; got != uint32(14) {
		t.Fatalf("O1 response counter should keep advancing: got=%#v", got)
	}
}

func TestRepairFeedbackHeaterCommandsRecoverThermalSwitches(t *testing.T) {
	cases := []struct {
		instruction string
		metric      string
	}{
		{instruction: "K50011", metric: "TMEZD01121_PlatformHeater"},
		{instruction: "K50132", metric: "TMEZD01254_BatteryHeater"},
		{instruction: "K50005", metric: "TMEZD01115_TankHeater"},
	}

	for _, tc := range cases {
		runtime := newSimulationRuntime()
		runtime.rememberPayload(thermalHeaterFaultPayload("platform"))

		resp := runtime.applyRepairInstruction(tc.instruction)
		if !resp.OK || !resp.Applied {
			t.Fatalf("%s feedback should be applied: %#v", tc.instruction, resp)
		}

		thermal, _, ok := runtime.nextPayloadForComponent("thermal", 0, nil, true)
		if !ok {
			t.Fatalf("%s expected next thermal sampling payload", tc.instruction)
		}
		if got := thermal.Values[tc.metric]; got != true {
			t.Fatalf("%s should set %s true: got=%#v", tc.instruction, tc.metric, got)
		}
	}
}

func TestRepairFeedbackK500037RecoversCANNoResponse(t *testing.T) {
	runtime := newSimulationRuntime()
	runtime.rememberPayload(commInstructionCountPayload(10))

	resp := runtime.applyRepairInstruction("K500037")
	if !resp.OK || !resp.Applied {
		t.Fatalf("feedback should be applied: %#v", resp)
	}

	comm, _, ok := runtime.nextPayloadForComponent("comm", 0, nil, true)
	if !ok {
		t.Fatal("expected next comm sampling payload")
	}
	for _, key := range []string{
		"O1_ReceiveDeviceResponseCount",
		"O1_ReceiveTelemetryResponseCount",
		"O1_ReceiveRemoteControlResponseCount",
	} {
		if got := comm.Values[key]; got != uint32(12) {
			t.Fatalf("%s should advance after K500037: got=%#v", key, got)
		}
	}
}

func TestRepairFeedbackK55502RecoversRFLink(t *testing.T) {
	runtime := newSimulationRuntime()
	runtime.rememberPayload(commRFLinkPayload(11, 10, 10, 10, 200))

	resp := runtime.applyRepairInstruction("K55502")
	if !resp.OK || !resp.Applied {
		t.Fatalf("feedback should be applied: %#v", resp)
	}

	comm, _, ok := runtime.nextPayloadForComponent("comm", 0, nil, true)
	if !ok {
		t.Fatal("expected next comm sampling payload")
	}
	if got := comm.Values["TMEZD01145_SNR"]; got != uint8(40) {
		t.Fatalf("SNR should recover after K55502: got=%#v", got)
	}
	if got := comm.Values["Com_SoftwareRecInstructionCount"]; got != uint32(13) {
		t.Fatalf("software receive count should advance after K55502: got=%#v", got)
	}
}

func TestRepairFeedbackK51007RecoversMomentumTelemetry(t *testing.T) {
	runtime := newSimulationRuntime()
	runtime.rememberPayload(momentumTelemetryPayload(1, 1, 1, 1, 1))

	resp := runtime.applyRepairInstruction("K51007")
	if !resp.OK || !resp.Applied {
		t.Fatalf("feedback should be applied: %#v", resp)
	}

	momentum, _, ok := runtime.nextPayloadForComponent("momentum_wheel", 0, nil, true)
	if !ok {
		t.Fatal("expected next momentum sampling payload")
	}
	if got := momentum.Values["MomentumWheel_No_telemetry_count"]; got != uint32(0) {
		t.Fatalf("momentum no telemetry count should recover after K51007: got=%#v", got)
	}
	if got := momentum.Values["TMEZD01013_CheckErrorCount"]; got != uint32(0) {
		t.Fatalf("momentum check error count should recover after K51007: got=%#v", got)
	}
}

func TestParseSamplingPeriodsFromMarkdown(t *testing.T) {
	periods := parseSamplingPeriods(`
| 分系统 | 采样周期 |
| power | 1s |
| 通信 | 500ms |
| 动量轮 | 2秒 |
`)
	if got := periods["power"]; got.String() != "1s" {
		t.Fatalf("power period mismatch: %s", got)
	}
	if got := periods["comm"]; got.String() != "500ms" {
		t.Fatalf("comm period mismatch: %s", got)
	}
	if got := periods["momentum_wheel"]; got.String() != "2s" {
		t.Fatalf("momentum period mismatch: %s", got)
	}
}

func TestParseSamplingPeriodsFromMetricListUsesFastestComponentMetric(t *testing.T) {
	periods := parseSamplingPeriods(`
Com_No_telemetry_count	无	1min
Communication_Telemetry_ExpectedState	无	1s
MomentumWheel_No_telemetry_count	无	1min
TMEGNC2029_WheelSpeedX	rpm	1s
TMEZD01066-TMEZD01075_ThermalTemps	℃	15s
TMEZD01121_PlatformHeater	无	1s
`)
	if got := periods["comm"]; got != time.Second {
		t.Fatalf("comm period mismatch: %s", got)
	}
	if got := periods["momentum_wheel"]; got != time.Second {
		t.Fatalf("momentum period mismatch: %s", got)
	}
	if got := periods["thermal"]; got != time.Second {
		t.Fatalf("thermal period mismatch: %s", got)
	}
}

func TestSamplingOmitsLongPeriodMetricUntilItsOwnPeriod(t *testing.T) {
	runtime := newSimulationRuntime()
	schedule := samplingSchedule{
		Periods: map[string]time.Duration{"comm": time.Second},
		MetricPeriods: map[string]map[string]time.Duration{
			"comm": {
				"Communication_Telemetry_ExpectedState": time.Second,
				"TMEZD01145_SNR":                        time.Minute,
			},
		},
	}

	first := payload{
		Component: "comm",
		Values: map[string]interface{}{
			"Communication_Telemetry_ExpectedState": 1,
			"TMEZD01145_SNR":                        uint8(40),
		},
	}
	out := runtime.samplePayload(first, schedule, time.Unix(0, 0), false)
	if got := out.Values["TMEZD01145_SNR"]; got != uint8(40) {
		t.Fatalf("first long metric sample mismatch: got=%#v", got)
	}

	second := payload{
		Component: "comm",
		Values: map[string]interface{}{
			"Communication_Telemetry_ExpectedState": 0,
			"TMEZD01145_SNR":                        uint8(41),
		},
	}
	out = runtime.samplePayload(second, schedule, time.Unix(1, 0), false)
	if got := out.Values["Communication_Telemetry_ExpectedState"]; got != 0 {
		t.Fatalf("short metric should update on next 1s cycle: got=%#v", got)
	}
	if _, exists := out.Values["TMEZD01145_SNR"]; exists {
		t.Fatal("long metric should be omitted before its own 1min cycle")
	}

	out = runtime.samplePayload(second, schedule, time.Unix(60, 0), false)
	if got := out.Values["TMEZD01145_SNR"]; got != uint8(41) {
		t.Fatalf("long metric should update at its own period: got=%#v", got)
	}
}

func TestCommCounterMetricsBypassLongSamplingPeriod(t *testing.T) {
	runtime := newSimulationRuntime()
	schedule := samplingSchedule{
		Periods: map[string]time.Duration{"comm": time.Second},
		MetricPeriods: map[string]map[string]time.Duration{
			"comm": {
				"Communication_Telemetry_ExpectedState": time.Second,
				"TMEZD01004cjb_InstructionCount":        time.Minute,
				"Com_CorrectRecInstructionCount":        time.Minute,
				"Com_No_telemetry_count":                time.Minute,
				"TMEZD01046_CheckErrorCount":            time.Minute,
			},
		},
	}

	first := commFaultCounterPayload(11, 1, 1, 0, 0, 0)
	out := runtime.samplePayload(first, schedule, time.Unix(0, 0), false)
	if got := out.Values["TMEZD01004cjb_InstructionCount"]; got != uint32(11) {
		t.Fatalf("first instruction count mismatch: got=%#v", got)
	}

	second := commFaultCounterPayload(12, 2, 2, 0, 0, 0)
	out = runtime.samplePayload(second, schedule, time.Unix(1, 0), false)
	for key, want := range map[string]interface{}{
		"TMEZD01004cjb_InstructionCount": uint32(12),
		"Com_CorrectRecInstructionCount": uint32(12),
		"Com_No_telemetry_count":         uint32(2),
		"TMEZD01046_CheckErrorCount":     uint16(2),
	} {
		if got := out.Values[key]; got != want {
			t.Fatalf("%s should bypass long sampling period: got=%#v want=%#v", key, got, want)
		}
	}
}

func TestCommWarmupPublishesFullIncreasingCounters(t *testing.T) {
	runtime := newSimulationRuntime()
	schedule := samplingSchedule{
		Periods: map[string]time.Duration{"comm": time.Second},
		MetricPeriods: map[string]map[string]time.Duration{
			"comm": {
				"Communication_Telemetry_ExpectedState": time.Second,
				"TMEZD01004cjb_InstructionCount":        time.Minute,
				"Com_CorrectRecInstructionCount":        time.Minute,
			},
		},
	}

	for seq, want := range []uint32{7, 8, 9} {
		body, stepName, ok := runtime.nextPayloadForComponent("comm", 3, nil, true)
		if !ok {
			t.Fatalf("warmup %d missing", seq+1)
		}
		if stepName != "warmup_normal_comm" {
			t.Fatalf("warmup step mismatch: %s", stepName)
		}
		out := runtime.samplePayload(body, schedule, time.Unix(int64(seq), 0), true)
		if got := out.Values["TMEZD01004cjb_InstructionCount"]; got != want {
			t.Fatalf("warmup %d instruction count mismatch: got=%#v want=%#v", seq+1, got, want)
		}
		if got := out.Values["Com_CorrectRecInstructionCount"]; got != want {
			t.Fatalf("warmup %d correct count mismatch: got=%#v want=%#v", seq+1, got, want)
		}
	}
}

func TestScenarioStepWaitsForMatchingComponentSamplingCycle(t *testing.T) {
	runtime := newSimulationRuntime()
	steps, err := scenarioSteps("s-010")
	if err != nil {
		t.Fatalf("scenarioSteps error: %v", err)
	}

	momentum, name, ok := runtime.nextPayloadForComponent("momentum_wheel", 0, steps, true)
	if !ok {
		t.Fatal("expected momentum payload")
	}
	if name != "steady_momentum_wheel" {
		t.Fatalf("momentum should stay steady until its step is sampled: %s", name)
	}
	if got := momentum.Values["TMEGNC2029_WheelSpeedX"]; got != 100 {
		t.Fatalf("momentum speed should be normal before matching step: got=%#v", got)
	}

	power, name, _ := runtime.nextPayloadForComponent("power", 0, steps, true)
	if name != "momentum_power_status_off" {
		t.Fatalf("first power step mismatch: %s", name)
	}
	if got := power.Values["MomentumWheel_power_status"]; got != 0 {
		t.Fatalf("momentum power status should be off: got=%#v", got)
	}
	momentum, name, _ = runtime.nextPayloadForComponent("momentum_wheel", 0, steps, true)
	if name != "momentum_speed_fault_rp029" {
		t.Fatalf("momentum fault step mismatch: %s", name)
	}
	if got := momentum.Values["TMEGNC2029_WheelSpeedX"]; got != 125 {
		t.Fatalf("momentum fault value mismatch: got=%#v", got)
	}
}

func TestActiveScenarioComponentsOnlyIncludesScenarioPayloads(t *testing.T) {
	steps, err := scenarioSteps("s-001")
	if err != nil {
		t.Fatalf("scenarioSteps error: %v", err)
	}
	schedule := samplingSchedule{
		Periods: map[string]time.Duration{
			"comm":  time.Second,
			"power": time.Second,
		},
	}

	components := activeScenarioComponents(schedule, steps)
	if len(components) != 1 || components[0] != "power" {
		t.Fatalf("s-001 should only publish power metrics, got %#v", components)
	}
}

func TestRequestedScenarioMatrix(t *testing.T) {
	tests := []struct {
		scenario      string
		stepCount     int
		lastComponent string
		check         func(t *testing.T, steps []scenarioStep)
	}{
		{
			scenario:      "s-001",
			stepCount:     1,
			lastComponent: "power",
			check: func(t *testing.T, steps []scenarioStep) {
				fault := materializePayload(steps[0], 0)
				if got := fault.Values["TMEZD01095cjb_BatteryVoltage"]; got != 18.5 {
					t.Fatalf("battery voltage mismatch: got=%#v", got)
				}
				if got := fault.Values["TMEZD01096cjb_BusVoltage"]; got != 18.0 {
					t.Fatalf("bus voltage mismatch: got=%#v", got)
				}
			},
		},
		{
			scenario:      "s-002",
			stepCount:     1,
			lastComponent: "power",
			check: func(t *testing.T, steps []scenarioStep) {
				fault := materializePayload(steps[0], 0)
				if got := fault.Values["TMEZD01011cjb_CPUVoltage"]; got != 2.4 {
					t.Fatalf("CPU voltage mismatch: got=%#v", got)
				}
			},
		},
		{
			scenario:      "s-003",
			stepCount:     1,
			lastComponent: "thermal",
			check: func(t *testing.T, steps []scenarioStep) {
				fault := materializePayload(steps[0], 0)
				if got := fault.Values["PlatformHeatingSwitch_ExpectedState"]; got != 1 {
					t.Fatalf("platform expected state mismatch: got=%#v", got)
				}
				if got := fault.Values["TMEZD01121_PlatformHeater"]; got != 0 {
					t.Fatalf("platform heater should be off: got=%#v", got)
				}
			},
		},
		{scenario: "s-004", stepCount: 2, lastComponent: "comm"},
		{scenario: "s-005", stepCount: 2, lastComponent: "comm"},
		{scenario: "s-006", stepCount: 3, lastComponent: "power"},
		{scenario: "s-007", stepCount: 3, lastComponent: "power"},
		{scenario: "s-008", stepCount: 3, lastComponent: "power"},
		{scenario: "s-009", stepCount: 3, lastComponent: "power"},
		{scenario: "s-010", stepCount: 2, lastComponent: "momentum_wheel"},
	}

	for _, tt := range tests {
		t.Run(tt.scenario, func(t *testing.T) {
			steps, err := scenarioSteps(tt.scenario)
			if err != nil {
				t.Fatalf("scenarioSteps error: %v", err)
			}
			if len(steps) != tt.stepCount {
				t.Fatalf("step count mismatch: got=%d want=%d", len(steps), tt.stepCount)
			}
			last := materializePayload(steps[len(steps)-1], 0)
			if last.Component != tt.lastComponent {
				t.Fatalf("last component mismatch: got=%s want=%s", last.Component, tt.lastComponent)
			}
			if tt.check != nil {
				tt.check(t, steps)
			}
		})
	}
}

func TestDeprecatedScenarioNamesAreRejected(t *testing.T) {
	for _, name := range []string{
		"power_dispatch",
		"comm_telemetry_fault",
		"gnss_telemetry_fault",
		"momentum_recheck_ok",
		"s-011",
		"s-012",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := scenarioSteps(name); err == nil {
				t.Fatalf("deprecated scenario %q should be rejected", name)
			}
		})
	}
}

func TestCanNoResponseScenarioKeepsCounterFixedOnRepeat(t *testing.T) {
	steps, err := scenarioSteps("s-004")
	if err != nil {
		t.Fatalf("scenarioSteps error: %v", err)
	}

	step, repeatIndex, ok := nextStep(3, 0, steps, true)
	if !ok {
		t.Fatal("repeat step missing")
	}
	repeated := materializePayload(step, repeatIndex)
	if got := repeated.Values["TMEZD01004cjb_InstructionCount"]; got != uint32(10) {
		t.Fatalf("noresponse count should stay fixed: got=%#v", got)
	}
}

func TestCommTelemetryFaultRepeatsNormalAndFaultCounters(t *testing.T) {
	steps, err := scenarioSteps("s-005")
	if err != nil {
		t.Fatalf("scenarioSteps error: %v", err)
	}
	if len(steps) != 2 {
		t.Fatalf("step count mismatch: got=%d want=2", len(steps))
	}

	fault := materializePayload(steps[1], 0)
	repeated := materializePayload(steps[1], 1)
	for _, key := range []string{
		"TMEZD01004cjb_InstructionCount",
		"O1_ReceiveDeviceResponseCount",
		"O1_ReceiveTelemetryResponseCount",
		"O1_ReceiveRemoteControlResponseCount",
		"TMEZD01150_ReceiveCTACount",
		"Com_SoftwareRecInstructionCount",
		"Com_CorrectRecInstructionCount",
		"Com_CommandSeriaPortCount",
	} {
		if got := fault.Values[key]; got != uint32(11) {
			t.Fatalf("fault %s mismatch: got=%#v", key, got)
		}
		if got := repeated.Values[key]; got != uint32(12) {
			t.Fatalf("repeated %s should increase: got=%#v", key, got)
		}
	}
	if got := repeated.Values["Com_No_telemetry_count"]; got != uint32(2) {
		t.Fatalf("repeated no telemetry count should increase: got=%#v", got)
	}
	if got := repeated.Values["TMEZD01046_CheckErrorCount"]; got != uint16(2) {
		t.Fatalf("repeated check error count should increase: got=%#v", got)
	}
	if got := repeated.Values["TMEZD01047_FrameHeaderErrorCount"]; got != uint16(0) {
		t.Fatalf("frame header error count should stay unchanged: got=%#v", got)
	}
}

func TestAOCTelemetryScenariosPublishPowerRecheckState(t *testing.T) {
	tests := []struct {
		scenario string
		metric   string
		counter  string
		errorKey string
	}{
		{scenario: "s-006", metric: "GNSSA_power_status", counter: "GNSS_No_telemetry_count", errorKey: "TMEZD01041_CheckErrorCount"},
		{scenario: "s-007", metric: "Gyroscope_power_status", counter: "Gyroscope_No_telemetry_count", errorKey: "TMEZD01021_CheckErrorCount"},
		{scenario: "s-008", metric: "MEMS_power_status", counter: "MEMS_No_telemetry_count", errorKey: "TMEZD01025_CheckErrorCount"},
		{scenario: "s-009", metric: "StarTracker1_power_status", counter: "StarTracker1_No_telemetry_count", errorKey: "TMEZD01033_CheckErrorCount"},
	}

	for _, tt := range tests {
		t.Run(tt.scenario, func(t *testing.T) {
			steps, err := scenarioSteps(tt.scenario)
			if err != nil {
				t.Fatalf("scenarioSteps error: %v", err)
			}
			if len(steps) != 3 {
				t.Fatalf("step count mismatch: got=%d want=3", len(steps))
			}

			fault := materializePayload(steps[1], 0)
			if tt.scenario == "s-009" && fault.Values["StarTracker2_No_telemetry_count"] != 1 {
				t.Fatal("s-009 must also inject startracker2 no-telemetry fault")
			}
			if got := fault.Values[tt.counter]; got != 1 {
				t.Fatalf("%s should increase target no telemetry count: got=%#v", tt.counter, got)
			}
			if got := fault.Values[tt.errorKey]; got != 1 {
				t.Fatalf("%s should increase target check error count: got=%#v", tt.errorKey, got)
			}
			for key, value := range fault.Values {
				if key == tt.counter || key == tt.errorKey || (tt.scenario == "s-009" && key == "StarTracker2_No_telemetry_count") {
					continue
				}
				if got := value; got != 0 {
					t.Fatalf("non-target AOC counter %s should stay normal: got=%#v", key, got)
				}
			}

			step, repeatIndex, ok := nextStep(3, 0, steps, true)
			if !ok {
				t.Fatal("power recheck step missing")
			}
			power := materializePayload(step, repeatIndex)
			if power.Component != "power" {
				t.Fatalf("third step should publish power status: %s", power.Component)
			}
			if got := power.Values[tt.metric]; got != 0 {
				t.Fatalf("%s should be off: got=%#v", tt.metric, got)
			}

			step, repeatIndex, ok = nextStep(4, 0, steps, true)
			if !ok {
				t.Fatal("repeated power recheck step missing")
			}
			repeated := materializePayload(step, repeatIndex)
			if repeated.Component != "power" {
				t.Fatalf("repeated step should keep publishing power status: %s", repeated.Component)
			}
			if got := repeated.Values[tt.metric]; got != 0 {
				t.Fatalf("repeated %s should stay off: got=%#v", tt.metric, got)
			}
		})
	}
}

func TestMomentumSpeedFaultRequiresK53029Command(t *testing.T) {
	fault := momentumSpeedFaultPayload()
	if got := fault.Values["SendCmd_K53029"]; got != 1 {
		t.Fatalf("momentum speed fault must publish SendCmd_K53029=1: got=%#v", got)
	}
	if got := fault.Values["TMEGNC2029_WheelSpeedX"]; got != 125 {
		t.Fatalf("momentum speed fault should publish abnormal X speed: got=%#v", got)
	}

	telemetry := momentumTelemetryPayload(1, 1, 1, 1, 1)
	if got := telemetry.Values["SendCmd_K53029"]; got != 0 {
		t.Fatalf("momentum telemetry payload must not trigger wheel speed comparison: got=%#v", got)
	}
	if got := telemetry.Values["TMEGNC2029_WheelSpeedX"]; got != 100 {
		t.Fatalf("momentum telemetry payload should keep normal X speed: got=%#v", got)
	}
}

func TestMomentumRecheckScenariosCyclePowerAndFaultFrames(t *testing.T) {
	steps, err := scenarioSteps("s-010")
	if err != nil {
		t.Fatalf("scenarioSteps error: %v", err)
	}
	if len(steps) != 2 {
		t.Fatalf("step count mismatch: got=%d want=2", len(steps))
	}

	step, repeatIndex, ok := nextStep(3, 0, steps, true)
	if !ok {
		t.Fatal("repeated power step missing")
	}
	power := materializePayload(step, repeatIndex)
	if power.Component != "power" {
		t.Fatalf("third step should cycle to power status: %s", power.Component)
	}
	if got := power.Values["MomentumWheel_power_status"]; got != 0 {
		t.Fatalf("momentum power status should stay off: got=%#v", got)
	}

	step, repeatIndex, ok = nextStep(4, 0, steps, true)
	if !ok {
		t.Fatal("repeated fault step missing")
	}
	fault := materializePayload(step, repeatIndex)
	if fault.Component != "momentum_wheel" {
		t.Fatalf("fourth step should cycle to momentum fault: %s", fault.Component)
	}
	if got := fault.Values["SendCmd_K53029"]; got != 1 {
		t.Fatalf("repeated fault should keep SendCmd_K53029=1: got=%#v", got)
	}
	for _, key := range []string{
		"MomentumWheel_No_telemetry_count",
		"TMEZD01013_CheckErrorCount",
		"TMEZD01014_FrameHeaderErrorCount",
		"TMEZD01015_FrameLengthErrorCount",
		"TMEZD01016_ResetCount",
	} {
		if got := fault.Values[key]; got != 0 {
			t.Fatalf("momentum telemetry error counter %s should stay normal: got=%#v", key, got)
		}
	}
}

func TestStarTrackerPowerCommandsControlBothDevices(t *testing.T) {
	for _, tc := range []struct {
		cmd  string
		want int
	}{{"K51005", 1}, {"K51006", 0}} {
		got := repairInstructionEffects[tc.cmd]
		for _, key := range []string{"StarTracker1_power_status", "StarTracker2_power_status"} {
			if got.Values[key] != tc.want {
				t.Fatalf("%s must set %s=%d: %#v", tc.cmd, key, tc.want, got.Values)
			}
		}
	}
}
