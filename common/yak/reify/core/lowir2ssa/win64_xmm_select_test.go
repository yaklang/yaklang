package lowir2ssa

import (
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestWin64XMMCallCaptureAndNativeSelect(t *testing.T) {
	f64 := core.ValueType{Kind: core.TypeFloat, Bits: 64}
	i64 := core.ValueType{Kind: core.TypeInteger, Bits: 64}
	b1 := core.ValueType{Kind: core.TypeInteger, Bits: 1}

	ir := &core.LowIR{
		Target: core.Target{OS: core.OSWindows, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Frame:  core.FrameModel{StackPointer: "rsp", FramePointer: "rbp"},
		Registers: core.RegisterModel{
			Width:     64,
			Naming:    core.RegisterNamingX86,
			Arguments: []string{"rcx", "rdx", "r8", "r9"},
			Return:    "rax",
		},
		Functions: []core.Function{
			{
				Name:    "callee_fp",
				Address: 0x140001000,
				Blocks: []core.Block{{
					ID:      1,
					Address: 0x140001000,
					Instructions: []core.Instruction{
						{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "xmm0", Type: f64}}, Results: []core.Value{{ID: 1, Type: f64}}, Address: 0x140001000},
						{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "xmm1", Type: f64}}, Results: []core.Value{{ID: 2, Type: f64}}, Address: 0x140001004},
						{Kind: core.OpAdd, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: f64}, {Kind: core.OperandValue, Value: 2, Type: f64}}, Results: []core.Value{{ID: 3, Type: f64}}, Address: 0x140001008},
						{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "xmm0", Type: f64}, {Kind: core.OperandValue, Value: 3, Type: f64}}, Address: 0x14000100c},
						{Kind: core.OpReturn, Address: 0x140001010},
					},
				}},
			},
			{
				Name:    "caller_fn",
				Address: 0x140001100,
				Blocks: []core.Block{{
					ID:      1,
					Address: 0x140001100,
					Instructions: []core.Instruction{
						{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rcx", Type: i64}}, Results: []core.Value{{ID: 10, Type: i64}}, Address: 0x140001100},
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: int64Lit(0x3ff0000000000000), Type: f64}}, Results: []core.Value{{ID: 11, Type: f64}}, Address: 0x140001104},
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: int64Lit(0x4000000000000000), Type: f64}}, Results: []core.Value{{ID: 12, Type: f64}}, Address: 0x140001108},
						{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "xmm0", Type: f64}, {Kind: core.OperandValue, Value: 11, Type: f64}}, Address: 0x14000110c},
						{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "xmm1", Type: f64}, {Kind: core.OperandValue, Value: 12, Type: f64}}, Address: 0x140001110},
						{Kind: core.OpCall, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "callee_fp", Type: i64}}, Address: 0x140001114},
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: int64Lit(1), Type: b1}}, Results: []core.Value{{ID: 13, Type: b1}}, Address: 0x140001118},
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: int64Lit(42), Type: i64}}, Results: []core.Value{{ID: 14, Type: i64}}, Address: 0x14000111c},
						{Kind: core.OpSelect, Operands: []core.Operand{
							{Kind: core.OperandValue, Value: 13, Type: b1},
							{Kind: core.OperandValue, Value: 14, Type: i64},
							{Kind: core.OperandValue, Value: 10, Type: i64},
						}, Results: []core.Value{{ID: 15, Type: i64}}, Address: 0x140001120},
						{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: i64}, {Kind: core.OperandValue, Value: 15, Type: i64}}, Address: 0x140001124},
						{Kind: core.OpReturn, Address: 0x140001128},
					},
				}},
			},
		},
	}

	res, err := Convert(context.Background(), ir, WithLivenessPrune(true), WithSimplifyPhis(true), WithNativeSelect(true))
	if err != nil {
		t.Fatalf("Convert failed: %v", err)
	}
	caller, ok := res.Program.Funcs.Get("caller_fn")
	if !ok || caller == nil {
		t.Fatal("missing caller_fn")
	}
	foundFPArgs := false
	foundSelectCall := false
	for _, bid := range caller.Blocks {
		blk, okB := caller.GetBasicBlockByID(bid)
		if !okB || blk == nil {
			continue
		}
		for _, id := range blk.Insts {
			val, okV := caller.GetValueById(id)
			if !okV || val == nil {
				continue
			}
			call, okC := ssa.ToCall(val)
			if !okC || call == nil {
				continue
			}
			method, _ := caller.GetValueById(call.Method)
			if method == nil {
				continue
			}
			switch method.GetName() {
			case "callee_fp":
				if len(call.Args) != 2 {
					t.Fatalf("callee_fp call args = %d, want 2", len(call.Args))
				}
				for _, aid := range call.Args {
					av, _ := caller.GetValueById(aid)
					if av == nil || av.GetType() == nil || !strings.HasPrefix(av.GetType().String(), "f") {
						t.Fatalf("callee_fp arg type = %v, want float (xmm)", av.GetType())
					}
				}
				foundFPArgs = true
			case "__reify_select":
				if len(call.Args) != 3 {
					t.Fatalf("__reify_select args = %d, want 3", len(call.Args))
				}
				foundSelectCall = true
			}
		}
	}
	if !foundFPArgs || !foundSelectCall {
		t.Fatalf("foundFPArgs=%v foundSelectCall=%v", foundFPArgs, foundSelectCall)
	}
}

