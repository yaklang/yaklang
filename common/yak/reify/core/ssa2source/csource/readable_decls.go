package csource

import "strings"

type renderedDeclInfo struct {
	pointer      bool
	pointerDepth int
	voidBase     bool
	voidPointer  bool
	integer      bool
	bits         int64
	signed       bool
	v128         bool
	floatBits    int64
	typeTag      string
}

type renderedDeclScope struct {
	start      int
	end        int
	decls      map[string]renderedDeclInfo
	returnInfo renderedDeclInfo
}

// parseRenderedDeclScopes extracts generated C declarations from each function
// body. The readable passes run after parallel workers have finished, so the
// worker-local declaration type map is not available on the coordinator.
func parseRenderedDeclScopes(text, masked string) []renderedDeclScope {
	return parseRenderedDeclScopesPool(text, masked, nil)
}

func takeRenderedDeclMap(pool *[]map[string]renderedDeclInfo) map[string]renderedDeclInfo {
	if pool != nil && len(*pool) > 0 {
		m := (*pool)[len(*pool)-1]
		*pool = (*pool)[:len(*pool)-1]
		if m != nil {
			clear(m)
			return m
		}
	}
	return make(map[string]renderedDeclInfo, 8)
}

func parseRenderedDeclScopesPool(text, masked string, pool *[]map[string]renderedDeclInfo) []renderedDeclScope {
	estimate := strings.Count(text, "\nstatic ") + 1
	scopes := make([]renderedDeclScope, 0, estimate)
	textOff, maskedOff := 0, 0
	depth := 0
	cur := -1
	var pendingDecl, pendingDeclMasked strings.Builder
	pendingActive := false
	headerText := ""
	headerStart := 0
	inHeader := false
	for textOff < len(text) {
		textEnd := textOff + strings.IndexByte(text[textOff:], '\n')
		if textEnd < textOff {
			textEnd = len(text)
		} else {
			textEnd++
		}
		maskedEnd := maskedOff + strings.IndexByte(masked[maskedOff:], '\n')
		if maskedEnd < maskedOff {
			maskedEnd = len(masked)
		} else {
			maskedEnd++
		}
		lineText := strings.TrimRight(text[textOff:textEnd], "\r\n")
		lineMasked := strings.TrimRight(masked[maskedOff:maskedEnd], "\r\n")
		trimmedMasked := strings.TrimSpace(lineMasked)
		trimmedText := strings.TrimSpace(lineText)
		headerLine := depth == 0 && readableLineLooksLikeFunctionHeader(trimmedMasked)
		skipDecl := false
		if inHeader {
			headerText += " " + trimmedText
			switch {
			case strings.HasSuffix(trimmedMasked, "{"):
				scope := renderedDeclScope{
					start:      headerStart,
					decls:      takeRenderedDeclMap(pool),
					returnInfo: parseRenderedReturnInfo(headerText),
				}
				scopes = append(scopes, scope)
				cur = len(scopes) - 1
				pendingDecl.Reset()
				pendingDeclMasked.Reset()
				pendingActive = false
				parseRenderedParams(scopes[cur].decls, headerText)
				headerText = ""
				inHeader = false
				skipDecl = true
			case strings.HasSuffix(trimmedMasked, ";"):
				headerText = ""
				inHeader = false
				skipDecl = true
			default:
				textOff = textEnd
				maskedOff = maskedEnd
				continue
			}
		} else if headerLine {
			scope := renderedDeclScope{
				start:      textOff,
				decls:      takeRenderedDeclMap(pool),
				returnInfo: parseRenderedReturnInfo(lineText),
			}
			scopes = append(scopes, scope)
			cur = len(scopes) - 1
			pendingDecl.Reset()
			pendingDeclMasked.Reset()
			pendingActive = false
			parseRenderedParams(scopes[cur].decls, lineText)
			skipDecl = true
		} else if depth == 0 && trimmedMasked != "" && strings.HasPrefix(trimmedText, "static ") &&
			!strings.HasSuffix(trimmedMasked, ";") && !strings.Contains(trimmedMasked, "=") &&
			readableLineStartsFunctionHeader(trimmedMasked) {
			headerText = trimmedText
			headerStart = textOff
			inHeader = true
			textOff = textEnd
			maskedOff = maskedEnd
			continue
		}
		if cur >= 0 && !skipDecl && trimmedMasked != "" && trimmedText != "" {
			trimmedText = strings.TrimSpace(lineText)
			if trimmedText != "" && !strings.HasPrefix(trimmedText, "//") && !strings.HasPrefix(trimmedText, "/*") {
				if !pendingActive {
					if !looksLikeRenderedDeclStart(trimmedText) {
						// A packed line can start with a block statement or a
						// union definition and continue with real declarations
						// after a top-level semicolon.
						restText, restMasked := lineText, lineMasked
						for {
							semi := topLevelSemicolonIndex(restMasked)
							if semi < 0 || semi >= len(restText) || semi >= len(restMasked) {
								break
							}
							seg := strings.TrimSpace(restText[:semi+1])
							if looksLikeRenderedDeclStart(seg) {
								scopes[cur].decls = parseRenderedDeclarations(scopes[cur].decls, seg)
							}
							restText = restText[semi+1:]
							restMasked = restMasked[semi+1:]
						}
					} else {
						pendingDecl.WriteString(trimmedMasked)
						pendingDeclMasked.WriteString(trimmedMasked)
						pendingActive = true
					}
				} else {
					pendingDecl.WriteByte(' ')
					pendingDecl.WriteString(trimmedMasked)
					pendingDeclMasked.WriteByte(' ')
					pendingDeclMasked.WriteString(trimmedMasked)
				}
				if pendingActive && strings.IndexByte(trimmedMasked, ';') >= 0 {
					for pendingActive {
						declText := pendingDecl.String()
						maskText := pendingDeclMasked.String()
						semi := topLevelSemicolonIndex(maskText)
						if semi < 0 || semi >= len(declText) {
							break
						}
						stmt := strings.TrimSpace(declText[:semi+1])
						scopes[cur].decls = parseRenderedDeclarations(scopes[cur].decls, stmt)
						restDecl := strings.TrimSpace(declText[semi+1:])
						restMasked := strings.TrimSpace(maskText[semi+1:])
						pendingDecl.Reset()
						pendingDeclMasked.Reset()
						pendingActive = false
						if restDecl == "" || !looksLikeRenderedDeclStart(restDecl) {
							break
						}
						pendingDecl.WriteString(restDecl)
						pendingDeclMasked.WriteString(restMasked)
						pendingActive = true
					}
				}
				if strings.HasSuffix(trimmedText, "{") || strings.HasPrefix(trimmedText, "}") {
					pendingDecl.Reset()
					pendingDeclMasked.Reset()
					pendingActive = false
				}
			}
		}
		depth += strings.Count(lineMasked, "{") - strings.Count(lineMasked, "}")
		if depth <= 0 && cur >= 0 && strings.Contains(lineMasked, "}") {
			depth = 0
			scopes[cur].end = textEnd
			cur = -1
			pendingDecl.Reset()
			pendingDeclMasked.Reset()
			pendingActive = false
		}
		textOff = textEnd
		maskedOff = maskedEnd
	}
	if cur >= 0 && len(scopes) > 0 {
		scopes[cur].end = len(text)
	}
	return scopes
}

