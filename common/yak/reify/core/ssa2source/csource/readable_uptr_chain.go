package csource

import "strings"

// collectReadableUintptrChainEdits replaces the outer (uintptr_t) cast when
// its operand already contains another (uintptr_t) cast. The inner cast has
// already converted the value to a 64-bit integer, so the outer cast only
// adds noise; using uint64_t keeps the same width on the generated host ABI.
func collectReadableUintptrChainEdits(_ *ssaEmitter, text string) []textEdit {
	const token = "(uintptr_t)"
	var edits []textEdit
	for from := 0; from < len(text); {
		rel := strings.Index(text[from:], token)
		if rel < 0 {
			break
		}
		start := from + rel
		j := start + len(token)
		for j < len(text) && (text[j] == ' ' || text[j] == '\t' || text[j] == '\n') {
			j++
		}
		if j >= len(text) {
			break
		}
		op := ""
		if text[j] == '(' {
			depth := 0
			k := j
			for k < len(text) {
				if text[k] == '(' {
					depth++
				} else if text[k] == ')' {
					depth--
					if depth == 0 {
						break
					}
				}
				k++
			}
			if k < len(text) {
				op = text[j : k+1]
			} else {
				op = text[j:]
			}
		} else {
			k := j
			for k < len(text) && text[k] != ';' && text[k] != ',' && text[k] != ')' && text[k] != '\n' {
				k++
			}
			op = text[j:k]
		}
		if strings.Contains(op, token) {
			edits = append(edits, textEdit{start: start, end: start + len(token), text: "(uint64_t)"})
		}
		from = start + len(token)
	}
	return edits
}

// collectReadableLongCastLineWrapEdits splits overlong cast-plus-callee lines
// after the cast operator, which is standard C and keeps every line under the
// 140-column target even for very long synthesized symbol names.
func collectReadableLongCastLineWrapEdits(_ *ssaEmitter, text string) []textEdit {
	var edits []textEdit
	for lineStart := 0; lineStart < len(text); {
		lineEnd := len(text)
		if nl := strings.IndexByte(text[lineStart:], '\n'); nl >= 0 {
			lineEnd = lineStart + nl
		}
		line := text[lineStart:lineEnd]
		if len(line) > finalSourceLine {
			trimmed := strings.TrimSpace(line)
			if trimmed != "" && !strings.HasPrefix(trimmed, "/*") && !strings.HasPrefix(trimmed, "//") && !strings.HasPrefix(trimmed, "*") {
				lead := 0
				for lead < len(line) && line[lead] == ' ' {
					lead++
				}
				for _, marker := range []string{"(void *)(uintptr_t)", "(void *)(uint64_t)"} {
					idx := strings.Index(line, marker)
					if idx < 0 {
						continue
					}
					pos := idx + len(marker)
					if pos < len(line) && isIdentByte(line[pos]) {
						nextIndent := lead + 4
						if nextIndent > 24 {
							nextIndent = 24
						}
						edits = append(edits, textEdit{
							start: lineStart + pos,
							end:   lineStart + pos,
							text:  "\n" + strings.Repeat(" ", nextIndent),
						})
						break
					}
				}
			}
		}
		if lineEnd >= len(text) {
			break
		}
		lineStart = lineEnd + 1
	}
	return edits
}

// collectReadableExitIndentFixEdits repairs a mis-indented break/continue/
// return whose following closing brace is indented more deeply. This pattern
// comes from goto-loop-flag rewrites and confuses structured brace analysis.
func collectReadableExitIndentFixEdits(_ *ssaEmitter, text string) []textEdit {
	type lineInfo struct {
		start, end, indent int
		content            string
	}
	var lines []lineInfo
	for start := 0; start <= len(text); {
		end := len(text)
		if nl := strings.IndexByte(text[start:], '\n'); nl >= 0 {
			end = start + nl
		}
		indent := 0
		for start+indent < end && (text[start+indent] == ' ' || text[start+indent] == '\t') {
			indent++
		}
		lines = append(lines, lineInfo{start: start, end: end, indent: indent, content: text[start:end]})
		if end >= len(text) {
			break
		}
		start = end + 1
	}
	var edits []textEdit
	for i, ln := range lines {
		trimmed := strings.TrimSpace(ln.content)
		if trimmed != "break;" && trimmed != "continue;" && trimmed != "return;" {
			continue
		}
		for j := i + 1; j < len(lines); j++ {
			next := strings.TrimSpace(lines[j].content)
			if next == "" {
				continue
			}
			if !strings.HasPrefix(next, "}") {
				break
			}
			if lines[j].indent > ln.indent {
				newIndent := lines[j].indent + 4
				if newIndent <= maxFinalIndent && newIndent != ln.indent {
					edits = append(edits, textEdit{
						start: ln.start,
						end:   ln.start + ln.indent,
						text:  strings.Repeat(" ", newIndent),
					})
				}
			}
			break
		}
	}
	return edits
}
