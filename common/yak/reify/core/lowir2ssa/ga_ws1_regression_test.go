package lowir2ssa

import (
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestEstimateFunctionAritySingleBlockWin64StackArgs(t *testing.T) {
	t64 := core.ValueType{Kind: core.TypeInteger, Bits: 64}
	t32 := core.ValueType{Kind: core.TypeInteger, Bits: 32}
	p64 := core.ValueType{Kind: core.TypePointer, Bits: 64}
	u64 := func(v uint64) []byte {
		return []byte{byte(v), byte(v >> 8), byte(v >> 16), byte(v >> 24), byte(v >> 32), byte(v >> 40), byte(v >> 48), byte(v >> 56)}
	}
	// Single-block Win64 function: sub rsp, 0x28; load [rsp+0x50] (entry_rsp+0x28 = arg5); add rsp, 0x28; ret.
	fn := core.Function{
		ID:      1,
		Name:    "win64_single_block",
		Address: 0x140001480,
		Blocks: []core.Block{
			{
				ID:      1,
				Address: 0x140001480,
				Instructions: []core.Instruction{
					{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rsp", Type: t64}}, Results: []core.Value{{ID: 1, Type: t64}}},
					{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u64(0x28), Type: t64}}, Results: []core.Value{{ID: 2, Type: t64}}},
					{Kind: core.OpSub, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: t64}, {Kind: core.OperandValue, Value: 2, Type: t64}}, Results: []core.Value{{ID: 3, Type: t64}}},
					{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rsp", Type: t64}, {Kind: core.OperandValue, Value: 3, Type: t64}}},
					// Read arg5 at [rsp+0x50] == entry_rsp+0x28.
					{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rsp", Type: t64}}, Results: []core.Value{{ID: 4, Type: t64}}},
					{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u64(0x50), Type: t64}}, Results: []core.Value{{ID: 5, Type: t64}}},
					{Kind: core.OpAdd, Operands: []core.Operand{{Kind: core.OperandValue, Value: 4, Type: t64}, {Kind: core.OperandValue, Value: 5, Type: t64}}, Results: []core.Value{{ID: 6, Type: p64}}},
					{Kind: core.OpLoad, Operands: []core.Operand{{Kind: core.OperandValue, Value: 6, Type: p64}}, Results: []core.Value{{ID: 7, Type: t32}}, Effects: core.EffectReadMemory},
					{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "eax", Type: t32}, {Kind: core.OperandValue, Value: 7, Type: t32}}},
					// Epilogue restores rsp back to 0 in the SAME block.
					{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rsp", Type: t64}}, Results: []core.Value{{ID: 8, Type: t64}}},
					{Kind: core.OpAdd, Operands: []core.Operand{{Kind: core.OperandValue, Value: 8, Type: t64}, {Kind: core.OperandValue, Value: 2, Type: t64}}, Results: []core.Value{{ID: 9, Type: t64}}},
					{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rsp", Type: t64}, {Kind: core.OperandValue, Value: 9, Type: t64}}},
					{Kind: core.OpReturn},
				},
			},
		},
	}
	facts := core.ArchFacts{
		Frame:     core.FrameModel{StackPointer: "rsp", FramePointer: "rbp", StackGrowth: -1},
		Registers: core.RegisterModel{Naming: core.RegisterNamingX86, Width: 64, Arguments: []string{"rcx", "rdx", "r8", "r9"}, Return: "rax"},
	}
	_, totalArity, vararg, _, _ := estimateFunctionArity(fn, facts, 8)
	if totalArity != 5 || vararg {
		t.Fatalf("estimateFunctionArity = (total=%d, vararg=%v), want (5, false)", totalArity, vararg)
	}
}

func TestIndirectCallPreservesForwardedArg0(t *testing.T) {
	t64 := core.ValueType{Kind: core.TypeInteger, Bits: 64}
	p64 := core.ValueType{Kind: core.TypePointer, Bits: 64}
	u64 := func(v uint64) []byte {
		return []byte{byte(v), byte(v >> 8), byte(v >> 16), byte(v >> 24), byte(v >> 32), byte(v >> 40), byte(v >> 48), byte(v >> 56)}
	}
	// Simulates `mov edx, 0x40; mov r8d, 7; call [rcx+0x18]` where rcx is forwarded unmodified.
	ir := &core.LowIR{
		Target:    core.Target{OS: core.OSWindows, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Frame:     core.FrameModel{StackPointer: "rsp", FramePointer: "rbp", StackGrowth: -1},
		Registers: core.RegisterModel{Naming: core.RegisterNamingX86, Width: 64, Arguments: []string{"rcx", "rdx", "r8", "r9"}, Return: "rax"},
		Functions: []core.Function{
			{
				ID:      1,
				Name:    "vfs_dispatch",
				Address: 0x140001440,
				Blocks: []core.Block{
					{
						ID:      1,
						Address: 0x140001440,
						Instructions: []core.Instruction{
							{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u64(0x40), Type: t64}}, Results: []core.Value{{ID: 1, Type: t64}}},
							{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rdx", Type: t64}, {Kind: core.OperandValue, Value: 1, Type: t64}}},
							{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u64(7), Type: t64}}, Results: []core.Value{{ID: 2, Type: t64}}},
							{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "r8", Type: t64}, {Kind: core.OperandValue, Value: 2, Type: t64}}},
							{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rcx", Type: p64}}, Results: []core.Value{{ID: 3, Type: p64}}},
							{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u64(0x18), Type: t64}}, Results: []core.Value{{ID: 4, Type: t64}}},
							{Kind: core.OpAdd, Operands: []core.Operand{{Kind: core.OperandValue, Value: 3, Type: p64}, {Kind: core.OperandValue, Value: 4, Type: t64}}, Results: []core.Value{{ID: 5, Type: p64}}},
							{Kind: core.OpLoad, Operands: []core.Operand{{Kind: core.OperandValue, Value: 5, Type: p64}}, Results: []core.Value{{ID: 6, Type: p64}}, Effects: core.EffectReadMemory},
							{Kind: core.OpCall, Operands: []core.Operand{{Kind: core.OperandValue, Value: 6, Type: p64}}},
							{Kind: core.OpReturn},
						},
					},
				},
			},
		},
	}
	res, err := Convert(context.Background(), ir)
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	var callArgCount int
	res.Program.Funcs.ForEach(func(_ string, fn *ssa.Function) bool {
		if fn.GetName() != "vfs_dispatch" {
			return true
		}
		for _, bid := range fn.Blocks {
			blk, _ := fn.GetBasicBlockByID(bid)
			for _, iid := range blk.Insts {
				if val, ok := fn.GetValueById(iid); ok {
					if call, ok := ssa.ToCall(val); ok {
						callArgCount = len(call.Args)
					}
				}
			}
		}
		return true
	})
	if callArgCount != 3 {
		t.Fatalf("indirect call captured %d args, want 3 (rcx, rdx, r8)", callArgCount)
	}
}
