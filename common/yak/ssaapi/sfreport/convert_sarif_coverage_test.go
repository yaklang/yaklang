package sfreport

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// A downstream consumer only receives the exported SARIF document. Partial
// archive coverage must therefore be readable from that document, not only
// from the in-process scan result.
func TestSarifReportExportsBinaryCoverage(t *testing.T) {
	report, err := NewSarifReport()
	require.NoError(t, err)
	report.SetBinaryCoverage([]ssaconfig.InputCoverage{{
		Input:    "/tmp/sample.jar",
		Language: "java",
		Scanned:  1,
		Excluded: 1,
		Failed:   1,
		Reasons:  []string{"com/example/Broken.java: read class failed"},
		Partial:  true,
	}})

	var buf bytes.Buffer
	require.NoError(t, report.SetWriter(&buf))
	require.NoError(t, report.Save())

	var document struct {
		Runs []struct {
			Properties map[string]json.RawMessage `json:"properties"`
		} `json:"runs"`
	}
	require.NoError(t, json.Unmarshal(buf.Bytes(), &document))
	require.Len(t, document.Runs, 1)
	raw, ok := document.Runs[0].Properties[sarifBinaryCoverageProperty]
	require.True(t, ok, "exported SARIF must carry the binary coverage property")

	var coverage []ssaconfig.InputCoverage
	require.NoError(t, json.Unmarshal(raw, &coverage))
	require.Len(t, coverage, 1)
	require.Equal(t, "/tmp/sample.jar", coverage[0].Input)
	require.Equal(t, 1, coverage[0].Scanned)
	require.Equal(t, 1, coverage[0].Excluded)
	require.Equal(t, 1, coverage[0].Failed)
	require.True(t, coverage[0].Partial)
	require.Contains(t, coverage[0].Reasons, "com/example/Broken.java: read class failed")
}