func readableLineStartsFunctionHeader(trimmed string) bool {
	if trimmed == "" {
		return false
	}
	end := leadingIdentifierEnd(trimmed)
	if end <= 0 {
		return false
	}
	switch trimmed[:end] {
	case "if", "else", "for", "while", "do", "switch", "case", "default", "return", "goto", "typedef":
		return false
	}
	return true
}

func readableLineLooksLikeFunctionHeader(trimmed string) bool {
	if trimmed == "" || !strings.HasSuffix(trimmed, "{") || !strings.Contains(trimmed, "(") ||
		strings.Contains(trimmed, "=") || !strings.Contains(trimmed, ")") {
		return false
	}
	return readableLineStartsFunctionHeader(trimmed)
}

func looksLikeRenderedDeclStart(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	end := leadingIdentifierEnd(s)
	if end <= 0 {
		return false
	}
	word := s[:end]
	if strings.HasPrefix(word, "__attribute__") {
		return true
	}
	switch word {
	case "if", "else", "for", "while", "do", "switch", "case", "default", "return", "goto", "break", "continue", "sizeof", "label":
		return false
	}
	rest := strings.TrimSpace(s[end:])
	if rest == "" {
		return false
	}
	c := rest[0]
	if isIdentByte(c) && !(c >= '0' && c <= '9') || c == '*' {
		// Known statement words that can be followed by an identifier are
		// already excluded above; an identifier followed by an identifier or
		// pointer declarator is a declaration such as "uint64_t v" or
		// "int (*fn)(void)".
		if c != '(' {
			return true
		}
	}
	if c == '(' {
		switch word {
		case "void", "int", "char", "long", "short", "unsigned", "signed", "float", "double", "const", "volatile", "struct", "union":
			return true
		}
	}
	return false
}

