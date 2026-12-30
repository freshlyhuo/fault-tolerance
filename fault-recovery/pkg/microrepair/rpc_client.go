package microrepair

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"time"

	"github.com/acoinfo/vsoa/protocol"
)

type Caller interface {
	Call(context.Context, ServiceConfig, string, json.RawMessage) (json.RawMessage, error)
}

type CallError struct {
	Code      string
	Uncertain bool
	CanRetry  bool
	Err       error
}

func (e *CallError) Error() string { return fmt.Sprintf("%s: %v", e.Code, e.Err) }

// VSOACaller uses the SDK's VSOA wire codec and service-info authentication.
// A single TCP RPC needs no quick channel. Owning the socket lets deadlines cover
// both the handshake and RPC; client.Connect in SDK v1.1.0 only bounds TCP dial.
type VSOACaller struct{}

func (VSOACaller) Call(ctx context.Context, cfg ServiceConfig, path string, param json.RawMessage) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(cfg.RequestTimeoutMS)*time.Millisecond)
	defer cancel()
	connectCtx, connectCancel := context.WithTimeout(ctx, time.Duration(cfg.ConnectTimeoutMS)*time.Millisecond)
	defer connectCancel()
	conn, err := (&net.Dialer{}).DialContext(connectCtx, "tcp", cfg.Address)
	if err != nil {
		return nil, &CallError{Code: "CONNECT_FAILED", CanRetry: true, Err: err}
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	deadline, _ := connectCtx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return nil, &CallError{Code: "CONNECT_FAILED", Err: err}
	}
	hello := protocol.NewMessage()
	(protocol.ServInfoReqParam{Password: os.Getenv(cfg.PasswordEnv)}).NewMessage(hello, conn.LocalAddr().String())
	hello.SetTunId(0) // no UDP/quick-channel registration for this RPC-only connection
	if _, err := exchange(conn, hello); err != nil {
		return nil, &CallError{Code: "HANDSHAKE_FAILED", Err: err}
	}
	if err := ctx.Err(); err != nil {
		return nil, &CallError{Code: "CONNECT_FAILED", CanRetry: true, Err: err}
	}
	deadline, _ = ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return nil, &CallError{Code: "CONNECT_FAILED", Err: err}
	}
	method := protocol.RpcMethodSet
	if cfg.Method == "GET" {
		method = protocol.RpcMethodGet
	}
	req := protocol.NewMessage()
	req.SetMessageType(protocol.TypeRPC)
	req.SetMessageRpcMethod(method)
	req.SetSeqNo(1)
	req.URL = []byte(path)
	req.Param = param
	reply, err := exchange(conn, req)
	if err != nil {
		// Once RPC transmission starts a missing reply cannot prove non-execution.
		return nil, &CallError{Code: "RESULT_UNKNOWN", Uncertain: true, Err: err}
	}
	if len(reply.Param) == 0 {
		return nil, &CallError{Code: "RESULT_UNKNOWN", Uncertain: true, Err: errors.New("empty target payload.param")}
	}
	return append(json.RawMessage(nil), reply.Param...), nil
}

func exchange(conn net.Conn, req *protocol.Message) (*protocol.Message, error) {
	encoded, err := req.Encode(protocol.ChannelNormal)
	if err != nil {
		return nil, err
	}
	for len(encoded) > 0 {
		n, err := conn.Write(encoded)
		if err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, io.ErrShortWrite
		}
		encoded = encoded[n:]
	}
	reply := protocol.NewMessage()
	if err := reply.Decode(conn); err != nil {
		return nil, err
	}
	if !reply.IsReply() || reply.SeqNo() != req.SeqNo() || reply.MessageType() != req.MessageType() {
		return nil, errors.New("unexpected VSOA reply type or sequence")
	}
	if reply.StatusType() != protocol.StatusSuccess {
		return nil, fmt.Errorf("VSOA status: %s", reply.StatusTypeText())
	}
	return reply, nil
}
