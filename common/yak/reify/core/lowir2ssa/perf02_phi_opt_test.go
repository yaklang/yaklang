package lowir2ssa

import (
	"context"
	"math/rand"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa/pass"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func countFunctionPhis(fn *ssa.Function) (total int, byName map[string]int) {
	byName = make(map[string]int)
	if fn == nil {
		return 0, byName
	}
	for _, blkID := range fn.Blocks {
		blk, ok := fn.GetBasicBlockByID(blkID)
		if !ok || blk == nil {
			continue
		}
		for _, pid := range blk.Phis {
			total++
			if val, ok := fn.GetValueById(pid); ok && val != nil {
				if p, ok := ssa.ToPhi(val); ok && p != nil {
					byName[p.GetName()]++
				}
			}
		}
	}
	return total, byName
}

func findNamedFunc(p *ssa.Program, name string) *ssa.Function {
	var out *ssa.Function
	p.Funcs.ForEach(func(_ string, f *ssa.Function) bool {
		if f != nil && f.GetName() == name {
			out = f
			return false
		}
		return true
	})
	return out
}

func buildDeadDiamondsFunction(name string, nDiamonds int) core.Function {
	var blocks []core.Block
	nextVal := core.ValueID(1)
	newVal := func() core.ValueID { v := nextVal; nextVal++; return v }

	// Entry block 1 reads rdi -> rax (live across chain) and jumps to first diamond header 2.
	vArg := newVal()
	blocks = append(blocks, core.Block{
		ID: 1, Address: 0x1000,
		Instructions: []core.Instruction{
			dInst(core.OpReadRegister, vArg, 64, 0x1000, dOpReg("rdi", 64)),
			dInst(core.OpWriteRegister, 0, 64, 0x1002, dOpReg("rax", 64), dOpVal(vArg, 64)),
			{Kind: core.OpJump, Address: 0x1004, Targets: []core.BlockID{2}},
		},
	})

	addr := uint64(0x1010)
	for i := 0; i < nDiamonds; i++ {
		hdr := core.BlockID(2 + i*3)
		armA := core.BlockID(3 + i*3)
		armB := core.BlockID(4 + i*3)
		join := core.BlockID(5 + i*3)

		vCond := newVal()
		vKill := newVal()
		vA := newVal()
		vB := newVal()

		// Header overwrites rbx unconditionally (killing previous diamond's rbx!) and branches on rax.
		blocks = append(blocks,
			core.Block{
				ID: hdr, Address: addr,
				Instructions: []core.Instruction{
					dConst(vKill, uint64(i), 64, addr),
					dInst(core.OpWriteRegister, 0, 64, addr+2, dOpReg("rbx", 64), dOpVal(vKill, 64)),
					dInst(core.OpReadRegister, vCond, 64, addr+4, dOpReg("rax", 64)),
					{Kind: core.OpBranch, Address: addr + 6, Operands: []core.Operand{dOpVal(vCond, 64)}, Targets: []core.BlockID{armA, armB}},
				},
			},
			core.Block{
				ID: armA, Address: addr + 0x10,
				Instructions: []core.Instruction{
					dConst(vA, uint64(i*2+1), 64, addr+0x10),
					dInst(core.OpWriteRegister, 0, 64, addr+0x12, dOpReg("rbx", 64), dOpVal(vA, 64)),
					{Kind: core.OpJump, Address: addr + 0x14, Targets: []core.BlockID{join}},
				},
			},
			core.Block{
				ID: armB, Address: addr + 0x20,
				Instructions: []core.Instruction{
					dConst(vB, uint64(i*2+2), 64, addr+0x20),
					dInst(core.OpWriteRegister, 0, 64, addr+0x22, dOpReg("rbx", 64), dOpVal(vB, 64)),
					{Kind: core.OpJump, Address: addr + 0x24, Targets: []core.BlockID{join}},
				},
			},
		)
		addr += 0x30
	}

	// Final exit block kills rbx and returns rax.
	exitID := core.BlockID(2 + nDiamonds*3)
	vFinalKill := newVal()
	vRet := newVal()
	blocks = append(blocks, core.Block{
		ID: exitID, Address: addr,
		Instructions: []core.Instruction{
			dConst(vFinalKill, 0, 64, addr),
			dInst(core.OpWriteRegister, 0, 64, addr+2, dOpReg("rbx", 64), dOpVal(vFinalKill, 64)),
			dInst(core.OpReadRegister, vRet, 64, addr+4, dOpReg("rax", 64)),
			dInst(core.OpReturn, 0, 64, addr+6, dOpVal(vRet, 64)),
		},
	})

	return core.Function{Name: name, Address: 0x1000, Blocks: blocks}
}

