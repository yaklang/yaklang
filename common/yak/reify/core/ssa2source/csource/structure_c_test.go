package csource

import (
	"context"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
)

func i64Lit(v uint64) []byte {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], v)
	return b[:]
}

func TestStructuredCEmitterWhileVoidProtoScalarZeroAndTernary(t *testing.T) {
	i64 := core.ValueType{Kind: core.TypeInteger, Bits: 64}
	b1 := core.ValueType{Kind: core.TypeInteger, Bits: 1}
	ir := &core.LowIR{
		Target:    core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Frame:     core.FrameModel{StackPointer: "rsp", FramePointer: "rbp"},
		Registers: core.RegisterModel{Width: 64, Naming: core.RegisterNamingX86, Arguments: []string{"rdi"}, Return: "rax"},
		Functions: []core.Function{{
			Name:    "loop_sum",
			Address: 0x1000,
			Blocks: []core.Block{
				{
					ID:      1,
					Address: 0x1000,
					Instructions: []core.Instruction{
						{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rdi", Type: i64}}, Results: []core.Value{{ID: 1, Type: i64}}, Address: 0x1000},
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: i64Lit(0), Type: i64}}, Results: []core.Value{{ID: 2, Type: i64}}, Address: 0x1004},
						{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rcx", Type: i64}, {Kind: core.OperandValue, Value: 2, Type: i64}}, Address: 0x1008},
						{Kind: core.OpJump, Targets: []core.BlockID{2}, Address: 0x100c},
					},
				},
				{
					ID:      2,
					Address: 0x1010,
					Instructions: []core.Instruction{
						{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rcx", Type: i64}}, Results: []core.Value{{ID: 3, Type: i64}}, Address: 0x1010},
						{Kind: core.OpSLess, Operands: []core.Operand{{Kind: core.OperandValue, Value: 3, Type: i64}, {Kind: core.OperandValue, Value: 1, Type: i64}}, Results: []core.Value{{ID: 4, Type: b1}}, Address: 0x1014},
						{Kind: core.OpBranch, Operands: []core.Operand{{Kind: core.OperandValue, Value: 4, Type: b1}}, Targets: []core.BlockID{3, 4}, Address: 0x1018},
					},
				},
				{
					ID:      3,
					Address: 0x1020,
					Instructions: []core.Instruction{
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: i64Lit(1), Type: i64}}, Results: []core.Value{{ID: 5, Type: i64}}, Address: 0x1020},
						{Kind: core.OpAdd, Operands: []core.Operand{{Kind: core.OperandValue, Value: 3, Type: i64}, {Kind: core.OperandValue, Value: 5, Type: i64}}, Results: []core.Value{{ID: 6, Type: i64}}, Address: 0x1024},
						{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rcx", Type: i64}, {Kind: core.OperandValue, Value: 6, Type: i64}}, Address: 0x1028},
						{Kind: core.OpJump, Targets: []core.BlockID{2}, Address: 0x102c},
					},
				},
				{
					ID:      4,
					Address: 0x1030,
					Instructions: []core.Instruction{
						{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: i64}, {Kind: core.OperandValue, Value: 3, Type: i64}}, Address: 0x1030},
						{Kind: core.OpReturn, Address: 0x1034},
					},
				},
			},
		}},
	}
	res, err := lowir2ssa.Convert(context.Background(), ir,
		lowir2ssa.WithMachineModel(),
		lowir2ssa.WithLivenessPrune(true),
		lowir2ssa.WithSimplifyPhis(true),
		lowir2ssa.WithNativeSelect(true),
	)
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	code, err := RenderSSA(context.Background(), res.Program, &core.Artifact{Target: ir.Target}, res.Machine)
	if err != nil {
		t.Fatalf("RenderSSA: %v", err)
	}
	if !strings.Contains(code, "while (") {
		t.Fatalf("expected structured while loop:\n%s", code)
	}
	if strings.Contains(code, "goto ") {
		t.Fatalf("expected zero gotos in structured loop:\n%s", code)
	}
	if strings.Contains(code, "L_b") {
		t.Fatalf("expected zero unused L_b labels:\n%s", code)
	}
	if strings.Contains(code, "= {0}") {
		t.Fatalf("expected scalar zero init `= 0` instead of `= {0}`:\n%s", code)
	}

	// Native select + 0-arg (void) prototype test
	ir2 := &core.LowIR{
		Target:    core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Frame:     core.FrameModel{StackPointer: "rsp", FramePointer: "rbp"},
		Registers: core.RegisterModel{Width: 64, Naming: core.RegisterNamingX86, Arguments: []string{"rdi"}, Return: "rax"},
		Functions: []core.Function{{
			Name:    "zero_arg_sel",
			Address: 0x2000,
			Blocks: []core.Block{{
				ID:      1,
				Address: 0x2000,
				Instructions: []core.Instruction{
					{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: i64Lit(1), Type: b1}}, Results: []core.Value{{ID: 1, Type: b1}}, Address: 0x2000},
					{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: i64Lit(10), Type: i64}}, Results: []core.Value{{ID: 2, Type: i64}}, Address: 0x2004},
					{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: i64Lit(20), Type: i64}}, Results: []core.Value{{ID: 3, Type: i64}}, Address: 0x2008},
					{Kind: core.OpSelect, Operands: []core.Operand{
						{Kind: core.OperandValue, Value: 1, Type: b1},
						{Kind: core.OperandValue, Value: 2, Type: i64},
						{Kind: core.OperandValue, Value: 3, Type: i64},
					}, Results: []core.Value{{ID: 4, Type: i64}}, Address: 0x200c},
					{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: i64}, {Kind: core.OperandValue, Value: 4, Type: i64}}, Address: 0x2010},
					{Kind: core.OpReturn, Address: 0x2014},
				},
			}},
		}},
	}
	res2, err := lowir2ssa.Convert(context.Background(), ir2, lowir2ssa.WithMachineModel(), lowir2ssa.WithNativeSelect(true))
	if err != nil {
		t.Fatalf("Convert ir2: %v", err)
	}
	code2, err := RenderSSA(context.Background(), res2.Program, &core.Artifact{Target: ir2.Target}, res2.Machine)
	if err != nil {
		t.Fatalf("RenderSSA ir2: %v", err)
	}
	if !strings.Contains(code2, "reify_zero_arg_sel(void)") {
		t.Fatalf("expected C11 (void) prototype:\n%s", code2)
	}
	if !strings.Contains(code2, "?") || !strings.Contains(code2, ":") {
		t.Fatalf("expected native ternary `?:` expression:\n%s", code2)
	}
}

