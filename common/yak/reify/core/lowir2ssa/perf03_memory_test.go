package lowir2ssa

import (
	"context"
	"fmt"
	"math/rand"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func negU64(v int64) uint64 { return uint64(v) }

// buildSingleBlockDisjointStores builds a function storing S unordered disjoint
// 8-byte slots on the stack frame and reading one back.
func buildSingleBlockDisjointStores(name string, s int, partialOverlap, fullOverwrite bool) core.Function {
	rnd := rand.New(rand.NewSource(404))
	perm := rnd.Perm(s)
	var insts []core.Instruction
	valID := core.ValueID(1)
	newVal := func() core.ValueID { v := valID; valID++; return v }

	vSP := newVal()
	insts = append(insts, dInst(core.OpReadRegister, vSP, 64, 0x1000, dOpReg("rsp", 64)))
	addr := uint64(0x1010)
	for _, idx := range perm {
		off := uint64(-(idx + 1) * 8)
		vOff := newVal()
		vAddr := newVal()
		vVal := newVal()
		insts = append(insts,
			dConst(vOff, off, 64, addr),
			dInst(core.OpAdd, vAddr, 64, addr+2, dOpVal(vSP, 64), dOpVal(vOff, 64)),
			dConst(vVal, uint64(idx+100), 64, addr+4),
			dInst(core.OpStore, 0, 64, addr+6, dOpVal(vAddr, 64), dOpVal(vVal, 64)),
		)
		addr += 8
	}
	if partialOverlap && s >= 2 {
		// Store 8 bytes at offset -12 overlapping both [-16,-8) and [-8,0).
		vOff := newVal()
		vAddr := newVal()
		vVal := newVal()
		insts = append(insts,
			dConst(vOff, negU64(-12), 64, addr),
			dInst(core.OpAdd, vAddr, 64, addr+2, dOpVal(vSP, 64), dOpVal(vOff, 64)),
			dConst(vVal, 0xdeadbeef, 64, addr+4),
			dInst(core.OpStore, 0, 64, addr+6, dOpVal(vAddr, 64), dOpVal(vVal, 64)),
		)
		addr += 8
	}
	if fullOverwrite {
		// Arbitrary pointer write from rdi invalidates all slots.
		vPtr := newVal()
		vVal := newVal()
		insts = append(insts,
			dInst(core.OpReadRegister, vPtr, 64, addr, dOpReg("rdi", 64)),
			dConst(vVal, 7, 64, addr+2),
			dInst(core.OpStore, 0, 64, addr+4, dOpVal(vPtr, 64), dOpVal(vVal, 64)),
		)
		addr += 8
	}
	// Reload slot 0 (offset -8) and return.
	vOff0 := newVal()
	vAddr0 := newVal()
	vLoad := newVal()
	insts = append(insts,
		dConst(vOff0, negU64(-8), 64, addr),
		dInst(core.OpAdd, vAddr0, 64, addr+2, dOpVal(vSP, 64), dOpVal(vOff0, 64)),
		dInst(core.OpLoad, vLoad, 64, addr+4, dOpVal(vAddr0, 64)),
		dInst(core.OpReturn, 0, 64, addr+6, dOpVal(vLoad, 64)),
	)
	return core.Function{
		Name:    name,
		Address: 0x1000,
		Blocks:  []core.Block{{ID: 1, Address: 0x1000, Instructions: insts}},
	}
}

// buildChainPerBlockSlot builds a chain of S blocks where block i stores to a
// fresh disjoint frame slot -(i*8) and jumps to block i+1.
func buildChainPerBlockSlot(name string, s int) core.Function {
	blocks := make([]core.Block, 0, s+1)
	valID := core.ValueID(1)
	newVal := func() core.ValueID { v := valID; valID++; return v }

	addr := uint64(0x1000)
	for i := 0; i < s; i++ {
		vSP := newVal()
		vOff := newVal()
		vAddr := newVal()
		vVal := newVal()
		blkID := core.BlockID(i + 1)
		insts := []core.Instruction{
			dInst(core.OpReadRegister, vSP, 64, addr, dOpReg("rsp", 64)),
			dConst(vOff, uint64(int64(-(i+1)*8)), 64, addr+2),
			dInst(core.OpAdd, vAddr, 64, addr+4, dOpVal(vSP, 64), dOpVal(vOff, 64)),
			dConst(vVal, uint64(i+1), 64, addr+6),
			dInst(core.OpStore, 0, 64, addr+8, dOpVal(vAddr, 64), dOpVal(vVal, 64)),
			{Kind: core.OpJump, Address: addr + 10, Targets: []core.BlockID{blkID + 1}},
		}
		blocks = append(blocks, core.Block{ID: blkID, Address: addr, Instructions: insts})
		addr += 0x10
	}
	vSP := newVal()
	vOff := newVal()
	vAddr := newVal()
	vLoad := newVal()
	blocks = append(blocks, core.Block{
		ID: core.BlockID(s + 1), Address: addr,
		Instructions: []core.Instruction{
			dInst(core.OpReadRegister, vSP, 64, addr, dOpReg("rsp", 64)),
			dConst(vOff, negU64(-8), 64, addr+2),
			dInst(core.OpAdd, vAddr, 64, addr+4, dOpVal(vSP, 64), dOpVal(vOff, 64)),
			dInst(core.OpLoad, vLoad, 64, addr+6, dOpVal(vAddr, 64)),
			dInst(core.OpReturn, 0, 64, addr+8, dOpVal(vLoad, 64)),
		},
	})
	return core.Function{Name: name, Address: 0x1000, Blocks: blocks}
}

// buildDiamondOverSlots builds a function storing S frame slots in entry,
// branching into two arms that each overwrite slot 0 differently, joining at
// block 4, and loading both slot 0 (must reload) and slot S-1 (forwarded).
func buildDiamondOverSlots(name string, s int) core.Function {
	valID := core.ValueID(1)
	newVal := func() core.ValueID { v := valID; valID++; return v }

	vArg := newVal()
	vSP := newVal()
	entryInsts := []core.Instruction{
		dInst(core.OpReadRegister, vArg, 64, 0x1000, dOpReg("rdi", 64)),
		dInst(core.OpReadRegister, vSP, 64, 0x1002, dOpReg("rsp", 64)),
	}
	addr := uint64(0x1010)
	for i := 0; i < s; i++ {
		vOff := newVal()
		vAddr := newVal()
		vVal := newVal()
		entryInsts = append(entryInsts,
			dConst(vOff, uint64(int64(-(i+1)*8)), 64, addr),
			dInst(core.OpAdd, vAddr, 64, addr+2, dOpVal(vSP, 64), dOpVal(vOff, 64)),
			dConst(vVal, uint64(10+i), 64, addr+4),
			dInst(core.OpStore, 0, 64, addr+6, dOpVal(vAddr, 64), dOpVal(vVal, 64)),
		)
		addr += 8
	}
	entryInsts = append(entryInsts, core.Instruction{
		Kind: core.OpBranch, Address: addr, Operands: []core.Operand{dOpVal(vArg, 64)}, Targets: []core.BlockID{2, 3},
	})

	makeArm := func(id core.BlockID, baseAddr uint64, val uint64) core.Block {
		aSP := newVal()
		aOff := newVal()
		aAddr := newVal()
		aVal := newVal()
		return core.Block{
			ID: id, Address: baseAddr,
			Instructions: []core.Instruction{
				dInst(core.OpReadRegister, aSP, 64, baseAddr, dOpReg("rsp", 64)),
				dConst(aOff, negU64(-8), 64, baseAddr+2),
				dInst(core.OpAdd, aAddr, 64, baseAddr+4, dOpVal(aSP, 64), dOpVal(aOff, 64)),
				dConst(aVal, val, 64, baseAddr+6),
				dInst(core.OpStore, 0, 64, baseAddr+8, dOpVal(aAddr, 64), dOpVal(aVal, 64)),
				{Kind: core.OpJump, Address: baseAddr + 10, Targets: []core.BlockID{4}},
			},
		}
	}

	jSP := newVal()
	jOff0 := newVal()
	jAddr0 := newVal()
	jLoad0 := newVal()
	jOffLast := newVal()
	jAddrLast := newVal()
	jLoadLast := newVal()
	jSum := newVal()
	joinBlk := core.Block{
		ID: 4, Address: addr + 0x40,
		Instructions: []core.Instruction{
			dInst(core.OpReadRegister, jSP, 64, addr+0x40, dOpReg("rsp", 64)),
			dConst(jOff0, negU64(-8), 64, addr+0x42),
			dInst(core.OpAdd, jAddr0, 64, addr+0x44, dOpVal(jSP, 64), dOpVal(jOff0, 64)),
			dInst(core.OpLoad, jLoad0, 64, addr+0x46, dOpVal(jAddr0, 64)),
			dConst(jOffLast, uint64(int64(-s*8)), 64, addr+0x48),
			dInst(core.OpAdd, jAddrLast, 64, addr+0x4a, dOpVal(jSP, 64), dOpVal(jOffLast, 64)),
			dInst(core.OpLoad, jLoadLast, 64, addr+0x4c, dOpVal(jAddrLast, 64)),
			dInst(core.OpAdd, jSum, 64, addr+0x4e, dOpVal(jLoad0, 64), dOpVal(jLoadLast, 64)),
			dInst(core.OpReturn, 0, 64, addr+0x50, dOpVal(jSum, 64)),
		},
	}

	return core.Function{
		Name: name, Address: 0x1000,
		Blocks: []core.Block{
			{ID: 1, Address: 0x1000, Instructions: entryInsts},
			makeArm(2, addr+0x10, 111),
			makeArm(3, addr+0x20, 222),
			joinBlk,
		},
	}
}

// buildMultiLatchLoopOverSlots builds a preheader storing S frame slots + a
// loop header with `latches` distinct back-edge blocks (each modifying slot 0
// or optionally invoking an unknown call) and an exit block reading slot 0 and
// invariant slot S-1.
func buildMultiLatchLoopOverSlots(name string, s, latches int, withCall bool) core.Function {
	valID := core.ValueID(1)
	newVal := func() core.ValueID { v := valID; valID++; return v }

	vArg := newVal()
	vSP := newVal()
	preInsts := []core.Instruction{
		dInst(core.OpReadRegister, vArg, 64, 0x1000, dOpReg("rdi", 64)),
		dInst(core.OpReadRegister, vSP, 64, 0x1002, dOpReg("rsp", 64)),
	}
	addr := uint64(0x1010)
	for i := 0; i < s; i++ {
		vOff := newVal()
		vAddr := newVal()
		vVal := newVal()
		preInsts = append(preInsts,
			dConst(vOff, uint64(int64(-(i+1)*8)), 64, addr),
			dInst(core.OpAdd, vAddr, 64, addr+2, dOpVal(vSP, 64), dOpVal(vOff, 64)),
			dConst(vVal, uint64(20+i), 64, addr+4),
			dInst(core.OpStore, 0, 64, addr+6, dOpVal(vAddr, 64), dOpVal(vVal, 64)),
		)
		addr += 8
	}
	preInsts = append(preInsts, core.Instruction{Kind: core.OpJump, Address: addr, Targets: []core.BlockID{2}})

	blocks := []core.Block{{ID: 1, Address: 0x1000, Instructions: preInsts}}
	exitID := core.BlockID(3 + latches)

	// Header block 2 switches to latches 3..2+latches or exitID.
	hdrTargets := make([]core.BlockID, 0, latches+1)
	hdrTargets = append(hdrTargets, exitID)
	hdrOps := []core.Operand{dOpVal(vArg, 64)}
	for i := 0; i < latches; i++ {
		hdrTargets = append(hdrTargets, core.BlockID(3+i))
		hdrOps = append(hdrOps, core.Operand{Kind: core.OperandConstant, Type: integerType(64), Literal: []byte{byte(i + 1), 0, 0, 0, 0, 0, 0, 0}})
	}
	var hdrTerm core.Instruction
	if latches == 1 {
		hdrTerm = core.Instruction{Kind: core.OpBranch, Address: addr + 0x10, Operands: []core.Operand{dOpVal(vArg, 64)}, Targets: []core.BlockID{3, exitID}}
	} else {
		hdrTerm = core.Instruction{Kind: core.OpSwitch, Address: addr + 0x10, Operands: hdrOps, Targets: hdrTargets}
	}
	blocks = append(blocks, core.Block{ID: 2, Address: addr + 0x10, Instructions: []core.Instruction{hdrTerm}})

	for i := 0; i < latches; i++ {
		lAddr := addr + uint64(0x20*(i+1))
		lSP := newVal()
		lOff := newVal()
		lSlot := newVal()
		lVal := newVal()
		lInsts := []core.Instruction{
			dInst(core.OpReadRegister, lSP, 64, lAddr, dOpReg("rsp", 64)),
			dConst(lOff, negU64(-8), 64, lAddr+2),
			dInst(core.OpAdd, lSlot, 64, lAddr+4, dOpVal(lSP, 64), dOpVal(lOff, 64)),
			dConst(lVal, uint64(500+i), 64, lAddr+6),
			dInst(core.OpStore, 0, 64, lAddr+8, dOpVal(lSlot, 64), dOpVal(lVal, 64)),
		}
		if withCall && i == 0 {
			lInsts = append(lInsts, core.Instruction{
				Kind: core.OpCall, Address: lAddr + 10,
				Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "ext_side_effect"}},
			})
		}
		lInsts = append(lInsts, core.Instruction{Kind: core.OpJump, Address: lAddr + 12, Targets: []core.BlockID{2}})
		blocks = append(blocks, core.Block{ID: core.BlockID(3 + i), Address: lAddr, Instructions: lInsts})
	}

	eAddr := addr + uint64(0x20*(latches+2))
	eSP := newVal()
	eOff0 := newVal()
	eAddr0 := newVal()
	eLoad0 := newVal()
	eOffLast := newVal()
	eAddrLast := newVal()
	eLoadLast := newVal()
	eSum := newVal()
	blocks = append(blocks, core.Block{
		ID: exitID, Address: eAddr,
		Instructions: []core.Instruction{
			dInst(core.OpReadRegister, eSP, 64, eAddr, dOpReg("rsp", 64)),
			dConst(eOff0, negU64(-8), 64, eAddr+2),
			dInst(core.OpAdd, eAddr0, 64, eAddr+4, dOpVal(eSP, 64), dOpVal(eOff0, 64)),
			dInst(core.OpLoad, eLoad0, 64, eAddr+6, dOpVal(eAddr0, 64)),
			dConst(eOffLast, uint64(int64(-s*8)), 64, eAddr+8),
			dInst(core.OpAdd, eAddrLast, 64, eAddr+10, dOpVal(eSP, 64), dOpVal(eOffLast, 64)),
			dInst(core.OpLoad, eLoadLast, 64, eAddr+12, dOpVal(eAddrLast, 64)),
			dInst(core.OpAdd, eSum, 64, eAddr+14, dOpVal(eLoad0, 64), dOpVal(eLoadLast, 64)),
			dInst(core.OpReturn, 0, 64, eAddr+16, dOpVal(eSum, 64)),
		},
	})
	return core.Function{Name: name, Address: 0x1000, Blocks: blocks}
}

