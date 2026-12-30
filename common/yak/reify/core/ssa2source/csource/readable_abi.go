package csource

import (
	"strings"
)

// collectReadableABIHelperEdits replaces pointer/integer conversion casts with
// small static inline helpers. The helpers perform the bit-preserving
// conversion with memcpy, so the generated C avoids the implementation-defined
// pointer/integer cast diagnostics while keeping the exact register value.
func collectReadableABIHelperEdits(e *ssaEmitter, text string) []textEdit {
	if e == nil || !e.readableC || e.p == nil || e.isBigEndian() {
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
	if fallback := readableABIFallbackDecls(masked); len(fallback) > 0 {
		clone := *e
		merged := make(map[string]*CType, len(e.declNameTypes)+len(fallback))
		for name, typ := range e.declNameTypes {
			merged[name] = typ
		}
		for name, info := range fallback {
			if _, exists := merged[name]; !exists {
				merged[name] = readableABICTypeFromInfo(info)
			}
		}
		clone.declNameTypes = merged
		e = &clone
	}
	returns := e.readableFunctionReturns(text, masked)
	var edits []textEdit
	for _, scope := range scopes {
		for i := scope.start; i < scope.end; i++ {
			if masked[i] != '(' {
				continue
			}
			close := simpleCastClose(masked, i, scope.end)
			if close <= i {
				continue
			}
			rawType := strings.TrimSpace(masked[i+1 : close])
			q := close + 1
			for q < scope.end && (masked[q] == ' ' || masked[q] == '\t' || masked[q] == '\n' || masked[q] == '\r') {
				q++
			}
			if q >= scope.end {
				continue
			}
			end, inner := parseReadableCastOperand(masked, q)
			if end <= q || strings.TrimSpace(inner) == "" {
				continue
			}
			expr := strings.TrimSpace(text[q:end])
			if expr == "" || readableABIExprIsCastType(expr) {
				if expr != "" && readableABIExprIsCastType(expr) {
					newEnd := end
					for strings.TrimSpace(text[q:newEnd]) != "" && readableABIExprIsCastType(strings.TrimSpace(text[q:newEnd])) {
						p := newEnd
						for p < scope.end && isWrapSpace(masked[p]) {
							p++
						}
						if p >= scope.end {
							break
						}
						nextEnd, nextInner := parseReadableCastOperand(masked, p)
						if nextEnd <= p || strings.TrimSpace(nextInner) == "" {
							break
						}
						newEnd = nextEnd
					}
					if newEnd > end {
						end = newEnd
						expr = strings.TrimSpace(text[q:end])
					}
				}
				if expr == "" || readableABIExprIsCastType(expr) {
					continue
				}
			}
			if castInfo, ok := renderedCastScalarInfo(rawType); ok && castInfo.integer && !castInfo.pointer && castInfo.bits > 0 {
				if castInfo.bits < 64 {
					if ptrInner, ok := readableABIStripUintptrPointerOperand(e, scopes, returns, masked, q, expr); ok {
						if helper := readablePtrToIntHelper(castInfo.bits, castInfo.signed); helper != "" {
							arg := readableABIPointerHelperArg(e, scopes, returns, masked, q, ptrInner)
							edits = append(edits, textEdit{start: i, end: end, text: helper + "(" + arg + ")"})
							i = end - 1
							continue
						}
					}
				}
				if readableABIPointerExpr(e, scopes, returns, masked, q, expr) {
					helper := readablePtrToIntHelper(castInfo.bits, castInfo.signed)
					if helper != "" {
						convert := false
						if castInfo.bits == 64 {
							if castInfo.signed {
								convert = true
							} else if e.p.bits == 64 || strings.TrimSpace(expr) == "frame" || strings.ContainsAny(expr, "+-") || readableABIPointerCompareAfter(masked, end) {
								convert = true
							}
						}
						if convert {
							spelling := readableCastOperandSpelling(expr)
							target := "uint64_t"
							if castInfo.signed {
								target = "int64_t"
							} else if e.p.bits == 64 {
								target = "uintptr_t"
							}
							edits = append(edits, textEdit{start: i, end: end, text: "(" + target + ")" + spelling})
						} else {
							arg := readableABIPointerHelperArg(e, scopes, returns, masked, q, expr)
							edits = append(edits, textEdit{start: i, end: end, text: helper + "(" + arg + ")"})
						}
						i = end - 1
						continue
					}
				}
			}
			if rawType == "void *" && !readableABIPointerExpr(e, scopes, returns, masked, q, expr) && !readableNullPointerText(expr) {
				if zeroStart, zeroEnd, ok := readableABICommaZero(text, q, end); ok {
					edits = append(edits, textEdit{start: i, end: q, text: ""})
					edits = append(edits, textEdit{start: zeroStart, end: zeroEnd, text: "(void *)0"})
					i = end - 1
					continue
				}
				if e.p.bits != 64 {
					if frameExpr, ok := readableABI32BitFrameOffset(expr); ok {
						edits = append(edits, textEdit{start: i, end: end, text: "(void *)(" + frameExpr + ")"})
						i = end - 1
						continue
					}
					if inner, ok := readableABI32BitUintptrPointer(e, scopes, returns, masked, q, expr); ok {
						edits = append(edits, textEdit{start: i, end: end, text: "(void *)" + inner})
						i = end - 1
						continue
					}
				}
				if inner, ok := readableABIWideVoidOperand(e, scopes, returns, masked, q, expr); ok {
					edits = append(edits, textEdit{start: i, end: end, text: "(void *)" + readableCastOperandSpelling(inner)})
					i = end - 1
					continue
				}
				if readableABIIntegerExpr(e, scopes, returns, masked, q, expr) {
					if readableABIExprHasNarrowPointerCast(e, scopes, returns, masked, q, expr) {
						continue
					}
					trimmed := strings.TrimSpace(expr)
					if e.p.bits == 64 {
						spelling := readableCastOperandSpelling(expr)
						bits, _, known := readableABIIntegerWidth(e, scopes, returns, masked, q, expr)
						if known && bits >= 64 {
							if rest, ok := strings.CutPrefix(spelling, "(uintptr_t)"); ok && strings.TrimSpace(rest) != "" {
								if innerBits, _, innerKnown := readableABIIntegerWidth(e, scopes, returns, masked, q, strings.TrimSpace(rest)); innerKnown && innerBits >= 64 {
									spelling = strings.TrimSpace(rest)
								}
							}
							edits = append(edits, textEdit{start: i, end: end, text: "(void *)" + spelling})
						} else {
							edits = append(edits, textEdit{start: i, end: end, text: "(void *)(uint64_t)" + spelling})
						}
					} else if strings.HasPrefix(trimmed, "reify_ptr_to_u64(") && strings.ContainsAny(trimmed, "+-") {
						edits = append(edits, textEdit{start: i, end: end, text: "(void *)" + readableCastOperandSpelling(expr)})
					} else {
						edits = append(edits, textEdit{start: i, end: end, text: "reify_u64_to_ptr(" + expr + ")"})
					}
					i = end - 1
					continue
				}
			}
		}
	}
	return edits
}

func readableABIFallbackDecls(masked string) map[string]renderedDeclInfo {
	decls := make(map[string]renderedDeclInfo, 1024)
	var pending strings.Builder
	active := false
	for off := 0; off < len(masked); {
		end := len(masked)
		if nl := strings.IndexByte(masked[off:], '\n'); nl >= 0 {
			end = off + nl
		}
		trimmed := strings.TrimSpace(masked[off:end])
		off = end + 1
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "//") ||
			strings.HasPrefix(trimmed, "/*") || (!active && strings.HasPrefix(trimmed, "*")) {
			continue
		}
		if !active {
			if strings.HasPrefix(trimmed, "static ") || strings.ContainsAny(trimmed, "{}") || !looksLikeRenderedDeclStart(trimmed) {
				continue
			}
			pending.Reset()
			pending.WriteString(trimmed)
			active = true
		} else {
			pending.WriteByte(' ')
			pending.WriteString(trimmed)
		}
		if pending.Len() > 64*1024 {
			pending.Reset()
			active = false
			continue
		}
		if !strings.Contains(trimmed, ";") {
			continue
		}
		for active {
			s := pending.String()
			semi := topLevelSemicolonIndex(s)
			if semi < 0 {
				break
			}
			stmt := strings.TrimSpace(s[:semi+1])
			fresh := parseRenderedDeclarations(make(map[string]renderedDeclInfo, 8), stmt)
			for name, info := range fresh {
				if _, exists := decls[name]; !exists {
					decls[name] = info
				}
			}
			rest := strings.TrimSpace(s[semi+1:])
			pending.Reset()
			if rest == "" || strings.ContainsAny(rest, "{}") || !looksLikeRenderedDeclStart(rest) {
				active = false
				break
			}
			pending.WriteString(rest)
		}
	}
	return decls
}

