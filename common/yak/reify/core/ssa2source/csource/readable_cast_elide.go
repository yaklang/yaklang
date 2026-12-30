package csource

import "strings"

// maskedCastTypeStart reports whether the next non-whitespace byte can begin
// the type token inside a cast. Function calls and grouped expressions skip
// the expensive cast parser without changing any conservative behaviour.
func maskedCastTypeStart(masked string, pos, end int) bool {
	for pos < end && isWrapSpace(masked[pos]) {
		pos++
	}
	if pos >= end {
		return false
	}
	c := masked[pos]
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// collectReadableScalarCastElideEdits removes integer casts whose value is
// immediately converted back to an integer destination of the same or
// narrower width. In that position C's implicit conversion preserves the low
// bits exactly, so the explicit cast only adds noise.
func collectReadableScalarCastElideEdits(e *ssaEmitter, text string) []textEdit {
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
		if i > 0 && isIdentByte(masked[i-1]) {
			continue
		}
		if !maskedCastTypeStart(masked, i+1, len(masked)) {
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
		castInfo, ok := renderedCastScalarInfo(masked[i+1 : close])
		if !ok || castInfo.bits <= 0 || castInfo.typeTag == "bool" || castInfo.typeTag == "_Bool" {
			continue
		}
		q := close + 1
		for q < len(masked) && (masked[q] == ' ' || masked[q] == '\t' || masked[q] == '\n' || masked[q] == '\r') {
			q++
		}
		if q >= len(masked) {
			continue
		}
		end, inner := parseReadableCastOperand(masked, q)
		if end <= q {
			continue
		}
		expr := strings.TrimSpace(text[q:end])
		if strings.TrimSpace(inner) == "" {
			continue
		}
		if innerStart, innerClose, foundInner := readableWholeLeadingScalarCast(masked, q, end); foundInner {
			if innerInfo, ok := renderedCastScalarInfo(masked[innerStart+1 : innerClose]); ok && innerInfo.integer && !innerInfo.pointer {
				if castInfo.bits == innerInfo.bits && castInfo.signed == innerInfo.signed {
					edits = append(edits, textEdit{start: i, end: close + 1, text: ""})
					lastEnd = close + 1
					continue
				}
				if castInfo.bits > innerInfo.bits {
					innerDecl := innerInfo
					innerDecl.integer, innerDecl.pointer = true, false
					if readableCastContextRemovable(e, scopes, returns, masked, i, i, end, castInfo, innerDecl, true, true, false) {
						edits = append(edits, textEdit{start: i, end: close + 1, text: ""})
						lastEnd = close + 1
						continue
					}
					if dest, matched := readableCastDestinationMatcher(e, scopes, returns, masked, text, i, end); matched && dest.bits > 0 && dest.bits == castInfo.bits {
						edits = append(edits, textEdit{start: i, end: close + 1, text: ""})
						lastEnd = close + 1
						continue
					}
				}
			}
		}
		boolValued := readableBoolValuedExpr(expr, 0)
		operandInfo, hasOperandInfo := readableLooseSiblingInfo(e, scopes, returns, i, masked, expr)
		integerOperand := boolValued || readableKnownIntegerExpr(e, scopes, returns, i, expr, 0)
		pointerOperand := hasOperandInfo && operandInfo.pointer
		if !integerOperand && !pointerOperand {
			continue
		}
		repl := strings.TrimSpace(expr)
		if repl == "" {
			continue
		}
		if boolValued && !readableCastUnderSizeof(masked, i) {
			edits = append(edits, textEdit{start: i, end: end, text: repl})
			lastEnd = end
			continue
		}
		if integerOperand && hasOperandInfo && operandInfo.integer && !operandInfo.pointer &&
			operandInfo.bits == castInfo.bits && operandInfo.signed == castInfo.signed {
			edits = append(edits, textEdit{start: i, end: end, text: repl})
			lastEnd = end
			continue
		}
		if !(pointerOperand && castInfo.bits < int64(e.p.pointerSize)*8) && readableCastContextRemovable(e, scopes, returns, masked, i, i, end, castInfo, operandInfo, hasOperandInfo, integerOperand, pointerOperand) {
			edits = append(edits, textEdit{start: i, end: end, text: repl})
			lastEnd = end
			continue
		}
		if integerOperand {
			if dest, matched := readableCastDestinationMatcher(e, scopes, returns, masked, text, i, end); matched && dest.bits > 0 && castInfo.bits >= dest.bits {
				edits = append(edits, textEdit{start: i, end: end, text: repl})
				lastEnd = end
				continue
			}
		}
		// A narrower outer integer cast makes a wider inner cast redundant:
		// converting through the wider type cannot affect the low bits retained
		// by the outer cast.
		if innerStart, innerClose, ok := readableWholeLeadingScalarCast(masked, q, end); ok {
			innerInfo, ok := renderedCastScalarInfo(masked[innerStart+1 : innerClose])
			if ok && innerInfo.integer && !innerInfo.pointer && castInfo.bits <= innerInfo.bits && innerClose+1 < len(masked) {
				innerQ := innerClose + 1
				for innerQ < len(masked) && isWrapSpace(masked[innerQ]) {
					innerQ++
				}
				innerEnd, _ := parseReadableCastOperand(masked, innerQ)
				if innerEnd > innerQ {
					innerExpr := strings.TrimSpace(text[innerQ:innerEnd])
					innerOperandInteger := readableKnownIntegerExpr(e, scopes, returns, i, innerExpr, 0)
					innerOperandPointer := false
					if info, found := readableLooseSiblingInfo(e, scopes, returns, i, masked, innerExpr); found && info.pointer {
						innerOperandPointer = true
					}
					if (innerOperandInteger || innerOperandPointer) && !(innerOperandPointer && castInfo.bits < int64(e.p.pointerSize)*8) {
						edits = append(edits, textEdit{start: innerStart, end: innerClose + 1, text: ""})
						lastEnd = innerClose + 1
						continue
					}
				}
			}
		}
	}
	return edits
}

// readableWholeLeadingScalarCast reports a scalar cast that alone forms the
// operand span after stripping any parentheses around the whole expression.
func readableWholeLeadingScalarCast(masked string, start, end int) (int, int, bool) {
	for start < end && isWrapSpace(masked[start]) {
		start++
	}
	for end > start && isWrapSpace(masked[end-1]) {
		end--
	}
	for start < end && masked[start] == '(' && matchingParenMasked(masked, start) == end-1 {
		start++
		end--
		for start < end && isWrapSpace(masked[start]) {
			start++
		}
		for end > start && isWrapSpace(masked[end-1]) {
			end--
		}
	}
	if start >= end || masked[start] != '(' {
		return 0, 0, false
	}
	close := simpleCastClose(masked, start, end)
	if close <= start || close >= end {
		return 0, 0, false
	}
	if _, ok := renderedCastScalarInfo(masked[start+1 : close]); !ok {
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
	for operandEnd > q && isWrapSpace(masked[operandEnd-1]) {
		operandEnd--
	}
	if operandEnd != end {
		return 0, 0, false
	}
	return start, close, true
}

func renderedCastScalarInfo(raw string) (renderedDeclInfo, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return renderedDeclInfo{}, false
	}
	info, rest, ok := consumeRenderedTypePrefix(raw)
	if !ok || strings.TrimSpace(rest) != "" {
		return renderedDeclInfo{}, false
	}
	if !info.integer || info.pointer || info.v128 || info.floatBits > 0 {
		return renderedDeclInfo{}, false
	}
	if info.bits == 0 {
		info.bits = 32
	}
	return info, true
}

func renderedFieldIntegerInfo(field string) (renderedDeclInfo, bool) {
	if field == "" || !isCIdentifier(field) {
		return renderedDeclInfo{}, false
	}
	for _, item := range []struct {
		suffix string
		bits   int64
		signed bool
	}{
		{"_u8", 8, false}, {"_i8", 8, true},
		{"_u16", 16, false}, {"_i16", 16, true},
		{"_u32", 32, false}, {"_i32", 32, true},
		{"_u64", 64, false}, {"_i64", 64, true},
	} {
		if strings.HasSuffix(field, item.suffix) {
			return renderedDeclInfo{integer: true, bits: item.bits, signed: item.signed}, true
		}
	}
	return renderedDeclInfo{}, false
}

// readableCastDestinationMatcher returns the integer type of the destination
// when the cast result is converted directly to an assignment target or a
// function return value.
func readableCastDestinationMatcher(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, masked, text string, castStart, operandEnd int) (renderedDeclInfo, bool) {
	if info, ok := readableCastAssignmentDest(e, scopes, masked, castStart, operandEnd); ok {
		return info, true
	}
	if info, ok := readableCastReturnDest(e, scopes, masked, castStart, operandEnd); ok {
		return info, true
	}
	if info, ok := readableCastCallArgDest(e, masked, text, castStart, operandEnd); ok {
		return info, true
	}
	return renderedDeclInfo{}, false
}

func readableCastAssignmentDest(e *ssaEmitter, scopes []renderedDeclScope, masked string, castStart, operandEnd int) (renderedDeclInfo, bool) {
	j := castStart - 1
	for j >= 0 && isWrapSpace(masked[j]) {
		j--
	}
	outer := 0
	for j >= 0 && masked[j] == '(' {
		outer++
		j--
		for j >= 0 && isWrapSpace(masked[j]) {
			j--
		}
	}
	if j < 0 || masked[j] != '=' {
		return renderedDeclInfo{}, false
	}
	if j > 0 {
		switch masked[j-1] {
		case '=', '!', '<', '>', '+', '-', '*', '/', '%', '&', '|', '^':
			return renderedDeclInfo{}, false
		}
	}
	k := operandEnd
	for n := 0; n < outer; n++ {
		for k < len(masked) && isWrapSpace(masked[k]) {
			k++
		}
		if k >= len(masked) || masked[k] != ')' {
			return renderedDeclInfo{}, false
		}
		k++
	}
	// A parenthesized assignment statement adds closing parentheses after
	// the cast expression; the assignment conversion still applies first.
	for {
		for k < len(masked) && isWrapSpace(masked[k]) {
			k++
		}
		if k < len(masked) && masked[k] == ')' {
			k++
			continue
		}
		break
	}
	if k >= len(masked) || !strings.ContainsRune(";,)}\n", rune(masked[k])) {
		return renderedDeclInfo{}, false
	}
	lhsEnd := j
	for lhsEnd > 0 && isWrapSpace(masked[lhsEnd-1]) {
		lhsEnd--
	}
	start := lhsEnd
	depth := 0
	for start > 0 {
		c := masked[start-1]
		switch c {
		case ')', ']':
			depth++
		case '(', '[':
			if depth > 0 {
				depth--
			} else {
				goto done
			}
		default:
			if depth == 0 && (c == ';' || c == '{' || c == '}' || c == ',') {
				goto done
			}
		}
		start--
	}
done:
	for start < lhsEnd && isWrapSpace(masked[start]) {
		start++
	}
	if start >= lhsEnd {
		return renderedDeclInfo{}, false
	}
	if info, ok := readableLvalueDeclInfo(e, scopes, masked, masked[start:lhsEnd], castStart); ok {
		return info, true
	}
	// Declaration initializer: `TYPE name = cast;`
	tail := lhsEnd
	for tail > start && isIdentByte(masked[tail-1]) {
		tail--
	}
	if tail < lhsEnd {
		name := masked[tail:lhsEnd]
		if isCIdentifier(name) {
			if info, ok := lookupRenderedDecl(scopes, castStart, name, e.declNameTypes); ok && ((info.integer && !info.pointer) || info.pointer) {
				return info, true
			}
		}
	}
	return renderedDeclInfo{}, false
}

func renderedPointeeDeclInfo(ptr renderedDeclInfo) (renderedDeclInfo, bool) {
	if !ptr.pointer {
		return renderedDeclInfo{}, false
	}
	depth := ptr.pointerDepth
	if depth <= 0 {
		depth = 1
	}
	if depth > 1 {
		res := renderedDeclInfo{pointer: true, pointerDepth: depth - 1, typeTag: ptr.typeTag}
		res.voidPointer = res.pointerDepth == 1 && ptr.typeTag == "void"
		return res, true
	}
	if scalar, ok := renderedBaseScalar(ptr.typeTag); ok {
		scalar.typeTag = ptr.typeTag
		return scalar, true
	}
	return renderedDeclInfo{}, false
}

func readableMemberDeclInfo(e *ssaEmitter, base renderedDeclInfo, field string) (renderedDeclInfo, bool) {
	if field == "" {
		return renderedDeclInfo{}, false
	}
	if base.typeTag != "" && (base.pointer || strings.HasPrefix(base.typeTag, "struct ") || strings.HasPrefix(base.typeTag, "union ") || base.typeTag == "frame_data") {
		if info, ok := e.readableStructFieldType(base.typeTag, field); ok {
			if info.pointer && info.pointerDepth <= 0 {
				info.pointerDepth = 1
			}
			return info, true
		}
	}
	if info, ok := renderedFieldIntegerInfo(field); ok {
		return info, true
	}
	switch field {
	case "u64", "i64":
		return renderedDeclInfo{integer: true, bits: 64, signed: field == "i64"}, true
	case "u32", "i32":
		return renderedDeclInfo{integer: true, bits: 32, signed: field == "i32"}, true
	case "u16", "i16":
		return renderedDeclInfo{integer: true, bits: 16, signed: field == "i16"}, true
	case "u8", "i8", "ch":
		return renderedDeclInfo{integer: true, bits: 8, signed: field == "i8"}, true
	case "ptr":
		return renderedDeclInfo{pointer: true, pointerDepth: 1, voidPointer: true, typeTag: "void"}, true
	}
	if strings.HasSuffix(field, "_char_ptr") {
		return renderedDeclInfo{pointer: true, pointerDepth: 1, typeTag: "char"}, true
	}
	if strings.HasSuffix(field, "_u8_ptr") {
		return renderedDeclInfo{pointer: true, pointerDepth: 1, typeTag: "uint8_t"}, true
	}
	if strings.HasSuffix(field, "_ptr") {
		return renderedDeclInfo{pointer: true, pointerDepth: 1}, true
	}
	return renderedDeclInfo{}, false
}

func readableLvalueDeclInfo(e *ssaEmitter, scopes []renderedDeclScope, masked string, raw string, pos int) (renderedDeclInfo, bool) {
	s := strings.TrimSpace(raw)
	for strings.HasPrefix(s, "(") && matchingParen(s, 0) == len(s)-1 {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if s == "" {
		return renderedDeclInfo{}, false
	}
	if strings.HasPrefix(s, "*") {
		inner := strings.TrimSpace(s[1:])
		for strings.HasPrefix(inner, "(") && matchingParen(inner, 0) == len(inner)-1 {
			inner = strings.TrimSpace(inner[1 : len(inner)-1])
		}
		if strings.HasPrefix(inner, "(") {
			if close := simpleCastClose(inner, 0, len(inner)); close > 0 {
				if ptr, ok := consumeRenderedPointerCastType(inner[1:close]); ok {
					if result, ok := renderedPointeeDeclInfo(ptr); ok {
						return result, true
					}
				}
			}
		}
		if ident, ok := readableSimpleIdent(inner); ok {
			if info, found := lookupRenderedDecl(scopes, pos, ident, e.declNameTypes); found {
				if result, ok := renderedPointeeDeclInfo(info); ok {
					return result, true
				}
			}
		}
		return renderedDeclInfo{}, false
	}
	if strings.HasSuffix(s, "]") {
		// Find the matching '[' for the trailing subscript.
		depth := 0
		open := -1
		for i := len(s) - 1; i >= 0; i-- {
			switch s[i] {
			case ']':
				depth++
			case '[':
				depth--
				if depth == 0 {
					open = i
				}
			}
			if open >= 0 {
				break
			}
		}
		if open > 0 {
			base := strings.TrimSpace(s[:open])
			if base == "frame" {
				return renderedDeclInfo{integer: true, bits: 8}, true
			}
			if strings.HasPrefix(base, "frame_data.") {
				field := strings.TrimPrefix(base, "frame_data.")
				if info, ok := readableMemberDeclInfo(e, renderedDeclInfo{pointer: true, typeTag: "frame_data"}, field); ok {
					return info, true
				}
			}
			baseInfo, ok := readableExprDeclInfo(e, scopes, nil, pos, base, 0)
			if !ok {
				if ident, simple := readableSimpleIdent(base); simple {
					baseInfo, ok = lookupRenderedDecl(scopes, pos, ident, e.declNameTypes)
				}
			}
			if ok && baseInfo.pointer {
				if info, ok := renderedPointeeDeclInfo(baseInfo); ok {
					return info, true
				}
			}
		}
		return renderedDeclInfo{}, false
	}
	if idx := strings.LastIndex(s, "->"); idx > 0 {
		field := strings.TrimSpace(s[idx+2:])
		base := strings.TrimSpace(s[:idx])
		baseInfo, ok := readableExprDeclInfo(e, scopes, nil, pos, base, 0)
		if !ok {
			if ident, simple := readableSimpleIdent(base); simple {
				baseInfo, ok = lookupRenderedDecl(scopes, pos, ident, e.declNameTypes)
			}
		}
		if ok {
			if info, ok := readableMemberDeclInfo(e, baseInfo, field); ok {
				return info, true
			}
		}
		return readableMemberDeclInfo(e, renderedDeclInfo{}, field)
	}
	if idx := strings.LastIndexByte(s, '.'); idx > 0 {
		field := strings.TrimSpace(s[idx+1:])
		base := strings.TrimSpace(s[:idx])
		if base == "frame_data" {
			if info, ok := readableMemberDeclInfo(e, renderedDeclInfo{pointer: true, typeTag: "frame_data"}, field); ok {
				return info, true
			}
		}
		baseInfo, ok := readableExprDeclInfo(e, scopes, nil, pos, base, 0)
		if !ok {
			if ident, simple := readableSimpleIdent(base); simple {
				baseInfo, ok = lookupRenderedDecl(scopes, pos, ident, e.declNameTypes)
			}
		}
		if ok {
			// Dot base is a value, not a pointer.
			val := baseInfo
			val.pointer = false
			if info, ok := readableMemberDeclInfo(e, val, field); ok {
				return info, true
			}
		}
		if info, ok := readableMemberDeclInfo(e, renderedDeclInfo{}, field); ok {
			return info, true
		}
		_ = masked
	}
	if ident, ok := readableSimpleIdent(s); ok {
		if info, found := lookupRenderedDecl(scopes, pos, ident, e.declNameTypes); found {
			return info, true
		}
	}
	return renderedDeclInfo{}, false
}

func readableCastUnderSizeof(masked string, castStart int) bool {
	j := castStart - 1
	for j >= 0 && (masked[j] == ' ' || masked[j] == '\t') {
		j--
	}
	end := j + 1
	for j >= 0 && isIdentByte(masked[j]) {
		j--
	}
	return masked[j+1:end] == "sizeof"
}

func readableCastCallArgDest(e *ssaEmitter, masked, text string, castStart, operandEnd int) (renderedDeclInfo, bool) {
	info, ok := readableDirectCallArgParam(e, masked, text, castStart, operandEnd)
	if !ok {
		return renderedDeclInfo{}, false
	}
	if info.integer && !info.pointer && info.bits > 0 {
		return info, true
	}
	if info.pointer {
		return info, true
	}
	return renderedDeclInfo{}, false
}

func readableDirectCallArgParam(e *ssaEmitter, masked, text string, castStart, operandEnd int) (renderedDeclInfo, bool) {
	info, _, ok := readableDirectCallArgParamInfo(e, masked, text, castStart, operandEnd)
	return info, ok
}

func readableDirectCallArgParamInfo(e *ssaEmitter, masked, text string, castStart, operandEnd int) (renderedDeclInfo, bool, bool) {
	// Locate the nearest enclosing call whose argument list contains the
	// cast. Balanced values to the left are skipped; unmatched grouping opens
	// around the argument are transparent.
	p := castStart - 1
	callOpen := -1
	for p >= 0 {
		c := masked[p]
		if isWrapSpace(c) {
			p--
			continue
		}
		if c == ')' || c == ']' || c == '}' {
			depth := 0
			for p >= 0 {
				switch masked[p] {
				case ')', ']', '}':
					depth++
				case '(', '[', '{':
					depth--
				}
				p--
				if depth == 0 {
					break
				}
			}
			continue
		}
		if c == ';' {
			return renderedDeclInfo{}, false, false
		}
		if c == '(' {
			q := p - 1
			for q >= 0 && isWrapSpace(masked[q]) {
				q--
			}
			if q >= 0 && isIdentByte(masked[q]) {
				nameEnd := q + 1
				nameStart := nameEnd
				for nameStart > 0 && isIdentByte(masked[nameStart-1]) {
					nameStart--
				}
				word := masked[nameStart:nameEnd]
				switch word {
				case "if", "while", "for", "switch", "sizeof", "return", "do", "else", "_Generic", "_Alignof", "typeof", "__typeof__", "__attribute__":
					return renderedDeclInfo{}, false, false
				}
				callOpen = p
				break
			}
			if q >= 0 && (masked[q] == ')' || masked[q] == ']') {
				return renderedDeclInfo{}, false, false
			}
			// Grouping parenthesis around an argument subexpression.
			p--
			continue
		}
		p--
	}
	if callOpen < 0 {
		return renderedDeclInfo{}, false, false
	}
	// Split the call argument list at top-level commas and find the argument
	// containing castStart. The cast must occupy the whole argument after
	// stripping any parentheses that wrap the argument or the cast itself.
	argStart := callOpen + 1
	argEnd := -1
	argIndex := 0
	depth := 0
	for k := callOpen + 1; k < len(masked); k++ {
		switch masked[k] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth == 0 {
				if masked[k] == ')' {
					argEnd = k
				}
				goto argsDone
			}
			depth--
		case ',':
			if depth == 0 {
				if castStart < k {
					argEnd = k
					goto argsDone
				}
				argStart = k + 1
				argIndex++
			}
		}
	}
argsDone:
	if argEnd < 0 || castStart < argStart || castStart >= argEnd {
		return renderedDeclInfo{}, false, false
	}
	lo, hi := argStart, argEnd
	for lo < hi && isWrapSpace(masked[lo]) {
		lo++
	}
	for hi > lo && isWrapSpace(masked[hi-1]) {
		hi--
	}
	for lo < castStart && masked[lo] == '(' && matchingParenMasked(masked, lo) == hi-1 {
		lo++
		hi--
		for lo < hi && isWrapSpace(masked[lo]) {
			lo++
		}
		for hi > lo && isWrapSpace(masked[hi-1]) {
			hi--
		}
	}
	if lo != castStart || hi != operandEnd {
		return renderedDeclInfo{}, false, false
	}
	nameEnd := callOpen
	for nameEnd > 0 && isWrapSpace(masked[nameEnd-1]) {
		nameEnd--
	}
	nameStart := nameEnd
	for nameStart > 0 && isIdentByte(masked[nameStart-1]) {
		nameStart--
	}
	name := masked[nameStart:nameEnd]
	if !isCIdentifier(name) {
		return renderedDeclInfo{}, false, false
	}
	sigs := e.readableFunctionParamSignatures(text, masked)
	knownSig := false
	if sig, ok := sigs[name]; ok {
		knownSig = true
		if sig.oldStyle {
			return renderedDeclInfo{}, false, false
		}
		if sig.variadic && argIndex >= len(sig.params) {
			return renderedDeclInfo{}, false, false
		}
	}
	params, ok := readableCallParams(e, name, sigs)
	if !ok || argIndex >= len(params) {
		return renderedDeclInfo{}, false, false
	}
	info := params[argIndex]
	if (info.integer && !info.pointer) || info.pointer {
		return info, knownSig, true
	}
	return renderedDeclInfo{}, false, false
}

func readableBoolValuedExpr(expr string, depth int) bool {
	if depth > 8 {
		return false
	}
	s := strings.TrimSpace(expr)
	for strings.HasPrefix(s, "(") && matchingParen(s, 0) == len(s)-1 {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if s == "" {
		return false
	}
	if s[0] == '!' {
		return true
	}
	if s[0] == '(' {
		if close := simpleCastClose(s, 0, len(s)); close > 0 {
			if _, ok := renderedCastScalarInfo(s[1:close]); ok {
				rest := strings.TrimSpace(s[close+1:])
				if rest != "" {
					return readableBoolValuedExpr(rest, depth+1)
				}
			}
		}
	}
	if _, op, _, ok := readableTopLevelBinary(s); ok {
		switch op {
		case "==", "!=", "<", ">", "<=", ">=", "&&", "||":
			return true
		}
	}
	return false
}

func consumeRenderedPointerCastType(raw string) (renderedDeclInfo, bool) {
	info, rest, ok := consumeRenderedTypePrefix(strings.TrimSpace(raw))
	if !ok || strings.TrimSpace(rest) != "" || !info.pointer || info.typeTag == "" {
		return renderedDeclInfo{}, false
	}
	return info, true
}

// readableExprDeclInfo infers the C scalar/pointer shape of a rendered
// expression without requiring it to be pointer-like.
func readableExprDeclInfo(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, pos int, expr string, depth int) (renderedDeclInfo, bool) {
	if depth > 10 {
		return renderedDeclInfo{}, false
	}
	s := strings.TrimSpace(expr)
	for strings.HasPrefix(s, "(") && matchingParen(s, 0) == len(s)-1 {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if s == "" {
		return renderedDeclInfo{}, false
	}
	if s[0] == '(' {
		if close := simpleCastClose(s, 0, len(s)); close > 0 {
			if info, ok := renderedCastScalarInfo(s[1:close]); ok {
				rest := strings.TrimSpace(s[close+1:])
				if rest != "" {
					return info, true
				}
			}
			q := close + 1
			for q < len(s) && isWrapSpace(s[q]) {
				q++
			}
			opEnd, _ := parseReadableCastOperand(s, q)
			complete := opEnd > q && strings.TrimSpace(s[opEnd:]) == ""
			if info, rest, ok := consumeRenderedTypePrefix(strings.TrimSpace(s[1:close])); ok && strings.TrimSpace(rest) == "" && info.pointer && complete {
				return info, true
			}
		}
	}
	if strings.HasPrefix(s, "frame_data.") {
		rest := s[len("frame_data."):]
		fieldEnd := 0
		for fieldEnd < len(rest) && isIdentByte(rest[fieldEnd]) {
			fieldEnd++
		}
		field := rest[:fieldEnd]
		tail := strings.TrimSpace(rest[fieldEnd:])
		if tail != "" && tail[0] == '[' && matchingBracket(tail, 0) == len(tail)-1 {
			switch field {
			case "u64", "i64":
				return renderedDeclInfo{integer: true, bits: 64, signed: field == "i64"}, true
			case "u32", "i32":
				return renderedDeclInfo{integer: true, bits: 32, signed: field == "i32"}, true
			case "u16", "i16":
				return renderedDeclInfo{integer: true, bits: 16, signed: field == "i16"}, true
			case "u8", "i8":
				return renderedDeclInfo{integer: true, bits: 8, signed: field == "i8"}, true
			case "ptr":
				return renderedDeclInfo{pointer: true, pointerDepth: 1, voidPointer: true, typeTag: "void"}, true
			}
		}
	}
	if strings.HasPrefix(s, "frame[") && matchingBracket(s, len("frame")) == len(s)-1 {
		return renderedDeclInfo{integer: true, bits: 8}, true
	}
	if info, ok := readableFieldAccessDeclInfo(e, scopes, pos, s, 0); ok {
		return info, true
	}
	if idx := strings.LastIndex(s, "->"); idx >= 0 {
		fieldPart := s[idx+2:]
		fieldEnd := 0
		for fieldEnd < len(fieldPart) && isIdentByte(fieldPart[fieldEnd]) {
			fieldEnd++
		}
		field := fieldPart[:fieldEnd]
		tail := strings.TrimSpace(fieldPart[fieldEnd:])
		if tail == "" || (tail[0] == '[' && matchingBracket(tail, 0) == len(tail)-1) {
			if info, ok := renderedFieldIntegerInfo(field); ok {
				return info, true
			}
			if field == "ptr" {
				return renderedDeclInfo{pointer: true, pointerDepth: 1, voidPointer: true, typeTag: "void"}, true
			}
			if strings.HasSuffix(field, "_char_ptr") {
				return renderedDeclInfo{pointer: true, pointerDepth: 1, typeTag: "char"}, true
			}
			if strings.HasSuffix(field, "_u8_ptr") {
				return renderedDeclInfo{pointer: true, pointerDepth: 1, typeTag: "uint8_t"}, true
			}
			if strings.HasSuffix(field, "_ptr") {
				return renderedDeclInfo{pointer: true, pointerDepth: 1}, true
			}
		}
	}
	if idx := strings.LastIndexByte(s, '.'); idx >= 0 {
		fieldPart := s[idx+1:]
		fieldEnd := 0
		for fieldEnd < len(fieldPart) && isIdentByte(fieldPart[fieldEnd]) {
			fieldEnd++
		}
		field := fieldPart[:fieldEnd]
		tail := strings.TrimSpace(fieldPart[fieldEnd:])
		if tail == "" || (tail[0] == '[' && matchingBracket(tail, 0) == len(tail)-1) {
			if info, ok := renderedFieldIntegerInfo(field); ok {
				return info, true
			}
		}
	}
	if s[0] == '*' && !strings.HasPrefix(s, "**") {
		inner := strings.TrimSpace(s[1:])
		for strings.HasPrefix(inner, "(") && matchingParen(inner, 0) == len(inner)-1 {
			inner = strings.TrimSpace(inner[1 : len(inner)-1])
		}
		if strings.HasPrefix(inner, "(") {
			if close := simpleCastClose(inner, 0, len(inner)); close > 0 {
				if ptrInfo, ok := consumeRenderedPointerCastType(inner[1:close]); ok {
					if ptrInfo.pointerDepth > 1 {
						result := renderedDeclInfo{pointer: true, pointerDepth: ptrInfo.pointerDepth - 1, typeTag: ptrInfo.typeTag}
						result.voidPointer = result.pointerDepth == 1 && ptrInfo.typeTag == "void"
						return result, true
					}
					if scalar, ok := renderedBaseScalar(ptrInfo.typeTag); ok {
						return scalar, true
					}
				}
			}
		}
		if identEnd := leadingIdentifierEnd(inner); identEnd > 0 && strings.TrimSpace(inner[identEnd:]) == "" {
			if info, found := lookupRenderedDecl(scopes, pos, inner[:identEnd], e.declNameTypes); found && info.pointer {
				if info.pointerDepth > 1 {
					result := renderedDeclInfo{pointer: true, pointerDepth: info.pointerDepth - 1, typeTag: info.typeTag}
					result.voidPointer = result.pointerDepth == 1 && info.typeTag == "void"
					return result, true
				}
				if info.pointerDepth <= 1 {
					if scalar, ok := renderedBaseScalar(info.typeTag); ok {
						return scalar, true
					}
				}
			}
		}
		return renderedDeclInfo{}, false
	}
	if _, _, _, hasBinary := readableTopLevelBinary(s); !hasBinary && !strings.Contains(s, "->") && !strings.Contains(s, ".") {
		if info, ok := renderedPointerInfo(e, scopes, returns, pos, s); ok && !info.pointer &&
			(info.integer || info.v128 || info.floatBits > 0 || info.typeTag != "") {
			return info, true
		}
	}
	if isSimpleOperandToken(s) {
		if info, found := lookupRenderedDecl(scopes, pos, s, e.declNameTypes); found {
			return info, true
		}
	}
	if s[0] == '\'' {
		return renderedDeclInfo{integer: true, bits: 32, signed: true}, true
	}
	if s[0] == '"' {
		return renderedDeclInfo{pointer: true, pointerDepth: 1, typeTag: "char"}, true
	}
	if s[0] == '&' && !strings.HasPrefix(s, "&&") {
		return renderedDeclInfo{pointer: true, pointerDepth: 1}, true
	}
	if s[0] >= '0' && s[0] <= '9' {
		if info, ok := renderedIntegerLiteralInfo(s); ok {
			return info, true
		}
	}
	return renderedDeclInfo{}, false
}

func readableCastReturnDest(e *ssaEmitter, scopes []renderedDeclScope, masked string, castStart, operandEnd int) (renderedDeclInfo, bool) {
	j := castStart - 1
	for j >= 0 && (masked[j] == ' ' || masked[j] == '\t') {
		j--
	}
	outer := 0
	for j >= 0 && masked[j] == '(' {
		outer++
		j--
		for j >= 0 && (masked[j] == ' ' || masked[j] == '\t') {
			j--
		}
	}
	// Read the keyword preceding the cast.
	end := j + 1
	for j >= 0 && isIdentByte(masked[j]) {
		j--
	}
	word := masked[j+1 : end]
	if word != "return" {
		return renderedDeclInfo{}, false
	}
	k := operandEnd
	for n := 0; n < outer; n++ {
		for k < len(masked) && (masked[k] == ' ' || masked[k] == '\t') {
			k++
		}
		if k >= len(masked) || masked[k] != ')' {
			return renderedDeclInfo{}, false
		}
		k++
	}
	for k < len(masked) && (masked[k] == ' ' || masked[k] == '\t') {
		k++
	}
	if k >= len(masked) || masked[k] != ';' {
		return renderedDeclInfo{}, false
	}
	for si := range scopes {
		if castStart >= scopes[si].start && (scopes[si].end <= 0 || castStart < scopes[si].end) {
			info := scopes[si].returnInfo
			if (info.integer && !info.pointer) || info.pointer {
				return info, true
			}
			return renderedDeclInfo{}, false
		}
	}
	return renderedDeclInfo{}, false
}

func readableFieldAccessDeclInfo(e *ssaEmitter, scopes []renderedDeclScope, pos int, s string, depth int) (renderedDeclInfo, bool) {
	if depth > 5 {
		return renderedDeclInfo{}, false
	}
	idx := strings.LastIndex(s, "->")
	sepLen := 2
	if idx < 0 {
		idx = strings.LastIndexByte(s, '.')
		sepLen = 1
	}
	if idx <= 0 {
		return renderedDeclInfo{}, false
	}
	field := strings.TrimSpace(s[idx+sepLen:])
	if !isCIdentifier(field) {
		return renderedDeclInfo{}, false
	}
	base := strings.TrimSpace(s[:idx])
	baseInfo, ok := readableExprDeclInfo(e, scopes, nil, pos, base, depth+1)
	if !ok {
		if ident, simple := readableSimpleIdent(base); simple {
			baseInfo, ok = lookupRenderedDecl(scopes, pos, ident, e.declNameTypes)
		}
	}
	if !ok || !baseInfo.pointer || baseInfo.typeTag == "" {
		return renderedDeclInfo{}, false
	}
	info, ok := e.readableStructFieldType(baseInfo.typeTag, field)
	if !ok {
		return renderedDeclInfo{}, false
	}
	if info.pointer && info.pointerDepth <= 0 {
		info.pointerDepth = 1
	}
	return info, true
}

// readableKnownIntegerExpr classifies a rendered expression that C treats as
// an integer value. Unknown or pointer-bearing expressions return false.
func readableKnownIntegerExpr(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, pos int, expr string, depth int) bool {
	if depth > 14 {
		return false
	}
	s := strings.TrimSpace(expr)
	for strings.HasPrefix(s, "(") && matchingParen(s, 0) == len(s)-1 {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if s == "" {
		return false
	}
	if info, ok := readableExprDeclInfo(e, scopes, returns, pos, s, depth+1); ok &&
		info.integer && !info.pointer && !info.v128 && info.floatBits == 0 && info.bits > 0 {
		return true
	}
	if _, op, _, ok := readableTopLevelBinary(s); !ok || op != "&&" && op != "||" {
		if info, ok := renderedPointerInfo(e, scopes, returns, pos, s); ok && info.integer && !info.pointer && !info.v128 && info.floatBits == 0 && info.bits > 0 {
			return true
		}
	}
	if q, ok := readableTopLevelQuestion(s); ok {
		colon := readableTernaryColon(s, q+1)
		if colon <= q {
			return false
		}
		return readableKnownIntegerExpr(e, scopes, returns, pos, s[q+1:colon], depth+1) &&
			readableKnownIntegerExpr(e, scopes, returns, pos, s[colon+1:], depth+1)
	}
	if lhs, op, rhs, ok := readableTopLevelBinary(s); ok {
		switch op {
		case "==", "!=", "<", ">", "<=", ">=", "&&", "||":
			return true
		case "+", "-", "*", "/", "%", "&", "|", "^", "<<", ">>":
			return readableKnownIntegerExpr(e, scopes, returns, pos, lhs, depth+1) &&
				readableKnownIntegerExpr(e, scopes, returns, pos, rhs, depth+1)
		default:
			return false
		}
	}
	if s[0] == '!' {
		return true
	}
	if s[0] == '~' || s[0] == '-' || s[0] == '+' {
		return readableKnownIntegerExpr(e, scopes, returns, pos, s[1:], depth+1)
	}
	if s[0] == '&' || s[0] == '*' {
		return false
	}
	if s[0] == '"' || s[0] == '\'' {
		return s[0] == '\''
	}
	// Integer and character literals.
	if s[0] >= '0' && s[0] <= '9' {
		if integerLiteralText(s) {
			return true
		}
	}
	// Cast expression: a cast to an integer type has integer value.
	if s[0] == '(' {
		if close := simpleCastClose(s, 0, len(s)); close > 0 {
			if _, ok := renderedCastScalarInfo(s[1:close]); ok {
				if strings.TrimSpace(s[close+1:]) != "" {
					return true
				}
			}
		}
	}
	// Function call.
	if nameEnd := leadingIdentifierEnd(s); nameEnd > 0 {
		q := nameEnd
		for q < len(s) && (s[q] == ' ' || s[q] == '\t') {
			q++
		}
		if q < len(s) && s[q] == '(' && matchingParen(s, q) == len(s)-1 {
			if info, ok := renderedPointerInfo(e, scopes, returns, pos, s); ok && info.integer && !info.pointer {
				return true
			}
			return false
		}
	}
	// Member access whose field name carries its scalar type.
	if idx := strings.LastIndex(s, "->"); idx >= 0 {
		field := strings.TrimSpace(s[idx+2:])
		if _, ok := renderedFieldIntegerInfo(field); ok {
			return true
		}
		return false
	}
	if idx := strings.LastIndexByte(s, '.'); idx >= 0 {
		field := strings.TrimSpace(s[idx+1:])
		if _, ok := renderedFieldIntegerInfo(field); ok {
			return true
		}
		return false
	}
	if isSimpleOperandToken(s) {
		if s == "true" || s == "false" {
			return true
		}
		if info, found := lookupRenderedDecl(scopes, pos, s, e.declNameTypes); found {
			return info.integer && !info.pointer && !info.v128 && info.floatBits == 0
		}
		if strings.HasSuffix(s, "_ptr") || strings.HasSuffix(s, "_arr") || s == "frame" {
			return false
		}
	}
	return false
}

func leadingIdentifierEnd(s string) int {
	i := 0
	if i < len(s) && isIdentByte(s[i]) && !(s[i] >= '0' && s[i] <= '9') {
		i++
		for i < len(s) && isIdentByte(s[i]) {
			i++
		}
	}
	return i
}

func integerLiteralText(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	i := 0
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		i = 2
		start := i
		for i < len(s) && (isWrapHexDigit(s[i])) {
			i++
		}
		if i == start {
			return false
		}
	} else {
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == 0 {
			return false
		}
	}
	for i < len(s) {
		switch s[i] {
		case 'u', 'U', 'l', 'L':
			i++
		default:
			return false
		}
	}
	return true
}

func readableTopLevelQuestion(s string) (int, bool) {
	depth := 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			continue
		}
		switch c {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		case '?':
			if depth == 0 {
				return i, true
			}
		}
	}
	return 0, false
}

// readableTopLevelBinary finds a top-level binary operator and splits around
// it. Comparison/logical operators take precedence in the search so that
// expressions like `p == q` classify as integer.
func readableTopLevelBinary(s string) (string, string, string, bool) {
	type opHit struct {
		pos   int
		op    string
		prec  int
		right int
	}
	best := opHit{pos: -1, prec: 1000}
	depth := 0
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			continue
		}
		switch c {
		case '(', '[', '{':
			depth++
			continue
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth != 0 {
			continue
		}
		right := i + 1
		op := ""
		prec := 0
		switch c {
		case '|':
			if i+1 < len(s) && s[i+1] == '|' {
				op, prec, right = "||", 1, i+2
			} else {
				if readablePrefixUnaryContext(s, i) {
					continue
				}
				op, prec = "|", 3
			}
		case '&':
			if i+1 < len(s) && s[i+1] == '&' {
				op, prec, right = "&&", 2, i+2
			} else {
				if readablePrefixUnaryContext(s, i) {
					continue
				}
				op, prec = "&", 5
			}
		case '^':
			op, prec = "^", 4
		case '=':
			if i+1 < len(s) && s[i+1] == '=' {
				op, prec, right = "==", 6, i+2
			} else {
				return "", "", "", false
			}
		case '!':
			if i+1 < len(s) && s[i+1] == '=' {
				op, prec, right = "!=", 6, i+2
			}
		case '<':
			if i+1 < len(s) && s[i+1] == '<' {
				op, prec, right = "<<", 8, i+2
			} else if i+1 < len(s) && s[i+1] == '=' {
				op, prec, right = "<=", 7, i+2
			} else {
				op, prec = "<", 7
			}
		case '>':
			if i+1 < len(s) && s[i+1] == '>' {
				op, prec, right = ">>", 8, i+2
			} else if i+1 < len(s) && s[i+1] == '=' {
				op, prec, right = ">=", 7, i+2
			} else {
				op, prec = ">", 7
			}
		case '+':
			if i+1 < len(s) && (s[i+1] == '+' || s[i+1] == '=') {
				return "", "", "", false
			}
			if readablePrefixUnaryContext(s, i) {
				continue
			}
			op, prec = "+", 9
		case '-':
			if i+1 < len(s) && s[i+1] == '>' {
				i++
				continue
			}
			if i+1 < len(s) && (s[i+1] == '-' || s[i+1] == '=') {
				return "", "", "", false
			}
			if readablePrefixUnaryContext(s, i) {
				continue
			}
			op, prec = "-", 9
		case '*':
			if readablePrefixUnaryContext(s, i) {
				continue
			}
			op, prec = "*", 10
		case '/':
			if i+1 < len(s) && (s[i+1] == '/' || s[i+1] == '*') {
				return "", "", "", false
			}
			if i+1 < len(s) && s[i+1] == '=' {
				return "", "", "", false
			}
			op, prec = "/", 10
		case '%':
			if i+1 < len(s) && s[i+1] == '=' {
				return "", "", "", false
			}
			op, prec = "%", 10
		}
		if op == "" {
			continue
		}
		if prec < best.prec || (prec == best.prec && i > best.pos) {
			best = opHit{pos: i, op: op, prec: prec, right: right}
		}
		i = right - 1
	}
	if best.pos < 0 {
		return "", "", "", false
	}
	lhs := strings.TrimSpace(s[:best.pos])
	rhs := strings.TrimSpace(s[best.right:])
	if lhs == "" || rhs == "" {
		return "", "", "", false
	}
	return lhs, best.op, rhs, true
}

