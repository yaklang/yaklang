package bash2ssa

import (
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Bash expands words before parsing arithmetic. mvdan/sh requires some
// operands, like assignment targets, to be names before expansion. Record
// those operands by AST identity. Never expose the parser placeholders to SSA.
type dynamicArithmeticFile struct {
	*syntax.File
	operators map[*syntax.BinaryArithm]string
	operands  map[*syntax.Word]string
	appends   map[*syntax.ArrayElem]bool
}

const arithParam = `\$(?:[a-zA-Z_][a-zA-Z_0-9]*|\{[a-zA-Z_][a-zA-Z_0-9]*\})`

var (
	arithmeticParameter = regexp.MustCompile("^" + arithParam)
	expandedOperand     = regexp.MustCompile(`^(?:[a-zA-Z_][a-zA-Z_0-9]*)?` + arithParam + `[a-zA-Z_0-9]*$`)
	radixPart           = regexp.MustCompile(`^(?:` + arithParam + `|[0-9A-Za-z_@]+)`)
	appendIndex         = regexp.MustCompile(`^\[([A-Za-z_0-9]+)\]\+=`)
)

func paramName(s string) string {
	return strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(s, "$"), "{"), "}")
}

type arithmeticEdits struct {
	operators, operands map[uint]string
	appends, empty      map[uint]bool
	wordEdits
}

func parseDynamicArithmetic(src string, err error) *dynamicArithmeticFile {
	fixes := arithmeticEdits{
		operators: make(map[uint]string), operands: make(map[uint]string),
		appends: make(map[uint]bool), empty: make(map[uint]bool),
	}
	// Each retry addresses only the parser's diagnostic and preserves all
	// byte offsets. Bound the number of full reparses on malformed input.
	for attempt := 0; attempt < 4; attempt++ {
		diag, ok := err.(syntax.ParseError)
		if !ok {
			return nil
		}
		src = fixes.retry(src, diag)
		if src == "" {
			return nil
		}
		var file *syntax.File
		file, err = syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(src), "")
		if err == nil {
			return fixes.bind(file)
		}
	}
	return nil
}

func (f *arithmeticEdits) retry(src string, diag syntax.ParseError) string {
	pos := int(diag.Pos.Offset())
	if pos >= len(src) {
		return ""
	}
	tail := src[pos:]
	if replacement := f.wordEdits.retry(src, diag); replacement != "" {
		return replacement
	}
	// A whitespace-only arithmetic operand of a substring expansion is
	// zero. Check that the replacement really belongs to a slice below.
	if diag.Text == ": must be followed by an expression" && strings.HasPrefix(tail, ":") {
		rest := strings.TrimLeft(tail[1:], " \t")
		if len(rest) < len(tail)-1 && strings.HasPrefix(rest, "}") {
			f.empty[uint(pos+1)] = true
			return src[:pos+1] + "0" + tail[2:]
		}
	}
	if strings.HasSuffix(diag.Text, "must be followed by an expression") {
		for _, op := range []string{"((", "$(("} {
			if !strings.HasPrefix(tail, op) {
				continue
			}
			start := pos + len(op)
			rest := strings.TrimLeft(src[start:], " \t")
			if len(rest) < len(src)-start && strings.HasPrefix(rest, "))") {
				f.empty[uint(start)] = true
				return src[:start] + "0" + src[start+1:]
			}
		}
	}
	if strings.HasSuffix(diag.Text, "must be followed by =") {
		if m := appendIndex.FindString(tail); m != "" {
			f.appends[uint(pos+1)] = true
			at := pos + len(m) - 2
			return src[:at] + " " + src[at+1:]
		}
	}
	if strings.HasSuffix(diag.Text, "must follow a name") || strings.HasSuffix(diag.Text, "must be followed by a literal") || tail[0] == '#' {
		end := len(strings.TrimRight(src[:pos], " \t"))
		start := strings.LastIndexAny(src[:end], " \t\r\n()[];,+-*/=<>%&|!^~?:") + 1
		if (strings.HasPrefix(tail, "++") || strings.HasPrefix(tail, "--")) && strings.HasSuffix(diag.Text, "must be followed by a literal") {
			rest := strings.TrimLeft(tail[2:], " \t")
			start = len(src) - len(rest)
			end = start
			for end < len(src) && !strings.ContainsRune(" \t\r\n()[];,+-*/=<>%&|!^~?:", rune(src[end])) {
				end++
			}
		}
		valid := expandedOperand.MatchString(src[start:end])
		if tail[0] == '#' && pos == end {
			rhs := radixPart.FindString(tail[1:])
			lhs := src[start:end]
			if rhs == "" || lhs == "" || (!strings.HasPrefix(lhs, "$") && !strings.HasPrefix(rhs, "$")) || radixPart.FindString(lhs) != lhs {
				return ""
			}
			end += 1 + len(rhs)
			valid = true
		}
		if !valid {
			return ""
		}
		f.operands[uint(start)] = src[start:end]
		return src[:start] + strings.Repeat("_", end-start) + src[end:]
	}
	if param := arithmeticParameter.FindString(tail); param != "" {
		f.operators[uint(pos)] = paramName(param)
		return src[:pos] + "==" + strings.Repeat(" ", len(param)-2) + tail[len(param):]
	}
	return ""
}

