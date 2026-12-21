package configsync

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"testing"
	"time"

	fd "fault-diagnosis/pkg/configrpc"
	fr "fault-tolerance/fault-recovery/pkg/configrpc"
	"fault-tolerance/pkg/configsub"
	hm "health-monitor/pkg/configrpc"
)

func TestModuleSubscriptions_SeparateTopicsAndRPCServiceNames(t *testing.T) {
	o := configsub.RegisterFlags(flag.NewFlagSet("test", flag.ContinueOnError))
	subs, err := moduleSubscriptions(*o)
	if err != nil {
		t.Fatal(err)
	}
	wants := []struct{ service, module, id string }{
		{"fault_tolerance_fault_recovery", fr.DefaultModuleName, o.RecoveryPlanConfigID},
		{"fault_tolerance_fault_diagnosis", fd.DefaultModuleName, o.FaultTreeConfigID},
		{"fault_tolerance_health_monitor", hm.DefaultModuleName, o.ThresholdConfigID},
	}
	if len(subs) != len(wants) {
		t.Fatalf("subscriptions=%d want=%d", len(subs), len(wants))
	}
	for i, want := range wants {
		sub := subs[i]
		topic, err := configsub.ServiceTopic(sub.options.ServiceName)
		if err != nil || topic != "/configCenter/server/"+want.module || len(sub.modules) != 1 || sub.modules[0] != want.module {
			t.Fatalf("subscription=%+v topic=%q err=%v", sub, topic, err)
		}
		f := &fetchStub{fetch: func(r hm.RecMicroServiceRequest) ([]byte, error) {
			if r.ServerName != "" || r.Version != "" || r.ConfigID != want.id {
				t.Fatalf("request=%+v", r)
			}
			return []byte(`{"new":true}`), nil
		}}
		sync := synchronize(sub.options, []target{{module: want.module, id: want.id, status: func() (string, string) { return "V1", "0000" }}}, func() fetcher { return f })
		applied := 0
		if err := sync(context.Background(), sub.handler(func([]byte) error { applied++; return nil })); err != nil {
			t.Fatal(err)
		}
		if applied != 1 || len(f.requests) != 1 {
			t.Fatalf("applied=%d RPC requests=%d", applied, len(f.requests))
		}
	}
}

func TestModuleSubscriptions_StandaloneSelectionAndOverrides(t *testing.T) {
	for _, tc := range []struct {
		name    string
		options configsub.Options
		modules []string
		service string
		count   int
	}{
		{"standalone-health", configsub.Options{}, []string{hm.DefaultModuleName}, configsub.HealthMonitorServiceName, 1},
		{"standalone-diagnosis", configsub.Options{}, []string{fd.DefaultModuleName}, configsub.FaultDiagnosisServiceName, 1},
		{"standalone-recovery", configsub.Options{}, []string{fr.DefaultModuleName}, configsub.FaultRecoveryServiceName, 1},
		{"custom-health", configsub.Options{HealthServiceName: "custom_health"}, []string{hm.DefaultModuleName}, "custom_health", 1},
		{"legacy-shared", configsub.Options{ServiceName: "fault_tolerance"}, nil, "fault_tolerance", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			subs, err := moduleSubscriptions(tc.options, tc.modules...)
			if err != nil || len(subs) != 1 {
				t.Fatalf("subscriptions=%v err=%v", subs, err)
			}
			if subs[0].options.ServiceName != tc.service || len(subs[0].modules) != tc.count {
				t.Fatalf("subscription=%+v", subs[0])
			}
		})
	}
	if _, err := moduleSubscriptions(configsub.Options{}, "unknown"); err == nil {
		t.Fatal("accepted unknown module")
	}
	if _, err := moduleSubscriptions(configsub.Options{DiagnosisServiceName: "invalid/name"}); err == nil {
		t.Fatal("accepted invalid service name")
	}
}

func TestSubscriptionHandler_RejectsOtherModulesOnServiceTopic(t *testing.T) {
	subs, err := moduleSubscriptions(configsub.Options{}, hm.DefaultModuleName)
	if err != nil {
		t.Fatal(err)
	}
	applyErr := errors.New("update failed")
	calls := 0
	handle := subs[0].handler(func([]byte) error { calls++; return applyErr })
	for _, payload := range [][]byte{[]byte(`{`), encodedUpdate(fd.DefaultModuleName, "V2", `{}`), encodedUpdate(fr.DefaultModuleName, "V2", `{}`)} {
		if err := handle(payload); err == nil {
			t.Fatal("accepted malformed or misrouted publication")
		}
	}
	if calls != 0 {
		t.Fatalf("misrouted publications applied=%d", calls)
	}
	if err := handle(encodedUpdate(hm.DefaultModuleName, "V2", `{}`)); !errors.Is(err, applyErr) || calls != 1 {
		t.Fatalf("apply error=%v calls=%d", err, calls)
	}
}

