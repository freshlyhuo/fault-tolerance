package repairtest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"time"

	"github.com/acoinfo/vsoa/protocol"
)

// Endpoint is test-runner connection configuration. This client is independent
// of the repair container's caller and also supports binary payload.data.
type Endpoint struct {
	Address, Password string
	Timeout           time.Duration
}

func (e Endpoint) Call(ctx context.Context, path string, method protocol.RpcMessageType, param interface{}, data []byte) (*protocol.Message, error) {
	ctx, cancel := context.WithTimeout(ctx, e.Timeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", e.Address)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return nil, err
	}
	hello := protocol.NewMessage()
	(protocol.ServInfoReqParam{Password: e.Password}).NewMessage(hello, conn.LocalAddr().String())
	hello.SetTunId(0)
	if _, err := testExchange(conn, hello); err != nil {
		return nil, err
	}
	req := protocol.NewMessage()
	req.SetMessageType(protocol.TypeRPC)
	req.SetMessageRpcMethod(method)
	req.SetSeqNo(1)
	req.URL = []byte(path)
	req.Data = data
	if param != nil {
		req.Param, err = json.Marshal(param)
		if err != nil {
			return nil, err
		}
	}
	return testExchange(conn, req)
}

func testExchange(conn net.Conn, req *protocol.Message) (*protocol.Message, error) {
	b, err := req.Encode(protocol.ChannelNormal)
	if err != nil {
		return nil, err
	}
	for len(b) > 0 {
		n, err := conn.Write(b)
		if err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, io.ErrShortWrite
		}
		b = b[n:]
	}
	reply := protocol.NewMessage()
	if err := reply.Decode(conn); err != nil {
		return nil, err
	}
	if !reply.IsReply() || reply.MessageType() != req.MessageType() || reply.SeqNo() != req.SeqNo() {
		return nil, fmt.Errorf("unexpected VSOA reply")
	}
	if reply.StatusType() != protocol.StatusSuccess {
		return nil, fmt.Errorf("VSOA status: %s", reply.StatusTypeText())
	}
	return reply, nil
}
