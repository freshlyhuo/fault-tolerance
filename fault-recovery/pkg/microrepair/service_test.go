package microrepair

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
)

type fakeCaller struct {
	calls     int
	params    []json.RawMessage
	paths     []string
	addresses []string
	reply     json.RawMessage
	err       error
}

func (c *fakeCaller) Call(_ context.Context, cfg ServiceConfig, path string, param json.RawMessage) (json.RawMessage, error) {
	c.calls++
	c.params = append(c.params, append(json.RawMessage(nil), param...))
	c.paths = append(c.paths, path)
	c.addresses = append(c.addresses, cfg.Address)
	return c.reply, c.err
}

func testConfig(t *testing.T) Config {
	t.Helper()
	return Config{Listen: "127.0.0.1:4552", JournalPath: filepath.Join(t.TempDir(), "dispatch.jsonl"), MaxRequests: 100,
		Services: map[string]ServiceConfig{
			"POWER":   {Enabled: true, Address: "127.0.0.1:3010", Method: "SET", ConnectTimeoutMS: 100, RequestTimeoutMS: 500},
			"THERMAL": {Enabled: true, Address: "127.0.0.1:3020", Method: "GET", ConnectTimeoutMS: 100, RequestTimeoutMS: 500},
		}}
}

func newTestService(t *testing.T, cfg Config, c Caller) *Service {
	t.Helper()
	svc, err := NewService(cfg, c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	return svc
}

func TestDispatch_DocumentedMappings(t *testing.T) {
	// Independent table transcribed from sections 3.1 and 3.2 of the interface spec.
	cases := []struct {
		name, service, path string
		id, value           int
	}{
		{"K50003", "POWER", "/power/set", 26, 1}, {"K50004", "POWER", "/power/set", 26, 0},
		{"K52002", "POWER", "/power/set", 19, 0}, {"K52130", "POWER", "/power/set", 20, 1},
		{"K50001", "POWER", "/power/set", 19, 1}, {"K51001", "POWER", "/power/set", 21, 1},
		{"K51002", "POWER", "/power/set", 21, 0}, {"K51003", "POWER", "/power/set", 22, 1},
		{"K51004", "POWER", "/power/set", 22, 0}, {"K51005", "POWER", "/power/set", 18, 1},
		{"K51006", "POWER", "/power/set", 18, 0}, {"K51007", "POWER", "/power/set", 23, 1},
		{"K51008", "POWER", "/power/set", 23, 0}, {"K50011", "THERMAL", "/temp/set", 30, 1},
		{"K50132", "THERMAL", "/temp/set", 28, 1}, {"K50005", "THERMAL", "/temp/set", 31, 1},
	}
	cfg := testConfig(t)
	c := &fakeCaller{reply: json.RawMessage(`{"result":0}`)}
	svc := newTestService(t, cfg, c)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := svc.Dispatch(context.Background(), DispatchRequest{CommandName: tc.name, Send: true, RequestID: tc.name})
			if !r.OK || r.Data.ExecutionStatus != "SUCCEEDED" || r.Data.EffectStatus != "UNCONFIRMED" {
				t.Fatalf("unexpected result: %+v", r)
			}
			idx := len(c.params) - 1
			var param map[string]int
			if err := json.Unmarshal(c.params[idx], &param); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(param, map[string]int{"hardware_id": tc.id, "value": tc.value}) || c.paths[idx] != tc.path || c.addresses[idx] != cfg.Services[tc.service].Address {
				t.Fatalf("wrong routing: path=%s address=%s param=%s", c.paths[idx], c.addresses[idx], c.params[idx])
			}
		})
	}
	if c.calls != 16 {
		t.Fatalf("got %d calls", c.calls)
	}
}

