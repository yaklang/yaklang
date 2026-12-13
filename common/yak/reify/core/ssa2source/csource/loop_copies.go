package csource

import (
	"regexp"
	"sort"
	"strings"
)

var loopCopyTest = regexp.MustCompile(`^if \(([vp][0-9]+) (==|!=) (0|[vp][0-9]+)\) \{\n$`)
var loopCopy = regexp.MustCompile(`^(v[0-9]+) = ([vp][0-9]+);\n$`)

// A loop exit and its fallthrough can make the same sequence of phi
// copies. Emit that sequence once, before the exit test. Only a comparison
// of unmodified scalars may move past copies of ordinary scalar names.
func (e *ssaEmitter) shareLoopCopies(firstRange int) {
	e.shareLoopSetup(firstRange)
	body := e.body.String()
	if !strings.Contains(body, "break;") && !strings.Contains(body, "continue;") {
		return
	}
	lines := strings.SplitAfter(body, "\n")
	off := make([]int, len(lines)+1)
	for i, s := range lines {
		off[i+1] = off[i] + len(s)
	}
	var edits []textEdit
	type copyLocation struct{ start, end int }
	dest := map[int]copyLocation{}
	inserted := map[int]bool{}
	for i := 0; i < len(lines); i++ {
		text := strings.TrimLeft(lines[i], " ")
		test := loopCopyTest.FindStringSubmatch(text)
		if test == nil || !copyScalar(e.declNameTypes[test[1]]) || test[3] != "0" && !copyScalar(e.declNameTypes[test[3]]) {
			continue
		}
		pad := lines[i][:len(lines[i])-len(text)]
		child := pad + "    "
		left := i + 1
		j := left
		for j < len(lines) {
			s, ok := strings.CutPrefix(lines[j], child)
			m := loopCopy.FindStringSubmatch(s)
			if !ok || m == nil || m[1] == test[1] || m[1] == test[3] || !copyScalar(e.declNameTypes[m[1]]) || !copyScalar(e.declNameTypes[m[2]]) {
				break
			}
			j++
		}
		if j == left || j == len(lines) {
			continue
		}
		// flattenElse leaves copies followed by an exit either in the
		// first arm (with a fallthrough) or inside an explicit else.
		n := j - left
		exit, right := j, j+2
		inverted := lines[j] == pad+"} else {\n"
		if inverted {
			right = j + 1
			exit = right + n
		}
		end := max(exit+2, right+n)
		if end > len(lines) || lines[exit+1] != pad+"}\n" || (lines[exit] != child+"break;\n" && lines[exit] != child+"continue;\n") {
			continue
		}
		var copies strings.Builder
		same := true
		for k := 0; k < n; k++ {
			s := lines[left+k]
			if !inverted {
				s = s[4:]
			}
			if lines[right+k] != s {
				same = false
				break
			}
			copies.WriteString(lines[left+k][4:])
		}
		if !same {
			continue
		}
		pos := remapEdited(off[i], edits)
		inserted[off[i]] = true
		edits = append(edits, textEdit{start: off[i], end: off[i], text: copies.String()})
		if inverted {
			at := off[i] + strings.Index(lines[i], test[2])
			op := "=="
			if test[2] == "==" {
				op = "!="
			}
			edits = append(edits, textEdit{start: at, end: at + 2, text: op}, textEdit{start: off[left], end: off[exit]})
		} else {
			edits = append(edits, textEdit{start: off[left], end: off[j]}, textEdit{start: off[right], end: off[end]})
		}
		// Send both incoming edges' origins to the same retained assignments.
		for k := 0; k < n; k++ {
			where := copyLocation{pos, pos + len(lines[left+k]) - 4}
			dest[left+k], dest[right+k] = where, where
			pos = where.end
		}
		i = end - 1
	}
	if len(edits) == 0 {
		return
	}
	// A transfer can carry the origins of an entire edge, including the
	// copies and the exit. Preserve its fragment on each moved statement.
	var moved []sourceRange
	for i := firstRange; i < len(e.sourceRanges); i++ {
		r := e.sourceRanges[i]
		if inserted[r.end] && r.start < r.end {
			// Leave the preceding statement's trailing newline outside the
			// insertion, or its origin would cover all the new copies.
			e.sourceRanges[i].end--
		}
		for row := sort.SearchInts(off, r.start+1) - 1; row >= 0 && row < len(lines) && off[row] < r.end; row++ {
			where, ok := dest[row]
			if !ok {
				continue
			}
			// Align at the semicolon to account for different indents.
			delta := where.end - off[row+1]
			frag := r
			frag.start = max(where.start, r.start+delta)
			frag.end = min(where.end, r.end+delta)
			if frag.start < frag.end {
				moved = append(moved, frag)
			}
		}
	}
	e.editBody(firstRange, edits)
	e.sourceRanges = append(e.sourceRanges, moved...)
}

var entryLoopTest = regexp.MustCompile(`^    if \(([vp][0-9]+)( (?:==|!=) (?:0|0x[0-9a-f]+ULL))\) \{\n$`)

