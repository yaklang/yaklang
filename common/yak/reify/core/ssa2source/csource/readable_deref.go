package csource

import "strings"

// collectReadableDerefEdits replaces C cast-dereference lvalues on scalar
// unsigned slots with the readable alias-safe access helpers. Recovered
// struct members, arrays and explicit field accesses stay as written.
func collectReadableDerefEdits(e *ssaEmitter, text string) []textEdit {
	if e == nil || !e.readableC || e.p == nil || e.p.bits != 64 || e.isBigEndian() {
		return nil
	}
	spans, masked := e.readableTextInfo(text)
	spanAt := 0
	var edits []textEdit
	lastEnd := 0
	for i := 0; i < len(masked); i++ {
		if masked[i] != '*' || i < lastEnd {
			continue
		}
		for spanAt < len(spans) && spans[spanAt].end <= i {
			spanAt++
		}
		if spanAt >= len(spans) || i < spans[spanAt].start {
			continue
		}
		prev := i - 1
		for prev >= 0 && (masked[prev] == ' ' || masked[prev] == '\t') {
			prev--
		}
		if prev >= 0 && (isIdentByte(masked[prev]) || masked[prev] == ')' || masked[prev] == ']') {
			// Multiplication, not a dereference.
			continue
		}
		typ, addrStart, addrEnd, derefEnd, ok := parseReadableDerefOperand(masked, i+1)
		if !ok {
			continue
		}
		width := castDerefHelperWidth(typ)
		if width == "" {
			continue
		}
		helperAddr := stripOuterTextParens(strings.TrimSpace(text[addrStart:addrEnd]))
		if helperAddr == "" {
			continue
		}
		if strings.Contains(helperAddr, ",") {
			// The helper macro accepts one argument; protect comma
			// expressions (for example a discarded call result followed by 0).
			helperAddr = "(" + helperAddr + ")"
		}
		// Parentheses that wrap the whole dereference can serve as an
		// assignment target grouping or as required condition parentheses.
		lhsStart, lhsEnd := i, derefEnd
		opens := 0
		for p := i - 1; p >= 0; {
			for p >= 0 && (masked[p] == ' ' || masked[p] == '\t') {
				p--
			}
			if p >= 0 && masked[p] == '(' {
				lhsStart = p
				opens++
				p--
				continue
			}
			break
		}
		q := derefEnd
		closed := 0
		for closed < opens {
			r := q
			for r < len(masked) && (masked[r] == ' ' || masked[r] == '\t' || masked[r] == '\n' || masked[r] == '\r') {
				r++
			}
			if r >= len(masked) || masked[r] != ')' {
				break
			}
			q = r + 1
			closed++
		}
		outerOK := closed == opens
		if outerOK {
			lhsEnd = q
		}
		op := q
		if outerOK {
			for op < len(masked) && (masked[op] == ' ' || masked[op] == '\t' || masked[op] == '\n' || masked[op] == '\r') {
				op++
			}
		} else {
			op = derefEnd
			for op < len(masked) && (masked[op] == ' ' || masked[op] == '\t' || masked[op] == '\n' || masked[op] == '\r') {
				op++
			}
		}
		if op < len(masked) && (masked[op] == '+' || masked[op] == '-' || masked[op] == '*' || masked[op] == '/' || masked[op] == '%' ||
			masked[op] == '&' || masked[op] == '|' || masked[op] == '^') && op+1 < len(masked) && masked[op+1] == '=' {
			continue
		}
		if op+1 < len(masked) && ((masked[op] == '+' && masked[op+1] == '+') || (masked[op] == '-' && masked[op+1] == '-')) {
			continue
		}
		before := lhsStart - 1
		for before >= 0 && (masked[before] == ' ' || masked[before] == '\t') {
			before--
		}
		statementStart := before < 0 || masked[before] == '\n' || masked[before] == ';' || masked[before] == '{' || masked[before] == '}'
		if outerOK && op < len(masked) && masked[op] == '=' && (op+1 >= len(masked) || masked[op+1] != '=') && statementStart {
			rhsStart := op + 1
			for rhsStart < len(masked) && (masked[rhsStart] == ' ' || masked[rhsStart] == '\t') {
				rhsStart++
			}
			semi := strings.IndexByte(masked[rhsStart:], ';')
			if semi > 0 {
				semi += rhsStart
				rhs := strings.TrimSpace(text[rhsStart:semi])
				if rhs != "" {
					helper := "__reify_store_u" + width
					if width == "ptr" {
						helper = "__reify_ptr_store"
					}
					repl := helper + "(" + helperAddr + ", " + rhs + ");"
					edits = append(edits, textEdit{start: lhsStart, end: semi + 1, text: repl})
					lastEnd = semi + 1
					continue
				}
			}
		}
		if outerOK && op < len(masked) && masked[op] == '=' && (op+1 >= len(masked) || masked[op+1] != '=') {
			continue
		}
		// A dereference on the left of an assignment inside a grouping
		// expression is a store target, not a load; rewriting it to a load
		// helper would produce an assignment to a read-only const lvalue.
		if derefIsAssignmentTarget(masked, derefEnd) {
			continue
		}
		helper := "__reify_load_u" + width
		if width == "ptr" {
			helper = "__reify_ptr_load"
		}
		repl := helper + "(" + helperAddr + ")"
		_ = lhsEnd
		edits = append(edits, textEdit{start: i, end: derefEnd, text: repl})
		lastEnd = derefEnd
	}
	return edits
}

