package pubsub

import (
	"context"
	"encoding/json"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/acoinfo/vsoa/protocol"

	"health-monitor/pkg/business"
	model "health-monitor/pkg/models"
)

func TestClientHandlePublish_ModelSamplesContainOnlyFreshMetrics(t *testing.T) {
	client := NewClient(Option{}, business.NewDispatcher(nil))
	t.Cleanup(func() { _ = client.Close() })
	for _, payload := range []Payload{
		{Timestamp: 100, Values: map[string]interface{}{
			"TMEZD01095cjb_BatteryVoltage": 24.5,
			"Communication_power_status":   true,
			"TMEZD01084_BatteryTemp1":      26.3,
			"TMEGNC2029_WheelSpeedX":       1200,
		}},
		{Component: "actuator", Timestamp: 101, Values: map[string]interface{}{
			"TMEGNC2029_WheelSpeedX": 1215,
		}},
		{Component: "power", Timestamp: 102, Values: map[string]interface{}{
			"TMEZD01095cjb_BatteryVoltage": 24.4,
		}},
	} {
		client.handlePublish(context.Background(), publishMessage(t, payload))
	}
	want := []model.MetricSample{
		{HardwareType: "momentum_wheel", Metric: "TMEGNC2029_WheelSpeedX", Value: float64(1200), Timestamp: 100000},
		{HardwareType: "power", Metric: "Communication_power_status", Value: true, Timestamp: 100000},
		{HardwareType: "power", Metric: "TMEZD01095cjb_BatteryVoltage", Value: 24.5, Timestamp: 100000},
		{HardwareType: "thermal", Metric: "TMEZD01084_BatteryTemp1", Value: 26.3, Timestamp: 100000},
		{HardwareType: "momentum_wheel", Metric: "TMEGNC2029_WheelSpeedX", Value: float64(1215), Timestamp: 101000},
		{HardwareType: "power", Metric: "TMEZD01095cjb_BatteryVoltage", Value: 24.4, Timestamp: 102000},
	}
	for _, expected := range want {
		select {
		case got := <-client.ModelSamples():
			if !reflect.DeepEqual(got, expected) {
				t.Fatalf("model sample: got %#v want %#v", got, expected)
			}
			encoded, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]interface{}
			if err := json.Unmarshal(encoded, &fields); err != nil {
				t.Fatal(err)
			}
			if len(fields) != 4 || fields["hardware_type"] != expected.HardwareType || fields["metric"] != expected.Metric || fields["value"] != expected.Value || fields["timestamp"] != float64(expected.Timestamp) {
				t.Fatalf("unexpected JSON contract: %s", encoded)
			}
		default:
			t.Fatalf("missing sample: %#v", expected)
		}
	}
	select {
	case extra := <-client.ModelSamples():
		t.Fatalf("historical metric replayed as fresh data: %#v", extra)
	default:
	}
}

func TestClientHandlePublish_ModelQueueFullStillGeneratesAlerts(t *testing.T) {
	receiver := &modelSampleAlertReceiver{}
	dispatcher := business.NewDispatcher(nil)
	dispatcher.SetDiagnosisReceiver(receiver)
	client := NewClient(Option{ModelSampleBuffer: 1}, dispatcher)
	t.Cleanup(func() { _ = client.Close() })
	for _, voltage := range []float64{24.5, 18.5} {
		client.handlePublish(context.Background(), publishMessage(t, Payload{
			Component: "power", Timestamp: 100,
			Values: map[string]interface{}{"TMEZD01095cjb_BatteryVoltage": voltage},
		}))
	}
	if got := client.DroppedModelSamples(); got != 1 {
		t.Fatalf("drop count: got %d want 1", got)
	}
	if got := <-client.ModelSamples(); got.Value != 24.5 {
		t.Fatalf("pending sample replaced: %#v", got)
	}
	for _, event := range receiver.alerts {
		if event.(map[string]interface{})["MetricValue"] == 18.5 {
			return
		}
	}
	t.Fatal("model queue overflow must not prevent low-voltage alert generation")
}

type modelSampleAlertReceiver struct {
	alerts []interface{}
}

func (r *modelSampleAlertReceiver) SendAlert(event interface{}) error {
	r.alerts = append(r.alerts, event)
	return nil
}

