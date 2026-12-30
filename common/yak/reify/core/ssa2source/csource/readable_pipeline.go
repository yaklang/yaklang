package csource

import (
	"sort"
	"sync"
)

type readableEditCollector func(*ssaEmitter, string) []textEdit

type readableEditGroup struct {
	rounds     int
	collectors []readableEditCollector
	// parallel runs independent collectors of one group on the same immutable
	// text. Groups that update shared emitter maps stay sequential.
	parallel bool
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
	var editBuffers [2][]byte
	editNext := 0
	apply := func(text string, ranges []sourceRange, edits []textEdit) (string, []sourceRange) {
		edits = normalizeSimplifyEdits(text, edits)
		if len(edits) == 0 {
			return text, ranges
		}
		idx := editNext & 1
		editNext++
		next, updated := applySimplifyEditsInto(text, ranges, edits, &editBuffers[idx])
		if next != text {
			if e == nil || !e.updateReadableMaskAfterEdits(text, edits, next) {
				e.invalidateReadableText()
			}
		}
		return next, updated
	}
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
					next, ranges := apply(bodyText, e.sourceRanges, edits)
					e.sourceRanges = ranges
					changed := next != bodyText
					bodyText = next
					if !changed {
						break
					}
				}
			}
			continue
		}
		for round := 0; round < group.rounds; round++ {
			var edits []textEdit
			var collected [][]textEdit
			if len(group.collectors) == 1 {
				collected = [][]textEdit{group.collectors[0](e, bodyText)}
			} else if group.parallel && (e == nil || !e.readableNoInnerParallel) {
				// Warm the parsed declarations and mask cache before workers
				// read them; the collectors in these groups are read-only.
				if e != nil {
					_, masked := e.readableTextInfo(bodyText)
					e.readableDeclScopes(bodyText, masked)
					e.readableFunctionReturns(bodyText, masked)
				}
				collected = make([][]textEdit, len(group.collectors))
				var wg sync.WaitGroup
				for ci, collect := range group.collectors {
					wg.Add(1)
					go func(ci int, collect readableEditCollector) {
						defer wg.Done()
						collected[ci] = collect(e, bodyText)
					}(ci, collect)
				}
				wg.Wait()
			} else {
				collected = make([][]textEdit, len(group.collectors))
				for ci, collect := range group.collectors {
					collected[ci] = collect(e, bodyText)
				}
			}
			if len(group.collectors) == 1 {
				for _, edit := range collected[0] {
					if edit.start < 0 || edit.end > len(bodyText) || edit.start > edit.end {
						continue
					}
					edits = append(edits, edit)
				}
			} else {
				taken := make([]uint64, (len(bodyText)+63)/64)
				for _, result := range collected {
					for _, edit := range result {
						if edit.start < 0 || edit.end > len(bodyText) || edit.start > edit.end {
							continue
						}
						conflict := false
						for k := edit.start; k < edit.end; k++ {
							if taken[k>>6]&(1<<uint(k&63)) != 0 {
								conflict = true
								break
							}
						}
						if conflict {
							continue
						}
						for k := edit.start; k < edit.end; k++ {
							taken[k>>6] |= 1 << uint(k&63)
						}
						edits = append(edits, edit)
					}
				}
			}
			if len(edits) == 0 {
				break
			}
			next, ranges := apply(bodyText, e.sourceRanges, edits)
			e.sourceRanges = ranges
			changed := next != bodyText
			bodyText = next
			if !changed {
				break
			}
		}
	}
	return bodyText
}
