package sfreport

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
)

// A persisted risk carries the scan's virtual program root in its source URL.
// The root is not a repository path and must not reach the SARIF location.
// The filename may contain '#' and spaces, which the URI reference escapes.
func TestSarifLocation_DropsScanRootAndKeepsColumns(t *testing.T) {
	risk := coveredRisk("hash", "feature", string(schema.SFR_MODE_SOURCE))
	risk.CodeSourceUrl = "/scan-project(2026-12-02 01:23:07)/web/demo #1.js"
	risk.Line = 1
	risk.CodeRange = `{"url":"/scan-project(2026-12-02 01:23:07)/web/demo #1.js","start_line":1,"start_column":21,"end_line":1,"end_column":30}`

	loc := locationFromRisk(risk)
	require.NotNil(t, loc)
	uri := *loc.PhysicalLocation.ArtifactLocation.URI
	require.Equal(t, "web/demo%20%231.js", uri)
	require.NotContains(t, uri, "2026-12-02", "the scan time is not a repository path")

	region := loc.PhysicalLocation.Region
	require.Equal(t, 1, *region.StartLine)
	require.Equal(t, 21, *region.StartColumn)
	require.Equal(t, 1, *region.EndLine)
	require.Equal(t, 30, *region.EndColumn)
}

// Two findings on one source line differ only by column. Without the columns
// every alert points at the whole line, so a viewer cannot tell them apart.
func TestSarifReport_KeepsColumnsForHitsOnOneLine(t *testing.T) {
	report, err := NewSarifReport()
	require.NoError(t, err)

	const codeRange = `{"url":"same.js","start_line":1,"start_column":%d,"end_line":1,"end_column":%d}`
	for index, span := range [][2]int{{1, 13}, {18, 26}} {
		risk := coveredRisk(fmt.Sprintf("hash-%d", index), fmt.Sprintf("feature-%d", index), string(schema.SFR_MODE_SOURCE))
		risk.CodeSourceUrl = "same.js"
		risk.Line = 1
		risk.CodeRange = fmt.Sprintf(codeRange, span[0], span[1])
		require.NoError(t, report.ApplyRiskUpdate(schema.RiskUpdateItem{Mode: schema.RiskUpdateCreate, Risk: risk}))
	}

	require.Len(t, report.run.Results, 2)
	for index, span := range [][2]int{{1, 13}, {18, 26}} {
		loc := report.run.Results[index].Locations[0].PhysicalLocation
		require.Equal(t, "same.js", *loc.ArtifactLocation.URI)
		require.Equal(t, 1, *loc.Region.StartLine)
		require.Equal(t, span[0], *loc.Region.StartColumn)
		require.Equal(t, 1, *loc.Region.EndLine)
		require.Equal(t, span[1], *loc.Region.EndColumn)
	}
}
