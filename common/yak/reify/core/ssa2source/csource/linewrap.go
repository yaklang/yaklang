package csource

import "strings"

// maxSourceLine bounds one rendered line. A wide expression is broken at a
// safe C boundary so valid output does not require horizontal scrolling.
const maxSourceLine = 140

// finalSourceLine is the hard bound enforced after annotations settle.
const finalSourceLine = 140

type lineWrapBreak struct {
	start       int
	end         int
	replacement string
}

type lineWrapCandidate struct {
	start int
	end   int
	keep  byte
	score int
}

// lineWrapBreaks returns non-overlapping edits that break one overlong line at
// a scored lexical boundary outside literals and casts. No backslash
// continuation is emitted for ordinary code lines.
func lineWrapBreaks(line string, _ bool, width int) []lineWrapBreak {
	if len(line) <= width {
		return nil
	}
	trimmed := strings.TrimLeft(line, " \t")
	if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "//") {
		return nil
	}
	if strings.HasSuffix(strings.TrimRight(line, " \t"), "\\") {
		return nil
	}
	indentEnd := 0
	for indentEnd < len(line) && (line[indentEnd] == ' ' || line[indentEnd] == '\t') {
		indentEnd++
	}
	baseIndent := line[:indentEnd]
	if maxIndent := width - 40; len(baseIndent) > maxIndent {
		baseIndent = baseIndent[:maxIndent]
	}
	continuation := baseIndent + "    "
	commentLine := strings.HasPrefix(trimmed, "/*")

	castMask := make([]bool, len(line))
	validSplits := make(map[int]bool)
	var candidates []lineWrapCandidate
	parenDepth := 0
	inBlock := false
	inLineComment := false
	for i := 0; i < len(line); {
		if commentLine && !inBlock && !inLineComment {
			// A full-line block comment has no code structure to protect; only
			// split at spaces so the continuation stays inside the comment.
			switch line[i] {
			case ' ', '\t':
				j := i
				for j < len(line) && (line[j] == ' ' || line[j] == '\t') {
					j++
				}
				if i >= indentEnd && i > 0 && j < len(line) {
					candidates = append(candidates, lineWrapCandidate{start: i, end: j, score: 8})
				}
				i = j
				continue
			}
			i++
			continue
		}
		ch := line[i]
		if inLineComment {
			break
		}
		if inBlock {
			if ch == '*' && i+1 < len(line) && line[i+1] == '/' {
				inBlock = false
				i += 2
				continue
			}
			i++
			continue
		}
		if ch == '/' && i+1 < len(line) && line[i+1] == '*' {
			inBlock = true
			i += 2
			continue
		}
		if ch == '/' && i+1 < len(line) && line[i+1] == '/' {
			inLineComment = true
			i += 2
			continue
		}
		if ch == '"' || ch == '\'' {
			quote := ch
			j := i + 1
			var splits []int
			for j < len(line) {
				if line[j] == '\\' && j+1 < len(line) {
					j++
					switch line[j] {
					case 'x', 'X':
						j++
						for n := 0; n < 2 && j < len(line) && isWrapHexDigit(line[j]); n++ {
							j++
						}
					case 'u':
						j++
						for n := 0; n < 4 && j < len(line); n++ {
							j++
						}
					case 'U':
						j++
						for n := 0; n < 8 && j < len(line); n++ {
							j++
						}
					default:
						if line[j] >= '0' && line[j] <= '7' {
							j++
							for n := 0; n < 2 && j < len(line) && line[j] >= '0' && line[j] <= '7'; n++ {
								j++
							}
						} else if j < len(line) {
							j++
						}
					}
				} else if line[j] == quote {
					break
				} else {
					j++
				}
				if quote == '"' && j < len(line) && line[j] != quote {
					splits = append(splits, j)
				}
			}
			if quote == '"' && j < len(line) && j > i+1 {
				for _, p := range splits {
					validSplits[p] = true
				}
			}
			i = j + 1
			continue
		}
		switch ch {
		case '(':
			isCast := false
			if close := simpleCastClose(line, i, len(line)); close > i {
				content := strings.TrimSpace(line[i+1 : close])
				if isLineCastTypeContent(content) {
					isCast = true
					for p := i; p <= close && p < len(line); p++ {
						castMask[p] = true
					}
				}
			}
			if !isCast && i > indentEnd {
				identStart := i
				for identStart > indentEnd && isIdentByte(line[identStart-1]) {
					identStart--
				}
				if identStart == indentEnd && i-identStart > width/2 {
					// A very long identifier leaves no room for its argument list.
					// Breaking before '(' keeps the identifier alone on its line.
					candidates = append(candidates, lineWrapCandidate{start: i, end: i, score: 12})
				}
			}
			if !isCast && i > 0 && i+1 < len(line) && line[i+1] != ')' && line[i+1] != ',' && line[i+1] != ';' {
				candidates = append(candidates, lineWrapCandidate{start: i, end: i + 1, keep: '(', score: 2})
			}
			parenDepth++
		case ')':
			if parenDepth > 0 {
				parenDepth--
			}
		case ',':
			if !castMask[i] {
				j := i + 1
				for j < len(line) && (line[j] == ' ' || line[j] == '\t') {
					j++
				}
				if j < len(line) && line[j] != ')' && line[j] != ',' && line[j] != ';' && line[j] != '}' && line[j] != ']' {
					candidates = append(candidates, lineWrapCandidate{start: i, end: j, keep: ',', score: commaWrapScore(parenDepth)})
				}
				if j > i+1 {
					i = j
					continue
				}
			}
		case ' ', '\t':
			j := i
			for j < len(line) && (line[j] == ' ' || line[j] == '\t') {
				j++
			}
			if i >= indentEnd && i > 0 && j < len(line) && !castMask[i] && !castMask[j-1] {
				if canBreakAtSpace(line, i, j) {
					score := spaceWrapScore(line, i, j, parenDepth)
					candidates = append(candidates, lineWrapCandidate{start: i, end: j, score: score})
				}
			}
			i = j
			continue
		}
		i++
	}
	var breaks []lineWrapBreak
	segStart := 0
	prefixLen := 0
	for len(line)-segStart > width-prefixLen {
		limit := width - prefixLen
		if limit <= 1 {
			limit = 1
		}
		best := -1
		bestScore := -1 << 30
		bestPos := -1
		for ci, c := range candidates {
			if c.start < segStart {
				continue
			}
			pieceEnd := c.start
			if c.keep != 0 {
				pieceEnd = c.start + 1
			}
			if pieceEnd <= segStart || pieceEnd-segStart > limit {
				continue
			}
			if strings.TrimSpace(line[c.end:]) == "" {
				continue
			}
			if c.score > bestScore || (c.score == bestScore && c.start > bestPos) {
				best = ci
				bestScore = c.score
				bestPos = c.start
			}
		}
		if best < 0 {
			// The current segment starts with an unbreakable token wider than
			// the limit. Keep it alone on its line and wrap at the earliest later
			// break rather than abandoning every break on the line.
			for ci, c := range candidates {
				if c.start < segStart || c.end <= segStart || strings.TrimSpace(line[c.end:]) == "" {
					continue
				}
				if best < 0 || c.start < candidates[best].start {
					best = ci
				}
			}
		}
		if best >= 0 {
			c := candidates[best]
			replacement := "\n" + continuation
			if c.keep != 0 {
				replacement = string(c.keep) + replacement
			}
			breaks = append(breaks, lineWrapBreak{start: c.start, end: c.end, replacement: replacement})
			segStart = c.end
			prefixLen = len(continuation)
			continue
		}
		// Split a long string literal into adjacent literals so the physical
		// line stays inside the bound without a backslash continuation.
		split := -1
		maxPos := segStart + limit - 1
		if maxPos >= len(line) {
			maxPos = len(line) - 1
		}
		for pos := maxPos; pos > segStart+1; pos-- {
			if validSplits[pos] {
				split = pos
				break
			}
		}
		if split > 0 {
			breaks = append(breaks, lineWrapBreak{
				start:       split,
				end:         split,
				replacement: "\"\n" + continuation + "\"",
			})
			segStart = split
			prefixLen = len(continuation) + 1
			continue
		}
		// No safe break fits. Leave the unbreakable token on its own line
		// rather than inserting a code-line backslash continuation.
		break
	}
	return breaks
}