func compareDataflowExact(t *testing.T, fn core.Function) {
	t.Helper()
	ctx := context.Background()
	ir := amd64LowIR(fn)
	budget := len(fn.Blocks)*16 + 256

	runDF := func(indexed bool) *memoryDataflow {
		conv := &converter{
			ctx:           ctx,
			facts:         ir.Facts(),
			pointer:       8,
			byteOrder:     core.LittleEndian,
			indexedMemory: indexed,
			defs:          make(map[core.ValueID]*core.Instruction),
		}
		for bi := range fn.Blocks {
			for ii := range fn.Blocks[bi].Instructions {
				inst := &fn.Blocks[bi].Instructions[ii]
				for _, r := range inst.Results {
					conv.defs[r.ID] = inst
				}
			}
		}
		cfg := buildFunctionCFG(ctx, fn)
		conv.cfg = cfg
		conv.predsOf = cfg.Preds
		conv.idom = dominators(ctx, cfg.Entry, cfg.Preds, cfg.Succs)
		conv.spRedefined = conv.detectStackPointerRedefined(cfg.View)
		conv.computeStaticFrameOffsets(cfg.View)
		conv.frameAddressEscapes = conv.detectFrameAddressEscape(cfg.View)
		return conv.solveMemoryDataflow(cfg.View, budget)
	}

	dfBase := runDF(false)
	dfIdx := runDF(true)
	if dfBase.Aborted != dfIdx.Aborted {
		t.Fatalf("%s: Aborted mismatch base=%v idx=%v", fn.Name, dfBase.Aborted, dfIdx.Aborted)
	}
	if len(dfBase.Regions) != len(dfIdx.Regions) {
		t.Fatalf("%s: region count mismatch base=%d idx=%d", fn.Name, len(dfBase.Regions), len(dfIdx.Regions))
	}
	for bID, baseIn := range dfBase.IN {
		idxTree, ok := dfIdx.INTree[bID]
		if !ok {
			t.Fatalf("%s: missing INTree for block %d", fn.Name, bID)
		}
		for r := range dfBase.Regions {
			got := idxTree.get(r)
			if !equalMemRegState(baseIn[r], got) {
				t.Fatalf("%s block=%d region=%d IN mismatch: base=%+v idx=%+v", fn.Name, bID, r, baseIn[r], got)
			}
		}
	}
	for bID, baseOut := range dfBase.OUT {
		idxTree, ok := dfIdx.OUTTree[bID]
		if !ok {
			t.Fatalf("%s: missing OUTTree for block %d", fn.Name, bID)
		}
		for r := range dfBase.Regions {
			got := idxTree.get(r)
			if !equalMemRegState(baseOut[r], got) {
				t.Fatalf("%s block=%d region=%d OUT mismatch: base=%+v idx=%+v", fn.Name, bID, r, baseOut[r], got)
			}
		}
	}

	// Also run full Convert both ways and verify SSA integrity & matching block/phi counts.
	resBase, err := Convert(ctx, ir, WithProgramCache(ssa.ProgramCacheMemory), WithDirectIDF(true), WithIndexedMemory(false))
	if err != nil {
		t.Fatalf("%s baseline Convert failed: %v", fn.Name, err)
	}
	resIdx, err := Convert(ctx, ir, WithProgramCache(ssa.ProgramCacheMemory), WithDirectIDF(true), WithIndexedMemory(true))
	if err != nil {
		t.Fatalf("%s indexed Convert failed: %v", fn.Name, err)
	}
	fBase := findNamedFunc(resBase.Program, fn.Name)
	fIdx := findNamedFunc(resIdx.Program, fn.Name)
	if diags := VerifyFunction(fIdx, fn.Name); len(diags) > 0 {
		t.Fatalf("%s VerifyFunction failed: %v", fn.Name, diags)
	}
	if len(fBase.Blocks) != len(fIdx.Blocks) {
		t.Fatalf("%s block count mismatch: base=%d idx=%d", fn.Name, len(fBase.Blocks), len(fIdx.Blocks))
	}
	_ = resBase.Program.Close()
	_ = resIdx.Program.Close()
}

