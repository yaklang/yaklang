package scala2ssa

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	scalaparser "github.com/yaklang/yaklang/common/yak/scala/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type interpolationState struct {
	input         *antlr.InputStream
	depth, fields int
}

// A cursor can look ahead only as far as the end of the containing
// literal. Failed subparses must never consume the next statement.
type stringCursor struct {
	*antlr.InputStream
	end int
}

func (c *stringCursor) LA(n int) int {
	if n > 0 && c.Index()+n > c.end {
		return antlr.TokenEOF
	}
	return c.InputStream.LA(n)
}

func (b *singleFileBuilder) stringExpression(start, end, line, column int) (ssa.Value, int) {
	state := &b.interpolation
	if state.input == nil {
		if b.GetEditor() == nil {
			return nil, 0
		}
		state.input = antlr.NewInputStream(b.GetEditor().GetSourceCode())
	}
	if start < 0 || start >= end || end > state.input.Size() || state.input.GetText(start, start) != "{" {
		return nil, 0
	}
	input := *state.input
	input.Seek(start)
	lex := scalaparser.NewScalaLexer(&stringCursor{&input, end})
	cache, release := b.GetProgram().BorrowIncludeAntlrCacheForSource(&SSABuilder{}, 0)
	defer release()
	ssa.LexerSetAntlrCache(lex, cache)
	lex.StopAfterBlock()
	sim := lex.GetInterpreter().(*antlr.LexerATNSimulator)
	sim.Line = line
	sim.CharPositionInLine = column
	errors := antlr4util.NewErrorListener()
	lex.RemoveErrorListeners()
	lex.AddErrorListener(errors)
	parser := scalaparser.NewScalaParser(antlr.NewCommonTokenStream(lex, antlr.TokenDefaultChannel))
	cache.BindParser(parser)
	defer parser.ReleaseParseState()
	parser.RemoveErrorListeners()
	parser.AddErrorListener(errors)
	block := parser.BlockExpr()
	if errors.Error() != nil || block == nil || block.Block() == nil || block.RBRACE() == nil || block.GetStop() == nil {
		return nil, 0
	}
	length := block.GetStop().GetStop() - start + 1
	if length <= 0 || length > end-start {
		return nil, 0
	}
	defer b.SetRange(block)()
	if body := block.Block(); len(body.AllBlockStat()) == 0 && body.BlockResult() == nil {
		// An empty block is the Unit value, whose string representation is ().
		return b.EmitConstInst("()"), length
	}
	// A splice is a value context even inside a statement-only if branch.
	previous := b.suppressValueBlock
	b.suppressValueBlock = false
	defer func() { b.suppressValueBlock = previous }()
	return b.blockValue(block.Block()), length
}

func interpolationIdentifier(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.In(r, unicode.Nl, unicode.Mn, unicode.Mc, unicode.Pc)
}

func (b *singleFileBuilder) interpolate(tok antlr.Token) ssa.Value {
	state := &b.interpolation
	fail := func(reason string) ssa.Value {
		b.unsupported("Scala string interpolation: " + reason)
		return b.EmitUndefined("interpolation")
	}
	if state.depth == 0 {
		state.fields = 0
	}
	if state.depth >= 32 {
		return fail("nesting limit")
	}
	state.depth++
	defer func() { state.depth-- }()
	raw := tok.GetText()
	prefix := strings.IndexByte(raw, '"')
	if prefix < 1 {
		return fail("missing delimiter")
	}
	name := raw[:prefix]
	body := scalaStringBody(raw[prefix:])
	width := (len(raw) - prefix - len(body)) / 2
	if width != 1 && width != 3 {
		return fail("missing closing delimiter")
	}
	line, col := tok.GetLine(), tok.GetColumn()
	offset := tok.GetStart()
	end := tok.GetStop() - width + 1
	advance := func(s string) {
		offset += utf8.RuneCountInString(s)
		if i := strings.LastIndexByte(s, '\n'); i >= 0 {
			line += strings.Count(s, "\n")
			col = utf8.RuneCountInString(s[i+1:])
		} else {
			col += utf8.RuneCountInString(s)
		}
	}
	advance(raw[:prefix+width])
	var parts []ssa.Value
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			parts = append(parts, b.EmitConstInst(text.String()))
			text.Reset()
		}
	}
	for len(body) > 0 {
		i := strings.IndexByte(body, '$')
		if i < 0 {
			text.WriteString(body)
			break
		}
		text.WriteString(body[:i])
		advance(body[:i+1])
		body = body[i+1:]
		if len(body) == 0 {
			return fail("dangling splice")
		}
		if body[0] == '$' {
			text.WriteByte('$')
			advance("$")
			body = body[1:]
			continue
		}
		state.fields++
		if state.fields > 4096 {
			return fail("field limit")
		}
		flush()
		var value ssa.Value
		n := 0
		if body[0] == '{' {
			var count int
			value, count = b.stringExpression(offset, end, line, col)
			for count > 0 && n < len(body) {
				_, width := utf8.DecodeRuneInString(body[n:])
				n += width
				count--
			}
		} else {
			for n < len(body) {
				r, w := utf8.DecodeRuneInString(body[n:])
				if !interpolationIdentifier(r) {
					break
				}
				n += w
			}
			if n > 0 {
				restore := b.SetRangeWithCommonTokenLoc(ssa.NewCommonTokenLoc(body[:n], line-1, col, line-1, col+utf8.RuneCountInString(body[:n])))
				value = b.ReadValue(body[:n])
				restore()
			}
		}
		if n == 0 || value == nil {
			return fail("invalid argument")
		}
		advance(body[:n])
		body = body[n:]
		parts = append(parts, value)
	}
	flush()
	if name != "s" && name != "raw" {
		// Custom interpolators can return any type. Preserve their arguments
		// without pretending that their result is a string concatenation.
		return b.EmitCall(b.NewCall(b.EmitUndefined("StringContext."+name), parts))
	}
	if len(parts) == 0 {
		return b.EmitConstInst("")
	}
	// Convert before adding, even for two adjacent numeric arguments.
	// Balance the tree so the dataflow depth grows logarithmically.
	for i, v := range parts {
		if v.GetType() == nil || v.GetType().GetTypeKind() != ssa.StringTypeKind {
			parts[i] = b.EmitTypeCast(v, ssa.CreateStringType())
		}
	}
	for len(parts) > 1 {
		n := 0
		for i := 0; i < len(parts); i += 2 {
			v := parts[i]
			if i+1 < len(parts) {
				v = b.EmitBinOp(ssa.OpAdd, v, parts[i+1])
			}
			parts[n] = v
			n++
		}
		parts = parts[:n]
	}
	return parts[0]
}
