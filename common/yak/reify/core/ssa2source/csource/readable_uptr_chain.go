package csource

import "strings"

// collectReadableUintptrChainEdits removes redundant outer (uintptr_t) casts
// when the operand already converts through (uintptr_t). A (uint64_t) fallback
// is kept only for mixed expressions where dropping the outer cast could
// change type or behavior.
func collectReadableUintptrChainEdits(e *ssaEmitter, text string) []textEdit {
	const token = "(uintptr_t)"
	var edits []textEdit
	is64 := e != nil && e.p != nil && e.p.bits == 64
	var masked string
	if e != nil {
		_, masked = e.readableTextInfo(text)
	} else {
		masked = text
	}
	edits = append(edits, collectReadableVoidCompoundLiteralCastEdits(text, masked)...)
	edits = append(edits, collectReadableRedundantP32CastEdits(text, masked)...)
	edits = append(edits, collectReadablePtrToU64NullCompareEdits(text, masked)...)
	if is64 {
		edits = append(edits, collectReadableWideIdentityCastEdits(text, masked)...)
	}
	for from := 0; from < len(text); {
		rel := strings.Index(text[from:], token)
		if rel < 0 {
			break
		}
		start := from + rel
		j := start + len(token)
		for j < len(text) && (text[j] == ' ' || text[j] == '\t' || text[j] == '\n') {
			j++
		}
		if j >= len(text) {
			break
		}
		op := ""
		opEnd := j
		if text[j] == '(' {
			depth := 0
			k := j
			for k < len(text) {
				if text[k] == '(' {
					depth++
				} else if text[k] == ')' {
					depth--
					if depth == 0 {
						break
					}
				}
				k++
			}
			if k < len(text) {
				op = text[j : k+1]
				opEnd = k + 1
			} else {
				op = text[j:]
				opEnd = len(text)
			}
		} else {
			k := j
			for k < len(text) && text[k] != ';' && text[k] != ',' && text[k] != ')' && text[k] != '\n' {
				k++
			}
			op = text[j:k]
			opEnd = k
		}
		if strings.Contains(op, token) {
			replacement := "(uint64_t)"
			immediate := strings.HasPrefix(op, token)
			if !immediate && strings.HasPrefix(op, "(") {
				inner := strings.TrimLeft(op[1:], " \t\n")
				immediate = strings.HasPrefix(inner, token)
			}
			deleteOuter := immediate
			if !deleteOuter && is64 && !readableUintptrPostfixFollow(text, opEnd) && readableUintptrIntegerArithmetic(op) {
				deleteOuter = true
			}
			if deleteOuter {
				replacement = ""
			}
			edits = append(edits, textEdit{start: start, end: start + len(token), text: replacement})
		}
		from = start + len(token)
	}
	return edits
}

func readableUintptrPostfixFollow(text string, pos int) bool {
	for pos < len(text) && (text[pos] == ' ' || text[pos] == '\t' || text[pos] == '\n' || text[pos] == '\r') {
		pos++
	}
	if pos >= len(text) {
		return false
	}
	switch text[pos] {
	case '.', '[', '(':
		return true
	case '-':
		return pos+1 < len(text) && text[pos+1] == '>'
	}
	return false
}

