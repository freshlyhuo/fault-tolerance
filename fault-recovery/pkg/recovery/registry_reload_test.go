package recovery

import "testing"

func TestReplacePlanRegistry_PreservesQueuedPlanAndUpdatesNewTasks(t *testing.T) {
	old := NewPlanRegistry(map[string]RecoveryPlan{"RP": {InstructionIDs: []string{"OLD"}}})
	s := NewRecoveryService(old, nil, nil, nil, RecoveryServiceConfig{})
	submit := func(target string) {
		t.Helper()
		if err := s.SubmitNormalized(NormalizedEvent{Status: EventStatusFiring, TargetID: target,
			Metadata: map[string]interface{}{"recovery_plan_ids": []string{"RP"}}}); err != nil {
			t.Fatal(err)
		}
	}
	submit("before")
	s.ReplacePlanRegistry(NewPlanRegistry(map[string]RecoveryPlan{"RP": {InstructionIDs: []string{"NEW"}}}))
	submit("after")
	for _, want := range []string{"OLD", "NEW"} {
		task := <-s.queue
		defer task.cancel()
		if task.plan.InstructionIDs[0] != want {
			t.Fatalf("task plan=%v want=%s", task.plan.InstructionIDs, want)
		}
	}
}
