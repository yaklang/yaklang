package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// Regression tests for issue #5551: <getBluePrint>, <extendsBy> and
// <FilenameByContent> dereferenced a *Value whose inner ssa.Value is nil.
//
// Control-flow instructions (If/Loop/Jump/Switch/Assert) are ssa.User but not
// ssa.Value, and Value.GetUsers() wraps every user, so <getUsers> can emit a
// *Value with innerValue == nil. The handlers must skip such values instead of
// panicking; a panic aborts the whole rule through the sfvm recover.

const sfNativeCallNilUserSrc = `package main
func f(x bool) {
    if x { return }
}
func main() { f(true) }
`

func parseSFNativeCallNilUserProgram(t *testing.T) *Program {
	t.Helper()
	prog, err := Parse(sfNativeCallNilUserSrc, WithLanguage(ssaconfig.GO))
	require.NoError(t, err)
	return prog
}

// requireControlFlowUser asserts the fixture really produces an ssaapi.Value
// that wraps a control-flow user and has no inner ssa.Value.
func requireControlFlowUser(t *testing.T, prog *Program) {
	t.Helper()
	res, err := prog.SyntaxFlowWithError(`x as $x`)
	require.NoError(t, err)
	xs := res.GetValues("x")
	require.NotEmpty(t, xs)

	found := false
	for _, x := range xs {
		for _, user := range x.GetUsers() {
			if user.IsNil(true) {
				found = true
			}
		}
	}
	require.True(t, found, "fixture must expose a control-flow user with nil inner value")
}

func TestSFNativeCallSkipsControlFlowUser(t *testing.T) {
	t.Run("getBluePrint", func(t *testing.T) {
		prog := parseSFNativeCallNilUserProgram(t)
		requireControlFlowUser(t, prog)

		res, err := prog.SyntaxFlowWithError(`x<getUsers><getBluePrint()> as $blueprints`)
		require.NoError(t, err)
		require.NotNil(t, res)
		require.Empty(t, res.GetValues("blueprints"))
	})

	t.Run("getCurrentBlueprint", func(t *testing.T) {
		prog := parseSFNativeCallNilUserProgram(t)
		requireControlFlowUser(t, prog)

		res, err := prog.SyntaxFlowWithError(`x<getUsers><getCurrentBlueprint()> as $blueprints`)
		require.NoError(t, err)
		require.NotNil(t, res)
		// No error is the regression signal: the handler used to panic here.
		_ = res.GetValues("blueprints")
	})

	t.Run("getParentsBlueprint", func(t *testing.T) {
		prog := parseSFNativeCallNilUserProgram(t)
		requireControlFlowUser(t, prog)

		res, err := prog.SyntaxFlowWithError(`x<getUsers><getParentsBlueprint> as $blueprints`)
		require.NoError(t, err)
		require.NotNil(t, res)
		_ = res.GetValues("blueprints")
	})

	t.Run("extendsBy", func(t *testing.T) {
		prog := parseSFNativeCallNilUserProgram(t)
		requireControlFlowUser(t, prog)

		// extendsBy resolves its argument by symbol name.
		res, err := prog.SyntaxFlowWithError(`x as $v; x<getUsers><extendsBy(v)> as $extends`)
		require.NoError(t, err)
		require.NotNil(t, res)
		require.Empty(t, res.GetValues("extends"))
	})

	t.Run("FilenameByContent", func(t *testing.T) {
		prog := parseSFNativeCallNilUserProgram(t)
		requireControlFlowUser(t, prog)

		res, err := prog.SyntaxFlowWithError(`x<getUsers><FilenameByContent(filename="y")> as $filenames`)
		require.NoError(t, err)
		require.NotNil(t, res)
		require.Empty(t, res.GetValues("filenames"))
	})
}

// TestSFNativeCallStillHandlesRealValues is the positive control for the guard:
// handlers must keep working when the receiver carries a real ssa.Value.
func TestSFNativeCallStillHandlesRealValues(t *testing.T) {
	t.Run("getBluePrint", func(t *testing.T) {
		prog, err := Parse("class A {}\nclass B extends A {}\n", WithLanguage(ssaconfig.JAVA))
		require.NoError(t, err)

		res, err := prog.SyntaxFlowWithError(`A<getBluePrint> as $blueprints`)
		require.NoError(t, err)
		require.NotEmpty(t, res.GetValues("blueprints"))
	})

	t.Run("FilenameByContent", func(t *testing.T) {
		prog := parseSFNativeCallNilUserProgram(t)

		// An empty pattern matches the inline program's synthetic "/" file.
		res, err := prog.SyntaxFlowWithError(`x<FilenameByContent(filename="")> as $filenames`)
		require.NoError(t, err)
		require.NotEmpty(t, res.GetValues("filenames"))
	})
}

// TestExtendsByResolvesDollarPrefixedSymbol pins the documented a<extendsBy($b)>
// form. The symbol table stores names without '$', so the parameter must be
// stripped before lookup; otherwise the handler reports "can't find symbol".
func TestExtendsByResolvesDollarPrefixedSymbol(t *testing.T) {
	prog := NewProgram(ssa.NewProgram(nil, ssa.ProgramCacheMemory, ssa.Application, nil, "", 0), nil)
	missing := &Value{ParentProgram: prog}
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
	frame.GetSymbolTable().Set("parent", sfvm.ValuesOf(missing, parentValue))

	params := sfvm.NewNativeCallActualParams(&sfvm.RecursiveConfigItem{Key: "0", Value: "$parent"})
	call, err := sfvm.GetNativeCall(NativeCall_ExtendsBy)
	require.NoError(t, err)

	ok, got, err := call(sfvm.ValuesOf(missing, childValue), frame, params)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, sfvm.ValuesOf(childValue), got)
}

func TestExtendsByMultipleParents(t *testing.T) {
	prog, err := Parse(`class Root:
    pass
class First:
    pass
class Second(Root):
    pass
class Child(First, Second):
    pass
class Other:
    pass
`, WithLanguage(ssaconfig.PYTHON))
	require.NoError(t, err)
	for _, tc := range []struct {
		parent  string
		matches int
	}{{"First", 1}, {"Second", 1}, {"Root", 1}, {"Other", 0}, {"Child", 0}} {
		t.Run(tc.parent, func(t *testing.T) {
			result, err := prog.SyntaxFlowWithError(tc.parent + " as $base\nChild<extendsBy($base)> as $hit")
			require.NoError(t, err)
			require.Len(t, result.GetValues("hit"), tc.matches)
		})
	}
}

// TestFilenameByContentSkipsNilEditor covers the second nil guard in the
// handler: a range without an editor used to be logged and then dereferenced.
func TestFilenameByContentSkipsNilEditor(t *testing.T) {
	prog := NewProgram(ssa.NewProgram(nil, ssa.ProgramCacheMemory, ssa.Application, nil, "", 0), nil)
	node := ssa.NewConst("example")
	node.SetProgram(prog.Program)
	node.SetRange(memedit.NewRange(memedit.NewPosition(1, 0), memedit.NewPosition(1, 1)))
	value, err := prog.NewValue(node)
	require.NoError(t, err)
	require.Nil(t, value.GetRange().GetEditor())

	frame := sfvm.NewSFFrame(nil, "", nil)
	frame.Flush()
	call, err := sfvm.GetNativeCall(NativeCall_GetFilenameByContent)
	require.NoError(t, err)

	ok, got, err := call(sfvm.ValuesOf(value), frame, nil)
	require.NoError(t, err)
	require.True(t, ok)
	require.Empty(t, got)
}
