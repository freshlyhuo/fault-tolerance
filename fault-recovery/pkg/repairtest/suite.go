package repairtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"fault-tolerance/fault-recovery/pkg/microrepair"
	"fault-tolerance/fault-recovery/pkg/recovery"
	"github.com/acoinfo/vsoa/protocol"
)

type Options struct {
	Repair      Endpoint
	Target      Endpoint
	DelayMS     int
	WaitTimeout time.Duration
}

type CaseResult struct {
	Name       string `json:"name"`
	Passed     bool   `json:"passed"`
	DurationMS int64  `json:"duration_ms"`
	Error      string `json:"error,omitempty"`
}

type Report struct {
	StartedAt     time.Time    `json:"started_at"`
	FinishedAt    time.Time    `json:"finished_at"`
	RepairAddress string       `json:"repair_address"`
	TargetAddress string       `json:"target_address"`
	RunID         string       `json:"run_id"`
	Passed        bool         `json:"passed"`
	Cases         []CaseResult `json:"cases"`
}

type suite struct {
	ctx    context.Context
	opts   Options
	runID  string
	serial int
}

// Run targets an isolated mock + repair pair. It first checks the mock identity,
// then resets only synthetic target state. Each run uses fresh journal IDs.
func Run(ctx context.Context, opts Options) Report {
	report := Report{StartedAt: time.Now().UTC(), RepairAddress: opts.Repair.Address, TargetAddress: opts.Target.Address, Cases: []CaseResult{}}
	var nonce [12]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		report.Cases = append(report.Cases, CaseResult{Name: "run_identity", Error: err.Error()})
		report.FinishedAt = time.Now().UTC()
		return report
	}
	report.RunID = hex.EncodeToString(nonce[:])
	s := suite{ctx: ctx, opts: opts, runID: report.RunID}
	run := func(name string, fn func() error) bool {
		started := time.Now()
		err := fn()
		c := CaseResult{Name: name, Passed: err == nil, DurationMS: time.Since(started).Milliseconds()}
		if err != nil {
			c.Error = err.Error()
		}
		report.Cases = append(report.Cases, c)
		return c.Passed
	}
	finish := func() Report {
		report.Passed = true
		for _, c := range report.Cases {
			if !c.Passed {
				report.Passed = false
			}
		}
		report.FinishedAt = time.Now().UTC()
		return report
	}
	if !run("fixture_identity_and_readiness", s.ready) {
		return finish()
	}
	if !run("reset_mock_state", func() error { return s.admin("/test/reset", map[string]interface{}{}) }) {
		return finish()
	}
	run("catalog_16_supported_13_pending", s.catalog)
	run("reject_wrong_password", s.wrongPassword)
	for _, m := range expectedMappings() {
		m := m
		run("dispatch_"+m.name, func() error { return s.mapping(m) })
	}
	run("production_recovery_client", s.recoveryClient)
	run("dry_run_has_no_target_call", s.dryRun)
	run("unsupported_13_have_no_target_call", s.unsupported)
	run("duplicate_request_has_one_target_call", s.duplicate)
	run("request_id_conflict_has_no_target_call", s.conflict)
	run("business_failure_not_retried", func() error { return s.failure("business_failure", "BUSINESS_FAILED", "FAILED") })
	run("invalid_business_reply_is_unknown", func() error { return s.failure("invalid_reply", "RESULT_UNKNOWN", "UNKNOWN") })
	run("timeout_is_unknown_and_not_resent", s.timeout)
	run("all_documented_target_interfaces", s.otherInterfaces)
	return finish()
}

