package main

import (
	"errors"
	"testing"
)

func TestMemoryPool_RepeatedCyclesStayBounded(t *testing.T) {
	active, peak, allocations := 0, 0, 0
	p := newMemoryPool(12, func() ([]byte, error) {
		active++
		allocations++
		peak = max(peak, active)
		return []byte{1}, nil
	}, func([]byte) error {
		active--
		return nil
	})
	for cycle := 0; cycle < 1000; cycle++ {
		for _, target := range []int{4, 6, 9, 12, 9, 6, 4} {
			for range 12 {
				before := len(p.blocks)
				if err := p.step(target); err != nil {
					t.Fatal(err)
				}
				delta := len(p.blocks) - before
				if delta < -1 || delta > 1 || active != len(p.blocks) {
					t.Fatal("memory growth/release exceeded one block per step or lost ownership")
				}
			}
			if len(p.blocks) != target {
				t.Fatalf("target=%d got=%d", target, len(p.blocks))
			}
		}
	}
	p.close()
	p.close()
	if active != 0 || peak != 12 || allocations < 1000 {
		t.Fatalf("active=%d peak=%d allocations=%d", active, peak, allocations)
	}
}

func TestMemoryPool_AllocationFailureLowersCeilingWithoutRetry(t *testing.T) {
	attempts := 0
	p := newMemoryPool(12, func() ([]byte, error) {
		attempts++
		if attempts == 3 {
			return nil, errors.New("out of memory")
		}
		return []byte{1}, nil
	}, func([]byte) error { return nil })
	defer p.close()
	for range 2 {
		if err := p.step(12); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.step(12); err == nil || !p.degraded || p.ceiling != 2 || len(p.blocks) != 2 {
		t.Fatal("allocation failure did not safely lower the ceiling")
	}
	for range 100 {
		if err := p.step(32); err != nil {
			t.Fatal(err)
		}
	}
	if attempts != 3 {
		t.Fatalf("failed allocation retried %d times", attempts-3)
	}
}

func TestMemoryPool_UnmapFailureFreezesTransitions(t *testing.T) {
	allocations, releases := 0, 0
	p := newMemoryPool(12, func() ([]byte, error) {
		allocations++
		return []byte{1}, nil
	}, func([]byte) error {
		releases++
		return errors.New("unmap failed")
	})
	if err := p.step(1); err != nil {
		t.Fatal(err)
	}
	if err := p.step(0); err == nil || !p.frozen || !p.degraded || len(p.blocks) != 1 {
		t.Fatal("failed unmap must retain ownership and freeze transitions")
	}
	for _, target := range []int{0, 12, 0, 12} {
		if err := p.step(target); err != nil {
			t.Fatal(err)
		}
	}
	if allocations != 1 || releases != 1 {
		t.Fatal("frozen pool kept allocating or retrying release")
	}
	p.close()
	if releases != 2 {
		t.Fatal("shutdown did not try to release the retained mapping")
	}
}

func TestMemoryPool_RealMappingsGrowAndShrink(t *testing.T) {
	p := newMemoryPool(4, mapBlock, unmapBlock)
	defer p.close()
	for range 10 {
		for range 4 {
			if err := p.step(32); err != nil {
				t.Fatal(err)
			}
		}
		if len(p.blocks) != 4 {
			t.Fatal("ceiling was not enforced")
		}
		for _, b := range p.blocks {
			if len(b) != mib || b[0] != 1 || b[mib-1] != 1 {
				t.Fatal("mapping was not initialized")
			}
		}
		for range 4 {
			if err := p.step(0); err != nil {
				t.Fatal(err)
			}
		}
		if len(p.blocks) != 0 {
			t.Fatal("mappings were not released")
		}
	}
}
