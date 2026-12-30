package csource

import (
	"regexp"
	"sort"
	"strings"
)

// Label every block before rendering. A jump to a block that has already
// been emitted needs its label just as much as a forward jump does.
var (
	labelLinePattern   = regexp.MustCompile(`^[ \t]*(L_[A-Za-z0-9_]+): ;[ \t]*\n`)
	labelTargetPattern = regexp.MustCompile(`\bgoto (L_[A-Za-z0-9_]+);`)
	tailLabelPattern   = regexp.MustCompile(`^[ \t]*(L_[A-Za-z0-9_]+): ;[ \t]*\n[ \t]*(return(?: [^;\n]+)?;|goto (L_[A-Za-z0-9_]+);)\n`)
)

// labelJump recognizes the emitter's goto syntax, including inline jumps.
// Keep the word boundary so "mygoto L_x;" does not keep L_x alive.
type labelJump struct {
	start, end int
	name       string
}

func (j *labelJump) next(body string) bool {
	for pos := j.end; pos < len(body); {
		offset := strings.Index(body[pos:], "goto L_")
		if offset < 0 {
			return false
		}
		start := pos + offset
		pos = start + len("goto L_")
		if start > 0 && isIdentifierByte(body[start-1]) {
			continue
		}
		end := pos
		for end < len(body) && isIdentifierByte(body[end]) {
			end++
		}
		if end > pos && end < len(body) && body[end] == ';' {
			j.start, j.end = start, end+1
			j.name = body[start+len("goto ") : end]
			return true
		}
	}
	return false
}

