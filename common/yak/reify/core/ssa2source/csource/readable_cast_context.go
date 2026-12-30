package csource

import "strings"

// readableWrappedCastRange expands [castStart, operandEnd) over immediately
// enclosing grouping parentheses so parent context checks see the whole cast.
func readableWrappedCastRange(masked string, castStart, operandEnd int) (int, int, int) {
	start, end := castStart, operandEnd
	opens := 0
	for {
		j := start - 1
		for j >= 0 && isWrapSpace(masked[j]) {
			j--
		}
		if j < 0 || masked[j] != '(' {
			break
		}
		close := matchingParenMasked(masked, j)
		if close < end {
			break
		}
		k := j + 1
		for k < start && isWrapSpace(masked[k]) {
			k++
		}
		if k != start {
			break
		}
		k = close - 1
		for k >= end && isWrapSpace(masked[k]) {
			k--
		}
		if k+1 != end {
			break
		}
		start, end = j, close+1
		opens++
	}
	return start, end, opens
}

func isWrapSpace(ch byte) bool {
	return ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r'
}

func readableCastContextRemovable(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, masked string, pos, castStart, operandEnd int, castInfo renderedDeclInfo, operandInfo renderedDeclInfo, hasOperandInfo, integerOperand, pointerOperand bool) bool {
	wrapStart, wrapEnd, _ := readableWrappedCastRange(masked, castStart, operandEnd)
	if readableCastConditionContext(masked, wrapStart, wrapEnd) {
		if pointerOperand && readableCastSwitchCondition(masked, wrapStart, wrapEnd) {
			return false
		}
		if integerOperand && castInfo.bits == 64 {
			return true
		}
		if pointerOperand && castInfo.bits == int64(e.p.pointerSize)*8 {
			return true
		}
		if hasOperandInfo && operandInfo.integer && !operandInfo.pointer && castInfo.bits >= operandInfo.bits && operandInfo.bits > 0 {
			return true
		}
	}
	if integerOperand || pointerOperand {
		if readableBinary64Context(e, scopes, returns, masked, pos, wrapStart, wrapEnd, castInfo, operandInfo, hasOperandInfo, integerOperand, pointerOperand) {
			return true
		}
	}
	return false
}

func readableCastConditionContext(masked string, wrapStart, wrapEnd int) bool {
	left := wrapStart - 1
	for left >= 0 && isWrapSpace(masked[left]) {
		left--
	}
	if left >= 0 && masked[left] == '!' && (left == 0 || masked[left-1] != '!') {
		if left+1 >= len(masked) || masked[left+1] != '=' {
			return true
		}
	}
	if left >= 1 && (masked[left-1:left+1] == "&&" || masked[left-1:left+1] == "||") {
		return true
	}
	right := wrapEnd
	for right < len(masked) && isWrapSpace(masked[right]) {
		right++
	}
	if right+1 < len(masked) && (masked[right:right+2] == "&&" || masked[right:right+2] == "||") {
		return true
	}
	if right < len(masked) && masked[right] == '?' {
		return true
	}
	// Direct control-statement condition: if/while/switch ( ... ) with only
	// the cast expression inside.
	if wrapStart < len(masked) && masked[wrapStart] == '(' && matchingParenMasked(masked, wrapStart) == wrapEnd-1 {
		end := wrapStart
		p := wrapStart - 1
		for p >= 0 && isWrapSpace(masked[p]) {
			p--
		}
		end = p + 1
		for p >= 0 && isIdentByte(masked[p]) {
			p--
		}
		switch masked[p+1 : end] {
		case "if", "while", "switch":
			return true
		}
	}
	return false
}

func readableCastSwitchCondition(masked string, wrapStart, wrapEnd int) bool {
	if wrapStart < 0 || wrapStart >= len(masked) || masked[wrapStart] != '(' {
		return false
	}
	if matchingParenMasked(masked, wrapStart) != wrapEnd-1 {
		return false
	}
	p := wrapStart - 1
	for p >= 0 && isWrapSpace(masked[p]) {
		p--
	}
	end := p + 1
	for p >= 0 && isIdentByte(masked[p]) {
		p--
	}
	return masked[p+1:end] == "switch"
}

