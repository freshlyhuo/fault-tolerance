package datacenter

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"health-monitor/pkg/business"
	model "health-monitor/pkg/models"
	"health-monitor/pkg/pubsub"
)

// Adapter is owned by one polling goroutine. A single instance is selected
// because the existing state/alert IDs identify components, not board instances.
type Adapter struct {
	instance   string
	maxAge     time.Duration
	dispatcher *business.Dispatcher
	seen       map[string]int64
	wheelCmd   uint8
}

func NewAdapter(instance string, maxAge time.Duration, dispatcher *business.Dispatcher) (*Adapter, error) {
	if strings.TrimSpace(instance) == "" || maxAge <= 0 || dispatcher == nil {
		return nil, fmt.Errorf("data center instance, positive max age, and dispatcher are required")
	}
	return &Adapter{instance: instance, maxAge: maxAge, dispatcher: dispatcher, seen: make(map[string]int64)}, nil
}

// Process dispatches only components with new valid samples. Companion fields
// come from this poll's fresh snapshot, so expired/invalid values are not merged
// back into a later sample. Repeated source timestamps are never new samples.
func (a *Adapter) Process(ctx context.Context, samples []Sample, now time.Time) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	type group struct {
		values  map[string]interface{}
		sampled map[string]bool
		stamps  map[string]int64
		latest  int64
	}
	groups := make(map[string]*group)
	for _, sample := range samples {
		if sample.Instance != a.instance || sample.Quality != 0 || sample.SourceTSMS <= 0 ||
			now.UnixMilli()-sample.SourceTSMS > a.maxAge.Milliseconds() || sample.SourceTSMS > now.Add(5*time.Second).UnixMilli() {
			continue
		}
		mapping, supported := metricFields[sample.MetricKey]
		if !supported {
			continue
		}
		component, field := mapping.component, mapping.field
		value, ok := sampleValue(sample)
		if !ok {
			continue
		}
		// 表中无采集通道的温度和有线通信 RSSI 用 -1 占位。
		// 其余标记为 -1 的开关和计数由取值范围检查排除。
		if value == float64(-1) && (strings.HasSuffix(field, "cjb_ThermalTemp") ||
			field == "TMEZD01084_BatteryTemp1" || field == "TMEZD01085_BatteryTemp2" || field == "TMEZD01147_ReceiveRSSI") {
			continue
		}
		value, ok = mapping.kind.validate(value)
		if !ok {
			continue
		}
		identity := component + "." + field
		if sample.SourceTSMS < a.seen[identity] {
			continue
		}
		g := groups[component]
		if g == nil {
			g = &group{values: make(map[string]interface{}), sampled: make(map[string]bool), stamps: make(map[string]int64)}
			groups[component] = g
		}
		if previous, exists := g.stamps[field]; exists && previous >= sample.SourceTSMS {
			continue
		}
		g.values[field] = value
		g.stamps[field] = sample.SourceTSMS
		g.sampled[field] = sample.SourceTSMS > a.seen[identity]
		if g.sampled[field] && sample.SourceTSMS > g.latest {
			g.latest = sample.SourceTSMS
		}
	}
	components := make([]string, 0, len(groups))
	for component := range groups {
		components = append(components, component)
	}
	sort.Strings(components)
	processed := 0
	for _, component := range components {
		if err := ctx.Err(); err != nil {
			return processed, err
		}
		g := groups[component]
		if g.latest == 0 {
			continue
		}
		bm, err := decodeMetrics(component, a.instance, g.latest/1000, g.values, g.sampled)
		if err != nil {
			return processed, err
		}
		switch data := bm.Data.(type) {
		case *model.PowerMetrics:
			data.SourceTimesMS = g.stamps
			data.SampledValues = g.sampled
		case *model.ThermalMetrics:
			data.SampledValues = g.sampled
		case *model.CommMetrics:
			data.SampledValues = g.sampled
			data.AvailableValues = availableValues(g.values)
		case *model.AttitudeOrbitControlMetrics:
			data.SampledValues = g.sampled
		case *model.ActuatorMetrics:
			data.SampledValues = g.sampled
			data.AvailableValues = availableValues(g.values)
			if _, fresh := g.values["SendCmd_K53029"]; !fresh {
				a.wheelCmd = 0
			} else if g.sampled["SendCmd_K53029"] {
				a.wheelCmd = data.SendCmdK53029
			}
			data.SendCmdK53029 = a.wheelCmd
		}
		a.dispatcher.HandleBusinessMetrics(ctx, bm)
		if data, ok := bm.Data.(*model.ActuatorMetrics); ok {
			a.wheelCmd = data.SendCmdK53029
		}
		for field, stamp := range g.stamps {
			a.seen[component+"."+field] = stamp
		}
		processed++
	}
	return processed, nil
}

func availableValues(values map[string]interface{}) map[string]bool {
	available := make(map[string]bool, len(values))
	for field := range values {
		available[field] = true
	}
	return available
}

func sampleValue(sample Sample) (interface{}, bool) {
	if len(sample.Value) == 0 || bytes.Equal(bytes.TrimSpace(sample.Value), []byte("null")) {
		return nil, false
	}
	switch sample.ValueType {
	case 1:
		var n int64
		if json.Unmarshal(sample.Value, &n) != nil || n < -(1<<53) || n > 1<<53 {
			return nil, false
		}
		return float64(n), true
	case 2:
		// Query responses may serialize a floating value such as 24.0 as 24.
		var n float64
		if json.Unmarshal(sample.Value, &n) != nil || math.IsNaN(n) || math.IsInf(n, 0) {
			return nil, false
		}
		return n, true
	case 4:
		var b bool
		if json.Unmarshal(sample.Value, &b) == nil {
			return b, true
		}
	}
	// Text (type 3) has no numeric threshold meaning; never coerce it to zero.
	return nil, false
}

func decodeMetrics(component, instance string, timestamp int64, values map[string]interface{}, sampled map[string]bool) (*model.BusinessMetrics, error) {
	switch component {
	case "container", "node", "service":
		return &model.BusinessMetrics{Timestamp: timestamp, Data: &model.ResourceMetrics{
			Component: component, Instance: instance, Values: values, SampledValues: sampled,
		}}, nil
	}
	payload := pubsub.Payload{Component: component, Timestamp: timestamp, Values: values}
	data, err := payload.BusinessData()
	if err != nil {
		return nil, err
	}
	return &model.BusinessMetrics{Timestamp: timestamp, Data: data}, nil
}
