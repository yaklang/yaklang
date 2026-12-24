package csource

import (
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol/funcdefs"
)

// collectReadableV128MacroArgEdits rewrites readable helper calls that take a
// pointer bit pattern when the argument is a vector variable. The pointer
// macros cast through uintptr_t, which C does not allow directly from a union.
func readableStatementStart(line string) bool {
	t := strings.TrimSpace(line)
	if t == "" {
		return false
	}
	if strings.HasPrefix(t, "return") && (len(t) == 6 || !isIdentByte(t[6])) {
		return true
	}
	i := 0
	for i < len(t) && isIdentByte(t[i]) {
		i++
	}
	if i == 0 {
		return false
	}
	for i < len(t) && (t[i] == ' ' || t[i] == '\t') {
		i++
	}
	return i < len(t) && t[i] == '=' && (i+1 >= len(t) || t[i+1] != '=')
}

func readableV128ValueExpr(e *ssaEmitter, scopes []renderedDeclScope, pos int, expr string) bool {
	s := strings.TrimSpace(expr)
	for strings.HasPrefix(s, "(") && matchingParen(s, 0) == len(s)-1 {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if s == "" {
		return false
	}
	if ident, ok := readableSimpleIdent(s); ok {
		if strings.HasPrefix(ident, "__phi_") {
			return false
		}
		if info, found := lookupRenderedDecl(scopes, pos, ident, e.declNameTypes); found && info.v128 {
			return true
		}
		if strings.HasPrefix(ident, "__reify_v128_") {
			return true
		}
		return false
	}
	if strings.HasPrefix(s, "__reify_v128_") {
		open := strings.IndexByte(s, '(')
		if open > 0 && matchingParen(s, open) == len(s)-1 {
			name := s[:open]
			switch name {
			case "__reify_v128_zero", "__reify_v128_load", "__reify_v128_shl_i32", "__reify_v128_from_u64",
				"__reify_v128_add_i32", "__reify_v128_add_i64", "__reify_v128_sub_i32", "__reify_v128_sub_i64",
				"__reify_v128_and", "__reify_v128_or", "__reify_v128_xor", "__reify_v128_not":
				return true
			}
			if isV128ValueHelper(s) {
				return true
			}
		}
	}
	return false
}

func readablePtrBitsMacro(e *ssaEmitter) string {
	if e != nil && e.p != nil && e.p.bits == 32 {
		return "__reify_ptr_bits32"
	}
	return "__reify_ptr_bits"
}

func collectReadableV128MacroArgEdits(e *ssaEmitter, text string) []textEdit {
	if e == nil || !e.readableC || !strings.Contains(text, "__reify_v128_t") {
		return nil
	}
	spans := codeSpans(text)
	masked := maskRenderedC(text, spans)
	scopes := parseRenderedDeclScopes(text, masked)
	if len(scopes) == 0 {
		return nil
	}
	var edits []textEdit
	lastEnd := 0
	for _, span := range spans {
		for i := span.start; i < span.end; {
			rel := strings.Index(text[i:span.end], "__reify_")
			if rel < 0 {
				break
			}
			start := i + rel
			if start < lastEnd {
				i = lastEnd
				continue
			}
			nameEnd := start
			for nameEnd < len(masked) && isIdentByte(masked[nameEnd]) {
				nameEnd++
			}
			name := masked[start:nameEnd]
			macro := ""
			switch name {
			case "__reify_ptr_bits", "__reify_ptr_bits32",
				"__reify_ptr", "__reify_char_ptr", "__reify_byte_ptr":
				macro = name
			default:
				if strings.HasPrefix(name, "__reify_ptr_struct_") {
					macro = name
				}
			}
			if macro == "" || nameEnd >= len(masked) || masked[nameEnd] != '(' {
				i = start + 1
				continue
			}
			close := matchingParen(masked, nameEnd)
			if close <= nameEnd {
				i = start + 1
				continue
			}
			arg := strings.TrimSpace(text[nameEnd+1 : close])
			argIdent, ok := readableSimpleIdent(arg)
			if !ok {
				i = start + 1
				continue
			}
			info, found := lookupRenderedDecl(scopes, start, argIdent, e.declNameTypes)
			if !found || !info.v128 {
				i = start + 1
				continue
			}
			var repl string
			switch macro {
			case "__reify_ptr_bits":
				repl = "__reify_v128_to_u64(" + argIdent + ")"
			case "__reify_ptr_bits32":
				repl = "__reify_v128_to_u32(" + argIdent + ")"
			default:
				repl = macro + "(__reify_v128_to_u64(" + argIdent + "))"
			}
			edits = append(edits, textEdit{start: start, end: close + 1, text: repl})
			lastEnd = close + 1
			i = close + 1
		}
	}
	return edits
}

// collectReadablePointerConversionEdits keeps pointer-typed assignments and
// returns type-correct without counting as casts: the helpers already carry
// the uintptr_t pivot in the generated prelude.
func collectReadablePointerConversionEdits(e *ssaEmitter, text string) []textEdit {
	if e == nil || !e.readableC || e.p == nil || (e.p.bits != 32 && e.p.bits != 64) || e.isBigEndian() {
		return nil
	}
	spans := codeSpans(text)
	if len(spans) == 0 {
		return nil
	}
	masked := maskRenderedC(text, spans)
	scopes := parseRenderedDeclScopes(text, masked)
	if len(scopes) == 0 {
		return nil
	}
	returns := parseRenderedFunctionReturns(text, masked)
	var edits []textEdit
	for _, scope := range scopes {
		for off := scope.start; off < scope.end; {
			lineEnd := len(text)
			if nl := strings.IndexByte(text[off:scope.end], '\n'); nl >= 0 {
				lineEnd = off + nl
			}
			stmtEnd := lineEnd
			if !strings.Contains(masked[off:lineEnd], ";") && readableStatementStart(masked[off:lineEnd]) {
				if semi := strings.IndexByte(masked[lineEnd:scope.end], ';'); semi >= 0 {
					stmtEnd = lineEnd + semi + 1
				}
			}
			lineMasked := masked[off:stmtEnd]
			lineText := text[off:stmtEnd]
			edit, ok := readablePointerLineEdit(e, scopes, returns, scope, off, lineMasked, lineText)
			if ok {
				edits = append(edits, edit)
			}
			if stmtEnd >= scope.end {
				break
			}
			nextNL := strings.IndexByte(text[stmtEnd:scope.end], '\n')
			if nextNL < 0 {
				break
			}
			off = stmtEnd + nextNL + 1
		}
	}
	return edits
}

func readablePointerLineEdit(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, scope renderedDeclScope, lineStart int, lineMasked, lineText string) (textEdit, bool) {
	lead := 0
	for lead < len(lineMasked) && (lineMasked[lead] == ' ' || lineMasked[lead] == '\t') {
		lead++
	}
	if lead >= len(lineMasked) {
		return textEdit{}, false
	}
	semi := strings.LastIndexByte(lineMasked, ';')
	if semi < lead {
		return textEdit{}, false
	}
	if strings.TrimSpace(lineMasked[semi+1:]) != "" {
		return textEdit{}, false
	}
	if strings.HasPrefix(lineMasked[lead:], "return") &&
		(lead+6 == len(lineMasked) || !isIdentByte(lineMasked[lead+6])) {
		exprStart := lead + 6
		for exprStart < semi && (lineMasked[exprStart] == ' ' || lineMasked[exprStart] == '\t') {
			exprStart++
		}
		if exprStart >= semi {
			return textEdit{}, false
		}
		exprText := strings.TrimSpace(lineText[exprStart:semi])
		if exprText == "" {
			return textEdit{}, false
		}
		info := scope.returnInfo
		if info.v128 && (exprText == "0" || exprText == "0ULL" || exprText == "0U") {
			return textEdit{start: lineStart + exprStart, end: lineStart + semi, text: "__reify_v128_zero()"}, true
		}
		if info.integer && !info.pointer && readableV128ValueExpr(e, scopes, lineStart+exprStart, exprText) {
			fn := "__reify_v128_to_u64"
			if info.bits > 0 && info.bits <= 32 {
				fn = "__reify_v128_to_u32"
			}
			return textEdit{start: lineStart + exprStart, end: lineStart + semi, text: fn + "(" + exprText + ")"}, true
		}
		if info.pointer {
			if readableNullPointerText(exprText) || readablePointerLikeExpr(e, scopes, returns, lineStart+exprStart, exprText) {
				return textEdit{}, false
			}
			repl := "__reify_ptr(" + exprText + ")"
			return textEdit{start: lineStart + exprStart, end: lineStart + semi, text: repl}, true
		}
		if info.integer && e.p != nil && (e.p.bits == 64 || e.p.bits == 32) && readablePointerLikeExpr(e, scopes, returns, lineStart+exprStart, exprText) {
			macro := readablePtrBitsMacro(e)
			if e.p.bits == 64 && info.bits > 0 && info.bits <= 32 {
				macro = "__reify_ptr_bits32"
			}
			repl := macro + "(" + exprText + ")"
			return textEdit{start: lineStart + exprStart, end: lineStart + semi, text: repl}, true
		}
		return textEdit{}, false
	}
	i := lead
	for i < len(lineMasked) && isIdentByte(lineMasked[i]) {
		i++
	}
	if i <= lead {
		return textEdit{}, false
	}
	name := lineMasked[lead:i]
	if !isCIdentifier(name) {
		return textEdit{}, false
	}
	for i < semi && (lineMasked[i] == ' ' || lineMasked[i] == '\t') {
		i++
	}
	if i >= semi || lineMasked[i] != '=' {
		return textEdit{}, false
	}
	if i+1 < semi && lineMasked[i+1] == '=' {
		return textEdit{}, false
	}
	exprStart := i + 1
	for exprStart < semi && (lineMasked[exprStart] == ' ' || lineMasked[exprStart] == '\t') {
		exprStart++
	}
	if exprStart >= semi {
		return textEdit{}, false
	}
	info, found := scope.decls[name]
	if !found {
		return textEdit{}, false
	}
	exprText := strings.TrimSpace(lineText[exprStart:semi])
	if exprText == "" {
		return textEdit{}, false
	}
	if info.integer && !info.pointer && readableV128ValueExpr(e, scopes, lineStart+exprStart, exprText) {
		fn := "__reify_v128_to_u64"
		if info.bits > 0 && info.bits <= 32 {
			fn = "__reify_v128_to_u32"
		}
		return textEdit{start: lineStart + exprStart, end: lineStart + semi, text: fn + "(" + exprText + ")"}, true
	}
	ptrLike := readablePointerLikeExpr(e, scopes, returns, lineStart+exprStart, exprText)
	if info.pointer {
		if readableNullPointerText(exprText) {
			return textEdit{}, false
		}
		if ptrLike && !readablePointerAssignmentNeedsVoidCast(e, scopes, returns, lineStart+exprStart, info, exprText) {
			return textEdit{}, false
		}
		repl := "__reify_ptr(" + exprText + ")"
		return textEdit{start: lineStart + exprStart, end: lineStart + semi, text: repl}, true
	}
	if info.integer && !info.pointer && ptrLike && e.p != nil && (e.p.bits == 64 || e.p.bits == 32) {
		macro := readablePtrBitsMacro(e)
		if e.p.bits == 64 && info.bits > 0 && info.bits <= 32 {
			macro = "__reify_ptr_bits32"
		}
		repl := macro + "(" + exprText + ")"
		return textEdit{start: lineStart + exprStart, end: lineStart + semi, text: repl}, true
	}
	return textEdit{}, false
}

func readablePointerAssignmentNeedsVoidCast(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, pos int, target renderedDeclInfo, expr string) bool {
	expr = strings.TrimSpace(expr)
	for strings.HasPrefix(expr, "(") && matchingParen(expr, 0) == len(expr)-1 {
		expr = strings.TrimSpace(expr[1 : len(expr)-1])
	}
	if expr == "" || target.typeTag == "" || target.typeTag == "void" {
		return false
	}
	if strings.HasPrefix(expr, "\"") {
		return target.typeTag != "char"
	}
	if strings.HasPrefix(expr, "__reify_ptr_struct_") {
		name := target.typeTag
		if strings.HasPrefix(name, "struct ") {
			name = strings.TrimSpace(name[len("struct "):])
		}
		return !strings.HasPrefix(expr, "__reify_ptr_struct_"+name+"(")
	}
	if ident, ok := readableSimpleIdent(expr); ok {
		info, found := lookupRenderedDecl(scopes, pos, ident, e.declNameTypes)
		if !found || !info.pointer || info.typeTag == "" || info.typeTag == "void" {
			return false
		}
		return info.typeTag != target.typeTag
	}
	for _, suffix := range []string{"_char_ptr", "_u8_ptr", "_i8_ptr"} {
		if strings.HasSuffix(expr, suffix) {
			want := "uint8_t"
			if suffix == "_char_ptr" {
				want = "char"
			}
			return target.typeTag != want
		}
	}
	return false
}

func readableSimpleIdent(text string) (string, bool) {
	s := strings.TrimSpace(text)
	for {
		trimmed := strings.TrimSpace(stripOuterTextParens(s))
		if trimmed == s {
			break
		}
		s = trimmed
	}
	if !isCIdentifier(s) {
		return "", false
	}
	return s, true
}

func readableNullPointerText(expr string) bool {
	s, ok := readableSimpleIdent(expr)
	if ok && s == "NULL" {
		return true
	}
	s = strings.TrimSpace(expr)
	for strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") && matchingParen(s, 0) == len(s)-1 {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return s == "0"
}

// parseRenderedFunctionReturns collects rendered function and prototype return
// types so pointer-returning calls can be recognised in the readable passes.
func parseRenderedFunctionReturns(text, masked string) map[string]renderedDeclInfo {
	result := make(map[string]renderedDeclInfo)
	textOff, maskedOff := 0, 0
	for textOff < len(text) && maskedOff < len(masked) {
		textEnd := len(text)
		if nl := strings.IndexByte(text[textOff:], '\n'); nl >= 0 {
			textEnd = textOff + nl
		}
		maskedEnd := len(masked)
		if nl := strings.IndexByte(masked[maskedOff:], '\n'); nl >= 0 {
			maskedEnd = maskedOff + nl
		}
		line := strings.TrimSpace(text[textOff:textEnd])
		lineMasked := strings.TrimSpace(masked[maskedOff:maskedEnd])
		textOff = textEnd + 1
		maskedOff = maskedEnd + 1
		if line == "" || lineMasked == "" || strings.HasPrefix(lineMasked, "#") || strings.HasPrefix(lineMasked, "typedef ") {
			continue
		}
		open := strings.IndexByte(lineMasked, '(')
		if open <= 0 {
			continue
		}
		prefix := strings.TrimSpace(line[:open])
		for _, keyword := range []string{"static ", "inline ", "extern "} {
			for strings.HasPrefix(prefix, keyword) {
				prefix = strings.TrimSpace(prefix[len(keyword):])
			}
		}
		nameEnd := len(prefix)
		for nameEnd > 0 && isIdentByte(prefix[nameEnd-1]) {
			nameEnd--
		}
		name := prefix[nameEnd:]
		if !isCIdentifier(name) {
			continue
		}
		typePrefix := strings.TrimSpace(prefix[:nameEnd])
		if typePrefix == "" {
			continue
		}
		info, rest, ok := consumeRenderedTypePrefix(typePrefix)
		if !ok || strings.TrimSpace(rest) != "" {
			continue
		}
		result[name] = info
	}
	return result
}

func readablePointerLikeExpr(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, pos int, expr string) bool {
	s := strings.TrimSpace(expr)
	for strings.HasPrefix(s, "(") && matchingParen(s, 0) == len(s)-1 {
		s = strings.TrimSpace(s[1 : len(s)-1])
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
	if q := readableTopLevelTernary(s); q >= 0 {
		colon := readableTernaryColon(s, q+1)
		if colon > q {
			left := strings.TrimSpace(s[q+1 : colon])
			right := strings.TrimSpace(s[colon+1:])
			if readablePointerLikeExpr(e, scopes, returns, pos, left) ||
				readablePointerLikeExpr(e, scopes, returns, pos, right) {
				return true
			}
		}
	}
	for _, prefix := range []string{
		"__reify_ptr(", "__reify_char_ptr(", "__reify_byte_ptr(",
		"__reify_ptr_load(", "__reify_ptr_load_at(", "__reify_ptr_struct_",
		"__reify_alias_ptr", "__reify_data_",
	} {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	if strings.HasPrefix(s, "(") {
		if close := matchingParen(s, 0); close > 0 && close+1 < len(s) {
			token := strings.TrimSpace(s[1:close])
			if info, rest, ok := consumeRenderedTypePrefix(token); ok && strings.TrimSpace(rest) == "" && info.pointer {
				return true
			}
		}
	}
	if ident, ok := readableSimpleIdent(s); ok {
		if ident == "frame" {
			return true
		}
		if info, found := lookupRenderedDecl(scopes, pos, ident, e.declNameTypes); found && info.pointer {
			return true
		}
		return strings.HasSuffix(ident, "_ptr")
	}
	leadEnd := 0
	for leadEnd < len(s) && isIdentByte(s[leadEnd]) {
		leadEnd++
	}
	if leadEnd > 0 {
		ident := s[:leadEnd]
		if ident == "frame" {
			return true
		}
		if info, found := lookupRenderedDecl(scopes, pos, ident, e.declNameTypes); found && info.pointer {
			rest := strings.TrimSpace(s[leadEnd:])
			if rest != "" && rest[0] != '(' && !strings.HasPrefix(rest, "->") && rest[0] != '.' {
				return true
			}
		}
	}
	if strings.HasSuffix(s, "_ptr") {
		return true
	}
	call := s
	for strings.HasPrefix(call, "(") && matchingParen(call, 0) == len(call)-1 {
		call = strings.TrimSpace(call[1 : len(call)-1])
	}
	nameEnd := 0
	for nameEnd < len(call) && isIdentByte(call[nameEnd]) {
		nameEnd++
	}
	if nameEnd > 0 && nameEnd < len(call) && call[nameEnd] == '(' {
		callee := call[:nameEnd]
		if info, ok := returns[callee]; ok && info.pointer {
			return true
		}
		if fn := e.modelExtern(callee); fn != nil && fn.Return != nil && fn.Return.Kind == TypePointer {
			return true
		}
		for _, candidate := range []string{callee, debugName(callee)} {
			if def, ok := symbol.Lookup(candidate); ok && (def.Return.IsPointer() || def.Return.IsString()) {
				return true
			}
			if stdlibExternPointerReturns[candidate] {
				return true
			}
		}
	}
	return false
}

func readableTokenIdentAt(masked string, pos int) (string, bool) {
	pos = readableNextSignificant(masked, pos, len(masked))
	if pos < 0 || !isIdentByte(masked[pos]) {
		return "", false
	}
	start := pos
	for pos < len(masked) && isIdentByte(masked[pos]) {
		pos++
	}
	return masked[start:pos], true
}

func readableNextTokenIsPointerMacro(masked string, pos int) bool {
	name, ok := readableTokenIdentAt(masked, pos)
	if !ok {
		return false
	}
	if name == "__reify_ptr_bits" || name == "__reify_ptr_bits32" {
		return false
	}
	return name == "__reify_ptr" || name == "__reify_char_ptr" || name == "__reify_byte_ptr" || strings.HasPrefix(name, "__reify_ptr_struct_")
}

func readablePrevOperandIsBitsMacro(masked string, op int) bool {
	pos := readablePrevSignificant(masked, op, 0)
	if pos < 0 || masked[pos] != ')' {
		return false
	}
	open := matchingParenBackward(masked, pos)
	if open <= 0 {
		return false
	}
	p := readablePrevSignificant(masked, open, 0)
	if p < 0 {
		return false
	}
	end := p + 1
	start := p
	for start > 0 && isIdentByte(masked[start-1]) {
		start--
	}
	name := masked[start:end]
	return name == "__reify_ptr_bits" || name == "__reify_ptr_bits32"
}

func readablePrevOperandIsPointerMacro(masked string, op int) bool {
	pos := readablePrevSignificant(masked, op, 0)
	if pos < 0 || masked[pos] != ')' {
		return false
	}
	open := matchingParenBackward(masked, pos)
	if open <= 0 {
		return false
	}
	p := readablePrevSignificant(masked, open, 0)
	if p < 0 {
		return false
	}
	end := p + 1
	start := p
	for start > 0 && isIdentByte(masked[start-1]) {
		start--
	}
	name := masked[start:end]
	if name == "__reify_ptr_bits" || name == "__reify_ptr_bits32" {
		return false
	}
	return name == "__reify_ptr" || name == "__reify_char_ptr" || name == "__reify_byte_ptr" || strings.HasPrefix(name, "__reify_ptr_struct_")
}

// collectReadablePointerFieldAccessEdits fixes recovered pointer fields used
// with dot access. The field suffix _ptr identifies pointer members; their
// next member must use ->.
func collectReadablePointerFieldAccessEdits(e *ssaEmitter, text string) []textEdit {
	if e == nil || !e.readableC || e.p == nil || e.p.bits != 64 || e.isBigEndian() {
		return nil
	}
	if !strings.Contains(text, "_ptr.") && !strings.Contains(text, "_ptr .") && !strings.Contains(text, "_ptr\t.") {
		return nil
	}
	spans := codeSpans(text)
	if len(spans) == 0 {
		return nil
	}
	masked := maskRenderedC(text, spans)
	var edits []textEdit
	for i := 0; i < len(masked); {
		if !isIdentByte(masked[i]) {
			i++
			continue
		}
		start := i
		for i < len(masked) && isIdentByte(masked[i]) {
			i++
		}
		name := masked[start:i]
		if !strings.HasPrefix(name, "field_") || !strings.HasSuffix(name, "_ptr") {
			continue
		}
		j := i
		for j < len(masked) && (masked[j] == ' ' || masked[j] == '\t') {
			j++
		}
		if j < len(masked) && masked[j] == '.' {
			edits = append(edits, textEdit{start: j, end: j + 1, text: "->"})
		}
	}
	return edits
}

// collectReadablePointerMacroArithmeticEdits turns pointer-valued helper
// calls used as arithmetic or bitwise operands into their integer bit pattern.
func collectReadablePointerMacroArithmeticEdits(e *ssaEmitter, text string) []textEdit {
	if e == nil || !e.readableC || e.p == nil || (e.p.bits != 64 && e.p.bits != 32) || e.isBigEndian() {
		return nil
	}
	spans := codeSpans(text)
	if len(spans) == 0 {
		return nil
	}
	masked := maskRenderedC(text, spans)
	ptrBits := readablePtrBitsMacro(e)
	var edits []textEdit
	for i := 0; i < len(masked); {
		if !isIdentByte(masked[i]) {
			i++
			continue
		}
		start := i
		for i < len(masked) && isIdentByte(masked[i]) {
			i++
		}
		name := masked[start:i]
		isPtrMacro := name == "__reify_ptr" || name == "__reify_char_ptr" || name == "__reify_byte_ptr" || strings.HasPrefix(name, "__reify_ptr_struct_")
		if !isPtrMacro || i >= len(masked) || masked[i] != '(' {
			continue
		}
		close := matchingParen(masked, i)
		if close <= i {
			continue
		}
		prev := readablePrevSignificant(masked, start, 0)
		if prev >= 0 && masked[prev] == '(' {
			open := matchingParenBackward(masked, prev)
			if open > 0 {
				p := readablePrevSignificant(masked, open, 0)
				ps := p
				for ps >= 0 && isIdentByte(masked[ps]) {
					ps--
				}
				callee := masked[ps+1 : p+1]
				if callee == "__reify_ptr_bits" || callee == "__reify_ptr_bits32" {
					i = close + 1
					continue
				}
			}
		}
		isOperand := false
		next := readableNextSignificant(masked, close+1, len(masked))
		if next >= 0 {
			c := masked[next]
			if c == '&' && (next+1 >= len(masked) || masked[next+1] != '&') ||
				c == '|' && (next+1 >= len(masked) || masked[next+1] != '|') ||
				c == '^' || c == '*' || c == '/' || c == '%' {
				if next+1 >= len(masked) || masked[next+1] != '=' {
					isOperand = true
				}
			} else if (c == '<' && next+1 < len(masked) && masked[next+1] == '<') ||
				(c == '>' && next+1 < len(masked) && masked[next+1] == '>') {
				if next+2 >= len(masked) || masked[next+2] != '=' {
					isOperand = true
				}
			} else if c == '+' || c == '-' {
				if !readableArrowAt(masked, next) && (next+1 >= len(masked) || masked[next+1] != '=') {
					// Pointer + integer is valid C; only convert when the other
					// side is a pointer macro (pointer + pointer is invalid).
					if c == '+' && readableNextTokenIsPointerMacro(masked, next+1) {
						isOperand = true
					}
				}
			}
		}
		if !isOperand {
			before := readablePrevSignificant(masked, start, 0)
			if before >= 0 {
				op := readableOperatorStart(masked, before, 0)
				c := masked[op]
				if (c == '&' || c == '|' || c == '^' || c == '*' || c == '/' || c == '%') &&
					(op+1 >= len(masked) || masked[op+1] != '=') {
					if c != '&' || op == 0 || masked[op-1] != '&' {
						if c != '|' || op == 0 || masked[op-1] != '|' {
							prev := readablePrevSignificant(masked, op, 0)
							if prev >= 0 && readablePrevOperandEnd(masked, prev, 0) {
								isOperand = true
							}
						}
					}
				} else if (c == '+' || c == '-') && !readableArrowAt(masked, op) && (op+1 >= len(masked) || masked[op+1] != '=') {
					prev := readablePrevSignificant(masked, op, 0)
					if prev >= 0 && readablePrevOperandEnd(masked, prev, 0) {
						if c == '-' && readablePrevOperandIsBitsMacro(masked, op) {
							isOperand = true
						} else if c == '+' && readablePrevOperandIsPointerMacro(masked, op) {
							isOperand = true
						}
					}
				}
			}
		}
		if isOperand {
			arg := strings.TrimSpace(text[i+1 : close])
			repl := ptrBits + "(" + wrapMacroArg(arg) + ")"
			edits = append(edits, textEdit{start: start, end: close + 1, text: repl})
			i = close + 1
		} else {
			i = start + len(name)
		}
	}
	return edits
}

// collectReadablePointerArithmeticEdits keeps pointer-typed locals from
// entering integer-only operators, array subscripts or void* arithmetic.
// The readable output declares recovered pointers as void*, so bitwise use
// needs the integer bit pattern spelled out.
func collectReadablePointerArithmeticEdits(e *ssaEmitter, text string) []textEdit {
	if e == nil || !e.readableC || e.p == nil || (e.p.bits != 64 && e.p.bits != 32) || e.isBigEndian() {
		return nil
	}
	spans := codeSpans(text)
	if len(spans) == 0 {
		return nil
	}
	masked := maskRenderedC(text, spans)
	scopes := parseRenderedDeclScopes(text, masked)
	if len(scopes) == 0 {
		return nil
	}
	ptrBitsMacro := readablePtrBitsMacro(e)
	var edits []textEdit
	for _, scope := range scopes {
		startOff := scope.start
		if nl := strings.IndexByte(masked[startOff:scope.end], '\n'); nl >= 0 {
			startOff += nl + 1
		}
		for pos := startOff; pos < scope.end; {
			if !isIdentByte(masked[pos]) {
				pos++
				continue
			}
			lineStart := strings.LastIndexByte(masked[:pos], '\n') + 1
			if lineStart < startOff {
				lineStart = startOff
			}
			lineEnd := len(masked)
			if nl := strings.IndexByte(masked[pos:scope.end], '\n'); nl >= 0 {
				lineEnd = pos + nl
			}
			if readableDeclarationLine(strings.TrimSpace(masked[lineStart:lineEnd])) {
				pos = lineEnd
				continue
			}
			start := pos
			for pos < scope.end && isIdentByte(masked[pos]) {
				pos++
			}
			end := pos
			name := masked[start:end]
			info, found := scope.decls[name]
			if !found || !info.pointer || name == "frame" {
				continue
			}
			if (start > 0 && (masked[start-1] == '.' || masked[start-1] == '>')) ||
				readableBitsWrapped(masked, start, end) {
				continue
			}
			next := start
			for next < end {
				next++
			}
			_ = next
			opAfter := readableNextSignificant(masked, end, scope.end)
			if opAfter >= 0 && masked[opAfter] == '(' {
				continue
			}
			opAfter = readableAfterGroupingParens(masked, opAfter, scope.end)
			if opAfter >= 0 {
				next := masked[opAfter]
				if next == '[' || next == '.' ||
					(next == '-' && opAfter+1 < len(masked) && masked[opAfter+1] == '>') {
					continue
				}
			}
			wrap := readableInSubscript(masked, start)
			if !wrap && opAfter >= 0 && masked[opAfter] != 0 {
				if readableIntegerOnlyBinaryOp(masked, opAfter, end) {
					wrap = true
				} else if (masked[opAfter] == '+' || masked[opAfter] == '-') && !readableArrowAt(masked, opAfter) &&
					readableArithmeticNeighborIsPointer(masked, scope, opAfter, true, opAfter+1, scope.end) {
					wrap = true
				}
			}
			if !wrap {
				if opBefore := readablePrevSignificant(masked, start, startOff); opBefore >= 0 {
					op := readableOperatorStart(masked, opBefore, startOff)
					if op >= 0 && op < len(masked) && readableIntegerOnlyBinaryOpAt(masked, op, startOff) {
						wrap = true
					} else if op >= 0 && op < len(masked) && (masked[op] == '+' || masked[op] == '-') && !readableArrowAt(masked, op) &&
						readableArithmeticNeighborIsPointer(masked, scope, op, false, op, startOff) {
						wrap = true
					}
				}
			}
			if !wrap {
				continue
			}
			edits = append(edits, textEdit{
				start: start,
				end:   end,
				text:  ptrBitsMacro + "(" + name + ")",
			})
		}
	}
	return edits
}

// readableAfterGroupingParens skips closing parentheses that only group the
// current operand. A closing call parenthesis stops the scan.
func readableAfterGroupingParens(masked string, pos, limit int) int {
	if pos < 0 {
		return -1
	}
	for {
		pos = readableNextSignificant(masked, pos, limit)
		if pos < 0 || masked[pos] != ')' {
			return pos
		}
		open := matchingParenBackward(masked, pos)
		if open <= 0 {
			return pos
		}
		prev := readablePrevSignificant(masked, open, 0)
		if prev >= 0 && (isIdentByte(masked[prev]) || masked[prev] == ']' || masked[prev] == ')') {
			return pos
		}
		first := readableNextSignificant(masked, open+1, len(masked))
		if first >= 0 && strings.ContainsRune("*&+-!~", rune(masked[first])) {
			return pos
		}
		pos++
	}
}

func matchingParenBackward(masked string, close int) int {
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

func readableArithmeticNeighborIsPointer(masked string, scope renderedDeclScope, op int, right bool, from, limit int) bool {
	if !right {
		pos := readablePrevSignificant(masked, op, 0)
		if pos < 0 {
			return false
		}
		end := pos + 1
		start := pos
		for start > 0 && isIdentByte(masked[start-1]) {
			start--
		}
		if start == end {
			return false
		}
		name := masked[start:end]
		if info, ok := scope.decls[name]; ok {
			return info.pointer
		}
		return name == "frame" || strings.HasSuffix(name, "_ptr")
	}
	pos := readableNextSignificant(masked, from, limit)
	if pos < 0 {
		return false
	}
	if masked[pos] == '(' {
		end := matchingParen(masked, pos)
		if end <= pos {
			return false
		}
		inner := strings.TrimSpace(masked[pos+1 : end])
		if info, ok := scope.decls[inner]; ok {
			return info.pointer
		}
		return strings.Contains(inner, "__reify_ptr") || strings.Contains(inner, "->")
	}
	start := pos
	for pos < limit && isIdentByte(masked[pos]) {
		pos++
	}
	if pos == start {
		return false
	}
	name := masked[start:pos]
	if info, ok := scope.decls[name]; ok {
		return info.pointer
	}
	return name == "frame" || strings.HasSuffix(name, "_ptr")
}

func readableDeclarationLine(line string) bool {
	if line == "" || strings.HasPrefix(line, "static ") || strings.HasPrefix(line, "return") ||
		strings.HasPrefix(line, "if") || strings.HasPrefix(line, "while") || strings.HasPrefix(line, "for") ||
		strings.HasPrefix(line, "switch") || strings.HasPrefix(line, "goto") || strings.HasPrefix(line, "L_") ||
		strings.HasPrefix(line, "{") || strings.HasPrefix(line, "}") {
		return false
	}
	_, rest, ok := consumeRenderedBaseType(line)
	return ok && strings.TrimSpace(rest) != ""
}

func readableBitsWrapped(masked string, start, end int) bool {
	prefix := masked[:start]
	prefix = strings.TrimRight(prefix, " \t\n")
	if !strings.HasSuffix(prefix, "__reify_ptr_bits(") && !strings.HasSuffix(prefix, "__reify_ptr_bits32(") {
		return false
	}
	after := strings.TrimLeft(masked[end:], " \t\n")
	return strings.HasPrefix(after, ")")
}

func readableNextSignificant(s string, pos, limit int) int {
	if limit > len(s) {
		limit = len(s)
	}
	for pos < limit {
		c := s[pos]
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
			return pos
		}
		pos++
	}
	return -1
}

func readablePrevSignificant(s string, pos, floor int) int {
	for pos > floor {
		pos--
		c := s[pos]
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
			return pos
		}
	}
	return -1
}

func readablePrevOperandEnd(s string, pos, floor int) bool {
	if pos < floor {
		return false
	}
	c := s[pos]
	return isIdentByte(c) || c == ')' || c == ']' || c == 0x27
}

func readableArrowAt(s string, op int) bool {
	return op+1 < len(s) && ((s[op] == '-' && s[op+1] == '>') || (s[op] == '+' && s[op+1] == '+') || (s[op] == '-' && s[op+1] == '-'))
}

// readableOperatorStart finds the beginning of a two-character shift operator
// when opBefore is its second character.
func readableOperatorStart(s string, opBefore, floor int) int {
	if opBefore > floor && (s[opBefore] == '<' || s[opBefore] == '>') && s[opBefore-1] == s[opBefore] {
		return opBefore - 1
	}
	return opBefore
}

func readableIntegerOnlyBinaryOp(s string, op, done int) bool {
	if op < 0 || op >= len(s) {
		return false
	}
	prev := readablePrevSignificant(s, op, 0)
	if !readablePrevOperandEnd(s, prev, 0) {
		return false
	}
	switch s[op] {
	case '&':
		return op+1 >= len(s) || s[op+1] != '&'
	case '|':
		return op+1 >= len(s) || s[op+1] != '|'
	case '^', '%', '*', '/':
		return s[op+1] != '='
	case '<', '>':
		return op+1 < len(s) && s[op+1] == s[op] && (op+2 >= len(s) || s[op+2] != '=')
	}
	return false
}

func readableIntegerOnlyBinaryOpAt(s string, op, floor int) bool {
	if op < 0 || op >= len(s) {
		return false
	}
	if op+1 < len(s) && s[op+1] == '=' {
		return false
	}
	switch s[op] {
	case '<', '>':
		if op+1 >= len(s) || s[op+1] != s[op] || (op+2 < len(s) && s[op+2] == '=') {
			return false
		}
		prev := readablePrevSignificant(s, op, floor)
		return readablePrevOperandEnd(s, prev, floor)
	case '&', '|':
		if op+1 < len(s) && (s[op+1] == s[op] || s[op+1] == '=') {
			return false
		}
		prev := readablePrevSignificant(s, op, floor)
		return readablePrevOperandEnd(s, prev, floor)
	case '^', '%', '*', '/':
		if s[op] == '*' {
			prev := readablePrevSignificant(s, op, floor)
			if !readablePrevOperandEnd(s, prev, floor) {
				return false
			}
		}
		return true
	}
	return false
}

func readableAddSubBinaryOp(s string, op, done int) bool {
	if op < 0 || op >= len(s) || (s[op] != '+' && s[op] != '-') {
		return false
	}
	if readableArrowAt(s, op) || (op+1 < len(s) && s[op+1] == '=') {
		return false
	}
	prev := readablePrevSignificant(s, op, 0)
	return readablePrevOperandEnd(s, prev, 0)
}

func readableInSubscript(masked string, pos int) bool {
	depth := 0
	for i := pos - 1; i >= 0; i-- {
		switch masked[i] {
		case ']':
			depth++
		case '[':
			if depth == 0 {
				return true
			}
			depth--
		case '{', '}', ';':
			if depth == 0 {
				return false
			}
		}
	}
	return false
}

var stdlibExternPointerReturns = func() map[string]bool {
	result := make(map[string]bool)
	for _, entry := range stdlibExterns {
		decl := strings.TrimSpace(entry.decl)
		open := strings.IndexByte(decl, '(')
		if open <= 0 {
			continue
		}
		prefix := strings.TrimSpace(decl[:open])
		nameStart := len(prefix)
		for nameStart > 0 && isIdentByte(prefix[nameStart-1]) {
			nameStart--
		}
		name := prefix[nameStart:]
		typeText := strings.TrimSpace(prefix[:nameStart])
		if name != "" && strings.Contains(typeText, "*") {
			result[name] = true
		}
	}
	return result
}()

type readableFuncSignature struct {
	params   []renderedDeclInfo
	variadic bool
}

func parseRenderedFunctionParamSignatures(text, masked string) map[string]readableFuncSignature {
	result := make(map[string]readableFuncSignature)
	textOff, maskedOff := 0, 0
	for textOff < len(text) && maskedOff < len(masked) {
		textEnd := len(text)
		if nl := strings.IndexByte(text[textOff:], '\n'); nl >= 0 {
			textEnd = textOff + nl
		}
		maskedEnd := len(masked)
		if nl := strings.IndexByte(masked[maskedOff:], '\n'); nl >= 0 {
			maskedEnd = maskedOff + nl
		}
		line := strings.TrimSpace(text[textOff:textEnd])
		lineMasked := strings.TrimSpace(masked[maskedOff:maskedEnd])
		textOff = textEnd + 1
		maskedOff = maskedEnd + 1
		if line == "" || lineMasked == "" || strings.HasPrefix(lineMasked, "#") || strings.HasPrefix(lineMasked, "typedef ") {
			continue
		}
		open := strings.IndexByte(lineMasked, '(')
		if open <= 0 || !(strings.HasSuffix(lineMasked, "{") || strings.HasSuffix(lineMasked, ";")) {
			continue
		}
		prefix := strings.TrimSpace(line[:open])
		for _, keyword := range []string{"static ", "inline ", "extern "} {
			for strings.HasPrefix(prefix, keyword) {
				prefix = strings.TrimSpace(prefix[len(keyword):])
			}
		}
		nameEnd := len(prefix)
		for nameEnd > 0 && isIdentByte(prefix[nameEnd-1]) {
			nameEnd--
		}
		name := prefix[nameEnd:]
		if !isCIdentifier(name) {
			continue
		}
		typePrefix := strings.TrimSpace(prefix[:nameEnd])
		if typePrefix == "" {
			continue
		}
		if _, rest, ok := consumeRenderedTypePrefix(typePrefix); !ok || strings.TrimSpace(rest) != "" {
			continue
		}
		close := matchingParen(lineMasked, open)
		if close <= open {
			continue
		}
		sig := readableFuncSignature{}
		for _, part := range splitTopLevelCommas(line[open+1 : close]) {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if part == "..." {
				sig.variadic = true
				continue
			}
			base, rest, ok := consumeRenderedBaseType(part)
			if !ok {
				continue
			}
			if _, info, ok := parseRenderedDeclPart(base, rest); ok {
				sig.params = append(sig.params, info)
			}
		}
		result[name] = sig
	}
	return result
}

func ctypeRenderedInfo(t *CType) renderedDeclInfo {
	if t == nil {
		return renderedDeclInfo{}
	}
	switch t.Kind {
	case TypePointer, TypeArray:
		return renderedDeclInfo{pointer: true}
	case TypeVoid:
		return renderedDeclInfo{voidBase: true}
	case TypeVec128:
		return renderedDeclInfo{v128: true}
	case TypeInt, TypeUInt, TypeBool:
		if t.Bits > 0 {
			return renderedDeclInfo{integer: true, bits: t.Bits, signed: t.Signed}
		}
		return renderedDeclInfo{integer: true}
	}
	return renderedDeclInfo{}
}

func funcdefRenderedInfo(t funcdefs.Type) renderedDeclInfo {
	switch t.Kind {
	case funcdefs.Pointer, funcdefs.String:
		return renderedDeclInfo{pointer: true}
	case funcdefs.Int, funcdefs.UInt:
		bits := int64(t.Bits)
		if bits == 0 {
			bits = 32
		}
		return renderedDeclInfo{integer: true, bits: bits}
	case funcdefs.Size:
		return renderedDeclInfo{integer: true, bits: 64}
	case funcdefs.Void:
		return renderedDeclInfo{voidBase: true}
	}
	return renderedDeclInfo{}
}

func readableCallParams(e *ssaEmitter, name string, sigs map[string]readableFuncSignature) ([]renderedDeclInfo, bool) {
	if sig, ok := sigs[name]; ok {
		return sig.params, true
	}
	if fn := e.modelExtern(name); fn != nil && len(fn.Params) > 0 {
		params := make([]renderedDeclInfo, len(fn.Params))
		for i, param := range fn.Params {
			params[i] = ctypeRenderedInfo(param.Type)
		}
		return params, true
	}
	base := debugName(name)
	for _, candidate := range []string{name, base} {
		if params, ok := e.p.fallbackExterns()[candidate]; ok && len(params) > 0 {
			out := make([]renderedDeclInfo, len(params))
			for i, param := range params {
				out[i] = ctypeRenderedInfo(param.Type)
			}
			return out, true
		}
	}
	for _, candidate := range []string{name, base} {
		if def, ok := symbol.Lookup(candidate); ok && len(def.Params) > 0 {
			out := make([]renderedDeclInfo, len(def.Params))
			for i, param := range def.Params {
				out[i] = funcdefRenderedInfo(param.Type)
			}
			return out, true
		}
	}
	return nil, false
}

func readableSkipPointerWrapped(expr string) bool {
	for _, prefix := range []string{
		"__reify_ptr(", "__reify_ptr_load(", "__reify_ptr_load_at(",
		"__reify_alias_ptr",
	} {
		if strings.HasPrefix(expr, prefix) {
			return true
		}
	}
	return false
}

func readableArgumentRanges(masked string, start, end int) [][2]int {
	var ranges [][2]int
	depthParen, depthBracket, depthBrace := 0, 0, 0
	argStart := start
	for i := start; i <= end; i++ {
		c := byte(',')
		if i < end {
			c = masked[i]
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
		case '{':
			depthBrace++
		case '}':
			if depthBrace > 0 {
				depthBrace--
			}
		}
		if c == ',' && depthParen == 0 && depthBracket == 0 && depthBrace == 0 {
			ranges = append(ranges, [2]int{argStart, i})
			argStart = i + 1
		}
	}
	if argStart < end && strings.TrimSpace(masked[argStart:end]) != "" {
		ranges = append(ranges, [2]int{argStart, end})
	}
	return ranges
}

// collectReadableCallArgumentEdits converts pointer/integer call arguments
// using the same pivot macros as the declarations. It only touches calls with
// known parameter types, and never wraps variadic trailing arguments.
func collectReadableCallArgumentEdits(e *ssaEmitter, text string) []textEdit {
	if e == nil || !e.readableC || e.p == nil || (e.p.bits != 32 && e.p.bits != 64) || e.isBigEndian() {
		return nil
	}
	spans := codeSpans(text)
	if len(spans) == 0 {
		return nil
	}
	masked := maskRenderedC(text, spans)
	scopes := parseRenderedDeclScopes(text, masked)
	if len(scopes) == 0 {
		return nil
	}
	sigs := parseRenderedFunctionParamSignatures(text, masked)
	returns := parseRenderedFunctionReturns(text, masked)
	paramCache := make(map[string][]renderedDeclInfo)
	var edits []textEdit
	for _, scope := range scopes {
		startOff := scope.start
		if nl := strings.IndexByte(masked[startOff:scope.end], '\n'); nl >= 0 {
			startOff += nl + 1
		}
		for pos := startOff; pos < scope.end; {
			if !isIdentByte(masked[pos]) {
				pos++
				continue
			}
			start := pos
			for pos < scope.end && isIdentByte(masked[pos]) {
				pos++
			}
			end := pos
			if start > 0 && (masked[start-1] == '.' || masked[start-1] == '>') {
				continue
			}
			name := masked[start:end]
			if name == "if" || name == "for" || name == "while" || name == "switch" || name == "return" || name == "sizeof" {
				continue
			}
			lineStart := strings.LastIndexByte(masked[:start], '\n') + 1
			if lineStart < startOff {
				lineStart = startOff
			}
			lineEnd := len(masked)
			if nl := strings.IndexByte(masked[start:scope.end], '\n'); nl >= 0 {
				lineEnd = start + nl
			}
			if readableDeclarationLine(strings.TrimSpace(masked[lineStart:lineEnd])) {
				pos = lineEnd
				continue
			}
			open := readableNextSignificant(masked, end, scope.end)
			if open < 0 || masked[open] != '(' {
				continue
			}
			close := matchingParen(masked, open)
			if close <= open || close >= scope.end {
				continue
			}
			params, ok := paramCache[name]
			if !ok {
				params, ok = readableCallParams(e, name, sigs)
				if !ok {
					paramCache[name] = nil
					continue
				}
				paramCache[name] = params
			}
			if len(params) == 0 {
				continue
			}
			ranges := readableArgumentRanges(masked, open+1, close)
			for argIndex, r := range ranges {
				if argIndex >= len(params) {
					break
				}
				info := params[argIndex]
				argStart, argEnd := r[0], r[1]
				for argStart < argEnd && (text[argStart] == ' ' || text[argStart] == '\t' || text[argStart] == '\n' || text[argStart] == '\r') {
					argStart++
				}
				for argEnd > argStart && (text[argEnd-1] == ' ' || text[argEnd-1] == '\t' || text[argEnd-1] == '\n' || text[argEnd-1] == '\r') {
					argEnd--
				}
				if argStart >= argEnd {
					continue
				}
				arg := text[argStart:argEnd]
				repl := ""
				switch {
				case info.pointer:
					if readableNullPointerText(arg) || strings.HasPrefix(arg, "\"") || readableSkipPointerWrapped(arg) {
						continue
					}
					if info.voidPointer && readablePointerLikeExpr(e, scopes, returns, argStart, arg) {
						continue
					}
					repl = "__reify_ptr(" + arg + ")"
				case info.integer && info.bits > 0 && !info.pointer && !info.v128 && (e.p.bits == 64 || e.p.bits == 32):
					if readablePointerLikeExpr(e, scopes, returns, argStart, arg) {
						macro := readablePtrBitsMacro(e)
						if e.p.bits == 64 && info.bits <= 32 {
							macro = "__reify_ptr_bits32"
						}
						repl = macro + "(" + arg + ")"
					}
				case info.v128 && e.p.bits == 64:
					if strings.HasPrefix(arg, "__reify_v128_") || readableSimpleIdentIsV128(scopes, argStart, arg) {
						continue
					}
					base := arg
					if readablePointerLikeExpr(e, scopes, returns, argStart, arg) {
						base = "__reify_ptr_bits(" + arg + ")"
					}
					repl = "__reify_v128_from_u64(" + base + ")"
				}
				if repl == "" {
					continue
				}
				edits = append(edits, textEdit{start: argStart, end: argEnd, text: repl})
			}
		}
	}
	return edits
}

func readableSimpleIdentIsV128(scopes []renderedDeclScope, pos int, expr string) bool {
	ident, ok := readableSimpleIdent(expr)
	if !ok {
		return false
	}
	for i := range scopes {
		if pos < scopes[i].start || (scopes[i].end > 0 && pos >= scopes[i].end) {
			continue
		}
		info, found := scopes[i].decls[ident]
		return found && info.v128
	}
	return false
}

func readableTopLevelTernary(s string) int {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		case '?':
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func readableTernaryColon(s string, start int) int {
	depth, nested := 0, 0
	for i := start; i < len(s); i++ {
		switch s[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		case '?':
			if depth == 0 {
				nested++
			}
		case ':':
			if depth == 0 {
				if nested == 0 {
					return i
				}
				nested--
			}
		}
	}
	return -1
}

// collectReadableFpBitOperandEdits reinterprets floating values used as
// operands of bitwise/shift operators as their raw bit patterns. C rejects
// these operators on float/double; generated IR often uses them for bitcasts.
func collectReadableFpBitOperandEdits(e *ssaEmitter, text string) []textEdit {
	if e == nil || !e.readableC || e.p == nil || (e.p.bits != 64 && e.p.bits != 32) || e.isBigEndian() {
		return nil
	}
	if !strings.ContainsAny(text, "&|^") {
		return nil
	}
	spans := codeSpans(text)
	if len(spans) == 0 {
		return nil
	}
	masked := maskRenderedC(text, spans)
	scopes := parseRenderedDeclScopes(text, masked)
	if len(scopes) == 0 {
		return nil
	}
	returns := parseRenderedFunctionReturns(text, masked)
	var edits []textEdit
	seen := map[int]bool{}
	add := func(start, end int, bits int64) {
		if start < 0 || end <= start || seen[start] {
			return
		}
		seen[start] = true
		fn := "__reify_fp_bits64"
		if bits == 32 {
			fn = "__reify_fp_bits32"
		}
		edits = append(edits, textEdit{start: start, end: end, text: fn + "(" + text[start:end] + ")"})
	}
	for _, scope := range scopes {
		startOff := scope.start
		if nl := strings.IndexByte(masked[startOff:scope.end], '\n'); nl >= 0 {
			startOff += nl + 1
		}
		for i := startOff; i < scope.end; i++ {
			c := masked[i]
			if c != '&' && c != '|' && c != '^' && c != '<' && c != '>' {
				continue
			}
			width := 1
			isShift := false
			if (c == '<' && i+1 < scope.end && masked[i+1] == '<') || (c == '>' && i+1 < scope.end && masked[i+1] == '>') {
				width = 2
				isShift = true
			}
			if isShift {
				if i+2 < scope.end && masked[i+2] == '=' {
					continue
				}
			} else if c == '&' || c == '|' || c == '^' {
				if i+1 < scope.end && (masked[i+1] == c || masked[i+1] == '=') {
					continue
				}
			} else {
				continue
			}
			if (c == '<' || c == '>') && !isShift {
				continue
			}
			lineStart := strings.LastIndexByte(masked[:i], '\n') + 1
			lineEnd := scope.end
			if nl := strings.IndexByte(masked[i:scope.end], '\n'); nl >= 0 {
				lineEnd = i + nl
			}
			if readableDeclarationLine(strings.TrimSpace(masked[lineStart:lineEnd])) {
				continue
			}
			// Avoid treating unary & and * as binary operators.
			if c == '&' {
				prev := readablePrevSignificant(masked, i, startOff)
				if prev < 0 || !readablePrevOperandEnd(masked, prev, startOff) {
					continue
				}
			}
			if lstart, lend, bits := readableFloatOperandLeft(e, text, masked, scope, returns, i, startOff); bits > 0 {
				add(lstart, lend, bits)
			}
			if rstart, rend, bits := readableFloatOperandRight(e, text, masked, scope, returns, i+width, lineEnd); bits > 0 {
				add(rstart, rend, bits)
			}
			i += width - 1
		}
	}
	return edits
}

func readableFloatCallBits(e *ssaEmitter, name string) int64 {
	if e == nil || name == "" {
		return 0
	}
	if desc := e.modelExtern(name); desc != nil && desc.Return != nil && desc.Return.Kind == TypeFloat {
		if desc.Return.Bits == 32 {
			return 32
		}
		return 64
	}
	if rt := e.callReturns[name]; rt != nil && rt.Kind == TypeFloat {
		if rt.Bits == 32 {
			return 32
		}
		return 64
	}
	if rt := e.callReturns[e.emittedName(name)]; rt != nil && rt.Kind == TypeFloat {
		if rt.Bits == 32 {
			return 32
		}
		return 64
	}
	if def, ok := symbol.Lookup(name); ok && def.Return.Kind == symbol.Float {
		return 64
	}
	return 0
}

func readableFloatOperandText(e *ssaEmitter, text string, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, pos int, expr string) int64 {
	expr = strings.TrimSpace(expr)
	for strings.HasPrefix(expr, "(") && matchingParen(expr, 0) == len(expr)-1 {
		expr = strings.TrimSpace(expr[1 : len(expr)-1])
	}
	if expr == "" {
		return 0
	}
	if ident, ok := readableSimpleIdent(expr); ok {
		if info, found := lookupRenderedDecl(scopes, pos, ident, nil); found && info.floatBits > 0 {
			return info.floatBits
		}
		return 0
	}
	if open := strings.IndexByte(expr, '('); open > 0 && isCIdentifier(strings.TrimSpace(expr[:open])) && matchingParen(expr, open) == len(expr)-1 {
		name := strings.TrimSpace(expr[:open])
		if info, ok := returns[name]; ok && info.floatBits > 0 {
			return info.floatBits
		}
		if bits := readableFloatCallBits(e, name); bits > 0 {
			return bits
		}
	}
	if strings.HasPrefix(expr, "(__reify_fp_bits32") || strings.HasPrefix(expr, "(__reify_fp_bits64") {
		return 0
	}
	if strings.Contains(expr, ".f64[") || strings.Contains(expr, "_f64") {
		return 64
	}
	if strings.Contains(expr, ".f32[") || strings.Contains(expr, "_f32") {
		return 32
	}
	if strings.HasPrefix(expr, "(float)") {
		return 32
	}
	if strings.HasPrefix(expr, "(double)") {
		return 64
	}
	hasFloat := false
	for i := 0; i < len(expr); i++ {
		if expr[i] == '.' && i > 0 && i+1 < len(expr) && expr[i-1] >= '0' && expr[i-1] <= '9' && expr[i+1] >= '0' && expr[i+1] <= '9' {
			hasFloat = true
			break
		}
		if (expr[i] == 'e' || expr[i] == 'E') && i > 0 && i+1 < len(expr) &&
			(expr[i-1] >= '0' && expr[i-1] <= '9') && (expr[i+1] == '+' || expr[i+1] == '-' || expr[i+1] >= '0' && expr[i+1] <= '9') {
			hasFloat = true
			break
		}
	}
	if !hasFloat {
		return 0
	}
	if strings.HasSuffix(strings.TrimSpace(expr), "f") {
		return 32
	}
	return 64
}

func readableFloatOperandLeft(e *ssaEmitter, text, masked string, scope renderedDeclScope, returns map[string]renderedDeclInfo, op, floor int) (int, int, int64) {
	pos := readablePrevSignificant(masked, op, floor)
	if pos < 0 {
		return 0, 0, 0
	}
	end := pos + 1
	start := pos
	if masked[pos] == ')' {
		open := matchingParenBackward(masked, pos)
		if open < 0 || open < floor {
			return 0, 0, 0
		}
		prev := readablePrevSignificant(masked, open, floor)
		if prev >= 0 && isIdentByte(masked[prev]) {
			start = prev
			for start > floor && isIdentByte(masked[start-1]) {
				start--
			}
			if bits := readableFloatOperandText(e, text, []renderedDeclScope{scope}, returns, start, text[start:end]); bits > 0 {
				return start, end, bits
			}
			return 0, 0, 0
		}
		if prev >= 0 && (masked[prev] == ']' || masked[prev] == ')') {
			return 0, 0, 0
		}
		start = open
		if bits := readableFloatOperandText(e, text, []renderedDeclScope{scope}, returns, start, text[start:end]); bits > 0 {
			return start, end, bits
		}
		return 0, 0, 0
	}
	for start > floor && isIdentByte(masked[start-1]) {
		start--
	}
	if start == end {
		if (masked[pos] >= '0' && masked[pos] <= '9') || masked[pos] == '.' {
			for start > floor && (isIdentByte(masked[start-1]) || masked[start-1] == '.') {
				start--
			}
		} else {
			return 0, 0, 0
		}
	}
	if bits := readableFloatOperandText(e, text, []renderedDeclScope{scope}, returns, start, text[start:end]); bits > 0 {
		return start, end, bits
	}
	return 0, 0, 0
}

func readableFloatOperandRight(e *ssaEmitter, text, masked string, scope renderedDeclScope, returns map[string]renderedDeclInfo, pos, limit int) (int, int, int64) {
	pos = readableNextSignificant(masked, pos, limit)
	if pos < 0 {
		return 0, 0, 0
	}
	if masked[pos] == '(' {
		close := matchingParen(masked, pos)
		if close <= pos || close > limit {
			return 0, 0, 0
		}
		end := close + 1
		for end < limit {
			if masked[end] == '.' || (masked[end] == '-' && end+1 < limit && masked[end+1] == '>') {
				q := end + 1
				if masked[end] == '-' {
					q++
				}
				for q < limit && isIdentByte(masked[q]) {
					q++
				}
				if q == end+1 || (masked[end] == '-' && q == end+2) {
					break
				}
				end = q
				continue
			}
			if masked[end] == '[' {
				depth := 1
				q := end + 1
				for q < limit && depth > 0 {
					switch masked[q] {
					case '[':
						depth++
					case ']':
						depth--
					}
					q++
				}
				if depth != 0 {
					break
				}
				end = q
				continue
			}
			break
		}
		if bits := readableFloatOperandText(e, text, []renderedDeclScope{scope}, returns, pos, text[pos:end]); bits > 0 {
			return pos, end, bits
		}
		return 0, 0, 0
	}
	start := pos
	for pos < limit && isIdentByte(masked[pos]) {
		pos++
	}
	if pos == start {
		if (masked[start] >= '0' && masked[start] <= '9') || masked[start] == '.' {
			for pos < limit && (isIdentByte(masked[pos]) || masked[pos] == '.') {
				pos++
			}
		} else {
			return 0, 0, 0
		}
	}
	if bits := readableFloatOperandText(e, text, []renderedDeclScope{scope}, returns, start, text[start:pos]); bits > 0 {
		return start, pos, bits
	}
	return 0, 0, 0
}
