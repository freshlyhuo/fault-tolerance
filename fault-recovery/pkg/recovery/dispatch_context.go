package recovery

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

type dispatchMetadata struct {
	RequestID string `json:"request_id"`
	TraceID   string `json:"trace_id,omitempty"`
	PlanID    string `json:"plan_id,omitempty"`
	TargetID  string `json:"target_id,omitempty"`
	Step      int    `json:"step"`
}

type dispatchContextKey struct{}

func instructionContext(ctx context.Context, ev NormalizedEvent, planID string, step int) context.Context {
	identity, _ := json.Marshal([]interface{}{ev.TraceID, ev.TargetID, ev.FaultTreeID, ev.FaultCode, planID, step})
	sum := sha256.Sum256(identity)
	return context.WithValue(ctx, dispatchContextKey{}, dispatchMetadata{
		RequestID: hex.EncodeToString(sum[:]), TraceID: ev.TraceID, PlanID: planID, TargetID: ev.TargetID, Step: step,
	})
}

func metadataForDispatch(ctx context.Context) (dispatchMetadata, error) {
	if meta, ok := ctx.Value(dispatchContextKey{}).(dispatchMetadata); ok {
		return meta, nil
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return dispatchMetadata{}, err
	}
	return dispatchMetadata{RequestID: hex.EncodeToString(nonce[:])}, nil
}
