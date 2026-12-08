package ssadb

import (
	"fmt"

	"github.com/yaklang/gorm"
)

// publishedIndexProbe re-reads the live index; tests simulate a catalog outage.
var publishedIndexProbe = probeTableIndexes

// verifyKey re-reads the key named index on table; consequence says what a
// failure means.
func (s UniqueIndexSpec) verifyKey(db *gorm.DB, table, index, state, consequence string) error {
	probe := publishedIndexProbe
	if table == s.Stage {
		// The publish hook simulates the live boundary only.
		probe = probeTableIndexes
	}
	probes, err := probe(db, table)
	if err != nil {
		return fmt.Errorf("upgrade %s: %s but the index could not be re-read: %w (%s)", s.Name, state, err, consequence)
	}
	if found, ok := probes[index]; !ok || !s.satisfiedByProbe(found) {
		return fmt.Errorf("upgrade %s: %s but the catalog does not report the expected key (key %v); %s", s.Name, state, found.Parts, consequence)
	}
	return nil
}

// manualError reports a failed build; the duplicate count is best-effort.
func (s UniqueIndexSpec) manualError(db *gorm.DB, cause error) error {
	groups, redundant, statErr := s.duplicateStats(db)
	if statErr != nil {
		return fmt.Errorf("%w; no row and no index was removed (duplicate count unavailable: %v)", cause, statErr)
	}
	if redundant == 0 || s.ManualSentinel == nil {
		return fmt.Errorf("%w; no row and no index was removed", cause)
	}
	return fmt.Errorf("%w: duplicate_groups=%d redundant_rows=%d on %s: %w; no row and no index was removed",
		s.ManualSentinel, groups, redundant, s.Table, cause)
}

func (s UniqueIndexSpec) logMerged(merged int64) {
	if merged > 0 {
		kept := "smallest id"
		if s.Duplicates == DuplicatesMergeNewest {
			kept = "newest row"
		}
		log.Warnf("[unique-constraint] merged %d duplicate %s rows before installing %s (kept the %s of each group)",
			merged, s.Table, s.Name, kept)
	}
}