func TestStructuredCEmitterCascadeSwitchAndElseIf(t *testing.T) {
	i64 := core.ValueType{Kind: core.TypeInteger, Bits: 64}
	b1 := core.ValueType{Kind: core.TypeInteger, Bits: 1}
	mkArmBlock := func(id core.BlockID, addr uint64, val uint64, mergeID core.BlockID) core.Block {
		return core.Block{
			ID:      id,
			Address: addr,
			Instructions: []core.Instruction{
				{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: i64Lit(val), Type: i64}}, Results: []core.Value{{ID: core.ValueID(id*100 + 1), Type: i64}}, Address: addr},
				{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: i64}, {Kind: core.OperandValue, Value: core.ValueID(id*100 + 1), Type: i64}}, Address: addr + 4},
				{Kind: core.OpJump, Targets: []core.BlockID{mergeID}, Address: addr + 8},
			},
		}
	}
	ir := &core.LowIR{
		Target:    core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Frame:     core.FrameModel{StackPointer: "rsp", FramePointer: "rbp"},
		Registers: core.RegisterModel{Width: 64, Naming: core.RegisterNamingX86, Arguments: []string{"rdi"}, Return: "rax"},
		Functions: []core.Function{{
			Name:    "cascade_sw",
			Address: 0x3000,
			Blocks: []core.Block{
				{
					ID:      1,
					Address: 0x3000,
					Instructions: []core.Instruction{
						{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rdi", Type: i64}}, Results: []core.Value{{ID: 1, Type: i64}}, Address: 0x3000},
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: i64Lit(1), Type: i64}}, Results: []core.Value{{ID: 2, Type: i64}}, Address: 0x3004},
						{Kind: core.OpEqual, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: i64}, {Kind: core.OperandValue, Value: 2, Type: i64}}, Results: []core.Value{{ID: 3, Type: b1}}, Address: 0x3008},
						{Kind: core.OpBranch, Operands: []core.Operand{{Kind: core.OperandValue, Value: 3, Type: b1}}, Targets: []core.BlockID{10, 2}, Address: 0x300c},
					},
				},
				{
					ID:      2,
					Address: 0x3010,
					Instructions: []core.Instruction{
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: i64Lit(2), Type: i64}}, Results: []core.Value{{ID: 4, Type: i64}}, Address: 0x3010},
						{Kind: core.OpEqual, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: i64}, {Kind: core.OperandValue, Value: 4, Type: i64}}, Results: []core.Value{{ID: 5, Type: b1}}, Address: 0x3014},
						{Kind: core.OpBranch, Operands: []core.Operand{{Kind: core.OperandValue, Value: 5, Type: b1}}, Targets: []core.BlockID{11, 3}, Address: 0x3018},
					},
				},
				{
					ID:      3,
					Address: 0x3020,
					Instructions: []core.Instruction{
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: i64Lit(3), Type: i64}}, Results: []core.Value{{ID: 6, Type: i64}}, Address: 0x3020},
						{Kind: core.OpEqual, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: i64}, {Kind: core.OperandValue, Value: 6, Type: i64}}, Results: []core.Value{{ID: 7, Type: b1}}, Address: 0x3024},
						{Kind: core.OpBranch, Operands: []core.Operand{{Kind: core.OperandValue, Value: 7, Type: b1}}, Targets: []core.BlockID{12, 4}, Address: 0x3028},
					},
				},
				{
					ID:      4,
					Address: 0x3030,
					Instructions: []core.Instruction{
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: i64Lit(4), Type: i64}}, Results: []core.Value{{ID: 8, Type: i64}}, Address: 0x3030},
						{Kind: core.OpEqual, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: i64}, {Kind: core.OperandValue, Value: 8, Type: i64}}, Results: []core.Value{{ID: 9, Type: b1}}, Address: 0x3034},
						{Kind: core.OpBranch, Operands: []core.Operand{{Kind: core.OperandValue, Value: 9, Type: b1}}, Targets: []core.BlockID{13, 14}, Address: 0x3038},
					},
				},
				mkArmBlock(10, 0x3040, 111, 20),
				mkArmBlock(11, 0x3050, 222, 20),
				mkArmBlock(12, 0x3060, 333, 20),
				mkArmBlock(13, 0x3070, 444, 20),
				mkArmBlock(14, 0x3080, 999, 20),
				{
					ID:      20,
					Address: 0x3090,
					Instructions: []core.Instruction{
						{Kind: core.OpReturn, Address: 0x3090},
					},
				},
			},
		}},
	}
	res, err := lowir2ssa.Convert(context.Background(), ir, lowir2ssa.WithMachineModel(), lowir2ssa.WithLivenessPrune(true), lowir2ssa.WithSimplifyPhis(true))
	if err != nil {
		t.Fatalf("Convert cascade_sw: %v", err)
	}
	code, err := RenderSSA(context.Background(), res.Program, &core.Artifact{Target: ir.Target}, res.Machine)
	if err != nil {
		t.Fatalf("RenderSSA cascade_sw: %v", err)
	}
	if !strings.Contains(code, "switch (") {
		t.Fatalf("expected structured equality-cascade switch:\n%s", code)
	}
	if strings.Contains(code, "goto ") {
		t.Fatalf("expected zero gotos in switch:\n%s", code)
	}

	// Now verify clean "} else if (" chain on non-equality range checks.
	irElseIf := &core.LowIR{
		Target:    core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Frame:     core.FrameModel{StackPointer: "rsp", FramePointer: "rbp"},
		Registers: core.RegisterModel{Width: 64, Naming: core.RegisterNamingX86, Arguments: []string{"rdi"}, Return: "rax"},
		Functions: []core.Function{{
			Name:    "range_elseif",
			Address: 0x4000,
			Blocks: []core.Block{
				{
					ID:      1,
					Address: 0x4000,
					Instructions: []core.Instruction{
						{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rdi", Type: i64}}, Results: []core.Value{{ID: 1, Type: i64}}, Address: 0x4000},
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: i64Lit(10), Type: i64}}, Results: []core.Value{{ID: 2, Type: i64}}, Address: 0x4004},
						{Kind: core.OpSLess, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: i64}, {Kind: core.OperandValue, Value: 2, Type: i64}}, Results: []core.Value{{ID: 3, Type: b1}}, Address: 0x4008},
						{Kind: core.OpBranch, Operands: []core.Operand{{Kind: core.OperandValue, Value: 3, Type: b1}}, Targets: []core.BlockID{10, 2}, Address: 0x400c},
					},
				},
				{
					ID:      2,
					Address: 0x4010,
					Instructions: []core.Instruction{
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: i64Lit(20), Type: i64}}, Results: []core.Value{{ID: 4, Type: i64}}, Address: 0x4010},
						{Kind: core.OpSLess, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: i64}, {Kind: core.OperandValue, Value: 4, Type: i64}}, Results: []core.Value{{ID: 5, Type: b1}}, Address: 0x4014},
						{Kind: core.OpBranch, Operands: []core.Operand{{Kind: core.OperandValue, Value: 5, Type: b1}}, Targets: []core.BlockID{11, 12}, Address: 0x4018},
					},
				},
				mkArmBlock(10, 0x4020, 1, 20),
				mkArmBlock(11, 0x4030, 2, 20),
				mkArmBlock(12, 0x4040, 3, 20),
				{
					ID:      20,
					Address: 0x4050,
					Instructions: []core.Instruction{
						{Kind: core.OpReturn, Address: 0x4050},
					},
				},
			},
		}},
	}
	resEI, err := lowir2ssa.Convert(context.Background(), irElseIf, lowir2ssa.WithMachineModel(), lowir2ssa.WithLivenessPrune(true), lowir2ssa.WithSimplifyPhis(true))
	if err != nil {
		t.Fatalf("Convert range_elseif: %v", err)
	}
	codeEI, err := RenderSSA(context.Background(), resEI.Program, &core.Artifact{Target: irElseIf.Target}, resEI.Machine)
	if err != nil {
		t.Fatalf("RenderSSA range_elseif: %v", err)
	}
	if !strings.Contains(codeEI, "} else if (") {
		t.Fatalf("expected structured `} else if (` chain:\n%s", codeEI)
	}
}

