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

const liteSource = `
int lite_counter(int x) { return x * 3 + 1; }
int main(int argc, char **argv) { return lite_counter(argc); }
`

// buildLiteBinary compiles a small ELF with a symbol table so a lite open has
// something to skip.
func buildLiteBinary(t *testing.T) string {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("the lite profile test uses an ELF binary")
	}
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc is not installed")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "lite.c")
	require.NoError(t, os.WriteFile(src, []byte(liteSource), 0o644))
	bin := filepath.Join(dir, "lite")
	out, err := exec.Command("gcc", "-O0", "-g", "-o", bin, src).CombinedOutput()
	if err != nil {
		t.Skipf("cannot compile fixture: %v\n%s", err, out)
	}
	return bin
}

func TestInspectLiteSkipsSymbolsAndRelocations(t *testing.T) {
	path := buildLiteBinary(t)
	full, _, err := reify.Inspect(context.Background(), path)
	require.NoError(t, err)
	defer full.Close()
	require.NotEmpty(t, full.Image.Symbols, "the full profile must read the symbol table")

	lite, _, err := reify.Inspect(context.Background(), path,
		reify.WithSkipSymbols(), reify.WithSkipRelocations(), reify.WithSkipDebug())
	require.NoError(t, err)
	defer lite.Close()

	require.Empty(t, lite.Image.Symbols, "the lite profile read the symbol table")
	require.Empty(t, lite.Image.Relocations, "the lite profile read relocations")
	require.Equal(t, len(full.Image.Sections), len(lite.Image.Sections))
	require.Equal(t, full.Image.Entry, lite.Image.Entry)
	require.Equal(t, full.Target, lite.Target)
	require.NotNil(t, lite.Hints, "boundary hints stay: they decide which sections are executable")
	require.Nil(t, lite.DWARF, "the lite profile parsed DWARF")
	fullInfos, liteInfos := full.SectionInfos(), lite.SectionInfos()
	for index := range fullInfos {
		require.Equal(t, fullInfos[index].Executable, liteInfos[index].Executable,
			"section %s changed its executable flag", fullInfos[index].Name)
	}
}

func TestInspectLiteKeepsLanguageByDefault(t *testing.T) {
	path := buildLiteBinary(t)
	lite, _, err := reify.Inspect(context.Background(), path, reify.WithSkipSymbols())
	require.NoError(t, err)
	defer lite.Close()
	require.NotNil(t, lite.Language, "language detection must stay unless explicitly skipped")
}
