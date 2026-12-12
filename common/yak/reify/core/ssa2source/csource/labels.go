package csource

import "regexp"

// Label every block before rendering. A jump to a block that has already
// been emitted needs its label just as much as a forward jump does.
var (
	labelLinePattern   = regexp.MustCompile(`(?m)^[ \t]*(L_[A-Za-z0-9_]+): ;[ \t]*\n`)
	labelTargetPattern = regexp.MustCompile(`\bgoto (L_[A-Za-z0-9_]+);`)
)

// stripUnusedLabels removes the label lines no goto names and keeps the source
// ranges pointing at the same text.
func (e *ssaEmitter) stripUnusedLabels(firstRange int) {
	body := e.body.String()
	named := make(map[string]bool)
	for _, match := range labelTargetPattern.FindAllStringSubmatch(body, -1) {
		named[match[1]] = true
	}
	var edits []textEdit
	for _, loc := range labelLinePattern.FindAllStringSubmatchIndex(body, -1) {
		if !named[body[loc[2]:loc[3]]] {
			edits = append(edits, textEdit{start: loc[0], end: loc[1]})
		}
	}
	e.editBody(firstRange, edits)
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