func TestPerf03IndexedVsBaselineEquivalence(t *testing.T) {
	cases := []core.Function{
		buildSingleBlockDisjointStores("single_8", 8, false, false),
		buildSingleBlockDisjointStores("single_64", 64, false, false),
		buildSingleBlockDisjointStores("single_64_partial", 64, true, false),
		buildSingleBlockDisjointStores("single_64_full", 64, false, true),
		buildChainPerBlockSlot("chain_64", 64),
		buildDiamondOverSlots("diamond_64", 64),
		buildMultiLatchLoopOverSlots("loop_1latch_64", 64, 1, false),
		buildMultiLatchLoopOverSlots("loop_4latch_64", 64, 4, false),
		buildMultiLatchLoopOverSlots("loop_16latch_32", 32, 16, false),
		buildMultiLatchLoopOverSlots("loop_call_64", 64, 2, true),
	}
	for _, fn := range cases {
		t.Run(fn.Name, func(t *testing.T) {
			compareDataflowExact(t, fn)
		})
	}
}

func TestPerf03R1vsR10ReverseRegDepNoSubstringCollision(t *testing.T) {
	// Verify writing r1 (in a branch) does NOT invalidate [r10] (no "r1" inside "r10" substring collision).
	fn := core.Function{
		Name: "r1_vs_r10", Address: 0x1000,
		Blocks: []core.Block{
			{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
				dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("r10", 64)),
				dInst(core.OpReadRegister, 2, 64, 0x1002, dOpReg("rdi", 64)),
				dConst(3, 42, 64, 0x1004),
				dInst(core.OpStore, 0, 64, 0x1006, dOpVal(1, 64), dOpVal(3, 64)),
				{Kind: core.OpBranch, Address: 0x1008, Operands: []core.Operand{dOpVal(2, 64)}, Targets: []core.BlockID{2, 3}},
			}},
			{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
				dConst(4, 99, 64, 0x1010),
				dInst(core.OpWriteRegister, 0, 64, 0x1012, dOpReg("r1", 64), dOpVal(4, 64)),
				{Kind: core.OpJump, Address: 0x1014, Targets: []core.BlockID{3}},
			}},
			{ID: 3, Address: 0x1020, Instructions: []core.Instruction{
				dInst(core.OpReadRegister, 5, 64, 0x1020, dOpReg("r10", 64)),
				dInst(core.OpLoad, 6, 64, 0x1022, dOpVal(5, 64)),
				dInst(core.OpReturn, 0, 64, 0x1024, dOpVal(6, 64)),
			}},
		},
	}
	compareDataflowExact(t, fn)

	// Explicitly check extractAddrBaseRegs returns ["r10"], NOT "r1".
	ir := amd64LowIR(fn)
	conv := &converter{facts: ir.Facts(), defs: make(map[core.ValueID]*core.Instruction)}
	for bi := range fn.Blocks {
		for ii := range fn.Blocks[bi].Instructions {
			inst := &fn.Blocks[bi].Instructions[ii]
			for _, r := range inst.Results {
				conv.defs[r.ID] = inst
			}
		}
	}
	regs := conv.extractAddrBaseRegs(dOpVal(5, 64))
	if len(regs) != 1 || regs[0] != "r10" {
		t.Fatalf("extractAddrBaseRegs(r10) = %v, want [r10]", regs)
	}
}

