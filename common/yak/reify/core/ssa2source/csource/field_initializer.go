package csource

import (
	"regexp"
	"strings"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Restrict field initialization to a local object built and returned on
// the same path. Keep top-level definitions in their original order.
func (e *ssaEmitter) returnedStruct() string {
	if e.model == nil || e.model.HasDWARF || len(e.model.Recovered) == 0 {
		return ""
	}
	body := e.body.String()
	first, _, _ := strings.Cut(body, "\n")
	lhs, _, ok := strings.Cut(first, " = ")
	name := strings.TrimPrefix(lhs, "    ")
	if _, temp := parseValueName(name); !ok || !temp || e.isParamName(name) || !strings.HasSuffix(body, "    return "+name+";\n") {
		return ""
	}
	t := e.declNameTypes[name]
	if !copyScalar(t) || t.Kind != TypePointer || t.Elem == nil || t.Elem.Kind != TypeStruct || t.Elem.Union ||
		strings.Contains(body, "goto ") || strings.Contains(body, "while (") || strings.Contains(body, "for (") || strings.Contains(body, "switch (") {
		return ""
	}
	return name
}

// If the callee could alter a local through its address, the reload may
// undo that change and the left operand may depend on call order.
var localAddress = regexp.MustCompile(`&[[:space:](]*v[0-9]+\b`)

// The call may be bracketed by a single pointer spill and reload. Match
// only ordinary direct calls with side-effect-free name arguments.
var fieldInitializer = regexp.MustCompile(
	`(?m)^    if (\([^;{}\n]+\)) \{\n` +
		`(?:        (slot_[0-9a-f]+) = (v[0-9]+);\n)?` +
		`        (v[0-9]+) = ([A-Za-z_]\w*\((?:[vp][0-9]+(?:, [vp][0-9]+)*)?\));\n` +
		`(?:        (v[0-9]+) = (slot_[0-9a-f]+);\n)?` +
		`        (v[0-9]+)->(\w+) = (v[0-9]+);\n    \} else \{\n        (v[0-9]+)->(\w+) = 0;\n    \}\n`)

func (e *ssaEmitter) privateSpill(name, saved string) bool {
	if !isVoidPointerCType(e.declNameTypes[saved]) || !copyScalar(e.declNameTypes[saved]) || e.isParamName(saved) {
		return false
	}
	for _, slot := range e.locals {
		if slot.Name == name {
			return slot.spill.active && isVoidPointerCType(slot.declarationType())
		}
	}
	return false
}

func (e *ssaEmitter) selectFieldInitializers(firstRange int, object string) {
	body := e.body.String()
	if !strings.Contains(body, "} else {") || localAddress.MatchString(body) {
		return
	}
	counts := make(map[string]int)
	var names valueNameScanner
	for names.next(body) {
		counts[body[names.start:names.end]]++
	}
	var edits []textEdit
	for _, pos := range fieldInitializer.FindAllStringSubmatchIndex(body, -1) {
		match := func(i int) string {
			if pos[2*i] < 0 {
				return ""
			}
			return body[pos[2*i]:pos[2*i+1]]
		}
		condition, slot, saved := match(1), match(2), match(3)
		result, rhs, field := match(4), match(5), match(9)
		if match(6) != saved || match(7) != slot || match(8) != object ||
			match(10) != result || match(11) != object || match(12) != field {
			continue
		}
		if slot != "" && (counts[slot] != 2 || !e.privateSpill(slot, saved) || identifierAppears(body, "frame")) {
			continue
		}
		if counts[result] != 2 || !copyScalar(e.declNameTypes[result]) || !sameCType(e.declNameTypes[result], unsignedType(8)) {
			continue
		}
		id, _ := parseValueName(result)
		v, _ := e.fn.GetValueById(id)
		call, ok := ssa.ToCall(v)
		if !ok || !sameCType(e.callReturnCType(call), unsignedType(8)) {
			continue
		}
		callee, _ := call.GetValueById(call.Method)
		if _, direct := callee.(*ssa.Function); !direct || !strings.HasPrefix(rhs, e.emittedName(callee.GetName())+"(") {
			continue
		}
		var member *CType
		for _, f := range e.structFields(e.declNameTypes[object].Elem) {
			if f.Name == field {
				member = f.Type
				break
			}
		}
		if !copyScalar(member) || !integerCType(member) {
			continue
		}
		text := "    " + object + "->" + field + " = " + condition + " ? " + rhs + " : 0;\n"
		if len(text) > maxSourceLine+1 {
			continue
		}
		// All of the original instructions still describe this initializer.
		for j := firstRange; j < len(e.sourceRanges); j++ {
			r := &e.sourceRanges[j]
			if r.start >= pos[0] && r.end <= pos[1] && r.start < r.end {
				r.start, r.end = pos[0], pos[1]
			}
		}
		edits = append(edits, textEdit{start: pos[0], end: pos[1], text: text})
	}
	e.editBody(firstRange, edits)
}
