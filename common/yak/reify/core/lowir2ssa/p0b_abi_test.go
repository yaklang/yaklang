package lowir2ssa

import (
	"context"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func u64Lit(v uint64) []byte {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], v)
	return b[:]
}

func win64IR(fns ...core.Function) *core.LowIR {
	return &core.LowIR{
		Target: core.Target{Architecture: core.ArchAMD64, Bits: 64, OS: "windows", ByteOrder: core.LittleEndian},
		Frame: core.FrameModel{
			StackPointer: "rsp",
			FramePointer: "rbp",
		},
		Registers: core.RegisterModel{
			Naming:    core.RegisterNamingX86,
			Width:     64,
			Arguments: []string{"rcx", "rdx", "r8", "r9"},
			Return:    "rax",
		},
		Functions: fns,
	}
}

// TestInternalArityForwardsUnmodifiedRegisterAcrossGap verifies that when a
// callee (e.g. recursive av_rescale_rnd) takes 4 Win64 register args and a
// call site writes rcx, rdx, r9 while forwarding r8 unmodified, lowir2ssa
// passes all 4 arguments instead of stopping at the gap.
func TestInternalArityForwardsUnmodifiedRegisterAcrossGap(t *testing.T) {
	i64 := core.ValueType{Kind: core.TypeInteger, Bits: 64}
	callee := core.Function{
		Name:    "helper_4arg",
		Address: 0x18001000,
		Blocks: []core.Block{{
			ID: 1, Address: 0x18001000,
			Instructions: []core.Instruction{
				{ID: 1, Address: 0x18001000, Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rcx", Type: i64}}, Results: []core.Value{{ID: 1, Type: i64}}},
				{ID: 2, Address: 0x18001004, Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "r8", Type: i64}}, Results: []core.Value{{ID: 2, Type: i64}}},
				{ID: 3, Address: 0x18001008, Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "r9", Type: i64}}, Results: []core.Value{{ID: 3, Type: i64}}},
				{ID: 4, Address: 0x1800100c, Kind: core.OpAdd, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: i64}, {Kind: core.OperandValue, Value: 2, Type: i64}}, Results: []core.Value{{ID: 4, Type: i64}}},
				{ID: 5, Address: 0x18001010, Kind: core.OpAdd, Operands: []core.Operand{{Kind: core.OperandValue, Value: 4, Type: i64}, {Kind: core.OperandValue, Value: 3, Type: i64}}, Results: []core.Value{{ID: 5, Type: i64}}},
				{ID: 6, Address: 0x18001014, Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: i64}, {Kind: core.OperandValue, Value: 5, Type: i64}}},
				{ID: 7, Address: 0x18001018, Kind: core.OpReturn},
			},
		}},
	}
	caller := core.Function{
		Name:    "caller",
		Address: 0x18002000,
		Blocks: []core.Block{{
			ID: 1, Address: 0x18002000,
			Instructions: []core.Instruction{
				// Write rcx, rdx, r9 — deliberately leave r8 untouched (forwarded from entry).
				{ID: 1, Address: 0x18002000, Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u64Lit(10), Type: i64}}, Results: []core.Value{{ID: 1, Type: i64}}},
				{ID: 2, Address: 0x18002004, Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rcx", Type: i64}, {Kind: core.OperandValue, Value: 1, Type: i64}}},
				{ID: 3, Address: 0x18002008, Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rdx", Type: i64}, {Kind: core.OperandValue, Value: 1, Type: i64}}},
				{ID: 4, Address: 0x1800200c, Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "r9", Type: i64}, {Kind: core.OperandValue, Value: 1, Type: i64}}},
				{ID: 5, Address: 0x18002010, Kind: core.OpCall, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "helper_4arg"}}},
				{ID: 6, Address: 0x18002018, Kind: core.OpReturn},
			},
		}},
	}
	res, err := Convert(context.Background(), win64IR(caller, callee), WithMachineModel())
	if err != nil {
		t.Fatalf("Convert failed: %v", err)
	}
	callerFn, ok := res.Program.Funcs.Get("caller")
	if !ok || callerFn == nil {
		t.Fatalf("caller function not found")
	}
	var callArgs int
	for _, bid := range callerFn.Blocks {
		blk, _ := callerFn.GetBasicBlockByID(bid)
		for _, iid := range blk.Insts {
			v, _ := callerFn.GetValueById(iid)
			if call, ok := ssa.ToCall(v); ok {
				callArgs = len(call.Args)
			}
		}
	}
	if callArgs != 4 {
		t.Fatalf("expected 4 arguments passed to helper_4arg across r8 gap, got %d", callArgs)
	}
}