func readableABICTypeFromInfo(info renderedDeclInfo) *CType {
	var base *CType
	switch {
	case info.v128:
		base = &CType{Kind: TypeVec128, Size: 16}
	case info.floatBits == 64:
		base = &CType{Kind: TypeFloat, Bits: 64}
	case info.floatBits == 32:
		base = &CType{Kind: TypeFloat, Bits: 32}
	case info.voidBase:
		base = &CType{Kind: TypeVoid}
	case info.integer:
		kind := TypeUInt
		if info.signed {
			kind = TypeInt
		}
		base = &CType{Kind: kind, Bits: info.bits, Signed: info.signed}
	case strings.HasPrefix(info.typeTag, "struct "):
		base = &CType{Kind: TypeStruct, Name: strings.TrimPrefix(info.typeTag, "struct ")}
	case strings.HasPrefix(info.typeTag, "union "):
		base = &CType{Kind: TypeStruct, Name: strings.TrimPrefix(info.typeTag, "union "), Union: true}
	default:
		base = &CType{Kind: TypeVoid}
	}
	if info.pointer {
		depth := info.pointerDepth
		if depth <= 0 {
			depth = 1
		}
		for i := 0; i < depth; i++ {
			base = &CType{Kind: TypePointer, Elem: base, Size: 8}
		}
	}
	return base
}

