package csource

import (
	"regexp"
	"sort"
	"strings"
)

type copyPoint struct {
	start, end     int
	target, source string
	prev           []int
}

// The emitter writes a plain assignment as "lhs = rhs;". Reject hidden
// writes and unrecognized transfers instead of treating them as reads.
var unsupportedCopyStatement = regexp.MustCompile(`^(?:if|while|do|for|switch|case|default|break|continue|goto|return)\b|\+\+|--|<<=|>>=|[^<>!=]=[^=]|;`)

func copyExpression(text string) bool {
	return !unsupportedCopyStatement.MatchString(text)
}

// The current body still has one braced statement per control transfer.
// Record both successors of each conditional and the actual join of its
// arms. Only a scalar assignment may span several lines. Its names
// have already been excluded by copyTemporaries.
func copyFlow(lines []string, types map[string]string) []copyPoint {
	type scope struct {
		start, other int
		loop         bool
		breaks       []int
	}
	var stack []scope
	points := make([]copyPoint, len(lines)+1)
	link := func(i, j int) { points[j].prev = append(points[j].prev, i) }
	labels := map[string]int{}
	jumps := map[int]string{}
	wrapped := false
	for i, line := range lines {
		p := &points[i]
		p.end = p.start + len(line)
		points[i+1].start = p.end
		text := strings.TrimSpace(line)
		switch {
		case wrapped:
			if strings.ContainsAny(text, "{}") || !copyExpression(strings.TrimSuffix(text, ";")) {
				return nil
			}
			wrapped = !strings.HasSuffix(text, ";")
		case strings.HasPrefix(text, "if ("):
			if !strings.HasSuffix(text, ") {") || !copyExpression(text[4:len(text)-3]) {
				return nil
			}
			stack = append(stack, scope{start: i})
		case text == "while (1) {":
			stack = append(stack, scope{start: i, loop: true})
		case text == "} else {":
			if len(stack) == 0 {
				return nil
			}
			s := &stack[len(stack)-1]
			if s.loop || s.other != 0 {
				return nil
			}
			s.other = i
			link(s.start, i+1)
			continue
		case text == "}":
			if len(stack) == 0 {
				return nil
			}
			s := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if s.loop {
				link(i, s.start)
				for _, b := range s.breaks {
					link(b, i+1)
				}
				continue
			}
			if s.other != 0 {
				link(s.other, i+1)
			} else {
				link(s.start, i+1)
			}
		case text == "break;" || text == "continue;":
			j := len(stack) - 1
			for j >= 0 && !stack[j].loop {
				j--
			}
			if j < 0 {
				return nil
			}
			if text == "break;" {
				stack[j].breaks = append(stack[j].breaks, i)
			} else {
				link(i, stack[j].start)
			}
			continue
		case strings.HasPrefix(text, "goto "):
			if !strings.HasSuffix(text, ";") || !validIdentifier(text[5:len(text)-1]) {
				return nil
			}
			jumps[i] = text[5 : len(text)-1]
			continue
		case strings.HasPrefix(text, "L_") && strings.HasSuffix(text, ": ;"):
			label := strings.TrimSuffix(text, ": ;")
			if _, seen := labels[label]; seen || !validIdentifier(label) {
				return nil
			}
			labels[label] = i
		case strings.HasPrefix(text, "return ") || text == "return;":
			if !strings.HasSuffix(text, ";") || !copyExpression(strings.TrimSpace(text[6:len(text)-1])) {
				return nil
			}
			continue
		case text == "" || strings.HasPrefix(text, "/*") && strings.HasSuffix(text, "*/"):
		default:
			dst, src, ok := strings.Cut(strings.TrimSuffix(text, ";"), " = ")
			wrapped = !strings.HasSuffix(text, ";")
			if wrapped && (!ok || !validIdentifier(dst) || strings.ContainsAny(src, "{}")) {
				return nil
			}
			if !copyExpression(dst) || !copyExpression(src) || ok && strings.Count(dst, "(") != strings.Count(dst, ")") {
				return nil
			}
			if ok && types[dst] != "" {
				p.target = dst
				if types[dst] == types[src] {
					p.source = src
				}
			}
		}
		link(i, i+1)
	}
	if wrapped || len(stack) != 0 {
		return nil
	}
	for i, label := range jumps {
		target, ok := labels[label]
		if !ok {
			return nil
		}
		link(i, target)
	}
	return points[:len(lines)]
}

