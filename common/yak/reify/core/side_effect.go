package core

import "strings"

// SideEffectEvent captures the structured observable effects of a LowIR
// instruction (especially resultless side-effecting OpIntrinsic nodes) so
// lowir2ssa, DCE, MEM-03, and C emitters never drop or duplicate them.
type SideEffectEvent struct {
	InstID           InstructionID
	Address          uint64
	BlockID          BlockID
	Order            int
	Name             string
	Inputs           []Operand
	ReadsMemory      bool
	WritesMemory     bool
	ReadsRegisters   bool
	WritesRegisters  bool
	MayTrap          bool
	IsCall           bool
	IsAtomicOrFence  bool
	IsUnknownBarrier bool
}

// InstructionHasObservableEffect reports whether ins has any observable side
// effect (memory access, register mutation, trap, call, volatile/atomic barrier,
// or unknown effect) and therefore MUST NOT be dropped merely because
// len(ins.Results) == 0.
func InstructionHasObservableEffect(ins Instruction) bool {
	if ins.Kind == OpNop {
		return false
	}
	if ins.Kind == OpIntrinsic && len(ins.Operands) > 0 && ins.Operands[0].Kind == OperandSymbol {
		if IsLandingPadIntrinsic(ins.Operands[0].Name) && ins.Effects == EffectNone {
			return false
		}
	}
	const observable = EffectReadMemory | EffectWriteMemory | EffectWriteRegister |
		EffectCall | EffectMayTrap | EffectVolatile | EffectAtomic | EffectUnknown
	if ins.Effects&observable != 0 {
		return true
	}
	switch ins.Kind {
	case OpStore, OpCall, OpTrap, OpReturn, OpWriteRegister:
		return true
	}
	return false
}

// ClassifySideEffect extracts structured side-effect metadata before checking
// result count. Returns (event, true) whenever the instruction carries an
// observable effect that downstream lowering/memory passes must preserve.
func ClassifySideEffect(blockID BlockID, order int, ins Instruction) (SideEffectEvent, bool) {
	if !InstructionHasObservableEffect(ins) {
		return SideEffectEvent{}, false
	}
	name := string(ins.Kind)
	var inputs []Operand
	if ins.Kind == OpIntrinsic && len(ins.Operands) > 0 && ins.Operands[0].Kind == OperandSymbol {
		name = ins.Operands[0].Name
		if len(ins.Operands) > 1 {
			inputs = append(inputs, ins.Operands[1:]...)
		}
	} else if len(ins.Operands) > 0 {
		inputs = append(inputs, ins.Operands...)
	}
	ev := SideEffectEvent{
		InstID:           ins.ID,
		Address:          ins.Address,
		BlockID:          blockID,
		Order:            order,
		Name:             name,
		Inputs:           inputs,
		ReadsMemory:      ins.Effects&EffectReadMemory != 0 || ins.Kind == OpLoad,
		WritesMemory:     ins.Effects&EffectWriteMemory != 0 || ins.Kind == OpStore,
		ReadsRegisters:   ins.Effects&EffectReadRegister != 0 || ins.Kind == OpReadRegister,
		WritesRegisters:  ins.Effects&EffectWriteRegister != 0 || ins.Kind == OpWriteRegister,
		MayTrap:          ins.Effects&EffectMayTrap != 0 || ins.Kind == OpTrap,
		IsCall:           ins.Effects&EffectCall != 0 || ins.Kind == OpCall,
		IsAtomicOrFence:  ins.Effects&(EffectAtomic|EffectVolatile) != 0 || isFenceIntrinsicName(name),
		IsUnknownBarrier: ins.Effects&EffectUnknown != 0,
	}
	return ev, true
}

func isFenceIntrinsicName(name string) bool {
	lower := strings.ToLower(name)
	return lower == "x86.mfence" || lower == "x86.lfence" || lower == "x86.sfence" || lower == "x86.pause"
}

// EvalRepMovsb is the exact architectural step-by-step reference model for
// REP MOVSB: each iteration loads 1 byte from src, stores 1 byte to dst, and
// only on success advances src/dst by (+1 if !df else -1) and decrements count.
// If faultAt >= 0 and iteration == faultAt (before committing that iteration),
// execution halts and exports the completed prefix, current pointers, and
// remaining count.
func EvalRepMovsb(buf []byte, srcIdx, dstIdx, count int, df bool, faultAt int) ([]byte, int, int, int, string) {
	out := append([]byte(nil), buf...)
	step := 1
	if df {
		step = -1
	}
	iter := 0
	for count > 0 {
		if faultAt >= 0 && iter == faultAt {
			return out, srcIdx, dstIdx, count, "fault"
		}
		if srcIdx < 0 || srcIdx >= len(out) || dstIdx < 0 || dstIdx >= len(out) {
			return out, srcIdx, dstIdx, count, "fault"
		}
		v := out[srcIdx]
		out[dstIdx] = v
		srcIdx += step
		dstIdx += step
		count--
		iter++
	}
	return out, srcIdx, dstIdx, count, "ok"
}
