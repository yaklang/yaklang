package csource

import "strings"

// collectReadableArrayCastEdits lowers indexed accesses through scalar
// unsigned pointer casts, such as ((uint32_t *)(p))[i], to the alias-safe
// indexed helpers. Pointer-to-pointer accesses use the pointer helpers.
func collectReadableArrayCastEdits(e *ssaEmitter, text string) []textEdit {
	if e == nil || !e.readableC || e.p == nil || e.p.bits != 64 || e.isBigEndian() {
		return nil
	}
	spans := codeSpans(text)
	masked := maskRenderedC(text, spans)
	spanAt := 0
	var edits []textEdit
	lastEnd := 0
	for i := 0; i < len(masked); i++ {
		if masked[i] != '(' || i < lastEnd {
			continue
		}
		for spanAt < len(spans) && spans[spanAt].end <= i {
			spanAt++
		}
		if spanAt >= len(spans) || i < spans[spanAt].start {
			continue
		}
		close := matchingParen(masked, i)
		if close <= i || close+1 >= len(masked) || masked[close+1] != '[' {
			continue
		}
		typ, baseStart, baseEnd, ok := parseCastPointerBase(masked, i+1, close)
		if !ok {
			continue
		}
		width := castDerefHelperWidth(typ)
		if width == "" {
			continue
		}
		bracketEnd := matchingBracket(masked, close+1)
		if bracketEnd <= close+1 {
			continue
		}
		next := bracketEnd + 1
		for next < len(masked) && (masked[next] == ' ' || masked[next] == '\t' || masked[next] == '\n' || masked[next] == '\r') {
			next++
		}
		if next < len(masked) && (masked[next] == '[' || masked[next] == '.' ||
			(masked[next] == '-' && next+1 < len(masked) && masked[next+1] == '>')) {
			continue
		}
		helperBase := wrapMacroArg(stripOuterTextParens(strings.TrimSpace(text[baseStart:baseEnd])))
		helperIndex := wrapMacroArg(stripOuterTextParens(strings.TrimSpace(text[close+2 : bracketEnd])))
		if helperBase == "" || helperIndex == "" {
			continue
		}
		helperLoad, helperStore := "__reify_load_u"+width+"_at", "__reify_store_u"+width+"_at"
		if width == "ptr" {
			helperLoad, helperStore = "__reify_ptr_load_at", "__reify_ptr_store_at"
		}
		q := next
		if q < len(masked) && (masked[q] == '+' || masked[q] == '-' || masked[q] == '*' || masked[q] == '/' || masked[q] == '%' ||
			masked[q] == '&' || masked[q] == '|' || masked[q] == '^') && q+1 < len(masked) && masked[q+1] == '=' {
			continue
		}
		if q+1 < len(masked) && ((masked[q] == '+' && masked[q+1] == '+') || (masked[q] == '-' && masked[q+1] == '-')) {
			continue
		}
		before := i - 1
		for before >= 0 && (masked[before] == ' ' || masked[before] == '\t' || masked[before] == '\n' || masked[before] == '\r') {
			before--
		}
		statementStart := before < 0 || masked[before] == '\n' || masked[before] == ';' || masked[before] == '{' || masked[before] == '}'
		if q < len(masked) && masked[q] == '=' && (q+1 >= len(masked) || masked[q+1] != '=') && statementStart {
			rhsStart := q + 1
			for rhsStart < len(masked) && (masked[rhsStart] == ' ' || masked[rhsStart] == '\t' || masked[rhsStart] == '\n' || masked[rhsStart] == '\r') {
				rhsStart++
			}
			semi := strings.IndexByte(masked[rhsStart:], ';')
			if semi > 0 {
				semi += rhsStart
				rhs := strings.TrimSpace(text[rhsStart:semi])
				if rhs != "" {
					repl := helperStore + "(" + helperBase + ", " + helperIndex + ", " + rhs + ");"
					edits = append(edits, textEdit{start: i, end: semi + 1, text: repl})
					lastEnd = semi + 1
					continue
				}
			}
		}
		if q < len(masked) && masked[q] == '=' && (q+1 >= len(masked) || masked[q+1] != '=') {
			continue
		}
		repl := helperLoad + "(" + helperBase + ", " + helperIndex + ")"
		edits = append(edits, textEdit{start: i, end: bracketEnd + 1, text: repl})
		lastEnd = bracketEnd + 1
	}
	return edits
}

// parseCastPointerBase parses "(TYPE *)(BASE)" inside grouping parentheses
// and returns the type and the base expression span.
func parseCastPointerBase(masked string, start, end int) (typ string, baseStart, baseEnd int, ok bool) {
	p := start
	for p < end && (masked[p] == ' ' || masked[p] == '\t' || masked[p] == '\n') {
		p++
	}
	if p >= end || masked[p] != '(' {
		return "", 0, 0, false
	}
	close := matchingParen(masked, p)
	if close <= p || close >= end {
		return "", 0, 0, false
	}
	typeText := strings.TrimSpace(masked[p+1 : close])
	if !strings.HasSuffix(typeText, "*") || !looksCastTypeText(typeText) {
		return "", 0, 0, false
	}
	q := close + 1
	for q < end && (masked[q] == ' ' || masked[q] == '\t' || masked[q] == '\n') {
		q++
	}
	addrEnd, ok := parseMaskedAddress(masked, q)
	if !ok || strings.TrimSpace(masked[addrEnd:end]) != "" {
		return "", 0, 0, false
	}
	return typeText, q, addrEnd, true
}

func wrapMacroArg(s string) string {
	if strings.Contains(s, ",") {
		return "(" + s + ")"
	}
	return s
}
