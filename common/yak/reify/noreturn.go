package reify

import (
	"context"
	"slices"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
	lowirpass "github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa/pass"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// pruneNoreturnFallthrough removes only synthetic fallthroughs of a focused
// lift. An aligned block after such a call may still have real predecessors.
// A callee's missing return or the end of its region is never the proof.
func pruneNoreturnFallthrough(ctx context.Context, a *core.Artifact, ir *core.LowIR) *core.LowIR {
	if a.Format != core.FormatELF || a.Target.Architecture != core.ArchAMD64 ||
		a.Reader == nil || a.Hints == nil || a.Image == nil {
		return ir
	}
	scanner, ok := a.Parser.(core.XrefScanner)
	if !ok {
		return ir
	}
	p := noreturnProof{artifact: a, scanner: scanner, known: make(map[uint64]bool)}
	out := ir
	for index, f := range ir.Functions {
		var blocks []core.Block
		for i := range f.Blocks {
			block := &f.Blocks[i]
			code := block.Instructions
			if len(code) < 2 {
				continue
			}
			end := code[len(code)-1]
			if end.Kind != core.OpJump || end.Size != 0 || len(end.Targets) != 1 || len(end.Operands) != 0 {
				continue
			}
			prefix := beforePadding(code[:len(code)-1])
			if p.endsInExit(ctx, prefix, ir.Registers) {
				// Result.IR must still expose the original fallthrough.
				// Copy only the slices that receive a replacement.
				if out == ir {
					copyIR := *ir
					copyIR.Functions = slices.Clone(ir.Functions)
					out = &copyIR
				}
				if blocks == nil {
					blocks = slices.Clone(f.Blocks)
					out.Functions[index].Blocks = blocks
				}
				blocks[i].Instructions = append(slices.Clip(prefix), core.Instruction{
					ID: end.ID, Kind: core.OpTrap, Address: end.Address,
					Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "noreturn"}},
					Effects:  core.EffectMayTrap | core.EffectUnknown,
				})
			}
		}
	}
	return out
}

func beforePadding(code []core.Instruction) []core.Instruction {
	for len(code) > 0 && code[len(code)-1].Kind == core.OpNop {
		code = code[:len(code)-1]
	}
	return code
}

type noreturnProof struct {
	artifact *core.Artifact
	scanner  core.XrefScanner
	known    map[uint64]bool
	starts   []core.FunctionBoundary
}

func (p *noreturnProof) endsInExit(ctx context.Context, code []core.Instruction, regs core.RegisterModel) bool {
	if len(code) == 0 || ctx.Err() != nil {
		return false
	}
	call := code[len(code)-1]
	if call.Kind != core.OpCall || call.Size == 0 || len(call.Bytes) != int(call.Size) {
		return false
	}
	// Annotation may replace a direct address or an indirect call with a
	// symbol name. Verify a direct reference and its exact target independently.
	a := p.artifact
	reader, err := a.RegionReader(core.Region{Address: call.Address, Offset: call.FileOffset, Size: uint64(call.Size)})
	if err != nil {
		return false
	}
	refs, err := p.scanner.ScanXrefs(ctx, core.XrefRequest{Reader: reader, Address: call.Address, Target: a.Target})
	if err != nil || len(refs) != 1 || refs[0].Kind != core.XrefCall ||
		refs[0].From != call.Address || refs[0].Size != int(call.Size) {
		return false
	}
	target := refs[0].To
	if s, ok := a.Image.SymbolAt(target); ok && s.Imported {
		if s.Address != target || s.Source != symbol.SourcePLT || s.Library != "libc.so.6" || s.Kind != symbol.SymbolFunction {
			return false
		}
		if s.Name == "error" {
			return nonzeroExitStatus(code[:len(code)-1], regs)
		}
		return lowirpass.IsNoreturnSymbol(s.Name)
	}
	if result, seen := p.known[target]; seen {
		return result
	}
	// Bound both recursion and the total number of extra decodes. Marking an
	// address false before inspecting its body also rejects recursive wrappers.
	if len(p.known) >= 8 {
		return false
	}
	p.known[target] = false
	if p.starts == nil {
		meta, hints := *a, *a.Hints
		hints.MetadataOnly = true
		meta.Hints = &hints
		var err error
		p.starts, _, err = asm2lowir.Discover(&meta, asm2lowir.WithAll(), asm2lowir.WithContext(ctx))
		if err != nil {
			return false
		}
	}
	at := sort.Search(len(p.starts), func(i int) bool { return p.starts[i].Address >= target })
	if at == len(p.starts) {
		return false
	}
	b := p.starts[at]
	if b.Address != target || b.Confidence != core.BoundaryTrusted || b.Size == 0 || b.Size > 128 {
		return false
	}
	r, err := asm2lowir.ParseBatch(ctx, a, []core.FunctionBoundary{b}, 0, 1, 1, asm2lowir.WithStrictBoundary())
	if err != nil || len(r.Incomplete) > 0 || len(r.IR.Functions) != 1 {
		return false
	}
	for _, d := range r.Diagnostics {
		if d.Code != "block-falls-off-region" {
			return false
		}
	}
	f := r.IR.Functions[0]
	p.known[target] = p.allPathsExit(ctx, f, r.IR.Registers)
	return p.known[target]
}

