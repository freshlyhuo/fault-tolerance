package recovery

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	healthstate "health-monitor/pkg/state"
)

func TestConfiguredPlansVerifyTargetAfterLastCommand(t *testing.T) {
	registry, err := LoadPlanRegistry(filepath.Join("..", "..", "configs", "recovery_plan_mapping_template.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ id, cmd, verify string }{
		{"RP-017", "K52519", "CTRL_VERIFY_TransmissionState"}, {"RP-020", "K50502", "CTRL_VERIFY_TelemetryState"},
		{"RP-022", "K50504", "CTRL_VERIFY_RemoteControlState"}, {"RP-029", "K53029", "CTRL_VERIFY_WheelSpeed"},
	} {
		plan, ok := registry.Get(tc.id)
		if !ok {
			t.Fatal(tc.id)
		}
		n := len(plan.InstructionIDs)
		if n < 2 || plan.InstructionIDs[n-2] != tc.cmd || plan.InstructionIDs[n-1] != tc.verify {
			t.Fatalf("wrong final sequence: %v", plan.InstructionIDs)
		}
		for _, condition := range []struct {
			name                     string
			active, fresh, wantError bool
		}{
			{"normal", false, true, false}, {"abnormal", true, true, true}, {"old_normal", false, false, true}, {"old_fault", true, false, true},
		} {
			t.Run(tc.id+"/"+condition.name, func(t *testing.T) {
				checker := &freshFaultStub{active: condition.active, fresh: condition.fresh}
				client := &recordingContainerClient{}
				svc := NewRecoveryService(nil, client, checker, nil, RecoveryServiceConfig{FreshRecheckTimeout: 5 * time.Millisecond, FreshRecheckInterval: time.Millisecond})
				final := plan
				final.InstructionIDs = append([]string(nil), plan.InstructionIDs[n-2:]...)
				err := svc.executePlan(context.Background(), NormalizedEvent{}, final)
				if (err != nil) != condition.wantError {
					t.Fatalf("result: %v", err)
				}
				if calls := client.snapshotCalls(); len(calls) != 1 || calls[0] != tc.cmd {
					t.Fatalf("target command must not be resent: %v", calls)
				}
				if condition.fresh && checker.calls != 1 {
					t.Fatalf("target failure must not retry: %d", checker.calls)
				}
			})
		}
	}

}

func TestWheelTargetRequiresEveryAxisFreshAndNormal(t *testing.T) {
	sm, err := healthstate.NewStateManager()
	if err != nil {
		t.Fatal(err)
	}
	defer sm.Close()
	checker := NewHealthMonitorStateChecker(sm)
	svc := NewRecoveryService(nil, nil, checker, nil, RecoveryServiceConfig{FreshRecheckTimeout: 5 * time.Millisecond, FreshRecheckInterval: time.Millisecond})
	baseline, _ := checker.CurrentFaultVersion(context.Background())
	state := &planExecutionState{faultBaselineSet: true, faultMinVersion: baseline}
	for _, axis := range []string{"X", "Y"} {
		sm.CheckAndUpdateAlertState("YW-MomentumWheel-WheelSpeed_"+axis, false)
	}
	if err := svc.verifyTarget(context.Background(), NormalizedEvent{}, "CTRL_VERIFY_WheelSpeed", state); err == nil {
		t.Fatal("missing Z axis must not pass")
	}
	sm.CheckAndUpdateAlertState("YW-MomentumWheel-WheelSpeed_Z", true)
	if err := svc.verifyTarget(context.Background(), NormalizedEvent{}, "CTRL_VERIFY_WheelSpeed", state); err == nil || !strings.Contains(err.Error(), "does not meet target") {
		t.Fatalf("bad Z axis must fail: %v", err)
	}
	sm.CheckAndUpdateAlertState("YW-MomentumWheel-WheelSpeed_Z", false)
	if err := svc.verifyTarget(context.Background(), NormalizedEvent{}, "CTRL_VERIFY_WheelSpeed", state); err != nil {
		t.Fatal(err)
	}
}

func TestResolvedDiagnosisDoesNotCancelFinalVerification(t *testing.T) {
	ev := testEvent(EventStatusFiring, "RP-017")
	checker := &freshFaultStub{fresh: true}
	client := &recordingContainerClient{}
	done := make(chan RecoveryPlanEvent, 1)
	svc := NewRecoveryService(NewPlanRegistry(map[string]RecoveryPlan{"RP-017": {InstructionIDs: []string{"K52519", "CTRL_VERIFY_TransmissionState"}}}), client, checker, nil, RecoveryServiceConfig{OnPlanFinish: func(e RecoveryPlanEvent) { done <- e }})
	client.onDispatch = func(string) {
		resolved := ev
		resolved.Status = EventStatusResolved
		if err := svc.SubmitNormalized(resolved); err != nil {
			panic(err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.Start(ctx)
	if err := svc.SubmitNormalized(ev); err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-done:
		if result.Status != ResultSuccess || checker.calls != 1 {
			t.Fatalf("verification skipped/canceled: %#v", result)
		}
	case <-time.After(time.Second):
		t.Fatal("plan did not finish")
	}
}
