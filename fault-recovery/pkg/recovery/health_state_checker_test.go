package recovery

import (
	"context"
	"testing"
	"time"

	healthmodel "health-monitor/pkg/models"
	healthstate "health-monitor/pkg/state"
)

func TestHealthMonitorStateChecker_CheckBooleanFromPowerMetric(t *testing.T) {
	sm, err := healthstate.NewStateManager()
	if err != nil {
		t.Fatalf("NewStateManager error: %v", err)
	}
	defer sm.Close()

	if err := sm.UpdateMetric(&healthstate.BusinessMetric{
		Timestamp: time.Now().Unix(),
		Data: &healthmodel.BusinessMetrics{
			Timestamp: time.Now().Unix(),
			Data: &healthmodel.PowerMetrics{
				CommunicationPowerStatus: false,
				MomentumWheelPowerStatus: true,
			},
		},
	}); err != nil {
		t.Fatalf("UpdateMetric error: %v", err)
	}

	checker := NewHealthMonitorStateChecker(sm)
	actual, exists, err := checker.CheckBoolean(context.Background(), "Communication_power_status")
	if err != nil {
		t.Fatalf("CheckBoolean error: %v", err)
	}
	if !exists {
		t.Fatal("expected Communication_power_status to exist")
	}
	if actual {
		t.Fatal("expected Communication_power_status=false")
	}

	actual, exists, err = checker.CheckBoolean(context.Background(), "MomentumWheel_power_status")
	if err != nil {
		t.Fatalf("CheckBoolean error: %v", err)
	}
	if !exists || !actual {
		t.Fatalf("MomentumWheel_power_status mismatch: actual=%v exists=%v", actual, exists)
	}
}

func TestHealthMonitorStateChecker_CheckBooleanSinceRequiresNewState(t *testing.T) {
	sm, err := healthstate.NewStateManager()
	if err != nil {
		t.Fatalf("NewStateManager error: %v", err)
	}
	defer sm.Close()

	checker := NewHealthMonitorStateChecker(sm)
	if err := sm.UpdateMetric(&healthstate.BusinessMetric{
		Timestamp: time.Now().Unix(),
		Data: &healthmodel.BusinessMetrics{
			Timestamp: time.Now().Unix(),
			Data: &healthmodel.PowerMetrics{
				GNSSAPowerStatus: false,
			},
		},
	}); err != nil {
		t.Fatalf("UpdateMetric initial error: %v", err)
	}

	version, err := checker.CurrentVersion(context.Background())
	if err != nil {
		t.Fatalf("CurrentVersion error: %v", err)
	}
	actual, exists, gotVersion, err := checker.CheckBooleanSince(context.Background(), "GNSSA_power_status", version)
	if err != nil {
		t.Fatalf("CheckBooleanSince stale error: %v", err)
	}
	if exists || actual || gotVersion != 0 {
		t.Fatalf("stale state should not satisfy freshness: actual=%v exists=%v version=%d", actual, exists, gotVersion)
	}

	if err := sm.UpdateMetric(&healthstate.BusinessMetric{
		Timestamp: time.Now().Unix(),
		Data: &healthmodel.BusinessMetrics{
			Timestamp: time.Now().Unix(),
			Data: &healthmodel.PowerMetrics{
				GNSSAPowerStatus: true,
			},
		},
	}); err != nil {
		t.Fatalf("UpdateMetric fresh error: %v", err)
	}

	actual, exists, gotVersion, err = checker.CheckBooleanSince(context.Background(), "GNSSA_power_status", version)
	if err != nil {
		t.Fatalf("CheckBooleanSince fresh error: %v", err)
	}
	if !exists || !actual || gotVersion <= version {
		t.Fatalf("fresh state mismatch: actual=%v exists=%v version=%d min=%d", actual, exists, gotVersion, version)
	}
}

func TestHealthMonitorStateChecker_CheckBooleanFromDynamicMetricMap(t *testing.T) {
	sm, err := healthstate.NewStateManager()
	if err != nil {
		t.Fatalf("NewStateManager error: %v", err)
	}
	defer sm.Close()

	if err := sm.UpdateMetric(&healthstate.BusinessMetric{
		Timestamp: time.Now().Unix(),
		Data: &healthmodel.BusinessMetrics{
			Timestamp: time.Now().Unix(),
			Data: &healthmodel.AttitudeOrbitControlMetrics{
				Timestamp: time.Now().Unix(),
				Values: map[string]interface{}{
					"Gyroscope_power_status": float64(0),
				},
			},
		},
	}); err != nil {
		t.Fatalf("UpdateMetric error: %v", err)
	}

	actual, exists, err := NewHealthMonitorStateChecker(sm).CheckBoolean(context.Background(), "Gyroscope_power_status")
	if err != nil {
		t.Fatalf("CheckBoolean error: %v", err)
	}
	if !exists || actual {
		t.Fatalf("Gyroscope_power_status mismatch: actual=%v exists=%v", actual, exists)
	}
}

