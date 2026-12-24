package csource

import "strings"

// collectReadablePointerCastEdits rewrites readable-mode pointer conversions
// into helper macros. The macros keep the uintptr_t pivot in the header, so a
// function body does not repeat a pair of casts for every pointer value.
func collectReadablePointerCastEdits(e *ssaEmitter, text string) []textEdit {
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
		if close <= i {
			continue
		}
		typ := strings.ReplaceAll(strings.TrimSpace(masked[i+1:close]), " ", "")
		helper := ""
		switch typ {
		case "void*":
			helper = "__reify_ptr"
		case "char*":
			helper = "__reify_char_ptr"
		default:
			continue
		}
		q := close + 1
		for q < len(masked) && (masked[q] == ' ' || masked[q] == '\t' || masked[q] == '\n') {
			q++
		}
		if q >= len(masked) || masked[q] != '(' {
			continue
		}
		operandEnd, ok := parseMaskedAddress(masked, q)
		if !ok || operandEnd <= q {
			continue
		}
		operand := strings.TrimSpace(text[q:operandEnd])
		operand, ok = stripPointerCastPivot(operand)
		if !ok || operand == "" {
			continue
		}
		operand = wrapMacroArg(operand)
		repl := helper + "(" + operand + ")"
		edits = append(edits, textEdit{start: i, end: operandEnd, text: repl})
		lastEnd = operandEnd
	}
	return edits
}

// stripPointerCastPivot removes one or more full-operand casts that the
// pointer helper already performs (uintptr_t/uint64_t integer pivots and
// redundant outer parentheses). It refuses partial casts so arithmetic
// precedence is preserved.
func stripPointerCastPivot(operand string) (string, bool) {
	operand = stripOuterTextParens(strings.TrimSpace(operand))
	for {
		stripped := false
		for _, cast := range []string{"(uintptr_t)", "(uint64_t)", "(void *)"} {
			if !strings.HasPrefix(operand, cast) {
				continue
			}
			inner := strings.TrimSpace(operand[len(cast):])
			if inner == "" {
				break
			}
			if strings.HasPrefix(inner, "(") {
				if matchingParen(inner, 0) != len(inner)-1 {
					break
				}
				operand = strings.TrimSpace(inner[1 : len(inner)-1])
			} else if isSimpleOperandToken(inner) {
				operand = inner
			} else {
				break
			}
			stripped = true
			break
		}
		if !stripped {
			break
		}
		operand = stripOuterTextParens(strings.TrimSpace(operand))
	}
	return operand, operand != ""
}
