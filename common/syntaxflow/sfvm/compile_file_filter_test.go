package sfvm

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCompileRejectsInvalidFileFilterRegex(t *testing.T) {
	for _, tc := range []struct {
		name string
		rule string
	}{
		{"content", `${*.txt}.pattern_regex(/(abc/) as $hit`},
		{"named argument", `${*.txt}.regexp(match: /(abc/) as $hit`},
		{"negative argument", `${*.txt}.pattern_regex_not(/abc/, /(abc/) as $hit`},
		{"path", `${/(abc/}.regexp(/abc/) as $hit`},
		{"chained", `$input.regexp(/(abc/) as $hit`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frame, err := NewSyntaxFlowVirtualMachine().Compile("* as $input\n" + tc.rule)
			require.Nil(t, frame)
			require.ErrorContains(t, err, "invalid file filter regular expression")
			column := strings.Index(tc.rule, `/(abc/`) + 1
			require.ErrorContains(t, err, fmt.Sprintf("line 2:%d", column))
			require.ErrorContains(t, err, `"(abc"`)
		})
	}
}

func TestCompileFileFilterRegexKeepsRegexp2Fallback(t *testing.T) {
	frame, err := NewSyntaxFlowVirtualMachine().Compile(`${*.txt}.regexp(/foo(?=bar)/) as $hit`)
	require.NoError(t, err)
	require.NotNil(t, frame)
}

func TestCompileBuiltinWebSocketUIFilter(t *testing.T) {
	content, err := os.ReadFile("../sfbuildin/buildin/general/insecure-api/detect-insecure-websocket.sf")
	require.NoError(t, err)
	frame, err := NewSyntaxFlowVirtualMachine().Compile(string(content))
	require.NoError(t, err)

	var pattern string
	for _, code := range frame.Codes {
		if code.OpCode == OpFileFilterReg && len(code.Values) == 1 && strings.Contains(code.Values[0], "plaintextUrl") {
			pattern = code.Values[0]
			break
		}
	}
	require.NotEmpty(t, pattern)
	filter, err := regexp.Compile(pattern)
	require.NoError(t, err)
	require.True(t, filter.MatchString("界面提示"))
	require.True(t, filter.MatchString("plaintextUrl"))
	require.False(t, filter.MatchString("ordinary text"))
}