func readablePrefixUnaryContext(s string, i int) bool {
	j := i - 1
	for j >= 0 && (s[j] == ' ' || s[j] == '\t') {
		j--
	}
	if j < 0 {
		return true
	}
	switch s[j] {
	case '(', '[', ',', '?', ':', '=', '!', '+', '-', '*', '/', '%', '&', '|', '^', '~', '<', '>':
		return true
	}
	return false
}

// buildMaskedParenTable computes matching parentheses for masked source in one
// linear stack pass. Entry [open] is the matching close index (or -1).
func buildMaskedParenTable(masked string) []int {
	match := make([]int, len(masked))
	for i := range match {
		match[i] = -1
	}
	stack := make([]int, 0, 64)
	for i := 0; i < len(masked); i++ {
		switch masked[i] {
		case '(':
			stack = append(stack, i)
		case ')':
			if n := len(stack); n > 0 {
				open := stack[n-1]
				stack = stack[:n-1]
				match[open] = i
			}
		}
	}
	return match
}

// collectReadableParenCleanupEdits strips redundant parenthesis layers around
// simple values, call arguments, conditions, return expressions, and cast
// operands. Only parenthesis characters are removed, so expression values and
// evaluation order are unchanged.
func collectReadableParenCleanupEdits(e *ssaEmitter, text string) []textEdit {
	masked := cleanupCodeMasked(text, e)
	if len(masked) != len(text) {
		return nil
	}
	preproc := readableParenPreprocMask(masked)
	parenMatch := buildMaskedParenTable(masked)
	protect := make([]bool, len(text))
	for i := 0; i < len(masked); i++ {
		if masked[i] != '(' || preproc[i] {
			continue
		}
		close := parenMatch[i]
		if close <= i || close >= len(masked) {
			continue
		}
		// Keep parentheses around string/character literals: masked text is
		// all spaces inside, and downstream passes identify literals by the
		// enclosing group.
		if strings.TrimSpace(masked[i+1:close]) == "" && strings.TrimSpace(text[i+1:close]) != "" {
			protect[i] = true
			protect[close] = true
		}
	}
	readableParenProtectKeywordGroups(masked, preproc, parenMatch, protect)
	marked := make([]bool, len(text))
	mark := func(pos int) {
		if pos >= 0 && pos < len(marked) && !preproc[pos] && !protect[pos] && (masked[pos] == '(' || masked[pos] == ')') {
			marked[pos] = true
		}
	}
	// Collapse repeated enclosing groups: ((expr)) -> (expr).
	for i := 0; i < len(masked); i++ {
		if masked[i] != '(' || preproc[i] {
			continue
		}
		close := parenMatch[i]
		if close <= i {
			continue
		}
		if readableParenIsCallOrControl(masked, i) {
			continue
		}
		j := readableParenSkipSpace(masked, i+1)
		if j >= close || masked[j] != '(' {
			continue
		}
		innerClose := parenMatch[j]
		if innerClose <= j {
			continue
		}
		if readableParenSkipSpace(masked, innerClose+1) == close {
			mark(i)
			mark(close)
		}
	}
	// Scan keywords and calls.
	for i := 0; i < len(masked); i++ {
		if masked[i] != '(' || preproc[i] {
			continue
		}
		close := parenMatch[i]
		if close <= i {
			continue
		}
		prev := i - 1
		for prev >= 0 && (masked[prev] == ' ' || masked[prev] == '\t' || masked[prev] == '\n' || masked[prev] == '\r') {
			prev--
		}
		word := ""
		if prev >= 0 && isIdentByte(masked[prev]) {
			start := prev
			for start > 0 && isIdentByte(masked[start-1]) {
				start--
			}
			word = masked[start : prev+1]
		}
		if word == "if" || word == "while" || word == "switch" {
			readableParenCleanCondition(masked, preproc, parenMatch, i+1, close, mark, text)
			continue
		}
		if word == "for" || word == "return" || word == "sizeof" || word == "_Alignof" ||
			word == "alignof" || word == "typeof" || word == "__typeof__" ||
			word == "__builtin_offsetof" || word == "defined" ||
			word == "__attribute__" || word == "__attribute" ||
			word == "__declspec" || word == "_Alignas" || word == "alignas" {
			continue
		}
		// Call argument list (including calls through a function pointer).
		if word != "" || (prev >= 0 && (masked[prev] == ')' || masked[prev] == ']')) {
			readableParenCleanCallArgs(masked, preproc, parenMatch, i+1, close, mark)
		}
	}
	// Return expressions wrapped as a whole.
	for i := 0; i+6 <= len(masked); i++ {
		if !cleanupKeywordAt(masked, i, "return") {
			continue
		}
		start := readableParenSkipSpace(masked, i+6)
		if start >= len(masked) || masked[start] != '(' || preproc[start] {
			continue
		}
		close := parenMatch[start]
		if close <= start {
			continue
		}
		after := readableParenSkipSpace(masked, close+1)
		if after >= len(masked) || masked[after] != ';' {
			continue
		}
		readableParenMarkWholeLayers(masked, preproc, parenMatch, start, close+1, mark)
	}
	// Cast operands: (T)(simple) -> (T)simple.
	for i := 0; i < len(masked); i++ {
		if masked[i] != '(' || preproc[i] {
			continue
		}
		if i > 0 && isIdentByte(masked[i-1]) {
			continue
		}
		close := simpleCastClose(masked, i, len(masked))
		if close <= i {
			continue
		}
		content := strings.TrimSpace(masked[i+1 : close])
		if !readableParenLooksLikeCastType(content) {
			continue
		}
		q := readableParenSkipSpace(masked, close+1)
		if q >= len(masked) || masked[q] != '(' || preproc[q] {
			continue
		}
		qclose := parenMatch[q]
		if qclose <= q {
			continue
		}
		inner := strings.TrimSpace(text[q+1 : qclose])
		if !readableBareSimpleExpr(inner) || readableParenLooksLikeCastType(inner) {
			continue
		}
		next := readableParenSkipSpace(masked, qclose+1)
		if next < len(masked) && masked[next] == '(' {
			continue
		}
		mark(q)
		mark(qclose)
	}
	// Unwrap LHS dereference assignments: (*(T *)addr) = value;
	for i := 0; i < len(masked); i++ {
		if masked[i] != '(' || preproc[i] || !readableParenAtStatementStart(masked, i) {
			continue
		}
		close := parenMatch[i]
		if close <= i {
			continue
		}
		after := readableParenSkipSpace(masked, close+1)
		if after >= len(masked) || masked[after] != '=' || after+1 < len(masked) && masked[after+1] == '=' {
			continue
		}
		first := readableParenSkipSpace(masked, i+1)
		if first >= close || masked[first] != '*' {
			continue
		}
		paren, bracket, brace := 0, 0, 0
		topLevelBad := false
		for k := first + 1; k < close; k++ {
			switch masked[k] {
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
			case '{':
				brace++
			case '}':
				if brace > 0 {
					brace--
				}
			default:
				if paren == 0 && bracket == 0 && brace == 0 && (masked[k] == ',' || masked[k] == ';' || masked[k] == '=') {
					topLevelBad = true
				}
			}
			if topLevelBad {
				break
			}
		}
		if !topLevelBad {
			mark(i)
			mark(close)
		}
	}
	// Unwrap whole-expression assignment RHS parentheses: v = (expr);
	for i := 0; i < len(masked); i++ {
		if masked[i] != '=' || i+1 < len(masked) && masked[i+1] == '=' {
			continue
		}
		prev := i - 1
		for prev >= 0 && (masked[prev] == ' ' || masked[prev] == '\t' || masked[prev] == '\n' || masked[prev] == '\r') {
			prev--
		}
		if prev >= 0 && strings.ContainsRune("=!<>+-*/%&|^", rune(masked[prev])) {
			continue
		}
		start := readableParenSkipSpace(masked, i+1)
		if start >= len(masked) || masked[start] != '(' || preproc[start] {
			continue
		}
		close := parenMatch[start]
		if close <= start {
			continue
		}
		after := readableParenSkipSpace(masked, close+1)
		if after >= len(masked) || masked[after] != ';' {
			continue
		}
		readableParenMarkWholeLayers(masked, preproc, parenMatch, start, close+1, mark)
	}
	// Unwrap redundant (ident) groups inside expressions, including frame
	// offsets: ((frame) - 0x20) -> (frame - 0x20).
	for i := 0; i < len(masked); i++ {
		if masked[i] != '(' || preproc[i] || readableParenIsCallOrControl(masked, i) {
			continue
		}
		close := parenMatch[i]
		if close <= i {
			continue
		}
		inner := strings.TrimSpace(text[i+1 : close])
		if !isCIdentifier(inner) || readableParenLooksLikeCastType(inner) {
			continue
		}
		next := readableParenSkipSpace(masked, close+1)
		if next < len(masked) && masked[next] == '(' {
			continue
		}
		if readableParenSizeofLikeBefore(masked, i) {
			continue
		}
		mark(i)
		mark(close)
	}
	// Unwrap redundant parentheses around a complete cast expression.
	for i := 0; i < len(masked); i++ {
		if masked[i] != '(' || preproc[i] || readableParenIsCallOrControl(masked, i) {
			continue
		}
		close := parenMatch[i]
		if close <= i {
			continue
		}
		castStart := readableParenSkipSpace(masked, i+1)
		if castStart >= close || masked[castStart] != '(' {
			continue
		}
		castClose := simpleCastClose(masked, castStart, close)
		if castClose <= castStart || castClose >= close {
			continue
		}
		if !readableParenLooksLikeCastType(masked[castStart+1 : castClose]) {
			continue
		}
		operandStart := readableParenSkipSpace(masked, castClose+1)
		if operandStart >= close {
			continue
		}
		operandEnd, _ := parseReadableCastOperand(masked, operandStart)
		if operandEnd <= operandStart || readableParenSkipSpace(masked, operandEnd) != close {
			continue
		}
		prev := i - 1
		for prev >= 0 && (masked[prev] == ' ' || masked[prev] == '\t' || masked[prev] == '\n' || masked[prev] == '\r') {
			prev--
		}
		if prev < 0 || !strings.ContainsRune("(,=?:<>!&|^+-", rune(masked[prev])) {
			continue
		}
		if masked[prev] == '>' && prev > 0 && masked[prev-1] == '-' {
			continue
		}
		next := readableParenSkipSpace(masked, close+1)
		if next >= len(masked) || !strings.ContainsRune("),;?:<>=!&|^+-", rune(masked[next])) {
			continue
		}
		if masked[next] == '+' && next+1 < len(masked) && masked[next+1] == '+' {
			continue
		}
		if masked[next] == '-' && next+1 < len(masked) && (masked[next+1] == '-' || masked[next+1] == '>') {
			continue
		}
		if masked[prev] == '(' && (masked[next] == '+' || masked[next] == '-') {
			castInfo, rest, ok := consumeRenderedTypePrefix(strings.TrimSpace(masked[castStart+1 : castClose]))
			if ok && strings.TrimSpace(rest) == "" && castInfo.pointer {
				continue
			}
		}
		// An immediately enclosing non-call group around this cast layer is
		// already removed by the repeated-group collapse; removing both
		// layers in one pass would leave a bare cast before postfix syntax.
		if masked[prev] == '(' {
			outerClose := parenMatch[prev]
			if outerClose > close && readableParenSkipSpace(masked, prev+1) == i && readableParenSkipSpace(masked, close+1) == outerClose && !readableParenIsCallOrControl(masked, prev) {
				continue
			}
		}
		mark(i)
		mark(close)
	}
	var edits []textEdit
	for i, ok := range marked {
		if ok {
			edits = append(edits, textEdit{start: i, end: i + 1, text: ""})
		}
	}
	return edits
}

