package ssaapi_test

import (
	"sort"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

const cMemoryIRSource = `struct Slot { int n; };
int next_index(void) { return 1; }
int probe(int i) {
    struct Slot s;
    s.n = 17;
    int first = s.n;
    int second = s.n;
    s.n = 23;
    int a[3];
    a[i] = first;
    a[next_index()] += 1;
    return first + second + s.n;
}`

type cMemoryEvent struct {
	siteID int64
	kind   ssadb.MemOpKind
	order  int
}

func cFieldKey(prog *ssa.Program, targetID int64) string {
	for _, edge := range prog.MemFacts().AliasEdgesByDst(targetID) {
		if edge != nil && ssadb.AliasEdgeKind(edge.EdgeKind) == ssadb.AliasEdgeFieldAddr {
			return edge.FieldKey
		}
	}
	return ""
}

func cMemoryValue(prog *ssa.Program, id int64) ssa.Value {
	value, _ := ssa.GetEx[ssa.Value](prog.Cache, ssa.ToValue, id)
	return value
}

// checkCMemoryIR reads the relational memory facts instead of looking for
// removed OpLoad/OpStore/OpFieldAddr instructions. SSA site values carry the
// def-use chain; the fact rows carry read/write order and field identity.
func checkCMemoryIR(t *testing.T, p *ssaapi.Program) []int64 {
	t.Helper()
	var fn *ssa.Function
	p.Program.EachFunction(func(f *ssa.Function) {
		if f.GetName() == "probe" && len(f.Return) > 0 {
			fn = f
		}
	})
	require.NotNil(t, fn)

	var events []cMemoryEvent
	var loadSites []int64
	var storeValues []int64
	indexUpdates := make(map[int64]int)
	for _, op := range p.Program.MemFacts().AllOps() {
		if op == nil || op.FuncID != fn.GetId() {
			continue
		}
		kind := ssadb.MemOpKind(op.OpKind)
		switch kind {
		case ssadb.MemOpLoad, ssadb.MemOpStore:
			if cFieldKey(p.Program, op.TargetID) != "n" {
				continue
			}
			events = append(events, cMemoryEvent{siteID: op.SiteID, kind: kind, order: int(op.BlockID*1_000_000 + op.InstOrder)})
		case ssadb.MemOpIndexAddr:
			if value := cMemoryValue(p.Program, op.AuxValueID); value != nil {
				if call, ok := ssa.ToCall(value); ok && call != nil {
					method, _ := call.GetValueById(call.Method)
					if method != nil && method.GetName() == "next_index" {
						indexUpdates[op.TargetID]++
					}
				}
			}
		}
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].order < events[j].order })
	var ops []string
	for _, event := range events {
		if event.kind == ssadb.MemOpLoad {
			loadSites = append(loadSites, event.siteID)
			ops = append(ops, "read")
		} else {
			ops = append(ops, "write")
			for _, op := range p.Program.MemFacts().OpsBySite(event.siteID) {
				if op != nil && ssadb.MemOpKind(op.OpKind) == ssadb.MemOpStore {
					storeValues = append(storeValues, op.AuxValueID)
					break
				}
			}
		}
	}

	require.Equal(t, []string{"write", "read", "read", "write", "read"}, ops, fn.DisAsm(ssa.DisAsmDefault))
	require.Len(t, loadSites, 3)
	require.Len(t, storeValues, 2)
	require.NotEmpty(t, indexUpdates)
	for _, count := range indexUpdates {
		require.Equal(t, 1, count, "read-modify-write must evaluate and record the index once")
	}

	for _, id := range []int64{0, 1, 2} {
		val, err := p.NewValue(cMemoryValue(p.Program, loadSites[id]))
		require.NoError(t, err)
		defs := val.GetTopDefs()
		require.NotEmpty(t, defs)
		want := []string{"17", "17", "23"}[id]
		found := false
		for _, def := range defs {
			if def.String() == want {
				found = true
			}
		}
		require.True(t, found, "load %d tops defs %v, want %s", id, defs, want)
	}
	return loadSites
}

func TestCOrderedMemoryAndDataflow(t *testing.T) {
	p, err := ssaapi.Parse(cMemoryIRSource, ssaapi.WithLanguage(ssaconfig.C))
	require.NoError(t, err)
	checkCMemoryIR(t, p)
}

