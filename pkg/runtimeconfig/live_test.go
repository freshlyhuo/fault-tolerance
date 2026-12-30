package runtimeconfig_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	fd "fault-diagnosis/pkg/configrpc"
	"fault-diagnosis/pkg/models"
	frconfig "fault-tolerance/fault-recovery/pkg/config"
	fr "fault-tolerance/fault-recovery/pkg/configrpc"
	"fault-tolerance/fault-recovery/pkg/recovery"
	"fault-tolerance/pkg/confighub"
	"fault-tolerance/pkg/runtimeconfig"
	hmconfig "health-monitor/pkg/config"
)

func crc(data string) string {
	v := uint16(0xffff)
	for _, b := range []byte(data) {
		v ^= uint16(b) << 8
		for i := 0; i < 8; i++ {
			if v&0x8000 != 0 {
				v = v<<1 ^ 0x1021
			} else {
				v <<= 1
			}
		}
	}
	return fmt.Sprintf("%04X", v)
}

func publication(module, version, data, checksum string) []byte {
	raw, _ := json.Marshal(fd.UpdateConfigRequest{ModuleName: module, Version: version, Checksum: checksum, ConfigData: data})
	return raw
}

func TestPublications_ActivateAllThreeConfigsAndPreserveValidStateOnFailure(t *testing.T) {
	dir := t.TempDir()
	thresholdPath, treePath, planPath := filepath.Join(dir, "thresholds.json"), filepath.Join(dir, "trees.json"), filepath.Join(dir, "plans.json")
	t.Setenv("HM_THRESHOLD_CONFIG", thresholdPath)
	t.Setenv("FD_FAULT_TREE_CONFIG", treePath)
	t.Setenv("FR_RECOVERY_PLAN_CONFIG", planPath)
	hmconfig.ResetThresholdCachesForTest()
	frconfig.ResetRecoveryPlanConfigStatusForTest()
	t.Cleanup(hmconfig.ResetThresholdCachesForTest)
	t.Cleanup(frconfig.ResetRecoveryPlanConfigStatusForTest)
	initial := `{"fault_tree_id":"TREE","top_events":[{"event_id":"TOP","fault_code":"OLD","gate_type":"BASIC","children":["BASE"]}],"basic_events":[{"event_id":"BASE","alert_id":"ALERT-OLD"}]}`
	if err := os.WriteFile(treePath, []byte(initial), 0600); err != nil {
		t.Fatal(err)
	}
	d, err := runtimeconfig.NewDiagnosis(treePath, nil)
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan *models.DiagnosisResult, 8)
	d.SetCallback(func(result *models.DiagnosisResult, mapping map[string]string) {
		if mapping["BASE"] != "ALERT-NEW" {
			t.Errorf("stale mapping: %v", mapping)
		}
		results <- result
	})
	svc := recovery.NewRecoveryService(recovery.NewPlanRegistry(nil), nil, nil, nil, recovery.RecoveryServiceConfig{PlanOnly: true})
	hub := confighub.NewConfigHubServerWithServices("", nil, fd.NewRuntimeConfigServiceWithUpdater(d),
		fr.NewRuntimeConfigServiceWithUpdater(runtimeconfig.NewRecovery(planPath, svc)))
	threshold := `{"node":{"cpu_usage_max":42.5}}`
	next := strings.ReplaceAll(strings.ReplaceAll(initial, "OLD", "NEW"), "ALERT-OLD", "ALERT-NEW")
	plan := `{"version":"v2","plans":{"RP":{"executor":"log","description":"updated"}}}`
	for _, tc := range []struct{ module, data string }{
		{"fault_tolerance/health_monitor", threshold}, {fd.DefaultModuleName, next}, {fr.DefaultModuleName, plan},
	} {
		if err := hub.HandlePublishPayload(publication(tc.module, "v2", tc.data, crc(tc.data))); err != nil {
			t.Fatal(err)
		}
	}
	if got := hmconfig.GetThresholdConfig().Node.CPUUsageMax; got != 42.5 {
		t.Fatalf("threshold=%v", got)
	}
	d.ProcessAlert(&models.AlertEvent{AlertID: "ALERT-OLD", Status: models.AlertStatusFiring, Source: "test"})
	if len(results) != 0 {
		t.Fatal("retired alert still routed")
	}
	d.ProcessAlert(&models.AlertEvent{AlertID: "ALERT-NEW", Status: models.AlertStatusFiring, Source: "test"})
	if len(results) != 1 {
		t.Fatalf("new tree did not diagnose: results=%d", len(results))
	}
	if result := <-results; result.FaultCode != "NEW" {
		t.Fatalf("fault code=%s", result.FaultCode)
	}
	// A missing edge passes JSON decoding but must fail before persistence.
	brokenTree := strings.Replace(next, `"children":["BASE"]`, `"children":["MISSING"]`, 1)
	brokenPlan := `{"version":"v3","plans":{"RP":{"instruction_id":123}}}`
	for _, tc := range []struct{ module, data, checksum string }{
		{fd.DefaultModuleName, brokenTree, crc(brokenTree)},
		{fd.DefaultModuleName, initial, "BAD-CHECKSUM"},
		{fr.DefaultModuleName, brokenPlan, crc(brokenPlan)},
		{"fault_tolerance/health_monitor", `{"node":`, crc(`{"node":`)},
	} {
		if err := hub.HandlePublishPayload(publication(tc.module, "v3", tc.data, tc.checksum)); err == nil {
			t.Fatalf("accepted invalid %s", tc.module)
		}
	}
	for path, want := range map[string]string{treePath: next, planPath: plan} {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != want {
			t.Fatalf("active file changed after rejection: %s err=%v", path, err)
		}
	}
	if d.GetFaultTreeConfigStatus().CurrentVersion != "v2" || frconfig.GetRecoveryPlanConfigStatus().CurrentVersion != "v2" || hmconfig.GetThresholdConfigStatus().CurrentVersion != "v2" {
		t.Fatal("rejected update changed active version")
	}
	if hmconfig.GetThresholdConfig().Node.CPUUsageMax != 42.5 {
		t.Fatal("rejected update replaced active thresholds")
	}
	d.ProcessAlert(&models.AlertEvent{AlertID: "ALERT-NEW", Status: models.AlertStatusResolved, Source: "test"})
	if len(results) != 1 {
		t.Fatal("rejected update replaced active diagnosis engine")
	}
}