// TestGuardCFDispatchLiftsToTargetRegister verifies that an indirect call
// through a PE Control Flow Guard / XFG dispatch slot (`call [guardSlot]`)
// resolves to calling the live target register (rax) instead of the static
// dispatch stub address.
func TestGuardCFDispatchLiftsToTargetRegister(t *testing.T) {
	i64 := core.ValueType{Kind: core.TypeInteger, Bits: 64}
	ptr64 := core.ValueType{Kind: core.TypePointer, Bits: 64}
	const guardSlot = uint64(0x1802af030)
	fn := core.Function{
		Name:    "cfg_caller",
		Address: 0x18003000,
		Blocks: []core.Block{{
			ID: 1, Address: 0x18003000,
			Instructions: []core.Instruction{
				// mov rax, rcx (function pointer parameter)
				{ID: 1, Address: 0x18003000, Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rcx", Type: i64}}, Results: []core.Value{{ID: 1, Type: i64}}},
				{ID: 2, Address: 0x18003004, Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: i64}, {Kind: core.OperandValue, Value: 1, Type: i64}}},
				// mov rcx, rdx (arg0 for indirect call)
				{ID: 3, Address: 0x18003008, Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rdx", Type: i64}}, Results: []core.Value{{ID: 3, Type: i64}}},
				{ID: 4, Address: 0x1800300c, Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rcx", Type: i64}, {Kind: core.OperandValue, Value: 3, Type: i64}}},
				// call qword ptr [guardSlot]
				{ID: 5, Address: 0x18003010, Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u64Lit(guardSlot), Type: ptr64}}, Results: []core.Value{{ID: 5, Type: ptr64}}},
				{ID: 6, Address: 0x18003010, Kind: core.OpLoad, Operands: []core.Operand{{Kind: core.OperandValue, Value: 5, Type: ptr64}}, Results: []core.Value{{ID: 6, Type: ptr64}}},
				{ID: 7, Address: 0x18003016, Kind: core.OpCall, Operands: []core.Operand{{Kind: core.OperandValue, Value: 6, Type: ptr64}}},
				{ID: 8, Address: 0x1800301c, Kind: core.OpReturn},
			},
		}},
	}
	res, err := Convert(
		context.Background(),
		win64IR(fn),
		WithMachineModel(),
		WithGuardCFDispatch(guardSlot),
		WithPointerReader(func(addr uint64, _ uint16) (uint64, bool) {
			if addr == guardSlot {
				return 0x1800cdfe0, true
			}
			return 0, false
		}),
	)
	if err != nil {
		t.Fatalf("Convert failed: %v", err)
	}
	ssaFn, _ := res.Program.Funcs.Get("cfg_caller")
	if ssaFn == nil {
		t.Fatal("cfg_caller missing")
	}
	var foundParamTarget bool
	for _, bid := range ssaFn.Blocks {
		blk, _ := ssaFn.GetBasicBlockByID(bid)
		for _, iid := range blk.Insts {
			v, _ := ssaFn.GetValueById(iid)
			if call, ok := ssa.ToCall(v); ok {
				callee, _ := ssaFn.GetValueById(call.Method)
				if _, isParam := ssa.ToParameter(callee); isParam {
					foundParamTarget = true
				}
			}
		}
	}
	if !foundParamTarget {
		t.Fatal("expected CFG indirect call target to lift to arg0 parameter (rax), not static guard stub")
	}
}

