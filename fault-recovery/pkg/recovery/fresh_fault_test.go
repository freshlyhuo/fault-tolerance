package recovery

import (
	"context"
	"errors"
	"testing"
	"time"

	healthstate "health-monitor/pkg/state"
)

type freshFaultStub struct {
	active, fresh bool
	calls         int
}

func (c *freshFaultStub) CheckBoolean(context.Context, string) (bool, bool, error) {
	return true, true, nil
}
func (c *freshFaultStub) CurrentFaultVersion(context.Context) (uint64, error) { return 50, nil }
func (c *freshFaultStub) CheckFaultSince(ctx context.Context, ev NormalizedEvent, min uint64) (bool, bool, error) {
	c.calls++
	if min != 50 {
		return false, false, errors.New("wrong dispatch baseline")
	}
	return c.active, c.fresh, nil
}

func TestFreshFaultRecheckControlsDangerousTail(t *testing.T) {
	for _, id := range []string{"RP-015", "RP-023", "RP-027"} {
		for _, tc := range []struct {
			name          string
			active, fresh bool
			wantCalls     int
			wantError     bool
		}{
			{"resolved", false, true, 1, false}, {"still_faulty", true, true, 2, false}, {"stale_fault", true, false, 1, true}, {"stale_resolved", false, false, 1, true},
		} {
			t.Run(id+"/"+tc.name, func(t *testing.T) {
				client := &recordingContainerClient{}
				checker := &freshFaultStub{active: tc.active, fresh: tc.fresh}
				svc := NewRecoveryService(nil, client, checker, nil, RecoveryServiceConfig{FreshRecheckTimeout: 10 * time.Millisecond, FreshRecheckInterval: time.Millisecond})
				plan := RecoveryPlan{PlanID: id, InstructionIDs: []string{"REPAIR", "CTRL_RECHECK_error", "POWER_OFF"}, MaxRetries: 2}
				err := svc.executePlan(context.Background(), NormalizedEvent{}, plan)
				if (err != nil) != tc.wantError {
					t.Fatalf("error: %v", err)
				}
				if got := client.snapshotCalls(); len(got) != tc.wantCalls {
					t.Fatalf("unexpected dispatches: %v", got)
				}
			})
		}
	}
}

func TestFreshFaultRecheckRequiresCheckerAndHonorsCancellation(t *testing.T) {
	for _, checker := range []StateChecker{nil, &freshFaultStub{}} {
		client := &recordingContainerClient{}
		svc := NewRecoveryService(nil, client, checker, nil, RecoveryServiceConfig{})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := svc.executePlan(ctx, NormalizedEvent{}, RecoveryPlan{PlanID: "RP-027", InstructionIDs: []string{"REPAIR", "CTRL_RECHECK_error", "POWER_OFF"}})
		if err == nil || len(client.snapshotCalls()) > 1 {
			t.Fatalf("unsafe fallback: %v %v", err, client.snapshotCalls())
		}
	}
}

func TestHealthFaultFreshnessIncludesUntriggeredORBranches(t *testing.T) {
	sm, err := healthstate.NewStateManager()
	if err != nil {
		t.Fatal(err)
	}
	defer sm.Close()
	checker := NewHealthMonitorStateChecker(sm)
	ev := NormalizedEvent{Metadata: map[string]interface{}{"recheck_expression": faultExpression{Gate: "AND", Children: []faultExpression{
		{AlertID: "no_telemetry"}, {Gate: "OR", Children: []faultExpression{{AlertID: "error_a"}, {AlertID: "error_b"}}},
	}}}}
	sm.CheckAndUpdateAlertState("no_telemetry", true)
	sm.CheckAndUpdateAlertState("error_a", true)
	sm.CheckAndUpdateAlertState("error_b", false)
	baseline, _ := checker.CurrentFaultVersion(context.Background())
	sm.CheckAndUpdateAlertState("unrelated", true)
	sm.CheckAndUpdateAlertState("no_telemetry", true)
	sm.CheckAndUpdateAlertState("error_a", false)
	_, fresh, err := checker.CheckFaultSince(context.Background(), ev, baseline)
	if err != nil || fresh {
		t.Fatalf("stale OR child accepted: %v %v", fresh, err)
	}
	sm.CheckAndUpdateAlertState("error_b", true)
	active, fresh, err := checker.CheckFaultSince(context.Background(), ev, baseline)
	if err != nil || !fresh || !active {
		t.Fatalf("new OR fault missed: %v %v %v", active, fresh, err)
	}
	sm.CheckAndUpdateAlertState("no_telemetry", false)
	active, fresh, err = checker.CheckFaultSince(context.Background(), ev, baseline)
	if err != nil || !fresh || active {
		t.Fatalf("AND recovery missed: %v %v %v", active, fresh, err)
	}
}

func TestFreshFaultMissingEvidenceStopsPlan(t *testing.T) {
	sm, err := healthstate.NewStateManager()
	if err != nil {
		t.Fatal(err)
	}
	defer sm.Close()
	for _, checker := range []StateChecker{nil, NewHealthMonitorStateChecker(sm)} {
		client := &recordingContainerClient{}
		svc := NewRecoveryService(nil, client, checker, nil, RecoveryServiceConfig{})
		err := svc.executePlan(context.Background(), NormalizedEvent{}, RecoveryPlan{PlanID: "RP-015", InstructionIDs: []string{"REPAIR", "CTRL_RECHECK_error", "POWER_OFF"}})
		if err == nil || len(client.snapshotCalls()) != 1 {
			t.Fatalf("missing evidence accepted: %v", err)
		}
	}
}
