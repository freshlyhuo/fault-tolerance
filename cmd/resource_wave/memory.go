package main

import (
	"fmt"
	"os"
	"syscall"
)

type memoryPool struct {
	blocks   [][]byte
	ceiling  int
	degraded bool
	frozen   bool
	allocate func() ([]byte, error)
	release  func([]byte) error
}

func newMemoryPool(ceiling int, allocate func() ([]byte, error), release func([]byte) error) *memoryPool {
	return &memoryPool{
		blocks: make([][]byte, 0, ceiling), ceiling: ceiling,
		allocate: allocate, release: release,
	}
}

// step changes at most 1 MiB per 100ms. Blocks live outside the Go heap:
// SylixOS Go 1.25.0 sysUnusedOS is a no-op, so GC alone cannot create RSS waves.
func (p *memoryPool) step(target int) error {
	if p.frozen {
		return nil
	}
	target = max(0, min(target, p.ceiling))
	if len(p.blocks) > target {
		last := len(p.blocks) - 1
		if err := p.release(p.blocks[last]); err != nil {
			// Keep ownership, freeze transitions, and never accumulate more maps.
			p.frozen, p.degraded = true, true
			p.ceiling = len(p.blocks)
			return fmt.Errorf("munmap: %w (memory transitions frozen)", err)
		}
		p.blocks[last] = nil
		p.blocks = p.blocks[:last]
	} else if len(p.blocks) < target {
		block, err := p.allocate()
		if err != nil {
			// Lower the aggregate ceiling instead of retrying the failed peak.
			p.ceiling, p.degraded = len(p.blocks), true
			return fmt.Errorf("mmap: %w", err)
		}
		p.blocks = append(p.blocks, block)
	}
	return nil
}

func (p *memoryPool) close() {
	for _, block := range p.blocks {
		_ = p.release(block) // Process exit reclaims any mapping that cannot unmap.
	}
	p.blocks = nil
}

func mapBlock() ([]byte, error) {
	b, err := syscall.Mmap(-1, 0, mib, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
	if err != nil {
		return nil, err
	}
	// Commit every page so container physical-memory monitoring sees the load.
	for offset := 0; offset < len(b); offset += os.Getpagesize() {
		b[offset] = 1
	}
	b[len(b)-1] = 1
	return b, nil
}

func unmapBlock(b []byte) error { return syscall.Munmap(b) }
