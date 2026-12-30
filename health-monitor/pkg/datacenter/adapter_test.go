package datacenter

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"health-monitor/pkg/business"
	model "health-monitor/pkg/models"
	"health-monitor/pkg/state"
)

func testAdapter(t *testing.T) (*Adapter, *state.StateManager) {
	t.Helper()
	sm, err := state.NewStateManager()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sm.Close() })
	a, err := NewAdapter("default", 2*time.Minute, business.NewDispatcher(sm))
	if err != nil {
		t.Fatal(err)
	}
	return a, sm
}

func sample(key string, valueType int, value string, stamp int64) Sample {
	return Sample{MetricKey: key, Instance: "default", SourceTSMS: stamp, ReceiveTSMS: stamp + 10,
		ValueType: valueType, Value: json.RawMessage(value)}
}

func process(t *testing.T, a *Adapter, now time.Time, samples ...Sample) int {
	t.Helper()
	n, err := a.Process(context.Background(), samples, now)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestAdapter_PartialPowerDeduplicatesAtMillisecondPrecision(t *testing.T) {
	a, sm := testAdapter(t)
	now := time.Now()
	stamp := now.UnixMilli()
	input := sample("power.TMEZD01095cjb_BatteryVoltage", 2, "18.0", stamp)
	if n := process(t, a, now, input); n != 1 {
		t.Fatalf("processed=%d", n)
	}
	if !sm.GetAlertState("YW-power-TMEZD01095cjb_BatteryVoltage") {
		t.Fatal("low battery should fire")
	}
	for _, field := range []string{"TMEZD01011cjb_CPUVoltage", "TMEZD01096cjb_BusVoltage", "TMEZD01100cjb_ThermalRefVoltage", "TMEZD01247_LoadCurrent"} {
		if _, exists := sm.GetAlertStateWithExists("YW-power-" + field); exists {
			t.Fatalf("absent metric %s was evaluated", field)
		}
	}
	input.ReceiveTSMS++ // receiving the same source sample again is not new data.
	if n := process(t, a, now, input); n != 0 || len(sm.QueryHistory("power", time.Minute)) != 1 {
		t.Fatal("duplicate source sample must not enter state history")
	}
	// A new sample one millisecond later, even within the same second, is new.
	input.SourceTSMS++
	input.Value = json.RawMessage("24")
	process(t, a, now, input)
	if sm.GetAlertState("YW-power-TMEZD01095cjb_BatteryVoltage") {
		t.Fatal("new normal battery sample should resolve")
	}
	input.SourceTSMS -= 2
	input.Value = json.RawMessage("18.0")
	if n := process(t, a, now, input); n != 0 {
		t.Fatal("out of order sample must not dispatch")
	}
}

func TestAdapter_FiltersInvalidSamplesWithoutResolvingAlerts(t *testing.T) {
	a, sm := testAdapter(t)
	now := time.Now()
	base := sample("power.TMEZD01095cjb_BatteryVoltage", 2, "18.0", now.UnixMilli()-100)
	process(t, a, now, base)
	cases := map[string]func(*Sample){
		"quality":               func(s *Sample) { s.Quality = 1 },
		"other instance":        func(s *Sample) { s.Instance = "board2" },
		"stale":                 func(s *Sample) { s.SourceTSMS = now.Add(-3 * time.Minute).UnixMilli() },
		"future":                func(s *Sample) { s.SourceTSMS = now.Add(time.Minute).UnixMilli() },
		"missing timestamp":     func(s *Sample) { s.SourceTSMS = 0 },
		"text":                  func(s *Sample) { s.ValueType, s.Value = 3, json.RawMessage(`"24"`) },
		"boolean voltage":       func(s *Sample) { s.ValueType, s.Value = 4, json.RawMessage(`true`) },
		"null":                  func(s *Sample) { s.Value = json.RawMessage(`null`) },
		"null with whitespace":  func(s *Sample) { s.Value = json.RawMessage(` null `) },
		"wrong type":            func(s *Sample) { s.Value = json.RawMessage(`"24"`) },
		"unknown":               func(s *Sample) { s.MetricKey = "power.unknown" },
		"unsupported component": func(s *Sample) { s.MetricKey = "unknown.cpu_usage" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			input := base
			input.SourceTSMS++
			input.Value = json.RawMessage("24.0")
			mutate(&input)
			if n := process(t, a, now, input); n != 0 {
				t.Fatal("invalid sample dispatched")
			}
			if !sm.GetAlertState("YW-power-TMEZD01095cjb_BatteryVoltage") {
				t.Fatal("invalid sample must not resolve existing alert")
			}
		})
	}
}

