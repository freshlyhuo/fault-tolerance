package engine

import (
	"fmt"
	"path/filepath"
	"testing"

	"fault-diagnosis/pkg/config"
	"fault-diagnosis/pkg/models"
	"go.uber.org/zap"
)

func TestMultiDiagnosisEngine_DiagnosesAlertFromCurrentConfig(t *testing.T) {
	eng := newEngineFromCurrentConfig(t)
	results := make(chan *models.DiagnosisResult, 4)
	eng.SetCallback(func(result *models.DiagnosisResult) {
		results <- result
	})

	eng.ProcessAlert(&models.AlertEvent{
		AlertID: "YW-comm-noresponse",
		Status:  models.AlertStatusFiring,
		Source:  "diagnosis-flow-test",
	})

	got := nextDiagnosis(t, results)
	if got.FaultTreeID != "TREE-002" {
		t.Fatalf("FaultTreeID mismatch: got %q, want %q", got.FaultTreeID, "TREE-002")
	}
	if got.FaultCode != "YW-RG-ZD-2" {
		t.Fatalf("FaultCode mismatch: got %q, want %q", got.FaultCode, "YW-RG-ZD-2")
	}
	if got.Source != "diagnosis-flow-test" {
		t.Fatalf("Source mismatch: got %q", got.Source)
	}
	if !contains(got.BasicEvents, "T2-EVT-001") {
		t.Fatalf("BasicEvents should contain T2-EVT-001, got %v", got.BasicEvents)
	}
	if !contains(got.TriggerPath, "T2-TOP-001") {
		t.Fatalf("TriggerPath should contain T2-TOP-001, got %v", got.TriggerPath)
	}
	if got.Metadata["primary_recovery_plan_id"] != "RP-002" {
		t.Fatalf("primary recovery plan mismatch: %#v", got.Metadata["primary_recovery_plan_id"])
	}
	assertNoDiagnosis(t, results)
}

func TestMultiDiagnosisEngine_ResolvedAlertEmitsResolvedDiagnosis(t *testing.T) {
	eng := newEngineFromCurrentConfig(t)
	results := make(chan *models.DiagnosisResult, 4)
	eng.SetCallback(func(result *models.DiagnosisResult) {
		results <- result
	})

	eng.ProcessAlert(&models.AlertEvent{
		AlertID: "YW-comm-noresponse",
		Status:  models.AlertStatusFiring,
		Source:  "diagnosis-flow-test",
	})
	_ = nextDiagnosis(t, results)

	eng.ProcessAlert(&models.AlertEvent{
		AlertID: "YW-comm-noresponse",
		Status:  models.AlertStatusResolved,
		Source:  "diagnosis-flow-test",
	})

	got := nextDiagnosis(t, results)
	if got.FaultTreeID != "TREE-002" {
		t.Fatalf("FaultTreeID mismatch: got %q, want %q", got.FaultTreeID, "TREE-002")
	}
	if got.Metadata["status"] != "RESOLVED" {
		t.Fatalf("resolved diagnosis status mismatch: got %#v", got.Metadata["status"])
	}
	if got.Metadata["primary_recovery_plan_id"] != "RP-002" {
		t.Fatalf("resolved recovery plan mismatch: %#v", got.Metadata["primary_recovery_plan_id"])
	}
	assertNoDiagnosis(t, results)
}

func TestMultiDiagnosisEngine_UnmatchedAlertDoesNotEmitDiagnosis(t *testing.T) {
	eng := newEngineFromCurrentConfig(t)
	results := make(chan *models.DiagnosisResult, 1)
	eng.SetCallback(func(result *models.DiagnosisResult) {
		results <- result
	})

	eng.ProcessAlert(&models.AlertEvent{
		AlertID: "UNKNOWN-ALERT-ID",
		Status:  models.AlertStatusFiring,
		Source:  "diagnosis-flow-test",
	})

	assertNoDiagnosis(t, results)
}

