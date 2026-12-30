package csource

import (
	"regexp"
	"sort"
	"strings"
)

// tailCloneMaxInlineCasts skips tails whose copy would add many explicit
// casts without buying additional goto removal. Literal casts are already
// simplified before this pass, so the remaining count is real type noise.
const tailCloneMaxInlineCasts = 100

var tailInlineCastRE = regexp.MustCompile(`\((?:u?int(?:8|16|32|64|128)_t|int|char|short|long|float|double|bool|void|size_t|ssize_t|uintptr_t|unsigned|signed|uint|ulong|ushort|uchar|byte|[A-Za-z_]\w*_t)\s*\*?\s*\)`)

func tailInlineCastCount(text string) int {
	return len(tailInlineCastRE.FindAllStringIndex(text, -1))
}

// tailStmtResult describes one parsed top-level C statement inside a small
// cloned tail. kind is "" when the statement can fall through, or one of
// "return", "break", "continue", "noreturn" or "mixed" when every path leaves.
type tailStmtResult struct {
	end  int
	kind string
	ok   bool
}

func mergeTailKind(a, b string) string {
	if a == "" || b == "" {
		return ""
	}
	if a == "noreturn" {
		return b
	}
	if b == "noreturn" {
		return a
	}
	if a == b {
		return a
	}
	return "mixed"
}

func tailSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v'
}

