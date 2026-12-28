package csource

import "strings"

// maxSourceLine bounds one rendered line. A wide expression is broken at a
// safe C boundary so valid output does not require horizontal scrolling.
const maxSourceLine = 180

// finalSourceLine is the hard bound enforced after annotations settle.
const finalSourceLine = 140

type lineWrapBreak struct {
	start       int
	end         int
	replacement string
}

// lineWrapBreaks returns non-overlapping edits that break one overlong line at
// whitespace, comma, or opening-parenthesis boundaries outside literals and
// comments. The returned positions are byte offsets in line.
func lineWrapBreaks(line string, allowSplice bool, width int) []lineWrapBreak {
	if len(line) <= width {
		return nil
	}
	trimmed := strings.TrimLeft(line, " \t")
	if strings.HasSuffix(strings.TrimRight(line, " \t"), "\\") {
		return nil
	}
	if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "//") {
		if !allowSplice {
			return nil
		}
		return hardSpliceBreaks(line, width)
	}
	commentLine := strings.HasPrefix(trimmed, "/*")
	indentEnd := 0
	for indentEnd < len(line) && (line[indentEnd] == ' ' || line[indentEnd] == '\t') {
		indentEnd++
	}
	baseIndent := line[:indentEnd]
	if maxIndent := width - 40; len(baseIndent) > maxIndent {
		baseIndent = baseIndent[:maxIndent]
	}
	continuation := baseIndent + "    "
	type candidate struct {
		start, end int
		keep       byte
	}
	var candidates []candidate
	inString, inChar, inBlock, escaped := false, false, false, false
	for i := 0; i < len(line); {
		ch := line[i]
		if inBlock {
			if ch == '*' && i+1 < len(line) && line[i+1] == '/' {
				inBlock = false
				i += 2
				continue
			}
			if !commentLine {
				i++
				continue
			}
		}
		if escaped {
			escaped = false
			i++
			continue
		}
		if inString || inChar {
			switch ch {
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
			i++
			continue
		}
		switch {
		case ch == '/' && i+1 < len(line) && line[i+1] == '/':
			i = len(line)
			continue
		case ch == '/' && i+1 < len(line) && line[i+1] == '*':
			inBlock = true
			i += 2
			continue
		case ch == '"':
			inString = true
			i++
			continue
		case ch == '\'':
			inChar = true
			i++
			continue
		}
		if ch == ' ' || ch == '\t' {
			j := i
			for j < len(line) && (line[j] == ' ' || line[j] == '\t') {
				j++
			}
			if i >= indentEnd && i > 0 && j < len(line) {
				prev := line[i-1]
				if prev != ' ' && prev != '\t' && prev != '(' && prev != '.' && line[j] != ')' && line[j] != ',' && line[j] != ';' {
					candidates = append(candidates, candidate{start: i, end: j})
				}
			}
			i = j
			continue
		}
		if ch == ',' {
			j := i + 1
			for j < len(line) && (line[j] == ' ' || line[j] == '\t') {
				j++
			}
			if j < len(line) && line[j] != ')' && line[j] != ',' && line[j] != ';' && line[j] != '}' {
				candidates = append(candidates, candidate{start: i, end: j, keep: ch})
			}
			i = j
			continue
		}
		i++
	}
	var breaks []lineWrapBreak
	segStart := 0
	prefixLen := 0
	for {
		remaining := line[segStart:]
		if len(remaining) == 0 || len(remaining) <= width-prefixLen {
			break
		}
		limit := width - prefixLen
		if limit <= 0 {
			if !allowSplice {
				break
			}
			breaks = append(breaks, lineWrapBreak{start: segStart, end: segStart, replacement: "\\\n"})
			prefixLen = 0
			continue
		}
		best := -1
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
			best = ci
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
		if !allowSplice {
			for ci, c := range candidates {
				if c.start < segStart {
					continue
				}
				pieceEnd := c.start
				if c.keep != 0 {
					pieceEnd = c.start + 1
				}
				if pieceEnd > segStart && strings.TrimSpace(line[c.end:]) != "" {
					best = ci
					break
				}
			}
			if best < 0 {
				break
			}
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
		// No safe whitespace/comma boundary fits. Insert a C line splice
		// (backslash-newline) so the physical line respects the bound. The
		// splice is removed before tokenization, keeping tokens intact.
		hard := segStart + limit - 1
		if hard > len(line) {
			hard = len(line)
		}
		if hard <= segStart {
			hard = segStart + 1
		}
		for hard < len(line) && line[hard]&0xC0 == 0x80 {
			hard++
		}
		if hard >= len(line) {
			break
		}
		breaks = append(breaks, lineWrapBreak{start: hard, end: hard, replacement: "\\\n"})
		segStart = hard
		prefixLen = 0
	}
	return breaks
}

func hardSpliceBreaks(line string, width int) []lineWrapBreak {
	if len(line) <= width {
		return nil
	}
	var breaks []lineWrapBreak
	start := 0
	for len(line)-start > width-1 {
		hard := start + width - 1
		for hard < len(line) && line[hard]&0xC0 == 0x80 {
			hard++
		}
		if hard >= len(line) {
			break
		}
		breaks = append(breaks, lineWrapBreak{start: hard, end: hard, replacement: "\\\n"})
		start = hard
	}
	return breaks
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
	return text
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
