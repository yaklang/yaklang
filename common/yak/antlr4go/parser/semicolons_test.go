package gol

import (
	"go/parser"
	"go/token"
	"testing"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/antlr4util/antlrdifftest"
)

func TestSemicolonInsertion(t *testing.T) {
	for _, source := range []string{
		"package p;import (\"os\";\"io\");type S struct{a int;b string};var(x=0;y=1)",
		"package p;const(a=1;b=2);type I interface{F();G()};func f(){;x:=a;y:=b;println(x+y)}",
		"package p;func\nf(){for;;{break};for i:=0;i<5;i++{f()};for ;true; {break}}",
		"package p;func f(){if ;false{};if ok:=true;ok {f()} else {f()}}",
		"package p;func f(){switch v:=1;v{case 1:f();f();default:f()}}",
		"package p;func f(){switch x:=g();x.(type){case int:f();default:}}",
		"package p;func f(){x:=1 /* comment\ninside */ y:=2;println(x+y)}",
		"package p;func f(){for i:=0\n i<3\n i++ {f()}}",
		"package p;func f(){L: if ok{goto L}; End:}",
		"package p;func f(){return // newline\r\n}",
		"package p;func f(){if x:=1;\n x>0 {f()}}",
		"package p;func f(){x:=;f()}",
		"package p;func f(){if true\n{}}",
		"package p;func f(){if ok; {}}",
		"package p;func f(){if ok {} /* a\nb */ else {}}",
		"package p;func f(){for i:=0;i<5;i++;i++ {}}",
		"package p;func f(){for ;\n{}}",
		"package p;func f(){switch x {case 1:f() case 2:f()}}",
		"package p;func f(){f(x;y)}",
		"package p;func f(){a() b()}",
		"package p;func f()\n{}",
		"package p;;func f(){}",
		"package p;type S struct{a int;;b int}",
		"package p;const(a=1 b=2)",
	} {
		_, err := parser.ParseFile(token.NewFileSet(), "p.go", source, parser.SkipObjectResolution)
		antlrdifftest.Check(t, source, err == nil, NewGoLexer, NewGoParser, (*GoParser).SourceFile)
	}
}

func TestSemicolonLexerReuse(t *testing.T) {
	l := NewGoLexer(antlr.NewInputStream("a /*汉\n字*/ b"))
	if tok := l.NextToken(); tok.GetTokenType() != GoLexerIDENTIFIER {
		t.Fatal(tok)
	}
	if tok := l.NextToken(); tok.GetTokenType() != GoLexerCOMMENT || tok.GetChannel() != antlr.TokenHiddenChannel {
		t.Fatal(tok)
	}
	if tok := l.NextToken(); tok.GetTokenType() != GoLexerEOS || tok.GetLine() != 1 || tok.GetColumn() != 5 || tok.GetStart() != 5 {
		t.Fatal(tok)
	}
	l.Reset()
	l.NextToken()
	l.NextToken()
	// Drop both the pending semicolon and lexer state from the previous file.
	l.SetInputStream(antlr.NewInputStream("\n a+\nb;\nc\n"))
	for _, kind := range []int{GoLexerIDENTIFIER, GoLexerPLUS, GoLexerIDENTIFIER, GoLexerSEMI, GoLexerIDENTIFIER, GoLexerEOS, antlr.TokenEOF} {
		if tok := l.NextToken(); tok.GetTokenType() != kind {
			t.Fatalf("want token %d, got %v", kind, tok)
		}
	}
}
