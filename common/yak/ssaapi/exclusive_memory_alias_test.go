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

// WithMemoryAlias also follows a store made through a pointer alias.
func TestMemoryAliasIndirectStore(t *testing.T) {
	prog, err := ssaapi.Parse(`int main(void) {
    int value = 0;
    int *p = &value;
    *p = 7;
    return value;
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
	if load == nil {
		t.Skip("frontend folded the pointer read before the memory bridge")
	}

	value, err := prog.NewValue(load)
	require.NoError(t, err)
	defs := value.GetTopDefs(ssaapi.WithMemoryAlias())
	found := false
	for _, def := range defs {
		if def.String() == "7" {
			found = true
			break
		}
	}
	require.True(t, found, "expected the indirect store value 7, got %v", defs)
}
