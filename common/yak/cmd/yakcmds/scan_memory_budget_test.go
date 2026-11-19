package yakcmds

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestScanProcessMemoryBudget(t *testing.T) {
	require.Equal(t, int64(8)<<30, scanProcessMemoryBudget(10<<30), "small hosts keep the floor")
	require.Equal(t, int64(11)<<30, scanProcessMemoryBudget(32<<30), "a 32GiB host keeps the cap")
	budget24 := scanProcessMemoryBudget(24 << 30)
	require.Greater(t, budget24, int64(9)<<30, "a 24GiB host gets about 42%")
	require.Less(t, budget24, int64(11)<<30, "a 24GiB host stays under 11GiB")
	require.Equal(t, int64(8)<<30, scanProcessMemoryBudget(12<<30), "the floor is 8GiB")
	require.Equal(t, int64(0), scanProcessMemoryBudget(0), "unknown total sets no budget")
	require.Less(t, scanProcessMemoryBudget(8<<30), int64(8<<30), "the floor never exceeds the machine")
}
