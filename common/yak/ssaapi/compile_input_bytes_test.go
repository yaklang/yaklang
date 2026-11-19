package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestCompileInputBytesDecidesLargeProject(t *testing.T) {
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile)
	require.NoError(t, err)
	wrapped := &Config{Config: cfg}
	wrapped.SetCompileProjectBytes((&ScanResult{HandlerTotal: 7767}).CompileInputBytes())
	require.Equal(t, int64(7767*8192), wrapped.GetCompileProjectBytes())
	decision := wrapped.resolveASTBuildWindow(8)
	require.True(t, decision.largeProject)
	require.True(t, decision.largeProject, "a 7.7k-file project must be large")
	require.Equal(t, 8, decision.window, "the window is clamped to the concurrency")
	// The GC decision also needs a deferred-build language frontend, which this
	// fixture does not register; resolveCompileProjectGCPercent is covered by
	// the existing test file.

	smallCfg, err := ssaconfig.New(ssaconfig.ModeSSACompile)
	require.NoError(t, err)
	small := &Config{Config: smallCfg}
	small.SetCompileProjectBytes((&ScanResult{HandlerTotal: 12, HandlerBytes: 4096}).CompileInputBytes())
	require.Equal(t, int64(4096), small.GetCompileProjectBytes())
	require.False(t, small.resolveASTBuildWindow(8).largeProject)
}
