package csource

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Only the two assignments may appear between the braces. In particular,
// no jump target or instruction with a separate effect may disappear.
var conditionalAssignment = regexp.MustCompile(
	`(?m)^ +if (\(.+\)) \{\n +(v[0-9]+) = ([^;\n]+);\n +\} else \{\n +(v[0-9]+) = ([^;\n]+);\n +\}\n`)

// One operand must already have the destination type. The other must
// convert to it in the conditional just as it did in the assignment.
func (e *ssaEmitter) canSelect(dst *CType, a, b string) bool {
	if dst == nil || dst.Alias != "" {
		return false
	}
	if dst.Kind == TypePointer && dst.Elem != nil && dst.Elem.Kind == TypeChar {
		literal := func(s string) bool {
			if !strings.HasPrefix(s, `"`) {
				return false
			}
			_, err := strconv.Unquote(s)
			return err == nil
		}
		return literal(a) && literal(b)
	}
	exact := func(s string) bool {
		if t := e.declNameTypes[s]; t != nil {
			return CTypeName(t) == CTypeName(dst)
		}
		// Masking an integer name with a ULL literal already gives an
		// unsigned word. A conditional with another integer operand
		// preserves that operand's conversion to the 64-bit destination.
		if dst.Kind == TypeUInt && dst.Bits == 64 {
			if mask := lowMaskCopy.FindStringSubmatch(s); mask != nil {
				t := e.declNameTypes[mask[1]]
				return integerCType(t) && t.Alias == "" && t.Bits > 0 && t.Bits <= 64
			}
		}
		return strings.HasPrefix(s, "("+CTypeName(dst)+")(")
	}
	if !exact(a) {
		a, b = b, a
		if !exact(a) {
			return false
		}
	}
	if isVoidPointerCType(dst) {
		return exact(b) || isNullPointerLiteral(b) || strings.HasPrefix(b, "(*((void * *)(")
	}
	if dst.Kind != TypeUInt || dst.Bits != 64 {
		return false
	}
	if exact(b) || integerCType(e.declNameTypes[b]) || constantCastFits(dst, b) {
		return true
	}
	if _, ok := splitDerefText(b); ok {
		for _, name := range integerCastNames {
			if strings.HasPrefix(b, "(*(("+name+" *)(") {
				return true
			}
		}
	}
	return false
}

func (e *ssaEmitter) selectAssignments(firstRange int) {
	body := e.body.String()
	var edits []textEdit
	for _, p := range conditionalAssignment.FindAllStringSubmatchIndex(body, -1) {
		name := body[p[4]:p[5]]
		if name != body[p[8]:p[9]] || !e.canSelect(e.declNameTypes[name], body[p[6]:p[7]], body[p[10]:p[11]]) {
			continue
		}
		start := p[2] - len("if ")
		width := start - p[0] + len(name) + len(" =  ?  : ;") + p[3] - p[2] + p[7] - p[6] + p[11] - p[10]
		if width > maxSourceLine {
			continue
		}
		edits = append(edits,
			textEdit{start: start, end: p[2], text: name + " = "},
			textEdit{start: p[3], end: p[6], text: " ? "},
			textEdit{start: p[7], end: p[10], text: " : "},
			textEdit{start: p[11] + 2, end: p[1]})
	}
	e.editBody(firstRange, edits)
}

// A top-level default selection can update a by-value parameter
// directly. Without jumps it dominates subsequent uses. Require the
// parameter to be private and its original value to be dead.
var parameterDefault = regexp.MustCompile(`(?m)^    (v[0-9]+) = \((p[0-9]+) == 0\) \? (0x[0-9a-f]+ULL) : (p[0-9]+);\n`)
var parameterUse = regexp.MustCompile(`\bp[0-9]+\b`)

func (e *ssaEmitter) defaultParameters(firstRange int) {
	body := e.body.String()
	if e.model == nil || e.model.HasDWARF || !strings.Contains(body, " == 0) ? ") || strings.Contains(body, "goto ") {
		return
	}
	matches := parameterDefault.FindAllStringSubmatchIndex(body, -1)
	if len(matches) == 0 {
		return
	}
	counts := map[string]int{}
	for _, p := range parameterUse.FindAllString(body, -1) {
		counts[p]++
	}
	types, uses := e.copyTemporaries(strings.SplitAfter(body, "\n"))
	var edits []textEdit
	for _, m := range matches {
		name, param := body[m[2]:m[3]], body[m[4]:m[5]]
		t := e.declNameTypes[param]
		if param != body[m[8]:m[9]] || counts[param] != 2 || !e.isParamName(param) ||
			!sameCType(t, unsignedType(8)) || t.Alias != "" || types[name] != Declare(t, "") {
			continue
		}
		sites := uses[name]
		if len(sites) != 2 || sites[0] != m[2] || sites[1] < m[1] || len(param) > len(name) {
			continue
		}
		// Keep the comparison and literal. Map a copy on the unchanged path
		// to the original parameter read in the comparison.
		for i := firstRange; i < len(e.sourceRanges); i++ {
			r := &e.sourceRanges[i]
			if r.start >= m[7] && r.end <= m[9] && r.end > r.start {
				r.start, r.end = m[4], m[5]
			}
		}
		edits = append(edits,
			textEdit{m[2], m[4] - 1, "if "},
			textEdit{m[5] + len(" == 0)"), m[6], " " + param + " = "},
			textEdit{m[7], m[9], ""},
			textEdit{sites[1], sites[1] + len(name), param})
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	e.editBody(firstRange, edits)
}
