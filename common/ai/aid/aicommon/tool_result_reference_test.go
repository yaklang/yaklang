package aicommon

import (
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
)

func finalizeTextObservation(t *testing.T, mode, stdout, stderr string, value any) *aitool.ToolResult {
	t.Helper()
	caller := &ToolCaller{config: &Config{Workdir: t.TempDir()}, emitter: NewDummyEmitter()}
	tool := aitool.NewWithoutCallback("plain_text_source")
	bundle := caller.newToolCallArtifactBundle(tool, "call", "source")
	require.NoError(t, bundle.prepare)
	_, err := io.WriteString(bundle.Writer(artifactStdout), stdout)
	require.NoError(t, err)
	if stderr != "" {
		_, err = io.WriteString(bundle.Writer(artifactStderr), stderr)
		require.NoError(t, err)
	}
	result := &aitool.ToolResult{ID: 9, Name: tool.Name, Success: true, Data: &aitool.ToolExecutionResult{Result: value}}
	require.NoError(t, bundle.finalize(caller, tool, "call", "source", aitool.InvokeParams{"mode": mode}, result))
	raw, err := os.ReadFile(bundle.stdoutPath)
	require.NoError(t, err)
	require.Equal(t, stdout, string(raw))
	return result
}

func TestVerbatimOpenProjection(t *testing.T) {
	for _, text := range []string{"  一行", strings.Repeat("  中\r\n\r\n", 150)} {
		r := finalizeTextObservation(t, "verbatim", text, "", nil)
		require.Equal(t, text, r.VerbatimText)
		before, err := json.Marshal(r)
		require.NoError(t, err)
		require.NotContains(t, string(before), "VerbatimText")
		timeline := NewTimeline(nil, nil)
		timeline.PushToolResult(r)
		view := RenderTimelineFrozenOpen(timeline)
		// The standard Timeline renderer normalizes CRLF for display only.
		display := strings.ReplaceAll(text, "\r\n", "\n")
		require.Contains(t, view.Open, "[ID 9, relative lines]\n1│"+strings.Split(display, "\n")[0])
		if strings.Contains(text, "\n") {
			require.Contains(t, numberedVerbatim(r), "299│  中\r\n300│\r\n")
			require.Contains(t, view.Open, "299│  中\n300│\n")
			require.NotContains(t, view.Open, "301│")
		}
		require.NotContains(t, r.String(), "│")
		timeline.FreezeAll()
		frozen := RenderTimelineFrozenOpenWithLatestModelReplay(timeline)
		require.Contains(t, frozen.Frozen, display)
		require.NotContains(t, frozen.Frozen, "│")
		after, err := json.Marshal(r)
		require.NoError(t, err)
		require.Equal(t, before, after)
	}
}

func TestVerbatimVisibilityBoundaries(t *testing.T) {
	for _, tc := range []struct {
		mode, stdout, stderr string
		value                any
	}{
		{"lines", "x", "", nil},
		{"verbatim", "x", "warning", nil},
		{"verbatim", "x", "", "additional result"},
		{"verbatim", "x\xff", "", nil},
		{"verbatim", strings.Repeat("x", 30001), "", nil},
		{"verbatim", strings.Repeat("a!", 15000), "", nil}, // token-clipped preview
	} {
		r := finalizeTextObservation(t, tc.mode, tc.stdout, tc.stderr, tc.value)
		require.Empty(t, r.VerbatimText)
		require.Empty(t, numberedVerbatim(r))
	}
	r := finalizeTextObservation(t, "verbatim", strings.Repeat("x\n", 2048), "", nil)
	require.Len(t, VisibleVerbatimLines(r), 2048)
	r.ShrinkResult = "shortened"
	require.Empty(t, VisibleVerbatimLines(r))
	r.ShrinkResult = ""
	r.Data = strings.Replace(r.Data.(string), "x", "y", 1)
	require.Empty(t, VisibleVerbatimLines(r))
	r = finalizeTextObservation(t, "verbatim", strings.Repeat("x\n", 2049), "", nil)
	require.Empty(t, VisibleVerbatimLines(r))
}
