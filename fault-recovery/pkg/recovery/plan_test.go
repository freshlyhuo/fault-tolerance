package recovery

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadPlanRegistrySupportsTemplateMetaFormat(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "plans.json")
	data := `{
		"_meta": {"active_version": "V1"},
		"plans": {
			"RP-1": {
				"description": "restart",
				"instruction_id": ["K1", "CTRL_WAIT_1ms"],
				"executor": "repair_container",
				"timeout_ms": 100,
				"max_retries": 2,
				"retry_backoff": {"initial_ms": 1, "max_ms": 2}
			}
		}
	}`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatalf("write plan config failed: %v", err)
	}

	registry, err := LoadPlanRegistry(path)
	if err != nil {
		t.Fatalf("LoadPlanRegistry error: %v", err)
	}
	plan, ok := registry.Get("RP-1")
	if !ok {
		t.Fatal("expected RP-1")
	}
	if plan.PlanID != "RP-1" {
		t.Fatalf("PlanID mismatch: %s", plan.PlanID)
	}
	if len(plan.InstructionIDs) != 2 || plan.InstructionIDs[0] != "K1" {
		t.Fatalf("InstructionIDs mismatch: %v", plan.InstructionIDs)
	}
}

func TestLoadPlanRegistryCurrentTemplate(t *testing.T) {
	registry, err := LoadPlanRegistry("../../configs/recovery_plan_mapping_template.json")
	if err != nil {
		t.Fatalf("LoadPlanRegistry current template error: %v", err)
	}
	plan, ok := registry.Get("RP-004")
	if !ok {
		t.Fatal("expected RP-004 in current template")
	}
	if len(plan.InstructionIDs) == 0 || plan.InstructionIDs[0] != "K50166" {
		t.Fatalf("RP-004 instruction mismatch: %v", plan.InstructionIDs)
	}
}

func TestResolvePlanConfigPathUsesEnvDefault(t *testing.T) {
	t.Setenv("FR_RECOVERY_PLAN_CONFIG", "/tmp/custom-plan.json")
	if got := ResolvePlanConfigPath(""); got != "/tmp/custom-plan.json" {
		t.Fatalf("ResolvePlanConfigPath env mismatch: %s", got)
	}
	if got := ResolvePlanConfigPath("explicit.json"); got != "explicit.json" {
		t.Fatalf("ResolvePlanConfigPath explicit mismatch: %s", got)
	}

	t.Setenv("FR_RECOVERY_PLAN_CONFIG", "")
	if got := ResolvePlanConfigPath(""); !strings.Contains(got, "recovery_plan_mapping_template.json") {
		t.Fatalf("ResolvePlanConfigPath default mismatch: %s", got)
	}
}
