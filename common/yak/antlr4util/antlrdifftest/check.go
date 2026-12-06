// Package antlrdifftest compares generated parser entry points against the
// original SLL and LL predictors. It is used only by parser tests.
package antlrdifftest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
)

type parser interface {
	antlr.Parser
	SetFastPrediction(bool)
}

type snapshot struct {
	tree, nodes, diagnostics string
	next                     int
	cancelled                bool
}

// Check compares the successful tree and the next input token, or the bail
// outcome. After cancellation the two-stage frontend discards the SLL tree.
func Check[L antlr.Lexer, P parser, T antlr.ParserRuleContext](t *testing.T, source string, valid bool, newLexer func(antlr.CharStream) L, newParser func(antlr.TokenStream) P, entry func(P) T) {
	t.Helper()
	parse := func(fast bool, mode int, bail bool) (result snapshot) {
		listener := antlr4util.NewErrorListener()
		lex := newLexer(antlr.NewZeroCopyInputStream(source))
		lex.RemoveErrorListeners()
		lex.AddErrorListener(listener)
		tokens := antlr.NewCommonTokenStream(lex, antlr.TokenDefaultChannel)
		p := newParser(tokens)
		freshPredictionCache(p)
		p.SetFastPrediction(fast)
		p.GetInterpreter().SetPredictionMode(mode)
		p.RemoveErrorListeners()
		p.AddErrorListener(listener)
		if bail {
			p.SetErrorHandler(antlr4util.NewBailErrorStrategy())
			defer func() {
				if r := recover(); r != nil {
					if _, ok := r.(*antlr.ParseCancellationException); !ok {
						panic(r)
					}
					result = snapshot{cancelled: true}
				}
			}()
		}
		tree := entry(p)
		result.tree = tree.ToStringTree(p.GetRuleNames(), p)
		var nodes strings.Builder
		writeNodes(&nodes, tree)
		result.nodes = nodes.String()
		result.next = tokens.LA(1)
		result.diagnostics = listener.GetErrorString()
		return result
	}
	original := parse(false, antlr.PredictionModeSLL, true)
	fast := parse(true, antlr.PredictionModeSLL, true)
	if original != fast {
		t.Fatalf("SLL bail mismatch for %q\noriginal %+v\nfast %+v", source, original, fast)
	}
	ll := parse(false, antlr.PredictionModeLL, false)
	if got := parse(true, antlr.PredictionModeLL, false); got != ll {
		t.Fatalf("LL recovery mismatch for %q", source)
	}
	if valid && (ll.diagnostics != "" || ll.next != antlr.TokenEOF) {
		t.Fatalf("LL rejected fixture %q: %s (next %d)", source, ll.diagnostics, ll.next)
	}
	if !valid && ll.diagnostics == "" {
		t.Fatalf("LL accepted malformed fixture %q", source)
	}
	if !fast.cancelled && fast.diagnostics == "" && fast != ll {
		t.Fatalf("SLL/LL mismatch for %q\nSLL %+v\nLL %+v", source, fast, ll)
	}
	if !valid {
		ref := parse(false, antlr.PredictionModeSLL, false)
		if got := parse(true, antlr.PredictionModeSLL, false); got != ref {
			t.Fatalf("recovering SLL mismatch for %q", source)
		}
	}
}

// Rule names alone do not distinguish labeled alternatives in ToStringTree.
func writeNodes(out *strings.Builder, node antlr.Tree) {
	switch n := node.(type) {
	case antlr.ParserRuleContext:
		interval := n.GetSourceInterval()
		fmt.Fprintf(out, "%T[%d,%d] ", n, interval.Start, interval.Stop)
	case antlr.TerminalNode:
		fmt.Fprintf(out, "%T[%d] ", n, n.GetSymbol().GetTokenIndex())
	}
	for _, child := range node.GetChildren() {
		writeNodes(out, child)
	}
}

// Generated constructors share DFAs by default. Give each oracle its own
// cold DFA and context cache so an earlier run cannot train its decisions.
func freshPredictionCache(p antlr.Parser) {
	atn := p.GetATN()
	dfas := make([]*antlr.DFA, len(atn.DecisionToState))
	for i, state := range atn.DecisionToState {
		dfas[i] = antlr.NewDFA(state, i)
	}
	*p.GetInterpreter() = *antlr.NewParserATNSimulator(p, atn, dfas, antlr.NewPredictionContextCache())
}
