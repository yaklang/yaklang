package csource

import (
	"regexp"
	"sort"
	"strings"
)

// statementMatches searches only lines containing a required literal.
// Patterns are anchored at the start of input, span a fixed number of
// lines and end at a line boundary. Return offsets in the original body
// for text edits and source ranges, preserving absent submatches.
func statementMatches(body, literal string, pattern *regexp.Regexp) [][]int {
	var matches [][]int
	for pos := 0; pos < len(body); {
		i := strings.Index(body[pos:], literal)
		if i < 0 {
			break
		}
		i += pos
		start := pos + strings.LastIndexByte(body[pos:i], '\n') + 1
		if m := pattern.FindStringSubmatchIndex(body[start:]); m != nil {
			for j, off := range m {
				if off >= 0 {
					m[j] += start
				}
			}
			matches = append(matches, m)
			pos = m[1]
			if body[pos-1] == '\n' {
				continue
			}
		}
		// A second occurrence on this line cannot start another statement.
		end := strings.IndexByte(body[i:], '\n')
		if end < 0 {
			break
		}
		pos = i + end + 1
	}
	return matches
}

// Consecutive one-arm branches that jump to the same label test a value for
// several possible states and leave on a match. C's || evaluates left to right
// and stops at the first true operand, so the run is one branch: the conditions
// stay in order and a later one still does not run after a match.
//
// The merge only touches branches that print nothing but a jump, which is what
// the pattern matches: any statement between them would fail to match.
var gotoArmPattern = regexp.MustCompile(
	`^([ \t]*)if \((.+)\) \{\n[ \t]*goto (L_[A-Za-z0-9_]+);\n[ \t]*\}\n`)

// maxMergedConditionLine keeps the merged header inside the line width budget.
const maxMergedConditionLine = 180

// mergeGotoArms folds each run of same-target one-arm branches into one branch
// with a ||-joined condition, and keeps the source ranges on the same text.
func (e *ssaEmitter) mergeGotoArms(firstRange int) {
	body := e.body.String()
	type arm struct {
		start, end int
		indent     string
		condition  string
		target     string
	}
	var runs [][]arm
	var current []arm
	for _, loc := range statementMatches(body, "if (", gotoArmPattern) {
		item := arm{
			start:     loc[0],
			end:       loc[1],
			indent:    body[loc[2]:loc[3]],
			condition: body[loc[4]:loc[5]],
			target:    body[loc[6]:loc[7]],
		}
		last := len(current) - 1
		if last >= 0 && current[last].end == item.start && current[last].target == item.target && current[last].indent == item.indent {
			current = append(current, item)
			continue
		}
		if len(current) > 1 {
			runs = append(runs, current)
		}
		current = []arm{item}
	}
	if len(current) > 1 {
		runs = append(runs, current)
	}
	if len(runs) == 0 {
		return
	}
	var edits []textEdit
	for _, run := range runs {
		start := 0
		for start < len(run)-1 {
			// Grow the group while the joined header still fits one line.
			width := len(run[start].indent) + len("if () {") + len(run[start].condition)
			stop := start + 1
			for stop < len(run) {
				added := len(run[stop].condition) + len(" || ")
				if width+added > maxMergedConditionLine-1 {
					break
				}
				width += added
				stop++
			}
			if stop-start < 2 {
				start++
				continue
			}
			joined := run[start].condition
			for _, item := range run[start+1 : stop] {
				joined += " || " + item.condition
			}
			replacement := run[start].indent + "if (" + joined + ") {\n" +
				run[start].indent + "    goto " + run[start].target + ";\n" +
				run[start].indent + "}\n"
			edits = append(edits, textEdit{start: run[start].start, end: run[stop-1].end, text: replacement})
			start = stop
		}
	}
	e.editBody(firstRange, edits)
}

// Body offsets start at zero for every function. Earlier ranges already
// refer to the translation unit and must not move when this body changes.
func (e *ssaEmitter) editBody(firstRange int, edits []textEdit) {
	if len(edits) == 0 {
		return
	}
	body := e.body.String()
	next := applyTextEdits(body, edits)
	e.body.Reset()
	if e.body.Cap() < len(next) {
		e.body.Grow(len(next))
	}
	e.body.WriteString(next)
	remapSourceRanges(e.sourceRanges[firstRange:], edits)
}

// A pass can move ranges out of order. Index the cumulative displacement
// once, then locate the first unfinished edit for each endpoint.
func remapSourceRanges(ranges []sourceRange, edits []textEdit) {
	if len(ranges) == 0 || len(edits) == 0 {
		return
	}
	if len(edits) <= 8 || len(ranges) <= 2 {
		for i := range ranges {
			r := &ranges[i]
			r.start = remapEdited(r.start, edits)
			r.end = remapEdited(r.end, edits)
		}
		return
	}
	shift := make([]int, len(edits)+1)
	for i, edit := range edits {
		shift[i+1] = shift[i] + len(edit.text) - (edit.end - edit.start)
	}
	remap := func(offset int) int {
		i := sort.Search(len(edits), func(i int) bool { return edits[i].end > offset })
		if i < len(edits) && offset > edits[i].start {
			offset = edits[i].start
		}
		return offset + shift[i]
	}
	for i := range ranges {
		r := &ranges[i]
		r.start, r.end = remap(r.start), remap(r.end)
	}
}

type textEdit struct {
	start, end int
	text       string
}

// applyTextEdits rebuilds text with every edit applied; the edits are sorted
// and do not overlap.
func applyTextEdits(text string, edits []textEdit) string {
	size := len(text)
	for _, edit := range edits {
		size += len(edit.text) - (edit.end - edit.start)
	}
	if size < 0 {
		size = len(text)
	}
	var out strings.Builder
	out.Grow(size)
	previous := 0
	for _, edit := range edits {
		out.WriteString(text[previous:edit.start])
		out.WriteString(edit.text)
		previous = edit.end
	}
	out.WriteString(text[previous:])
	return out.String()
}

// remapEdited maps a byte offset of the old text onto the edited text. An
// offset inside a replaced region lands at the start of its replacement.
func remapEdited(offset int, edits []textEdit) int {
	delta := 0
	for _, edit := range edits {
		if offset >= edit.end {
			delta += len(edit.text) - (edit.end - edit.start)
			continue
		}
		if offset > edit.start {
			return edit.start + delta
		}
		break
	}
	return offset + delta
}
