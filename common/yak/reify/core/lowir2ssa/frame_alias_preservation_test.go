package lowir2ssa

import (
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa/pass"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestFrameSlotPreservedAcrossHeapWriteButInvalidatedOnLocalEscape(t *testing.T) {
	ctx := context.Background()

	// 1. -O0 style: p = malloc(16); [rsp-8] = p; p[0] = 'A'; free([rsp-8]); return *[rsp-8]
	// The heap write p[0] = 'A' must NOT invalidate the non-escaping frame slot [rsp-8].
	t.Run("HeapWritePreservesNonEscapingFrameSlot", func(t *testing.T) {
		fn := core.Function{
			Name:    "o0_heap_uaf",
			Address: 0x1000,
			Blocks: []core.Block{{
				ID:      1,
				Address: 0x1000,
				Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rsp", 64)),
					dConst(2, 8, 64, 0x1002),
					{Kind: core.OpSub, Address: 0x1004, Operands: []core.Operand{dOpVal(1, 64), dOpVal(2, 64)}, Results: []core.Value{{ID: 3, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}},
					dConst(4, 16, 64, 0x1006),
					{Kind: core.OpCall, Address: 0x1008, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "malloc"}, dOpVal(4, 64)}, Results: []core.Value{{ID: 5, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}, Effects: core.EffectCall | core.EffectUnknown},
					// Store p into private frame slot [rsp-8].
					{Kind: core.OpStore, Address: 0x100c, Operands: []core.Operand{dOpVal(3, 64), dOpVal(5, 64)}, Effects: core.EffectWriteMemory},
					// Load p from [rsp-8] and write p[0] = 'A'.
					{Kind: core.OpLoad, Address: 0x1010, Operands: []core.Operand{dOpVal(3, 64)}, Results: []core.Value{{ID: 6, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}, Effects: core.EffectReadMemory},
					dConst(7, 0x41, 8, 0x1012),
					{Kind: core.OpStore, Address: 0x1014, Operands: []core.Operand{dOpVal(6, 64), dOpVal(7, 8)}, Effects: core.EffectWriteMemory},
					// Reload p from [rsp-8] and call free(p) — must still forward malloc result!
					{Kind: core.OpLoad, Address: 0x1018, Operands: []core.Operand{dOpVal(3, 64)}, Results: []core.Value{{ID: 8, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}, Effects: core.EffectReadMemory},
					{Kind: core.OpCall, Address: 0x101c, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "free"}, dOpVal(8, 64)}, Effects: core.EffectCall | core.EffectUnknown},
					// Reload p again and read p[0].
					{Kind: core.OpLoad, Address: 0x1020, Operands: []core.Operand{dOpVal(3, 64)}, Results: []core.Value{{ID: 9, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}, Effects: core.EffectReadMemory},
					{Kind: core.OpLoad, Address: 0x1024, Operands: []core.Operand{dOpVal(9, 64)}, Results: []core.Value{{ID: 10, Type: core.ValueType{Kind: core.TypeInteger, Bits: 8}}}, Effects: core.EffectReadMemory},
					dInst(core.OpReturn, 0, 8, 0x1028, dOpVal(10, 8)),
				},
			}},
		}
		res, err := Convert(ctx, amd64LowIR(fn),
			WithProgramCache(ssa.ProgramCacheMemory),
			WithLowIRPasses(pass.PassDropUnreachable),
		)
		if err != nil {
			t.Fatalf("Convert failed: %v", err)
		}
		defer res.Program.Close()

		var mallocCall, freeCall *ssa.Call
		res.Program.EachFunction(func(f *ssa.Function) {
			if f == nil || f.GetName() != "o0_heap_uaf" {
				return
			}
			for _, bid := range f.Blocks {
				blk, _ := f.GetBasicBlockByID(bid)
				for _, iid := range blk.Insts {
					inst, ok := f.GetInstructionById(iid)
					if !ok {
						continue
					}
					call, ok := inst.(*ssa.Call)
					if !ok {
						continue
					}
					m, ok := f.GetValueById(call.Method)
					if !ok || m == nil {
						continue
					}
					switch m.GetName() {
					case "malloc":
						mallocCall = call
					case "free":
						freeCall = call
					}
				}
			}
		})
		if mallocCall == nil || freeCall == nil {
			t.Fatalf("missing malloc/free call in SSA:\n%s", Text(res.Program))
		}
		if len(freeCall.Args) == 0 || freeCall.Args[0] != mallocCall.GetId() {
			t.Fatalf("free arg = %v, want malloc id %d (frame slot was clobbered by heap write)\n%s",
				freeCall.Args, mallocCall.GetId(), Text(res.Program))
		}
	})

	// 2. Local stack pointer alias WITHOUT any OpCall:
	//    int x = 1; int *q = &x; *q = 2; return x;
	// Because &x is stored into memory (q), *q = 2 MUST invalidate [rsp-4] so
	// return x reloads from memory instead of folding stale constant 1.
	t.Run("LocalStackPointerAliasInvalidatesFrameWithoutCall", func(t *testing.T) {
		fn := core.Function{
			Name:    "local_ptr_alias",
			Address: 0x2000,
			Blocks: []core.Block{{
				ID:      1,
				Address: 0x2000,
				Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x2000, dOpReg("rsp", 64)),
					dConst(2, 4, 64, 0x2002),
					{Kind: core.OpSub, Address: 0x2004, Operands: []core.Operand{dOpVal(1, 64), dOpVal(2, 64)}, Results: []core.Value{{ID: 3, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}}, // &x = rsp-4
					dConst(4, 16, 64, 0x2006),
					{Kind: core.OpSub, Address: 0x2008, Operands: []core.Operand{dOpVal(1, 64), dOpVal(4, 64)}, Results: []core.Value{{ID: 5, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}}, // &q = rsp-16
					// x = 1
					dConst(6, 1, 32, 0x200a),
					{Kind: core.OpStore, Address: 0x200c, Operands: []core.Operand{dOpVal(3, 64), dOpVal(6, 32)}, Effects: core.EffectWriteMemory},
					// q = &x
					{Kind: core.OpStore, Address: 0x2010, Operands: []core.Operand{dOpVal(5, 64), dOpVal(3, 64)}, Effects: core.EffectWriteMemory},
					// *q = 2 (via opaque pointer loaded from q, or indirect value)
					{Kind: core.OpLoad, Address: 0x2014, Operands: []core.Operand{dOpVal(5, 64)}, Results: []core.Value{{ID: 7, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}, Effects: core.EffectReadMemory},
					// Force memorySlotOther by adding 0 from a parameter register.
					dInst(core.OpReadRegister, 8, 64, 0x2016, dOpReg("rdi", 64)),
					{Kind: core.OpAdd, Address: 0x2018, Operands: []core.Operand{dOpVal(7, 64), dOpVal(8, 64)}, Results: []core.Value{{ID: 9, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}},
					dConst(10, 2, 32, 0x201a),
					{Kind: core.OpStore, Address: 0x201c, Operands: []core.Operand{dOpVal(9, 64), dOpVal(10, 32)}, Effects: core.EffectWriteMemory},
					// return x — must NOT fold to stale constant 1!
					{Kind: core.OpLoad, Address: 0x2020, Operands: []core.Operand{dOpVal(3, 64)}, Results: []core.Value{{ID: 11, Type: core.ValueType{Kind: core.TypeInteger, Bits: 32}}}, Effects: core.EffectReadMemory},
					dInst(core.OpReturn, 0, 32, 0x2024, dOpVal(11, 32)),
				},
			}},
		}
		res, err := Convert(ctx, amd64LowIR(fn),
			WithProgramCache(ssa.ProgramCacheMemory),
			WithMachineModel(),
			WithLowIRPasses(pass.PassDropUnreachable),
		)
		if err != nil {
			t.Fatalf("Convert failed: %v", err)
		}
		defer res.Program.Close()
		var ssaFn *ssa.Function
		res.Program.Funcs.ForEach(func(_ string, f *ssa.Function) bool {
			if f != nil && f.GetName() == "local_ptr_alias" {
				ssaFn = f
				return false
			}
			return true
		})
		if ssaFn == nil {
			t.Fatal("missing local_ptr_alias function")
		}
		reloaded := false
		for _, eff := range res.Machine.Effects[ssaFn] {
			if eff.Kind == ssamachine.Load {
				if n, ok := ssa.EvalConstIntValue(eff.Result); ok && n == 1 {
					t.Fatalf("load of x folded to stale constant 1 after *q = 2:\n%s", Text(res.Program))
				}
				reloaded = true
			}
		}
		if !reloaded {
			t.Fatalf("expected reload of x after aliasing store:\n%s", Text(res.Program))
		}
	})

	// 3. Indexed stack write without storing &arr to memory and without any OpCall:
	//    arr[0] = 1; arr[i] = 2; return arr[0];
	// Because arr + i is not a proven non-frame pointer, arr[i] = 2 MUST invalidate [rsp-32].
	t.Run("IndexedStackStoreInvalidatesFrameSlot", func(t *testing.T) {
		fn := core.Function{
			Name:    "indexed_stack_alias",
			Address: 0x3000,
			Blocks: []core.Block{{
				ID:      1,
				Address: 0x3000,
				Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x3000, dOpReg("rsp", 64)),
					dConst(2, 32, 64, 0x3002),
					{Kind: core.OpSub, Address: 0x3004, Operands: []core.Operand{dOpVal(1, 64), dOpVal(2, 64)}, Results: []core.Value{{ID: 3, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}}, // &arr[0]
					dConst(4, 1, 32, 0x3006),
					{Kind: core.OpStore, Address: 0x3008, Operands: []core.Operand{dOpVal(3, 64), dOpVal(4, 32)}, Effects: core.EffectWriteMemory},
					// addr = &arr[0] + rdi
					dInst(core.OpReadRegister, 5, 64, 0x300a, dOpReg("rdi", 64)),
					{Kind: core.OpAdd, Address: 0x300c, Operands: []core.Operand{dOpVal(3, 64), dOpVal(5, 64)}, Results: []core.Value{{ID: 6, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}},
					dConst(7, 2, 32, 0x300e),
					{Kind: core.OpStore, Address: 0x3010, Operands: []core.Operand{dOpVal(6, 64), dOpVal(7, 32)}, Effects: core.EffectWriteMemory},
					{Kind: core.OpLoad, Address: 0x3014, Operands: []core.Operand{dOpVal(3, 64)}, Results: []core.Value{{ID: 8, Type: core.ValueType{Kind: core.TypeInteger, Bits: 32}}}, Effects: core.EffectReadMemory},
					dInst(core.OpReturn, 0, 32, 0x3018, dOpVal(8, 32)),
				},
			}},
		}
		res, err := Convert(ctx, amd64LowIR(fn),
			WithProgramCache(ssa.ProgramCacheMemory),
			WithMachineModel(),
			WithLowIRPasses(pass.PassDropUnreachable),
		)
		if err != nil {
			t.Fatalf("Convert failed: %v", err)
		}
		defer res.Program.Close()
		var ssaFn *ssa.Function
		res.Program.Funcs.ForEach(func(_ string, f *ssa.Function) bool {
			if f != nil && f.GetName() == "indexed_stack_alias" {
				ssaFn = f
				return false
			}
			return true
		})
		if ssaFn == nil {
			t.Fatal("missing indexed_stack_alias function")
		}
		reloaded := false
		for _, eff := range res.Machine.Effects[ssaFn] {
			if eff.Kind == ssamachine.Load {
				if n, ok := ssa.EvalConstIntValue(eff.Result); ok && n == 1 {
					t.Fatalf("arr[0] folded to stale constant 1 after arr[i] = 2:\n%s", Text(res.Program))
				}
				reloaded = true
			}
		}
		if !reloaded {
			t.Fatalf("expected reload of arr[0] after indexed stack write:\n%s", Text(res.Program))
		}
	})
}
