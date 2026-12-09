package reify_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify"
)

const formatSource = `
#include <stdio.h>
int main(void) {
    char buf[64];
    snprintf(buf, sizeof buf, "%s=%d", "alpha", 42);
    printf("hello %s\n", "alpha");
    return 0;
}
`

func buildFormatBinary(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc is not installed")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "format.c")
	require.NoError(t, os.WriteFile(src, []byte(formatSource), 0o644))
	bin := filepath.Join(dir, "format")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	cmd := exec.Command("gcc", "-O0", "-fno-pie", "-no-pie", "-fno-stack-protector", "-o", bin, src)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("cannot compile test binary: %v\n%s", err, out)
	}
	return bin
}

// TestFormatCallsExpandsArguments pairs each printf-family call with its format
// string and the values the caller passes, so a caller does not have to decode
// the argument registers itself.
func TestFormatCallsExpandsArguments(t *testing.T) {
	bin := buildFormatBinary(t)
	artifact, _, err := reify.Inspect(context.Background(), bin)
	require.NoError(t, err)
	defer artifact.Close()

	calls, err := reify.FormatCalls(context.Background(), artifact, "main")
	require.NoError(t, err)
	require.NotEmpty(t, calls)

	byCallee := map[string]reify.FormatCall{}
	for _, call := range calls {
		byCallee[call.CalleeName] = call
	}

	snprintfCall, ok := byCallee["snprintf"]
	require.True(t, ok, "calls = %+v", calls)
	require.Equal(t, "%s=%d", snprintfCall.Format)
	require.Len(t, snprintfCall.Arguments, 2)
	require.Equal(t, "alpha", snprintfCall.Arguments[0].Text)
	require.True(t, snprintfCall.Arguments[0].Resolved)
	require.Equal(t, uint64(42), snprintfCall.Arguments[1].Value)
	require.Equal(t, "%s", snprintfCall.Arguments[0].Directive)
	require.Equal(t, "%d", snprintfCall.Arguments[1].Directive)
	require.Equal(t, "alpha=42", snprintfCall.Expansion)
	require.Equal(t, "alpha=42", snprintfCall.BuiltCommand)

	printfCall, ok := byCallee["printf"]
	require.True(t, ok, "calls = %+v", calls)
	require.Equal(t, "hello %s\n", printfCall.Format)
	require.Len(t, printfCall.Arguments, 1)
	require.Equal(t, "hello alpha", printfCall.Expansion)
	require.Empty(t, printfCall.BuiltCommand, "printf does not build a buffer")
}
