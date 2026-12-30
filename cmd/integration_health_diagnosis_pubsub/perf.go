package main

import (
	"fmt"
	"strings"
	"sync"
	"time"

	diagnosisModels "fault-diagnosis/pkg/models"
	recovery "fault-tolerance/fault-recovery/pkg/recovery"
)

type scenarioExpectation struct {
	trees  []string
	faults []string
	plans  []string
}

type scenarioPerfTracker struct {
	mu                sync.Mutex
	scenario          string
	expect            scenarioExpectation
	alertByBasicEvent map[string]string
	alertTimes        map[string]int64

	healthAlertMs           int64
	diagnosisTriggerAlertMs int64
	diagnosisResultMs       int64
	recoveryPlanStartMs     int64
	recoveryPlanFinishMs    int64
	recoveryConfirmMs       int64

	faultInjections   int
	correctDiagnoses  int
	lastTree          string
	lastFault         string
	lastPlan          string
	lastRecoveryState string
}

func newScenarioPerfTracker(scenario string) *scenarioPerfTracker {
	normalized := normalizeScenarioName(scenario)
	return &scenarioPerfTracker{
		scenario:   normalized,
		expect:     expectationForScenario(normalized),
		alertTimes: make(map[string]int64),
	}
}

func (t *scenarioPerfTracker) SetAlertByBasicEvent(mapping map[string]string) {
	if t == nil {
		return
	}
	copied := make(map[string]string, len(mapping))
	for eventID, alertID := range mapping {
		copied[eventID] = alertID
	}
	t.mu.Lock()
	t.alertByBasicEvent = copied
	t.mu.Unlock()
}

func (t *scenarioPerfTracker) ObserveAlert(alert *diagnosisModels.AlertEvent) {
	if t == nil || alert == nil || alert.IsResolved() {
		return
	}
	tMs := metadataInt64(alert.Metadata, "health_alert_ms")
	if tMs == 0 {
		tMs = nowMs()
	}

	t.mu.Lock()
	if t.healthAlertMs == 0 {
		t.healthAlertMs = tMs
	}
	if _, ok := t.alertTimes[alert.AlertID]; !ok {
		t.alertTimes[alert.AlertID] = tMs
	}
	t.mu.Unlock()

	fmt.Printf("[perf][health_alert] trace=%s t_ms=%d alert=%s fault=%s\n", alert.AlertID, tMs, alert.AlertID, alert.FaultCode)
}

func (t *scenarioPerfTracker) ObserveDiagnosis(result *diagnosisModels.DiagnosisResult) {
	if t == nil || result == nil {
		return
	}

	status := diagnosisStatus(result)
	tMs := metadataInt64(result.Metadata, "diagnosis_result_ms")
	if tMs == 0 {
		tMs = nowMs()
	}
	planID := primaryRecoveryPlanID(result.Metadata)

	t.mu.Lock()
	matched := t.matchesExpectationLocked(result, planID)
	if status != recovery.EventStatusResolved {
		t.faultInjections++
		if matched {
			t.correctDiagnoses++
			if t.diagnosisResultMs == 0 {
				t.diagnosisResultMs = tMs
			}
			if t.diagnosisTriggerAlertMs == 0 {
				t.diagnosisTriggerAlertMs = t.triggerAlertMsLocked(result)
			}
		}
	} else if matched {
		t.recoveryConfirmMs = tMs
		t.lastRecoveryState = "CONFIRMED"
	}
	if matched || t.lastTree == "" {
		t.lastTree = result.FaultTreeID
		t.lastFault = result.FaultCode
		if planID != "" {
			t.lastPlan = planID
		}
	}
	t.mu.Unlock()

	fmt.Printf("[perf][diagnosis_result] trace=%s t_ms=%d tree=%s fault=%s plan=%s status=%s\n",
		result.DiagnosisID, tMs, result.FaultTreeID, result.FaultCode, planID, status)
}

func (t *scenarioPerfTracker) ObserveRecoveryPlanStart(event recovery.RecoveryPlanEvent) {
	if t == nil {
		return
	}

	t.mu.Lock()
	matched := t.recoveryEventMatchesExpectationLocked(event)
	if matched && t.recoveryPlanStartMs == 0 {
		t.recoveryPlanStartMs = event.TimestampMs
	}
	t.mu.Unlock()

	fmt.Printf("[perf][recovery_plan_start] trace=%s t_ms=%d plan=%s\n", event.TraceID, event.TimestampMs, event.PlanID)
}

