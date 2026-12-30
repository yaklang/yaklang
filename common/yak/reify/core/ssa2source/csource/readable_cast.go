package csource

import "strings"

// collectReadableCastEdits removes casts whose result is already known from a
// scalar declaration or an alias-safe load helper, and routes pointer-to-
// integer conversions through the readable pointer-bits macros.
func collectReadableCastEdits(e *ssaEmitter, text string) []textEdit {
	if e == nil || !e.readableC || e.p == nil || e.p.bits != 64 || e.isBigEndian() {
		return nil
	}
	spans, masked := e.readableTextInfo(text)
	declScopes := e.readableDeclScopes(text, masked)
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
		close := simpleCastClose(masked, i, len(masked))
		if close <= i {
			continue
		}
		cast := compactCastTypeToken(masked[i+1 : close])
		v128Cast := cast == "__reify_v128_t"
		pointerCast := strings.HasSuffix(cast, "*") && !strings.ContainsAny(cast, "()") &&
			cast != "__reify_v128_t*"
		if !v128Cast && !pointerCast && !isReadableScalarCast(cast) {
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
		if pointerCast {
			expr := strings.TrimSpace(stripOuterTextParens(strings.TrimSpace(operand)))
			if expr != "" && (readableV128ValueExpr(e, declScopes, i, expr) || readableFrameV128Ref(e, expr)) {
				repl := "__reify_v128_to_u64(" + expr + ")"
				edits = append(edits, textEdit{start: i, end: end, text: repl})
				lastEnd = end
			}
			continue
		}
		if v128Cast {
			if isV128ValueHelper(inner) {
				edits = append(edits, textEdit{start: i, end: end, text: stripOuterTextParens(strings.TrimSpace(operand))})
				lastEnd = end
				continue
			}
			if strings.HasPrefix(strings.TrimSpace(stripOuterTextParens(inner)), "__reify_v128_") {
				continue
			}
			if ident, ok := simpleParenthesizedIdent(inner); ok {
				if strings.HasPrefix(ident, "__phi_") {
					continue
				}
				if info, found := lookupRenderedDecl(declScopes, i, ident, e.declNameTypes); found && info.v128 {
					edits = append(edits, textEdit{start: i, end: end, text: ident})
					lastEnd = end
					continue
				}
			}
			expr := strings.TrimSpace(stripOuterTextParens(strings.TrimSpace(operand)))
			if expr == "" {
				continue
			}
			if readableFrameV128Ref(e, expr) {
				edits = append(edits, textEdit{start: i, end: end, text: expr})
				lastEnd = end
				continue
			}
			var repl string
			ptrLike := isRenderedPointerExpr(expr, declScopes, i, e.declNameTypes)
			if ident, ok := readableSimpleIdent(expr); ok {
				if info, found := lookupRenderedDecl(declScopes, i, ident, e.declNameTypes); found && info.pointer {
					ptrLike = true
				}
			}
			if ptrLike {
				repl = "__reify_v128_from_u64(__reify_ptr_bits(" + wrapMacroArg(expr) + "))"
			} else {
				repl = "__reify_v128_from_u64(" + wrapMacroArg(expr) + ")"
			}
			edits = append(edits, textEdit{start: i, end: end, text: repl})
			lastEnd = end
			continue
		}
		repl := ""
		if (cast == "uint64_t" || cast == "uint32_t" || cast == "uint16_t" || cast == "uint8_t") && castNotNarrowerThanLoad(cast, inner) {
			if name, ok := simpleAssignmentTarget(masked, i); ok {
				if info, found := lookupRenderedDecl(declScopes, i, name, e.declNameTypes); found && info.integer && !info.pointer {
					if next, _ := nextNonSpace(masked, end); next < len(masked) && masked[next] == ';' {
						repl = stripOuterTextParens(strings.TrimSpace(operand))
					}
				}
			}
		}
		if repl == "" {
			if ident, ok := simpleParenthesizedIdent(inner); ok && !strings.HasPrefix(ident, "__phi_") {
				info, found := lookupRenderedDecl(declScopes, i, ident, e.declNameTypes)
				switch {
				case found && info.v128 && (cast == "uint64_t" || cast == "int64_t" || cast == "uintptr_t" || cast == "intptr_t"):
					repl = "__reify_v128_to_u64(" + ident + ")"
				case found && info.v128 && (cast == "uint32_t" || cast == "int32_t"):
					repl = "__reify_v128_to_u32(" + ident + ")"
				case found && declInfoMatchesCast(info, cast):
					repl = ident
				case cast == "uint64_t" && found && info.pointer:
					repl = "__reify_ptr_bits(" + ident + ")"
				case cast == "uint32_t" && found && info.pointer:
					repl = "__reify_ptr_bits32(" + ident + ")"
				case cast == "uintptr_t" && found && info.pointer:
					repl = "__reify_ptr_bits(" + ident + ")"
				}
			}
		}
		if repl == "" && (cast == "uint64_t" || cast == "uint32_t" || cast == "uintptr_t") {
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
		return ctypeRenderedInfo(decl), true
	}
	return renderedDeclInfo{}, false
}

func simpleAssignmentTarget(masked string, castStart int) (string, bool) {
	j := castStart - 1
	for j >= 0 && (masked[j] == ' ' || masked[j] == '\t') {
		j--
	}
	if j < 0 || masked[j] != '=' {
		return "", false
	}
	if j > 0 {
		switch masked[j-1] {
		case '=', '!', '<', '>', '+', '-', '*', '/', '%', '&', '|', '^':
			return "", false
		}
	}
	j--
	for j >= 0 && (masked[j] == ' ' || masked[j] == '\t') {
		j--
	}
	end := j + 1
	for j >= 0 && isIdentByte(masked[j]) {
		j--
	}
	if j+1 >= end || !isCIdentifier(masked[j+1:end]) {
		return "", false
	}
	if j >= 0 {
		switch masked[j] {
		case '.', '>', ']', ')':
			return "", false
		}
	}
	return masked[j+1 : end], true
}

func nextNonSpace(s string, pos int) (int, bool) {
	for pos < len(s) && (s[pos] == ' ' || s[pos] == '\t' || s[pos] == '\n' || s[pos] == '\r') {
		pos++
	}
	return pos, pos < len(s)
}

func castNotNarrowerThanLoad(cast, inner string) bool {
	width, ok := readableLoadHelperWidth(inner)
	if !ok {
		return false
	}
	loadBits := 0
	switch width {
	case "8":
		loadBits = 8
	case "16":
		loadBits = 16
	case "32":
		loadBits = 32
	case "64":
		loadBits = 64
	}
	castBits := 0
	switch cast {
	case "uint8_t":
		castBits = 8
	case "uint16_t":
		castBits = 16
	case "uint32_t":
		castBits = 32
	case "uint64_t":
		castBits = 64
	}
	return loadBits > 0 && castBits >= loadBits
}

// isV128ValueHelper reports whether operand names a vector helper whose
// result already has type __reify_v128_t. Casts around these calls are pure
// noise; helpers returning scalar lanes or void are excluded.
func isV128ValueHelper(operand string) bool {
	s := strings.TrimSpace(operand)
	for strings.HasPrefix(s, "(") && matchingParen(s, 0) == len(s)-1 {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if !strings.HasPrefix(s, "__reify_v128_") {
		return false
	}
	open := strings.IndexByte(s, '(')
	if open <= 0 || matchingParen(s, open) != len(s)-1 {
		return false
	}
	name := s[:open]
	switch name {
	case "__reify_v128_store", "__reify_v128_store_raw",
		"__reify_v128_to_u32", "__reify_v128_to_u64",
		"__reify_v128_addv_i8", "__reify_v128_addv_i16", "__reify_v128_addv_i32",
		"__reify_v128_movmskb", "__reify_v128_pextr_u8", "__reify_v128_pextr_u16",
		"__reify_v128_pextr_u32", "__reify_v128_pextr_u64":
		return false
	}
	return true
}

func readableFrameV128Ref(e *ssaEmitter, expr string) bool {
	s := strings.TrimSpace(expr)
	for strings.HasPrefix(s, "(") && matchingParen(s, 0) == len(s)-1 {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	prefix := "frame_data.v128["
	if e != nil && e.frameStorage != "" {
		prefix = e.frameStorage + ".v128["
	}
	if !strings.HasPrefix(s, prefix) || !strings.HasSuffix(s, "]") {
		return false
	}
	inner := s[len(prefix) : len(s)-1]
	if inner == "" {
		return false
	}
	for i := 0; i < len(inner); i++ {
		if inner[i] < '0' || inner[i] > '9' {
			return false
		}
	}
	return true
}

func isReadableScalarCast(cast string) bool {
	switch cast {
	case "uint8_t", "int8_t", "uint16_t", "int16_t",
		"uint32_t", "int32_t", "uint64_t", "int64_t", "uintptr_t", "intptr_t":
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

// collectReadableFloatPointerCastEdits keeps pointer casts of floating values
// legal: C forbids converting a double directly to a pointer, while the
// integer bridge preserves the bit pattern.
func collectReadableFloatPointerCastEdits(e *ssaEmitter, text string) []textEdit {
	if e == nil || !e.readableC || e.p == nil || e.isBigEndian() {
		return nil
	}
	spans, masked := e.readableTextInfo(text)
	if len(spans) == 0 {
		return nil
	}
	declScopes := e.readableDeclScopes(text, masked)
	returns := e.readableFunctionReturns(text, masked)
	var edits []textEdit
	lastEnd := 0
	for i := 0; i < len(masked); i++ {
		if masked[i] != '(' || i < lastEnd {
			continue
		}
		close := simpleCastClose(masked, i, len(masked))
		if close <= i {
			continue
		}
		cast := compactCastTypeToken(masked[i+1 : close])
		pointerCast := strings.HasSuffix(cast, "*") && looksCastTypeText(masked[i+1:close])
		floatIntegerCast := cast == "uintptr_t" && e.p.pointerSize == 8
		if !pointerCast && !floatIntegerCast {
			continue
		}
		q := close + 1
		for q < len(masked) && (masked[q] == ' ' || masked[q] == '\t' || masked[q] == '\n' || masked[q] == '\r') {
			q++
		}
		if q >= len(masked) || masked[q] == '(' && strings.HasPrefix(strings.TrimSpace(masked[q+1:]), "uintptr_t)") {
			continue
		}
		end, inner := parseReadableCastOperand(masked, q)
		if end <= q {
			continue
		}
		expr := strings.TrimSpace(inner)
		for strings.HasPrefix(expr, "(") && matchingParen(expr, 0) == len(expr)-1 {
			expr = strings.TrimSpace(expr[1 : len(expr)-1])
		}
		if !readableFloatExpression(e, declScopes, returns, i, expr) {
			continue
		}
		if floatIntegerCast {
			edits = append(edits, textEdit{start: i, end: close + 1, text: "(uint64_t)"})
			lastEnd = close + 1
			continue
		}
		bridge := "(uintptr_t)"
		if e.p.pointerSize == 8 {
			bridge = "(uint64_t)"
		}
		edits = append(edits, textEdit{start: close + 1, end: close + 1, text: bridge})
		lastEnd = close + 1
	}
	return edits
}

func readableFloatExpression(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, pos int, expr string) bool {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return false
	}
	if strings.HasPrefix(expr, "-") || strings.HasPrefix(expr, "+") {
		expr = strings.TrimSpace(expr[1:])
	}
	if isSimpleOperandToken(expr) {
		if lit, ok := renderedIntegerLiteralInfo(expr); ok && lit.integer {
			return false
		}
		if strings.ContainsAny(expr, ".eE") && (expr[0] >= '0' && expr[0] <= '9' || expr[0] == '.') {
			return true
		}
		if info, found := lookupRenderedDecl(scopes, pos, expr, e.declNameTypes); found && (info.floatBits > 0 || info.typeTag == "float" || info.typeTag == "double") {
			return true
		}
		return false
	}
	if lower := strings.ToLower(expr); strings.HasPrefix(lower, "(double)") || strings.HasPrefix(lower, "(float)") {
		return true
	}
	// Function call expression; look up its rendered return type.
	i := 0
	for i < len(expr) && isIdentByte(expr[i]) {
		i++
	}
	if i > 0 {
		name := expr[:i]
		j := i
		for j < len(expr) && (expr[j] == ' ' || expr[j] == '\t') {
			j++
		}
		if j < len(expr) && expr[j] == '(' && matchingParen(expr, j) == len(expr)-1 {
			if e != nil && e.readableFloatFunctions[name] {
				return true
			}
			if info, ok := returns[name]; ok && (info.floatBits > 0 || info.typeTag == "float" || info.typeTag == "double") {
				return true
			}
			if e != nil && e.model != nil {
				if fn := e.model.Externs[name]; fn != nil && fn.Return != nil && fn.Return.Kind == TypeFloat {
					return true
				}
				if fn := e.model.Functions[name]; fn != nil && fn.Return != nil && fn.Return.Kind == TypeFloat {
					return true
				}
			}
			if e != nil {
				if fn := e.modelExtern(name); fn != nil && fn.Return != nil && fn.Return.Kind == TypeFloat {
					return true
				}
				if fn := e.modelFunction(name); fn != nil && fn.Return != nil && fn.Return.Kind == TypeFloat {
					return true
				}
			}
		}
	}
	return false
}
