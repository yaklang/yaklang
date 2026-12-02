package yaklib

import (
	"bytes"
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestYakitMessageGeneratorPreservesEnvelope(t *testing.T) {
	for _, fixture := range []struct {
		name  string
		kind  string
		value interface{}
	}{
		{name: "log", kind: "log", value: &YakitLog{Level: "json-risk", Data: "证据 <&> \u2028 \x80\n\"\\", Timestamp: 123}},
		{name: "progress", kind: "progress", value: &YakitProgress{Id: "fixture", Progress: 0.5}},
		{name: "status", kind: "status-card", value: &YakitStatusCard{Id: "fixture", Data: "working", Tags: []string{"audit"}}},
		{name: "typed nil", kind: "log", value: (*YakitLog)(nil)},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			content, err := json.Marshal(fixture.value)
			require.NoError(t, err)
			expected, err := json.Marshal(&YakitMessage{Type: fixture.kind, Content: content})
			require.NoError(t, err)
			raw, err := YakitMessageGenerator(fixture.value)
			require.NoError(t, err)
			require.Equal(t, expected, raw)
		})
	}

	_, err := YakitMessageGenerator(&YakitProgress{Progress: math.NaN()})
	var unsupportedValue *json.UnsupportedValueError
	require.ErrorAs(t, err, &unsupportedValue)
	_, err = YakitMessageGenerator(make(chan string))
	var unsupportedType *json.UnsupportedTypeError
	require.ErrorAs(t, err, &unsupportedType)
	_, err = YakitMessageGenerator("unsupported message")
	require.ErrorContains(t, err, "unknown type: string")
}

func TestYakitLogPreservesUnicodeDuringDelivery(t *testing.T) {
	for _, fixture := range []struct {
		name    string
		data    string
		preview string
	}{
		{name: "under byte limit", data: strings.Repeat("界", 85), preview: strings.Repeat("界", 85)},
		{name: "over byte limit with fewer than 100 runes", data: strings.Repeat("界", 86), preview: strings.Repeat("界", 86)},
		{name: "truncated Unicode", data: strings.Repeat("界", 100) + "尾", preview: strings.Repeat("界", 100) + "..."},
		{name: "truncated ASCII", data: strings.Repeat("a", 257), preview: strings.Repeat("a", 100) + "..."},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			var diagnostics bytes.Buffer
			logger := log.NewLogger("yakit-output-fixture").SetLevel("info").SetOutput(&diagnostics)
			var received *ypb.ExecResult
			client := NewVirtualYakitClientWithRuntimeID(func(result *ypb.ExecResult) error {
				received = result
				return nil
			}, "fixture-runtime")
			client.SetYakLog(&YakLogger{Logger: logger})

			require.NoError(t, client.YakitLog("info", fixture.data))
			require.NotNil(t, received)
			require.True(t, received.GetIsMessage())
			require.Equal(t, "fixture-runtime", received.GetRuntimeID())
			var envelope YakitMessage
			require.NoError(t, json.Unmarshal(received.GetMessage(), &envelope))
			require.Equal(t, "log", envelope.Type)
			var entry YakitLog
			require.NoError(t, json.Unmarshal(envelope.Content, &entry))
			require.Equal(t, "info", entry.Level)
			require.Equal(t, fixture.data, entry.Data)
			require.True(t, strings.HasSuffix(strings.TrimSpace(diagnostics.String()), " "+fixture.preview), "unexpected preview: %q", diagnostics.String())
		})
	}
}

func TestMarshalYakitOutputReadsExistingMessages(t *testing.T) {
	const data = "证据 <&> \u2028\n\"\\"
	message := NewYakitLogExecResult("json-risk", data)
	level, content := MarshalYakitOutput(message)
	require.Equal(t, "json-risk", level)
	require.Equal(t, data, content)
	clear(message.Message)
	require.Equal(t, "json-risk", level)
	require.Equal(t, data, content)

	raw := &ypb.ExecResult{Raw: []byte{0, 255}, Progress: 0.25}
	expected, err := json.Marshal(raw)
	require.NoError(t, err)
	level, content = MarshalYakitOutput(raw)
	require.Equal(t, "json", level)
	require.Equal(t, string(expected), content)

	level, content = MarshalYakitOutput((*ypb.ExecResult)(nil))
	require.Equal(t, "json", level)
	require.Equal(t, "null", content)

	message = NewYakitLogExecResult("json-risk", data)
	message.Progress = float32(math.NaN())
	level, content = MarshalYakitOutput(message)
	require.Empty(t, level)
	require.Empty(t, content)
}

func TestMarshalYakitOutputPreservesPlainText(t *testing.T) {
	for _, value := range []any{"正常\xff\n", []byte("正常\xff\n")} {
		level, content := MarshalYakitOutput(value)
		require.Equal(t, "info", level)
		require.Equal(t, "正常\\xff\n", content)
	}
}
