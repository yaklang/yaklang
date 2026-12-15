package lowir2ssa

import (
	"context"
	"fmt"
	"math"
	"math/rand"
	"runtime"
	"sort"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func perf01BuildHighDGraph(h int, withBackEdges bool) (map[core.BlockID][]core.BlockID, map[core.BlockID][]core.BlockID) {
	n := 2*h + 2
	preds := make(map[core.BlockID][]core.BlockID, n)
	succs := make(map[core.BlockID][]core.BlockID, n)
	add := func(u, v core.BlockID) {
		succs[u] = append(succs[u], v)
		preds[v] = append(preds[v], u)
	}
	for i := 1; i < n; i++ {
		add(core.BlockID(i), core.BlockID(i+1))
	}
	if withBackEdges {
		for i := 2; i <= h+1; i++ {
			add(core.BlockID(i+h), core.BlockID(i))
		}
	}
	return preds, succs
}

func perf01ClosureFromDF(df map[core.BlockID][]core.BlockID, defs []core.BlockID, live func(core.BlockID) bool) []core.BlockID {
	inSeed := make(map[core.BlockID]bool, len(defs))
	for _, d := range defs {
		inSeed[d] = true
	}
	outSet := make(map[core.BlockID]bool)
	q := append([]core.BlockID(nil), defs...)
	for i := 0; i < len(q); i++ {
		for _, v := range df[q[i]] {
			if outSet[v] || (live != nil && !live(v)) {
				continue
			}
			outSet[v] = true
			if !inSeed[v] {
				inSeed[v] = true
				q = append(q, v)
			}
		}
	}
	out := make([]core.BlockID, 0, len(outSet))
	for id := range outSet {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func perf01SlowDeleteNodeDF(entry core.BlockID, nodes []core.BlockID, succs map[core.BlockID][]core.BlockID) map[core.BlockID][]core.BlockID {
	df := make(map[core.BlockID][]core.BlockID, len(nodes))
	for _, u := range nodes {
		reach := make(map[core.BlockID]bool, len(nodes))
		var q []core.BlockID
		if u != entry {
			reach[entry] = true
			q = append(q, entry)
		}
		for i := 0; i < len(q); i++ {
			for _, v := range succs[q[i]] {
				if v != u && !reach[v] {
					reach[v] = true
					q = append(q, v)
				}
			}
		}
		marked := make(map[core.BlockID]bool)
		for _, x := range nodes {
			if reach[x] {
				continue
			}
			for _, v := range succs[x] {
				if (v == u || reach[v]) && !marked[v] {
					marked[v] = true
					df[u] = append(df[u], v)
				}
			}
		}
	}
	return df
}

func equalBlockSlices(a, b []core.BlockID) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestPerf01IDFSetsSeed404(t *testing.T) {
	rnd := rand.New(rand.NewSource(404))
	ctx := context.Background()
	for trial := 0; trial < 2000; trial++ {
		n := 2 + rnd.Intn(23)
		preds := make(map[core.BlockID][]core.BlockID, n)
		succs := make(map[core.BlockID][]core.BlockID, n)
		nodes := make([]core.BlockID, n)
		for i := 0; i < n; i++ {
			nodes[i] = core.BlockID(i + 1)
		}
		add := func(x, y core.BlockID) {
			for _, v := range succs[x] {
				if v == y {
					return
				}
			}
			succs[x] = append(succs[x], y)
			preds[y] = append(preds[y], x)
		}
		for v := 2; v <= n; v++ {
			add(core.BlockID(1+rnd.Intn(v-1)), core.BlockID(v))
		}
		extra := rnd.Intn(3*n + 1)
		for i := 0; i < extra; i++ {
			add(core.BlockID(1+rnd.Intn(n)), core.BlockID(2+rnd.Intn(n-1)))
		}
		idom := dominators(ctx, 1, preds, succs)
		df := dominanceFrontier(ctx, preds, idom)
		slow := perf01SlowDeleteNodeDF(1, nodes, succs)
		tr, ok := newIDFTree(ctx, 1, preds, succs, idom)
		if !ok {
			t.Fatalf("trial %d: newIDFTree failed", trial)
		}

		var defs []core.BlockID
		liveMap := make(map[core.BlockID]bool, n)
		liveDense := make([]bool, n+1)
		for v := 1; v <= n; v++ {
			id := core.BlockID(v)
			if rnd.Intn(4) == 0 {
				defs = append(defs, id)
			}
			isLive := rnd.Intn(3) != 0
			liveMap[id] = isLive
			liveDense[tr.idxOf[id]] = isLive
		}
		if len(defs) == 0 {
			defs = append(defs, core.BlockID(n))
		}

		for _, masked := range []bool{false, true} {
			var liveFn func(core.BlockID) bool
			var mask []bool
			if masked {
				liveFn = func(id core.BlockID) bool { return liveMap[id] }
				mask = liveDense
			}
			want := perf01ClosureFromDF(slow, defs, liveFn)
			gotFull := perf01ClosureFromDF(df, defs, liveFn)
			gotDirect, ok := tr.queryDense(ctx, defs, mask)
			if !ok {
				t.Fatalf("trial %d masked=%v: queryDense failed", trial, masked)
			}
			if !equalBlockSlices(want, gotFull) || !equalBlockSlices(want, gotDirect) {
				t.Fatalf("trial %d masked=%v mismatch: want=%v full=%v direct=%v defs=%v succs=%v",
					trial, masked, want, gotFull, gotDirect, defs, succs)
			}
		}
	}
}

func TestPerf01CornerGraphs(t *testing.T) {
	ctx := context.Background()
	type corner struct {
		name  string
		entry core.BlockID
		edges [][2]core.BlockID
		defs  []core.BlockID
	}
	cases := []corner{
		{
			name:  "sparse-ids-diamond",
			entry: 100,
			edges: [][2]core.BlockID{{100, 5000}, {100, 99999}, {5000, 777777}, {99999, 777777}},
			defs:  []core.BlockID{5000},
		},
		{
			name:  "head-self-loop-single-def",
			entry: 1,
			edges: [][2]core.BlockID{{1, 2}, {2, 2}, {2, 3}},
			defs:  []core.BlockID{2},
		},
		{
			name:  "multi-latch",
			entry: 1,
			edges: [][2]core.BlockID{{1, 2}, {2, 3}, {2, 4}, {3, 2}, {4, 2}, {4, 5}},
			defs:  []core.BlockID{3},
		},
		{
			name:  "irreducible-scc",
			entry: 1,
			edges: [][2]core.BlockID{{1, 2}, {1, 3}, {2, 3}, {3, 2}, {2, 4}, {3, 4}},
			defs:  []core.BlockID{2},
		},
		{
			name:  "no-join-chain",
			entry: 10,
			edges: [][2]core.BlockID{{10, 20}, {20, 30}, {30, 40}},
			defs:  []core.BlockID{10, 20, 30},
		},
		{
			name:  "dense-switch",
			entry: 1,
			edges: [][2]core.BlockID{
				{1, 2},
				{2, 3}, {2, 4}, {2, 5}, {2, 6}, {2, 7}, {2, 8},
				{3, 9}, {4, 9}, {5, 9}, {6, 9}, {7, 9}, {8, 9},
				{9, 2}, {9, 10},
			},
			defs: []core.BlockID{4, 7},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			preds := map[core.BlockID][]core.BlockID{}
			succs := map[core.BlockID][]core.BlockID{}
			nodeSet := map[core.BlockID]bool{tc.entry: true}
			for _, e := range tc.edges {
				nodeSet[e[0]] = true
				nodeSet[e[1]] = true
				succs[e[0]] = append(succs[e[0]], e[1])
				preds[e[1]] = append(preds[e[1]], e[0])
			}
			nodes := make([]core.BlockID, 0, len(nodeSet))
			for id := range nodeSet {
				nodes = append(nodes, id)
			}
			idom := dominators(ctx, tc.entry, preds, succs)
			df := dominanceFrontier(ctx, preds, idom)
			slow := perf01SlowDeleteNodeDF(tc.entry, nodes, succs)
			tr, ok := newIDFTree(ctx, tc.entry, preds, succs, idom)
			if !ok {
				t.Fatalf("newIDFTree failed for %s", tc.name)
			}
			if tc.name == "no-join-chain" && tr.hasJoin {
				t.Fatalf("no-join-chain should detect hasJoin=false")
			}
			// Also test generation stamp rollover.
			tr.gen = math.MaxUint32
			got, ok := tr.query(ctx, tc.defs, nil)
			if !ok {
				t.Fatalf("query failed")
			}
			want := perf01ClosureFromDF(slow, tc.defs, nil)
			gotFull := perf01ClosureFromDF(df, tc.defs, nil)
			if !equalBlockSlices(want, got) || !equalBlockSlices(want, gotFull) {
				t.Fatalf("mismatch want=%v full=%v direct=%v", want, gotFull, got)
			}
			// Cancelled context must not publish partial result.
			cctx, cancel := context.WithCancel(ctx)
			cancel()
			if res, ok := tr.query(cctx, tc.defs, nil); tr.hasJoin && (ok || len(res) != 0) {
				t.Fatalf("cancelled query returned ok=%v len=%d", ok, len(res))
			}
		})
	}
}

func TestPerf01HighDChainAndAllocation(t *testing.T) {
	ctx := context.Background()
	for _, h := range []int{128, 256, 512, 1024} {
		preds, succs := perf01BuildHighDGraph(h, true)
		idom := dominators(ctx, 1, preds, succs)
		df := dominanceFrontier(ctx, preds, idom)
		totalDF := 0
		for _, list := range df {
			totalDF += len(list)
		}
		wantDF := h * (h + 1)
		if totalDF != wantDF {
			t.Fatalf("h=%d: full DF entries=%d, want %d", h, totalDF, wantDF)
		}
		tr, ok := newIDFTree(ctx, 1, preds, succs, idom)
		if !ok {
			t.Fatalf("h=%d: newIDFTree failed", h)
		}
		n := 2*h + 2
		defs := []core.BlockID{core.BlockID(n - 1)}
		gotDirect, ok := tr.query(ctx, defs, nil)
		if !ok {
			t.Fatalf("h=%d: direct query failed", h)
		}
		gotFull := perf01ClosureFromDF(df, defs, nil)
		if !equalBlockSlices(gotDirect, gotFull) {
			t.Fatalf("h=%d: mismatch len(direct)=%d len(full)=%d", h, len(gotDirect), len(gotFull))
		}
		if tr.stats.FullDFEntriesAllocated != 0 {
			t.Fatalf("direct path allocated %d DF entries", tr.stats.FullDFEntriesAllocated)
		}
	}

	// h=2048, K=16, def at V-1-j: verify exact 32,768 total placements and >=70% memory reduction.
	const h = 2048
	const K = 16
	preds, succs := perf01BuildHighDGraph(h, true)
	idom := dominators(ctx, 1, preds, succs)
	n := len(idom)

	runtime.GC()
	var m1, m2 runtime.MemStats
	runtime.ReadMemStats(&m1)
	df := dominanceFrontier(ctx, preds, idom)
	fullPlacements := 0
	for j := 0; j < K; j++ {
		fullPlacements += len(perf01ClosureFromDF(df, []core.BlockID{core.BlockID(n - 1 - j)}, nil))
	}
	runtime.ReadMemStats(&m2)
	fullAlloc := m2.TotalAlloc - m1.TotalAlloc

	runtime.GC()
	var m3, m4 runtime.MemStats
	runtime.ReadMemStats(&m3)
	tr, ok := newIDFTree(ctx, 1, preds, succs, idom)
	if !ok {
		t.Fatal("h=2048 newIDFTree failed")
	}
	directPlacements := 0
	for j := 0; j < K; j++ {
		got, ok := tr.query(ctx, []core.BlockID{core.BlockID(n - 1 - j)}, nil)
		if !ok {
			t.Fatal("h=2048 direct query failed")
		}
		directPlacements += len(got)
	}
	runtime.ReadMemStats(&m4)
	directAlloc := m4.TotalAlloc - m3.TotalAlloc

	if fullPlacements != 32768 || directPlacements != 32768 {
		t.Fatalf("h=2048 K=16 placements: full=%d direct=%d, want 32768", fullPlacements, directPlacements)
	}
	if tr.stats.FullDFEntriesAllocated != 0 {
		t.Fatalf("expected 0 full DF entries allocated, got %d", tr.stats.FullDFEntriesAllocated)
	}
	reduction := 1.0 - float64(directAlloc)/float64(fullAlloc)
	t.Logf("h=2048 K=16 placements=%d fullAlloc=%dB directAlloc=%dB reduction=%.1f%% nodesVisited=%d edgesVisited=%d",
		directPlacements, fullAlloc, directAlloc, reduction*100, tr.stats.NodesVisited, tr.stats.EdgesVisited)
	if reduction < 0.70 {
		t.Fatalf("expected >=70%% alloc reduction on high-D h=2048 K=16, got %.1f%% (%d -> %d)",
			reduction*100, fullAlloc, directAlloc)
	}
}

func TestPerf01EndToEndConvertEquivalence(t *testing.T) {
	ctx := context.Background()
	fn := core.Function{
		Name:    "diamond_loop_flag",
		Address: 0x1000,
		Blocks: []core.Block{
			{
				ID: 1, Address: 0x1000,
				Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rdi", 64)),
					dInst(core.OpWriteRegister, 0, 64, 0x1002, dOpReg("rax", 64), dOpVal(1, 64)),
					{Kind: core.OpBranch, Address: 0x1004, Operands: []core.Operand{dOpVal(1, 64)}, Targets: []core.BlockID{2, 3}},
				},
			},
			{
				ID: 2, Address: 0x1010,
				Instructions: []core.Instruction{
					dConst(2, 10, 64, 0x1010),
					dInst(core.OpWriteRegister, 0, 64, 0x1012, dOpReg("rax", 64), dOpVal(2, 64)),
					{Kind: core.OpJump, Address: 0x1014, Targets: []core.BlockID{4}},
				},
			},
			{
				ID: 3, Address: 0x1020,
				Instructions: []core.Instruction{
					dConst(3, 20, 64, 0x1020),
					dInst(core.OpWriteRegister, 0, 64, 0x1022, dOpReg("rax", 64), dOpVal(3, 64)),
					{Kind: core.OpJump, Address: 0x1024, Targets: []core.BlockID{4}},
				},
			},
			{
				ID: 4, Address: 0x1030,
				Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 4, 64, 0x1030, dOpReg("rax", 64)),
					dConst(5, 1, 64, 0x1032),
					dInst(core.OpSub, 6, 64, 0x1034, dOpVal(4, 64), dOpVal(5, 64)),
					dInst(core.OpWriteRegister, 0, 64, 0x1036, dOpReg("rax", 64), dOpVal(6, 64)),
					{Kind: core.OpBranch, Address: 0x1038, Operands: []core.Operand{dOpVal(6, 64)}, Targets: []core.BlockID{4, 5}},
				},
			},
			{
				ID: 5, Address: 0x1040,
				Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 7, 64, 0x1040, dOpReg("rax", 64)),
					dInst(core.OpReturn, 0, 64, 0x1042, dOpVal(7, 64)),
				},
			},
		},
	}

	ir := amd64LowIR(fn)
	resBase, err := Convert(ctx, ir, WithProgramCache(ssa.ProgramCacheMemory), WithDirectIDF(false))
	if err != nil {
		t.Fatalf("baseline Convert failed: %v", err)
	}
	resDirect, err := Convert(ctx, ir, WithProgramCache(ssa.ProgramCacheMemory), WithDirectIDF(true))
	if err != nil {
		t.Fatalf("direct Convert failed: %v", err)
	}
	findFn := func(p *ssa.Program) *ssa.Function {
		var out *ssa.Function
		p.Funcs.ForEach(func(_ string, f *ssa.Function) bool {
			if f != nil && f.GetName() == "diamond_loop_flag" {
				out = f
				return false
			}
			return true
		})
		return out
	}
	fBase := findFn(resBase.Program)
	fDir := findFn(resDirect.Program)
	if fBase == nil || fDir == nil {
		t.Fatalf("function missing: base=%v direct=%v", fBase != nil, fDir != nil)
	}
	if diags := VerifyFunction(fDir, "perf01"); len(diags) > 0 {
		t.Fatalf("direct IDF SSA verify errors: %v", diags)
	}
	if len(fBase.Blocks) != len(fDir.Blocks) {
		t.Fatalf("block count mismatch: base=%d direct=%d", len(fBase.Blocks), len(fDir.Blocks))
	}
	for i := range fBase.Blocks {
		bbBase, _ := fBase.GetBasicBlockByID(fBase.Blocks[i])
		bbDir, _ := fDir.GetBasicBlockByID(fDir.Blocks[i])
		if len(bbBase.Phis) != len(bbDir.Phis) {
			t.Fatalf("block %d phi count mismatch: base=%d direct=%d", i, len(bbBase.Phis), len(bbDir.Phis))
		}
	}
}

