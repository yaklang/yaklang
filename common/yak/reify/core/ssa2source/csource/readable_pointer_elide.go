package csource

import "strings"

// collectReadablePointerCastElideEdits removes redundant casts around pointer
// values and around integer pivots that a pointer cast converts back in the
// same expression. It is deliberately conservative: casts feeding dereference
// or pointer arithmetic stay, because their pointee type matters.
func collectReadablePointerCastElideEdits(e *ssaEmitter, text string) []textEdit {
	if e == nil || !e.readableC || e.p == nil || (e.p.bits != 64 && e.p.bits != 32) || e.isBigEndian() {
		return nil
	}
	spans, masked := e.readableTextInfo(text)
	if len(spans) == 0 {
		return nil
	}
	scopes := e.readableDeclScopes(text, masked)
	if len(scopes) == 0 {
		return nil
	}
	returns := e.readableFunctionReturns(text, masked)
	spanAt := 0
	lastEnd := 0
	var edits []textEdit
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
		close := simpleCastClose(masked, i, len(masked))
		if close <= i {
			continue
		}
		target, rest, ok := consumeRenderedTypePrefix(strings.TrimSpace(masked[i+1 : close]))
		if !ok || strings.TrimSpace(rest) != "" || !target.pointer || target.v128 {
			continue
		}
		if readableCastUnderSizeof(masked, i) {
			continue
		}
		q := close + 1
		for q < len(masked) && isWrapSpace(masked[q]) {
			q++
		}
		if q >= len(masked) {
			continue
		}
		end, _ := parseReadableCastOperand(masked, q)
		if end <= q {
			continue
		}
		if innerStart, innerClose, foundInner := readableWholeLeadingPointerCast(masked, q, end); foundInner {
			iq := innerClose + 1
			for iq < end && isWrapSpace(masked[iq]) {
				iq++
			}
			if iend, _ := parseReadableCastOperand(masked, iq); iend > iq {
				innerExpr := strings.TrimSpace(text[iq:iend])
				if info, found := readableLooseSiblingInfo(e, scopes, returns, i, masked, innerExpr); found && info.pointer {
					edits = append(edits, textEdit{start: innerStart, end: innerClose + 1, text: ""})
					lastEnd = innerClose + 1
					continue
				}
			}
		}
		// `(T *)(uintptr_t)(x)` and `(T *)(uint64_t)(x)` need only the pointer
		// cast when the pivot has pointer width and x is integer or pointer.
		if ptrBits := int64(e.p.pointerSize) * 8; ptrBits > 0 {
			if innerStart, innerClose, found := readableWholeLeadingScalarCast(masked, q, end); found {
				if innerInfo, ok := renderedCastScalarInfo(masked[innerStart+1 : innerClose]); ok && innerInfo.integer && innerInfo.bits == ptrBits {
					innerQ := innerClose + 1
					for innerQ < len(masked) && isWrapSpace(masked[innerQ]) {
						innerQ++
					}
					innerEnd, _ := parseReadableCastOperand(masked, innerQ)
					if innerEnd > innerQ {
						innerExpr := strings.TrimSpace(text[innerQ:innerEnd])
						knownInteger := readableKnownIntegerExpr(e, scopes, returns, i, innerExpr, 0)
						knownPointer := false
						if info, found := readableLooseSiblingInfo(e, scopes, returns, i, masked, innerExpr); found && info.pointer {
							knownPointer = true
						}
						if knownInteger || knownPointer {
							edits = append(edits, textEdit{start: innerStart, end: innerClose + 1, text: ""})
							lastEnd = innerClose + 1
							continue
						}
					}
				}
			}
		}
		wrapStart, wrapEnd, _ := readableWrappedCastRange(masked, i, end)
		// Keep casts that dereference, index, take a member, or do pointer
		// arithmetic on the typed result.
		prev := wrapStart - 1
		for prev >= 0 && isWrapSpace(masked[prev]) {
			prev--
		}
		if prev >= 0 && masked[prev] == '*' {
			continue
		}
		next := wrapEnd
		for next < len(masked) && isWrapSpace(masked[next]) {
			next++
		}
		if next < len(masked) {
			switch masked[next] {
			case '+', '-', '[', '.', '>':
				continue
			}
		}
		expr := strings.TrimSpace(text[q:end])
		if expr == "" {
			continue
		}
		if readableZeroLiteralExpr(expr) {
			if readablePointerCastAllowsNull(e, scopes, returns, masked, text, wrapStart, wrapEnd, i, end) {
				edits = append(edits, textEdit{start: i, end: end, text: expr})
				lastEnd = end
			}
			continue
		}
		info, found := readableLooseSiblingInfo(e, scopes, returns, i, masked, expr)
		if !found || !info.pointer {
			continue
		}
		if !readablePointerCastContextAllowed(e, scopes, returns, masked, text, wrapStart, wrapEnd, i, end, target, info) {
			continue
		}
		edits = append(edits, textEdit{start: i, end: end, text: expr})
		lastEnd = end
	}
	return edits
}