func readableParenProtectKeywordGroups(masked string, preproc []bool, parenMatch []int, protect []bool) {
	for i := 0; i < len(masked); i++ {
		if preproc[i] || !isIdentByte(masked[i]) || i > 0 && isIdentByte(masked[i-1]) {
			continue
		}
		j := i
		for j < len(masked) && isIdentByte(masked[j]) {
			j++
		}
		word := masked[i:j]
		switch word {
		case "__attribute__", "__attribute", "__declspec", "_Alignas", "alignas", "typeof", "__typeof__", "defined":
			open := readableParenSkipSpace(masked, j)
			if open >= len(masked) || masked[open] != '(' {
				continue
			}
			close := parenMatch[open]
			if close <= open {
				continue
			}
			for k := open; k <= close && k < len(protect); k++ {
				protect[k] = true
			}
		}
	}
}

func readableParenAtStatementStart(masked string, pos int) bool {
	for i := pos - 1; i >= 0; i-- {
		switch masked[i] {
		case ' ', '\t', '\n', '\r':
			continue
		case ';', '{', '}':
			return true
		default:
			return false
		}
	}
	return true
}

func readableParenSizeofLikeBefore(masked string, pos int) bool {
	j := pos - 1
	for j >= 0 && (masked[j] == ' ' || masked[j] == '\t' || masked[j] == '\n' || masked[j] == '\r') {
		j--
	}
	if j < 0 || !isIdentByte(masked[j]) {
		return false
	}
	start := j
	for start > 0 && isIdentByte(masked[start-1]) {
		start--
	}
	switch masked[start : j+1] {
	case "sizeof", "_Alignof", "alignof", "typeof", "__typeof__":
		return true
	}
	return false
}

