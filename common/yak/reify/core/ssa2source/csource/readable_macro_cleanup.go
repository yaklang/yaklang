package csource

import "strings"

func macroNameEnd(s string, start int) int {
	i := start
	for i < len(s) {
		c := s[i]
		if c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			i++
			continue
		}
		break
	}
	return i
}

func macroSkipSpace(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r') {
		i++
	}
	return i
}

func macroPointerCategory(name string) int {
	switch name {
	case "__reify_ptr":
		return 1
	case "__reify_char_ptr", "__reify_byte_ptr":
		return 2
	case "__reify_ptr_bits":
		return 3
	case "__reify_ptr_bits32":
		return 4
	}
	if strings.HasPrefix(name, "__reify_ptr_struct_") {
		return 5
	}
	return 0
}

func macroEmitterIs64(e *ssaEmitter) bool {
	return e == nil || e.p == nil || e.p.bits == 64
}

// collectReadableMacroCleanupEdits removes nested pointer-wrapper macros.
// The wrappers cast through uintptr_t, so an outer cast around another cast
// preserves the same bits; removing the redundant layer does not change C
// semantics and makes the actual pointer types visible.
func collectReadableMacroCleanupEdits(e *ssaEmitter, text string) []textEdit {
	masked := cleanupCodeMasked(text, e)
	var edits []textEdit
	for i := 0; i+len("__reify_") <= len(masked); {
		idx := strings.Index(masked[i:], "__reify_")
		if idx < 0 {
			break
		}
		start := i + idx
		nameEnd := macroNameEnd(masked, start)
		outerName := masked[start:nameEnd]
		outerCat := macroPointerCategory(outerName)
		outerOpen := macroSkipSpace(masked, nameEnd)
		if outerOpen >= len(masked) || masked[outerOpen] != '(' {
			i = nameEnd
			continue
		}
		outerClose := matchingParenMasked(masked, outerOpen)
		if outerClose < 0 {
			i = nameEnd
			continue
		}
		if indices, ok := macroAddressArgIndices(outerName); ok {
			ranges := readableArgumentRanges(masked, outerOpen+1, outerClose)
			produced := false
			for _, index := range indices {
				if index >= len(ranges) {
					continue
				}
				r := ranges[index]
				argStart, argEnd := r[0], r[1]
				for argStart < argEnd && (text[argStart] == ' ' || text[argStart] == '\t' || text[argStart] == '\n' || text[argStart] == '\r') {
					argStart++
				}
				for argEnd > argStart && (text[argEnd-1] == ' ' || text[argEnd-1] == '\t' || text[argEnd-1] == '\n' || text[argEnd-1] == '\r') {
					argEnd--
				}
				if argStart >= argEnd || !strings.HasPrefix(text[argStart:], "__reify_") {
					continue
				}
				innerEnd := macroNameEnd(text, argStart)
				innerName := text[argStart:innerEnd]
				if !macroAddressCastWrapperAllowed(innerName, macroEmitterIs64(e)) {
					continue
				}
				open := macroSkipSpace(text, innerEnd)
				if open >= argEnd || text[open] != '(' {
					continue
				}
				close := matchingParen(text, open)
				if close < 0 || close+1 != argEnd {
					continue
				}
				inner := strings.TrimSpace(text[open+1 : close])
				if inner == "" {
					continue
				}
				edits = append(edits, textEdit{start: argStart, end: argEnd, text: inner})
				produced = true
			}
			if produced {
				i = outerClose + 1
				continue
			}
		}
		if outerCat == 0 {
			i = nameEnd
			continue
		}
		innerStart := macroSkipSpace(masked, outerOpen+1)
		if !strings.HasPrefix(masked[innerStart:], "__reify_") {
			i = outerClose + 1
			continue
		}
		innerNameEnd := macroNameEnd(masked, innerStart)
		innerName := masked[innerStart:innerNameEnd]
		innerCat := macroPointerCategory(innerName)
		if innerCat == 0 {
			i = outerClose + 1
			continue
		}
		innerOpen := macroSkipSpace(masked, innerNameEnd)
		if innerOpen >= len(masked) || masked[innerOpen] != '(' {
			i = outerClose + 1
			continue
		}
		innerClose := matchingParenMasked(masked, innerOpen)
		if innerClose < 0 || macroSkipSpace(masked, innerClose+1) != outerClose {
			i = outerClose + 1
			continue
		}
		innerArg := text[innerOpen+1 : innerClose]
		replacement := ""
		is64 := macroEmitterIs64(e)
		switch {
		case outerName == "__reify_ptr" && (innerName == "__reify_ptr_load" || innerName == "__reify_ptr_load_at"):
			replacement = text[innerStart : innerClose+1]
		case outerName == innerName:
			replacement = text[innerStart : innerClose+1]
		case outerCat == 1 && (innerCat == 2 || innerCat == 5):
			// void* around a typed pointer loses no bits and is implicit in C.
			replacement = text[innerStart : innerClose+1]
		case outerCat == 1 && innerName == "__reify_ptr_bits" && is64:
			replacement = "__reify_ptr(" + innerArg + ")"
		case outerCat == 3 && (innerCat == 1 || innerCat == 2 || innerCat == 5) && is64:
			replacement = "__reify_ptr_bits(" + innerArg + ")"
		case outerCat == 3 && innerCat == 3 && is64:
			replacement = "__reify_ptr_bits(" + innerArg + ")"
		case outerCat == 2 && (innerCat == 1 || innerCat == 2) && is64:
			replacement = outerName + "(" + innerArg + ")"
		case outerCat == 5 && (innerCat == 1 || innerCat == 2 || innerCat == 5) && is64:
			replacement = outerName + "(" + innerArg + ")"
		case outerCat == 2 && innerCat == 3 && is64:
			replacement = outerName + "(" + innerArg + ")"
		case outerCat == 5 && innerCat == 3 && is64:
			replacement = outerName + "(" + innerArg + ")"
		default:
			i = outerClose + 1
			continue
		}
		if replacement != "" && replacement != text[start:outerClose+1] {
			edits = append(edits, textEdit{start: start, end: outerClose + 1, text: replacement})
		}
		i = outerClose + 1
	}
	return edits
}

func macroAddressArgIndices(name string) ([]int, bool) {
	switch name {
	case "__reify_load_u8", "__reify_load_u16", "__reify_load_u32", "__reify_load_u64",
		"__reify_store_u8", "__reify_store_u16", "__reify_store_u32", "__reify_store_u64",
		"__reify_ptr_load", "__reify_ptr_store",
		"__reify_ptr_load_at", "__reify_ptr_store_at",
		"__reify_load_u8_at", "__reify_load_u16_at", "__reify_load_u32_at", "__reify_load_u64_at",
		"__reify_store_u8_at", "__reify_store_u16_at", "__reify_store_u32_at", "__reify_store_u64_at",
		"__reify_v128_load", "__reify_v128_store":
		return []int{0}, true
	}
	return nil, false
}

func macroAddressCastWrapperAllowed(name string, is64 bool) bool {
	switch name {
	case "__reify_ptr", "__reify_char_ptr", "__reify_byte_ptr":
		return true
	case "__reify_ptr_bits":
		return is64
	}
	return strings.HasPrefix(name, "__reify_ptr_struct_")
}