func TestCLoopArrayIndexUsesInductionPhi(t *testing.T) {
	p, err := ssaapi.Parse(`int a[4]; void walk(void) {
    for (int i = 0; i < 4; i++) consume(a[i]);
}`, ssaapi.WithLanguage(ssaconfig.C))
	require.NoError(t, err)
	var cond *ssa.BinOp
	var indexSite *ssadb.IrMemOp
	p.Program.EachFunction(func(fn *ssa.Function) {
		if fn.GetName() != "walk" {
			return
		}
		for _, id := range fn.Blocks {
			block, ok := fn.GetBasicBlockByID(id)
			require.True(t, ok)
			for _, id := range block.Insts {
				inst, ok := block.GetInstructionById(id)
				require.True(t, ok)
				if v, ok := inst.(*ssa.Loop); ok {
					test, _ := v.GetValueById(v.Cond)
					cond, _ = ssa.ToBinOp(test)
				}
			}
		}
	})
	for _, op := range p.Program.MemFacts().AllOps() {
		if op != nil && ssadb.MemOpKind(op.OpKind) == ssadb.MemOpIndexAddr {
			indexSite = op
			break
		}
	}
	require.NotNil(t, cond, "the loop test must not fold to its initial truth value")
	require.EqualValues(t, ssa.OpLt, cond.Op)
	require.NotNil(t, indexSite)
	require.Equal(t, cond.X, indexSite.AuxValueID, "the condition and the array index read the same iteration")
}

func TestCInlineArrayStorageAndValueArguments(t *testing.T) {
	p, err := ssaapi.Parse(`struct Row { int cells[2]; }; static struct Row row;
void take(struct Row value, int cells[2]) { value.cells[1] += 4; }
void caller(void) { int local[2]; take(row, local); }`, ssaapi.WithLanguage(ssaconfig.C))
	require.NoError(t, err)
	var init, copyArg, arrayArg ssa.Value
	for _, op := range p.Program.MemFacts().AllOps() {
		if op == nil || ssadb.MemOpKind(op.OpKind) != ssadb.MemOpStore {
			continue
		}
		if cFieldKey(p.Program, op.TargetID) == "cells" {
			init = cMemoryValue(p.Program, op.AuxValueID)
		}
	}
	p.Program.EachFunction(func(fn *ssa.Function) {
		if fn.GetName() == "take" {
			require.Empty(t, fn.SideEffects, "writes to inline fields of a by-value formal are local")
		}
		for _, bid := range fn.Blocks {
			block, ok := fn.GetBasicBlockByID(bid)
			require.True(t, ok)
			for _, inst := range block.GetInstructionsByIDs(block.Insts) {
				call, ok := inst.(*ssa.Call)
				if !ok || call == nil {
					continue
				}
				method, _ := call.GetValueById(call.Method)
				if method.GetName() == "take" {
					require.Len(t, call.Args, 2)
					copyArg, _ = call.GetValueById(call.Args[0])
					arrayArg, _ = call.GetValueById(call.Args[1])
				}
			}
		}
	})
	_, ok := ssa.ToMake(init)
	require.True(t, ok, "inline array storage must be initialized as an aggregate, not a pointer field")
	copyObj, ok := p.Program.MemFacts().GetObject(copyArg.GetId())
	require.True(t, ok)
	require.Equal(t, ssadb.MemObjectAggregate, ssadb.MemObjectKind(copyObj.Kind))
	_, ok = ssa.ToMake(arrayArg)
	require.True(t, ok, "array arguments must retain the original storage")
}

func TestCOrderedMemoryRoundTrip(t *testing.T) {
	name := uuid.NewString()
	defer ssadb.DeleteProgram(ssadb.GetDB(), name)
	defer ssaapi.ProgramCache.Remove(name)
	fs := filesys.NewVirtualFs()
	fs.AddFile("/proj/probe.c", cMemoryIRSource)
	compiled, err := ssaapi.ParseProjectWithFS(fs, ssaapi.WithLanguage(ssaconfig.C), ssaapi.WithProgramName(name), ssaconfig.WithCompileConcurrency(1))
	require.NoError(t, err)
	require.NotEmpty(t, compiled)
	ids := checkCMemoryIR(t, compiled[0])
	ssaapi.ProgramCache.Remove(name)
	loaded, err := ssaapi.FromDatabase(name)
	require.NoError(t, err)
	require.NotSame(t, compiled[0].Program, loaded.Program)
	require.Equal(t, ssa.ProgramCacheDBRead, loaded.Program.DatabaseKind)
	require.Equal(t, ids, checkCMemoryIR(t, loaded))
}