func TestMultiDiagnosisEngine_RetiredPowerMetricsDoNotTriggerDiagnosis(t *testing.T) {
	eng := newEngineFromCurrentConfig(t)
	results := make(chan *models.DiagnosisResult, 4)
	eng.SetCallback(func(result *models.DiagnosisResult) {
		results <- result
	})
	for _, alertID := range []string{"YW-power-TMAN01050_Current", "YW-power-TMAN0104612V_Voltage"} {
		for _, status := range []models.AlertStatus{models.AlertStatusFiring, models.AlertStatusResolved} {
			eng.ProcessAlert(&models.AlertEvent{AlertID: alertID, Status: status})
			assertNoDiagnosis(t, results)
		}
	}
}

func TestMergedDeviceFaultDiagnosesOnceUntilResolved(t *testing.T) {
	for _, tc := range []struct{ device, tree, plan string }{{"MEMS", "TREE-021", "RP-025"}, {"StarTrackerl", "TREE-023", "RP-026"}} {
		t.Run(tc.device, func(t *testing.T) {
			eng := newEngineFromCurrentConfig(t)
			results := make(chan *models.DiagnosisResult, 32)
			eng.SetCallback(func(r *models.DiagnosisResult) { results <- r })
			alertID := "YW-AttitudeOrbitControl-" + tc.device + "_No_telemetry_count"
			fire := func(status models.AlertStatus) {
				eng.ProcessAlert(&models.AlertEvent{AlertID: alertID, Status: status})
			}
			for cycle := 0; cycle < 2; cycle++ {
				fire(models.AlertStatusFiring)
				got := nextDiagnosis(t, results)
				if got.FaultTreeID != tc.tree || got.Metadata["primary_recovery_plan_id"] != tc.plan {
					t.Fatalf("unexpected diagnosis: %#v", got)
				}
				fire(models.AlertStatusFiring)
				for _, key := range []string{"TMEZD01025_CheckErrorCount", "TMEZD01026_FrameHeaderErrorCount", "TMEZD01027_FrameLengthErrorCount", "TMEZD01028_ResetCount", "TMEZD01033_CheckErrorCount", "TMEZD01034_FrameHeaderErrorCount", "TMEZD01035_FrameLengthErrorCount", "TMEZD01036_ResetCount", "TMEZD01037_CheckErrorCount", "TMEZD01038_FrameHeaderErrorCount", "TMEZD01039_FrameLengthErrorCount", "TMEZD01040_ResetCount"} {
					eng.ProcessAlert(&models.AlertEvent{AlertID: "YW-AttitudeOrbitControl-" + key, Status: models.AlertStatusFiring})
				}
				assertNoDiagnosis(t, results)
				fire(models.AlertStatusResolved)
				got = nextDiagnosis(t, results)
				if got.FaultTreeID != tc.tree || got.Metadata["status"] != "RESOLVED" {
					t.Fatalf("unexpected recovery: %#v", got)
				}
				assertNoDiagnosis(t, results)
			}
		})
	}
}

func newEngineFromCurrentConfig(t *testing.T) *MultiDiagnosisEngine {
	t.Helper()

	configPath := filepath.Join("..", "..", "configs", "fault_trees_multi_template.json")
	loader := config.NewLoader(configPath)
	faultTrees, err := loader.LoadFaultTrees()
	if err != nil {
		t.Fatalf("load fault trees failed: %v", err)
	}

	eng, err := NewMultiDiagnosisEngine(faultTrees, zap.NewNop())
	if err != nil {
		t.Fatalf("new multi diagnosis engine failed: %v", err)
	}
	return eng
}

func nextDiagnosis(t *testing.T, results <-chan *models.DiagnosisResult) *models.DiagnosisResult {
	t.Helper()

	select {
	case result := <-results:
		if result == nil {
			t.Fatal("got nil diagnosis result")
		}
		return result
	default:
		t.Fatal("expected diagnosis result, got none")
		return nil
	}
}

