package project

import (
	"context"
	"fmt"
	"sync"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
)

// ProjectShareViewsEnabled toggles PERF-05 per-function parse & artifact sharing
// across LayerLowIR, LayerSource, and LiftSSAIR inside a Project.
var ProjectShareViewsEnabled = true

type parseCacheKey struct {
	address      uint64
	size         uint64
	sourceSample string
}

type parseCacheEntry struct {
	parsed *asm2lowir.Result
}

const maxParseCacheEntries = 64

type parseFlight struct {
	done   chan struct{}
	parsed *asm2lowir.Result
	err    error
}

type projectParseCache struct {
	mu      sync.Mutex
	entries map[parseCacheKey]*parseCacheEntry
	order   []parseCacheKey
	flights map[parseCacheKey]*parseFlight
}

func newProjectParseCache() *projectParseCache {
	return &projectParseCache{
		entries: make(map[parseCacheKey]*parseCacheEntry),
		flights: make(map[parseCacheKey]*parseFlight),
	}
}

func (c *projectParseCache) clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.entries = make(map[parseCacheKey]*parseCacheEntry)
	c.order = nil
	c.mu.Unlock()
}

func (c *projectParseCache) invalidate(addr, size uint64) {
	if c == nil {
		return
	}
	c.mu.Lock()
	for k := range c.entries {
		if k.address == addr && k.size == size {
			delete(c.entries, k)
		}
	}
	kept := c.order[:0]
	for _, k := range c.order {
		if !(k.address == addr && k.size == size) {
			kept = append(kept, k)
		}
	}
	c.order = kept
	c.mu.Unlock()
}

func (p *Project) ensureParseCache() *projectParseCache {
	p.mu.Lock()
	if p.parseCache == nil {
		p.parseCache = newProjectParseCache()
	}
	pc := p.parseCache
	p.mu.Unlock()
	return pc
}

// PerfCounters reports total asm2lowir.Parse and post-parse LiftParsed calls
// executed by the default analyzer on this Project handle.
func (p *Project) PerfCounters() (parses int64, converts int64) {
	if p == nil {
		return 0, 0
	}
	return p.parseCalls.Load(), p.convertCalls.Load()
}

