package csource

import "strings"

// collectReadableBytePointerEdits rewrites byte-pointer casts into the
// readable byte-pointer helper. The helper performs the same uintptr_t pivot
// without repeating a bare cast at every address computation.
func collectReadableBytePointerEdits(e *ssaEmitter, text string) []textEdit {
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
		compact := strings.ReplaceAll(strings.TrimSpace(masked[i+1:close]), " ", "")
		if compact != "uint8_t*" && compact != "constuint8_t*" {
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
		operand := stripOuterTextParens(strings.TrimSpace(text[q:operandEnd]))
		// The helper itself performs the uintptr_t pivot; fold a redundant
		// full-width integer cast only when it covers the whole operand.
		for {
			stripped := false
			for _, cast := range []string{"(uintptr_t)", "(uint64_t)"} {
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
		}
		if operand == "" {
			continue
		}
		operand = wrapMacroArg(operand)
		repl := "__reify_byte_ptr(" + operand + ")"
		edits = append(edits, textEdit{start: i, end: operandEnd, text: repl})
		lastEnd = operandEnd
	}
	return edits
}

func isSimpleOperandToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isIdentByte(s[i]) {
			return false
		}
	}
	return true
}