func TestDispatch_UnsupportedAndDryRunNeverCallTargets(t *testing.T) {
	c := &fakeCaller{}
	cfg := testConfig(t)
	svc := newTestService(t, cfg, c)
	for _, name := range []string{"K50032", "K50164", "K53029", "K52519", "K55501", "K55502", "K50502", "K50504", "K50166", "K50175", "K50165", "K500038", "K500037"} {
		r := svc.Dispatch(context.Background(), DispatchRequest{CommandName: name, Send: true, RequestID: name})
		if r.OK || r.ErrorCode != "NOT_IMPLEMENTED" || r.Retryable {
			t.Fatalf("%s: %+v", name, r)
		}
	}
	r := svc.Dispatch(context.Background(), DispatchRequest{CommandName: "K50003"})
	if !r.OK || r.Data.ExecutionStatus != "DRY_RUN" {
		t.Fatalf("dry run: %+v", r)
	}
	if c.calls != 0 {
		t.Fatalf("unexpected side effects: %d", c.calls)
	}
}

func TestDispatch_BusinessResults(t *testing.T) {
	for _, tc := range []struct {
		reply, code, status string
		ok                  bool
	}{
		{`{"result":0}`, "", "SUCCEEDED", true},
		{`"{\"result\":0}"`, "", "SUCCEEDED", true},
		{`{"result":-1}`, "BUSINESS_FAILED", "FAILED", false},
		{`{"result":1}`, "RESULT_UNKNOWN", "UNKNOWN", false},
		{`{}`, "RESULT_UNKNOWN", "UNKNOWN", false},
		{`null`, "RESULT_UNKNOWN", "UNKNOWN", false},
		{`"0"`, "RESULT_UNKNOWN", "UNKNOWN", false},
		{`malformed`, "RESULT_UNKNOWN", "UNKNOWN", false},
	} {
		t.Run(tc.reply, func(t *testing.T) {
			svc := newTestService(t, testConfig(t), &fakeCaller{reply: json.RawMessage(tc.reply)})
			r := svc.Dispatch(context.Background(), DispatchRequest{CommandName: "K50003", Send: true, RequestID: "op"})
			if r.OK != tc.ok || r.ErrorCode != tc.code || r.Data.ExecutionStatus != tc.status || r.Retryable {
				t.Fatalf("%+v", r)
			}
		})
	}
}

func TestDispatch_DeduplicatesAcrossRestartAndRejectsIDReuse(t *testing.T) {
	cfg := testConfig(t)
	c := &fakeCaller{reply: json.RawMessage(`{"result":0}`)}
	svc, err := NewService(cfg, c)
	if err != nil {
		t.Fatal(err)
	}
	req := DispatchRequest{CommandName: "K50003", Send: true, RequestID: "operation-1"}
	if !svc.Dispatch(context.Background(), req).OK {
		t.Fatal("first dispatch failed")
	}
	if !svc.Dispatch(context.Background(), req).OK || c.calls != 1 {
		t.Fatal("duplicate called target")
	}
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
	svc = newTestService(t, cfg, c)
	if !svc.Dispatch(context.Background(), req).OK || c.calls != 1 {
		t.Fatal("restarted service called target again")
	}
	req.CommandName = "K50004"
	if r := svc.Dispatch(context.Background(), req); r.ErrorCode != "REQUEST_ID_CONFLICT" || c.calls != 1 {
		t.Fatalf("%+v", r)
	}
}

