package csource

import (
	"strconv"
	"strings"
)

// collectReadableBitTestEdits rewrites low-bit tests of integer expressions:
// ((uint64_t)((int32_t)(x)) >> 0ULL) & 1ULL -> ((x) & 1ULL)
// The casts and zero shift preserve the low bit, so only the mask matters.
func collectReadableBitTestEdits(e *ssaEmitter, text string) []textEdit {
	if e == nil || !e.readableC || e.p == nil || e.isBigEndian() {
		return nil
	}
	spans, masked := e.readableTextInfo(text)
	if len(spans) == 0 || len(masked) != len(text) {
		return nil
	}
	scopes := e.readableDeclScopes(text, masked)
	if len(scopes) == 0 {
		return nil
	}
	returns := e.readableFunctionReturns(text, masked)
	var edits []textEdit
	lastEnd := 0
	for i := 0; i+1 < len(masked); i++ {
		if masked[i] != '&' || i < lastEnd {
			continue
		}
		if (i > 0 && masked[i-1] == '&') || (i+1 < len(masked) && masked[i+1] == '&') {
			continue
		}
		r := i + 1
		for r < len(masked) && isWrapSpace(masked[r]) {
			r++
		}
		maskEnd := readableBitMaskLiteralEnd(masked, r)
		if maskEnd < 0 {
			continue
		}
		// Find the parenthesized operand immediately to the left of '&'.
		l := i - 1
		for l >= 0 && isWrapSpace(masked[l]) {
			l--
		}
		if l < 0 || masked[l] != ')' {
			continue
		}
		open := readableMatchingOpenParen(masked, l)
		if open < 0 {
			continue
		}
		s, end := readableTrimSpan(masked, open, l+1)
		s, end = readableStripSpanParens(masked, s, end)
		// A constant low-bit test keeps bits below the cast width. Keep the
		// shift but drop the casts when the shift amount is below 32.
		shift := readableTopLevelShift(masked, s, end)
		shiftAmount := 0
		shiftText := ""
		if shift >= 0 {
			rs, re := readableTrimSpan(masked, shift+2, end)
			rs, re = readableStripSpanParens(masked, rs, re)
			amt, ok := readableShiftConst(masked[rs:re])
			if !ok || amt > 31 {
				continue
			}
			shiftAmount = amt
			shiftText = strings.TrimSpace(text[shift+2 : end])
			s, end = readableTrimSpan(masked, s, shift)
		}
		baseS, baseE := s, end
		consumed := 0
		minCastBits := int64(0)
		for {
			baseS, baseE = readableTrimSpan(masked, baseS, baseE)
			baseS, baseE = readableStripSpanParens(masked, baseS, baseE)
			if baseS >= baseE || masked[baseS] != '(' {
				break
			}
			close := simpleCastClose(masked, baseS, baseE)
			if close <= baseS {
				break
			}
			info, ok := renderedCastScalarInfo(masked[baseS+1 : close])
			if !ok || info.pointer || info.bits <= 0 || info.v128 || info.floatBits > 0 {
				break
			}
			q := close + 1
			for q < baseE && isWrapSpace(masked[q]) {
				q++
			}
			if q >= baseE {
				break
			}
			opEnd, _ := parseReadableCastOperand(masked, q)
			if opEnd <= q {
				break
			}
			opEnd = readableTrimSpanEnd(masked, q, opEnd)
			if opEnd != baseE {
				break
			}
			consumed++
			if minCastBits == 0 || info.bits < minCastBits {
				minCastBits = info.bits
			}
			baseS, baseE = q, opEnd
		}
		if consumed == 0 {
			continue
		}
		if shiftAmount > 0 && int64(shiftAmount) >= minCastBits {
			continue
		}
		baseS, baseE = readableTrimSpan(masked, baseS, baseE)
		baseS, baseE = readableStripSpanParens(masked, baseS, baseE)
		expr := strings.TrimSpace(text[baseS:baseE])
		if expr == "" || !readableKnownIntegerExpr(e, scopes, returns, baseS, expr, 0) {
			continue
		}
		repl := expr
		if shiftAmount > 0 {
			repl = "((" + expr + ") >> " + shiftText + ")"
		}
		edits = append(edits, textEdit{start: open, end: l + 1, text: "(" + repl + ")"})
		lastEnd = maskEnd
		_ = spans
	}
	return edits
}

func readableBitMaskLiteralEnd(masked string, i int) int {
	if i >= len(masked) {
		return -1
	}
	start := i
	if strings.HasPrefix(masked[i:], "0x") || strings.HasPrefix(masked[i:], "0X") {
		i += 2
		for i < len(masked) && isHexDigit(masked[i]) {
			i++
		}
	} else {
		for i < len(masked) && masked[i] >= '0' && masked[i] <= '9' {
			i++
		}
	}
	if i == start {
		return -1
	}
	num := masked[start:i]
	if num != "1" && num != "0x1" && num != "0X1" {
		return -1
	}
	for i < len(masked) && (masked[i] == 'U' || masked[i] == 'u' || masked[i] == 'L' || masked[i] == 'l') {
		i++
	}
	if i < len(masked) && isIdentByte(masked[i]) {
		return -1
	}
	return i
}

func readableMatchingOpenParen(masked string, close int) int {
	if close < 0 || close >= len(masked) || masked[close] != ')' {
		return -1
	}
	depth := 0
	for i := close; i >= 0; i-- {
		switch masked[i] {
		case ')':
			depth++
		case '(':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func readableTrimSpan(s string, start, end int) (int, int) {
	for start < end && isWrapSpace(s[start]) {
		start++
	}
	return start, readableTrimSpanEnd(s, start, end)
}

func readableTrimSpanEnd(s string, start, end int) int {
	for end > start && isWrapSpace(s[end-1]) {
		end--
	}
	return end
}

func readableStripSpanParens(masked string, start, end int) (int, int) {
	for start < end {
		start, end = readableTrimSpan(masked, start, end)
		if start >= end || masked[start] != '(' || matchingParenMasked(masked, start) != end-1 {
			break
		}
		start++
		end--
	}
	return readableTrimSpan(masked, start, end)
}

func readableTopLevelShift(masked string, start, end int) int {
	paren, bracket := 0, 0
	for i := start; i+1 < end; i++ {
		switch masked[i] {
		case '(':
			paren++
		case ')':
			if paren > 0 {
				paren--
			}
		case '[':
			bracket++
		case ']':
			if bracket > 0 {
				bracket--
			}
		case '>':
			if paren == 0 && bracket == 0 && masked[i+1] == '>' {
				// Ensure this is a shift operator, not the tail of an arrow.
				if i == start || masked[i-1] != '-' {
					return i
				}
			}
		}
	}
	return -1
}

func readableShiftConst(raw string) (int, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	s = strings.TrimRight(s, "uUlL")
	v, err := strconv.ParseUint(s, 0, 64)
	if err != nil {
		return 0, false
	}
	return int(v), true
}
