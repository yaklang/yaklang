package pass

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func lift02X86Facts() core.ArchFacts {
	return core.ArchFacts{
		Registers: core.RegisterModel{
			Naming:     core.RegisterNamingX86,
			Width:      64,
			Flags:      "rflags",
			FlagsWidth: 64,
		},
	}
}

func hasFlagIntrinsic(fn *core.Function, sym string) bool {
	for _, b := range fn.Blocks {
		for _, ins := range b.Instructions {
			if ins.Kind == core.OpIntrinsic && len(ins.Operands) > 0 && ins.Operands[0].Name == sym {
				return true
			}
		}
	}
	return false
}

func TestLift02DropDeadFlagsIncPreservesCF(t *testing.T) {
	// cmp (writes CF|ZF|...) -> inc (writes ZF|SF|OF|PF|AF, PRESERVES CF) -> setb (reads CF) + sete (reads ZF).
	// Both flags.cmp and flags.inc MUST survive!
	fn := &core.Function{
		ID: 1,
		Blocks: []core.Block{{
			ID: 1,
			Instructions: []core.Instruction{
				{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: []byte{1}}}, Results: []core.Value{{ID: 1, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}},
				{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: []byte{2}}}, Results: []core.Value{{ID: 2, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}},
				{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "flags.cmp"}, {Kind: core.OperandValue, Value: 1}, {Kind: core.OperandValue, Value: 2}}, Results: []core.Value{{ID: 3, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectWriteRegister},
				{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rflags"}, {Kind: core.OperandValue, Value: 3}}, Effects: core.EffectWriteRegister},
				{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "flags.inc"}, {Kind: core.OperandValue, Value: 1}, {Kind: core.OperandValue, Value: 1}, {Kind: core.OperandValue, Value: 2}}, Results: []core.Value{{ID: 4, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectWriteRegister},
				{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rflags"}, {Kind: core.OperandValue, Value: 4}}, Effects: core.EffectWriteRegister},
				{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rflags"}}, Results: []core.Value{{ID: 5, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadRegister},
				{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "cond.b"}, {Kind: core.OperandValue, Value: 5}}, Results: []core.Value{{ID: 6, Type: core.ValueType{Kind: core.TypeInteger, Bits: 1}}}, Effects: core.EffectReadRegister},
				{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rflags"}}, Results: []core.Value{{ID: 7, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadRegister},
				{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "cond.e"}, {Kind: core.OperandValue, Value: 7}}, Results: []core.Value{{ID: 8, Type: core.ValueType{Kind: core.TypeInteger, Bits: 1}}}, Effects: core.EffectReadRegister},
				{Kind: core.OpReturn, Operands: []core.Operand{{Kind: core.OperandValue, Value: 6}, {Kind: core.OperandValue, Value: 8}}},
			},
		}},
	}
	removed := DropDeadFlags(fn, lift02X86Facts())
	if removed != 0 {
		t.Fatalf("removed = %d, want 0 (INC must not kill live CF from CMP)", removed)
	}
	if !hasFlagIntrinsic(fn, "flags.cmp") || !hasFlagIntrinsic(fn, "flags.inc") {
		t.Fatal("both flags.cmp (CF) and flags.inc (ZF) must survive")
	}
}

