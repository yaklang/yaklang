package ssadb

import (
	"strings"

	"github.com/yaklang/gorm"
)

// satisfiedByProbe reports whether a stored index is a usable conflict target.
func (s UniqueIndexSpec) satisfiedByProbe(probe indexProbe) bool {
	return probe.Unique && probe.Usable && s.keyPartsMatch(probe.Parts)
}

// keyPartsMatch requires the same parts in order; a column tolerates a prefix
// length, an expression matches by function name.
func (s UniqueIndexSpec) keyPartsMatch(parts []string) bool {
	// One plain part per column, one function-name match per expression.
	expected := make([]KeyPart, 0, len(s.Columns)+len(s.Expressions))
	for _, column := range s.Columns {
		expected = append(expected, KeyPart{Column: normalizeKeyPart(column)})
	}
	for _, expression := range s.Expressions {
		normalized := normalizeKeyPart(expression)
		if i := strings.Index(normalized, "("); i > 0 {
			normalized = normalized[:i+1]
		}
		expected = append(expected, KeyPart{Contains: normalized})
	}
	if len(parts) != len(expected) {
		return false
	}
	for i, want := range expected {
		got := parts[i]
		if want.Column != "" {
			if got != want.Column && !strings.HasPrefix(got, want.Column+"(") {
				return false
			}
			continue
		}
		if !strings.Contains(got, want.Contains) {
			return false
		}
	}
	return true
}

// findSatisfyingIndex reports any index on the table that satisfies the spec.
func (s UniqueIndexSpec) findSatisfyingIndex(db *gorm.DB) (string, bool, error) {
	probes, err := probeTableIndexes(db, s.Table)
	if err != nil {
		return "", false, err
	}
	for name, probe := range probes {
		if s.satisfiedByProbe(probe) {
			return name, true, nil
		}
	}
	return "", false, nil
}
