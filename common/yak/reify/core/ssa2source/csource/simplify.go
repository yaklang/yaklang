package csource

import (
	"regexp"
	"sort"
	"strings"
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
	if len(edits) == 0 {
		return text, ranges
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
	edits = kept
	if len(edits) == 0 {
		return text, ranges
	}
	updated := applyTextEdits(text, edits)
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

// matchingParen returns the closing index of the opening parenthesis at open.
func matchingParen(text string, open int) int {
	if open < 0 || open >= len(text) || text[open] != '(' {
		return -1
	}
	depth := 0
	for i := open; i < len(text); i++ {
		switch text[i] {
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
var stagingCastPattern = regexp.MustCompile(`\{ ([^\n;{}]+?) (__reify_lv[i]?) = [^;\n]*; memcpy\(&__reify_lv[i]?, [^\n]*?; [A-Za-z0-9_]+ = \(([^()\n]+)\)\((__reify_lv[i]?)\); \}`)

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
	for _, span := range spans {
		if start >= span.start && end <= span.end {
			return true
		}
		if span.start > start {
			break
		}
	}
	return false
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
func simplifyRenderedC(text string, ranges []sourceRange, pointerBits int) (string, []sourceRange) {
	// memcpy/memmove parameters already convert any object pointer to void *.
	memCall := func(pos int) bool {
		lineStart := strings.LastIndexByte(text[:pos], '\n') + 1
		line := text[lineStart:pos]
		return strings.Contains(line, "memcpy(") || strings.Contains(line, "memmove(") || strings.Contains(line, "memset(")
	}
	for _, pattern := range []string{"(const void *)&", "(void *)&"} {
		spans := codeSpans(text)
		edits := collectLiteralEdits(text, spans, pattern, "&", memCall)
		text, ranges = applySimplifyEdits(text, ranges, edits)
	}
	{
		spans := codeSpans(text)
		edits := collectStagingCastEdits(text, spans)
		text, ranges = applySimplifyEdits(text, ranges, edits)
	}
	if pointerBits == 64 {
		// On LP64/LLP64, uintptr_t and uint64_t are both 64-bit. Converting
		// through uintptr_t before uint64_t is the same as a direct cast.
		spans := codeSpans(text)
		edits := collectLiteralEdits(text, spans, "(uint64_t)(uintptr_t)", "(uint64_t)", nil)
		text, ranges = applySimplifyEdits(text, ranges, edits)
		spans = codeSpans(text)
		edits = collectDataPointerCastEdits(text, spans)
		text, ranges = applySimplifyEdits(text, ranges, edits)

		// (uint64_t)((uintptr_t)(x)) -> (uint64_t)(x): uintptr_t is an
		// identity step before the same-width uint64_t conversion.
		spans = codeSpans(text)
		edits = collectNestedCastEdits(text, spans, "(uint64_t)", "(uintptr_t)", "(uint64_t)")
		text, ranges = applySimplifyEdits(text, ranges, edits)
	}
	// Redundant repeated uintptr_t casts appear on both pointer widths.
	spans := codeSpans(text)
	edits := collectNestedCastEdits(text, spans, "(uintptr_t)", "(uintptr_t)", "(uintptr_t)")
	text, ranges = applySimplifyEdits(text, ranges, edits)
	return text, ranges
}