func TestAdapter_MapsAllFiveComponentsAndAliases(t *testing.T) {
	a, sm := testAdapter(t)
	now := time.Now()
	stamp := now.UnixMilli()
	if n := process(t, a, now,
		sample("power.Communication_power_status", 4, "true", stamp),
		sample("thermal.TMEZD01066cjb_ThermalTemp", 2, "80.0", stamp),
		sample("communication.TMEZD01147_ReceiveRSSI", 1, "30", stamp),
		sample("gnc.GNSS__ExpectedState", 1, "1", stamp),
		sample("momentum_wheel.WheelSpeedX", 2, "100.0", stamp),
	); n != 5 {
		t.Fatalf("processed=%d want 5", n)
	}
	for _, id := range []string{"power", "thermal", "comm", "attitude_orbit_control", "momentum_wheel"} {
		history := sm.QueryHistory(id, time.Minute)
		if len(history) != 1 {
			t.Fatalf("%s history=%d", id, len(history))
		}
		bm := history[0].Data.(*model.BusinessMetrics)
		if bm.Timestamp != stamp/1000 {
			t.Fatalf("%s business timestamp must be seconds", id)
		}
		switch data := bm.Data.(type) {
		case *model.PowerMetrics:
			if !data.CommunicationPowerStatus {
				t.Fatal("boolean power status lost")
			}
		case *model.ActuatorMetrics:
			if data.WheelSpeedX != 100 || !data.SampledValues["TMEGNC2029_WheelSpeedX"] {
				t.Fatal("wheel alias not normalized")
			}
		case *model.AttitudeOrbitControlMetrics:
			if data.Values["GNSS_ExpectedState"] != float64(1) {
				t.Fatal("GNSS alias not normalized")
			}
		}
	}
	if !sm.GetAlertState("YW-thermal-TMEZD01066cjb_ThermalTemp") {
		t.Fatal("temperature alert missing")
	}
	if _, exists := sm.GetAlertStateWithExists("YW-thermal-TMEZD01067cjb_ThermalTemp"); exists {
		t.Fatal("missing temperature evaluated")
	}
	if _, exists := sm.GetAlertStateWithExists("YW-thermal-TMEZD01121_PlatformHeater"); exists {
		t.Fatal("missing heater evaluated")
	}
}

func TestAdapter_CountersRequireValidBaselineAndNewSamples(t *testing.T) {
	a, sm := testAdapter(t)
	now := time.Now()
	stamp := now.UnixMilli() - 1000
	snr := sample("communication.TMEZD01145_SNR", 1, "20", stamp)
	process(t, a, now, snr)
	count := sample("communication.Com_No_telemetry_count", 1, "5", stamp+1)
	process(t, a, now, snr, count)
	if _, exists := sm.GetAlertStateWithExists("YW-comm-Com_No_telemetry_count"); exists {
		t.Fatal("first counter must establish baseline")
	}
	count.SourceTSMS++
	count.Value = json.RawMessage("6")
	process(t, a, now, snr, count)
	if !sm.GetAlertState("YW-comm-Com_No_telemetry_count") {
		t.Fatal("increased counter should fire")
	}
	snr.SourceTSMS += 3
	process(t, a, now, snr, count)
	if !sm.GetAlertState("YW-comm-Com_No_telemetry_count") {
		t.Fatal("repeated counter must not resolve")
	}
	count.SourceTSMS++
	process(t, a, now, snr, count)
	if sm.GetAlertState("YW-comm-Com_No_telemetry_count") {
		t.Fatal("new unchanged count should resolve")
	}
}

