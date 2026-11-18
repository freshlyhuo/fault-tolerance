package main

import "testing"

func TestComputeChecksumAutoUsesCRC16CCITTFalse(t *testing.T) {
	got, err := computeChecksum("auto", "", "123456789")
	if err != nil {
		t.Fatalf("computeChecksum returned error: %v", err)
	}
	if got != "29B1" {
		t.Fatalf("CRC-16/CCITT-FALSE mismatch, got=%s want=29B1", got)
	}
}