func topLevelSemicolonIndex(masked string) int {
	paren, bracket, brace := 0, 0, 0
	for i := 0; i < len(masked); i++ {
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
		case ';':
			if paren == 0 && bracket == 0 && brace == 0 {
				return i
			}
		}
	}
	return -1
}

// parseRenderedReturnInfo extracts the return type of a rendered function
// header such as "static uint64_t reify_sub_0x10(...) {".
func parseRenderedReturnInfo(header string) renderedDeclInfo {
	open := strings.IndexByte(header, '(')
	if open <= 0 {
		return renderedDeclInfo{}
	}
	prefix := strings.TrimSpace(header[:open])
	if brace := strings.LastIndex(prefix, "{"); brace >= 0 {
		prefix = strings.TrimSpace(prefix[brace+1:])
	}
	for _, keyword := range []string{"static ", "inline ", "extern "} {
		for strings.HasPrefix(prefix, keyword) {
			prefix = strings.TrimSpace(prefix[len(keyword):])
		}
	}
	nameStart := len(prefix)
	for nameStart > 0 && isIdentByte(prefix[nameStart-1]) {
		nameStart--
	}
	typePrefix := strings.TrimSpace(prefix[:nameStart])
	if typePrefix == "" {
		return renderedDeclInfo{}
	}
	info, rest, ok := consumeRenderedTypePrefix(typePrefix)
	if !ok || strings.TrimSpace(rest) != "" {
		return renderedDeclInfo{}
	}
	return info
}

