package pubsub

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/acoinfo/vsoa/protocol"

	"health-monitor/pkg/alert"
	"health-monitor/pkg/business"
	model "health-monitor/pkg/models"
)

func TestClientDecodeMessagesMergesPreviousMetricValues(t *testing.T) {
	client := NewClient(Option{}, nil)

	metrics, err := client.DecodeMessages(publishMessage(t, Payload{
		Component: "power",
		Timestamp: 100,
		Values: map[string]interface{}{
			"TMEZD01095cjb_BatteryVoltage":    24.0,
			"TMEZD01096cjb_BusVoltage":        25.0,
			"Communication_power_status":      1,
			"MomentumWheel_power_status":      1,
			"TMEZD01247_LoadCurrent":          1.0,
			"TMEZD01011cjb_CPUVoltage":        3.3,
			"TMEZD01100cjb_ThermalRefVoltage": 5.0,
		},
	}))
	if err != nil {
		t.Fatalf("DecodeMessages initial error: %v", err)
	}
	if len(metrics) != 1 {
		t.Fatalf("initial metrics count mismatch: got=%d", len(metrics))
	}

	metrics, err = client.DecodeMessages(publishMessage(t, Payload{
		Component: "power",
		Timestamp: 101,
		Values: map[string]interface{}{
			"TMEZD01095cjb_BatteryVoltage": 22.0,
		},
	}))
	if err != nil {
		t.Fatalf("DecodeMessages partial error: %v", err)
	}

	power, ok := metrics[0].Data.(*model.PowerMetrics)
	if !ok {
		t.Fatalf("expected PowerMetrics, got %T", metrics[0].Data)
	}
	if power.BatteryVoltage != 22.0 {
		t.Fatalf("updated battery voltage mismatch: got=%v", power.BatteryVoltage)
	}
	if power.BusVoltage != 25.0 {
		t.Fatalf("missing bus voltage should keep previous value: got=%v", power.BusVoltage)
	}
	if !power.CommunicationPowerStatus {
		t.Fatal("missing communication power status should keep previous true value")
	}
}

func TestClientDecodeMessagesMarksSampledAOCMetricsBeforeMerge(t *testing.T) {
	client := NewClient(Option{}, nil)

	metrics, err := client.DecodeMessages(publishMessage(t, Payload{
		Component: "attitude_orbit_control",
		Timestamp: 100,
		Values: map[string]interface{}{
			"GNSS_No_telemetry_count":    0,
			"TMEZD01041_CheckErrorCount": 0,
		},
	}))
	if err != nil {
		t.Fatalf("DecodeMessages initial error: %v", err)
	}
	aoc, ok := metrics[0].Data.(*model.AttitudeOrbitControlMetrics)
	if !ok {
		t.Fatalf("expected AttitudeOrbitControlMetrics, got %T", metrics[0].Data)
	}
	if !aoc.SampledValues["GNSS_No_telemetry_count"] {
		t.Fatal("initial GNSS count should be marked sampled")
	}

	metrics, err = client.DecodeMessages(publishMessage(t, Payload{
		Component: "attitude_orbit_control",
		Timestamp: 101,
		Values: map[string]interface{}{
			"GNSS_ExpectedState": 1,
		},
	}))
	if err != nil {
		t.Fatalf("DecodeMessages partial error: %v", err)
	}
	aoc, ok = metrics[0].Data.(*model.AttitudeOrbitControlMetrics)
	if !ok {
		t.Fatalf("expected AttitudeOrbitControlMetrics, got %T", metrics[0].Data)
	}
	if got := aoc.Values["GNSS_No_telemetry_count"]; got != float64(0) {
		t.Fatalf("merged GNSS count mismatch: got=%#v", got)
	}
	if aoc.SampledValues["GNSS_No_telemetry_count"] {
		t.Fatal("merged stale GNSS count must not be marked sampled")
	}
	if !aoc.SampledValues["GNSS_ExpectedState"] {
		t.Fatal("fresh expected state should be marked sampled")
	}
}

