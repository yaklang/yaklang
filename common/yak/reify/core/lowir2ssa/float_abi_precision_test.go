package lowir2ssa_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source/csource"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/amd64"
)

func liftAMD64ToC(t *testing.T, name string, code []byte, target core.Target, abiFacts *core.ArchFacts) string {
	t.Helper()
	rd, err := core.NewByteReader(name, bytes.NewReader(code), int64(len(code)))
	if err != nil {
		t.Fatal(err)
	}
	rd, err = rd.WithOrder(core.LittleEndian)
	if err != nil {
		t.Fatal(err)
	}
	res, err := (amd64.Parser{}).Parse(context.Background(), core.ParseRequest{Target: target, Address: 0x1000, Reader: rd})
	if err != nil {
		t.Fatal(err)
	}
	res.IR.Functions[0].Name = name
	if abiFacts != nil {
		res.IR.Functions[0].Facts = abiFacts
	}
	ssaRes, err := lowir2ssa.Convert(context.Background(), res.IR, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if ssaRes.Program != nil {
			if ssaRes.Program.Cache != nil && !ssaRes.Program.Cache.IsClosed() {
				ssaRes.Program.Cache.CloseWithoutSave()
			}
			_ = ssaRes.Program.Close()
		}
	}()
	src, err := csource.RenderSSA(context.Background(), ssaRes.Program, nil, ssaRes.Machine)
	if err != nil {
		t.Fatal(err)
	}
	return src
}

func TestX86SqrtAndFloatReturnAndMixedParams(t *testing.T) {
	linux := core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian}

	// hyp(a, b): mulsd xmm1, xmm1; mulsd xmm0, xmm0; addsd xmm0, xmm1; sqrtsd xmm0, xmm0; ret
	hypSrc := liftAMD64ToC(t, "hyp", []byte{
		0xf2, 0x0f, 0x59, 0xc9,
		0xf2, 0x0f, 0x59, 0xc0,
		0xf2, 0x0f, 0x58, 0xc1,
		0xf2, 0x0f, 0x51, 0xc0,
		0xc3,
	}, linux, nil)
	if !strings.Contains(hypSrc, "__reify_fp_sqrt64") {
		t.Fatalf("expected __reify_fp_sqrt64 in hyp C output:\n%s", hypSrc)
	}

	// blend(double a, long n, float b): cvtsi2sd xmm2, rdi; mulsd xmm0, xmm2; cvtss2sd xmm1, xmm1; addsd xmm0, xmm1; ret
	blendSrc := liftAMD64ToC(t, "blend", []byte{
		0xf2, 0x48, 0x0f, 0x2a, 0xd7, // cvtsi2sd xmm2, rdi
		0xf2, 0x0f, 0x59, 0xc2, // mulsd xmm0, xmm2
		0xf3, 0x0f, 0x5a, 0xc9, // cvtss2sd xmm1, xmm1
		0xf2, 0x0f, 0x58, 0xc1, // addsd xmm0, xmm1
		0xc3, // ret
	}, linux, nil)
	if strings.Contains(blendSrc, "uint64_t p1") || strings.Contains(blendSrc, "uint64_t p2") {
		t.Fatalf("unexpected phantom integer params in blend:\n%s", blendSrc)
	}

	// Caller calling external FP function: movsd xmm0, xmm1; call +0x100; addsd xmm0, xmm0; ret
	// Post-call read of xmm0 as float must bind call result, never reuse pre-call xmm0.
	callerSrc := liftAMD64ToC(t, "caller", []byte{
		0xf2, 0x0f, 0x10, 0xc1, // movsd xmm0, xmm1
		0xe8, 0x00, 0x01, 0x00, 0x00, // call 0x1109
		0xf2, 0x0f, 0x58, 0xc0, // addsd xmm0, xmm0
		0xc3, // ret
	}, linux, nil)
	if !strings.Contains(callerSrc, "sub_0x1109(") || strings.Contains(callerSrc, "return (double)((p1 + p1))") {
		t.Fatalf("caller failed to bind FP return value:\n%s", callerSrc)
	}
}

