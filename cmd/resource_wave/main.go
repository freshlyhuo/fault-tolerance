// resource_wave generates a bounded, repeating load for SylixOS ECS containers.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"syscall"
	"time"
)

const (
	mib           = 1024 * 1024
	maxMemoryMiB  = 32
	cpuWindow     = 100 * time.Millisecond
	goMemoryLimit = 32 * mib
)

type config struct {
	cpuMin, cpuMax       int
	memoryMin, memoryMax int
	phaseDuration        time.Duration
	duration             time.Duration
	logPhases            bool
	logInterval          time.Duration
}

var buildID = "development"

func (c config) validate() error {
	if c.cpuMin < 0 || c.cpuMax > 25 || c.cpuMin > c.cpuMax {
		return errors.New("CPU must satisfy 0 <= cpu-min <= cpu-max <= 25 (percent of one core)")
	}
	if c.memoryMin < 0 || c.memoryMax > maxMemoryMiB || c.memoryMin > c.memoryMax {
		return errors.New("memory must satisfy 0 <= memory-min-mib <= memory-max-mib <= 32")
	}
	if c.phaseDuration < time.Second || c.phaseDuration > time.Hour {
		return errors.New("phase-duration must be between 1s and 1h")
	}
	if c.duration < 0 {
		return errors.New("duration must be nonnegative (0 means run forever)")
	}
	if c.logInterval < 0 || (c.logInterval > 0 && c.logInterval < time.Second) || c.logInterval > time.Hour {
		return errors.New("log-interval must be 0 (disabled) or between 1s and 1h")
	}
	return nil
}

// Six phases form a triangle, with a full cycle of 6 * phaseDuration.
func (c config) targets(elapsed time.Duration) (phase, cpu, memory int) {
	phase = int((elapsed / c.phaseDuration) % 6)
	level := [...]int{0, 1, 2, 3, 2, 1}[phase]
	cpu = c.cpuMin + (c.cpuMax-c.cpuMin)*level/3
	memory = c.memoryMin + (c.memoryMax-c.memoryMin)*level/3
	return
}

// A sink keeps the arithmetic observable without allocating during busy work.
var cpuSink uint64 = 1

func busyUntil(ctx context.Context, deadline time.Time) {
	x := cpuSink
	for time.Now().Before(deadline) && ctx.Err() == nil {
		for i := 0; i < 256; i++ {
			x ^= x << 13
			x ^= x >> 7
			x ^= x << 17
		}
	}
	cpuSink = x
}

// run uses one load loop. Memory work and logging count against the busy
// allowance; every window still has a mandatory sleep, even after an overrun.
func run(ctx context.Context, c config, memory *memoryPool, logger *log.Logger) error {
	start := time.Now()
	lastPhase := -1
	nextLog := start
	timer := time.NewTimer(time.Hour)
	if !timer.Stop() {
		<-timer.C
	}
	defer timer.Stop()
	defer memory.close()
	logger.Printf("stage=running cpu=%d..%d%% of one core memory=%d..%d MiB cycle=%s GOMAXPROCS=1; load memory excludes Go runtime",
		c.cpuMin, c.cpuMax, c.memoryMin, c.memoryMax, 6*c.phaseDuration)
	for ctx.Err() == nil {
		windowStart := time.Now()
		phase, cpu, target := c.targets(windowStart.Sub(start))
		if err := memory.step(target); err != nil {
			logger.Printf("stage=memory_degraded error=%q ceiling_mib=%d; using minimum CPU", err, memory.ceiling)
		}
		if memory.degraded {
			cpu = c.cpuMin
		}
		heartbeat := c.logInterval > 0 && !windowStart.Before(nextLog)
		if heartbeat || (c.logPhases && phase != lastPhase) {
			logger.Printf("stage=heartbeat elapsed=%s phase=%d cpu_target=%d%% load_memory_mib=%d target_mib=%d ceiling_mib=%d degraded=%t",
				windowStart.Sub(start).Round(time.Millisecond), phase, cpu, len(memory.blocks), min(target, memory.ceiling), memory.ceiling, memory.degraded)
			if heartbeat {
				nextLog = windowStart.Add(c.logInterval)
			}
		}
		lastPhase = phase
		busyBudget := cpuWindow * time.Duration(cpu) / 100
		busyUntil(ctx, windowStart.Add(busyBudget))
		// No catch-up bursts when the board is busy or the clock/timer is coarse.
		sleep := max(time.Until(windowStart.Add(cpuWindow)), cpuWindow-busyBudget)
		timer.Reset(sleep)
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
		}
	}
	return nil
}

func main() {
	// Match fault_repair_microservice: diagnostics go to stderr immediately.
	log.SetPrefix("[data_center] ")
	log.SetFlags(log.LstdFlags | log.LUTC)
	log.Printf("startup stage=main build=%s pid=%d go=%s", buildID, os.Getpid(), runtime.Version())
	c := config{}
	logPath := flag.String("log-file", "/var/log/data_center.log", "bounded log file; empty disables file logging")
	flag.IntVar(&c.cpuMin, "cpu-min", 5, "minimum duty percent of ONE core (0..25)")
	flag.IntVar(&c.cpuMax, "cpu-max", 20, "maximum duty percent of ONE core (0..25)")
	flag.IntVar(&c.memoryMin, "memory-min-mib", 4, "minimum extra mapped memory in MiB")
	flag.IntVar(&c.memoryMax, "memory-max-mib", 12, "maximum extra mapped memory in MiB (hard cap 32)")
	flag.DurationVar(&c.phaseDuration, "phase-duration", 10*time.Second, "each of six phases (1s..1h)")
	flag.DurationVar(&c.duration, "duration", 0, "stop after this duration; 0 runs forever")
	flag.BoolVar(&c.logPhases, "log-phases", false, "log each phase; disabled for bounded default log volume")
	flag.DurationVar(&c.logInterval, "log-interval", 5*time.Second, "heartbeat interval (1s..1h); 0 disables heartbeats")
	flag.Parse()
	if err := c.validate(); err != nil || flag.NArg() != 0 {
		if err == nil {
			err = errors.New("unexpected positional arguments")
		}
		log.Printf("startup stage=parameters error=%q", err)
		os.Exit(2)
	}
	diagnostics, err := newDiagnosticLog(*logPath, maxLogBytes, os.Stderr)
	if err != nil {
		log.Printf("startup stage=log_init path=%q error=%q; continuing with console logs", *logPath, err)
	} else {
		defer diagnostics.Close()
		log.SetOutput(diagnostics)
	}
	log.Printf("startup stage=log_ready build=%s file=%q file_enabled=%t max_bytes=%d backups=1", buildID, *logPath, diagnostics != nil && *logPath != "", maxLogBytes)
	runtime.GOMAXPROCS(1)
	// This is a soft limit for Go-managed memory, separate from mmap memory.
	debug.SetMemoryLimit(goMemoryLimit)
	log.Printf("startup stage=runtime_ready GOMAXPROCS=1 go_memory_soft_limit_mib=32")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if c.duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.duration)
		defer cancel()
	}
	memory := newMemoryPool(c.memoryMax, mapBlock, unmapBlock)
	if err := run(ctx, c, memory, log.Default()); err != nil {
		log.Printf("stage=failed error=%q", err)
		os.Exit(1)
	}
	log.Printf("stage=stopped reason=%q; load mappings released", ctx.Err())
}
