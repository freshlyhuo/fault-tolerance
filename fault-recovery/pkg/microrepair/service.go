package microrepair

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
)

type DispatchRequest struct {
	CommandName string             `json:"command_name"`
	Send        bool               `json:"send"`
	RequestID   string             `json:"request_id,omitempty"`
	TraceID     string             `json:"trace_id,omitempty"`
	PlanID      string             `json:"plan_id,omitempty"`
	TargetID    string             `json:"target_id,omitempty"`
	Step        int                `json:"step,omitempty"`
	Metrics     map[string]float64 `json:"metrics,omitempty"`
}

type Decision struct {
	Allow  bool   `json:"allow"`
	Reason string `json:"reason"`
}

type DispatchResult struct {
	Executor        string          `json:"executor"`
	Command         Command         `json:"command"`
	Decision        Decision        `json:"decision"`
	Request         DispatchRequest `json:"request"`
	Param           json.RawMessage `json:"param,omitempty"`
	TargetAddress   string          `json:"target_address,omitempty"`
	TargetMethod    string          `json:"target_method,omitempty"`
	BusinessReply   json.RawMessage `json:"business_reply,omitempty"`
	TransportStatus string          `json:"transport_status"`
	ExecutionStatus string          `json:"execution_status"`
	EffectStatus    string          `json:"effect_status"`
	StartedAt       time.Time       `json:"started_at"`
	FinishedAt      time.Time       `json:"finished_at"`
}

type Response struct {
	OK        bool           `json:"ok"`
	Data      DispatchResult `json:"data"`
	ErrorCode string         `json:"error_code,omitempty"`
	Error     string         `json:"error,omitempty"`
	Retryable bool           `json:"retryable"`
}

type Service struct {
	cfg     Config
	caller  Caller
	journal *journal
	// Control calls are serialized, including calls from different clients.
	// RecoveryService retains plan waits and telemetry checks.
	mu sync.Mutex
}

func NewService(cfg Config, caller Caller) (*Service, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if caller == nil {
		caller = VSOACaller{}
	}
	j, err := openJournal(cfg.JournalPath, cfg.MaxRequests)
	if err != nil {
		return nil, err
	}
	return &Service{cfg: cfg, caller: caller, journal: j}, nil
}

func (s *Service) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.journal.file.Close()
}

