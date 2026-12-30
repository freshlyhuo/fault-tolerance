package runtimeconfig_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	fd "fault-diagnosis/pkg/configrpc"
	frconfig "fault-tolerance/fault-recovery/pkg/config"
	fr "fault-tolerance/fault-recovery/pkg/configrpc"
	"fault-tolerance/fault-recovery/pkg/recovery"
	"fault-tolerance/pkg/runtimeconfig"
	hmconfig "health-monitor/pkg/config"
	hm "health-monitor/pkg/configrpc"
)

type sampleCase struct {
	Name            string `json:"name"`
	Body            string `json:"body"`
	Publication     string `json:"publication"`
	RPCRequest      string `json:"rpc_request"`
	StartupResponse string `json:"startup_response"`
	Checksum        string `json:"checksum"`
	ExpectedCode    int    `json:"expected_status_code"`
}

type sampleModule struct {
	Name       string       `json:"name"`
	ConfigID   string       `json:"config_id"`
	ModuleName string       `json:"module_name"`
	Topic      string       `json:"topic"`
	Cases      []sampleCase `json:"cases"`
}

func loadSampleManifest(t *testing.T) (string, []sampleModule) {
	t.Helper()
	root, err := filepath.Abs("../../testdata/config_board_test")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Modules []sampleModule `json:"modules"`
	}
	if err := json.Unmarshal(readSample(t, root, "manifest.json"), &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Modules) != 3 {
		t.Fatalf("sample modules=%d", len(manifest.Modules))
	}
	return root, manifest.Modules
}