func readableZeroLiteralExpr(expr string) bool {
	s := strings.TrimSpace(expr)
	for strings.HasPrefix(s, "(") && matchingParen(s, 0) == len(s)-1 {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if s == "" || s[0] < '0' || s[0] > '9' {
		return false
	}
	i := 0
	for i < len(s) && ((s[i] >= '0' && s[i] <= '9') || s[i] == 'x' || s[i] == 'X' ||
		(s[i] >= 'a' && s[i] <= 'f') || (s[i] >= 'A' && s[i] <= 'F')) {
		i++
	}
	for i < len(s) && (s[i] == 'u' || s[i] == 'U' || s[i] == 'l' || s[i] == 'L') {
		i++
	}
	if i != len(s) {
		return false
	}
	for _, c := range s {
		if c >= '1' && c <= '9' {
			return false
		}
		if c >= 'a' && c <= 'f' && c != 'x' {
			return false
		}
		if c >= 'A' && c <= 'F' && c != 'X' {
			return false
		}
	}
	return true
}

func readablePointerCastOuter(masked string, wrapStart int) bool {
	p := wrapStart - 1
	for p >= 0 && isWrapSpace(masked[p]) {
		p--
	}
	if p < 0 || masked[p] != ')' {
		return false
	}
	open := readableMatchingParenBackward(masked, p)
	if open < 0 {
		return false
	}
	info, rest, ok := consumeRenderedTypePrefix(strings.TrimSpace(masked[open+1 : p]))
	return ok && strings.TrimSpace(rest) == "" && info.pointer
}

func readablePointerCastAllowsNull(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, masked, text string, wrapStart, wrapEnd, castStart, operandEnd int) bool {
	if readableCastConditionContext(masked, wrapStart, wrapEnd) && !readableCastSwitchCondition(masked, wrapStart, wrapEnd) {
		return true
	}
	if readablePointerCastOuter(masked, wrapStart) {
		return true
	}
	if dest, ok := readableCastAssignmentDest(e, scopes, masked, castStart, operandEnd); ok && dest.pointer {
		return true
	}
	if dest, ok := readableCastReturnDest(e, scopes, masked, castStart, operandEnd); ok && dest.pointer {
		return true
	}
	if dest, knownSig, ok := readableDirectCallArgParamInfo(e, masked, text, castStart, operandEnd); ok && dest.pointer && (knownSig || !dest.voidPointer) {
		return true
	}
	return false
}

func readablePointerCastContextAllowed(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, masked, text string, wrapStart, wrapEnd, castStart, operandEnd int, target, source renderedDeclInfo) bool {
	if readablePointerCastOuter(masked, wrapStart) {
		return true
	}
	if readableCastConditionContext(masked, wrapStart, wrapEnd) {
		if readableCastSwitchCondition(masked, wrapStart, wrapEnd) {
			return false
		}
		return true
	}
	if dest, ok := readableCastAssignmentDest(e, scopes, masked, castStart, operandEnd); ok && dest.pointer && readableImplicitPointerCompatible(dest, source) {
		return true
	}
	if dest, ok := readableCastReturnDest(e, scopes, masked, castStart, operandEnd); ok && dest.pointer && readableImplicitPointerCompatible(dest, source) {
		return true
	}
	if dest, knownSig, ok := readableDirectCallArgParamInfo(e, masked, text, castStart, operandEnd); ok && dest.pointer && readableImplicitPointerCompatible(dest, source) {
		if knownSig || !dest.voidPointer {
			return true
		}
	}
	return false
}

// readableWholeLeadingPointerCast reports a pointer cast that alone forms the
// operand span after stripping grouping parentheses around that span.
func readableWholeLeadingPointerCast(masked string, start, end int) (int, int, bool) {
	start, end = readableTrimSpan(masked, start, end)
	for start < end && masked[start] == '(' && matchingParenMasked(masked, start) == end-1 {
		start, end = readableTrimSpan(masked, start+1, end-1)
	}
	if start >= end || masked[start] != '(' {
		return 0, 0, false
	}
	close := simpleCastClose(masked, start, end)
	if close <= start || close >= end {
		return 0, 0, false
	}
	info, rest, ok := consumeRenderedTypePrefix(strings.TrimSpace(masked[start+1 : close]))
	if !ok || strings.TrimSpace(rest) != "" || !info.pointer || info.v128 {
		return 0, 0, false
	}
	q := close + 1
	for q < end && isWrapSpace(masked[q]) {
		q++
	}
	if q >= end {
		return 0, 0, false
	}
	operandEnd, _ := parseReadableCastOperand(masked, q)
	operandEnd = readableTrimSpanEnd(masked, q, operandEnd)
	if operandEnd != end {
		return 0, 0, false
	}
	return start, close, true
}