func readableParenIsCallOrControl(masked string, i int) bool {
	prev := i - 1
	for prev >= 0 && (masked[prev] == ' ' || masked[prev] == '\t' || masked[prev] == '\n' || masked[prev] == '\r') {
		prev--
	}
	if prev < 0 {
		return false
	}
	if masked[prev] == ')' || masked[prev] == ']' {
		return true
	}
	if !isIdentByte(masked[prev]) {
		return false
	}
	start := prev
	for start > 0 && isIdentByte(masked[start-1]) {
		start--
	}
	word := masked[start : prev+1]
	switch word {
	case "if", "while", "for", "switch", "sizeof", "_Alignof", "alignof",
		"typeof", "__typeof__", "__builtin_offsetof", "defined":
		return true
	case "return":
		return false
	}
	return true
}

func readableParenPreprocMask(masked string) []bool {
	skip := make([]bool, len(masked))
	lineStart := 0
	for lineStart < len(masked) {
		lineEnd := len(masked)
		if nl := strings.IndexByte(masked[lineStart:], '\n'); nl >= 0 {
			lineEnd = lineStart + nl
		}
		p := lineStart
		for p < lineEnd && (masked[p] == ' ' || masked[p] == '\t') {
			p++
		}
		if p < lineEnd && masked[p] == '#' {
			for k := lineStart; k < lineEnd; k++ {
				skip[k] = true
			}
		}
		lineStart = lineEnd + 1
	}
	return skip
}