func TestPerf02LivenessPruneDeadDiamonds(t *testing.T) {
	ctx := context.Background()
	const nDiamonds = 200
	ir := amd64LowIR(buildDeadDiamondsFunction("dead_diamonds", nDiamonds))

	resBase, err := Convert(ctx, ir, WithProgramCache(ssa.ProgramCacheMemory), WithLowIRPasses(pass.PassDropUnreachable), WithDirectIDF(true))
	if err != nil {
		t.Fatalf("baseline Convert failed: %v", err)
	}
	resPruned, err := Convert(ctx, ir, WithProgramCache(ssa.ProgramCacheMemory), WithLowIRPasses(pass.PassDropUnreachable), WithDirectIDF(true), WithLivenessPrune(true))
	if err != nil {
		t.Fatalf("pruned Convert failed: %v", err)
	}
	resBoth, err := Convert(ctx, ir, WithProgramCache(ssa.ProgramCacheMemory), WithLowIRPasses(pass.PassDropUnreachable), WithDirectIDF(true), WithLivenessPrune(true), WithSimplifyPhis(true))
	if err != nil {
		t.Fatalf("pruned+simplified Convert failed: %v", err)
	}

	fnBase := findNamedFunc(resBase.Program, "dead_diamonds")
	fnPruned := findNamedFunc(resPruned.Program, "dead_diamonds")
	fnBoth := findNamedFunc(resBoth.Program, "dead_diamonds")

	for label, fn := range map[string]*ssa.Function{"base": fnBase, "pruned": fnPruned, "both": fnBoth} {
		if diags := VerifyFunction(fn, label); len(diags) > 0 {
			t.Fatalf("%s VerifyFunction failed: %v", label, diags)
		}
	}

	_, baseNames := countFunctionPhis(fnBase)
	_, prunedNames := countFunctionPhis(fnPruned)
	baseRBX := baseNames["reg:rbx"]
	prunedRBX := prunedNames["reg:rbx"]
	t.Logf("dead diamonds=%d: reg:rbx PHIs base=%d pruned=%d", nDiamonds, baseRBX, prunedRBX)
	if baseRBX != nDiamonds {
		t.Fatalf("expected %d baseline reg:rbx PHIs, got %d", nDiamonds, baseRBX)
	}
	if float64(baseRBX-prunedRBX)/float64(baseRBX) < 0.95 {
		t.Fatalf("expected >=95%% dead PHI reduction, got base=%d pruned=%d", baseRBX, prunedRBX)
	}
}

