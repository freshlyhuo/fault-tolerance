package alert

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"health-monitor/pkg/config"
	"health-monitor/pkg/models"
	"health-monitor/pkg/state"
)

func storeBusinessMetric(t *testing.T, sm *state.StateManager, data interface{}) {
	t.Helper()
	err := sm.UpdateMetric(&state.BusinessMetric{
		Data: &model.BusinessMetrics{
			Timestamp: time.Now().Unix(),
			Data:      data,
		},
		Timestamp: time.Now().Unix(),
	})
	if err != nil {
		t.Fatalf("UpdateMetric failed: %v", err)
	}
}

func hasAlert(alerts []*model.AlertEvent, id string) bool {
	for _, alert := range alerts {
		if alert.AlertID == id && alert.Status == model.AlertStatusFiring {
			return true
		}
	}
	return false
}

func hasResolvedAlert(alerts []*model.AlertEvent, id string) bool {
	for _, alert := range alerts {
		if alert.AlertID == id && alert.Status == model.AlertStatusResolved {
			return true
		}
	}
	return false
}

func TestCountAlertStatuses(t *testing.T) {
	firing, resolved := countAlertStatuses([]*model.AlertEvent{
		{AlertID: "A", Status: model.AlertStatusFiring},
		{AlertID: "B", Status: model.AlertStatusResolved},
		{AlertID: "C"},
		nil,
	})
	if firing != 2 || resolved != 1 {
		t.Fatalf("unexpected counts: firing=%d resolved=%d", firing, resolved)
	}
}

func TestCheckCommThresholdsWithStateUsesHistoryDeltas(t *testing.T) {
	sm, err := state.NewStateManager()
	if err != nil {
		t.Fatalf("NewStateManager failed: %v", err)
	}
	defer sm.Close()

	storeBusinessMetric(t, sm, &model.CommMetrics{
		ReceiveCmdCount:                     100,
		O1ReceiveDeviceResponseCount:        10,
		O1ReceiveTelemetryResponseCount:     20,
		O1ReceiveRemoteControlResponseCount: 30,
		ReceiveCTACount:                     40,
		ParityErrorCount:                    1,
		NoTelemetryCount:                    2,
	})

	alerts := CheckCommThresholdsWithState(&model.CommMetrics{
		ReceiveCmdCount:                     100,
		O1ReceiveDeviceResponseCount:        10,
		O1ReceiveTelemetryResponseCount:     20,
		O1ReceiveRemoteControlResponseCount: 30,
		ReceiveCTACount:                     40,
		ParityErrorCount:                    2,
		NoTelemetryCount:                    3,
	}, sm)

	if !hasAlert(alerts, "YW-comm-TMEZD01004cjb_InstructionCount") {
		t.Fatalf("expected instruction count no-increase alert")
	}
	if !hasAlert(alerts, "YW-comm-noresponse") {
		t.Fatalf("expected O1 no-response alert")
	}
	if !hasAlert(alerts, "YW-comm-TMEZD01150_ReceiveCTACount") {
		t.Fatalf("expected CTA count no-increase alert")
	}
	if !hasAlert(alerts, "YW-comm-TMEZD01046_CheckErrorCount") {
		t.Fatalf("expected check error count increase alert")
	}
	if !hasAlert(alerts, "YW-comm-Com_No_telemetry_count") {
		t.Fatalf("expected no telemetry count increase alert")
	}
}

