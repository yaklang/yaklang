package ssaapi_test

import (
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

// Both consumers walk the same instructions. In particular, a load that only
// appears in a fact side table, or is replaced with its reaching definition at
// the return, would pass the dataflow check but fail the operand checks.
func checkCMemoryIR(t *testing.T, p *ssaapi.Program) []int64 {
	t.Helper()
	var fn *ssa.Function
	p.Program.EachFunction(func(f *ssa.Function) {
		if f.GetName() == "probe" && len(f.Return) > 0 {
			fn = f
		}
	})
	require.NotNil(t, fn)
	var ops []string
	var loads []*ssa.UnOp
	var stores []*ssa.BinOp
	var updates []int64
	var indexedStore *ssa.BinOp
	var calls []int64
	var ret *ssa.Return
	for _, bid := range fn.Blocks {
		block, ok := fn.GetBasicBlockByID(bid)
		require.True(t, ok)
		for _, id := range block.Insts {
			inst, ok := block.GetInstructionById(id)
			require.True(t, ok)
			var address int64
			var kind ssadb.MemOpKind
			switch {
			case inst.GetOpcode() == ssa.SSAOpcodeCall:
				c, _ := ssa.ToCall(inst)
				method, _ := c.GetValueById(c.Method)
				if method.GetName() == "next_index" {
					calls = append(calls, id)
				}
			case inst.GetOpcode() == ssa.SSAOpcodeReturn:
				ret, _ = ssa.ToReturn(inst)
			case inst.GetOpcode() == ssa.SSAOpcodeUnOp:
				u, _ := ssa.ToUnOp(inst)
				if u.Op != ssa.OpLoad {
					continue
				}
				address, kind = u.X, ssadb.MemOpLoad
			case inst.GetOpcode() == ssa.SSAOpcodeBinOp:
				b, _ := ssa.ToBinOp(inst)
				if b.Op != ssa.OpStore {
					continue
				}
				address, kind = b.X, ssadb.MemOpStore
			}
			if address == 0 {
				continue
			}
			v, _ := fn.GetValueById(address)
			addr, ok := ssa.ToBinOp(v)
			require.True(t, ok)
			require.EqualValues(t, ssa.OpFieldAddr, addr.Op)
			var fact *ssadb.IrMemOp
			for _, candidate := range p.Program.MemFacts().OpsBySite(id) {
				if candidate != nil && ssadb.MemOpKind(candidate.OpKind) == kind {
					fact = candidate
					break
				}
			}
			require.NotNil(t, fact, "missing memory op %s at site %d", kind, id)
			require.Equal(t, address, fact.TargetID)
			key, _ := fn.GetValueById(addr.Y)
			if lit, ok := ssa.ToConstInst(key); ok && lit.VarString() == "n" {
				if kind == ssadb.MemOpLoad {
					u, _ := ssa.ToUnOp(inst)
					loads = append(loads, u)
					ops = append(ops, "read")
				} else {
					b, _ := ssa.ToBinOp(inst)
					stores = append(stores, b)
					ops = append(ops, "write")
				}
			} else if _, ok := ssa.ToCall(key); ok {
				updates = append(updates, address)
			} else if key.GetId() == fn.Params[0] && kind == ssadb.MemOpStore {
				indexedStore, _ = ssa.ToBinOp(inst)
			}
		}
	}
	require.Equal(t, []string{"write", "read", "read", "write", "read"}, ops, fn.DisAsm(ssa.DisAsmDefault))
	require.NotEqual(t, loads[0].GetId(), loads[1].GetId())
	require.Equal(t, stores[0].Y, loads[0].Reaching)
	require.Equal(t, stores[0].Y, loads[1].Reaching)
	require.Equal(t, stores[1].Y, loads[2].Reaching)
	require.NotNil(t, indexedStore, "a[i] keeps its runtime index")
	require.Equal(t, loads[0].GetId(), indexedStore.Y)
	require.Len(t, calls, 1, "evaluate the index expression once")
	require.Len(t, updates, 2)
	require.Equal(t, updates[0], updates[1], "read-modify-write must reuse one address")
	require.NotNil(t, ret)
	require.Len(t, ret.Results, 1)
	sumVal, _ := fn.GetValueById(ret.Results[0])
	sum, ok := ssa.ToBinOp(sumVal)
	require.True(t, ok)
	require.Equal(t, loads[2].GetId(), sum.Y)
	pairVal, _ := fn.GetValueById(sum.X)
	pair, ok := ssa.ToBinOp(pairVal)
	require.True(t, ok)
	require.Equal(t, loads[0].GetId(), pair.X)
	require.Equal(t, loads[1].GetId(), pair.Y)
	for i, load := range loads {
		val, err := p.NewValue(load)
		require.NoError(t, err)
		defs := val.GetTopDefs()
		require.Len(t, defs, 1)
		require.Equal(t, load.Reaching, defs[0].GetId())
		require.Equal(t, []string{"17", "17", "23"}[i], defs[0].String())
	}
	return []int64{loads[0].GetId(), loads[1].GetId(), loads[2].GetId()}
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
	var cond, addr *ssa.BinOp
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
				switch v := inst.(type) {
				case *ssa.Loop:
					test, _ := v.GetValueById(v.Cond)
					cond, _ = ssa.ToBinOp(test)
				case *ssa.BinOp:
					if v.Op == ssa.OpFieldAddr {
						addr = v
					}
				}
			}
		}
	})
	require.NotNil(t, cond, "the loop test must not fold to its initial truth value")
	require.EqualValues(t, ssa.OpLt, cond.Op)
	require.NotNil(t, addr)
	require.Equal(t, cond.X, addr.Y, "the condition and the array index read the same iteration")
	v, _ := cond.GetValueById(cond.X)
	phi, ok := ssa.ToPhi(v)
	require.True(t, ok)
	require.Len(t, phi.Edge, 2)
}

