package csource

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unsafe"
)

type codeSpan struct {
	start int
	end   int
}

// codeSpans returns the slices of text outside comments and string/char
// literals. Rewrites must never touch data emitted inside a literal.
func codeSpans(text string) []codeSpan {
	var spans []codeSpan
	start := 0
	for i := 0; i < len(text); {
		j := strings.IndexAny(text[i:], "/\"'")
		if j < 0 {
			break
		}
		i += j
		switch {
		case text[i] == '/' && i+1 < len(text) && text[i+1] == '/':
			if i > start {
				spans = append(spans, codeSpan{start, i})
			}
			nl := strings.IndexByte(text[i:], '\n')
			if nl < 0 {
				return spans
			}
			i += nl + 1
			start = i
		case text[i] == '/' && i+1 < len(text) && text[i+1] == '*':
			if i > start {
				spans = append(spans, codeSpan{start, i})
			}
			end := strings.Index(text[i+2:], "*/")
			if end < 0 {
				return spans
			}
			i += end + 4
			start = i
		case text[i] == '"' || text[i] == '\'':
			if i > start {
				spans = append(spans, codeSpan{start, i})
			}
			quote := text[i]
			i++
			for i < len(text) {
				if text[i] == '\\' {
					i += 2
					continue
				}
				if text[i] == quote {
					i++
					break
				}
				if text[i] == '\n' {
					break
				}
				i++
			}
			start = i
		default:
			i++
		}
	}
	if start < len(text) {
		spans = append(spans, codeSpan{start, len(text)})
	}
	return spans
}
func (s codeSpan) slice(text string) string { return text[s.start:s.end] }

func applySimplifyEdits(text string, ranges []sourceRange, edits []textEdit) (string, []sourceRange) {
	edits = normalizeSimplifyEdits(text, edits)
	if len(edits) == 0 {
		return text, ranges
	}
	updated := applyTextEdits(text, edits)
	remapSourceRanges(ranges, edits)
	return updated, ranges
}

func normalizeSimplifyEdits(text string, edits []textEdit) []textEdit {
	if len(edits) == 0 {
		return nil
	}
	sort.SliceStable(edits, func(i, j int) bool {
		if edits[i].start != edits[j].start {
			return edits[i].start < edits[j].start
		}
		return edits[i].end > edits[j].end
	})
	kept := edits[:0]
	for _, e := range edits {
		if e.start < 0 || e.end > len(text) || e.start > e.end {
			continue
		}
		if len(kept) > 0 {
			prev := kept[len(kept)-1]
			if e.start < prev.end {
				continue
			}
		}
		kept = append(kept, e)
	}
	return kept
}

// applySimplifyEditsInto rebuilds the text into a reusable byte buffer. The
// returned string aliases *dst and stays valid until the buffer is written
// again, so callers alternate between two buffers while the previous text is
// still visible to collectors.
func applySimplifyEditsInto(text string, ranges []sourceRange, edits []textEdit, dst *[]byte) (string, []sourceRange) {
	edits = normalizeSimplifyEdits(text, edits)
	if len(edits) == 0 {
		return text, ranges
	}
	newLen := len(text)
	for _, edit := range edits {
		newLen += len(edit.text) - (edit.end - edit.start)
	}
	if newLen < 0 {
		return text, ranges
	}
	if cap(*dst) < newLen {
		*dst = make([]byte, 0, newLen)
	}
	buf := (*dst)[:0]
	previous := 0
	for _, edit := range edits {
		buf = append(buf, text[previous:edit.start]...)
		buf = append(buf, edit.text...)
		previous = edit.end
	}
	buf = append(buf, text[previous:]...)
	*dst = buf
	updated := unsafe.String(unsafe.SliceData(buf), len(buf))
	remapSourceRanges(ranges, edits)
	return updated, ranges
}

func collectLiteralEdits(text string, spans []codeSpan, old, repl string, check func(int) bool) []textEdit {
	var edits []textEdit
	for _, span := range spans {
		part := span.slice(text)
		for off := 0; ; {
			idx := strings.Index(part[off:], old)
			if idx < 0 {
				break
			}
			start := span.start + off + idx
			end := start + len(old)
			if check == nil || check(start) {
				edits = append(edits, textEdit{start: start, end: end, text: repl})
			}
			off += idx + len(old)
		}
	}
	return edits
}

// compactCastTypeToken removes spaces from a short type token. Any token
// containing expression syntax is rejected before allocation so scanning all
// parentheses in a large function body does not copy arbitrary expressions.
func compactCastTypeToken(raw string) string {
	var buf [64]byte
	n := 0
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c == ' ' || c == '\t' {
			continue
		}
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '*') {
			return ""
		}
		if n >= len(buf) {
			return ""
		}
		buf[n] = c
		n++
	}
	if n == 0 {
		return ""
	}
	return string(buf[:n])
}

// simpleCastClose returns the closing parenthesis when the token after open
// is a short type spelling. Expressions reached while scanning every call or
// grouping parenthesis fail before a full matchingParen walk.
func simpleCastClose(masked string, open, limit int) int {
	if limit > len(masked) {
		limit = len(masked)
	}
	if open < 0 || open >= limit || masked[open] != '(' {
		return -1
	}
	i := open + 1
	n := 0
	saw := false
	for i < limit && n < 128 {
		c := masked[i]
		if c == ')' {
			if !saw {
				return -1
			}
			return i
		}
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '*' || c == '_' ||
			(c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
				saw = true
			}
			i++
			n++
			continue
		}
		return -1
	}
	return -1
}

