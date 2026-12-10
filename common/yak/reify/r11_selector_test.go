package reify_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
)

// TestR11FunctionAddressSelector pins the engine contract the functions listing
// relies on: every recovered boundary is selectable by its bare hexadecimal
// address, so a caller that filters by address does not have to page the whole
// list first. The external listing layer owns the --filter spelling; this test
// only proves the engine side resolves 0xcf3a0 without a limit.
func TestR11FunctionAddressSelector(t *testing.T) {
	artifact := r11Binary(t, "REIFY_R11_SUNSHINE")
	boundaries, _, err := asm2lowir.Discover(artifact, asm2lowir.WithAll())
	require.NoError(t, err)
	found := false
	for _, boundary := range boundaries {
		if boundary.Address == 0xcf3a0 {
			found = true
		}
	}
	require.True(t, found, "0xcf3a0 must be a recovered boundary")

	for _, selector := range []string{"0xcf3a0", "sub_0xcf3a0", "@0xcf3a0"} {
		parsed, err := asm2lowir.Parse(context.Background(), artifact, asm2lowir.WithFunction(selector))
		require.NoError(t, err, selector)
		require.NotNil(t, parsed.IR, selector)
		require.Len(t, parsed.IR.Functions, 1, selector)
		require.Equal(t, uint64(0xcf3a0), parsed.IR.Functions[0].Address, selector)
		require.Equal(t, "sub_0xcf3a0", parsed.IR.Functions[0].Name, selector)
	}

	_, err = asm2lowir.Parse(context.Background(), artifact, asm2lowir.WithFunction("0xdeadbeef"))
	require.Error(t, err)
	require.Contains(t, err.Error(), "not a recovered boundary")
}
