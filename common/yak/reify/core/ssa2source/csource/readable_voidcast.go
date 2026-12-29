package csource

import "strings"

// collectReadableVoidCastElideEdits removes `(void *)` casts that only wrap
// an expression already known to have pointer type, and collapses pointer ->
// integer -> void * round trips back to the pointer expression.
func collectReadableVoidCastElideEdits(e *ssaEmitter, text string) []textEdit {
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
		info, rest, ok := consumeRenderedTypePrefix(strings.TrimSpace(masked[i+1 : close]))
		if !ok || strings.TrimSpace(rest) != "" || !info.pointer || info.pointerDepth != 1 || info.typeTag != "void" {
			continue
		}
		q := close + 1
		for q < len(masked) && isWrapSpace(masked[q]) {
			q++
		}
		if q >= len(masked) {
			continue
		}
		end, inner := parseReadableCastOperand(masked, q)
		if end <= q {
			continue
		}
		nxt := end
		for nxt < len(masked) && isWrapSpace(masked[nxt]) {
			nxt++
		}
		if nxt < len(masked) {
			switch masked[nxt] {
			case '+', '-', '[', '.', '>':
				continue
			}
		}
		expr := strings.TrimSpace(text[q:end])
		if expr == "" {
			continue
		}
		operandInfo, hasOperand := readableLooseSiblingInfo(e, scopes, returns, i, masked, expr)
		repl := ""
		sourceInfo := renderedDeclInfo{}
		if hasOperand && operandInfo.pointer {
			if readableVoidCastContextAllowed(e, scopes, returns, masked, text, i, end, operandInfo) {
				repl = expr
				sourceInfo = operandInfo
			}
		} else if innerExpr, innerInfo, ok := readableVoidRoundTripPointer(e, scopes, returns, masked, expr, i); ok && readableVoidCastContextAllowed(e, scopes, returns, masked, text, i, end, innerInfo) {
			_ = inner
			repl = innerExpr
			sourceInfo = innerInfo
		}
		if repl == "" {
			continue
		}
		_ = sourceInfo
		edits = append(edits, textEdit{start: i, end: end, text: repl})
		lastEnd = end
	}
	return edits
}

func readableVoidRoundTripPointer(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, masked, expr string, pos int) (string, renderedDeclInfo, bool) {
	s := strings.TrimSpace(expr)
	for {
		stripped := false
		for strings.HasPrefix(s, "(") && matchingParen(s, 0) == len(s)-1 {
			inner := strings.TrimSpace(s[1 : len(s)-1])
			if inner == "" || inner == s {
				break
			}
			s = inner
			stripped = true
		}
		if !stripped {
			break
		}
	}
	if !strings.HasPrefix(s, "(") {
		return "", renderedDeclInfo{}, false
	}
	close := simpleCastClose(s, 0, len(s))
	if close <= 0 {
		return "", renderedDeclInfo{}, false
	}
	castInfo, ok := renderedCastScalarInfo(s[1:close])
	if !ok || castInfo.bits != int64(e.p.pointerSize)*8 {
		return "", renderedDeclInfo{}, false
	}
	q := close + 1
	for q < len(s) && isWrapSpace(s[q]) {
		q++
	}
	if q >= len(s) {
		return "", renderedDeclInfo{}, false
	}
	end, _ := parseReadableCastOperand(s, q)
	if end <= q || strings.TrimSpace(s[end:]) != "" {
		return "", renderedDeclInfo{}, false
	}
	innerExpr := strings.TrimSpace(s[q:end])
	info, found := readableLooseSiblingInfo(e, scopes, returns, pos, masked, innerExpr)
	if !found || !info.pointer {
		return "", renderedDeclInfo{}, false
	}
	return innerExpr, info, true
}

func readableVoidCastContextAllowed(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, masked, text string, castStart, operandEnd int, sourceInfo renderedDeclInfo) bool {
	if sourceInfo.voidPointer || (sourceInfo.typeTag == "void" && sourceInfo.pointerDepth <= 1) {
		return true
	}
	wrapStart, wrapEnd, _ := readableWrappedCastRange(masked, castStart, operandEnd)
	if readableCastConditionContext(masked, wrapStart, wrapEnd) {
		return true
	}
	if p := wrapStart - 1; p >= 0 {
		for p >= 0 && isWrapSpace(masked[p]) {
			p--
		}
		if p >= 0 && masked[p] == ')' {
			if open := readableMatchingParenBackward(masked, p); open >= 0 {
				if info, rest, ok := consumeRenderedTypePrefix(strings.TrimSpace(masked[open+1 : p])); ok && strings.TrimSpace(rest) == "" && info.pointer {
					return true
				}
			}
		}
	}
	if dest, ok := readableCastAssignmentDest(e, scopes, masked, castStart, operandEnd); ok && dest.pointer && readableImplicitPointerCompatible(dest, sourceInfo) {
		return true
	}
	if dest, ok := readableCastReturnDest(e, scopes, masked, castStart, operandEnd); ok && dest.pointer && readableImplicitPointerCompatible(dest, sourceInfo) {
		return true
	}
	if dest, knownSig, ok := readableDirectCallArgParamInfo(e, masked, text, castStart, operandEnd); ok && dest.pointer && readableImplicitPointerCompatible(dest, sourceInfo) {
		if knownSig || !dest.voidPointer {
			return true
		}
	}
	return false
}

func readableImplicitPointerCompatible(target, source renderedDeclInfo) bool {
	if !target.pointer || !source.pointer {
		return false
	}
	if target.voidPointer || source.voidPointer {
		return true
	}
	if target.typeTag == "void" && target.pointerDepth <= 1 {
		return true
	}
	if source.typeTag == "void" && source.pointerDepth <= 1 {
		return true
	}
	if target.typeTag == "" || source.typeTag == "" {
		return false
	}
	td, sd := target.pointerDepth, source.pointerDepth
	if td <= 0 {
		td = 1
	}
	if sd <= 0 {
		sd = 1
	}
	return target.typeTag == source.typeTag && td == sd
}
