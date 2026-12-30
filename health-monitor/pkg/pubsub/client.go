package pubsub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/acoinfo/vsoa/client"
	"github.com/acoinfo/vsoa/protocol"

	"health-monitor/pkg/business"
	"health-monitor/pkg/models"
)

const (
	DefaultAddress = "127.0.0.1:3002"
	DefaultURL     = "/hardware/metrics"

	defaultUpdateQueueSize = 1024
)

// Client subscribes hardware metric publications and forwards them into the
// existing health-monitor business dispatcher.
type Client struct {
	address    string
	url        string
	password   string
	dispatcher *business.Dispatcher

	mu           sync.Mutex
	client       *client.Client
	updates      chan *protocol.Message
	cancelWorker context.CancelFunc

	latestValues map[string]map[string]interface{}

	modelSamples        chan model.MetricSample
	droppedModelSamples uint64
	modelSamplesClosed  bool
}

type Option struct {
	Address  string
	URL      string
	Password string
	// ModelSampleBuffer is measured in individual metric records, not messages.
	// Values <= 0 use DefaultModelSampleBuffer.
	ModelSampleBuffer int
}

// Payload is the JSON shape accepted from the hardware publisher.
//
// Example:
//
//	{
//	  "component": "momentum_wheel",
//	  "timestamp": 1714032000,
//	  "values": {"TMEGNC2029_WheelSpeedX": 120, "MomentumWheel_No_telemetry_count": 1}
//	}
type Payload struct {
	Component string                 `json:"component"`
	Timestamp int64                  `json:"timestamp"`
	Values    map[string]interface{} `json:"values"`
}

func NewClient(opt Option, dispatcher *business.Dispatcher) *Client {
	if opt.Address == "" {
		opt.Address = DefaultAddress
	}
	if opt.URL == "" {
		opt.URL = DefaultURL
	}
	if opt.ModelSampleBuffer <= 0 {
		opt.ModelSampleBuffer = DefaultModelSampleBuffer
	}
	return &Client{
		address:      opt.Address,
		url:          opt.URL,
		password:     opt.Password,
		dispatcher:   dispatcher,
		latestValues: make(map[string]map[string]interface{}),
		modelSamples: make(chan model.MetricSample, opt.ModelSampleBuffer),
	}
}

