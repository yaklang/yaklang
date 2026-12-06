package python2ssa

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
	pythonparser "github.com/yaklang/yaklang/common/yak/python/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (b *singleFileBuilder) stringLiteral(token antlr.Token) ssa.Value {
	text := token.GetText()
	q := strings.IndexAny(text, "\"'")
	if q < 0 {
		return b.EmitUndefined("string literal")
	}
	prefix := strings.ToLower(text[:q])
	width := 1
	if strings.HasPrefix(text[q:], strings.Repeat(text[q:q+1], 3)) {
		width = 3
	}
	if len(text) < q+2*width {
		return b.EmitUndefined("string literal")
	}
	body := text[q+width : len(text)-width]
	raw := strings.Contains(prefix, "r")
	if !strings.Contains(prefix, "f") {
		if strings.Contains(prefix, "b") {
			v := b.EmitConstInstPlaceholder(decodeLiteral(body, raw))
			v.SetType(ssa.CreateBytesType())
			return v
		}
		return b.EmitConstInst(decodeLiteral(body, raw))
	}
	literal := formattedLiteral{builder: b, token: token, prefix: q + width, body: body, raw: raw}
	return literal.parts(false)
}

func decodeLiteral(text string, raw bool) string {
	if raw || !strings.Contains(text, "\\") {
		return text
	}
	var result strings.Builder
	for len(text) > 0 {
		if text[0] != '\\' || len(text) < 2 {
			result.WriteByte(text[0])
			text = text[1:]
			continue
		}
		if text[1] == '\'' || text[1] == '"' {
			result.WriteByte(text[1])
			text = text[2:]
			continue
		}
		if strings.HasPrefix(text, "\\\n") {
			text = text[2:]
			continue
		}
		if text[1] >= '0' && text[1] <= '7' {
			end := 2
			for end < len(text) && end < 4 && text[end] >= '0' && text[end] <= '7' {
				end++
			}
			value, _ := strconv.ParseUint(text[1:end], 8, 16)
			result.WriteRune(rune(value))
			text = text[end:]
			continue
		}
		r, _, rest, err := strconv.UnquoteChar(text, 0)
		if err != nil {
			result.WriteByte(text[0])
			text = text[1:]
		} else {
			result.WriteRune(r)
			text = rest
		}
	}
	return result.String()
}

type formattedLiteral struct {
	builder *singleFileBuilder
	token   antlr.Token
	prefix  int
	body    string
	pos     int
	raw     bool
}

func (l *formattedLiteral) parts(spec bool) ssa.Value {
	b := l.builder
	var result ssa.Value
	add := func(value ssa.Value) {
		if result == nil {
			result = value
		} else {
			result = b.EmitBinOp(ssa.OpAdd, result, value)
		}
	}
	var literal strings.Builder
	flush := func() {
		if literal.Len() > 0 {
			add(b.EmitConstInst(decodeLiteral(literal.String(), l.raw)))
			literal.Reset()
		}
	}
	for l.pos < len(l.body) {
		c := l.body[l.pos]
		l.pos++
		if !spec && (c == '{' || c == '}') && l.pos < len(l.body) && l.body[l.pos] == c {
			literal.WriteByte(c)
			l.pos++
		} else if c == '}' && spec {
			break
		} else if c == '{' {
			flush()
			add(l.field())
		} else {
			literal.WriteByte(c)
		}
	}
	flush()
	if result == nil {
		return b.EmitConstInst("")
	}
	return result
}

