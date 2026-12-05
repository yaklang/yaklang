package sfreport

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/schema"
)

// TestWriteReportSnapshot_FileIsReplacedAtomically proves a file destination is
// replaced through a temporary file and a rename: the target always holds one
// complete document and no temporary file is left behind.
func TestWriteReportSnapshot_FileIsReplacedAtomically(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "report.json")
	require.NoError(t, os.WriteFile(path, []byte("previous"), 0o644))

	require.NoError(t, writeReportSnapshot(NewFileSnapshotWriter(path), func(out io.Writer) error {
		_, err := out.Write([]byte(`{"risks":1}`))
		return err
	}))

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, `{"risks":1}`, string(data))

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	require.Equal(t, []string{"report.json"}, names, "no temporary snapshot file may remain")
}

func TestFileSnapshotWriterPublishesRepeatedReports(t *testing.T) {
	for _, tc := range []struct {
		name         string
		format       ReportType
		findingCount func(*testing.T, []byte) int
	}{
		{"report.json", IRifyReportType, func(t *testing.T, data []byte) int {
			var report struct{ Risks map[string]json.RawMessage }
			require.NoError(t, json.Unmarshal(data, &report))
			return len(report.Risks)
		}},
		{"report.sarif", SarifReportType, func(t *testing.T, data []byte) int {
			var report struct {
				Version string
				Runs    []struct{ Results []json.RawMessage }
			}
			require.NoError(t, json.Unmarshal(data, &report))
			require.Equal(t, "2.1.0", report.Version)
			require.Len(t, report.Runs, 1)
			return len(report.Runs[0].Results)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), tc.name)
			require.NoError(t, os.WriteFile(path, nil, 0o644))
			report, err := ConvertSyntaxFlowResultToReport(tc.format)
			require.NoError(t, err)
			require.NoError(t, report.SetWriter(NewFileSnapshotWriter(path)))
			for i, hash := range []string{"first", "second"} {
				require.NoError(t, report.ApplyRiskUpdate(schema.RiskUpdateItem{
					Mode: schema.RiskUpdateCreate,
					Risk: &schema.SSARisk{Hash: hash, FromRule: "snapshot", Title: "Finding " + hash},
				}))
				require.NoError(t, report.Save())
				data, err := os.ReadFile(path)
				require.NoError(t, err)
				require.NotEmpty(t, data)
				require.Equal(t, i+1, tc.findingCount(t, data))
			}
		})
	}
}

// TestWriteReportSnapshot_BufferIsRewound proves a non-file destination keeps
// the replace-instead-of-append contract.
func TestWriteReportSnapshot_BufferIsRewound(t *testing.T) {
	buf := &SnapshotBuffer{}
	require.NoError(t, writeReportSnapshot(buf, func(out io.Writer) error {
		_, err := out.Write([]byte("first"))
		return err
	}))
	require.NoError(t, writeReportSnapshot(buf, func(out io.Writer) error {
		_, err := out.Write([]byte("second"))
		return err
	}))
	require.Equal(t, "second", buf.buf.String())
	require.True(t, strings.HasPrefix(buf.buf.String(), "second"))
}
