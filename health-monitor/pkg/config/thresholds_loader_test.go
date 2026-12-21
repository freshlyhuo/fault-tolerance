package config

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCRC16CCITTFalseKnownVector(t *testing.T) {
	if got := formatCRC16Hex(crc16CCITTFalse([]byte("123456789"))); got != "29B1" {
		t.Fatalf("CRC-16/CCITT-FALSE mismatch, got=%s want=29B1", got)
	}
}

func TestThresholdStartup_DefaultFallbackDoesNotUsePartiallyParsedConfig(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		missing    bool
	}{
		{"missing-file", "", true},
		{"invalid-partial-config", `{"node":{"cpu_usage_max":1,"memory_usage_max":"bad"}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "thresholds.json")
			if !tc.missing {
				if err := os.WriteFile(path, []byte(tc.body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("HM_THRESHOLD_CONFIG", path)
			ResetThresholdCachesForTest()
			t.Cleanup(ResetThresholdCachesForTest)
			var output bytes.Buffer
			original := log.Writer()
			log.SetOutput(&output)
			t.Cleanup(func() { log.SetOutput(original) })
			status := GetThresholdConfigStatus()
			if status.CurrentVersion != "DEFAULT" || status.CurrentChecksum != "B72B" {
				t.Fatalf("default fallback status=%+v", status)
			}
			if GetThresholdConfig().Node.CPUUsageMax != 85 {
				t.Fatal("failed parse partially changed default thresholds")
			}
			if !strings.Contains(output.String(), path) || !strings.Contains(output.String(), "checksum=B72B") || !strings.Contains(output.String(), "load_errors=") {
				t.Fatalf("fallback reason or source missing from log: %s", output.String())
			}
		})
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