func parseRenderedParams(decls map[string]renderedDeclInfo, header string) {
	open := strings.IndexByte(header, '(')
	if open < 0 {
		return
	}
	close := matchingParen(header, open)
	if close <= open {
		return
	}
	text := header[open+1 : close]
	start, paren, bracket, brace := 0, 0, 0, 0
	for i := 0; i <= len(text); i++ {
		if i < len(text) {
			switch text[i] {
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
			if text[i] != ',' || paren != 0 || bracket != 0 || brace != 0 {
				continue
			}
		}
		part := strings.TrimSpace(text[start:i])
		start = i + 1
		if part == "" || part == "void" {
			continue
		}
		base, rest, ok := consumeRenderedBaseType(part)
		if !ok {
			continue
		}
		if name, info, ok := parseRenderedDeclPart(base, rest); ok {
			decls[name] = info
		}
	}
}

func parseRenderedDeclarations(decls map[string]renderedDeclInfo, line string) map[string]renderedDeclInfo {
	line = strings.TrimSpace(line)
	if !strings.HasSuffix(line, ";") {
		return decls
	}
	body := strings.TrimSuffix(line, ";")
	base, rest, ok := consumeRenderedBaseType(body)
	if !ok || strings.TrimSpace(rest) == "" {
		return decls
	}
	start, paren, bracket, brace := 0, 0, 0, 0
	for i := 0; i <= len(rest); i++ {
		if i < len(rest) {
			switch rest[i] {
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
			if rest[i] != ',' || paren != 0 || bracket != 0 || brace != 0 {
				continue
			}
		}
		part := strings.TrimSpace(rest[start:i])
		start = i + 1
		name, itemInfo, ok := parseRenderedDeclPart(base, part)
		if !ok {
			continue
		}
		if prev, exists := decls[name]; exists && !sameRenderedDeclInfo(prev, itemInfo) {
			// Reused block-scope temporaries (for example __phi_N) can
			// have different types at different points in one function.
			// Keep the name present but ambiguous instead of picking the
			// last declaration in the function.
			decls[name] = renderedDeclInfo{}
			continue
		}
		decls[name] = itemInfo
	}
	return decls
}

func sameRenderedDeclInfo(a, b renderedDeclInfo) bool {
	return a.pointer == b.pointer && a.pointerDepth == b.pointerDepth &&
		a.voidBase == b.voidBase && a.voidPointer == b.voidPointer &&
		a.integer == b.integer && a.bits == b.bits && a.signed == b.signed &&
		a.v128 == b.v128 && a.floatBits == b.floatBits && a.typeTag == b.typeTag
}

func consumeRenderedTypePrefix(s string) (renderedDeclInfo, string, bool) {
	base, rest, ok := consumeRenderedBaseType(s)
	if !ok {
		return base, "", false
	}
	for strings.HasPrefix(rest, "*") {
		base.pointer = true
		base.pointerDepth++
		base.integer = false
		base.bits = 0
		rest = strings.TrimSpace(rest[1:])
	}
	base.voidPointer = base.pointer && base.pointerDepth == 1 && base.voidBase
	return base, rest, true
}

// consumeRenderedBaseType consumes only the base type token. Pointer stars
// belong to individual declarators, so "uint8_t *a, b" has one pointer and
// one integer variable.
func consumeRenderedBaseType(s string) (renderedDeclInfo, string, bool) {
	var base renderedDeclInfo
	s = strings.TrimSpace(s)
	for {
		changed := false
		for _, prefix := range []string{"const ", "volatile "} {
			if strings.HasPrefix(s, prefix) {
				s = strings.TrimSpace(s[len(prefix):])
				changed = true
			}
		}
		if !changed {
			break
		}
	}
	first, afterFirst := splitCField(s)
	if strings.HasPrefix(s, "struct ") || strings.HasPrefix(s, "union ") {
		if first == "" || afterFirst == "" {
			return base, "", false
		}
		second, afterSecond := splitCField(afterFirst)
		if second == "" || afterSecond == "" {
			return base, "", false
		}
		base.typeTag = first + " " + second
		return base, afterSecond, true
	}
	if first == "" {
		return base, "", false
	}
	if first == "unsigned" || first == "signed" || first == "long" || first == "short" {
		words := []string{first}
		rest := afterFirst
		for len(words) < 4 {
			next, after := splitCField(rest)
			if next == "" {
				break
			}
			keep := false
			switch words[0] {
			case "unsigned", "signed":
				switch words[len(words)-1] {
				case "unsigned", "signed":
					keep = next == "char" || next == "short" || next == "int" || next == "long"
				case "short", "long":
					if next == "long" && words[len(words)-1] == "long" && len(words) == 2 {
						keep = true
					} else {
						keep = next == "int"
					}
				case "char":
					keep = false
				}
			case "long":
				keep = next == "long" || next == "int"
			case "short":
				keep = next == "int"
			}
			if !keep {
				break
			}
			words = append(words, next)
			rest = after
		}
		tag := strings.Join(words, " ")
		info, ok := renderedBaseScalar(tag)
		if !ok {
			// Normalize "unsigned long int", "long int", "short int" and
			// "unsigned short int" to their canonical keyword forms.
			for len(words) > 1 && words[len(words)-1] == "int" {
				words = words[:len(words)-1]
			}
			tag = strings.Join(words, " ")
			info, ok = renderedBaseScalar(tag)
		}
		if !ok {
			return base, "", false
		}
		base = info
		base.typeTag = tag
		return base, rest, true
	}
	scalar, ok := renderedBaseScalar(first)
	if !ok {
		return base, "", false
	}
	base = scalar
	base.typeTag = first
	return base, afterFirst, true
}

func splitCField(s string) (string, string) {
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r' || s[i] == '\v' || s[i] == '\f') {
		i++
	}
	if i >= len(s) {
		return "", ""
	}
	start := i
	for i < len(s) && s[i] != ' ' && s[i] != '\t' && s[i] != '\n' && s[i] != '\r' && s[i] != '\v' && s[i] != '\f' {
		i++
	}
	return s[start:i], strings.TrimSpace(s[i:])
}

func renderedBaseScalar(tok string) (renderedDeclInfo, bool) {
	switch tok {
	case "uint8_t":
		return renderedDeclInfo{integer: true, bits: 8}, true
	case "int8_t":
		return renderedDeclInfo{integer: true, bits: 8, signed: true}, true
	case "uint16_t":
		return renderedDeclInfo{integer: true, bits: 16}, true
	case "int16_t":
		return renderedDeclInfo{integer: true, bits: 16, signed: true}, true
	case "uint32_t":
		return renderedDeclInfo{integer: true, bits: 32}, true
	case "int32_t":
		return renderedDeclInfo{integer: true, bits: 32, signed: true}, true
	case "uint64_t":
		return renderedDeclInfo{integer: true, bits: 64}, true
	case "int64_t":
		return renderedDeclInfo{integer: true, bits: 64, signed: true}, true
	case "__reify_v128_t":
		return renderedDeclInfo{v128: true}, true
	case "double":
		return renderedDeclInfo{floatBits: 64}, true
	case "float":
		return renderedDeclInfo{floatBits: 32}, true
	case "void":
		return renderedDeclInfo{voidBase: true}, true
	case "char":
		return renderedDeclInfo{integer: true, bits: 8}, true
	case "wchar_t":
		return renderedDeclInfo{integer: true, bits: 32, signed: true}, true
	case "int":
		return renderedDeclInfo{integer: true, bits: 32, signed: true}, true
	case "short", "short int":
		return renderedDeclInfo{integer: true, bits: 16, signed: true}, true
	case "unsigned":
		return renderedDeclInfo{integer: true, bits: 32}, true
	case "unsigned int":
		return renderedDeclInfo{integer: true, bits: 32}, true
	case "signed":
		return renderedDeclInfo{integer: true, bits: 32, signed: true}, true
	case "signed int":
		return renderedDeclInfo{integer: true, bits: 32, signed: true}, true
	case "unsigned char":
		return renderedDeclInfo{integer: true, bits: 8}, true
	case "signed char":
		return renderedDeclInfo{integer: true, bits: 8, signed: true}, true
	case "unsigned short":
		return renderedDeclInfo{integer: true, bits: 16}, true
	case "uintptr_t", "intptr_t", "size_t", "ssize_t", "ptrdiff_t", "intmax_t", "uintmax_t":
		return renderedDeclInfo{integer: true, bits: 64}, true
	case "__reify_alias_ptr":
		return renderedDeclInfo{pointer: true, pointerDepth: 1, typeTag: "void", voidPointer: true}, true
	case "FILE":
		return renderedDeclInfo{typeTag: "FILE"}, true
	case "bool", "_Bool":
		return renderedDeclInfo{integer: true, bits: 8}, true
	case "long", "long int":
		return renderedDeclInfo{integer: true, bits: 64, signed: true}, true
	case "unsigned long", "unsigned long int":
		return renderedDeclInfo{integer: true, bits: 64}, true
	case "long long", "long long int":
		return renderedDeclInfo{integer: true, bits: 64, signed: true}, true
	case "unsigned long long", "unsigned long long int":
		return renderedDeclInfo{integer: true, bits: 64}, true
	}
	return renderedDeclInfo{}, false
}

// parseRenderedParamInfo parses one function prototype parameter. Prototypes
// in generated headers often omit parameter names, so abstract declarators such
// as "const char *" and "char **" must still produce a typed parameter.
func parseRenderedParamInfo(part string) (renderedDeclInfo, bool) {
	part = strings.TrimSpace(part)
	if part == "" || part == "..." {
		return renderedDeclInfo{}, false
	}
	base, rest, ok := consumeRenderedBaseType(part)
	if !ok {
		return renderedDeclInfo{}, false
	}
	if name, info, ok := parseRenderedDeclPart(base, rest); ok && name != "" {
		return info, true
	}
	info := base
	r := strings.TrimSpace(rest)
	for {
		changed := false
		for _, q := range []string{"const ", "volatile ", "restrict ", "const", "volatile", "restrict"} {
			if r == q {
				r = ""
				changed = true
				break
			}
			if strings.HasPrefix(r, q) && (len(r) == len(q) || r[len(q)] == ' ') {
				r = strings.TrimSpace(r[len(q):])
				changed = true
				break
			}
		}
		if changed {
			continue
		}
		if strings.HasPrefix(r, "*") {
			info.pointer = true
			info.pointerDepth++
			info.integer = false
			info.bits = 0
			r = strings.TrimSpace(r[1:])
			continue
		}
		if strings.HasPrefix(r, "(") || strings.HasPrefix(r, "[") {
			// Function-pointer and array declarators without a parameter name.
			info.pointer = true
			if info.pointerDepth == 0 {
				info.pointerDepth = 1
			}
			info.integer = false
			info.bits = 0
			r = ""
			break
		}
		break
	}
	if r != "" {
		return renderedDeclInfo{}, false
	}
	if info.pointer {
		info.integer = false
		info.bits = 0
		info.voidPointer = info.pointerDepth == 1 && info.voidBase
	} else if info.voidBase {
		return renderedDeclInfo{}, false
	}
	return info, true
}

func parseRenderedDeclPart(base renderedDeclInfo, part string) (string, renderedDeclInfo, bool) {
	part = strings.TrimSpace(part)
	info := base
	stars := 0
	for strings.HasPrefix(part, "*") {
		info.pointer = true
		info.pointerDepth++
		stars++
		info.integer = false
		part = strings.TrimSpace(part[1:])
	}
	if part == "" || !isIdentByte(part[0]) {
		return "", info, false
	}
	start := 0
	end := start
	for end < len(part) && isIdentByte(part[end]) {
		end++
	}
	name := part[start:end]
	tail := strings.TrimSpace(part[end:])
	if strings.HasPrefix(tail, "[") {
		info.pointer = true
		if info.pointerDepth == 0 {
			info.pointerDepth = 1
		}
		info.integer = false
		info.bits = 0
	}
	if info.pointer {
		info.integer = false
		info.bits = 0
		info.voidPointer = stars == 1 && base.voidBase && info.pointerDepth == 1
	} else {
		info.voidPointer = false
	}
	return name, info, name != ""
}

func declInfoMatchesCast(info renderedDeclInfo, cast string) bool {
	if !info.integer || info.pointer {
		return false
	}
	bits, signed := int64(0), false
	switch cast {
	case "uint8_t":
		bits = 8
	case "int8_t":
		bits, signed = 8, true
	case "uint16_t":
		bits = 16
	case "int16_t":
		bits, signed = 16, true
	case "uint32_t":
		bits = 32
	case "int32_t":
		bits, signed = 32, true
	case "uint64_t":
		bits = 64
	case "int64_t":
		bits, signed = 64, true
	default:
		return false
	}
	return info.bits == bits && info.signed == signed
}