// Only forward branches into already proved blocks are accepted. This rejects
// loops, unresolved transfers, missing blocks, and any explicit return.
func (p *noreturnProof) allPathsExit(ctx context.Context, f core.Function, regs core.RegisterModel) bool {
	proven := make(map[core.BlockID]bool)
	for j := len(f.Blocks) - 1; j >= 0; j-- {
		block := f.Blocks[j]
		code := block.Instructions
		if len(code) == 0 {
			return false
		}
		for _, inst := range code[:len(code)-1] {
			if inst.Kind != core.OpCall && inst.Effects&(core.EffectUnknown|core.EffectCall) != 0 {
				return false
			}
		}
		end := code[len(code)-1]
		switch end.Kind {
		case core.OpBranch, core.OpJump:
			count := 1
			if end.Kind == core.OpBranch {
				count = 2
			}
			if len(end.Targets) != count || len(end.Operands) != count-1 {
				return false
			}
			for _, to := range end.Targets {
				if !proven[to] {
					return false
				}
			}
		case core.OpTrap:
			if end.Size != 0 || len(end.Operands) != 1 ||
				(end.Operands[0].Name != "region-end" && end.Operands[0].Name != "noreturn") {
				return false
			}
			if !p.endsInExit(ctx, beforePadding(code[:len(code)-1]), regs) {
				return false
			}
		default:
			return false
		}
		proven[block.ID] = true
	}
	return len(f.Blocks) > 0
}

// glibc error(status, ...) calls exit only for a nonzero int. Require a
// complete same-block immediate write after every call or unknown clobber.
func nonzeroExitStatus(code []core.Instruction, regs core.RegisterModel) bool {
	if regs.StackArguments || len(regs.Arguments) == 0 {
		return false
	}
	arg, ok := regs.AliasOf(regs.Arguments[0])
	if !ok {
		return false
	}
	for j := len(code) - 1; j > 0; j-- {
		inst := code[j]
		if inst.Kind == core.OpCall || inst.Effects&(core.EffectUnknown|core.EffectCall) != 0 {
			return false
		}
		if inst.Kind != core.OpWriteRegister {
			// Flag computations declare a register effect but never change a GPR.
			if inst.Effects&core.EffectWriteRegister != 0 &&
				(inst.Kind != core.OpIntrinsic || len(inst.Operands) == 0 || !strings.HasPrefix(inst.Operands[0].Name, "flags.")) {
				return false
			}
			continue
		}
		name, ok := registerOperand(inst)
		if !ok {
			return false
		}
		view, ok := regs.AliasOf(name)
		if !ok {
			return false
		}
		if view.Name != arg.Name {
			continue
		}
		v, ok := valueOperand(inst, 1)
		def := code[j-1]
		if !ok || view.Width < 32 || view.Shift != 0 || inst.Operands[0].Type.Bits < 32 ||
			def.Kind != core.OpConstant || len(def.Results) != 1 || def.Results[0].ID != v ||
			def.Results[0].Type.Bits < 32 || len(def.Operands) != 1 {
			return false
		}
		value := def.Operands[0]
		return value.Kind == core.OperandConstant && value.Type.Bits >= 32 && uint32(literalOperand(value)) != 0
	}
	return false
}
