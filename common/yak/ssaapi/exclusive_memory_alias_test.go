package ssaapi_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// WithMemoryAlias lets a load through one union member see a store through a
// sibling member: both projections share offset 0 in the byte layout.
func TestMemoryAliasUnionSiblingStore(t *testing.T) {
	prog, err := ssaapi.Parse(`union U { int as_int; int as_other; };
int main(void) {
    union U u;
    u.as_int = 42;
    return u.as_other;
}`, ssaapi.WithLanguage(ssaconfig.C))
	require.NoError(t, err)

	var load *ssa.UnOp
	prog.Program.EachFunction(func(fn *ssa.Function) {
		if fn.GetName() != "main" {
			return
		}
		for _, blockID := range fn.Blocks {
			block, ok := fn.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, instID := range block.Insts {
				inst, ok := block.GetInstructionById(instID)
				if !ok || inst == nil {
					continue
				}
				un, ok := ssa.ToUnOp(inst)
				if ok && un != nil && un.Op == ssa.OpLoad {
					load = un
				}
			}
		}
	})
	require.NotNil(t, load, "the union member read must remain a load")

	value, err := prog.NewValue(load)
	require.NoError(t, err)
	defs := value.GetTopDefs(ssaapi.WithMemoryAlias())
	require.NotEmpty(t, defs, "union sibling store must be reachable with the memory bridge")
	found := false
	for _, def := range defs {
		if def.String() == "42" {
			found = true
			break
		}
	}
	require.True(t, found, "expected the stored constant 42, got %v", defs)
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

	var store *ssa.BinOp
	prog.Program.EachFunction(func(fn *ssa.Function) {
		if fn.GetName() != "write_through" {
			return
		}
		for _, blockID := range fn.Blocks {
			block, ok := fn.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, instID := range block.Insts {
				inst, ok := block.GetInstructionById(instID)
				if !ok || inst == nil {
					continue
				}
				bin, ok := ssa.ToBinOp(inst)
				if ok && bin != nil && bin.Op == ssa.OpStore {
					store = bin
				}
			}
		}
	})
	require.NotNil(t, store, "the indirect write must remain a store")

	sources := ssa.MemIndirectStoreSources(prog.Program, store.X)
	require.Contains(t, sources, store.Y, "the store value must be linked to its address")
	places := prog.Program.ResolvePlaces(store.X)
	require.NotEmpty(t, places, "the store address must resolve to the parameter object")
}
