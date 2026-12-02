package sfreport

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
)

func sarifResultURIs(report *SarifReport) map[string]int {
	uris := map[string]int{}
	for _, res := range report.run.Results {
		if len(res.Locations) == 0 {
			continue
		}
		location := res.Locations[0].PhysicalLocation
		if location == nil || location.ArtifactLocation == nil || location.ArtifactLocation.URI == nil {
			continue
		}
		uris[*location.ArtifactLocation.URI]++
	}
	return uris
}

// One feature hash may describe findings in several files. The cover decision
// names the exact row it replaces, so an update must drop that alert only and
// leave the sibling file's alert in place.
func TestSarifReport_UpdateDropsOnlyTheNamedRisk(t *testing.T) {
	report, err := NewSarifReport()
	require.NoError(t, err)

	a := coveredRisk("hash-a", "shared-feature", string(schema.SFR_MODE_SOURCE))
	a.CodeSourceUrl = "a.js"
	a.Line = 1
	b := coveredRisk("hash-b", "shared-feature", string(schema.SFR_MODE_SOURCE))
	b.CodeSourceUrl = "b.js"
	b.Line = 1

	require.NoError(t, report.ApplyRiskUpdate(schema.RiskUpdateItem{Mode: schema.RiskUpdateCreate, Risk: a}))
	require.NoError(t, report.ApplyRiskUpdate(schema.RiskUpdateItem{Mode: schema.RiskUpdateCreate, Risk: b}))
	require.Len(t, report.run.Results, 2)

	replacement := coveredRisk("hash-a2", "shared-feature", string(schema.SFR_MODE_SOURCE))
	replacement.CodeSourceUrl = "a.js"
	replacement.Line = 1
	require.NoError(t, report.ApplyRiskUpdate(schema.RiskUpdateItem{
		Mode:    schema.RiskUpdateUpdate,
		Risk:    replacement,
		OldHash: a.Hash,
	}))

	require.Len(t, report.run.Results, 2, "one alert per file")
	require.Equal(t, map[string]int{"a.js": 1, "b.js": 1}, sarifResultURIs(report))

	// Dropping the sibling exercises the slot bookkeeping: the removed alert
	// is swapped with the last one, so that alert's index must move.
	require.NoError(t, report.ApplyRiskUpdate(schema.RiskUpdateItem{
		Mode:    schema.RiskUpdateDelete,
		OldHash: b.Hash,
	}))
	require.Len(t, report.run.Results, 1)
	require.Equal(t, map[string]int{"a.js": 1}, sarifResultURIs(report))
	require.Equal(t, map[string]int{"hash-a2": 0}, report.sarifResultByHash)
}