func TestCheckCommThresholdsSkipsStaleMergedCounterValues(t *testing.T) {
	sm, err := state.NewStateManager()
	if err != nil {
		t.Fatalf("NewStateManager failed: %v", err)
	}
	defer sm.Close()

	storeBusinessMetric(t, sm, &model.CommMetrics{
		ParityErrorCount: 0,
		SampledValues: map[string]bool{
			"TMEZD01046_CheckErrorCount": true,
		},
	})

	fault := &model.CommMetrics{
		ParityErrorCount: 1,
		SampledValues: map[string]bool{
			"TMEZD01046_CheckErrorCount": true,
		},
	}
	storeBusinessMetric(t, sm, fault)
	alerts := CheckCommThresholdsWithState(fault, sm)
	if !hasAlert(alerts, "YW-comm-TMEZD01046_CheckErrorCount") {
		t.Fatalf("expected comm check-error firing alert")
	}

	staleMerged := &model.CommMetrics{
		ParityErrorCount: 1,
		SampledValues: map[string]bool{
			"Communication_Telemetry_ExpectedState": true,
		},
	}
	storeBusinessMetric(t, sm, staleMerged)
	alerts = CheckCommThresholdsWithState(staleMerged, sm)
	if hasResolvedAlert(alerts, "YW-comm-TMEZD01046_CheckErrorCount") {
		t.Fatalf("stale merged comm check-error count must not resolve")
	}
	if len(alerts) != 0 {
		t.Fatalf("stale merged comm counter should not produce alerts, got=%d", len(alerts))
	}
}

func TestCheckCommThresholdsSkipsStaleMergedNotIncreasedCounters(t *testing.T) {
	sm, err := state.NewStateManager()
	if err != nil {
		t.Fatalf("NewStateManager failed: %v", err)
	}
	defer sm.Close()

	storeBusinessMetric(t, sm, &model.CommMetrics{
		ReceiveCmdCount: 10,
		SampledValues: map[string]bool{
			"TMEZD01004cjb_InstructionCount": true,
		},
	})

	staleMerged := &model.CommMetrics{
		ReceiveCmdCount: 10,
		SampledValues: map[string]bool{
			"Communication_Telemetry_ExpectedState": true,
		},
	}
	storeBusinessMetric(t, sm, staleMerged)
	alerts := CheckCommThresholdsWithState(staleMerged, sm)
	if hasAlert(alerts, "YW-comm-TMEZD01004cjb_InstructionCount") {
		t.Fatalf("stale merged receive command count must not fire no-increase alert")
	}
	if len(alerts) != 0 {
		t.Fatalf("stale merged comm not-increased counter should not produce alerts, got=%d", len(alerts))
	}
}

func TestCheckCommThresholdsWithStateChecksExpectedStates(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "thresholds.json")
	cfg := []byte(`{
		"comm": {
			"transmission_channel_ExpectedState": { "value": 1 },
			"Communication_Telemetry_ExpectedState": { "value": 1 },
			"Communicator_RemoteControl_ExpectedState": { "value": 1 }
		}
	}`)
	if err := os.WriteFile(cfgPath, cfg, 0o600); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	t.Setenv("HM_THRESHOLD_CONFIG", cfgPath)
	config.ResetThresholdCachesForTest()
	defer config.ResetThresholdCachesForTest()

	alerts := CheckCommThresholdsWithState(&model.CommMetrics{
		TransmitSwitch:           0,
		TelemetryEncryptStatus:   0,
		TelecontrolEncryptStatus: 0,
	}, nil)

	if !hasAlert(alerts, "YW-comm-TMEZD01155_SwitchState") {
		t.Fatalf("expected transmission switch state alert")
	}
	if !hasAlert(alerts, "YW-comm-TMEZD01167_TelemetryEncryptStatus") {
		t.Fatalf("expected telemetry encrypt state alert")
	}
	if !hasAlert(alerts, "YW-comm-TMEZD01168_TelemetryEncryptStatus") {
		t.Fatalf("expected remote-control encrypt state alert")
	}
}

func TestCheckThermalThresholdsWithStateDeduplicatesTemperatureAlerts(t *testing.T) {
	sm, err := state.NewStateManager()
	if err != nil {
		t.Fatalf("NewStateManager failed: %v", err)
	}
	defer sm.Close()

	var temps [10]float64
	for i := range temps {
		temps[i] = 20
	}
	temps[0] = 65
	metrics := &model.ThermalMetrics{
		ThermalTemps: temps,
		BatteryTemp1: 20,
		BatteryTemp2: 20,
	}

	alerts := CheckThermalThresholdsWithState(metrics, sm)
	if !hasAlert(alerts, "YW-thermal-TMEZD01066cjb_ThermalTemp") {
		t.Fatalf("expected first thermal temperature alert")
	}

	alerts = CheckThermalThresholdsWithState(metrics, sm)
	if hasAlert(alerts, "YW-thermal-TMEZD01066cjb_ThermalTemp") {
		t.Fatalf("did not expect duplicate thermal temperature alert")
	}
}

