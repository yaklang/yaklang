package parser

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/antlr4util/antlrdifftest"
)

func TestAdaptivePrediction(t *testing.T) {
	for _, source := range []string{
		"t = f(aa.bb.cc.dd.ee.ff.gg.hh.ii.jj, {1,2}, f(3,4))",
		"x=f().b[2]; local y=g(x, ...); return y",
		"local a,b=f(x.y, 2); a.b[1]=b; return a",
		"local function f(...) return g((...), {x=1,y=2}) end",
		"for k,v in pairs(t) do if v then f(k,v) end end",
		"local a = (f())(3); x:y(1).z=2; return a",
		"return f(function(x,y) return x,y end, 2)",
	} {
		antlrdifftest.Check(t, source, true, NewLuaLexer, NewLuaParser, (*LuaParser).Chunk)
	}
	for _, source := range []string{
		"local x = f(1,,2)",
		"if x then t[1 = 2 end",
	} {
		antlrdifftest.Check(t, source, false, NewLuaLexer, NewLuaParser, (*LuaParser).Chunk)
	}
}

func TestPredictionRuleEntry(t *testing.T) {
	for _, source := range []string{"f(1, a), b.c", "(f())(x), 2"} {
		antlrdifftest.Check(t, source, true, NewLuaLexer, NewLuaParser, (*LuaParser).Explist)
	}
}

func TestPredictionCorpus(t *testing.T) {
	antlrdifftest.CheckCorpus(t, "Lua", NewLuaLexer, NewLuaParser, (*LuaParser).Chunk)
}

func BenchmarkPredictionCorpus(b *testing.B) {
	antlrdifftest.BenchmarkCorpus(b, "Lua", NewLuaLexer, NewLuaParser, (*LuaParser).Chunk)
}

func TestFastPredictionBinding(t *testing.T) {
	antlrdifftest.CheckFastPrediction(t, "local x = 1\nreturn x", predictionDispatch, predictStat, NewLuaLexer, NewLuaParser, (*LuaParser).Chunk)
}