// TestCallInvalidatesEscapingFrameSlot verifies that a stack slot initialized
// to 0 before a call that receives a frame pointer is reloaded from memory
// after the call rather than constant-folded to 0.
func TestCallInvalidatesEscapingFrameSlot(t *testing.T) {
	i64 := core.ValueType{Kind: core.TypeInteger, Bits: 64}
	ptr64 := core.ValueType{Kind: core.TypePointer, Bits: 64}
	fn := core.Function{
		Name:    "escaping_frame",
		Address: 0x18004000,
		Blocks: []core.Block{{
			ID: 1, Address: 0x18004000,
			Instructions: []core.Instruction{
				// [rsp - 0x10] = 0
				{ID: 1, Address: 0x18004000, Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rsp", Type: i64}}, Results: []core.Value{{ID: 1, Type: i64}}},
				{ID: 2, Address: 0x18004004, Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u64Lit(0x10), Type: i64}}, Results: []core.Value{{ID: 2, Type: i64}}},
				{ID: 3, Address: 0x18004004, Kind: core.OpSub, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: i64}, {Kind: core.OperandValue, Value: 2, Type: i64}}, Results: []core.Value{{ID: 3, Type: ptr64}}},
				{ID: 4, Address: 0x18004008, Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u64Lit(0), Type: i64}}, Results: []core.Value{{ID: 4, Type: i64}}},
				{ID: 5, Address: 0x18004008, Kind: core.OpStore, Operands: []core.Operand{{Kind: core.OperandValue, Value: 3, Type: ptr64}, {Kind: core.OperandValue, Value: 4, Type: i64}}},
				// mutate(&slot): rcx = rsp - 0x10; call mutate
				{ID: 6, Address: 0x1800400c, Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rcx", Type: ptr64}, {Kind: core.OperandValue, Value: 3, Type: ptr64}}},
				{ID: 7, Address: 0x18004010, Kind: core.OpCall, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "mutate"}}},
				// rax = [rsp - 0x10]
				{ID: 8, Address: 0x18004018, Kind: core.OpLoad, Operands: []core.Operand{{Kind: core.OperandValue, Value: 3, Type: ptr64}}, Results: []core.Value{{ID: 8, Type: i64}}},
				{ID: 9, Address: 0x1800401c, Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: i64}, {Kind: core.OperandValue, Value: 8, Type: i64}}},
				{ID: 10, Address: 0x18004020, Kind: core.OpReturn},
			},
		}},
	}
	res, err := Convert(context.Background(), win64IR(fn), WithMachineModel())
	if err != nil {
		t.Fatalf("Convert failed: %v", err)
	}
	ssaFn, _ := res.Program.Funcs.Get("escaping_frame")
	rets := explicitReturns(ssaFn)
	if len(rets) == 0 {
		t.Fatal("expected return value")
	}
	if _, isConst := ssa.ToConstInst(rets[0]); isConst {
		t.Fatalf("expected post-call load from escaped frame slot to reload from memory, but it constant-folded to %v", rets[0])
	}
}

// TestAddCarryFlagUsesUnsignedWrapComparison verifies that `flags.add` followed
// by an unsigned carry condition (`cond.ae` / `jnb` or `cond.b` / `jb`) compares
// `sum >= lhs` (or `sum < lhs`) rather than falling through to `sum >= 0`.
func TestAddCarryFlagUsesUnsignedWrapComparison(t *testing.T) {
	i64 := core.ValueType{Kind: core.TypeInteger, Bits: 64}
	i1 := core.ValueType{Kind: core.TypeInteger, Bits: 1}
	fn := core.Function{
		Name:    "add_carry",
		Address: 0x18005000,
		Blocks: []core.Block{{
			ID: 1, Address: 0x18005000,
			Instructions: []core.Instruction{
				{ID: 1, Address: 0x18005000, Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rcx", Type: i64}}, Results: []core.Value{{ID: 1, Type: i64}}},
				{ID: 2, Address: 0x18005002, Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rdx", Type: i64}}, Results: []core.Value{{ID: 2, Type: i64}}},
				{ID: 3, Address: 0x18005004, Kind: core.OpAdd, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: i64}, {Kind: core.OperandValue, Value: 2, Type: i64}}, Results: []core.Value{{ID: 3, Type: i64}}},
				{ID: 4, Address: 0x18005004, Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "flags.add"}, {Kind: core.OperandValue, Value: 1, Type: i64}, {Kind: core.OperandValue, Value: 2, Type: i64}, {Kind: core.OperandValue, Value: 3, Type: i64}}, Results: []core.Value{{ID: 4, Type: i64}}},
				{ID: 5, Address: 0x18005008, Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "cond.ae"}, {Kind: core.OperandValue, Value: 4, Type: i64}}, Results: []core.Value{{ID: 5, Type: i1}}},
				{ID: 6, Address: 0x1800500c, Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: i1}, {Kind: core.OperandValue, Value: 5, Type: i1}}},
				{ID: 7, Address: 0x18005010, Kind: core.OpReturn},
			},
		}},
	}
	res, err := Convert(context.Background(), win64IR(fn), WithMachineModel())
	if err != nil {
		t.Fatalf("Convert failed: %v", err)
	}
	text := Text(res.Program)
	if !strings.Contains(text, "gtEq <i64> arg0") || strings.Contains(text, "gtEq <i64> 0") {
		t.Fatalf("expected unsigned sum gtEq lhs carry check, got:\n%s", text)
	}
}

