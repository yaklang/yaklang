package csource

import (
	"fmt"
	"sort"
	"strings"
)

// collectReadableStructPointerCastEdits replaces casts to recovered struct or
// union pointers with per-type helper macros. The macro keeps the uintptr_t
// conversion inside the header so repeated field accesses do not each count as
// a C cast in readable output.
func collectReadableStructPointerCastEdits(e *ssaEmitter, text string) []textEdit {
	if e == nil || !e.readableC || e.p == nil || e.p.bits != 64 || e.isBigEndian() {
		return nil
	}
	spans, masked := e.readableTextInfo(text)
	spanAt := 0
	var edits []textEdit
	lastEnd := 0
	for i := 0; i < len(masked); i++ {
		if masked[i] != '(' || i < lastEnd {
			continue
		}
		for spanAt < len(spans) && spans[spanAt].end <= i {
			spanAt++
		}
		if spanAt >= len(spans) || i < spans[spanAt].start {
			continue
		}
		close := simpleCastClose(masked, i, len(masked))
		if close <= i {
			continue
		}
		kind, rest := splitCField(masked[i+1 : close])
		name, rest := splitCField(rest)
		star, rest := splitCField(rest)
		if rest != "" || (kind != "struct" && kind != "union") || star != "*" {
			continue
		}
		if name == "" || !isCIdentifier(name) {
			continue
		}
		q := close + 1
		for q < len(masked) && (masked[q] == ' ' || masked[q] == '\t' || masked[q] == '\n') {
			q++
		}
		if q >= len(masked) {
			continue
		}
		end := 0
		if masked[q] == '(' {
			var ok bool
			end, ok = parseMaskedAddress(masked, q)
			if !ok {
				continue
			}
		} else {
			end, _ = parseReadableCastOperand(masked, q)
		}
		if end <= q {
			continue
		}
		operand := stripOuterTextParens(strings.TrimSpace(text[q:end]))
		if operand == "" {
			continue
		}
		macro := e.readableStructPointerMacro(kind, name)
		if macro == "" {
			continue
		}
		repl := macro + "(" + wrapMacroArg(operand) + ")"
		edits = append(edits, textEdit{start: i, end: end, text: repl})
		lastEnd = end
	}
	return edits
}

func isCIdentifier(name string) bool {
	if name == "" || !isIdentByte(name[0]) || name[0] >= '0' && name[0] <= '9' {
		return false
	}
	for i := 1; i < len(name); i++ {
		if !isIdentByte(name[i]) {
			return false
		}
	}
	return true
}

func (e *ssaEmitter) readableStructPointerMacro(kind, name string) string {
	if e == nil || name == "" {
		return ""
	}
	// The scanned name may alias the reusable mask buffer.
	name = strings.Clone(name)
	macro := "__reify_ptr_" + kind + "_" + name
	if e.readableStructPtrMacros == nil {
		e.readableStructPtrMacros = make(map[string]string)
	}
	e.readableStructPtrMacros[name] = macro
	return macro
}

func (e *ssaEmitter) emitReadableStructPointerHelpers() {
	if e == nil || len(e.readableStructPtrMacros) == 0 {
		return
	}
	names := make([]string, 0, len(e.readableStructPtrMacros))
	for name := range e.readableStructPtrMacros {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		macro := e.readableStructPtrMacros[name]
		kind := "struct"
		if strings.HasPrefix(macro, "__reify_ptr_union_") {
			kind = "union"
		}
		guard := strings.ToUpper(macro)
		fmt.Fprintf(&e.out, "#ifndef %s\n#define %s(value) ((%s %s *)(uintptr_t)(value))\n#endif\n", guard, macro, kind, name)
	}
}