func readableABIPointerCompareAfter(masked string, pos int) bool {
	for pos < len(masked) && (masked[pos] == ' ' || masked[pos] == '\t' || masked[pos] == '\n' || masked[pos] == '\r') {
		pos++
	}
	if pos >= len(masked) {
		return false
	}
	rest := masked[pos:]
	return strings.HasPrefix(rest, "==") || strings.HasPrefix(rest, "!=") || strings.HasPrefix(rest, "<=") || strings.HasPrefix(rest, ">=") || strings.HasPrefix(rest, "<") || strings.HasPrefix(rest, ">")
}

func readableABIExprIsCastType(expr string) bool {
	s := strings.TrimSpace(expr)
	if len(s) < 2 || s[0] != '(' || matchingParen(s, 0) != len(s)-1 {
		return false
	}
	return readableParenLooksLikeCastType(strings.TrimSpace(s[1 : len(s)-1]))
}

func readableCastOperandSpelling(expr string) string {
	s := strings.TrimSpace(expr)
	if s == "" {
		return s
	}
	for len(s) >= 2 && s[0] == '(' && matchingParen(s, 0) == len(s)-1 {
		inner := strings.TrimSpace(s[1 : len(s)-1])
		if inner == "" || inner == s {
			break
		}
		s = inner
	}
	if readableParenSimpleExpr(s) {
		return s
	}
	if close := simpleCastClose(s, 0, len(s)); close > 0 && readableParenLooksLikeCastType(strings.TrimSpace(s[1:close])) {
		rest := strings.TrimSpace(s[close+1:])
		for len(rest) >= 2 && rest[0] == '(' && matchingParen(rest, 0) == len(rest)-1 {
			inner := strings.TrimSpace(rest[1 : len(rest)-1])
			if inner == "" || inner == rest {
				break
			}
			rest = inner
		}
		if rest != "" && readableParenSimpleExpr(rest) {
			return s
		}
	}
	return "(" + s + ")"
}

func readableABIWideVoidOperand(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, masked string, pos int, expr string) (string, bool) {
	s := readableABIStripOuterParens(expr)
	if len(s) < 2 || s[0] != '(' {
		return "", false
	}
	close := simpleCastClose(s, 0, len(s))
	if close <= 0 || close >= len(s) {
		return "", false
	}
	rawType := strings.TrimSpace(s[1:close])
	if rawType != "uint64_t" && rawType != "uintptr_t" {
		return "", false
	}
	q := close + 1
	for q < len(s) && isWrapSpace(s[q]) {
		q++
	}
	if q >= len(s) {
		return "", false
	}
	opEnd, _ := parseReadableCastOperand(s, q)
	if opEnd <= q {
		return "", false
	}
	for opEnd < len(s) {
		switch s[opEnd] {
		case '(':
			close := matchingParen(s, opEnd)
			if close <= opEnd {
				return "", false
			}
			opEnd = close + 1
		case '[':
			close := matchingBracket(s, opEnd)
			if close <= opEnd {
				return "", false
			}
			opEnd = close + 1
		case '.':
			opEnd++
			for opEnd < len(s) && isIdentByte(s[opEnd]) {
				opEnd++
			}
		case '-':
			if opEnd+1 >= len(s) || s[opEnd+1] != '>' {
				goto done
			}
			opEnd += 2
			for opEnd < len(s) && isIdentByte(s[opEnd]) {
				opEnd++
			}
		default:
			goto done
		}
	}
done:
	if strings.TrimSpace(s[opEnd:]) != "" {
		return "", false
	}
	inner := strings.TrimSpace(s[q:opEnd])
	if inner == "" {
		return "", false
	}
	inner = readableABIStripOuterParens(inner)
	if readableABIPointerExpr(e, scopes, returns, masked, pos, inner) {
		return inner, true
	}
	if bits, _, known := readableABIIntegerWidth(e, scopes, returns, masked, pos, inner); known && bits >= 64 {
		return inner, true
	}
	return "", false
}