func readableBinary64Context(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, masked string, pos, wrapStart, wrapEnd int, castInfo renderedDeclInfo, operandInfo renderedDeclInfo, hasOperandInfo, integerOperand, pointerOperand bool) bool {
	if op, opStart, ok := readableBinaryOpBefore(masked, wrapStart); ok {
		if sibling, siblingStart, siblingEnd, ok := readablePrevOperandRange(masked, opStart); ok {
			if readableContextMatchesSibling(e, scopes, returns, masked, pos, op, sibling, castInfo, operandInfo, hasOperandInfo, integerOperand, pointerOperand) {
				return true
			}
			if pointerOperand && (op == "+" || op == "-") {
				if readablePointerArithmeticCastContext(e, scopes, returns, masked, pos, op, siblingStart, siblingEnd, wrapStart, wrapEnd, castInfo, operandInfo, sibling, false) {
					return true
				}
			}
		}
	}
	if op, after, ok := readableBinaryOpAfter(masked, wrapEnd); ok {
		if sibling, siblingStart, siblingEnd, ok := readableNextOperandRange(masked, after); ok {
			if readableContextMatchesSibling(e, scopes, returns, masked, pos, op, sibling, castInfo, operandInfo, hasOperandInfo, integerOperand, pointerOperand) {
				return true
			}
			if pointerOperand && (op == "+" || op == "-") {
				if readablePointerArithmeticCastContext(e, scopes, returns, masked, pos, op, siblingStart, siblingEnd, wrapStart, wrapEnd, castInfo, operandInfo, sibling, true) {
					return true
				}
			}
		}
	}
	return false
}

func readableContextMatchesSibling(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, masked string, pos int, op, sibling string, castInfo renderedDeclInfo, operandInfo renderedDeclInfo, hasOperandInfo, integerOperand, pointerOperand bool) bool {
	switch op {
	case "<<", ">>":
		return false
	case "==", "!=", "<", ">", "<=", ">=":
		if integerOperand && castInfo.bits == 64 && readableUnsigned64Sibling(e, scopes, returns, masked, pos, sibling) {
			return true
		}
		if integerOperand && (op == "==" || op == "!=") && readableZeroLiteralSibling(sibling) {
			return true
		}
		if integerOperand && hasOperandInfo && operandInfo.integer && !operandInfo.pointer && operandInfo.bits <= 32 && operandInfo.bits > 0 && castInfo.bits == 32 && readableUnsigned32Sibling(e, scopes, returns, masked, pos, sibling) {
			return true
		}
		return false
	case "+", "-", "*", "/", "%", "&", "|", "^":
		if integerOperand && castInfo.bits == 64 && readableUnsigned64Sibling(e, scopes, returns, masked, pos, sibling) {
			return true
		}
		if integerOperand && hasOperandInfo && operandInfo.integer && !operandInfo.pointer && operandInfo.bits <= 32 && operandInfo.bits > 0 && castInfo.bits == 32 && readableUnsigned32Sibling(e, scopes, returns, masked, pos, sibling) {
			return true
		}
	}
	return false
}

func readableBinaryOpBefore(masked string, pos int) (string, int, bool) {
	p := pos - 1
	for p >= 0 && isWrapSpace(masked[p]) {
		p--
	}
	if p < 0 {
		return "", 0, false
	}
	two := ""
	if p >= 1 {
		two = masked[p-1 : p+1]
	}
	switch two {
	case "==", "!=", "<=", ">=", "<<", ">>", "&&", "||":
		if two == "&&" || two == "||" {
			// Both character positions consumed.
		}
		return two, p - 1, true
	case "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", "->":
		return "", 0, false
	}
	c := masked[p]
	switch c {
	case '+', '-', '*', '/', '%', '&', '|', '^', '<', '>':
		// Reject unary operators by checking the previous significant token.
		q := p - 1
		for q >= 0 && isWrapSpace(masked[q]) {
			q--
		}
		if q < 0 {
			return "", 0, false
		}
		switch masked[q] {
		case '(', '[', '{', ',', ';', '=', '!', '?', ':', '+', '-', '*', '/', '%', '&', '|', '^', '<', '>', '~':
			return "", 0, false
		}
		if masked[q] == 'e' && q >= 2 && (masked[q-2] == 'r' && masked[q-1] == 'u') {
			return "", 0, false
		}
		return string(c), p, true
	}
	return "", 0, false
}

