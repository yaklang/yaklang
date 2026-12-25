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

// runReadableEditGroups fuses readable rewrite collectors into worklist
// rounds. Collectors in one round share a single code-span/masked-text scan.
// When edits overlap, the earlier collector wins for that round and the later
// collector retries on the updated text in the next round. This avoids
// replaying every collector as a separate full-text pass whenever one pair of
// edits overlaps.
func (e *ssaEmitter) runReadableEditGroups(bodyText string, groups []readableEditGroup) string {
	for _, group := range groups {
		if len(group.collectors) == 0 {
			continue
		}
		if e != nil && e.p != nil && e.p.bits == 32 {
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
			continue
		}
		for round := 0; round < group.rounds; round++ {
			var edits []textEdit
			if len(group.collectors) == 1 {
				for _, edit := range group.collectors[0](e, bodyText) {
					if edit.start < 0 || edit.end > len(bodyText) || edit.start > edit.end {
						continue
					}
					edits = append(edits, edit)
				}
			} else {
				taken := make([]bool, len(bodyText))
				for _, collect := range group.collectors {
					for _, edit := range collect(e, bodyText) {
						if edit.start < 0 || edit.end > len(bodyText) || edit.start > edit.end {
							continue
						}
						conflict := false
						for k := edit.start; k < edit.end; k++ {
							if taken[k] {
								conflict = true
								break
							}
						}
						if conflict {
							continue
						}
						for k := edit.start; k < edit.end; k++ {
							taken[k] = true
						}
						edits = append(edits, edit)
					}
				}
			}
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
	return bodyText
}
