package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestNativeCallsSkipMissingSSAValues(t *testing.T) {
	prog := NewProgram(ssa.NewProgram(nil, ssa.ProgramCacheMemory, ssa.Application, nil, "", 0), nil)
	missing := &Value{ParentProgram: prog}
	plain := prog.NewConstValue(42)
	parent := ssa.NewBlueprint("Parent")
	child := ssa.NewBlueprint("Child")
	child.AddParentBlueprintRelationOnly(parent)
	wrapBlueprint := func(bp *ssa.Blueprint) *Value {
		bp.SetKind(ssa.BlueprintClass)
		node := ssa.NewConst(bp.Name)
		node.SetProgram(prog.Program)
		node.SetTypeExact(bp)
		value, err := prog.NewValue(node)
		require.NoError(t, err)
		return value
	}
	parentValue, childValue := wrapBlueprint(parent), wrapBlueprint(child)
	frame := sfvm.NewSFFrame(nil, "", nil)
	frame.Flush()

	t.Run(NativeCall_GetBlurpint, func(t *testing.T) {
		call, err := sfvm.GetNativeCall(NativeCall_GetBlurpint)
		require.NoError(t, err)
		ok, got, err := call(sfvm.ValuesOf(missing, plain, childValue), frame, nil)
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, sfvm.ValuesOf(childValue), got)
	})

	t.Run(NativeCall_ExtendsBy, func(t *testing.T) {
		frame.GetSymbolTable().Set("parent", sfvm.ValuesOf(missing, parentValue))
		params := sfvm.NewNativeCallActualParams(&sfvm.RecursiveConfigItem{Key: "0", Value: "parent"})
		call, err := sfvm.GetNativeCall(NativeCall_ExtendsBy)
		require.NoError(t, err)
		ok, got, err := call(sfvm.ValuesOf(missing, plain, parentValue, childValue), frame, params)
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, sfvm.ValuesOf(childValue), got)
	})

	t.Run(NativeCall_GetFilenameByContent, func(t *testing.T) {
		editor := memedit.NewMemEditorWithFileUrl("example", "sample.txt")
		prog.Program.FileList[editor.GetUrl()] = ""
		value := prog.NewConstValue("example", editor.GetFullRange())
		call, err := sfvm.GetNativeCall(NativeCall_GetFilenameByContent)
		require.NoError(t, err)
		ok, got, err := call(sfvm.ValuesOf(missing, value), frame, nil)
		require.NoError(t, err)
		require.True(t, ok)
		require.Len(t, got, 1)
		require.Equal(t, "sample.txt", got[0].(*Value).GetConstValue())
	})
}
