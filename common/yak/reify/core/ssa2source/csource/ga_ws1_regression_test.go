package csource

import (
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
)

func TestEntryMainWrapperAndForwarding(t *testing.T) {
	t64 := core.ValueType{Kind: core.TypeInteger, Bits: 64}
	ir := &core.LowIR{
		Target:    core.Target{OS: "linux", Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Frame:     core.FrameModel{StackPointer: "rsp", FramePointer: "rbp", StackGrowth: -1},
		Registers: core.RegisterModel{Naming: core.RegisterNamingX86, Width: 64, Arguments: []string{"rdi", "rsi"}, Return: "rax"},
		Functions: []core.Function{
			{
				ID:      1,
				Name:    "sub_0x401200",
				Address: 0x401200,
				Blocks: []core.Block{
					{
						ID:      1,
						Address: 0x401200,
						Instructions: []core.Instruction{
							{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rdi", Type: t64}}, Results: []core.Value{{ID: 1, Type: t64}}, Address: 0x401200},
							{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: t64}, {Kind: core.OperandValue, Value: 1, Type: t64}}, Address: 0x401203},
							{Kind: core.OpReturn, Address: 0x401206},
						},
					},
				},
			},
		},
	}
	res, err := lowir2ssa.Convert(context.Background(), ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	rendered, err := RenderSSAWithOptions(context.Background(), res.Program, nil, res.Machine, RenderOptions{EntryMain: "sub_0x401200"})
	if err != nil {
		t.Fatalf("RenderSSAWithOptions: %v", err)
	}
	if !strings.Contains(rendered.Text, "int main(int argc, char **argv)") {
		t.Fatalf("expected non-static int main wrapper, got:\n%s", rendered.Text)
	}
	if !strings.Contains(rendered.Text, "reify_sub_0x401200(") {
		t.Fatalf("expected wrapper to forward to stripped entry function, got:\n%s", rendered.Text)
	}
}

func TestDisplacedFramePointerNotDropped(t *testing.T) {
	t64 := core.ValueType{Kind: core.TypeInteger, Bits: 64}
	p64 := core.ValueType{Kind: core.TypePointer, Bits: 64}
	// Simulates Win64 `push rbp; sub rsp, 0x30; lea rbp, [rsp+0x20]; call fill_out(rbp); mov rax, [rbp]; ret`
	// where saved rbp is at frame-8 while rbp points to frame-0x18 (a real local slot).
	ir := &core.LowIR{
		Target:    core.Target{OS: core.OSWindows, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Frame:     core.FrameModel{StackPointer: "rsp", FramePointer: "rbp", StackGrowth: -1},
		Registers: core.RegisterModel{Naming: core.RegisterNamingX86, Width: 64, Arguments: []string{"rcx", "rdx", "r8", "r9"}, Return: "rax"},
		Functions: []core.Function{
			{
				ID:      1,
				Name:    "sub_0x1400014c0",
				Address: 0x1400014c0,
				Blocks: []core.Block{
					{
						ID:      1,
						Address: 0x1400014c0,
						Instructions: []core.Instruction{
							{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rbp", Type: t64}}, Results: []core.Value{{ID: 1, Type: t64}}, Address: 0x1400014c0},
							{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rsp", Type: t64}}, Results: []core.Value{{ID: 2, Type: t64}}, Address: 0x1400014c0},
							{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: []byte{8, 0, 0, 0, 0, 0, 0, 0}, Type: t64}}, Results: []core.Value{{ID: 3, Type: t64}}, Address: 0x1400014c0},
							{Kind: core.OpSub, Operands: []core.Operand{{Kind: core.OperandValue, Value: 2, Type: t64}, {Kind: core.OperandValue, Value: 3, Type: t64}}, Results: []core.Value{{ID: 4, Type: p64}}, Address: 0x1400014c0},
							{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rsp", Type: t64}, {Kind: core.OperandValue, Value: 4, Type: p64}}, Address: 0x1400014c0},
							{Kind: core.OpStore, Operands: []core.Operand{{Kind: core.OperandValue, Value: 4, Type: p64}, {Kind: core.OperandValue, Value: 1, Type: t64}}, Effects: core.EffectWriteMemory, Address: 0x1400014c0},
							{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: []byte{0x30, 0, 0, 0, 0, 0, 0, 0}, Type: t64}}, Results: []core.Value{{ID: 5, Type: t64}}, Address: 0x1400014c2},
							{Kind: core.OpSub, Operands: []core.Operand{{Kind: core.OperandValue, Value: 4, Type: p64}, {Kind: core.OperandValue, Value: 5, Type: t64}}, Results: []core.Value{{ID: 6, Type: p64}}, Address: 0x1400014c2},
							{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rsp", Type: t64}, {Kind: core.OperandValue, Value: 6, Type: p64}}, Address: 0x1400014c2},
							{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: []byte{0x20, 0, 0, 0, 0, 0, 0, 0}, Type: t64}}, Results: []core.Value{{ID: 7, Type: t64}}, Address: 0x1400014c6},
							{Kind: core.OpAdd, Operands: []core.Operand{{Kind: core.OperandValue, Value: 6, Type: p64}, {Kind: core.OperandValue, Value: 7, Type: t64}}, Results: []core.Value{{ID: 8, Type: p64}}, Address: 0x1400014c6},
							{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rbp", Type: t64}, {Kind: core.OperandValue, Value: 8, Type: p64}}, Address: 0x1400014c6},
							{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rcx", Type: p64}, {Kind: core.OperandValue, Value: 8, Type: p64}}, Address: 0x1400014cd},
							{Kind: core.OpCall, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "fill_out"}}, Address: 0x1400014d0},
							{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rbp", Type: p64}}, Results: []core.Value{{ID: 9, Type: p64}}, Address: 0x1400014d5},
							{Kind: core.OpLoad, Operands: []core.Operand{{Kind: core.OperandValue, Value: 9, Type: p64}}, Results: []core.Value{{ID: 10, Type: t64}}, Effects: core.EffectReadMemory, Address: 0x1400014d5},
							{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: t64}, {Kind: core.OperandValue, Value: 10, Type: t64}}, Address: 0x1400014d9},
							{Kind: core.OpReturn, Address: 0x1400014dc},
						},
					},
				},
			},
		},
	}
	res, err := lowir2ssa.Convert(context.Background(), ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	rendered, err := RenderSSA(context.Background(), res.Program, nil, res.Machine)
	if err != nil {
		t.Fatalf("RenderSSA: %v", err)
	}
	if !strings.Contains(rendered, "- 0x18") {
		t.Fatalf("expected displaced [rbp] load at frame - 0x18 to be preserved, got:\n%s", rendered)
	}
	if !strings.Contains(rendered, "*(uint64_t *)") {
		t.Fatalf("expected 64-bit load from frame - 0x18, got:\n%s", rendered)
	}
}

func TestUnalignedRawAccessHelper(t *testing.T) {
	if !unalignedRawAccess(addressInfo{base: "frame", disp: -0x64}, 8) {
		t.Fatal("expected 8-byte access at frame - 0x64 to be flagged unaligned")
	}
	if unalignedRawAccess(addressInfo{base: "frame", disp: -0x68}, 8) {
		t.Fatal("expected 8-byte access at frame - 0x68 to be aligned")
	}
	if !unalignedRawAccess(addressInfo{base: "p0", index: "i", stride: 4, disp: 0}, 8) {
		t.Fatal("expected 8-byte access with stride 4 to be flagged unaligned")
	}
	var _ ssamachine.Frame
}
