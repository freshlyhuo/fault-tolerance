// Package configsub receives dynamic service configuration from the VSOA bus.
package configsub

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/acoinfo/vsoa/client"
	"github.com/acoinfo/vsoa/protocol"
)

const DefaultServiceName = "fault_tolerance"

const (
	HealthMonitorServiceName  = "fault_tolerance_health_monitor"
	FaultDiagnosisServiceName = "fault_tolerance_fault_diagnosis"
	FaultRecoveryServiceName  = "fault_tolerance_fault_recovery"
)

var errSyncInterrupted = errors.New("configuration publication arrived during RPC synchronization")

type SyncFunc func(context.Context, func([]byte) error) error

type Options struct {
	Address              string
	Password             string
	ServiceName          string
	HealthServiceName    string
	DiagnosisServiceName string
	RecoveryServiceName  string
	RetryDelay           time.Duration
	SyncOnConnect        bool
	SyncAddress          string
	SyncTimeout          time.Duration
	ThresholdConfigID    string
	FaultTreeConfigID    string
	RecoveryPlanConfigID string
}

// RegisterFlags leaves subscription disabled until the configuration center's
// address is supplied. It is independent of the local configuration RPC port.
func RegisterFlags(fs *flag.FlagSet) *Options {
	o := &Options{}
	fs.StringVar(&o.Address, "config-center-addr", "", "配置中心VSOA发布服务地址，空值不启用配置订阅")
	fs.StringVar(&o.Password, "config-center-password", "", "配置中心VSOA发布服务密码")
	fs.StringVar(&o.ServiceName, "config-service-name", "", "统一覆盖配置订阅服务名，空值按三个模块分别订阅")
	fs.StringVar(&o.HealthServiceName, "health-config-service-name", HealthMonitorServiceName, "阈值配置订阅的service_name")
	fs.StringVar(&o.DiagnosisServiceName, "diagnosis-config-service-name", FaultDiagnosisServiceName, "故障树配置订阅的service_name")
	fs.StringVar(&o.RecoveryServiceName, "recovery-config-service-name", FaultRecoveryServiceName, "修复策略配置订阅的service_name")
	fs.DurationVar(&o.RetryDelay, "config-retry-delay", 3*time.Second, "配置订阅连接失败或断开后的重试间隔")
	fs.BoolVar(&o.SyncOnConnect, "config-sync", true, "启动及重连订阅成功后通过RPC补同步配置")
	fs.StringVar(&o.SyncAddress, "config-center-rpc-addr", "", "配置中心RPC地址，空值复用config-center-addr")
	fs.DurationVar(&o.SyncTimeout, "config-sync-timeout", 5*time.Second, "每个配置拉取RPC的超时时间")
	fs.StringVar(&o.ThresholdConfigID, "threshold-config-id", "0x0F", "配置中心的阈值config_id")
	fs.StringVar(&o.FaultTreeConfigID, "fault-tree-config-id", "0x10", "配置中心的故障树config_id")
	fs.StringVar(&o.RecoveryPlanConfigID, "recovery-plan-config-id", "0x11", "配置中心的修复策略config_id")
	return o
}

func ServiceTopic(serviceName string) (string, error) {
	switch serviceName {
	case HealthMonitorServiceName:
		return "/configCenter/server/fault_tolerance/health_monitor", nil
	case FaultDiagnosisServiceName:
		return "/configCenter/server/fault_tolerance/fault_diagnosis", nil
	case FaultRecoveryServiceName:
		return "/configCenter/server/fault_tolerance/fault_recovery", nil
	}

	if serviceName == "" {
		serviceName = DefaultServiceName
	}
	for _, c := range serviceName {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return "", fmt.Errorf("invalid service_name %q: use letters, digits, '_' or '-'", serviceName)
		}
	}
	return "/configCenter/service/" + serviceName, nil
}

type connection interface {
	Connect(string, string) (string, error)
	Subscribe(string, func(*protocol.Message)) error
	IsShutdown() bool
	Close() error
}

type Subscriber struct {
	options      Options
	topic        string
	handle       func([]byte) error
	newConn      func() connection
	logf         func(string, ...any)
	syncConfig   SyncFunc
	publications atomic.Uint64
	enqueueMu    sync.Mutex
}

type updateJob struct {
	payload []byte
	sync    *syncJob
}

type syncJob struct {
	ctx        context.Context
	ready      chan error
	done       chan error
	generation uint64
}

func NewSubscriber(o Options, handle func([]byte) error) (*Subscriber, error) {
	if strings.TrimSpace(o.Address) == "" {
		return nil, errors.New("config center address is empty")
	}
	if o.RetryDelay <= 0 {
		return nil, errors.New("config retry delay must be positive")
	}
	if handle == nil {
		return nil, errors.New("config update handler is nil")
	}
	topic, err := ServiceTopic(o.ServiceName)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(topic, "/") || strings.ContainsAny(topic, "*? \t\r\n") {
		return nil, fmt.Errorf("invalid configuration topic %q", topic)
	}
	s := &Subscriber{options: o, topic: topic, handle: handle, logf: log.Printf}
	s.newConn = func() connection {
		return client.NewClient(client.Option{Password: o.Password, ConnectTimeout: 3 * time.Second})
	}
	return s, nil
}