func TestPerf02LivenessNegativeCases(t *testing.T) {
	ctx := context.Background()

	// 1. AH partial read after AL write at join MUST keep rax PHI!
	t.Run("partial-ah-read-after-al-write", func(t *testing.T) {
		fn := core.Function{
			Name: "partial_ah", Address: 0x1000,
			Blocks: []core.Block{
				{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rdi", 64)),
					{Kind: core.OpBranch, Address: 0x1004, Operands: []core.Operand{dOpVal(1, 64)}, Targets: []core.BlockID{2, 3}},
				}},
				{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
					dConst(2, 0x1100, 64, 0x1010),
					dInst(core.OpWriteRegister, 0, 64, 0x1012, dOpReg("rax", 64), dOpVal(2, 64)),
					{Kind: core.OpJump, Address: 0x1014, Targets: []core.BlockID{4}},
				}},
				{ID: 3, Address: 0x1020, Instructions: []core.Instruction{
					dConst(3, 0x2200, 64, 0x1020),
					dInst(core.OpWriteRegister, 0, 64, 0x1022, dOpReg("rax", 64), dOpVal(3, 64)),
					{Kind: core.OpJump, Address: 0x1024, Targets: []core.BlockID{4}},
				}},
				{ID: 4, Address: 0x1030, Instructions: []core.Instruction{
					dConst(4, 0x55, 8, 0x1030),
					dInst(core.OpWriteRegister, 0, 8, 0x1032, dOpReg("al", 8), dOpVal(4, 8)),
					dInst(core.OpReadRegister, 5, 8, 0x1034, dOpReg("ah", 8)),
					dInst(core.OpReturn, 0, 8, 0x1036, dOpVal(5, 8)),
				}},
			},
		}
		res, err := Convert(ctx, amd64LowIR(fn), WithProgramCache(ssa.ProgramCacheMemory), WithLowIRPasses(pass.PassDropUnreachable), WithDirectIDF(true), WithLivenessPrune(true))
		if err != nil {
			t.Fatalf("Convert failed: %v", err)
		}
		f := findNamedFunc(res.Program, "partial_ah")
		if diags := VerifyFunction(f, "partial_ah"); len(diags) > 0 {
			t.Fatalf("verify failed: %v", diags)
		}
		_, names := countFunctionPhis(f)
		if names["reg:rax"] == 0 {
			t.Fatalf("reg:rax PHI was falsely pruned despite AH partial read!")
		}
	})

	// 2. Trap/exception exit MUST conservatively keep rbx PHI!
	t.Run("trap-exit-keeps-phi", func(t *testing.T) {
		fn := core.Function{
			Name: "trap_exit", Address: 0x1000,
			Blocks: []core.Block{
				{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rdi", 64)),
					{Kind: core.OpBranch, Address: 0x1004, Operands: []core.Operand{dOpVal(1, 64)}, Targets: []core.BlockID{2, 3}},
				}},
				{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
					dConst(2, 1, 64, 0x1010),
					dInst(core.OpWriteRegister, 0, 64, 0x1012, dOpReg("rbx", 64), dOpVal(2, 64)),
					{Kind: core.OpJump, Address: 0x1014, Targets: []core.BlockID{4}},
				}},
				{ID: 3, Address: 0x1020, Instructions: []core.Instruction{
					dConst(3, 2, 64, 0x1020),
					dInst(core.OpWriteRegister, 0, 64, 0x1022, dOpReg("rbx", 64), dOpVal(3, 64)),
					{Kind: core.OpJump, Address: 0x1024, Targets: []core.BlockID{4}},
				}},
				{ID: 4, Address: 0x1030, Instructions: []core.Instruction{
					{Kind: core.OpTrap, Address: 0x1030},
				}},
			},
		}
		res, err := Convert(ctx, amd64LowIR(fn), WithProgramCache(ssa.ProgramCacheMemory), WithLowIRPasses(pass.PassDropUnreachable), WithDirectIDF(true), WithLivenessPrune(true))
		if err != nil {
			t.Fatalf("Convert failed: %v", err)
		}
		f := findNamedFunc(res.Program, "trap_exit")
		_, names := countFunctionPhis(f)
		if names["reg:rbx"] == 0 {
			t.Fatalf("reg:rbx PHI was falsely pruned before OpTrap exit!")
		}
	})

	// 3. Unknown call MUST preserve ABI argument register (rsi) PHI!
	t.Run("call-arg-reg-keeps-phi", func(t *testing.T) {
		fn := core.Function{
			Name: "call_arg", Address: 0x1000,
			Blocks: []core.Block{
				{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rdi", 64)),
					{Kind: core.OpBranch, Address: 0x1004, Operands: []core.Operand{dOpVal(1, 64)}, Targets: []core.BlockID{2, 3}},
				}},
				{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
					dConst(2, 11, 64, 0x1010),
					dInst(core.OpWriteRegister, 0, 64, 0x1012, dOpReg("rsi", 64), dOpVal(2, 64)),
					{Kind: core.OpJump, Address: 0x1014, Targets: []core.BlockID{4}},
				}},
				{ID: 3, Address: 0x1020, Instructions: []core.Instruction{
					dConst(3, 22, 64, 0x1020),
					dInst(core.OpWriteRegister, 0, 64, 0x1022, dOpReg("rsi", 64), dOpVal(3, 64)),
					{Kind: core.OpJump, Address: 0x1024, Targets: []core.BlockID{4}},
				}},
				{ID: 4, Address: 0x1030, Instructions: []core.Instruction{
					{Kind: core.OpCall, Address: 0x1030, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "unknown_callee"}}},
					dInst(core.OpReadRegister, 4, 64, 0x1034, dOpReg("rax", 64)),
					dInst(core.OpReturn, 0, 64, 0x1036, dOpVal(4, 64)),
				}},
			},
		}
		res, err := Convert(ctx, amd64LowIR(fn), WithProgramCache(ssa.ProgramCacheMemory), WithLowIRPasses(pass.PassDropUnreachable), WithDirectIDF(true), WithLivenessPrune(true))
		if err != nil {
			t.Fatalf("Convert failed: %v", err)
		}
		f := findNamedFunc(res.Program, "call_arg")
		_, names := countFunctionPhis(f)
		if names["reg:rsi"] == 0 {
			t.Fatalf("reg:rsi PHI was falsely pruned before OpCall!")
		}
	})
}

