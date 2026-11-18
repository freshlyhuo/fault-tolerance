package configrpc

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/acoinfo/vsoa/protocol"
)

type centerRPCStub struct {
	connectErr error
	call       func(string, protocol.MessageType, any, *protocol.Message) (*protocol.Message, error)
	connects   atomic.Int32
	closes     atomic.Int32
	closed     chan struct{}
	once       sync.Once
}

func (s *centerRPCStub) Connect(string, string) (string, error) {
	s.connects.Add(1)
	return "center", s.connectErr
}
func (s *centerRPCStub) Call(path string, mt protocol.MessageType, flags any, req *protocol.Message) (*protocol.Message, error) {
	return s.call(path, mt, flags, req)
}
func (s *centerRPCStub) Close() error {
	s.closes.Add(1)
	s.once.Do(func() {
		if s.closed != nil {
			close(s.closed)
		}
	})
	return nil
}

func localRequest() RecMicroServiceRequest {
	return RecMicroServiceRequest{ServerName: "fault_tolerance", ConfigID: "fault_tolerance_thresholds", Version: "V1.0", Checksum: "29B1"}
}

func TestFetchMicroServiceConfig_UsesSETAndUnwrapsCompactConfig(t *testing.T) {
	for _, dataChannel := range []bool{false, true} {
		t.Run(map[bool]string{false: "Param", true: "Data"}[dataChannel], func(t *testing.T) {
			compact := `{"module_name":"fault_tolerance/health_monitor","version":"V2.0","checksum":"1234","config_data":"{}"}`
			rpc := &centerRPCStub{call: func(path string, mt protocol.MessageType, flags any, message *protocol.Message) (*protocol.Message, error) {
				if path != "/configCenter_server/rec_microservice" || mt != protocol.TypeRPC || flags != protocol.RpcMethodSet {
					t.Fatalf("wrong RPC: path=%s type=%v flags=%v", path, mt, flags)
				}
				var fields map[string]string
				if err := json.Unmarshal(message.Param, &fields); err != nil {
					t.Fatal(err)
				}
				want := localRequest()
				if len(fields) != 2 || fields["config_id"] != want.ConfigID || fields["checksum"] != want.Checksum {
					t.Fatalf("wrong request: %s", message.Param)
				}
				response, _ := json.Marshal(RecMicroServiceResponse{CompactConfig: compact})
				reply := protocol.NewMessage()
				if dataChannel {
					reply.Data = response
				} else {
					reply.Param = response
				}
				return reply, nil
			}}
			c := newConfigCenterClientWithRPC("test:3001", rpc)
			defer c.Close()
			for i := 0; i < 2; i++ {
				got, err := c.FetchMicroServiceConfig(localRequest())
				if err != nil || string(got) != compact {
					t.Fatalf("got=%s err=%v", got, err)
				}
			}
			if rpc.connects.Load() != 1 {
				t.Fatal("healthy connection was not reused")
			}
		})
	}
}

func TestFetchMicroServiceConfig_RejectsMalformedResponses(t *testing.T) {
	for _, body := range []string{`{`, `{}`, `null`, `{"compact_config":123}`, `{"compact_config":"not-json"}`} {
		t.Run(body, func(t *testing.T) {
			rpc := &centerRPCStub{call: func(string, protocol.MessageType, any, *protocol.Message) (*protocol.Message, error) {
				m := protocol.NewMessage()
				m.Param = []byte(body)
				return m, nil
			}}
			c := newConfigCenterClientWithRPC("test:3001", rpc)
			defer c.Close()
			if _, err := c.FetchMicroServiceConfig(localRequest()); err == nil {
				t.Fatal("accepted malformed response")
			}
		})
	}
}

func TestFetchMicroServiceConfig_RequiresConfigIDAndChecksum(t *testing.T) {
	for _, req := range []RecMicroServiceRequest{{Checksum: "29B1"}, {ConfigID: "0x0F"}} {
		rpc := &centerRPCStub{}
		c := newConfigCenterClientWithRPC("test:3001", rpc)
		if _, err := c.FetchMicroServiceConfig(req); err == nil {
			t.Fatal("accepted missing field")
		}
		if rpc.connects.Load() != 0 {
			t.Fatal("connected before validating request")
		}
	}
}

func TestFetchMicroServiceConfig_Unchanged(t *testing.T) {
	for _, body := range []string{`{"compact_config":null}`, `{"compact_config":""}`} {
		rpc := &centerRPCStub{call: func(string, protocol.MessageType, any, *protocol.Message) (*protocol.Message, error) {
			m := protocol.NewMessage()
			m.Param = []byte(body)
			return m, nil
		}}
		c := newConfigCenterClientWithRPC("test:3001", rpc)
		raw, err := c.FetchMicroServiceConfig(RecMicroServiceRequest{ConfigID: "0x0F", Checksum: "29B1"})
		c.Close()
		if err != nil || raw != nil {
			t.Fatalf("raw=%s err=%v", raw, err)
		}
	}
}

func TestFetchMicroServiceConfig_RecreatesClientAfterTransportError(t *testing.T) {
	first := &centerRPCStub{call: func(string, protocol.MessageType, any, *protocol.Message) (*protocol.Message, error) {
		return nil, errors.New("disconnected")
	}}
	second := &centerRPCStub{call: func(string, protocol.MessageType, any, *protocol.Message) (*protocol.Message, error) {
		m := protocol.NewMessage()
		m.Param = []byte(`{"compact_config":"{}"}`)
		return m, nil
	}}
	c := newConfigCenterClientWithRPC("test:3001", first)
	c.newRPC = func() configCenterRPC { return second }
	defer c.Close()
	if _, err := c.FetchMicroServiceConfig(localRequest()); err == nil {
		t.Fatal("transport failure was ignored")
	}
	if _, err := c.FetchMicroServiceConfig(localRequest()); err != nil {
		t.Fatal(err)
	}
	if first.closes.Load() != 1 || second.connects.Load() != 1 {
		t.Fatal("failed client was reused")
	}
}

func TestFetchMicroServiceConfigContext_CancellationReleasesCall(t *testing.T) {
	rpc := &centerRPCStub{closed: make(chan struct{})}
	rpc.call = func(string, protocol.MessageType, any, *protocol.Message) (*protocol.Message, error) {
		<-rpc.closed
		return nil, errors.New("closed")
	}
	c := newConfigCenterClientWithRPC("test:3001", rpc)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := c.FetchMicroServiceConfigContext(ctx, localRequest()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err=%v", err)
	}
	if c.connected {
		t.Fatal("cancelled RPC connection remained active")
	}
}