func assertNoDiagnosis(t *testing.T, results <-chan *models.DiagnosisResult) {
	t.Helper()

	select {
	case result := <-results:
		t.Fatalf("unexpected diagnosis result: %#v", result)
	default:
	}
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func TestCommunicationBranchesPrioritizeCAN(t *testing.T) {
	trees, err := config.NewLoader(filepath.Join("..", "..", "configs", "fault_trees_multi_template.json")).LoadFaultTrees()
	if err != nil {
		t.Fatal(err)
	}
	for _, tree := range trees {
		if tree.FaultTreeID != "TREE-013" && tree.FaultTreeID != "TREE-015" && tree.FaultTreeID != "TREE-016" {
			continue
		}
		for bits := 0; bits < 8; bits++ {
			t.Run(fmt.Sprintf("%s/%03b", tree.FaultTreeID, bits), func(t *testing.T) {
				eng, err := NewDiagnosisEngine(tree, zap.NewNop())
				if err != nil {
					t.Fatal(err)
				}
				for i, event := range tree.BasicEvents {
					status := models.AlertStatusResolved
					if bits&(1<<i) != 0 {
						status = models.AlertStatusFiring
					}
					eng.ProcessAlert(&models.AlertEvent{AlertID: event.AlertID, Status: status})
				}
				can, rs, mismatch := bits&1 != 0, bits&2 != 0, bits&4 != 0
				wants := []bool{can && mismatch, !can && rs && mismatch, !can && !rs && mismatch}
				for i, event := range tree.IntermediateEvents {
					got := eng.evaluator.EvaluateNode(eng.eventNodes[event.EventID]) == models.StateTrue
					if got != wants[i] {
						t.Fatalf("%s: got %v want %v", event.EventID, got, wants[i])
					}
				}
			})
		}
	}
}

func TestHeaterCANRecoveryTransitionsToAD(t *testing.T) {
	trees, err := config.NewLoader(filepath.Join("..", "..", "configs", "fault_trees_multi_template.json")).LoadFaultTrees()
	if err != nil {
		t.Fatal(err)
	}
	for _, tree := range trees {
		if tree.FaultTreeID != "TREE-005" && tree.FaultTreeID != "TREE-006" && tree.FaultTreeID != "TREE-009" {
			continue
		}
		t.Run(tree.FaultTreeID, func(t *testing.T) {
			eng, err := NewDiagnosisEngine(tree, zap.NewNop())
			if err != nil {
				t.Fatal(err)
			}
			results := make(chan *models.DiagnosisResult, 16)
			eng.SetCallback(func(r *models.DiagnosisResult) { results <- r })
			send := func(i int, status models.AlertStatus) {
				eng.ProcessAlert(&models.AlertEvent{AlertID: tree.BasicEvents[i].AlertID, Status: status})
			}
			send(0, models.AlertStatusFiring)
			send(1, models.AlertStatusFiring)
			send(2, models.AlertStatusFiring)
			got := nextDiagnosis(t, results)
			canPlan, adPlan := tree.IntermediateEvents[0].RecoveryPlanID, tree.IntermediateEvents[1].RecoveryPlanID
			if got.Metadata["primary_recovery_plan_id"] != canPlan || len(got.Metadata["recovery_plan_ids"].([]string)) != 1 {
				t.Fatalf("expected CAN only: %#v", got)
			}
			send(1, models.AlertStatusFiring)
			assertNoDiagnosis(t, results)
			send(0, models.AlertStatusResolved)
			got = nextDiagnosis(t, results)
			if got.Metadata["primary_recovery_plan_id"] != adPlan {
				t.Fatalf("expected AD after CAN recovery: %#v", got)
			}
			old := got.Metadata["superseded_recovery_plan_ids"].([]string)
			if len(old) != 1 || old[0] != canPlan {
				t.Fatalf("wrong superseded plans: %v", old)
			}
			send(1, models.AlertStatusFiring)
			assertNoDiagnosis(t, results)
			// CAN再次异常时应切回CAN，不能携带上轮AD路径。
			send(0, models.AlertStatusFiring)
			got = nextDiagnosis(t, results)
			if got.Metadata["primary_recovery_plan_id"] != canPlan || len(got.Metadata["recovery_plan_ids"].([]string)) != 1 {
				t.Fatalf("stale AD path: %#v", got)
			}
			send(2, models.AlertStatusResolved)
			got = nextDiagnosis(t, results)
			if got.Metadata["status"] != "RESOLVED" || got.Metadata["primary_recovery_plan_id"] != canPlan {
				t.Fatalf("wrong recovery: %#v", got)
			}
			assertNoDiagnosis(t, results)
		})
	}
}

func TestStarTrackersShareOneRecoveryUntilBothResolve(t *testing.T) {
	for _, first := range []string{"1", "2"} {
		t.Run(first, func(t *testing.T) {
			eng := newEngineFromCurrentConfig(t)
			results := make(chan *models.DiagnosisResult, 8)
			eng.SetCallback(func(r *models.DiagnosisResult) { results <- r })
			second := "2"
			if first == "2" {
				second = "1"
			}
			send := func(device string, status models.AlertStatus) {
				eng.ProcessAlert(&models.AlertEvent{AlertID: "YW-AttitudeOrbitControl-StarTracker" + device + "_No_telemetry_count", Status: status})
			}
			send(first, models.AlertStatusFiring)
			got := nextDiagnosis(t, results)
			if got.FaultTreeID != "TREE-023" || got.Metadata["primary_recovery_plan_id"] != "RP-026" {
				t.Fatalf("unexpected plan: %#v", got)
			}
			send(second, models.AlertStatusFiring)
			assertNoDiagnosis(t, results)
			send(first, models.AlertStatusResolved)
			assertNoDiagnosis(t, results)
			send(second, models.AlertStatusResolved)
			got = nextDiagnosis(t, results)
			if got.Metadata["status"] != "RESOLVED" {
				t.Fatalf("expected recovery: %#v", got)
			}
			send(second, models.AlertStatusFiring)
			got = nextDiagnosis(t, results)
			if got.Metadata["primary_recovery_plan_id"] != "RP-026" {
				t.Fatal("next fault must re-enable plan")
			}
			assertNoDiagnosis(t, results)
		})
	}
}

func TestStartupCurrent_RoutesOnlyToCommandedDevice(t *testing.T) {
	const prefix = "YW-power-TMEZD01247_LoadCurrent_"
	for _, tc := range []struct{ cmd, tree, missing string }{
		{"K50003", "TREE-011", "YW-comm-Com_No_telemetry_count"},
		{"K50001", "TREE-017", "YW-AttitudeOrbitControl-GNSS_No_telemetry_count"},
		{"K51001", "TREE-019", "YW-AttitudeOrbitControl-Gyroscope_No_telemetry_count"},
		{"K51007", "TREE-025", "YW-MomentumWheel-MomentumWheel_No_telemetry_count"},
	} {
		t.Run(tc.cmd, func(t *testing.T) {
			eng := newEngineFromCurrentConfig(t)
			results := make(chan *models.DiagnosisResult, 8)
			eng.SetCallback(func(d *models.DiagnosisResult) { results <- d })
			id := prefix + tc.cmd
			targets := eng.alertToEngines[id]
			if len(targets) != 1 || targets[0].faultTree.FaultTreeID != tc.tree {
				t.Fatalf("wrong routing for %s", id)
			}
			eng.ProcessAlert(&models.AlertEvent{AlertID: id, Status: models.AlertStatusFiring})
			assertNoDiagnosis(t, results)
			eng.ProcessAlert(&models.AlertEvent{AlertID: tc.missing, Status: models.AlertStatusFiring})
			if result := nextDiagnosis(t, results); result.FaultTreeID != tc.tree {
				t.Fatalf("got %s, want %s", result.FaultTreeID, tc.tree)
			}
			eng.ProcessAlert(&models.AlertEvent{AlertID: id, Status: models.AlertStatusResolved})
			if result := nextDiagnosis(t, results); result.FaultTreeID != tc.tree || result.Metadata["status"] != "RESOLVED" {
				t.Fatalf("unexpected recovery: %+v", result)
			}
		})
	}
}
