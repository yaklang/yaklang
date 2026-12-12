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
