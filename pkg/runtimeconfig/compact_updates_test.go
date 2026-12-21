package runtimeconfig_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	fdconfig "fault-diagnosis/pkg/config"
	fd "fault-diagnosis/pkg/configrpc"
	"fault-diagnosis/pkg/models"
	frconfig "fault-tolerance/fault-recovery/pkg/config"
	fr "fault-tolerance/fault-recovery/pkg/configrpc"
	"fault-tolerance/fault-recovery/pkg/recovery"
	"fault-tolerance/pkg/confighub"
	"fault-tolerance/pkg/runtimeconfig"
	hmconfig "health-monitor/pkg/config"
)

func TestCompactUpdates_AllModulesPreserveChecksumAcrossFormattingAndRestart(t *testing.T) {
	dir := t.TempDir()
	paths := []string{filepath.Join(dir, "thresholds.json"), filepath.Join(dir, "trees.json"), filepath.Join(dir, "plans.json")}
	for i, env := range []string{"HM_THRESHOLD_CONFIG", "FD_FAULT_TREE_CONFIG", "FR_RECOVERY_PLAN_CONFIG"} {
		t.Setenv(env, paths[i])
	}
	hmconfig.ResetThresholdCachesForTest()
	frconfig.ResetRecoveryPlanConfigStatusForTest()
	t.Cleanup(hmconfig.ResetThresholdCachesForTest)
	t.Cleanup(frconfig.ResetRecoveryPlanConfigStatusForTest)
	const tree = `{"fault_tree_id":"TREE","top_events":[{"event_id":"TOP","fault_code":"FAULT","gate_type":"BASIC","children":["BASE"]}],"basic_events":[{"event_id":"BASE","alert_id":"ALERT"}],"description":"old"}`
	initial := []string{`{"node":{"cpu_usage_max":80}}`, tree, `{"version":"v1","plans":{"RP":{"executor":"log"}}}`}
	for i, raw := range initial {
		if err := os.WriteFile(paths[i], []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
	}
	d, err := runtimeconfig.NewDiagnosis(paths[1], nil)
	if err != nil {
		t.Fatal(err)
	}
	results := 0
	d.SetCallback(func(*models.DiagnosisResult, map[string]string) { results++ })
	svc := recovery.NewRecoveryService(recovery.NewPlanRegistry(nil), nil, nil, nil, recovery.RecoveryServiceConfig{PlanOnly: true})
	r := runtimeconfig.NewRecovery(paths[2], svc)
	hub := confighub.NewConfigHubServerWithServices("", nil, fd.NewRuntimeConfigServiceWithUpdater(d), fr.NewRuntimeConfigServiceWithUpdater(r))
	status := []func() (string, string){
		func() (string, string) {
			s := hmconfig.GetThresholdConfigStatus()
			return s.CurrentVersion, s.CurrentChecksum
		},
		func() (string, string) { s := d.GetFaultTreeConfigStatus(); return s.CurrentVersion, s.CurrentChecksum },
		func() (string, string) {
			s := r.GetRecoveryPlanConfigStatus()
			return s.CurrentVersion, s.CurrentChecksum
		},
	}
	// These lexical forms must survive compaction; decode/marshal would change them.
	const suffix = `,"label":"two words 中文","escaped":"\u4e2d","number":9007199254740993,"decimal":1.00,"exponent":1e+03}`
	next := []string{
		`{"node":{"cpu_usage_max":42.50}` + suffix,
		strings.TrimSuffix(strings.Replace(tree, `"old"`, `"new"`, 1), "}") + suffix,
		`{"version":"v2","plans":{"RP":{"executor":"log","description":"new"}}` + suffix,
	}
	modules := []string{"fault_tolerance/health_monitor", fd.DefaultModuleName, fr.DefaultModuleName}
	for i, module := range modules {
		t.Run(module, func(t *testing.T) {
			var pretty bytes.Buffer
			if err := json.Indent(&pretty, []byte(next[i]), "", "  "); err != nil {
				t.Fatal(err)
			}
			pretty.WriteByte('\n')
			body := pretty.String()
			if err := hub.HandlePublishPayload(publication(module, "v2", body, strings.ToLower(crc(next[i])))); err != nil {
				t.Fatalf("compact checksum rejected for formatted JSON: %v", err)
			}
			if _, got := status[i](); got != crc(next[i]) {
				t.Fatalf("checksum=%s want=%s", got, crc(next[i]))
			}
			before, err := os.ReadFile(paths[i])
			if err != nil {
				t.Fatal(err)
			}
			if i != 0 && string(before) != next[i] {
				t.Fatalf("expected compact persisted body, got %s", before)
			}
			if i == 1 {
				d.ProcessAlert(&models.AlertEvent{AlertID: "ALERT", Status: models.AlertStatusFiring, Source: "test"})
				if results != 1 {
					t.Fatalf("diagnoses=%d want=1", results)
				}
			}
			// A different message version and whitespace are not a configuration change.
			if err := hub.HandlePublishPayload(publication(module, "v3", next[i], crc(next[i]))); err != nil {
				t.Fatal(err)
			}
			if version, _ := status[i](); version != "v2" {
				t.Fatalf("unchanged checksum changed version to %s", version)
			}
			// A CRC computed over indentation must not be accepted.
			if crc(body) == crc(next[i]) {
				t.Fatal("fixture needs distinct raw and compact CRCs")
			}
			if err := hub.HandlePublishPayload(publication(module, "v4", body, crc(body))); err == nil {
				t.Fatal("accepted checksum of noncompact input")
			}
			after, err := os.ReadFile(paths[i])
			if err != nil || !bytes.Equal(before, after) {
				t.Fatalf("unchanged/rejected update rewrote file: %v", err)
			}
			if i == 1 {
				d.ProcessAlert(&models.AlertEvent{AlertID: "ALERT", Status: models.AlertStatusFiring, Source: "test"})
				if results != 1 {
					t.Fatal("duplicate update reset diagnosis state")
				}
			}
		})
	}
	if hmconfig.GetThresholdConfig().Node.CPUUsageMax != 42.5 {
		t.Fatal("new thresholds are not active")
	}
	// Simulate startup status reconstruction from the actual persisted files.
	hmconfig.ResetThresholdCachesForTest()
	fdconfig.SetFaultTreeConfigPath(paths[1])
	frconfig.ResetRecoveryPlanConfigStatusForTest()
	for i, get := range status {
		if _, got := get(); got != crc(next[i]) {
			t.Fatalf("module %s checksum changed after restart: %s", modules[i], got)
		}
	}
}
