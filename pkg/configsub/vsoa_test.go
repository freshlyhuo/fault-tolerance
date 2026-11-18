package configsub

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/acoinfo/vsoa/protocol"
)

// Exercise the real SDK against a small wire-protocol publisher. The readiness
// signal ensures publication starts after Subscribe has installed its callback.
func TestSubscriber_VSOAHandshakePublishAndReconnect(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ready := make(chan struct{}, 2)
	got := make(chan string, 2)
	s, err := NewSubscriber(Options{Address: listener.Addr().String(), Password: "secret", RetryDelay: time.Millisecond}, func(payload []byte) error {
		got <- string(payload)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	s.logf = func(format string, args ...any) {
		if strings.Contains(fmt.Sprintf(format, args...), "已连接") {
			ready <- struct{}{}
		}
	}
	serverDone := make(chan error, 1)
	go func() {
		for i := 0; i < 2; i++ {
			conn, err := listener.Accept()
			if err != nil {
				serverDone <- err
				return
			}
			_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
			err = servePublication(conn, ready, i)
			_ = conn.Close()
			if err != nil {
				serverDone <- err
				return
			}
		}
		serverDone <- nil
	}()
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	for _, want := range []string{`{"config":"param"}`, `{"config":"data"}`} {
		select {
		case value := <-got:
			if value != want {
				t.Fatalf("payload=%q want=%q", value, want)
			}
		case <-ctx.Done():
			t.Fatal("publication not received")
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("subscriber did not stop")
	}
	if err := <-serverDone; err != nil {
		t.Fatal(err)
	}
}

func servePublication(conn net.Conn, ready <-chan struct{}, index int) error {
	r := bufio.NewReader(conn)
	for step := 0; step < 2; step++ {
		req := protocol.NewMessage()
		if err := req.Decode(r); err != nil {
			return err
		}
		res := req.CloneHeader()
		if step == 0 {
			if req.MessageType() != protocol.TypeServInfo || !strings.Contains(string(req.Param), `"secret"`) {
				return fmt.Errorf("invalid handshake: %s", req.Param)
			}
			(protocol.ServInfoResParam{Info: "config-center"}).NewGoodMessage(protocol.ServInfoResAsString, res, 1)
		} else {
			if req.MessageType() != protocol.TypeSubscribe || string(req.URL) != "/configCenter/service/fault_tolerance" {
				return fmt.Errorf("invalid subscription: %s", req.URL)
			}
			res.SetReply(true)
			res.SetStatusType(protocol.StatusSuccess)
		}
		raw, err := res.Encode(protocol.ChannelNormal)
		if err != nil {
			return err
		}
		if _, err := conn.Write(raw); err != nil {
			return err
		}
	}
	select {
	case <-ready:
	case <-time.After(time.Second):
		return fmt.Errorf("subscription never became ready")
	}
	m := protocol.NewMessage()
	m.SetMessageType(protocol.TypePublish)
	m.URL = []byte("/configCenter/service/fault_tolerance")
	// The subscriber transports JSON bytes without interpreting the envelope.
	if index == 0 {
		m.Param = []byte(`{"config":"param"}`)
	} else {
		m.Data = []byte(`{"config":"data"}`)
	}
	raw, err := m.Encode(protocol.ChannelNormal)
	if err != nil {
		return err
	}
	_, err = conn.Write(raw)
	return err
}