func TestInternalNonFPCalleeSkipsStaleXMMAndJumpTableDistinction(t *testing.T) {
	value := func(id core.ValueID) core.Operand { return core.Operand{Kind: core.OperandValue, Value: id} }
	result := func(id core.ValueID) []core.Value { return []core.Value{{ID: id}} }
	target := core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian}
	sysvRegs := core.RegisterModel{
		Naming:    core.RegisterNamingX86,
		Width:     64,
		Arguments: []string{"rdi", "rsi", "rdx", "rcx", "r8", "r9"},
		Return:    "rax",
	}

	// 1. Known internal non-FP callee must not inherit a stale xmm0 argument.
	irNoStaleFP := &core.LowIR{
		Target:    target,
		Registers: sysvRegs,
		Functions: []core.Function{
			{
				Name: "int_callee", Address: 0x2000, Size: 0x10,
				Blocks: []core.Block{{ID: 1, Instructions: []core.Instruction{
					{Kind: core.OpReadRegister, Address: 0x2000, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rdi", Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Results: result(1)},
					{Kind: core.OpWriteRegister, Address: 0x2002, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}, value(1)}},
					{Kind: core.OpReturn, Address: 0x2004},
				}}},
			},
			{
				Name: "caller_stale_xmm", Address: 0x1000, Size: 0x20,
				Blocks: []core.Block{{ID: 1, Instructions: []core.Instruction{
					{Kind: core.OpConstant, Address: 0x1000, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: []byte{1, 0, 0, 0, 0, 0, 0, 0}, Type: core.ValueType{Kind: core.TypeFloat, Bits: 64}}}, Results: result(1)},
					{Kind: core.OpWriteRegister, Address: 0x1000, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "xmm0", Type: core.ValueType{Kind: core.TypeFloat, Bits: 64}}, value(1)}},
					{Kind: core.OpConstant, Address: 0x1004, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: []byte{7, 0, 0, 0, 0, 0, 0, 0}, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Results: result(2)},
					{Kind: core.OpWriteRegister, Address: 0x1004, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rdi", Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}, value(2)}},
					{Kind: core.OpCall, Address: 0x1008, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: []byte{0x00, 0x20, 0x00, 0x00}}}},
					{Kind: core.OpReturn, Address: 0x100d},
				}}},
			},
		},
	}
	resNoStale, err := lowir2ssa.Convert(context.Background(), irNoStaleFP)
	if err != nil {
		t.Fatal(err)
	}
	if resNoStale.Program != nil && resNoStale.Program.Cache != nil && !resNoStale.Program.Cache.IsClosed() {
		defer resNoStale.Program.Cache.CloseWithoutSave()
	}
	txtNoStale := lowir2ssa.Text(resNoStale.Program)
	if strings.Contains(txtNoStale, "int_callee(") && strings.Contains(txtNoStale, ", ") {
		t.Fatalf("known internal non-FP callee received stale xmm0 argument:\n%s", txtNoStale)
	}

	// 2. SysV switch jump table where rdx (arg slot 2) was written must still emit lowir2ssa-jump-table.
	irSwitch := &core.LowIR{
		Target:    target,
		Registers: sysvRegs,
		Functions: []core.Function{{
			Name: "sysv_switch", Address: 0x3000, Size: 0x40,
			Blocks: []core.Block{{ID: 1, Instructions: []core.Instruction{
				{Kind: core.OpConstant, Address: 0x3000, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: []byte{9}}}, Results: result(1)},
				{Kind: core.OpWriteRegister, Address: 0x3000, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rdx"}, value(1)}},
				{Kind: core.OpReadRegister, Address: 0x3004, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rcx"}}, Results: result(2)},
				{Kind: core.OpConstant, Address: 0x3004, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: []byte{4}}}, Results: result(3)},
				{Kind: core.OpMul, Address: 0x3004, Operands: []core.Operand{value(2), value(3)}, Results: result(4)},
				{Kind: core.OpReadRegister, Address: 0x3008, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rbx"}}, Results: result(5)},
				{Kind: core.OpAdd, Address: 0x3008, Operands: []core.Operand{value(5), value(4)}, Results: result(6)},
				{Kind: core.OpLoad, Address: 0x3008, Operands: []core.Operand{value(6)}, Results: result(7)},
				{Kind: core.OpSignExtend, Address: 0x300c, Operands: []core.Operand{value(7)}, Results: result(8)},
				{Kind: core.OpAdd, Address: 0x300c, Operands: []core.Operand{value(8), value(5)}, Results: result(9)},
				{Kind: core.OpJump, Address: 0x3010, Operands: []core.Operand{value(9)}},
			}}},
		}},
	}
	resSwitch, err := lowir2ssa.Convert(context.Background(), irSwitch)
	if err != nil {
		t.Fatal(err)
	}
	if resSwitch.Program != nil && resSwitch.Program.Cache != nil && !resSwitch.Program.Cache.IsClosed() {
		defer resSwitch.Program.Cache.CloseWithoutSave()
	}
	foundJT := false
	for _, d := range resSwitch.Diagnostics {
		if d.Code == "lowir2ssa-jump-table" {
			foundJT = true
			break
		}
	}
	if !foundJT {
		t.Fatalf("expected lowir2ssa-jump-table when only rdx was written, got: %+v", resSwitch.Diagnostics)
	}

	// 3. Direct OpLoad function-pointer table tail call with rdi written emits a tail call.
	irFnTable := &core.LowIR{
		Target:    target,
		Registers: sysvRegs,
		Functions: []core.Function{{
			Name: "fn_table_dispatch", Address: 0x4000, Size: 0x40,
			Blocks: []core.Block{{ID: 1, Instructions: []core.Instruction{
				{Kind: core.OpReadRegister, Address: 0x4000, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rsi"}}, Results: result(1)},
				{Kind: core.OpWriteRegister, Address: 0x4000, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rdi"}, value(1)}},
				{Kind: core.OpReadRegister, Address: 0x4004, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax"}}, Results: result(2)},
				{Kind: core.OpConstant, Address: 0x4004, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: []byte{8}}}, Results: result(3)},
				{Kind: core.OpMul, Address: 0x4004, Operands: []core.Operand{value(2), value(3)}, Results: result(4)},
				{Kind: core.OpReadRegister, Address: 0x4008, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rdx"}}, Results: result(5)},
				{Kind: core.OpAdd, Address: 0x4008, Operands: []core.Operand{value(5), value(4)}, Results: result(6)},
				{Kind: core.OpLoad, Address: 0x4008, Operands: []core.Operand{value(6)}, Results: result(7)},
				{Kind: core.OpJump, Address: 0x400c, Operands: []core.Operand{value(7)}},
			}}},
		}},
	}
	resFnTable, err := lowir2ssa.Convert(context.Background(), irFnTable)
	if err != nil {
		t.Fatal(err)
	}
	if resFnTable.Program != nil && resFnTable.Program.Cache != nil && !resFnTable.Program.Cache.IsClosed() {
		defer resFnTable.Program.Cache.CloseWithoutSave()
	}
	for _, d := range resFnTable.Diagnostics {
		if d.Code == "lowir2ssa-jump-table" {
			t.Fatalf("indirect function-pointer table tail call misclassified as jump table: %+v", resFnTable.Diagnostics)
		}
	}
	if !strings.Contains(lowir2ssa.Text(resFnTable.Program), "call") {
		t.Fatalf("expected indirect tail call in SSA:\n%s", lowir2ssa.Text(resFnTable.Program))
	}
}
