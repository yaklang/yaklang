package reify_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify"
)

const configSource = `
#include <stdio.h>
#include <stdlib.h>

static int load_file(const char *path) {
    FILE *fp = fopen(path, "r");
    if (!fp) return -1;
    fclose(fp);
    return 0;
}

int config_system(void) {
    const char *override = getenv("APP_CONFIG_SYSTEM");
    if (override) return load_file(override);
    return load_file("/etc/app.conf");
}

int config_global(void) {
    const char *override = getenv("APP_CONFIG_GLOBAL");
    if (override) return load_file(override);
    return load_file("~/.apprc");
}

int main(void) {
    printf("not a path\n");
    config_system();
    config_global();
    return 0;
}
`

func buildConfigBinary(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc is not installed")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "config.c")
	require.NoError(t, os.WriteFile(src, []byte(configSource), 0o644))
	bin := filepath.Join(dir, "config")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	cmd := exec.Command("gcc", "-O0", "-fno-pie", "-no-pie", "-fno-stack-protector", "-o", bin, src)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("cannot compile test binary: %v\n%s", err, out)
	}
	return bin
}

// TestConfigPathsFindsFilesAndOverrides checks that the configuration stack is
// reported with the function that reads each file and the environment variable
// that overrides it.
func TestConfigPathsFindsFilesAndOverrides(t *testing.T) {
	binary := buildConfigBinary(t)
	artifact, _, err := reify.Inspect(context.Background(), binary)
	require.NoError(t, err)
	defer func() { _ = artifact.Close() }()

	paths, err := reify.ConfigPaths(context.Background(), artifact)
	require.NoError(t, err)
	require.Len(t, paths, 2)

	system := paths[0]
	require.Equal(t, "/etc/app.conf", system.Path)
	require.Equal(t, "config_system", system.FunctionName)
	require.Equal(t, []string{"APP_CONFIG_SYSTEM"}, system.Env)
	require.Equal(t, "system", system.Scope)
	require.Equal(t, 1, system.Rank)

	global := paths[1]
	require.Equal(t, "~/.apprc", global.Path)
	require.Equal(t, "config_global", global.FunctionName)
	require.Equal(t, []string{"APP_CONFIG_GLOBAL"}, global.Env)
	require.Equal(t, "user", global.Scope)
	require.Equal(t, 2, global.Rank)

	for _, path := range paths {
		require.NotContains(t, path.Path, "not a path")
		require.NotEmpty(t, path.Address)
		require.NotEmpty(t, path.Function)
	}
}

// TestConfigPathsIgnoresEnvironmentNames keeps a bare variable name such as
// APP_CONFIG_SYSTEM out of the file list.
func TestConfigPathsIgnoresEnvironmentNames(t *testing.T) {
	binary := buildConfigBinary(t)
	artifact, _, err := reify.Inspect(context.Background(), binary)
	require.NoError(t, err)
	defer func() { _ = artifact.Close() }()

	paths, err := reify.ConfigPaths(context.Background(), artifact)
	require.NoError(t, err)
	for _, path := range paths {
		require.True(t, strings.HasPrefix(path.Path, "/") || strings.HasPrefix(path.Path, "~"))
		require.NotEqual(t, "APP_CONFIG_SYSTEM", path.Path)
	}
}