func (f *arithmeticEdits) bind(file *syntax.File) *dynamicArithmeticFile {
	out := &dynamicArithmeticFile{file, map[*syntax.BinaryArithm]string{}, map[*syntax.Word]string{}, map[*syntax.ArrayElem]bool{}}
	bind := func(expr syntax.ArithmExpr) {
		word, ok := expr.(*syntax.Word)
		if !ok || word == nil || len(word.Parts) != 1 {
			return
		}
		pos := word.Pos().Offset()
		raw, ok := f.operands[pos]
		if !ok {
			return
		}
		var lit *syntax.Lit
		switch part := word.Parts[0].(type) {
		case *syntax.Lit:
			lit = part
		case *syntax.ParamExp:
			if part.Index != nil {
				lit = part.Param
			}
		}
		if lit == nil || lit.Value != strings.Repeat("_", len(raw)) {
			return
		}
		lit.Value = raw
		out.operands[word] = raw
	}
	checkEmpty := func(expr syntax.ArithmExpr) {
		if word, ok := expr.(*syntax.Word); ok && word != nil && word.Lit() == "0" {
			delete(f.empty, word.Pos().Offset())
		}
	}
	syntax.Walk(file, func(node syntax.Node) bool {
		switch op := node.(type) {
		case *syntax.ParamExp:
			f.restoreParam(op)
			if op.Slice != nil {
				checkEmpty(op.Slice.Offset)
				checkEmpty(op.Slice.Length)
			}
		case *syntax.Assign:
			f.restoreAssign(op)
		case *syntax.BinaryArithm:
			if name, found := f.operators[op.OpPos.Offset()]; found && op.Op == syntax.Eql && op.X != nil && op.Y != nil {
				out.operators[op] = name
			}
			bind(op.X)
			bind(op.Y)
		case *syntax.UnaryArithm:
			bind(op.X)
		case *syntax.ParenArithm:
			bind(op.X)
		case *syntax.ArithmCmd:
			bind(op.X)
			checkEmpty(op.X)
		case *syntax.ArithmExp:
			bind(op.X)
			checkEmpty(op.X)
		case *syntax.ArrayElem:
			if op.Index != nil && f.appends[op.Index.Pos().Offset()] {
				out.appends[op] = true
			}
		}
		return true
	})
	if len(out.operators) != len(f.operators) || len(out.operands) != len(f.operands) || len(out.appends) != len(f.appends) || len(f.empty) > 0 || !f.wordEdits.complete() {
		return nil
	}
	return out
}
