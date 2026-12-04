package ssaapi_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// WithMemoryAlias lets a load through one union member see a store through a
// sibling member: both projections share offset 0 in the byte layout.
func cFieldOffset(prog *ssa.Program, targetID int64) int64 {
	for _, edge := range prog.MemFacts().AliasEdgesByDst(targetID) {
		if edge != nil && ssadb.AliasEdgeKind(edge.EdgeKind) == ssadb.AliasEdgeFieldAddr {
			return edge.ConstOffset
		}
	}
	return -1
}

func TestMemoryAliasUnionSiblingStore(t *testing.T) {
	prog, err := ssaapi.Parse(`union U { int as_int; int as_other; };
int main(void) {
    union U u;
    u.as_int = 42;
    return u.as_other;
}`, ssaapi.WithLanguage(ssaconfig.C))
	require.NoError(t, err)

	var loadSite, loadTarget, storeTarget, storeValue int64
	for _, op := range prog.Program.MemFacts().AllOps() {
		if op == nil {
			continue
		}
		switch ssadb.MemOpKind(op.OpKind) {
		case ssadb.MemOpLoad:
			if cFieldKey(prog.Program, op.TargetID) == "as_other" {
				loadSite = op.SiteID
				loadTarget = op.TargetID
			}
		case ssadb.MemOpStore:
			if cFieldKey(prog.Program, op.TargetID) == "as_int" {
				storeTarget = op.TargetID
				storeValue = op.AuxValueID
			}
		}
	}
	require.NotZero(t, loadTarget, "the union member read must keep a memory fact")
	require.NotZero(t, storeTarget, "the union sibling write must keep a memory fact")
	require.NotZero(t, storeValue, "the union sibling write value must be recorded")
	loadOffset := cFieldOffset(prog.Program, loadTarget)
	storeOffset := cFieldOffset(prog.Program, storeTarget)
	require.Equal(t, storeOffset, loadOffset, "union siblings must share one byte offset")
	require.NotZero(t, loadSite, "the union member read must keep a site")

	loadValue, ok := prog.Program.GetInstructionById(loadSite)
	require.True(t, ok)
	loaded, err := prog.NewValue(loadValue.(ssa.Value))
	require.NoError(t, err)
	found := false
	for _, def := range loaded.GetTopDefs(ssaapi.WithMemoryAlias()) {
		if def.String() == "42" {
			found = true
			break
		}
	}
	require.True(t, found, "memory alias must trace the sibling store value")
}

// WithMemoryAlias records a store made through a pointer alias. The C
// frontend folds the read-back into the stored constant, so the regression
// target is the fact edge, not a synthetic load.
func TestMemoryAliasIndirectStoreFact(t *testing.T) {
	prog, err := ssaapi.Parse(`int write_through(int *p) {
    *p = 7;
    return *p;
}`, ssaapi.WithLanguage(ssaconfig.C))
	require.NoError(t, err)

	var store *ssadb.IrMemOp
	for _, op := range prog.Program.MemFacts().AllOps() {
		if op != nil && op.OpKind == int64(ssadb.MemOpStore) {
			store = op
			break
		}
	}
	require.NotNil(t, store, "the indirect write must keep a store fact")

	sources := ssa.MemIndirectStoreSources(prog.Program, store.TargetID)
	require.Contains(t, sources, store.AuxValueID, "the store value must be linked to its address")
	places := prog.Program.ResolvePlaces(store.TargetID)
	require.NotEmpty(t, places, "the store address must resolve to the parameter object")
}