func TestCheckActuatorThresholdsWithStateChecksNoTelemetryIncrease(t *testing.T) {
	sm, err := state.NewStateManager()
	if err != nil {
		t.Fatalf("NewStateManager failed: %v", err)
	}
	defer sm.Close()

	storeBusinessMetric(t, sm, &model.ActuatorMetrics{
		WheelSpeedX:      100,
		WheelSpeedY:      100,
		WheelSpeedZ:      100,
		NoTelemetryCount: 1,
	})

	alerts := CheckActuatorThresholdsWithState(&model.ActuatorMetrics{
		WheelSpeedX:      100,
		WheelSpeedY:      100,
		WheelSpeedZ:      100,
		NoTelemetryCount: 2,
	}, sm)

	if !hasAlert(alerts, "YW-MomentumWheel-MomentumWheel_No_telemetry_count") {
		t.Fatalf("expected momentum wheel no telemetry count increase alert")
	}
}

func TestCheckActuatorThresholdsChecksWheelSpeedOnlyWhenCommandSet(t *testing.T) {
	alerts := CheckActuatorThresholdsWithState(&model.ActuatorMetrics{
		SendCmdK53029: 0,
		WheelSpeedX:   120,
		WheelSpeedY:   80,
		WheelSpeedZ:   120,
	}, nil)
	if hasAlert(alerts, "YW-MomentumWheel-WheelSpeed_X") ||
		hasAlert(alerts, "YW-MomentumWheel-WheelSpeed_Y") ||
		hasAlert(alerts, "YW-MomentumWheel-WheelSpeed_Z") {
		t.Fatalf("did not expect wheel speed alerts when SendCmd_K53029 is not 1")
	}

	alerts = CheckActuatorThresholdsWithState(&model.ActuatorMetrics{
		SendCmdK53029: 1,
		WheelSpeedX:   120,
		WheelSpeedY:   80,
		WheelSpeedZ:   120,
	}, nil)
	if !hasAlert(alerts, "YW-MomentumWheel-WheelSpeed_X") ||
		!hasAlert(alerts, "YW-MomentumWheel-WheelSpeed_Y") ||
		!hasAlert(alerts, "YW-MomentumWheel-WheelSpeed_Z") {
		t.Fatalf("expected wheel speed alerts when SendCmd_K53029 is 1")
	}
}

func TestCheckActuatorThresholdsUsesWheelSpeedToleranceAround100(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "thresholds.json")
	cfg := []byte(`{
		"MomentumWheel": {
			"TMEGNC2029_WheelSpeedX": { "min": 0, "max": 1000, "unit": "rpm" },
			"TMEGNC2030_WheelSpeedY": { "min": 0, "max": 1000, "unit": "rpm" },
			"TMEGNC2031_WheelSpeedZ": { "min": 0, "max": 1000, "unit": "rpm" },
			"wheel_speed_tolerance": 5
		}
	}`)
	if err := os.WriteFile(cfgPath, cfg, 0o600); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	t.Setenv("HM_THRESHOLD_CONFIG", cfgPath)
	config.ResetThresholdCachesForTest()
	defer config.ResetThresholdCachesForTest()

	alerts := CheckActuatorThresholdsWithState(&model.ActuatorMetrics{
		SendCmdK53029: 1,
		WheelSpeedX:   106,
		WheelSpeedY:   94,
		WheelSpeedZ:   100,
	}, nil)
	if !hasAlert(alerts, "YW-MomentumWheel-WheelSpeed_X") ||
		!hasAlert(alerts, "YW-MomentumWheel-WheelSpeed_Y") {
		t.Fatalf("expected wheel speed alerts outside 100+-wheel_speed_tolerance")
	}
	if hasAlert(alerts, "YW-MomentumWheel-WheelSpeed_Z") {
		t.Fatalf("did not expect wheel speed alert inside 100+-wheel_speed_tolerance")
	}
}

