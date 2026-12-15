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

// Check compares the tree and next token for successful predictions. For
// malformed input it also compares the bail and recovery behavior.
func Check[L antlr.Lexer, P parser, T antlr.ParserRuleContext](t *testing.T, source string, valid bool, newLexer func(antlr.CharStream) L, newParser func(antlr.TokenStream) P, entry func(P) T) {
	t.Helper()
	var fastLL bool
	parse := func(fast bool, mode int, bail bool) (result snapshot) {
		listener := antlr4util.NewErrorListener()
		lex := newLexer(antlr.NewZeroCopyInputStream(source))
		lex.RemoveErrorListeners()
		lex.AddErrorListener(listener)
		tokens := antlr.NewCommonTokenStream(lex, antlr.TokenDefaultChannel)
		p := newParser(tokens)
		freshPredictionCache(p)
		p.SetFastPrediction(fast)
		if f, ok := any(p).(interface{ SupportsFastLL() bool }); ok && f.SupportsFastLL() {
			fastLL = true
		}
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
	// A shortcut can resolve a cancellation or correct a successful SLL
	// prediction. Full LL is the reference for valid input.
	if original != fast && !valid {
		t.Fatalf("SLL bail mismatch for %q\noriginal %+v\nfast %+v", source, original, fast)
	}
	ll := parse(false, antlr.PredictionModeLL, false)
	if fastLL {
		// The optional full-context retry must either cancel or produce
		// exactly the same tree as the reference LL parser.
		got := parse(true, antlr.PredictionModeLL, true)
		if !got.cancelled && got.diagnostics == "" && got != ll {
			t.Fatalf("fast LL mismatch for %q", source)
		}
	}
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
	if valid && (fast.cancelled || fast.diagnostics != "") {
		var parser P
		tree, err := antlr4util.ParseASTWithSLLFirst(source, newLexer, newParser, nil,
			func(_ L, p P) { parser = p }, entry)
		if err != nil || tree.ToStringTree(parser.GetRuleNames(), parser) != ll.tree {
			t.Fatalf("SLL fallback differs from LL for %q: %v", source, err)
		}
	}
	if !valid {
		ref := parse(false, antlr.PredictionModeSLL, false)
		if got := parse(true, antlr.PredictionModeSLL, false); got != ref {
			t.Fatalf("recovering SLL mismatch for %q", source)
		}
	}
}

// CheckFastPrediction verifies that a bound decision is reached through the
// generated parser and that the shortcut avoids calls to the ATN simulator.
func CheckFastPrediction[L antlr.Lexer, P parser, T antlr.ParserRuleContext](t *testing.T, source string, dispatch []uint8, code uint8, newLexer func(antlr.CharStream) L, newParser func(antlr.TokenStream) P, entry func(P) T) {
	t.Helper()
	wasEnabled := antlr.DecisionProfileEnabled()
	antlr.SetDecisionProfileEnabled(true)
	t.Cleanup(func() {
		antlr.SetDecisionProfileEnabled(wasEnabled)
		antlr.ResetDecisionProfile()
	})

	parse := func(fast bool) (tree string, calls uint64) {
		antlr.ResetDecisionProfile()
		listener := antlr4util.NewErrorListener()
		lexer := newLexer(antlr.NewInputStream(source))
		lexer.RemoveErrorListeners()
		lexer.AddErrorListener(listener)
		stream := antlr.NewCommonTokenStream(lexer, antlr.TokenDefaultChannel)
		p := newParser(stream)
		freshPredictionCache(p)
		p.RemoveErrorListeners()
		p.AddErrorListener(listener)
		p.SetErrorHandler(antlr4util.NewBailErrorStrategy())
		p.GetInterpreter().SetPredictionMode(antlr.PredictionModeSLL)
		p.SetFastPrediction(fast)
		node := entry(p)
		if stream.LA(1) != antlr.TokenEOF || listener.GetErrorString() != "" {
			t.Fatalf("could not parse fixture with fast prediction %t: %s", fast, listener.GetErrorString())
		}
		for _, stat := range antlr.SnapshotDecisionProfile() {
			if stat.ATN == p.GetATN() && dispatch[stat.Decision] == code {
				calls += stat.Invocations
			}
		}
		var typedNodes strings.Builder
		writeNodes(&typedNodes, node)
		return node.ToStringTree(p.GetRuleNames(), p) + "\n" + typedNodes.String(), calls
	}
	original, originalCalls := parse(false)
	fast, fastCalls := parse(true)
	if original != fast {
		t.Fatalf("fast prediction changed the parse tree\noriginal: %s\nfast: %s", original, fast)
	}
	if fastCalls >= originalCalls {
		t.Fatalf("prediction code %d did not bypass the ATN simulator: original calls %d, fast calls %d", code, originalCalls, fastCalls)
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