func isIdentByte(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

// parseReadableDerefOperand parses the operand of a unary '*' when it is a
// cast pointer "*(TYPE *)(ADDR)" or a grouped form, and returns the offset
// past the operand.
func parseReadableDerefOperand(masked string, p int) (typ string, addrStart, addrEnd, end int, ok bool) {
	for p < len(masked) && (masked[p] == ' ' || masked[p] == '\t' || masked[p] == '\n') {
		p++
	}
	if p >= len(masked) || masked[p] != '(' {
		return "", 0, 0, 0, false
	}
	close := matchingParenMasked(masked, p)
	if close <= p || close >= len(masked) {
		return "", 0, 0, 0, false
	}
	cs, ce := trimMaskedSpan(masked, p+1, close)
	content := masked[cs:ce]
	if strings.HasSuffix(content, "*") && looksCastTypeText(content) {
		q := close + 1
		for q < len(masked) && (masked[q] == ' ' || masked[q] == '\t' || masked[q] == '\n') {
			q++
		}
		if q >= len(masked) || masked[q] != '(' {
			return "", 0, 0, 0, false
		}
		addrEnd, ok := parseMaskedAddress(masked, q)
		if !ok {
			return "", 0, 0, 0, false
		}
		return content, q, addrEnd, addrEnd, true
	}
	t, as, ae, innerEnd, ok := parseReadableDerefOperand(masked, cs)
	if !ok || innerEnd > ce {
		return "", 0, 0, 0, false
	}
	if strings.TrimSpace(masked[innerEnd:ce]) != "" {
		return "", 0, 0, 0, false
	}
	return t, as, ae, close + 1, true
}

// parseMaskedAddress consumes the address expression after a cast pointer:
// a parenthesized expression, or a cast type followed by an identifier or
// another parenthesized operand, such as "(uintptr_t)__reify_data_2".
func parseMaskedAddress(masked string, p int) (int, bool) {
	if p >= len(masked) || masked[p] != '(' {
		return 0, false
	}
	for {
		close := matchingParenMasked(masked, p)
		if close <= p {
			return 0, false
		}
		content := strings.TrimSpace(masked[p+1 : close])
		end := close + 1
		if !looksCastTypeText(content) {
			return end, true
		}
		q := end
		for q < len(masked) && (masked[q] == ' ' || masked[q] == '\t') {
			q++
		}
		if q >= len(masked) {
			return end, true
		}
		if masked[q] == '(' {
			p = q
			continue
		}
		if isIdentByte(masked[q]) {
			for q < len(masked) && isIdentByte(masked[q]) {
				q++
			}
			for q < len(masked) {
				if masked[q] == '[' || masked[q] == '(' {
					var c int
					if masked[q] == '[' {
						c = matchingBracket(masked, q)
					} else {
						c = matchingParenMasked(masked, q)
					}
					if c <= q {
						return 0, false
					}
					q = c + 1
					continue
				}
				if masked[q] == '.' || (masked[q] == '-' && q+1 < len(masked) && masked[q+1] == '>') {
					if masked[q] == '-' {
						q += 2
					} else {
						q++
					}
					for q < len(masked) && isIdentByte(masked[q]) {
						q++
					}
					continue
				}
				break
			}
			return q, true
		}
		if masked[q] >= '0' && masked[q] <= '9' {
			for q < len(masked) && (isIdentByte(masked[q]) || masked[q] == '.') {
				q++
			}
			return q, true
		}
		return 0, false
	}
}

func matchingBracket(s string, open int) int {
	if open < 0 || open >= len(s) || s[open] != '[' {
		return -1
	}
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func looksCastTypeText(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, "+-/%<>=,!&|^()[]{};") {
		return false
	}
	return strings.Contains(s, "*") || strings.Contains(s, "uint") || strings.Contains(s, "int") ||
		strings.Contains(s, "size_t") || strings.Contains(s, "char") || strings.Contains(s, "void") ||
		strings.Contains(s, "struct") || strings.Contains(s, "union") || strings.Contains(s, "long") ||
		strings.Contains(s, "short") || strings.Contains(s, "float") || strings.Contains(s, "double") ||
		strings.Contains(s, "ssize_t") || strings.Contains(s, "__reify")
}

func trimMaskedSpan(s string, start, end int) (int, int) {
	for start < end && (s[start] == ' ' || s[start] == '\t' || s[start] == '\n') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t' || s[end-1] == '\n') {
		end--
	}
	return start, end
}

func castDerefHelperWidth(typ string) string {
	compact := strings.ReplaceAll(strings.TrimSpace(typ), " ", "")
	if compact == "void**" {
		return "ptr"
	}
	if strings.Count(compact, "*") != 1 {
		return ""
	}
	base := strings.TrimSuffix(compact, "*")
	switch base {
	case "uint8_t", "char":
		return "8"
	case "uint16_t":
		return "16"
	case "uint32_t":
		return "32"
	case "uint64_t", "uintptr_t":
		return "64"
	}
	return ""
}

func stripOuterTextParens(s string) string {
	for strings.HasPrefix(s, "(") && matchingParen(s, 0) == len(s)-1 {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

// derefIsAssignmentTarget reports whether the dereference ending at end is
// the left operand of an assignment, either directly or through closing
// grouping parentheses.
func derefIsAssignmentTarget(masked string, end int) bool {
	p := end
	for {
		for p < len(masked) && (masked[p] == ' ' || masked[p] == '\t' || masked[p] == '\n' || masked[p] == '\r') {
			p++
		}
		if p < len(masked) && masked[p] == ')' {
			p++
			continue
		}
		break
	}
	return p < len(masked) && masked[p] == '=' && (p+1 >= len(masked) || masked[p+1] != '=')
}
