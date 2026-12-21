package csource

import "strings"

// Move the null test to the top of the first, outermost pointer walk.
// Keep while (1): a cyclic chain need not terminate or have side effects.
// On normal exit the cursor now holds null, so it must be private and dead.
func (e *ssaEmitter) recoverPointerLoop(firstRange int) {
	const loop = "        while (1) {\n"
	body := e.body.String()
	at := strings.Index(body, "\n"+loop)
	if at < 0 || e.model == nil || e.model.HasDWARF || strings.Contains(body[:at], "while (") ||
		strings.Contains(body[:at], "for (") || strings.Contains(body, "goto ") || strings.Contains(body, "continue;") {
		return
	}
	head := strings.LastIndexByte(body[:at], '\n') + 1
	cursor, ok := strings.CutPrefix(body[head:at], "    if (")
	if !ok {
		return
	}
	cursor, ok = strings.CutSuffix(cursor, " != 0) {")
	if !ok {
		return
	}
	inner := at + 1 + len(loop)
	closeAt := strings.Index(body[inner:], "\n        }\n    }\n")
	if closeAt < 0 {
		return
	}
	end := inner + closeAt + 1
	assign := strings.LastIndexByte(body[:end-1], '\n') + 1
	next, ok := strings.CutPrefix(body[assign:end-1], "            "+cursor+" = ")
	if !ok {
		return
	}
	next, ok = strings.CutSuffix(next, ";")
	if !ok || next == cursor {
		return
	}
	guard := "            if (" + next + " == 0) break;\n"
	if !strings.HasSuffix(body[inner:assign], guard) {
		return
	}
	tail := assign - len(guard)
	for _, name := range []string{cursor, next} {
		t := e.declNameTypes[name]
		if _, ok := parseValueName(name); !ok || t == nil || t.Kind != TypePointer || e.isParamName(name) || !e.loopResultDeclared(name) {
			return
		}
		// A typed link cursor accepts the original void * successor.
		if t.Alias != "" && !(name == cursor && t.Alias == "void * *" && isVoidPointerCType(e.declNameTypes[next])) {
			return
		}
	}
	if !sameCType(e.declNameTypes[cursor], e.declNameTypes[next]) || bodyIdentifiers(body[end:])[cursor] {
		return
	}
	for rest := body; ; {
		_, rest, ok = strings.Cut(rest, "&")
		if !ok {
			break
		}
		if strings.HasPrefix(strings.TrimLeft(rest, " (\n\t"), cursor) {
			return
		}
	}

	// The copy stays on the back edge. Both null tests map to one guard.
	edits := []textEdit{
		{start: head, end: at + 1, text: "    while (1) {\n"},
		{start: at + 1, end: inner, text: "        if (" + cursor + " == 0) break;\n"},
	}
	for pos := inner; pos < tail; {
		line, _, found := strings.Cut(body[pos:tail], "\n")
		if !found || !strings.HasPrefix(line, "            ") {
			return
		}
		edits = append(edits, textEdit{start: pos, end: pos + 4})
		pos += len(line) + 1
	}
	edits = append(edits, textEdit{start: tail, end: assign + 4}, textEdit{start: end, end: end + len("        }\n")})
	for i := firstRange; i < len(e.sourceRanges); i++ {
		r := &e.sourceRanges[i]
		if r.start < r.end && (r.start >= head && r.end <= inner || r.start >= tail && r.end <= assign) {
			r.start, r.end = at+1, inner
		}
	}
	e.editBody(firstRange, edits)
}
