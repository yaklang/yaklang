package ssa_compile

import (
	"context"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

const testJarPath = "../ssaapi/test/ssatest/testfile/test.jar"

// isolatedSSADB points the SSA database at a fresh file so a test never writes
// to the developer database. The previous database is restored on cleanup.
func isolatedSSADB(t *testing.T) func() {
	t.Helper()
	database, err := consts.CreateSSAProjectDatabase(consts.SQLiteExtend, filepath.Join(t.TempDir(), "ssa.db"))
	require.NoError(t, err)
	oldSSA := ssadb.GetDB()
	oldProject := consts.GetGormSSAProjectDataBase()
	ssadb.SetDB(database)
	consts.SetGormSSAProjectDatabase(database)
	return func() {
		ssadb.SetDB(oldSSA)
		consts.SetGormSSAProjectDatabase(oldProject)
		_ = database.Close()
	}
}

func minimalELFFile(t *testing.T, dir, name string) string {
	t.Helper()
	raw := make([]byte, 64)
	copy(raw, []byte{0x7f, 'E', 'L', 'F', 2, 1, 1})
	binary.LittleEndian.PutUint16(raw[16:], 2)  // ET_EXEC
	binary.LittleEndian.PutUint16(raw[18:], 62) // EM_X86_64
	binary.LittleEndian.PutUint32(raw[20:], 1)  // EV_CURRENT
	binary.LittleEndian.PutUint64(raw[24:], 0x401000)
	binary.LittleEndian.PutUint16(raw[52:], 64)
	binary.LittleEndian.PutUint16(raw[58:], 64)
	path := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(path, raw, 0o644))
	return path
}

func TestMatchJavaArchive(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	require.True(t, fileExists(t, testJarPath))
	matched, err := matchJavaArchive(ctx, testJarPath)
	require.NoError(t, err)
	require.True(t, matched)

	// A .jar suffix alone is not enough: the zip magic must be present.
	fake := filepath.Join(dir, "fake.jar")
	require.NoError(t, os.WriteFile(fake, []byte("not a zip"), 0o644))
	matched, err = matchJavaArchive(ctx, fake)
	require.NoError(t, err)
	require.False(t, matched)

	// A real zip without a Java suffix is not claimed by this sub-type.
	zipLike := filepath.Join(dir, "data.zip")
	require.NoError(t, os.WriteFile(zipLike, []byte{'P', 'K', 3, 4, 0, 0}, 0o644))
	matched, err = matchJavaArchive(ctx, zipLike)
	require.NoError(t, err)
	require.False(t, matched)
}

func TestMatchNativeBinary(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	elf := minimalELFFile(t, dir, "sample")
	matched, err := matchNativeBinary(ctx, elf)
	require.NoError(t, err)
	require.True(t, matched)

	text := filepath.Join(dir, "notes.txt")
	require.NoError(t, os.WriteFile(text, []byte("plain text"), 0o644))
	matched, err = matchNativeBinary(ctx, text)
	require.NoError(t, err)
	require.False(t, matched)
}

func TestPrepareJavaArchiveDecompilesToDirectory(t *testing.T) {
	ctx := context.Background()
	prepared, err := prepareJavaArchive(ctx, testJarPath)
	require.NoError(t, err)
	require.NotNil(t, prepared.Cleanup)
	t.Cleanup(prepared.Cleanup)

	require.Equal(t, ssaconfig.JAVA, prepared.Language)
	require.NotEmpty(t, prepared.LocalDir)

	var javaFiles []string
	require.NoError(t, filepath.WalkDir(prepared.LocalDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		require.Equal(t, ".java", strings.ToLower(filepath.Ext(path)))
		content, readErr := os.ReadFile(path)
		require.NoError(t, readErr)
		require.NotEmpty(t, strings.TrimSpace(string(content)))
		javaFiles = append(javaFiles, path)
		return nil
	}))
	require.NotEmpty(t, javaFiles, "the decompiler must materialize Java source")

	dir := prepared.LocalDir
	prepared.Cleanup()
	_, statErr := os.Stat(dir)
	require.True(t, os.IsNotExist(statErr), "cleanup removes the temporary tree")
}