func readableBinaryOpAfter(masked string, pos int) (string, int, bool) {
	p := pos
	for p < len(masked) && isWrapSpace(masked[p]) {
		p++
	}
	if p >= len(masked) {
		return "", 0, false
	}
	if p+1 < len(masked) {
		two := masked[p : p+2]
		switch two {
		case "==", "!=", "<=", ">=", "<<", ">>", "&&", "||":
			if p+2 < len(masked) && masked[p+2] == '=' && (two == "<<" || two == ">" || two == "&" || two == "|") {
				return "", 0, false
			}
			return two, p + 2, true
		case "+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", "->":
			return "", 0, false
		}
	}
	c := masked[p]
	switch c {
	case '+', '-', '*', '/', '%', '&', '|', '^', '<', '>':
		next := p + 1
		for next < len(masked) && isWrapSpace(masked[next]) {
			next++
		}
		if next < len(masked) && masked[next] == '=' {
			return "", 0, false
		}
		return string(c), p + 1, true
	}
	return "", 0, false
}

func readableNextOperandRange(masked string, pos int) (string, int, int, bool) {
	p := pos
	for p < len(masked) && isWrapSpace(masked[p]) {
		p++
	}
	if p >= len(masked) {
		return "", 0, 0, false
	}
	start := p
	end := readableOperandSpanForward(masked, p)
	if end <= start {
		return "", 0, 0, false
	}
	return strings.TrimSpace(masked[start:end]), start, end, true
}

func readablePrevOperandRange(masked string, pos int) (string, int, int, bool) {
	p := pos - 1
	for p >= 0 && isWrapSpace(masked[p]) {
		p--
	}
	if p < 0 {
		return "", 0, 0, false
	}
	end := p + 1
	start := readableOperandSpanBackward(masked, p)
	if start >= end {
		return "", 0, 0, false
	}
	return strings.TrimSpace(masked[start:end]), start, end, true
}

func readableOperandSpanForward(masked string, pos int) int {
	p := pos
	for p < len(masked) && isWrapSpace(masked[p]) {
		p++
	}
	if p >= len(masked) {
		return p
	}
	start := p
	if masked[p] == '(' {
		close := matchingParenMasked(masked, p)
		if close < 0 {
			return start
		}
		content := strings.TrimSpace(masked[p+1 : close])
		if looksCastTypeText(content) {
			q := close + 1
			for q < len(masked) && isWrapSpace(masked[q]) {
				q++
			}
			if q < len(masked) && masked[q] == '(' {
				if end, ok := parseMaskedAddress(masked, q); ok && end > q {
					return end
				}
			}
			if q < len(masked) && (isIdentByte(masked[q]) || masked[q] >= '0' && masked[q] <= '9') {
				end := readablePostfixEnd(masked, q)
				if end > q {
					return end
				}
			}
			return close + 1
		}
		return close + 1
	}
	if masked[p] >= '0' && masked[p] <= '9' {
		end := p
		for end < len(masked) && (isIdentByte(masked[end]) || masked[end] == '.' || masked[end] == '+') && !isWrapSpace(masked[end]) {
			if masked[end] == '+' && !(end > p && (masked[end-1] == 'e' || masked[end-1] == 'E')) {
				break
			}
			end++
		}
		return end
	}
	if isIdentByte(masked[p]) && !(masked[p] >= '0' && masked[p] <= '9') {
		return readablePostfixEnd(masked, p)
	}
	return start
}

func readablePostfixEnd(masked string, p int) int {
	end := p
	for end < len(masked) && isIdentByte(masked[end]) {
		end++
	}
	for end < len(masked) {
		switch masked[end] {
		case '(':
			close := matchingParenMasked(masked, end)
			if close <= end {
				return end
			}
			end = close + 1
		case '[':
			close := matchingBracket(masked, end)
			if close <= end {
				return end
			}
			end = close + 1
		case '.':
			end++
			for end < len(masked) && isIdentByte(masked[end]) {
				end++
			}
		case '-':
			if end+1 < len(masked) && masked[end+1] == '>' {
				end += 2
				for end < len(masked) && isIdentByte(masked[end]) {
					end++
				}
				continue
			}
			return end
		default:
			return end
		}
	}
	return end
}

func readableOperandSpanBackward(masked string, p int) int {
	end := p + 1
	depth := 0
	for p >= 0 {
		c := masked[p]
		if c == ')' || c == ']' {
			depth++
			p--
			continue
		}
		if c == '(' || c == '[' {
			if depth > 0 {
				depth--
				p--
				continue
			}
			break
		}
		if depth > 0 {
			p--
			continue
		}
		if isIdentByte(c) || c == '.' || c == '>' {
			p--
			continue
		}
		break
	}
	start := p + 1
	if start >= end {
		return end
	}
	return start
}

