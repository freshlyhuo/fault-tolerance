// Package repairtest provides an isolated, hardware-free VSOA test fixture.
package repairtest

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/acoinfo/vsoa/protocol"
	"github.com/acoinfo/vsoa/server"
)

const MockIdentity = "repair-target-mock-v1"

var controlPaths = map[string]bool{
	"/power/set": true, "/temp/set": true,
	"/flywheel_remote_cmd": true, "/send_scomm_cmder": true, "/send_can_cmder": true,
}

type Behavior struct {
	Path      string `json:"path"`
	Mode      string `json:"mode"`
	DelayMS   int    `json:"delay_ms,omitempty"`
	Remaining int    `json:"remaining"`
}

type CallRecord struct {
	Sequence int             `json:"sequence"`
	Path     string          `json:"path"`
	Method   string          `json:"method"`
	Param    json.RawMessage `json:"param,omitempty"`
	DataHex  string          `json:"data_hex,omitempty"`
	Mode     string          `json:"mode"`
	Applied  bool            `json:"applied"`
	Time     time.Time       `json:"time"`
}

type Snapshot struct {
	Mock      string            `json:"mock"`
	Total     int               `json:"total"`
	InFlight  int               `json:"in_flight"`
	Calls     []CallRecord      `json:"calls"`
	Power     map[int]int       `json:"power"`
	Thermal   map[int]int       `json:"thermal"`
	Flywheels map[int][]float64 `json:"flywheels"`
}

// Mock owns synthetic state only. No endpoint accesses hardware or other services.
type Mock struct {
	mu        sync.Mutex
	state     Snapshot
	behaviors map[string]Behavior
}

func NewMock() *Mock {
	m := &Mock{}
	m.reset()
	return m
}

func (m *Mock) reset() {
	m.state = Snapshot{Mock: MockIdentity, Calls: []CallRecord{}, Power: map[int]int{}, Thermal: map[int]int{}, Flywheels: map[int][]float64{}}
	m.behaviors = map[string]Behavior{}
}

func (m *Mock) Snapshot() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	// Deep copy keeps RPC encoding independent of concurrent writes.
	b, _ := json.Marshal(m.state)
	var result Snapshot
	_ = json.Unmarshal(b, &result)
	return result
}

