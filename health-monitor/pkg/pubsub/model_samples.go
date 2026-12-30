package pubsub

import (
	"context"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	model "health-monitor/pkg/models"
)

// DefaultModelSampleBuffer is the number of individual metric records buffered
// for a future model consumer, independently of the health-monitor queue.
const DefaultModelSampleBuffer = 1024

// ModelSamples returns the model input channel. One consumer should read it;
// multiple readers divide the records rather than each receiving a copy.
// Close closes this channel; consumers must not close it themselves.
func (c *Client) ModelSamples() <-chan model.MetricSample {
	return c.modelSamples
}

// DroppedModelSamples reports records discarded because the model queue was full.
func (c *Client) DroppedModelSamples() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.droppedModelSamples
}

// forwardModelSamples uses the original incremental payloads, not the merged
// BusinessMetrics. No model consumer is required for health monitoring to run.
func (c *Client) forwardModelSamples(ctx context.Context, payloads []Payload) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.modelSamplesClosed {
		return
	}

	for _, payload := range payloads {
		// Map iteration order is unspecified. Keep records from one publication
		// deterministic without changing publication/arrival order.
		keys := make([]string, 0, len(payload.Values))
		for key := range payload.Values {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			select {
			case <-ctx.Done():
				return
			default:
			}
			value, ok := modelSampleValue(payload.Values[key])
			if !ok {
				continue
			}
			sample := model.MetricSample{
				HardwareType: payload.Component,
				Metric:       key,
				Value:        value,
				Timestamp:    time.Unix(payload.Timestamp, 0).UnixMilli(),
			}
			select {
			case c.modelSamples <- sample:
			default:
				c.droppedModelSamples++
			}
		}
	}
}

func modelSampleValue(value interface{}) (interface{}, bool) {
	if b, ok := value.(bool); ok {
		return b, true
	}
	if number, ok := toFloat64(value); ok {
		return number, !math.IsNaN(number) && !math.IsInf(number, 0)
	}
	if text, ok := value.(string); ok {
		if b, err := strconv.ParseBool(strings.TrimSpace(text)); err == nil {
			return b, true
		}
	}
	return nil, false
}
