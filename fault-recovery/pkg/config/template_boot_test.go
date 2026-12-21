package config

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestRecoveryPlanTemplate_ProvidesBootChecksum(t *testing.T) {
	path, err := filepath.Abs("../../configs/recovery_plan_mapping_template.json")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ResetRecoveryPlanConfigStatusForTest()
	t.Cleanup(ResetRecoveryPlanConfigStatusForTest)
	t.Setenv("FR_RECOVERY_PLAN_CONFIG", path)
	status := GetRecoveryPlanConfigStatus()
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		t.Fatal(err)
	}
	if status.CurrentVersion == "DEFAULT" || status.CurrentChecksum != formatCRC16Hex(crc16CCITTFalse(compact.Bytes())) {
		t.Fatalf("shipped template must provide a local CRC for startup synchronization: %+v", status)
	}
	if err := validateRecoveryPlanConfigData(compact.String()); err != nil {
		t.Fatalf("shipped template must also be accepted as a published update: %v", err)
	}
}
