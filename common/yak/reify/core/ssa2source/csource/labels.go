package csource

import (
	"regexp"
	"strings"
)

// Label every block before rendering. A jump to a block that has already
// been emitted needs its label just as much as a forward jump does.
var (
	labelLinePattern   = regexp.MustCompile(`(?m)^[ \t]*(L_[A-Za-z0-9_]+): ;[ \t]*\n`)
	labelTargetPattern = regexp.MustCompile(`\bgoto (L_[A-Za-z0-9_]+);`)
	tailLabelPattern   = regexp.MustCompile(`(?m)^(L_[A-Za-z0-9_]+): ;\n    (return(?: [^;\n]+)?;|goto (L_[A-Za-z0-9_]+);)\n`)
)

// Propagate returns backwards over labels whose sole statement is a jump.
// Each label has at most one successor. Cycles never reach a return and
// therefore stay out of the queue.
func tailReturnEdits(body string) []textEdit {
	if !strings.Contains(body, ": ;\n    return") || !strings.Contains(body, "goto L_") {
		return nil
	}
	type tail struct {
		start, end int
		name, ret  string
		used, keep bool
	}
	matches := tailLabelPattern.FindAllStringSubmatchIndex(body, -1)
	tails := make([]tail, len(matches))
	byName := make(map[string]*tail, len(matches))
	var queue []*tail
	chains := make(map[string][]*tail)
	for i, m := range matches {
		t := &tails[i]
		t.start, t.end, t.name = m[0], m[1], body[m[2]:m[3]]
		if byName[t.name] != nil {
			return nil // ambiguous label
		}
		byName[t.name] = t
		if m[6] < 0 {
			t.ret = body[m[4]:m[5]]
			queue = append(queue, t)
		} else {
			target := body[m[6]:m[7]]
			chains[target] = append(chains[target], t)
		}
	}
	if len(queue) == 0 {
		return nil
	}
	for i := 0; i < len(queue); i++ {
		target := queue[i]
		for _, pred := range chains[target.name] {
			pred.ret = target.ret
			queue = append(queue, pred)
		}
	}

	// Replace only complete jump statements. An inline reference still
	// needs the original label. Preserve the return text literally.
	var jumps []textEdit
	for _, m := range labelTargetPattern.FindAllStringSubmatchIndex(body, -1) {
		t := byName[body[m[2]:m[3]]]
		if t == nil || t.ret == "" {
			continue
		}
		before := strings.TrimRight(body[:m[0]], " \t")
		if (before != "" && !strings.HasSuffix(before, "\n")) || m[1] == len(body) || body[m[1]] != '\n' {
			t.keep = true
			continue
		}
		t.used = true
		jumps = append(jumps, textEdit{start: m[0], end: m[1], text: t.ret})
	}
	// Merge the two ordered edit lists. Deleting a forwarding label also
	// removes its jump, so do not emit a second edit inside that interval.
	var edits []textEdit
	for _, t := range tails {
		if !t.used || t.keep {
			continue
		}
		for len(jumps) > 0 && jumps[0].start < t.start {
			edits = append(edits, jumps[0])
			jumps = jumps[1:]
		}
		// Removing the final jump does not rule out fallthrough from
		// the preceding statement. In that case remove only the label.
		end := t.start + len(t.name) + len(": ;\n")
		if t.start > 0 {
			prev := body[:t.start-1]
			prev = strings.TrimSpace(prev[strings.LastIndexByte(prev, '\n')+1:])
			if strings.HasSuffix(prev, ";") && (strings.HasPrefix(prev, "goto L_") ||
				prev == "return;" || strings.HasPrefix(prev, "return ")) {
				end = t.end
			}
		}
		edits = append(edits, textEdit{start: t.start, end: end})
		if len(jumps) > 0 && jumps[0].start < end {
			jumps = jumps[1:]
		}
	}
	return append(edits, jumps...)
}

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
