package csource

import (
	"fmt"
	"slices"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Successors use reverse postorder indices. Keep block IDs distinct from them.
func loopGraph(succs [][]int) *cStructurer {
	n := len(succs)
	s := &cStructurer{
		n: n, succsIdx: succs, predsIdx: make([][]int, n),
		rpo: make([]*ssa.BasicBlock, n), rpoIdx: make(map[int64]int, n),
		loops: make(map[int64]*cLoopInfo),
	}
	for i, edges := range succs {
		block := &ssa.BasicBlock{}
		block.SetId(int64(i + 1))
		s.rpo[i] = block
		s.rpoIdx[block.GetId()] = i
		for _, v := range edges {
			s.predsIdx[v] = append(s.predsIdx[v], i)
		}
	}
	s.idom = computeCHKDom(n, func(i int) []int { return s.predsIdx[i] })
	s.domIn, s.domOut = buildTreeEuler(n, 0, func(i int) int { return s.idom[i] })
	return s
}

func TestRenderAgainDropsPreviousLabels(t *testing.T) {
	s := loopGraph([][]int{nil})
	fn := &ssa.Function{}
	s.e = &ssaEmitter{
		fn:       fn,
		blocks:   map[int64]*ssa.BasicBlock{1: s.rpo[0]},
		sigCache: map[int64]cachedSignature{fn.GetId(): {ret: unsignedType(8)}},
	}
	s.emitted = make([]bool, s.n)
	s.inProgress = make([]bool, s.n)
	s.usedLabels = map[int64]bool{1: true}
	s.emitFunction()
	const body = "    return 0;\n"
	if got := s.e.out.String(); got == body {
		t.Fatal("first pass did not emit the requested label")
	}
	s.e.out.Reset()
	s.resetEmission()
	s.emitFunction()
	if got := s.e.out.String(); got != body {
		t.Fatalf("unexpected output after a second pass: %q", got)
	}
}

func TestLoopExitPrefersFirstEqualJoin(t *testing.T) {
	// Two private paths converge on block 5, two on 6. The earlier join
	// must remain outside the loop regardless of map traversal order.
	s := loopGraph([][]int{{0, 1, 2, 3, 4}, {5}, {5}, {6}, {6}, {7}, {7}, nil})
	s.findNaturalLoops()
	loop := s.loops[s.rpo[0].GetId()]
	if loop == nil || loop.followID != s.rpo[5].GetId() ||
		!slices.Equal(loop.blocks, []int{0, 1, 2, 3, 4, 6}) {
		t.Fatalf("unexpected loop exits: %+v", loop)
	}
}

func TestNestedLoopsShareBlocksAcrossLatches(t *testing.T) {
	s := loopGraph([][]int{{1}, {2, 6}, {3, 4}, {2, 4}, {1, 5}, {1}, nil})
	s.findNaturalLoops()
	outer, inner := s.loops[s.rpo[1].GetId()], s.loops[s.rpo[2].GetId()]
	if outer == nil || !slices.Equal(outer.blocks, []int{1, 2, 3, 4, 5}) ||
		!slices.Equal(outer.latches, []int{4, 5}) || outer.followID != s.rpo[6].GetId() {
		t.Fatalf("unexpected outer loop: %+v", outer)
	}
	if inner == nil || !slices.Equal(inner.blocks, []int{2, 3}) || inner.followID != s.rpo[4].GetId() {
		t.Fatalf("unexpected inner loop: %+v", inner)
	}
	for _, blocks := range []loopBody{nil, outer.blocks, inner.blocks, {1, 4, 6}} {
		for i := -1; i <= s.n; i++ {
			if blocks.contains(i) != slices.Contains(blocks, i) {
				t.Fatalf("incorrect membership of %d in %v", i, blocks)
			}
		}
	}
}

func TestLoopExitExpandsPrivateChain(t *testing.T) {
	// Blocks 1 and 2 lead to the follow. The other exit splits and
	// rejoins at 6, which must be visited once, after both predecessors.
	s := loopGraph([][]int{{0, 1, 2, 3}, {8}, {8}, {4, 5}, {6}, {6}, {7}, nil, nil})
	s.findNaturalLoops()
	loop := s.loops[s.rpo[0].GetId()]
	if loop == nil || loop.followID != s.rpo[8].GetId() ||
		!slices.Equal(loop.blocks, []int{0, 1, 2, 3, 4, 5, 6, 7}) {
		t.Fatalf("unexpected private exit blocks: %+v", loop)
	}
}

func BenchmarkLoopPrivateChain(b *testing.B) {
	const n = 4096
	edges := make([][]int, n+1)
	edges[0], edges[1], edges[2] = []int{0, 1, 2, 3}, []int{n}, []int{n}
	for i := 3; i < n-1; i++ {
		edges[i] = []int{i + 1}
	}
	s := loopGraph(edges)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.loopList = nil
		clear(s.loops)
		s.findNaturalLoops()
	}
}

func switchGraph(labels, targets int, fallback int64) (*cStructurer, *ssa.BasicBlock) {
	sw := &ssa.Switch{DefaultBlock: &ssa.BasicBlock{}}
	sw.DefaultBlock.SetId(fallback)
	for i := 0; i < labels; i++ {
		sw.Label = append(sw.Label, ssa.SwitchLabel{Dest: int64(targets - i%targets)})
	}
	e := &ssaEmitter{instCache: map[int64]ssa.Instruction{1: sw}}
	return &cStructurer{e: e}, &ssa.BasicBlock{Insts: []int64{1}}
}

func TestSwitchSuccessorsKeepFirstReachableOccurrence(t *testing.T) {
	for _, targets := range []int{1, 64, 65, 130, 4097} {
		s, block := switchGraph(2*targets, targets, 1)
		var want []int64
		reachable := make(map[int64]bool)
		var odds []int64
		for id := int64(targets); id > 0; id-- {
			want = append(want, id)
			if id%2 != 0 {
				reachable[id] = true
				odds = append(odds, id)
			}
		}
		if got := s.blockSuccs(block, nil); !slices.Equal(got, want) {
			t.Fatalf("duplicate default or out-of-order targets for %d labels", 2*targets)
		}
		if got := s.blockSuccs(block, reachable); !slices.Equal(got, odds) {
			t.Fatalf("incorrect reachable targets for %d labels", 2*targets)
		}
	}
	s, block := switchGraph(32, 32, 99)
	if got := s.blockSuccs(block, nil); len(got) != 33 || got[32] != 99 {
		t.Fatalf("missing distinct default: %v", got)
	}
}

func BenchmarkNaturalLoopExits(b *testing.B) {
	for _, n := range []int{16, 256, 1024} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			// Each self-loop has two exits leading to a shared continuation.
			edges := make([][]int, 3*n+1)
			for i := 0; i < 3*n; i += 3 {
				edges[i] = []int{i, i + 1, i + 2}
				edges[i+1], edges[i+2] = []int{i + 3}, []int{i + 3}
			}
			s := loopGraph(edges)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				s.loopList = nil
				s.loops = make(map[int64]*cLoopInfo)
				s.findNaturalLoops()
			}
		})
	}
}

func BenchmarkSwitchSuccessors(b *testing.B) {
	for _, tc := range []struct{ labels, targets int }{
		{16, 16}, {512, 512}, {4096, 4096}, {4096, 4}, {4096, 32},
	} {
		b.Run(fmt.Sprintf("%d-%d", tc.labels, tc.targets), func(b *testing.B) {
			s, block := switchGraph(tc.labels, tc.targets, 1)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				s.blockSuccs(block, nil)
			}
		})
	}
}