func readableABIStripUintptrPointerOperand(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, masked string, pos int, expr string) (string, bool) {
	s := readableABIStripOuterParens(expr)
	if len(s) < 2 || s[0] != '(' {
		return "", false
	}
	close := simpleCastClose(s, 0, len(s))
	if close <= 0 || close >= len(s) {
		return "", false
	}
	if strings.TrimSpace(s[1:close]) != "uintptr_t" {
		return "", false
	}
	inner := readableABIStripOuterParens(s[close+1:])
	if inner == "" || inner == s {
		return "", false
	}
	if !readableABIPointerExpr(e, scopes, returns, masked, pos, inner) {
		return "", false
	}
	if !readableABISimplePointerOperand(inner) {
		return "", false
	}
	return inner, true
}

func readableABISimplePointerOperand(expr string) bool {
	s := strings.TrimSpace(expr)
	if s == "" {
		return false
	}
	if s[0] == '"' || s[0] == '\'' {
		quote := s[0]
		i := 1
		for i < len(s) {
			if s[i] == '\\' {
				i += 2
				continue
			}
			if s[i] == quote {
				return strings.TrimSpace(s[i+1:]) == ""
			}
			i++
		}
		return false
	}
	depthParen, depthBracket := 0, 0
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
		case '(':
			depthParen++
		case ')':
			if depthParen > 0 {
				depthParen--
			}
		case '[':
			depthBracket++
		case ']':
			if depthBracket > 0 {
				depthBracket--
			}
		case '&':
			if i == 0 && depthParen == 0 && depthBracket == 0 {
				continue
			}
			if depthParen == 0 && depthBracket == 0 {
				return false
			}
		case '>':
			if i > 0 && s[i-1] == '-' {
				continue
			}
			if depthParen == 0 && depthBracket == 0 {
				return false
			}
		case '|', '^', '=', '!', '<', ',', ';', '?', ':', '*', '/', '%', '~':
			if depthParen == 0 && depthBracket == 0 {
				return false
			}
		}
	}
	return true
}

func readableABIPointerHelperArg(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, masked string, pos int, expr string) string {
	s := readableABIStripOuterParens(expr)
	for n := 0; n < 8; n++ {
		if len(s) < 2 || s[0] != '(' {
			break
		}
		close := simpleCastClose(s, 0, len(s))
		if close <= 0 || close >= len(s) {
			break
		}
		rawType := strings.TrimSpace(s[1:close])
		if rawType != "uintptr_t" && rawType != "uint64_t" {
			break
		}
		inner := readableABIStripOuterParens(s[close+1:])
		if inner == "" || inner == s || !readableABIPointerExpr(e, scopes, returns, masked, pos, inner) {
			break
		}
		s = inner
	}
	if readableABIPointerExpr(e, scopes, returns, masked, pos, s) {
		return s
	}
	return expr
}

func readableABIStripOuterParens(s string) string {
	s = strings.TrimSpace(s)
	for len(s) >= 2 && s[0] == '(' && matchingParen(s, 0) == len(s)-1 {
		inner := strings.TrimSpace(s[1 : len(s)-1])
		if inner == "" || inner == s {
			break
		}
		s = inner
	}
	return s
}

func readableABI32BitFrameOffset(expr string) (string, bool) {
	s := readableABIStripOuterParens(expr)
	rest := ""
	switch {
	case strings.HasPrefix(s, "((uint64_t)frame)"):
		rest = s[len("((uint64_t)frame)"):]
	case strings.HasPrefix(s, "(uint64_t)frame"):
		rest = s[len("(uint64_t)frame"):]
	default:
		return "", false
	}
	rest = strings.TrimSpace(rest)
	if rest == "" || (rest[0] != '+' && rest[0] != '-') {
		return "", false
	}
	offset := strings.TrimSpace(rest[1:])
	if offset == "" || strings.ContainsAny(offset, ";,\n") {
		return "", false
	}
	return "frame " + string(rest[0]) + " " + offset, true
}

