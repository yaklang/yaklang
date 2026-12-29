package csource

import "strings"

// collectReadableNativeMacroEdits lowers the small readable helper macros to
// equivalent native C expressions. The helpers remain in the prelude for
// generated prototypes and corner cases, but ordinary expressions read better
// as casts, dereferences, and assignments.
func collectReadableNativeMacroEdits(_ *ssaEmitter, text string) []textEdit {
	if !strings.Contains(text, "__reify_") {
		return nil
	}
	lowered := expandReadableNativeMacros(text, 0)
	if lowered == text {
		return nil
	}
	return []textEdit{{start: 0, end: len(text), text: lowered}}
}

func collectReadableEarlyNativeMacroEdits(_ *ssaEmitter, text string) []textEdit {
	if !strings.Contains(text, "__reify_") {
		return nil
	}
	lowered := expandReadableNativeMacrosFiltered(text, 0, true)
	if lowered == text {
		return nil
	}
	return []textEdit{{start: 0, end: len(text), text: lowered}}
}

func expandReadableNativeMacros(text string, depth int) string {
	return expandReadableNativeMacrosFiltered(text, depth, false)
}

func expandReadableNativeMacrosFiltered(text string, depth int, skipV128 bool) string {
	if depth > 48 || !strings.Contains(text, "__reify_") {
		return text
	}
	var b strings.Builder
	b.Grow(len(text) + len(text)/16)
	for i := 0; i < len(text); {
		c := text[i]
		if c == '"' || c == '\'' {
			quote := c
			j := i + 1
			for j < len(text) {
				if text[j] == '\\' {
					j += 2
					continue
				}
				if text[j] == quote {
					j++
					break
				}
				j++
			}
			if j > len(text) {
				j = len(text)
			}
			b.WriteString(text[i:j])
			i = j
			continue
		}
		if c == '/' && i+1 < len(text) && text[i+1] == '/' {
			j := i + 2
			for j < len(text) && text[j] != '\n' {
				j++
			}
			b.WriteString(text[i:j])
			i = j
			continue
		}
		if c == '/' && i+1 < len(text) && text[i+1] == '*' {
			j := i + 2
			for j+1 < len(text) && !(text[j] == '*' && text[j+1] == '/') {
				j++
			}
			if j+1 < len(text) {
				j += 2
			} else {
				j = len(text)
			}
			b.WriteString(text[i:j])
			i = j
			continue
		}
		if c == '_' && strings.HasPrefix(text[i:], "__reify_") && (i == 0 || !isIdentByte(text[i-1])) {
			nameEnd := i
			for nameEnd < len(text) && isIdentByte(text[nameEnd]) {
				nameEnd++
			}
			name := text[i:nameEnd]
			j := nameEnd
			for j < len(text) && (text[j] == ' ' || text[j] == '\t' || text[j] == '\n' || text[j] == '\r') {
				j++
			}
			if j < len(text) && text[j] == '(' {
				close := matchingParen(text, j)
				if close > j {
					if args, ok := splitReadableNativeArgs(text[j+1 : close]); ok {
						expanded := make([]string, len(args))
						for k, arg := range args {
							expanded[k] = expandReadableNativeMacrosFiltered(arg, depth+1, skipV128)
						}
						if !(skipV128 && strings.HasPrefix(name, "__reify_v128_")) {
							if rendered, ok := renderReadableNativeMacro(name, expanded); ok {
								b.WriteString(rendered)
								i = close + 1
								continue
							}
						}
						b.WriteString(name)
						b.WriteByte('(')
						for k, arg := range expanded {
							if k > 0 {
								b.WriteString(", ")
							}
							b.WriteString(arg)
						}
						b.WriteByte(')')
						i = close + 1
						continue
					}
				}
			}
			b.WriteString(name)
			i = nameEnd
			continue
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

// splitReadableNativeArgs splits a macro argument list at top-level commas.
func splitReadableNativeArgs(s string) ([]string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, true
	}
	var args []string
	start, paren, bracket, brace := 0, 0, 0, 0
	for i := 0; i < len(s); {
		c := s[i]
		if c == '"' || c == '\'' {
			quote := c
			i++
			for i < len(s) {
				if s[i] == '\\' {
					i += 2
					continue
				}
				if s[i] == quote {
					i++
					break
				}
				i++
			}
			continue
		}
		if c == '/' && i+1 < len(s) && s[i+1] == '/' {
			i += 2
			for i < len(s) && s[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < len(s) && s[i+1] == '*' {
			i += 2
			for i+1 < len(s) && !(s[i] == '*' && s[i+1] == '/') {
				i++
			}
			if i+1 < len(s) {
				i += 2
			} else {
				i = len(s)
			}
			continue
		}
		switch c {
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
				args = append(args, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
		i++
	}
	args = append(args, strings.TrimSpace(s[start:]))
	return args, true
}

func nativeIntegerWidth(name, prefix string) (string, bool) {
	rest := strings.TrimPrefix(name, prefix)
	if rest == "" || strings.Contains(rest, "_") {
		return "", false
	}
	switch rest[0] {
	case 'u', 'i':
	default:
		return "", false
	}
	bits := rest[1:]
	if bits != "8" && bits != "16" && bits != "32" && bits != "64" {
		return "", false
	}
	return bits, true
}

func renderReadableNativeMacro(name string, args []string) (string, bool) {
	if structTag, ok := strings.CutPrefix(name, "__reify_ptr_struct_"); ok && len(args) == 1 && isCIdentifier(structTag) {
		return "((struct " + structTag + " *)(" + args[0] + "))", true
	}
	if bits, ok := nativeIntegerWidth(name, "__reify_load_"); ok && len(args) == 1 {
		t := "uint" + bits + "_t"
		return "(*(const " + t + " *)(" + args[0] + "))", true
	}
	if bits, ok := nativeIntegerWidth(name, "__reify_store_"); ok && len(args) == 2 {
		t := "uint" + bits + "_t"
		return "((*(" + t + " *)(" + args[0] + ")) = " + renderNativeIntegerCast(t, args[1]) + ")", true
	}
	if strings.HasPrefix(name, "__reify_load_") && strings.HasSuffix(name, "_at") && len(args) == 2 {
		width, ok := nativeIntegerWidth(strings.TrimSuffix(name, "_at"), "__reify_load_")
		if !ok {
			return "", false
		}
		t := "uint" + width + "_t"
		return "(((const " + t + " *)(" + args[0] + "))[" + args[1] + "])", true
	}
	if strings.HasPrefix(name, "__reify_store_") && strings.HasSuffix(name, "_at") && len(args) == 3 {
		width, ok := nativeIntegerWidth(strings.TrimSuffix(name, "_at"), "__reify_store_")
		if !ok {
			return "", false
		}
		t := "uint" + width + "_t"
		return "(((((" + t + " *)(" + args[0] + "))[" + args[1] + "]) = " + renderNativeIntegerCast(t, args[2]) + "))", true
	}
	switch name {
	case "__reify_ptr":
		if len(args) == 1 {
			return "((void *)(" + args[0] + "))", true
		}
	case "__reify_char_ptr":
		if len(args) == 1 {
			return "((char *)(" + args[0] + "))", true
		}
	case "__reify_byte_ptr":
		if len(args) == 1 {
			return "((uint8_t *)(" + args[0] + "))", true
		}
	case "__reify_ptr_bits":
		if len(args) == 1 {
			return "((uint64_t)(" + args[0] + "))", true
		}
	case "__reify_ptr_bits32":
		if len(args) == 1 {
			return "((uint32_t)(uintptr_t)(" + args[0] + "))", true
		}
	case "__reify_ptr_load":
		if len(args) == 1 {
			return "(*((void **)(" + args[0] + ")))", true
		}
	case "__reify_ptr_store":
		if len(args) == 2 {
			return "((*((void **)(" + args[0] + "))) = ((void *)(" + args[1] + ")))", true
		}
	case "__reify_ptr_load_at":
		if len(args) == 2 {
			return "(((void **)(" + args[0] + "))[" + args[1] + "])", true
		}
	case "__reify_ptr_store_at":
		if len(args) == 3 {
			return "((((void **)(" + args[0] + "))[" + args[1] + "]) = ((void *)(" + args[2] + ")))", true
		}
	case "__reify_v128_zero":
		if len(args) == 0 {
			return "((__reify_v128_t){{0}})", true
		}
	case "__reify_v128_load":
		if len(args) == 1 {
			return "(*(__reify_v128_t *)(" + args[0] + "))", true
		}
	case "__reify_v128_store":
		if len(args) == 2 {
			return "((*(__reify_v128_t *)(" + args[0] + ")) = (" + args[1] + "))", true
		}
	}
	return "", false
}

func renderNativeIntegerCast(t, arg string) string {
	if isNativeIntegerLiteral(arg) {
		return arg
	}
	return "((" + t + ")(" + arg + "))"
}

func isNativeIntegerLiteral(arg string) bool {
	s := strings.TrimSpace(arg)
	if s == "" {
		return false
	}
	if s[0] == '-' || s[0] == '+' {
		s = s[1:]
	}
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		s = s[2:]
		if s == "" {
			return false
		}
		for i := 0; i < len(s); i++ {
			c := s[i]
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
				if c == 'U' || c == 'u' || c == 'L' || c == 'l' {
					continue
				}
				return false
			}
		}
		return true
	}
	if s == "0" {
		return true
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || c == 'U' || c == 'u' || c == 'L' || c == 'l') {
			return false
		}
	}
	return true
}
