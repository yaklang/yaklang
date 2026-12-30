package csource

import (
	"strings"
	"unsafe"
)

// readableTextInfo returns the code spans and literal-masked text for a
// rendered pass. Consecutive readable collectors run on the same immutable
// text; caching the scan avoids re-parsing the whole translation unit for each
// independent rewrite. An edit produces a new string and invalidates the
// cache on the next lookup.
func (e *ssaEmitter) readableTextInfo(text string) ([]codeSpan, string) {
	if e != nil && e.readableCacheValid && e.readableCacheText == text {
		return e.readableCacheSpans, e.readableCacheMasked
	}
	spans := codeSpans(text)
	var masked string
	if e != nil {
		idx := e.readableMaskNext & 1
		e.readableMaskNext++
		masked = maskRenderedCInto(text, spans, &e.readableMaskBuffers[idx])
		e.readableCacheText = text
		e.readableCacheSpans = spans
		e.readableCacheMasked = masked
		e.recycleReadableScopes()
		e.readableCacheReturns = nil
		e.readableCacheValid = true
	} else {
		masked = maskRenderedC(text, spans)
	}
	return spans, masked
}

func (e *ssaEmitter) invalidateReadableText() {
	if e == nil {
		return
	}
	e.readableCacheText = ""
	e.readableCacheSpans = nil
	e.readableCacheMasked = ""
	e.recycleReadableScopes()
	e.readableCacheReturns = nil
	e.readableCacheValid = false
}

func (e *ssaEmitter) recycleReadableScopes() {
	if e == nil {
		return
	}
	for i := range e.readableCacheScopes {
		if m := e.readableCacheScopes[i].decls; m != nil {
			e.readableDeclMapPool = append(e.readableDeclMapPool, m)
		}
	}
	e.readableCacheScopes = nil
	e.readableCacheScopesValid = false
}

// readableDeclScopes parses the generated function declarations once for the
// current rendered text so every readable collector shares the immutable view.
func (e *ssaEmitter) readableDeclScopes(text, masked string) []renderedDeclScope {
	if e != nil && e.readableCacheValid && e.readableCacheScopesValid && e.readableCacheText == text {
		return e.readableCacheScopes
	}
	var scopes []renderedDeclScope
	if e != nil {
		scopes = parseRenderedDeclScopesPool(text, masked, &e.readableDeclMapPool)
		e.readableCacheScopes = scopes
		e.readableCacheScopesValid = true
	} else {
		scopes = parseRenderedDeclScopes(text, masked)
	}
	return scopes
}

// readableFunctionReturns parses rendered function return types once for the
// current text and shares the map across readable collectors.
func (e *ssaEmitter) readableFunctionParamSignatures(text, masked string) map[string]readableFuncSignature {
	if e != nil && e.readableFrozenParamSigs != nil {
		return e.readableFrozenParamSigs
	}
	sigs := parseRenderedFunctionParamSignatures(text, masked)
	if e != nil {
		mergeReadableHeaderSigs(sigs, e.readableHeaderParamSigs)
	}
	return sigs
}

func (e *ssaEmitter) readableFunctionReturns(text, masked string) map[string]renderedDeclInfo {
	if e != nil && e.readableFrozenReturns != nil {
		return e.readableFrozenReturns
	}
	if e != nil && e.readableCacheValid && e.readableCacheText == text && e.readableCacheReturns != nil {
		return e.readableCacheReturns
	}
	returns := parseRenderedFunctionReturns(text, masked)
	if e != nil {
		mergeReadableHeaderReturns(returns, e.readableHeaderReturns)
	}
	if e != nil && e.readableCacheValid && e.readableCacheText == text {
		e.readableCacheReturns = returns
	}
	return returns
}

// readableEditTextMaskable reports whether inserted edit text contains only
// complete string literals and block comments. Line comments and unterminated
// literals could mask following code outside the edit, so those fall back to a
// full mask recompute.
func readableEditTextMaskable(src string) bool {
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				return false
			}
			i += end + 4
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			return false
		case c == '"' || c == '\'':
			quote := c
			i++
			closed := false
			for i < len(src) {
				if src[i] == '\\' {
					i += 2
					continue
				}
				if src[i] == quote {
					i++
					closed = true
					break
				}
				if src[i] == '\n' {
					break
				}
				i++
			}
			if !closed {
				return false
			}
		default:
			i++
		}
	}
	return true
}

