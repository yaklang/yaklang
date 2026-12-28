package csource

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
func (e *ssaEmitter) readableFunctionReturns(text, masked string) map[string]renderedDeclInfo {
	if e != nil && e.readableCacheValid && e.readableCacheText == text && e.readableCacheReturns != nil {
		return e.readableCacheReturns
	}
	returns := parseRenderedFunctionReturns(text, masked)
	if e != nil && e.readableCacheValid && e.readableCacheText == text {
		e.readableCacheReturns = returns
	}
	return returns
}
