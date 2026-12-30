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
		} else if readableVoidBuiltinCallArgHasPointerShape(masked, expr, i, end) {
			repl = expr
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

func readableVoidBuiltinCallArgHasPointerShape(masked, expr string, castStart, operandEnd int) bool {
	switch readableEnclosingCallName(masked, castStart) {
	case "memcpy", "memmove", "memset", "memcmp", "memchr", "bzero", "bcopy", "free", "realloc":
	default:
		return false
	}
	s := strings.TrimSpace(expr)
	for len(s) >= 2 && s[0] == '(' && matchingParen(s, 0) == len(s)-1 {
		inner := strings.TrimSpace(s[1 : len(s)-1])
		if inner == "" || inner == s {
			break
		}
		s = inner
	}
	if s == "" {
		return false
	}
	if strings.HasPrefix(s, "&") && !strings.HasPrefix(s, "&&") {
		return true
	}
	if strings.HasPrefix(s, "\"") {
		return true
	}
	if strings.HasPrefix(s, "__reify_data_") || strings.HasPrefix(s, "__reify_ptr") || strings.HasPrefix(s, "__reify_char_ptr") || strings.HasPrefix(s, "__reify_byte_ptr") {
		return true
	}
	if strings.HasPrefix(s, "frame") && (len(s) == len("frame") || !isIdentByte(s[len("frame")])) {
		return true
	}
	if strings.HasPrefix(s, "(") {
		if close := simpleCastClose(s, 0, len(s)); close > 0 {
			if info, rest, ok := consumeRenderedTypePrefix(strings.TrimSpace(s[1:close])); ok && strings.TrimSpace(rest) == "" && info.pointer {
				return true
			}
		}
	}
	return false
}

func readableVoidCastContextAllowed(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, masked, text string, castStart, operandEnd int, sourceInfo renderedDeclInfo) bool {
	if sourceInfo.voidPointer || (sourceInfo.typeTag == "void" && sourceInfo.pointerDepth <= 1) {
		return true
	}
	if name := readableEnclosingCallName(masked, castStart); name != "" {
		switch name {
		case "memcpy", "memmove", "memset", "memcmp", "memchr", "free", "realloc":
			return true
		}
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

func readableEnclosingCallName(masked string, pos int) string {
	paren, bracket, brace := 0, 0, 0
	for i := pos - 1; i >= 0; i-- {
		switch masked[i] {
		case ')':
			paren++
		case '(':
			if paren > 0 {
				paren--
				continue
			}
			if bracket == 0 && brace == 0 {
				j := i - 1
				for j >= 0 && (masked[j] == ' ' || masked[j] == '\t') {
					j--
				}
				end := j + 1
				for j >= 0 && isIdentByte(masked[j]) {
					j--
				}
				name := masked[j+1 : end]
				switch name {
				case "if", "for", "while", "switch", "return", "sizeof":
					return ""
				}
				if isCIdentifier(name) {
					return name
				}
				continue
			}
		case ']':
			bracket++
		case '[':
			if bracket > 0 {
				bracket--
			}
		case '}':
			brace++
		case '{':
			if brace > 0 {
				brace--
			}
		case ';':
			if paren == 0 && bracket == 0 && brace == 0 {
				return ""
			}
		}
	}
	return ""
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
