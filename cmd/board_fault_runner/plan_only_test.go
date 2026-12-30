package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPlanOnlyMetricsRequiresPlanWithoutRecoveryTiming(t *testing.T) {
	path := filepath.Join(t.TempDir(), "integration.log")
	if err := os.WriteFile(path, []byte("[recovery][plan-only] executed=false plan={}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	metrics, err := extractRunMetricsMode(path, true)
	if err != nil || metrics.Plans != 1 {
		t.Fatalf("metrics=%+v err=%v", metrics, err)
	}
	if _, err := extractRunMetrics(path); err == nil {
		t.Fatal("execution mode accepted missing recovery timing")
	}
	if err := os.WriteFile(path, []byte("PASS: diagnosis only\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := extractRunMetricsMode(path, true); err == nil {
		t.Fatal("accepted missing plan")
	}
}