// matchingParen returns the closing index of the opening parenthesis at open.
func matchingParenMasked(masked string, open int) int {
	if open < 0 || open >= len(masked) || masked[open] != '(' {
		return -1
	}
	depth := 0
	for i := open; i < len(masked); i++ {
		switch masked[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func matchingParen(text string, open int) int {
	if open < 0 || open >= len(text) || text[open] != '(' {
		return -1
	}
	depth := 0
	for i := open; i < len(text); i++ {
		c := text[i]
		if c == '/' && i+1 < len(text) && text[i+1] == '/' {
			i += 2
			for i < len(text) && text[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < len(text) && text[i+1] == '*' {
			i += 2
			for i+1 < len(text) && !(text[i] == '*' && text[i+1] == '/') {
				i++
			}
			if i+1 < len(text) {
				i++
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote := c
			i++
			for i < len(text) {
				if text[i] == '\\' {
					i += 2
					continue
				}
				if text[i] == quote {
					break
				}
				i++
			}
			continue
		}
		switch c {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// collectNestedCastEdits rewrites castTarget((innerTarget)(operand)) to
// newTarget(operand) for every top-level match in a code span.
func collectNestedCastEdits(text string, spans []codeSpan, castTarget, innerTarget, newTarget string) []textEdit {
	var edits []textEdit
	for _, span := range spans {
		part := span.slice(text)
		for off := 0; ; {
			idx := strings.Index(part[off:], castTarget+"(")
			if idx < 0 {
				break
			}
			pos := off + idx
			open := pos + len(castTarget)
			closeOuter := matchingParen(part, open)
			if closeOuter < 0 {
				off = pos + len(castTarget)
				continue
			}
			innerStart := open + 1
			if !strings.HasPrefix(part[innerStart:], innerTarget+"(") {
				off = pos + len(castTarget)
				continue
			}
			innerOpen := innerStart + len(innerTarget)
			closeInner := matchingParen(part, innerOpen)
			if closeInner < 0 || closeInner+1 != closeOuter {
				off = pos + len(castTarget)
				continue
			}
			repl := newTarget + part[innerOpen:closeInner+1]
			edits = append(edits, textEdit{
				start: span.start + pos,
				end:   span.start + closeOuter + 1,
				text:  repl,
			})
			off = closeOuter + 1
		}
	}
	return edits
}

// stagingCastPattern matches the byte-staging load form emitted for
// overlapping or unaligned memory accesses.
var stagingCastPattern = regexp.MustCompile(`\{ ([^\n;{}]+?) (__reify_lv[i]?) = [^;\n]*; memcpy\((?:\((?:const )?void \*\))?&__reify_lv[i]?, [^\n]*?; [A-Za-z0-9_]+ = \(([^()\n]+)\)\((__reify_lv[i]?)\); \}`)

func compactTypeName(name string) string {
	name = strings.TrimSpace(name)
	name = strings.ReplaceAll(name, " ", "")
	name = strings.ReplaceAll(name, "\t", "")
	return name
}

var integerTypeNames = map[string]bool{
	"char": true, "signed char": true, "unsigned char": true,
	"short": true, "unsigned short": true, "int": true, "unsigned int": true,
	"unsigned": true, "long": true, "unsigned long": true,
	"long long": true, "unsigned long long": true, "bool": true,
	"uint8_t": true, "uint16_t": true, "uint32_t": true, "uint64_t": true,
	"int8_t": true, "int16_t": true, "int32_t": true, "int64_t": true,
	"uintptr_t": true, "intptr_t": true, "size_t": true, "ssize_t": true,
}

func integerTypeName(name string) bool {
	name = strings.TrimSpace(name)
	name = strings.ReplaceAll(name, "\t", " ")
	for strings.Contains(name, "  ") {
		name = strings.ReplaceAll(name, "  ", " ")
	}
	return integerTypeNames[name]
}

// removableStagingCast checks the temporary declaration against the cast
// around its use. Same types need no cast; an integer temporary assigned to an
// integer target converts implicitly with identical modular semantics.
func removableStagingCast(decl, cast string) bool {
	if compactTypeName(decl) == compactTypeName(cast) {
		return true
	}
	if strings.Contains(decl, "*") || strings.Contains(cast, "*") {
		return false
	}
	return integerTypeName(decl) && integerTypeName(cast)
}

func spanContains(spans []codeSpan, start, end int) bool {
	if len(spans) == 0 || start < 0 || end > spans[len(spans)-1].end {
		return false
	}
	idx := sort.Search(len(spans), func(i int) bool { return spans[i].start > start })
	if idx == 0 {
		return false
	}
	span := spans[idx-1]
	return start >= span.start && end <= span.end
}

func collectStagingCastEdits(text string, spans []codeSpan) []textEdit {
	var edits []textEdit
	for _, loc := range stagingCastPattern.FindAllStringSubmatchIndex(text, -1) {
		if !spanContains(spans, loc[0], loc[1]) {
			continue
		}
		decl := text[loc[2]:loc[3]]
		cast := text[loc[6]:loc[7]]
		if !removableStagingCast(decl, cast) {
			continue
		}
		start := loc[6] - 1
		end := loc[7] + 1
		if start < 0 || end > len(text) || text[start] != '(' || text[end-1] != ')' {
			continue
		}
		edits = append(edits, textEdit{start: start, end: end})
	}
	return edits
}

// precedingCast reports the parenthesized type cast immediately enclosing an
// operand start, skipping operand parentheses between the cast and the token.
func precedingCast(text string, pos int) (string, bool) {
	i := pos - 1
	for i >= 0 && (text[i] == ' ' || text[i] == '\t' || text[i] == '\n' || text[i] == '(') {
		i--
	}
	if i < 0 || text[i] != ')' {
		return "", false
	}
	end := i
	depth := 0
	for ; i >= 0; i-- {
		if text[i] == ')' {
			depth++
		} else if text[i] == '(' {
			depth--
			if depth == 0 {
				return strings.TrimSpace(text[i+1 : end]), true
			}
		}
	}
	return "", false
}

func pointerOrWideIntegerCast(cast string) bool {
	if strings.Contains(cast, "*") {
		return true
	}
	switch compactTypeName(cast) {
	case "uint64_t", "int64_t", "uintptr_t", "intptr_t":
		return true
	}
	return false
}

// collectDataPointerCastEdits removes the uintptr_t bridge around a data
// array address on a 64-bit target when it is the operand of a pointer cast.
// The array decays to uint8_t *, so direct pointer conversion is valid and
// byte arithmetic keeps the same offset.
func collectDataPointerCastEdits(text string, spans []codeSpan) []textEdit {
	const cast = "(uintptr_t)"
	const operand = "(__reify_data_"
	var edits []textEdit
	for _, span := range spans {
		part := span.slice(text)
		for off := 0; ; {
			idx := strings.Index(part[off:], cast+operand)
			if idx < 0 {
				break
			}
			start := span.start + off + idx
			if castType, ok := precedingCast(text, start); ok && pointerOrWideIntegerCast(castType) {
				edits = append(edits, textEdit{start: start, end: start + len(cast)})
			}
			off += idx + len(cast)
		}
	}
	return edits
}

// simplifyRenderedC strips cast syntax that C already supplies implicitly, or
// whose intermediate type is identical to the target on a 64-bit pointer
// target. It leaves every 32-bit pointer bridge intact.
func maskRenderedC(text string, spans []codeSpan) string {
	return maskRenderedCInto(text, spans, nil)
}

func maskRenderedCInto(text string, spans []codeSpan, dst *[]byte) string {
	var masked []byte
	if dst != nil {
		if cap(*dst) < len(text) {
			*dst = make([]byte, len(text))
		}
		masked = (*dst)[:len(text)]
		*dst = masked
	} else {
		masked = make([]byte, len(text))
	}
	const spaces = "                                                                "
	for off := 0; off < len(masked); {
		off += copy(masked[off:], spaces)
	}
	for _, span := range spans {
		copy(masked[span.start:span.end], text[span.start:span.end])
	}
	for pos := 0; pos < len(text); {
		idx := strings.IndexByte(text[pos:], '\n')
		if idx < 0 {
			break
		}
		masked[pos+idx] = '\n'
		pos += idx + 1
	}
	return unsafe.String(unsafe.SliceData(masked), len(masked))
}

func simplifyRenderedC(text string, ranges []sourceRange, pointerBits int) (string, []sourceRange) {
	return simplifyRenderedCWithReadable(text, ranges, pointerBits, true)
}

func simplifyRenderedCWithReadable(text string, ranges []sourceRange, pointerBits int, readable bool) (string, []sourceRange) {
	for pass := 0; pass < 4; pass++ {
		next, nextRanges := simplifyRenderedCPass(text, ranges, pointerBits, readable)
		if next == text {
			return text, ranges
		}
		text, ranges = next, nextRanges
	}
	return text, ranges
}

func simplifyRenderedCPass(text string, ranges []sourceRange, pointerBits int, readable bool) (string, []sourceRange) {
	spans := codeSpans(text)
	if len(spans) == 0 {
		return text, ranges
	}
	masked := maskRenderedC(text, spans)
	return applySimplifyEdits(text, ranges, collectSimplifyEdits(text, spans, masked, pointerBits, readable))
}

func collectReadableCoreSimplifyEdits(e *ssaEmitter, text string) []textEdit {
	spans, masked := e.readableTextInfo(text)
	if len(spans) == 0 {
		return nil
	}
	bits := 64
	if e != nil && e.p != nil {
		bits = e.p.bits
	}
	return collectSimplifyEdits(text, spans, masked, bits, true)
}

func collectSimplifyEdits(text string, spans []codeSpan, masked string, pointerBits int, readable bool) []textEdit {
	// memcpy/memmove parameters already convert any object pointer to void *.
	memCall := func(pos int) bool {
		lineStart := strings.LastIndexByte(text[:pos], '\n') + 1
		line := text[lineStart:pos]
		return strings.Contains(line, "memcpy(") || strings.Contains(line, "memmove(") || strings.Contains(line, "memset(")
	}
	var slots [7][]textEdit
	var wg sync.WaitGroup
	run := func(slot int, collect func() []textEdit) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots[slot] = collect()
		}()
	}
	run(0, func() []textEdit {
		var out []textEdit
		for _, pattern := range []string{"(const void *)&", "(void *)&"} {
			out = append(out, collectLiteralEdits(text, spans, pattern, "&", memCall)...)
		}
		return out
	})
	run(1, func() []textEdit { return collectStagingCastEdits(text, spans) })
	if pointerBits == 64 {
		run(2, func() []textEdit {
			var out []textEdit
			out = append(out, collectLiteralEdits(text, spans, "(uint64_t)(uintptr_t)", "(uint64_t)", nil)...)
			out = append(out, collectDataPointerCastEdits(text, spans)...)
			out = append(out, collectNestedCastEdits(text, spans, "(uint64_t)", "(uintptr_t)", "(uint64_t)")...)
			return out
		})
	}
	run(3, func() []textEdit {
		return collectNestedCastEdits(text, spans, "(uintptr_t)", "(uintptr_t)", "(uintptr_t)")
	})
	run(4, func() []textEdit { return collectDeclCastEdits(text, masked, spans, pointerBits, readable) })
	run(5, func() []textEdit { return collectSimpleCastEdits(text, masked, spans, pointerBits) })
	run(6, func() []textEdit { return collectByteAssignCastEdits(text, masked, spans) })
	wg.Wait()
	var edits []textEdit
	for i := range slots {
		edits = append(edits, slots[i]...)
	}
	return edits
}

var frameByteAssignPattern = regexp.MustCompile(`frame\[-?[0-9]+\]\s*=\s*`)

// collectByteAssignCastEdits drops an explicit integer cast around the whole
// right-hand side of a uint8_t frame byte store. Assignment to the byte
// element performs the same modulo-256 conversion implicitly.
func collectByteAssignCastEdits(text, masked string, spans []codeSpan) []textEdit {
	var edits []textEdit
	for _, loc := range frameByteAssignPattern.FindAllStringIndex(masked, -1) {
		pos := cSkipSpaces(masked, loc[1], len(masked))
		if pos >= len(masked) || masked[pos] != '(' {
			continue
		}
		close := matchingParenMasked(masked, pos)
		if close <= pos || close >= len(masked) {
			continue
		}
		token := strings.TrimSpace(masked[pos+1 : close])
		target, ok := parseCastTypeToken(token)
		if !ok {
			continue
		}
		if !integerCastTarget(target) || cFloatDecl(target) {
			continue
		}
		op := cSkipSpaces(masked, close+1, len(masked))
		if op >= len(masked) || masked[op] != '(' {
			continue
		}
		opClose := matchingParenMasked(masked, op)
		if opClose <= op || opClose >= len(masked) {
			continue
		}
		after := cSkipSpaces(masked, opClose+1, len(masked))
		if after >= len(masked) || masked[after] != ';' {
			continue
		}
		if !spanContains(spans, pos, opClose+1) {
			continue
		}
		edits = append(edits, textEdit{start: pos, end: close + 1})
	}
	return edits
}

// cTypeDecls maps an identifier inside one rendered C function to its
// whitespace-free declared type ("void*", "uint64_t", ...). Conflicting
// declarations are marked invalid so a cast is never erased on a guess.
type cTypeDecls map[string]string

func appendCompactCType(dst []byte, text string) []byte {
	i := 0
	for i < len(text) {
		for i < len(text) && (text[i] == ' ' || text[i] == '\t' || text[i] == '\n' || text[i] == '\r' || text[i] == '\v' || text[i] == '\f') {
			i++
		}
		if i >= len(text) {
			break
		}
		start := i
		for i < len(text) && text[i] != ' ' && text[i] != '\t' && text[i] != '\n' && text[i] != '\r' && text[i] != '\v' && text[i] != '\f' {
			i++
		}
		field := text[start:i]
		switch field {
		case "const", "volatile", "restrict", "__restrict", "__restrict__":
			continue
		}
		dst = append(dst, field...)
	}
	return dst
}

func compactCType(text string) string {
	var stack [64]byte
	buf := appendCompactCType(stack[:0], text)
	return string(buf)
}

func castTypeCompactOK(compact []byte) bool {
	base := compact
	for len(base) > 0 && base[len(base)-1] == '*' {
		base = base[:len(base)-1]
	}
	if len(base) == 0 {
		return false
	}
	for _, c := range base {
		if !(c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return false
		}
	}
	if len(base) != len(compact) {
		return true
	}
	if cTypeBuiltin[string(base)] {
		return true
	}
	baseText := string(base)
	return strings.HasSuffix(baseText, "_t") || strings.HasPrefix(baseText, "struct") ||
		strings.HasPrefix(baseText, "union") || strings.HasPrefix(baseText, "enum") ||
		strings.HasPrefix(baseText, "__reify_")
}

// parseCastTypeToken validates a C cast type token and returns its whitespace-
// and qualifier-normalized form. Tokens that are already compact are returned
// as a substring without allocating on the hot cast-scanning paths.
func parseCastTypeToken(token string) (string, bool) {
	token = strings.TrimSpace(token)
	if token == "" {
		return "", false
	}
	simple := true
	for i := 0; i < len(token); i++ {
		c := token[i]
		switch {
		case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '*':
			continue
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\v' || c == '\f':
			simple = false
			continue
		default:
			return "", false
		}
	}
	if simple {
		if !castTypeCompactOK([]byte(token)) {
			return "", false
		}
		return token, true
	}
	var stack [64]byte
	buf := appendCompactCType(stack[:0], token)
	if len(buf) > len(stack) {
		compact := compactCType(token)
		if !castTypeCompactOK([]byte(compact)) {
			return "", false
		}
		return compact, true
	}
	if !castTypeCompactOK(buf) {
		return "", false
	}
	return string(buf), true
}

var cTypeBuiltin = map[string]bool{
	"void": true, "char": true, "short": true, "int": true, "long": true,
	"float": true, "double": true, "bool": true, "_Bool": true,
	"unsigned": true, "signed": true, "uint8_t": true, "uint16_t": true,
	"uint32_t": true, "uint64_t": true, "int8_t": true, "int16_t": true,
	"int32_t": true, "int64_t": true, "uintptr_t": true, "intptr_t": true,
	"size_t": true, "ssize_t": true, "uint": true, "ulong": true,
}

func cCastTypeToken(token string) bool {
	_, ok := parseCastTypeToken(token)
	return ok
}

func wide64CType(norm string) bool {
	if strings.Contains(norm, "*") {
		return true
	}
	switch norm {
	case "uint64_t", "int64_t", "uintptr_t", "intptr_t", "size_t", "ssize_t", "uint64", "int64":
		return true
	}
	return false
}

func integerCastTarget(norm string) bool {
	if strings.Contains(norm, "*") {
		return false
	}
	if strings.HasPrefix(norm, "__reify_v128") || strings.HasPrefix(norm, "struct") || strings.HasPrefix(norm, "union") {
		return false
	}
	if cTypeBuiltin[norm] {
		return norm != "void" && norm != "float" && norm != "double"
	}
	return strings.HasSuffix(norm, "_t")
}

func cIntegerBits(norm string) int {
	switch strings.TrimSpace(norm) {
	case "bool", "_Bool", "char", "signed char", "unsigned char", "int8_t", "uint8_t":
		return 8
	case "short", "unsigned short", "int16_t", "uint16_t":
		return 16
	case "int", "unsigned", "unsigned int", "int32_t", "uint32_t":
		return 32
	case "long long", "unsigned long long", "int64_t", "uint64_t", "intptr_t", "uintptr_t", "size_t", "ssize_t", "int64", "uint64":
		return 64
	}
	return 0
}

func cFloatDecl(norm string) bool {
	if strings.Contains(norm, "*") {
		return false
	}
	if norm == "float" || norm == "double" || norm == "longdouble" || strings.HasPrefix(norm, "__fp") {
		return true
	}
	return false
}

// cCastOperandIntegral conservatively checks that dropping an integer cast
// around an integer cast of operand cannot cross a floating-point conversion
// or a function call whose result type is unknown.
func cCastOperandIntegral(masked string, pos, end int, decls cTypeDecls) bool {
	pos = cSkipSpaces(masked, pos, end)
	if pos >= end {
		return false
	}
	if masked[pos] == '(' {
		close := matchingParenMasked(masked, pos)
		if close > pos && close < end {
			token := strings.TrimSpace(masked[pos+1 : close])
			if norm, ok := parseCastTypeToken(token); ok {
				if cFloatDecl(norm) {
					return false
				}
				if integerCastTarget(norm) {
					return true
				}
				if strings.HasPrefix(norm, "__reify_v128") || strings.Contains(norm, "struct") || strings.Contains(norm, "union") {
					return false
				}
			}
		}
	}
	limit := min(end, pos+1024)
	depth := 0
	for i := pos; i < limit; i++ {
		ch := masked[i]
		if ch == '(' {
			depth++
			continue
		}
		if ch == ')' {
			if depth == 0 {
				break
			}
			depth--
			continue
		}
		if ch == ';' || ch == '{' || ch == '}' || (ch == ',' && depth == 0) {
			break
		}
		if ch == '_' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' {
			start := i
			for i+1 < limit && (masked[i+1] == '_' || masked[i+1] >= 'a' && masked[i+1] <= 'z' || masked[i+1] >= 'A' && masked[i+1] <= 'Z' || masked[i+1] >= '0' && masked[i+1] <= '9') {
				i++
			}
			name := masked[start : i+1]
			if t, ok := decls[name]; ok {
				if cFloatDecl(t) {
					return false
				}
			} else if name == "float" || name == "double" {
				return false
			}
			if name != "sizeof" {
				j := cSkipSpaces(masked, i+1, limit)
				if j < limit && masked[j] == '(' && !cTypeBuiltin[name] {
					return false
				}
			}
		}
	}
	return true
}

func scalarCType(norm string) bool {
	if norm == "" {
		return false
	}
	base := strings.TrimRight(norm, "*")
	if strings.Contains(norm, "*") {
		return true
	}
	return cTypeBuiltin[base] || strings.HasSuffix(base, "_t") || strings.HasPrefix(norm, "struct") || strings.HasPrefix(norm, "recovered_")
}

func declareCName(decls cTypeDecls, invalid map[string]bool, name, typ string) {
	if name == "" || invalid[name] {
		return
	}
	norm := compactCType(typ)
	if norm == "" {
		return
	}
	if existing, ok := decls[name]; ok && existing != norm {
		delete(decls, name)
		invalid[name] = true
		return
	}
	decls[name] = norm
}

func cDeclTypePart(part string) (string, string, bool) {
	part = strings.TrimSpace(part)
	if part == "" {
		return "", "", false
	}
	if idx := strings.Index(part, "="); idx >= 0 {
		part = strings.TrimSpace(part[:idx])
	}
	if idx := strings.Index(part, "["); idx >= 0 {
		part = strings.TrimSpace(part[:idx])
	}
	if part == "" || strings.ContainsAny(part, "()[]{}") {
		return "", "", false
	}
	// Last identifier is the declarator name; everything before it is type.
	end := len(part)
	for end > 0 && (part[end-1] == ' ' || part[end-1] == '\t') {
		end--
	}
	start := end
	for start > 0 {
		ch := part[start-1]
		if ch == '_' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' {
			start--
			continue
		}
		break
	}
	if start == end {
		return "", "", false
	}
	name := part[start:end]
	prefix := strings.TrimSpace(part[:start])
	if prefix == "" || strings.ContainsAny(name, "()[]{}") {
		return "", "", false
	}
	for index, r := range name {
		if index == 0 && !(r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return "", "", false
		}
	}
	return prefix, name, true
}

func splitTopLevelCommas(text string) []string {
	var out []string
	start, paren, bracket, brace := 0, 0, 0, 0
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '(':
			paren++
		case ')':
			if paren > 0 {
				paren--
			}
		case '[':
			bracket++
		case ']':
			if bracket > 0 {
				bracket--
			}
		case '{':
			brace++
		case '}':
			if brace > 0 {
				brace--
			}
		case ',':
			if paren == 0 && bracket == 0 && brace == 0 {
				out = append(out, text[start:i])
				start = i + 1
			}
		}
	}
	out = append(out, text[start:])
	return out
}

func parseCParams(params string, decls cTypeDecls, invalid map[string]bool) {
	params = strings.TrimSpace(params)
	if params == "" || params == "void" {
		return
	}
	for _, part := range splitTopLevelCommas(params) {
		typ, name, ok := cDeclTypePart(part)
		if !ok {
			continue
		}
		if strings.HasSuffix(strings.TrimSpace(part), "...") || !cCastTypeToken(typ) {
			continue
		}
		declareCName(decls, invalid, name, typ)
	}
}

func parseCStatement(segment string, decls cTypeDecls, invalid map[string]bool) {
	trimmed := strings.TrimSpace(segment)
	if trimmed == "" {
		return
	}
	for _, keyword := range []string{"if", "else", "for", "while", "switch", "do", "return", "goto", "case", "default", "break", "continue", "typedef", "extern"} {
		if !strings.HasPrefix(trimmed, keyword) {
			continue
		}
		if len(trimmed) == len(keyword) {
			return
		}
		n := trimmed[len(keyword)]
		if !(n == '_' || n >= 'a' && n <= 'z' || n >= 'A' && n <= 'Z' || n >= '0' && n <= '9') {
			return
		}
	}
	parts := splitTopLevelCommas(trimmed)
	if len(parts) == 0 {
		return
	}
	firstPrefix, firstName, ok := cDeclTypePart(parts[0])
	if !ok || !cCastTypeToken(firstPrefix) {
		return
	}
	base := strings.TrimRight(compactCType(firstPrefix), "*")
	if base == "" || !cCastTypeToken(base) {
		return
	}
	stars := strings.Count(compactCType(firstPrefix), "*")
	declareCName(decls, invalid, firstName, base+strings.Repeat("*", stars))
	for _, part := range parts[1:] {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if idx := strings.IndexAny(part, "=["); idx >= 0 {
			part = strings.TrimSpace(part[:idx])
		}
		if strings.ContainsAny(part, "(){}") {
			continue
		}
		stars := strings.Count(part, "*")
		name := strings.Trim(part, "* ")
		if name == "" || strings.ContainsAny(name, "* ") {
			continue
		}
		declareCName(decls, invalid, name, base+strings.Repeat("*", stars))
	}
}

func buildCFunctionDecls(masked string, bodyStart, bodyEnd int, signature string) cTypeDecls {
	decls := make(cTypeDecls)
	invalid := make(map[string]bool)
	if open := strings.IndexByte(signature, '('); open >= 0 {
		if close := strings.LastIndexByte(signature, ')'); close > open {
			parseCParams(signature[open+1:close], decls, invalid)
		}
	}
	stmtStart := bodyStart
	paren, bracket := 0, 0
	process := func(end int) {
		if end > stmtStart {
			parseCStatement(masked[stmtStart:end], decls, invalid)
		}
		stmtStart = end + 1
	}
	brace := 0
	for i := bodyStart; i < bodyEnd; i++ {
		switch masked[i] {
		case '(':
			paren++
		case ')':
			if paren > 0 {
				paren--
			}
		case '[':
			bracket++
		case ']':
			if bracket > 0 {
				bracket--
			}
		case ';':
			if paren == 0 && bracket == 0 && brace == 0 {
				process(i)
			}
		case '{':
			if paren == 0 && bracket == 0 {
				if brace == 0 && cBlockOpener(masked[stmtStart:i]) {
					stmtStart = i + 1
				} else {
					brace++
				}
			}
		case '}':
			if paren == 0 && bracket == 0 {
				if brace > 0 {
					brace--
				} else {
					stmtStart = i + 1
				}
			}
		}
	}
	return decls
}

func cBlockOpener(segment string) bool {
	trimmed := strings.TrimSpace(segment)
	if trimmed == "" {
		return true
	}
	for _, keyword := range []string{"if", "else", "for", "while", "switch", "do", "case", "default", "typedef", "struct", "union", "enum"} {
		if !strings.HasPrefix(trimmed, keyword) {
			continue
		}
		if len(trimmed) == len(keyword) {
			if keyword == "struct" || keyword == "union" || keyword == "enum" {
				return false
			}
			return true
		}
		ch := trimmed[len(keyword)]
		if ch == '_' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' {
			continue
		}
		if keyword == "struct" || keyword == "union" || keyword == "enum" {
			return false
		}
		return true
	}
	return false
}

var cIntLiteralPattern = regexp.MustCompile(`^([0-9]+|0[xX][0-9a-fA-F]+)([uUlL]*)$`)
var staticCFunctionPattern = regexp.MustCompile(`(?m)^static [^{};\n]*\([^{};\n]*\)\s*\{`)

// staticCFunctionSpans is the allocation-light equivalent of
// staticCFunctionPattern.FindAllStringIndex.
func staticCFunctionSpans(masked string) [][2]int {
	var spans [][2]int
	pos := 0
	for pos < len(masked) {
		idx := strings.Index(masked[pos:], "static ")
		if idx < 0 {
			break
		}
		start := pos + idx
		if start > 0 && masked[start-1] != '\n' {
			pos = start + 1
			continue
		}
		i := start + len("static ")
		for i < len(masked) && masked[i] != '(' && masked[i] != '\n' &&
			masked[i] != '{' && masked[i] != '}' && masked[i] != ';' {
			i++
		}
		if i >= len(masked) || masked[i] != '(' {
			pos = start + 1
			continue
		}
		j := i + 1
		for j < len(masked) && masked[j] != ')' && masked[j] != '\n' &&
			masked[j] != '{' && masked[j] != '}' && masked[j] != ';' {
			j++
		}
		if j >= len(masked) || masked[j] != ')' {
			pos = start + 1
			continue
		}
		k := j + 1
		for k < len(masked) {
			switch masked[k] {
			case ' ', '\t', '\n', '\r', '\v', '\f':
				k++
				continue
			}
			break
		}
		if k < len(masked) && masked[k] == '{' {
			spans = append(spans, [2]int{start, k + 1})
			pos = k + 1
			continue
		}
		pos = start + 1
	}
	return spans
}

func cSkipSpaces(text string, pos, end int) int {
	for pos < end {
		switch text[pos] {
		case ' ', '\t', '\n', '\r':
			pos++
		default:
			return pos
		}
	}
	return pos
}

func cLiteralIsZero(s string) bool {
	for _, r := range s {
		if r != '0' && r != 'x' && r != 'X' {
			return false
		}
	}
	return s != ""
}

func cLiteralWide64Suffix(suffix string) bool {
	return strings.Count(strings.ToLower(suffix), "l") >= 2
}

func cLiteralFitsInt32(body string) bool {
	if strings.HasPrefix(body, "0x") || strings.HasPrefix(body, "0X") {
		if len(body) > 10 {
			return false
		}
		v, err := strconv.ParseUint(body[2:], 16, 64)
		return err == nil && v <= 1<<31-1
	}
	v, err := strconv.ParseUint(body, 10, 64)
	return err == nil && v <= 1<<31-1
}

func cCastLiteralRemoveable(target string, lit []int, text string) bool {
	start, end := lit[0], lit[1]
	m := cIntLiteralPattern.FindStringSubmatchIndex(text[start:end])
	if m == nil {
		return false
	}
	// Submatch indices are relative to text[start:end].
	body := text[start+m[2] : start+m[3]]
	suffix := text[start+m[4] : start+m[5]]
	lowerTarget := target
	if strings.HasPrefix(lowerTarget, "const") {
		lowerTarget = strings.TrimSpace(strings.TrimPrefix(lowerTarget, "const"))
	}
	switch lowerTarget {
	case "uint64_t", "uintptr_t", "uint64", "size_t":
		return cLiteralWide64Suffix(suffix) && strings.ContainsAny(suffix, "uU")
	case "uint32_t", "uint32":
		return suffix == "u" || suffix == "U"
	case "int32_t", "int32":
		return suffix == "" && cLiteralFitsInt32(body)
	}
	return false
}

// collectSimpleCastEdits removes a cast when the operand is already an
// expression of the same cast type, or an integer literal whose C type is
// already identical to the target.
func collectSimpleCastEdits(text, masked string, spans []codeSpan, pointerBits int) []textEdit {
	if pointerBits != 64 {
		return nil
	}
	var edits []textEdit
	for _, span := range spans {
		for i := span.start; i < span.end; i++ {
			if masked[i] != '(' {
				continue
			}
			close := simpleCastClose(masked, i, span.end)
			if close <= i || close >= span.end {
				continue
			}
			token := strings.TrimSpace(masked[i+1 : close])
			target, ok := parseCastTypeToken(token)
			if !ok {
				continue
			}
			pos := cSkipSpaces(masked, close+1, span.end)
			if pos >= span.end {
				continue
			}
			// Duplicate cast: (T)(T)(x) or (T)((T)(x)).
			if masked[pos] == '(' {
				operandClose := matchingParenMasked(masked, pos)
				if operandClose > pos && operandClose < span.end {
					inner := cSkipSpaces(masked, pos+1, operandClose)
					if inner < operandClose && masked[inner] == '(' {
						innerClose := matchingParenMasked(masked, inner)
						if innerClose > inner && innerClose < operandClose &&
							compactCType(masked[inner+1:innerClose]) == target {
							after := cSkipSpaces(masked, innerClose+1, operandClose)
							if after < operandClose {
								covered := false
								if masked[after] == '(' {
									opOperandClose := matchingParenMasked(masked, after)
									if opOperandClose == operandClose-1 {
										covered = true
									}
								} else {
									// Identifier/literal operand filling the group.
									j := after
									for j < operandClose {
										ch := masked[j]
										if ch == '_' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' {
											j++
											continue
										}
										break
									}
									if cSkipSpaces(masked, j, operandClose) == operandClose {
										covered = true
									}
								}
								if covered {
									edits = append(edits, textEdit{start: i, end: close + 1})
									continue
								}
							}
						}
					}
				}
			}
			// Direct duplicate: (T)(T)(x) where the operand itself opens a cast.
			if masked[pos] == '(' {
				innerClose := matchingParenMasked(masked, pos)
				if innerClose > pos && innerClose < span.end && compactCType(masked[pos+1:innerClose]) == target {
					edits = append(edits, textEdit{start: i, end: close + 1})
					continue
				}
			}
			// Integer literal with the same C type as the cast target.
			litStart, litEnd := -1, -1
			if masked[pos] == '(' {
				litClose := matchingParenMasked(masked, pos)
				if litClose > pos && litClose < span.end {
					litStart = cSkipSpaces(masked, pos+1, litClose)
					litEnd = litClose - 1
					for litEnd >= litStart && (masked[litEnd] == ' ' || masked[litEnd] == '\t') {
						litEnd--
					}
					litEnd++
					if cCastLiteralRemoveable(target, []int{litStart, litEnd}, masked) {
						edits = append(edits, textEdit{start: i, end: close + 1})
						continue
					}
				}
			} else if masked[pos] >= '0' && masked[pos] <= '9' {
				j := pos
				for j < span.end && (masked[j] == 'x' || masked[j] == 'X' || masked[j] == 'u' || masked[j] == 'U' || masked[j] == 'l' || masked[j] == 'L' || masked[j] >= '0' && masked[j] <= '9' || masked[j] >= 'a' && masked[j] <= 'f' || masked[j] >= 'A' && masked[j] <= 'F') {
					j++
				}
				if cCastLiteralRemoveable(target, []int{pos, j}, masked) {
					edits = append(edits, textEdit{start: i, end: close + 1})
					continue
				}
			}
		}
	}
	return edits
}

// collectDeclCastEdits erases casts whose target equals the operand's declared
// type and removes an intermediate 64-bit bridge around an operand already
// known to be 64-bit or integer. It only rewrites identifiers inside rendered
// function bodies on a 64-bit target.
func collectDeclCastEdits(text, masked string, spans []codeSpan, pointerBits int, readable bool) []textEdit {
	if pointerBits != 64 {
		return nil
	}
	var edits []textEdit
	// Locate rendered function definitions and their balanced bodies.
	for _, loc := range staticCFunctionSpans(masked) {
		lineStart := loc[0]
		braceOpen := loc[1] - 1
		braceClose := matchingBrace(masked, braceOpen)
		if braceClose < 0 {
			continue
		}
		decls := buildCFunctionDecls(masked, braceOpen+1, braceClose, masked[lineStart:braceOpen])
		if len(decls) == 0 {
			continue
		}
		volatilePointers := map[string]bool{}
		if strings.Contains(masked[braceOpen+1:braceClose], "volatile void *") {
			for pos := braceOpen + 1; pos < braceClose; {
				rel := strings.Index(masked[pos:braceClose], "volatile void *")
				if rel < 0 {
					break
				}
				p := pos + rel + len("volatile void *")
				for p < braceClose && (masked[p] == ' ' || masked[p] == '\t') {
					p++
				}
				nameStart := p
				for p < braceClose && isIdentByte(masked[p]) {
					p++
				}
				if p > nameStart {
					volatilePointers[masked[nameStart:p]] = true
				}
				pos = p
			}
		}
		processBody := func(start, end int) {
			for i := start; i < end; i++ {
				if masked[i] != '(' {
					continue
				}
				if i > 0 && isIdentByte(masked[i-1]) {
					continue
				}
				if !maskedCastTypeStart(masked, i+1, end) {
					continue
				}
				close := simpleCastClose(masked, i, end)
				if close <= i || close >= end {
					continue
				}
				token := strings.TrimSpace(masked[i+1 : close])
				target, ok := parseCastTypeToken(token)
				if !ok {
					continue
				}
				pos := close + 1
				for pos < end && (masked[pos] == ' ' || masked[pos] == '\t' || masked[pos] == '\n' || masked[pos] == '\r') {
					pos++
				}
				if pos >= end {
					continue
				}
				// Drop this cast when its operand is an identifier of the same
				// declared type, with optional grouping parentheses.
				operand := pos
				parenClose := -1
				if masked[operand] == '(' {
					parenClose = matchingParenMasked(masked, operand)
					if parenClose > operand && parenClose < end {
						inner := strings.TrimSpace(masked[operand+1 : parenClose])
						if identCName(inner) != "" {
							if decls[inner] == target {
								edits = append(edits, textEdit{start: i, end: close + 1})
								continue
							}
						}
					}
				} else {
					rest := masked[operand:min(end, operand+128)]
					identLen := 0
					for identLen < len(rest) {
						ch := rest[identLen]
						if ch == '_' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || identLen > 0 && ch >= '0' && ch <= '9' {
							identLen++
							continue
						}
						break
					}
					ident := rest[:identLen]
					if decls[ident] == target {
						edits = append(edits, textEdit{start: i, end: close + 1})
						continue
					}
				}
				// Chain: (outer)(bridge)(operand), possibly with grouping parens.
				innerPos := pos
				innerClose := -1
				innerTarget := ""
				operandEnd := end
				if masked[innerPos] == '(' {
					if c := matchingParenMasked(masked, innerPos); c > innerPos && c < end {
						tok := strings.TrimSpace(masked[innerPos+1 : c])
						if norm, ok := parseCastTypeToken(tok); ok {
							innerClose = c
							innerTarget = norm
						} else {
							// (outer)((inner)(operand)) groups the whole operand.
							cand := cSkipSpaces(masked, innerPos+1, c)
							if cand < c && masked[cand] == '(' {
								if cc := matchingParenMasked(masked, cand); cc > cand && cc < c {
									tok2 := strings.TrimSpace(masked[cand+1 : cc])
									if norm, ok := parseCastTypeToken(tok2); ok {
										innerPos, innerClose, innerTarget = cand, cc, norm
										operandEnd = c
									}
								}
							}
						}
					}
				}
				if innerClose < 0 || innerTarget == "" {
					continue
				}
				if innerTarget == target {
					edits = append(edits, textEdit{start: i, end: close + 1})
					continue
				}
				next := innerClose + 1
				for next < end && (masked[next] == ' ' || masked[next] == '\t' || masked[next] == '\n' || masked[next] == '\r') {
					next++
				}
				innerOperandEnd, operandOK := readableCastOperandEnd(masked, next)
				if operandOK && innerOperandEnd <= next {
					continue
				}
				if readable {
					if !operandOK {
						continue
					}
					if operandEnd < end && innerOperandEnd != operandEnd {
						continue
					}
					// Unparenthesized chains leave operandEnd at the function end.
					// Keep the bridge unless it is a pointer-to-pointer cast of a
					// volatile pointer variable (the bridge is then a redundant
					// round-trip through uintptr_t).
					if operandEnd == end {
						if strings.Count(target, "*") < 2 {
							continue
						}
						operandName := ""
						if next < end && masked[next] == '(' {
							if c := matchingParenMasked(masked, next); c > next && c < end {
								operandName = strings.TrimSpace(masked[next+1 : c])
							}
						} else {
							j := next
							for j < end && isIdentByte(masked[j]) {
								j++
							}
							operandName = masked[next:j]
						}
						if !volatilePointers[operandName] {
							continue
						}
					}
				}
				if integerCastTarget(target) && integerCastTarget(innerTarget) {
					outerBits := cIntegerBits(target)
					innerBits := cIntegerBits(innerTarget)
					if outerBits > 0 && innerBits >= outerBits && cCastOperandIntegral(masked, next, operandEnd, decls) {
						edits = append(edits, textEdit{start: innerPos, end: innerClose + 1})
						continue
					}
				}
				if !wide64CType(innerTarget) {
					continue
				}
				if next >= operandEnd {
					continue
				}
				// An integer target keeps the explicit outer cast, so dropping
				// an inner 64-bit cast cannot hide an implicit pointer/integer
				// conversion. Low bits of the result are the same on a 64-bit
				// target for every integer or pointer operand.
				if integerCastTarget(target) {
					edits = append(edits, textEdit{start: innerPos, end: innerClose + 1})
					continue
				}
				// A pointer cast around a zero or 64-bit-suffixed literal keeps its
				// meaning when the uintptr_t bridge is dropped.
				if strings.Contains(target, "*") {
					litStart, litEnd := next, next
					if masked[next] == '(' {
						litClose := matchingParenMasked(masked, next)
						if litClose > next && litClose < end {
							litStart = cSkipSpaces(masked, next+1, litClose)
							litEnd = litClose - 1
							for litEnd >= litStart && (masked[litEnd] == ' ' || masked[litEnd] == '\t') {
								litEnd--
							}
							litEnd++
						}
					} else {
						j := next
						for j < end && (masked[j] == 'x' || masked[j] == 'X' || masked[j] == 'u' || masked[j] == 'U' || masked[j] == 'l' || masked[j] == 'L' || masked[j] >= '0' && masked[j] <= '9' || masked[j] >= 'a' && masked[j] <= 'f' || masked[j] >= 'A' && masked[j] <= 'F') {
							j++
						}
						litEnd = j
					}
					if litEnd > litStart {
						literal := strings.TrimSpace(masked[litStart:litEnd])
						if m := cIntLiteralPattern.FindStringSubmatch(literal); m != nil {
							if cLiteralIsZero(m[1]) || cLiteralWide64Suffix(m[2]) {
								edits = append(edits, textEdit{start: innerPos, end: innerClose + 1})
								continue
							}
						}
					}
				}
				// Peel one level of grouping parentheses around a simple name.
				groupClose := -1
				if next < end && masked[next] == '(' {
					groupClose = matchingParenMasked(masked, next)
					if groupClose > next && groupClose < end {
						inner := strings.TrimSpace(masked[next+1 : groupClose])
						if identCName(inner) == "" {
							continue
						}
						next++
					}
				}
				rest := masked[next:min(end, next+128)]
				identLen := 0
				for identLen < len(rest) {
					ch := rest[identLen]
					if ch == '_' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || identLen > 0 && ch >= '0' && ch <= '9' {
						identLen++
						continue
					}
					break
				}
				if identLen == 0 {
					continue
				}
				ident := rest[:identLen]
				declType := decls[ident]
				if declType == "" || !scalarCType(declType) {
					continue
				}
				// Removing the bridge is safe when the operand's declared type
				// is wide enough for the outer pointer or integer conversion.
				outerWide := wide64CType(target)
				operandPtr := strings.Contains(declType, "*")
				if operandPtr {
					if outerWide || strings.Contains(target, "*") {
						edits = append(edits, textEdit{start: innerPos, end: innerClose + 1})
					}
				} else if !strings.Contains(target, "*") {
					edits = append(edits, textEdit{start: innerPos, end: innerClose + 1})
				} else if wide64CType(declType) {
					edits = append(edits, textEdit{start: innerPos, end: innerClose + 1})
				}
			}
		}
		if readable {
			edits = append(edits, collectIdentityUnsigned64CastEdits(text, masked, spans, decls, pointerBits, braceOpen+1, braceClose)...)
		}
		processBody(braceOpen+1, braceClose)
	}
	return edits
}

// unsigned64CType reports unsigned 64-bit C integer spellings whose values
// and arithmetic are interchangeable on a 64-bit target.
func unsigned64CType(norm string) bool {
	if strings.Contains(norm, "*") {
		return false
	}
	switch norm {
	case "uint64_t", "uintptr_t", "size_t", "uint64", "ulong":
		return true
	}
	return false
}

// unsigned64Expression conservatively proves that an integer expression is
// evaluated at unsigned 64-bit width and has no pointer, call, comparison or
// branch operator that depends on a narrower type.
func unsigned64Expression(masked string, start, end int, decls cTypeDecls) bool {
	saw64 := false
	for i := start; i < end; {
		ch := masked[i]
		switch {
		case ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == '(' || ch == ')':
			i++
		case ch >= '0' && ch <= '9':
			j := i
			for j < end && (masked[j] >= '0' && masked[j] <= '9' || masked[j] >= 'a' && masked[j] <= 'f' || masked[j] >= 'A' && masked[j] <= 'F' || masked[j] == 'x' || masked[j] == 'X' || masked[j] == 'u' || masked[j] == 'U' || masked[j] == 'l' || masked[j] == 'L') {
				j++
			}
			tok := masked[i:j]
			if strings.Contains(tok, ".") {
				return false
			}
			// A hex digit sequence is fine; a decimal exponent marker e/E
			// would be a floating literal.
			if cIntLiteralPattern.FindStringSubmatch(tok) == nil {
				return false
			}
			if strings.ContainsAny(tok, "lL") {
				saw64 = true
			}
			i = j
		case ch == '_' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z':
			j := i
			for j < end && (masked[j] == '_' || masked[j] >= 'a' && masked[j] <= 'z' || masked[j] >= 'A' && masked[j] <= 'Z' || masked[j] >= '0' && masked[j] <= '9') {
				j++
			}
			name := masked[i:j]
			if cTypeBuiltin[name] || emptyCTypeAlias(name) {
				return false
			}
			declType, ok := decls[name]
			if !ok || !unsigned64CType(declType) {
				return false
			}
			saw64 = true
			i = j
			if j < end && (masked[j] == ' ' || masked[j] == '\t') {
				k := cSkipSpaces(masked, j, end)
				if k < end && masked[k] == '(' {
					return false
				}
			}
		case ch == '+' || ch == '-' || ch == '*' || ch == '/' || ch == '%' || ch == '&' || ch == '|' || ch == '^' || ch == '~':
			if i+1 < end && masked[i+1] == '=' {
				return false
			}
			i++
		case ch == '<' || ch == '>':
			if i+1 < end && masked[i+1] == ch {
				i += 2
			} else {
				return false
			}
		default:
			return false
		}
	}
	return saw64
}

func emptyCTypeAlias(name string) bool {
	switch name {
	case "const", "volatile", "restrict", "sizeof", "return", "if", "else", "while", "for":
		return true
	}
	return false
}

// collectIdentityUnsigned64CastEdits removes casts to uintptr_t/uint64_t when
// their operand is already an unsigned 64-bit integer expression. It never
// touches pointer expressions or narrower signed values.
func collectIdentityUnsigned64CastEdits(text, masked string, spans []codeSpan, decls cTypeDecls, pointerBits, start, end int) []textEdit {
	_ = text
	if pointerBits != 64 || len(decls) == 0 {
		return nil
	}
	var edits []textEdit
	for i := start; i < end; i++ {
		if masked[i] != '(' {
			continue
		}
		close := simpleCastClose(masked, i, end)
		if close <= i+1 || close >= end {
			continue
		}
		token := strings.TrimSpace(masked[i+1 : close])
		target, ok := parseCastTypeToken(token)
		if !ok {
			continue
		}
		if target != "uintptr_t" && target != "uint64_t" {
			continue
		}
		pos := close + 1
		for pos < end && (masked[pos] == ' ' || masked[pos] == '\t' || masked[pos] == '\n' || masked[pos] == '\r') {
			pos++
		}
		if pos >= end {
			continue
		}
		opEnd := pos
		if masked[pos] == '(' {
			pc := matchingParenMasked(masked, pos)
			if pc <= pos || pc >= end {
				continue
			}
			opEnd = pc + 1
		} else {
			for opEnd < end && (masked[opEnd] == '_' || masked[opEnd] >= 'a' && masked[opEnd] <= 'z' || masked[opEnd] >= 'A' && masked[opEnd] <= 'Z' || opEnd > pos && masked[opEnd] >= '0' && masked[opEnd] <= '9') {
				opEnd++
			}
		}
		if opEnd <= pos {
			continue
		}
		if !unsigned64Expression(masked, pos, opEnd, decls) {
			continue
		}
		if !spanContains(spans, i, close+1) {
			continue
		}
		edits = append(edits, textEdit{start: i, end: close + 1})
		i = close
	}
	return edits
}

func matchingBrace(text string, open int) int {
	if open < 0 || open >= len(text) || text[open] != '{' {
		return -1
	}
	depth := 0
	for i := open; i < len(text); i++ {
		switch text[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func identCName(text string) string {
	if text == "" {
		return ""
	}
	for i := 0; i < len(text); i++ {
		ch := text[i]
		if ch == '_' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || i > 0 && ch >= '0' && ch <= '9' {
			continue
		}
		return ""
	}
	first := text[0]
	if !(first == '_' || first >= 'a' && first <= 'z' || first >= 'A' && first <= 'Z') {
		return ""
	}
	return text
}
