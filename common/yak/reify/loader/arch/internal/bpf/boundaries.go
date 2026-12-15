package bpf

import (
	"sort"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// DiscoverBoundaries locates eBPF/sBPF functions from ELF symbols, entry point,
// BPF-to-BPF internal call targets, and executable section starts.
func DiscoverBoundaries(dialect Dialect, reader *core.ByteReader, hints core.BoundaryHints, image *core.Image) (core.BoundaryResult, error) {
	if hints.Context != nil {
		if err := hints.Context.Err(); err != nil {
			return core.BoundaryResult{}, err
		}
	}
	if reader == nil || image == nil || len(hints.ExecSections) == 0 {
		return core.BoundaryResult{}, nil
	}
	inExec := func(addr uint64) (core.Region, bool) {
		for _, r := range hints.ExecSections {
			if addr >= r.Address && addr-r.Address < r.Size {
				return r, true
			}
		}
		return core.Region{}, false
	}

	entries := make(map[uint64]core.FunctionBoundary)
	var stats core.BoundaryStats

	add := func(addr, size uint64, name string, src core.BoundarySource) {
		if _, ok := inExec(addr); !ok {
			return
		}
		if existing, exists := entries[addr]; exists {
			stats.Duplicates++
			if existing.Name == "" && name != "" {
				existing.Name = name
			}
			if existing.Size == 0 && size > 0 {
				existing.Size = size
			}
			entries[addr] = existing
			return
		}
		entries[addr] = core.FunctionBoundary{
			Address: addr,
			Size:    size,
			Name:    name,
			Source:  src,
		}
		switch src {
		case core.BoundarySymbol:
			stats.Symbol++
		case core.BoundaryEntry:
			stats.Entry++
		case core.BoundaryCall:
			stats.Call++
		case core.BoundaryScan:
			stats.Scan++
		}
	}

	// 1. Symbols (eBPF programs often mark every program section entry as a
	//    function symbol or label symbol at section offset 0).
	for _, s := range image.Symbols {
		if s.Imported || s.Name == "" {
			continue
		}
		if s.Kind == sym.SymbolFunction || s.Kind == sym.SymbolUnknown {
			add(s.Address, s.Size, s.Name, core.BoundarySymbol)
		}
	}

	// 2. Image entry point (sBPF ET_DYN programs always set e_entry).
	if image.Entry != nil && *image.Entry != 0 {
		add(*image.Entry, 0, "", core.BoundaryEntry)
	}

	// 3. Scan executable sections for BPF-to-BPF internal call targets and add
	//    each executable section start if no symbol already claims it.
	for _, region := range hints.ExecSections {
		if region.Size < 8 {
			continue
		}
		buf, err := reader.Bytes(region.Offset, region.Size)
		if err != nil {
			continue
		}
		diags := &diagCollector{}
		req := core.ParseRequest{
			Address: region.Address,
			Reader:  reader,
			Target:  core.Target{Architecture: dialect.Arch(), Bits: 64, ByteOrder: hints.ByteOrder},
		}
		slice, err := reader.Slice(region.Offset, region.Size)
		if err == nil {
			req.Reader = slice
			if decoded, derr := decodeInstructions(hints.Context, dialect, req, diags); derr == nil {
				for _, ins := range decoded {
					if target, ok := internalCallTarget(dialect, ins, region.Address, region.Address+region.Size); ok {
						add(target, 0, "", core.BoundaryCall)
					}
				}
			}
		}
		_ = buf
		hasInRegion := false
		for addr := range entries {
			if addr >= region.Address && addr < region.Address+region.Size {
				hasInRegion = true
				break
			}
		}
		if !hasInRegion {
			add(region.Address, region.Size, "", core.BoundaryScan)
		}
	}

	out := make([]core.FunctionBoundary, 0, len(entries))
	for _, b := range entries {
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Address < out[j].Address })

	// Resolve zero sizes to the next function boundary or executable section end.
	for i := range out {
		if out[i].Size > 0 {
			continue
		}
		reg, ok := inExec(out[i].Address)
		if !ok {
			continue
		}
		end := reg.Address + reg.Size
		if i+1 < len(out) && out[i+1].Address > out[i].Address && out[i+1].Address < end {
			end = out[i+1].Address
		}
		out[i].Size = end - out[i].Address
	}

	return core.BoundaryResult{Functions: out, Stats: stats}, nil
}
