package datacenter

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/acoinfo/vsoa/protocol"
	"health-monitor/pkg/business"
	"health-monitor/pkg/state"
)

func wireServer(t *testing.T, reply func() []byte) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			func() {
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(time.Second))
				reader := bufio.NewReader(conn)
				for step := 0; step < 2; step++ {
					req := protocol.NewMessage()
					if err := req.Decode(reader); err != nil {
						return
					}
					res := req.CloneHeader()
					if step == 0 {
						if req.MessageType() != protocol.TypeServInfo {
							t.Error("missing service info handshake")
							return
						}
						(protocol.ServInfoResParam{Info: "data_center_server"}).NewGoodMessage(protocol.ServInfoResAsString, res, 1)
					} else {
						if string(req.URL) != LatestPath || req.MessageType() != protocol.TypeRPC || req.MessageRpcMethod() != protocol.RpcMethodGet || len(req.Data) != 0 {
							t.Error("incorrect latest RPC path/method/payload channel")
							return
						}
						var request map[string]int
						if json.Unmarshal(req.Param, &request) != nil || request["limit"] != LatestLimit {
							t.Error("incorrect query limit")
							return
						}
						res.SetReply(true)
						res.Param = reply()
					}
					raw, err := res.Encode(protocol.ChannelNormal)
					if err != nil {
						t.Error(err)
						return
					}
					if _, err := conn.Write(raw); err != nil {
						return
					}
				}
			}()
		}
	}()
	t.Cleanup(func() { _ = listener.Close(); <-done })
	return listener.Addr().String()
}

func TestClient_LatestVSOAContract(t *testing.T) {
	address := wireServer(t, func() []byte {
		return []byte(`{"result":0,"count":1,"items":[{"metric_key":"power.TMEZD01095cjb_BatteryVoltage","instance":"default","source_ts_ms":1762531200001,"receive_ts_ms":1762531200123,"value_type":2,"value":24,"quality":0}]}`)
	})
	c := &Client{Address: address, Timeout: time.Second}
	items, err := c.Latest(context.Background())
	if err != nil || len(items) != 1 || items[0].SourceTSMS != 1762531200001 || string(items[0].Value) != "24" {
		t.Fatalf("items=%+v err=%v", items, err)
	}
}

func TestDecodeLatest_RejectsFailuresAndIncompleteSnapshots(t *testing.T) {
	for _, raw := range []string{
		`null`, `{}`, `{"result":-1,"error":"database unavailable"}`,
		`{"result":0,"count":1,"items":[]}`, `{"result":0,"count":0,"items":null}`,
		`{"result":0,"items":[]}`, `{"result":0,"count":0}`, `invalid`,
	} {
		if _, err := decodeLatest([]byte(raw)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	if items, err := decodeLatest([]byte(`{"result":0,"count":0,"items":[]}`)); err != nil || len(items) != 0 {
		t.Fatalf("empty valid response rejected: %v", err)
	}
	raw, _ := json.Marshal(struct {
		Result int      `json:"result"`
		Count  int      `json:"count"`
		Items  []Sample `json:"items"`
	}{0, LatestLimit, make([]Sample, LatestLimit)})
	if _, err := decodeLatest(raw); err == nil {
		t.Fatal("possibly truncated query accepted")
	}
}

func TestClient_TimeoutIncludesHandshakeAndCancellation(t *testing.T) {
	for _, cancelEarly := range []bool{false, true} {
		t.Run(map[bool]string{false: "timeout", true: "cancel"}[cancelEarly], func(t *testing.T) {
			listener, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			accepted := make(chan net.Conn, 1)
			go func() {
				conn, err := listener.Accept()
				if err == nil {
					accepted <- conn
				}
			}()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			c := &Client{Address: listener.Addr().String(), Timeout: 100 * time.Millisecond}
			result := make(chan error, 1)
			go func() { _, err := c.Latest(ctx); result <- err }()
			var conn net.Conn
			select {
			case conn = <-accepted:
			case <-time.After(time.Second):
				t.Fatal("client did not connect")
			}
			defer conn.Close()
			if cancelEarly {
				cancel()
			}
			select {
			case err := <-result:
				if err == nil {
					t.Fatal("expected canceled/timed out handshake")
				}
			case <-time.After(time.Second):
				t.Fatal("handshake blocked beyond timeout/cancellation")
			}
		})
	}
}

func TestPoller_RetriesAndStopsBeforeStateCloses(t *testing.T) {
	var calls atomic.Int32
	address := wireServer(t, func() []byte {
		if calls.Add(1) == 1 {
			return []byte(`{"result":-1,"error":"temporary"}`)
		}
		raw, _ := json.Marshal(map[string]interface{}{"result": 0, "count": 1, "items": []Sample{sample("power.BatteryVoltage", 2, "24.0", time.Now().UnixMilli())}})
		return raw
	})
	sm, err := state.NewStateManager()
	if err != nil {
		t.Fatal(err)
	}
	defer sm.Close()
	errors := make(chan error, 10)
	stop, err := Start(context.Background(), Options{Address: address, Instance: "default", Interval: 10 * time.Millisecond, Timeout: time.Second, MaxAge: time.Minute}, business.NewDispatcher(sm), func(err error) { errors <- err })
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	select {
	case <-errors:
	case <-time.After(time.Second):
		t.Fatal("RPC failure not reported")
	}
	deadline := time.Now().Add(time.Second)
	for len(sm.QueryHistory("power", time.Minute)) == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	stop()
	if len(sm.QueryHistory("power", time.Minute)) == 0 || calls.Load() < 2 {
		t.Fatal("failed to reconnect and dispatch after temporary failure")
	}
	count := calls.Load()
	time.Sleep(30 * time.Millisecond)
	if calls.Load() != count {
		t.Fatal("poller still running after stop")
	}
}

func TestClient_CancellationDuringRPC(t *testing.T) {
	requested := make(chan struct{})
	release := make(chan struct{})
	address := wireServer(t, func() []byte {
		close(requested)
		<-release
		return []byte(`{"result":0,"count":0,"items":[]}`)
	})
	defer close(release)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	c := &Client{Address: address, Timeout: time.Second}
	result := make(chan error, 1)
	go func() { _, err := c.Latest(ctx); result <- err }()
	select {
	case <-requested:
	case <-time.After(time.Second):
		t.Fatal("client did not send RPC")
	}
	cancel()
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("expected canceled RPC")
		}
	case <-time.After(time.Second):
		t.Fatal("RPC did not stop after cancellation")
	}
}
