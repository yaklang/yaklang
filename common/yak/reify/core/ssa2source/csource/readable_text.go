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
	masked := maskRenderedC(text, spans)
	if e != nil {
		e.readableCacheText = text
		e.readableCacheSpans = spans
		e.readableCacheMasked = masked
		e.readableCacheScopes = nil
		e.readableCacheScopesValid = false
		e.readableCacheValid = true
	}
	return spans, masked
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