func TestStartSubscriptions_ValidatesBeforeStarting(t *testing.T) {
	options := configsub.Options{Address: "127.0.0.1:1", RetryDelay: time.Second, SyncOnConnect: true, SyncTimeout: time.Second}
	handle := func([]byte) error { return nil }
	if err := StartSubscriptions(nil, options, handle); err == nil {
		t.Fatal("accepted nil context")
	}
	if err := StartSubscriptions(context.Background(), options, nil); err == nil {
		t.Fatal("accepted nil handler")
	}
	options.RecoveryServiceName = "invalid/name"
	if err := StartSubscriptions(context.Background(), options, handle); err == nil {
		t.Fatal("accepted invalid service name")
	}
	options.Address = ""
	if err := StartSubscriptions(context.Background(), options, handle); err != nil {
		t.Fatalf("disabled subscription failed: %v", err)
	}
}

func TestSubscriptionHandler_RoutesDocumentedTwoFieldMessages(t *testing.T) {
	o := configsub.RegisterFlags(flag.NewFlagSet("test", flag.ContinueOnError))
	subs, err := moduleSubscriptions(*o)
	if err != nil {
		t.Fatal(err)
	}
	for _, sub := range subs {
		t.Run(sub.modules[0], func(t *testing.T) {
			called := false
			handle := sub.handler(func(raw []byte) error {
				var update hm.UpdateConfigRequest
				if err := json.Unmarshal(raw, &update); err != nil {
					return err
				}
				if update.ModuleName != sub.modules[0] || update.Version != "UNVERSIONED" || update.ConfigData != `{"label":"two words"}` || update.Checksum != checksumHex([]byte(update.ConfigData)) {
					t.Fatalf("update=%+v", update)
				}
				called = true
				return nil
			})
			payload, _ := json.Marshal(map[string]string{"checksum": checksumHex([]byte(`{"label":"two words"}`)), "config_data": `{"label":"two words"}`})
			if err := handle(payload); err != nil || !called {
				t.Fatalf("called=%v err=%v", called, err)
			}
			for _, body := range []string{`{}`, `null`, `{"checksum":"1234"}`, `{"config_data":"{}"}`} {
				if err := handle([]byte(body)); err == nil {
					t.Fatalf("accepted %s", body)
				}
			}
		})
	}
	if o.ThresholdConfigID != "0x0F" || o.FaultTreeConfigID != "0x10" || o.RecoveryPlanConfigID != "0x11" {
		t.Fatalf("IDs=%+v", o)
	}
}

func TestSubscriptionHandler_IgnoresMessageVersionAndPreservesConfigBody(t *testing.T) {
	subs, err := moduleSubscriptions(configsub.Options{})
	if err != nil {
		t.Fatal(err)
	}
	const data = `{"version":"file-schema-v2","label":"two words"}`
	for _, sub := range subs {
		t.Run(sub.modules[0], func(t *testing.T) {
			calls := 0
			handle := sub.handler(func(raw []byte) error {
				var update hm.UpdateConfigRequest
				if err := json.Unmarshal(raw, &update); err != nil {
					return err
				}
				if update.Version != "UNVERSIONED" || update.ConfigData != data || update.Checksum != checksumHex([]byte(data)) {
					t.Fatalf("message metadata changed internal marker or config body: %+v", update)
				}
				calls++
				return nil
			})
			// Unknown envelope fields cannot affect parsing or the internal marker.
			for _, version := range []any{"legacy-v9", 42, map[string]string{"value": "ignored"}} {
				payload, err := json.Marshal(map[string]any{
					"checksum": checksumHex([]byte(data)), "config_data": data, "version": version,
				})
				if err != nil {
					t.Fatal(err)
				}
				if err := handle(payload); err != nil {
					t.Fatalf("unexpected dependency on message version %v: %v", version, err)
				}
			}
			if calls != 3 {
				t.Fatalf("applied=%d want=3", calls)
			}
		})
	}
}