// Start enables background subscription when Address is configured. Invalid
// options fail immediately; an unavailable publisher is retried in the background.
func (o Options) Start(ctx context.Context, handle func([]byte) error, synchronize ...SyncFunc) error {
	if o.Address == "" {
		return nil
	}
	if ctx == nil {
		return errors.New("config subscription context is nil")
	}
	s, err := NewSubscriber(o, handle)
	if err != nil {
		return err
	}
	if len(synchronize) > 1 {
		return errors.New("only one configuration synchronizer may be registered")
	}
	if len(synchronize) == 1 {
		s.syncConfig = synchronize[0]
	}
	if s.syncConfig != nil && o.SyncTimeout <= 0 {
		return errors.New("config-sync-timeout must be positive")
	}
	go func() { _ = s.Run(ctx) }()
	return nil
}

// Run reconnects and resubscribes with a fresh client after each disconnect.
// Configuration updates are copied and applied serially outside the SDK's
// receive callback. Backpressure preserves updates instead of dropping them.
func (s *Subscriber) Run(ctx context.Context) error {
	if ctx == nil {
		return errors.New("config subscription context is nil")
	}
	ctx, cancel := context.WithCancel(ctx)
	updates := make(chan updateJob, 64)
	var worker sync.WaitGroup
	worker.Add(1)
	go func() {
		defer worker.Done()
		for {
			select {
			case <-ctx.Done():
				return
			case job := <-updates:
				if ctx.Err() != nil {
					return
				}
				if job.sync != nil {
					s.runSync(ctx, job.sync)
					continue
				}
				if err := s.handle(job.payload); err != nil {
					s.logf("[配置订阅] 更新失败 topic=%s: %v", s.topic, err)
				}
			}
		}
	}()
	defer func() { cancel(); worker.Wait() }()

	for ctx.Err() == nil {
		if err := s.session(ctx, updates); err != nil && ctx.Err() == nil {
			s.logf("[配置订阅] %v；%s后重试", err, s.options.RetryDelay)
		}
		timer := time.NewTimer(s.options.RetryDelay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
	return nil
}

func (s *Subscriber) runSync(ctx context.Context, job *syncJob) {
	select {
	case <-ctx.Done():
		return
	case err := <-job.ready:
		if err != nil {
			job.done <- err
			return
		}
	}
	err := s.syncConfig(job.ctx, func(payload []byte) error {
		if s.publications.Load() != job.generation {
			return errSyncInterrupted
		}
		if err := job.ctx.Err(); err != nil {
			return err
		}
		return s.handle(payload)
	})
	job.done <- err
}

func (s *Subscriber) session(ctx context.Context, updates chan<- updateJob) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	c := s.newConn()
	defer c.Close()
	if _, err := c.Connect("vsoa", s.options.Address); err != nil {
		return fmt.Errorf("connect config center %s: %w", s.options.Address, err)
	}
	// The SDK's Subscribe call waits for an acknowledgement. Closing an already
	// connected client releases that wait if shutdown happens during subscription.
	stopClose := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stopClose()
	if ctx.Err() != nil {
		return nil
	}
	var job *syncJob
	if s.syncConfig != nil {
		s.enqueueMu.Lock()
		job = &syncJob{ctx: ctx, ready: make(chan error, 1), done: make(chan error, 1), generation: s.publications.Load()}
		select {
		case updates <- updateJob{sync: job}:
		case <-ctx.Done():
			s.enqueueMu.Unlock()
			return nil
		}
		s.enqueueMu.Unlock()
	}
	err := c.Subscribe(s.topic, func(m *protocol.Message) {
		if m == nil || string(m.URL) != s.topic {
			return
		}
		raw := m.Param
		if len(raw) == 0 {
			raw = m.Data
		}
		payload := append([]byte(nil), raw...)
		s.enqueueMu.Lock()
		defer s.enqueueMu.Unlock()
		if ctx.Err() != nil {
			return
		}
		s.publications.Add(1)
		select {
		case updates <- updateJob{payload: payload}:
		case <-ctx.Done():
		}
	})
	if job != nil {
		job.ready <- err
	}
	if err != nil {
		return fmt.Errorf("subscribe %s: %w", s.topic, err)
	}
	s.logf("[配置订阅] 已连接 %s topic=%s", s.options.Address, s.topic)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	var synced <-chan error
	if job != nil {
		synced = job.done
	}
	for {
		select {
		case err := <-synced:
			synced = nil
			if errors.Is(err, errSyncInterrupted) {
				// Apply queued publications first, then fetch again without tearing
				// down a healthy subscription or overwriting a received update.
				s.enqueueMu.Lock()
				job = &syncJob{ctx: ctx, ready: make(chan error, 1), done: make(chan error, 1), generation: s.publications.Load()}
				job.ready <- nil
				select {
				case updates <- updateJob{sync: job}:
					synced = job.done
				case <-ctx.Done():
					s.enqueueMu.Unlock()
					return nil
				}
				s.enqueueMu.Unlock()
				continue
			}
			if err != nil {
				return fmt.Errorf("synchronize configurations: %w", err)
			}
			s.logf("[配置订阅] RPC补同步完成 topic=%s", s.topic)
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if c.IsShutdown() {
				return errors.New("config center connection closed")
			}
		}
	}
}
