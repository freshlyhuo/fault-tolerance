package recovery

import (
	"strings"
	"testing"
	"time"
)

func TestNormalizeDiagnosisEvent_ExtractFaultCodeAndTarget(t *testing.T) {
	e := DiagnosisResult{
		DiagnosisID: "diag-1",
		FaultCode:   "BUSINESS-IMAGE-START",
		Source:      "svc-a",
		Timestamp:   time.Unix(1710000000, 0),
		Metadata: map[string]interface{}{
			"status": "FIRING",
		},
	}

	n, err := NormalizeDiagnosisEvent(e)
	if err != nil {
		t.Fatalf("NormalizeDiagnosisEvent error: %v", err)
	}
	if n.FaultCode != "BUSINESS-IMAGE-START" {
		t.Fatalf("fault_code mismatch: %s", n.FaultCode)
	}
	if n.TargetID != "svc-a" {
		t.Fatalf("target_id mismatch: %s", n.TargetID)
	}
	if n.Status != EventStatusFiring {
		t.Fatalf("status mismatch: %s", n.Status)
	}
}

func TestNormalizeDiagnosisEvent_StatusDefaultsToFiring(t *testing.T) {
	e := DiagnosisResult{
		DiagnosisID: "diag-2",
		FaultCode:   "BUSINESS-IMAGE-START",
		Source:      "svc-b",
		Timestamp:   time.Unix(1710000001, 0),
	}

	n, err := NormalizeDiagnosisEvent(e)
	if err != nil {
		t.Fatalf("NormalizeDiagnosisEvent error: %v", err)
	}
	if n.Status != EventStatusFiring {
		t.Fatalf("status mismatch: %s", n.Status)
	}
}

func TestNormalizeDiagnosisEvent_InvalidWhenFaultCodeMissing(t *testing.T) {
	e := DiagnosisResult{Source: "svc-a", Timestamp: time.Now()}
	_, err := NormalizeDiagnosisEvent(e)
	if err == nil {
		t.Fatal("expected error when fault_code missing")
	}
	if !strings.Contains(err.Error(), "fault_code is required") {
		t.Fatalf("expected error to contain %q, got: %v", "fault_code is required", err)
	}
}

func TestNormalizeDiagnosisEvent_InvalidWhenOnlyMetadataTargetIDProvided(t *testing.T) {
	e := DiagnosisResult{
		DiagnosisID: "diag-3",
		FaultCode:   "BUSINESS-IMAGE-START",
		Timestamp:   time.Unix(1710000002, 0),
		Metadata: map[string]interface{}{
			"target_id": "svc-from-target-id",
		},
	}

	_, err := NormalizeDiagnosisEvent(e)
	if err == nil {
		t.Fatal("expected error when target_id cannot be derived from source or metadata.source")
	}
}

func TestNormalizeDiagnosisEvent_MetadataShallowCopyPreventsInputMutationSideEffects(t *testing.T) {
	metadata := map[string]interface{}{
		"status": "FIRING",
		"region": "cn",
	}

	e := DiagnosisResult{
		DiagnosisID: "diag-4",
		FaultCode:   "BUSINESS-IMAGE-START",
		Source:      "svc-c",
		Timestamp:   time.Unix(1710000003, 0),
		Metadata:    metadata,
	}

	n, err := NormalizeDiagnosisEvent(e)
	if err != nil {
		t.Fatalf("NormalizeDiagnosisEvent error: %v", err)
	}

	metadata["status"] = "RESOLVED"
	metadata["new_key"] = "new_value"

	if got := n.Metadata["status"]; got != "FIRING" {
		t.Fatalf("expected normalized metadata status to stay FIRING, got: %v", got)
	}
	if _, exists := n.Metadata["new_key"]; exists {
		t.Fatal("expected normalized metadata to not contain keys added after normalization")
	}
}
