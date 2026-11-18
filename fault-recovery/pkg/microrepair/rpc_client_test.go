package microrepair

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/acoinfo/vsoa/protocol"
)

func mockTarget(t *testing.T, handle func(net.Conn)) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
		handle(conn)
	}()
	t.Cleanup(func() {
		select {
		case <-finished:
		case <-time.After(3 * time.Second):
			t.Error("mock target did not finish")
		}
	})
	return ln.Addr().String()
}

func replyTo(t *testing.T, conn net.Conn, req *protocol.Message, body string) {
	t.Helper()
	reply := protocol.NewMessage()
	reply.SetReply(true)
	reply.SetSeqNo(req.SeqNo())
	reply.SetMessageType(req.MessageType())
	reply.Param = json.RawMessage(body)
	b, err := reply.Encode(protocol.ChannelNormal)
	if err != nil {
		t.Error(err)
		return
	}
	if _, err = conn.Write(b); err != nil {
		t.Error(err)
	}
}

func TestVSOACaller_AuthenticatesAndPutsSwitchJSONInParam(t *testing.T) {
	t.Setenv("TEST_POWER_PASSWORD", "test-password")
	cfg := testConfig(t).Services["POWER"]
	cfg.PasswordEnv = "TEST_POWER_PASSWORD"
	cfg.Address = mockTarget(t, func(conn net.Conn) {
		hello := protocol.NewMessage()
		if err := hello.Decode(conn); err != nil {
			t.Error(err)
			return
		}
		var auth protocol.ServInfoReqParam
		if err := json.Unmarshal(hello.Param, &auth); err != nil || auth.Password != "test-password" || hello.MessageType() != protocol.TypeServInfo {
			t.Errorf("wrong handshake: %s", hello.Param)
			return
		}
		replyTo(t, conn, hello, `"power-service"`)
		req := protocol.NewMessage()
		if err := req.Decode(conn); err != nil {
			t.Error(err)
			return
		}
		if string(req.URL) != "/power/set" || req.MessageRpcMethod() != protocol.RpcMethodSet || string(req.Param) != `{"hardware_id":26,"value":1}` || len(req.Data) != 0 {
			t.Errorf("wrong request: %+v param=%s", req, req.Param)
		}
		replyTo(t, conn, req, `{"result":0}`)
	})
	reply, err := (VSOACaller{}).Call(context.Background(), cfg, "/power/set", json.RawMessage(`{"hardware_id":26,"value":1}`))
	if err != nil || string(reply) != `{"result":0}` {
		t.Fatalf("reply=%s err=%v", reply, err)
	}
}

func TestVSOACaller_BoundsHandshakeAndTreatsLostReplyAsUnknown(t *testing.T) {
	for _, handshake := range []bool{true, false} {
		t.Run(map[bool]string{true: "handshake", false: "rpc"}[handshake], func(t *testing.T) {
			cfg := testConfig(t).Services["POWER"]
			cfg.ConnectTimeoutMS = 60
			cfg.RequestTimeoutMS = 150
			cfg.Address = mockTarget(t, func(conn net.Conn) {
				hello := protocol.NewMessage()
				if err := hello.Decode(conn); err != nil {
					t.Error(err)
					return
				}
				if !handshake {
					replyTo(t, conn, hello, `"power-service"`)
					req := protocol.NewMessage()
					if err := req.Decode(conn); err != nil {
						t.Error(err)
						return
					}
				}
				var b [1]byte
				_, _ = conn.Read(b[:]) // wait until the caller deadline closes its socket
			})
			started := time.Now()
			_, err := (VSOACaller{}).Call(context.Background(), cfg, "/power/set", json.RawMessage(`{"hardware_id":26,"value":1}`))
			var callErr *CallError
			if !errors.As(err, &callErr) || callErr.Uncertain == handshake {
				t.Fatalf("wrong error: %v", err)
			}
			if time.Since(started) > time.Second {
				t.Fatal("deadline did not cover handshake/RPC")
			}
		})
	}
}
