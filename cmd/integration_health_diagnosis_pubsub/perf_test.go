package main

import (
	"bytes"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	diagnosisModels "fault-diagnosis/pkg/models"
	recovery "fault-tolerance/fault-recovery/pkg/recovery"
)

func TestExpectationForRequestedScenarios(t *testing.T) {
	tests := []struct {
		scenario string
		trees    []string
		faults   []string
		plans    []string
	}{
		{scenario: "s-001", trees: []string{"TREE-003"}, faults: []string{"YW-RG-ZD-3"}, plans: []string{"RP-003"}},
		{scenario: "s-002", trees: []string{"TREE-003"}, faults: []string{"YW-RG-ZD-3"}, plans: []string{"RP-004"}},
		{scenario: "s-003", trees: []string{"TREE-005"}, faults: []string{"YW-RG-ZD-5"}, plans: []string{"RP-008"}},
		{scenario: "s-004", trees: []string{"TREE-002"}, faults: []string{"YW-RG-ZD-2"}, plans: []string{"RP-002"}},
		{scenario: "s-005", trees: []string{"TREE-012"}, faults: []string{"YW-O2-CS-2"}, plans: []string{"RP-015"}},
		{scenario: "s-006", trees: []string{"TREE-018"}, faults: []string{"YW-O2-CS-8"}, plans: []string{"RP-023"}},
		{scenario: "s-007", trees: []string{"TREE-020"}, faults: []string{"YW-O2-CS-10"}, plans: []string{"RP-024"}},
		{scenario: "s-008", trees: []string{"TREE-021"}, faults: []string{"YW-O2-CS-11"}, plans: []string{"RP-025"}},
		{scenario: "s-009", trees: []string{"TREE-023"}, faults: []string{"YW-O2-CS-13"}, plans: []string{"RP-026"}},
		{scenario: "s-010", trees: []string{"TREE-026"}, faults: []string{"YW-O2-CS-16"}, plans: []string{"RP-029"}},
	}

	for _, tt := range tests {
		t.Run(tt.scenario, func(t *testing.T) {
			expect := expectationForScenario(tt.scenario)
			if !reflect.DeepEqual(expect.trees, tt.trees) {
				t.Fatalf("trees mismatch: got=%v want=%v", expect.trees, tt.trees)
			}
			if !reflect.DeepEqual(expect.faults, tt.faults) {
				t.Fatalf("faults mismatch: got=%v want=%v", expect.faults, tt.faults)
			}
			if !reflect.DeepEqual(expect.plans, tt.plans) {
				t.Fatalf("plans mismatch: got=%v want=%v", expect.plans, tt.plans)
			}
		})
	}
}

func TestScenarioPerfTrackerUsesLatestTriggeredBasicEventAlertForP002(t *testing.T) {
	tracker := newScenarioPerfTracker("s-003")
	tracker.SetAlertByBasicEvent(map[string]string{
		"T4-EVT-001": "YW-thermal-TMEZD01066cjb_ThermalTemp",
		"T4-EVT-014": "YW-power-TMEZD01100cjb_ThermalRefVoltage",
	})

	tracker.ObserveAlert(&diagnosisModels.AlertEvent{
		AlertID:   "YW-thermal-TMEZD01066cjb_ThermalTemp",
		FaultCode: "YW-RG-ZD-4",
		Metadata:  map[string]interface{}{"health_alert_ms": int64(1000)},
	})
	tracker.ObserveAlert(&diagnosisModels.AlertEvent{
		AlertID:   "YW-power-TMEZD01100cjb_ThermalRefVoltage",
		FaultCode: "YW-RG-ZD-4",
		Metadata:  map[string]interface{}{"health_alert_ms": int64(3000)},
	})

	tracker.mu.Lock()
	got := tracker.triggerAlertMsLocked(&diagnosisModels.DiagnosisResult{
		BasicEvents: []string{"T4-EVT-001", "T4-EVT-014"},
	})
	tracker.mu.Unlock()

	if got != 3000 {
		t.Fatalf("trigger alert ms mismatch: got=%d want=3000", got)
	}
}

