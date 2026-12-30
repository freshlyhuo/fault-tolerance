package configsub

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/acoinfo/vsoa/protocol"
)

type fakeConnection struct {
	connectErr error
	subscribe  func(string, func(*protocol.Message)) error
	shutdown   atomic.Bool
	closed     atomic.Bool
	closeOnce  sync.Once
	closeFn    func()
}

func (f *fakeConnection) Connect(string, string) (string, error) { return "test", f.connectErr }
func (f *fakeConnection) Subscribe(topic string, handler func(*protocol.Message)) error {
	return f.subscribe(topic, handler)
}
func (f *fakeConnection) IsShutdown() bool { return f.shutdown.Load() }
func (f *fakeConnection) Close() error {
	f.closed.Store(true)
	f.closeOnce.Do(func() {
		if f.closeFn != nil {
			f.closeFn()
		}
	})
	return nil
}

func TestSubscriber_CancelReleasesPendingSubscription(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started, closed := make(chan struct{}), make(chan struct{})
	f := &fakeConnection{closeFn: func() { close(closed) }}
	f.subscribe = func(string, func(*protocol.Message)) error {
		close(started)
		<-closed
		return errors.New("connection closed")
	}
	s, err := NewSubscriber(Options{Address: "test:3001", RetryDelay: time.Millisecond}, func([]byte) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	s.newConn = func() connection { return f }
	s.logf = func(string, ...any) {}
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("subscription did not start")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cancellation did not release pending subscription")
	}
}

func TestServiceTopic_UsesOneServicePath(t *testing.T) {
	for _, name := range []string{"", "fault_tolerance", "service-2"} {
		topic, err := ServiceTopic(name)
		if err != nil || !strings.HasPrefix(topic, "/configCenter/service/") {
			t.Fatalf("name=%q topic=%q err=%v", name, topic, err)
		}
	}
	for _, name := range []string{"*", "a/b", "../global", "name ", "a?b"} {
		if _, err := ServiceTopic(name); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
}

func TestSubscriber_RetriesAndResubscribesWithoutDroppingOrderedUpdates(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var got []string
	s, err := NewSubscriber(Options{Address: "test:3001", RetryDelay: time.Millisecond}, func(raw []byte) error {
		got = append(got, string(raw))
		if len(got) == 3 {
			cancel()
		}
		if string(raw) == "bad" {
			return errors.New("invalid configuration")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	s.logf = func(string, ...any) {}
	fail := &fakeConnection{connectErr: errors.New("offline")}
	first := &fakeConnection{}
	first.subscribe = func(topic string, handler func(*protocol.Message)) error {
		if topic != "/configCenter/service/fault_tolerance" {
			t.Errorf("topic=%s", topic)
		}
		m := protocol.NewMessage()
		m.URL, m.Param = []byte(topic), []byte("bad")
		handler(m)
		copy(m.Param, "xxx") // The SDK may reuse message storage after callback.
		m.Param, m.Data = nil, []byte("good")
		handler(m)
		m.URL = []byte(topic + "/other")
		handler(m) // Ignore publications outside the exact service topic.
		first.shutdown.Store(true)
		return nil
	}
	second := &fakeConnection{subscribe: func(topic string, handler func(*protocol.Message)) error {
		m := protocol.NewMessage()
		m.URL, m.Param = []byte(topic), []byte("after-reconnect")
		handler(m)
		return nil
	}}
	connections := []*fakeConnection{fail, first, second}
	var attempts int
	s.newConn = func() connection { c := connections[attempts]; attempts++; return c }
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("subscriber failed to reconnect or stop")
	}
	if strings.Join(got, ",") != "bad,good,after-reconnect" {
		t.Fatalf("updates=%v", got)
	}
	for _, c := range connections {
		if !c.closed.Load() {
			t.Fatal("connection leaked")
		}
	}
}

func TestSubscriber_SynchronizesAfterSubscriptionOnEveryConnection(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var applied []string
	s, err := NewSubscriber(Options{Address: "test:3001", RetryDelay: time.Millisecond}, func(raw []byte) error { applied = append(applied, string(raw)); return nil })
	if err != nil {
		t.Fatal(err)
	}
	s.logf = func(string, ...any) {}
	connections := []*fakeConnection{{}, {}}
	var subscribed atomic.Int32
	for _, c := range connections {
		c.subscribe = func(string, func(*protocol.Message)) error { subscribed.Add(1); return nil }
	}
	attempt := 0
	s.newConn = func() connection { c := connections[attempt]; attempt++; return c }
	syncs := 0
	s.syncConfig = func(ctx context.Context, apply func([]byte) error) error {
		syncs++
		if int(subscribed.Load()) != syncs {
			return errors.New("RPC started before subscription")
		}
		if err := apply([]byte("snapshot")); err != nil {
			return err
		}
		if syncs == 1 {
			connections[0].shutdown.Store(true)
		} else {
			cancel()
		}
		return nil
	}
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("synchronization failed to complete")
	}
	if syncs != 2 || len(applied) != 2 {
		t.Fatalf("syncs=%d applied=%v", syncs, applied)
	}
}

func TestSubscriber_PublicationDuringPullIsAppliedBeforeFreshPull(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var applied []string
	s, err := NewSubscriber(Options{Address: "test:3001", RetryDelay: time.Millisecond}, func(raw []byte) error { applied = append(applied, string(raw)); return nil })
	if err != nil {
		t.Fatal(err)
	}
	s.logf = func(string, ...any) {}
	var publish func(*protocol.Message)
	f := &fakeConnection{subscribe: func(_ string, handler func(*protocol.Message)) error { publish = handler; return nil }}
	connects := 0
	s.newConn = func() connection { connects++; return f }
	syncs := 0
	s.syncConfig = func(ctx context.Context, apply func([]byte) error) error {
		syncs++
		if syncs == 1 {
			m := protocol.NewMessage()
			m.URL = []byte(s.topic)
			m.Param = []byte("publication-new")
			publish(m)
			return apply([]byte("snapshot-stale"))
		}
		if err := apply([]byte("snapshot-latest")); err != nil {
			return err
		}
		cancel()
		return nil
	}
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("fresh synchronization did not complete")
	}
	if connects != 1 || syncs != 2 || strings.Join(applied, ",") != "publication-new,snapshot-latest" {
		t.Fatalf("connects=%d syncs=%d applied=%v", connects, syncs, applied)
	}
}
