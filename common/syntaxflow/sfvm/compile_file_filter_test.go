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

func TestFileFilterVisitorPublicSignatures(t *testing.T) {
	visitor := NewSyntaxFlowVisitor()
	named, positional := visitor.VisitFileFilterContentMethodParam(nil)
	require.Empty(t, named)
	require.Empty(t, positional)
	value := visitor.VisitFileFilterContentMethodParamValue(nil)
	require.Empty(t, value)
}

func TestFileFilterPreservesRegexLiteral(t *testing.T) {
	const pattern = `"\x28"`
	for _, rule := range []string{
		"${*.txt}.regexp(/" + pattern + "/) as $hit",
		"* as $input\n$input.regexp(/" + pattern + "/) as $hit",
	} {
		frame, err := NewSyntaxFlowVirtualMachine().Compile(rule)
		require.NoError(t, err)
		var patterns []string
		for _, code := range frame.Codes {
			if code.OpCode == OpFileFilterReg {
				patterns = append(patterns, code.Values...)
			}
		}
		require.Equal(t, []string{pattern}, patterns)
		re, err := regexp.Compile(patterns[0])
		require.NoError(t, err)
		require.True(t, re.MatchString(`"("`))
		require.False(t, re.MatchString("("))
	}
}

func TestCompileBuiltinWebSocketUIFilter(t *testing.T) {
	content, err := os.ReadFile("../sfbuildin/buildin/general/insecure-api/detect-insecure-websocket.sf")
	require.NoError(t, err)
	frame, err := NewSyntaxFlowVirtualMachine().Compile(string(content))
	require.NoError(t, err)

	var fieldPattern, messagePattern string
	for _, code := range frame.Codes {
		if code.OpCode != OpFileFilterReg || len(code.Values) != 1 {
			continue
		}
		pattern := code.Values[0]
		if strings.Contains(pattern, "plaintextUrl") {
			fieldPattern = pattern
		}
		if strings.Contains(pattern, `\x{4E00}`) {
			messagePattern = pattern
		}
	}
	require.NotEmpty(t, fieldPattern)
	require.NotEmpty(t, messagePattern)
	for _, tc := range []struct{ pattern, line string }{
		{fieldPattern, `"plaintextUrl": "ws://example"`},
		{messagePattern, `"界面提示 ws://example"`},
		{messagePattern, `"ws://example 仅用于示例"`},
	} {
		filter, err := regexp.Compile(tc.pattern)
		require.NoError(t, err)
		require.Contains(t, filter.FindString(tc.line), "ws://")
		require.False(t, filter.MatchString(`new WebSocket("ws://example/服务"); // 连接服务`))
	}
}
