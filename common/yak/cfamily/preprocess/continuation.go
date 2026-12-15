package preprocess

import "strings"

// skipBackslashNewline consumes a backslash line continuation at src[i].
func skipBackslashNewline(src string, i int) int {
	if i >= len(src) || src[i] != '\\' {
		return i
	}
	k := i + 1
	for k < len(src) && (src[k] == ' ' || src[k] == '\t') {
		k++
	}
	if k < len(src) && src[k] == '\r' {
		if k+1 < len(src) && src[k+1] == '\n' {
			return k + 2
		}
		return k + 1
	}
	if k < len(src) && src[k] == '\n' {
		return k + 1
	}
	return i
}

func collapsePreprocessorContinuations(src string) string {
	var b strings.Builder
	b.Grow(len(src))
	i := 0
	for i < len(src) {
		next := skipBackslashNewline(src, i)
		if next != i {
			i = next
			continue
		}
		b.WriteByte(src[i])
		i++
	}
	return b.String()
}

// spliceSource records physical line breaks as zero-width edits. Preserve
// continuations inside C++ raw strings, including delimited multiline ones.
func spliceSource(src string) (string, SourceMap) {
	i := strings.IndexByte(src, '\\')
	if i < 0 {
		return src, nil
	}
	x := sourceExpansion{src: src, original: sourcePoint{line: 1}, expanded: sourcePoint{line: 1}}
	raw := strings.Contains(src, `R"`)
	var state macroScanState
	scanned := 0
	for i < len(src) {
		if next := skipBackslashNewline(src, i); next != i {
			if raw {
				advanceMacroScanState(src[scanned:i], &state)
				scanned = next
			}
			if state.rawEnd == "" {
				x.replace(i, next, "", true)
			}
			i = next
		} else {
			i++
		}
		delta := strings.IndexByte(src[i:], '\\')
		if delta < 0 {
			break
		}
		i += delta
	}
	if x.last == 0 {
		return src, nil
	}
	x.out.WriteString(src[x.last:])
	return x.out.String(), x.mapping
}

// Translate a point in an unchanged part of the source following an edit.
// A column delta applies only until the next newline.
func (p sourcePoint) shifted(from, to sourcePoint) sourcePoint {
	if p.line == from.line {
		p.col += to.col - from.col
	}
	p.offset += to.offset - from.offset
	p.line += to.line - from.line
	return p
}

// Merge the two ordered edit lists in logical source coordinates. A
// continuation within a macro call belongs to the call's original span.
func (splices SourceMap) withExpansions(edits SourceMap) SourceMap {
	if len(splices) == 0 {
		return edits
	}
	if len(edits) == 0 {
		return splices
	}
	out := make(SourceMap, 0, len(edits)+len(splices))
	var splice, edit sourceSpan
	for len(splices) > 0 || len(edits) > 0 {
		if len(edits) == 0 || len(splices) > 0 && splices[0].from.offset <= edits[0].start.offset {
			splice, splices = splices[0], splices[1:]
			p := splice.from.shifted(edit.end, edit.to)
			out = append(out, sourceSpan{start: splice.start, end: splice.end, from: p, to: p})
			continue
		}
		edit, edits = edits[0], edits[1:]
		mapped := edit
		mapped.start = edit.start.shifted(splice.to, splice.end)
		for len(splices) > 0 && splices[0].from.offset < edit.end.offset {
			splice, splices = splices[0], splices[1:]
		}
		mapped.end = edit.end.shifted(splice.to, splice.end)
		out = append(out, mapped)
	}
	return out
}