func BenchmarkIDF(b *testing.B) {
	ctx := context.Background()
	for _, tc := range []struct {
		name      string
		h         int
		backEdges bool
		keys      int
	}{
		{"backedges_h128_k16", 128, true, 16},
		{"backedges_h512_k16", 512, true, 16},
		{"backedges_h1024_k16", 1024, true, 16},
		{"backedges_h2048_k16", 2048, true, 16},
		{"chain_h2048_k16", 2048, false, 16},
	} {
		preds, succs := perf01BuildHighDGraph(tc.h, tc.backEdges)
		idom := dominators(ctx, 1, preds, succs)
		n := len(idom)
		defSets := make([][]core.BlockID, tc.keys)
		for j := 0; j < tc.keys; j++ {
			defSets[j] = []core.BlockID{core.BlockID(n - 1 - j)}
		}
		b.Run(fmt.Sprintf("%s/full_df", tc.name), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				df := dominanceFrontier(ctx, preds, idom)
				total := 0
				for _, defs := range defSets {
					total += len(perf01ClosureFromDF(df, defs, nil))
				}
				if tc.backEdges && tc.h == 2048 && total != 32768 {
					b.Fatalf("unexpected total=%d", total)
				}
			}
		})
		b.Run(fmt.Sprintf("%s/direct_idf", tc.name), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				tr, ok := newIDFTree(ctx, 1, preds, succs, idom)
				if !ok {
					b.Fatal("newIDFTree failed")
				}
				total := 0
				for _, defs := range defSets {
					got, ok := tr.query(ctx, defs, nil)
					if !ok {
						b.Fatal("query failed")
					}
					total += len(got)
				}
				if tc.backEdges && tc.h == 2048 && total != 32768 {
					b.Fatalf("unexpected total=%d", total)
				}
			}
		})
	}
}
