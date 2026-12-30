package recovery

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type recordingContainerClient struct {
	mu         sync.Mutex
	calls      []string
	failures   int
	block      bool
	started    chan struct{}
	onDispatch func(string)
}

func (c *recordingContainerClient) Dispatch(ctx context.Context, instructionID string, metrics map[string]float64) (DispatchResponse, error) {
	c.mu.Lock()
	c.calls = append(c.calls, instructionID)
	if c.started != nil {
		select {
		case c.started <- struct{}{}:
		default:
		}
	}
	if c.failures > 0 {
		c.failures--
		c.mu.Unlock()
		return DispatchResponse{}, errors.New("dispatch failed")
	}
	block := c.block
	c.mu.Unlock()

	if block {
		<-ctx.Done()
		return DispatchResponse{}, ctx.Err()
	}

	if c.onDispatch != nil {
		c.onDispatch(instructionID)
	}
	return DispatchResponse{Sent: true, Bytes: 1}, nil
}

func (c *recordingContainerClient) snapshotCalls() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.calls...)
}

type currentFaultChecker struct {
	active  bool
	checked bool
	err     error
}

func (c currentFaultChecker) CheckBoolean(ctx context.Context, metricName string) (bool, bool, error) {
	return false, false, nil
}

func (c currentFaultChecker) CheckFaultActive(ctx context.Context, ev NormalizedEvent) (bool, bool, error) {
	return c.active, c.checked, c.err
}

type freshBooleanChecker struct {
	mu      sync.Mutex
	version uint64
	actual  bool
	exists  bool
}

func (c *freshBooleanChecker) set(actual bool, exists bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.version++
	c.actual = actual
	c.exists = exists
}

func (c *freshBooleanChecker) CheckBoolean(ctx context.Context, metricName string) (bool, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.actual, c.exists, nil
}

func (c *freshBooleanChecker) CurrentVersion(ctx context.Context) (uint64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.version, nil
}

func (c *freshBooleanChecker) CheckBooleanSince(ctx context.Context, metricName string, minVersion uint64) (bool, bool, uint64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.version <= minVersion {
		return false, false, 0, nil
	}
	return c.actual, c.exists, c.version, nil
}

func TestRecoveryService_ExecutesPlanInstructionsInOrder(t *testing.T) {
	client := &recordingContainerClient{}
	sm := NewInMemoryStateManager()
	svc := NewRecoveryService(NewPlanRegistry(map[string]RecoveryPlan{
		"RP-1": {PlanID: "RP-1", InstructionIDs: []string{"K1", "K2"}, MaxRetries: 0, RetryBackoff: RetryBackoff{InitialMS: 1, MaxMS: 1}},
	}), client, nil, sm, RecoveryServiceConfig{QueueSize: 4})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.Start(ctx)

	if err := svc.SubmitNormalized(testEvent(EventStatusFiring, "RP-1")); err != nil {
		t.Fatalf("SubmitNormalized error: %v", err)
	}

	waitFor(t, time.Second, func() bool { return len(client.snapshotCalls()) == 2 })
	got := client.snapshotCalls()
	if got[0] != "K1" || got[1] != "K2" {
		t.Fatalf("calls out of order: %v", got)
	}
	waitFor(t, time.Second, func() bool {
		sm.mu.Lock()
		defer sm.mu.Unlock()
		return sm.lastResult["target-a"].Status == ResultSuccess
	})
}