func TestClientDecodeMessagesMarksSampledCounterMetricsBeforeMerge(t *testing.T) {
	client := NewClient(Option{}, nil)

	metrics, err := client.DecodeMessages(publishMessage(t, Payload{
		Component: "comm",
		Timestamp: 100,
		Values: map[string]interface{}{
			"TMEZD01046_CheckErrorCount": 1,
		},
	}))
	if err != nil {
		t.Fatalf("DecodeMessages comm error: %v", err)
	}
	comm, ok := metrics[0].Data.(*model.CommMetrics)
	if !ok {
		t.Fatalf("expected CommMetrics, got %T", metrics[0].Data)
	}
	if !comm.SampledValues["TMEZD01046_CheckErrorCount"] {
		t.Fatal("comm check-error count should be marked sampled")
	}

	metrics, err = client.DecodeMessages(publishMessage(t, Payload{
		Component: "comm",
		Timestamp: 101,
		Values: map[string]interface{}{
			"Communication_Telemetry_ExpectedState": 1,
		},
	}))
	if err != nil {
		t.Fatalf("DecodeMessages comm partial error: %v", err)
	}
	comm, ok = metrics[0].Data.(*model.CommMetrics)
	if !ok {
		t.Fatalf("expected CommMetrics, got %T", metrics[0].Data)
	}
	if comm.SampledValues["TMEZD01046_CheckErrorCount"] {
		t.Fatal("merged stale comm check-error count must not be marked sampled")
	}

	metrics, err = client.DecodeMessages(publishMessage(t, Payload{
		Component: "momentum_wheel",
		Timestamp: 102,
		Values: map[string]interface{}{
			"TMEZD01013_CheckErrorCount": 1,
		},
	}))
	if err != nil {
		t.Fatalf("DecodeMessages actuator error: %v", err)
	}
	actuator, ok := metrics[0].Data.(*model.ActuatorMetrics)
	if !ok {
		t.Fatalf("expected ActuatorMetrics, got %T", metrics[0].Data)
	}
	if !actuator.SampledValues["TMEZD01013_CheckErrorCount"] {
		t.Fatal("actuator check-error count should be marked sampled")
	}
}

func TestClientDecodeMessagesInfersComponentsFromMetricNames(t *testing.T) {
	client := NewClient(Option{}, nil)
	metrics, err := client.DecodeMessages(publishMessage(t, Payload{
		Timestamp: 200,
		Values: map[string]interface{}{
			"TMEZD01095cjb_BatteryVoltage": 24.0,
			"TMEGNC2029_WheelSpeedX":       100,
		},
	}))
	if err != nil {
		t.Fatalf("DecodeMessages error: %v", err)
	}
	if len(metrics) != 2 {
		t.Fatalf("metrics count mismatch: got=%d", len(metrics))
	}

	var gotPower, gotActuator bool
	for _, metric := range metrics {
		switch data := metric.Data.(type) {
		case *model.PowerMetrics:
			gotPower = true
			if data.BatteryVoltage != 24.0 {
				t.Fatalf("power battery voltage mismatch: got=%v", data.BatteryVoltage)
			}
		case *model.ActuatorMetrics:
			gotActuator = true
			if data.WheelSpeedX != 100 {
				t.Fatalf("wheel speed mismatch: got=%v", data.WheelSpeedX)
			}
		default:
			t.Fatalf("unexpected metric type %T", metric.Data)
		}
	}
	if !gotPower || !gotActuator {
		t.Fatalf("component inference missing types: power=%v actuator=%v", gotPower, gotActuator)
	}
}

func TestClientDecodeMessagesAcceptsFlatMetricPayload(t *testing.T) {
	client := NewClient(Option{}, nil)
	metrics, err := client.DecodeMessages(publishRawMessage(t, map[string]interface{}{
		"timestamp":                    300,
		"TMEZD01095cjb_BatteryVoltage": 24.0,
		"TMEGNC2029_WheelSpeedX":       100,
	}))
	if err != nil {
		t.Fatalf("DecodeMessages error: %v", err)
	}
	if len(metrics) != 2 {
		t.Fatalf("metrics count mismatch: got=%d", len(metrics))
	}
}

func TestClientEnqueuePreservesPendingMessagesInOrder(t *testing.T) {
	client := NewClient(Option{}, nil)
	client.updates = make(chan *protocol.Message, 2)

	client.enqueue(context.Background(), publishMessage(t, Payload{
		Component: "power",
		Timestamp: 100,
		Values: map[string]interface{}{
			"TMEZD01095cjb_BatteryVoltage": 18.5,
		},
	}))
	client.enqueue(context.Background(), publishMessage(t, Payload{
		Component: "power",
		Timestamp: 101,
		Values: map[string]interface{}{
			"TMEZD01095cjb_BatteryVoltage": 25.0,
		},
	}))

	for _, want := range []int64{100, 101} {
		select {
		case msg := <-client.updates:
			payloads, err := DecodePayloads(msg)
			if err != nil {
				t.Fatalf("DecodePayloads error: %v", err)
			}
			if got := payloads[0].Timestamp; got != want {
				t.Fatalf("timestamp mismatch: got %d want %d", got, want)
			}
		default:
			t.Fatalf("expected pending message timestamp=%d", want)
		}
	}

	select {
	case msg := <-client.updates:
		payloads, err := DecodePayloads(msg)
		if err != nil {
			t.Fatalf("DecodePayloads error: %v", err)
		}
		t.Fatalf("unexpected extra pending message timestamp=%d", payloads[0].Timestamp)
	default:
	}
}

func publishMessage(t *testing.T, body Payload) *protocol.Message {
	t.Helper()
	return publishRawMessage(t, body)
}

func publishRawMessage(t *testing.T, body interface{}) *protocol.Message {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	msg := protocol.NewMessage()
	msg.Data = data
	return msg
}

