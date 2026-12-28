package csource

import "strings"

type compactLine struct {
	start int
	end   int
	nlEnd int
	raw   string
}

func splitCompactLines(text string) []compactLine {
	return splitCompactLinesInto(text, nil)
}

func splitCompactLinesInto(text string, lines []compactLine) []compactLine {
	lines = lines[:0]
	for start := 0; start < len(text); {
		nl := strings.IndexByte(text[start:], '\n')
		end := len(text)
		nlEnd := len(text)
		if nl >= 0 {
			end = start + nl
			nlEnd = end + 1
		}
		lines = append(lines, compactLine{start: start, end: end, nlEnd: nlEnd, raw: text[start:end]})
		start = nlEnd
	}
	return lines
}

func compactableBlockHeader(t string) bool {
	if !strings.HasSuffix(t, "{") || strings.Contains(t, "//") || strings.Contains(t, "/*") {
		return false
	}
	body := strings.TrimSpace(strings.TrimSuffix(t, "{"))
	if body == "" {
		return false
	}
	if body == "else" || body == "} else" {
		return true
	}
	if strings.HasPrefix(body, "} else if (") || strings.HasPrefix(body, "else if (") ||
		strings.HasPrefix(body, "if (") || strings.HasPrefix(body, "while (") {
		return !strings.Contains(body, "{") && !strings.Contains(body, "}")
	}
	return false
}

func compactStatementLine(raw string, headerIndent, innerIndent int) bool {
	if innerIndent != headerIndent+4 {
		return false
	}
	t := strings.TrimSpace(raw)
	if t == "" || !strings.HasSuffix(t, ";") {
		return false
	}
	if strings.ContainsAny(t, "{}") || strings.Contains(t, "/*") || strings.Contains(t, "*/") {
		return false
	}
	if strings.Contains(t, "//") {
		return false
	}
	if strings.HasPrefix(t, "if ") || strings.HasPrefix(t, "if(") || strings.HasPrefix(t, "else") ||
		strings.HasPrefix(t, "while ") || strings.HasPrefix(t, "for ") || strings.HasPrefix(t, "switch ") ||
		strings.HasPrefix(t, "do ") || strings.HasPrefix(t, "case ") || strings.HasPrefix(t, "default:") {
		return false
	}
	if strings.Contains(t, ":") {
		colon := strings.IndexByte(t, ':')
		if colon > 0 && compactIdentByte(t[colon-1]) && !strings.Contains(t[:colon], "?") {
			return false
		}
	}
	if t[0] == 'L' && strings.Contains(t, ":") {
		return false
	}
	if !compactSingleStatementSemicolon(t) {
		return false
	}
	if compactLooksLikeDeclaration(t) {
		return false
	}
	return true
}