func TestDispatch_InterruptedIntentIsNotReplayed(t *testing.T) {
	cfg := testConfig(t)
	c := &fakeCaller{reply: json.RawMessage(`{"result":0}`)}
	svc, err := NewService(cfg, c)
	if err != nil {
		t.Fatal(err)
	}
	req := DispatchRequest{CommandName: "K50003", Send: true, RequestID: "interrupted"}
	if !svc.Dispatch(context.Background(), req).OK {
		t.Fatal("dispatch failed")
	}
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
	// Simulate interruption between durable intent and final result.
	contents, err := os.ReadFile(cfg.JournalPath)
	if err != nil {
		t.Fatal(err)
	}
	for i, b := range contents {
		if b == '\n' {
			if err := os.WriteFile(cfg.JournalPath, contents[:i+1], 0600); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	svc = newTestService(t, cfg, c)
	r := svc.Dispatch(context.Background(), req)
	if r.OK || r.ErrorCode != "RESULT_UNKNOWN" || r.Retryable || c.calls != 1 {
		t.Fatalf("%+v calls=%d", r, c.calls)
	}
}

func TestDispatch_RetriesOnlyKnownPreSendFailure(t *testing.T) {
	for _, uncertain := range []bool{false, true} {
		t.Run(map[bool]string{false: "connect", true: "reply_lost"}[uncertain], func(t *testing.T) {
			c := &fakeCaller{err: &CallError{Code: "TRANSPORT_ERROR", CanRetry: !uncertain, Uncertain: uncertain, Err: errors.New("offline")}}
			svc := newTestService(t, testConfig(t), c)
			req := DispatchRequest{CommandName: "K50003", Send: true, RequestID: "op"}
			first := svc.Dispatch(context.Background(), req)
			c.err = nil
			c.reply = json.RawMessage(`{"result":0}`)
			second := svc.Dispatch(context.Background(), req)
			if uncertain {
				if first.OK || second.OK || c.calls != 1 || second.Retryable {
					t.Fatalf("replayed uncertain operation: %+v", second)
				}
			} else if !second.OK || c.calls != 2 {
				t.Fatalf("safe retry failed: %+v", second)
			}
		})
	}
}

func TestDispatch_ConcurrentDuplicateAndJournalLimit(t *testing.T) {
	cfg := testConfig(t)
	cfg.MaxRequests = 1
	c := &fakeCaller{reply: json.RawMessage(`{"result":0}`)}
	svc := newTestService(t, cfg, c)
	req := DispatchRequest{CommandName: "K50003", Send: true, RequestID: "same"}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if !svc.Dispatch(context.Background(), req).OK {
				t.Error("dispatch failed")
			}
		}()
	}
	wg.Wait()
	if c.calls != 1 {
		t.Fatalf("duplicate calls=%d", c.calls)
	}
	req.RequestID = "new"
	if r := svc.Dispatch(context.Background(), req); r.ErrorCode != "JOURNAL_FULL" || c.calls != 1 {
		t.Fatalf("%+v", r)
	}
}

func TestConfig_RequiresExplicitDeploymentFacts(t *testing.T) {
	for _, field := range []string{"address", "method", "timeout"} {
		t.Run(field, func(t *testing.T) {
			cfg := testConfig(t)
			power := cfg.Services["POWER"]
			switch field {
			case "address":
				power.Address = ""
			case "method":
				power.Method = ""
			case "timeout":
				power.RequestTimeoutMS = 0
			}
			cfg.Services["POWER"] = power
			if cfg.Validate() == nil {
				t.Fatal("accepted incomplete enabled service")
			}
			power.Enabled = false
			cfg.Services["POWER"] = power
			if err := cfg.Validate(); err != nil {
				t.Fatalf("disabled service rejected: %v", err)
			}
			c := &fakeCaller{}
			svc := newTestService(t, cfg, c)
			r := svc.Dispatch(context.Background(), DispatchRequest{CommandName: "K50003", Send: true, RequestID: "op"})
			if r.ErrorCode != "NOT_CONFIGURED" || c.calls != 0 {
				t.Fatalf("%+v", r)
			}
		})
	}
}

func TestJournal_CorruptTailBlocksStartup(t *testing.T) {
	cfg := testConfig(t)
	if err := os.WriteFile(cfg.JournalPath, []byte(`{"request_id":"torn"`), 0600); err != nil {
		t.Fatal(err)
	}
	if svc, err := NewService(cfg, &fakeCaller{}); err == nil {
		svc.Close()
		t.Fatal("corrupt journal accepted")
	}
}