func tailIdentByte(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

func skipTailSpace(s string, i int) int {
	for i < len(s) && tailSpace(s[i]) {
		i++
	}
	return i
}

func tailWord(s string, i int) string {
	j := i
	for j < len(s) && tailIdentByte(s[j]) {
		j++
	}
	return s[i:j]
}

func matchTailDelim(s string, i int, open, close byte) int {
	if i >= len(s) || s[i] != open {
		return -1
	}
	depth := 0
	for j := i; j < len(s); j++ {
		switch s[j] {
		case open:
			depth++
		case close:
			depth--
			if depth == 0 {
				return j + 1
			}
		}
	}
	return -1
}

// parseTailSimple consumes one non-control statement up to its terminal
// semicolon. Parentheses, brackets and braces inside compound literals are
// balanced so an inner semicolon cannot end the statement early.
func parseTailSimple(s string, i int) (int, string, bool) {
	paren, bracket, brace := 0, 0, 0
	start := i
	for ; i < len(s); i++ {
		c := s[i]
		switch c {
		case '(':
			paren++
		case ')':
			if paren == 0 {
				return 0, "", false
			}
			paren--
		case '[':
			bracket++
		case ']':
			if bracket == 0 {
				return 0, "", false
			}
			bracket--
		case '{':
			brace++
		case '}':
			if brace == 0 {
				return 0, "", false
			}
			brace--
		case ';':
			if paren == 0 && bracket == 0 && brace == 0 {
				text := strings.TrimSpace(s[start : i+1])
				kind := ""
				if strings.HasPrefix(text, "__builtin_unreachable(") {
					kind = "noreturn"
				}
				return i + 1, kind, true
			}
		}
	}
	return 0, "", false
}

func tailParseStatement(s string, i int) tailStmtResult {
	i = skipTailSpace(s, i)
	if i >= len(s) {
		return tailStmtResult{}
	}
	if s[i] == '{' {
		end := matchTailDelim(s, i, '{', '}')
		if end < 0 {
			return tailStmtResult{}
		}
		kind := ""
		pos := i + 1
		for {
			pos = skipTailSpace(s, pos)
			if pos >= end-1 {
				break
			}
			if s[pos] == ';' {
				pos++
				continue
			}
			// Reject nested labels inside a cloned block.
			if word := tailWord(s, pos); word != "" {
				j := skipTailSpace(s, pos+len(word))
				if j < len(s) && s[j] == ':' {
					return tailStmtResult{}
				}
			}
			st := tailParseStatement(s, pos)
			if !st.ok {
				return tailStmtResult{}
			}
			if kind == "" && st.kind != "" {
				kind = st.kind
			}
			if st.end <= pos {
				return tailStmtResult{}
			}
			pos = st.end
		}
		return tailStmtResult{end: end, kind: kind, ok: true}
	}
	word := tailWord(s, i)
	switch word {
	case "if":
		p := skipTailSpace(s, i+len(word))
		if p >= len(s) || s[p] != '(' {
			return tailStmtResult{}
		}
		close := matchTailDelim(s, p, '(', ')')
		if close < 0 {
			return tailStmtResult{}
		}
		thenRes := tailParseStatement(s, close)
		if !thenRes.ok {
			return tailStmtResult{}
		}
		end := thenRes.end
		kind := ""
		p = skipTailSpace(s, end)
		if strings.HasPrefix(s[p:], "else") && (p+4 >= len(s) || !tailIdentByte(s[p+4])) {
			elseRes := tailParseStatement(s, p+4)
			if !elseRes.ok {
				return tailStmtResult{}
			}
			end = elseRes.end
			kind = mergeTailKind(thenRes.kind, elseRes.kind)
		}
		return tailStmtResult{end: end, kind: kind, ok: true}
	case "return":
		p := skipTailSpace(s, i+len(word))
		if p < len(s) && s[p] == ';' {
			return tailStmtResult{end: p + 1, kind: "return", ok: true}
		}
		end, _, ok := parseTailSimple(s, i)
		if !ok {
			return tailStmtResult{}
		}
		return tailStmtResult{end: end, kind: "return", ok: true}
	case "break", "continue":
		p := skipTailSpace(s, i+len(word))
		if p < len(s) && s[p] == ';' {
			return tailStmtResult{end: p + 1, kind: word, ok: true}
		}
	case "else", "case", "default", "while", "for", "do", "switch":
		return tailStmtResult{}
	}
	// A label in a statement position must stay in the original block.
	if word != "" {
		j := skipTailSpace(s, i+len(word))
		if j < len(s) && s[j] == ':' {
			return tailStmtResult{}
		}
	}
	end, kind, ok := parseTailSimple(s, i)
	if !ok {
		return tailStmtResult{}
	}
	return tailStmtResult{end: end, kind: kind, ok: true}
}

type tailCloneRec struct {
	start, end int
	raw        string
	label      string
}

type tailCloneResult struct {
	ok    bool
	start int
	text  string
	kind  string
}

func tailCloneLines(body string) []tailCloneRec {
	return tailCloneLinesInto(body, nil)
}

func tailCloneLinesInto(body string, out []tailCloneRec) []tailCloneRec {
	out = out[:0]
	for start := 0; start < len(body); {
		nl := strings.IndexByte(body[start:], '\n')
		end := len(body)
		next := len(body)
		if nl >= 0 {
			end = start + nl
			next = end + 1
		}
		raw := body[start:end]
		rec := tailCloneRec{start: start, end: end, raw: raw}
		if m := labelLineOnlyPattern.FindStringSubmatch(raw); m != nil {
			rec.label = m[1]
		}
		out = append(out, rec)
		start = next
	}
	return out
}

func tailScopeClass(kind string) string {
	switch kind {
	case "break":
		return "breakable"
	case "continue":
		return "loop"
	default:
		return ""
	}
}

func tailSiteIndent(text string, pos int) int {
	if pos > len(text) {
		pos = len(text)
	}
	start := strings.LastIndexByte(text[:pos], '\n') + 1
	i := start
	for i < len(text) && (text[i] == ' ' || text[i] == '\t') {
		i++
	}
	return i - start
}

func tailDedentChunk(chunk string, base int) string {
	if base <= 0 || !strings.Contains(chunk, "\n") {
		return chunk
	}
	lines := strings.Split(chunk, "\n")
	for i := 1; i < len(lines); i++ {
		line := lines[i]
		if strings.TrimSpace(line) == "" {
			continue
		}
		n := 0
		for n < len(line) && n < base && (line[n] == ' ' || line[n] == '\t') {
			n++
		}
		lines[i] = line[n:]
	}
	return strings.Join(lines, "\n")
}

func tailFormatClone(text string, siteIndent int) string {
	text = strings.TrimSpace(text)
	if !strings.Contains(text, "\n") {
		inline := "{ " + text + " }"
		if siteIndent+len(inline) <= compactMaxCombinedLen {
			return inline
		}
	}
	indent := strings.Repeat(" ", siteIndent)
	inner := strings.Repeat(" ", siteIndent+4)
	lineCount := strings.Count(text, "\n") + 1
	var b strings.Builder
	b.Grow(len(text) + lineCount*(len(inner)+1) + len(indent) + 8)
	b.WriteString("{\n")
	for {
		line := text
		if nl := strings.IndexByte(text, '\n'); nl >= 0 {
			line = text[:nl]
			text = text[nl+1:]
		} else {
			text = ""
		}
		line = strings.TrimRight(line, " \t")
		if strings.TrimSpace(line) != "" {
			b.WriteString(inner)
			b.WriteString(line)
			b.WriteByte('\n')
		}
		if text == "" {
			break
		}
	}
	b.WriteString(indent)
	b.WriteByte('}')
	return b.String()
}

// tailCompoundGotoEditsMasked replaces gotos to small terminal tail blocks
// with a flattened copy of the block. A tail may contain simple statements,
// balanced blocks and if/else trees; nested forward gotos inside a copied
// chunk are expanded recursively. The terminal statement must be return,
// break, continue or a noreturn call so the copy cannot fall into following
// original code. Newlines inside a copy become spaces to keep the line metric
// and emitted layout stable.
func tailCompoundGotoEditsMasked(body, masked string, maxStmts, maxBytes, cloneBudget int) []textEdit {
	return tailCompoundGotoEditsMaskedInto(body, masked, maxStmts, maxBytes, cloneBudget, nil)
}

func tailCompoundGotoEditsMaskedInto(body, masked string, maxStmts, maxBytes, cloneBudget int, lineBuf *[]tailCloneRec) []textEdit {
	if !strings.Contains(body, "goto L_") {
		return nil
	}
	if len(masked) != len(body) {
		masked = maskRenderedC(body, codeSpans(body))
	}
	var reuse []tailCloneRec
	if lineBuf != nil {
		reuse = *lineBuf
	}
	lines := tailCloneLinesInto(body, reuse)
	if lineBuf != nil {
		*lineBuf = lines
	}
	lineAt := make([]int, len(lines)+1)
	for i, rec := range lines {
		lineAt[i] = rec.start
	}
	lineAt[len(lines)] = len(body)
	labelLine := make(map[string]int)
	for i, rec := range lines {
		if rec.label != "" {
			labelLine[rec.label] = i
		}
	}
	if len(labelLine) == 0 {
		return nil
	}
	cache := make(map[string]tailCloneResult, len(labelLine))
	bad := make(map[string]bool)
	stack := make(map[string]bool)
	var resolve func(name string) tailCloneResult
	var expandTailGotos func(chunk string, labelStart int) (string, string, bool)
	expandTailGotos = func(chunk string, labelStart int) (string, string, bool) {
		chunkMasked := maskRenderedC(chunk, codeSpans(chunk))
		var edits []textEdit
		var scan labelJump
		for scan.next(chunkMasked) {
			child := resolve(scan.name)
			if !child.ok || child.kind == "break" || child.kind == "continue" || child.start <= labelStart {
				return "", "", false
			}
			wrapped := "{ " + child.text + " }"
			if strings.Contains(child.text, "\n") {
				wrapped = tailFormatClone(child.text, 0)
			}
			edits = append(edits, textEdit{start: scan.start, end: scan.end, text: wrapped})
		}
		if len(edits) == 0 {
			return "", "", false
		}
		expanded := applyTextEdits(chunk, edits)
		if len(expanded) > maxBytes {
			return "", "", false
		}
		expandedMasked := maskRenderedC(expanded, codeSpans(expanded))
		parsed := tailParseStatement(expandedMasked, 0)
		if !parsed.ok || strings.TrimSpace(expandedMasked[parsed.end:]) != "" {
			return "", "", false
		}
		return expanded, parsed.kind, true
	}
	resolve = func(name string) tailCloneResult {
		if r, ok := cache[name]; ok {
			return r
		}
		if bad[name] {
			return tailCloneResult{}
		}
		reject := func() tailCloneResult {
			bad[name] = true
			return tailCloneResult{}
		}
		if stack[name] {
			return reject()
		}
		li, ok := labelLine[name]
		if !ok {
			return reject()
		}
		stack[name] = true
		defer delete(stack, name)
		labelStart := lines[li].start
		// Parse from just after the label line, skipping blank and label-only
		// lines. Other labels at the same location simply name another entry.
		pos := lineAt[li+1]
		var chunks []string
		totalBytes := 0
		kind := ""
		for {
			pos = skipTailSpace(masked, pos)
			if pos >= len(masked) {
				if len(chunks) == 0 {
					return reject()
				}
				break
			}
			if masked[pos] == '}' || masked[pos] == ')' {
				if len(chunks) == 0 {
					return reject()
				}
				break
			}
			// Skip additional label-only lines.
			lineEnd := strings.IndexByte(masked[pos:], '\n')
			if lineEnd < 0 {
				lineEnd = len(masked) - pos
			}
			lineTrim := strings.TrimSpace(masked[pos : pos+lineEnd])
			if m := labelLineOnlyPattern.FindStringSubmatch(lineTrim); m != nil {
				pos += lineEnd + 1
				continue
			}
			// A goto in tail chains resolves through its target label.
			if strings.HasPrefix(lineTrim, "goto L_") && strings.HasSuffix(lineTrim, ";") &&
				strings.Count(lineTrim, ";") == 1 {
				target := strings.TrimSuffix(strings.TrimPrefix(lineTrim, "goto "), ";")
				child := resolve(target)
				if !child.ok {
					return reject()
				}
				if child.start <= labelStart {
					return reject()
				}
				chunks = append(chunks, child.text)
				kind = child.kind
				totalBytes += len(child.text)
				break
			}
			st := tailParseStatement(masked, pos)
			if !st.ok || st.end <= pos {
				return reject()
			}
			chunk := strings.TrimSpace(body[pos:st.end])
			if chunk == "" {
				return reject()
			}
			if baseIndent := tailSiteIndent(body, pos); baseIndent > 0 {
				chunk = tailDedentChunk(chunk, baseIndent)
			}
			chunkKind := st.kind
			if strings.Contains(masked[pos:st.end], "goto L_") {
				expanded, expandedKind, ok := expandTailGotos(chunk, labelStart)
				if !ok {
					return reject()
				}
				chunk = expanded
				chunkKind = expandedKind
			}
			chunks = append(chunks, chunk)
			totalBytes += len(chunk) + 1
			if len(chunks) > maxStmts {
				return reject()
			}
			if totalBytes > maxBytes {
				return reject()
			}
			if chunkKind != "" {
				kind = chunkKind
				break
			}
			pos = st.end
		}
		if len(chunks) == 0 || kind == "" || kind == "mixed" {
			return reject()
		}
		if kind != "return" && kind != "break" && kind != "continue" && kind != "noreturn" {
			return reject()
		}
		text := strings.TrimSpace(strings.ReplaceAll(strings.Join(chunks, "\n"), "\r", ""))
		res := tailCloneResult{ok: true, start: labelStart, text: text, kind: kind}
		cache[name] = res
		return res
	}
	// Collect all jumps and resolutions first so scope checks use one scan.
	type cloneSite struct {
		start, end int
		res        tailCloneResult
		inline     string
	}
	var sites []cloneSite
	var jump labelJump
	for jump.next(masked) {
		res := resolve(jump.name)
		if !res.ok {
			continue
		}
		// Wrapping in braces handles inline if/goto bodies, declarations and
		// compound statements safely. Multi-statement tails keep their own
		// lines so one cloned tail cannot create a huge single line.
		inline := tailFormatClone(res.text, tailSiteIndent(body, jump.start))
		sites = append(sites, cloneSite{start: jump.start, end: jump.end, res: res, inline: inline})
	}
	if len(sites) == 0 {
		return nil
	}
	ordered := append([]cloneSite(nil), sites...)
	sort.SliceStable(ordered, func(i, j int) bool {
		di := len(ordered[i].inline) - (ordered[i].end - ordered[i].start)
		dj := len(ordered[j].inline) - (ordered[j].end - ordered[j].start)
		return di < dj
	})
	var scopeByPos map[int]tailScope
	var queries []int
	for _, site := range sites {
		if site.res.kind != "break" && site.res.kind != "continue" {
			continue
		}
		queries = append(queries, site.start)
		name := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(masked[site.start:site.end]), "goto "), ";")
		if li, ok := labelLine[name]; ok {
			queries = append(queries, lines[li].start)
		}
	}
	if len(queries) > 0 {
		scopeByPos = tailCodeScopes(masked, queries)
	}
	var edits []textEdit
	used := 0
	for _, site := range ordered {
		diff := len(site.inline) - (site.end - site.start)
		if tailInlineCastCount(site.inline) >= tailCloneMaxInlineCasts {
			continue
		}
		if diff > 0 && used+diff > cloneBudget {
			continue
		}
		if site.res.kind == "break" || site.res.kind == "continue" {
			if scopeByPos == nil {
				continue
			}
			name := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(masked[site.start:site.end]), "goto "), ";")
			li, ok := labelLine[name]
			if !ok {
				continue
			}
			js := scopeByPos[site.start]
			ls := scopeByPos[lines[li].start]
			if site.res.kind == "break" && (js.breakable == 0 || js.breakable != ls.breakable) {
				continue
			}
			if site.res.kind == "continue" && (js.loop == 0 || js.loop != ls.loop) {
				continue
			}
		}
		edits = append(edits, textEdit{start: site.start, end: site.end, text: site.inline})
		if diff > 0 {
			used += diff
		}
	}
	sort.Slice(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	return edits
}