func TestScenarioPerfTrackerUsesTriggerAlertForP005(t *testing.T) {
	tracker := newScenarioPerfTracker("s-003")
	tracker.diagnosisTriggerAlertMs = 3000
	tracker.diagnosisResultMs = 3050
	tracker.recoveryPlanStartMs = 3060
	tracker.recoveryPlanFinishMs = 3100
	tracker.faultInjections = 1
	tracker.correctDiagnoses = 1

	out := captureStdout(t, tracker.PrintSummary)
	if !strings.Contains(out, "P-005 端到端故障修复时间: 100 ms") {
		t.Fatalf("P-005 should use trigger alert ms, output:\n%s", out)
	}
	if !strings.Contains(out, "[perf][e2e_recovery_time] scenario=s-003 duration_ms=100") {
		t.Fatalf("summary should include machine-readable e2e duration, output:\n%s", out)
	}
	if strings.Contains(out, "P-001") || strings.Contains(out, "P-002") || strings.Contains(out, "P-003") || strings.Contains(out, "P-004") {
		t.Fatalf("summary should only retain P-005 timing, output:\n%s", out)
	}
}

func TestScenarioPerfTrackerCountsUnexpectedDiagnosisButUsesExpectedP005(t *testing.T) {
	tracker := newScenarioPerfTracker("s-001")
	tracker.SetAlertByBasicEvent(map[string]string{
		"T2-EVT-001": "YW-comm-noresponse",
		"T3-EVT-001": "YW-power-TMEZD01095cjb_BatteryVoltage",
	})

	tracker.ObserveAlert(&diagnosisModels.AlertEvent{
		AlertID:   "YW-comm-noresponse",
		FaultCode: "YW-RG-ZD-2",
		Metadata:  map[string]interface{}{"health_alert_ms": int64(1000)},
	})
	tracker.ObserveDiagnosis(&diagnosisModels.DiagnosisResult{
		DiagnosisID: "DIAG-WRONG",
		FaultTreeID: "TREE-002",
		FaultCode:   "YW-RG-ZD-2",
		BasicEvents: []string{"T2-EVT-001"},
		Metadata:    map[string]interface{}{"primary_recovery_plan_id": "RP-002"},
	})
	tracker.ObserveRecoveryPlanFinish(recovery.RecoveryPlanEvent{
		PlanID:      "RP-002",
		FaultCode:   "YW-RG-ZD-2",
		Status:      recovery.ResultSuccess,
		TimestampMs: 2000,
	})

	tracker.ObserveAlert(&diagnosisModels.AlertEvent{
		AlertID:   "YW-power-TMEZD01095cjb_BatteryVoltage",
		FaultCode: "YW-RG-ZD-3",
		Metadata:  map[string]interface{}{"health_alert_ms": int64(3000)},
	})
	tracker.ObserveDiagnosis(&diagnosisModels.DiagnosisResult{
		DiagnosisID: "DIAG-EXPECTED",
		FaultTreeID: "TREE-003",
		FaultCode:   "YW-RG-ZD-3",
		BasicEvents: []string{"T3-EVT-001"},
		Metadata:    map[string]interface{}{"primary_recovery_plan_id": "RP-003"},
	})
	tracker.ObserveRecoveryPlanFinish(recovery.RecoveryPlanEvent{
		PlanID:      "RP-003",
		FaultCode:   "YW-RG-ZD-3",
		Status:      recovery.ResultSuccess,
		TimestampMs: 3500,
	})

	out := captureStdout(t, tracker.PrintSummary)
	if !strings.Contains(out, "P-005 端到端故障修复时间: 500 ms") {
		t.Fatalf("P-005 should use expected diagnosis only, output:\n%s", out)
	}
	if !strings.Contains(out, "诊断准确度: 1/2 (50.00%)") {
		t.Fatalf("summary should report diagnosis accuracy, output:\n%s", out)
	}
	if !strings.Contains(out, "[perf][diagnosis_accuracy] scenario=s-001 correct=1 total=2 accuracy=50.00") {
		t.Fatalf("summary should include machine-readable accuracy, output:\n%s", out)
	}
}