func TestClientHandlePublish_ModelSamplesSkipMissingAndInvalidValues(t *testing.T) {
	client := NewClient(Option{}, business.NewDispatcher(nil))
	t.Cleanup(func() { _ = client.Close() })
	client.handlePublish(context.Background(), publishMessage(t, Payload{
		Component: "power", Timestamp: 100,
		Values: map[string]interface{}{
			"TMEZD01095cjb_BatteryVoltage": 0,
			"Communication_power_status":   false,
			"GNSSA_power_status":           "true",
			"GNSSB_power_status":           nil,
			"TMEZD01247_LoadCurrent":       "2.1",
			"invalid_number":               "NaN",
			"infinite_number":              "Inf",
			"invalid_text":                 "unavailable",
			"invalid_array":                []int{1, 2},
			"invalid_object":               map[string]int{"value": 1},
		},
	}))
	want := map[string]interface{}{
		"TMEZD01095cjb_BatteryVoltage": float64(0),
		"Communication_power_status":   false,
		"GNSSA_power_status":           true,
		"TMEZD01247_LoadCurrent":       2.1,
	}
	got := make(map[string]interface{})
	for len(client.modelSamples) > 0 {
		sample := <-client.ModelSamples()
		got[sample.Metric] = sample.Value
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("valid samples: got %#v want %#v", got, want)
	}
}

func TestClientHandlePublish_ModelSamplesAcceptParamAndFallbackTimestamp(t *testing.T) {
	client := NewClient(Option{}, business.NewDispatcher(nil))
	t.Cleanup(func() { _ = client.Close() })
	msg := publishRawMessage(t, map[string]interface{}{"TMEZD01095cjb_BatteryVoltage": 24.5})
	msg.Param, msg.Data = msg.Data, nil
	before := time.Now().Unix() * 1000
	client.handlePublish(context.Background(), msg)
	select {
	case sample := <-client.ModelSamples():
		if sample.Timestamp < before || sample.Timestamp > time.Now().Unix()*1000 {
			t.Fatalf("fallback timestamp is not reception time in milliseconds: %#v", sample)
		}
	default:
		t.Fatal("missing sample from Param payload")
	}
}

func TestClientHandlePublish_ModelSamplesIgnoreInvalidOrCancelledPublication(t *testing.T) {
	client := NewClient(Option{}, business.NewDispatcher(nil))
	t.Cleanup(func() { _ = client.Close() })
	invalid := protocol.NewMessage()
	invalid.Data = []byte(`{"values":`)
	client.handlePublish(context.Background(), invalid)
	client.handlePublish(context.Background(), publishMessage(t, Payload{
		Component: "unsupported", Timestamp: 100, Values: map[string]interface{}{"metric": 1},
	}))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	client.handlePublish(ctx, publishMessage(t, Payload{
		Component: "power", Timestamp: 100, Values: map[string]interface{}{"TMEZD01095cjb_BatteryVoltage": 24.5},
	}))
	if len(client.modelSamples) != 0 {
		t.Fatal("invalid or cancelled publications must not produce model samples")
	}
}

func TestClientClose_ModelChannelClosesSafelyWhilePublishing(t *testing.T) {
	client := NewClient(Option{ModelSampleBuffer: 1}, business.NewDispatcher(nil))
	msg := publishMessage(t, Payload{Component: "power", Timestamp: 100,
		Values: map[string]interface{}{"TMEZD01095cjb_BatteryVoltage": 24.5}})
	client.handlePublish(context.Background(), msg)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			client.handlePublish(context.Background(), msg)
		}
	}()
	go func() {
		defer wg.Done()
		_ = client.Close()
		_ = client.Close()
	}()
	wg.Wait()
	if sample, ok := <-client.ModelSamples(); !ok || sample.Value != 24.5 {
		t.Fatalf("buffered sample should remain readable after close: %#v, open=%v", sample, ok)
	}
	if _, ok := <-client.ModelSamples(); ok {
		t.Fatal("model channel must close after buffered samples are drained")
	}
	if err := client.Start(context.Background()); err == nil {
		t.Fatal("starting a closed client must fail")
	}
}