func TestCheckActuatorThresholdsDeduplicatesWheelSpeedAlertsWithState(t *testing.T) {
	sm, err := state.NewStateManager()
	if err != nil {
		t.Fatalf("NewStateManager failed: %v", err)
	}
	defer sm.Close()

	alerts := CheckActuatorThresholdsWithState(&model.ActuatorMetrics{
		SendCmdK53029: 1,
		WheelSpeedX:   120,
		WheelSpeedY:   100,
		WheelSpeedZ:   100,
	}, sm)
	if !hasAlert(alerts, "YW-MomentumWheel-WheelSpeed_X") {
		t.Fatalf("expected first wheel speed alert")
	}

	alerts = CheckActuatorThresholdsWithState(&model.ActuatorMetrics{
		SendCmdK53029: 1,
		WheelSpeedX:   120,
		WheelSpeedY:   100,
		WheelSpeedZ:   100,
	}, sm)
	if hasAlert(alerts, "YW-MomentumWheel-WheelSpeed_X") {
		t.Fatalf("did not expect duplicate wheel speed alert")
	}

	alerts = CheckActuatorThresholdsWithState(&model.ActuatorMetrics{
		SendCmdK53029: 1,
		WheelSpeedX:   100,
		WheelSpeedY:   100,
		WheelSpeedZ:   100,
	}, sm)
	if len(alerts) != 1 || alerts[0].AlertID != "YW-MomentumWheel-WheelSpeed_X" || alerts[0].Status != model.AlertStatusResolved {
		t.Fatalf("expected one resolved wheel speed alert, got=%#v", alerts)
	}
}

func TestCheckActuatorThresholdsWithStateChecksErrorCountIncreases(t *testing.T) {
	sm, err := state.NewStateManager()
	if err != nil {
		t.Fatalf("NewStateManager failed: %v", err)
	}
	defer sm.Close()

	storeBusinessMetric(t, sm, &model.ActuatorMetrics{
		WheelSpeedX:           100,
		WheelSpeedY:           100,
		WheelSpeedZ:           100,
		CheckErrorCount:       1,
		FrameHeaderErrorCount: 1,
		FrameLengthErrorCount: 1,
		ResetCount:            1,
	})

	alerts := CheckActuatorThresholdsWithState(&model.ActuatorMetrics{
		WheelSpeedX:           100,
		WheelSpeedY:           100,
		WheelSpeedZ:           100,
		CheckErrorCount:       2,
		FrameHeaderErrorCount: 2,
		FrameLengthErrorCount: 2,
		ResetCount:            2,
	}, sm)

	expectedAlerts := []string{
		"YW-AttitudeOrbitControl-TMEZD01013_CheckErrorCount",
		"YW-AttitudeOrbitControl-TMEZD01014_FrameHeaderErrorCount",
		"YW-AttitudeOrbitControl-TMEZD01015_FrameLengthErrorCount",
		"YW-AttitudeOrbitControl-TMEZD01016_ResetCount",
	}
	for _, id := range expectedAlerts {
		if !hasAlert(alerts, id) {
			t.Fatalf("expected alert %s", id)
		}
	}
}

func TestCheckActuatorThresholdsSkipsStaleMergedCounterValues(t *testing.T) {
	sm, err := state.NewStateManager()
	if err != nil {
		t.Fatalf("NewStateManager failed: %v", err)
	}
	defer sm.Close()

	storeBusinessMetric(t, sm, &model.ActuatorMetrics{
		WheelSpeedX:     100,
		WheelSpeedY:     100,
		WheelSpeedZ:     100,
		CheckErrorCount: 0,
		SampledValues: map[string]bool{
			"TMEZD01013_CheckErrorCount": true,
		},
	})

	fault := &model.ActuatorMetrics{
		WheelSpeedX:     100,
		WheelSpeedY:     100,
		WheelSpeedZ:     100,
		CheckErrorCount: 1,
		SampledValues: map[string]bool{
			"TMEZD01013_CheckErrorCount": true,
		},
	}
	storeBusinessMetric(t, sm, fault)
	alerts := CheckActuatorThresholdsWithState(fault, sm)
	if !hasAlert(alerts, "YW-AttitudeOrbitControl-TMEZD01013_CheckErrorCount") {
		t.Fatalf("expected actuator check-error firing alert")
	}

	staleMerged := &model.ActuatorMetrics{
		WheelSpeedX:     100,
		WheelSpeedY:     100,
		WheelSpeedZ:     100,
		CheckErrorCount: 1,
		SampledValues: map[string]bool{
			"TMEGNC2029_WheelSpeedX": true,
			"TMEGNC2030_WheelSpeedY": true,
			"TMEGNC2031_WheelSpeedZ": true,
		},
	}
	storeBusinessMetric(t, sm, staleMerged)
	alerts = CheckActuatorThresholdsWithState(staleMerged, sm)
	if hasResolvedAlert(alerts, "YW-AttitudeOrbitControl-TMEZD01013_CheckErrorCount") {
		t.Fatalf("stale merged actuator check-error count must not resolve")
	}
	if len(alerts) != 0 {
		t.Fatalf("stale merged actuator counter should not produce alerts, got=%d", len(alerts))
	}
}