func TestWin64XMMCallCaptureIgnoresCalleeZeroIdiom(t *testing.T) {
	f64 := core.ValueType{Kind: core.TypeFloat, Bits: 64}
	i64 := core.ValueType{Kind: core.TypeInteger, Bits: 64}
	i32 := core.ValueType{Kind: core.TypeInteger, Bits: 32}

	ir := &core.LowIR{
		Target: core.Target{OS: core.OSWindows, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Frame:  core.FrameModel{StackPointer: "rsp", FramePointer: "rbp"},
		Registers: core.RegisterModel{
			Width:     64,
			Naming:    core.RegisterNamingX86,
			Arguments: []string{"rcx", "rdx", "r8", "r9"},
			Return:    "rax",
		},
		Functions: []core.Function{
			{
				Name:    "helper_int2",
				Address: 0x140000900,
				Blocks: []core.Block{{
					ID:      1,
					Address: 0x140000900,
					Instructions: []core.Instruction{
						{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rcx", Type: i64}}, Results: []core.Value{{ID: 1, Type: i64}}, Address: 0x140000900},
						{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rdx", Type: i64}}, Results: []core.Value{{ID: 2, Type: i64}}, Address: 0x140000904},
						{Kind: core.OpXor, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: i64}, {Kind: core.OperandValue, Value: 2, Type: i64}}, Results: []core.Value{{ID: 3, Type: i64}}, Address: 0x140000908},
						{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rax", Type: i64}, {Kind: core.OperandValue, Value: 3, Type: i64}}, Address: 0x14000090c},
						{Kind: core.OpReturn, Address: 0x140000910},
					},
				}},
			},
			{
				Name:    "callee_nan_check",
				Address: 0x140001500,
				Blocks: []core.Block{{
					ID:      1,
					Address: 0x140001500,
					Instructions: []core.Instruction{
						{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "xmm0", Type: f64}}, Results: []core.Value{{ID: 1, Type: f64}}, Address: 0x140001504},
						// xor edx, edx at a single instruction address before edx is written
						{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "edx", Type: i32}}, Results: []core.Value{{ID: 2, Type: i32}}, Address: 0x140001516},
						{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "edx", Type: i32}}, Results: []core.Value{{ID: 3, Type: i32}}, Address: 0x140001516},
						{Kind: core.OpXor, Operands: []core.Operand{{Kind: core.OperandValue, Value: 2, Type: i32}, {Kind: core.OperandValue, Value: 3, Type: i32}}, Results: []core.Value{{ID: 4, Type: i32}}, Address: 0x140001516},
						{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "edx", Type: i32}, {Kind: core.OperandValue, Value: 4, Type: i32}}, Address: 0x140001516},
						// xor r8d, r8d as well
						{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "r8l", Type: i32}}, Results: []core.Value{{ID: 5, Type: i32}}, Address: 0x140001542},
						{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "r8l", Type: i32}}, Results: []core.Value{{ID: 6, Type: i32}}, Address: 0x140001542},
						{Kind: core.OpXor, Operands: []core.Operand{{Kind: core.OperandValue, Value: 5, Type: i32}, {Kind: core.OperandValue, Value: 6, Type: i32}}, Results: []core.Value{{ID: 7, Type: i32}}, Address: 0x140001542},
						{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "r8l", Type: i32}, {Kind: core.OperandValue, Value: 7, Type: i32}}, Address: 0x140001542},
						{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "xmm1", Type: f64}}, Results: []core.Value{{ID: 8, Type: f64}}, Address: 0x140001530},
						{Kind: core.OpAdd, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: f64}, {Kind: core.OperandValue, Value: 8, Type: f64}}, Results: []core.Value{{ID: 9, Type: f64}}, Address: 0x140001567},
						{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "xmm0", Type: f64}, {Kind: core.OperandValue, Value: 9, Type: f64}}, Address: 0x140001570},
						{Kind: core.OpReturn, Address: 0x140001583},
					},
				}},
			},
			{
				Name:    "caller_main",
				Address: 0x140001590,
				Blocks: []core.Block{{
					ID:      1,
					Address: 0x140001590,
					Instructions: []core.Instruction{
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: int64Lit(0x1234), Type: i64}}, Results: []core.Value{{ID: 20, Type: i64}}, Address: 0x1400015cb},
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: int64Lit(0x58), Type: i64}}, Results: []core.Value{{ID: 21, Type: i64}}, Address: 0x1400015d5},
						{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rcx", Type: i64}, {Kind: core.OperandValue, Value: 20, Type: i64}}, Address: 0x1400015cb},
						{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "rdx", Type: i64}, {Kind: core.OperandValue, Value: 21, Type: i64}}, Address: 0x1400015d5},
						{Kind: core.OpCall, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "helper_int2", Type: i64}}, Address: 0x1400015da},
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: int64Lit(0x3ff0000000000000), Type: f64}}, Results: []core.Value{{ID: 22, Type: f64}}, Address: 0x1400015e2},
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: int64Lit(0x4000000000000000), Type: f64}}, Results: []core.Value{{ID: 23, Type: f64}}, Address: 0x1400015e7},
						{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "xmm0", Type: f64}, {Kind: core.OperandValue, Value: 22, Type: f64}}, Address: 0x1400015e2},
						{Kind: core.OpWriteRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "xmm1", Type: f64}, {Kind: core.OperandValue, Value: 23, Type: f64}}, Address: 0x1400015e7},
						{Kind: core.OpCall, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "callee_nan_check", Type: i64}}, Address: 0x1400015ef},
						{Kind: core.OpReturn, Address: 0x140001628},
					},
				}},
			},
		},
	}

	res, err := Convert(context.Background(), ir, WithLivenessPrune(true), WithSimplifyPhis(true), WithNativeSelect(true))
	if err != nil {
		t.Fatalf("Convert failed: %v", err)
	}
	callee, ok := res.Program.Funcs.Get("callee_nan_check")
	if !ok || callee == nil {
		t.Fatal("missing callee_nan_check")
	}
	if len(callee.Params) < 2 {
		t.Fatalf("callee_nan_check params = %d, want >= 2", len(callee.Params))
	}
	for i := 0; i < 2; i++ {
		pv, _ := callee.GetValueById(callee.Params[i])
		if pv == nil || pv.GetType() == nil || !strings.HasPrefix(pv.GetType().String(), "f") {
			t.Fatalf("callee_nan_check param[%d] type = %v, want float (xmm%d)", i, pv.GetType(), i)
		}
	}

	caller, ok := res.Program.Funcs.Get("caller_main")
	if !ok || caller == nil {
		t.Fatal("missing caller_main")
	}
	foundCall := false
	for _, bid := range caller.Blocks {
		blk, okB := caller.GetBasicBlockByID(bid)
		if !okB || blk == nil {
			continue
		}
		for _, id := range blk.Insts {
			val, okV := caller.GetValueById(id)
			if !okV || val == nil {
				continue
			}
			call, okC := ssa.ToCall(val)
			if !okC || call == nil {
				continue
			}
			method, _ := caller.GetValueById(call.Method)
			if method == nil || method.GetName() != "callee_nan_check" {
				continue
			}
			if len(call.Args) != 2 {
				t.Fatalf("callee_nan_check call args = %d, want 2", len(call.Args))
			}
			for i, aid := range call.Args {
				av, _ := caller.GetValueById(aid)
				if av == nil || av.GetType() == nil || !strings.HasPrefix(av.GetType().String(), "f") {
					t.Fatalf("callee_nan_check call arg[%d] type = %v, want float (xmm%d)", i, av.GetType(), i)
				}
			}
			foundCall = true
		}
	}
	if !foundCall {
		t.Fatal("missing call to callee_nan_check in caller_main")
	}
}