func readableParenSkipSpace(masked string, pos int) int {
	for pos < len(masked) && (masked[pos] == ' ' || masked[pos] == '\t' || masked[pos] == '\n' || masked[pos] == '\r') {
		pos++
	}
	return pos
}

func readableParenTrimRange(masked string, start, end int) (int, int) {
	for start < end && (masked[start] == ' ' || masked[start] == '\t' || masked[start] == '\n' || masked[start] == '\r') {
		start++
	}
	for end > start && (masked[end-1] == ' ' || masked[end-1] == '\t' || masked[end-1] == '\n' || masked[end-1] == '\r') {
		end--
	}
	return start, end
}

func readableParenUnwrapSafe(inner string) bool {
	s := strings.TrimSpace(inner)
	if s == "" {
		return false
	}
	paren, bracket, brace := 0, 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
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
		case '{':
			brace++
		case '}':
			if brace > 0 {
				brace--
			}
		case ',', ';':
			if paren == 0 && bracket == 0 && brace == 0 {
				return false
			}
		}
	}
	return true
}

func readableBareSimpleExpr(s string) bool {
	v := strings.TrimSpace(s)
	if v == "" {
		return false
	}
	if _, ok := readableIntegerLiteralToken(v); ok {
		return true
	}
	if strings.HasPrefix(v, "\"") {
		return true
	}
	if (strings.HasPrefix(v, "-") || strings.HasPrefix(v, "+")) && len(v) > 1 {
		return readableBareSimpleExpr(v[1:])
	}
	if !isIdentByte(v[0]) || (v[0] >= '0' && v[0] <= '9') {
		return false
	}
	for i := 1; i < len(v); i++ {
		if !isIdentByte(v[i]) {
			return false
		}
	}
	return true
}