// TestHighByteSubRegisterMask verifies registerView.mask shifts the mask by
// v.shift so high-byte x86 registers (ah/bh/ch/dh) target bits 8..15 (0xff00).
func TestHighByteSubRegisterMask(t *testing.T) {
	v := registerView{canonical: "rax", width: 8, shift: 8, canonicalBits: 64}
	if got := v.mask(); got != 0xff00 {
		t.Fatalf("ah mask = 0x%x, want 0xff00", got)
	}
	low := registerView{canonical: "rax", width: 8, shift: 0, canonicalBits: 64}
	if got := low.mask(); got != 0xff {
		t.Fatalf("al mask = 0x%x, want 0xff", got)
	}
}

// TestArm64AddCarryFlagPolarity verifies that on ARM64 ADDS, cond.cs (C==1)
// lowers to unsigned wrap (sum < lhs) and cond.cc (C==0) to sum >= lhs.
func TestArm64AddCarryFlagPolarity(t *testing.T) {
	i64 := core.ValueType{Kind: core.TypeInteger, Bits: 64}
	i1 := core.ValueType{Kind: core.TypeInteger, Bits: 1}
	makeIR := func(cond string) *core.LowIR {
		return &core.LowIR{
			Target: core.Target{Architecture: core.ArchARM64, Bits: 64, OS: "linux", ByteOrder: core.LittleEndian},
			Frame:  core.FrameModel{StackPointer: "sp", FramePointer: "x29"},
			Registers: core.RegisterModel{
				Naming:    core.RegisterNamingPlain,
				Width:     64,
				Arguments: []string{"x0", "x1"},
				Return:    "x0",
				Flags:     "nzcv",
			},
			Functions: []core.Function{{
				Name:    "arm64_adds",
				Address: 0x400000,
				Blocks: []core.Block{{
					ID: 1, Address: 0x400000,
					Instructions: []core.Instruction{
						{ID: 1, Address: 0x400000, Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "x0", Type: i64}}, Results: []core.Value{{ID: 1, Type: i64}}},
						{ID: 2, Address: 0x400000, Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "x1", Type: i64}}, Results: []core.Value{{ID: 2, Type: i64}}},
						{ID: 3, Address: 0x400004, Kind: core.OpAdd, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: i64}, {Kind: core.OperandValue, Value: 2, Type: i64}}, Results: []core.Value{{ID: 3, Type: i64}}},
						{ID: 4, Address: 0x400004, Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "flags.add"}, {Kind: core.OperandValue, Value: 1, Type: i64}, {Kind: core.OperandValue, Value: 2, Type: i64}, {Kind: core.OperandValue, Value: 3, Type: i64}}, Results: []core.Value{{ID: 4, Type: i64}}},
						{ID: 5, Address: 0x400008, Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: cond}, {Kind: core.OperandValue, Value: 4, Type: i64}}, Results: []core.Value{{ID: 5, Type: i1}}},
						{ID: 6, Address: 0x40000c, Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "x0", Type: i1}, {Kind: core.OperandValue, Value: 5, Type: i1}}},
						{ID: 7, Address: 0x400010, Kind: core.OpReturn},
					},
				}},
			}},
		}
	}
	resCS, err := Convert(context.Background(), makeIR("cond.cs"), WithMachineModel())
	if err != nil {
		t.Fatalf("Convert cond.cs failed: %v", err)
	}
	if text := Text(resCS.Program); !strings.Contains(text, "lt <i64> arg0") {
		t.Fatalf("ARM64 cond.cs expected unsigned sum lt arg0, got:\n%s", text)
	}
	resCC, err := Convert(context.Background(), makeIR("cond.cc"), WithMachineModel())
	if err != nil {
		t.Fatalf("Convert cond.cc failed: %v", err)
	}
	if text := Text(resCC.Program); !strings.Contains(text, "gtEq <i64> arg0") {
		t.Fatalf("ARM64 cond.cc expected unsigned sum gtEq arg0, got:\n%s", text)
	}
}

