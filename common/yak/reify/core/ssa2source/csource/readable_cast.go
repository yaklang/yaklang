package csource

import "strings"

// collectReadableCastEdits removes casts whose result is already known from a
// scalar declaration or an alias-safe load helper, and routes pointer-to-
// integer conversions through the readable pointer-bits macros.
func collectReadableCastEdits(e *ssaEmitter, text string) []textEdit {
	if e == nil || !e.readableC || e.p == nil || e.p.bits != 64 || e.isBigEndian() {
		return nil
	}
	spans := codeSpans(text)
	masked := maskRenderedC(text, spans)
	declScopes := parseRenderedDeclScopes(text, masked)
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
		cast := strings.ReplaceAll(strings.TrimSpace(masked[i+1:close]), " ", "")
		if !isReadableScalarCast(cast) {
			continue
		}
		q := close + 1
		for q < len(masked) && (masked[q] == ' ' || masked[q] == '\t' || masked[q] == '\n') {
			q++
		}
		if q >= len(masked) {
			continue
		}
		end, inner := parseReadableCastOperand(masked, q)
		if end <= q {
			continue
		}
		operand := strings.TrimSpace(text[q:end])
		repl := ""
		if ident, ok := simpleParenthesizedIdent(inner); ok {
			info, found := lookupRenderedDecl(declScopes, i, ident, e.declNameTypes)
			switch {
			case found && declInfoMatchesCast(info, cast):
				repl = ident
			case cast == "uint64_t" && found && info.pointer:
				repl = "__reify_ptr_bits(" + ident + ")"
			case cast == "uint32_t" && found && info.pointer:
				repl = "__reify_ptr_bits32(" + ident + ")"
			}
		}
		if repl == "" && (cast == "uint64_t" || cast == "uint32_t") {
			if isRenderedPointerExpr(operand, declScopes, i, e.declNameTypes) {
				expr := stripOuterTextParens(strings.TrimSpace(operand))
				macro := "__reify_ptr_bits"
				if cast == "uint32_t" {
					macro = "__reify_ptr_bits32"
				}
				repl = macro + "(" + wrapMacroArg(expr) + ")"
			}
		}
		if repl == "" {
			if width, ok := readableLoadHelperWidth(inner); ok && loadHelperMatchesCast(width, cast) {
				repl = stripOuterTextParens(strings.TrimSpace(operand))
			}
		}
		if repl == "" {
			continue
		}
		edits = append(edits, textEdit{start: i, end: end, text: repl})
		lastEnd = end
	}
	return edits
}

func lookupRenderedDecl(scopes []renderedDeclScope, pos int, name string, fallback map[string]*CType) (renderedDeclInfo, bool) {
	for i := range scopes {
		if pos < scopes[i].start || (scopes[i].end > 0 && pos >= scopes[i].end) {
			continue
		}
		if info, ok := scopes[i].decls[name]; ok {
			return info, true
		}
		break
	}
	if decl := fallback[name]; decl != nil {
		info := renderedDeclInfo{
			pointer: decl.Kind == TypePointer || decl.Kind == TypeArray,
			integer: decl.Kind == TypeInt || decl.Kind == TypeUInt,
			bits:    decl.Bits,
			signed:  decl.Signed,
		}
		return info, true
	}
	return renderedDeclInfo{}, false
}

func isReadableScalarCast(cast string) bool {
	switch cast {
	case "uint8_t", "int8_t", "uint16_t", "int16_t",
		"uint32_t", "int32_t", "uint64_t", "int64_t":
		return true
	}
	return false
}

// parseReadableCastOperand returns the end of the operand expression directly
// after a cast and a parenthesized/unwrapped view of it. It rejects operands
// followed by operators so a rewrite cannot change precedence.
func parseReadableCastOperand(masked string, start int) (int, string) {
	if start >= len(masked) {
		return 0, ""
	}
	if masked[start] == '(' {
		end, ok := parseMaskedAddress(masked, start)
		if !ok || end <= start {
			return 0, ""
		}
		return end, strings.TrimSpace(masked[start:end])
	}
	i := start
	for i < len(masked) && isIdentByte(masked[i]) {
		i++
	}
	if i == start {
		return 0, ""
	}
	return i, strings.TrimSpace(masked[start:i])
}

