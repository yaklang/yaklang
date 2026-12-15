package lowir2ssa

import (
	"context"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa/pass"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func returnConstOf(t *testing.T, fn *ssa.Function) (int64, bool) {
	t.Helper()
	for _, bid := range fn.Blocks {
		blk, _ := fn.GetBasicBlockByID(bid)
		for _, iid := range blk.Insts {
			if inst, ok := fn.GetInstructionById(iid); ok {
				if ret, ok := inst.(*ssa.Return); ok && len(ret.Results) > 0 {
					if v, ok := fn.GetValueById(ret.Results[0]); ok {
						if ci, ok := ssa.ToConstInst(v); ok && ci != nil {
							return ci.Number(), true
						}
					}
				}
			}
		}
	}
	return 0, false
}

func firstFunc(prog *ssa.Program, name string) *ssa.Function {
	var found *ssa.Function
	prog.Funcs.ForEach(func(_ string, f *ssa.Function) bool {
		if f != nil && f.GetName() == name {
			found = f
			return false
		}
		return true
	})
	return found
}

func TestMem04SubwordEndianObservableAndShortcuts(t *testing.T) {
	ctx := context.Background()

	// D1/D2/D3: Endian-aware subword extraction (LE 0x3344, BE@0 0x1122, BE@1 0x2233) + Unknown endian reloads.
	subwordCases := []struct {
		name       string
		order      core.ByteOrder
		off        uint64
		wantConst  int64
		wantReload bool
	}{
		{"D1_LE_off0", core.LittleEndian, 0, 0x3344, false},
		{"D2_BE_off0", core.BigEndian, 0, 0x1122, false},
		{"D3_BE_off1", core.BigEndian, 1, 0x2233, false},
		{"UnknownEndianReloads", core.ByteOrder(""), 0, 0, true},
	}
	for _, tc := range subwordCases {
		t.Run(tc.name, func(t *testing.T) {
			insts := []core.Instruction{
				dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rsp", 64)),
				dConst(2, 32, 64, 0x1002),
				{Kind: core.OpSub, Address: 0x1004, Operands: []core.Operand{dOpVal(1, 64), dOpVal(2, 64)}, Results: []core.Value{{ID: 3, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}},
				dConst(4, 0x11223344, 32, 0x1006),
				{Kind: core.OpStore, Address: 0x1008, Operands: []core.Operand{dOpVal(3, 64), dOpVal(4, 32)}, Effects: core.EffectWriteMemory},
			}
			ptrID := core.ValueID(3)
			if tc.off > 0 {
				insts = append(insts,
					dConst(5, tc.off, 64, 0x100a),
					core.Instruction{Kind: core.OpAdd, Address: 0x100c, Operands: []core.Operand{dOpVal(3, 64), dOpVal(5, 64)}, Results: []core.Value{{ID: 6, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}},
				)
				ptrID = 6
			}
			insts = append(insts,
				core.Instruction{Kind: core.OpLoad, Address: 0x1010, Operands: []core.Operand{dOpVal(ptrID, 64)}, Results: []core.Value{{ID: 7, Type: core.ValueType{Kind: core.TypeInteger, Bits: 16}}}, Effects: core.EffectReadMemory},
				dInst(core.OpReturn, 0, 16, 0x1014, dOpVal(7, 16)),
			)
			ir := amd64LowIR(core.Function{Name: tc.name, Address: 0x1000, Blocks: []core.Block{{ID: 1, Address: 0x1000, Instructions: insts}}})
			ir.Target.ByteOrder = tc.order
			res, err := Convert(ctx, ir, WithProgramCache(ssa.ProgramCacheMemory), WithMachineModel(), WithLowIRPasses(pass.PassDropUnreachable))
			if err != nil {
				t.Fatalf("Convert: %v", err)
			}
			defer res.Program.Close()
			fn := firstFunc(res.Program, tc.name)
			got, isConst := returnConstOf(t, fn)
			if tc.wantReload {
				if isConst {
					t.Fatalf("expected reload for %s, got forwarded const 0x%x", tc.name, got)
				}
			} else if !isConst || got != tc.wantConst {
				t.Fatalf("%s got const=%v (0x%x), want 0x%x", tc.name, isConst, got, tc.wantConst)
			}

			// WithDisableMemoryForwarding must always reload.
			resOff, err := Convert(ctx, ir, WithProgramCache(ssa.ProgramCacheMemory), WithMachineModel(), WithDisableMemoryForwarding(), WithLowIRPasses(pass.PassDropUnreachable))
			if err != nil {
				t.Fatalf("Convert(disabled): %v", err)
			}
			defer resOff.Program.Close()
			if gotOff, isConstOff := returnConstOf(t, firstFunc(resOff.Program, tc.name)); isConstOff {
				t.Fatalf("%s with forwarding disabled still folded to const 0x%x", tc.name, gotOff)
			}
		})
	}

	// D4: two volatile loads of the same slot must BOTH emit distinct Load effects (no folding/dedup).
	t.Run("D4_DuplicateVolatileLoadsPreserved", func(t *testing.T) {
		fn := core.Function{
			Name:    "mem04_d4",
			Address: 0x1000,
			Blocks: []core.Block{{
				ID:      1,
				Address: 0x1000,
				Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rsp", 64)),
					dConst(2, 32, 64, 0x1002),
					{Kind: core.OpSub, Address: 0x1004, Operands: []core.Operand{dOpVal(1, 64), dOpVal(2, 64)}, Results: []core.Value{{ID: 3, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}},
					dConst(4, 0, 64, 0x1006),
					{Kind: core.OpStore, Address: 0x1008, Operands: []core.Operand{dOpVal(3, 64), dOpVal(4, 64)}, Effects: core.EffectWriteMemory},
					{Kind: core.OpLoad, Address: 0x100a, Operands: []core.Operand{dOpVal(3, 64)}, Results: []core.Value{{ID: 5, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadMemory | core.EffectVolatile},
					{Kind: core.OpLoad, Address: 0x100c, Operands: []core.Operand{dOpVal(3, 64)}, Results: []core.Value{{ID: 6, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadMemory | core.EffectVolatile},
					dInst(core.OpAdd, 7, 64, 0x100e, dOpVal(5, 64), dOpVal(6, 64)),
					dInst(core.OpReturn, 0, 64, 0x1010, dOpVal(7, 64)),
				},
			}},
		}
		res, err := Convert(ctx, amd64LowIR(fn), WithProgramCache(ssa.ProgramCacheMemory), WithMachineModel(), WithLowIRPasses(pass.PassDropUnreachable))
		if err != nil {
			t.Fatalf("Convert D4: %v", err)
		}
		defer res.Program.Close()
		sfn := firstFunc(res.Program, "mem04_d4")
		seenResults := map[int64]bool{}
		loads := 0
		for _, eff := range res.Machine.Effects[sfn] {
			if eff.Kind == ssamachine.Load {
				if eff.Result == nil {
					t.Fatal("nil load result")
				}
				if _, isConst := ssa.ToConstInst(eff.Result); isConst {
					t.Fatal("volatile load folded to constant")
				}
				seenResults[eff.Result.GetId()] = true
				loads++
			}
		}
		if loads != 2 || len(seenResults) != 2 {
			t.Fatalf("D4 loads=%d distinctResults=%d, want 2 and 2", loads, len(seenResults))
		}
	})

	// D5: overwritten writable global table entry must NOT forward stale pointerAt value 0.
	t.Run("D5_OverwrittenTableEntryIgnoresStalePointerAt", func(t *testing.T) {
		const tblAddr = uint64(0x601000)
		fn := core.Function{
			Name:    "mem04_d5_table",
			Address: 0x1000,
			Blocks: []core.Block{{
				ID:      1,
				Address: 0x1000,
				Instructions: []core.Instruction{
					dConst(1, tblAddr, 64, 0x1000),
					dConst(2, 7, 64, 0x1002),
					{Kind: core.OpStore, Address: 0x1004, Operands: []core.Operand{dOpVal(1, 64), dOpVal(2, 64)}, Effects: core.EffectWriteMemory},
					{Kind: core.OpLoad, Address: 0x1008, Operands: []core.Operand{dOpVal(1, 64)}, Results: []core.Value{{ID: 3, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadMemory},
					dInst(core.OpReturn, 0, 64, 0x100c, dOpVal(3, 64)),
				},
			}},
		}
		res, err := Convert(ctx, amd64LowIR(fn),
			WithProgramCache(ssa.ProgramCacheMemory),
			WithMachineModel(),
			WithPointerReader(func(addr uint64, size uint16) (uint64, bool) {
				if addr == tblAddr {
					return 0, true // initial static image value is 0!
				}
				return 0, false
			}),
			WithLowIRPasses(pass.PassDropUnreachable),
		)
		if err != nil {
			t.Fatalf("Convert D5: %v", err)
		}
		defer res.Program.Close()
		got, isConst := returnConstOf(t, firstFunc(res.Program, "mem04_d5_table"))
		if !isConst || got != 7 {
			t.Fatalf("D5 table returned const=%v val=%d, want 7 (must not return stale pointerAt 0)", isConst, got)
		}
	})

	// D6 + NarrowWriteWideRead: cross-type int->float and 4B write -> 8B read must reload.
	t.Run("D6_IntToFloatAndNarrowWriteWideReadReload", func(t *testing.T) {
		fn := core.Function{
			Name:    "mem04_d6_nw",
			Address: 0x1000,
			Blocks: []core.Block{{
				ID:      1,
				Address: 0x1000,
				Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rsp", 64)),
					dConst(2, 32, 64, 0x1002),
					{Kind: core.OpSub, Address: 0x1004, Operands: []core.Operand{dOpVal(1, 64), dOpVal(2, 64)}, Results: []core.Value{{ID: 3, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}},
					dConst(4, 0x80000000, 32, 0x1006),
					{Kind: core.OpStore, Address: 0x1008, Operands: []core.Operand{dOpVal(3, 64), dOpVal(4, 32)}, Effects: core.EffectWriteMemory},
					{Kind: core.OpLoad, Address: 0x100a, Operands: []core.Operand{dOpVal(3, 64)}, Results: []core.Value{{ID: 5, Type: core.ValueType{Kind: core.TypeFloat, Bits: 32}}}, Effects: core.EffectReadMemory},
					{Kind: core.OpLoad, Address: 0x100c, Operands: []core.Operand{dOpVal(3, 64)}, Results: []core.Value{{ID: 6, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadMemory},
					dInst(core.OpReturn, 0, 64, 0x1010, dOpVal(6, 64)),
				},
			}},
		}
		res, err := Convert(ctx, amd64LowIR(fn), WithProgramCache(ssa.ProgramCacheMemory), WithMachineModel(), WithLowIRPasses(pass.PassDropUnreachable))
		if err != nil {
			t.Fatalf("Convert D6: %v", err)
		}
		defer res.Program.Close()
		sfn := firstFunc(res.Program, "mem04_d6_nw")
		reloads := 0
		for _, eff := range res.Machine.Effects[sfn] {
			if eff.Kind == ssamachine.Load {
				if _, isConst := ssa.ToConstInst(eff.Result); isConst {
					t.Fatal("cross-type float load or wide load over narrow write falsely folded to constant")
				}
				reloads++
			}
		}
		if reloads != 2 {
			t.Fatalf("expected 2 real reloads (float + narrow-write-wide-read), got %d", reloads)
		}
	})
}