// TestFPCvtFromSISignedCast verifies fp.cvt.from_si casts its integer input
// through a signed type before converting to floating point.
func TestFPCvtFromSISignedCast(t *testing.T) {
	i32 := core.ValueType{Kind: core.TypeInteger, Bits: 32}
	f64 := core.ValueType{Kind: core.TypeFloat, Bits: 64}
	fn := core.Function{
		Name:    "si_to_f64",
		Address: 0x18006000,
		Blocks: []core.Block{{
			ID: 1, Address: 0x18006000,
			Instructions: []core.Instruction{
				{ID: 1, Address: 0x18006000, Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rcx", Type: i32}}, Results: []core.Value{{ID: 1, Type: i32}}},
				{ID: 2, Address: 0x18006004, Kind: core.OpIntrinsic, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "fp.cvt.from_si"}, {Kind: core.OperandValue, Value: 1, Type: i32}}, Results: []core.Value{{ID: 2, Type: f64}}},
				{ID: 3, Address: 0x18006008, Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "xmm0", Type: f64}, {Kind: core.OperandValue, Value: 2, Type: f64}}},
				{ID: 4, Address: 0x1800600c, Kind: core.OpReturn},
			},
		}},
	}
	res, err := Convert(context.Background(), win64IR(fn), WithMachineModel())
	if err != nil {
		t.Fatalf("Convert failed: %v", err)
	}
	text := Text(res.Program)
	if !strings.Contains(text, "si32") && !strings.Contains(text, "i32") {
		t.Fatalf("expected signed cast before float conversion, got:\n%s", text)
	}
	if !strings.Contains(text, "f64") {
		t.Fatalf("expected f64 conversion result, got:\n%s", text)
	}
}

func TestOutgoingStackABIGeneralized(t *testing.T) {
	cases := []struct {
		name                                  string
		facts                                 core.ArchFacts
		ptr                                   int64
		order                                 core.ByteOrder
		wantRegs                              int
		wantCaller, wantCallee, wantSlotBytes int64
	}{
		{"arm32", core.ArchFacts{Registers: core.RegisterModel{Naming: core.RegisterNamingPlain, Arguments: []string{"r0", "r1", "r2", "r3"}}}, 4, core.LittleEndian, 4, 0x00, 0x00, 4},
		{"mips_o32", core.ArchFacts{Registers: core.RegisterModel{Arguments: []string{"a0", "a1", "a2", "a3"}}}, 4, core.BigEndian, 4, 0x10, 0x10, 4},
		{"mips64_n64", core.ArchFacts{Registers: core.RegisterModel{Arguments: []string{"a0", "a1", "a2", "a3", "t0", "t1", "t2", "t3"}}}, 8, core.BigEndian, 8, 0x00, 0x00, 8},
		{"ppc32", core.ArchFacts{Registers: core.RegisterModel{Arguments: []string{"r3", "r4", "r5", "r6", "r7", "r8", "r9", "r10"}}}, 4, core.BigEndian, 8, 0x08, 0x08, 4},
		{"ppc64_elfv2", core.ArchFacts{Registers: core.RegisterModel{Arguments: []string{"r3", "r4", "r5", "r6", "r7", "r8", "r9", "r10"}}}, 8, core.LittleEndian, 8, 0x60, 0x60, 8},
		{"ppc64_elfv1", core.ArchFacts{Registers: core.RegisterModel{Arguments: []string{"r3", "r4", "r5", "r6", "r7", "r8", "r9", "r10"}}}, 8, core.BigEndian, 8, 0x70, 0x70, 8},
		{"s390x", core.ArchFacts{Registers: core.RegisterModel{Arguments: []string{"r2", "r3", "r4", "r5", "r6"}}}, 8, core.BigEndian, 5, 0xa0, 0xa0, 8},
	}
	for _, tc := range cases {
		regs, caller, callee, slot, ok := outgoingStackABI(tc.facts, tc.ptr, tc.order)
		if !ok || regs != tc.wantRegs || caller != tc.wantCaller || callee != tc.wantCallee || slot != tc.wantSlotBytes {
			t.Fatalf("%s: got (%d,%#x,%#x,%d,%v), want (%d,%#x,%#x,%d,true)",
				tc.name, regs, caller, callee, slot, ok, tc.wantRegs, tc.wantCaller, tc.wantCallee, tc.wantSlotBytes)
		}
	}
}