func TestClientHandlePublishClearsCompletedWheelCommandCache(t *testing.T) {
	client := NewClient(Option{}, business.NewDispatcher(nil))
	client.handlePublish(context.Background(), publishMessage(t, Payload{Component: "momentum_wheel", Values: map[string]interface{}{
		"SendCmd_K53029": 1, "TMEGNC2029_WheelSpeedX": 100, "TMEGNC2030_WheelSpeedY": 100, "TMEGNC2031_WheelSpeedZ": 100,
	}}))
	metrics, err := client.DecodeMessages(publishMessage(t, Payload{Component: "momentum_wheel", Values: map[string]interface{}{"TMEGNC2029_WheelSpeedX": 120}}))
	if err != nil {
		t.Fatal(err)
	}
	if metrics[0].Data.(*model.ActuatorMetrics).SendCmdK53029 != 0 {
		t.Fatal("partial publication must keep completed command cleared")
	}
	metrics, err = client.DecodeMessages(publishMessage(t, Payload{Component: "momentum_wheel", Values: map[string]interface{}{"SendCmd_K53029": 1}}))
	if err != nil {
		t.Fatal(err)
	}
	if metrics[0].Data.(*model.ActuatorMetrics).SendCmdK53029 != 1 {
		t.Fatal("explicit command must re-enable check")
	}
}

func TestStarTrackerStatesRemainIndependent(t *testing.T) {
	client := NewClient(Option{}, nil)
	metrics, err := client.DecodeMessages(publishMessage(t, Payload{Values: map[string]interface{}{
		"StarTracker1_power_status": true, "StarTracker1_ExpectedState": 1, "StarTracker2_ExpectedState": 0,
		"StarTracker1_No_telemetry_count": 3, "StarTracker2_No_telemetry_count": 9,
	}}))
	if err != nil {
		t.Fatal(err)
	}
	for _, bm := range metrics {
		switch data := bm.Data.(type) {
		case *model.PowerMetrics:
			if data.StarTracker1PowerStatus == nil || !*data.StarTracker1PowerStatus || data.StarTracker2PowerStatus != nil {
				t.Fatal("power state aliased or absent value treated as off")
			}
		case *model.AttitudeOrbitControlMetrics:
			if data.Values["StarTracker1_ExpectedState"] != float64(1) || data.Values["StarTracker2_ExpectedState"] != float64(0) {
				t.Fatalf("expected states mixed: %#v", data.Values)
			}
		}
	}
	metrics, err = client.DecodeMessages(publishMessage(t, Payload{Values: map[string]interface{}{"StarTracker2_power_status": false}}))
	if err != nil {
		t.Fatal(err)
	}
	power := metrics[0].Data.(*model.PowerMetrics)
	if power.StarTracker1PowerStatus == nil || !*power.StarTracker1PowerStatus || power.StarTracker2PowerStatus == nil || *power.StarTracker2PowerStatus {
		t.Fatal("partial update mixed devices")
	}
}

func TestWheelTelemetryIdentifiersDriveEachAxisAlert(t *testing.T) {
	for _, tc := range []struct{ key, axis string }{{"TMEGNC2029_WheelSpeedX", "X"}, {"TMEGNC2030_WheelSpeedY", "Y"}, {"TMEGNC2031_WheelSpeedZ", "Z"}} {
		t.Run(tc.axis, func(t *testing.T) {
			client := NewClient(Option{}, nil)
			metrics, err := client.DecodeMessages(publishMessage(t, Payload{Values: map[string]interface{}{"SendCmd_K53029": 1, tc.key: 125}}))
			if err != nil {
				t.Fatal(err)
			}
			if len(metrics) != 1 {
				t.Fatalf("wrong routing: %d", len(metrics))
			}
			wheel := metrics[0].Data.(*model.ActuatorMetrics)
			alerts := alert.CheckActuatorThresholds(wheel)
			if len(alerts) != 1 || alerts[0].AlertID != "YW-MomentumWheel-WheelSpeed_"+tc.axis || alerts[0].Source != tc.key {
				t.Fatalf("wrong axis alert: %#v", alerts)
			}
			if wheel.SendCmdK53029 != 1 {
				t.Fatal("partial abnormal sample must not clear command")
			}
			data, err := json.Marshal(wheel)
			if err != nil {
				t.Fatal(err)
			}
			var values map[string]interface{}
			if err := json.Unmarshal(data, &values); err != nil {
				t.Fatal(err)
			}
			if values[tc.key] != float64(125) {
				t.Fatalf("wrong serialized field: %s", data)
			}
		})
	}
}

func TestClient_StartupCommandIsNotReplayedFromCache(t *testing.T) {
	c := NewClient(Option{}, nil)
	for i, values := range []map[string]interface{}{
		{"TMEZD01247_LoadCurrent": 1.0},
		{"SendCmd_K51007": 1},
		{"TMEZD01247_LoadCurrent": 1.05},
	} {
		b, err := c.DecodeMessages(publishMessage(t, Payload{Component: "power", Timestamp: int64(100 + i), Values: values}))
		if err != nil {
			t.Fatal(err)
		}
		p := b[0].Data.(*model.PowerMetrics)
		if p.StartupCommands["K51007"] != (i == 1) {
			t.Fatalf("packet %d commands=%v", i, p.StartupCommands)
		}
	}
}
