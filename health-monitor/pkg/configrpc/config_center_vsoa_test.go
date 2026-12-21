package configrpc

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"testing"
	"time"

	"github.com/acoinfo/vsoa/protocol"
)

func TestConfigCenterClient_VSOAStartupPull(t *testing.T) {
	const compact = `{"node":{"cpu_usage_max":42.5}}`
	body, _ := json.Marshal(RecMicroServiceResponse{Checksum: "0xca36", ConfigData: compact})
	testVSOAStartupPull(t, body, []byte(compact), protocol.StatusSuccess)
}

func TestConfigCenterClient_VSOAEmptySuccessIsUnchanged(t *testing.T) {
	for _, body := range [][]byte{nil, []byte(`{}`)} {
		t.Run(fmt.Sprintf("body=%s", body), func(t *testing.T) {
			testVSOAStartupPull(t, body, nil, protocol.StatusSuccess)
		})
	}
}

func TestConfigCenterClient_VSOAEmptyErrorIsRejected(t *testing.T) {
	for _, body := range [][]byte{nil, []byte(`{}`)} {
		t.Run(fmt.Sprintf("body=%s", body), func(t *testing.T) {
			testVSOAStartupPull(t, body, nil, protocol.StatusNoMemory)
		})
	}
}

func testVSOAStartupPull(t *testing.T, body, wantBody []byte, status protocol.StatusType) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	serverDone := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			serverDone <- err
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
		reader := bufio.NewReader(conn)
		for step := 0; step < 2; step++ {
			req := protocol.NewMessage()
			if err := req.Decode(reader); err != nil {
				serverDone <- err
				return
			}
			res := req.CloneHeader()
			if step == 0 {
				if req.MessageType() != protocol.TypeServInfo {
					serverDone <- fmt.Errorf("expected handshake")
					return
				}
				(protocol.ServInfoResParam{Info: "config-center"}).NewGoodMessage(protocol.ServInfoResAsString, res, 1)
			} else {
				if string(req.URL) != "/rec_microservice" || req.MessageType() != protocol.TypeRPC || req.MessageRpcMethod() != protocol.RpcMethodSet {
					serverDone <- fmt.Errorf("unexpected RPC path or method: %s", req.URL)
					return
				}
				var request RecMicroServiceRequest
				if err := json.Unmarshal(req.Param, &request); err != nil {
					serverDone <- err
					return
				}
				want := localRequest()
				want.ServerName, want.Version = "", ""
				want.Checksum = "29b1"
				if request != want {
					serverDone <- fmt.Errorf("unexpected request: %+v", request)
					return
				}
				res.SetReply(true)
				res.SetStatusType(status)
				res.Param = body
			}
			raw, err := res.Encode(protocol.ChannelNormal)
			if err != nil {
				serverDone <- err
				return
			}
			if _, err := conn.Write(raw); err != nil {
				serverDone <- err
				return
			}
		}
		serverDone <- nil
	}()
	c := NewConfigCenterClient(listener.Addr().String())
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	got, err := c.FetchMicroServiceConfigContext(ctx, localRequest())
	if status == protocol.StatusSuccess && (err != nil || string(got) != string(wantBody)) {
		t.Fatalf("compact_config=%s err=%v", got, err)
	}
	if status != protocol.StatusSuccess && err == nil {
		t.Fatal("RPC error with empty payload treated as unchanged")
	}
	if err := <-serverDone; err != nil {
		t.Fatal(err)
	}
}
