package model

// MetricSample is one newly sampled hardware metric for model input.
// Metric retains the publisher's metric name. Timestamp is Unix milliseconds;
// Value is a number or a boolean, never a value filled from the last sample.
type MetricSample struct {
	HardwareType string      `json:"hardware_type"`
	Metric       string      `json:"metric"`
	Value        interface{} `json:"value"`
	Timestamp    int64       `json:"timestamp"`
}
