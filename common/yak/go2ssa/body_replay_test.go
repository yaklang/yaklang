package go2ssa

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	gol "github.com/yaklang/yaklang/common/yak/antlr4go/parser"
)

func TestGoDeferredBodyReplay(t *testing.T) {
	src := "package p\n" +
		"type C struct{x int}\n" +
		"func (c C) M() int { return c.x }\n" +
		"func id[T any](x T) T {\n/* } { */\n return x\n}\n" +
		"func 中文() string {return `" + strings.Repeat("文 } { ", 4000) + "`}\n" +
		"func nested() int { fn:=func() int{return 7}; return fn() }\n"
	for _, text := range []string{src, strings.ReplaceAll(src, "\n", "\r\n")} {
		b := &SSABuilder{}
		tree, err := b.ParseAST(text, nil)
		require.NoError(t, err)
		root := tree.(*gol.SourceFileContext)
		require.True(t, root.GetParser().(*gol.GoParser).Replayable)
		f := &goSourceBodies{text: text}
		outline := f.outline(root)
		require.NotNil(t, outline)
		require.Equal(t, text, f.text)
		require.Equal(t, collectSpans(root), collectSpans(outline))
		originals := map[blockSpan]string{}
		for _, sp := range collectSpans(root) {
			originals[sp] = string([]rune(text)[sp.start : sp.stop+1])
		}
		ast := &astbuilder{largeSource: f}
		var bodies []bodyRef
		for _, d := range outline.AllFunctionDecl() {
			bodies = append(bodies, ast.captureBody(d.Block()))
		}
		for _, d := range outline.AllMethodDecl() {
			bodies = append(bodies, ast.captureBody(d.Block()))
		}
		require.Len(t, bodies, 4)
		for i := len(bodies) - 1; i >= 0; i-- {
			ref := bodies[i]
			block := ref.load()
			require.NotNil(t, block)
			require.Equal(t, ref.span.start, block.GetStart().GetStart())
			require.Equal(t, ref.span.stop, block.GetStop().GetStop())
			require.Equal(t, i, len(f.blocks))
			require.Empty(t, f.text)
			require.Contains(t, originals[ref.span], "{")
			if i == 1 {
				require.Contains(t, block.GetText(), "文 } { ")
			}
			if i == 2 {
				require.Contains(t, block.GetText(), "return7")
			}
		}
		// The caller's original AST is still usable.
		require.Contains(t, root.GetText(), "文 } { ")
		mismatch := &goSourceBodies{text: "package p"}
		require.Nil(t, mismatch.outline(root))
	}
}

func TestGoDeferredBodyKeepsRecoveredTree(t *testing.T) {
	b := &SSABuilder{}
	ast, err := b.ParseAST("package p\nfunc f(){ x:=1 y:=2; _=y }\n", nil)
	require.Error(t, err)
	root := ast.(*gol.SourceFileContext)
	require.False(t, root.GetParser().(*gol.GoParser).Replayable)
	block := root.AllFunctionDecl()[0].Block()
	ref := (&astbuilder{}).captureBody(block)
	require.Same(t, block, ref.load())
}

func TestGoBlockReplayUsesAbsolutePositions(t *testing.T) {
	for _, newline := range []string{"\n", "\r\n"} {
		text := strings.Join([]string{
			"package p", "type Box[T any] struct { v T }",
			"func init(){ /* } */ }",
			"func (x Box[T]) 取() T { return x.v }",
			"func id[T any](x T) T { fn:=func() T {return x};return fn() }",
			"func message() string{return `" + strings.Repeat("文 { } ", 19000) + "`}", ""}, newline)
		tree, err := (&SSABuilder{}).ParseAST(text, nil)
		require.NoError(t, err)
		root := tree.(*gol.SourceFileContext)
		f := &goSourceBodies{text: text}
		outline := f.outline(root)
		require.NotNil(t, outline)
		builder := &astbuilder{largeSource: f}
		var original []gol.IBlockContext
		var refs []bodyRef
		for i, d := range outline.AllFunctionDecl() {
			original = append(original, root.AllFunctionDecl()[i].Block())
			refs = append(refs, builder.captureBody(d.Block()))
		}
		for i, d := range outline.AllMethodDecl() {
			original = append(original, root.AllMethodDecl()[i].Block())
			refs = append(refs, builder.captureBody(d.Block()))
		}
		bad := refs[0]
		bad.span.stop--
		require.Nil(t, bad.replayBlock())
		for i := len(refs) - 1; i >= 0; i-- {
			got := refs[i].load()
			want := original[i]
			require.NotNil(t, got)
			require.Nil(t, f.blocks)
			require.Equal(t, want.GetText(), got.GetText())
			require.Equal(t, want.GetStart().GetStart(), got.GetStart().GetStart())
			require.Equal(t, want.GetStart().GetLine(), got.GetStart().GetLine())
			require.Equal(t, want.GetStart().GetColumn(), got.GetStart().GetColumn())
			require.Equal(t, want.GetStop().GetStop(), got.GetStop().GetStop())
			require.Equal(t, want.GetStop().GetLine(), got.GetStop().GetLine())
			require.Equal(t, want.GetStop().GetColumn(), got.GetStop().GetColumn())
		}
		require.Empty(t, f.text)
		require.Nil(t, f.input)
		// Negative endpoints cannot be replayed.
		other := &goSourceBodies{text: text}
		b := &astbuilder{largeSource: other}
		ref := b.captureBody(outline.AllFunctionDecl()[0].Block())
		ref.line = 0
		ref.span.stop = -1
		require.Nil(t, ref.replayBlock())
	}
}
