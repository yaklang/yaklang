package lowir2ssa

import (
	"context"
	"math/rand"
	"reflect"
	"sort"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func buildTestGraphFn(name string, entry core.BlockID, nodes []core.BlockID, edges [][2]core.BlockID) core.Function {
	out := map[core.BlockID][]core.BlockID{}
	for _, e := range edges {
		out[e[0]] = append(out[e[0]], e[1])
	}
	nextVal := core.ValueID(1)
	nv := func() core.ValueID { id := nextVal; nextVal++; return id }
	blocks := make([]core.Block, 0, len(nodes))
	for i, id := range nodes {
		addr := uint64(0x1000 + i*0x10)
		succs := out[id]
		var insts []core.Instruction
		switch len(succs) {
		case 0:
			c := nv()
			insts = []core.Instruction{dConst(c, uint64(id), 64, addr), dInst(core.OpReturn, 0, 64, addr+4, dOpVal(c, 64))}
		case 1:
			insts = []core.Instruction{{Kind: core.OpJump, Address: addr, Targets: []core.BlockID{succs[0]}}}
		case 2:
			r := nv()
			insts = []core.Instruction{
				dInst(core.OpReadRegister, r, 64, addr, dOpReg("rdi", 64)),
				{Kind: core.OpBranch, Address: addr + 4, Operands: []core.Operand{dOpVal(r, 64)}, Targets: []core.BlockID{succs[0], succs[1]}},
			}
		default:
			r := nv()
			insts = append(insts, dInst(core.OpReadRegister, r, 64, addr, dOpReg("rdi", 64)))
			ops := []core.Operand{dOpVal(r, 64)}
			targs := []core.BlockID{succs[0]}
			for k := 1; k < len(succs); k++ {
				cv := nv()
				insts = append(insts, dConst(cv, uint64(k), 64, addr+uint64(k)))
				ops = append(ops, dOpVal(cv, 64))
				targs = append(targs, succs[k])
			}
			insts = append(insts, core.Instruction{Kind: core.OpSwitch, Address: addr + 8, Operands: ops, Targets: targs})
		}
		blocks = append(blocks, core.Block{ID: id, Address: addr, Instructions: insts})
	}
	// Ensure entry is at index 0.
	for i := range blocks {
		if blocks[i].ID == entry && i != 0 {
			blocks[0], blocks[i] = blocks[i], blocks[0]
			break
		}
	}
	return core.Function{Name: name, Address: 0x1000, Blocks: blocks}
}

func TestPhi04DominatorNaturalLoopsAndIrreducibleSCC(t *testing.T) {
	ctx := context.Background()

	// G01: self-loop H->H, H->X -> synthetic preheader P, natural loop body = {H} only (never includes P).
	t.Run("G01_SelfLoopBodyExcludesPreheader", func(t *testing.T) {
		fn := buildTestGraphFn("G01", 1, []core.BlockID{1, 2}, [][2]core.BlockID{{1, 1}, {1, 2}})
		cfg := buildFunctionCFG(ctx, fn)
		idom := dominators(ctx, cfg.Entry, cfg.Preds, cfg.Succs)
		lt := analyzeLoops(ctx, cfg, idom)
		nl := lt.NaturalLoops[1]
		if nl == nil || !nl.Body[1] || len(nl.Body) != 1 || nl.Body[cfg.Entry] {
			t.Fatalf("G01 natural loop body = %+v, want {1} only (excluding P=%d)", nl, cfg.Entry)
		}
		if len(lt.ResidualSCCs) != 0 {
			t.Fatalf("G01 unexpected residual SCCs: %+v", lt.ResidualSCCs)
		}
	})

	// G04: irreducible S->A, S->B, A->B, B->A, B->X -> NO natural back-edges, residual SCC {A, B} with entries A, B.
	t.Run("G04_IrreducibleNoBackEdges", func(t *testing.T) {
		const S, A, B, X core.BlockID = 1, 2, 3, 4
		edges := [][2]core.BlockID{{S, A}, {S, B}, {A, B}, {B, A}, {B, X}}
		for seed := int64(0); seed < 16; seed++ {
			nonEntry := []core.BlockID{A, B, X}
			rng := rand.New(rand.NewSource(seed))
			rng.Shuffle(len(nonEntry), func(i, j int) { nonEntry[i], nonEntry[j] = nonEntry[j], nonEntry[i] })
			nodes := append([]core.BlockID{S}, nonEntry...)
			fn := buildTestGraphFn("G04", S, nodes, edges)
			cfg := buildFunctionCFG(ctx, fn)
			idom := dominators(ctx, cfg.Entry, cfg.Preds, cfg.Succs)
			lt := analyzeLoops(ctx, cfg, idom)
			if len(lt.BackEdges) != 0 {
				t.Fatalf("seed %d: G04 got back edges %v, want empty", seed, lt.BackEdges)
			}
			if len(lt.ResidualSCCs) != 1 {
				t.Fatalf("seed %d: G04 residual SCCs = %+v, want 1 SCC {2,3}", seed, lt.ResidualSCCs)
			}
			got := append([]core.BlockID(nil), lt.ResidualSCCs[0].Blocks...)
			sort.Slice(got, func(i, j int) bool { return got[i] < got[j] })
			if !reflect.DeepEqual(got, []core.BlockID{A, B}) {
				t.Fatalf("seed %d: SCC blocks = %v, want [2 3]", seed, got)
			}
		}
	})

	// G08: outer natural loop L->O containing inner irreducible SCC {A, B}.
	t.Run("G08_NaturalOuterWithIrreducibleInner", func(t *testing.T) {
		const S, O, A, B, L, X core.BlockID = 1, 2, 3, 4, 5, 6
		edges := [][2]core.BlockID{{S, O}, {O, A}, {O, B}, {A, B}, {B, A}, {B, L}, {L, O}, {O, X}}
		for seed := int64(0); seed < 16; seed++ {
			nonEntry := []core.BlockID{O, A, B, L, X}
			rng := rand.New(rand.NewSource(seed))
			rng.Shuffle(len(nonEntry), func(i, j int) { nonEntry[i], nonEntry[j] = nonEntry[j], nonEntry[i] })
			nodes := append([]core.BlockID{S}, nonEntry...)
			fn := buildTestGraphFn("G08", S, nodes, edges)
			cfg := buildFunctionCFG(ctx, fn)
			idom := dominators(ctx, cfg.Entry, cfg.Preds, cfg.Succs)
			lt := analyzeLoops(ctx, cfg, idom)
			if len(lt.BackEdges) != 1 || !lt.BackEdges[[2]core.BlockID{L, O}] {
				t.Fatalf("seed %d: G08 back edges = %v, want only (L->O)", seed, lt.BackEdges)
			}
			if len(lt.ResidualSCCs) != 1 {
				t.Fatalf("seed %d: G08 residual SCCs = %+v, want 1 SCC {A,B}", seed, lt.ResidualSCCs)
			}
			got := append([]core.BlockID(nil), lt.ResidualSCCs[0].Blocks...)
			sort.Slice(got, func(i, j int) bool { return got[i] < got[j] })
			if !reflect.DeepEqual(got, []core.BlockID{A, B}) {
				t.Fatalf("seed %d: SCC blocks = %v, want [3 4]", seed, got)
			}
		}
	})

	// Sandwiched non-latch exit block in block order between H and latch L must NOT be in natural loop body.
	t.Run("SandwichedExitNotInLoopBody", func(t *testing.T) {
		const S, H, Exit, L core.BlockID = 1, 2, 3, 4
		fn := buildTestGraphFn("sandwiched", S, []core.BlockID{S, H, Exit, L}, [][2]core.BlockID{
			{S, H}, {H, Exit}, {H, L}, {L, H},
		})
		cfg := buildFunctionCFG(ctx, fn)
		idom := dominators(ctx, cfg.Entry, cfg.Preds, cfg.Succs)
		lt := analyzeLoops(ctx, cfg, idom)
		nl := lt.NaturalLoops[H]
		if nl == nil || !nl.Body[H] || !nl.Body[L] || nl.Body[Exit] {
			t.Fatalf("natural loop body = %+v, want {H, L} excluding sandwiched Exit", nl)
		}
	})
}