func TestAdapter_ExpiredExpectedStateIsNotReused(t *testing.T) {
	a, sm := testAdapter(t)
	now := time.Now()
	expected := sample("thermal.PlatformHeatingSwitch_ExpectedState", 4, "true", now.UnixMilli())
	actual := sample("thermal.TMEZD01121_PlatformHeater", 4, "true", now.UnixMilli())
	process(t, a, now, expected, actual)
	later := now.Add(3 * time.Minute)
	actual.SourceTSMS = later.UnixMilli()
	actual.Value = json.RawMessage("false")
	process(t, a, later, expected, actual)
	history := sm.QueryHistory("thermal", time.Minute)
	latest := history[len(history)-1].Data.(*model.BusinessMetrics).Data.(*model.ThermalMetrics)
	if latest.PlatformHeatingExpected != nil {
		t.Fatal("expired expected state reused")
	}
}

func TestAdapter_WheelCommandIsConsumedUntilNewCommandSample(t *testing.T) {
	a, sm := testAdapter(t)
	now := time.Now()
	stamp := now.UnixMilli() - 10
	inputs := []Sample{
		sample("momentum_wheel.SendCmd_K53029", 1, "1", stamp),
		sample("momentum_wheel.WheelSpeedX", 2, "100.0", stamp),
		sample("momentum_wheel.WheelSpeedY", 2, "100.0", stamp),
		sample("momentum_wheel.WheelSpeedZ", 2, "100.0", stamp),
	}
	process(t, a, now, inputs...)
	if a.wheelCmd != 0 {
		t.Fatal("all normal wheel speeds should consume command")
	}
	inputs[1].SourceTSMS++
	inputs[1].Value = json.RawMessage("50.0")
	process(t, a, now, inputs...)
	if sm.GetAlertState("YW-MomentumWheel-WheelSpeed_X") {
		t.Fatal("consumed command was retriggered")
	}
	inputs[0].SourceTSMS += 2
	inputs[1].SourceTSMS++
	process(t, a, now, inputs...)
	if !sm.GetAlertState("YW-MomentumWheel-WheelSpeed_X") {
		t.Fatal("new command should enable checks")
	}
}

func TestFieldKind_RejectsTruncationAndOverflow(t *testing.T) {
	for _, test := range []struct {
		kind  fieldKind
		value interface{}
	}{
		{uint8Field, float64(256)}, {uint16Field, float64(65536)}, {uint32Field, float64(-1)},
		{int16Field, float64(32768)}, {int16Field, 100.5}, {boolField, float64(2)}, {realField, true},
	} {
		if _, ok := test.kind.validate(test.value); ok {
			t.Fatalf("accepted kind=%d value=%v", test.kind, test.value)
		}
	}
}

func TestAdapter_StartupUsesSourceTimes(t *testing.T) {
	a, sm := testAdapter(t)
	now := time.Now()
	stamp := now.UnixMilli() - 5000
	const id = "YW-power-TMEZD01247_LoadCurrent_K50001"
	current := func(at int64, value string) Sample { return sample("power.TMEZD01247_LoadCurrent", 2, value, stamp+at) }
	cmd := sample("power.SendCmd_K50001", 1, "1", stamp+2000)
	process(t, a, now, current(0, "0.5"))
	process(t, a, now, cmd, current(1900, "1.0"))
	process(t, a, now, cmd, current(2000, "1.0"))
	if _, exists := sm.GetAlertStateWithExists(id); exists {
		t.Fatal("pre-command or simultaneous sample evaluated")
	}
	process(t, a, now, cmd, current(2100, "1.03"))
	if !sm.GetAlertState(id) {
		t.Fatal("missed low increment")
	}
	process(t, a, now, current(2200, "1.2"))
	if sm.GetAlertState(id) {
		t.Fatal("missed recovery")
	}
}

