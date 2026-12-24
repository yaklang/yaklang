package csource

import (
	"regexp"
	"sort"
	"strings"
)

var cellPointerCall = regexp.MustCompile(`(?m)\A +(v[0-9]+) = \((void) \*\)\(([a-zA-Z_][a-zA-Z_0-9]*)\(\)\);$`)
var cellPointerSave = regexp.MustCompile(`(?m)\A +memcpy\(\(frame [+-] 0x[0-9a-f]+\), \(void \*\[\]\)\{ (v[0-9]+) \}, sizeof (v[0-9]+)\);$`)
var cellPointerAccess = regexp.MustCompile(`(?m)\A +(v[0-9]+ = )?(\(\*\(\((u?int(?:8|16|32|64)_t) \*\)\((v[0-9]+)\)\)\))( = v[0-9]+)?;$`)

// After coalescing, one register can denote multiple results of a
// parameterless accessor. Infer a cell type only if all its named
// results are both read and written with that type. Preserve the raw
// representation used to save a pointer across a call.
func (e *ssaEmitter) recoverCellPointers(firstRange int) {
	if e.p == nil || e.p.pointerSize != 8 || e.model == nil || e.model.HasDWARF {
		return
	}
	body := e.body.String()
	if !strings.Contains(body, " = (void *)(") {
		return
	}
	type group struct {
		names  map[string]int
		elem   string
		reject bool
		edits  []textEdit
	}
	groups := make(map[string]*group)
	owners := make(map[string]*group)
	for _, m := range statementMatches(body, " = (void *)(", cellPointerCall) {
		name, callee := body[m[2]:m[3]], body[m[6]:m[7]]
		g := groups[callee]
		if g == nil {
			g = &group{names: make(map[string]int)}
			groups[callee] = g
		}
		if prev := owners[name]; prev != nil && prev != g {
			prev.reject = true
			g.reject = true
		}
		owners[name] = g
		g.names[name]++
		g.edits = append(g.edits, textEdit{start: m[4], end: m[5]})
	}
	if len(groups) == 0 {
		return
	}
	totals := make(map[string]int)
	var names valueNameScanner
	for names.next(body) {
		totals[body[names.start:names.end]]++
	}
	// A snapshot mentions the same pointer twice. A copy to an
	// arbitrary destination may escape and must count as another use.
	snapshots := make(map[string]int)
	for _, m := range statementMatches(body, "memcpy((frame ", cellPointerSave) {
		name := body[m[2]:m[3]]
		if name == body[m[4]:m[5]] {
			snapshots[name]++
		}
	}
	writes := make(map[string]int)
	reads := make(map[string]int)
	for _, m := range statementMatches(body, "(*((", cellPointerAccess) {
		name, elem := body[m[8]:m[9]], body[m[6]:m[7]]
		g := owners[name]
		if g == nil {
			continue
		}
		if g.elem != "" && g.elem != elem {
			g.reject = true
		}
		g.elem = elem
		// Exactly one side of the assignment must be the dereference.
		if (m[2] >= 0) == (m[10] >= 0) {
			g.reject = true
		} else if m[10] >= 0 {
			writes[name]++
		} else {
			reads[name]++
		}
		g.edits = append(g.edits, textEdit{start: m[4], end: m[5], text: "(*" + name + ")"})
	}
	var edits []textEdit
	for _, g := range groups {
		if g.reject || g.elem == "" {
			continue
		}
		for name, n := range g.names {
			decl := e.declNameTypes[name]
			seen := n + reads[name] + writes[name] + 2*snapshots[name]
			if n < 2 || reads[name] == 0 || writes[name] == 0 || !isVoidPointerCType(decl) || decl.Alias != "" || seen != totals[name] {
				g.reject = true
				break
			}
		}
		if g.reject {
			continue
		}
		for name := range g.names {
			e.declNameTypes[name] = &CType{Kind: TypePointer, Bits: 64, Size: 8, Alias: g.elem + " *"}
		}
		for _, edit := range g.edits {
			if edit.text == "" {
				edit.text = g.elem
			}
			edits = append(edits, edit)
		}
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	e.editBody(firstRange, edits)
}