func commaWrapScore(depth int) int {
	score := 30 - depth*4
	if score < 4 {
		score = 4
	}
	return score
}

func isWrapHexDigit(ch byte) bool {
	return ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f' || ch >= 'A' && ch <= 'F'
}

// isLineCastTypeContent reports whether the text inside a pair of
// parentheses on one line looks like a C type name. It is used to keep cast
// spellings such as `(const uint64_t *)` on one physical line.
func isLineCastTypeContent(content string) bool {
	if content == "" {
		return false
	}
	for i := 0; i < len(content); i++ {
		ch := content[i]
		if ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '_' || ch == ' ' || ch == '\t' || ch == '*' {
			continue
		}
		return false
	}
	fields := strings.Fields(content)
	if len(fields) == 0 {
		return false
	}
	hasPointer := false
	for _, f := range fields {
		if f == "*" {
			hasPointer = true
			continue
		}
		if strings.HasPrefix(f, "*") {
			// A parameter name after the pointer star, such as "*p0", is a
			// declarator, not a type name.
			if strings.Trim(f, "*") != "" {
				return false
			}
			hasPointer = true
			continue
		}
		word := strings.TrimRight(f, "*")
		if word == "" || strings.Contains(word, "*") {
			return false
		}
		if len(word) != len(f) {
			hasPointer = true
		}
		if isCastTypeWord(word) || strings.HasPrefix(word, "reify_") {
			continue
		}
		if hasPointer && isCIdentifier(word) {
			continue
		}
		return false
	}
	return hasPointer || len(fields) >= 1
}