func readableLooseSiblingInfo(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, pos int, masked, sibling string) (renderedDeclInfo, bool) {
	s := strings.TrimSpace(sibling)
	if s == "" {
		return renderedDeclInfo{}, false
	}
	if info, ok := readableExprDeclInfo(e, scopes, returns, pos, s, 0); ok {
		return info, true
	}
	if info, ok := renderedPointerInfo(e, scopes, returns, pos, s); ok {
		return info, true
	}
	if strings.HasPrefix(s, "\"") {
		return renderedDeclInfo{pointer: true, pointerDepth: 1, typeTag: "char"}, true
	}
	if strings.HasPrefix(s, "&") {
		return renderedDeclInfo{pointer: true, pointerDepth: 1}, true
	}
	return renderedDeclInfo{}, false
}

func readableUnsigned64Sibling(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, masked string, pos int, sibling string) bool {
	s := strings.TrimSpace(sibling)
	if s == "" {
		return false
	}
	if literal, ok := readableIntegerLiteralToken(s); ok {
		lower := strings.ToLower(literal)
		return strings.HasSuffix(lower, "ull") || strings.HasSuffix(lower, "llu") || strings.HasSuffix(lower, "ul") || strings.HasSuffix(lower, "lu")
	}
	if readableScalarCastOfPointer(e, scopes, returns, pos, masked, s, 0) {
		return false
	}
	info, ok := readableLooseSiblingInfo(e, scopes, returns, pos, masked, s)
	return ok && info.integer && !info.pointer && info.bits == 64 && !info.signed
}

func readableUnsigned32Sibling(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, masked string, pos int, sibling string) bool {
	s := strings.TrimSpace(sibling)
	if s == "" {
		return false
	}
	if literal, ok := readableIntegerLiteralToken(s); ok {
		lower := strings.ToLower(literal)
		return strings.HasSuffix(lower, "u") && !strings.Contains(lower, "l")
	}
	if readableScalarCastOfPointer(e, scopes, returns, pos, masked, s, 0) {
		return false
	}
	info, ok := readableLooseSiblingInfo(e, scopes, returns, pos, masked, s)
	return ok && info.integer && !info.pointer && info.bits == 32 && !info.signed
}

func readableIntegerLiteralToken(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || s[0] < '0' || s[0] > '9' {
		return "", false
	}
	i := 0
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		i = 2
		for i < len(s) && isWrapHexDigit(s[i]) {
			i++
		}
	} else {
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
	}
	startSuffix := i
	for i < len(s) && (s[i] == 'u' || s[i] == 'U' || s[i] == 'l' || s[i] == 'L') {
		i++
	}
	if i == startSuffix {
		return "", false
	}
	if i != len(s) {
		return "", false
	}
	return s, true
}

func readableZeroLiteralSibling(sibling string) bool {
	s := strings.TrimSpace(sibling)
	if s == "" || s[0] != '0' {
		return false
	}
	if rest := s[1:]; rest == "" {
		return true
	}
	for i := 1; i < len(s); i++ {
		switch s[i] {
		case 'u', 'U', 'l', 'L', 'x', 'X', '0':
		default:
			return false
		}
	}
	return true
}

func readablePointerSibling(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, masked string, pos int, sibling string) bool {
	s := strings.TrimSpace(sibling)
	for depth := 0; depth < 12; depth++ {
		for strings.HasPrefix(s, "(") && matchingParen(s, 0) == len(s)-1 {
			inner := strings.TrimSpace(s[1 : len(s)-1])
			if inner == s || inner == "" {
				break
			}
			s = inner
		}
		if s == "" {
			return false
		}
		if s[0] == '(' {
			if close := simpleCastClose(s, 0, len(s)); close > 0 {
				content := strings.TrimSpace(s[1:close])
				info, rest, ok := consumeRenderedTypePrefix(content)
				if ok && strings.TrimSpace(rest) == "" {
					if info.pointer {
						return true
					}
					if info.integer && info.bits == 64 {
						s = strings.TrimSpace(s[close+1:])
						continue
					}
				}
			}
		}
		info, ok := readableLooseSiblingInfo(e, scopes, returns, pos, masked, s)
		return ok && info.pointer
	}
	return false
}