func readableABI32BitUintptrPointer(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, masked string, pos int, expr string) (string, bool) {
	s := readableABIStripOuterParens(expr)
	if len(s) < 2 || s[0] != '(' {
		return "", false
	}
	close := simpleCastClose(s, 0, len(s))
	if close <= 0 || strings.TrimSpace(s[1:close]) != "uintptr_t" {
		return "", false
	}
	inner := strings.TrimSpace(s[close+1:])
	if inner == "" {
		return "", false
	}
	if readableABIPointerExpr(e, scopes, returns, masked, pos, inner) {
		return readableCastOperandSpelling(inner), true
	}
	if frameExpr, ok := readableABI32BitFrameOffset(inner); ok {
		return "(" + frameExpr + ")", true
	}
	return "", false
}

func readableABIExprHasNarrowPointerCast(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, masked string, pos int, expr string) bool {
	for i := 0; i < len(expr); i++ {
		if expr[i] != '(' {
			continue
		}
		close := simpleCastClose(expr, i, len(expr))
		if close <= i {
			continue
		}
		info, ok := renderedCastScalarInfo(expr[i+1 : close])
		if !ok || !info.integer || info.pointer || info.bits <= 0 || info.bits >= 64 {
			continue
		}
		q := close + 1
		for q < len(expr) && isWrapSpace(expr[q]) {
			q++
		}
		if q >= len(expr) {
			continue
		}
		end, _ := parseReadableCastOperand(expr, q)
		if end <= q {
			continue
		}
		operand := strings.TrimSpace(expr[q:end])
		if operand != "" && readableABIPointerExpr(e, scopes, returns, masked, pos+i, operand) {
			return true
		}
	}
	return false
}

func readableABICommaZero(text string, q, end int) (int, int, bool) {
	if q < 0 || end > len(text) || q >= end {
		return 0, 0, false
	}
	expr := text[q:end]
	s, e := 0, len(expr)
	for s < e && isWrapSpace(expr[s]) {
		s++
	}
	for e > s && isWrapSpace(expr[e-1]) {
		e--
	}
	for s < e && expr[s] == '(' && matchingParen(expr, s) == e-1 {
		s++
		e--
		for s < e && isWrapSpace(expr[s]) {
			s++
		}
		for e > s && isWrapSpace(expr[e-1]) {
			e--
		}
	}
	paren, bracket, brace := 0, 0, 0
	lastComma := -1
	for i := s; i < e; i++ {
		switch expr[i] {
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
		case ',':
			if paren == 0 && bracket == 0 && brace == 0 {
				lastComma = i
			}
		}
	}
	if lastComma < 0 || strings.TrimSpace(expr[lastComma+1:e]) != "0" {
		return 0, 0, false
	}
	z := lastComma + 1
	for z < e && isWrapSpace(expr[z]) {
		z++
	}
	if z >= e || expr[z] != '0' {
		return 0, 0, false
	}
	return q + z, q + z + 1, true
}

