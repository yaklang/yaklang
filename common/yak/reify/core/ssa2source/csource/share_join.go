package csource

import "strings"

// The other arm must be a straight-line sequence ending at exactly the
// same jump or its label. Do not enclose nested control flow, labels or
// wrapped statements. Declarations are emitted outside this body.
func joinedArm(lines []string, closesIf []bool, start int, pad, jump string) int {
	label := strings.TrimSuffix(strings.TrimPrefix(jump, "goto "), ";") + ": ;\n"
	for i := start; i < len(lines); i++ {
		line := lines[i]
		if line == label || line == pad+jump+"\n" {
			return i
		}
		text := strings.TrimLeft(line, " ")
		if len(line)-len(text) != len(pad) || len(line)-1+4 > maxSourceLine ||
			!strings.HasSuffix(text, ";\n") || strings.Count(text, ";") != 1 ||
			strings.HasPrefix(text, "if (") || strings.HasPrefix(text, "L_") ||
			(strings.ContainsAny(text, "{}") && !strings.HasPrefix(text, "memcpy(")) {
			return -1
		}
		if terminalArmLine(text) {
			// An early return can stay inside the opposite arm. The
			// jumping path may then pass through closing if braces,
			// but never through another statement or a loop back edge.
			if !strings.HasPrefix(text, "return ") && text != "return;\n" {
				return -1
			}
			j := i + 1
			for j < len(lines) && closesIf[j] {
				j++
			}
			if j < len(lines) && lines[j] == label {
				return i + 1
			}
			return -1
		}
	}
	return -1
}

// An if ending in a jump can fall through to the join when its other
// path also reaches the same place. Keep the two paths disjoint and
// put the jump (and any identical trailing copies) after the if.
func (e *ssaEmitter) shareJoin(firstRange int) {
	body := e.body.String()
	if !strings.Contains(body, "goto L_") {
		return
	}
	lines := strings.SplitAfter(body, "\n")
	closeAt, closesIf := conditionalEnds(lines)
	offsets := make([]int, len(lines)+1)
	for i, line := range lines {
		offsets[i+1] = offsets[i] + len(line)
	}
	var edits []textEdit
	removedLabelRef := false
	for start := 0; start < len(lines); start++ {
		end := closeAt[start]
		if end < start+2 {
			continue
		}
		jump := strings.TrimSpace(lines[end-1])
		if !strings.HasPrefix(jump, "goto L_") || labelTargetPattern.FindString(jump) != jump {
			continue
		}
		pad := lines[start][:strings.Index(lines[start], "if (")]
		join := joinedArm(lines, closesIf, end+1, pad, jump)
		if join <= end+1 {
			continue
		}
		fallthroughLabel := closesIf[join] || strings.HasPrefix(lines[join], "L_")
		left, right := end-1, join
		for !fallthroughLabel && left > start+2 && right > end+2 && lines[left-1] == "    "+lines[right-1] {
			name, expr, ok := strings.Cut(strings.TrimSpace(lines[left-1]), " = ")
			if _, temp := parseValueName(name); !ok || !temp || strings.ContainsAny(expr, "{}\"'") {
				break
			}
			left--
			right--
		}
		if left == start+1 {
			if len(lines[start])-1+3 > maxSourceLine {
				continue
			}
			a, b := offsets[start]+len(pad)+len("if ("), offsets[start+1]-len(") {\n")
			if flipped, ok := flipEqualityOperatorInPlace(body[a:b]); ok {
				edits = append(edits, textEdit{start: a, end: b, text: flipped})
			} else {
				edits = append(edits, textEdit{start: a, end: a, text: "!("}, textEdit{start: b, end: b + 1, text: "))"})
			}
			edits = append(edits, textEdit{start: offsets[left], end: offsets[end+1]})
		} else {
			edits = append(edits, textEdit{start: offsets[left], end: offsets[end+1], text: pad + "} else {\n"})
		}
		for i := end + 1; i < right; i++ {
			edits = append(edits, textEdit{start: offsets[i], end: offsets[i] + len(pad), text: pad + "    "})
		}
		edits = append(edits, textEdit{start: offsets[right] - 1, end: offsets[right], text: "\n" + pad + "}\n"})
		// A duplicate's source still names the surviving copy or jump.
		// A jump to the following label became part of the predicate.
		for i := left; i < end; i++ {
			for j := firstRange; j < len(e.sourceRanges); j++ {
				r := &e.sourceRanges[j]
				if r.start < offsets[i] || r.end > offsets[i+1] || r.start >= r.end {
					continue
				}
				if fallthroughLabel {
					r.start, r.end = offsets[start], offsets[start+1]-1
				} else {
					dest := right + (i - left)
					r.start = offsets[dest] + max(0, r.start-offsets[i]-4)
					r.end = offsets[dest] + max(0, r.end-offsets[i]-4)
				}
			}
		}
		removedLabelRef = removedLabelRef || fallthroughLabel
		start = join - 1
	}
	e.editBody(firstRange, edits)
	if removedLabelRef {
		e.stripUnusedLabels(firstRange)
	}
}

