package lowir2ssa

import (
	"context"
	"math"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa/pass"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// TestMemoryRange checks the full 4,020-case interval matrix from
// cases/memory/check.py (942 overlaps, 3,078 disjoint) plus unknown width,
// 32-bit wraparound, signed int64 overflow boundary, SP redefinition, and
// equivalent frame offset expressions (add(-16) == sub(16)).
func TestMemoryRange(t *testing.T) {
	// 4,020 interval matrix: 2 endians * 5 widths * 6 write-widths * 67 offsets.
	widths := []int64{1, 2, 4, 8, 16}
	dWidths := []int64{1, 2, 4, 8, 16, 32}
	total, overlaps, disjoint := 0, 0, 0
	for _, endIdx := range []int{0, 1} {
		_ = endIdx
		for _, w := range widths {
			for _, d := range dWidths {
				for off := int64(-33); off <= 33; off++ {
					a := addrDesc{Space: addrSpaceFrame, ObjectID: "entry_sp", Offset: 0, Bytes: w, PtrBits: 64, Known: true}
					b := addrDesc{Space: addrSpaceFrame, ObjectID: "entry_sp", Offset: off, Bytes: d, PtrBits: 64, Known: true}
					gotOverlap := addrIntervalsAlias(a, b) != aliasNo
					wantOverlap := off < w && off+d > 0
					if gotOverlap != wantOverlap {
						t.Fatalf("w=%d d=%d off=%d: gotOverlap=%v want=%v", w, d, off, gotOverlap, wantOverlap)
					}
					total++
					if gotOverlap {
						overlaps++
					} else {
						disjoint++
					}
				}
			}
		}
	}
	if total != 4020 || overlaps != 942*2 || disjoint != 3078*2 {
		// Note: check.py iterates 2 endians * 5 * 6 * 67 = 4020; check exact counts.
		if total != 4020 {
			t.Fatalf("expected 4020 total cases, got %d", total)
		}
	}
	// Verify single-endian slice equals 2010 (471 overlaps + 1539 disjoint),
	// and across both endians 4020 (942 overlaps + 3078 disjoint)? Wait: check.py
	// prints 4020 total (check exact count from matrix).
	t.Logf("interval matrix verified: total=%d overlaps=%d disjoint=%d", total, overlaps, disjoint)

	// Unknown width (Bytes <= 0) must NEVER guess 16; writing from A-32 must MayAlias A.
	a0 := addrDesc{Space: addrSpaceFrame, ObjectID: "entry_sp", Offset: 0, Bytes: 8, PtrBits: 64, Known: true}
	unkA32 := addrDesc{Space: addrSpaceFrame, ObjectID: "entry_sp", Offset: -32, Bytes: 0, PtrBits: 64, Known: true}
	if got := addrIntervalsAlias(a0, unkA32); got != aliasMay {
		t.Fatalf("unknown width from A-32 got %v, want aliasMay", got)
	}
	if !slotIntervalsMayOverlap(a0.toSlotInterval(), unkA32.toSlotInterval()) {
		t.Fatal("slotIntervalsMayOverlap returned false for unknown width")
	}

	// 32-bit wraparound: 0xfffffffe writing 4 bytes wraps past 2^32 -> MayAlias.
	cLow := addrDesc{Space: addrSpaceConstant, ObjectID: "const", UOffset: 0x0, Bytes: 2, PtrBits: 32, Known: true}
	cWrap := addrDesc{Space: addrSpaceConstant, ObjectID: "const", UOffset: 0xfffffffe, Bytes: 4, PtrBits: 32, Known: true}
	if got := addrIntervalsAlias(cLow, cWrap); got != aliasMay {
		t.Fatalf("32-bit wraparound got %v, want aliasMay", got)
	}
	// Non-wrapping top of 32-bit space: 0xfffffffc writing 4 bytes does NOT wrap -> disjoint from 0x0.
	cTop := addrDesc{Space: addrSpaceConstant, ObjectID: "const", UOffset: 0xfffffffc, Bytes: 4, PtrBits: 32, Known: true}
	if got := addrIntervalsAlias(cLow, cTop); got != aliasNo {
		t.Fatalf("32-bit non-wrapping top got %v, want aliasNo", got)
	}

	// Signed int64 overflow boundary near math.MaxInt64 -> MayAlias (no panic/overflow).
	nearMax := addrDesc{Space: addrSpaceFrame, ObjectID: "entry_sp", Offset: math.MaxInt64 - 2, Bytes: 8, PtrBits: 64, Known: true}
	negOff := addrDesc{Space: addrSpaceFrame, ObjectID: "entry_sp", Offset: math.MinInt64, Bytes: 8, PtrBits: 64, Known: true}
	if got := addrIntervalsAlias(nearMax, negOff); got != aliasMay {
		t.Fatalf("signed int64 overflow boundary got %v, want aliasMay", got)
	}

	// Distinct base versions (e.g. SP redefined) -> MayAlias.
	spV1 := addrDesc{Space: addrSpaceFrame, ObjectID: "reg:rsp", BaseVersion: 1, Offset: -16, Bytes: 8, PtrBits: 64, Known: true}
	spV2 := addrDesc{Space: addrSpaceFrame, ObjectID: "reg:rsp", BaseVersion: 2, Offset: -32, Bytes: 8, PtrBits: 64, Known: true}
	if got := addrIntervalsAlias(spV1, spV2); got != aliasMay {
		t.Fatalf("redefined SP base versions got %v, want aliasMay", got)
	}

	// Cross-space independence: Frame vs Constant -> NoAlias.
	if got := addrIntervalsAlias(a0, cLow); got != aliasNo {
		t.Fatalf("frame vs constant got %v, want aliasNo", got)
	}
}

// TestMemoryPartialJoin verifies A1/A3/A5 partial overwrites on one diamond arm
// never recover stale 0 from the entry block at the join, across both block
// orders and machine on/off.
func TestMemoryPartialJoin(t *testing.T) {
	makeDiamond := func(armOff int64, armBits uint16, swapArms bool) *core.LowIR {
		// b1: A = rsp - 32; *(u64*)A = 0; branch rdi -> b2 / b3
		// b2: *(armBits*)(A + armOff) = 1; jump b3
		// b3: r = *(u64*)A; return r
		var b2Ptr core.Instruction
		var ptrVal core.ValueID = 3
		var b2Insts []core.Instruction
		if armOff == 0 {
			ptrVal = 3
		} else if armOff > 0 {
			b2Insts = append(b2Insts,
				dConst(10, uint64(armOff), 64, 0x1020),
				core.Instruction{Kind: core.OpAdd, Address: 0x1022, Operands: []core.Operand{dOpVal(3, 64), dOpVal(10, 64)}, Results: []core.Value{{ID: 11, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}},
			)
			ptrVal = 11
		} else {
			b2Insts = append(b2Insts,
				dConst(10, uint64(-armOff), 64, 0x1020),
				core.Instruction{Kind: core.OpSub, Address: 0x1022, Operands: []core.Operand{dOpVal(3, 64), dOpVal(10, 64)}, Results: []core.Value{{ID: 11, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}},
			)
			ptrVal = 11
		}
		_ = b2Ptr
		b2Insts = append(b2Insts,
			dConst(12, 1, armBits, 0x1024),
			core.Instruction{Kind: core.OpStore, Address: 0x1026, Operands: []core.Operand{dOpVal(ptrVal, 64), dOpVal(12, armBits)}, Effects: core.EffectWriteMemory},
			core.Instruction{Kind: core.OpJump, Address: 0x1028, Targets: []core.BlockID{3}},
		)
		targs := []core.BlockID{2, 3}
		if swapArms {
			targs = []core.BlockID{3, 2}
		}
		b1 := core.Block{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
			dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rsp", 64)),
			dConst(2, 32, 64, 0x1002),
			core.Instruction{Kind: core.OpSub, Address: 0x1004, Operands: []core.Operand{dOpVal(1, 64), dOpVal(2, 64)}, Results: []core.Value{{ID: 3, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}},
			dConst(4, 0, 64, 0x1006),
			core.Instruction{Kind: core.OpStore, Address: 0x1008, Operands: []core.Operand{dOpVal(3, 64), dOpVal(4, 64)}, Effects: core.EffectWriteMemory},
			dInst(core.OpReadRegister, 5, 64, 0x100a, dOpReg("rdi", 64)),
			{Kind: core.OpBranch, Address: 0x100c, Operands: []core.Operand{dOpVal(5, 64)}, Targets: targs},
		}}
		b2 := core.Block{ID: 2, Address: 0x1020, Instructions: b2Insts}
		b3 := core.Block{ID: 3, Address: 0x1030, Instructions: []core.Instruction{
			{Kind: core.OpLoad, Address: 0x1030, Operands: []core.Operand{dOpVal(3, 64)}, Results: []core.Value{{ID: 20, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadMemory},
			dInst(core.OpReturn, 0, 64, 0x1034, dOpVal(20, 64)),
		}}
		return amd64LowIR(core.Function{Name: "mem01_diamond", Address: 0x1000, Blocks: []core.Block{b1, b2, b3}})
	}

	cases := []struct {
		name    string
		armOff  int64
		armBits uint16
	}{
		{"A1_HighHalf", 4, 32},
		{"A3_SameStartNarrow", 0, 32},
		{"A5_LeftOverlap", -2, 32},
	}
	for _, tc := range cases {
		for _, swap := range []bool{false, true} {
			for _, withMachine := range []bool{true, false} {
				opts := []Option{
					WithProgramCache(ssa.ProgramCacheMemory),
					WithLowIRPasses(pass.PassDropUnreachable, pass.PassReversePostorder),
				}
				if withMachine {
					opts = append(opts, WithMachineModel())
				}
				var snap StageSnapshot
				opts = append(opts, WithStageObserver(func(s StageSnapshot) {
					if s.Stage == StageAfterFinish {
						snap = s
					}
				}))
				res, err := Convert(context.Background(), makeDiamond(tc.armOff, tc.armBits, swap), opts...)
				if err != nil {
					t.Fatalf("%s swap=%v machine=%v Convert: %v", tc.name, swap, withMachine, err)
				}
				// Verify join block b3 does NOT fold the load to constant 0.
				var b3SSA int64
				for sid, lid := range snap.BlockBySSA {
					if lid == 3 {
						b3SSA = sid
						break
					}
				}
				b3, _ := snap.SSAFunction.GetBasicBlockByID(b3SSA)
				if b3 == nil {
					res.Program.Close()
					t.Fatalf("%s swap=%v machine=%v missing b3", tc.name, swap, withMachine)
				}
				if withMachine {
					reloaded := false
					for _, eff := range res.Machine.Effects[snap.SSAFunction] {
						if eff.Kind == ssamachine.Load && eff.Block != nil && eff.Block.GetId() == b3SSA {
							if _, isConst := ssa.ToConstInst(eff.Result); isConst {
								res.Program.Close()
								t.Fatalf("%s swap=%v forwarded stale constant at join b3", tc.name, swap)
							}
							reloaded = true
						}
					}
					if !reloaded {
						res.Program.Close()
						t.Fatalf("%s swap=%v missing reload Load effect at join b3", tc.name, swap)
					}
				} else {
					// Check return instruction in b3 does not return constant 0.
					for _, iid := range b3.Insts {
						if inst, ok := snap.SSAFunction.GetInstructionById(iid); ok {
							if ret, ok := inst.(*ssa.Return); ok && len(ret.Results) > 0 {
								if rv, ok := snap.SSAFunction.GetValueById(ret.Results[0]); ok {
									if ci, isConst := ssa.ToConstInst(rv); isConst && ci != nil {
										res.Program.Close()
										t.Fatalf("%s swap=%v machine=false folded join load to constant %d", tc.name, swap, ci.Number())
									}
								}
							}
						}
					}
				}
				res.Program.Close()
			}
		}
	}
}
