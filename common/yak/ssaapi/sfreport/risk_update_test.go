package sfreport

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
)

func TestReportResolvesRiskAfterResultEviction(t *testing.T) {
	const rule = `desc(mode: "source", language: general)
${*}.pattern_regex(/marker/) as $hit
alert $hit`
	target := ssaapi.NewSourceQueryTarget(t.Name(), map[string]string{"sample.txt": "marker"})
	first, err := target.SyntaxFlowWithError(rule, ssaapi.QueryWithMemory())
	require.NoError(t, err)
	risks := first.GetRisks()
	require.Len(t, risks, 1)
	risk := *risks[0]
	for i := 0; i < 32; i++ {
		_, err := target.SyntaxFlowWithError(rule, ssaapi.QueryWithMemory())
		require.NoError(t, err)
	}
	require.Nil(t, ssaapi.CreateResultFromUUID(risk.ResultUUID))

	db := ssadb.GetDB()
	row := &ssadb.AuditResult{ResultUUID: uuid.NewString()}
	require.NoError(t, db.Create(row).Error)
	t.Cleanup(func() { db.Unscoped().Delete(row) })
	// Memory IDs and persisted row IDs are allocated independently.
	risk.ResultID = uint64(row.ID)
	result, err := ResultForRisk(&risk)
	require.Error(t, err)
	require.Nil(t, result)

	report := NewReport(IRifyFullReportType)
	report.AddSyntaxFlowRisks(&risk)
	reported := report.GetRisk(risk.Hash)
	require.NotNil(t, reported)
	require.NotEmpty(t, reported.CodeFragment)
	require.Equal(t, risk.CodeFragment, reported.CodeFragment)
	require.Equal(t, risk.CodeSourceUrl, reported.CodeSourceURL)
	require.Equal(t, risk.CodeRange, reported.CodeRange)
	require.Empty(t, reported.DataFlowPaths)
	require.Len(t, report.File, 1)
	require.Contains(t, report.File[0].Risks, risk.Hash)
	require.Len(t, report.Rules, 1)
	require.Contains(t, report.Rules[0].Risks, risk.Hash)

	// A caller retaining the original result can still produce the full graph.
	withResult := NewReport(IRifyFullReportType)
	withResult.ConvertSSARiskToReport(&risk, first)
	require.NotEmpty(t, withResult.GetRisk(risk.Hash).DataFlowPaths)

	for _, persisted := range []*schema.SSARisk{
		{ResultUUID: row.ResultUUID, ResultID: uint64(row.ID)},
		{ResultUUID: row.ResultUUID},
		{ResultID: uint64(row.ID)}, // rows saved before result UUIDs were introduced
	} {
		result, err := ResultForRisk(persisted)
		require.NoError(t, err)
		require.Equal(t, row.ResultUUID, result.GetResultUUID())
	}

	persisted, err := ssaapi.LoadResultByID(row.ID)
	require.NoError(t, err)
	wrongResult := NewReport(IRifyFullReportType)
	wrongResult.ConvertSSARiskToReport(&risk, persisted)
	require.Empty(t, wrongResult.GetRisk(risk.Hash).DataFlowPaths)
	require.Equal(t, riskRuleName(&risk), wrongResult.GetRisk(risk.Hash).RuleName)
}

func coveredRisk(hash, feature, mode string) *schema.SSARisk {
	return &schema.SSARisk{
		Hash:            hash,
		RiskFeatureHash: feature,
		ScanMode:        mode,
		FromRule:        "rule-" + mode,
		Title:           "finding",
		TitleVerbose:    "finding",
		RiskType:        "custom",
		Severity:        schema.SFR_SEVERITY_HIGH,
		ProgramName:     "cover-program",
		CodeSourceUrl:   "file:///main.go",
		Line:            1,
		CodeRange:       "1:1-1:2",
	}
}

// TestReport_ApplyRiskUpdateReplacesCoveredBody proves one update both drops
// the earlier body and records the later one.
func TestReport_ApplyRiskUpdateReplacesCoveredBody(t *testing.T) {
	report := NewReport(IRifyReportType)
	source := coveredRisk("hash-source", "feature-1", string(schema.SFR_MODE_SOURCE))
	require.NoError(t, report.ApplyRiskUpdate(schema.RiskUpdateItem{Mode: schema.RiskUpdateCreate, Risk: source}))
	require.Len(t, report.Risks, 1)

	ssa := coveredRisk("hash-ssa", "feature-1", string(schema.SFR_MODE_SSA))
	require.NoError(t, report.ApplyRiskUpdate(schema.RiskUpdateItem{
		Mode:    schema.RiskUpdateUpdate,
		Risk:    ssa,
		OldHash: source.Hash,
	}))
	require.Len(t, report.Risks, 1, "one entry per finding")
	require.Equal(t, 1, report.RiskNums)
	got := report.Risks[ssa.Hash]
	require.NotNil(t, got)
	require.Equal(t, string(schema.SFR_MODE_SSA), got.ScanMode)
}

// TestSarifReport_ApplyRiskUpdateReplacesCoveredResult proves one update
// replaces the earlier alert with the later mode's alert.
func TestSarifReport_ApplyRiskUpdateReplacesCoveredResult(t *testing.T) {
	report, err := NewSarifReport()
	require.NoError(t, err)

	source := coveredRisk("hash-source", "feature-1", string(schema.SFR_MODE_SOURCE))
	require.NoError(t, report.ApplyRiskUpdate(schema.RiskUpdateItem{Mode: schema.RiskUpdateCreate, Risk: source}))
	require.Len(t, report.run.Results, 1)

	ssa := coveredRisk("hash-ssa", "feature-1", string(schema.SFR_MODE_SSA))
	require.NoError(t, report.ApplyRiskUpdate(schema.RiskUpdateItem{
		Mode:    schema.RiskUpdateUpdate,
		Risk:    ssa,
		OldHash: source.Hash,
	}))
	require.Len(t, report.run.Results, 1, "one alert per finding")
	fp, ok := report.run.Results[0].PartialFingerprints[SarifFingerprintKey].(string)
	require.True(t, ok)
	require.Equal(t, ssa.RiskFeatureHash, fp)
}

// TestReport_SourceFindingIsCoveredBySSA runs the two modes through the scan
// runtime's own decision and checks the report keeps one entry, the later
// mode's, for a source finding the deep scan covers.
func TestReport_SourceFindingIsCoveredBySSA(t *testing.T) {
	runtime := ssaapi.NewScanRuntime()
	report := NewReport(IRifyReportType)
	runtime.RegisterRiskUpdateHandler(report)

	source := coveredRisk("hash-source", "feature-cover", string(schema.SFR_MODE_SOURCE))
	require.True(t, runtime.SubmitRisk(source))
	require.Len(t, report.Risks, 1, "the source stage contributes its finding")

	ssa := coveredRisk("hash-ssa", "feature-cover", string(schema.SFR_MODE_SSA))
	require.True(t, runtime.SubmitRisk(ssa))

	require.Len(t, report.Risks, 1, "one entry per finding")
	for _, risk := range report.Risks {
		require.Equal(t, string(schema.SFR_MODE_SSA), risk.ScanMode)
		require.Equal(t, ssa.Hash, risk.Hash)
	}
}
