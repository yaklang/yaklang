package csource

import "strings"

type topBraceSpan struct {
	start int
	end   int
}

func topLevelBraceSpans(masked string) []topBraceSpan {
	var spans []topBraceSpan
	depth := 0
	open := -1
	for i := 0; i < len(masked); i++ {
		switch masked[i] {
		case '{':
			if depth == 0 {
				open = i
			}
			depth++
		case '}':
			if depth > 0 {
				depth--
				if depth == 0 && open >= 0 {
					spans = append(spans, topBraceSpan{start: open, end: i + 1})
					open = -1
				}
			}
		}
	}
	return spans
}

// collectReadableTailBlockEdits performs the larger forward tail-block copy
// after readable rewrites have already made pointer assignments explicit.
// It runs per function so repeated label names cannot collide, and removes
// labels whose last jump disappeared in the same pass.
func collectReadableTailBlockEdits(e *ssaEmitter, text string) []textEdit {
	if e == nil || e.p == nil || !e.readableC || !strings.Contains(text, "goto L_") {
		return nil
	}
	_, masked := e.readableTextInfo(text)
	if len(masked) != len(text) {
		return nil
	}
	var edits []textEdit
	var lineBuf []tailCloneRec
	for _, sp := range topLevelBraceSpans(masked) {
		body := text[sp.start:sp.end]
		if !strings.Contains(body, "goto L_") {
			continue
		}
		local := tailCompoundGotoEditsMaskedInto(body, masked[sp.start:sp.end], 256, 16384, 500000, &lineBuf)
		if len(local) == 0 {
			continue
		}
		updated := applyTextEdits(body, local)
		// Remove labels that are no longer referenced after this rewrite.
		refs := make(map[string]bool)
		var jump labelJump
		for jump.next(updated) {
			refs[jump.name] = true
		}
		lineStart := 0
		for lineStart < len(body) {
			nl := strings.IndexByte(body[lineStart:], '\n')
			lineEnd := len(body)
			next := len(body)
			if nl >= 0 {
				lineEnd = lineStart + nl
				next = lineEnd + 1
			}
			if m := labelLinePattern.FindStringSubmatch(body[lineStart:next]); m != nil && !refs[m[1]] {
				local = append(local, textEdit{start: lineStart, end: next})
			}
			if next <= lineStart {
				break
			}
			lineStart = next
		}
		for _, ed := range local {
			ed.start += sp.start
			ed.end += sp.start
			edits = append(edits, ed)
		}
	}
	return edits
}