// Propagate returns backwards over labels whose sole statement is a jump.
// Each label has at most one successor. Cycles never reach a return and
// therefore stay out of the queue.
func tailReturnEdits(body string) []textEdit {
	if !strings.Contains(body, ": ;") || !strings.Contains(body, "goto L_") {
		return nil
	}
	type tail struct {
		start, end int
		name, ret  string
		used       bool
	}
	matches := statementMatches(body, ": ;", tailLabelPattern)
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
	var jump labelJump
	for jump.next(body) {
		t := byName[jump.name]
		if t == nil || t.ret == "" {
			continue
		}
		if strings.Contains(t.ret, "\n") {
			continue
		}
		t.used = true
		jumps = append(jumps, textEdit{start: jump.start, end: jump.end, text: t.ret})
	}
	// Merge the two ordered edit lists. Deleting a forwarding label also
	// removes its jump, so do not emit a second edit inside that interval.
	var edits []textEdit
	for _, t := range tails {
		if !t.used {
			continue
		}
		for len(jumps) > 0 && jumps[0].start < t.start {
			edits = append(edits, jumps[0])
			jumps = jumps[1:]
		}
		// Removing the final jump does not rule out fallthrough from
		// the preceding statement. In that case remove only the label line.
		end := t.end
		if nl := strings.IndexByte(body[t.start:], '\n'); nl >= 0 {
			end = t.start + nl + 1
		}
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

var labelLineOnlyPattern = regexp.MustCompile(`^[ \t]*(L_[A-Za-z0-9_]+): ;[ \t]*$`)

type tailBlockInfo struct {
	inline string
	start  int
	ok     bool
}

func simpleTailStatement(trimmed string) bool {
	if trimmed == "" || !strings.HasSuffix(trimmed, ";") || strings.Contains(trimmed, "//") {
		return false
	}
	if strings.HasPrefix(trimmed, "return") {
		return strings.HasSuffix(trimmed, ";")
	}
	for _, kw := range []string{"if ", "if(", "else ", "else\t", "else{", "else;", "for ", "for(", "while ", "while(", "do ", "do{", "switch ", "switch(", "case ", "default:", "goto ", "break;", "continue;", "struct ", "union ", "enum ", "typedef "} {
		if strings.HasPrefix(trimmed, kw) {
			return false
		}
	}
	if trimmed == "{" || trimmed == "}" || strings.HasPrefix(trimmed, "}") || strings.HasSuffix(trimmed, "{") {
		return false
	}
	// One-line block openers/closers that contain nested control flow.
	if strings.Contains(trimmed, "} else") || strings.Contains(trimmed, "goto L_") {
		return false
	}
	// Local declarations cannot be copied into an earlier statement list.
	for _, decl := range []string{"uint8_t ", "uint16_t ", "uint32_t ", "uint64_t ", "int8_t ", "int16_t ", "int32_t ", "int64_t ", "uintptr_t ", "intptr_t ", "void *", "void  *", "struct ", "size_t ", "char *", "volatile "} {
		if strings.HasPrefix(trimmed, decl) {
			return false
		}
	}
	// Braces must balance inside the one-line statement (compound literals are fine).
	depth := 0
	for i := 0; i < len(trimmed); i++ {
		switch trimmed[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth < 0 {
				return false
			}
		}
	}
	return depth == 0
}

// tailBlockGotoEdits inlines a forward jump to a small straight-line tail block
// (up to three simple statements ending in return) as a braced compound
// statement. Jumps are statements, so insertion stays on the same source line
// and stripUnusedLabels removes the now-unreferenced labels.
func tailBlockGotoEdits(body string) []textEdit {
	return tailBlockGotoEditsLimit(body, 3, 0)
}

func tailBlockGotoEditsLimit(body string, maxStmts, maxLen int) []textEdit {
	if !strings.Contains(body, "goto L_") {
		return nil
	}
	lines := strings.SplitAfter(body, "\n")
	starts := make([]int, len(lines))
	off := 0
	for i, ln := range lines {
		starts[i] = off
		off += len(ln)
	}
	type lineRec struct {
		start, textEnd int
		line           string
	}
	recs := make([]lineRec, len(lines))
	for i, ln := range lines {
		trimmed := strings.TrimSuffix(ln, "\n")
		recs[i] = lineRec{start: starts[i], textEnd: starts[i] + len(trimmed), line: strings.TrimSuffix(trimmed, "\r")}
	}
	labelIndex := make(map[string]int)
	for i, rec := range recs {
		m := labelLineOnlyPattern.FindStringSubmatch(rec.line)
		if m != nil {
			labelIndex[m[1]] = i
		}
	}
	if len(labelIndex) == 0 {
		return nil
	}
	cache := make(map[string]tailBlockInfo, len(labelIndex))
	tailFor := func(name string) tailBlockInfo {
		if info, ok := cache[name]; ok {
			return info
		}
		li, ok := labelIndex[name]
		if !ok {
			cache[name] = tailBlockInfo{}
			return tailBlockInfo{}
		}
		info := tailBlockInfo{start: recs[li].start}
		var stmts []string
		valid := false
		for k := li + 1; k < len(recs) && len(stmts) < maxStmts; k++ {
			trimmed := strings.TrimSpace(recs[k].line)
			if trimmed == "" {
				continue
			}
			if labelLineOnlyPattern.MatchString(recs[k].line) {
				continue
			}
			if !simpleTailStatement(trimmed) {
				break
			}
			stmts = append(stmts, trimmed)
			if strings.HasPrefix(trimmed, "return") {
				valid = true
				break
			}
		}
		if valid && len(stmts) > 0 && strings.HasPrefix(stmts[len(stmts)-1], "return") {
			total := 0
			for _, st := range stmts {
				total += len(st) + 1
			}
			if maxLen <= 0 || total <= maxLen {
				if len(stmts) == 1 && !strings.Contains(stmts[0], "{") {
					info.inline = stmts[0]
				} else {
					info.inline = "{ " + strings.Join(stmts, " ") + " }"
				}
				info.ok = true
			}
		}
		cache[name] = info
		return info
	}
	var edits []textEdit
	var jump labelJump
	for jump.next(body) {
		info := tailFor(jump.name)
		if !info.ok || info.start <= jump.start {
			continue
		}
		edits = append(edits, textEdit{start: jump.start, end: jump.end, text: info.inline})
	}
	return edits
}

// precedingDeadReturn reports a return statement that cannot run because an
// unconditional goto directly above it leaves no fallthrough path.
func precedingDeadReturn(trimmed string) bool {
	if !strings.HasPrefix(trimmed, "return") || !strings.HasSuffix(trimmed, ";") {
		return false
	}
	if strings.Contains(trimmed, "/*") || strings.Contains(trimmed, "//") {
		return false
	}
	return trimmed == "return;" || trimmed == "return 0;" || strings.HasPrefix(trimmed, "return ")
}

// fallthroughGotoEdits removes a standalone goto whose target label is the
// next statement, optionally across dead return statements. Falling through
// reaches the same label without the branch. stripUnusedLabels removes the
// label afterwards when no other jump names it.
func fallthroughGotoEdits(body string) []textEdit {
	if !strings.Contains(body, "goto L_") {
		return nil
	}
	var edits []textEdit
	var jump labelJump
	lastEnd := 0
	for jump.next(body) {
		if jump.start < lastEnd {
			continue
		}
		lineStart := strings.LastIndexByte(body[:jump.start], '\n') + 1
		lineEnd := strings.IndexByte(body[jump.start:], '\n')
		if lineEnd < 0 {
			continue
		}
		lineEnd += jump.start
		if strings.TrimSpace(body[lineStart:lineEnd]) != "goto "+jump.name+";" {
			continue
		}
		next := lineEnd + 1
		target := jump.name + ": ;"
		for next < len(body) {
			end := strings.IndexByte(body[next:], '\n')
			if end < 0 {
				break
			}
			end += next
			trimmed := strings.TrimSpace(body[next:end])
			if trimmed == "" || precedingDeadReturn(trimmed) {
				next = end + 1
				continue
			}
			if trimmed == target {
				edits = append(edits, textEdit{start: lineStart, end: next})
				lastEnd = jump.end
			}
			break
		}
	}
	return edits
}

func (e *ssaEmitter) stripFallthroughGotos(firstRange int) {
	e.editBody(firstRange, fallthroughGotoEdits(e.body.String()))
}

// stripUnusedLabels removes the label lines no goto names and keeps the source
// ranges pointing at the same text.
func (e *ssaEmitter) stripUnusedLabels(firstRange int) {
	body := e.body.String()
	named := make(map[string]bool)
	var jump labelJump
	for jump.next(body) {
		named[jump.name] = true
	}
	var edits []textEdit
	for _, loc := range statementMatches(body, ": ;", labelLinePattern) {
		if !named[body[loc[2]:loc[3]]] {
			edits = append(edits, textEdit{start: loc[0], end: loc[1]})
		}
	}
	e.editBody(firstRange, edits)
}

func (e *ssaEmitter) invertGotoBranches(firstRange int) {
	for round := 0; round < 32; round++ {
		edits := invertGotoBranchEdits(e.body.String())
		if len(edits) == 0 {
			return
		}
		e.editBody(firstRange, edits)
	}
}

// invertGotoBranchEdits rewrites guarded forward jumps into structured
// blocks. Both a standalone jump and an if-block ending in a jump can skip a
// suffix; when the target label has one reference, the label disappears and
// the skipped region becomes the condition's false branch (or a following
// empty continuation).
var (
	gotoBranchDeclLikeRE = regexp.MustCompile(`^(?:static\s+|const\s+|volatile\s+)*(?:u?int(?:8|16|32|64)_t|u?intptr_t|size_t|ssize_t|void|char|short|int|long|float|double|struct\s+\w+|union\s+\w+|__reify_\w+)\b`)
)

func invertGotoBranchEdits(body string) []textEdit {
	return invertGotoBranchEditsMasked(body, maskRenderedC(body, codeSpans(body)))
}

func invertGotoBranchEditsMasked(body, masked string) []textEdit {
	type lineInfo struct {
		start, end int
		text       string
		masked     string
		depth      int
		depthAfter int
	}
	lines := make([]lineInfo, 0, strings.Count(body, "\n")+1)
	depth := 0
	pos := 0
	for pos < len(body) {
		end := len(body)
		if nl := strings.IndexByte(body[pos:], '\n'); nl >= 0 {
			end = pos + nl + 1
		}
		text := body[pos:end]
		m := masked[pos:end]
		next := depth
		for i := 0; i < len(m); i++ {
			switch m[i] {
			case '{':
				next++
			case '}':
				next--
			}
		}
		lines = append(lines, lineInfo{start: pos, end: end, text: text, masked: m, depth: depth, depthAfter: next})
		depth = next
		pos = end
	}
	if len(lines) == 0 {
		return nil
	}
	jumpCount := make(map[string]int)
	for i := 0; i < len(masked); {
		if masked[i] == 'g' && (i == 0 || !isIdentByte(masked[i-1])) && strings.HasPrefix(masked[i:], "goto") {
			if end, ns, ne, ok := gotoWrapParseGotoAt(masked, i); ok {
				jumpCount[masked[ns:ne]]++
				i = end
				continue
			}
		}
		i++
	}
	labelName := func(line string) (string, bool) {
		t := strings.TrimSpace(line)
		if !strings.HasPrefix(t, "L_") {
			return "", false
		}
		rest := t[2:]
		colon := strings.IndexByte(rest, ':')
		if colon <= 0 {
			return "", false
		}
		name := "L_" + rest[:colon]
		if strings.TrimSpace(rest[colon+1:]) != ";" {
			return "", false
		}
		return name, true
	}
	gotoName := func(line string) (string, bool) {
		t := strings.TrimSpace(line)
		if !strings.HasPrefix(t, "goto ") || !strings.HasSuffix(t, ";") {
			return "", false
		}
		name := strings.TrimSpace(t[len("goto ") : len(t)-1])
		if !strings.HasPrefix(name, "L_") || strings.ContainsAny(name, " \t;(){}") {
			return "", false
		}
		return name, true
	}
	indentOf := func(line string) string {
		return line[:len(line)-len(strings.TrimLeft(line, " \t"))]
	}
	labelLine := make(map[string]int)
	for i, ln := range lines {
		if name, ok := labelName(ln.masked); ok {
			labelLine[name] = i
		}
	}
	findLabel := func(start, in int, target string) (int, bool) {
		labelIdx, ok := labelLine[target]
		if !ok || labelIdx < start || lines[labelIdx].depth != in || lines[labelIdx].depthAfter != in {
			return -1, false
		}
		for j := start; j < labelIdx; j++ {
			lj := lines[j]
			if lj.depth < in || lj.depthAfter < in {
				return -1, false
			}
			if lj.depth > in {
				continue
			}
			mt := strings.TrimSpace(lj.masked)
			if mt == "" {
				continue
			}
			if strings.HasPrefix(mt, "}") {
				return -1, false
			}
			if strings.HasPrefix(mt, "case ") || strings.HasPrefix(mt, "default:") || gotoBranchDeclLikeRE.MatchString(mt) {
				return -1, false
			}
		}
		return labelIdx, true
	}
	isBlank := func(idx int) bool {
		return strings.TrimSpace(lines[idx].text) == ""
	}
	var edits []textEdit
	for i := 0; i < len(lines); {
		line := lines[i]
		raw := strings.TrimSuffix(strings.TrimSuffix(line.text, "\n"), "\r")
		indent := indentOf(raw)
		trimmed := strings.TrimSpace(line.masked)
		in := line.depth
		if in < 0 || trimmed == "" {
			i++
			continue
		}
		// Pattern 1: if (cond) goto L; or a terminating else-if guard.
		guardPrefix, guardIn := "", in
		if strings.HasPrefix(trimmed, "if (") {
			guardPrefix = "if ("
		} else if strings.HasPrefix(trimmed, "} else if (") {
			guardPrefix = "} else if ("
			guardIn = line.depthAfter
		}
		if guardPrefix != "" {
			open := len(guardPrefix) - 1
			depth, close := 0, -1
			for j := open; j < len(trimmed); j++ {
				switch trimmed[j] {
				case '(':
					depth++
				case ')':
					depth--
					if depth == 0 {
						close = j
					}
				}
				if close >= 0 {
					break
				}
			}
			if close >= 0 {
				restMasked := trimmed[close+1:]
				semi := strings.IndexByte(restMasked, ';')
				var target string
				var ok bool
				if semi >= 0 {
					target, ok = gotoName(restMasked[:semi+1])
				}
				if ok {
					origTrimmed := strings.TrimSpace(raw)
					if len(origTrimmed) >= len(trimmed) {
						cond := strings.TrimSpace(origTrimmed[len(guardPrefix):close])
						if cond != "" {
							suffixMasked := strings.TrimSpace(restMasked[semi+1:])
							bodyText := ""
							hasBody := false
							if suffixMasked != "" {
								rawRest := origTrimmed[close+1:]
								rawSuffix := ""
								if semi+1 <= len(rawRest) {
									rawSuffix = strings.TrimSpace(rawRest[semi+1:])
								}
								if strings.HasPrefix(suffixMasked, "else") && (len(suffixMasked) == 4 || !isIdentifierByte(suffixMasked[4])) {
									if strings.HasPrefix(rawSuffix, "else") {
										bodyText = strings.TrimSpace(rawSuffix[4:])
										hasBody = true
									}
								} else if rawSuffix != "" {
									bodyText = rawSuffix
									hasBody = true
								}
							}
							unique := jumpCount[target] == 1
							labelIdx, found := findLabel(i+1, guardIn, target)
							if found {
								if labelIdx == i+1 && !hasBody {
									// Both outcomes reach the next label, but the condition may
									// still have side effects, so keep evaluating it.
									edits = append(edits, textEdit{start: line.start, end: line.end, text: indent + guardPrefix + cond + ") { }\n"})
									if unique {
										edits = append(edits, textEdit{start: lines[labelIdx].start, end: lines[labelIdx].end})
									}
									i = labelIdx + 1
									continue
								}
								newLine := indent + guardPrefix + "!(" + cond + ")) {\n"
								if hasBody && bodyText != "" {
									newLine += indent + "    " + bodyText + "\n"
								}
								edits = append(edits, textEdit{start: line.start, end: line.end, text: newLine})
								for k := i + 1; k < labelIdx; k++ {
									if !isBlank(k) {
										edits = append(edits, textEdit{start: lines[k].start, end: lines[k].start, text: "    "})
									}
								}
								if unique {
									edits = append(edits, textEdit{start: lines[labelIdx].start, end: lines[labelIdx].end, text: indent + "}\n"})
								} else {
									edits = append(edits, textEdit{start: lines[labelIdx].start, end: lines[labelIdx].start, text: indent + "}\n"})
								}
								i = labelIdx + 1
								continue
							}
						}
					}
				}
			}
		}
		// Pattern 2: if (cond) { ...; goto L; } followed later by L:
		if strings.HasPrefix(trimmed, "if (") && strings.HasSuffix(trimmed, " {") && !strings.Contains(trimmed, "goto L_") {
			cond := strings.TrimSpace(strings.TrimSuffix(trimmed[len("if ("):], ") {"))
			if cond == "" || strings.Contains(cond, ";") {
				i++
				continue
			}
			closeIdx := -1
			hasElse := false
			for j := i + 1; j < len(lines); j++ {
				if lines[j].depth < in {
					break
				}
				if lines[j].depth == in+1 && strings.HasPrefix(strings.TrimSpace(lines[j].masked), "} else") {
					hasElse = true
				}
				if lines[j].depth == in+1 && lines[j].depthAfter == in && strings.TrimSpace(lines[j].masked) == "}" {
					closeIdx = j
					break
				}
			}
			if hasElse || closeIdx <= i+1 || isBlank(closeIdx-1) {
				i++
				continue
			}
			target, ok := gotoName(lines[closeIdx-1].masked)
			if !ok || jumpCount[target] == 0 || strings.TrimSpace(lines[closeIdx].masked) != "}" {
				i++
				continue
			}
			unique := jumpCount[target] == 1
			labelIdx, ok := findLabel(closeIdx+1, in, target)
			if !ok || lines[labelIdx].depthAfter != in {
				i++
				continue
			}
			// Remove the jump that leaves the block.
			edits = append(edits, textEdit{start: lines[closeIdx-1].start, end: lines[closeIdx-1].end})
			if labelIdx == closeIdx+1 {
				// No code is skipped; the label can go when this was its
				// only reference.
				if unique {
					edits = append(edits, textEdit{start: lines[labelIdx].start, end: lines[labelIdx].end})
				}
			} else {
				edits = append(edits, textEdit{start: lines[closeIdx].start, end: lines[closeIdx].end, text: indent + "} else {\n"})
				for k := closeIdx + 1; k < labelIdx; k++ {
					if !isBlank(k) {
						edits = append(edits, textEdit{start: lines[k].start, end: lines[k].start, text: "    "})
					}
				}
				if unique {
					edits = append(edits, textEdit{start: lines[labelIdx].start, end: lines[labelIdx].end, text: indent + "}\n"})
				} else {
					edits = append(edits, textEdit{start: lines[labelIdx].start, end: lines[labelIdx].start, text: indent + "}\n"})
				}
			}
			i = labelIdx + 1
			continue
		}
		i++
	}
	return edits
}

// trailingContinueEdits removes a continue that is the last statement of a
// loop body. It is redundant before the closing brace and costs a source line.
func trailingContinueEdits(body string) []textEdit {
	if !strings.Contains(body, "continue;") {
		return nil
	}
	spans := codeSpans(body)
	if len(spans) == 0 {
		return nil
	}
	masked := maskRenderedC(body, spans)
	lineStart := 0
	var lineStarts, lineEnds []int
	for i := 0; i < len(body); i++ {
		if body[i] == '\n' {
			lineStarts = append(lineStarts, lineStart)
			lineEnds = append(lineEnds, i+1)
			lineStart = i + 1
		}
	}
	if lineStart < len(body) {
		lineStarts = append(lineStarts, lineStart)
		lineEnds = append(lineEnds, len(body))
	}
	type braceKind uint8
	const (
		braceOther braceKind = iota
		braceLoop
	)
	var stack []braceKind
	var edits []textEdit
	prevCodeLine := -1
	lineKind := func(prefix string) braceKind {
		s := strings.TrimSpace(prefix)
		for _, kw := range []string{"while ", "while(", "for ", "for(", "do"} {
			if s == "do" || strings.HasPrefix(s, kw) {
				return braceLoop
			}
		}
		return braceOther
	}
	for li := range lineStarts {
		ls, le := lineStarts[li], lineEnds[li]
		lineMasked := masked[ls:le]
		trimmed := strings.TrimSpace(lineMasked)
		if trimmed == "" {
			continue
		}
		// Find closing braces first in order of appearance while tracking the
		// last opening-brace prefix on this line.
		segStart := 0
		closedLoop := false
		for i := 0; i < len(lineMasked); i++ {
			switch lineMasked[i] {
			case '{':
				kind := lineKind(lineMasked[segStart:i])
				stack = append(stack, kind)
				segStart = i + 1
			case '}':
				if len(stack) > 0 {
					kind := stack[len(stack)-1]
					stack = stack[:len(stack)-1]
					if kind == braceLoop {
						closedLoop = true
					}
				}
				segStart = i + 1
			}
		}
		if closedLoop && prevCodeLine >= 0 && strings.HasPrefix(trimmed, "}") {
			ps, pe := lineStarts[prevCodeLine], lineEnds[prevCodeLine]
			if strings.TrimSpace(masked[ps:pe]) == "continue;" {
				edits = append(edits, textEdit{start: ps, end: pe})
			}
		}
		prevCodeLine = li
	}
	return edits
}

func tailChainLineStatement(trimmed string) bool {
	if trimmed == "" || strings.Contains(trimmed, "//") || strings.Contains(trimmed, "/*") ||
		strings.Contains(trimmed, "goto L_") || strings.HasPrefix(trimmed, "}") ||
		strings.HasPrefix(trimmed, "else") || strings.HasPrefix(trimmed, "case ") ||
		strings.HasPrefix(trimmed, "default:") {
		return false
	}
	if !strings.HasSuffix(trimmed, ";") && !strings.HasSuffix(trimmed, "}") {
		return false
	}
	depth := 0
	for i := 0; i < len(trimmed); i++ {
		switch trimmed[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth < 0 {
				return false
			}
		}
	}
	if depth != 0 {
		return false
	}
	if compactLooksLikeDeclaration(trimmed) {
		return false
	}
	return true
}

type tailChainResult struct {
	ok    bool
	start int
	stmts []string
	end   string
}

type tailScope struct {
	loop      int
	breakable int
}

// tailCodeScopes computes the nearest enclosing loop and breakable scopes at
// each queried byte offset. Braces inside comments/literals in masked are
// expected to be blank. Compound blocks carry no scope id so a goto in a
// nested if-block still belongs to the same loop or switch as its target.
func tailCodeScopes(masked string, queries []int) map[int]tailScope {
	result := make(map[int]tailScope, len(queries))
	if len(queries) == 0 {
		return result
	}
	qs := append([]int(nil), queries...)
	sort.Ints(qs)
	type frame struct{ loop, breakable int }
	var stack []frame
	nextID := 1
	isIdent := func(c byte) bool {
		return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
	}
	wordBefore := func(at int) string {
		for at >= 0 && (masked[at] == ' ' || masked[at] == '\t' || masked[at] == '\n' || masked[at] == '\r') {
			at--
		}
		if at < 0 || !isIdent(masked[at]) {
			return ""
		}
		end := at + 1
		for at >= 0 && isIdent(masked[at]) {
			at--
		}
		return masked[at+1 : end]
	}
	classify := func(brace int) (bool, bool) {
		at := brace - 1
		for at >= 0 && (masked[at] == ' ' || masked[at] == '\t' || masked[at] == '\n' || masked[at] == '\r') {
			at--
		}
		if at < 0 {
			return false, false
		}
		if masked[at] == ')' {
			depth := 0
			for i := at; i >= 0; i-- {
				if masked[i] == ')' {
					depth++
				} else if masked[i] == '(' {
					depth--
					if depth == 0 {
						switch wordBefore(i - 1) {
						case "for", "while":
							return true, true
						case "switch":
							return false, true
						}
						return false, false
					}
				}
			}
			return false, false
		}
		w := wordBefore(at)
		if w == "do" {
			return true, true
		}
		return false, false
	}
	qi := 0
	for pos := 0; pos <= len(masked) && qi < len(qs); pos++ {
		for qi < len(qs) && qs[qi] <= pos {
			q := qs[qi]
			sc := tailScope{}
			for i := len(stack) - 1; i >= 0; i-- {
				if stack[i].breakable != 0 {
					sc.breakable = stack[i].breakable
					break
				}
			}
			for i := len(stack) - 1; i >= 0; i-- {
				if stack[i].loop != 0 {
					sc.loop = stack[i].loop
					break
				}
			}
			result[q] = sc
			qi++
		}
		if pos == len(masked) {
			break
		}
		switch masked[pos] {
		case '{':
			loop, br := classify(pos)
			f := frame{}
			if loop || br {
				f.loop = nextID
				if !loop {
					f.loop = 0
				}
				if br {
					f.breakable = nextID
				} else if loop {
					f.breakable = nextID
				}
				nextID++
			}
			stack = append(stack, f)
		case '}':
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	for ; qi < len(qs); qi++ {
		result[qs[qi]] = tailScope{}
	}
	return result
}

// tailChainGotoEdits resolves forwarding labels until a straight-line tail
// ending in return, break or continue. Unlike tailBlockGotoEdits it follows a
// final goto through another small label block, so cleanup chains collapse in
// one pass.
func tailChainGotoEdits(body string, maxStmts, maxLen int) []textEdit {
	return tailChainGotoEditsMasked(body, "", maxStmts, maxLen)
}

func tailChainGotoEditsMasked(body, masked string, maxStmts, maxLen int) []textEdit {
	if !strings.Contains(body, "goto L_") {
		return nil
	}
	lines := strings.SplitAfter(body, "\n")
	recs := make([]struct {
		start  int
		line   string
		endOff int
	}, len(lines))
	off := 0
	labelPos := make(map[string]int)
	for i, ln := range lines {
		raw := strings.TrimSuffix(ln, "\n")
		raw = strings.TrimSuffix(raw, "\r")
		recs[i] = struct {
			start  int
			line   string
			endOff int
		}{off, raw, off + len(ln)}
		if m := labelLineOnlyPattern.FindStringSubmatch(raw); m != nil {
			labelPos[m[1]] = i
		}
		off += len(ln)
	}
	if len(labelPos) == 0 {
		return nil
	}
	cache := make(map[string]tailChainResult, len(labelPos))
	stack := make(map[string]bool)
	var resolve func(name string) tailChainResult
	resolve = func(name string) tailChainResult {
		if r, ok := cache[name]; ok {
			return r
		}
		if stack[name] {
			return tailChainResult{}
		}
		li, ok := labelPos[name]
		if !ok {
			return tailChainResult{}
		}
		stack[name] = true
		defer delete(stack, name)
		res := tailChainResult{start: recs[li].start}
		var stmts []string
		for k := li + 1; k < len(recs); k++ {
			trimmed := strings.TrimSpace(recs[k].line)
			if trimmed == "" {
				continue
			}
			if labelLineOnlyPattern.MatchString(recs[k].line) {
				continue
			}
			if trimmed == "goto "+strings.TrimPrefix(trimmed, "goto ") && strings.HasPrefix(trimmed, "goto L_") && strings.HasSuffix(trimmed, ";") {
				target := trimmed[len("goto ") : len(trimmed)-1]
				child := resolve(target)
				if !child.ok {
					return tailChainResult{}
				}
				stmts = append(stmts, child.stmts...)
				res.end = child.end
				break
			}
			if !tailChainLineStatement(trimmed) {
				return tailChainResult{}
			}
			stmts = append(stmts, trimmed)
			if strings.HasPrefix(trimmed, "return") && strings.HasSuffix(trimmed, ";") {
				res.end = "return"
				break
			}
			if trimmed == "break;" || trimmed == "continue;" {
				res.end = trimmed
				break
			}
			if len(stmts) >= maxStmts {
				return tailChainResult{}
			}
		}
		if len(stmts) == 0 || (res.end != "return" && res.end != "break;" && res.end != "continue;") || len(stmts) > maxStmts {
			return tailChainResult{}
		}
		total := 0
		for _, st := range stmts {
			total += len(st) + 1
		}
		if maxLen > 0 && total > maxLen {
			return tailChainResult{}
		}
		res.stmts = stmts
		res.ok = true
		cache[name] = res
		return res
	}
	var edits []textEdit
	var jump labelJump
	var scopeByPos map[int]tailScope
	if strings.Contains(body, "break;") || strings.Contains(body, "continue;") {
		var queries []int
		var scan labelJump
		for scan.next(body) {
			queries = append(queries, scan.start)
		}
		for _, li := range labelPos {
			queries = append(queries, recs[li].start)
		}
		mask := masked
		if len(mask) != len(body) {
			mask = maskRenderedC(body, codeSpans(body))
		}
		scopeByPos = tailCodeScopes(mask, queries)
	}
	for jump.next(body) {
		res := resolve(jump.name)
		if !res.ok || res.start <= jump.start {
			continue
		}
		if res.end == "break;" {
			js := scopeByPos[jump.start]
			ls := scopeByPos[res.start]
			if js.breakable == 0 || js.breakable != ls.breakable {
				continue
			}
		} else if res.end == "continue;" {
			js := scopeByPos[jump.start]
			ls := scopeByPos[res.start]
			if js.loop == 0 || js.loop != ls.loop {
				continue
			}
		}
		inline := ""
		if len(res.stmts) == 1 && !strings.Contains(res.stmts[0], "{") {
			inline = res.stmts[0]
		} else {
			inline = "{ " + strings.Join(res.stmts, " ") + " }"
		}
		edits = append(edits, textEdit{start: jump.start, end: jump.end, text: inline})
	}
	return edits
}
