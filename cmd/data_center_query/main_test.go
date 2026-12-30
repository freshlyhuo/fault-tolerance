package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/acoinfo/vsoa/protocol"
	"health-monitor/pkg/datacenter"
)

func TestQuery_FilteredLatest(t *testing.T) {
	const key = "power.TMEZD01095cjb_BatteryVoltage"
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	c := datacenter.Client{Address: listener.Addr().String(), Timeout: 3 * time.Second}
	var out bytes.Buffer
	done := make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { done <- query(ctx, &c, key, "default", &out) }()
	listener.(*net.TCPListener).SetDeadline(time.Now().Add(3 * time.Second))
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	reader := bufio.NewReader(conn)
	for step := 0; step < 2; step++ {
		req := protocol.NewMessage()
		if err := req.Decode(reader); err != nil {
			t.Fatal(err)
		}
		reply := req.CloneHeader()
		if step == 0 {
			(protocol.ServInfoResParam{Info: "data_center_server"}).NewGoodMessage(protocol.ServInfoResAsString, reply, 1)
		} else {
			var params map[string]any
			if string(req.URL) != "/dc/query/latest" || req.MessageRpcMethod() != protocol.RpcMethodGet || json.Unmarshal(req.Param, &params) != nil || params["metric_key"] != key || params["instance"] != "default" || params["limit"] != float64(1000) {
				t.Fatalf("unexpected query %s %s", req.URL, req.Param)
			}
			reply.SetReply(true)
			reply.Param = []byte(`{"result":0,"count":1,"items":[{"metric_key":"power.TMEZD01095cjb_BatteryVoltage","instance":"default","source":"eps","source_ts_ms":123,"receive_ts_ms":456,"value_type":2,"value":24.50,"quality":3}]}`)
		}
		raw, err := reply.Encode(protocol.ChannelNormal)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Write(raw); err != nil {
			t.Fatal(err)
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var result struct {
		Count int
		Items []datacenter.Sample
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil || result.Count != 1 || len(result.Items) != 1 {
		t.Fatal(out.String(), err)
	}
	item := result.Items[0]
	if item.MetricKey != key || item.Source != "eps" || item.Instance != "default" || item.SourceTSMS != 123 || item.ReceiveTSMS != 456 || item.Quality != 3 || item.ValueType != 2 || string(item.Value) != "24.50" {
		t.Fatal(out.String())
	}
}

func TestQuery_RejectsInstanceWithoutKey(t *testing.T) {
	var out bytes.Buffer
	err := query(context.Background(), &datacenter.Client{}, "", "default", &out)
	if err == nil || !strings.Contains(err.Error(), "metric_key") || out.Len() != 0 {
		t.Fatalf("error=%v output=%s", err, out.String())
	}
}
