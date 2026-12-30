package recovery

import (
	"context"
	"errors"
	"testing"
)

func TestDecodeDispatchResponse_SeparatesSerialAndMicroserviceResults(t *testing.T) {
	cases := []struct {
		name, body string
		wantErr    bool
	}{
		{"legacy serial", `{"ok":true,"data":{"decision":{"allow":true},"sent":true,"bytes":15}}`, false},
		{"serial incomplete", `{"ok":true,"data":{"decision":{"allow":true},"sent":false,"bytes":0}}`, true},
		{"microservice business succeeded", `{"ok":true,"data":{"executor":"microservice","decision":{"allow":true},"execution_status":"SUCCEEDED","transport_status":"REPLIED","effect_status":"UNCONFIRMED"}}`, false},
		{"microservice unknown", `{"ok":true,"data":{"executor":"microservice","decision":{"allow":true},"execution_status":"UNKNOWN","transport_status":"REPLIED"}}`, true},
		{"microservice dry run", `{"ok":true,"data":{"executor":"microservice","decision":{"allow":true},"execution_status":"DRY_RUN"}}`, true},
		{"unknown executor", `{"ok":true,"data":{"executor":"other","decision":{"allow":true},"sent":true,"bytes":15}}`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := decodeDispatchResponse([]byte(tc.body))
			if (err != nil) != tc.wantErr {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestDecodeDispatchResponse_PreservesRetryPolicy(t *testing.T) {
	_, err := decodeDispatchResponse([]byte(`{"ok":false,"error_code":"NOT_IMPLEMENTED","error":"parameters unconfirmed","retryable":false}`))
	var policy interface{ Retryable() bool }
	if !errors.As(err, &policy) || policy.Retryable() {
		t.Fatalf("lost retry policy: %v", err)
	}
}

type policyContainerClient struct {
	calls     int
	ids       []string
	retryable bool
}

func (c *policyContainerClient) Dispatch(ctx context.Context, _ string, _ map[string]float64) (DispatchResponse, error) {
	c.calls++
	meta, err := metadataForDispatch(ctx)
	if err != nil {
		return DispatchResponse{}, err
	}
	c.ids = append(c.ids, meta.RequestID)
	if c.calls == 1 {
		return DispatchResponse{}, &DispatchError{Code: "TEST", Message: "failure", CanRetry: c.retryable}
	}
	return DispatchResponse{}, nil
}

func TestExecuteWithRetry_MicroservicePolicyAndStableRequestID(t *testing.T) {
	for _, retryable := range []bool{false, true} {
		t.Run(map[bool]string{false: "permanent", true: "transient"}[retryable], func(t *testing.T) {
			c := &policyContainerClient{retryable: retryable}
			svc := NewRecoveryService(NewPlanRegistry(nil), c, nil, nil, RecoveryServiceConfig{})
			ev := NormalizedEvent{TraceID: "episode-1", TargetID: "device-1", FaultCode: "fault"}
			plan := RecoveryPlan{PlanID: "RP-TEST", MaxRetries: 2, RetryBackoff: RetryBackoff{InitialMS: 1, MaxMS: 1}}
			err := svc.executeWithRetry(context.Background(), ev, plan, 0, "K50003", &planExecutionState{})
			if retryable {
				if err != nil || c.calls != 2 || c.ids[0] != c.ids[1] {
					t.Fatalf("err=%v calls=%d ids=%v", err, c.calls, c.ids)
				}
			} else if err == nil || c.calls != 1 {
				t.Fatalf("permanent failure retried: calls=%d err=%v", c.calls, err)
			}
			other, err := metadataForDispatch(instructionContext(context.Background(), ev, plan.PlanID, 1))
			if err != nil || other.RequestID == c.ids[0] {
				t.Fatal("different steps shared request ID")
			}
		})
	}
}

type unconfirmedContainerClient struct{}

func (unconfirmedContainerClient) Dispatch(context.Context, string, map[string]float64) (DispatchResponse, error) {
	return DispatchResponse{Executor: "microservice", ExecutionStatus: "SUCCEEDED", TransportStatus: "REPLIED", EffectStatus: "UNCONFIRMED"}, nil
}

func TestRunTask_MicroserviceReplyDoesNotMarkTargetHealthy(t *testing.T) {
	state := NewInMemoryStateManager()
	svc := NewRecoveryService(NewPlanRegistry(nil), unconfirmedContainerClient{}, nil, state, RecoveryServiceConfig{})
	ev := NormalizedEvent{TraceID: "episode", TargetID: "device", FaultCode: "fault"}
	plan := RecoveryPlan{PlanID: "RP-TEST", InstructionIDs: []string{"K50003"}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	task := &recoveryTask{event: ev, plan: plan, key: taskKey(ev, plan.PlanID), ctx: ctx, cancel: cancel}
	svc.queued[task.key] = task
	svc.runTask(task)
	result := state.lastResult[ev.TargetID]
	if result.Status != ResultUnconfirmed || state.states[ev.TargetID] == StateHealthy {
		t.Fatalf("unconfirmed interface reply marked healthy: result=%+v state=%s", result, state.states[ev.TargetID])
	}
}
