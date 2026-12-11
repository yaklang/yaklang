package reify

import (
	"context"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestQueriesOnELFFixture(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("uses /bin/ls")
	}
	ctx := context.Background()
	relocations, err := Relocations(ctx, "/bin/ls")
	require.NoError(t, err)
	require.NotEmpty(t, relocations)
	require.NotEmpty(t, relocations[0].Type)

	dynamic, err := Dynamic(ctx, "/bin/ls")
	require.NoError(t, err)
	require.NotEmpty(t, dynamic.Libraries)
	require.NotEmpty(t, dynamic.Symbols)

	stringsFound, err := Strings(ctx, "/bin/ls", StringOptions{MinLen: 8, Limit: 20})
	require.NoError(t, err)
	require.NotEmpty(t, stringsFound)

	dump, err := Dump(ctx, "/bin/ls", DumpOptions{Section: ".text", MaxBytes: 32})
	require.NoError(t, err)
	require.NotEmpty(t, dump.Lines)

	line, err := Addr2Line(ctx, "/bin/ls", 0x4000)
	require.NoError(t, err)
	require.False(t, line.Found)
	require.Equal(t, "E_NO_DEBUG_INFO", line.Reason)
}
