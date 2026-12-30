package recovery

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

type starTrackerChecker struct {
	on            bool
	missingSecond bool
	checked       []string
}

func (c *starTrackerChecker) CheckBoolean(_ context.Context, key string) (bool, bool, error) {
	c.checked = append(c.checked, key)
	if key == "StarTracker2_power_status" && c.missingSecond {
		return false, false, nil
	}
	return c.on, true, nil
}

func TestStarTrackerSharedPlanChecksBothDevices(t *testing.T) {
	registry, err := LoadPlanRegistry(filepath.Join("..", "..", "configs", "recovery_plan_mapping_template.json"))
	if err != nil {
		t.Fatal(err)
	}
	plan, ok := registry.Get("RP-026")
	if !ok {
		t.Fatal("missing plan")
	}
	// 保留实际计划的全部控制和指令，仅省去硬件等待以验证执行路径。
	var steps []string
	for _, step := range plan.InstructionIDs {
		if !strings.HasPrefix(step, "CTRL_WAIT_") {
			steps = append(steps, step)
		}
	}
	plan.InstructionIDs = steps
	plan.MaxRetries = 0
	for _, missing := range []bool{false, true} {
		checker := &starTrackerChecker{missingSecond: missing}
		client := &recordingContainerClient{onDispatch: func(cmd string) { checker.on = cmd == "K51005" }}
		svc := NewRecoveryService(registry, client, checker, nil, RecoveryServiceConfig{})
		err := svc.executePlan(context.Background(), NormalizedEvent{}, plan)
		if missing {
			if err == nil || len(client.snapshotCalls()) != 1 {
				t.Fatal("missing tracker2 state must prevent next power command")
			}
		} else {
			calls := client.snapshotCalls()
			if err != nil || len(calls) != 2 || calls[0] != "K51006" || calls[1] != "K51005" {
				t.Fatalf("shared commands: %v %v", calls, err)
			}
			if strings.Join(checker.checked, ",") != "StarTracker1_power_status,StarTracker2_power_status,StarTracker1_power_status,StarTracker2_power_status" {
				t.Fatalf("checks: %v", checker.checked)
			}
		}
	}
}
