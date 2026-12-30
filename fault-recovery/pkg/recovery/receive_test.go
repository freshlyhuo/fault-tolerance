package recovery

import (
	"context"
	"testing"
	"time"
)

func TestReceiveService_SubmitNormalizesEvent(t *testing.T) {
	ch := make(chan NormalizedEvent, 1)
	svc := NewReceiveService(ReceiveConfig{
		QueueSize: 1,
		OnNormalized: func(ev NormalizedEvent) {
			ch <- ev
		},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.Start(ctx)

	err := svc.Submit(DiagnosisResult{
		DiagnosisID: "diag-1",
		FaultCode:   "BUSINESS-IMAGE-START",
		Source:      "svc-a",
		Timestamp:   time.Unix(1710000000, 0),
		Metadata: map[string]interface{}{
			"status": "FIRING",
		},
	})
	if err != nil {
		t.Fatalf("Submit error: %v", err)
	}

	select {
	case got := <-ch:
		if got.TraceID != "diag-1" {
			t.Fatalf("trace mismatch: %s", got.TraceID)
		}
		if got.FaultCode != "BUSINESS-IMAGE-START" {
			t.Fatalf("fault code mismatch: %s", got.FaultCode)
		}
		if got.TargetID != "svc-a" {
			t.Fatalf("target mismatch: %s", got.TargetID)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting normalized event")
	}
}

func TestReceiveService_QueueFullReturnsError(t *testing.T) {
	svc := NewReceiveService(ReceiveConfig{QueueSize: 1})

	first := DiagnosisResult{FaultCode: "F1", Source: "svc-a", Timestamp: time.Now()}
	second := DiagnosisResult{FaultCode: "F2", Source: "svc-a", Timestamp: time.Now()}

	if err := svc.Submit(first); err != nil {
		t.Fatalf("first submit error: %v", err)
	}
	if err := svc.Submit(second); err == nil {
		t.Fatal("expected queue full error on second submit")
	}
}

func TestReceiveService_InvalidInputDoesNotInvokeCallback(t *testing.T) {
	ch := make(chan NormalizedEvent, 1)
	svc := NewReceiveService(ReceiveConfig{
		QueueSize: 1,
		OnNormalized: func(ev NormalizedEvent) {
			ch <- ev
		},
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.Start(ctx)

	err := svc.Submit(DiagnosisResult{Source: "svc-a", Timestamp: time.Now()})
	if err != nil {
		t.Fatalf("Submit error: %v", err)
	}

	select {
	case got := <-ch:
		t.Fatalf("unexpected callback for invalid input: %+v", got)
	case <-time.After(300 * time.Millisecond):
	}
}
