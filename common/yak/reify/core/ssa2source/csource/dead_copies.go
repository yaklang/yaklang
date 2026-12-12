package csource

import (
	"regexp"
	"strings"
)

// The spelling is what survives phi coalescing. A single name can be written
// by several SSA values and by several incoming edges.
type phiCopySite struct {
	textEdit
	target string
	source string
}

var simpleCopyRHS = regexp.MustCompile(`^(?:([vp][0-9]+)|0|0x[0-9a-fA-F]+ULL|"(?:[^"\\\r\n]|\\.)*")$`)

func copyScalar(t *CType) bool {
	return t != nil && (integerCType(t) || t.Kind == TypePointer) &&
		!strings.Contains(t.Alias, "volatile") && !strings.Contains(t.Alias, "_Atomic")
}

// Record complete statements as they are written, before line wrapping can
// make part of another expression look like a standalone assignment.
func (e *ssaEmitter) notePhiCopy(start int, text string) {
	if len(e.phiValues) == 0 || !strings.HasSuffix(text, ";") {
		return
	}
	target, rhs, ok := strings.Cut(strings.TrimSpace(text[:len(text)-1]), " = ")
	if !ok {
		return
	}
	_, ok = parseValueName(target)
	if !ok || !copyScalar(e.declNameTypes[target]) || e.isParamName(target) {
		return
	}
	if strings.HasPrefix(rhs, "(") && strings.HasSuffix(rhs, ")") {
		for _, typ := range integerCastNames {
			if inner, ok := strings.CutPrefix(rhs, "("+typ+")("); ok {
				rhs = inner[:len(inner)-1]
				break
			}
		}
	}
	match := simpleCopyRHS.FindStringSubmatch(rhs)
	if match == nil {
		return
	}
	source := match[1]
	if source != "" && !copyScalar(e.declNameTypes[source]) {
		return
	}
	e.copySites = append(e.copySites, phiCopySite{
		textEdit: textEdit{start: start, end: e.body.Len()},
		target:   target, source: source,
	})
}

// A name used outside these pure copies is live on every path. Propagating
// backwards along copies retains every possible writer, including loop
// latches. A group whose values only feed one another can disappear together.
func (e *ssaEmitter) stripDeadPhiCopies(firstRange int) {
	if len(e.copySites) == 0 {
		return
	}
	targets := make(map[string]bool)
	for id, name := range e.written {
		if e.phiValues[id] {
			targets[name] = true
		}
	}
	body := e.body.String()
	deps := make(map[string][]string)
	edits := make([]textEdit, 0, len(e.copySites))
	for _, site := range e.copySites {
		if !targets[site.target] {
			continue
		}
		edits = append(edits, site.textEdit)
		if site.source != "" {
			deps[site.target] = append(deps[site.target], site.source)
		}
	}
	live := bodyIdentifiers(applyTextEdits(body, edits))
	var todo []string
	for target := range deps {
		if live[target] {
			todo = append(todo, target)
		}
	}
	for i := 0; i < len(todo); i++ {
		for _, source := range deps[todo[i]] {
			if !live[source] {
				live[source] = true
				todo = append(todo, source)
			}
		}
	}
	edits = edits[:0]
	for _, site := range e.copySites {
		if targets[site.target] && !live[site.target] {
			edits = append(edits, site.textEdit)
		}
	}
	if len(edits) == 0 {
		return
	}
	e.body.Reset()
	e.body.WriteString(applyTextEdits(body, edits))
	for i := firstRange; i < len(e.sourceRanges); i++ {
		r := &e.sourceRanges[i]
		r.start = remapEdited(r.start, edits)
		r.end = remapEdited(r.end, edits)
	}
}
