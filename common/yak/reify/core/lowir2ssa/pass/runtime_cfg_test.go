package pass

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestCleanRuntimeCFGStripsGoMorestackAndNoreturnFallthrough(t *testing.T) {
	facts := core.ArchFacts{
		Registers: core.RegisterModel{
			Naming: core.RegisterNamingX86,
			Width:  64,
			Flags:  "rflags",
		},
		Frame: core.FrameModel{
			StackPointer: "rsp",
			FramePointer: "rbp",
		},
	}

	fn := &core.Function{
		ID:   1,
		Name: "main.Demo",
		Blocks: []core.Block{
			{
				ID: 1,
				Instructions: []core.Instruction{
					{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rsp"}}, Results: []core.Value{{ID: 1, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}},
					{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "r14"}}, Results: []core.Value{{ID: 2, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}},
					{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: []byte{0x10}}}, Results: []core.Value{{ID: 3, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}},
					{Kind: core.OpAdd, Operands: []core.Operand{{Kind: core.OperandValue, Value: 2}, {Kind: core.OperandValue, Value: 3}}, Results: []core.Value{{ID: 4, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}},
					{Kind: core.OpLoad, Operands: []core.Operand{{Kind: core.OperandValue, Value: 4}}, Results: []core.Value{{ID: 5, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}},
					{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: core.FlagsIntrinsicPrefix + "cmp"}, {Kind: core.OperandValue, Value: 1}, {Kind: core.OperandValue, Value: 5}}, Results: []core.Value{{ID: 6}}},
					{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rflags"}, {Kind: core.OperandValue, Value: 6}}},
					{Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: core.ConditionIntrinsicPrefix + "be"}, {Kind: core.OperandValue, Value: 6}}, Results: []core.Value{{ID: 7, Type: core.ValueType{Kind: core.TypeInteger, Bits: 1}}}},
					{Kind: core.OpBranch, Operands: []core.Operand{{Kind: core.OperandValue, Value: 7}}, Targets: []core.BlockID{4, 2}},
				},
			},
			{
				ID: 2,
				Instructions: []core.Instruction{
					{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax"}}, Results: []core.Value{{ID: 8, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}},
					{Kind: core.OpBranch, Operands: []core.Operand{{Kind: core.OperandValue, Value: 8}}, Targets: []core.BlockID{3, 5}},
				},
			},
			{
				ID: 3,
				Instructions: []core.Instruction{
					{Kind: core.OpCall, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "runtime.panicIndex"}}},
					{Kind: core.OpJump, Targets: []core.BlockID{4}},
				},
			},
			{
				ID: 4,
				Instructions: []core.Instruction{
					{Kind: core.OpCall, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "runtime.morestack_noctxt.abi0"}}},
					{Kind: core.OpJump, Targets: []core.BlockID{1}},
				},
			},
			{
				ID: 5,
				Instructions: []core.Instruction{
					{Kind: core.OpReturn},
				},
			},
		},
	}

	changes := CleanRuntimeCFG(fn, facts)
	if changes == 0 {
		t.Fatal("expected CleanRuntimeCFG to modify function")
	}
	if len(fn.Blocks[0].Instructions) != 1 || fn.Blocks[0].Instructions[0].Kind != core.OpJump || fn.Blocks[0].Instructions[0].Targets[0] != 2 {
		t.Fatalf("expected entry block collapsed to jump -> b2, got %+v", fn.Blocks[0].Instructions)
	}
	for _, b := range fn.Blocks {
		if b.ID == 4 {
			t.Fatalf("morestack tail block b4 survived: %+v", b)
		}
		if b.ID == 3 && len(b.Instructions) != 1 {
			t.Fatalf("expected panicIndex block truncated after call, got %+v", b.Instructions)
		}
	}
}
