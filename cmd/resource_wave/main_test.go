package main

import (
	"bytes"
	"context"
	"io"
	"log"
	"strings"
	"testing"
	"time"
)

func defaultConfig() config {
	return config{cpuMin: 5, cpuMax: 20, memoryMin: 4, memoryMax: 12, phaseDuration: 10 * time.Second}
}

func TestRun_EmitsRunningAndPeriodicHeartbeat(t *testing.T) {
	c := defaultConfig()
	c.cpuMin, c.cpuMax = 0, 0
	c.memoryMin, c.memoryMax = 0, 0
	c.logInterval = time.Second
	ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	defer cancel()
	p := newMemoryPool(0, mapBlock, unmapBlock)
	var out bytes.Buffer
	if err := run(ctx, c, p, log.New(&out, "", 0)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "stage=running") || strings.Count(out.String(), "stage=heartbeat") < 2 {
		t.Fatalf("missing startup or recurring heartbeat: %s", out.String())
	}
}

func TestConfig_RejectsUnsafeLimits(t *testing.T) {
	for name, change := range map[string]func(*config){
		"CPU above cap":         func(c *config) { c.cpuMax = 26 },
		"negative CPU":          func(c *config) { c.cpuMin = -1 },
		"reversed CPU":          func(c *config) { c.cpuMin = 21 },
		"memory above cap":      func(c *config) { c.memoryMax = 33 },
		"negative memory":       func(c *config) { c.memoryMin = -1 },
		"reversed memory":       func(c *config) { c.memoryMin = 13 },
		"zero phase":            func(c *config) { c.phaseDuration = 0 },
		"phase too short":       func(c *config) { c.phaseDuration = time.Millisecond },
		"phase too long":        func(c *config) { c.phaseDuration = 2 * time.Hour },
		"negative duration":     func(c *config) { c.duration = -time.Second },
		"negative log interval": func(c *config) { c.logInterval = -time.Second },
		"short log interval":    func(c *config) { c.logInterval = time.Millisecond },
	} {
		t.Run(name, func(t *testing.T) {
			c := defaultConfig()
			change(&c)
			if err := c.validate(); err == nil {
				t.Fatal("unsafe configuration accepted")
			}
		})
	}
	for _, c := range []config{
		defaultConfig(),
		{phaseDuration: time.Second},
		{cpuMax: 25, memoryMax: 32, phaseDuration: time.Hour},
	} {
		if err := c.validate(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTargets_RepeatAtCycleBoundary(t *testing.T) {
	c := defaultConfig()
	wantCPU := []int{5, 10, 15, 20, 15, 10, 5}
	wantMemory := []int{4, 6, 9, 12, 9, 6, 4}
	for i := range wantCPU {
		phase, cpu, memory := c.targets(time.Duration(i) * 10 * time.Second)
		if phase != i%6 || cpu != wantCPU[i] || memory != wantMemory[i] {
			t.Fatalf("phase %d: got (%d, %d, %d)", i, phase, cpu, memory)
		}
	}
	phase, _, _ := c.targets(60*time.Second - time.Nanosecond)
	if phase != 5 {
		t.Fatalf("last phase ends too early: %d", phase)
	}
}

func TestRun_CancelReleasesMemoryPromptly(t *testing.T) {
	allocated, released := 0, 0
	p := newMemoryPool(12, func() ([]byte, error) {
		allocated++
		return []byte{1}, nil
	}, func([]byte) error {
		released++
		return nil
	})
	c := defaultConfig()
	c.cpuMin, c.cpuMax = 0, 0
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	timer := time.AfterFunc(25*time.Millisecond, cancel)
	defer timer.Stop()
	start := time.Now()
	if err := run(ctx, c, p, log.New(io.Discard, "", 0)); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > time.Second {
		t.Fatal("shutdown did not interrupt the sleep")
	}
	if allocated == 0 || released != allocated || len(p.blocks) != 0 {
		t.Fatalf("allocated=%d released=%d retained=%d", allocated, released, len(p.blocks))
	}
}