func TestCheckAttitudeOrbitControlSkipsExpectedAndReceiveCounters(t *testing.T) {
	sm, err := state.NewStateManager()
	if err != nil {
		t.Fatalf("NewStateManager failed: %v", err)
	}
	defer sm.Close()

	storeBusinessMetric(t, sm, &model.AttitudeOrbitControlMetrics{
		Values: map[string]interface{}{
			"GNSS_ExpectedState":               1,
			"GNSS_SoftwareRecInstructionCount": 10,
			"TMEZD01041_CheckErrorCount":       1,
		},
	})

	alerts := CheckAttitudeOrbitControlThresholdsWithState(&model.AttitudeOrbitControlMetrics{
		Values: map[string]interface{}{
			"GNSS_ExpectedState":               0,
			"GNSS_SoftwareRecInstructionCount": 11,
			"TMEZD01041_CheckErrorCount":       2,
		},
	}, sm)

	if hasAlert(alerts, "YW-AttitudeOrbitControl-GNSS_ExpectedState") {
		t.Fatalf("did not expect expected-state alert")
	}
	if hasAlert(alerts, "YW-AttitudeOrbitControl-GNSS_SoftwareRecInstructionCount") {
		t.Fatalf("did not expect software receive count alert")
	}
	if !hasAlert(alerts, "YW-AttitudeOrbitControl-TMEZD01041_CheckErrorCount") {
		t.Fatalf("expected check error count increase alert")
	}
}

func TestCheckAttitudeOrbitControlIncreaseRules(t *testing.T) {
	sm, err := state.NewStateManager()
	if err != nil {
		t.Fatalf("NewStateManager failed: %v", err)
	}
	defer sm.Close()

	storeBusinessMetric(t, sm, &model.AttitudeOrbitControlMetrics{
		Values: map[string]interface{}{
			"GNSS_No_telemetry_count":         1,
			"TMEZD01044_ResetCount":           1,
			"Gyroscope_No_telemetry_count":    1,
			"TMEZD01021_CheckErrorCount":      1,
			"MEMS_No_telemetry_count":         1,
			"TMEZD01025_CheckErrorCount":      1,
			"StarTrackerl_No_telemetry_count": 1,
			"TMEZD01033_CheckErrorCount":      1,
		},
	})

	alerts := CheckAttitudeOrbitControlThresholdsWithState(&model.AttitudeOrbitControlMetrics{
		Values: map[string]interface{}{
			"GNSS_No_telemetry_count":         2,
			"TMEZD01044_ResetCount":           2,
			"Gyroscope_No_telemetry_count":    2,
			"TMEZD01021_CheckErrorCount":      2,
			"MEMS_No_telemetry_count":         2,
			"TMEZD01025_CheckErrorCount":      2,
			"StarTrackerl_No_telemetry_count": 2,
			"TMEZD01033_CheckErrorCount":      2,
		},
	}, sm)

	expectedAlerts := []string{
		"YW-AttitudeOrbitControl-GNSS_No_telemetry_count",
		"YW-AttitudeOrbitControl-TMEZD01044_ResetCount",
		"YW-AttitudeOrbitControl-Gyroscope_No_telemetry_count",
		"YW-AttitudeOrbitControl-TMEZD01021_CheckErrorCount",
		"YW-AttitudeOrbitControl-MEMS_No_telemetry_count",
		"YW-AttitudeOrbitControl-TMEZD01025_CheckErrorCount",
		"YW-AttitudeOrbitControl-StarTrackerl_No_telemetry_count",
		"YW-AttitudeOrbitControl-TMEZD01033_CheckErrorCount",
	}
	for _, id := range expectedAlerts {
		if !hasAlert(alerts, id) {
			t.Fatalf("expected alert %s", id)
		}
	}
}