func readSample(t *testing.T, root, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestConfigSamples_UpdateAndRejectionPreserveActiveConfiguration(t *testing.T) {
	root, modules := loadSampleManifest(t)
	active := t.TempDir()
	paths := make(map[string]string)
	for _, module := range modules {
		paths[module.Name] = filepath.Join(active, module.Name+".json")
		if err := os.WriteFile(paths[module.Name], readSample(t, root, module.Name+"-base.json"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HM_THRESHOLD_CONFIG", paths["health"])
	t.Setenv("FD_FAULT_TREE_CONFIG", paths["diagnosis"])
	t.Setenv("FR_RECOVERY_PLAN_CONFIG", paths["recovery"])
	hmconfig.ResetThresholdCachesForTest()
	frconfig.ResetRecoveryPlanConfigStatusForTest()
	t.Cleanup(hmconfig.ResetThresholdCachesForTest)
	t.Cleanup(frconfig.ResetRecoveryPlanConfigStatusForTest)
	diagnosis, err := runtimeconfig.NewDiagnosis(paths["diagnosis"], nil)
	if err != nil {
		t.Fatal(err)
	}
	recoveryService := recovery.NewRecoveryService(recovery.NewPlanRegistry(nil), nil, nil, nil, recovery.RecoveryServiceConfig{PlanOnly: true})
	healthRPC := hm.NewRuntimeConfigService()
	diagnosisRPC := fd.NewRuntimeConfigServiceWithUpdater(diagnosis)
	recoveryRPC := fr.NewRuntimeConfigServiceWithUpdater(runtimeconfig.NewRecovery(paths["recovery"], recoveryService))
	apply := func(module string, raw []byte) int {
		switch module {
		case "health":
			return healthRPC.HandleUpdateConfigPayload(raw).StatusCode
		case "diagnosis":
			return diagnosisRPC.HandleUpdateConfigPayload(raw).StatusCode
		case "recovery":
			return recoveryRPC.HandleUpdateConfigPayload(raw).StatusCode
		default:
			t.Fatalf("unknown sample module %s", module)
			return -1
		}
	}
	status := func(module string) (string, string) {
		switch module {
		case "health":
			s := hmconfig.GetThresholdConfigStatus()
			return s.CurrentVersion, s.CurrentChecksum
		case "diagnosis":
			s := diagnosis.GetFaultTreeConfigStatus()
			return s.CurrentVersion, s.CurrentChecksum
		default:
			s := frconfig.GetRecoveryPlanConfigStatus()
			return s.CurrentVersion, s.CurrentChecksum
		}
	}
	for _, module := range modules {
		t.Run(module.Name, func(t *testing.T) {
			if len(module.Cases) != 5 {
				t.Fatalf("cases=%d", len(module.Cases))
			}
			for _, item := range module.Cases {
				t.Run(item.Name, func(t *testing.T) {
					oldVersion, oldCRC := status(module.Name)
					before := readSample(t, active, module.Name+".json")
					raw := readSample(t, root, item.RPCRequest)
					if code := apply(module.Name, raw); code != item.ExpectedCode {
						t.Fatalf("status_code=%d want=%d", code, item.ExpectedCode)
					}
					after := readSample(t, active, module.Name+".json")
					newVersion, newCRC := status(module.Name)
					if item.ExpectedCode != 0 {
						if !bytes.Equal(before, after) || oldVersion != newVersion || oldCRC != newCRC {
							t.Fatal("rejected sample changed active file or configuration status")
						}
						return
					}
					var request hm.UpdateConfigRequest
					if err := json.Unmarshal(raw, &request); err != nil {
						t.Fatal(err)
					}
					wantVersion := request.Version
					if strings.EqualFold(oldCRC, item.Checksum) {
						wantVersion = oldVersion
						if !bytes.Equal(before, after) {
							t.Fatal("unchanged checksum rewrote the active configuration")
						}
					}
					if newVersion != wantVersion || !strings.EqualFold(newCRC, item.Checksum) {
						t.Fatalf("active version=%s crc=%s", newVersion, newCRC)
					}
					if module.Name != "health" && !bytes.Equal(after, readSample(t, root, item.Body)) {
						t.Fatal("accepted sample was not persisted")
					}
					if module.Name == "health" && item.Name == "next" {
						min := hmconfig.GetThresholdConfig().Power.TMEZD01095CjBBatteryVolt.Min
						if min == nil || *min != 22 {
							t.Fatal("updated battery threshold not active")
						}
					}
				})
			}
		})
	}
}

func TestConfigSamples_PublicationsAndStartupRepliesMatchBodies(t *testing.T) {
	root, modules := loadSampleManifest(t)
	for _, module := range modules {
		if module.Topic != "/configCenter/server/"+module.ModuleName {
			t.Fatalf("unexpected topic for %s", module.Name)
		}
		for _, item := range module.Cases {
			body := readSample(t, root, item.Body)
			var publication map[string]string
			if err := json.Unmarshal(readSample(t, root, item.Publication), &publication); err != nil {
				t.Fatal(err)
			}
			if len(publication) != 2 || publication["config_data"] != string(body) || publication["checksum"] != item.Checksum {
				t.Fatalf("incorrect publication: %s", item.Publication)
			}
			matches := strings.EqualFold(crc(string(body)), item.Checksum)
			if matches != (item.Name != "bad-checksum") {
				t.Fatalf("incorrect CRC case: %s", item.Publication)
			}
			if item.ExpectedCode == 0 {
				var response struct {
					Checksum string `json:"checksum"`
					Data     string `json:"config_data"`
				}
				if err := json.Unmarshal(readSample(t, root, item.StartupResponse), &response); err != nil || response.Data != string(body) || !strings.EqualFold(strings.TrimPrefix(response.Checksum, "0x"), item.Checksum) {
					t.Fatalf("incorrect startup response: %s err=%v", item.StartupResponse, err)
				}
			}
		}
	}
	if string(readSample(t, root, "unchanged.response.json")) != `{"compact_config":null}` {
		t.Fatal("compatible unchanged JSON sample must contain compact_config:null")
	}
	if len(readSample(t, root, "unchanged.response.empty")) != 0 {
		t.Fatal("checksum-equal RPC sample must have zero Param/Data body bytes")
	}
	if string(readSample(t, root, "unchanged.response.object.json")) != `{}` {
		t.Fatal("checksum-equal object sample must be {}")
	}
	// Validate all delivered bytes against their manifest, including intentionally
	// malformed bodies which are stored as .txt rather than misleading .json.
	for _, line := range strings.Split(strings.TrimSpace(string(readSample(t, root, "SHA256SUMS"))), "\n") {
		digest, name, found := strings.Cut(line, "  ")
		if !found || fmt.Sprintf("%x", sha256.Sum256(readSample(t, root, name))) != digest {
			t.Fatalf("invalid sample checksum entry: %s", line)
		}
	}
}
