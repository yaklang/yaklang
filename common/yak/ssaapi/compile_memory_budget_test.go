package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestCompileMemoryBudgetBytesBoundsTotal(t *testing.T) {
	require.Equal(t, int64(6)<<30, compileMemoryBudgetBytes(8<<30), "a small host keeps the floor")
	require.Equal(t, int64(6)<<30, compileMemoryBudgetBytes(10<<30), "60% of a mid host")
	require.Equal(t, int64(10)<<30, compileMemoryBudgetBytes(64<<30), "large hosts keep the cap")
	require.Equal(t, int64(0), compileMemoryBudgetBytes(0), "unknown total stays unset")

	for _, total := range []int64{8 << 30, 20 << 30, 32 << 30, 64 << 30, 512 << 30} {
		budget := compileMemoryBudgetBytes(total)
		require.Less(t, budget, total, "the budget must leave room for non-Go memory")
	}
}

func TestCompileMemoryBudgetOnlyForLargeProjects(t *testing.T) {
	base, err := ssaconfig.New(ssaconfig.ModeSSACompile)
	require.NoError(t, err)
	cfg := &Config{Config: base}
	cfg.SetCompileProjectBytes(largeProjectByteCap - 1)
	require.Nil(t, cfg.applyCompileMemoryBudget(), "small projects keep the runtime default")

	cfg.SetCompileProjectBytes(64 << 20)
	restore := cfg.applyCompileMemoryBudget()
	require.NotNil(t, restore)
	restore()
}
