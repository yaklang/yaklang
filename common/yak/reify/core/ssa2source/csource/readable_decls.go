package csource

import "strings"

type renderedDeclInfo struct {
	pointer bool
	integer bool
	bits    int64
	signed  bool
	v128    bool
}

type renderedDeclScope struct {
	start int
	end   int
	decls map[string]renderedDeclInfo
}

// parseRenderedDeclScopes extracts generated C declarations from each function
// body. The readable passes run after parallel workers have finished, so the
// worker-local declaration type map is not available on the coordinator.
func parseRenderedDeclScopes(text, masked string) []renderedDeclScope {
	var scopes []renderedDeclScope
	textOff, maskedOff := 0, 0
	depth := 0
	cur := -1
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
		if depth == 0 && trimmedMasked != "" && strings.HasSuffix(trimmedMasked, "{") && strings.Contains(trimmedMasked, "(") {
			scopes = append(scopes, renderedDeclScope{start: textOff, decls: map[string]renderedDeclInfo{}})
			cur = len(scopes) - 1
			parseRenderedParams(scopes[cur].decls, lineText)
		}
		if cur >= 0 && trimmedMasked != "" && trimmedText != "" {
			trimmedText = strings.TrimSpace(lineText)
			if trimmedText != "" && !strings.HasPrefix(trimmedText, "//") && !strings.HasPrefix(trimmedText, "/*") {
				parseRenderedDeclarations(scopes[cur].decls, trimmedText)
			}
		}
		depth += strings.Count(lineMasked, "{") - strings.Count(lineMasked, "}")
		if depth <= 0 && cur >= 0 && strings.Contains(lineMasked, "}") {
			depth = 0
			scopes[cur].end = textEnd
			cur = -1
		}
		textOff = textEnd
		maskedOff = maskedEnd
	}
	if cur >= 0 && len(scopes) > 0 {
		scopes[cur].end = len(text)
	}
	return scopes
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
	for _, part := range splitTopLevelCommas(header[open+1 : close]) {
		part = strings.TrimSpace(part)
		if part == "" || part == "void" {
			continue
		}
		base, rest, ok := consumeRenderedTypePrefix(part)
		if !ok {
			continue
		}
		if name, info, ok := parseRenderedDeclPart(base, rest); ok {
			decls[name] = info
		}
	}
}

func parseRenderedDeclarations(decls map[string]renderedDeclInfo, line string) {
	if !strings.HasSuffix(strings.TrimSpace(line), ";") {
		return
	}
	body := strings.TrimSuffix(strings.TrimSpace(line), ";")
	base, rest, ok := consumeRenderedTypePrefix(body)
	if !ok || strings.TrimSpace(rest) == "" {
		return
	}
	for _, part := range splitTopLevelCommas(rest) {
		if name, itemInfo, ok := parseRenderedDeclPart(base, strings.TrimSpace(part)); ok {
			decls[name] = itemInfo
		}
	}
}

func consumeRenderedTypePrefix(s string) (renderedDeclInfo, string, bool) {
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
	if strings.HasPrefix(s, "struct ") || strings.HasPrefix(s, "union ") {
		fields := strings.Fields(s)
		if len(fields) < 3 {
			return base, "", false
		}
		s = strings.TrimSpace(s[len(fields[0])+1+len(fields[1]):])
		for strings.HasPrefix(s, "*") {
			base.pointer = true
			s = strings.TrimSpace(s[1:])
		}
		return base, s, true
	}
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return base, "", false
	}
	scalar, ok := renderedBaseScalar(fields[0])
	if !ok {
		return base, "", false
	}
	base = scalar
	s = strings.TrimSpace(s[len(fields[0]):])
	for strings.HasPrefix(s, "*") {
		base.pointer = true
		base.integer = false
		base.bits = 0
		s = strings.TrimSpace(s[1:])
	}
	return base, s, true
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
	case "void", "char", "uintptr_t", "intptr_t", "size_t", "__reify_alias_ptr":
		return renderedDeclInfo{}, true
	}
	return renderedDeclInfo{}, false
}

func parseRenderedDeclPart(base renderedDeclInfo, part string) (string, renderedDeclInfo, bool) {
	part = strings.TrimSpace(part)
	info := base
	for strings.HasPrefix(part, "*") {
		info.pointer = true
		info.integer = false
		part = strings.TrimSpace(part[1:])
	}
	start := 0
	for start < len(part) && !isIdentByte(part[start]) {
		start++
	}
	if start >= len(part) {
		return "", info, false
	}
	end := start
	for end < len(part) && isIdentByte(part[end]) {
		end++
	}
	name := part[start:end]
	tail := strings.TrimSpace(part[end:])
	if strings.HasPrefix(tail, "[") {
		info.pointer = true
		info.integer = false
		info.bits = 0
	}
	if info.pointer {
		info.integer = false
		info.bits = 0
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
