package csource

import "unsafe"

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
		e.readableCacheScopes = nil
		e.readableCacheReturns = nil
		e.readableCacheScopesValid = false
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
	e.readableCacheScopes = nil
	e.readableCacheReturns = nil
	e.readableCacheScopesValid = false
	e.readableCacheValid = false
}

// readableDeclScopes parses the generated function declarations once for the
// current rendered text so every readable collector shares the immutable view.
func (e *ssaEmitter) readableDeclScopes(text, masked string) []renderedDeclScope {
	if e != nil && e.readableCacheValid && e.readableCacheScopesValid && e.readableCacheText == text {
		return e.readableCacheScopes
	}
	scopes := parseRenderedDeclScopes(text, masked)
	if e != nil {
		e.readableCacheScopes = scopes
		e.readableCacheScopesValid = true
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
		for i := 0; i < len(edit.text); i++ {
			switch edit.text[i] {
			case '"', '\'', '\\', '/':
				return false
			}
		}
	}
	spanIdx := 0
	for _, edit := range edits {
		for spanIdx < len(spans) && spans[spanIdx].end < edit.start {
			spanIdx++
		}
		if spanIdx >= len(spans) || edit.start < spans[spanIdx].start || edit.end > spans[spanIdx].end {
			return false
		}
	}
	// Apply edits to spans in place; edits are normalized and sorted.
	delta := 0
	editIdx := 0
	for si := range spans {
		span := &spans[si]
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
		off += copy(buf[off:], edit.text)
		prev = edit.end
	}
	off += copy(buf[off:], oldMasked[prev:])
	if off != len(newText) {
		return false
	}
	e.readableMaskBuffers[idx] = buf
	e.readableCacheText = newText
	e.readableCacheMasked = unsafe.String(unsafe.SliceData(buf), len(buf))
	e.readableCacheSpans = spans
	e.readableCacheScopes = nil
	e.readableCacheReturns = nil
	e.readableCacheScopesValid = false
	e.readableCacheValid = true
	return true
}
