package csource

import "strings"

// maxSourceLine bounds one rendered line. A wide expression is broken at a
// space outside a string literal, which C treats as whitespace, so the line
// stays valid and a reader does not need horizontal scrolling.
const maxSourceLine = 180

// wrapStatement breaks text into lines no longer than maxSourceLine. The input
// is one statement line with its own indentation; the continuation lines get
// four more spaces.
func wrapStatement(text string) []string {
	if len(text) <= maxSourceLine {
		return []string{text}
	}
	indentEnd := 0
	for indentEnd < len(text) && text[indentEnd] == ' ' {
		indentEnd++
	}
	indent := text[:indentEnd]
	continuation := indent + "    "

	lines := make([]string, 0, len(text)/maxSourceLine+1)
	remaining := text
	prefix := ""
	for len(prefix)+len(remaining) > maxSourceLine {
		limit := maxSourceLine - len(prefix)
		if limit <= len(indent)+8 {
			break
		}
		cut := breakPoint(remaining, limit)
		if cut <= 0 {
			break
		}
		piece := strings.TrimRight(remaining[:cut], " ")
		lines = append(lines, prefix+piece)
		remaining = strings.TrimLeft(remaining[cut:], " ")
		prefix = continuation
	}
	if remaining != "" {
		lines = append(lines, prefix+remaining)
	}
	return lines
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
	if e.fn == nil && len(e.phiValues) > 0 {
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

func writeWrapped(out *strings.Builder, text string) {
	for _, line := range wrapStatement(text) {
		out.WriteString(line)
		out.WriteByte('\n')
	}
}
