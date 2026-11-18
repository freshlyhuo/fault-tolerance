package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCRC16CCITTFalseKnownVector(t *testing.T) {
	if got := formatCRC16Hex(crc16CCITTFalse([]byte("123456789"))); got != "29B1" {
		t.Fatalf("CRC-16/CCITT-FALSE mismatch, got=%s want=29B1", got)
	}
}

func TestChecksumMatchedAcceptsHexPrefixAndDecimal(t *testing.T) {
	data := []byte("123456789")
	if !checksumMatched(data, "0x29B1") {
		t.Fatalf("checksumMatched should accept 0x-prefixed CRC16")
	}
	if !checksumMatched(data, "10673") {
		t.Fatalf("checksumMatched should accept decimal CRC16")
	}
}

func TestThresholdStartup_UsesCompactSourceChecksumAndRestoresIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "thresholds.json")
	raw := "{\n  \"node\": {\"cpu_usage_max\": 42.50}\n}"
	compact := `{"node":{"cpu_usage_max":42.50}}`
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HM_THRESHOLD_CONFIG", path)
	ResetThresholdCachesForTest()
	t.Cleanup(ResetThresholdCachesForTest)
	want := formatCRC16Hex(crc16CCITTFalse([]byte(compact)))
	for i := 0; i < 2; i++ {
		if got := GetThresholdConfigStatus().CurrentChecksum; got != want {
			t.Fatalf("checksum=%s want=%s", got, want)
		}
		ResetThresholdCachesForTest()
	}
}
