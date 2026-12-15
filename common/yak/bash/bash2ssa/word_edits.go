package bash2ssa

import (
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Only retry the exact construct rejected by the parser. Each edit has
// to bind to the expected AST node at its original byte offset.
type wordEdits struct {
	count  map[uint]bool
	assign map[uint]func(*syntax.Assign) bool
}

func (w *wordEdits) complete() bool { return len(w.count) == 0 && len(w.assign) == 0 }

func (w *wordEdits) restoreParam(p *syntax.ParamExp) {
	if p.Param != nil && w.count[p.Param.Pos().Offset()] && p.Param.Value == "_" &&
		p.Exp != nil && (p.Exp.Op == syntax.RemSmallPrefix || p.Exp.Op == syntax.RemLargePrefix) {
		p.Param.Value = "#"
		delete(w.count, p.Param.Pos().Offset())
	}
}

func (w *wordEdits) restoreAssign(a *syntax.Assign) {
	if a.Name == nil {
		return
	}
	pos := a.Name.Pos().Offset()
	if edit := w.assign[pos]; edit != nil && edit(a) {
		delete(w.assign, pos)
	}
}

var inlineBinding = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9]*(?:\+?=\(|\[[^][\r\n]+\]\+?=)`)

// Preserve byte, line and column positions when parsing a word separately.
func isolatedWord(src string, start, end int) *strings.Reader {
	buf := []byte(src[:end])
	for i := 0; i < start; i++ {
		if buf[i] != '\n' && buf[i] != '\r' {
			buf[i] = ' '
		}
	}
	return strings.NewReader(string(buf))
}

func (w *wordEdits) retry(src string, diag syntax.ParseError) string {
	at := diag.Pos.Offset()
	tail := src[at:]
	switch diag.Text {
	case "parameter expansion requires a literal", "# cannot be followed by a word":
		// In ${##pattern}, the parameter is $# and the next # or ##
		// removes a prefix. ${##} alone still denotes the length of $#.
		start := strings.LastIndex(src[:at], "${")
		if start < 0 || !strings.HasPrefix(src[start:], "${##") || int(at) > start+4 {
			return ""
		}
		if w.count == nil {
			w.count = make(map[uint]bool)
		}
		w.count[uint(start+2)] = true
		return src[:start+2] + "_" + src[start+3:]
	case "invalid var name", "inline variables cannot be arrays":
		if w.assign == nil {
			w.assign = make(map[uint]func(*syntax.Assign) bool)
		}
	default:
		return ""
	}

	pos := int(at)
	parser := syntax.NewParser(syntax.Variant(syntax.LangBash))
	if diag.Text == "invalid var name" {
		// A bare parameter between declaration assignments is expanded
		// at runtime. Keep it as a word, never as a literal identifier.
		name := arithmeticParameter.FindString(tail)
		end := pos + len(name)
		if name == "" || end < len(src) && !strings.ContainsRune(" \t\r\n;", rune(src[end])) {
			return ""
		}
		var word *syntax.Word
		err := parser.Words(isolatedWord(src, pos, end), func(x *syntax.Word) bool { word = x; return true })
		if err != nil || word == nil || word.Pos().Offset() != at || int(word.End().Offset()) != end {
			return ""
		}
		w.assign[at] = func(a *syntax.Assign) bool {
			if !a.Naked || int(a.End().Offset()) != end {
				return false
			}
			a.Name, a.Value = nil, word
			return true
		}
		return src[:pos] + strings.Repeat("_", len(name)) + src[end:]
	}

	prefix := inlineBinding.FindString(tail)
	if prefix == "" {
		return ""
	}
	end := pos + len(prefix)
	list := strings.HasSuffix(prefix, "(")
	if list {
		close := strings.IndexByte(src[end:], ')')
		if close < 0 {
			return ""
		}
		end += close + 1
		if end < len(src) && !strings.ContainsRune(" \t\r\n", rune(src[end])) {
			return ""
		}
	}
	// Parse the assignment alone. The normal parser accepts its grammar
	// but rejects the combination with a following command.
	file, err := parser.Parse(isolatedWord(src, pos, end), "")
	if err != nil || len(file.Stmts) != 1 {
		return ""
	}
	call, ok := file.Stmts[0].Cmd.(*syntax.CallExpr)
	if !ok || len(call.Assigns) != 1 || len(call.Args) != 0 {
		return ""
	}
	orig := call.Assigns[0]
	if orig.Name == nil || orig.Pos().Offset() != at {
		return ""
	}
	if list {
		if orig.Array == nil || int(orig.End().Offset()) != end {
			return ""
		}
		word := environmentList(src, orig.Array)
		if word == nil {
			return ""
		}
		w.assign[at] = func(a *syntax.Assign) bool {
			if a.Value == nil || int(a.End().Offset()) != end {
				return false
			}
			a.Value = word
			return true
		}
		start := pos + len(prefix) - 1
		return src[:start] + strings.Repeat("_", end-start) + src[end:]
	}
	if orig.Index == nil {
		return ""
	}
	w.assign[at] = func(a *syntax.Assign) bool {
		if a.Naked || a.Append != orig.Append || a.Array != nil {
			return false
		}
		a.Name, a.Index = orig.Name, orig.Index
		return true
	}
	stop := end - 1
	if orig.Append {
		stop--
	}
	return src[:pos] + strings.Repeat("_", stop-pos) + src[stop:]
}

// A temporary command environment contains strings. Bash expands the
// words and joins them with spaces inside literal parentheses. In
// particular [key]=value is text here, not an arithmetic subscript.
func environmentList(src string, arr *syntax.ArrayExpr) *syntax.Word {
	start := arr.Lparen
	pos := syntax.NewPos(start.Offset()+1, start.Line(), start.Col()+1)
	parts := []syntax.WordPart{&syntax.Lit{ValuePos: start, ValueEnd: pos, Value: "("}}
	input := isolatedWord(src, int(pos.Offset()), int(arr.Rparen.Offset()))
	err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Words(input, func(word *syntax.Word) bool {
		if len(parts) > 1 {
			parts = append(parts, &syntax.Lit{ValuePos: pos, ValueEnd: word.Pos(), Value: " "})
		}
		parts = append(parts, word.Parts...)
		pos = word.End()
		return true
	})
	if err != nil {
		return nil
	}
	parts = append(parts, &syntax.Lit{ValuePos: arr.Rparen, ValueEnd: arr.End(), Value: ")"})
	return &syntax.Word{Parts: parts}
}