func TestHealthMonitorStateChecker_CheckFaultActiveFromAlertState(t *testing.T) {
	sm, err := healthstate.NewStateManager()
	if err != nil {
		t.Fatalf("NewStateManager error: %v", err)
	}
	defer sm.Close()

	sm.CheckAndUpdateAlertState("ALERT-A", true)
	checker := NewHealthMonitorStateChecker(sm)
	ev := testEvent(EventStatusFiring, "RP-1")
	ev.Metadata["alert_ids"] = []string{"ALERT-A"}

	active, checked, err := checker.CheckFaultActive(context.Background(), ev)
	if err != nil {
		t.Fatalf("CheckFaultActive error: %v", err)
	}
	if !checked || !active {
		t.Fatalf("expected active alert, active=%v checked=%v", active, checked)
	}

	sm.CheckAndUpdateAlertState("ALERT-A", false)
	active, checked, err = checker.CheckFaultActive(context.Background(), ev)
	if err != nil {
		t.Fatalf("CheckFaultActive resolved error: %v", err)
	}
	if !checked || active {
		t.Fatalf("expected resolved alert, active=%v checked=%v", active, checked)
	}

	ev.Metadata["alert_ids"] = []string{"ALERT-MISSING"}
	active, checked, err = checker.CheckFaultActive(context.Background(), ev)
	if err != nil {
		t.Fatalf("CheckFaultActive missing error: %v", err)
	}
	if checked || active {
		t.Fatalf("missing alert should not be checked, active=%v checked=%v", active, checked)
	}
}

func TestRecoveryService_RecheckUsesHealthMonitorStateManager(t *testing.T) {
	sm, err := healthstate.NewStateManager()
	if err != nil {
		t.Fatalf("NewStateManager error: %v", err)
	}
	defer sm.Close()

	if err := sm.UpdateMetric(&healthstate.BusinessMetric{
		Timestamp: time.Now().Unix(),
		Data: &healthmodel.BusinessMetrics{
			Timestamp: time.Now().Unix(),
			Data: &healthmodel.PowerMetrics{
				CommunicationPowerStatus: false,
			},
		},
	}); err != nil {
		t.Fatalf("UpdateMetric error: %v", err)
	}

	client := &recordingContainerClient{}
	svc := NewRecoveryService(NewPlanRegistry(map[string]RecoveryPlan{
		"RP-1": {
			PlanID:         "RP-1",
			InstructionIDs: []string{"CTRL_RECHECK_Communication_power_status_off", "K1"},
			MaxRetries:     0,
			RetryBackoff:   RetryBackoff{InitialMS: 1, MaxMS: 1},
		},
	}), client, NewHealthMonitorStateChecker(sm), NewInMemoryStateManager(), RecoveryServiceConfig{QueueSize: 4})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.Start(ctx)

	if err := svc.SubmitNormalized(testEvent(EventStatusFiring, "RP-1")); err != nil {
		t.Fatalf("SubmitNormalized error: %v", err)
	}

	waitFor(t, time.Second, func() bool { return len(client.snapshotCalls()) == 1 })
	if got := client.snapshotCalls()[0]; got != "K1" {
		t.Fatalf("unexpected dispatch call: %s", got)
	}
}

func TestStarTrackerPowerStatesAreIndependent(t *testing.T) {
	sm, err := healthstate.NewStateManager()
	if err != nil {
		t.Fatal(err)
	}
	defer sm.Close()
	on := true
	err = sm.UpdateMetric(&healthstate.BusinessMetric{Data: &healthmodel.BusinessMetrics{Data: &healthmodel.PowerMetrics{StarTracker1PowerStatus: &on}}})
	if err != nil {
		t.Fatal(err)
	}
	checker := NewHealthMonitorStateChecker(sm)
	actual, exists, err := checker.CheckBoolean(context.Background(), "StarTracker1_power_status")
	if err != nil || !exists || !actual {
		t.Fatalf("startracker1: %v %v %v", actual, exists, err)
	}
	_, exists, err = checker.CheckBoolean(context.Background(), "StarTracker2_power_status")
	if err != nil || exists {
		t.Fatalf("missing startracker2 must remain unknown: %v %v", exists, err)
	}
}

func TestStarTrackerPowerFreshnessDoesNotUseOtherDeviceUpdate(t *testing.T) {
	sm, err := healthstate.NewStateManager()
	if err != nil {
		t.Fatal(err)
	}
	defer sm.Close()
	on, off := true, false
	put := func(sampled map[string]bool) {
		t.Helper()
		if err := sm.UpdateMetric(&healthstate.BusinessMetric{Data: &healthmodel.BusinessMetrics{Data: &healthmodel.PowerMetrics{
			StarTracker1PowerStatus: &on, StarTracker2PowerStatus: &off, SampledValues: sampled,
		}}}); err != nil {
			t.Fatal(err)
		}
	}
	put(map[string]bool{"StarTracker1_power_status": true, "StarTracker2_power_status": true})
	checker := NewHealthMonitorStateChecker(sm)
	version, err := checker.CurrentVersion(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	put(map[string]bool{"StarTracker2_power_status": true})
	_, exists, _, err := checker.CheckBooleanSince(context.Background(), "StarTracker1_power_status", version)
	if err != nil || exists {
		t.Fatal("other tracker update must not refresh tracker1")
	}
	actual, exists, _, err := checker.CheckBooleanSince(context.Background(), "StarTracker2_power_status", version)
	if err != nil || !exists || actual {
		t.Fatal("tracker2 fresh off state missing")
	}
}