func readableParenSimpleExpr(s string) bool {
	v := strings.TrimSpace(s)
	if v == "" {
		return false
	}
	if readableNativeSimpleAddress(v) {
		return true
	}
	if _, ok := readableIntegerLiteralToken(v); ok {
		return true
	}
	if strings.HasPrefix(v, "\"") {
		return true
	}
	if (strings.HasPrefix(v, "-") || strings.HasPrefix(v, "+")) && len(v) > 1 {
		return readableParenSimpleExpr(v[1:])
	}
	return false
}

func readableParenLooksLikeCastType(content string) bool {
	content = strings.TrimSpace(content)
	if content == "" {
		return false
	}
	if _, ok := renderedCastScalarInfo(content); ok {
		return true
	}
	info, rest, ok := consumeRenderedTypePrefix(content)
	if !ok || strings.TrimSpace(rest) != "" {
		return false
	}
	return info.pointer || info.integer || info.v128 || info.floatBits > 0
}

func readableParenMarkWholeLayers(masked string, preproc []bool, parenMatch []int, start, end int, mark func(int)) {
	for {
		start, end = readableParenTrimRange(masked, start, end)
		if end-start < 2 || masked[start] != '(' || masked[end-1] != ')' {
			return
		}
		close := parenMatch[start]
		if close != end-1 || preproc[start] || preproc[close] {
			return
		}
		if readableParenLooksLikeCastType(strings.TrimSpace(masked[start+1 : close])) {
			return
		}
		if !readableParenUnwrapSafe(masked[start+1 : close]) {
			return
		}
		mark(start)
		mark(close)
		start++
		end--
	}
}

