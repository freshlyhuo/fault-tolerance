package configsync

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"fault-tolerance/pkg/configsub"
	hm "health-monitor/pkg/configrpc"
)

type fetchStub struct {
	requests []hm.RecMicroServiceRequest
	fetch    func(hm.RecMicroServiceRequest) ([]byte, error)
	closed   bool
}

func (s *fetchStub) FetchMicroServiceConfigContext(ctx context.Context, r hm.RecMicroServiceRequest) ([]byte, error) {
	if _, ok := ctx.Deadline(); !ok {
		return nil, errors.New("RPC deadline missing")
	}
	s.requests = append(s.requests, r)
	return s.fetch(r)
}
func (s *fetchStub) Close() error { s.closed = true; return nil }
func encodedUpdate(module, version, data string) []byte {
	raw, _ := json.Marshal(hm.UpdateConfigRequest{ModuleName: module, Version: version, Checksum: checksumHex([]byte(data)), ConfigData: data})
	return raw
}

func TestSynchronize_AppliesCompactConfigurationWithoutMessageVersion(t *testing.T) {
	targets := []target{}
	for _, module := range []string{"recovery", "diagnosis", "thresholds"} {
		targets = append(targets, target{module: module, id: "id-" + module, status: func() (string, string) { return "LOCAL", "29B1" }})
	}
	f := &fetchStub{fetch: func(hm.RecMicroServiceRequest) ([]byte, error) {
		return []byte("{\n  \"label\":\"two words\", \"new\":true\n}"), nil
	}}
	fn := synchronize(configsub.Options{SyncTimeout: time.Second}, targets, func() fetcher { return f })
	var applied []hm.UpdateConfigRequest
	err := fn(context.Background(), func(raw []byte) error {
		var u hm.UpdateConfigRequest
		if err := json.Unmarshal(raw, &u); err != nil {
			return err
		}
		applied = append(applied, u)
		return nil
	})
	if err != nil || len(applied) != 3 || !f.closed {
		t.Fatalf("err=%v applied=%d closed=%v", err, len(applied), f.closed)
	}
	for i, r := range f.requests {
		if r.ServerName != "" || r.Version != "" || r.ConfigID != targets[i].id || r.Checksum != "29B1" {
			t.Fatalf("request=%+v", r)
		}
		u := applied[i]
		if u.ModuleName != targets[i].module || u.Version != "UNVERSIONED" || u.ConfigData != `{"label":"two words","new":true}` || u.Checksum != checksumHex([]byte(u.ConfigData)) {
			t.Fatalf("update=%+v", u)
		}
	}
}

func TestSynchronize_UnchangedDoesNotResetRuntime(t *testing.T) {
	const data = `{"value":1}`
	for _, raw := range [][]byte{nil, []byte(data), []byte("{\n  \"value\": 1\n}\n")} {
		f := &fetchStub{fetch: func(hm.RecMicroServiceRequest) ([]byte, error) { return raw, nil }}
		fn := synchronize(configsub.Options{SyncTimeout: time.Second}, []target{{module: "target", id: "id", status: func() (string, string) { return "V1", strings.ToLower(checksumHex([]byte(data))) }}}, func() fetcher { return f })
		if err := fn(context.Background(), func([]byte) error { t.Fatal("unchanged configuration reapplied"); return nil }); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSynchronize_PreservesErrors(t *testing.T) {
	sentinel := errors.New("offline or rejected")
	for _, tc := range []struct {
		name     string
		raw      []byte
		fetchErr error
		apply    bool
	}{
		{"invalid-json", []byte(`{`), nil, false},
		{"null-json", []byte(`null`), nil, false},
		{"transport", nil, sentinel, false},
		{"apply", []byte(`{"new":true}`), nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fetchStub{fetch: func(hm.RecMicroServiceRequest) ([]byte, error) { return tc.raw, tc.fetchErr }}
			fn := synchronize(configsub.Options{SyncTimeout: time.Second}, []target{{module: "target", id: "id", status: func() (string, string) { return "", "0000" }}}, func() fetcher { return f })
			called := false
			err := fn(context.Background(), func([]byte) error { called = true; return sentinel })
			if err == nil || called != tc.apply || !f.closed {
				t.Fatalf("err=%v applied=%v closed=%v", err, called, f.closed)
			}
			if (tc.fetchErr != nil || tc.apply) && !errors.Is(err, sentinel) {
				t.Fatalf("original error lost: %v", err)
			}
		})
	}
}
