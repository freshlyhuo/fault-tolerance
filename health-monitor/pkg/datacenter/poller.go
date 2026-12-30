package datacenter

import (
	"context"
	"flag"
	"fmt"
	"time"

	"health-monitor/pkg/business"
)

type Options struct {
	Enabled  bool
	Address  string
	Password string
	Instance string
	Interval time.Duration
	Timeout  time.Duration
	MaxAge   time.Duration
}

func RegisterFlags(fs *flag.FlagSet) *Options {
	o := &Options{}
	fs.BoolVar(&o.Enabled, "enable-data-center", false, "从数据中心RPC采集指标；启用时替代硬件PubSub采集")
	fs.StringVar(&o.Address, "data-center-addr", DefaultAddress, "数据中心VSOA TCP地址（host:port）")
	fs.StringVar(&o.Password, "data-center-password", "", "数据中心VSOA密码")
	fs.StringVar(&o.Instance, "data-center-instance", "default", "健康检测的单一数据中心实例名")
	fs.DurationVar(&o.Interval, "data-center-interval", time.Second, "数据中心最新值查询周期")
	fs.DurationVar(&o.Timeout, "data-center-timeout", 3*time.Second, "每次连接、握手及查询的总超时")
	fs.DurationVar(&o.MaxAge, "data-center-max-age", 2*time.Minute, "允许的最大源数据年龄，超过后不参与检查")
	return o
}

// Start polls immediately, then on each interval. Errors are reported and retried
// on the next tick. The returned function waits for shutdown after canceling the
// in-flight dial/handshake/RPC; callers must stop it before closing state.
func Start(ctx context.Context, o Options, dispatcher *business.Dispatcher, report func(error)) (func(), error) {
	if ctx == nil || o.Address == "" || o.Interval <= 0 || o.Timeout <= 0 {
		return nil, fmt.Errorf("data center context, address and positive interval/timeout are required")
	}
	adapter, err := NewAdapter(o.Instance, o.MaxAge, dispatcher)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	c := &Client{Address: o.Address, Password: o.Password, Timeout: o.Timeout}
	go func() {
		defer close(done)
		ticker := time.NewTicker(o.Interval)
		defer ticker.Stop()
		for {
			samples, err := c.Latest(ctx)
			if err == nil {
				_, err = adapter.Process(ctx, samples, time.Now())
			}
			if err != nil && ctx.Err() == nil && report != nil {
				report(err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() { cancel(); <-done }, nil
}