func (s *suite) ready() error {
	ctx, cancel := context.WithTimeout(s.ctx, s.opts.WaitTimeout)
	defer cancel()
	for {
		var target struct {
			Mock string `json:"mock"`
		}
		targetReply, err := s.opts.Target.Call(ctx, "/health", protocol.RpcMethodGet, nil, nil)
		if err == nil {
			err = json.Unmarshal(targetReply.Param, &target)
			if err == nil && target.Mock != MockIdentity {
				return fmt.Errorf("target is not the isolated test mock")
			}
		}
		if err == nil {
			r, repairErr := s.opts.Repair.Call(ctx, "/health", protocol.RpcMethodGet, nil, nil)
			if repairErr == nil {
				var health struct {
					OK   bool `json:"ok"`
					Data struct {
						Executor string `json:"executor"`
					} `json:"data"`
				}
				if json.Unmarshal(r.Param, &health) == nil && health.OK && health.Data.Executor == "microservice" {
					return nil
				}
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("test services not ready: %w", ctx.Err())
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (s *suite) admin(path string, param interface{}) error {
	r, err := s.opts.Target.Call(s.ctx, path, protocol.RpcMethodSet, param, nil)
	if err != nil {
		return err
	}
	var body struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(r.Param, &body); err != nil {
		return err
	}
	if !body.OK {
		return fmt.Errorf("mock admin: %s", body.Error)
	}
	return nil
}

func (s *suite) state() (Snapshot, error) {
	r, err := s.opts.Target.Call(s.ctx, "/test/state", protocol.RpcMethodGet, nil, nil)
	if err != nil {
		return Snapshot{}, err
	}
	var state Snapshot
	err = json.Unmarshal(r.Param, &state)
	return state, err
}

func (s *suite) request(command string) microrepair.DispatchRequest {
	s.serial++
	return microrepair.DispatchRequest{CommandName: command, Send: true, RequestID: fmt.Sprintf("%s-%d", s.runID, s.serial), TraceID: s.runID, PlanID: "TEST", TargetID: "synthetic-device"}
}

func (s *suite) dispatch(req microrepair.DispatchRequest) (microrepair.Response, error) {
	r, err := s.opts.Repair.Call(s.ctx, "/v1/dispatch", protocol.RpcMethodSet, req, nil)
	if err != nil {
		return microrepair.Response{}, err
	}
	var result microrepair.Response
	err = json.Unmarshal(r.Param, &result)
	return result, err
}

func (s *suite) catalog() error {
	r, err := s.opts.Repair.Call(s.ctx, "/v1/commands", protocol.RpcMethodGet, nil, nil)
	if err != nil {
		return err
	}
	var body struct {
		OK   bool `json:"ok"`
		Data struct {
			Commands []microrepair.Command `json:"commands"`
		} `json:"data"`
	}
	if err := json.Unmarshal(r.Param, &body); err != nil {
		return err
	}
	supported := 0
	for _, c := range body.Data.Commands {
		if c.Supported {
			supported++
		}
	}
	if !body.OK || supported != 16 || len(body.Data.Commands) != 29 {
		return fmt.Errorf("unexpected catalog: total=%d supported=%d", len(body.Data.Commands), supported)
	}
	return nil
}

func (s *suite) wrongPassword() error {
	for _, ep := range []Endpoint{s.opts.Repair, s.opts.Target} {
		if ep.Password == "" {
			return fmt.Errorf("authentication case requires password-protected test images")
		}
		ep.Password += "-wrong"
		if _, err := ep.Call(s.ctx, "/health", protocol.RpcMethodGet, nil, nil); err == nil {
			return fmt.Errorf("%s accepted wrong password", ep.Address)
		}
	}
	return nil
}

type mapping struct {
	name, path, service string
	id, value           int
}

// Expected values are independent of the production catalog.
func expectedMappings() []mapping {
	return []mapping{
		{"K50003", "/power/set", "POWER", 26, 1}, {"K50004", "/power/set", "POWER", 26, 0},
		{"K52002", "/power/set", "POWER", 19, 0}, {"K52130", "/power/set", "POWER", 20, 1},
		{"K50001", "/power/set", "POWER", 19, 1}, {"K51001", "/power/set", "POWER", 21, 1},
		{"K51002", "/power/set", "POWER", 21, 0}, {"K51003", "/power/set", "POWER", 22, 1},
		{"K51004", "/power/set", "POWER", 22, 0}, {"K51005", "/power/set", "POWER", 18, 1},
		{"K51006", "/power/set", "POWER", 18, 0}, {"K51007", "/power/set", "POWER", 23, 1},
		{"K51008", "/power/set", "POWER", 23, 0}, {"K50011", "/temp/set", "THERMAL", 30, 1},
		{"K50132", "/temp/set", "THERMAL", 28, 1}, {"K50005", "/temp/set", "THERMAL", 31, 1},
	}
}

func (s *suite) mapping(m mapping) error {
	before, err := s.state()
	if err != nil {
		return err
	}
	r, err := s.dispatch(s.request(m.name))
	if err != nil {
		return err
	}
	if !r.OK || r.Data.Executor != "microservice" || r.Data.ExecutionStatus != "SUCCEEDED" || r.Data.TransportStatus != "REPLIED" || r.Data.EffectStatus != "UNCONFIRMED" || r.Data.Command.Service != m.service {
		return fmt.Errorf("unexpected repair response: %+v", r)
	}
	after, err := s.state()
	if err != nil {
		return err
	}
	if after.Total != before.Total+1 || len(after.Calls) == 0 {
		return fmt.Errorf("expected one target call, delta=%d", after.Total-before.Total)
	}
	call := after.Calls[len(after.Calls)-1]
	var p map[string]int
	if err := json.Unmarshal(call.Param, &p); err != nil {
		return err
	}
	if call.Path != m.path || call.Method != "SET" || len(p) != 2 || p["hardware_id"] != m.id || p["value"] != m.value || call.DataHex != "" || !call.Applied {
		return fmt.Errorf("incorrect target call: %+v", call)
	}
	state := after.Power
	if m.service == "THERMAL" {
		state = after.Thermal
	}
	value, exists := state[m.id]
	if !exists || value != m.value {
		return fmt.Errorf("synthetic device %d state=%d exists=%v", m.id, value, exists)
	}
	return nil
}

func (s *suite) recoveryClient() error {
	client := recovery.NewVSOAContainerClient(s.opts.Repair.Address, s.opts.Repair.Password, s.opts.Repair.Timeout)
	before, err := s.state()
	if err != nil {
		return err
	}
	r, err := client.Dispatch(s.ctx, "K50011", map[string]float64{})
	if err != nil {
		return err
	}
	after, err := s.state()
	if err != nil {
		return err
	}
	if r.Executor != "microservice" || r.EffectStatus != "UNCONFIRMED" || after.Total != before.Total+1 {
		return fmt.Errorf("production client did not execute exactly one microservice call")
	}
	return nil
}

func (s *suite) dryRun() error {
	before, err := s.state()
	if err != nil {
		return err
	}
	req := s.request("K50003")
	req.Send = false
	r, err := s.dispatch(req)
	if err != nil {
		return err
	}
	after, err := s.state()
	if err != nil {
		return err
	}
	if !r.OK || r.Data.ExecutionStatus != "DRY_RUN" || after.Total != before.Total {
		return fmt.Errorf("dry run changed target: %+v", r)
	}
	return nil
}

func (s *suite) unsupported() error {
	before, err := s.state()
	if err != nil {
		return err
	}
	for _, name := range []string{"K50032", "K50164", "K53029", "K52519", "K55501", "K55502", "K50502", "K50504", "K50166", "K50175", "K50165", "K500038", "K500037"} {
		r, err := s.dispatch(s.request(name))
		if err != nil {
			return err
		}
		if r.OK || r.ErrorCode != "NOT_IMPLEMENTED" || r.Retryable {
			return fmt.Errorf("%s unexpectedly enabled: %+v", name, r)
		}
	}
	after, err := s.state()
	if err != nil {
		return err
	}
	if after.Total != before.Total {
		return fmt.Errorf("unsupported command reached target")
	}
	return nil
}

func (s *suite) duplicate() error {
	before, err := s.state()
	if err != nil {
		return err
	}
	req := s.request("K50003")
	first, err := s.dispatch(req)
	if err != nil {
		return err
	}
	second, err := s.dispatch(req)
	if err != nil {
		return err
	}
	after, err := s.state()
	if err != nil {
		return err
	}
	if !first.OK || !second.OK || !first.Data.StartedAt.Equal(second.Data.StartedAt) || after.Total != before.Total+1 {
		return fmt.Errorf("duplicate operation was resent or original result lost")
	}
	return nil
}

func (s *suite) conflict() error {
	req := s.request("K50003")
	first, err := s.dispatch(req)
	if err != nil {
		return err
	}
	if !first.OK {
		return fmt.Errorf("initial operation failed: %+v", first)
	}
	before, err := s.state()
	if err != nil {
		return err
	}
	req.CommandName = "K50004"
	second, err := s.dispatch(req)
	if err != nil {
		return err
	}
	after, err := s.state()
	if err != nil {
		return err
	}
	if second.OK || second.ErrorCode != "REQUEST_ID_CONFLICT" || after.Total != before.Total {
		return fmt.Errorf("ID conflict was not rejected: %+v", second)
	}
	return nil
}

func (s *suite) failure(mode, code, status string) error {
	if err := s.admin("/test/configure", Behavior{Path: "/power/set", Mode: mode, Remaining: 1}); err != nil {
		return err
	}
	before, err := s.state()
	if err != nil {
		return err
	}
	req := s.request("K50003")
	for i := 0; i < 2; i++ {
		r, err := s.dispatch(req)
		if err != nil {
			return err
		}
		if r.OK || r.ErrorCode != code || r.Retryable || r.Data.ExecutionStatus != status || r.Data.EffectStatus != "UNCONFIRMED" {
			return fmt.Errorf("wrong injected-failure result: %+v", r)
		}
	}
	after, err := s.state()
	if err != nil {
		return err
	}
	if after.Total != before.Total+1 || after.Calls[len(after.Calls)-1].Applied {
		return fmt.Errorf("failure was retried or applied")
	}
	return nil
}

func (s *suite) timeout() error {
	if err := s.admin("/test/configure", Behavior{Path: "/power/set", Mode: "delay", DelayMS: s.opts.DelayMS, Remaining: 1}); err != nil {
		return err
	}
	before, err := s.state()
	if err != nil {
		return err
	}
	req := s.request("K50003")
	for i := 0; i < 2; i++ {
		r, err := s.dispatch(req)
		if err != nil {
			return err
		}
		if r.OK || r.ErrorCode != "RESULT_UNKNOWN" || r.Retryable || r.Data.ExecutionStatus != "UNKNOWN" {
			return fmt.Errorf("delay did not produce a non-retryable unknown result; delay must exceed target timeout: %+v", r)
		}
	}
	after, err := s.state()
	if err != nil {
		return err
	}
	if after.Total != before.Total+1 || !after.Calls[len(after.Calls)-1].Applied {
		return fmt.Errorf("lost-response operation was resent or not applied")
	}
	deadline := time.NewTimer(time.Duration(s.opts.DelayMS)*time.Millisecond + s.opts.Target.Timeout)
	defer deadline.Stop()
	for after.InFlight != 0 {
		select {
		case <-s.ctx.Done():
			return s.ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("delayed mock call did not finish")
		case <-time.After(25 * time.Millisecond):
		}
		after, err = s.state()
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *suite) otherInterfaces() error {
	for _, path := range []string{"/power/params", "/temp/params"} {
		r, err := s.opts.Target.Call(s.ctx, path, protocol.RpcMethodGet, nil, nil)
		if err != nil {
			return err
		}
		var body map[string]interface{}
		if json.Unmarshal(r.Param, &body) != nil || body["mock"] != MockIdentity || body["schema"] != "test-only" {
			return fmt.Errorf("invalid mock fixture for %s", path)
		}
	}
	for _, path := range []string{"/send_scomm_cmder", "/send_can_cmder"} {
		r, err := s.opts.Target.Call(s.ctx, path, protocol.RpcMethodSet, map[string]interface{}{"cmd": []int{1, 2}, "len": 2}, nil)
		if err != nil {
			return err
		}
		if string(r.Param) != `{"result":1}` {
			return fmt.Errorf("%s must acknowledge with result=1: %s", path, r.Param)
		}
	}
	// Arbitrary test-only values; this is not a K53029 mapping or a speed unit contract.
	r, err := s.opts.Target.Call(s.ctx, "/flywheel_remote_cmd", protocol.RpcMethodSet, map[string]interface{}{"data": []int{17, 88, 1, 0}}, nil)
	if err != nil {
		return err
	}
	if string(r.Param) != `"0"` {
		return fmt.Errorf("flywheel must return string zero: %s", r.Param)
	}
	r, err = s.opts.Target.Call(s.ctx, "/flywheel_parsed", protocol.RpcMethodGet, nil, []byte{17, 0})
	if err != nil {
		return err
	}
	if len(r.Data) != 2 || r.Data[0] != 17 || r.Data[1] != 0 {
		return fmt.Errorf("binary flywheel test fixture mismatch")
	}
	return nil
}
