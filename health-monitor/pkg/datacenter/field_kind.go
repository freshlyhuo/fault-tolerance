package datacenter

import "math"

type metricField struct {
	component string
	field     string
	kind      fieldKind
}

type fieldKind int

const (
	realField fieldKind = iota
	boolField
	uint8Field
	uint16Field
	uint32Field
	int16Field
)

func (kind fieldKind) validate(value interface{}) (interface{}, bool) {
	if b, ok := value.(bool); ok {
		return b, kind == boolField
	}
	n, ok := value.(float64)
	if !ok {
		return nil, false
	}
	if kind == realField {
		return n, true
	}
	if math.Trunc(n) != n {
		return nil, false
	}
	var min, max float64
	switch kind {
	case boolField:
		max = 1
	case uint8Field:
		max = math.MaxUint8
	case uint16Field:
		max = math.MaxUint16
	case uint32Field:
		max = math.MaxUint32
	case int16Field:
		min, max = math.MinInt16, math.MaxInt16
	default:
		return nil, false
	}
	return n, n >= min && n <= max
}
