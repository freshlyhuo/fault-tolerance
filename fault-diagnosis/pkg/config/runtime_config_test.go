package config

import "testing"

func TestFaultTreeFileStatus_RecoversLocalVersionAndRawChecksum(t *testing.T) {
	for _, tc := range []struct{ raw, version string }{
		{`{"version":"V3","_meta":{"active_version":"V2"}}`, "V3"},
		{`{"_meta":{"active_version":"V2"}}`, "V2"},
		{`[]`, "BOOTSTRAP"},
	} {
		status := faultTreeFileStatus([]byte(tc.raw))
		if status.CurrentVersion != tc.version || status.CurrentChecksum != formatCRC16Hex(crc16CCITTFalse([]byte(tc.raw))) {
			t.Fatalf("raw=%s status=%+v", tc.raw, status)
		}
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

func TestFaultTreeFileStatus_ChecksumsCompactFile(t *testing.T) {
	raw := "{\n  \"version\": \"V3\", \"label\": \"two words\", \"number\": 1.00\n}"
	compact := `{"version":"V3","label":"two words","number":1.00}`
	status := faultTreeFileStatus([]byte(raw))
	if status.CurrentChecksum != formatCRC16Hex(crc16CCITTFalse([]byte(compact))) {
		t.Fatalf("checksum=%s", status.CurrentChecksum)
	}
}