func (t *scenarioPerfTracker) ObserveRecoveryPlanFinish(event recovery.RecoveryPlanEvent) {
	if t == nil {
		return
	}

	t.mu.Lock()
	matched := t.recoveryEventMatchesExpectationLocked(event)
	if matched {
		t.recoveryPlanFinishMs = event.TimestampMs
		if t.recoveryConfirmMs == 0 {
			t.lastRecoveryState = event.Status
		}
	}
	t.mu.Unlock()

	fmt.Printf("[perf][recovery_plan_finish] trace=%s t_ms=%d plan=%s status=%s error=%q\n",
		event.TraceID, event.TimestampMs, event.PlanID, event.Status, event.Error)
}

func (t *scenarioPerfTracker) RecoveryConfirmed() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.recoveryConfirmMs != 0
}

func (t *scenarioPerfTracker) PrintSummary() {
	if t == nil {
		return
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	recoveryEndMs := t.recoveryEndMsLocked()
	durationLabel := durationText(t.diagnosisTriggerAlertMs, recoveryEndMs)
	durationValue := "NA"
	if durationMs, ok := recoveryDurationMs(t.diagnosisTriggerAlertMs, recoveryEndMs); ok {
		durationValue = fmt.Sprintf("%d", durationMs)
	}
	accuracyLabel := "NA"
	accuracyValue := "NA"
	if t.faultInjections > 0 {
		accuracy := float64(t.correctDiagnoses) / float64(t.faultInjections) * 100
		accuracyLabel = fmt.Sprintf("%d/%d (%.2f%%)", t.correctDiagnoses, t.faultInjections, accuracy)
		accuracyValue = fmt.Sprintf("%.2f", accuracy)
	}

	fmt.Println("\n========== 场景级性能结果 ==========")
	if t.scenario != "" {
		fmt.Printf("场景: %s\n", t.scenario)
	}
	fmt.Printf("P-005 端到端故障修复时间: %s\n", durationLabel)
	fmt.Printf("[perf][e2e_recovery_time] scenario=%s duration_ms=%s status=%s\n", t.scenario, durationValue, t.lastRecoveryState)
	t.printTimelineLocked(recoveryEndMs)
	fmt.Printf("诊断准确度: %s\n", accuracyLabel)
	fmt.Printf("[perf][diagnosis_accuracy] scenario=%s correct=%d total=%d accuracy=%s\n",
		t.scenario, t.correctDiagnoses, t.faultInjections, accuracyValue)
	fmt.Printf("诊断结果: tree=%s fault=%s plan=%s recovery_status=%s\n", t.lastTree, t.lastFault, t.lastPlan, t.lastRecoveryState)
	fmt.Println("====================================")
}

func (t *scenarioPerfTracker) printTimelineLocked(recoveryEndMs int64) {
	recoveryEndSource := "none"
	if t.recoveryConfirmMs != 0 {
		recoveryEndSource = "recovery_confirm"
	} else if t.recoveryPlanFinishMs != 0 {
		recoveryEndSource = "recovery_plan_finish"
	}

	fmt.Println("阶段时间戳:")
	fmt.Printf("  health_alert_ms=%s\n", timestampText(t.healthAlertMs))
	fmt.Printf("  diagnosis_trigger_alert_ms=%s\n", timestampText(t.diagnosisTriggerAlertMs))
	fmt.Printf("  diagnosis_result_ms=%s\n", timestampText(t.diagnosisResultMs))
	fmt.Printf("  recovery_plan_start_ms=%s\n", timestampText(t.recoveryPlanStartMs))
	fmt.Printf("  recovery_plan_finish_ms=%s\n", timestampText(t.recoveryPlanFinishMs))
	fmt.Printf("  recovery_confirm_ms=%s\n", timestampText(t.recoveryConfirmMs))
	fmt.Printf("  recovery_end_ms=%s source=%s\n", timestampText(recoveryEndMs), recoveryEndSource)
	fmt.Printf("[perf][recovery_timeline] scenario=%s health_alert_ms=%s diagnosis_trigger_alert_ms=%s diagnosis_result_ms=%s recovery_plan_start_ms=%s recovery_plan_finish_ms=%s recovery_confirm_ms=%s recovery_end_ms=%s recovery_end_source=%s\n",
		t.scenario,
		timestampText(t.healthAlertMs),
		timestampText(t.diagnosisTriggerAlertMs),
		timestampText(t.diagnosisResultMs),
		timestampText(t.recoveryPlanStartMs),
		timestampText(t.recoveryPlanFinishMs),
		timestampText(t.recoveryConfirmMs),
		timestampText(recoveryEndMs),
		recoveryEndSource,
	)

	phases := []struct {
		name   string
		label  string
		fromMs int64
		toMs   int64
	}{
		{name: "alert_to_diagnosis", label: "告警到诊断", fromMs: t.diagnosisTriggerAlertMs, toMs: t.diagnosisResultMs},
		{name: "diagnosis_to_plan_start", label: "诊断到修复开始", fromMs: t.diagnosisResultMs, toMs: t.recoveryPlanStartMs},
		{name: "plan_execution", label: "修复执行", fromMs: t.recoveryPlanStartMs, toMs: t.recoveryPlanFinishMs},
		{name: "plan_finish_to_confirm", label: "修复完成到恢复确认", fromMs: t.recoveryPlanFinishMs, toMs: t.recoveryConfirmMs},
		{name: "alert_to_recovery_end", label: "告警到恢复结束", fromMs: t.diagnosisTriggerAlertMs, toMs: recoveryEndMs},
	}

	fmt.Println("阶段耗时:")
	for _, phase := range phases {
		duration := durationValueText(phase.fromMs, phase.toMs)
		fmt.Printf("  %s: from_ms=%s to_ms=%s duration_ms=%s\n",
			phase.label, timestampText(phase.fromMs), timestampText(phase.toMs), duration)
		fmt.Printf("[perf][recovery_phase] scenario=%s phase=%s from_ms=%s to_ms=%s duration_ms=%s\n",
			t.scenario, phase.name, timestampText(phase.fromMs), timestampText(phase.toMs), duration)
	}
}

func (t *scenarioPerfTracker) recoveryEndMsLocked() int64 {
	if t.recoveryConfirmMs != 0 {
		return t.recoveryConfirmMs
	}
	return t.recoveryPlanFinishMs
}

func (t *scenarioPerfTracker) triggerAlertMsLocked(result *diagnosisModels.DiagnosisResult) int64 {
	var latest int64
	for _, eventID := range result.BasicEvents {
		alertID := t.alertByBasicEvent[eventID]
		if alertID == "" {
			continue
		}
		if tMs := t.alertTimes[alertID]; tMs > latest {
			latest = tMs
		}
	}
	if latest != 0 {
		return latest
	}
	return t.healthAlertMs
}

func (t *scenarioPerfTracker) matchesExpectationLocked(result *diagnosisModels.DiagnosisResult, planID string) bool {
	if len(t.expect.trees) == 0 && len(t.expect.faults) == 0 && len(t.expect.plans) == 0 {
		return true
	}
	return containsString(t.expect.trees, result.FaultTreeID) &&
		containsString(t.expect.faults, result.FaultCode) &&
		containsString(t.expect.plans, planID)
}

func (t *scenarioPerfTracker) recoveryEventMatchesExpectationLocked(event recovery.RecoveryPlanEvent) bool {
	if len(t.expect.faults) == 0 && len(t.expect.plans) == 0 {
		return true
	}
	return containsString(t.expect.faults, event.FaultCode) &&
		containsString(t.expect.plans, event.PlanID)
}

func expectationForScenario(scenario string) scenarioExpectation {
	switch scenario {
	case "s-001":
		return scenarioExpectation{trees: []string{"TREE-003"}, faults: []string{"YW-RG-ZD-3"}, plans: []string{"RP-003"}}
	case "s-002":
		return scenarioExpectation{trees: []string{"TREE-003"}, faults: []string{"YW-RG-ZD-3"}, plans: []string{"RP-004"}}
	case "s-003":
		return scenarioExpectation{trees: []string{"TREE-005"}, faults: []string{"YW-RG-ZD-5"}, plans: []string{"RP-008"}}
	case "s-004":
		return scenarioExpectation{trees: []string{"TREE-002"}, faults: []string{"YW-RG-ZD-2"}, plans: []string{"RP-002"}}
	case "s-005":
		return scenarioExpectation{trees: []string{"TREE-012"}, faults: []string{"YW-O2-CS-2"}, plans: []string{"RP-015"}}
	case "s-006":
		return scenarioExpectation{trees: []string{"TREE-018"}, faults: []string{"YW-O2-CS-8"}, plans: []string{"RP-023"}}
	case "s-007":
		return scenarioExpectation{trees: []string{"TREE-020"}, faults: []string{"YW-O2-CS-10"}, plans: []string{"RP-024"}}
	case "s-008":
		return scenarioExpectation{trees: []string{"TREE-021"}, faults: []string{"YW-O2-CS-11"}, plans: []string{"RP-025"}}
	case "s-009":
		return scenarioExpectation{trees: []string{"TREE-023"}, faults: []string{"YW-O2-CS-13"}, plans: []string{"RP-026"}}
	case "s-010":
		return scenarioExpectation{trees: []string{"TREE-026"}, faults: []string{"YW-O2-CS-16"}, plans: []string{"RP-029"}}
	default:
		return scenarioExpectation{}
	}
}

func normalizeScenarioName(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	s = strings.ReplaceAll(s, "_", "-")
	switch s {
	case "s-001", "s001":
		return "s-001"
	case "s-002", "s002":
		return "s-002"
	case "s-003", "s003":
		return "s-003"
	case "s-004", "s004":
		return "s-004"
	case "s-005", "s005":
		return "s-005"
	case "s-006", "s006":
		return "s-006"
	case "s-007", "s007":
		return "s-007"
	case "s-008", "s008":
		return "s-008"
	case "s-009", "s009":
		return "s-009"
	case "s-010", "s010":
		return "s-010"
	default:
		return strings.ReplaceAll(s, "-", "_")
	}
}

func containsString(allowed []string, value string) bool {
	if len(allowed) == 0 {
		return true
	}
	for _, item := range allowed {
		if item == value {
			return true
		}
	}
	return false
}

func primaryRecoveryPlanID(metadata map[string]interface{}) string {
	if metadata == nil {
		return ""
	}
	if v, ok := metadata["primary_recovery_plan_id"].(string); ok {
		return strings.TrimSpace(v)
	}
	if v, ok := metadata["recovery_plan_ids"].([]string); ok && len(v) > 0 {
		return strings.TrimSpace(v[0])
	}
	if v, ok := metadata["recovery_plan_ids"].([]interface{}); ok && len(v) > 0 {
		if s, ok := v[0].(string); ok {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func diagnosisStatus(result *diagnosisModels.DiagnosisResult) string {
	if result == nil || result.Metadata == nil {
		return recovery.EventStatusFiring
	}
	if v, ok := result.Metadata["status"].(string); ok && strings.TrimSpace(v) != "" {
		return strings.ToUpper(strings.TrimSpace(v))
	}
	return recovery.EventStatusFiring
}

func metadataInt64(metadata map[string]interface{}, key string) int64 {
	if metadata == nil {
		return 0
	}
	switch v := metadata[key].(type) {
	case int64:
		return v
	case int:
		return int64(v)
	case int32:
		return int64(v)
	case uint64:
		return int64(v)
	case float64:
		return int64(v)
	case string:
		var out int64
		if _, err := fmt.Sscanf(strings.TrimSpace(v), "%d", &out); err == nil {
			return out
		}
	}
	return 0
}

func durationText(startMs, finishMs int64) string {
	if durationMs, ok := recoveryDurationMs(startMs, finishMs); ok {
		return fmt.Sprintf("%d ms", durationMs)
	}
	if startMs != 0 && finishMs != 0 && finishMs < startMs {
		return "时间戳异常"
	}
	return "待补充"
}

func recoveryDurationMs(startMs, finishMs int64) (int64, bool) {
	if startMs == 0 || finishMs == 0 || finishMs < startMs {
		return 0, false
	}
	return finishMs - startMs, true
}

func timestampText(ms int64) string {
	if ms == 0 {
		return "NA"
	}
	return fmt.Sprintf("%d", ms)
}

func durationValueText(startMs, finishMs int64) string {
	if durationMs, ok := recoveryDurationMs(startMs, finishMs); ok {
		return fmt.Sprintf("%d", durationMs)
	}
	return "NA"
}

func nowMs() int64 {
	return time.Now().UnixNano() / int64(time.Millisecond)
}

// PrintPlanOnlySummary excludes execution and recovery measurements.
func (t *scenarioPerfTracker) PrintPlanOnlySummary() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	fmt.Printf("[plan-only] scenario=%s tree=%s fault=%s plan=%s executed=false\n", t.scenario, t.lastTree, t.lastFault, t.lastPlan)
	fmt.Printf("[perf][diagnosis_accuracy] scenario=%s correct=%d total=%d\n", t.scenario, t.correctDiagnoses, t.faultInjections)
}