func readablePointerArithmeticCastContext(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, masked string, pos int, op string, siblingStart, siblingEnd, wrapStart, wrapEnd int, castInfo renderedDeclInfo, operandInfo renderedDeclInfo, sibling string, castOnLeft bool) bool {
	if castInfo.bits != int64(e.p.pointerSize)*8 || !operandInfo.pointer || operandInfo.pointerDepth != 1 {
		return false
	}
	if !castOnLeft && op == "-" {
		return false
	}
	if !(operandInfo.voidPointer || operandInfo.typeTag == "void" || operandInfo.typeTag == "uint8_t" || operandInfo.typeTag == "char" || operandInfo.typeTag == "") {
		return false
	}
	if !readableKnownIntegerText(e, scopes, returns, pos, masked, sibling) {
		return false
	}
	exprStart, exprEnd := wrapStart, wrapEnd
	if siblingStart < exprStart {
		exprStart = siblingStart
	}
	if siblingEnd > exprEnd {
		exprEnd = siblingEnd
	}
	// Expand grouping parentheses around the whole additive expression.
	for depth := 0; depth < 8; depth++ {
		j := exprStart - 1
		for j >= 0 && isWrapSpace(masked[j]) {
			j--
		}
		if j < 0 || masked[j] != '(' {
			break
		}
		close := matchingParenMasked(masked, j)
		if close < exprEnd {
			break
		}
		k := j + 1
		for k < exprStart && isWrapSpace(masked[k]) {
			k++
		}
		if k != exprStart {
			break
		}
		k = close - 1
		for k >= exprEnd && isWrapSpace(masked[k]) {
			k--
		}
		if k+1 != exprEnd {
			break
		}
		exprStart, exprEnd = j, close+1
	}
	p := exprStart - 1
	for p >= 0 && isWrapSpace(masked[p]) {
		p--
	}
	if p < 0 || masked[p] != ')' {
		return false
	}
	shift := p - exprStart
	_ = shift
	open := readableMatchingParenBackward(masked, p)
	if open < 0 {
		return false
	}
	info, rest, ok := consumeRenderedTypePrefix(strings.TrimSpace(masked[open+1 : p]))
	if !ok || strings.TrimSpace(rest) != "" || !info.pointer {
		return false
	}
	return true
}

func readableMatchingParenBackward(masked string, close int) int {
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

// readableScalarCastOfPointer reports whether expr is a scalar cast (possibly
// wrapped in grouping parentheses or another scalar cast) around a pointer
// value. Treating it as a plain integer sibling would let both sides of a
// binary expression lose their pointer-to-integer casts.
func readableScalarCastOfPointer(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, pos int, masked, expr string, depth int) bool {
	if depth > 6 {
		return false
	}
	s := strings.TrimSpace(expr)
	for strings.HasPrefix(s, "(") && matchingParen(s, 0) == len(s)-1 {
		inner := strings.TrimSpace(s[1 : len(s)-1])
		if inner == "" || inner == s {
			break
		}
		s = inner
	}
	if !strings.HasPrefix(s, "(") {
		return false
	}
	close := simpleCastClose(s, 0, len(s))
	if close <= 0 {
		return false
	}
	if _, ok := renderedCastScalarInfo(s[1:close]); !ok {
		return false
	}
	rest := strings.TrimSpace(s[close+1:])
	if strings.TrimSpace(rest) == "" {
		// String literals are masked to spaces in the scanned text.
		return true
	}
	trimmed := rest
	for strings.HasPrefix(trimmed, "(") && matchingParen(trimmed, 0) == len(trimmed)-1 {
		trimmed = strings.TrimSpace(trimmed[1 : len(trimmed)-1])
	}
	if strings.TrimSpace(trimmed) == "" {
		return true
	}
	if info, ok := readableLooseSiblingInfo(e, scopes, returns, pos, masked, rest); ok && info.pointer {
		return true
	}
	return readableScalarCastOfPointer(e, scopes, returns, pos, masked, rest, depth+1)
}

func readableKnownIntegerText(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, pos int, masked, expr string) bool {
	s := strings.TrimSpace(expr)
	if s == "" {
		return false
	}
	if _, ok := readableIntegerLiteralToken(s); ok {
		return true
	}
	if readableScalarCastOfPointer(e, scopes, returns, pos, masked, s, 0) {
		return false
	}
	if info, ok := readableLooseSiblingInfo(e, scopes, returns, pos, masked, s); ok && info.integer && !info.pointer {
		return true
	}
	return readableKnownIntegerExpr(e, scopes, returns, pos, s, 0)
}