func compactIdentByte(b byte) bool {
	return b == '_' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

func compactSingleStatementSemicolon(t string) bool {
	depth := 0
	semicolons := 0
	inStr := byte(0)
	escape := false
	for i := 0; i < len(t); i++ {
		c := t[i]
		if inStr != 0 {
			if escape {
				escape = false
				continue
			}
			if c == '\\' {
				escape = true
				continue
			}
			if c == inStr {
				inStr = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			inStr = c
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ';':
			if depth == 0 {
				semicolons++
			}
		}
	}
	return semicolons == 1
}

var compactTypePrefixes = []string{
	"uint8_t", "uint16_t", "uint32_t", "uint64_t",
	"int8_t", "int16_t", "int32_t", "int64_t",
	"uintptr_t", "intptr_t", "size_t", "ssize_t",
	"char", "short", "int", "long", "float", "double", "void",
	"unsigned", "signed", "static", "const", "volatile", "struct", "union",
	"__reify_v128_t", "__reify_fp", "__typeof__", "__int128", "bool",
}

func compactLooksLikeDeclaration(t string) bool {
	for _, kw := range []string{"return", "goto", "break", "continue"} {
		if t == kw || strings.HasPrefix(t, kw+" ") || strings.HasPrefix(t, kw+";") {
			return false
		}
	}
	for _, p := range compactTypePrefixes {
		if strings.HasPrefix(t, p) {
			if len(t) == len(p) || !compactIdentByte(t[len(p)]) {
				return true
			}
		}
	}
	i := 0
	for i < len(t) && (t[i] == ' ' || t[i] == '\t') {
		i++
	}
	if i >= len(t) || !(t[i] == '_' || t[i] >= 'a' && t[i] <= 'z' || t[i] >= 'A' && t[i] <= 'Z') {
		return false
	}
	for i < len(t) && compactIdentByte(t[i]) {
		i++
	}
	for i < len(t) && (t[i] == ' ' || t[i] == '\t' || t[i] == '*') {
		i++
	}
	if i >= len(t) {
		return false
	}
	if t[i] == '_' || t[i] >= 'a' && t[i] <= 'z' || t[i] >= 'A' && t[i] <= 'Z' {
		return true
	}
	return false
}

const compactMaxBlockLines = 2
const compactMaxCombinedLen = 140

// collectReadableCompactEdits compacts trivial brace blocks into one physical
// line. A single simple statement needs no braces; up to three short direct
// statements keep their braces. Adjacent else arms stay attached so repeated
// rounds collapse small control-flow skeletons without changing scope.
func collectReadableCompactEdits(e *ssaEmitter, text string) []textEdit {
	var lines []compactLine
	if e != nil {
		lines = splitCompactLinesInto(text, e.compactLineBuf[:0])
		e.compactLineBuf = lines
	} else {
		lines = splitCompactLines(text)
	}
	var edits []textEdit
	for i := 0; i < len(lines); i++ {
		header := lines[i]
		headerTrim := strings.TrimSpace(header.raw)
		if !compactableBlockHeader(headerTrim) {
			continue
		}
		headerIndent := len(header.raw) - len(strings.TrimLeft(header.raw, " \t"))
		// Collect up to compactMaxBlockLines direct statements.
		var body []string
		ok := true
		j := i + 1
		for ; j < len(lines); j++ {
			trim := strings.TrimSpace(lines[j].raw)
			indent := len(lines[j].raw) - len(strings.TrimLeft(lines[j].raw, " \t"))
			if indent == headerIndent && (trim == "}" || strings.HasPrefix(trim, "} else")) {
				break
			}
			if !compactStatementLine(lines[j].raw, headerIndent, indent) {
				ok = false
				break
			}
			body = append(body, trim)
			if len(body) > compactMaxBlockLines {
				ok = false
				break
			}
		}
		if !ok || len(body) == 0 || j >= len(lines) {
			continue
		}
		closeLine := lines[j]
		closeTrim := strings.TrimSpace(closeLine.raw)
		closeIndent := len(closeLine.raw) - len(strings.TrimLeft(closeLine.raw, " \t"))
		if closeIndent != headerIndent {
			continue
		}
		isElseClose := closeTrim == "} else {" || (strings.HasPrefix(closeTrim, "} else if (") && strings.HasSuffix(closeTrim, "{"))
		if closeTrim != "}" && !isElseClose {
			continue
		}
		if strings.Contains(closeTrim, "//") || strings.Contains(closeTrim, "/*") {
			continue
		}
		indent := header.raw[:headerIndent]
		prefix := strings.TrimRight(strings.TrimSuffix(headerTrim, "{"), " \t")
		var replacement string
		if len(body) == 1 {
			stmt := body[0]
			if isElseClose {
				replacement = prefix + " " + stmt + " " + strings.TrimPrefix(closeTrim, "} ")
			} else {
				replacement = prefix + " " + stmt
			}
		} else {
			joined := strings.Join(body, " ")
			if isElseClose {
				replacement = strings.TrimSpace(headerTrim) + " " + joined + " " + closeTrim
			} else {
				replacement = headerTrim + " " + joined + " }"
			}
		}
		if len(indent)+len(replacement) > compactMaxCombinedLen {
			continue
		}
		edits = append(edits, textEdit{
			start: header.start,
			end:   closeLine.nlEnd,
			text:  indent + replacement + "\n",
		})
		i = j
	}
	return edits
}
