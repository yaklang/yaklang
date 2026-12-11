package reify

import (
	"sort"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// BoundaryIssueKind names one reason a boundary list cannot be trusted as-is.
type BoundaryIssueKind string

const (
	// BoundaryIssueOverlap reports a boundary that starts inside an earlier
	// boundary. A measured size keeps it; a heuristic size that swallowed the
	// next start is the case a caller must see.
	BoundaryIssueOverlap BoundaryIssueKind = "overlap"
	// BoundaryIssueZeroSize reports a boundary without a measured end. Its body
	// is whatever the next start or the section end allows.
	BoundaryIssueZeroSize BoundaryIssueKind = "zero_size"
	// BoundaryIssueDuplicate reports a second boundary at an address already
	// listed. Sources disagree; the first entry keeps the evidence.
	BoundaryIssueDuplicate BoundaryIssueKind = "duplicate"
)

// BoundaryIssue is one check result. ConflictsWith is the other boundary
// address: the enclosing boundary for an overlap, the first entry for a
// duplicate. A zero-size issue has no conflict address.
type BoundaryIssue struct {
	Kind          BoundaryIssueKind
	Address       uint64
	Name          string
	Size          uint64
	Source        core.BoundarySource
	Confidence    core.BoundaryConfidence
	ConflictsWith uint64
}

// CheckBoundaries validates a discovered list without decoding it again. A
// caller that prints functions can then show which ranges are measured and
// which are heuristic, and a nested start is visible instead of being silently
// clipped.
func CheckBoundaries(boundaries []core.FunctionBoundary) []BoundaryIssue {
	ordered := append([]core.FunctionBoundary(nil), boundaries...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Address < ordered[j].Address })
	issues := make([]BoundaryIssue, 0)
	firstAt := make(map[uint64]core.FunctionBoundary, len(ordered))
	var coveringEnd, coveringStart uint64
	for _, boundary := range ordered {
		issue := BoundaryIssue{
			Address:    boundary.Address,
			Name:       boundary.Name,
			Size:       boundary.Size,
			Source:     boundary.Source,
			Confidence: boundary.Confidence,
		}
		if first, ok := firstAt[boundary.Address]; ok {
			issue.Kind = BoundaryIssueDuplicate
			issue.ConflictsWith = first.Address
			issues = append(issues, issue)
			continue
		}
		firstAt[boundary.Address] = boundary
		if boundary.Address < coveringEnd {
			issue.Kind = BoundaryIssueOverlap
			issue.ConflictsWith = coveringStart
			issues = append(issues, issue)
		} else if boundary.Size == 0 {
			issue.Kind = BoundaryIssueZeroSize
			issues = append(issues, issue)
		}
		if boundary.Size > 0 && boundary.Address+boundary.Size > coveringEnd {
			coveringEnd = boundary.Address + boundary.Size
			coveringStart = boundary.Address
		}
	}
	return issues
}