func TestCheckAttitudeOrbitControlGNSSResetCount_FiringAndResolved(t *testing.T) {
	sm, err := state.NewStateManager()
	if err != nil {
		t.Fatal(err)
	}
	defer sm.Close()
	const key = "TMEZD01044_ResetCount"
	const alertID = "YW-AttitudeOrbitControl-" + key
	previous := &model.AttitudeOrbitControlMetrics{Values: map[string]interface{}{key: 1}}
	current := &model.AttitudeOrbitControlMetrics{Values: map[string]interface{}{key: 2}, SampledValues: map[string]bool{key: true}}
	storeBusinessMetric(t, sm, previous)
	alerts := CheckAttitudeOrbitControlThresholdsWithState(current, sm)
	if len(alerts) != 1 || !hasAlert(alerts, alertID) {
		t.Fatalf("expected GNSS reset alert, got %+v", alerts)
	}
	if alerts[0].FaultCode != "YW-O2-CS-8" || alerts[0].MetricValue != 2 {
		t.Fatalf("unexpected GNSS reset alert: %+v", alerts[0])
	}
	storeBusinessMetric(t, sm, current)
	stable := &model.AttitudeOrbitControlMetrics{Values: map[string]interface{}{key: 2}, SampledValues: map[string]bool{key: true}}
	alerts = CheckAttitudeOrbitControlThresholdsWithState(stable, sm)
	if !hasResolvedAlert(alerts, alertID) {
		t.Fatalf("expected GNSS reset recovery, got %+v", alerts)
	}
}

func TestCheckAttitudeOrbitControlSkipsResolvedForMergedStaleCounters(t *testing.T) {
	sm, err := state.NewStateManager()
	if err != nil {
		t.Fatalf("NewStateManager failed: %v", err)
	}
	defer sm.Close()

	storeBusinessMetric(t, sm, &model.AttitudeOrbitControlMetrics{
		Values: map[string]interface{}{
			"GNSS_No_telemetry_count":    0,
			"TMEZD01041_CheckErrorCount": 0,
		},
		SampledValues: map[string]bool{
			"GNSS_No_telemetry_count":    true,
			"TMEZD01041_CheckErrorCount": true,
		},
	})

	fault := &model.AttitudeOrbitControlMetrics{
		Values: map[string]interface{}{
			"GNSS_No_telemetry_count":    1,
			"TMEZD01041_CheckErrorCount": 1,
		},
		SampledValues: map[string]bool{
			"GNSS_No_telemetry_count":    true,
			"TMEZD01041_CheckErrorCount": true,
		},
	}
	storeBusinessMetric(t, sm, fault)
	alerts := CheckAttitudeOrbitControlThresholdsWithState(fault, sm)
	if !hasAlert(alerts, "YW-AttitudeOrbitControl-GNSS_No_telemetry_count") {
		t.Fatalf("expected GNSS no-telemetry firing alert")
	}
	if !hasAlert(alerts, "YW-AttitudeOrbitControl-TMEZD01041_CheckErrorCount") {
		t.Fatalf("expected GNSS check-error firing alert")
	}

	staleMerged := &model.AttitudeOrbitControlMetrics{
		Values: map[string]interface{}{
			"GNSS_No_telemetry_count":    1,
			"TMEZD01041_CheckErrorCount": 1,
			"GNSS_ExpectedState":         1,
		},
		SampledValues: map[string]bool{
			"GNSS_ExpectedState": true,
		},
	}
	storeBusinessMetric(t, sm, staleMerged)
	alerts = CheckAttitudeOrbitControlThresholdsWithState(staleMerged, sm)
	if hasResolvedAlert(alerts, "YW-AttitudeOrbitControl-GNSS_No_telemetry_count") {
		t.Fatalf("stale merged GNSS no-telemetry count must not resolve")
	}
	if hasResolvedAlert(alerts, "YW-AttitudeOrbitControl-TMEZD01041_CheckErrorCount") {
		t.Fatalf("stale merged GNSS check-error count must not resolve")
	}
	if len(alerts) != 0 {
		t.Fatalf("stale merged counters should not produce alerts, got=%d", len(alerts))
	}

	nextMinute := &model.AttitudeOrbitControlMetrics{
		Values: map[string]interface{}{
			"GNSS_No_telemetry_count":    1,
			"TMEZD01041_CheckErrorCount": 1,
		},
		SampledValues: map[string]bool{
			"GNSS_No_telemetry_count":    true,
			"TMEZD01041_CheckErrorCount": true,
		},
	}
	storeBusinessMetric(t, sm, nextMinute)
	alerts = CheckAttitudeOrbitControlThresholdsWithState(nextMinute, sm)
	if !hasResolvedAlert(alerts, "YW-AttitudeOrbitControl-GNSS_No_telemetry_count") {
		t.Fatalf("fresh unchanged GNSS no-telemetry count should resolve")
	}
	if !hasResolvedAlert(alerts, "YW-AttitudeOrbitControl-TMEZD01041_CheckErrorCount") {
		t.Fatalf("fresh unchanged GNSS check-error count should resolve")
	}
}