// readableUintptrIntegerArithmetic reports whether a parenthesized operand is
// a pure integer arithmetic/bitwise expression already containing (uintptr_t),
// with no calls, dereferences, members, or side effects.
func readableUintptrIntegerArithmetic(op string) bool {
	s := strings.TrimSpace(op)
	for len(s) >= 2 && s[0] == '(' && matchingParen(s, 0) == len(s)-1 {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if s == "" || !strings.Contains(s, "(uintptr_t)") {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] != '(' {
			continue
		}
		close := simpleCastClose(s, i, len(s))
		if close <= i {
			continue
		}
		if info, rest, ok := consumeRenderedTypePrefix(strings.TrimSpace(s[i+1 : close])); ok && strings.TrimSpace(rest) == "" && info.pointer {
			return false
		}
	}
	hasOp := false
	paren, bracket, brace := 0, 0, 0
	prevSignificant := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' {
			j := i + 1
			for j < len(s) && isIdentByte(s[j]) {
				j++
			}
			next := j
			for next < len(s) && isWrapSpace(s[next]) {
				next++
			}
			if next < len(s) && s[next] == '(' {
				return false
			}
			prevSignificant = 'a'
			i = j - 1
			continue
		}
		switch c {
		case '(', '{':
			if brace > 0 || (c == '(' && prevSignificant != 0 && isIdentByte(prevSignificant)) {
				return false
			}
			if c == '(' {
				paren++
			} else {
				brace++
			}
			prevSignificant = c
		case ')':
			if paren > 0 {
				paren--
			}
			prevSignificant = c
		case '}':
			if brace > 0 {
				brace--
			}
			prevSignificant = c
		case '[':
			return false
		case ']':
			return false
		case '.', ';', ',', '?', ':', '=', '!':
			return false
		case '<', '>':
			if i+1 < len(s) && (s[i+1] == '<' || s[i+1] == '>' || s[i+1] == '=') {
				if s[i+1] == '=' {
					return false
				}
				hasOp = true
				i++
			} else {
				return false
			}
			prevSignificant = 'o'
		case '+', '-', '*', '/', '%', '&', '|', '^', '~':
			prefix := prevSignificant == 0 || !(isIdentByte(prevSignificant) || prevSignificant == ')' || prevSignificant == 'a' || prevSignificant == 'o' || prevSignificant >= '0' && prevSignificant <= '9')
			if (c == '*' || c == '&') && prefix {
				return false
			}
			if c == '+' && i+1 < len(s) && (s[i+1] == '+' || s[i+1] == '=') || c == '-' && i+1 < len(s) && (s[i+1] == '-' || s[i+1] == '>' || s[i+1] == '=') {
				return false
			}
			if !prefix {
				hasOp = true
			}
			prevSignificant = 'o'
		default:
			if c >= '0' && c <= '9' {
				prevSignificant = '0'
			} else if !isWrapSpace(c) {
				return false
			}
		}
	}
	return hasOp && paren == 0 && bracket == 0 && brace == 0
}

func collectReadableVoidCompoundLiteralCastEdits(text, masked string) []textEdit {
	const cast = "(void *)"
	var edits []textEdit
	for from := 0; from < len(text); {
		rel := strings.Index(text[from:], cast)
		if rel < 0 {
			break
		}
		start := from + rel
		from = start + len(cast)
		if masked[start] != '(' {
			continue
		}
		p := from
		for p < len(text) && isWrapSpace(text[p]) {
			p++
		}
		if p >= len(text) {
			continue
		}
		// Accept both ((void *[]){...}) and (void *[]){...} operands.
		if text[p] == '(' {
			p++
			for p < len(text) && isWrapSpace(text[p]) {
				p++
			}
		}
		if !strings.HasPrefix(text[p:], "(void *[])") && !strings.HasPrefix(text[p:], "void *[]") {
			continue
		}
		// Require a compound literal initializer after the declarator.
		if brace := strings.IndexByte(text[p:], '{'); brace < 0 {
			continue
		} else if brace > 32 {
			continue
		}
		edits = append(edits, textEdit{start: start, end: start + len(cast), text: ""})
	}
	return edits
}

func collectReadableRedundantP32CastEdits(text, masked string) []textEdit {
	const cast = "(uintptr_t)"
	var edits []textEdit
	for from := 0; from < len(text); {
		rel := strings.Index(text[from:], cast)
		if rel < 0 {
			break
		}
		start := from + rel
		from = start + len(cast)
		if masked[start] != '(' {
			continue
		}
		p := from
		for p < len(text) && isWrapSpace(text[p]) {
			p++
		}
		if p < len(text) && text[p] == '(' {
			p++
			for p < len(text) && isWrapSpace(text[p]) {
				p++
			}
		}
		if !strings.HasPrefix(text[p:], "__reify_p32(") {
			continue
		}
		edits = append(edits, textEdit{start: start, end: start + len(cast), text: ""})
	}
	return edits
}

