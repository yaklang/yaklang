package csource

import "sort"

type readableEditCollector func(*ssaEmitter, string) []textEdit

type readableEditGroup struct {
	rounds     int
	collectors []readableEditCollector
}

// readableEditsConflict reports whether two collectors produced edits for
// overlapping source ranges. Such a group must run its collectors in sequence
// so that a later rewrite sees the text produced by the earlier one.
func readableEditsConflict(edits []textEdit, textLen int) bool {
	if len(edits) == 0 {
		return false
	}
	for _, edit := range edits {
		if edit.start < 0 || edit.end > textLen || edit.start > edit.end {
			return true
		}
	}
	sort.SliceStable(edits, func(i, j int) bool {
		if edits[i].start != edits[j].start {
			return edits[i].start < edits[j].start
		}
		return edits[i].end > edits[j].end
	})
	for i := 1; i < len(edits); i++ {
		if edits[i].start < edits[i-1].end {
			return true
		}
	}
	return false
}

// runReadableEditGroups fuses independent readable rewrite collectors into a
// small set of worklist rounds. When all edits in a round are disjoint they
// share one code-span/masked-text scan through readableTextInfo and one text
// update. A conflict falls back to sequential collector passes for the whole
// group from its starting text, preserving composition order.
func (e *ssaEmitter) runReadableEditGroups(bodyText string, groups []readableEditGroup) string {
	for _, group := range groups {
		if len(group.collectors) == 0 {
			continue
		}
		groupStart := bodyText
		var groupRanges []sourceRange
		if e.sourceRanges != nil {
			groupRanges = append([]sourceRange(nil), e.sourceRanges...)
		}
		fellBack := false
		for round := 0; round < group.rounds; round++ {
			var edits []textEdit
			for _, collect := range group.collectors {
				edits = append(edits, collect(e, bodyText)...)
			}
			if len(edits) == 0 {
				break
			}
			if len(group.collectors) > 1 && readableEditsConflict(edits, len(bodyText)) {
				fellBack = true
				break
			}
			next, ranges := applySimplifyEdits(bodyText, e.sourceRanges, edits)
			e.sourceRanges = ranges
			if next == bodyText {
				break
			}
			bodyText = next
		}
		if !fellBack {
			continue
		}
		bodyText = groupStart
		e.sourceRanges = groupRanges
		for _, collect := range group.collectors {
			for round := 0; round < group.rounds; round++ {
				edits := collect(e, bodyText)
				if len(edits) == 0 {
					break
				}
				next, ranges := applySimplifyEdits(bodyText, e.sourceRanges, edits)
				e.sourceRanges = ranges
				if next == bodyText {
					break
				}
				bodyText = next
			}
		}
	}
	return bodyText
}