func TestCheckActuatorThresholdsClearsCommandOnlyWhenAllWheelsNormal(t *testing.T) {
	sm, err := state.NewStateManager()
	if err != nil {
		t.Fatal(err)
	}
	defer sm.Close()
	metrics := &model.ActuatorMetrics{SendCmdK53029: 1, WheelSpeedX: 120, WheelSpeedY: 100, WheelSpeedZ: 100}
	CheckActuatorThresholdsWithState(metrics, sm)
	alerts := CheckActuatorThresholdsWithState(metrics, sm)
	if len(alerts) != 0 || metrics.SendCmdK53029 != 1 {
		t.Fatal("deduplicated fault must keep command enabled")
	}
	metrics.WheelSpeedX = 100
	alerts = CheckActuatorThresholdsWithState(metrics, sm)
	if metrics.SendCmdK53029 != 0 {
		t.Fatal("all normal wheels must clear command")
	}
	if len(alerts) != 1 || alerts[0].AlertID != "YW-MomentumWheel-WheelSpeed_X" || alerts[0].Status != model.AlertStatusResolved {
		t.Fatal("recovery must still be emitted")
	}
	metrics.WheelSpeedX = 120
	if alerts := CheckActuatorThresholdsWithState(metrics, sm); len(alerts) != 0 {
		t.Fatal("completed check must remain disabled")
	}
	metrics.SendCmdK53029 = 1
	if alerts := CheckActuatorThresholdsWithState(metrics, sm); !hasAlert(alerts, "YW-MomentumWheel-WheelSpeed_X") {
		t.Fatal("new command must re-enable check")
	}
}

func TestPowerLoad_CommandIncrementAndFreshness(t *testing.T) {
	const id = "YW-power-TMEZD01247_LoadCurrent_K50003"
	sm, err := state.NewStateManager()
	if err != nil {
		t.Fatal(err)
	}
	defer sm.Close()
	var ts int64
	check := func(amps float64, sampled bool, cmd map[string]bool) []*model.AlertEvent {
		ts++
		return CheckPowerThresholdsWithState(&model.PowerMetrics{Timestamp: ts, LoadCurrent: amps, SampledValues: map[string]bool{"TMEZD01247_LoadCurrent": sampled}, StartupCommands: cmd}, sm)
	}
	on := map[string]bool{"K50003": true}
	off := map[string]bool{"K50003": false}
	check(0, false, on)
	check(0, true, nil)
	check(9, true, off)
	check(1.1, true, nil)
	check(0, false, on)
	if _, exists := sm.GetAlertStateWithExists(id); exists {
		t.Fatal("no judgment before a valid pair")
	}
	if !hasAlert(check(1.15, true, on), id) {
		t.Fatal("0.05A increment must fire")
	}
	_, _, before := sm.AlertEvaluationSnapshot()
	check(2, false, nil)
	_, _, after := sm.AlertEvaluationSnapshot()
	if before[id] == 0 || after[id] != before[id] {
		t.Fatal("cached current advanced recheck")
	}
	if got := check(1.15, true, on); len(got) != 0 {
		t.Fatal("duplicate alarm")
	}
	_, _, after = sm.AlertEvaluationSnapshot()
	if after[id] <= before[id] {
		t.Fatal("new sample must advance recheck")
	}
	if !hasResolvedAlert(check(1.2, true, on), id) {
		t.Fatal("exactly 0.1 A should recover")
	}
	if got := check(0.1, true, on); len(got) != 0 {
		t.Fatal("steady high flag rearmed")
	}
	check(1, true, off)
	check(0, false, on)
	if !hasAlert(check(0.8, true, nil), id) {
		t.Fatal("drop must not count as increase")
	}
}