func isCastTypeWord(word string) bool {
	switch word {
	case "void", "char", "short", "int", "long", "float", "double", "signed", "unsigned",
		"const", "volatile", "struct", "union", "enum", "bool", "_Bool", "size_t", "ssize_t",
		"ptrdiff_t", "intptr_t", "uintptr_t", "wchar_t":
		return true
	}
	if strings.HasPrefix(word, "uint") || strings.HasPrefix(word, "int") || strings.HasPrefix(word, "__reify_") || strings.HasPrefix(word, "recovered_") {
		return true
	}
	return false
}

func canBreakAtSpace(line string, i, j int) bool {
	if i <= 0 || j >= len(line) {
		return false
	}
	prev := line[i-1]
	next := line[j]
	if prev == '(' || prev == '.' || next == ')' || next == ',' || next == ';' || next == '.' {
		return false
	}
	if prev == '>' && i >= 2 && line[i-2] == '-' {
		return false
	}
	if next == '>' && j+1 < len(line) && line[j+1] == '-' {
		return false
	}
	if next == '-' && j+2 < len(line) && line[j+1] == '>' {
		return false
	}
	return true
}

// spaceWrapScore ranks a whitespace break. Higher scores are preferred. The
// score drops with parenthesis depth so outer statement boundaries win over
// deeply nested argument boundaries.
func spaceWrapScore(line string, i, j, depth int) int {
	base := 8
	prefix := line[:i]
	switch {
	case strings.HasSuffix(prefix, "&&"), strings.HasSuffix(prefix, "||"):
		base = 26
	case strings.HasSuffix(prefix, "=="), strings.HasSuffix(prefix, "!="),
		strings.HasSuffix(prefix, "<="), strings.HasSuffix(prefix, ">="):
		base = 22
	case strings.HasSuffix(prefix, "<"), strings.HasSuffix(prefix, ">"):
		if !(len(prefix) >= 2 && (prefix[len(prefix)-2] == '<' || prefix[len(prefix)-2] == '>' || prefix[len(prefix)-2] == '-')) {
			base = 22
		}
	case strings.HasSuffix(prefix, "="):
		if len(prefix) >= 2 {
			prev := prefix[len(prefix)-2]
			if prev == '=' || prev == '!' || prev == '<' || prev == '>' || prev == '+' || prev == '-' || prev == '*' || prev == '/' || prev == '%' || prev == '&' || prev == '|' || prev == '^' {
				base = 18
				break
			}
		}
		base = 20
	case strings.HasSuffix(prefix, "+"), strings.HasSuffix(prefix, "-"):
		if len(prefix) >= 2 {
			prev := prefix[len(prefix)-2]
			if prev == '+' || prev == '-' || prev == '>' || prev == '=' {
				base = 8
				break
			}
			if prev == ' ' || prev == '\t' || prev == '(' || prev == ',' || prev == '=' || prev == '?' || prev == ':' {
				base = 8
				break
			}
		}
		base = 16
	case strings.HasSuffix(prefix, "?"), strings.HasSuffix(prefix, ":"):
		base = 12
	}
	score := base - depth*4
	if score < 1 {
		score = 1
	}
	return score
}

