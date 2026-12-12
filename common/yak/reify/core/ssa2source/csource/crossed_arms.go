package csource

import (
	"regexp"
	"strings"
)

var scalarJump = regexp.MustCompile(`^if \(([vp][0-9]+) (==|!=) ([vp][0-9]+|0|0x[0-9a-fA-F]+ULL)\) goto (L_[A-Za-z0-9_]+);\n$`)

// A single object initializer inside a call is part of its expression.
// Do not confuse its braces with a change in block scope.
func armHasBlock(line string) bool {
	before, rest, open := strings.Cut(line, "{")
	if !open {
		return strings.Contains(line, "}")
	}
	init, tail, closed := strings.Cut(rest, "}")
	return !closed || !strings.HasSuffix(before, "[])") || strings.ContainsAny(before, "}\"'") ||
		!validIdentifier(strings.TrimSpace(init)) || strings.ContainsAny(tail, "{}\"'") || !strings.HasSuffix(tail, ");\n")
}

// Read a nonempty, straight-line section. Leave other guards, labels,
// nested blocks and any wrapped statements in their original scopes.
func plainArmEnd(lines []string, start int, indent string) int {
	at := start
	for at < len(lines) {
		s, ok := strings.CutPrefix(lines[at], indent)
		if !ok || strings.HasPrefix(s, " ") || !strings.HasSuffix(s, ";\n") ||
			strings.ContainsAny(s[:len(s)-2], ";:") || armHasBlock(s) || strings.HasPrefix(s, "if (") || terminalArmLine(s) {
			break
		}
		at++
	}
	if at == start || at >= len(lines) {
		return -1
	}
	return at
}

type crossedArm struct {
	guard, end              int
	left, op, right, target string
}

func crossedArmAt(lines []string, start int, indent string) (crossedArm, bool) {
	g := plainArmEnd(lines, start, indent)
	if g < 0 || g+2 >= len(lines) {
		return crossedArm{}, false
	}
	line, ok := strings.CutPrefix(lines[g], indent)
	if !ok {
		return crossedArm{}, false
	}
	m := scalarJump.FindStringSubmatch(line)
	if m == nil {
		return crossedArm{}, false
	}
	end := plainArmEnd(lines, g+2, indent)
	return crossedArm{guard: g, end: end, left: m[1], op: m[2], right: m[3], target: m[4]}, end >= 0
}

// Two arms sometimes test the same register at their ends and jump to
// each other's suffix. A shared test after the if reads the value left by
// the chosen prefix. Each suffix must have just that one incoming goto.
func (e *ssaEmitter) joinCrossedArms(firstRange int) {
	body := e.body.String()
	if strings.Count(body, "goto L_") < 2 || !strings.Contains(body, "} else {\n") {
		return
	}
	lines := strings.SplitAfter(body, "\n")
	off := make([]int, len(lines)+1)
	for i, s := range lines {
		off[i+1] = off[i] + len(s)
	}
	var edits []textEdit
	moved := map[int]sourceRange{}
	for i := 0; i < len(lines); i++ {
		header := strings.TrimLeft(lines[i], " ")
		if !strings.HasPrefix(header, "if (") || !strings.HasSuffix(header, ") {\n") {
			continue
		}
		pad := lines[i][:len(lines[i])-len(header)]
		child := pad + "    "
		x, ok := crossedArmAt(lines, i+1, child)
		if !ok || lines[x.end] != pad+"} else {\n" {
			continue
		}
		y, ok := crossedArmAt(lines, x.end+1, child)
		if !ok || lines[y.end] != pad+"}\n" || x.left != y.left || x.right != y.right || x.op == y.op {
			continue
		}
		a, b, mid := x.guard, y.guard, x.end
		if x.target == y.target || lines[a+1] != y.target+": ;\n" || lines[b+1] != x.target+": ;\n" ||
			strings.Count(body, "goto "+x.target+";") != 1 || strings.Count(body, "goto "+y.target+";") != 1 {
			continue
		}
		close := pad + "}\n"
		test := pad + "if (" + y.left + " " + y.op + " " + y.right + ") {\n"
		suffix := body[off[a+2]:off[mid]]
		edits = append(edits, textEdit{start: off[a], end: off[mid]}, textEdit{start: off[b], end: off[b+2], text: close + test + suffix + lines[mid]})
		// Normal offset remapping cannot follow a statement moved forward.
		// Retain both condition origins and each instruction in that suffix.
		pos := remapEdited(off[b], edits) + len(close)
		for n := firstRange; n < len(e.sourceRanges); n++ {
			r := e.sourceRanges[n]
			if r.end <= r.start {
				continue
			}
			switch {
			case r.start >= off[a] && r.end <= off[a+1], r.start >= off[b] && r.end <= off[b+1]:
				r.start, r.end = pos, pos+len(test)-1
			case r.start >= off[a+2] && r.end <= off[mid]:
				delta := pos + len(test) - off[a+2]
				r.start += delta
				r.end += delta
			default:
				continue
			}
			moved[n] = r
		}
		i = y.end
	}
	e.editBody(firstRange, edits)
	for i, r := range moved {
		e.sourceRanges[i] = r
	}
}
