package x86

import (
	"sort"
	"sync/atomic"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

var useRelocIndex atomic.Bool
var activeRelocStats atomic.Pointer[RelocLookupStats]

func init() {
	useRelocIndex.Store(true)
}

// SetUseRelocIndex toggles PERF-04A binary-search relocation indexing vs linear
// scan for A/B benchmarking and rollback verification, returning the prior setting.
func SetUseRelocIndex(enabled bool) bool {
	return useRelocIndex.Swap(enabled)
}

func setRelocStatsHook(s *RelocLookupStats) *RelocLookupStats {
	return activeRelocStats.Swap(s)
}

// RelocLookupStats records relocation index construction and lookup counters
// for PERF-04A verification.
type RelocLookupStats struct {
	BuildSortedCopy       bool
	Queries               int
	LowerBoundComparisons int
	CandidateVisits       int
	FilteredItems         int
}

type relocIndex struct {
	entries    []core.Relocation
	sortedCopy bool
	stats      *RelocLookupStats
}

func newRelocIndex(relocations []core.Relocation, stats *RelocLookupStats) *relocIndex {
	if len(relocations) == 0 {
		return nil
	}
	sorted := true
	for i := 1; i < len(relocations); i++ {
		if relocations[i].Address < relocations[i-1].Address {
			sorted = false
			break
		}
	}
	entries := relocations
	sortedCopy := false
	if !sorted {
		entries = make([]core.Relocation, len(relocations))
		copy(entries, relocations)
		sort.SliceStable(entries, func(i, j int) bool {
			return entries[i].Address < entries[j].Address
		})
		sortedCopy = true
	}
	if stats != nil {
		stats.BuildSortedCopy = sortedCopy
	}
	return &relocIndex{
		entries:    entries,
		sortedCopy: sortedCopy,
		stats:      stats,
	}
}

func (ri *relocIndex) lowerBound(addr uint64) (int, int) {
	lo, hi := 0, len(ri.entries)
	cmps := 0
	for lo < hi {
		cmps++
		mid := int(uint(lo+hi) >> 1)
		if ri.entries[mid].Address < addr {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo, cmps
}

func (ri *relocIndex) hasInRange(start, end uint64) bool {
	if ri == nil || len(ri.entries) == 0 {
		return false
	}
	if !useRelocIndex.Load() {
		return hasRelocInRange(ri.entries, start, end)
	}
	lo, _ := ri.lowerBound(start)
	return lo < len(ri.entries) && ri.entries[lo].Address < end
}

// rangeForInstruction returns the slice of relocations in [start, end) using
// binary search on the target field start (dispAddr when known, else start).
// Returns the contiguous slice covering [start, end) so cross-field out-of-bounds
// diagnostics and duplicate-address conflicts match linear scan identically.
func (ri *relocIndex) rangeForInstruction(start, end, dispAddr uint64, hasDispAddr bool) []core.Relocation {
	if ri == nil || len(ri.entries) == 0 {
		return nil
	}
	target := start
	if hasDispAddr {
		target = dispAddr
	}
	lo, cmps := ri.lowerBound(target)
	if ri.stats != nil {
		ri.stats.Queries++
		ri.stats.LowerBoundComparisons += cmps
	}
	// Expand backward only over relocations inside [start, target) (typically 0 elements).
	begin := lo
	for begin > 0 && ri.entries[begin-1].Address >= start {
		begin--
	}
	// Expand forward over equal-address / in-instruction relocations (< end).
	finish := lo
	for finish < len(ri.entries) && ri.entries[finish].Address < end {
		finish++
	}
	return ri.entries[begin:finish]
}