// wrapStatement breaks text into lines no longer than maxSourceLine. The input
// is one statement line with its own indentation; the continuation lines get
// four more spaces.
func wrapStatement(text string) []string {
	if len(text) <= maxSourceLine && !strings.Contains(text, "\n") {
		return []string{text}
	}
	var out []string
	for _, line := range strings.Split(text, "\n") {
		breaks := lineWrapBreaks(line, false, maxSourceLine)
		if len(breaks) == 0 {
			out = append(out, line)
			continue
		}
		var b strings.Builder
		pos := 0
		for _, br := range breaks {
			b.WriteString(line[pos:br.start])
			b.WriteString(br.replacement)
			pos = br.end
		}
		b.WriteString(line[pos:])
		out = append(out, strings.Split(b.String(), "\n")...)
	}
	return out
}

const maxFinalIndent = 80

func collectReadableFinalIndentEdits(text string) []textEdit {
	var edits []textEdit
	for start := 0; start < len(text); {
		end := strings.IndexByte(text[start:], '\n')
		lineEnd := len(text)
		if end >= 0 {
			lineEnd = start + end
		}
		lead := 0
		for start+lead < lineEnd && (text[start+lead] == ' ' || text[start+lead] == '\t') {
			lead++
		}
		if lead > maxFinalIndent {
			edits = append(edits, textEdit{start: start + maxFinalIndent, end: start + lead, text: ""})
		}
		if end < 0 {
			break
		}
		start = lineEnd + 1
	}
	return edits
}

// wrapReadableFinalText normalizes pathological nesting indentation, then
// enforces the final line bound after all annotations have settled.
func wrapReadableFinalText(e *ssaEmitter, text string) string {
	if edits := collectReadableFinalIndentEdits(text); len(edits) > 0 {
		text, _ = applySimplifyEdits(text, nil, edits)
	}
	text, _ = applySimplifyEdits(text, nil, collectReadableFinalLineWrapEdits(e, text))
	return packReadableFinalLines(text)
}

func packableStatementLine(line string) bool {
	s := strings.TrimSpace(line)
	if s == "" || !strings.HasSuffix(s, ";") || len(line) > finalSourceLine {
		return false
	}
	if strings.Contains(s, "/*") || strings.Contains(s, "*/") || strings.Contains(s, "//") || strings.HasSuffix(s, "\\") {
		return false
	}
	if strings.HasPrefix(s, "#") || strings.HasPrefix(s, "case ") || strings.HasPrefix(s, "default:") {
		return false
	}
	if colon := strings.IndexByte(s, ':'); colon > 0 {
		if !strings.Contains(s[:colon], "?") && !strings.Contains(s[:colon], "::") {
			ident := true
			for i := 0; i < colon; i++ {
				if !isIdentByte(s[i]) {
					ident = false
					break
				}
			}
			if ident {
				return false
			}
		}
	}
	return true
}