func TestAdapter_WorkbookFieldsOverVSOA(t *testing.T) {
	a, sm := testAdapter(t)
	now := time.Now()
	stamp := now.UnixMilli()
	items := []Sample{
		sample("power.StarTrackerl1_power_status", 4, "true", stamp),
		sample("power.StarTrackerl2_power_status", 1, "0", stamp),
		sample("gnc.StarTrackerl1_ExpectedState", 4, "false", stamp),
		sample("gnc.StarTrackerl2_ExpectedState", 4, "true", stamp),
		sample("gnc.StarTrackerl1_No_telemetry_count", 1, "3", stamp),
		sample("gnc.StarTrackerl2_No_telemetry_count", 1, "7", stamp),
		sample("communication.TMEZD01155_SwitchState", 4, "true", stamp),
		sample("momentum_wheel.MomentumWheel_ExpectedState", 4, "true", stamp),
		sample("momentum_wheel.MomentumWheel_SoftwareRecInstructionCount", 1, "11", stamp),
		sample("momentum_wheel.MomentumWheel_CorrectRecInstructionCount", 1, "9", stamp),
		sample("momentum_wheel.MomentumWheel_CommandSeriaPortCount", 1, "8", stamp),
		sample("node.cpu_usage", 2, "0.25", stamp),
		sample("container.cpu_usage", 2, "0.75", stamp),
		sample("service.require_healthy", 4, "false", stamp),
		sample("service.instance_online_min", 1, "2", stamp),
	}
	for i := 0; i < 10; i++ {
		items = append(items, sample(fmt.Sprintf("thermal.TMEZD%05d_ThermalTemps", 1066+i), 2, fmt.Sprint(20+i), stamp))
	}
	raw, err := json.Marshal(map[string]any{"result": 0, "count": len(items), "items": items})
	if err != nil {
		t.Fatal(err)
	}
	client := Client{Address: wireServer(t, func() []byte { return raw })}
	samples, err := client.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n := process(t, a, now, samples...); n != 8 {
		t.Fatalf("components=%d", n)
	}
	get := func(id string) any {
		t.Helper()
		h := sm.QueryHistory(id, time.Minute)
		if len(h) != 1 {
			t.Fatalf("%s history=%d", id, len(h))
		}
		return h[0].Data.(*model.BusinessMetrics).Data
	}
	p := get("power").(*model.PowerMetrics)
	if p.StarTracker1PowerStatus == nil || !*p.StarTracker1PowerStatus || p.StarTracker2PowerStatus == nil || *p.StarTracker2PowerStatus {
		t.Fatal("star tracker power states lost")
	}
	g := get("attitude_orbit_control").(*model.AttitudeOrbitControlMetrics).Values
	if g["StarTracker1_ExpectedState"] != float64(0) || g["StarTracker2_ExpectedState"] != float64(1) || g["StarTracker1_No_telemetry_count"] != float64(3) || g["StarTracker2_No_telemetry_count"] != float64(7) {
		t.Fatal(g)
	}
	if get("comm").(*model.CommMetrics).TransmitSwitch != 1 {
		t.Fatal("boolean switch lost")
	}
	w := get("momentum_wheel").(*model.ActuatorMetrics)
	if w.ExpectedState == nil || *w.ExpectedState != 1 || w.SoftwareRecInstructionCount != 11 || w.CorrectRecInstructionCount != 9 || w.CommandSerialPortCount != 8 {
		t.Fatal(w)
	}
	for i, v := range get("thermal").(*model.ThermalMetrics).ThermalTemps {
		if v != float64(20+i) {
			t.Fatalf("temperature %d=%v", i, v)
		}
	}
	if get("node").(*model.ResourceMetrics).Values["cpu_usage"] != 0.25 || get("container").(*model.ResourceMetrics).Values["cpu_usage"] != 0.75 {
		t.Fatal("usage mixed across components")
	}
	service := get("service").(*model.ResourceMetrics)
	if service.Values["require_healthy"] != false || service.Values["instance_online_min"] != float64(2) {
		t.Fatal(service)
	}
	if process(t, a, now, sample("thermal.ThermalTemp1", 2, "20", stamp)) != 0 {
		t.Fatal("repeated alias dispatched")
	}
}

func TestAdapter_WorkbookUnavailableValues(t *testing.T) {
	a, _ := testAdapter(t)
	now := time.Now()
	for _, k := range []string{"thermal.TMEZD01066_ThermalTemps", "thermal.TMEZD01084_BatteryTemp1", "thermal.TMEZD01085_BatteryTemp2", "communication.TMEZD01147_ReceiveRSSI", "power.GNSSB_power_status", "communication.TMEZD01155_SwitchState"} {
		if process(t, a, now, sample(k, 1, "-1", now.UnixMilli())) != 0 {
			t.Errorf("accepted unavailable %s", k)
		}
	}
	if process(t, a, now, sample("thermal.PlatformThermalTemp", 2, "-1.0", now.UnixMilli()), sample("momentum_wheel.TMEGNC2029_WheelSpeedX", 1, "-1", now.UnixMilli())) != 2 {
		t.Fatal("valid negative measurement lost")
	}
}