func (s *Service) Dispatch(ctx context.Context, req DispatchRequest) (response Response) {
	defer func() {
		audit, _ := json.Marshal(response)
		log.Printf("[microrepair] %s", audit)
	}()
	started := time.Now().UTC()
	cmd, exists := commandCatalog()[strings.TrimSpace(req.CommandName)]
	result := DispatchResult{Executor: "microservice", Command: cmd, Request: req,
		TransportStatus: "NOT_SENT", ExecutionStatus: "REJECTED", EffectStatus: "UNCONFIRMED", StartedAt: started}
	fail := func(code, message string, retryable bool) Response {
		result.FinishedAt = time.Now().UTC()
		return Response{Data: result, ErrorCode: code, Error: message, Retryable: retryable}
	}
	if !exists {
		return fail("UNKNOWN_COMMAND", "unknown command_name", false)
	}
	if !cmd.Supported {
		return fail("NOT_IMPLEMENTED", cmd.Reason, false)
	}
	result.Param, _ = json.Marshal(struct {
		HardwareID int `json:"hardware_id"`
		Value      int `json:"value"`
	}{cmd.HardwareID, cmd.Value})
	svc, configured := s.cfg.Services[cmd.Service]
	result.TargetAddress = svc.Address
	result.TargetMethod = svc.Method
	ready := configured && svc.Enabled
	result.Decision = Decision{Allow: ready, Reason: "target service configured"}
	if !ready {
		result.Decision.Reason = "target service disabled or not configured"
	}
	if !req.Send {
		result.ExecutionStatus = "DRY_RUN"
		result.FinishedAt = time.Now().UTC()
		return Response{OK: true, Data: result}
	}
	if !ready {
		return fail("NOT_CONFIGURED", result.Decision.Reason, false)
	}
	if strings.TrimSpace(req.RequestID) == "" || len(req.RequestID) > 256 {
		return fail("INVALID_REQUEST_ID", "send=true requires request_id (1..256 bytes)", false)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Bind the ID to both logical operation and current route.
	fingerprintBytes, _ := json.Marshal(struct {
		Request DispatchRequest
		Service string
		Path    string
		Address string
		Method  string
		Param   json.RawMessage
	}{req, cmd.Service, cmd.Path, svc.Address, svc.Method, result.Param})
	hash := sha256.Sum256(fingerprintBytes)
	fingerprint := hex.EncodeToString(hash[:])
	if previous, ok := s.journal.records[req.RequestID]; ok {
		if previous.Fingerprint != fingerprint {
			return fail("REQUEST_ID_CONFLICT", "request_id already belongs to another operation", false)
		}
		if !previous.Response.Retryable {
			return previous.Response
		}
	} else if len(s.journal.records) >= s.cfg.MaxRequests {
		return fail("JOURNAL_FULL", "journal request limit reached; archive only after reconciling operations", false)
	}
	if err := ctx.Err(); err != nil {
		return fail("CANCELED", err.Error(), false)
	}
	// A durable intent prevents automatic replay after a process crash.
	result.ExecutionStatus = "UNKNOWN"
	pending := fail("RESULT_UNKNOWN", "operation interrupted; reconcile target state before issuing a new request_id", false)
	pending.Data.TransportStatus = "UNKNOWN"
	if err := s.journal.save(req.RequestID, fingerprint, pending); err != nil {
		return fail("JOURNAL_ERROR", err.Error(), false)
	}
	reply, err := s.caller.Call(ctx, svc, cmd.Path, result.Param)
	if err != nil {
		var callErr *CallError
		if errors.As(err, &callErr) {
			if callErr.Uncertain {
				result.TransportStatus = "UNKNOWN"
				result.ExecutionStatus = "UNKNOWN"
			} else {
				result.ExecutionStatus = "FAILED"
			}
			response = fail(callErr.Code, callErr.Error(), callErr.CanRetry)
		} else {
			result.TransportStatus = "UNKNOWN"
			response = fail("RESULT_UNKNOWN", err.Error(), false)
		}
	} else {
		result.TransportStatus = "REPLIED"
		result.BusinessReply = reply
		if !json.Valid(reply) {
			result.BusinessReply, _ = json.Marshal(string(reply))
		}
		businessOK, parseErr := parseSwitchResult(reply)
		if parseErr != nil {
			response = fail("RESULT_UNKNOWN", parseErr.Error(), false)
		} else if !businessOK {
			result.ExecutionStatus = "FAILED"
			response = fail("BUSINESS_FAILED", "target service returned result=-1", false)
		} else {
			result.ExecutionStatus = "SUCCEEDED"
			result.FinishedAt = time.Now().UTC()
			response = Response{OK: true, Data: result}
		}
	}
	if err := s.journal.save(req.RequestID, fingerprint, response); err != nil {
		response = fail("JOURNAL_ERROR", "cannot persist result: "+err.Error(), false)
		response.Data.ExecutionStatus = "UNKNOWN"
	}
	return response
}

func parseSwitchResult(reply []byte) (bool, error) {
	var decoded string
	if json.Unmarshal(reply, &decoded) == nil {
		reply = []byte(decoded)
	}
	var body struct {
		Result *int `json:"result"`
	}
	if err := json.Unmarshal(reply, &body); err != nil || body.Result == nil {
		return false, fmt.Errorf("invalid target response: expected {\"result\":0} or {\"result\":-1}")
	}
	switch *body.Result {
	case 0:
		return true, nil
	case -1:
		return false, nil
	default:
		return false, fmt.Errorf("unconfirmed business result %d", *body.Result)
	}
}
