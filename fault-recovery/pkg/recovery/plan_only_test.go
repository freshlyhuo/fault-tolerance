package recovery

import (
	"bytes"
	"log"
	"strings"
	"testing"
)

func TestPlanOnlyPrintsWithoutQueuingOrDispatching(t *testing.T) {
	var output bytes.Buffer
	old := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(old)
	client := &recordingContainerClient{}
	service := NewRecoveryService(NewPlanRegistry(map[string]RecoveryPlan{
		"RP-TEST": {InstructionIDs: []string{"K50032", "CTRL_RECHECK_error"}},
	}), client, nil, nil, RecoveryServiceConfig{PlanOnly: true})
	err := service.SubmitNormalized(NormalizedEvent{
		Status: EventStatusFiring, TargetID: "battery", FaultCode: "test",
		Metadata: map[string]interface{}{"recovery_plan_ids": []string{"RP-TEST"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(service.queue) != 0 || len(client.snapshotCalls()) != 0 {
		t.Fatal("plan-only scheduled execution")
	}
	for _, want := range []string{"[recovery][plan-only]", "executed=false", "RP-TEST", "K50032", "CTRL_RECHECK_error"} {
		if !strings.Contains(output.String(), want) {
			t.Fatalf("missing %q in %s", want, output.String())
		}
	}
	output.Reset()
	if err := service.SubmitNormalized(NormalizedEvent{Status: EventStatusResolved, TargetID: "battery", FaultCode: "test"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), "[recovery][plan-only]") {
		t.Fatal("resolved event printed a new plan")
	}
}
