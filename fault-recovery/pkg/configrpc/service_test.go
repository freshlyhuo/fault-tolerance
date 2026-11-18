package configrpc

import (
	"encoding/json"
	"errors"
	"testing"

	"fault-tolerance/fault-recovery/pkg/config"
)

type stubUpdater struct {
	updateErr error
	status    config.RecoveryPlanConfigStatus
}

func (s *stubUpdater) UpdateRecoveryPlanConfig(version, checksum, configData string) error {
	return s.updateErr
}

func (s *stubUpdater) GetRecoveryPlanConfigStatus() config.RecoveryPlanConfigStatus {
	return s.status
}

func TestHandleUpdateConfigPayloadSuccess(t *testing.T) {
	u := &stubUpdater{status: config.RecoveryPlanConfigStatus{CurrentVersion: "V2.0", CurrentChecksum: "ABCDEF12"}}
	svc := NewRuntimeConfigServiceWithUpdater(u)

	req := UpdateConfigRequest{
		ModuleName: DefaultModuleName,
		Version:    "V2.0",
		Checksum:   "ABCDEF12",
		ConfigData: `{"version":"v2","plans":{"RP-001":{"domain":"business"}}}`,
	}
	payload, _ := json.Marshal(req)

	resp := svc.HandleUpdateConfigPayload(payload)
	if resp.StatusCode != StatusCodeSuccess {
		t.Fatalf("StatusCode mismatch, got=%d want=%d", resp.StatusCode, StatusCodeSuccess)
	}
	if resp.ActiveVersion != "V2.0" {
		t.Fatalf("ActiveVersion mismatch, got=%s want=%s", resp.ActiveVersion, "V2.0")
	}
}

func TestHandleUpdateConfigPayloadChecksumError(t *testing.T) {
	u := &stubUpdater{updateErr: config.ErrChecksumMismatch, status: config.RecoveryPlanConfigStatus{CurrentVersion: "BOOTSTRAP"}}
	svc := NewRuntimeConfigServiceWithUpdater(u)

	req := UpdateConfigRequest{
		ModuleName: DefaultModuleName,
		Version:    "V2.0",
		Checksum:   "BAD-CHECKSUM",
		ConfigData: `{"version":"v2","plans":{"RP-001":{"domain":"business"}}}`,
	}
	payload, _ := json.Marshal(req)

	resp := svc.HandleUpdateConfigPayload(payload)
	if resp.StatusCode != StatusCodeChecksumError {
		t.Fatalf("StatusCode mismatch, got=%d want=%d", resp.StatusCode, StatusCodeChecksumError)
	}
}

func TestHandleUpdateConfigPayloadParseError(t *testing.T) {
	u := &stubUpdater{updateErr: errors.New("boom"), status: config.RecoveryPlanConfigStatus{CurrentVersion: "BOOTSTRAP"}}
	svc := NewRuntimeConfigServiceWithUpdater(u)

	req := UpdateConfigRequest{
		ModuleName: DefaultModuleName,
		Version:    "V2.0",
		Checksum:   "ABCDEF12",
		ConfigData: `{"version":"v2","plans":{"RP-001":{"domain":"business"}}}`,
	}
	payload, _ := json.Marshal(req)

	resp := svc.HandleUpdateConfigPayload(payload)
	if resp.StatusCode != StatusCodeParseError {
		t.Fatalf("StatusCode mismatch, got=%d want=%d", resp.StatusCode, StatusCodeParseError)
	}
}

func TestHandleUpdateConfigPayloadInvalidRequest(t *testing.T) {
	u := &stubUpdater{status: config.RecoveryPlanConfigStatus{CurrentVersion: "BOOTSTRAP"}}
	svc := NewRuntimeConfigServiceWithUpdater(u)

	resp := svc.HandleUpdateConfigPayload([]byte("not-json"))
	if resp.StatusCode != StatusCodeParseError {
		t.Fatalf("StatusCode mismatch, got=%d want=%d", resp.StatusCode, StatusCodeParseError)
	}
}
