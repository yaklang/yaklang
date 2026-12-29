package csource

import "strings"

// parseReadableStructDefinitions extracts recovered struct and union field
// types from the generated header so readable passes can resolve field
// compatibility without guessing from field-name suffixes.
func parseReadableStructDefinitions(text string) map[string]map[string]renderedDeclInfo {
	result := make(map[string]map[string]renderedDeclInfo)
	lines := strings.Split(text, "\n")
	var fields map[string]renderedDeclInfo
	current := ""
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if current == "" {
			if !(strings.HasPrefix(line, "struct ") || strings.HasPrefix(line, "union ")) || !strings.Contains(line, "{") {
				continue
			}
			head := strings.TrimSpace(line[:strings.IndexByte(line, '{')])
			if head == "" || strings.Contains(head, "(") {
				continue
			}
			current = head
			fields = make(map[string]renderedDeclInfo)
			result[current] = fields
			continue
		}
		if strings.HasPrefix(line, "}") {
			current = ""
			fields = nil
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") || strings.HasPrefix(line, "/*") {
			continue
		}
		if !strings.HasSuffix(line, ";") {
			continue
		}
		decl := strings.TrimSpace(strings.TrimSuffix(line, ";"))
		base, rest, ok := consumeRenderedBaseType(decl)
		if !ok {
			continue
		}
		if name, info, ok := parseRenderedDeclPart(base, rest); ok {
			fields[name] = info
		}
	}
	return result
}

func parseReadableHeaderInfo(text string) (map[string]readableFuncSignature, map[string]renderedDeclInfo, map[string]map[string]renderedDeclInfo) {
	if text == "" {
		return nil, nil, nil
	}
	masked := maskRenderedC(text, codeSpans(text))
	sigs := parseRenderedFunctionParamSignatures(text, masked)
	returns := parseRenderedFunctionReturns(text, masked)
	structs := parseReadableStructDefinitions(text)
	return sigs, returns, structs
}

func mergeReadableHeaderSigs(dst, src map[string]readableFuncSignature) {
	if dst == nil || len(src) == 0 {
		return
	}
	for name, sig := range src {
		if _, exists := dst[name]; !exists {
			dst[name] = sig
		}
	}
}

func mergeReadableHeaderReturns(dst, src map[string]renderedDeclInfo) {
	if dst == nil || len(src) == 0 {
		return
	}
	for name, info := range src {
		if _, exists := dst[name]; !exists {
			dst[name] = info
		}
	}
}

func (e *ssaEmitter) readableStructFieldType(typeTag, field string) (renderedDeclInfo, bool) {
	if e == nil || len(e.readableStructFields) == 0 {
		return renderedDeclInfo{}, false
	}
	fields, ok := e.readableStructFields[typeTag]
	if !ok {
		return renderedDeclInfo{}, false
	}
	info, ok := fields[field]
	return info, ok
}
