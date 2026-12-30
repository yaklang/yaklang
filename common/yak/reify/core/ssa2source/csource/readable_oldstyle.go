package csource

import (
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// collectReadableOldStyleCallArgEdits removes pointer pivot wrappers from
// arguments of declarations with unspecified parameters. C accepts the actual
// pointer value there without a prototype conversion, so the wrapper adds no
// information and hides the real type.
func collectReadableOldStyleCallArgEdits(e *ssaEmitter, text string) []textEdit {
	if e == nil || !e.readableC || e.p == nil || e.p.bits != 64 || e.isBigEndian() {
		return nil
	}
	spans, masked := e.readableTextInfo(text)
	if len(spans) == 0 {
		return nil
	}
	sigs := e.readableFunctionParamSignatures(text, masked)
	oldStyle := make(map[string]bool)
	for name, sig := range sigs {
		if sig.oldStyle {
			oldStyle[name] = true
		}
	}
	// A fallback declaration may be empty, but a standard header or an
	// explicit prototype can still constrain the call in C. Keep wrappers on
	// those callees so Clang does not reject the argument conversion.
	addOldStyle := func(name string) {
		if sig, ok := sigs[name]; ok && !sig.oldStyle {
			return
		}
		if renderedExternHasTypedDeclaration(e, name) {
			return
		}
		oldStyle[name] = true
	}
	for _, name := range e.wordExterns {
		addOldStyle(name)
	}
	if e.externDecls != nil {
		for name, decl := range e.externDecls {
			if strings.HasSuffix(decl, "|") {
				addOldStyle(name)
			}
		}
	}
	if len(oldStyle) == 0 {
		return nil
	}
	scopes := e.readableDeclScopes(text, masked)
	if len(scopes) == 0 {
		return nil
	}
	returns := e.readableFunctionReturns(text, masked)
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
			if !oldStyle[masked[start:pos]] {
				continue
			}
			if start > 0 && (masked[start-1] == '.' || masked[start-1] == '>') {
				continue
			}
			open := readableNextSignificant(masked, pos, scope.end)
			if open < 0 || masked[open] != '(' {
				continue
			}
			close := matchingParenMasked(masked, open)
			if close <= open || close >= scope.end {
				continue
			}
			for _, r := range readableArgumentRanges(masked, open+1, close) {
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
				inner, ok := unwrapOldStylePointerArg(e, scopes, returns, argStart, arg)
				if !ok || inner == arg {
					continue
				}
				edits = append(edits, textEdit{start: argStart, end: argEnd, text: inner})
			}
			// Continue inside the argument list so nested old-style calls are
			// handled too; overlapping edits are rejected by the pipeline.
			if open+1 > pos {
				pos = open + 1
			}
		}
	}
	return edits
}

func renderedExternHasTypedDeclaration(e *ssaEmitter, name string) bool {
	if headerExterns[name] || cppRuntimeShimArity(name) >= 0 {
		return true
	}
	if e != nil {
		if fn := e.modelExtern(name); fn != nil && len(fn.Params) > 0 {
			return true
		}
	}
	if def, ok := symbol.Lookup(name); ok && len(def.Params) > 0 {
		return true
	}
	for _, use := range headerUses {
		if !use.functions {
			continue
		}
		for _, candidate := range use.names {
			if candidate == name {
				return true
			}
		}
	}
	for _, entry := range stdlibExterns {
		if entry.name == name {
			return true
		}
	}
	return false
}

func unwrapOldStylePointerArg(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, pos int, arg string) (string, bool) {
	s := strings.TrimSpace(arg)
	if s == "" || !strings.HasPrefix(s, "__reify_") {
		return "", false
	}
	nameEnd := 0
	for nameEnd < len(s) && isIdentByte(s[nameEnd]) {
		nameEnd++
	}
	name := s[:nameEnd]
	switch {
	case name == "__reify_ptr", name == "__reify_char_ptr", name == "__reify_byte_ptr",
		strings.HasPrefix(name, "__reify_ptr_struct_"),
		name == "__reify_ptr_load", name == "__reify_ptr_load_at",
		name == "__reify_ptr_bits":
	default:
		return "", false
	}
	q := nameEnd
	for q < len(s) && (s[q] == ' ' || s[q] == '\t') {
		q++
	}
	if q >= len(s) || s[q] != '(' {
		return "", false
	}
	close := matchingParen(s, q)
	if close != len(s)-1 {
		return "", false
	}
	inner := strings.TrimSpace(s[q+1 : close])
	if inner == "" || inner == s {
		return "", false
	}
	// Only remove a value-preserving full-width wrapper. Truncating helpers
	// and narrow integer operands would change the ABI word passed.
	if name == "__reify_ptr_bits" {
		if !readableOldStyleFullWidth(e, scopes, returns, pos, inner) {
			return "", false
		}
		return inner, true
	}
	if readableOldStylePointerExpr(e, scopes, returns, pos, inner) ||
		readableOldStyleFullWidth(e, scopes, returns, pos, inner) {
		return inner, true
	}
	return "", false
}

func readableOldStylePointerExpr(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, pos int, expr string) bool {
	if info, ok := renderedPointerInfo(e, scopes, returns, pos, expr); ok {
		return info.pointer
	}
	return readablePointerLikeExpr(e, scopes, returns, pos, expr)
}

func readableOldStyleFullWidth(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, pos int, expr string) bool {
	s := strings.TrimSpace(expr)
	for strings.HasPrefix(s, "(") && matchingParen(s, 0) == len(s)-1 {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if s == "" {
		return false
	}
	if info, ok := renderedPointerInfo(e, scopes, returns, pos, s); ok {
		if info.pointer || info.integer && info.bits >= 64 {
			return true
		}
		return false
	}
	// Positive 64-bit hex/decimal literal or NULL keeps the same bits.
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		digits := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(s, "ULL"), "UL"), "LL"), "U")
		return digits != "" && !strings.HasPrefix(digits, "0x-")
	}
	if s == "0" || s == "NULL" || s == "0ULL" || s == "0UL" {
		return true
	}
	return false
}