func collectReadablePtrToU64NullCompareEdits(text, masked string) []textEdit {
	const name = "reify_ptr_to_u64"
	var edits []textEdit
	for from := 0; from < len(text); {
		rel := strings.Index(text[from:], name)
		if rel < 0 {
			break
		}
		start := from + rel
		from = start + len(name)
		if start+len(name) >= len(text) || text[start+len(name)] != '(' || masked[start] != 'r' {
			continue
		}
		open := start + len(name)
		close := matchingParenMasked(masked, open)
		if close <= open {
			continue
		}
		exprStart, exprEnd := start, close+1
		// Expand enclosing parentheses that contain only this call.
		for {
			p := exprEnd
			for p < len(text) && isWrapSpace(text[p]) {
				p++
			}
			if p >= len(text) || masked[p] != ')' {
				break
			}
			op := readableMatchingParenBackward(masked, p)
			if op < 0 || strings.TrimSpace(text[op+1:exprStart]) != "" {
				break
			}
			exprStart = op
			exprEnd = p + 1
		}
		// The call must be the entire comparison operand, not part of a cast
		// or dereference expression.
		before := exprStart
		for before > 0 && isWrapSpace(text[before-1]) {
			before--
		}
		if before > 0 {
			ch := text[before-1]
			if ch != '(' && ch != ',' && ch != '=' && ch != '?' && ch != ':' && ch != ';' && ch != '{' {
				wordStart := before
				for wordStart > 0 && isIdentByte(text[wordStart-1]) {
					wordStart--
				}
				if text[wordStart:before] != "return" {
					continue
				}
			}
		}
		p := exprEnd
		for p < len(text) && isWrapSpace(text[p]) {
			p++
		}
		opLen := 0
		if p+1 < len(text) && (masked[p:p+2] == "==" || masked[p:p+2] == "!=") {
			opLen = 2
		}
		if opLen == 0 {
			continue
		}
		p += opLen
		for p < len(text) && isWrapSpace(text[p]) {
			p++
		}
		if p >= len(text) || text[p] != '0' {
			continue
		}
		q := p + 1
		if q < len(text) && isIdentByte(text[q]) && text[q] != 'U' && text[q] != 'L' && text[q] != 'u' && text[q] != 'l' {
			continue
		}
		for q < len(text) && (text[q] == 'U' || text[q] == 'L' || text[q] == 'u' || text[q] == 'l') {
			q++
		}
		if q < len(text) && (isIdentByte(text[q]) || text[q] == '.') {
			continue
		}
		arg := strings.TrimSpace(text[open+1 : close])
		if arg == "" || strings.ContainsAny(arg, ";\n{}") {
			continue
		}
		edits = append(edits, textEdit{start: start, end: close + 1, text: arg})
		from = close + 1
	}
	return edits
}

func collectReadableWideIdentityCastEdits(text, masked string) []textEdit {
	var edits []textEdit
	scanInner := func(outer, inner string) {
		for from := 0; from < len(text); {
			rel := strings.Index(text[from:], outer)
			if rel < 0 {
				break
			}
			start := from + rel
			from = start + len(outer)
			if masked[start] != '(' {
				continue
			}
			p := from
			for p < len(text) && isWrapSpace(text[p]) {
				p++
			}
			for p < len(text) && text[p] == '(' {
				p++
				for p < len(text) && isWrapSpace(text[p]) {
					p++
				}
			}
			if !strings.HasPrefix(text[p:], inner) || masked[p] != '(' {
				continue
			}
			// Only rewrite when an operand follows the inner cast.
			q := p + len(inner)
			for q < len(text) && isWrapSpace(text[q]) {
				q++
			}
			if q >= len(text) || text[q] == ')' || text[q] == ';' || text[q] == ',' {
				continue
			}
			edits = append(edits, textEdit{start: p, end: p + len(inner), text: ""})
			from = p + len(inner)
		}
	}
	scanInner("(uint64_t)", "(uintptr_t)")
	scanInner("(uintptr_t)", "(uint64_t)")
	return edits
}