func TestPerf02LivenessBitOracleSeed404(t *testing.T) {
	// Independent path-enumeration oracle on 200 small seeded CFGs verifying
	// computeRegisterLiveness never misses any live (block, bit) pair for
	// partial/full writes & reads of rax/eax/ax/al/ah.
	rnd := rand.New(rand.NewSource(404))
	ctx := context.Background()
	views := []struct {
		name string
		bits uint16
	}{
		{"rax", 64}, {"eax", 32}, {"ax", 16}, {"al", 8}, {"ah", 8},
	}

	conv := &converter{facts: amd64LowIR(core.Function{}).Facts()}

	for trial := 0; trial < 200; trial++ {
		n := 3 + rnd.Intn(6)
		preds := make(map[core.BlockID][]core.BlockID, n)
		succs := make(map[core.BlockID][]core.BlockID, n)
		addEdge := func(u, v core.BlockID) {
			for _, ex := range succs[u] {
				if ex == v {
					return
				}
			}
			succs[u] = append(succs[u], v)
			preds[v] = append(preds[v], u)
		}
		for v := 2; v <= n; v++ {
			addEdge(core.BlockID(1+rnd.Intn(v-1)), core.BlockID(v))
		}
		for e := 0; e < n; e++ {
			u := core.BlockID(1 + rnd.Intn(n))
			v := core.BlockID(2 + rnd.Intn(n-1))
			addEdge(u, v)
		}

		blocks := make([]core.Block, n)
		valID := core.ValueID(1)
		for i := 0; i < n; i++ {
			id := core.BlockID(i + 1)
			var insts []core.Instruction
			ops := 1 + rnd.Intn(3)
			for k := 0; k < ops; k++ {
				vw := views[rnd.Intn(len(views))]
				if rnd.Intn(2) == 0 {
					insts = append(insts, dInst(core.OpReadRegister, valID, vw.bits, uint64(0x1000+i*16+k*2), dOpReg(vw.name, vw.bits)))
					valID++
				} else {
					cID := valID
					valID++
					insts = append(insts,
						dConst(cID, 1, vw.bits, uint64(0x1000+i*16+k*2)),
						dInst(core.OpWriteRegister, 0, vw.bits, uint64(0x1000+i*16+k*2+1), dOpReg(vw.name, vw.bits), dOpVal(cID, vw.bits)),
					)
				}
			}
			if len(succs[id]) == 0 {
				// Explicit typed return so bare-return external use doesn't obscure bit test.
				cID := valID
				valID++
				insts = append(insts,
					dConst(cID, 0, 64, uint64(0x1000+i*16+10)),
					dInst(core.OpReturn, 0, 64, uint64(0x1000+i*16+12), dOpVal(cID, 64)),
				)
			} else if len(succs[id]) == 1 {
				insts = append(insts, core.Instruction{Kind: core.OpJump, Targets: succs[id]})
			} else {
				insts = append(insts, core.Instruction{Kind: core.OpSwitch, Targets: succs[id]})
			}
			blocks[i] = core.Block{ID: id, Address: uint64(0x1000 + i*16), Instructions: insts}
		}

		fn := core.Function{Name: "rand_live", Blocks: blocks}
		live := conv.computeRegisterLiveness(ctx, fn, preds, succs, []string{"reg:rax"})
		if live == nil {
			t.Fatalf("trial %d: nil liveness", trial)
		}

		// Independent forward reachability oracle from each block b:
		// Track which bits of rax can reach a read before being killed along ANY path starting at b.
		for bi := 0; bi < n; bi++ {
			startID := core.BlockID(bi + 1)
			type state struct {
				blk      core.BlockID
				aliveBit uint64 // bits NOT yet killed along this path from entry of startID
			}
			// Test key bit representatives: bit 0 (al), bit 8 (ah), bit 16 (eax upper), bit 32 (rax upper).
			for _, bit := range []uint{0, 8, 16, 32} {
				bitMask := uint64(1) << bit
				visited := make(map[core.BlockID]bool)
				q := []core.BlockID{startID}
				visited[startID] = true
				oracleLive := false
				for head := 0; head < len(q) && !oracleLive; head++ {
					cur := q[head]
					blk := blocks[int(cur)-1]
					killed := false
					for _, inst := range blk.Instructions {
						switch inst.Kind {
						case core.OpReadRegister:
							v := conv.registerView(inst.Operands[0].Name, inst.Operands[0].Type.Bits)
							if v.canonical == "rax" && (v.mask()&bitMask) != 0 {
								oracleLive = true
							}
						case core.OpWriteRegister:
							v := conv.registerView(inst.Operands[0].Name, inst.Operands[0].Type.Bits)
							if v.canonical == "rax" {
								if v.partial() {
									if ((^v.mask()) & bitMask) != 0 {
										oracleLive = true // partial write merges preserved bit!
									}
									if (v.mask() & bitMask) != 0 {
										killed = true
									}
								} else {
									killed = true // full / 32-bit zero-extending write kills all 64 bits
								}
							}
						}
						if oracleLive || killed {
							break
						}
					}
					if !oracleLive && !killed {
						for _, s := range succs[cur] {
							if !visited[s] {
								visited[s] = true
								q = append(q, s)
							}
						}
					}
				}
				gotMask := live.in[bi*live.nRegs]
				if oracleLive && (gotMask&bitMask) == 0 {
					t.Fatalf("trial %d block=%d bit=%d: oracle says LIVE but liveness missed it (gotMask=0x%x)",
						trial, startID, bit, gotMask)
				}
			}
		}
	}
}

