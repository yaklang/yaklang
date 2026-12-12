package csource

import "strings"

// A nested if can join its parent only when it is the entire arm and
// neither has an else. Match the emitter's own unwrapped headers and
// closing lines. Braces inside expressions and comments are not delimiters.
// Record which closing braces can fall through, including those of else
// arms. Closing a loop instead returns to the header.
func conditionalEnds(lines []string) (map[int]int, []bool) {
	open := make(map[int]int)
	closeAt := make(map[int]int)
	closesIf := make([]bool, len(lines))
	for i, line := range lines {
		text := strings.TrimLeft(line, " ")
		indent := len(line) - len(text)
		switch {
		case strings.HasPrefix(text, "if (") && strings.HasSuffix(text, ") {\n"):
			open[indent] = i
		case strings.HasPrefix(text, "} else "):
			open[indent] = -1
		case text == "}\n":
			if start, ok := open[indent]; ok {
				closesIf[i] = true
				if start >= 0 {
					closeAt[start] = i
				}
				delete(open, indent)
			}
		}
	}
	return closeAt, closesIf
}

func (e *ssaEmitter) joinConditions(firstRange int) {
	body := e.body.String()
	if strings.Count(body, "if (") < 2 {
		return
	}
	lines := strings.SplitAfter(body, "\n")
	closeAt, _ := conditionalEnds(lines)
	drop := make(map[int]bool)
	var edits []textEdit
	offset, indent := 0, 0
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if drop[i] {
			edits = append(edits, textEdit{start: offset, end: offset + len(line)})
			indent -= 4
			offset += len(line)
			continue
		}
		if indent > 0 && strings.HasPrefix(line, strings.Repeat(" ", indent)) {
			edits = append(edits, textEdit{start: offset, end: offset + indent})
		}
		// Keep each condition in its own parentheses, including || or
		// comma expressions. && preserves order and skips later tests.
		width := len(line) - indent - 1 + 2
		start := i
		for closeAt[i] > 0 && closeAt[i+1] == closeAt[i]-1 && closeAt[i+1] > i+1 {
			next := strings.TrimLeft(lines[i+1], " ")
			width += len(" && ") + len(next) - len("if  {\n")
			if width > maxSourceLine {
				break
			}
			if i == start {
				prefix := offset + strings.Index(line, "if (")
				edits = append(edits, textEdit{start: prefix, end: prefix + 3, text: "if ("})
			}
			offset += len(line)
			i++
			line = lines[i]
			edits = append(edits, textEdit{start: offset - 3, end: offset + len(line) - len(next) + 3, text: " && "})
			drop[closeAt[i]] = true
			indent += 4
		}
		offset += len(line)
		if i > start {
			edits = append(edits, textEdit{start: offset - 3, end: offset, text: ") {\n"})
		}
	}
	e.editBody(firstRange, edits)
}