func TestStarTrackerNoTelemetryAlertsAreIndependent(t *testing.T) {
	sm, err := state.NewStateManager()
	if err != nil {
		t.Fatal(err)
	}
	defer sm.Close()
	old := &model.AttitudeOrbitControlMetrics{Values: map[string]interface{}{"StarTracker1_No_telemetry_count": 1, "StarTracker2_No_telemetry_count": 5}}
	storeBusinessMetric(t, sm, old)
	current := &model.AttitudeOrbitControlMetrics{Values: map[string]interface{}{"StarTracker1_No_telemetry_count": 2, "StarTracker2_No_telemetry_count": 5}}
	alerts := CheckAttitudeOrbitControlThresholdsWithState(current, sm)
	one := "YW-AttitudeOrbitControl-StarTracker1_No_telemetry_count"
	two := "YW-AttitudeOrbitControl-StarTracker2_No_telemetry_count"
	if !hasAlert(alerts, one) || hasAlert(alerts, two) {
		t.Fatal("startracker1 must fire independently")
	}
	storeBusinessMetric(t, sm, current)
	current = &model.AttitudeOrbitControlMetrics{Values: map[string]interface{}{"StarTracker1_No_telemetry_count": 2, "StarTracker2_No_telemetry_count": 6}, SampledValues: map[string]bool{"StarTracker2_No_telemetry_count": true}}
	alerts = CheckAttitudeOrbitControlThresholdsWithState(current, sm)
	if !hasAlert(alerts, two) || hasResolvedAlert(alerts, one) {
		t.Fatal("startracker2 must not resolve unsampled startracker1")
	}
}

func TestTargetJudgmentFreshnessIgnoresUnrelatedTelemetry(t *testing.T) {
	sm, err := state.NewStateManager()
	if err != nil {
		t.Fatal(err)
	}
	defer sm.Close()
	expected := 1
	comm := &model.CommMetrics{TransmitSwitch: 1, TransmissionExpected: &expected, SampledValues: map[string]bool{"TMEZD01155_SwitchState": true}}
	CheckCommThresholdsWithState(comm, sm)
	_, _, before := sm.AlertEvaluationSnapshot()
	comm.SampledValues = map[string]bool{"TMEZD01004cjb_InstructionCount": true}
	CheckCommThresholdsWithState(comm, sm)
	_, _, after := sm.AlertEvaluationSnapshot()
	id := "YW-comm-TMEZD01155_SwitchState"
	if before[id] == 0 || before[id] != after[id] {
		t.Fatal("unrelated communication update refreshed target")
	}
	wheel := &model.ActuatorMetrics{SendCmdK53029: 1, WheelSpeedX: 100, WheelSpeedY: 100, WheelSpeedZ: 100, SampledValues: map[string]bool{"TMEGNC2029_WheelSpeedX": true}}
	CheckActuatorThresholdsWithState(wheel, sm)
	_, _, after = sm.AlertEvaluationSnapshot()
	if after["YW-MomentumWheel-WheelSpeed_X"] == 0 || after["YW-MomentumWheel-WheelSpeed_Y"] != 0 || wheel.SendCmdK53029 != 1 {
		t.Fatal("partial wheel sample must not complete all axes")
	}
}