func TestPerf03AsymptoticScaling(t *testing.T) {
	ctx := context.Background()
	measureSingle := func(s int) memPerfStats {
		fn := buildSingleBlockDisjointStores(fmt.Sprintf("scale_%d", s), s, false, false)
		ir := amd64LowIR(fn)
		conv := &converter{
			ctx:           ctx,
			facts:         ir.Facts(),
			pointer:       8,
			byteOrder:     core.LittleEndian,
			indexedMemory: true,
			defs:          make(map[core.ValueID]*core.Instruction),
		}
		for bi := range fn.Blocks {
			for ii := range fn.Blocks[bi].Instructions {
				inst := &fn.Blocks[bi].Instructions[ii]
				for _, r := range inst.Results {
					conv.defs[r.ID] = inst
				}
			}
		}
		cfg := buildFunctionCFG(ctx, fn)
		conv.cfg = cfg
		conv.predsOf = cfg.Preds
		conv.idom = dominators(ctx, cfg.Entry, cfg.Preds, cfg.Succs)
		conv.computeStaticFrameOffsets(cfg.View)
		df := conv.solveMemoryDataflow(cfg.View, len(cfg.View.Blocks)*16+256)
		return df.Stats
	}

	s1024 := measureSingle(1024)
	s2048 := measureSingle(2048)
	s4096 := measureSingle(4096)

	rVisit1 := float64(s2048.IndexNodeVisits) / float64(s1024.IndexNodeVisits)
	rVisit2 := float64(s4096.IndexNodeVisits) / float64(s2048.IndexNodeVisits)
	rNode1 := float64(s2048.NewTreeNodes) / float64(s1024.NewTreeNodes)
	rNode2 := float64(s4096.NewTreeNodes) / float64(s2048.NewTreeNodes)

	t.Logf("Single-block disjoint stores scaling: S=1024(%+v) S=2048(%+v) S=4096(%+v) visitRatio=[%.2fx, %.2fx] nodeRatio=[%.2fx, %.2fx]",
		s1024, s2048, s4096, rVisit1, rVisit2, rNode1, rNode2)
	if rVisit1 > 2.6 || rVisit2 > 2.6 {
		t.Fatalf("search work grew >2.6x on doubling: %.2fx, %.2fx", rVisit1, rVisit2)
	}
	if rNode1 > 2.6 || rNode2 > 2.6 {
		t.Fatalf("tree-node work grew >2.6x on doubling: %.2fx, %.2fx", rNode1, rNode2)
	}

	// Chain adding 1 slot per block: verify doubling ratio <= 2.6x.
	measureChain := func(s int) memPerfStats {
		fn := buildChainPerBlockSlot(fmt.Sprintf("chain_%d", s), s)
		ir := amd64LowIR(fn)
		conv := &converter{
			ctx:           ctx,
			facts:         ir.Facts(),
			pointer:       8,
			byteOrder:     core.LittleEndian,
			indexedMemory: true,
			defs:          make(map[core.ValueID]*core.Instruction),
		}
		for bi := range fn.Blocks {
			for ii := range fn.Blocks[bi].Instructions {
				inst := &fn.Blocks[bi].Instructions[ii]
				for _, r := range inst.Results {
					conv.defs[r.ID] = inst
				}
			}
		}
		cfg := buildFunctionCFG(ctx, fn)
		conv.cfg = cfg
		conv.predsOf = cfg.Preds
		conv.idom = dominators(ctx, cfg.Entry, cfg.Preds, cfg.Succs)
		conv.computeStaticFrameOffsets(cfg.View)
		df := conv.solveMemoryDataflow(cfg.View, len(cfg.View.Blocks)*16+256)
		return df.Stats
	}
	c1024 := measureChain(1024)
	c2048 := measureChain(2048)
	rcVisit := float64(c2048.IndexNodeVisits) / float64(c1024.IndexNodeVisits)
	rcNode := float64(c2048.NewTreeNodes) / float64(c1024.NewTreeNodes)
	t.Logf("Chain 1-slot/block scaling: S=1024(%+v) S=2048(%+v) visitRatio=%.2fx nodeRatio=%.2fx",
		c1024, c2048, rcVisit, rcNode)
	if rcVisit > 2.6 || rcNode > 2.6 {
		t.Fatalf("chain scaling exceeded 2.6x: visit=%.2fx node=%.2fx", rcVisit, rcNode)
	}
}

