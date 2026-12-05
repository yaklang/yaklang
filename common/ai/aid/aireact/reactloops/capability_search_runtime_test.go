package reactloops

import (
	"io"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
)

func TestScoreRuntimeToolMatchUsesChineseKeywords(t *testing.T) {
	collector, err := aitool.New(
		"incident_collector",
		aitool.WithDescription("terminal evidence collector"),
		aitool.WithVerboseNameZh("终端取证采集"),
		aitool.WithKeywords([]string{"采集器", "取证", "8765"}),
		aitool.WithSimpleCallback(func(params aitool.InvokeParams, stdout io.Writer, stderr io.Writer) (any, error) {
			return "ok", nil
		}),
	)
	require.NoError(t, err)

	score := scoreRuntimeToolMatch("采集器 只读取证", []string{"采集器", "只读取证"}, collector)
	require.Greater(t, score, 0, "collector aliases must be discoverable through runtime tool match")

	httpTool, err := aitool.New("do_http_request",
		aitool.WithSimpleCallback(func(params aitool.InvokeParams, stdout io.Writer, stderr io.Writer) (any, error) {
			return "ok", nil
		}),
	)
	require.NoError(t, err)
	require.Equal(t, 0, scoreRuntimeToolMatch("采集器 只读取证", []string{"采集器", "只读取证"}, httpTool))
}

func TestScoreRuntimeToolMatchExactNameWins(t *testing.T) {
	collector, err := aitool.New(
		"incident_collector",
		aitool.WithDescription("terminal evidence collector"),
		aitool.WithSimpleCallback(func(params aitool.InvokeParams, stdout io.Writer, stderr io.Writer) (any, error) {
			return "ok", nil
		}),
	)
	require.NoError(t, err)

	exact := scoreRuntimeToolMatch("incident_collector", []string{"incident_collector"}, collector)
	partial := scoreRuntimeToolMatch("collector", []string{"collector"}, collector)
	require.Greater(t, exact, partial)
	require.GreaterOrEqual(t, exact, 50)
}