func simpleParenthesizedIdent(operand string) (string, bool) {
	s := strings.TrimSpace(operand)
	for strings.HasPrefix(s, "(") && matchingParen(s, 0) == len(s)-1 {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if !isSimpleOperandToken(s) {
		return "", false
	}
	return s, true
}

func scalarDeclMatchesCast(decl *CType, cast string) bool {
	if decl == nil || (decl.Kind != TypeInt && decl.Kind != TypeUInt) {
		return false
	}
	bits := int64(0)
	signed := false
	switch cast {
	case "uint8_t":
		bits, signed = 8, false
	case "int8_t":
		bits, signed = 8, true
	case "uint16_t":
		bits, signed = 16, false
	case "int16_t":
		bits, signed = 16, true
	case "uint32_t":
		bits, signed = 32, false
	case "int32_t":
		bits, signed = 32, true
	case "uint64_t":
		bits, signed = 64, false
	case "int64_t":
		bits, signed = 64, true
	default:
		return false
	}
	return decl.Bits == bits && decl.Signed == signed && decl.Alias == ""
}

func readableLoadHelperWidth(operand string) (string, bool) {
	s := strings.TrimSpace(operand)
	for strings.HasPrefix(s, "(") && matchingParen(s, 0) == len(s)-1 {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	for _, item := range []struct {
		prefix string
		width  string
	}{
		{"__reify_load_u8", "8"}, {"__reify_load_u16", "16"},
		{"__reify_load_u32", "32"}, {"__reify_load_u64", "64"},
		{"__reify_load_u8_at", "8"}, {"__reify_load_u16_at", "16"},
		{"__reify_load_u32_at", "32"}, {"__reify_load_u64_at", "64"},
		{"__reify_v128_to_u32", "32"}, {"__reify_v128_to_u64", "64"},
	} {
		if !strings.HasPrefix(s, item.prefix) {
			continue
		}
		if len(s) <= len(item.prefix) || s[len(item.prefix)] != '(' {
			continue
		}
		if matchingParen(s, len(item.prefix)) == len(s)-1 {
			return item.width, true
		}
	}
	return "", false
}

func loadHelperMatchesCast(width, cast string) bool {
	switch width + ":" + cast {
	case "8:uint8_t", "16:uint16_t", "32:uint32_t", "64:uint64_t":
		return true
	}
	return false
}

func isRenderedPointerExpr(operand string, scopes []renderedDeclScope, pos int, fallback map[string]*CType) bool {
	s := strings.TrimSpace(operand)
	for strings.HasPrefix(s, "(") && matchingParen(s, 0) == len(s)-1 {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if s == "" {
		return false
	}
	if strings.HasPrefix(s, "&") || strings.HasPrefix(s, "__reify_data_") ||
		strings.HasPrefix(s, "__reify_ptr(") || strings.HasPrefix(s, "__reify_byte_ptr(") ||
		strings.HasPrefix(s, "__reify_char_ptr(") || strings.HasPrefix(s, "__reify_ptr_load(") ||
		strings.HasPrefix(s, "__reify_ptr_load_at(") {
		return true
	}
	if s == "frame" || strings.HasPrefix(s, "frame ") || strings.HasPrefix(s, "frame)") ||
		strings.HasPrefix(s, "frame +") || strings.HasPrefix(s, "frame -") {
		if info, ok := renderedDeclByName(scopes, pos, "frame", fallback); ok && info.pointer {
			return true
		}
	}
	// Recovered pointer-typed fields carry the _ptr storage-class suffix.
	if idx := strings.LastIndex(s, "->"); idx >= 0 {
		field := s[idx+2:]
		for _, stop := range []string{" ", ")", "+", "-", "*", "/", "&", "|", "?", ":"} {
			if cut := strings.Index(field, stop); cut >= 0 {
				field = field[:cut]
			}
		}
		if strings.HasSuffix(field, "_ptr") {
			return true
		}
	}
	if idx := strings.LastIndexByte(s, '.'); idx >= 0 {
		field := s[idx+1:]
		for _, stop := range []string{" ", ")", "+", "-", "*", "/", "&", "|", "?", ":"} {
			if cut := strings.Index(field, stop); cut >= 0 {
				field = field[:cut]
			}
		}
		if strings.HasSuffix(field, "_ptr") {
			return true
		}
	}
	return false
}

func renderedDeclByName(scopes []renderedDeclScope, pos int, name string, fallback map[string]*CType) (renderedDeclInfo, bool) {
	for i := range scopes {
		if pos < scopes[i].start || (scopes[i].end > 0 && pos >= scopes[i].end) {
			continue
		}
		if info, ok := scopes[i].decls[name]; ok {
			return info, true
		}
		break
	}
	if decl := fallback[name]; decl != nil {
		return renderedDeclInfo{
			pointer: decl.Kind == TypePointer || decl.Kind == TypeArray,
			integer: decl.Kind == TypeInt || decl.Kind == TypeUInt,
			bits:    decl.Bits,
			signed:  decl.Signed,
		}, true
	}
	return renderedDeclInfo{}, false
}