func TestLift02DropDeadFlagsPositiveDCEAndPartialKill(t *testing.T) {
	// Case A: cmp -> inc -> sete ONLY (CF dead, ZF live from inc): flags.cmp MUST be dropped!
	fnA := &core.Function{
		ID: 1,
		Blocks: []core.Block{{
			ID: 1,
			Instructions: []core.Instruction{
				{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: []byte{1}}}, Results: []core.Value{{ID: 1, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}},
				{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "flags.cmp"}, {Kind: core.OperandValue, Value: 1}, {Kind: core.OperandValue, Value: 1}}, Results: []core.Value{{ID: 2, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectWriteRegister},
				{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rflags"}, {Kind: core.OperandValue, Value: 2}}, Effects: core.EffectWriteRegister},
				{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "flags.inc"}, {Kind: core.OperandValue, Value: 1}, {Kind: core.OperandValue, Value: 1}, {Kind: core.OperandValue, Value: 1}}, Results: []core.Value{{ID: 3, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectWriteRegister},
				{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rflags"}, {Kind: core.OperandValue, Value: 3}}, Effects: core.EffectWriteRegister},
				{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rflags"}}, Results: []core.Value{{ID: 4, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadRegister},
				{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "cond.e"}, {Kind: core.OperandValue, Value: 4}}, Results: []core.Value{{ID: 5, Type: core.ValueType{Kind: core.TypeInteger, Bits: 1}}}, Effects: core.EffectReadRegister},
				{Kind: core.OpReturn, Operands: []core.Operand{{Kind: core.OperandValue, Value: 5}}},
			},
		}},
	}
	if removed := DropDeadFlags(fnA, lift02X86Facts()); removed != 2 {
		t.Fatalf("Case A removed = %d, want 2 (dead flags.cmp + write_register)", removed)
	}
	if hasFlagIntrinsic(fnA, "flags.cmp") || !hasFlagIntrinsic(fnA, "flags.inc") {
		t.Fatal("Case A: expected flags.cmp dropped and flags.inc kept")
	}

	// Case B: stc -> test -> setb: TEST definitely clears CF, so flags.stc MUST be dropped!
	fnB := &core.Function{
		ID: 2,
		Blocks: []core.Block{{
			ID: 1,
			Instructions: []core.Instruction{
				{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: []byte{5}}}, Results: []core.Value{{ID: 1, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}},
				{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "flags.stc"}}, Results: []core.Value{{ID: 2, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectWriteRegister},
				{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rflags"}, {Kind: core.OperandValue, Value: 2}}, Effects: core.EffectWriteRegister},
				{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "flags.test"}, {Kind: core.OperandValue, Value: 1}, {Kind: core.OperandValue, Value: 1}}, Results: []core.Value{{ID: 3, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectWriteRegister},
				{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rflags"}, {Kind: core.OperandValue, Value: 3}}, Effects: core.EffectWriteRegister},
				{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rflags"}}, Results: []core.Value{{ID: 4, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadRegister},
				{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "cond.b"}, {Kind: core.OperandValue, Value: 4}}, Results: []core.Value{{ID: 5, Type: core.ValueType{Kind: core.TypeInteger, Bits: 1}}}, Effects: core.EffectReadRegister},
				{Kind: core.OpReturn, Operands: []core.Operand{{Kind: core.OperandValue, Value: 5}}},
			},
		}},
	}
	if removed := DropDeadFlags(fnB, lift02X86Facts()); removed != 2 {
		t.Fatalf("Case B removed = %d, want 2 (TEST kills CF from STC)", removed)
	}
	if hasFlagIntrinsic(fnB, "flags.stc") || !hasFlagIntrinsic(fnB, "flags.test") {
		t.Fatal("Case B: expected flags.stc dropped and flags.test kept")
	}

	// Case C: cmp -> dynamic shl (non-constant count) -> setb: dynamic shl may have count==0, so flags.cmp MUST survive!
	fnC := &core.Function{
		ID: 3,
		Blocks: []core.Block{{
			ID: 1,
			Instructions: []core.Instruction{
				{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rdi"}}, Results: []core.Value{{ID: 1, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadRegister},
				{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rcx"}}, Results: []core.Value{{ID: 2, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadRegister},
				{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "flags.cmp"}, {Kind: core.OperandValue, Value: 1}, {Kind: core.OperandValue, Value: 2}}, Results: []core.Value{{ID: 3, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectWriteRegister},
				{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rflags"}, {Kind: core.OperandValue, Value: 3}}, Effects: core.EffectWriteRegister},
				{Kind: core.OpShl, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1}, {Kind: core.OperandValue, Value: 2}}, Results: []core.Value{{ID: 4, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}},
				{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "flags.shl"}, {Kind: core.OperandValue, Value: 1}, {Kind: core.OperandValue, Value: 2}, {Kind: core.OperandValue, Value: 4}}, Results: []core.Value{{ID: 5, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectWriteRegister},
				{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rflags"}, {Kind: core.OperandValue, Value: 5}}, Effects: core.EffectWriteRegister},
				{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rflags"}}, Results: []core.Value{{ID: 6, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadRegister},
				{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "cond.b"}, {Kind: core.OperandValue, Value: 6}}, Results: []core.Value{{ID: 7, Type: core.ValueType{Kind: core.TypeInteger, Bits: 1}}}, Effects: core.EffectReadRegister},
				{Kind: core.OpReturn, Operands: []core.Operand{{Kind: core.OperandValue, Value: 7}}},
			},
		}},
	}
	if removed := DropDeadFlags(fnC, lift02X86Facts()); removed != 0 {
		t.Fatalf("Case C removed = %d, want 0 (dynamic SHL may preserve CF)", removed)
	}
	if !hasFlagIntrinsic(fnC, "flags.cmp") {
		t.Fatal("Case C: dynamic shift killed live flags.cmp")
	}
}

func TestLift02DropDeadFlagsLoopBackEdgeAndDualArmInc(t *testing.T) {
	// Diamond + loop back-edge:
	//   b1 branches to b2 (stc) and b3 (clc) -> b4 (inc + setb + back-edge to b4 or exit b5).
	// Both flags.stc and flags.clc must remain live across b4's flags.inc!
	fn := &core.Function{
		ID: 4,
		Blocks: []core.Block{
			{
				ID: 1,
				Instructions: []core.Instruction{
					{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: []byte{1}}}, Results: []core.Value{{ID: 1, Type: core.ValueType{Kind: core.TypeInteger, Bits: 1}}}},
					{Kind: core.OpBranch, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1}}, Targets: []core.BlockID{2, 3}},
				},
			},
			{
				ID: 2,
				Instructions: []core.Instruction{
					{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "flags.stc"}}, Results: []core.Value{{ID: 2, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectWriteRegister},
					{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rflags"}, {Kind: core.OperandValue, Value: 2}}, Effects: core.EffectWriteRegister},
					{Kind: core.OpJump, Targets: []core.BlockID{4}},
				},
			},
			{
				ID: 3,
				Instructions: []core.Instruction{
					{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "flags.clc"}}, Results: []core.Value{{ID: 3, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectWriteRegister},
					{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rflags"}, {Kind: core.OperandValue, Value: 3}}, Effects: core.EffectWriteRegister},
					{Kind: core.OpJump, Targets: []core.BlockID{4}},
				},
			},
			{
				ID: 4,
				Instructions: []core.Instruction{
					{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: []byte{1}}}, Results: []core.Value{{ID: 4, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}},
					{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "flags.inc"}, {Kind: core.OperandValue, Value: 4}, {Kind: core.OperandValue, Value: 4}, {Kind: core.OperandValue, Value: 4}}, Results: []core.Value{{ID: 5, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectWriteRegister},
					{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rflags"}, {Kind: core.OperandValue, Value: 5}}, Effects: core.EffectWriteRegister},
					{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rflags"}}, Results: []core.Value{{ID: 6, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadRegister},
					{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "cond.b"}, {Kind: core.OperandValue, Value: 6}}, Results: []core.Value{{ID: 7, Type: core.ValueType{Kind: core.TypeInteger, Bits: 1}}}, Effects: core.EffectReadRegister},
					{Kind: core.OpBranch, Operands: []core.Operand{{Kind: core.OperandValue, Value: 7}}, Targets: []core.BlockID{4, 5}},
				},
			},
			{
				ID: 5,
				Instructions: []core.Instruction{
					{Kind: core.OpReturn, Operands: []core.Operand{{Kind: core.OperandValue, Value: 4}}},
				},
			},
		},
	}
	removed := DropDeadFlags(fn, lift02X86Facts())
	// flags.inc in b4 writes only non-CF flags which are dead, so flags.inc (2 insts) SHOULD be dropped,
	// while BOTH flags.stc and flags.clc MUST survive for cond.b!
	if removed != 2 {
		t.Fatalf("removed = %d, want 2 (flags.inc dead, stc/clc live)", removed)
	}
	if !hasFlagIntrinsic(fn, "flags.stc") || !hasFlagIntrinsic(fn, "flags.clc") {
		t.Fatal("stc/clc dropped across inc")
	}
	if hasFlagIntrinsic(fn, "flags.inc") {
		t.Fatal("dead flags.inc should have been dropped when only CF is live")
	}
}
