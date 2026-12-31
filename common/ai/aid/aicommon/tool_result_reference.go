package aicommon

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/yaklang/yaklang/common/ai/aid/aitool"
)

const (
	observationPrefix = "OBSERVATIONS:\n"
	maxVerbatimBytes  = 30000
	maxVerbatimLines  = 2048
)

// References are confined to the visible canonical preview. Never follow
// artifact paths or recover hidden bytes from a pre-shrink result.
func visibleToolBody(result *aitool.ToolResult, prefix string) string {
	if result == nil || !result.Success || result.Error != "" || result.ExecutionStatus == aitool.ToolExecutionStatusFailed ||
		len(result.Images) != 0 || result.ShrinkResult != "" || result.ShrinkSimilarResult != "" {
		return ""
	}
	data, _ := result.Data.(string)
	if !strings.HasPrefix(data, prefix) || !isCanonicalToolResultData(data) {
		return ""
	}
	end := strings.LastIndex(data, "\n\nARTIFACT:\n")
	if end < len(prefix) || end < strings.LastIndex(data, "\n\nHINT:\n") {
		return ""
	}
	body := data[len(prefix):end]
	if !utf8.ValidString(body) {
		return ""
	}
	return body
}

// VisibleResultJSON also works after checkpoint restoration. Only a complete
// JSON document in RESULT is eligible, never a substring of a log.
func VisibleResultJSON(result *aitool.ToolResult) string {
	body := visibleToolBody(result, "RESULT:\n")
	if !json.Valid([]byte(body)) {
		return ""
	}
	return body
}

// VisibleVerbatimLines shares exact boundaries between display and copying.
// Keep line endings, including CRLF, but do not invent a line after a final LF.
func VisibleVerbatimLines(result *aitool.ToolResult) []string {
	if result == nil || result.ID <= 0 || result.VerbatimText == "" || len(result.VerbatimText) > maxVerbatimBytes ||
		visibleToolBody(result, observationPrefix) != result.VerbatimText {
		return nil
	}
	lines := strings.SplitAfterN(result.VerbatimText, "\n", maxVerbatimLines+1)
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > maxVerbatimLines {
		return nil
	}
	return lines
}

func numberedVerbatim(result *aitool.ToolResult) string {
	lines := VisibleVerbatimLines(result)
	if len(lines) == 0 {
		return ""
	}
	var out strings.Builder
	fmt.Fprintf(&out, "OBSERVATIONS:\n[ID %d, relative lines]\n", result.ID)
	for i, line := range lines {
		fmt.Fprintf(&out, "%d│%s", i+1, line)
	}
	out.WriteString(result.Data.(string)[len(observationPrefix)+len(result.VerbatimText):])
	return out.String()
}
