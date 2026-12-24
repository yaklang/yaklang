package csource

import (
	"regexp"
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
	if !strings.Contains(body, ": ;\n    return") || !strings.Contains(body, "goto L_") {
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

var labelLineOnlyPattern = regexp.MustCompile(`^[ \t]*(L_[A-Za-z0-9_]+): ;[ \t]*$`)

type tailBlockInfo struct {
	inline string
	start  int
	ok     bool
}

func simpleTailStatement(trimmed string) bool {
	if trimmed == "" || !strings.HasSuffix(trimmed, ";") || strings.HasPrefix(trimmed, "return") && trimmed == "return;" || strings.HasPrefix(trimmed, "return ") {
		return trimmed != "" && strings.HasSuffix(trimmed, ";")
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
		for k := li + 1; k < len(recs) && len(stmts) < 3; k++ {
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
			if len(stmts) == 1 && !strings.Contains(stmts[0], "{") {
				info.inline = stmts[0]
			} else {
				info.inline = "{ " + strings.Join(stmts, " ") + " }"
			}
			info.ok = true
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