func (c *Client) Start(ctx context.Context) error {
	c.mu.Lock()
	closed := c.modelSamplesClosed
	c.mu.Unlock()
	if closed {
		return errors.New("pubsub client is closed; create a new client to restart")
	}
	if c.dispatcher == nil {
		return errors.New("pubsub dispatcher is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	vc := client.NewClient(client.Option{Password: c.password})
	serverInfo, err := vc.Connect("tcp", c.address)
	if err != nil {
		return fmt.Errorf("connect hardware pubsub server %s: %w", c.address, err)
	}

	workerCtx, cancelWorker := context.WithCancel(ctx)
	updates := make(chan *protocol.Message, defaultUpdateQueueSize)
	c.mu.Lock()
	c.updates = updates
	c.cancelWorker = cancelWorker
	c.mu.Unlock()

	if err := vc.Subscribe(c.url, c.onPublish(ctx)); err != nil {
		cancelWorker()
		c.mu.Lock()
		if c.updates == updates {
			c.updates = nil
			c.cancelWorker = nil
		}
		c.mu.Unlock()
		_ = vc.Close()
		return fmt.Errorf("subscribe %s: %w", c.url, err)
	}

	c.mu.Lock()
	c.client = vc
	c.mu.Unlock()

	fmt.Printf("[硬件PubSub] 已连接 %s (%s)，订阅URL=%s\n", c.address, serverInfo, c.url)
	go c.runWorker(workerCtx, updates)
	go func() {
		<-ctx.Done()
		if err := c.Close(); err != nil {
			fmt.Printf("[硬件PubSub] 关闭失败: %v\n", err)
		}
	}()

	return nil
}

func (c *Client) Close() error {
	c.mu.Lock()
	vc := c.client
	c.client = nil
	if c.cancelWorker != nil {
		c.cancelWorker()
		c.cancelWorker = nil
	}
	c.updates = nil
	if !c.modelSamplesClosed {
		close(c.modelSamples)
		c.modelSamplesClosed = true
	}
	c.mu.Unlock()
	if vc == nil {
		return nil
	}

	if err := vc.UnSubscribe(c.url); err != nil {
		_ = vc.Close()
		return err
	}
	return vc.Close()
}

func (c *Client) onPublish(ctx context.Context) func(*protocol.Message) {
	return func(m *protocol.Message) {
		select {
		case <-ctx.Done():
			return
		default:
		}

		c.enqueue(ctx, m)
	}
}

func (c *Client) enqueue(ctx context.Context, m *protocol.Message) {
	if c == nil || m == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	msg := cloneProtocolMessage(m)

	c.mu.Lock()
	updates := c.updates
	c.mu.Unlock()
	if updates == nil {
		return
	}

	select {
	case updates <- msg:
	case <-ctx.Done():
	}
}

func (c *Client) runWorker(ctx context.Context, updates <-chan *protocol.Message) {
	for {
		select {
		case <-ctx.Done():
			return
		case msg := <-updates:
			c.handlePublish(ctx, msg)
		}
	}
}

func (c *Client) handlePublish(ctx context.Context, m *protocol.Message) {
	if c == nil || m == nil {
		return
	}
	select {
	case <-ctx.Done():
		return
	default:
	}

	payloads, err := DecodePayloads(m)
	if err != nil {
		fmt.Printf("[硬件PubSub] 解析发布数据失败 URL=%s: %v\n", string(m.URL), err)
		return
	}
	metrics, err := c.decodeMessages(payloads)
	if err != nil {
		fmt.Printf("[硬件PubSub] 解析发布数据失败 URL=%s: %v\n", string(m.URL), err)
		return
	}
	c.forwardModelSamples(ctx, payloads)

	for _, bm := range metrics {
		c.dispatcher.HandleBusinessMetrics(ctx, bm)
		// 检查成功后同步清除合并缓存中的指令标志，供后续增量遥测使用。
		if actuator, ok := bm.Data.(*model.ActuatorMetrics); ok && actuator.SendCmdK53029 == 0 {
			c.mu.Lock()
			if values := c.latestValues["momentum_wheel"]; values != nil {
				values["SendCmd_K53029"] = 0
			}
			c.mu.Unlock()
		}
	}
}

func cloneProtocolMessage(m *protocol.Message) *protocol.Message {
	if m == nil {
		return nil
	}
	out := protocol.NewMessage()
	if m.Header != nil {
		header := *m.Header
		out.Header = &header
	}
	out.URL = append([]byte(nil), m.URL...)
	out.Param = append([]byte(nil), m.Param...)
	out.Data = append([]byte(nil), m.Data...)
	return out
}

func DecodeMessage(m *protocol.Message) (*model.BusinessMetrics, error) {
	payloads, err := DecodePayloads(m)
	if err != nil {
		return nil, err
	}
	if len(payloads) != 1 {
		return nil, fmt.Errorf("publish payload maps to %d components; use Client.DecodeMessages", len(payloads))
	}

	data, err := payloads[0].BusinessData()
	if err != nil {
		return nil, err
	}
	return &model.BusinessMetrics{Timestamp: payloads[0].Timestamp, Data: data}, nil
}

// DecodeMessages decodes one publish message into one or more business metric
// updates. Missing metric keys are filled from the last payload for the same
// component, so data centers can publish only the metrics sampled in this cycle.
func (c *Client) DecodeMessages(m *protocol.Message) ([]*model.BusinessMetrics, error) {
	payloads, err := DecodePayloads(m)
	if err != nil {
		return nil, err
	}
	return c.decodeMessages(payloads)
}

func (c *Client) decodeMessages(payloads []Payload) ([]*model.BusinessMetrics, error) {
	out := make([]*model.BusinessMetrics, 0, len(payloads))
	for _, payload := range payloads {
		sampledValues := metricPresence(payload.Values)
		payload = c.mergePayload(payload)
		data, err := toBusinessDataWithSampled(payload, sampledValues)
		if err != nil {
			return nil, err
		}
		out = append(out, &model.BusinessMetrics{Timestamp: payload.Timestamp, Data: data})
	}
	return out, nil
}

// DecodePayloads parses the VSOA payload and splits metric-level publications
// into component payloads when the publisher does not provide component names.
func DecodePayloads(m *protocol.Message) ([]Payload, error) {
	payload, err := decodePayload(m)
	if err != nil {
		return nil, err
	}
	return splitPayloadByComponent(payload)
}

func decodePayload(m *protocol.Message) (Payload, error) {
	if m == nil {
		return Payload{}, errors.New("nil VSOA message")
	}

	raw := m.Data
	if len(raw) == 0 {
		raw = m.Param
	}
	if len(raw) == 0 {
		return Payload{}, errors.New("empty publish payload")
	}

	var payload Payload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return Payload{}, err
	}
	var envelope map[string]interface{}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return Payload{}, err
	}
	_, hasValuesEnvelope := envelope["values"]
	if payload.Timestamp == 0 {
		payload.Timestamp = time.Now().Unix()
	}
	if payload.Values == nil {
		payload.Values = map[string]interface{}{}
	}
	if len(payload.Values) == 0 && !hasValuesEnvelope {
		for key, value := range envelope {
			switch strings.ToLower(key) {
			case "component", "timestamp", "values":
				continue
			default:
				payload.Values[key] = value
			}
		}
	}
	payload.Component = canonicalComponent(payload.Component)
	return payload, nil
}

