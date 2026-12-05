package csharp2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestBOMLexesAtOriginalOffsets(t *testing.T) {
	const source = "\uFEFFclass Demo {}\nclass Other {}"
	for _, mode := range []string{"parser token stream", "compile unit pre-scan"} {
		t.Run(mode, func(t *testing.T) {
			lexer := newCSharpLexer(antlr.NewInputStream(source))
			listener := antlr4util.NewErrorListener()
			lexer.RemoveErrorListeners()
			lexer.AddErrorListener(listener)
			var first antlr.Token
			if mode == "compile unit pre-scan" {
				tokens := lexer.GetAllTokens()
				require.NotEmpty(t, tokens)
				first = tokens[0]
			} else {
				stream := antlr.NewCommonTokenStream(lexer, antlr.TokenDefaultChannel)
				stream.Fill()
				first = stream.LT(1)
			}
			require.NoError(t, listener.Error())
			require.Equal(t, "class", first.GetText())
			require.Equal(t, 1, first.GetStart())
			require.Equal(t, 1, first.GetLine())
			require.Equal(t, 1, first.GetColumn())
		})
	}

	frontend := CreateBuilder()
	defer frontend.Clearup()
	tree, err := Frontend(source, frontend.GetAntlrCache())
	require.NoError(t, err)
	defer ssa.ReleaseASTRoot(tree)
	require.Equal(t, 1, tree.GetStart().GetStart())
	require.Equal(t, 1, tree.GetStart().GetColumn())
}

func TestNamespaceDeferredBodyUsesItsFileEditor(t *testing.T) {
	config, err := ssaconfig.New(ssaconfig.ModeSSACompile)
	require.NoError(t, err)
	prog := ssa.NewProgram(config, ssa.ProgramCacheMemory, ssa.Application, filesys.NewVirtualFs(), ".", 0)
	prog.SetPreHandler(true)
	unit := prog.NewLibrary("compile-unit", []string{"compile-unit"})
	fb := unit.GetAndCreateFunctionBuilder("", string(ssa.MainFunctionName))
	frontend := CreateBuilder()
	frontend.InitHandler(fb)
	defer frontend.Clearup()

	// Prehandling pushes the source on the unit owner. The application stack
	// may be empty or belong to a different file.
	sources := []struct{ file, method, code string }{
		{"First.cs", "First", "\uFEFFnamespace Demo;\npublic class A {\n public void First() {\n  Emit(42);\n }\n}"},
		{"Second.cs", "Second", "namespace Demo;\npublic class B {\n public void Second() {\n  Emit(42);\n }\n}"},
	}
	for _, src := range sources {
		editor := unit.CreateEditor([]byte(src.code), src.file)
		fb.SetEditor(editor)
		unit.PushEditor(editor)
		tree, err := frontend.ParseAST(src.code, frontend.GetAntlrCache())
		require.NoError(t, err)
		require.NoError(t, frontend.BuildFromAST(tree, fb))
		ssa.ReleaseASTRoot(tree)
		unit.PopEditor(true)
	}
	fb.SetEditor(nil)
	prog.SetPreHandler(false)
	lib, _ := unit.GetLibrary("Demo")
	require.NotNil(t, lib)
	lib.LazyBuildCurrentProgram()
	for _, src := range sources {
		var fn *ssa.Function
		for _, bp := range lib.Blueprint.Values() {
			if method := bp.NormalMethod[src.method]; method != nil {
				fn = method
				break
			}
		}
		require.NotNil(t, fn, src.method)
		require.NotNil(t, fn.GetRange())
		require.NotNil(t, fn.GetRange().GetEditor())
		require.Equal(t, src.file, fn.GetRange().GetEditor().GetFilename())
		calls := 0
		for _, id := range fn.Blocks {
			block, ok := fn.GetBasicBlockByID(id)
			require.True(t, ok)
			for _, instID := range block.Insts {
				inst, ok := lib.GetInstructionById(instID)
				require.True(t, ok)
				if inst.GetOpcode() != ssa.SSAOpcodeCall {
					continue
				}
				calls++
				rng := inst.GetRange()
				require.NotNil(t, rng)
				require.NotNil(t, rng.GetEditor())
				require.Equal(t, src.file, rng.GetEditor().GetFilename())
				require.Equal(t, 4, rng.GetStart().GetLine())
				require.Contains(t, rng.GetText(), "Emit")
			}
		}
		require.Positive(t, calls, src.method)
	}
}
