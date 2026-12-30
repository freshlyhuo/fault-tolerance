package main

import (
	"testing"
	"time"
)

func TestApplyScenarioTimeoutDefaultsForLongSamplingScenario(t *testing.T) {
	cfg := config{
		Scenario:             "s006",
		TestTimeout:          120 * time.Second,
		RecoveryDrainTimeout: 45 * time.Second,
	}

	applyScenarioTimeoutDefaults(&cfg)

	if cfg.TestTimeout != longSamplingTestTimeout {
		t.Fatalf("test timeout mismatch: got=%s want=%s", cfg.TestTimeout, longSamplingTestTimeout)
	}
	if cfg.RecoveryDrainTimeout != longSamplingDrainTimeout {
		t.Fatalf("drain timeout mismatch: got=%s want=%s", cfg.RecoveryDrainTimeout, longSamplingDrainTimeout)
	}
}

func TestApplyScenarioTimeoutDefaultsRespectsConfiguredValues(t *testing.T) {
	cfg := config{
		Scenario:               "s-006",
		TestTimeout:            120 * time.Second,
		RecoveryDrainTimeout:   45 * time.Second,
		testTimeoutConfigured:  true,
		drainTimeoutConfigured: true,
	}

	applyScenarioTimeoutDefaults(&cfg)

	if cfg.TestTimeout != 120*time.Second {
		t.Fatalf("configured test timeout should be preserved: got=%s", cfg.TestTimeout)
	}
	if cfg.RecoveryDrainTimeout != 45*time.Second {
		t.Fatalf("configured drain timeout should be preserved: got=%s", cfg.RecoveryDrainTimeout)
	}
}

func TestApplyScenarioTimeoutDefaultsLeavesShortScenario(t *testing.T) {
	cfg := config{
		Scenario:             "s-001",
		TestTimeout:          120 * time.Second,
		RecoveryDrainTimeout: 45 * time.Second,
	}

	applyScenarioTimeoutDefaults(&cfg)

	if cfg.TestTimeout != 120*time.Second {
		t.Fatalf("short scenario test timeout changed: got=%s", cfg.TestTimeout)
	}
	if cfg.RecoveryDrainTimeout != 45*time.Second {
		t.Fatalf("short scenario drain timeout changed: got=%s", cfg.RecoveryDrainTimeout)
	}
}
