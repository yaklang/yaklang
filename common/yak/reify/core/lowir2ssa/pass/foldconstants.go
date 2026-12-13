package pass

import (
	"sync"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// FoldConstants collapses pure integer and address calculations and returns
// the number of rewritten instructions. Block order need not be dominance
// order. Revisit a user only when one of its inputs has become constant.
func FoldConstants(function *core.Function) int {
	if function == nil || len(function.Blocks) == 0 {
		return 0
	}
	foldedZero := foldZeroIdioms(function, make(map[core.ValueID]uint64))
	size := 1
	for i := range function.Blocks {
		size += len(function.Blocks[i].Instructions)
	}
	state := foldStates.Get().(*foldState)
	defer state.release()
	if cap(state.dense) < size {
		state.dense = make([]foldSlot, size)
	} else {
		state.dense = state.dense[:size]
	}
	for _, block := range function.Blocks {
		for i := range block.Instructions {
			ins := &block.Instructions[i]
			if len(ins.Results) != 1 || ins.Effects != core.EffectNone || len(ins.Targets) != 0 {
				continue
			}
			res := ins.Results[0]
			bits := res.Type.Bits
			if res.ID == 0 || bits == 0 || bits > 64 || (res.Type.Kind != core.TypeInteger && res.Type.Kind != core.TypePointer) {
				continue
			}
			switch ins.Kind {
			case core.OpConstant:
				if len(ins.Operands) != 1 {
					continue
				}
				op := ins.Operands[0]
				if op.Kind != core.OperandConstant || len(op.Literal) == 0 || len(op.Literal) > 8 {
					continue
				}
				state.slot(res.ID).foldedValue = foldedValue{literalUint64(op.Literal) & widthMask(bits), bits}
				state.ready = append(state.ready, res.ID)
				continue
			case core.OpCopy:
				if len(ins.Operands) != 1 || ins.Operands[0].Kind != core.OperandValue {
					continue
				}
			// Right shifts and division carry signedness into SSA. Leave
			// both variants to emitOrderedBinary, which retains that type.
			case core.OpAdd, core.OpSub, core.OpMul, core.OpShl, core.OpAnd, core.OpOr, core.OpXor:
				if len(ins.Operands) != 2 || ins.Operands[0].Kind != core.OperandValue || ins.Operands[1].Kind != core.OperandValue {
					continue
				}
			default:
				continue
			}
			for _, op := range ins.Operands {
				state.addUse(op.Value, ins)
			}
		}
	}
	folded := 0
	for i := 0; i < len(state.ready); i++ {
		for u := state.slot(state.ready[i]).first; u != 0; u = state.uses[u-1].next {
			ins := state.uses[u-1].ins
			if ins.Kind == core.OpConstant {
				continue
			}
			n, ok := foldValue(ins, state)
			if !ok {
				continue
			}
			res := ins.Results[0]
			n &= widthMask(res.Type.Bits)
			state.slot(res.ID).foldedValue = foldedValue{n, res.Type.Bits}
			state.ready = append(state.ready, res.ID)
			foldToConstant(ins, n)
			folded++
		}
	}
	return folded + foldedZero
}

// foldState belongs to one invocation of FoldConstants. IDs outside the
// instruction count occur in imported IR and never determine slice sizes.
type foldState struct {
	dense  []foldSlot
	sparse map[core.ValueID]*foldSlot
	uses   []foldUse
	ready  []core.ValueID
}

type foldSlot struct {
	foldedValue
	first, last int
}

type foldUse struct {
	ins  *core.Instruction
	next int
}

var foldStates = sync.Pool{New: func() any { return &foldState{} }}

func (s *foldState) release() {
	// Bound the storage kept by each worker after a large function.
	const limit = 8192
	if cap(s.dense) > limit || cap(s.uses) > 2*limit || cap(s.ready) > limit {
		return
	}
	clear(s.dense)
	clear(s.uses)
	s.sparse = nil
	s.uses = s.uses[:0]
	s.ready = s.ready[:0]
	foldStates.Put(s)
}

func (s *foldState) slot(id core.ValueID) *foldSlot {
	if id < core.ValueID(len(s.dense)) {
		return &s.dense[id]
	}
	if slot := s.sparse[id]; slot != nil {
		return slot
	}
	if s.sparse == nil {
		s.sparse = make(map[core.ValueID]*foldSlot)
	}
	slot := new(foldSlot)
	s.sparse[id] = slot
	return slot
}

// Keep each value's users in discovery order. One-based indices survive
// growth of the shared slice and leave zero as the end of a chain.
func (s *foldState) addUse(id core.ValueID, ins *core.Instruction) {
	slot := s.slot(id)
	s.uses = append(s.uses, foldUse{ins: ins})
	index := len(s.uses)
	if slot.first == 0 {
		slot.first = index
	} else {
		s.uses[slot.last-1].next = index
	}
	slot.last = index
}

type foldedValue struct {
	value uint64
	bits  uint16
}

func widthMask(bits uint16) uint64 {
	return (uint64(1) << bits) - 1
}

func foldValue(ins *core.Instruction, state *foldState) (uint64, bool) {
	width := ins.Results[0].Type.Bits
	x := state.slot(ins.Operands[0].Value)
	if x.bits != width {
		return 0, false
	}
	if ins.Kind == core.OpCopy {
		return x.value, true
	}
	y := state.slot(ins.Operands[1].Value)
	if y.bits == 0 {
		return 0, false
	}
	left, right := x.value, y.value
	if ins.Kind == core.OpShl {
		if right >= uint64(width) {
			return 0, false
		}
		return left << right, true
	}
	if y.bits != width {
		return 0, false
	}
	switch ins.Kind {
	case core.OpAdd:
		return left + right, true
	case core.OpSub:
		return left - right, true
	case core.OpMul:
		return left * right, true
	case core.OpAnd:
		return left & right, true
	case core.OpOr:
		return left | right, true
	case core.OpXor:
		return left ^ right, true
	}
	return 0, false
}

// foldZeroIdioms rewrites hardware zeroing idioms (xor reg, reg; sub reg, reg)
// to constant 0 and drops the now-dead read_register instructions so unused
// registers are not turned into bogus function parameters and x86 div high
// registers (xor edx, edx) are recognized as zero.
func foldZeroIdioms(function *core.Function, constants map[core.ValueID]uint64) int {
	type regRead struct {
		reg     string
		bits    uint16
		address uint64
	}
	total := 0
	for blockIndex := range function.Blocks {
		block := &function.Blocks[blockIndex]
		reads := make(map[core.ValueID]regRead)
		deadReads := make(map[core.ValueID]bool)
		replacements := make(map[core.ValueID]core.ValueID)
		for index := range block.Instructions {
			inst := &block.Instructions[index]
			if inst.Kind == core.OpReadRegister && len(inst.Results) == 1 && len(inst.Operands) == 1 && inst.Operands[0].Kind == core.OperandRegister {
				reads[inst.Results[0].ID] = regRead{
					reg:     inst.Operands[0].Name,
					bits:    inst.Results[0].Type.Bits,
					address: inst.Address,
				}
				continue
			}
			if (inst.Kind == core.OpXor || inst.Kind == core.OpSub) && len(inst.Results) == 1 && len(inst.Operands) == 2 &&
				inst.Operands[0].Kind == core.OperandValue && inst.Operands[1].Kind == core.OperandValue {
				lhsID := inst.Operands[0].Value
				rhsID := inst.Operands[1].Value
				same := lhsID == rhsID
				if !same {
					lr, okL := reads[lhsID]
					rr, okR := reads[rhsID]
					if okL && okR && lr.reg == rr.reg && lr.bits == rr.bits && lr.address == inst.Address && rr.address == inst.Address {
						same = true
					}
				}
				if same {
					resID := inst.Results[0].ID
					foldToConstant(inst, 0)
					constants[resID] = 0
					if _, isRead := reads[lhsID]; isRead {
						deadReads[lhsID] = true
						replacements[lhsID] = resID
					}
					if _, isRead := reads[rhsID]; isRead {
						deadReads[rhsID] = true
						replacements[rhsID] = resID
					}
					total++
				}
			}
		}
		if len(deadReads) == 0 {
			continue
		}
		// Redirect same-instruction flags.xor / flags.sub inputs to the zero constant.
		for index := range block.Instructions {
			inst := &block.Instructions[index]
			if inst.Kind != core.OpIntrinsic || len(inst.Operands) < 2 || inst.Operands[0].Kind != core.OperandSymbol {
				continue
			}
			sym := inst.Operands[0].Name
			if sym != "flags.xor" && sym != "flags.sub" {
				continue
			}
			for opIdx := 1; opIdx < len(inst.Operands); opIdx++ {
				if inst.Operands[opIdx].Kind == core.OperandValue {
					if repl, ok := replacements[inst.Operands[opIdx].Value]; ok {
						inst.Operands[opIdx].Value = repl
					}
				}
			}
		}
		// Keep any read_register that still has another live user.
		for index := range block.Instructions {
			inst := &block.Instructions[index]
			for _, op := range inst.Operands {
				if op.Kind == core.OperandValue && deadReads[op.Value] {
					delete(deadReads, op.Value)
				}
			}
		}
		if len(deadReads) == 0 {
			continue
		}
		kept := block.Instructions[:0]
		for _, inst := range block.Instructions {
			if inst.Kind == core.OpReadRegister && len(inst.Results) == 1 && deadReads[inst.Results[0].ID] {
				continue
			}
			kept = append(kept, inst)
		}
		block.Instructions = kept
	}
	return total
}

// Keep the decoded ID, machine bytes, file offset and location. The
// caller has already proved that this single-result operation is pure.
func foldToConstant(ins *core.Instruction, value uint64) {
	typ := ins.Results[0].Type
	ins.Kind = core.OpConstant
	ins.Operands = []core.Operand{{Kind: core.OperandConstant, Type: typ, Literal: constantBytes(value, typ.Bits)}}
}

func constantBytes(value uint64, bits uint16) []byte {
	result := make([]byte, (bits+7)/8)
	for index := range result {
		result[index] = byte(value >> (8 * index))
	}
	return result
}