func TestDiscoverBinaryInputsFromDirectory(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	elf := minimalELFFile(t, dir, "app")
	jar := filepath.Join(dir, "lib")
	require.NoError(t, os.MkdirAll(jar, 0o755))
	require.NoError(t, copyFile(testJarPath, filepath.Join(jar, "sample.jar")))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "readme.txt"), []byte("hello"), 0o644))

	cfg, err := ssaconfig.NewCLIScanConfig(ssaconfig.WithCodeSourceLocalFile(dir))
	require.NoError(t, err)

	inputs, err := discoverBinaryInputs(ctx, cfg, dir)
	require.NoError(t, err)
	require.Len(t, inputs, 2)

	bySubtype := map[string]string{}
	for _, input := range inputs {
		bySubtype[input.Subtype] = filepath.Base(input.Path)
	}
	require.Equal(t, "app", bySubtype[binarySubtypeNative])
	require.Equal(t, "sample.jar", bySubtype[binarySubtypeJavaArchive])
	require.True(t, fileExists(t, elf))
}

func TestDiscoverBinaryInputsNoMatch(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "readme.txt"), []byte("hello"), 0o644))
	cfg, err := ssaconfig.NewCLIScanConfig(ssaconfig.WithCodeSourceLocalFile(dir))
	require.NoError(t, err)

	inputs, err := discoverBinaryInputs(ctx, cfg, dir)
	require.NoError(t, err)
	require.Empty(t, inputs)

	programs, err := compileBinaryProject(ctx, cfg, dir)
	require.ErrorIs(t, err, ssaapi.ErrNoFoundCompiledFile)
	require.Empty(t, programs)
}

func TestBinaryProgramNameIsUniqueAndSanitized(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "tree")
	require.NoError(t, os.MkdirAll(target, 0o755))

	used := map[string]struct{}{}
	first := binaryProgramName("base", target, filepath.Join(target, "a", "app"), used)
	second := binaryProgramName("base", target, filepath.Join(target, "b", "app"), used)
	require.Equal(t, "base-binary-a.app", first)
	require.Equal(t, "base-binary-b.app", second)
	require.NotEqual(t, first, second)

	// A file target uses the file name, not its absolute path.
	file := filepath.Join(dir, "tool")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o644))
	used = map[string]struct{}{}
	require.Equal(t, "base-binary-tool", binaryProgramName("base", file, file, used))
}

func TestBuildNativeBinaryProgramEndToEnd(t *testing.T) {
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc is not installed")
	}
	defer isolatedSSADB(t)()

	dir := t.TempDir()
	source := filepath.Join(dir, "demo.c")
	require.NoError(t, os.WriteFile(source, []byte(`
#include <stdio.h>
int helper(int x) { return x + 1; }
int main(void) { printf("%d\n", helper(41)); return 0; }
`), 0o644))
	bin := filepath.Join(dir, "demo")
	build := exec.Command("gcc", "-O0", "-fno-pie", "-no-pie", "-fno-stack-protector", "-o", bin, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Skipf("cannot build demo: %v\n%s", err, output)
	}

	cfg, err := ssaconfig.NewCLIScanConfig(ssaconfig.WithCodeSourceLocalFile(bin))
	require.NoError(t, err)

	name := "binary-native-e2e"
	prog, err := buildNativeBinaryProgram(context.Background(), cfg, bin, name)
	require.NoError(t, err)
	require.NotNil(t, prog)
	require.Equal(t, ssaconfig.FrontendKindBinary, prog.GetFrontendKind())
	require.Equal(t, name, prog.GetProgramName())

	result, err := prog.SyntaxFlowWithError("helper(* as $args) as $call")
	require.NoError(t, err)
	calls, ok := result.GetSFResult().SymbolTable.Get("call")
	require.True(t, ok, "the lifted program must expose the recovered helper call")
	require.GreaterOrEqual(t, len(calls), 1)
}

func TestBuildJavaArchiveProgramEndToEnd(t *testing.T) {
	defer isolatedSSADB(t)()

	cfg, err := ssaconfig.NewCLIScanConfig(ssaconfig.WithCodeSourceLocalFile(testJarPath))
	require.NoError(t, err)

	name := "binary-jar-e2e"
	prog, err := buildJavaArchiveProgram(context.Background(), cfg, testJarPath, name)
	require.NoError(t, err)
	require.NotNil(t, prog)
	require.Equal(t, ssaconfig.FrontendKindBinary, prog.GetFrontendKind())
	require.Equal(t, ssaconfig.JAVA, prog.GetLanguage())
	require.Equal(t, name, prog.GetProgramName())
	require.NotEmpty(t, prog.Program.Funcs, "the decompiled archive must produce functions")
}

func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, data, 0o644)
}

func fileExists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Stat(path)
	return err == nil
}