// getOrParseFunction executes asm2lowir.Parse at most once per (address, size,
// sourceSample) while coalescing concurrent in-flight callers.
func (p *Project) getOrParseFunction(ctx context.Context, artifact *core.Artifact, fn Function) (*asm2lowir.Result, error) {
	region, err := artifact.RegionAt(fn.Address, fn.Size)
	if err != nil {
		return nil, fmt.Errorf("reify project: function %s region 0x%x+0x%x: %w", fn.Name, fn.Address, fn.Size, err)
	}
	if !ProjectShareViewsEnabled {
		p.parseCalls.Add(1)
		parsed, err := asm2lowir.Parse(ctx, artifact, asm2lowir.WithRegion(region), asm2lowir.WithExact(), asm2lowir.WithAssembly())
		if err != nil {
			return nil, fmt.Errorf("reify project: lift %s: %w", fn.Name, err)
		}
		return parsed, nil
	}

	pc := p.ensureParseCache()
	key := parseCacheKey{address: fn.Address, size: fn.Size, sourceSample: p.binary.SourceSample}

	pc.mu.Lock()
	if entry, ok := pc.entries[key]; ok && entry != nil && entry.parsed != nil {
		pc.mu.Unlock()
		return entry.parsed, nil
	}
	if fl, ok := pc.flights[key]; ok {
		pc.mu.Unlock()
		select {
		case <-fl.done:
			return fl.parsed, fl.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	fl := &parseFlight{done: make(chan struct{})}
	pc.flights[key] = fl
	pc.mu.Unlock()

	p.parseCalls.Add(1)
	parsed, parseErr := asm2lowir.Parse(ctx, artifact, asm2lowir.WithRegion(region), asm2lowir.WithExact(), asm2lowir.WithAssembly())
	if parseErr != nil {
		parseErr = fmt.Errorf("reify project: lift %s: %w", fn.Name, parseErr)
	}

	pc.mu.Lock()
	fl.parsed = parsed
	fl.err = parseErr
	delete(pc.flights, key)
	if parseErr == nil && parsed != nil {
		if _, exists := pc.entries[key]; !exists {
			pc.order = append(pc.order, key)
		}
		pc.entries[key] = &parseCacheEntry{parsed: parsed}
		for len(pc.order) > maxParseCacheEntries {
			evict := pc.order[0]
			pc.order = pc.order[1:]
			delete(pc.entries, evict)
		}
	}
	close(fl.done)
	pc.mu.Unlock()
	return parsed, parseErr
}

// cloneParsedResult returns a shallow copy of parsed with a deep-cloned LowIR
// so in-place jump-table materialization and LowIR passes never mutate the
// cached pristine parse used by LayerLowIR or sibling views.
func cloneParsedResult(src *asm2lowir.Result) *asm2lowir.Result {
	if src == nil {
		return nil
	}
	cp := *src
	cp.IR = cloneLowIR(src.IR)
	if len(src.Diagnostics) > 0 {
		cp.Diagnostics = append([]core.Diagnostic(nil), src.Diagnostics...)
	}
	if len(src.Incomplete) > 0 {
		cp.Incomplete = append([]core.IncompleteFunction(nil), src.Incomplete...)
	}
	if len(src.Boundaries) > 0 {
		cp.Boundaries = append([]core.FunctionBoundary(nil), src.Boundaries...)
	}
	return &cp
}

// cloneLowIR creates an independent copy of src so in-place LowIR passes never
// mutate the pristine LowIR persisted for LayerLowIR or shared by sibling views.
func cloneLowIR(src *core.LowIR) *core.LowIR {
	if src == nil {
		return nil
	}
	dst := *src
	if src.ClassBases != nil {
		dst.ClassBases = make(map[string][]core.ClassBase, len(src.ClassBases))
		for k, v := range src.ClassBases {
			cp := make([]core.ClassBase, len(v))
			copy(cp, v)
			dst.ClassBases[k] = cp
		}
	}
	if len(src.Functions) > 0 {
		dst.Functions = make([]core.Function, len(src.Functions))
		for i, fn := range src.Functions {
			fnCopy := fn
			if fn.Facts != nil {
				factsCopy := *fn.Facts
				fnCopy.Facts = &factsCopy
			}
			if len(fn.Exceptions) > 0 {
				fnCopy.Exceptions = make([]core.ExceptionRegion, len(fn.Exceptions))
				for ei, ex := range fn.Exceptions {
					exCopy := ex
					if len(ex.Actions) > 0 {
						exCopy.Actions = make([]core.ExceptionAction, len(ex.Actions))
						copy(exCopy.Actions, ex.Actions)
					}
					fnCopy.Exceptions[ei] = exCopy
				}
			}
			if len(fn.Blocks) > 0 {
				fnCopy.Blocks = make([]core.Block, len(fn.Blocks))
				for bi, blk := range fn.Blocks {
					blkCopy := blk
					if len(blk.Instructions) > 0 {
						blkCopy.Instructions = make([]core.Instruction, len(blk.Instructions))
						for ii, ins := range blk.Instructions {
							insCopy := ins
							if len(ins.Operands) > 0 {
								insCopy.Operands = make([]core.Operand, len(ins.Operands))
								copy(insCopy.Operands, ins.Operands)
							}
							if len(ins.Results) > 0 {
								insCopy.Results = make([]core.Value, len(ins.Results))
								copy(insCopy.Results, ins.Results)
							}
							if len(ins.Targets) > 0 {
								insCopy.Targets = make([]core.BlockID, len(ins.Targets))
								copy(insCopy.Targets, ins.Targets)
							}
							if len(ins.BranchSlots) > 0 {
								insCopy.BranchSlots = make([]core.BranchSlot, len(ins.BranchSlots))
								copy(insCopy.BranchSlots, ins.BranchSlots)
							}
							if len(ins.Bytes) > 0 {
								insCopy.Bytes = make([]byte, len(ins.Bytes))
								copy(insCopy.Bytes, ins.Bytes)
							}
							blkCopy.Instructions[ii] = insCopy
						}
					}
					fnCopy.Blocks[bi] = blkCopy
				}
			}
			dst.Functions[i] = fnCopy
		}
	}
	return &dst
}

func (p *Project) renderSourceFromParsed(ctx context.Context, artifact *core.Artifact, fn Function, parsed *asm2lowir.Result) (*AnalyzeResult, error) {
	p.convertCalls.Add(1)
	res, err := reify.LiftParsed(ctx, artifact, cloneParsedResult(parsed),
		reify.WithAddress(fmt.Sprintf("0x%x", fn.Address), fmt.Sprintf("0x%x", fn.Size)),
		reify.WithMode(reify.ModeSource),
		reify.WithCodeOnly())
	if err != nil {
		return nil, fmt.Errorf("reify project: render source for %s: %w", fn.Name, err)
	}
	defer res.Close()
	return &AnalyzeResult{
		Layer:            LayerSource,
		Source:           res.Source,
		SourceMap:        res.SourceMap,
		InstructionCount: res.Instructions,
		ByteCount:        int(fn.Size),
		Diagnostics:      res.Diagnostics,
	}, nil
}

func (p *Project) renderSSAIRFromParsed(ctx context.Context, artifact *core.Artifact, fn Function, parsed *asm2lowir.Result) (string, error) {
	p.convertCalls.Add(1)
	res, err := reify.LiftParsed(ctx, artifact, cloneParsedResult(parsed),
		reify.WithAddress(fmt.Sprintf("0x%x", fn.Address), fmt.Sprintf("0x%x", fn.Size)),
		reify.WithMode(reify.ModeSSAIR))
	if err != nil {
		return "", fmt.Errorf("reify project: render SSAIR for %s: %w", fn.Name, err)
	}
	defer res.Close()
	return res.SSAIR, nil
}