func splitPayloadByComponent(payload Payload) ([]Payload, error) {
	if payload.Component != "" {
		return []Payload{payload}, nil
	}

	grouped := make(map[string]map[string]interface{})
	var unknown []string
	for key, value := range payload.Values {
		component := componentForMetricName(key)
		if component == "" {
			unknown = append(unknown, key)
			continue
		}
		if grouped[component] == nil {
			grouped[component] = make(map[string]interface{})
		}
		grouped[component][key] = value
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return nil, fmt.Errorf("component is empty and metrics have unknown component: %s", strings.Join(unknown, ","))
	}
	if len(grouped) == 0 {
		return nil, errors.New("component is empty and no metric values can infer component")
	}

	components := make([]string, 0, len(grouped))
	for component := range grouped {
		components = append(components, component)
	}
	sort.Strings(components)

	out := make([]Payload, 0, len(components))
	for _, component := range components {
		out = append(out, Payload{
			Component: component,
			Timestamp: payload.Timestamp,
			Values:    grouped[component],
		})
	}
	return out, nil
}

func (c *Client) mergePayload(payload Payload) Payload {
	component := canonicalComponent(payload.Component)
	payload.Component = component

	if c == nil {
		payload.Values = cloneMetricValues(payload.Values)
		return payload
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.latestValues == nil {
		c.latestValues = make(map[string]map[string]interface{})
	}
	merged := cloneMetricValues(c.latestValues[component])
	for key, value := range payload.Values {
		merged[key] = value
	}
	c.latestValues[component] = cloneMetricValues(merged)
	payload.Values = merged
	return payload
}

// BusinessData converts a single decoded component snapshot to its monitoring model.
func (payload Payload) BusinessData() (interface{}, error) {
	return toBusinessDataWithSampled(payload, nil)
}

func toBusinessDataWithSampled(payload Payload, sampledValues map[string]bool) (interface{}, error) {
	switch normalizeComponent(payload.Component) {
	case "power":
		if sampledValues == nil {
			sampledValues = metricPresence(payload.Values)
		}
		var commands map[string]bool
		for _, cmd := range []string{"K50003", "K50001", "K51001", "K51007"} {
			key := "SendCmd_" + cmd
			if !sampledValues[key] {
				continue
			}
			if flag, ok := payload.Values[key].(bool); ok {
				if commands == nil {
					commands = make(map[string]bool)
				}
				commands[cmd] = flag
			} else if n, ok := toFloat64(payload.Values[key]); ok && (n == 0 || n == 1) {
				if commands == nil {
					commands = make(map[string]bool)
				}
				commands[cmd] = n == 1
			}
		}
		currentKey := "TMEZD01247_LoadCurrent"
		if sampledValues["LoadCurrent"] && !sampledValues[currentKey] {
			currentKey = "LoadCurrent"
		}
		current, valid := toFloat64(payload.Values[currentKey])
		if !valid {
			delete(sampledValues, currentKey)
		}
		return &model.PowerMetrics{
			StartupCommands:          commands,
			SampledValues:            sampledValues,
			Timestamp:                payload.Timestamp,
			BatteryVoltage:           floatValue(payload.Values, "TMEZD01095cjb_BatteryVoltage", "BatteryVoltage"),
			BusVoltage:               floatValue(payload.Values, "TMEZD01096cjb_BusVoltage", "BusVoltage"),
			CPUVoltage:               floatValue(payload.Values, "TMEZD01011cjb_CPUVoltage", "CPUVoltage"),
			ThermalRefVoltage:        floatValue(payload.Values, "TMEZD01100cjb_ThermalRefVoltage", "ThermalRefVoltage"),
			LoadCurrent:              current,
			CommunicationPowerStatus: boolValue(payload.Values, "Communication_power_status", "CommunicationPowerStatus"),
			GNSSAPowerStatus:         boolValue(payload.Values, "GNSSA_power_status", "GNSSAPowerStatus"),
			GNSSBPowerStatus:         boolValue(payload.Values, "GNSSB_power_status", "GNSSBPowerStatus"),
			GyroscopePowerStatus:     boolValue(payload.Values, "Gyroscope_power_status", "GyroscopePowerStatus"),
			MEMSPowerStatus:          boolValue(payload.Values, "MEMS_power_status", "MEMSPowerStatus"),
			StarTracker1PowerStatus:  optionalBoolValue(payload.Values, "StarTracker1_power_status"),
			StarTracker2PowerStatus:  optionalBoolValue(payload.Values, "StarTracker2_power_status"),
			StarTrackerlPowerStatus:  boolValue(payload.Values, "StarTrackerl_power_status", "StarTracker_power_status", "StarTrackerlPowerStatus"),
			MomentumWheelPowerStatus: boolValue(payload.Values, "MomentumWheel_power_status", "MomentumWheelPowerStatus"),
		}, nil
	case "thermal":
		var temps [10]float64
		for i := range temps {
			temps[i] = floatValue(payload.Values, fmt.Sprintf("TMEZD%05dcjb_ThermalTemp", 1066+i), fmt.Sprintf("ThermalTemp%d", i+1))
		}
		return &model.ThermalMetrics{
			SampledValues:           sampledValues,
			Timestamp:               payload.Timestamp,
			ThermalTemps:            temps,
			BatteryTemp1:            floatValue(payload.Values, "TMEZD01084_BatteryTemp1", "BatteryTemp1"),
			BatteryTemp2:            floatValue(payload.Values, "TMEZD01085_BatteryTemp2", "BatteryTemp2"),
			PlatformThermalTemp:     floatValue(payload.Values, "PlatformThermalTemp"),
			BatteryThermalTemp:      floatValue(payload.Values, "BatteryThermalTemp"),
			TankThermalTemp:         floatValue(payload.Values, "TankThermalTemp"),
			PlatformHeaterSwitch:    boolValue(payload.Values, "TMEZD01121_PlatformHeater", "PlatformHeaterSwitch"),
			BatteryHeaterSwitch:     boolValue(payload.Values, "TMEZD01254_BatteryHeater", "BatteryHeaterSwitch"),
			TankHeaterSwitch:        boolValue(payload.Values, "TMEZD01115_TankHeater", "TankHeaterSwitch"),
			PlatformHeatingExpected: optionalBoolValue(payload.Values, "PlatformHeatingSwitch_ExpectedState", "PlatformHeaterExpected"),
			BatteryHeatingExpected:  optionalBoolValue(payload.Values, "BatteryHeatingSwitch_ExpectedState", "BatteryHeaterExpected"),
			TankHeatingExpected:     optionalBoolValue(payload.Values, "TankHeatingSwitch_ExpectedState", "TankHeaterExpected"),
		}, nil
	case "comm":
		return &model.CommMetrics{
			Timestamp:                           payload.Timestamp,
			CANStatus:                           uint8Value(payload.Values, "CANStatus"),
			SerialStatus:                        uint8Value(payload.Values, "SerialStatus", "Com_ExpectedState"),
			AirToAirStatus:                      uint8Value(payload.Values, "AirToAirStatus"),
			SNR:                                 uint8Value(payload.Values, "TMEZD01145_SNR", "SNR"),
			Rate:                                uint16Value(payload.Values, "Rate"),
			ParityErrorCount:                    uint16Value(payload.Values, "TMEZD01046_CheckErrorCount", "ParityErrorCount"),
			FrameHeaderErrorCount:               uint16Value(payload.Values, "TMEZD01047_FrameHeaderErrorCount", "FrameHeaderErrorCount"),
			FrameLengthErrorCount:               uint16Value(payload.Values, "TMEZD01048_FrameLengthErrorCount", "FrameLengthErrorCount"),
			SerialResetCount:                    uint16Value(payload.Values, "TMEZD01052_ResetCount", "SerialResetCount"),
			ReceiveCmdCount:                     uint32Value(payload.Values, "TMEZD01004cjb_InstructionCount", "ReceiveCmdCount"),
			SoftwareRecInstructionCount:         uint32Value(payload.Values, "Com_SoftwareRecInstructionCount"),
			CorrectRecInstructionCount:          uint32Value(payload.Values, "Com_CorrectRecInstructionCount"),
			CommandSerialPortCount:              uint32Value(payload.Values, "Com_CommandSeriaPortCount"),
			O1ReceiveDeviceResponseCount:        uint32Value(payload.Values, "O1_ReceiveDeviceResponseCount"),
			O1ReceiveTelemetryResponseCount:     uint32Value(payload.Values, "O1_ReceiveTelemetryResponseCount"),
			O1ReceiveRemoteControlResponseCount: uint32Value(payload.Values, "O1_ReceiveRemoteControlResponseCount"),
			NoTelemetryCount:                    uint32Value(payload.Values, "Com_No_telemetry_count", "NoTelemetryCount"),
			TransmitSwitch:                      uint8Value(payload.Values, "TMEZD01155_SwitchState", "TransmitSwitch"),
			ReceiveCTACount:                     uint32Value(payload.Values, "TMEZD01150_ReceiveCTACount", "ReceiveCTACount"),
			TelemetryEncryptStatus:              uint8Value(payload.Values, "TMEZD01167_TelemetryEncryptStatus"),
			TelecontrolEncryptStatus:            uint8Value(payload.Values, "TMEZD01168_TelemetryEncryptStatus", "TelecontrolEncryptStatus"),
			ReceiveRSSI:                         int16Value(payload.Values, "TMEZD01147_ReceiveRSSI", "ReceiveRSSI"),
			TransmissionExpected:                optionalIntValue(payload.Values, "transmission_channel_ExpectedState", "TransmissionExpected"),
			TelemetryExpected:                   optionalIntValue(payload.Values, "Communication_Telemetry_ExpectedState", "TelemetryExpected"),
			RemoteControlExpected:               optionalIntValue(payload.Values, "Communicator_RemoteControl_ExpectedState", "RemoteControlExpected"),
			SampledValues:                       sampledValues,
		}, nil
	case "momentum_wheel", "actuator":
		return &model.ActuatorMetrics{
			ExpectedState:               optionalIntValue(payload.Values, "MomentumWheel_ExpectedState"),
			SoftwareRecInstructionCount: uint32Value(payload.Values, "MomentumWheel_SoftwareRecInstructionCount"),
			CorrectRecInstructionCount:  uint32Value(payload.Values, "MomentumWheel_CorrectRecInstructionCount"),
			CommandSerialPortCount:      uint32Value(payload.Values, "MomentumWheel_CommandSeriaPortCount"),

			Timestamp:             payload.Timestamp,
			SendCmdK53029:         uint8Value(payload.Values, "SendCmd_K53029"),
			WheelSpeedX:           int16Value(payload.Values, "TMEGNC2029_WheelSpeedX"),
			WheelSpeedY:           int16Value(payload.Values, "TMEGNC2030_WheelSpeedY"),
			WheelSpeedZ:           int16Value(payload.Values, "TMEGNC2031_WheelSpeedZ"),
			NoTelemetryCount:      uint32Value(payload.Values, "MomentumWheel_No_telemetry_count", "NoTelemetryCount"),
			CheckErrorCount:       uint32Value(payload.Values, "TMEZD01013_CheckErrorCount", "CheckErrorCount"),
			FrameHeaderErrorCount: uint32Value(payload.Values, "TMEZD01014_FrameHeaderErrorCount", "FrameHeaderErrorCount"),
			FrameLengthErrorCount: uint32Value(payload.Values, "TMEZD01015_FrameLengthErrorCount", "FrameLengthErrorCount"),
			ResetCount:            uint32Value(payload.Values, "TMEZD01016_ResetCount", "ResetCount"),
			SampledValues:         sampledValues,
		}, nil
	case "attitude_orbit_control", "attitudeorbitcontrol":
		return &model.AttitudeOrbitControlMetrics{
			Timestamp:     payload.Timestamp,
			Values:        payload.Values,
			SampledValues: sampledValues,
		}, nil
	default:
		return nil, fmt.Errorf("unsupported component %q", payload.Component)
	}
}

func metricPresence(values map[string]interface{}) map[string]bool {
	if values == nil {
		return nil
	}
	out := make(map[string]bool, len(values))
	for key := range values {
		out[key] = true
	}
	return out
}

func normalizeComponent(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	s = strings.ReplaceAll(s, "-", "_")
	s = strings.ReplaceAll(s, " ", "_")
	return s
}

func canonicalComponent(s string) string {
	switch normalizeComponent(s) {
	case "actuator":
		return "momentum_wheel"
	case "attitudeorbitcontrol":
		return "attitude_orbit_control"
	default:
		return normalizeComponent(s)
	}
}

func componentForMetricName(metric string) string {
	metric = strings.TrimSpace(metric)
	if metric == "" {
		return ""
	}
	switch metric {
	case "TMEZD01095cjb_BatteryVoltage",
		"TMEZD01096cjb_BusVoltage",
		"TMEZD01011cjb_CPUVoltage",
		"TMEZD01100cjb_ThermalRefVoltage",
		"TMEZD01247_LoadCurrent", "LoadCurrent", "SendCmd_K50003", "SendCmd_K50001", "SendCmd_K51001", "SendCmd_K51007",
		"Communication_power_status",
		"GNSSA_power_status",
		"GNSSB_power_status",
		"Gyroscope_power_status",
		"MEMS_power_status",
		"StarTrackerl_power_status",
		"StarTracker1_power_status",
		"StarTracker2_power_status",
		"MomentumWheel_power_status":
		return "power"
	case "TMEZD01066-TMEZD01075_ThermalTemps",
		"TMEZD01084_BatteryTemp1",
		"TMEZD01085_BatteryTemp2",
		"PlatformHeatingSwitch_ExpectedState",
		"PlatformThermalTemp",
		"BatteryHeatingSwitch_ExpectedState",
		"BatteryThermalTemp",
		"TankHeatingSwitch_ExpectedState",
		"TankThermalTemp",
		"TMEZD01121_PlatformHeater",
		"TMEZD01254_BatteryHeater",
		"TMEZD01115_TankHeater":
		return "thermal"
	case "O1_ReceiveDeviceResponseCount",
		"O1_ReceiveTelemetryResponseCount",
		"O1_ReceiveRemoteControlResponseCount",
		"Com_No_telemetry_count",
		"Com_SoftwareRecInstructionCount",
		"Com_CorrectRecInstructionCount",
		"Com_CommandSeriaPortCount",
		"TMEZD01004cjb_InstructionCount",
		"Com_ExpectedState",
		"TMEZD01046_CheckErrorCount",
		"TMEZD01047_FrameHeaderErrorCount",
		"TMEZD01048_FrameLengthErrorCount",
		"TMEZD01052_ResetCount",
		"transmission_channel_ExpectedState",
		"TMEZD01155_SwitchState",
		"TMEZD01150_ReceiveCTACount",
		"TMEZD01145_SNR",
		"TMEZD01147_ReceiveRSSI",
		"Communication_Telemetry_ExpectedState",
		"TMEZD01167_TelemetryEncryptStatus",
		"Communicator_RemoteControl_ExpectedState",
		"TMEZD01168_TelemetryEncryptStatus":
		return "comm"
	case "MomentumWheel_No_telemetry_count",
		"MomentumWheel_ExpectedState",
		"SendCmd_K53029",
		"TMEGNC2029_WheelSpeedX",
		"TMEGNC2030_WheelSpeedY",
		"TMEGNC2031_WheelSpeedZ",
		"wheel_speed_tolerance",
		"TMEZD01013_CheckErrorCount",
		"TMEZD01014_FrameHeaderErrorCount",
		"TMEZD01015_FrameLengthErrorCount",
		"TMEZD01016_ResetCount",
		"MomentumWheel_SoftwareRecInstructionCount",
		"MomentumWheel_CorrectRecInstructionCount",
		"MomentumWheel_CommandSeriaPortCount":
		return "momentum_wheel"
	default:
		if strings.HasPrefix(metric, "GNSS") ||
			strings.HasPrefix(metric, "Gyroscope") ||
			strings.HasPrefix(metric, "MEMS") ||
			strings.HasPrefix(metric, "StarTrackerl") ||
			strings.HasPrefix(metric, "StarTracker1_") ||
			strings.HasPrefix(metric, "StarTracker2_") ||
			strings.HasPrefix(metric, "TMEZD0102") ||
			strings.HasPrefix(metric, "TMEZD0103") ||
			strings.HasPrefix(metric, "TMEZD0104") {
			return "attitude_orbit_control"
		}
	}
	return ""
}

func cloneMetricValues(in map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{}, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func value(m map[string]interface{}, keys ...string) interface{} {
	for _, key := range keys {
		if v, ok := m[key]; ok {
			return v
		}
	}
	return nil
}

func floatValue(m map[string]interface{}, keys ...string) float64 {
	f, _ := toFloat64(value(m, keys...))
	return f
}

func boolValue(m map[string]interface{}, keys ...string) bool {
	switch v := value(m, keys...).(type) {
	case bool:
		return v
	case float64:
		return v != 0
	case string:
		b, err := strconv.ParseBool(v)
		if err == nil {
			return b
		}
		f, _ := strconv.ParseFloat(v, 64)
		return f != 0
	default:
		return false
	}
}

func optionalBoolValue(m map[string]interface{}, keys ...string) *bool {
	v := value(m, keys...)
	if v == nil {
		return nil
	}
	switch x := v.(type) {
	case bool:
		return &x
	case float64:
		b := x != 0
		return &b
	case string:
		if b, err := strconv.ParseBool(strings.TrimSpace(x)); err == nil {
			return &b
		}
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err != nil {
			return nil
		}
		b := f != 0
		return &b
	default:
		return nil
	}
}

func optionalIntValue(m map[string]interface{}, keys ...string) *int {
	f, ok := toFloat64(value(m, keys...))
	if !ok {
		return nil
	}
	n := int(f)
	return &n
}

func uint8Value(m map[string]interface{}, keys ...string) uint8 {
	f, _ := toFloat64(value(m, keys...))
	return uint8(f)
}

func uint16Value(m map[string]interface{}, keys ...string) uint16 {
	f, _ := toFloat64(value(m, keys...))
	return uint16(f)
}

func uint32Value(m map[string]interface{}, keys ...string) uint32 {
	f, _ := toFloat64(value(m, keys...))
	return uint32(f)
}

func int16Value(m map[string]interface{}, keys ...string) int16 {
	f, _ := toFloat64(value(m, keys...))
	return int16(f)
}

func toFloat64(v interface{}) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case float32:
		return float64(t), true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case uint64:
		return float64(t), true
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return f, err == nil
	default:
		return 0, false
	}
}