func (m *Mock) Configure(b Behavior) error {
	if !controlPaths[b.Path] {
		return fmt.Errorf("not a mock control path: %s", b.Path)
	}
	switch b.Mode {
	case "success", "business_failure", "invalid_reply", "delay":
	default:
		return fmt.Errorf("unsupported mode %q", b.Mode)
	}
	if b.Remaining < 1 || b.Remaining > 1000 || b.DelayMS < 0 || b.DelayMS > 10000 || (b.Mode == "delay" && b.DelayMS == 0) {
		return fmt.Errorf("remaining must be 1..1000; delay must be 1..10000 ms for delay mode")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.behaviors[b.Path] = b
	return nil
}

func (m *Mock) NewServer(password string) (*server.Server, error) {
	srv := server.NewServer(MockIdentity, server.Option{Password: password})
	routes := []struct {
		path    string
		method  protocol.RpcMessageType
		handler func(*protocol.Message, *protocol.Message)
	}{
		{"/health", protocol.RpcMethodGet, func(req, res *protocol.Message) {
			replyJSON(res, map[string]interface{}{"ok": true, "mock": MockIdentity})
		}},
		{"/test/state", protocol.RpcMethodGet, func(req, res *protocol.Message) { replyJSON(res, m.Snapshot()) }},
		{"/test/reset", protocol.RpcMethodSet, func(req, res *protocol.Message) {
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.state.InFlight != 0 {
				replyJSON(res, map[string]interface{}{"ok": false, "error": "calls are still in flight"})
				return
			}
			m.reset()
			replyJSON(res, map[string]interface{}{"ok": true})
		}},
		{"/test/configure", protocol.RpcMethodSet, func(req, res *protocol.Message) {
			var b Behavior
			err := json.Unmarshal(req.Param, &b)
			if err == nil {
				err = m.Configure(b)
			}
			if err != nil {
				replyJSON(res, map[string]interface{}{"ok": false, "error": err.Error()})
				return
			}
			replyJSON(res, map[string]interface{}{"ok": true})
		}},
		{"/power/params", protocol.RpcMethodGet, func(req, res *protocol.Message) {
			replyJSON(res, map[string]interface{}{"mock": MockIdentity, "schema": "test-only", "voltage": make([]float64, 15), "current": make([]float64, 15)})
		}},
		{"/temp/params", protocol.RpcMethodGet, func(req, res *protocol.Message) {
			replyJSON(res, map[string]interface{}{"mock": MockIdentity, "schema": "test-only", "temperature": []float64{20, 21, 22}})
		}},
		{"/flywheel_parsed", protocol.RpcMethodGet, m.flywheelParsed},
	}
	for path := range controlPaths {
		routes = append(routes, struct {
			path    string
			method  protocol.RpcMessageType
			handler func(*protocol.Message, *protocol.Message)
		}{path, protocol.RpcMethodSet, m.control})
	}
	for _, route := range routes {
		if err := srv.On(route.path, route.method, route.handler); err != nil {
			return nil, err
		}
	}
	return srv, nil
}

func (m *Mock) control(req, res *protocol.Message) {
	path := string(req.URL)
	m.mu.Lock()
	b := m.behaviors[path]
	if b.Remaining > 0 {
		b.Remaining--
		m.behaviors[path] = b
	} else {
		b = Behavior{Mode: "success"}
	}
	m.state.Total++
	m.state.InFlight++
	r := CallRecord{Sequence: m.state.Total, Path: path, Method: req.MessageRpcMethodText(), Param: append(json.RawMessage(nil), req.Param...), DataHex: hex.EncodeToString(req.Data), Mode: b.Mode, Time: time.Now().UTC()}
	if !json.Valid(r.Param) {
		r.Param, _ = json.Marshal(string(req.Param))
	}
	var response interface{}
	if b.Mode == "business_failure" {
		response = map[string]int{"result": -1}
		if path == "/flywheel_remote_cmd" {
			response = "1"
		}
	} else if b.Mode == "invalid_reply" {
		response = map[string]string{"unexpected": "missing business result"}
	} else {
		response, r.Applied = m.apply(path, req)
	}
	m.state.Calls = append(m.state.Calls, r)
	if len(m.state.Calls) > 2048 {
		m.state.Calls = m.state.Calls[len(m.state.Calls)-2048:]
	}
	m.mu.Unlock()
	defer func() { m.mu.Lock(); m.state.InFlight--; m.mu.Unlock() }()
	// Delay after applying synthetic state to reproduce an action whose reply
	// arrives too late. The repair container must not blindly resend it.
	if b.Mode == "delay" {
		time.Sleep(time.Duration(b.DelayMS) * time.Millisecond)
	}
	replyJSON(res, response)
}

func (m *Mock) apply(path string, req *protocol.Message) (interface{}, bool) {
	failure := map[string]int{"result": -1}
	if len(req.Data) != 0 {
		return failure, false
	}
	switch path {
	case "/power/set", "/temp/set":
		var p struct {
			HardwareID *int `json:"hardware_id"`
			Value      *int `json:"value"`
		}
		if json.Unmarshal(req.Param, &p) != nil || p.HardwareID == nil || p.Value == nil || (*p.Value != 0 && *p.Value != 1) {
			return failure, false
		}
		allowed := map[int]bool{15: true, 18: true, 19: true, 20: true, 21: true, 22: true, 23: true, 26: true}
		state := m.state.Power
		if path == "/temp/set" {
			allowed = map[int]bool{28: true, 30: true, 31: true}
			state = m.state.Thermal
		}
		if !allowed[*p.HardwareID] {
			return failure, false
		}
		state[*p.HardwareID] = *p.Value
		return map[string]int{"result": 0}, true
	case "/flywheel_remote_cmd":
		var p struct {
			Data []float64 `json:"data"`
		}
		if json.Unmarshal(req.Param, &p) != nil || len(p.Data) != 4 || !wheelID(p.Data[0]) || (p.Data[1] != 88 && p.Data[1] != 89) {
			return "1", false
		}
		for _, v := range p.Data {
			if math.IsInf(v, 0) || math.IsNaN(v) {
				return "1", false
			}
		}
		m.state.Flywheels[int(p.Data[0])] = p.Data
		return "0", true
	case "/send_scomm_cmder", "/send_can_cmder":
		var p struct {
			Cmd []int `json:"cmd"`
			Len int   `json:"len"`
		}
		if json.Unmarshal(req.Param, &p) != nil || len(p.Cmd) == 0 || p.Len != len(p.Cmd) {
			return failure, false
		}
		for _, v := range p.Cmd {
			if v < 0 || v > 255 {
				return failure, false
			}
		}
		return map[string]int{"result": 1}, true // acknowledgement only
	}
	return failure, false
}

func wheelID(id float64) bool { return id == 17 || id == 34 || id == 51 }

func (m *Mock) flywheelParsed(req, res *protocol.Message) {
	if len(req.Data) != 2 || !wheelID(float64(req.Data[0])) || req.Data[1] != 0 || len(req.Param) != 0 {
		replyJSON(res, map[string]interface{}{"mock": MockIdentity, "error": "expected payload.data=[wheel_id,0]"})
		return
	}
	// Flywheel_Report wire layout is not supplied. Explicitly return a marked
	// test-only fixture rather than claiming to implement that hardware struct.
	replyJSON(res, map[string]interface{}{"mock": MockIdentity, "schema": "test-only", "wheel_id": req.Data[0]})
	res.Data = append([]byte(nil), req.Data...)
}

func replyJSON(res *protocol.Message, body interface{}) {
	res.Param, _ = json.Marshal(body)
	res.Data = nil
}