func TestCInlineArrayStorageAndValueArguments(t *testing.T) {
	p, err := ssaapi.Parse(`struct Row { int cells[2]; }; static struct Row row;
void take(struct Row value, int cells[2]) { value.cells[1] += 4; }
void caller(void) { int local[2]; take(row, local); }`, ssaapi.WithLanguage(ssaconfig.C))
	require.NoError(t, err)
	var init, copyArg, arrayArg ssa.Value
	p.Program.EachFunction(func(fn *ssa.Function) {
		if fn.GetName() == "take" {
			require.Empty(t, fn.SideEffects, "writes to inline fields of a by-value formal are local")
		}
		for _, bid := range fn.Blocks {
			block, ok := fn.GetBasicBlockByID(bid)
			require.True(t, ok)
			for _, inst := range block.GetInstructionsByIDs(block.Insts) {
				switch v := inst.(type) {
				case *ssa.BinOp:
					if v.Op != ssa.OpStore {
						continue
					}
					address, _ := v.GetValueById(v.X)
					field, ok := ssa.ToBinOp(address)
					if !ok || field.Op != ssa.OpFieldAddr {
						continue
					}
					key, _ := v.GetValueById(field.Y)
					if name, ok := ssa.ToConstInst(key); ok && name.VarString() == "cells" {
						init, _ = v.GetValueById(v.Y)
						require.Equal(t, ssa.SliceTypeKind, field.GetType().GetTypeKind())
					}
				case *ssa.Call:
					method, _ := v.GetValueById(v.Method)
					if method.GetName() == "take" {
						require.Len(t, v.Args, 2)
						copyArg, _ = v.GetValueById(v.Args[0])
						arrayArg, _ = v.GetValueById(v.Args[1])
					}
				}
			}
		}
	})
	_, ok := ssa.ToMake(init)
	require.True(t, ok, "inline array storage must be initialized as an aggregate, not a pointer field")
	copy, ok := ssa.ToUnOp(copyArg)
	require.True(t, ok)
	require.EqualValues(t, ssa.OpValueCopy, copy.Op)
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
