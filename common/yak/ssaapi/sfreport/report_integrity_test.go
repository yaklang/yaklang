package sfreport

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
)

// The IRify report is assembled risk by risk, without a scan snapshot. The
// counters must still describe the files the report lists.
func TestReportIncrementalCountersDescribeListedFiles(t *testing.T) {
	report := NewReport(IRifyReportType)
	first := coveredRisk("hash-one", "feature-one", string(schema.SFR_MODE_SOURCE))
	first.CodeSourceUrl = "/scan-project(2026-12-02 01:23:07)/a/index.js"
	first.Language = "js"
	require.NoError(t, report.ApplyRiskUpdate(schema.RiskUpdateItem{Mode: schema.RiskUpdateCreate, Risk: first}))

	report.File[0].LineCount = 1
	second := coveredRisk("hash-two", "feature-two", string(schema.SFR_MODE_SOURCE))
	second.CodeSourceUrl = "/scan-project(2026-12-02 01:23:07)/b/index.js"
	second.Language = "js"
	require.NoError(t, report.ApplyRiskUpdate(schema.RiskUpdateItem{Mode: schema.RiskUpdateCreate, Risk: second}))
	report.File[1].LineCount = 3
	report.refreshFileStatsLocked()

	require.Len(t, report.File, 2)
	require.Equal(t, 2, report.FileCount)
	require.Equal(t, 4, report.CodeLineCount)
	require.Equal(t, "js", string(report.ProgramLang))
}

// The report schema requires cwe to be an array, file hash to be an object
// and every data-flow path to carry a path_id string.
func TestReportSchemaFieldTypes(t *testing.T) {
	risk := newRiskFromMetadata(&schema.SSARisk{Hash: "hash", Title: "finding"})
	raw, err := json.Marshal(risk)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"cwe":[]`)

	file := &File{Path: "demo.js", Hash: map[string]string{}}
	raw, err = json.Marshal(file)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"hash":{}`)

	path := &DataFlowPath{PathID: "path-1", Nodes: []*NodeInfo{{NodeID: "n1"}}}
	raw, err = MarshalMinimalDataFlowPath(path)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"path_id":"path-1"`)
}

// A source-mode scan has no IR database. The full report must still carry the
// file it matched, read from the live result that produced the risk.
func TestReportFullSourceRiskFillsFileFromLiveResult(t *testing.T) {
	risk := sourceRuleRisk(t, "marker-amber", "Marker rule amber", "Review amber", "amber")

	report := NewReport(IRifyFullReportType)
	require.NoError(t, report.ApplyRiskUpdate(schema.RiskUpdateItem{Mode: schema.RiskUpdateCreate, Risk: risk}))

	require.Len(t, report.File, 1)
	file := report.File[0]
	require.Equal(t, "// amber", file.Content)
	require.NotEmpty(t, file.Hash)
	require.Greater(t, file.LineCount, 0)
	require.Equal(t, 1, report.FileCount)
	require.Equal(t, file.LineCount, report.CodeLineCount)
}

// Counts supplied by a scan result describe the whole project. The derived
// fallback must not replace them with the files that happen to hold findings.
func TestReportRefreshStatsRespectsScanCounts(t *testing.T) {
	report := NewReport(IRifyReportType)
	report.FileCount = 7
	report.CodeLineCount = 42
	report.File = []*File{{Path: "demo.js", Hash: map[string]string{}, LineCount: 3}}

	report.refreshFileStatsLocked()
	require.Equal(t, 7, report.FileCount)
	require.Equal(t, 42, report.CodeLineCount)

	report.fileCountDerived = true
	report.lineCountDerived = true
	report.refreshFileStatsLocked()
	require.Equal(t, 1, report.FileCount)
	require.Equal(t, 3, report.CodeLineCount)
}

// The exported document must satisfy the schema the repository publishes.
func TestReportMarshalPassesIRifySchema(t *testing.T) {
	amber := sourceRuleRisk(t, "marker-amber", "Marker rule amber", "Review amber", "amber")
	violet := sourceRuleRisk(t, "marker-violet", "Marker rule violet", "Review violet", "violet")

	report := NewReport(IRifyFullReportType)
	// Draft-07 validators that assert format need a non-empty URI. The issue's
	// validator leaves format off, but the fixture sets one so both agree.
	report.RepositoryURL = "https://example.invalid/repo"
	require.NoError(t, report.ApplyRiskUpdate(schema.RiskUpdateItem{Mode: schema.RiskUpdateCreate, Risk: amber}))
	require.NoError(t, report.ApplyRiskUpdate(schema.RiskUpdateItem{Mode: schema.RiskUpdateCreate, Risk: violet}))

	var document bytes.Buffer
	require.NoError(t, report.writeJSONSnapshot(&document))

	schemaData, err := os.ReadFile("irify_report_schema.json")
	require.NoError(t, err)
	schemaDoc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schemaData))
	require.NoError(t, err)
	compiler := jsonschema.NewCompiler()
	require.NoError(t, compiler.AddResource("irify_report_schema.json", schemaDoc))
	compiled, err := compiler.Compile("irify_report_schema.json")
	require.NoError(t, err)

	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(document.Bytes()))
	require.NoError(t, err)
	require.NoError(t, compiled.Validate(instance), document.String())

	for _, file := range report.File {
		require.NotEmpty(t, file.Content)
		require.NotEmpty(t, file.Hash)
	}
	for _, risk := range report.Risks {
		require.NotNil(t, risk.CWE)
	}
}
