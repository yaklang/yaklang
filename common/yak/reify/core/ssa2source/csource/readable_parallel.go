package csource

import (
	"bytes"
	"runtime"
	"strings"
	"sync"
)

// applyReadableGroups runs the readable rewrite pipeline over bodyText. When
// the caller does not need a source map and the body is large, independent
// top-level function blocks are processed in parallel with per-worker caches.
// The concatenated result preserves the original function order.
func (e *ssaEmitter) applyReadableGroups(bodyText string, groups []readableEditGroup) string {
	if e.readableParallelEligible(bodyText) {
		if out, ok := e.runReadableGroupsParallel(bodyText, groups); ok {
			return out
		}
	}
	return e.runReadableEditGroups(bodyText, groups)
}

func (e *ssaEmitter) readableParallelEligible(text string) bool {
	return e != nil && e.readableC && e.skipSourceMap && len(e.sourceRanges) == 0 &&
		len(text) >= 256<<10 && runtime.GOMAXPROCS(0) > 1
}

// partitionReadableChunks splits text after complete top-level brace blocks
// and groups adjacent blocks into roughly equal byte chunks. It returns nil
// when the masked braces are unbalanced or no split is possible.
func partitionReadableChunks(text, masked string, target int) []string {
	if target < 2 || len(masked) != len(text) {
		return nil
	}
	var bounds []int
	depth := 0
	for lineStart := 0; lineStart < len(text); {
		nl := strings.IndexByte(text[lineStart:], '\n')
		lineEnd, next := len(text), len(text)
		if nl >= 0 {
			lineEnd = lineStart + nl
			next = lineEnd + 1
		}
		before := depth
		lineMasked := masked[lineStart:lineEnd]
		for i := 0; i < len(lineMasked); i++ {
			switch lineMasked[i] {
			case '{':
				depth++
			case '}':
				depth--
				if depth < 0 {
					return nil
				}
			}
		}
		if depth == 0 && before > 0 && strings.IndexByte(lineMasked, '}') >= 0 {
			bounds = append(bounds, next)
		}
		lineStart = next
	}
	if depth != 0 || len(bounds) == 0 {
		return nil
	}
	if bounds[len(bounds)-1] != len(text) && len(text)-bounds[len(bounds)-1] > 0 {
		bounds = append(bounds, len(text))
	}
	if len(bounds) < 2 {
		return nil
	}
	total := len(text)
	targetBytes := total / target
	if targetBytes < 1 {
		targetBytes = 1
	}
	chunks := make([]string, 0, target)
	start := 0
	for _, end := range bounds {
		if end >= total {
			end = total
		}
		if end > start && (end-start >= targetBytes || end == total && len(chunks) > 0) {
			chunks = append(chunks, text[start:end])
			start = end
		}
	}
	if start < len(text) {
		if len(chunks) > 0 && len(chunks) < target {
			chunks[len(chunks)-1] += text[start:]
		} else {
			chunks = append(chunks, text[start:])
		}
	}
	if len(chunks) < 2 {
		return nil
	}
	return chunks
}

func cloneEmitterForReadable(e *ssaEmitter, returns map[string]renderedDeclInfo) *ssaEmitter {
	w := *e
	w.sourceRanges = nil
	w.diags = nil
	w.lineNotes = nil
	w.out = bytes.Buffer{}
	w.readableCacheText = ""
	w.readableCacheSpans = nil
	w.readableCacheMasked = ""
	w.readableCacheScopes = nil
	w.readableDeclMapPool = nil
	w.readableCacheReturns = nil
	w.readableCacheScopesValid = false
	w.readableCacheValid = false
	w.readableMaskBuffers = [2][]byte{}
	w.readableMaskNext = 0
	w.cleanupLineBuf = nil
	w.compactLineBuf = nil
	w.deferReadableStructHelpers = false
	w.readableStructHelperOffset = 0
	w.readableFrozenReturns = returns
	w.readableNoInnerParallel = true
	if len(e.readableStructPtrMacros) > 0 {
		w.readableStructPtrMacros = make(map[string]string, len(e.readableStructPtrMacros))
		for k, v := range e.readableStructPtrMacros {
			w.readableStructPtrMacros[k] = v
		}
	} else {
		w.readableStructPtrMacros = nil
	}
	return &w
}

func (e *ssaEmitter) runReadableGroupsParallel(bodyText string, groups []readableEditGroup) (string, bool) {
	spans, masked := e.readableTextInfo(bodyText)
	_ = spans
	if len(masked) != len(bodyText) {
		return "", false
	}
	workers := runtime.GOMAXPROCS(0)
	if workers > 8 {
		workers = 8
	}
	if workers < 2 {
		return "", false
	}
	chunks := partitionReadableChunks(bodyText, masked, workers*4)
	if len(chunks) < 2 {
		return "", false
	}
	if workers > len(chunks) {
		workers = len(chunks)
	}
	returns := parseRenderedFunctionReturns(bodyText, masked)
	mergeReadableHeaderReturns(returns, e.readableHeaderReturns)
	paramSigs := parseRenderedFunctionParamSignatures(bodyText, masked)
	mergeReadableHeaderSigs(paramSigs, e.readableHeaderParamSigs)
	results := make([]string, len(chunks))
	macros := make([]map[string]string, len(chunks))
	var next int64
	var mu sync.Mutex
	var wg sync.WaitGroup
	wg.Add(workers)
	for wi := 0; wi < workers; wi++ {
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				idx := int(next)
				next++
				mu.Unlock()
				if idx >= len(chunks) {
					return
				}
				w := cloneEmitterForReadable(e, returns)
				w.readableFrozenParamSigs = paramSigs
				results[idx] = w.runReadableEditGroups(chunks[idx], groups)
				macros[idx] = w.readableStructPtrMacros
			}
		}()
	}
	wg.Wait()
	// Merge structure-pointer macros registered by every worker.
	for _, m := range macros {
		if len(m) == 0 {
			continue
		}
		if e.readableStructPtrMacros == nil {
			e.readableStructPtrMacros = make(map[string]string, len(m))
		}
		for k, v := range m {
			e.readableStructPtrMacros[k] = v
		}
	}
	e.invalidateReadableText()
	var out strings.Builder
	total := 0
	for _, part := range results {
		total += len(part)
	}
	out.Grow(total)
	for _, part := range results {
		out.WriteString(part)
	}
	return out.String(), true
}