func TestScenarioPerfTrackerUsesRecoveryConfirmationForP005(t *testing.T) {
	tracker := newScenarioPerfTracker("s-001")
	tracker.SetAlertByBasicEvent(map[string]string{
		"T3-EVT-001": "YW-power-TMEZD01095cjb_BatteryVoltage",
	})

	tracker.ObserveAlert(&diagnosisModels.AlertEvent{
		AlertID:   "YW-power-TMEZD01095cjb_BatteryVoltage",
		FaultCode: "YW-RG-ZD-3",
		Metadata:  map[string]interface{}{"health_alert_ms": int64(3000)},
	})
	tracker.ObserveDiagnosis(&diagnosisModels.DiagnosisResult{
		DiagnosisID: "DIAG-FIRING",
		FaultTreeID: "TREE-003",
		FaultCode:   "YW-RG-ZD-3",
		BasicEvents: []string{"T3-EVT-001"},
		Metadata: map[string]interface{}{
			"primary_recovery_plan_id": "RP-003",
			"diagnosis_result_ms":      int64(3010),
		},
	})
	tracker.ObserveRecoveryPlanStart(recovery.RecoveryPlanEvent{
		PlanID:      "RP-003",
		FaultCode:   "YW-RG-ZD-3",
		TimestampMs: 3015,
	})
	tracker.ObserveRecoveryPlanFinish(recovery.RecoveryPlanEvent{
		PlanID:      "RP-003",
		FaultCode:   "YW-RG-ZD-3",
		Status:      recovery.ResultSuccess,
		TimestampMs: 3020,
	})
	tracker.ObserveDiagnosis(&diagnosisModels.DiagnosisResult{
		DiagnosisID: "DIAG-RESOLVED",
		FaultTreeID: "TREE-003",
		FaultCode:   "YW-RG-ZD-3",
		BasicEvents: []string{"T3-EVT-001"},
		Metadata: map[string]interface{}{
			"primary_recovery_plan_id": "RP-003",
			"diagnosis_result_ms":      int64(4050),
			"status":                   recovery.EventStatusResolved,
		},
	})

	out := captureStdout(t, tracker.PrintSummary)
	if !strings.Contains(out, "P-005 端到端故障修复时间: 1050 ms") {
		t.Fatalf("P-005 should use recovery confirmation, output:\n%s", out)
	}
	if !strings.Contains(out, "[perf][e2e_recovery_time] scenario=s-001 duration_ms=1050 status=CONFIRMED") {
		t.Fatalf("summary should report confirmed recovery duration, output:\n%s", out)
	}
	if !strings.Contains(out, "[perf][recovery_timeline] scenario=s-001 health_alert_ms=3000 diagnosis_trigger_alert_ms=3000 diagnosis_result_ms=3010 recovery_plan_start_ms=3015 recovery_plan_finish_ms=3020 recovery_confirm_ms=4050 recovery_end_ms=4050 recovery_end_source=recovery_confirm") {
		t.Fatalf("summary should include machine-readable timeline, output:\n%s", out)
	}
	if !strings.Contains(out, "[perf][recovery_phase] scenario=s-001 phase=alert_to_diagnosis from_ms=3000 to_ms=3010 duration_ms=10") {
		t.Fatalf("summary should include alert_to_diagnosis phase, output:\n%s", out)
	}
	if !strings.Contains(out, "[perf][recovery_phase] scenario=s-001 phase=plan_execution from_ms=3015 to_ms=3020 duration_ms=5") {
		t.Fatalf("summary should include plan_execution phase, output:\n%s", out)
	}
	if !strings.Contains(out, "[perf][recovery_phase] scenario=s-001 phase=plan_finish_to_confirm from_ms=3020 to_ms=4050 duration_ms=1030") {
		t.Fatalf("summary should include plan_finish_to_confirm phase, output:\n%s", out)
	}
	if !tracker.RecoveryConfirmed() {
		t.Fatal("tracker should report recovery confirmation")
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	original := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe failed: %v", err)
	}
	os.Stdout = w
	defer func() { os.Stdout = original }()

	fn()
	_ = w.Close()

	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatalf("copy stdout failed: %v", err)
	}
	return buf.String()
}
