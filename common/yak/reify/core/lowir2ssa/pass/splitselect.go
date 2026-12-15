package pass

import (
	"bytes"
	"sync/atomic"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

var deferPureSelect atomic.Bool

// SetDeferPureSelect toggles PERF-04C pure-value select deferral globally for
// A/B benchmarking and opt-in downstream consumers. Defaults to false until
// downstream lowir2ssa/csource emitters support native SSA select nodes.
func SetDeferPureSelect(enabled bool) bool {
	return deferPureSelect.Swap(enabled)
}

// SplitSelectOptions configures PERF-04C select folding and deferral behavior.
type SplitSelectOptions struct {
	// DeferPureSelect keeps provably pure scalar OpSelect nodes intact instead
	// of splitting each select into a 3-block CFG diamond + OpPhi.
	DeferPureSelect bool
}

// WithDeferPureSelect returns a SplitSelectOptions with DeferPureSelect set.
func WithDeferPureSelect(enabled bool) SplitSelectOptions {
	return SplitSelectOptions{DeferPureSelect: enabled}
}

// SplitSelectStats reports folding, deferral, and CFG-splitting counts.
type SplitSelectStats struct {
	TotalSelects  int
	FoldedSameArm int
	DeferredPure  int
	SplitCount    int
	AddedBlocks   int
	AddedPHIs     int
}

// SplitSelect rewrites a conditional move into the control flow it stands for: the
// condition ends the block, each arm carries one candidate, and a merge block holds
// a Phi that names both. Provably identical-arm selects are always folded to OpCopy
// without introducing extra blocks; pure-value deferral is controlled by
// SetDeferPureSelect / SplitSelectWithOptions.
func SplitSelect(function *core.Function) {
	_ = SplitSelectWithOptions(function, SplitSelectOptions{
		DeferPureSelect: deferPureSelect.Load(),
	})
}

// SplitSelectWithOptions runs select folding/deferral/splitting with explicit
// options and returns exact structural statistics.
func SplitSelectWithOptions(function *core.Function, opts SplitSelectOptions) SplitSelectStats {
	var stats SplitSelectStats
	if function == nil || len(function.Blocks) == 0 {
		return stats
	}
	hasSelect := false
	next := core.BlockID(0)
	totalInsts := 0
	for _, block := range function.Blocks {
		if block.ID > next {
			next = block.ID
		}
		totalInsts += len(block.Instructions)
		if !hasSelect {
			for _, inst := range block.Instructions {
				if inst.Kind == core.OpSelect && len(inst.Operands) >= 3 && len(inst.Results) == 1 {
					hasSelect = true
				}
			}
		}
	}
	if !hasSelect {
		return stats
	}

	var defInst map[core.ValueID]*core.Instruction
	if opts.DeferPureSelect {
		defInst = make(map[core.ValueID]*core.Instruction, totalInsts)
		for bi := range function.Blocks {
			insts := function.Blocks[bi].Instructions
			for ii := range insts {
				for _, res := range insts[ii].Results {
					if res.ID != 0 {
						defInst[res.ID] = &insts[ii]
					}
				}
			}
		}
	}

	blocks := make([]core.Block, 0, len(function.Blocks)+8)
	tailMap := make(map[core.BlockID]core.BlockID)
	for _, block := range function.Blocks {
		insts := block.Instructions
		curID := block.ID
		curAddr := block.Address
		var curInsts []core.Instruction
		modified := false
		split := false

		ensureBuf := func(prefixEnd int) {
			if curInsts == nil {
				curInsts = make([]core.Instruction, 0, len(insts))
				curInsts = append(curInsts, insts[:prefixEnd]...)
			}
		}

		for i := 0; i < len(insts); i++ {
			inst := insts[i]
			if inst.Kind != core.OpSelect || len(inst.Operands) < 3 || len(inst.Results) != 1 {
				if modified {
					curInsts = append(curInsts, inst)
				}
				continue
			}
			stats.TotalSelects++
			condition, whenTrue, whenFalse := inst.Operands[0], inst.Operands[1], inst.Operands[2]

			// 1. Provably identical arms with compatible type: fold to OpCopy (condition
			//    already evaluated prior to OpSelect; preserves exact value with 0 blocks).
			if inst.Effects == core.EffectNone &&
				selectOperandsIdentical(whenTrue, whenFalse) &&
				selectArmTypeCompatible(whenTrue, inst.Results[0].Type) {
				ensureBuf(i)
				modified = true
				curInsts = append(curInsts, core.Instruction{
					Kind:     core.OpCopy,
					Operands: []core.Operand{whenTrue},
					Results:  inst.Results,
					Address:  inst.Address,
					Effects:  core.EffectNone,
				})
				stats.FoldedSameArm++
				continue
			}

			// 2. Opt-in pure-value select deferral: keep OpSelect intact when condition
			//    and both arms are provably pure, non-trapping, memory-independent values.
			if opts.DeferPureSelect && canDeferPureSelect(inst, defInst) {
				if modified {
					curInsts = append(curInsts, inst)
				}
				stats.DeferredPure++
				continue
			}

			// 3. Fallback: PHI-02 edge-labeled CFG diamond split.
			ensureBuf(i)
			modified = true
			split = true
			trueID, falseID, joinID := next+1, next+2, next+3
			next += 3

			curInsts = append(curInsts, core.Instruction{
				Kind:     core.OpBranch,
				Operands: []core.Operand{condition},
				Targets:  []core.BlockID{trueID, falseID},
				Address:  inst.Address,
			})
			blocks = append(blocks,
				core.Block{ID: curID, Address: curAddr, Instructions: curInsts},
				core.Block{ID: trueID, Address: inst.Address, Instructions: []core.Instruction{{
					Kind:    core.OpJump,
					Targets: []core.BlockID{joinID},
					Address: inst.Address,
				}}},
				core.Block{ID: falseID, Address: inst.Address, Instructions: []core.Instruction{{
					Kind:    core.OpJump,
					Targets: []core.BlockID{joinID},
					Address: inst.Address,
				}}},
			)
			phi := core.Instruction{
				Kind:     core.OpPhi,
				Operands: []core.Operand{whenTrue, whenFalse},
				Targets:  []core.BlockID{trueID, falseID},
				Results:  inst.Results,
				Address:  inst.Address,
			}
			curInsts = make([]core.Instruction, 1, len(insts)-i)
			curInsts[0] = phi
			curID = joinID
			curAddr = inst.Address
			stats.SplitCount++
			stats.AddedBlocks += 3
			stats.AddedPHIs++
		}

		if !modified {
			blocks = append(blocks, block)
			continue
		}
		blocks = append(blocks, core.Block{ID: curID, Address: curAddr, Instructions: curInsts})
		if split && curID != block.ID {
			tailMap[block.ID] = curID
		}
	}

	if len(tailMap) > 0 {
		for bi := range blocks {
			for ii := range blocks[bi].Instructions {
				inst := &blocks[bi].Instructions[ii]
				if inst.Kind != core.OpPhi {
					continue
				}
				for ti, predID := range inst.Targets {
					if mapped, ok := tailMap[predID]; ok {
						inst.Targets[ti] = mapped
					}
				}
			}
		}
	}
	function.Blocks = blocks
	return stats
}

func selectOperandsIdentical(a, b core.Operand) bool {
	if a.Kind != b.Kind || a.Type != b.Type {
		return false
	}
	switch a.Kind {
	case core.OperandValue:
		return a.Value != 0 && a.Value == b.Value
	case core.OperandConstant:
		return bytes.Equal(a.Literal, b.Literal)
	case core.OperandRegister, core.OperandSymbol:
		return a.Name != "" && a.Name == b.Name
	default:
		return false
	}
}

func selectArmTypeCompatible(op core.Operand, resType core.ValueType) bool {
	if op.Type.Kind == "" || resType.Kind == "" {
		return true
	}
	if op.Type == resType {
		return true
	}
	// Allow scalar integer/pointer with matching bit width.
	isIntPtr := func(k core.TypeKind) bool {
		return k == core.TypeInteger || k == core.TypePointer
	}
	return isIntPtr(op.Type.Kind) && isIntPtr(resType.Kind) && op.Type.Bits == resType.Bits
}

const unsafeSelectEffects = core.EffectReadMemory |
	core.EffectWriteMemory |
	core.EffectCall |
	core.EffectMayTrap |
	core.EffectVolatile |
	core.EffectAtomic |
	core.EffectUnknown

func canDeferPureSelect(inst core.Instruction, defInst map[core.ValueID]*core.Instruction) bool {
	if inst.Effects&unsafeSelectEffects != 0 {
		return false
	}
	resType := inst.Results[0].Type
	cond, whenTrue, whenFalse := inst.Operands[0], inst.Operands[1], inst.Operands[2]
	if !selectArmTypeCompatible(whenTrue, resType) || !selectArmTypeCompatible(whenFalse, resType) {
		return false
	}
	if !isPureSelectOperand(cond, defInst) || !isPureSelectOperand(whenTrue, defInst) || !isPureSelectOperand(whenFalse, defInst) {
		return false
	}
	return true
}

func isPureSelectOperand(op core.Operand, defInst map[core.ValueID]*core.Instruction) bool {
	switch op.Kind {
	case core.OperandConstant:
		return true
	case core.OperandValue:
		def := defInst[op.Value]
		if def == nil {
			// Function parameter / external already-evaluated scalar value.
			return true
		}
		if def.Effects&unsafeSelectEffects != 0 {
			return false
		}
		switch def.Kind {
		case core.OpLoad, core.OpStore, core.OpCall, core.OpTrap, core.OpSDiv, core.OpUDiv:
			return false
		}
		return true
	default:
		return false
	}
}
