package preprocess

import (
	"strings"
	"unicode/utf8"
)

// ExpandStandalone handles translation units parsed directly from a string.
// No files are read. Unresolved conditions are left intact just as in
// MaskInactiveLines. A project preprocessor has already removed its defines.
func ExpandStandalone(src string, defines map[string]string) (string, SourceMap, error) {
	return ExpandStandaloneWithMacros(src, defines, nil)
}

// ExpandStandaloneWithMacros behaves like ExpandStandalone after installing
// predefined function-like/object-like macro definitions (for example
// Foundation's NS_ENUM). The definitions are not emitted into the source or
// its source map.
func ExpandStandaloneWithMacros(src string, defines map[string]string, predefined []string) (string, SourceMap, error) {
	// Remove splices before recognizing comments, identifiers or macro
	// invocations. A split identifier can itself be a macro name.
	logical, splices := spliceSource(src)
	expanded, edits, err := expandLogicalSourceWithPredefined(logical, defines, predefined)
	if err != nil {
		return "", nil, err
	}
	return expanded, splices.withExpansions(edits), nil
}

func expandLogicalSource(src string, defines map[string]string) (string, SourceMap, error) {
	return expandLogicalSourceWithPredefined(src, defines, nil)
}

func expandLogicalSourceWithPredefined(src string, defines map[string]string, predefined []string) (string, SourceMap, error) {
	if len(predefined) == 0 && (!strings.Contains(src, "#") || (!strings.Contains(src, "define") && !strings.Contains(src, "ifndef"))) {
		return MaskInactiveLines(src, defines), nil, nil
	}
	x := &sourceExpansion{src: src}
	x.original.line = 1
	x.expanded.line = 1
	ok, err := walkSourceLinesWithPredefined(src, defines, predefined, nil, x.mask, x)
	if err != nil {
		return "", nil, err
	}
	if !ok || x.last == 0 {
		return StripPragmaOperator(src), nil, nil
	}
	x.out.WriteString(src[x.last:])
	return StripPragmaOperator(x.out.String()), x.mapping, nil
}

type sourceExpansion struct {
	src                string
	last               int
	out                strings.Builder
	original, expanded sourcePoint
	mapping            SourceMap
	start, end         int
	initial            macroScanState
}

func (x *sourceExpansion) mask(start, end int) {
	var b strings.Builder
	for _, r := range x.src[start:end] {
		if r == '\n' || r == '\r' {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	x.replace(start, end, b.String(), false)
}

// Buffer adjacent active source up to a directive. A macro call or argument
// may cross line boundaries, and must see only definitions in scope here.
func (x *sourceExpansion) active(start, end int, state macroScanState) {
	if x.end == x.start {
		x.start = start
		x.initial = state
	}
	x.end = end
}

func (x *sourceExpansion) flush(env *macroEnv) error {
	start, end := x.start, x.end
	x.start, x.end = 0, 0
	raw := x.src[start:end]
	if !env.lineMayNeedExpand(raw) {
		return nil
	}
	tokens := tokenizeMacroSourceWithState(raw, &x.initial)
	type replacement struct{ lo, hi, left, right int }
	var edits []replacement
	env.replaced = func(lo, hi, left, right int) { edits = append(edits, replacement{lo, hi, left, right}) }
	expanded := env.expandInto(nil, tokens, 0)
	env.replaced = nil
	if env.err != nil {
		return env.err
	}
	// The scanner consumes line splices and normalizes CRLF tokens. Track
	// these as bytes until committing an edit, then count runes for ANTLR.
	i, pos := 0, start
	advance := func(limit int) int {
		for i < limit {
			if next := skipBackslashNewline(x.src, pos); next != pos {
				pos = next
				continue
			}
			if tokens[i].kind == macroTokNewline && strings.HasPrefix(x.src[pos:], "\r\n") {
				pos++
			}
			pos += len(tokens[i].text)
			i++
		}
		return pos
	}
	for _, e := range edits {
		lo := advance(e.lo)
		for next := skipBackslashNewline(x.src, lo); next != lo; next = skipBackslashNewline(x.src, lo) {
			lo = next
		}
		hi := advance(e.hi)
		// Keep neighboring preprocessing tokens distinct even if replacement
		// removes the only separator (e.g. minus followed by a negative value).
		text := " " + tokensToString(expanded[e.left:e.right]) + " "
		x.replace(lo, hi, text, true)
	}
	return nil
}

type sourcePoint struct{ offset, line, col int }

func (p *sourcePoint) advance(text string) {
	p.offset += utf8.RuneCountInString(text)
	if i := strings.LastIndexByte(text, '\n'); i >= 0 {
		p.line += strings.Count(text, "\n")
		p.col = utf8.RuneCountInString(text[i+1:])
	} else {
		p.col += utf8.RuneCountInString(text)
	}
}

func (x *sourceExpansion) replace(lo, hi int, text string, record bool) {
	prefix := x.src[x.last:lo]
	x.out.WriteString(prefix)
	x.out.WriteString(text)
	x.original.advance(prefix)
	x.expanded.advance(prefix)
	span := sourceSpan{start: x.original, from: x.expanded}
	x.original.advance(x.src[lo:hi])
	x.expanded.advance(text)
	if record {
		span.end = x.original
		span.to = x.expanded
		x.mapping = append(x.mapping, span)
	}
	x.last = hi
}
