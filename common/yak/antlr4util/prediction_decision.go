package antlr4util

import (
	"fmt"

	"github.com/yaklang/antlr/v4"
)

// BindPredictionDecisions checks that the grammar still contains the expected
// decision shape. Match can distinguish decisions with the same shape by
// their lookahead set. An unexpected grammar fails at initialization.
func BindPredictionDecisions(table []uint8, atn *antlr.ATN, code uint8, rule, stateType, alternatives, count int, match func(*antlr.IntervalSet) bool) {
	bindPredictionDecisions(table, atn, code, rule, stateType, alternatives, count, -1, match)
}

// BindPredictionDecisionAt selects one decision by its order among matching
// decisions in the rule. Use it when the matching decisions share a shape and
// lookahead set.
func BindPredictionDecisionAt(table []uint8, atn *antlr.ATN, code uint8, rule, stateType, alternatives, count, ordinal int, match func(*antlr.IntervalSet) bool) antlr.DecisionState {
	if ordinal < 0 || ordinal >= count {
		panic(fmt.Sprintf("prediction decision for rule %d: ordinal %d outside %d matches", rule, ordinal, count))
	}
	return bindPredictionDecisions(table, atn, code, rule, stateType, alternatives, count, ordinal, match)
}

func bindPredictionDecisions(table []uint8, atn *antlr.ATN, code uint8, rule, stateType, alternatives, count, ordinal int, match func(*antlr.IntervalSet) bool) antlr.DecisionState {
	found := 0
	var selected antlr.DecisionState
	for i, state := range atn.DecisionToState {
		if state.GetRuleIndex() != rule || state.GetStateType() != stateType || antlr.ATNTransitionCount(state) != alternatives {
			continue
		}
		if match != nil && !match(atn.NextTokensNoContext(state)) {
			continue
		}
		if ordinal < 0 || ordinal == found {
			if table[i] != 0 {
				panic(fmt.Sprintf("prediction decision already bound for rule %d", rule))
			}
			table[i] = code
			selected = state
		}
		found++
	}
	if found != count {
		panic(fmt.Sprintf("prediction decision for rule %d, state type %d, %d alternatives: found %d, want %d",
			rule, stateType, alternatives, found, count))
	}
	return selected
}

// PredictionStartsWith selects a decision whose lookahead contains the token.
func PredictionStartsWith(token int) func(*antlr.IntervalSet) bool {
	return func(set *antlr.IntervalSet) bool { return PredictionHasToken(set, token) }
}

func PredictionHasToken(set *antlr.IntervalSet, token int) bool {
	for _, interval := range set.GetIntervals() {
		if interval.Contains(token) {
			return true
		}
	}
	return false
}

// PredictInContext uses the full-context predictor for a single decision.
func PredictInContext(base *antlr.BaseParser, input antlr.TokenStream, decision int, ctx antlr.ParserRuleContext) int {
	interpreter := base.GetInterpreter()
	mode := interpreter.GetPredictionMode()
	interpreter.SetPredictionMode(antlr.PredictionModeLL)
	defer interpreter.SetPredictionMode(mode)
	return interpreter.AdaptivePredict(base, input, decision, ctx)
}

// PredictionCursor walks the parser's channel without advancing the stream.
// If a parse is lexing lazily, it extends the buffer in geometrically growing
// steps to avoid repeatedly walking the same prefix.
type PredictionCursor struct {
	stream  *antlr.CommonTokenStream
	tokens  []antlr.Token
	index   int
	channel int
	fetch   int
}

func NewPredictionCursor(stream *antlr.CommonTokenStream, first antlr.Token) PredictionCursor {
	return PredictionCursor{stream: stream, tokens: stream.BorrowTokens(), index: first.GetTokenIndex(), channel: first.GetChannel(), fetch: 16}
}

func (c *PredictionCursor) Next() int {
	for {
		for c.index >= len(c.tokens) {
			last := c.stream.LT(c.fetch)
			c.fetch *= 2
			c.tokens = c.stream.BorrowTokens()
			if last.GetTokenType() == antlr.TokenEOF && c.index >= len(c.tokens) {
				return antlr.TokenEOF
			}
		}
		token := c.tokens[c.index]
		c.index++
		if token.GetChannel() == c.channel || token.GetTokenType() == antlr.TokenEOF {
			return token.GetTokenType()
		}
	}
}

// SkipGroup consumes through the matching close after the caller reads open.
func (c *PredictionCursor) SkipGroup(open, close, limit int) bool {
	depth := 1
	for i := 0; i < limit; i++ {
		switch c.Next() {
		case open:
			depth++
		case close:
			depth--
			if depth == 0 {
				return true
			}
		case antlr.TokenEOF:
			return false
		}
	}
	return false
}