// If one arm only assigns the same scalar as the end of the other,
// keep a single copy after the branch. Keep every intervening effect.
func (e *ssaEmitter) shareTrailingCopy(firstRange int) {
	body := e.body.String()
	if e.model == nil || e.model.HasDWARF || !strings.Contains(body, "} else {\n") {
		return
	}
	lines := strings.SplitAfter(body, "\n")
	offsets := make([]int, len(lines)+1)
	for i, line := range lines {
		offsets[i+1] = offsets[i] + len(line)
	}
	var edits []textEdit
	for i := 0; i+5 < len(lines); i++ {
		head := strings.TrimLeft(lines[i], " ")
		if !strings.HasPrefix(head, "if (") || !strings.HasSuffix(head, ") {\n") {
			continue
		}
		condition := strings.TrimSuffix(strings.TrimPrefix(head, "if ("), ") {\n")
		lhs, test, ok := strings.Cut(condition, " == ")
		if _, value := parseValueName(lhs); !ok || !value || (test != "0" && !frameAddressRHS.MatchString(test)) {
			continue
		}
		pad := lines[i][:len(lines[i])-len(head)]
		if lines[i+2] != pad+"} else {\n" {
			continue
		}
		target, rhs, ok := strings.Cut(strings.TrimSuffix(strings.TrimSpace(lines[i+1]), ";"), " = ")
		if _, v := parseValueName(target); !v || !ok || !copyScalar(e.declNameTypes[target]) || !maskedSlotRHS.MatchString(rhs) {
			continue
		}
		j := i + 3
		for j < len(lines) && strings.HasPrefix(lines[j], pad+"    ") {
			// The emitter uses a compound literal for a pointer spill.
			// Only a complete memcpy statement may contain braces.
			text := strings.TrimSpace(lines[j])
			spill := strings.HasPrefix(text, "memcpy(") && strings.HasSuffix(text, ");") && strings.Count(text, ";") == 1
			if strings.Contains(text, ":") || (!spill && strings.ContainsAny(text, "{}")) {
				break
			}
			j++
		}
		if j >= len(lines) || j <= i+4 || lines[j] != pad+"}\n" || lines[j-1] != lines[i+1] {
			continue
		}
		for k := firstRange; k < len(e.sourceRanges); k++ {
			r := &e.sourceRanges[k]
			if r.start >= offsets[i+1] && r.end <= offsets[i+2] && r.start < r.end {
				d := offsets[j-1] - offsets[i+1]
				r.start += d
				r.end += d
			}
		}
		op := offsets[i] + len(pad) + len("if (") + len(lhs) + 1
		edits = append(edits,
			textEdit{op, op + 2, "!="},
			textEdit{offsets[i+1], offsets[i+3], ""},
			textEdit{offsets[j-1], offsets[j-1] + 4, pad + "}\n"},
			textEdit{offsets[j], offsets[j+1], ""})
		i = j
	}
	e.editBody(firstRange, edits)
}
