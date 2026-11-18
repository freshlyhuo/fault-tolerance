package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	recovery "fault-tolerance/fault-recovery/pkg/recovery"
	"github.com/acoinfo/vsoa/client"
	"github.com/acoinfo/vsoa/protocol"
)

type repairFeedbackOptions struct {
	Address  string
	URL      string
	Password string
	Timeout  time.Duration
}

type repairFeedbackContainerClient struct {
	base     recovery.ContainerClient
	feedback *repairFeedbackClient
}

type repairFeedbackClient struct {
	address  string
	url      string
	password string
	timeout  time.Duration
}

type repairFeedbackResponse struct {
	OK      bool   `json:"ok"`
	Applied bool   `json:"applied"`
	Error   string `json:"error"`
}

const defaultRepairFeedbackURL = "/hardware/repair-feedback"

func newRepairFeedbackContainerClient(base recovery.ContainerClient, opt repairFeedbackOptions) recovery.ContainerClient {
	feedbackURL := normalizeFeedbackURL(opt.URL)
	if opt.Timeout <= 0 {
		opt.Timeout = 500 * time.Millisecond
	}
	return &repairFeedbackContainerClient{
		base: base,
		feedback: &repairFeedbackClient{
			address:  strings.TrimSpace(opt.Address),
			url:      feedbackURL,
			password: opt.Password,
			timeout:  opt.Timeout,
		},
	}
}

func (c *repairFeedbackContainerClient) Dispatch(ctx context.Context, instructionID string, metrics map[string]float64) (recovery.DispatchResponse, error) {
	if c == nil || c.base == nil {
		return recovery.DispatchResponse{}, errors.New("repair feedback container client is nil")
	}

	resp, err := c.base.Dispatch(ctx, instructionID, metrics)
	if err != nil {
		return resp, err
	}
	// Microservice business success still requires real telemetry confirmation.
	// Never manufacture a recovered state from its immediate RPC reply.
	if c.feedback != nil && resp.Executor != "microservice" {
		if err := c.feedback.Notify(ctx, instructionID); err != nil {
			fmt.Printf("[board-test][sim-feedback] instruction=%s notify failed: %v\n", instructionID, err)
		}
	}
	return resp, nil
}

func (c *repairFeedbackClient) Notify(ctx context.Context, instructionID string) error {
	if c == nil {
		return nil
	}
	instructionID = strings.TrimSpace(instructionID)
	if instructionID == "" {
		return nil
	}
	if c.address == "" {
		return errors.New("hardware pubsub address is empty")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	callCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	vc := client.NewClient(client.Option{
		Password:       c.password,
		ConnectTimeout: c.timeout,
	})
	defer vc.Close()

	if _, err := vc.Connect("vsoa", c.address); err != nil {
		return fmt.Errorf("connect feedback rpc %s failed: %w", c.address, err)
	}

	body, err := json.Marshal(map[string]string{"instruction_id": instructionID})
	if err != nil {
		return err
	}
	msg := protocol.NewMessage()
	msg.Param = body

	done := make(chan *client.Call, 1)
	call := vc.Go(c.url, protocol.TypeRPC, protocol.RpcMethodSet, msg, protocol.NewMessage(), done)
	select {
	case <-callCtx.Done():
		_ = vc.Close()
		return callCtx.Err()
	case completed := <-call.Done:
		if completed.Error != nil {
			return completed.Error
		}
		reply := completed.Reply
		if reply == nil {
			return errors.New("feedback rpc returned nil reply")
		}
		return decodeRepairFeedbackReply(reply, instructionID)
	}
}

func decodeRepairFeedbackReply(reply *protocol.Message, instructionID string) error {
	body := reply.Param
	if len(body) == 0 {
		body = reply.Data
	}
	if len(body) == 0 {
		return errors.New("feedback rpc returned empty response")
	}
	body = normalizeJSONBody(body)

	var resp repairFeedbackResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return fmt.Errorf("decode feedback rpc response failed: %w", err)
	}
	if !resp.OK {
		if resp.Error == "" {
			resp.Error = "feedback rpc returned ok=false"
		}
		return errors.New(resp.Error)
	}
	if !resp.Applied {
		fmt.Printf("[board-test][sim-feedback] instruction=%s has no simulation effect\n", instructionID)
	}
	return nil
}

func normalizeJSONBody(body []byte) []byte {
	body = []byte(strings.TrimSpace(string(body)))
	if len(body) == 0 || body[0] != '"' {
		return body
	}
	var decoded string
	if err := json.Unmarshal(body, &decoded); err != nil {
		return body
	}
	return []byte(decoded)
}

func normalizeFeedbackURL(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return defaultRepairFeedbackURL
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return path
}