// writeReadableMaskedEdit fills dst (same length as src) with the masked form
// used by maskRenderedCInto: code bytes stay, comment and literal bytes become
// spaces, and newlines stay newlines.
func writeReadableMaskedEdit(dst []byte, src string) {
	for i := range dst {
		dst[i] = ' '
	}
	prev := 0
	for i := 0; i < len(src); {
		c := src[i]
		end := -1
		switch {
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			if j := strings.Index(src[i+2:], "*/"); j >= 0 {
				end = i + j + 4
			}
		case c == '"' || c == '\'':
			quote := c
			j := i + 1
			for j < len(src) {
				if src[j] == '\\' {
					j += 2
					continue
				}
				if src[j] == quote {
					j++
					end = j
					break
				}
				if src[j] == '\n' {
					break
				}
				j++
			}
		}
		if end < 0 {
			i++
			continue
		}
		copy(dst[prev:i], src[prev:i])
		for k := i; k < end; k++ {
			if src[k] == '\n' {
				dst[k] = '\n'
			}
		}
		prev = end
		i = end
	}
	copy(dst[prev:], src[prev:])
}

// updateReadableMaskAfterEdits keeps the cached code mask and spans across an
// edit when every edit stays inside code and introduces no comment or quote
// delimiters. Otherwise it returns false so the caller recomputes them.
func (e *ssaEmitter) updateReadableMaskAfterEdits(oldText string, edits []textEdit, newText string) bool {
	if e == nil || !e.readableCacheValid || e.readableCacheText != oldText ||
		len(e.readableCacheMasked) != len(oldText) || len(edits) == 0 {
		return false
	}
	oldMasked := e.readableCacheMasked
	spans := e.readableCacheSpans
	for _, edit := range edits {
		if edit.start < 0 || edit.end > len(oldText) || edit.start > edit.end {
			return false
		}
		if !readableEditTextMaskable(edit.text) {
			return false
		}
	}
	si, sj := 0, 0
	multiSpan := false
	for _, edit := range edits {
		for si < len(spans) && spans[si].end < edit.start {
			si++
		}
		if si >= len(spans) || edit.start < spans[si].start {
			return false
		}
		if sj < si {
			sj = si
		}
		for sj < len(spans) && spans[sj].end < edit.end {
			sj++
		}
		if sj >= len(spans) || edit.end < spans[sj].start {
			return false
		}
		if si != sj {
			multiSpan = true
		}
	}
	if !multiSpan {
		// Apply edits to spans in place; edits are normalized and sorted.
		delta := 0
		editIdx := 0
		for k := range spans {
			span := &spans[k]
			s, end := span.start, span.end
			for editIdx < len(edits) {
				ed := edits[editIdx]
				if ed.end < s || (ed.end == s && ed.start < ed.end) {
					delta += len(ed.text) - (ed.end - ed.start)
					editIdx++
					continue
				}
				break
			}
			newStart := s + delta
			for editIdx < len(edits) {
				ed := edits[editIdx]
				if ed.start < end || (ed.start == end && ed.end == end) {
					delta += len(ed.text) - (ed.end - ed.start)
					editIdx++
					continue
				}
				break
			}
			newEnd := end + delta
			if newStart >= newEnd {
				return false
			}
			span.start, span.end = newStart, newEnd
		}
		if editIdx != len(edits) {
			return false
		}
	}
	idx := e.readableMaskNext & 1
	e.readableMaskNext++
	if cap(e.readableMaskBuffers[idx]) < len(newText) {
		e.readableMaskBuffers[idx] = make([]byte, len(newText)+len(newText)/8+64<<10)
	}
	buf := e.readableMaskBuffers[idx][:len(newText)]
	off, prev := 0, 0
	for _, edit := range edits {
		n := copy(buf[off:], oldMasked[prev:edit.start])
		off += n
		writeReadableMaskedEdit(buf[off:off+len(edit.text)], edit.text)
		off += len(edit.text)
		prev = edit.end
	}
	off += copy(buf[off:], oldMasked[prev:])
	if off != len(newText) {
		return false
	}
	e.readableMaskBuffers[idx] = buf
	e.readableCacheText = newText
	e.readableCacheMasked = unsafe.String(unsafe.SliceData(buf), len(buf))
	if multiSpan {
		spans = codeSpans(newText)
	}
	e.readableCacheSpans = spans
	// Declaration maps may pick up entries from rewrites anywhere in a function
	// body, so rebuild the scopes on the next lookup and only retain the maps
	// themselves for reuse.
	e.recycleReadableScopes()
	e.readableCacheReturns = nil
	e.readableCacheValid = true
	return true
}
