package csource

import (
	"regexp"
	"strings"
)

type cleanupLine struct {
	start, end, nlEnd int
	raw               string
	maskedTrim        string
	trim              string
	indent            int
}

func splitCleanupLines(text, masked string) []cleanupLine {
	return splitCleanupLinesInto(text, masked, nil)
}

func splitCleanupLinesInto(text, masked string, lines []cleanupLine) []cleanupLine {
	lines = lines[:0]
	for start := 0; start < len(text); {
		nl := strings.IndexByte(text[start:], '\n')
		end := len(text)
		nlEnd := len(text)
		if nl >= 0 {
			end = start + nl
			nlEnd = end + 1
		}
		raw := text[start:end]
		mraw := raw
		if len(masked) == len(text) {
			mraw = masked[start:end]
		}
		lines = append(lines, cleanupLine{
			start: start, end: end, nlEnd: nlEnd, raw: raw,
			trim: strings.TrimSpace(raw), maskedTrim: strings.TrimSpace(mraw),
			indent: cleanupLineIndent(raw),
		})
		start = nlEnd
	}
	return lines
}

func cleanupLineIndent(raw string) int {
	n := 0
	for n < len(raw) && (raw[n] == ' ' || raw[n] == '\t') {
		n++
	}
	return n
}

func cleanupCodeMasked(text string, e *ssaEmitter) string {
	if e != nil {
		if _, masked := e.readableTextInfo(text); len(masked) == len(text) {
			return masked
		}
	}
	masked := maskRenderedC(text, codeSpans(text))
	if len(masked) != len(text) {
		return text
	}
	return masked
}

var cleanupLabelRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*:\s*`)

// collectReadableBranchCleanupEdits removes empty else arms and inverts
// if (c) {} else { B } into if (!c) { B }. These empty arms came from the
// structurer/tail passes and carry no statements of their own.
func cleanupElseBodyClosesOnLine(rest string) (body string, closes bool) {
	depth := 1
	inStr := byte(0)
	escape := false
	for i := 0; i < len(rest); i++ {
		c := rest[i]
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
		if c == '"' || c == '\'' {
			inStr = c
			continue
		}
		switch c {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				if strings.TrimSpace(rest[i+1:]) != "" {
					return "", false
				}
				return strings.TrimSpace(rest[:i]), true
			}
		}
	}
	return "", false
}

func matchingCleanupBrace(masked string, open int) int {
	if open < 0 || open >= len(masked) || masked[open] != '{' {
		return -1
	}
	depth := 0
	for i := open; i < len(masked); i++ {
		switch masked[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func cleanupSkipSpace(text string, i int) int {
	for i < len(text) {
		switch text[i] {
		case ' ', '\t', '\n', '\r', '\v', '\f':
			i++
		default:
			return i
		}
	}
	return i
}

func cleanupNormalizeCondition(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	var quote byte
	space := false
	for i := 0; i < len(text); i++ {
		c := text[i]
		if quote != 0 {
			b.WriteByte(c)
			if c == '\\' && i+1 < len(text) {
				i++
				b.WriteByte(text[i])
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			quote = c
			b.WriteByte(c)
			continue
		}
		switch c {
		case ' ', '\t', '\n', '\r', '\v', '\f':
			space = true
		default:
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteByte(c)
		}
	}
	return strings.TrimSpace(b.String())
}

func cleanupKeywordAt(masked string, pos int, word string) bool {
	if pos < 0 || pos+len(word) > len(masked) || masked[pos:pos+len(word)] != word {
		return false
	}
	if pos > 0 && isIdentByte(masked[pos-1]) {
		return false
	}
	end := pos + len(word)
	return end >= len(masked) || !isIdentByte(masked[end])
}

// collectReadableBranchCleanupEdits removes empty arms and inverts
// if (c) {} else { B } into if (!c) { B }. It parses braces rather than
// relying on line layout because compaction and line wrapping can split a
// header or put nested branches on one line.
func collectReadableBranchCleanupEdits(e *ssaEmitter, text string) []textEdit {
	masked := cleanupCodeMasked(text, e)
	var edits []textEdit
	for i := 0; i < len(masked); {
		if masked[i] != 'i' || !cleanupKeywordAt(masked, i, "if") {
			i++
			continue
		}
		p := cleanupSkipSpace(masked, i+2)
		if p >= len(masked) || masked[p] != '(' {
			i += 2
			continue
		}
		close := matchingParenMasked(masked, p)
		if close <= p {
			i += 2
			continue
		}
		open := cleanupSkipSpace(masked, close+1)
		if open >= len(masked) || masked[open] != '{' {
			i += 2
			continue
		}
		thenClose := matchingCleanupBrace(masked, open)
		if thenClose <= open {
			i += 2
			continue
		}
		thenEmpty := strings.TrimSpace(masked[open+1:thenClose]) == ""
		after := cleanupSkipSpace(masked, thenClose+1)
		hasElse := cleanupKeywordAt(masked, after, "else")
		elseOpen := -1
		elseClose := -1
		if hasElse {
			elseOpen = cleanupSkipSpace(masked, after+4)
			if elseOpen < len(masked) && masked[elseOpen] == '{' {
				elseClose = matchingCleanupBrace(masked, elseOpen)
			}
		}
		if hasElse && elseClose > elseOpen {
			elseEmpty := strings.TrimSpace(masked[elseOpen+1:elseClose]) == ""
			if thenEmpty {
				if elseEmpty {
					edits = append(edits, textEdit{start: i, end: elseClose + 1, text: "if (" + conditionTextForParens(cleanupNormalizeCondition(text[p+1:close])) + ") { }"})
				} else {
					cond := cleanupNormalizeCondition(text[p+1 : close])
					if neg := negateConditionExpr(cond); neg != "" {
						edits = append(edits, textEdit{
							start: i,
							end:   elseClose + 1,
							text:  "if (" + conditionTextForParens(neg) + ") {" + text[elseOpen+1:elseClose] + "}",
						})
					}
				}
				i = elseClose + 1
				continue
			}
			if elseEmpty {
				edits = append(edits, textEdit{start: after, end: elseClose + 1, text: ""})
				i += 2
				continue
			}
			i += 2
			continue
		}
		i += 2
	}
	return edits
}

func cleanupTerminalLine(t string) bool {
	switch t {
	case "break;", "continue;", "return;", "__builtin_unreachable();":
		return true
	}
	if strings.HasPrefix(t, "goto ") && strings.HasSuffix(t, ";") &&
		!strings.Contains(t, "{") && !strings.Contains(t, "}") &&
		strings.Count(t, ";") == 1 {
		return true
	}
	return strings.HasPrefix(t, "return ") && strings.HasSuffix(t, ";") &&
		!strings.Contains(t, "{") && !strings.Contains(t, "}")
}

// collectReadableDeadCodeEdits drops statements in the same block after an
// unconditional break/continue/return. A label, case/default, preprocessor
// line, or closing brace ends the dead region so reachable targets survive.
func collectReadableDeadCodeEdits(e *ssaEmitter, text string) []textEdit {
	masked := cleanupCodeMasked(text, e)
	linesMasked := len(masked) == len(text)
	var edits []textEdit
	coveredEnd := -1
	for lineStart := 0; lineStart < len(text); {
		nl := strings.IndexByte(text[lineStart:], '\n')
		lineEnd, nlEnd := len(text), len(text)
		if nl >= 0 {
			lineEnd = lineStart + nl
			nlEnd = lineEnd + 1
		}
		if lineStart < coveredEnd {
			lineStart = nlEnd
			continue
		}
		raw := text[lineStart:lineEnd]
		maskedRaw := raw
		if linesMasked {
			maskedRaw = masked[lineStart:lineEnd]
		}
		if !cleanupTerminalLine(strings.TrimSpace(maskedRaw)) {
			lineStart = nlEnd
			continue
		}
		indent := cleanupLineIndent(raw)
		jStart := nlEnd
		lastDead := -1
		lastDeadEnd := nlEnd
		depth := 0
		for jStart < len(text) {
			jnl := strings.IndexByte(text[jStart:], '\n')
			jEnd, jnlEnd := len(text), len(text)
			if jnl >= 0 {
				jEnd = jStart + jnl
				jnlEnd = jEnd + 1
			}
			jraw := text[jStart:jEnd]
			jmasked := jraw
			if linesMasked {
				jmasked = masked[jStart:jEnd]
			}
			mt := strings.TrimSpace(jmasked)
			if mt == "" {
				jStart = jnlEnd
				continue
			}
			if cleanupLineIndent(jraw) < indent {
				break
			}
			if depth == 0 && strings.HasPrefix(mt, "}") {
				break
			}
			if strings.HasPrefix(mt, "#") || strings.HasPrefix(mt, "case ") ||
				strings.HasPrefix(mt, "default:") || cleanupLabelRE.MatchString(mt) {
				break
			}
			nextDepth := depth + strings.Count(mt, "{") - strings.Count(mt, "}")
			if nextDepth < 0 {
				break
			}
			depth = nextDepth
			lastDead = jStart
			lastDeadEnd = jnlEnd
			jStart = jnlEnd
		}
		if lastDead < 0 {
			lineStart = nlEnd
			continue
		}
		deadEnd := lastDeadEnd
		if deadEnd <= nlEnd {
			deadEnd = nlEnd
		}
		edits = append(edits, textEdit{start: nlEnd, end: deadEnd})
		coveredEnd = deadEnd
		lineStart = deadEnd
	}
	return edits
}

// collectReadableGotoInvertEdits turns guarded forward gotos into structured
// blocks so later cleanup can drop the labels and branches.
func collectReadableGotoInvertEdits(e *ssaEmitter, text string) []textEdit {
	if e == nil || !e.readableC || !strings.Contains(text, "goto L_") {
		return nil
	}
	_, masked := e.readableTextInfo(text)
	if len(masked) != len(text) {
		return nil
	}
	return invertGotoBranchEditsMasked(text, masked)
}

// collectReadableFallthroughGotoEdits removes an unconditional goto whose
// target label is the next statement. Falling through to that label preserves
// control flow and keeps every other incoming branch intact.
func collectReadableFallthroughGotoEdits(e *ssaEmitter, text string) []textEdit {
	masked := cleanupCodeMasked(text, e)
	linesMasked := len(masked) == len(text)
	var edits []textEdit
	for lineStart := 0; lineStart < len(text); {
		nl := strings.IndexByte(text[lineStart:], '\n')
		lineEnd, nlEnd := len(text), len(text)
		if nl >= 0 {
			lineEnd = lineStart + nl
			nlEnd = lineEnd + 1
		}
		maskedRaw := text[lineStart:lineEnd]
		if linesMasked {
			maskedRaw = masked[lineStart:lineEnd]
		}
		mt := strings.TrimSpace(maskedRaw)
		target := ""
		if strings.HasPrefix(mt, "goto ") && strings.HasSuffix(mt, ";") && strings.Count(mt, ";") == 1 {
			target = strings.TrimSpace(mt[len("goto ") : len(mt)-1])
			if !validCleanupIdent(target) {
				target = ""
			}
		}
		if target == "" {
			lineStart = nlEnd
			continue
		}
		jStart := nlEnd
		matched := false
		for jStart < len(text) {
			jnl := strings.IndexByte(text[jStart:], '\n')
			jEnd, jnlEnd := len(text), len(text)
			if jnl >= 0 {
				jEnd = jStart + jnl
				jnlEnd = jEnd + 1
			}
			jmasked := text[jStart:jEnd]
			if linesMasked {
				jmasked = masked[jStart:jEnd]
			}
			jt := strings.TrimSpace(jmasked)
			if jt == "" || jt == "}" || strings.HasPrefix(jt, "/*") || strings.HasPrefix(jt, "//") {
				jStart = jnlEnd
				continue
			}
			if strings.HasPrefix(jt, target+":") {
				rest := strings.TrimSpace(jt[len(target)+1:])
				if rest == "" || rest == ";" {
					matched = true
				}
			}
			break
		}
		if matched {
			edits = append(edits, textEdit{start: lineStart, end: nlEnd})
		}
		lineStart = nlEnd
	}
	return edits
}

func validCleanupIdent(s string) bool {
	if s == "" || !(s[0] == '_' || s[0] >= 'A' && s[0] <= 'Z' || s[0] >= 'a' && s[0] <= 'z') {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if !(c == '_' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

// collectReadableUnusedLabelEdits removes standalone generated labels that no
// goto in the rendered text references. Labels are file-unique enough that a
// whole-text reference scan is conservative.
func collectReadableUnusedLabelEdits(e *ssaEmitter, text string) []textEdit {
	masked := cleanupCodeMasked(text, e)
	linesMasked := len(masked) == len(text)
	referenced := make(map[string]struct{})
	for i := 0; i+5 <= len(masked); i++ {
		if masked[i] != 'g' || !cleanupKeywordAt(masked, i, "goto") {
			continue
		}
		j := i + 4
		for j < len(masked) && (masked[j] == ' ' || masked[j] == '\t' || masked[j] == '\n' || masked[j] == '\r') {
			j++
		}
		start := j
		for j < len(masked) && isIdentByte(masked[j]) {
			j++
		}
		if j > start {
			name := masked[start:j]
			k := j
			for k < len(masked) && (masked[k] == ' ' || masked[k] == '\t' || masked[k] == '\n' || masked[k] == '\r') {
				k++
			}
			if k < len(masked) && masked[k] == ';' {
				referenced[name] = struct{}{}
			}
		}
		i = j
	}
	var edits []textEdit
	for lineStart := 0; lineStart < len(text); {
		nl := strings.IndexByte(text[lineStart:], '\n')
		lineEnd, nlEnd := len(text), len(text)
		if nl >= 0 {
			lineEnd = lineStart + nl
			nlEnd = lineEnd + 1
		}
		maskedRaw := text[lineStart:lineEnd]
		if linesMasked {
			maskedRaw = masked[lineStart:lineEnd]
		}
		mt := strings.TrimSpace(maskedRaw)
		if strings.HasPrefix(mt, "L_") {
			if colon := strings.IndexByte(mt, ':'); colon > 0 {
				name := mt[:colon]
				rest := strings.TrimSpace(mt[colon+1:])
				if validCleanupIdent(name) && (rest == "" || rest == ";") {
					if _, used := referenced[name]; !used {
						edits = append(edits, textEdit{start: lineStart, end: nlEnd})
					}
				}
			}
		}
		lineStart = nlEnd
	}
	return edits
}