// collectReadableLongCastLineWrapEdits splits overlong cast-plus-callee lines
// after the cast operator, which is standard C and keeps every line under the
// 140-column target even for very long synthesized symbol names.
func collectReadableLongCastLineWrapEdits(_ *ssaEmitter, text string) []textEdit {
	var edits []textEdit
	for lineStart := 0; lineStart < len(text); {
		lineEnd := len(text)
		if nl := strings.IndexByte(text[lineStart:], '\n'); nl >= 0 {
			lineEnd = lineStart + nl
		}
		line := text[lineStart:lineEnd]
		if len(line) > finalSourceLine {
			trimmed := strings.TrimSpace(line)
			if trimmed != "" && !strings.HasPrefix(trimmed, "/*") && !strings.HasPrefix(trimmed, "//") && !strings.HasPrefix(trimmed, "*") {
				lead := 0
				for lead < len(line) && line[lead] == ' ' {
					lead++
				}
				for _, marker := range []string{"(void *)(uintptr_t)", "(void *)(uint64_t)", "(void *)"} {
					idx := strings.Index(line, marker)
					if idx < 0 {
						continue
					}
					pos := idx + len(marker)
					if pos < len(line) && isIdentByte(line[pos]) {
						nextIndent := lead + 4
						if nextIndent > 24 {
							nextIndent = 24
						}
						edits = append(edits, textEdit{
							start: lineStart + pos,
							end:   lineStart + pos,
							text:  "\n" + strings.Repeat(" ", nextIndent),
						})
						break
					}
				}
			}
		}
		if lineEnd >= len(text) {
			break
		}
		lineStart = lineEnd + 1
	}
	return edits
}

// collectReadableExitIndentFixEdits repairs a mis-indented break/continue/
// return whose following closing brace is indented more deeply. This pattern
// comes from goto-loop-flag rewrites and confuses structured brace analysis.
func collectReadableExitIndentFixEdits(_ *ssaEmitter, text string) []textEdit {
	type lineInfo struct {
		start, end, indent int
		content            string
	}
	var lines []lineInfo
	for start := 0; start <= len(text); {
		end := len(text)
		if nl := strings.IndexByte(text[start:], '\n'); nl >= 0 {
			end = start + nl
		}
		indent := 0
		for start+indent < end && (text[start+indent] == ' ' || text[start+indent] == '\t') {
			indent++
		}
		lines = append(lines, lineInfo{start: start, end: end, indent: indent, content: text[start:end]})
		if end >= len(text) {
			break
		}
		start = end + 1
	}
	var edits []textEdit
	for i, ln := range lines {
		trimmed := strings.TrimSpace(ln.content)
		if trimmed != "break;" && trimmed != "continue;" && trimmed != "return;" {
			continue
		}
		for j := i + 1; j < len(lines); j++ {
			next := strings.TrimSpace(lines[j].content)
			if next == "" {
				continue
			}
			if !strings.HasPrefix(next, "}") {
				break
			}
			if lines[j].indent > ln.indent {
				newIndent := lines[j].indent + 4
				if newIndent <= maxFinalIndent && newIndent != ln.indent {
					edits = append(edits, textEdit{
						start: ln.start,
						end:   ln.start + ln.indent,
						text:  strings.Repeat(" ", newIndent),
					})
				}
			}
			break
		}
	}
	return edits
}