// Reuse the expression grammar inside each field. Feeding the opening brace
// to the lexer suppresses indentation tokens within multiline expressions.
func (l *formattedLiteral) field() ssa.Value {
	b := l.builder
	start := l.pos - 1
	source := l.body[start:]
	lexer := pythonparser.NewPythonLexer(antlr.NewInputStream(source))
	lexer.RemoveErrorListeners()
	at := l.token.GetText()[:l.prefix+start]
	sim := lexer.Interpreter.(*antlr.LexerATNSimulator)
	sim.Line = l.token.GetLine() + strings.Count(at, "\n")
	sim.CharPositionInLine = utf8.RuneCountInString(at[strings.LastIndex(at, "\n")+1:])
	if sim.Line == l.token.GetLine() {
		sim.CharPositionInLine += l.token.GetColumn()
	}
	lexer.NextToken()
	parser := pythonparser.NewPythonParser(antlr.NewCommonTokenStream(lexer, antlr.TokenDefaultChannel))
	parser.RemoveErrorListeners()
	errs := antlr4util.NewErrorListener()
	parser.AddErrorListener(errs)
	defer parser.ReleaseParseState()
	expr := parser.Test().(*pythonparser.TestContext)
	if expr.GetStop() == nil || errs.Error() != nil {
		l.pos = len(l.body)
		return b.EmitUndefined("format field")
	}
	end := expr.GetStop().GetStop() + 1
	i := 0
	for ; i < len(source) && end > 0; end-- {
		_, width := utf8.DecodeRuneInString(source[i:])
		i += width
	}
	l.pos = start + i
	value, _ := b.VisitTest(expr).(ssa.Value)
	if value == nil {
		value = b.EmitUndefined("format field")
	}
	l.skipSpace()
	var debug string
	if l.consume('=') {
		l.skipSpace()
		debug = l.body[start+1 : l.pos]
	}
	var conversion string
	if l.consume('!') && l.pos < len(l.body) {
		conversion = l.body[l.pos : l.pos+1]
		l.pos++
	}
	var spec ssa.Value
	if l.consume(':') {
		spec = l.parts(true)
	} else {
		l.consume('}')
	}
	if debug != "" && conversion == "" && spec == nil {
		conversion = "r"
	}
	value = b.formatField(value, conversion, spec)
	if debug != "" {
		value = b.EmitBinOp(ssa.OpAdd, b.EmitConstInst(debug), value)
	}
	return value
}

func (l *formattedLiteral) skipSpace() {
	for l.pos < len(l.body) {
		r, width := utf8.DecodeRuneInString(l.body[l.pos:])
		if r == '#' {
			if end := strings.IndexByte(l.body[l.pos:], '\n'); end >= 0 {
				l.pos += end + 1
				continue
			}
		}
		if !unicode.IsSpace(r) {
			return
		}
		l.pos += width
	}
}

func (l *formattedLiteral) consume(c byte) bool {
	if l.pos >= len(l.body) || l.body[l.pos] != c {
		return false
	}
	l.pos++
	return true
}

func (b *singleFileBuilder) formatField(value ssa.Value, conversion string, spec ssa.Value) ssa.Value {
	if spec == nil && (conversion == "" || conversion == "s") {
		if c, ok := ssa.ReachingConstant(value); ok {
			switch {
			case c.IsString():
				return value
			case c.IsNumber():
				return b.EmitConstInst(strconv.FormatInt(c.Number(), 10))
			case c.IsBoolean():
				if c.Boolean() {
					return b.EmitConstInst("True")
				}
				return b.EmitConstInst("False")
			case c.GetRawValue() == nil:
				return b.EmitConstInst("None")
			}
		}
	}
	if spec == nil && (conversion == "" || conversion == "s") {
		method := "__format__"
		var args []ssa.Value
		if conversion == "s" {
			method = "__str__"
		}
		if bound := b.instanceMethod(value, method); bound != nil {
			if method == "__format__" {
				args = []ssa.Value{b.EmitConstInst("")}
			}
			return b.EmitCall(b.NewCall(bound, args))
		}
		// A Phi may adopt its type from just one incoming value. Keep the text
		// conversion explicit at a merge even when SSA already inferred string.
		if value.GetOpcode() != ssa.SSAOpcodePhi && value.GetType() != nil && value.GetType().GetTypeKind() == ssa.StringTypeKind {
			return value
		}
		return b.EmitTypeCast(value, ssa.CreateStringType())
	}

	args := []ssa.Value{value}
	if conversion != "" {
		args = append(args, b.EmitConstInst(conversion))
	}
	if spec != nil {
		args = append(args, spec)
	}
	return b.stringOperation("format_field", args)
}

func (b *singleFileBuilder) stringOperation(name string, args []ssa.Value) ssa.Value {
	result := b.EmitCall(b.NewCall(b.newDynamicPlaceholder("string."+name), args))
	result.SetType(ssa.CreateStringType())
	return result
}
