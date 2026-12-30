package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestUpdateRecoveryPlanConfigSuccess(t *testing.T) {
	ResetRecoveryPlanConfigStatusForTest()

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "mapping.json")
	initial := `{"version":"v1","plans":{"RP-001":{"domain":"business"}}}`
	if err := os.WriteFile(cfgPath, []byte(initial), 0o644); err != nil {
		t.Fatalf("write initial config failed: %v", err)
	}

	t.Setenv("FR_RECOVERY_PLAN_CONFIG", cfgPath)

	next := `{"version":"v2","plans":{"RP-002":{"domain":"business","executor":"repair_container"}}}`
	checksum := formatCRC16Hex(crc16CCITTFalse([]byte(next)))

	if err := UpdateRecoveryPlanConfig("V2.0", checksum, next); err != nil {
		t.Fatalf("UpdateRecoveryPlanConfig returned error: %v", err)
	}

	b, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read config file failed: %v", err)
	}
	if string(b) != next {
		t.Fatalf("persisted config mismatch, got=%s want=%s", string(b), next)
	}

	status := GetRecoveryPlanConfigStatus()
	if status.CurrentVersion != "V2.0" {
		t.Fatalf("CurrentVersion mismatch, got=%s want=%s", status.CurrentVersion, "V2.0")
	}
	if status.CurrentChecksum != checksum {
		t.Fatalf("CurrentChecksum mismatch, got=%s want=%s", status.CurrentChecksum, checksum)
	}
}

func TestRecoveryPlanFileStatus_UsesLocalFileVersion(t *testing.T) {
	const raw = `{"version":"V7","plans":{"RP":{"executor":"log"}}}`
	status := recoveryPlanFileStatus([]byte(raw))
	if status.CurrentVersion != "V7" || status.CurrentChecksum != formatCRC16Hex(crc16CCITTFalse([]byte(raw))) {
		t.Fatalf("status=%+v", status)
	}
}

func TestUpdateRecoveryPlanConfigChecksumMismatch(t *testing.T) {
	ResetRecoveryPlanConfigStatusForTest()

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "mapping.json")
	initial := `{"version":"v1","plans":{"RP-001":{"domain":"business"}}}`
	if err := os.WriteFile(cfgPath, []byte(initial), 0o644); err != nil {
		t.Fatalf("write initial config failed: %v", err)
	}
	t.Setenv("FR_RECOVERY_PLAN_CONFIG", cfgPath)

	err := UpdateRecoveryPlanConfig("V2.0", "BAD-CHECKSUM", initial)
	if !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("expected ErrChecksumMismatch, got=%v", err)
	}
}

func TestUpdateRecoveryPlanConfigParseError(t *testing.T) {
	ResetRecoveryPlanConfigStatusForTest()

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "mapping.json")
	initial := `{"version":"v1","plans":{"RP-001":{"domain":"business"}}}`
	if err := os.WriteFile(cfgPath, []byte(initial), 0o644); err != nil {
		t.Fatalf("write initial config failed: %v", err)
	}
	t.Setenv("FR_RECOVERY_PLAN_CONFIG", cfgPath)

	bad := `{"version":"v2","plans":[]}`
	checksum := formatCRC16Hex(crc16CCITTFalse([]byte(bad)))

	err := UpdateRecoveryPlanConfig("V2.0", checksum, bad)
	if !errors.Is(err, ErrConfigParse) {
		t.Fatalf("expected ErrConfigParse, got=%v", err)
	}
}

func TestCRC16CCITTFalseKnownVector(t *testing.T) {
	if got := formatCRC16Hex(crc16CCITTFalse([]byte("123456789"))); got != "29B1" {
		t.Fatalf("CRC-16/CCITT-FALSE mismatch, got=%s want=29B1", got)
	}
}

func TestChecksumMatchedAcceptsHexPrefixAndDecimal(t *testing.T) {
	data := []byte("123456789")
	for _, token := range []string{"29b1", "29B1", "29b2"} {
		if got, want := checksumMatched(data, token), token != "29b2"; got != want {
			t.Fatalf("checksumMatched(%q)=%v want=%v", token, got, want)
		}
	}
	if !checksumMatched(data, "0x29B1") {
		t.Fatalf("checksumMatched should accept 0x-prefixed CRC16")
	}
	if !checksumMatched(data, "10673") {
		t.Fatalf("checksumMatched should accept decimal CRC16")
	}
}

func TestRecoveryPlanFileStatus_ChecksumsCompactFile(t *testing.T) {
	raw := "{\n  \"version\": \"V3\", \"plans\": {\"RP\": {\"description\": \"two words\"}}\n}"
	compact := `{"version":"V3","plans":{"RP":{"description":"two words"}}}`
	status := recoveryPlanFileStatus([]byte(raw))
	if status.CurrentChecksum != formatCRC16Hex(crc16CCITTFalse([]byte(compact))) {
		t.Fatalf("checksum=%s", status.CurrentChecksum)
	}
}
