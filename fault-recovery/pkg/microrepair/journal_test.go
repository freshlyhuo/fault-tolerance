package microrepair

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestRecordStartupLog_PreservesDeduplicationAcrossRestart(t *testing.T) {
	for _, uncertain := range []bool{false, true} {
		t.Run(map[bool]string{false: "completed", true: "pending"}[uncertain], func(t *testing.T) {
			cfg := testConfig(t)
			cfg.MaxRequests = 1
			caller := &fakeCaller{reply: json.RawMessage(`{"result":0}`)}
			if uncertain {
				caller.err = &CallError{Code: "RESULT_UNKNOWN", Uncertain: true}
			}
			svc, err := NewService(cfg, caller)
			if err != nil {
				t.Fatal(err)
			}
			req := DispatchRequest{CommandName: "K50003", Send: true, RequestID: "existing-operation"}
			first := svc.Dispatch(context.Background(), req)
			messages := []string{
				"startup stage=main: 本修复服务使用 Go 编写",
				"startup stage=config_loaded: listen=0.0.0.0:4552 authentication_enabled=false",
				"microservice repair listening on 0.0.0.0:4552",
			}
			for _, message := range messages {
				if err := svc.RecordStartupLog(message); err != nil {
					t.Fatal(err)
				}
			}
			if err := svc.Close(); err != nil {
				t.Fatal(err)
			}
			contents, err := os.ReadFile(cfg.JournalPath)
			if err != nil {
				t.Fatal(err)
			}
			var found []string
			for _, line := range bytes.Split(bytes.TrimSpace(contents), []byte("\n")) {
				var entry map[string]json.RawMessage
				if err := json.Unmarshal(line, &entry); err != nil {
					t.Fatal(err)
				}
				if string(entry["type"]) == `"startup"` {
					var startup startupLogRecord
					if err := json.Unmarshal(line, &startup); err != nil || startup.Timestamp.IsZero() {
						t.Fatalf("invalid startup entry: %s", line)
					}
					found = append(found, startup.Message)
				}
			}
			if strings.Join(found, "\n") != strings.Join(messages, "\n") {
				t.Fatalf("startup messages=%v", found)
			}
			svc = newTestService(t, cfg, caller)
			if len(svc.journal.records) != 1 {
				t.Fatalf("startup logs consumed request IDs: %d", len(svc.journal.records))
			}
			second := svc.Dispatch(context.Background(), req)
			if second.OK != first.OK || second.ErrorCode != first.ErrorCode || caller.calls != 1 {
				t.Fatalf("restart replay changed: first=%+v second=%+v calls=%d", first, second, caller.calls)
			}
		})
	}
}

func TestJournal_RejectsInvalidStartupRecords(t *testing.T) {
	for _, body := range []string{
		`{"type":"startup"}` + "\n",
		`{"type":"startup","timestamp":"2026-12-09T00:00:00Z","message":" "}` + "\n",
		`{"type":"startup","timestamp":"2026-12-09T00:00:00Z","message":"boot","request_id":"hidden-operation"}` + "\n",
		`{"type":"unknown","request_id":"operation","fingerprint":"hash"}` + "\n",
		`{"type":"startup","timestamp":"2026-12-09T00:00:00Z","message":"boot"}`,
	} {
		t.Run(body, func(t *testing.T) {
			cfg := testConfig(t)
			if err := os.WriteFile(cfg.JournalPath, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			if svc, err := NewService(cfg, &fakeCaller{}); err == nil {
				svc.Close()
				t.Fatal("invalid startup record accepted")
			}
			after, err := os.ReadFile(cfg.JournalPath)
			if err != nil || string(after) != body {
				t.Fatalf("invalid journal was modified: %s, %v", after, err)
			}
		})
	}
}

func TestRecordStartupLog_WriteFailureStopsDispatch(t *testing.T) {
	caller := &fakeCaller{}
	svc := newTestService(t, testConfig(t), caller)
	if err := svc.journal.file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := svc.RecordStartupLog("startup stage=main"); err == nil {
		t.Fatal("write failure ignored")
	}
	response := svc.Dispatch(context.Background(), DispatchRequest{CommandName: "K50003", Send: true, RequestID: "new-operation"})
	if response.ErrorCode != "JOURNAL_ERROR" || caller.calls != 0 {
		t.Fatalf("dispatch after log failure: %+v calls=%d", response, caller.calls)
	}
}
