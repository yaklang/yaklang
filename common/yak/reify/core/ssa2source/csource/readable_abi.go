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
			if expr == "" {
				continue
			}
			if castInfo, ok := renderedCastScalarInfo(rawType); ok && castInfo.integer && !castInfo.pointer && castInfo.bits > 0 {
				if readableABIPointerExpr(e, scopes, returns, masked, q, expr) {
					if helper := readablePtrToIntHelper(castInfo.bits, castInfo.signed); helper != "" {
						edits = append(edits, textEdit{start: i, end: end, text: helper + "(" + expr + ")"})
						i = end - 1
						continue
					}
				}
			}
			if rawType == "void *" && !readableABIPointerExpr(e, scopes, returns, masked, q, expr) && !readableNullPointerText(expr) {
				if readableABIIntegerExpr(e, scopes, returns, masked, q, expr) {
					edits = append(edits, textEdit{start: i, end: end, text: "reify_u64_to_ptr(" + expr + ")"})
					i = end - 1
					continue
				}
			}
			if rawType == "uintptr_t" && !readableABIPointerExpr(e, scopes, returns, masked, q, expr) {
				if readableABIIntegerExpr(e, scopes, returns, masked, q, expr) {
					edits = append(edits, textEdit{start: i, end: end, text: "reify_u64_to_uptr(" + expr + ")"})
					i = end - 1
					continue
				}
			}
		}
	}
	return edits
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
				if info, rest, ok := consumeRenderedTypePrefix(raw); ok && strings.TrimSpace(rest) == "" && info.pointer && strings.Count(raw, "*") >= 2 {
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