func runMemoryDFBench(b *testing.B, fn core.Function, indexed bool) {
	ctx := context.Background()
	ir := amd64LowIR(fn)
	defs := make(map[core.ValueID]*core.Instruction)
	for bi := range fn.Blocks {
		for ii := range fn.Blocks[bi].Instructions {
			inst := &fn.Blocks[bi].Instructions[ii]
			for _, r := range inst.Results {
				defs[r.ID] = inst
			}
		}
	}
	cfg := buildFunctionCFG(ctx, fn)
	idom := dominators(ctx, cfg.Entry, cfg.Preds, cfg.Succs)
	budget := len(cfg.View.Blocks)*16 + 256

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		conv := &converter{
			ctx:           ctx,
			facts:         ir.Facts(),
			pointer:       8,
			byteOrder:     core.LittleEndian,
			indexedMemory: indexed,
			defs:          defs,
			cfg:           cfg,
			predsOf:       cfg.Preds,
			idom:          idom,
		}
		conv.computeStaticFrameOffsets(cfg.View)
		df := conv.solveMemoryDataflow(cfg.View, budget)
		if df.Aborted {
			b.Fatal("dataflow aborted")
		}
	}
}

func BenchmarkMemorySlots(b *testing.B) {
	for _, s := range []int{8, 64, 512, 1024, 2048} {
		fnSingle := buildSingleBlockDisjointStores(fmt.Sprintf("slots_%d", s), s, false, false)
		b.Run(fmt.Sprintf("single_s%d/baseline", s), func(b *testing.B) { runMemoryDFBench(b, fnSingle, false) })
		b.Run(fmt.Sprintf("single_s%d/indexed", s), func(b *testing.B) { runMemoryDFBench(b, fnSingle, true) })
	}
	for _, s := range []int{64, 512, 1024} {
		fnChain := buildChainPerBlockSlot(fmt.Sprintf("chain_%d", s), s)
		b.Run(fmt.Sprintf("chain_s%d/baseline", s), func(b *testing.B) { runMemoryDFBench(b, fnChain, false) })
		b.Run(fmt.Sprintf("chain_s%d/indexed", s), func(b *testing.B) { runMemoryDFBench(b, fnChain, true) })
	}
}

func BenchmarkMemoryJoin(b *testing.B) {
	for _, s := range []int{64, 512, 1024} {
		fn := buildDiamondOverSlots(fmt.Sprintf("join_%d", s), s)
		b.Run(fmt.Sprintf("diamond_s%d/baseline", s), func(b *testing.B) { runMemoryDFBench(b, fn, false) })
		b.Run(fmt.Sprintf("diamond_s%d/indexed", s), func(b *testing.B) { runMemoryDFBench(b, fn, true) })
	}
}

func BenchmarkMemoryLoop(b *testing.B) {
	for _, tc := range []struct {
		s       int
		latches int
	}{
		{64, 1},
		{64, 4},
		{512, 4},
		{512, 16},
	} {
		fn := buildMultiLatchLoopOverSlots(fmt.Sprintf("loop_s%d_l%d", tc.s, tc.latches), tc.s, tc.latches, false)
		b.Run(fmt.Sprintf("s%d_l%d/baseline", tc.s, tc.latches), func(b *testing.B) { runMemoryDFBench(b, fn, false) })
		b.Run(fmt.Sprintf("s%d_l%d/indexed", tc.s, tc.latches), func(b *testing.B) { runMemoryDFBench(b, fn, true) })
	}
}
