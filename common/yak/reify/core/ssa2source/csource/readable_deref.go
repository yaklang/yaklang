package csource

import "strings"

// collectReadableDerefEdits replaces C cast-dereference lvalues on scalar
// unsigned slots with the readable alias-safe access helpers. Recovered
// struct members, arrays and explicit field accesses stay as written.
func collectReadableDerefEdits(e *ssaEmitter, text string) []textEdit {
	if e == nil || !e.readableC || e.p == nil || e.p.bits != 64 || e.isBigEndian() {
		return nil
	}
	spans := codeSpans(text)
	masked := maskRenderedC(text, spans)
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
		lhsStart := i - 1
		for lhsStart >= 0 && (masked[lhsStart] == ' ' || masked[lhsStart] == '\t') {
			lhsStart--
		}
		if lhsStart <= 0 || masked[lhsStart] != '(' {
			continue
		}
		close := matchingParen(masked, lhsStart)
		if close <= i || close >= len(masked) {
			continue
		}
		typ, addrStart, addrEnd, ok := maskedCastDerefParts(masked, i+1, close)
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
		after := close + 1
		q := after
		for q < len(masked) && (masked[q] == ' ' || masked[q] == '\t') {
			q++
		}
		if q < len(masked) && (masked[q] == '+' || masked[q] == '-' || masked[q] == '*' || masked[q] == '/' || masked[q] == '%' ||
			masked[q] == '&' || masked[q] == '|' || masked[q] == '^') && q+1 < len(masked) && masked[q+1] == '=' {
			continue
		}
		if q+1 < len(masked) && ((masked[q] == '+' && masked[q+1] == '+') || (masked[q] == '-' && masked[q+1] == '-')) {
			continue
		}
		prev := lhsStart - 1
		for prev >= 0 && (masked[prev] == ' ' || masked[prev] == '\t') {
			prev--
		}
		statementStart := prev < 0 || masked[prev] == '\n' || masked[prev] == ';' || masked[prev] == '{' || masked[prev] == '}'
		if q < len(masked) && masked[q] == '=' && (q+1 >= len(masked) || masked[q+1] != '=') && statementStart {
			rhsStart := q + 1
			for rhsStart < len(masked) && (masked[rhsStart] == ' ' || masked[rhsStart] == '\t') {
				rhsStart++
			}
			semi := strings.IndexByte(masked[rhsStart:], ';')
			if semi > 0 {
				semi += rhsStart
				rhs := strings.TrimSpace(text[rhsStart:semi])
				if rhs != "" {
					repl := "__reify_store_u" + width + "(" + helperAddr + ", " + rhs + ");"
					edits = append(edits, textEdit{start: lhsStart, end: semi + 1, text: repl})
					lastEnd = semi + 1
					continue
				}
			}
		}
		if q < len(masked) && masked[q] == '=' && (q+1 >= len(masked) || masked[q+1] != '=') {
			continue
		}
		repl := "__reify_load_u" + width + "(" + helperAddr + ")"
		edits = append(edits, textEdit{start: lhsStart, end: close + 1, text: repl})
		lastEnd = close + 1
	}
	return edits
}

// maskedCastDerefParts splits the inside of a parenthesized dereference,
// after the '*', into its pointer cast type and the beginning of the address.
func maskedCastDerefParts(masked string, start, end int) (typ string, addrStart, addrEnd int, ok bool) {
	p, limit := start, end
	for {
		for p < limit && (masked[p] == ' ' || masked[p] == '\t' || masked[p] == '\n') {
			p++
		}
		if p >= limit || masked[p] != '(' {
			return "", 0, 0, false
		}
		close := matchingParen(masked, p)
		if close <= p || close > limit {
			return "", 0, 0, false
		}
		cs, ce := p+1, close
		for cs < ce && (masked[cs] == ' ' || masked[cs] == '\t' || masked[cs] == '\n') {
			cs++
		}
		for ce > cs && (masked[ce-1] == ' ' || masked[ce-1] == '\t' || masked[ce-1] == '\n') {
			ce--
		}
		q := close + 1
		for q < limit && (masked[q] == ' ' || masked[q] == '\t' || masked[q] == '\n') {
			q++
		}
		if q >= limit {
			// The remaining expression was wrapped in one more pair of
			// grouping parentheses.
			p, limit = cs, ce
			continue
		}
		typeText := masked[cs:ce]
		if !strings.HasSuffix(typeText, "*") {
			return "", 0, 0, false
		}
		return typeText, q, limit, true
	}
}

func castDerefHelperWidth(typ string) string {
	compact := strings.ReplaceAll(strings.TrimSpace(typ), " ", "")
	stars := strings.Count(compact, "*")
	if stars != 1 {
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