func TestSwitchNestedIfDoesNotEmitBreak(t *testing.T) {
	i64 := core.ValueType{Kind: core.TypeInteger, Bits: 64}
	b1 := core.ValueType{Kind: core.TypeInteger, Bits: 1}
	ir := &core.LowIR{
		Target:    core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Frame:     core.FrameModel{StackPointer: "rsp", FramePointer: "rbp"},
		Registers: core.RegisterModel{Width: 64, Naming: core.RegisterNamingX86, Arguments: []string{"rdi", "rsi"}, Return: "rax"},
		Functions: []core.Function{{
			Name:    "switch_inner_if",
			Address: 0x5000,
			Blocks: []core.Block{
				{
					ID:      1,
					Address: 0x5000,
					Instructions: []core.Instruction{
						{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rdi", Type: i64}}, Results: []core.Value{{ID: 1, Type: i64}}, Address: 0x5000},
						{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rsi", Type: i64}}, Results: []core.Value{{ID: 2, Type: i64}}, Address: 0x5002},
						{Kind: core.OpSwitch, Operands: []core.Operand{
							{Kind: core.OperandValue, Value: 1, Type: i64},
							{Kind: core.OperandConstant, Literal: i64Lit(0), Type: i64},
							{Kind: core.OperandConstant, Literal: i64Lit(1), Type: i64},
						}, Targets: []core.BlockID{30, 10, 20}, Address: 0x5004},
					},
				},
				{
					ID:      10,
					Address: 0x5010,
					Instructions: []core.Instruction{
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: i64Lit(10), Type: i64}}, Results: []core.Value{{ID: 3, Type: i64}}, Address: 0x5010},
						{Kind: core.OpSLess, Operands: []core.Operand{{Kind: core.OperandValue, Value: 2, Type: i64}, {Kind: core.OperandValue, Value: 3, Type: i64}}, Results: []core.Value{{ID: 4, Type: b1}}, Address: 0x5014},
						{Kind: core.OpBranch, Operands: []core.Operand{{Kind: core.OperandValue, Value: 4, Type: b1}}, Targets: []core.BlockID{11, 12}, Address: 0x5018},
					},
				},
				{
					ID:      11,
					Address: 0x5020,
					Instructions: []core.Instruction{
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: i64Lit(7), Type: i64}}, Results: []core.Value{{ID: 5, Type: i64}}, Address: 0x5020},
						{Kind: core.OpAdd, Operands: []core.Operand{{Kind: core.OperandValue, Value: 2, Type: i64}, {Kind: core.OperandValue, Value: 5, Type: i64}}, Results: []core.Value{{ID: 6, Type: i64}}, Address: 0x5024},
						{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: i64}, {Kind: core.OperandValue, Value: 6, Type: i64}}, Address: 0x5028},
						{Kind: core.OpJump, Targets: []core.BlockID{13}, Address: 0x502c},
					},
				},
				{
					ID:      12,
					Address: 0x5030,
					Instructions: []core.Instruction{
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: i64Lit(3), Type: i64}}, Results: []core.Value{{ID: 7, Type: i64}}, Address: 0x5030},
						{Kind: core.OpSub, Operands: []core.Operand{{Kind: core.OperandValue, Value: 2, Type: i64}, {Kind: core.OperandValue, Value: 7, Type: i64}}, Results: []core.Value{{ID: 8, Type: i64}}, Address: 0x5034},
						{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: i64}, {Kind: core.OperandValue, Value: 8, Type: i64}}, Address: 0x5038},
						{Kind: core.OpJump, Targets: []core.BlockID{13}, Address: 0x503c},
					},
				},
				{
					ID:      13,
					Address: 0x5040,
					Instructions: []core.Instruction{
						{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: i64}}, Results: []core.Value{{ID: 9, Type: i64}}, Address: 0x5040},
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: i64Lit(0x1234), Type: i64}}, Results: []core.Value{{ID: 10, Type: i64}}, Address: 0x5044},
						{Kind: core.OpXor, Operands: []core.Operand{{Kind: core.OperandValue, Value: 9, Type: i64}, {Kind: core.OperandValue, Value: 10, Type: i64}}, Results: []core.Value{{ID: 11, Type: i64}}, Address: 0x5048},
						{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: i64}, {Kind: core.OperandValue, Value: 11, Type: i64}}, Address: 0x504c},
						{Kind: core.OpJump, Targets: []core.BlockID{40}, Address: 0x5050},
					},
				},
				{
					ID:      20,
					Address: 0x5060,
					Instructions: []core.Instruction{
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: i64Lit(42), Type: i64}}, Results: []core.Value{{ID: 12, Type: i64}}, Address: 0x5060},
						{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: i64}, {Kind: core.OperandValue, Value: 12, Type: i64}}, Address: 0x5064},
						{Kind: core.OpJump, Targets: []core.BlockID{40}, Address: 0x5068},
					},
				},
				{
					ID:      30,
					Address: 0x5070,
					Instructions: []core.Instruction{
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: i64Lit(99), Type: i64}}, Results: []core.Value{{ID: 13, Type: i64}}, Address: 0x5070},
						{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: i64}, {Kind: core.OperandValue, Value: 13, Type: i64}}, Address: 0x5074},
						{Kind: core.OpJump, Targets: []core.BlockID{40}, Address: 0x5078},
					},
				},
				{
					ID:      40,
					Address: 0x5080,
					Instructions: []core.Instruction{
						{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: i64}}, Results: []core.Value{{ID: 14, Type: i64}}, Address: 0x5080},
						{Kind: core.OpReturn, Operands: []core.Operand{{Kind: core.OperandValue, Value: 14, Type: i64}}, Address: 0x5084},
					},
				},
			},
		}},
	}
	res, err := lowir2ssa.Convert(context.Background(), ir, lowir2ssa.WithMachineModel(), lowir2ssa.WithLivenessPrune(true), lowir2ssa.WithSimplifyPhis(true))
	if err != nil {
		t.Fatalf("Convert switch_inner_if: %v", err)
	}
	code, err := RenderSSA(context.Background(), res.Program, &core.Artifact{Target: ir.Target}, res.Machine)
	if err != nil {
		t.Fatalf("RenderSSA switch_inner_if: %v", err)
	}
	if !strings.Contains(code, "0x1234") {
		t.Fatalf("missing post-if XOR inside switch case:\n%s", code)
	}
	// Ensure the inner if/else arm does not emit a premature break; before 0x1234.
	ifIdx := strings.Index(code, "if (")
	xorIdx := strings.Index(code, "0x1234")
	if ifIdx >= 0 && xorIdx > ifIdx && strings.Contains(code[ifIdx:xorIdx], "break;") {
		t.Fatalf("inner if/else inside switch case emitted premature break; before post-if code:\n%s", code)
	}
}
