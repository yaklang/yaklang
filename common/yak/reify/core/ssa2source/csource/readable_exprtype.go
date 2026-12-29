package csource

import (
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// renderedIntegerLiteralInfo reports the C type an integer literal has before
// any surrounding cast. Suffixless small literals are signed int, not uint64_t.
func renderedIntegerLiteralInfo(raw string) (renderedDeclInfo, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || s[0] < '0' || s[0] > '9' {
		return renderedDeclInfo{}, false
	}
	i := 0
	base := 10
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		base = 16
		i = 2
	} else if strings.HasPrefix(s, "0b") || strings.HasPrefix(s, "0B") {
		base = 2
		i = 2
	} else if len(s) > 1 && s[0] == '0' {
		base = 8
		i = 1
	}
	digitStart := i
	for i < len(s) {
		c := s[i]
		ok := false
		switch base {
		case 16:
			ok = (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		case 10:
			ok = c >= '0' && c <= '9'
		case 8:
			ok = c >= '0' && c <= '7'
		case 2:
			ok = c == '0' || c == '1'
		}
		if !ok {
			break
		}
		i++
	}
	if i == digitStart {
		return renderedDeclInfo{}, false
	}
	digits := s[:i]
	hasU, lCount := false, 0
	for ; i < len(s); i++ {
		switch s[i] {
		case 'u', 'U':
			hasU = true
		case 'l', 'L':
			lCount++
		default:
			return renderedDeclInfo{}, false
		}
	}
	clean := strings.TrimRight(strings.TrimLeft(digits, "0"), "")
	if clean == "" {
		clean = "0"
	}
	if base == 16 || base == 8 || base == 2 {
		clean = strings.TrimPrefix(strings.TrimPrefix(clean, "0x"), "0X")
	}
	value, err := strconv.ParseUint(clean, base, 64)
	if err != nil {
		return renderedDeclInfo{}, false
	}
	info := renderedDeclInfo{integer: true}
	if hasU && lCount > 0 {
		info.bits, info.signed = 64, false
		return info, true
	}
	if hasU {
		if value > 0xffffffff || (base != 10 && value > 0xffffffff) {
			info.bits = 64
		} else {
			info.bits = 32
		}
		info.signed = false
		return info, true
	}
	if lCount > 0 {
		info.bits = 64
		info.signed = value <= 0x7fffffffffffffff
		return info, true
	}
	if base == 10 {
		if value <= 0x7fffffff {
			info.bits, info.signed = 32, true
		} else if value <= 0x7fffffffffffffff {
			info.bits, info.signed = 64, true
		} else {
			info.bits, info.signed = 64, false
		}
		return info, true
	}
	switch {
	case value <= 0x7fffffff:
		info.bits, info.signed = 32, true
	case value <= 0xffffffff:
		info.bits, info.signed = 32, false
	case value <= 0x7fffffffffffffff:
		info.bits, info.signed = 64, true
	default:
		info.bits, info.signed = 64, false
	}
	return info, true
}

// renderedPointerInfo returns the rendered C pointer shape of an expression,
// using only declarations and types present in the generated text. It is used
// by readable passes to avoid wrapping values that C already converts
// implicitly.
func renderedPointerInfo(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, pos int, expr string) (renderedDeclInfo, bool) {
	s := strings.TrimSpace(expr)
	if s == "" {
		return renderedDeclInfo{}, false
	}
	for strings.HasPrefix(s, "(") && matchingParen(s, 0) == len(s)-1 {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if s == "" {
		return renderedDeclInfo{}, false
	}
	if strings.HasPrefix(s, "\"") {
		return renderedDeclInfo{pointer: true, pointerDepth: 1, typeTag: "char"}, true
	}
	if strings.HasPrefix(s, "'") {
		return renderedDeclInfo{integer: true, bits: 32}, true
	}
	if s[0] == '&' && !strings.HasPrefix(s, "&&") {
		inner := strings.TrimPrefix(s, "&")
		if info, ok := renderedPointerInfo(e, scopes, returns, pos, inner); ok && info.pointer {
			if info.pointerDepth <= 0 {
				info.pointerDepth = 1
			}
			info.pointerDepth++
			info.voidPointer = false
			return info, true
		}
		return renderedDeclInfo{pointer: true, pointerDepth: 1}, true
	}
	if q := readableTopLevelTernary(s); q >= 0 {
		colon := readableTernaryColon(s, q+1)
		if colon > q {
			leftText := strings.TrimSpace(s[q+1 : colon])
			rightText := strings.TrimSpace(s[colon+1:])
			left, lok := renderedPointerInfo(e, scopes, returns, pos, leftText)
			right, rok := renderedPointerInfo(e, scopes, returns, pos, rightText)
			if lok && left.pointer && rok && right.pointer && renderedPointerTypesCompatible(left, right) {
				if left.voidPointer {
					return left, true
				}
				if right.voidPointer {
					return right, true
				}
				return left, true
			}
			if lok && left.pointer && readableNullPointerText(rightText) {
				return left, true
			}
			if rok && right.pointer && readableNullPointerText(leftText) {
				return right, true
			}
			return renderedDeclInfo{}, false
		}
	}
	if op := readableTopLevelAddSubIndex(s); op > 0 {
		leftText := strings.TrimSpace(s[:op])
		rightText := strings.TrimSpace(s[op+1:])
		left, lok := renderedPointerInfo(e, scopes, returns, pos, leftText)
		right, rok := renderedPointerInfo(e, scopes, returns, pos, rightText)
		leftPtr := lok && left.pointer
		rightPtr := rok && right.pointer
		if leftPtr && rightPtr {
			if s[op] == '-' {
				return renderedDeclInfo{integer: true, bits: 64}, true
			}
			return renderedDeclInfo{}, false
		}
		if leftPtr {
			if rok && !rightPtr && right.integer {
				return left, true
			}
			return renderedDeclInfo{}, false
		}
		if rightPtr && s[op] == '+' {
			if lok && !leftPtr && left.integer {
				return right, true
			}
			return renderedDeclInfo{}, false
		}
	}
	if strings.HasPrefix(s, "*") && !strings.HasPrefix(s, "**") {
		inner := strings.TrimSpace(s[1:])
		if info, ok := renderedPointerInfo(e, scopes, returns, pos, inner); ok && info.pointer {
			depth := info.pointerDepth
			if depth <= 0 {
				depth = 1
			}
			if depth >= 2 {
				result := renderedDeclInfo{pointer: true, pointerDepth: depth - 1, typeTag: info.typeTag}
				result.voidPointer = depth-1 == 1 && info.typeTag == "void"
				return result, true
			}
			result := renderedDeclInfo{typeTag: info.typeTag}
			if scalar, ok := renderedBaseScalar(info.typeTag); ok {
				result = scalar
				result.typeTag = info.typeTag
			}
			return result, true
		}
		return renderedDeclInfo{}, false
	}
	if s[0] == '(' {
		if close := matchingParen(s, 0); close > 0 {
			token := strings.TrimSpace(s[1:close])
			if info, rest, ok := consumeRenderedTypePrefix(token); ok && strings.TrimSpace(rest) == "" {
				if info.pointer {
					return info, true
				}
				if info.integer || info.voidBase || info.v128 || info.floatBits > 0 {
					if info.typeTag == "" {
						info.typeTag = token
					}
					return info, true
				}
			}
		}
	}
	if strings.HasPrefix(s, "__reify_") {
		nameEnd := 0
		for nameEnd < len(s) && isIdentByte(s[nameEnd]) {
			nameEnd++
		}
		name := s[:nameEnd]
		q := nameEnd
		for q < len(s) && (s[q] == ' ' || s[q] == '\t') {
			q++
		}
		if q < len(s) && s[q] == '(' {
			close := matchingParen(s, q)
			if close > q {
				switch {
				case name == "__reify_ptr":
					return renderedDeclInfo{pointer: true, pointerDepth: 1, typeTag: "void", voidPointer: true}, true
				case name == "__reify_char_ptr":
					return renderedDeclInfo{pointer: true, pointerDepth: 1, typeTag: "char"}, true
				case name == "__reify_byte_ptr":
					return renderedDeclInfo{pointer: true, pointerDepth: 1, typeTag: "uint8_t"}, true
				case strings.HasPrefix(name, "__reify_ptr_struct_"):
					return renderedDeclInfo{pointer: true, pointerDepth: 1, typeTag: "struct " + strings.TrimPrefix(name, "__reify_ptr_struct_")}, true
				case name == "__reify_ptr_load" || name == "__reify_ptr_load_at" || name == "__reify_alias_ptr":
					return renderedDeclInfo{pointer: true, pointerDepth: 1, typeTag: "void", voidPointer: true}, true
				case name == "__reify_ptr_bits":
					return renderedDeclInfo{integer: true, bits: 64}, true
				case name == "__reify_ptr_bits32":
					return renderedDeclInfo{integer: true, bits: 32}, true
				case name == "__reify_load_u8" || name == "__reify_load_u16" || name == "__reify_load_u32" || name == "__reify_load_u64":
					bits := int64(64)
					switch {
					case strings.HasSuffix(name, "u8"):
						bits = 8
					case strings.HasSuffix(name, "u16"):
						bits = 16
					case strings.HasSuffix(name, "u32"):
						bits = 32
					}
					return renderedDeclInfo{integer: true, bits: bits}, true
				case name == "__reify_v128_to_u64":
					return renderedDeclInfo{integer: true, bits: 64}, true
				case name == "__reify_v128_to_u32" || name == "__reify_v128_movmskb":
					return renderedDeclInfo{integer: true, bits: 32}, true
				case strings.Contains(name, "__reify_v128_pextr_"):
					bits := int64(64)
					switch {
					case strings.HasSuffix(name, "_u8"):
						bits = 8
					case strings.HasSuffix(name, "_u16"):
						bits = 16
					case strings.HasSuffix(name, "_u32"):
						bits = 32
					}
					return renderedDeclInfo{integer: true, bits: bits}, true
				case strings.HasPrefix(name, "__reify_v128_"):
					return renderedDeclInfo{v128: true}, true
				case name == "__reify_fp_bits64":
					return renderedDeclInfo{integer: true, bits: 64}, true
				case name == "__reify_fp_bits32":
					return renderedDeclInfo{integer: true, bits: 32}, true
				case name == "__reify_p32":
					return renderedDeclInfo{integer: true, bits: 64}, true
				}
				if info, ok := returns[name]; ok {
					if info.pointer {
						if info.pointerDepth <= 0 {
							info.pointerDepth = 1
						}
						return info, true
					}
					if info.integer || info.v128 || info.voidBase || info.floatBits > 0 {
						return info, true
					}
				}
				if fn := e.modelExtern(name); fn != nil && fn.Return != nil {
					return ctypeRenderedInfo(fn.Return), true
				}
				for _, candidate := range []string{name, debugName(name)} {
					if def, ok := symbolLookupPointer(candidate); ok {
						return def, true
					}
				}
				return renderedDeclInfo{}, false
			}
		}
	}
	if identEnd := leadingIdentifierEnd(s); identEnd > 0 && identEnd < len(s) {
		q := identEnd
		for q < len(s) && isWrapSpace(s[q]) {
			q++
		}
		if q < len(s) && s[q] == '(' && matchingParen(s, q) == len(s)-1 {
			name := s[:identEnd]
			if info, ok := returns[name]; ok {
				if info.pointer && info.pointerDepth <= 0 {
					info.pointerDepth = 1
				}
				if info.pointer || info.integer || info.v128 || info.voidBase || info.floatBits > 0 {
					return info, true
				}
			}
			if e != nil && e.model != nil {
				if fn := e.modelExtern(name); fn != nil && fn.Return != nil {
					info := ctypeRenderedInfo(fn.Return)
					if info.pointer || info.integer || info.v128 || info.voidBase || info.floatBits > 0 {
						return info, true
					}
				}
			}
		}
	}
	if strings.HasPrefix(s, "__reify_data_") {
		return renderedDeclInfo{pointer: true, pointerDepth: 1, typeTag: "uint8_t"}, true
	}
	if ident, ok := readableSimpleIdent(s); ok {
		if ident == "frame" {
			return renderedDeclInfo{pointer: true, pointerDepth: 1, typeTag: "uint8_t"}, true
		}
		if ident == "NULL" {
			return renderedDeclInfo{pointer: true, pointerDepth: 1, typeTag: "void", voidPointer: true}, true
		}
		if info, found := lookupRenderedDecl(scopes, pos, ident, e.declNameTypes); found {
			if info.pointer && info.pointerDepth <= 0 {
				info.pointerDepth = 1
			}
			return info, true
		}
		if strings.HasSuffix(ident, "_ptr") {
			return renderedDeclInfo{pointer: true, pointerDepth: 1}, true
		}
		if s[0] >= '0' && s[0] <= '9' {
			return renderedDeclInfo{integer: true, bits: 64}, true
		}
		return renderedDeclInfo{}, false
	}
	if s[0] >= '0' && s[0] <= '9' {
		if info, ok := renderedIntegerLiteralInfo(s); ok {
			return info, true
		}
		return renderedDeclInfo{integer: true, bits: 64}, true
	}
	// Member access at the tail: prefer the recovered struct definition in
	// the generated header before falling back to the field-name suffix.
	if info, ok := readableFieldAccessDeclInfo(e, scopes, pos, s, 0); ok {
		if info.pointer || info.integer || info.v128 || info.floatBits > 0 || info.typeTag != "" {
			return info, true
		}
	}
	if idx := strings.LastIndex(s, "->"); idx >= 0 {
		field := strings.TrimSpace(s[idx+2:])
		if strings.HasSuffix(field, "_ptr") {
			tag := ""
			if strings.HasSuffix(field, "_char_ptr") {
				tag = "char"
			} else if strings.HasSuffix(field, "_u8_ptr") {
				tag = "uint8_t"
			}
			return renderedDeclInfo{pointer: true, pointerDepth: 1, typeTag: tag}, true
		}
		if field != "" && isCIdentifier(field) {
			return renderedDeclInfo{}, true
		}
	}
	if idx := strings.LastIndex(s, "."); idx >= 0 {
		field := strings.TrimSpace(s[idx+1:])
		if strings.HasSuffix(field, "_ptr") {
			tag := ""
			if strings.HasSuffix(field, "_char_ptr") {
				tag = "char"
			}
			return renderedDeclInfo{pointer: true, pointerDepth: 1, typeTag: tag}, true
		}
		if field != "" && isCIdentifier(field) {
			return renderedDeclInfo{}, true
		}
	}
	return renderedDeclInfo{}, false
}

func symbolLookupPointer(name string) (renderedDeclInfo, bool) {
	def, ok := symbol.Lookup(name)
	if !ok {
		return renderedDeclInfo{}, false
	}
	if def.Return.IsPointer() || def.Return.IsString() {
		return renderedDeclInfo{pointer: true, pointerDepth: 1}, true
	}
	return renderedDeclInfo{}, false
}

func renderedPointerTypesCompatible(target, source renderedDeclInfo) bool {
	if !target.pointer || !source.pointer {
		return false
	}
	if source.voidPointer {
		return true
	}
	if target.voidPointer {
		return false
	}
	if target.typeTag == "" || source.typeTag == "" || target.typeTag != source.typeTag {
		return false
	}
	td, sd := target.pointerDepth, source.pointerDepth
	if td <= 0 {
		td = 1
	}
	if sd <= 0 {
		sd = 1
	}
	return td == sd
}

func renderedExprPointerLike(e *ssaEmitter, scopes []renderedDeclScope, returns map[string]renderedDeclInfo, pos int, expr string) bool {
	if info, ok := renderedPointerInfo(e, scopes, returns, pos, expr); ok && info.pointer {
		return true
	}
	return readablePointerLikeExpr(e, scopes, returns, pos, expr)
}
