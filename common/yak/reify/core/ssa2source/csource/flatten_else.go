package csource

import "strings"

// A terminal then arm makes its else unnecessary. Otherwise an else
// containing just one if can become "else if". Do this before compacting
// guards, when all conditional statements still have braces.
func (e *ssaEmitter) flattenElse(firstRange int) {
	body := e.body.String()
	if !strings.Contains(body, "} else {\n") {
		return
	}
	lines := strings.SplitAfter(body, "\n")
	const elseIf = "} else "
	type arm struct{ start, other int }
	open := map[int]arm{}
	// A closed if that lost its else now spans multiple statements.
	// It cannot itself become the sole statement of an outer else.
	whole := map[int]int{}
	flatten, drop := map[int]string{}, map[int]bool{}
	for i, line := range lines {
		t := strings.TrimLeft(line, " ")
		indent := len(line) - len(t)
		switch {
		case strings.HasPrefix(t, "if (") && strings.HasSuffix(t, ") {\n"):
			open[indent] = arm{start: i}
		case t == "} else {\n":
			if a, ok := open[indent]; ok {
				a.other = i
				open[indent] = a
			}
		case t == "}\n":
			a, ok := open[indent]
			if !ok {
				continue
			}
			delete(open, indent)
			m := a.other
			if m > 0 && terminalArmLine(lines[m-1]) {
				flatten[m] = "}\n"
				drop[i] = true
				continue
			}
			// Preserve one-statement guards for compactGuards.
			if i == a.start+2 && terminalArmLine(lines[i-1]) &&
				len(lines[a.start])-len(" {\n")+1+len(strings.TrimSpace(lines[i-1])) <= maxGuardLine {
				continue
			}
			whole[a.start] = i
			// Joining lines drops an indent and adds the else prefix.
			if m > 0 && whole[m+1] == i-1 && len(lines[m+1])-1-4+len(elseIf) <= maxSourceLine {
				flatten[m] = elseIf
				drop[i] = true
			}
		}
	}
	if len(drop) == 0 {
		return
	}
	var edits []textEdit
	off, dedent := 0, 0
	for i, line := range lines {
		start := off
		off += len(line)
		if drop[i] {
			edits = append(edits, textEdit{start: start, end: off})
			dedent -= 4
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if dedent > 0 && indent >= dedent && flatten[i-1] != elseIf {
			edits = append(edits, textEdit{start: start, end: start + dedent})
		}
		if replacement := flatten[i]; replacement != "" {
			end := off
			if replacement == elseIf {
				next := lines[i+1]
				end += len(next) - len(strings.TrimLeft(next, " "))
			}
			edits = append(edits, textEdit{start: start + indent, end: end, text: replacement})
			dedent += 4
		}
	}
	e.editBody(firstRange, edits)
}

func terminalArmLine(line string) bool {
	text := strings.TrimSpace(line)
	if !strings.HasSuffix(text, ";") {
		return false
	}
	return text == "break;" || text == "continue;" || text == "return;" ||
		strings.HasPrefix(text, "return ") || strings.HasPrefix(text, "goto L_")
}