func leadingSpacePrefix(line string) string {
	i := 0
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	return line[:i]
}

func packReadableFinalLines(text string) string {
	if !strings.Contains(text, "\n") {
		return text
	}
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		s := strings.TrimSpace(line)
		if len(out) > 0 && s != "" && s != "{" && s != "else" && !strings.HasPrefix(s, "#") && !strings.HasPrefix(s, "//") && !strings.HasPrefix(s, "/*") {
			prev := out[len(out)-1]
			prevTrim := strings.TrimSpace(prev)
			if prevTrim != "" && prevTrim != "{" && len(leadingSpacePrefix(prev)) == len(leadingSpacePrefix(line)) &&
				packableStatementLine(prev) && packableStatementLine(line) {
				if merged := strings.TrimRight(prev, " \t") + " " + s; len(merged) <= finalSourceLine {
					out[len(out)-1] = merged
					continue
				}
			}
			if (s == "}" || s == "};") &&
				prevTrim != "" && !strings.HasPrefix(prevTrim, "#") && !strings.HasPrefix(prevTrim, "/*") &&
				!strings.HasSuffix(prevTrim, "{") && !strings.HasSuffix(prevTrim, "\\") && !strings.HasSuffix(prevTrim, ":") {
				if merged := strings.TrimRight(prev, " \t") + " " + s; len(merged) <= finalSourceLine {
					out[len(out)-1] = merged
					continue
				}
			}
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// collectReadablePackLinesEdits mirrors packReadableFinalLines as text edits
// so the readable pipeline can compact statement tails before source-map
// ranges are built. Both raw and source-map outputs then share one layout.
func collectReadablePackLinesEdits(_ *ssaEmitter, text string) []textEdit {
	if !strings.Contains(text, "\n") {
		return nil
	}
	type packRecord struct {
		merged    string
		lastEnd   int
		indentLen int
	}
	var edits []textEdit
	var out []packRecord
	start := 0
	for start <= len(text) {
		contentEnd := len(text)
		if nl := strings.IndexByte(text[start:], '\n'); nl >= 0 {
			contentEnd = start + nl
		}
		line := text[start:contentEnd]
		s := strings.TrimSpace(line)
		if len(out) > 0 && s != "" && s != "{" && s != "else" && !strings.HasPrefix(s, "#") && !strings.HasPrefix(s, "//") && !strings.HasPrefix(s, "/*") {
			prev := &out[len(out)-1]
			prevTrim := strings.TrimSpace(prev.merged)
			lineIndent := len(leadingSpacePrefix(line))
			if prevTrim != "" && prevTrim != "{" && prev.indentLen == lineIndent &&
				packableStatementLine(prev.merged) && packableStatementLine(line) {
				if merged := strings.TrimRight(prev.merged, " \t") + " " + s; len(merged) <= finalSourceLine {
					editStart := prev.lastEnd
					for editStart > 0 && (text[editStart-1] == ' ' || text[editStart-1] == '\t') {
						editStart--
					}
					edits = append(edits, textEdit{start: editStart, end: contentEnd, text: " " + s})
					prev.merged = merged
					prev.lastEnd = contentEnd
					if contentEnd >= len(text) {
						break
					}
					start = contentEnd + 1
					continue
				}
			}
			if (s == "}" || s == "};") &&
				prevTrim != "" && !strings.HasPrefix(prevTrim, "#") && !strings.HasPrefix(prevTrim, "/*") &&
				!strings.HasSuffix(prevTrim, "{") && !strings.HasSuffix(prevTrim, "\\") && !strings.HasSuffix(prevTrim, ":") {
				if merged := strings.TrimRight(prev.merged, " \t") + " " + s; len(merged) <= finalSourceLine {
					editStart := prev.lastEnd
					for editStart > 0 && (text[editStart-1] == ' ' || text[editStart-1] == '\t') {
						editStart--
					}
					edits = append(edits, textEdit{start: editStart, end: contentEnd, text: " " + s})
					prev.merged = merged
					prev.lastEnd = contentEnd
					if contentEnd >= len(text) {
						break
					}
					start = contentEnd + 1
					continue
				}
			}
		}
		out = append(out, packRecord{merged: line, lastEnd: contentEnd, indentLen: len(leadingSpacePrefix(line))})
		if contentEnd >= len(text) {
			break
		}
		start = contentEnd + 1
	}
	return edits
}

func collectReadableLineWrapEdits(_ *ssaEmitter, text string) []textEdit {
	return collectRenderedLineWrapEdits(text, false, maxSourceLine)
}

func collectReadableFinalLineWrapEdits(_ *ssaEmitter, text string) []textEdit {
	return collectRenderedLineWrapEdits(text, true, finalSourceLine)
}

// collectRenderedLineWrapEdits wraps long lines after all other rewrites have
// settled, so every emitter path shares one line-bound guarantee.
func collectRenderedLineWrapEdits(text string, allowSplice bool, width int) []textEdit {
	var edits []textEdit
	for start := 0; start < len(text); {
		end := strings.IndexByte(text[start:], '\n')
		lineEnd := len(text)
		if end >= 0 {
			lineEnd = start + end
		}
		line := text[start:lineEnd]
		if !strings.HasSuffix(line, "\r") {
			for _, br := range lineWrapBreaks(line, allowSplice, width) {
				edits = append(edits, textEdit{start: start + br.start, end: start + br.end, text: br.replacement})
			}
		}
		if end < 0 {
			break
		}
		start = lineEnd + 1
	}
	return edits
}

// breakPoint returns the index of the last space at or before limit that is
// outside a string or character literal. It returns -1 when the text cannot be
// split there.
func breakPoint(text string, limit int) int {
	if limit > len(text) {
		limit = len(text)
	}
	inString, inChar, escaped := false, false, false
	last := -1
	for index := 0; index < len(text); index++ {
		char := text[index]
		if escaped {
			escaped = false
			continue
		}
		switch {
		case inString || inChar:
			switch char {
			case '\\':
				escaped = true
			case '"':
				if inString {
					inString = false
				}
			case '\'':
				if inChar {
					inChar = false
				}
			}
		case char == '"':
			inString = true
		case char == '\'':
			inChar = true
		case char == ' ':
			if index > 0 && index <= limit {
				last = index
			}
		}
	}
	return last
}

// writeStatement writes one line, wrapped when it is too wide.
func (e *ssaEmitter) writeStatement(text string) {
	text = e.repairAssignment(text)
	if isSelfAssignment(text) {
		return
	}
	if e.fn == nil {
		start := e.body.Len()
		for _, line := range wrapStatement(text) {
			e.body.WriteString(line)
			e.body.WriteByte('\n')
		}
		e.notePhiCopy(start, text)
		return
	}
	for _, line := range wrapStatement(text) {
		e.out.WriteString(line)
		e.out.WriteByte('\n')
	}
}

// isSelfAssignment reports `name = name;` with nothing else on the line.
func isSelfAssignment(text string) bool {
	line := strings.TrimSpace(text)
	if !strings.HasSuffix(line, ";") {
		return false
	}
	line = strings.TrimSuffix(line, ";")
	equal := strings.Index(line, " = ")
	if equal <= 0 || strings.Contains(line[equal+3:], "=") {
		return false
	}
	return strings.TrimSpace(line[:equal]) == strings.TrimSpace(line[equal+3:]) &&
		validIdentifier(strings.TrimSpace(line[:equal]))
}
