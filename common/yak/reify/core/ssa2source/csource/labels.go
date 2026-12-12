package csource

import "regexp"

// planBlockLayout marks a label for every edge it expects to print a jump on.
// A later decision — a fallthrough, a break, a folded return — can leave that
// mark behind with no jump to it, and a label nothing names is a line that
// says nothing. The body is final here, so the marks that stayed unclaimed are
// exactly the labels to drop.
var (
	labelLinePattern   = regexp.MustCompile(`(?m)^[ \t]*(L_[A-Za-z0-9_]+): ;[ \t]*\n`)
	labelTargetPattern = regexp.MustCompile(`\bgoto (L_[A-Za-z0-9_]+);`)
)

// stripUnusedLabels removes the label lines no goto names and keeps the source
// ranges pointing at the same text.
func (e *ssaEmitter) stripUnusedLabels() {
	body := e.body.String()
	named := make(map[string]bool)
	for _, match := range labelTargetPattern.FindAllStringSubmatch(body, -1) {
		named[match[1]] = true
	}
	var removals [][2]int
	var kept []byte
	previous := 0
	for _, loc := range labelLinePattern.FindAllStringSubmatchIndex(body, -1) {
		if named[body[loc[2]:loc[3]]] {
			continue
		}
		kept = append(kept, body[previous:loc[0]]...)
		removals = append(removals, [2]int{loc[0], loc[1]})
		previous = loc[1]
	}
	if len(removals) == 0 {
		return
	}
	kept = append(kept, body[previous:]...)
	e.body.Reset()
	e.body.WriteString(string(kept))
	for index, item := range e.sourceRanges {
		item.start = remapRemoved(item.start, removals)
		item.end = remapRemoved(item.end, removals)
		e.sourceRanges[index] = item
	}
}

// remapRemoved maps a byte offset of the old body onto the body with the
// removed intervals cut out. An offset inside a removed interval lands on the
// first byte that used to follow it.
func remapRemoved(offset int, removals [][2]int) int {
	shift := 0
	for _, interval := range removals {
		if offset >= interval[1] {
			shift += interval[1] - interval[0]
			continue
		}
		if offset > interval[0] {
			return interval[0] - shift
		}
		break
	}
	return offset - shift
}