// Walk back from each read to the reaching definitions. A write along
// this path cannot share the live name, except when it copies that name.
func copyConflicts(points []copyPoint, lines []string, name string, uses []int, seen []string) map[string]bool {
	var todo []int
	visit := func(i int) {
		if seen[i] != name {
			seen[i] = name
			todo = append(todo, i)
		}
	}
	for _, pos := range uses {
		i := sort.Search(len(points), func(i int) bool { return points[i].end > pos })
		if points[i].target == name && strings.TrimSpace(lines[i][:pos-points[i].start]) == "" {
			continue
		}
		visit(i)
	}
	conflict := make(map[string]bool)
	for len(todo) > 0 {
		i := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if i == 0 {
			return nil
		}
		for _, prev := range points[i].prev {
			p := &points[prev]
			if p.target == name {
				continue
			}
			if p.target != "" && p.source != name {
				conflict[p.target] = true
			}
			visit(prev)
		}
	}
	return conflict
}

// Earlier passes can already have removed all vN = vM copies. Avoid
// building a flow graph for constants, parameter moves and memory stores.
func hasScalarCopy(body string) bool {
	for {
		left, rest, ok := strings.Cut(body, " = v")
		if !ok {
			return false
		}
		if _, ok := parseValueName(strings.TrimSpace(left[strings.LastIndexByte(left, '\n')+1:])); ok {
			return true
		}
		body = rest
	}
}

// Join only identically declared scalar copies. All members of both
// groups must be compatible, including copies joined earlier in the pass.
func (e *ssaEmitter) mergeCopyNames(firstRange int) {
	if len(e.copySites) == 0 || !hasScalarCopy(e.body.String()) {
		return
	}
	lines := strings.SplitAfter(e.body.String(), "\n")
	types, uses := e.copyTemporaries(lines)
	points := copyFlow(lines, types)
	visited := make([]string, len(points))
	conflicts := map[string]map[string]bool{}
	groups := map[string][]string{}
	for _, p := range points {
		if p.source == "" {
			continue
		}
		for _, name := range []string{p.target, p.source} {
			if _, seen := conflicts[name]; !seen {
				if e.ctx != nil && e.ctx.Err() != nil {
					return
				}
				conflicts[name] = copyConflicts(points, lines, name, uses[name], visited)
				if conflicts[name] != nil {
					groups[name] = []string{name}
				}
			}
		}
	}
	merged := false
outer:
	for _, p := range points {
		if p.source == "" {
			continue
		}
		a, b := groups[p.target], groups[p.source]
		if len(a) == 0 || len(b) == 0 || a[0] == b[0] {
			continue
		}
		for _, x := range a {
			for _, y := range b {
				if conflicts[x][y] || conflicts[y][x] {
					continue outer
				}
			}
		}
		if len(b[0]) < len(a[0]) {
			a, b = b, a
		}
		merged = true
		group := append(a, b...)
		for _, x := range group {
			groups[x] = group
		}
	}
	if !merged {
		return
	}
	var edits []textEdit
	for i, p := range points {
		if p.source != "" && groups[p.target] != nil && groups[p.source] != nil && groups[p.target][0] == groups[p.source][0] {
			edits = append(edits, textEdit{start: p.start, end: p.end})
			continue
		}
		for _, loc := range valueNamePattern.FindAllStringIndex(lines[i], -1) {
			name := lines[i][loc[0]:loc[1]]
			if group := groups[name]; group != nil && group[0] != name {
				edits = append(edits, textEdit{start: p.start + loc[0], end: p.start + loc[1], text: group[0]})
			}
		}
	}
	if len(edits) != 0 {
		e.editBody(firstRange, edits)
		e.trimEmptyCopyArms(firstRange)
	}
}

// Removing the last copy in one arm can leave an empty branch. Always
// evaluate the condition, even if both arms have become empty.
func (e *ssaEmitter) trimEmptyCopyArms(firstRange int) {
	lines := strings.SplitAfter(e.body.String(), "\n")
	var edits []textEdit
	off := 0
	for i := 0; i+1 < len(lines); i++ {
		line := lines[i]
		start := off
		off += len(line)
		t := strings.TrimSpace(line)
		next := strings.TrimSpace(lines[i+1])
		if t == "} else {" && next == "}" {
			edits = append(edits, textEdit{start: start, end: off})
			continue
		}
		if !strings.HasPrefix(t, "if (") || !strings.HasSuffix(t, ") {") || (next != "}" && next != "} else {") {
			continue
		}
		indent := line[:strings.Index(line, "if (")]
		cond := t[4 : len(t)-3]
		body := indent + "(void)(" + cond + ");\n"
		i++
		off += len(lines[i])
		if next == "} else {" {
			if i+1 < len(lines) && strings.TrimSpace(lines[i+1]) == "}" {
				i++
				off += len(lines[i])
			} else {
				body = indent + "if (!(" + cond + ")) {\n"
			}
		}
		if len(body) <= maxSourceLine+1 {
			edits = append(edits,
				textEdit{start: start, end: start + len(line), text: body},
				textEdit{start: start + len(line), end: off})
		}
	}
	e.editBody(firstRange, edits)
}
