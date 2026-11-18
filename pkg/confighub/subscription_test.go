package confighub

import (
	"encoding/json"
	"testing"

	fd "fault-diagnosis/pkg/configrpc"
	fr "fault-tolerance/fault-recovery/pkg/configrpc"
	hm "health-monitor/pkg/configrpc"
)

type healthStub struct{ calls int }

func (s *healthStub) HandleUpdateConfigPayload([]byte) hm.UpdateConfigResponse {
	s.calls++
	return hm.UpdateConfigResponse{ActiveVersion: "v2"}
}
func (*healthStub) HandleGetStatusPayload([]byte) hm.GetStatusResponse { return hm.GetStatusResponse{} }

type diagnosisStub struct{ calls int }

func (s *diagnosisStub) HandleUpdateConfigPayload([]byte) fd.UpdateConfigResponse {
	s.calls++
	return fd.UpdateConfigResponse{StatusCode: fd.StatusCodeChecksumError}
}

type recoveryStub struct{ calls int }

func (s *recoveryStub) HandleUpdateConfigPayload([]byte) fr.UpdateConfigResponse {
	s.calls++
	return fr.UpdateConfigResponse{}
}

func TestHandlePublishPayload_RoutesAndReportsRejections(t *testing.T) {
	h, d, r := &healthStub{}, &diagnosisStub{}, &recoveryStub{}
	hub := NewConfigHubServerWithServices("", h, d, r)
	for _, tc := range []struct {
		module string
		reject bool
	}{
		{hm.DefaultModuleName, false}, {fd.DefaultModuleName, true}, {fr.DefaultModuleName, false}, {"other", true},
	} {
		raw, _ := json.Marshal(hm.UpdateConfigRequest{ModuleName: tc.module})
		if err := hub.HandlePublishPayload(raw); (err != nil) != tc.reject {
			t.Fatalf("module %s: unexpected error %v", tc.module, err)
		}
	}
	if h.calls != 1 || d.calls != 1 || r.calls != 1 {
		t.Fatalf("incorrect dispatch counts: %d %d %d", h.calls, d.calls, r.calls)
	}
	if err := hub.HandlePublishPayload([]byte(`{`)); err == nil {
		t.Fatal("accepted malformed publication")
	}
}