func TestPerf02SimplifyPhisPositiveAndNegative(t *testing.T) {
	ctx := context.Background()

	// Helper to convert a minimal seed function and manually attach synthetic
	// PHI topologies to exercise trivial, SCC, and negative rejections cleanly.
	makeBaseProg := func(t *testing.T, fn core.Function) (*ssa.Program, *ssa.Function, *converter) {
		t.Helper()
		res, err := Convert(ctx, amd64LowIR(fn), WithProgramCache(ssa.ProgramCacheMemory))
		if err != nil {
			t.Fatalf("Convert failed: %v", err)
		}
		f := findNamedFunc(res.Program, fn.Name)
		if f == nil {
			t.Fatalf("function %s not found", fn.Name)
		}
		conv := &converter{ctx: ctx, program: res.Program, function: f, facts: amd64LowIR(fn).Facts(), types: make(map[core.ValueType]ssa.Type)}
		return res.Program, f, conv
	}

	// Positive 1: phi(x, x) and phi(x, self) in real diamond + self-loop.
	t.Run("positive-trivial-and-self", func(t *testing.T) {
		fn := core.Function{
			Name: "trivial_phi", Address: 0x1000,
			Blocks: []core.Block{
				{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rdi", 64)),
					dInst(core.OpWriteRegister, 0, 64, 0x1002, dOpReg("rbx", 64), dOpVal(1, 64)),
					{Kind: core.OpBranch, Address: 0x1004, Operands: []core.Operand{dOpVal(1, 64)}, Targets: []core.BlockID{2, 3}},
				}},
				{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
					// Writes same entry param value (1) to rbx on arm A
					dInst(core.OpWriteRegister, 0, 64, 0x1010, dOpReg("rbx", 64), dOpVal(1, 64)),
					{Kind: core.OpJump, Address: 0x1012, Targets: []core.BlockID{4}},
				}},
				{ID: 3, Address: 0x1020, Instructions: []core.Instruction{
					// Writes same entry param value (1) to rbx on arm B
					dInst(core.OpWriteRegister, 0, 64, 0x1020, dOpReg("rbx", 64), dOpVal(1, 64)),
					{Kind: core.OpJump, Address: 0x1022, Targets: []core.BlockID{4}},
				}},
				{ID: 4, Address: 0x1030, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 2, 64, 0x1030, dOpReg("rbx", 64)),
					// Loop self-edge keeping rbx unchanged (phi(x, self))
					dInst(core.OpWriteRegister, 0, 64, 0x1032, dOpReg("rbx", 64), dOpVal(2, 64)),
					{Kind: core.OpBranch, Address: 0x1034, Operands: []core.Operand{dOpVal(1, 64)}, Targets: []core.BlockID{4, 5}},
				}},
				{ID: 5, Address: 0x1040, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 3, 64, 0x1040, dOpReg("rbx", 64)),
					dInst(core.OpReturn, 0, 64, 0x1042, dOpVal(3, 64)),
				}},
			},
		}
		resNoOpt, err := Convert(ctx, amd64LowIR(fn), WithProgramCache(ssa.ProgramCacheMemory))
		if err != nil {
			t.Fatalf("Convert no-opt failed: %v", err)
		}
		resOpt, err := Convert(ctx, amd64LowIR(fn), WithProgramCache(ssa.ProgramCacheMemory), WithSimplifyPhis(true))
		if err != nil {
			t.Fatalf("Convert simplify failed: %v", err)
		}
		fNo := findNamedFunc(resNoOpt.Program, "trivial_phi")
		fOpt := findNamedFunc(resOpt.Program, "trivial_phi")
		if diags := VerifyFunction(fOpt, "trivial_phi_opt"); len(diags) > 0 {
			t.Fatalf("verify failed after simplify: %v", diags)
		}
		nNo, _ := countFunctionPhis(fNo)
		nOpt, _ := countFunctionPhis(fOpt)
		if nNo == 0 || nOpt != 0 {
			t.Fatalf("expected trivial phi elimination %d -> 0, got %d", nNo, nOpt)
		}
		// Second pass must do 0 rewrites (idempotent).
		conv := &converter{ctx: ctx, program: resOpt.Program, function: fOpt}
		st2 := conv.simplifyFunctionPhis(fOpt)
		if st2.EliminatedTrivial != 0 || st2.EliminatedSCC != 0 {
			t.Fatalf("second pass was not idempotent: %+v", st2)
		}
	})

	// Positive 2: 2-node mutually-referential single-seed SCC (irreducible 2-entry loop).
	t.Run("positive-2node-single-seed-scc", func(t *testing.T) {
		fn := core.Function{
			Name: "scc_single_seed", Address: 0x1000,
			Blocks: []core.Block{
				{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rdi", 64)),
					dInst(core.OpWriteRegister, 0, 64, 0x1002, dOpReg("rbx", 64), dOpVal(1, 64)),
					{Kind: core.OpBranch, Address: 0x1004, Operands: []core.Operand{dOpVal(1, 64)}, Targets: []core.BlockID{2, 3}},
				}},
				{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 2, 64, 0x1010, dOpReg("rbx", 64)),
					dInst(core.OpWriteRegister, 0, 64, 0x1012, dOpReg("rbx", 64), dOpVal(2, 64)),
					{Kind: core.OpBranch, Address: 0x1014, Operands: []core.Operand{dOpVal(1, 64)}, Targets: []core.BlockID{3, 4}},
				}},
				{ID: 3, Address: 0x1020, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 3, 64, 0x1020, dOpReg("rbx", 64)),
					dInst(core.OpWriteRegister, 0, 64, 0x1022, dOpReg("rbx", 64), dOpVal(3, 64)),
					{Kind: core.OpBranch, Address: 0x1024, Operands: []core.Operand{dOpVal(1, 64)}, Targets: []core.BlockID{2, 4}},
				}},
				{ID: 4, Address: 0x1030, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 4, 64, 0x1030, dOpReg("rbx", 64)),
					dInst(core.OpReturn, 0, 64, 0x1032, dOpVal(4, 64)),
				}},
			},
		}
		resOpt, err := Convert(ctx, amd64LowIR(fn), WithProgramCache(ssa.ProgramCacheMemory), WithSimplifyPhis(true))
		if err != nil {
			t.Fatalf("Convert failed: %v", err)
		}
		fOpt := findNamedFunc(resOpt.Program, "scc_single_seed")
		if diags := VerifyFunction(fOpt, "scc_single_seed"); len(diags) > 0 {
			t.Fatalf("verify failed: %v", diags)
		}
		nOpt, _ := countFunctionPhis(fOpt)
		if nOpt != 0 {
			t.Fatalf("expected 2-node single-seed SCC to simplify to 0 PHIs, got %d", nOpt)
		}
	})

	// Negative 1: x / x+1 induction recurrence MUST NOT be simplified.
	t.Run("negative-induction-x-plus-1", func(t *testing.T) {
		fn := core.Function{
			Name: "ind_loop", Address: 0x1000,
			Blocks: []core.Block{
				{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rdi", 64)),
					dInst(core.OpWriteRegister, 0, 64, 0x1002, dOpReg("rax", 64), dOpVal(1, 64)),
					{Kind: core.OpJump, Address: 0x1004, Targets: []core.BlockID{2}},
				}},
				{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 2, 64, 0x1010, dOpReg("rax", 64)),
					dConst(3, 1, 64, 0x1012),
					dInst(core.OpAdd, 4, 64, 0x1014, dOpVal(2, 64), dOpVal(3, 64)),
					dInst(core.OpWriteRegister, 0, 64, 0x1016, dOpReg("rax", 64), dOpVal(4, 64)),
					{Kind: core.OpBranch, Address: 0x1018, Operands: []core.Operand{dOpVal(1, 64)}, Targets: []core.BlockID{2, 3}},
				}},
				{ID: 3, Address: 0x1020, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 5, 64, 0x1020, dOpReg("rax", 64)),
					dInst(core.OpReturn, 0, 64, 0x1022, dOpVal(5, 64)),
				}},
			},
		}
		resOpt, err := Convert(ctx, amd64LowIR(fn), WithProgramCache(ssa.ProgramCacheMemory), WithSimplifyPhis(true))
		if err != nil {
			t.Fatalf("Convert failed: %v", err)
		}
		fOpt := findNamedFunc(resOpt.Program, "ind_loop")
		if diags := VerifyFunction(fOpt, "ind_loop"); len(diags) > 0 {
			t.Fatalf("verify failed: %v", diags)
		}
		_, names := countFunctionPhis(fOpt)
		if names["reg:rax"] == 0 {
			t.Fatalf("induction PHI phi(x, x+1) was wrongly eliminated!")
		}
	})

	// Negative 2: 2-seed rotating SCC MUST NOT be simplified.
	t.Run("negative-two-seed-scc", func(t *testing.T) {
		fn := core.Function{
			Name: "two_seed_scc", Address: 0x1000,
			Blocks: []core.Block{
				{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rdi", 64)),
					dInst(core.OpReadRegister, 2, 64, 0x1002, dOpReg("rsi", 64)),
					{Kind: core.OpBranch, Address: 0x1004, Operands: []core.Operand{dOpVal(1, 64)}, Targets: []core.BlockID{2, 3}},
				}},
				{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
					dInst(core.OpWriteRegister, 0, 64, 0x1010, dOpReg("rbx", 64), dOpVal(1, 64)),
					{Kind: core.OpJump, Address: 0x1012, Targets: []core.BlockID{4}},
				}},
				{ID: 3, Address: 0x1020, Instructions: []core.Instruction{
					dInst(core.OpWriteRegister, 0, 64, 0x1020, dOpReg("rbx", 64), dOpVal(2, 64)),
					{Kind: core.OpJump, Address: 0x1022, Targets: []core.BlockID{5}},
				}},
				{ID: 4, Address: 0x1030, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 3, 64, 0x1030, dOpReg("rbx", 64)),
					dInst(core.OpWriteRegister, 0, 64, 0x1032, dOpReg("rbx", 64), dOpVal(3, 64)),
					{Kind: core.OpBranch, Address: 0x1034, Operands: []core.Operand{dOpVal(1, 64)}, Targets: []core.BlockID{5, 6}},
				}},
				{ID: 5, Address: 0x1040, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 4, 64, 0x1040, dOpReg("rbx", 64)),
					dInst(core.OpWriteRegister, 0, 64, 0x1042, dOpReg("rbx", 64), dOpVal(4, 64)),
					{Kind: core.OpBranch, Address: 0x1044, Operands: []core.Operand{dOpVal(2, 64)}, Targets: []core.BlockID{4, 6}},
				}},
				{ID: 6, Address: 0x1050, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 5, 64, 0x1050, dOpReg("rbx", 64)),
					dInst(core.OpReturn, 0, 64, 0x1052, dOpVal(5, 64)),
				}},
			},
		}
		resOpt, err := Convert(ctx, amd64LowIR(fn), WithProgramCache(ssa.ProgramCacheMemory), WithSimplifyPhis(true))
		if err != nil {
			t.Fatalf("Convert failed: %v", err)
		}
		fOpt := findNamedFunc(resOpt.Program, "two_seed_scc")
		_, names := countFunctionPhis(fOpt)
		if names["reg:rbx"] < 2 {
			t.Fatalf("2-seed SCC PHIs were wrongly eliminated: count=%d", names["reg:rbx"])
		}
	})

	// Negative 3 & 4: unseeded cycle (never invent 0!) and type/width mismatch.
	t.Run("negative-unseeded-and-width-mismatch", func(t *testing.T) {
		fn := core.Function{
			Name: "synth_neg", Address: 0x1000,
			Blocks: []core.Block{
				{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rdi", 64)),
					{Kind: core.OpBranch, Address: 0x1004, Operands: []core.Operand{dOpVal(1, 64)}, Targets: []core.BlockID{2, 3}},
				}},
				{ID: 2, Address: 0x1010, Instructions: []core.Instruction{{Kind: core.OpJump, Address: 0x1010, Targets: []core.BlockID{3}}}},
				{ID: 3, Address: 0x1020, Instructions: []core.Instruction{
					dInst(core.OpReturn, 0, 64, 0x1020, dOpVal(1, 64)),
				}},
			},
		}
		_, f, conv := makeBaseProg(t, fn)
		blk3, _ := f.GetBasicBlockByID(f.Blocks[len(f.Blocks)-1])
		// Inject unseeded self-loop PHI pUnseeded = phi(pUnseeded, pUnseeded).
		pUnseeded := ssa.NewPhi(blk3, "reg:rcx")
		pUnseeded.Edge = []int64{pUnseeded.GetId(), pUnseeded.GetId()}
		blk3.Phis = append(blk3.Phis, pUnseeded.GetId())

		// Inject width-mismatched PHI: seed is 64-bit param, PHI type is 32-bit int.
		param, _ := f.GetValueById(f.Params[0])
		pWidth := ssa.NewPhi(blk3, "reg:rdx")
		pWidth.SetType(conv.typeFor(integerType(32)))
		pWidth.Edge = []int64{param.GetId(), param.GetId()}
		param.AddUser(pWidth)
		blk3.Phis = append(blk3.Phis, pWidth.GetId())

		st := conv.simplifyFunctionPhis(f)
		if st.EliminatedTrivial != 0 || st.EliminatedSCC != 0 {
			t.Fatalf("expected 0 eliminations for unseeded/width-mismatch PHIs, got %+v", st)
		}
		if st.Rejected["unseeded-cycle"] == 0 {
			t.Fatalf("expected unseeded-cycle rejection, got %+v", st.Rejected)
		}
		if st.Rejected["type-mismatch"] == 0 {
			t.Fatalf("expected type-mismatch rejection, got %+v", st.Rejected)
		}

		// A type-compatible merge must still preserve a memory read.
		pWidth.SetType(param.GetType())
		conv.memoryReadIDs = map[int64]bool{param.GetId(): true}
		if st := conv.simplifyFunctionPhis(f); st.Rejected["protected-seed"] == 0 || len(pWidth.Edge) != 2 {
			t.Fatalf("lost protected memory read: %+v", st)
		}
		conv.memoryReadIDs = nil
		conv.scalarMemReadIDs = map[int64]bool{pWidth.GetId(): true}
		if st := conv.simplifyFunctionPhis(f); st.Candidates != 1 || len(pWidth.Edge) != 2 {
			t.Fatalf("scalar read became a simplification candidate: %+v", st)
		}
	})
}

func BenchmarkPerf02LivenessAndSimplify(b *testing.B) {
	ctx := context.Background()
	ir := amd64LowIR(buildDeadDiamondsFunction("bench_dead_diamonds", 256))
	for _, tc := range []struct {
		name string
		opts []Option
	}{
		{"baseline", []Option{WithProgramCache(ssa.ProgramCacheMemory), WithDirectIDF(true)}},
		{"liveness_prune", []Option{WithProgramCache(ssa.ProgramCacheMemory), WithDirectIDF(true), WithLivenessPrune(true)}},
		{"liveness_and_simplify", []Option{WithProgramCache(ssa.ProgramCacheMemory), WithDirectIDF(true), WithLivenessPrune(true), WithSimplifyPhis(true)}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				res, err := Convert(ctx, ir, tc.opts...)
				if err != nil {
					b.Fatal(err)
				}
				_ = res.Program.Close()
			}
		})
	}
}