func TestRecoveryService_SkipsDispatchWhenCurrentFaultResolved(t *testing.T) {
	client := &recordingContainerClient{}
	sm := NewInMemoryStateManager()
	svc := NewRecoveryService(NewPlanRegistry(map[string]RecoveryPlan{
		"RP-1": {PlanID: "RP-1", InstructionIDs: []string{"K1"}, MaxRetries: 0, RetryBackoff: RetryBackoff{InitialMS: 1, MaxMS: 1}},
	}), client, currentFaultChecker{active: false, checked: true}, sm, RecoveryServiceConfig{QueueSize: 4})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.Start(ctx)

	if err := svc.SubmitNormalized(testEvent(EventStatusFiring, "RP-1")); err != nil {
		t.Fatalf("SubmitNormalized error: %v", err)
	}

	waitFor(t, time.Second, func() bool {
		sm.mu.Lock()
		defer sm.mu.Unlock()
		return sm.lastResult["target-a"].Status == ResultNoAction
	})
	if calls := client.snapshotCalls(); len(calls) != 0 {
		t.Fatalf("resolved current fault should not dispatch, calls=%v", calls)
	}
	if got := sm.lastResult["target-a"]; got.Message != "FAULT_ALREADY_RESOLVED" {
		t.Fatalf("last result mismatch: %+v", got)
	}
}

func TestRecoveryService_RetriesDispatchFailures(t *testing.T) {
	client := &recordingContainerClient{failures: 2}
	svc := NewRecoveryService(NewPlanRegistry(map[string]RecoveryPlan{
		"RP-1": {PlanID: "RP-1", InstructionIDs: []string{"K1"}, MaxRetries: 2, RetryBackoff: RetryBackoff{InitialMS: 1, MaxMS: 1}},
	}), client, nil, NewInMemoryStateManager(), RecoveryServiceConfig{QueueSize: 4})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.Start(ctx)

	if err := svc.SubmitNormalized(testEvent(EventStatusFiring, "RP-1")); err != nil {
		t.Fatalf("SubmitNormalized error: %v", err)
	}

	waitFor(t, time.Second, func() bool { return len(client.snapshotCalls()) == 3 })
	if got := len(client.snapshotCalls()); got != 3 {
		t.Fatalf("call count mismatch: got=%d want=3", got)
	}
}