func readableABIPointerTypePointee(typeText string) (int64, bool, bool) {
	s := strings.TrimSpace(typeText)
	if s == "" {
		return 0, false, false
	}
	for {
		changed := false
		for _, q := range []string{"const ", "volatile ", "restrict ", "const", "volatile", "restrict"} {
			if strings.HasPrefix(s, q) && (len(s) == len(q) || isWrapSpace(s[len(q)])) {
				s = strings.TrimSpace(s[len(q):])
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	stars := 0
	for {
		s = strings.TrimSpace(s)
		if strings.HasSuffix(s, "*") {
			stars++
			s = strings.TrimSpace(s[:len(s)-1])
			continue
		}
		changed := false
		for _, q := range []string{"const", "volatile", "restrict"} {
			if strings.HasSuffix(s, q) && (len(s) == len(q) || isWrapSpace(s[len(s)-len(q)-1])) {
				s = strings.TrimSpace(s[:len(s)-len(q)])
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	if stars == 0 {
		return 0, false, false
	}
	switch s {
	case "__reify_u8":
		return 8, false, true
	case "__reify_u16":
		return 16, false, true
	case "__reify_u32":
		return 32, false, true
	case "__reify_u64":
		return 64, false, true
	}
	info, ok := renderedBaseScalar(s)
	if !ok || !info.integer || info.bits <= 0 {
		return 0, false, false
	}
	return info.bits, info.signed, true
}

func readableABIDerefLoadWidth(expr string) (int64, bool, bool) {
	s := strings.TrimSpace(expr)
	if len(s) < 2 || s[0] != '*' {
		return 0, false, false
	}
	inner := strings.TrimSpace(s[1:])
	for len(inner) >= 2 && inner[0] == '(' && matchingParen(inner, 0) == len(inner)-1 {
		inner = strings.TrimSpace(inner[1 : len(inner)-1])
	}
	if len(inner) < 2 || inner[0] != '(' {
		return 0, false, false
	}
	close := matchingParen(inner, 0)
	if close <= 0 || strings.TrimSpace(inner[close+1:]) == "" {
		return 0, false, false
	}
	return readableABIPointerTypePointee(inner[1:close])
}

func readableABIIntegerWidth(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, masked string, pos int, expr string) (int64, bool, bool) {
	return readableABIIntegerWidthDepth(e, scopes, returns, masked, pos, expr, 0)
}

func readableABIIntegerWidthDepth(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, masked string, pos int, expr string, depth int) (int64, bool, bool) {
	if depth > 8 {
		return 0, false, false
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
		return 0, false, false
	}
	if bits, signed, ok := readableABIDerefLoadWidth(s); ok {
		return bits, signed, true
	}
	if lit, ok := renderedIntegerLiteralInfo(s); ok && lit.integer {
		return lit.bits, lit.signed, lit.bits > 0
	}
	if strings.HasPrefix(s, "reify_ptr_to_") || strings.HasPrefix(s, "reify_u64_to_ptr") {
		return 64, false, true
	}
	if isCIdentifier(s) {
		if info, ok := readableLooseSiblingInfo(e, scopes, returns, pos, masked, s); ok && info.integer && !info.pointer && info.bits > 0 {
			return info.bits, info.signed, true
		}
		return 0, false, false
	}
	if s[0] == '(' {
		if close := simpleCastClose(s, 0, len(s)); close > 0 {
			if info, ok := renderedCastScalarInfo(strings.TrimSpace(s[1:close])); ok && info.integer && !info.pointer && info.bits > 0 {
				return info.bits, info.signed, true
			}
		}
	}
	if q := readableTopLevelTernary(s); q >= 0 {
		colon := readableTernaryColon(s, q+1)
		if colon > q {
			lb, _, lok := readableABIIntegerWidthDepth(e, scopes, returns, masked, pos, strings.TrimSpace(s[q+1:colon]), depth+1)
			rb, _, rok := readableABIIntegerWidthDepth(e, scopes, returns, masked, pos, strings.TrimSpace(s[colon+1:]), depth+1)
			if lok && rok && lb >= 64 && rb >= 64 {
				if lb >= rb {
					return lb, false, true
				}
				return rb, false, true
			}
		}
	}
	nameEnd := 0
	for nameEnd < len(s) && isIdentByte(s[nameEnd]) {
		nameEnd++
	}
	if nameEnd > 0 && nameEnd < len(s) && s[nameEnd] == '(' {
		if close := matchingParen(s, nameEnd); close == len(s)-1 {
			if info, ok := returns[s[:nameEnd]]; ok && info.integer && !info.pointer && info.bits > 0 {
				return info.bits, info.signed, true
			}
		}
	}
	if info, ok := readableLooseSiblingInfo(e, scopes, returns, pos, masked, s); ok && info.integer && !info.pointer && info.bits > 0 {
		return info.bits, info.signed, true
	}
	// Common binary operators keep the wider operand width in generated code.
	depthParen, depthBracket := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depthParen++
		case ')':
			if depthParen > 0 {
				depthParen--
			}
		case '[':
			depthBracket++
		case ']':
			if depthBracket > 0 {
				depthBracket--
			}
		}
		if depthParen != 0 || depthBracket != 0 || i == 0 || i+1 >= len(s) {
			continue
		}
		if (s[i] == '<' || s[i] == '>') && s[i+1] == s[i] {
			if !strings.ContainsRune("+-|^&*/%<>=", rune(s[i-1])) && i+2 < len(s) {
				left := strings.TrimSpace(s[:i])
				right := strings.TrimSpace(s[i+2:])
				if left != "" && right != "" {
					lb, _, lok := readableABIIntegerWidthDepth(e, scopes, returns, masked, pos, left, depth+1)
					rb, _, rok := readableABIIntegerWidthDepth(e, scopes, returns, masked, pos, right, depth+1)
					if lok && rok && lb > 0 && rb > 0 {
						if lb >= rb {
							return lb, false, true
						}
						return rb, false, true
					}
				}
			}
			i++
			continue
		}
		switch s[i] {
		case '+', '-', '|', '^', '&', '*', '/', '%', '<', '>':
			if s[i-1] == '-' && s[i] == '>' {
				continue
			}
			if s[i-1] == '<' && s[i] == '<' || s[i-1] == '>' && s[i] == '>' {
				continue
			}
			if strings.ContainsRune("+-|^&*/%<>", rune(s[i-1])) {
				continue
			}
			left := strings.TrimSpace(s[:i])
			right := strings.TrimSpace(s[i+1:])
			if left == "" || right == "" {
				continue
			}
			lb, _, lok := readableABIIntegerWidthDepth(e, scopes, returns, masked, pos, left, depth+1)
			rb, _, rok := readableABIIntegerWidthDepth(e, scopes, returns, masked, pos, right, depth+1)
			if lok && rok && lb > 0 && rb > 0 {
				if lb >= rb {
					return lb, false, true
				}
				return rb, false, true
			}
		}
	}
	return 0, false, false
}

func readablePtrToIntHelper(bits int64, signed bool) string {
	if signed {
		switch bits {
		case 8:
			return "reify_ptr_to_i8"
		case 16:
			return "reify_ptr_to_i16"
		case 32:
			return "reify_ptr_to_i32"
		case 64:
			return "reify_ptr_to_i64"
		}
		return ""
	}
	switch bits {
	case 8:
		return "reify_ptr_to_u8"
	case 16:
		return "reify_ptr_to_u16"
	case 32:
		return "reify_ptr_to_u32"
	case 64:
		return "reify_ptr_to_u64"
	}
	return ""
}

func readableABIPointerExpr(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, masked string, pos int, expr string) bool {
	return readableABIStrictPointerExpr(e, scopes, returns, pos, expr, 0)
}

func readableABIStrictPointerExpr(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, pos int, expr string, depth int) bool {
	if depth > 8 {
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
	if s == "" {
		return false
	}
	if q := readableTopLevelTernary(s); q >= 0 {
		colon := readableTernaryColon(s, q+1)
		if colon > q {
			left := strings.TrimSpace(s[q+1 : colon])
			right := strings.TrimSpace(s[colon+1:])
			lp := readableABIStrictPointerExpr(e, scopes, returns, pos, left, depth+1)
			rp := readableABIStrictPointerExpr(e, scopes, returns, pos, right, depth+1)
			return lp && rp
		}
	}
	if op := readableTopLevelAddSubIndex(s); op > 0 {
		left := strings.TrimSpace(s[:op])
		right := strings.TrimSpace(s[op+1:])
		lp := readableABIStrictPointerExpr(e, scopes, returns, pos, left, depth+1)
		rp := readableABIStrictPointerExpr(e, scopes, returns, pos, right, depth+1)
		if s[op] == '+' {
			return lp != rp
		}
		return lp && !rp
	}
	if strings.HasPrefix(s, "&") && !strings.HasPrefix(s, "&&") {
		return true
	}
	if strings.HasPrefix(s, "\"") {
		return true
	}
	if strings.HasPrefix(s, "*") {
		inner := strings.TrimSpace(s[1:])
		for strings.HasPrefix(inner, "(") && matchingParen(inner, 0) == len(inner)-1 {
			inner = strings.TrimSpace(inner[1 : len(inner)-1])
		}
		if strings.HasPrefix(inner, "(") {
			if close := matchingParen(inner, 0); close > 0 {
				raw := strings.TrimSpace(inner[1:close])
				if info, rest, ok := consumeRenderedTypePrefix(raw); ok && strings.TrimSpace(rest) == "" && info.pointer && (strings.Count(raw, "*") >= 2 || strings.Contains(raw, "__reify_alias_ptr")) {
					return true
				}
				// A pointer cast immediately after the dereference, such as
				// *((void **)(expr)), also yields a pointer.
				if info, rest, ok := consumeRenderedTypePrefix(raw); ok && info.pointer && strings.Count(raw, "*") >= 2 && strings.TrimSpace(rest) == "" {
					return true
				}
			}
		}
		return false
	}
	// A postfix subscript or member chain determines the result type. For
	// generated frame and struct fields, pointer fields are named _ptr while
	// array elements and frame bytes are integers.
	// Find the first top-level postfix suffix after a primary expression.
	if suffix := readableABIFirstPostfix(s); suffix >= 0 {
		if s[suffix] == '[' {
			return strings.HasPrefix(s, "frame_data.ptr[")
		}
		field := strings.TrimSpace(s[suffix:])
		if strings.HasPrefix(field, "->") {
			field = field[2:]
		} else if strings.HasPrefix(field, ".") {
			field = field[1:]
		}
		if field == "ptr" || field == "ptr[]" {
			return true
		}
		if e.p.pointerSize == 8 && strings.HasSuffix(field, "_ptr") && !strings.ContainsAny(field, ".[(") {
			return true
		}
		return false
	}
	if strings.HasPrefix(s, "(") {
		close := matchingParen(s, 0)
		if close > 0 {
			content := strings.TrimSpace(s[1:close])
			rest := strings.TrimSpace(s[close+1:])
			if info, tail, ok := consumeRenderedTypePrefix(content); ok && strings.TrimSpace(tail) == "" {
				if info.pointer {
					return true
				}
				return false
			}
			if rest == "" {
				return readableABIStrictPointerExpr(e, scopes, returns, pos, content, depth+1)
			}
			return false
		}
		return false
	}
	if ident, ok := readableSimpleIdent(s); ok {
		if ident == "frame" {
			return true
		}
		if strings.HasPrefix(ident, "__reify_data_") {
			return true
		}
		if info, found := lookupRenderedDecl(scopes, pos, ident, e.declNameTypes); found {
			return info.pointer
		}
		return false
	}
	nameEnd := 0
	for nameEnd < len(s) && isIdentByte(s[nameEnd]) {
		nameEnd++
	}
	if nameEnd > 0 && nameEnd < len(s) && s[nameEnd] == '(' {
		close := matchingParen(s, nameEnd)
		if close == len(s)-1 {
			callee := s[:nameEnd]
			if info, ok := returns[callee]; ok {
				return info.pointer
			}
			// Trust only the rendered declaration. A target header can declare
			// an imported function with an integer return even when the host
			// symbol is pointer typed.
			for _, prefix := range []string{
				"__reify_ptr_load(", "__reify_ptr_load_at(", "__reify_char_ptr(",
				"__reify_byte_ptr(", "__reify_ptr_struct_", "__reify_ptr(",
				"__reify_ptr_bits", "__reify_ptr_bits32", "reify_u64_to_ptr(",
			} {
				if strings.HasPrefix(s, prefix) {
					return !strings.HasPrefix(s, "__reify_ptr_bits")
				}
			}
		}
	}
	return false
}

func readableABIFirstPostfix(s string) int {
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
		case '(', '{':
			depth++
		case ')', '}':
			if depth > 0 {
				depth--
			}
		case '[':
			if depth == 0 {
				return i
			}
			depth++
		case ']':
			if depth > 0 {
				depth--
			}
		case '.', '-':
			if depth == 0 {
				if c == '.' && !(i > 0 && s[i-1] == '.') {
					return i
				}
				if c == '-' && i+1 < len(s) && s[i+1] == '>' {
					return i
				}
			}
		}
	}
	return -1
}
func readableABIIntegerExpr(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, masked string, pos int, expr string) bool {
	if readableKnownIntegerText(e, scopes, returns, pos, masked, expr) {
		return true
	}
	s := strings.TrimSpace(expr)
	for strings.HasPrefix(s, "(") && matchingParen(s, 0) == len(s)-1 {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if strings.HasPrefix(s, "reify_ptr_to_") || strings.HasPrefix(s, "reify_u64_to_ptr") || strings.HasPrefix(s, "__reify_p32(") {
		return !strings.HasPrefix(s, "reify_u64_to_ptr")
	}
	if _, _, ok := readableABIDerefLoadWidth(s); ok {
		return true
	}
	if readableABIFunctionPointerCallInteger(s) {
		return true
	}
	if strings.HasPrefix(s, "(") {
		if close := simpleCastClose(s, 0, len(s)); close > 0 {
			if _, ok := renderedCastScalarInfo(s[1:close]); ok {
				rest := strings.TrimSpace(s[close+1:])
				if rest != "" && !readablePointerLikeExpr(e, scopes, returns, pos, rest) {
					return true
				}
			}
		}
	}
	if _, ok := readableIntegerLiteralToken(s); ok {
		return true
	}
	if info, found := readableLooseSiblingInfo(e, scopes, returns, pos, masked, s); found && info.integer && !info.pointer {
		return true
	}
	return false
}

// readableABIFunctionPointerCallInteger reports an indirect call whose cast
// function pointer return type is a scalar integer, e.g.
// ((uint32_t (*)())(callee))(args).
func readableABIFunctionPointerCallInteger(s string) bool {
	idx := strings.Index(s, "(*")
	if idx <= 0 || !strings.Contains(s, "))(") {
		return false
	}
	open := strings.LastIndexByte(s[:idx], '(')
	if open < 0 || open+1 >= idx {
		return false
	}
	word := strings.TrimSpace(s[open+1 : idx])
	info, ok := renderedBaseScalar(word)
	if !ok || !info.integer || info.pointer {
		return false
	}
	close := matchingParen(s, open)
	if close <= open || close+1 >= len(s) {
		return false
	}
	rest := strings.TrimSpace(s[close+1:])
	if rest == "" || rest[0] != '(' {
		rest = strings.TrimSpace(s[close+2:])
	}
	return rest != "" && rest[0] == '(' && strings.HasSuffix(strings.TrimSpace(s), ")")
}
