package lowir2ssa

import (
	"context"
	"encoding/binary"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestRelinkCalleesSkipsPLTAndImportTrampolines(t *testing.T) {
	p64 := core.ValueType{Kind: core.TypePointer, Bits: 64}
	u64 := func(v uint64) []byte {
		var b [8]byte
		binary.LittleEndian.PutUint64(b[:], v)
		return b[:]
	}

	ir := &core.LowIR{
		Target: core.Target{
			OS:           core.OSDarwin,
			Architecture: core.ArchARM64,
			Bits:         64,
			ByteOrder:    core.LittleEndian,
		},
		Registers: core.RegisterModel{
			Naming:    core.RegisterNamingAArch64,
			Width:     64,
			Arguments: []string{"x0", "x1", "x2", "x3", "x4", "x5", "x6", "x7"},
			Return:    "x0",
		},
		Frame: core.FrameModel{
			StackPointer: "sp",
			FramePointer: "x29",
			StackGrowth:  -1,
		},
		Functions: []core.Function{
			// Caller comes BEFORE stubs (Mach-O __TEXT,__text before __TEXT,__stubs).
			{
				ID:       1,
				Name:     "main",
				Address:  0x100003000,
				Boundary: core.BoundarySymbol,
				Blocks: []core.Block{{
					ID:      1,
					Address: 0x100003000,
					Instructions: []core.Instruction{
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u64(0x10), Type: p64}}, Results: []core.Value{{ID: 1, Type: p64}}, Address: 0x100003000},
						{Kind: core.OpCall, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "system"}, {Kind: core.OperandValue, Value: 1, Type: p64}}, Address: 0x100003004},
						{Kind: core.OpCall, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "malloc"}, {Kind: core.OperandValue, Value: 1, Type: p64}}, Address: 0x100003008},
						{Kind: core.OpCall, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "helper"}, {Kind: core.OperandValue, Value: 1, Type: p64}}, Address: 0x10000300c},
						{Kind: core.OpReturn, Address: 0x100003010},
					},
				}},
			},
			// 1. PLT-tagged stub for system.
			{
				ID:       2,
				Name:     "system",
				Address:  0x100003f00,
				Boundary: core.BoundaryPLT,
				Blocks: []core.Block{{
					ID:      2,
					Address: 0x100003f00,
					Instructions: []core.Instruction{
						{Kind: core.OpReturn, Address: 0x100003f00},
					},
				}},
			},
			// 2. Untagged Mach-O __stubs trampoline for malloc (load GOT + indirect tail jump).
			{
				ID:       3,
				Name:     "malloc",
				Address:  0x100003f10,
				Boundary: core.BoundaryCall,
				Blocks: []core.Block{{
					ID:      3,
					Address: 0x100003f10,
					Instructions: []core.Instruction{
						{Kind: core.OpConstant, Operands: []core.Operand{{Kind: core.OperandConstant, Literal: u64(0x100008000), Type: p64}}, Results: []core.Value{{ID: 1, Type: p64}}, Address: 0x100003f10},
						{Kind: core.OpLoad, Operands: []core.Operand{{Kind: core.OperandValue, Value: 1, Type: p64}}, Results: []core.Value{{ID: 2, Type: p64}}, Effects: core.EffectReadMemory, Address: 0x100003f14},
						{Kind: core.OpJump, Operands: []core.Operand{{Kind: core.OperandValue, Value: 2, Type: p64}}, Address: 0x100003f18},
					},
				}},
			},
			// 3. Genuine local helper function (should be rebound!).
			{
				ID:       4,
				Name:     "helper",
				Address:  0x100003200,
				Boundary: core.BoundarySymbol,
				Blocks: []core.Block{{
					ID:      4,
					Address: 0x100003200,
					Instructions: []core.Instruction{
						{Kind: core.OpReadRegister, Operands: []core.Operand{{Kind: core.OperandRegister, Name: "x0", Type: p64}}, Results: []core.Value{{ID: 1, Type: p64}}, Address: 0x100003200},
						{Kind: core.OpCall, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "free"}, {Kind: core.OperandValue, Value: 1, Type: p64}}, Address: 0x100003204},
						{Kind: core.OpReturn, Address: 0x100003208},
					},
				}},
			},
		},
	}

	res, err := Convert(context.Background(), ir)
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	defer res.Program.Close()

	mainFn, ok := res.Program.Funcs.Get("main")
	if !ok || mainFn == nil {
		t.Fatal("missing main function")
	}

	callTargets := make(map[string]*ssa.Function)
	for _, bid := range mainFn.Blocks {
		block, ok := mainFn.GetBasicBlockByID(bid)
		if !ok || block == nil {
			continue
		}
		for _, iid := range block.Insts {
			inst, ok := mainFn.GetInstructionById(iid)
			if !ok || inst == nil {
				continue
			}
			call, ok := ssa.ToCall(inst)
			if !ok || call == nil {
				continue
			}
			method, ok := mainFn.GetValueById(call.Method)
			if !ok || method == nil {
				continue
			}
			if fn, ok := ssa.ToFunction(method); ok && fn != nil {
				callTargets[fn.GetName()] = fn
			}
		}
	}

	if sys := callTargets["system"]; sys == nil || !sys.IsExtern() {
		t.Fatalf("call to system must remain bound to extern stub, got %+v (extern=%v)", sys, sys != nil && sys.IsExtern())
	}
	if mal := callTargets["malloc"]; mal == nil || !mal.IsExtern() {
		t.Fatalf("call to malloc must remain bound to extern stub (not __stubs trampoline), got %+v (extern=%v)", mal, mal != nil && mal.IsExtern())
	}
	if helper := callTargets["helper"]; helper == nil || helper.IsExtern() {
		t.Fatalf("call to local helper must be rebound to local body, got %+v (extern=%v)", helper, helper != nil && helper.IsExtern())
	} else if !helper.HasUsers() {
		t.Fatal("rebound local helper must have call registered in Users")
	}
}