func TestRecoveryService_RecheckWaitsForFreshStateAfterDispatch(t *testing.T) {
	checker := &freshBooleanChecker{}
	checker.set(false, true)

	client := &recordingContainerClient{
		onDispatch: func(instructionID string) {
			if instructionID != "K1" {
				return
			}
			go func() {
				time.Sleep(20 * time.Millisecond)
				checker.set(true, true)
			}()
		},
	}
	sm := NewInMemoryStateManager()
	svc := NewRecoveryService(NewPlanRegistry(map[string]RecoveryPlan{
		"RP-1": {
			PlanID:         "RP-1",
			InstructionIDs: []string{"K1", "CTRL_RECHECK_Communication_power_status_on", "K2"},
			MaxRetries:     0,
			RetryBackoff:   RetryBackoff{InitialMS: 1, MaxMS: 1},
		},
	}), client, checker, sm, RecoveryServiceConfig{
		QueueSize:            4,
		FreshRecheckTimeout:  time.Second,
		FreshRecheckInterval: 5 * time.Millisecond,
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.Start(ctx)

	if err := svc.SubmitNormalized(testEvent(EventStatusFiring, "RP-1")); err != nil {
		t.Fatalf("SubmitNormalized error: %v", err)
	}

	waitFor(t, time.Second, func() bool { return len(client.snapshotCalls()) == 2 })
	got := client.snapshotCalls()
	if got[0] != "K1" || got[1] != "K2" {
		t.Fatalf("calls out of order: %v", got)
	}
	waitFor(t, time.Second, func() bool {
		sm.mu.Lock()
		defer sm.mu.Unlock()
		return sm.lastResult["target-a"].Status == ResultSuccess
	})
}

func TestRecoveryService_LegacyErrorRecheckContinuesPlan(t *testing.T) {
	client := &recordingContainerClient{}
	sm := NewInMemoryStateManager()
	svc := NewRecoveryService(NewPlanRegistry(map[string]RecoveryPlan{
		"RP-LEGACY": {
			PlanID:         "RP-LEGACY",
			InstructionIDs: []string{"K1", "CTRL_RECHECK_error", "K2"},
			MaxRetries:     0,
			RetryBackoff:   RetryBackoff{InitialMS: 1, MaxMS: 1},
		},
	}), client, nil, sm, RecoveryServiceConfig{QueueSize: 4})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.Start(ctx)

	if err := svc.SubmitNormalized(testEvent(EventStatusFiring, "RP-LEGACY")); err != nil {
		t.Fatalf("SubmitNormalized error: %v", err)
	}

	waitFor(t, time.Second, func() bool { return len(client.snapshotCalls()) == 2 })
	got := client.snapshotCalls()
	if got[0] != "K1" || got[1] != "K2" {
		t.Fatalf("calls out of order: %v", got)
	}
	waitFor(t, time.Second, func() bool {
		sm.mu.Lock()
		defer sm.mu.Unlock()
		return sm.lastResult["target-a"].Status == ResultSuccess
	})
}

func TestRecoveryService_LegacyErrorRecheckStopsWhenFaultResolved(t *testing.T) {
	client := &recordingContainerClient{}
	sm := NewInMemoryStateManager()
	svc := NewRecoveryService(NewPlanRegistry(map[string]RecoveryPlan{
		"RP-LEGACY": {
			PlanID:         "RP-LEGACY",
			InstructionIDs: []string{"K1", "CTRL_WAIT_50ms", "CTRL_RECHECK_error", "K2"},
			MaxRetries:     0,
			RetryBackoff:   RetryBackoff{InitialMS: 1, MaxMS: 1},
		},
	}), client, nil, sm, RecoveryServiceConfig{QueueSize: 4})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.Start(ctx)

	if err := svc.SubmitNormalized(testEvent(EventStatusFiring, "RP-LEGACY")); err != nil {
		t.Fatalf("SubmitNormalized firing error: %v", err)
	}
	waitFor(t, time.Second, func() bool { return len(client.snapshotCalls()) == 1 })

	if err := svc.SubmitNormalized(testEvent(EventStatusResolved, "RP-LEGACY")); err != nil {
		t.Fatalf("SubmitNormalized resolved error: %v", err)
	}

	waitFor(t, time.Second, func() bool {
		sm.mu.Lock()
		defer sm.mu.Unlock()
		return sm.lastResult["target-a"].Status == ResultSuccess
	})
	if got := client.snapshotCalls(); len(got) != 1 || got[0] != "K1" {
		t.Fatalf("unexpected dispatch calls: %v", got)
	}
	if got := sm.lastResult["target-a"]; got.Message != "SUCCESS" {
		t.Fatalf("last result mismatch: %+v", got)
	}
}

func TestRecoveryService_ResolvedCancelsRunningPlan(t *testing.T) {
	started := make(chan struct{}, 1)
	client := &recordingContainerClient{block: true, started: started}
	sm := NewInMemoryStateManager()
	svc := NewRecoveryService(NewPlanRegistry(map[string]RecoveryPlan{
		"RP-1": {PlanID: "RP-1", InstructionIDs: []string{"K1", "K2"}, MaxRetries: 0, TimeoutMS: 5000, RetryBackoff: RetryBackoff{InitialMS: 1, MaxMS: 1}},
	}), client, nil, sm, RecoveryServiceConfig{QueueSize: 4})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.Start(ctx)

	if err := svc.SubmitNormalized(testEvent(EventStatusFiring, "RP-1")); err != nil {
		t.Fatalf("SubmitNormalized firing error: %v", err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for dispatch to start")
	}

	if err := svc.SubmitNormalized(testEvent(EventStatusResolved, "RP-1")); err != nil {
		t.Fatalf("SubmitNormalized resolved error: %v", err)
	}

	waitFor(t, time.Second, func() bool {
		sm.mu.Lock()
		defer sm.mu.Unlock()
		return sm.lastResult["target-a"].Status == ResultCanceled
	})
	if got := len(client.snapshotCalls()); got != 1 {
		t.Fatalf("expected no second instruction after cancel, calls=%v", client.snapshotCalls())
	}
}

func TestRecoveryService_NoPlanIDReportsNoAction(t *testing.T) {
	sm := NewInMemoryStateManager()
	svc := NewRecoveryService(NewPlanRegistry(nil), &recordingContainerClient{}, nil, sm, RecoveryServiceConfig{QueueSize: 1})

	ev := testEvent(EventStatusFiring, "")
	ev.Metadata = map[string]interface{}{"status": EventStatusFiring}
	if err := svc.SubmitNormalized(ev); err != nil {
		t.Fatalf("SubmitNormalized error: %v", err)
	}
	if sm.lastResult["target-a"].Status != ResultNoAction {
		t.Fatalf("last status mismatch: %+v", sm.lastResult["target-a"])
	}
}

func TestRecoveryService_LogExecutorWithoutInstructionsReportsSuccess(t *testing.T) {
	client := &recordingContainerClient{}
	sm := NewInMemoryStateManager()
	svc := NewRecoveryService(NewPlanRegistry(map[string]RecoveryPlan{
		"RP-LOG": {PlanID: "RP-LOG", Description: "log-only recovery", Executor: "log"},
	}), client, nil, sm, RecoveryServiceConfig{QueueSize: 1})

	if err := svc.SubmitNormalized(testEvent(EventStatusFiring, "RP-LOG")); err != nil {
		t.Fatalf("SubmitNormalized error: %v", err)
	}

	got := sm.lastResult["target-a"]
	if got.Status != ResultSuccess {
		t.Fatalf("last status mismatch: %+v", got)
	}
	if got.Message != "LOG_ONLY" {
		t.Fatalf("message mismatch: %+v", got)
	}
	if calls := client.snapshotCalls(); len(calls) != 0 {
		t.Fatalf("log executor should not dispatch instructions, calls=%v", calls)
	}
}

func testEvent(status, planID string) NormalizedEvent {
	metadata := map[string]interface{}{"status": status}
	if planID != "" {
		metadata["recovery_plan_ids"] = []string{planID}
		metadata["primary_recovery_plan_id"] = planID
	}
	return NormalizedEvent{
		TraceID:     "trace-a",
		FaultTreeID: "TREE-A",
		FaultCode:   "FAULT-A",
		TargetID:    "target-a",
		Status:      status,
		Metadata:    metadata,
	}
}

func waitFor(t *testing.T, timeout time.Duration, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met before timeout")
}

func TestBranchSwitchCancelsOldQueuedPlan(t *testing.T) {
	svc := NewRecoveryService(NewPlanRegistry(map[string]RecoveryPlan{
		"CAN": {InstructionIDs: []string{"K50011"}}, "AD": {InstructionIDs: []string{"K50166", "K50011"}},
	}), &recordingContainerClient{}, nil, nil, RecoveryServiceConfig{QueueSize: 4})
	ev := NormalizedEvent{Status: EventStatusFiring, TargetID: "heater", FaultTreeID: "TREE-005", FaultCode: "heater", Metadata: map[string]interface{}{"recovery_plan_ids": []string{"CAN"}}}
	if err := svc.SubmitNormalized(ev); err != nil {
		t.Fatal(err)
	}
	old := svc.queued[taskKey(ev, "CAN")]
	if old == nil {
		t.Fatal("missing CAN task")
	}
	ev.Metadata = map[string]interface{}{"recovery_plan_ids": []string{"AD"}, "superseded_recovery_plan_ids": []string{"CAN"}}
	if err := svc.SubmitNormalized(ev); err != nil {
		t.Fatal(err)
	}
	if old.ctx.Err() == nil {
		t.Fatal("superseded CAN task must be canceled")
	}
	if len(svc.queued) != 1 || svc.queued[taskKey(ev, "AD")] == nil {
		t.Fatal("only AD should remain queued")
	}
	svc.cancelAll("test finished")
}