// An empty path can supply the initial value of a loop result. Copy
// it once with the common setup when the first statement in the loop
// overwrites that private result before reading it. Keep the original
// bottom test and the unconditional loop.
func (e *ssaEmitter) shareLoopSetup(firstRange int) {
	body := e.body.String()
	const loop = "        while (1) {\n"
	if e.model == nil || e.model.HasDWARF || !strings.Contains(body, loop) {
		return
	}
	lines := strings.SplitAfter(body, "\n")
	offset := make([]int, len(lines)+1)
	for i, line := range lines {
		offset[i+1] = offset[i] + len(line)
	}
	for head, line := range lines {
		m := entryLoopTest.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		split := head + 1
		for split < len(lines) && strings.HasPrefix(lines[split], "        ") && loopCopy.MatchString(strings.TrimPrefix(lines[split], "        ")) {
			split++
		}
		if split <= head+2 || split >= len(lines) || lines[split] != "    } else {\n" {
			continue
		}
		n := split - head - 2
		start := split + 1 + n
		if start+1 >= len(lines) || lines[start] != loop {
			continue
		}
		seed := loopCopy.FindStringSubmatch(strings.TrimPrefix(lines[split-1], "        "))
		dst, src := seed[1], seed[2]
		t := e.declNameTypes[dst]
		if src != m[1] || src == dst || !integerCType(t) || !copyScalar(t) || t.Alias != "" || !sameCType(t, e.declNameTypes[src]) ||
			e.declNameTypes[src].Alias != "" || e.isParamName(dst) || !e.loopResultDeclared(dst) {
			continue
		}
		for k := 0; k < n; k++ {
			left, right := head+1+k, split+1+k
			if lines[left] != lines[right] {
				return
			}
			op := loopCopy.FindStringSubmatch(strings.TrimPrefix(lines[left], "        "))
			if op[1] == src || op[1] == dst || !e.loopResultDeclared(op[1]) || !copyScalar(e.declNameTypes[op[1]]) || !copyScalar(e.declNameTypes[op[2]]) {
				return
			}
		}
		rhs, ok := strings.CutPrefix(lines[start+1], "            "+dst+" = ")
		if !ok || bodyIdentifiers(rhs)[dst] || !straightStatement(strings.TrimSpace(lines[start+1])) {
			continue
		}
		for rest := body; ; {
			_, rest, ok = strings.Cut(rest, "&")
			if !ok {
				break
			}
			if strings.HasPrefix(strings.TrimLeft(rest, " (\n\t"), dst) {
				return
			}
		}
		op := " == "
		if strings.HasPrefix(m[2], " == ") {
			op = " != "
		}
		guard := "    if (" + src + op + m[2][4:] + ") {\n"
		for j := firstRange; j < len(e.sourceRanges); j++ {
			r := &e.sourceRanges[j]
			if r.start >= r.end {
				continue
			}
			if r.start >= offset[head] && r.end <= offset[head+1] {
				r.start, r.end = offset[split], offset[start]
			} else if r.start >= offset[split+1] && r.end <= offset[start] {
				r.start -= offset[split+1] - offset[head+1]
				r.end -= offset[split+1] - offset[head+1]
			}
		}
		edits := []textEdit{{start: offset[head], end: offset[head+1]}}
		for j := head + 1; j < split; j++ {
			edits = append(edits, textEdit{start: offset[j], end: offset[j] + 4})
		}
		edits = append(edits, textEdit{start: offset[split], end: offset[start], text: guard})
		e.editBody(firstRange, edits)
		return
	}
}

var guardedStep = regexp.MustCompile(`(?m)^( +)(v[0-9]+) = \((v[0-9]+) ([-+]) 0x1ULL\);\n( +)if \(([^;\n]+)\) (?:goto L_[A-Za-z0-9_]+|break|continue);\n( +)(v[0-9]+) = (v[0-9]+);\n`)

// A branch may need the current index even though the next index was
// already computed. Delay a private unsigned step until the fallthrough
// copy. The guard cannot assign to the index or observe its address.
func (e *ssaEmitter) guardedSteps(firstRange int) {
	body := e.body.String()
	if e.model == nil || e.model.HasDWARF || !strings.Contains(body, " 0x1ULL);\n") {
		return
	}
	matches := guardedStep.FindAllStringSubmatchIndex(body, -1)
	if len(matches) == 0 {
		return
	}
	types, uses := e.copyTemporaries(strings.SplitAfter(body, "\n"))
	var edits []textEdit
	for _, m := range matches {
		pad, temp, counter := body[m[2]:m[3]], body[m[4]:m[5]], body[m[6]:m[7]]
		if pad != body[m[10]:m[11]] || pad != body[m[14]:m[15]] ||
			counter != body[m[16]:m[17]] || temp != body[m[18]:m[19]] ||
			!copyExpression(body[m[12]:m[13]]) {
			continue
		}
		t := e.declNameTypes[counter]
		if types[counter] == "" || types[counter] != types[temp] || len(uses[temp]) != 2 ||
			t == nil || t.Kind != TypeUInt || t.Bits != 64 {
			continue
		}
		step := counter + " = (" + counter + " " + body[m[8]:m[9]] + " 0x1ULL)"
		for i := firstRange; i < len(e.sourceRanges); i++ {
			r := &e.sourceRanges[i]
			if r.start < r.end && (r.start >= m[0] && r.end <= m[10] || r.start >= m[14] && r.end <= m[1]) {
				r.start, r.end = m[16], m[19]
			}
		}
		edits = append(edits, textEdit{m[0], m[10], ""}, textEdit{m[16], m[19], step})
	}
	e.editBody(firstRange, edits)
}
