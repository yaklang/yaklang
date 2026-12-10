package yaklib

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFileWriteAction_ComputesSingleOperationLineStats(t *testing.T) {
	action := FileWriteAction(4, "modify", []byte("a\nB\nc\n"), []byte("a\nb\nc\n"))
	require.Equal(t, Write_Action, action.Action)
	require.Equal(t, 1, action.Message["added_lines"])
	require.Equal(t, 1, action.Message["removed_lines"])
	require.Equal(t, false, action.Message["diff_unavailable"])
	require.Equal(t, false, action.Message["binary"])
}

func TestFileWriteAction_CoverCountsFullReplacement(t *testing.T) {
	action := FileWriteAction(6, "cover", []byte("a\nB\nc\n"), []byte("a\nb\nc\n"))
	require.Equal(t, 3, action.Message["added_lines"])
	require.Equal(t, 3, action.Message["removed_lines"])
	require.Equal(t, false, action.Message["diff_unavailable"])

	same := FileWriteAction(6, "cover", []byte("a\nb\nc\n"), []byte("a\nb\nc\n"))
	require.Equal(t, 0, same.Message["added_lines"])
	require.Equal(t, 0, same.Message["removed_lines"])
}

func TestFileWriteAction_NewFileCountsAddedLines(t *testing.T) {
	action := FileWriteAction(4, "cover", []byte("x\ny\n"), []byte(""))
	require.Equal(t, 2, action.Message["added_lines"])
	require.Equal(t, 0, action.Message["removed_lines"])
	require.Equal(t, false, action.Message["diff_unavailable"])
}

func TestFileWriteAction_NoBeforeContentOmitsLineStats(t *testing.T) {
	action := FileWriteAction(4, "extract", []byte("result"))
	require.NotContains(t, action.Message, "added_lines")
	require.NotContains(t, action.Message, "removed_lines")
}

func TestFileWriteAction_BinaryMarksDiffUnavailable(t *testing.T) {
	action := FileWriteAction(3, "cover", []byte{0x00, 0x01, 0x02}, []byte("text"))
	require.Equal(t, 0, action.Message["added_lines"])
	require.Equal(t, 0, action.Message["removed_lines"])
	require.Equal(t, true, action.Message["diff_unavailable"])
	require.Equal(t, true, action.Message["binary"])
}

func TestFileWriteAction_CountsDiffMarkerContentLines(t *testing.T) {
	action := FileWriteAction(12, "modify", []byte("a\n+++ added\n"), []byte("a\n"))
	require.Equal(t, 1, action.Message["added_lines"])
	require.Equal(t, 0, action.Message["removed_lines"])
}

func TestYakitFile_SerializesWriteLineStats(t *testing.T) {
	client := NewYakitClient("")
	var logs []*YakitLog
	client.send = func(i interface{}) error {
		if log, ok := i.(*YakitLog); ok {
			logs = append(logs, log)
		}
		return nil
	}

	client.YakitFile("/tmp/demo.txt", FileWriteAction(4, "modify", []byte("a\nB\nc\n"), []byte("a\nb\nc\n")))
	require.Len(t, logs, 1)
	require.Equal(t, "file", logs[0].Level)

	var payload map[string]any
	require.NoError(t, json.Unmarshal([]byte(logs[0].Data), &payload))
	require.Equal(t, "WRITE", payload["action"])
	require.Equal(t, "/tmp/demo.txt", payload["path"])
	require.Equal(t, false, payload["is_dir"])
	message, ok := payload["action_message"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, float64(1), message["added_lines"])
	require.Equal(t, float64(1), message["removed_lines"])
}
