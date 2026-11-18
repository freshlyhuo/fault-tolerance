package configrpc

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/acoinfo/vsoa/protocol"
)

func TestGetGlobalConfigContext_ValidatesABIAndResponse(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		ok         bool
	}{
		{"snapshot", `{"ret":0,"len":4,"data":"AAEC/w=="}`, true},
		{"server-error", `{"ret":-1}`, false},
		{"missing-ret", `{"len":4,"data":"AAEC/w=="}`, false},
		{"missing-length", `{"ret":0,"data":"AAEC/w=="}`, false},
		{"abi-mismatch", `{"ret":0,"len":8,"data":"AAEC/w=="}`, false},
		{"decoded-length", `{"ret":0,"len":4,"data":"AAE="}`, false},
		{"invalid-base64", `{"ret":0,"len":4,"data":"!!!!"}`, false},
		{"wrong-type", `{"ret":0,"len":"4","data":"AAEC/w=="}`, false},
		{"null", `null`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, dataChannel := range []bool{false, true} {
				rpc := &centerRPCStub{call: func(path string, mt protocol.MessageType, flags any, m *protocol.Message) (*protocol.Message, error) {
					if path != GetGlobalConfigRPCPath || mt != protocol.TypeRPC || flags != protocol.RpcMethodGet || string(m.Param) != `{"item_id":20}` {
						t.Fatalf("wrong query path=%s method=%v body=%s", path, flags, m.Param)
					}
					reply := protocol.NewMessage()
					if dataChannel {
						reply.Data = []byte(tc.body)
					} else {
						reply.Param = []byte(tc.body)
					}
					return reply, nil
				}}
				c := newConfigCenterClientWithRPC("test:3001", rpc)
				raw, err := c.GetGlobalConfigContext(context.Background(), ConfigItemOrbitEnv, 4)
				c.Close()
				if (err == nil) != tc.ok {
					t.Fatalf("raw=%v err=%v", raw, err)
				}
				if tc.ok && string(raw) != string([]byte{0, 1, 2, 255}) {
					t.Fatalf("snapshot changed: %v", raw)
				}
			}
		})
	}
}

func TestRegisterRoutingContext_ValidatesAcknowledgement(t *testing.T) {
	for _, tc := range []struct {
		body string
		ok   bool
	}{
		{`{"ok":true}`, true}, {`{"ok":false}`, false}, {`{}`, false}, {`null`, false}, {`{"ok":"true"}`, false}, {`{`, false},
	} {
		t.Run(tc.body, func(t *testing.T) {
			req := RecRoutingRequest{ID: "0x90", URL: "/app/command"}
			rpc := &centerRPCStub{call: func(path string, mt protocol.MessageType, flags any, m *protocol.Message) (*protocol.Message, error) {
				var fields map[string]string
				if err := json.Unmarshal(m.Param, &fields); err != nil {
					t.Fatal(err)
				}
				if path != RecRoutingRPCPath || mt != protocol.TypeRPC || flags != protocol.RpcMethodSet || len(fields) != 2 || fields["id"] != req.ID || fields["url"] != req.URL {
					t.Fatalf("wrong registration: %s %v %s", path, flags, m.Param)
				}
				reply := protocol.NewMessage()
				reply.Param = []byte(tc.body)
				return reply, nil
			}}
			c := newConfigCenterClientWithRPC("test:3001", rpc)
			err := c.RegisterRoutingContext(context.Background(), req)
			c.Close()
			if (err == nil) != tc.ok {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestConfigCenterInterfaces_ValidateBeforeConnecting(t *testing.T) {
	rpc := &centerRPCStub{}
	c := newConfigCenterClientWithRPC("test:3001", rpc)
	for _, item := range []int{-1, ConfigItemMax} {
		if _, err := c.GetGlobalConfigContext(context.Background(), item, 4); err == nil {
			t.Fatal("accepted invalid item")
		}
	}
	if _, err := c.GetGlobalConfigContext(context.Background(), ConfigItemAll, 0); err == nil {
		t.Fatal("accepted invalid size")
	}
	for _, req := range []RecRoutingRequest{{ID: "0x90"}, {URL: "/app"}} {
		if err := c.RegisterRoutingContext(context.Background(), req); err == nil {
			t.Fatal("accepted missing route field")
		}
	}
	if rpc.connects.Load() != 0 {
		t.Fatal("invalid request connected")
	}
}
