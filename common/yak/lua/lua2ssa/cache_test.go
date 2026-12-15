package lua2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestFrontendUsesLuaAntlrCache(t *testing.T) {
	if !ssa.WorkerAntlrCacheEnabled() {
		t.Skip("ANTLR worker caches are disabled")
	}
	const source = "local function twice(n)\n    return n + n\nend\nreturn twice(4)\n"
	builder := CreateBuilder()
	cache := builder.GetAntlrCache()
	require.NotNil(t, cache)
	other := builder.GetAntlrCache()
	require.Same(t, cache.LexerATN, other.LexerATN)
	require.Same(t, cache.ParserATN, other.ParserATN)
	require.NotEmpty(t, cache.LexerDfaCache)
	require.NotEmpty(t, cache.ParserDfaCache)
	require.NotSame(t, cache.LexerDfaCache[0], other.LexerDfaCache[0])
	require.NotSame(t, cache.ParserDfaCache[0], other.ParserDfaCache[0])

	uncached, err := Frontend(source)
	require.NoError(t, err)
	want := uncached.ToStringTree(nil, uncached.GetParser())
	for i := 0; i < 2; i++ {
		tree, err := Frontend(source, cache)
		require.NoError(t, err)
		require.Same(t, cache.ParserATN, tree.GetParser().GetATN())
		require.Equal(t, want, tree.ToStringTree(nil, tree.GetParser()))

		_, err = Frontend("local =\n", cache)
		require.Error(t, err)
	}

	for _, dfa := range [][]*antlr.DFA{cache.LexerDfaCache, cache.ParserDfaCache} {
		states := 0
		for _, decision := range dfa {
			states += decision.Len()
		}
		require.Positive(t, states, "parsing should populate the worker DFA")
	}
}

func TestLuaFileComments(t *testing.T) {
	b := CreateBuilder()
	cache := b.GetAntlrCache()
	for _, line := range []string{"# comment", "#π引数", "#! /usr/bin/lua", "--[", "--[= still short", "--[===x", "--[[ data ]]", "--[==[ ]=] ]==]"} {
		text := line + "\r\nreturn #xs"
		tree, err := b.ParseAST(text, cache)
		require.NoError(t, err, line)
		start := tree.(antlr.ParserRuleContext).GetStart()
		require.Equal(t, 2, start.GetLine())
		require.Equal(t, len([]rune(line))+2, start.GetStart())
		require.Equal(t, "return", start.GetText())
	}
	for _, src := range []string{"\n# not a directive\nreturn 1", "--[[ missing", "--[==[ wrong ]=]", "--[=[x]=] local ="} {
		_, err := b.ParseAST(src, cache)
		require.Error(t, err, src)
	}
	_, err := Frontend("# not a file\nreturn 1", cache)
	require.Error(t, err)
}
