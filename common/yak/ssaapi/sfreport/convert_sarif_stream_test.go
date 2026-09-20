package sfreport

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/sarif"
)

// TestSarifReport_StreamedDocumentIsValidJSON guards the streaming writer: the
// incremental header/run/footer writes must still produce a parseable SARIF
// document, including the edge case where no run is ever emitted.
func TestSarifReport_StreamedDocumentIsValidJSON(t *testing.T) {
	t.Run("no runs", func(t *testing.T) {
		report, err := NewSarifReport()
		require.NoError(t, err)
		var buf bytes.Buffer
		require.NoError(t, report.SetWriter(&buf))
		require.NoError(t, report.Save())

		var decoded sarif.Report
		require.NoError(t, json.Unmarshal(buf.Bytes(), &decoded), "empty report must stay valid JSON: %s", buf.String())
		require.Empty(t, decoded.Runs)
	})

	t.Run("runs written before and after SetWriter stay ordered and valid", func(t *testing.T) {
		report, err := NewSarifReport()
		require.NoError(t, err)

		r1 := sarif.NewRunWithInformationURI("test", "https://example.com")
		r2 := sarif.NewRunWithInformationURI("test", "https://example.com")
		report.report.AddRun(r1)

		var buf bytes.Buffer
		require.NoError(t, report.SetWriter(&buf))
		report.report.AddRun(r2)
		report.streamMu.Lock()
		require.NoError(t, report.writeRunLocked(r2))
		report.streamMu.Unlock()
		require.NoError(t, report.Save())

		var decoded sarif.Report
		require.NoError(t, json.Unmarshal(buf.Bytes(), &decoded), "streamed report must stay valid JSON: %s", buf.String())
		require.Len(t, decoded.Runs, 2)
	})

	t.Run("save is idempotent once the document is closed", func(t *testing.T) {
		report, err := NewSarifReport()
		require.NoError(t, err)
		var buf bytes.Buffer
		require.NoError(t, report.SetWriter(&buf))

		r1 := sarif.NewRunWithInformationURI("test", "https://example.com")
		report.streamMu.Lock()
		require.NoError(t, report.writeRunLocked(r1))
		report.streamMu.Unlock()

		require.NoError(t, report.Save())
		first := buf.String()
		require.NoError(t, report.Save(), "a second Save must not append a second document")
		require.Equal(t, first, buf.String())

		var decoded sarif.Report
		require.NoError(t, json.Unmarshal(buf.Bytes(), &decoded), "output must stay valid JSON: %s", buf.String())
		require.Len(t, decoded.Runs, 1)
	})
}

func TestSarifRunStreamingPreservesContentAndBoundsJSONBuffer(t *testing.T) {
	for _, count := range []int{-1, 0, 1, 200} {
		run := sarif.NewRunWithInformationURI("test", "https://example.com")
		language := "java"
		run.Language = &language
		run.Properties = map[string]interface{}{"custom": map[string]interface{}{"a": "<>&", "n": 42}}
		if count < 0 {
			run.Results = nil
		}
		for i := 0; i < count; i++ {
			run.Results = append(run.Results, sarif.NewRuleResult("rule").WithMessage(sarif.NewTextMessage(strings.Repeat("x", 4096))))
		}
		expected, err := json.Marshal(run)
		require.NoError(t, err)
		writer := &measuredSarifWriter{}
		require.NoError(t, writeSarifRunJSON(writer, run))
		require.JSONEq(t, string(expected), writer.String(), "all metadata, nil/empty results, and payloads must be preserved")
		require.Less(t, writer.largestWrite, 10000, "one rule must not be serialized into a whole-run buffer")
	}
}

type measuredSarifWriter struct {
	bytes.Buffer
	largestWrite int
}

func (w *measuredSarifWriter) Write(p []byte) (int, error) {
	w.largestWrite = max(w.largestWrite, len(p))
	return w.Buffer.Write(p)
}
func (w *measuredSarifWriter) WriteString(s string) (int, error) { return w.Write([]byte(s)) }

type failingSarifWriter struct{ failAt, calls int }

func (w *failingSarifWriter) Write(p []byte) (int, error) {
	w.calls++
	if w.calls == w.failAt {
		return 0, io.ErrClosedPipe
	}
	return len(p), nil
}

func TestSarifRunStreamingPropagatesWriteFailure(t *testing.T) {
	run := sarif.NewRunWithInformationURI("test", "https://example.com")
	run.Results = []*sarif.Result{sarif.NewRuleResult("one"), sarif.NewRuleResult("two")}
	// Metadata, field name, array opening, both results, separator, and closing.
	for failAt := 1; failAt <= 7; failAt++ {
		require.True(t, errors.Is(writeSarifRunJSON(&failingSarifWriter{failAt: failAt}, run), io.ErrClosedPipe))
	}
}

func BenchmarkSarifRunJSON(b *testing.B) {
	run := sarif.NewRunWithInformationURI("test", "https://example.com")
	for i := 0; i < 1000; i++ {
		run.Results = append(run.Results, sarif.NewRuleResult("rule").WithMessage(sarif.NewTextMessage(strings.Repeat("x", 4096))))
	}
	b.Run("whole-run", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			raw, err := json.Marshal(run)
			if err != nil {
				b.Fatal(err)
			}
			io.Discard.Write(raw)
		}
	})
	b.Run("per-result", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if err := writeSarifRunJSON(io.Discard, run); err != nil {
				b.Fatal(err)
			}
		}
	})
}