func readableParenCleanCallArgs(masked string, preproc []bool, parenMatch []int, start, end int, mark func(int)) {
	argStart := start
	paren, bracket, brace := 0, 0, 0
	for i := start; i <= end; i++ {
		atEnd := i == end
		if !atEnd {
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
			case '{':
				brace++
			case '}':
				if brace > 0 {
					brace--
				}
			}
		}
		if atEnd || (masked[i] == ',' && paren == 0 && bracket == 0 && brace == 0) {
			readableParenMarkWholeLayers(masked, preproc, parenMatch, argStart, i, mark)
			argStart = i + 1
		}
	}
}

func readableParenCleanCondition(masked string, preproc []bool, parenMatch []int, start, end int, mark func(int), text string) {
	for i := start; i < end; i++ {
		if masked[i] != '(' || preproc[i] {
			continue
		}
		close := parenMatch[i]
		if close <= i || close >= end {
			continue
		}
		prev := i - 1
		for prev >= start && (masked[prev] == ' ' || masked[prev] == '\t' || masked[prev] == '\n' || masked[prev] == '\r') {
			prev--
		}
		if prev >= start && isIdentByte(masked[prev]) {
			continue
		}
		if readableParenIsCallOrControl(masked, i) {
			continue
		}
		inner := strings.TrimSpace(text[i+1 : close])
		if !readableBareSimpleExpr(inner) || readableParenLooksLikeCastType(inner) {
			continue
		}
		next := readableParenSkipSpace(masked, close+1)
		if next < end && masked[next] == '(' {
			continue
		}
		mark(i)
		mark(close)
	}
}
