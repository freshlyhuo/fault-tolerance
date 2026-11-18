package configrpc

import (
	"encoding/json"
	"errors"
	"testing"

	"fault-diagnosis/pkg/config"
)

type fakeFaultTreeConfigUpdater struct {
	err    error
	status config.FaultTreeConfigStatus
}

func (f *fakeFaultTreeConfigUpdater) UpdateFaultTreeConfig(version, checksum, configData string) error {
	if f.err != nil {
		return f.err
	}
	f.status = config.FaultTreeConfigStatus{
		CurrentVersion:  version,
		CurrentChecksum: checksum,
	}
	return nil
}

func (f *fakeFaultTreeConfigUpdater) GetFaultTreeConfigStatus() config.FaultTreeConfigStatus {
	return f.status
}

func TestRuntimeConfigServiceCallsReloadAfterSuccessfulUpdate(t *testing.T) {
	updater := &fakeFaultTreeConfigUpdater{}
	reloadCalls := 0
	service := NewRuntimeConfigServiceWithUpdaterAndReload(updater, func() error {
		reloadCalls++
		return nil
	})

	resp := service.HandleUpdateConfigPayload(mustUpdatePayload(t))
	if resp.StatusCode != StatusCodeSuccess {
		t.Fatalf("status code mismatch: got %d, want %d", resp.StatusCode, StatusCodeSuccess)
	}
	if reloadCalls != 1 {
		t.Fatalf("reload calls mismatch: got %d, want 1", reloadCalls)
	}
	if resp.ActiveVersion != "V2" {
		t.Fatalf("active version mismatch: got %q, want V2", resp.ActiveVersion)
	}
}

func TestRuntimeConfigServiceReturnsParseErrorWhenReloadFails(t *testing.T) {
	updater := &fakeFaultTreeConfigUpdater{}
	service := NewRuntimeConfigServiceWithUpdaterAndReload(updater, func() error {
		return errors.New("reload failed")
	})

	resp := service.HandleUpdateConfigPayload(mustUpdatePayload(t))
	if resp.StatusCode != StatusCodeParseError {
		t.Fatalf("status code mismatch: got %d, want %d", resp.StatusCode, StatusCodeParseError)
	}
}

func TestRuntimeConfigServiceDoesNotReloadWhenUpdateFails(t *testing.T) {
	updater := &fakeFaultTreeConfigUpdater{err: config.ErrChecksumMismatch}
	reloadCalls := 0
	service := NewRuntimeConfigServiceWithUpdaterAndReload(updater, func() error {
		reloadCalls++
		return nil
	})

	resp := service.HandleUpdateConfigPayload(mustUpdatePayload(t))
	if resp.StatusCode != StatusCodeChecksumError {
		t.Fatalf("status code mismatch: got %d, want %d", resp.StatusCode, StatusCodeChecksumError)
	}
	if reloadCalls != 0 {
		t.Fatalf("reload calls mismatch: got %d, want 0", reloadCalls)
	}
}

func mustUpdatePayload(t *testing.T) []byte {
	t.Helper()

	payload, err := json.Marshal(UpdateConfigRequest{
		ModuleName: DefaultModuleName,
		Version:    "V2",
		Checksum:   "ABCD1234",
		ConfigData: `{"fault_trees":[]}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	return payload
}
