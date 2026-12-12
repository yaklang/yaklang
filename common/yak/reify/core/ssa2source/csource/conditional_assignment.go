package csource

import (
	"regexp"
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
