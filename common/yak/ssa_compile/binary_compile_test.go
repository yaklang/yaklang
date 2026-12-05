package ssa_compile

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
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

// The artifact frontends register under their own language ids with the binary
// kind. C and Java keep one source entry each; registration does not append to
// the language it decompiles or lifts to.
func TestBinaryFrontendsRegisterArtifactLanguages(t *testing.T) {
	for _, language := range []ssaconfig.Language{ssaconfig.BINARY, ssaconfig.JAR} {
		frontends := ssaapi.LanguageBuilderCreater[language]
		require.Len(t, frontends, 1, "%s must register one frontend", language)
		require.Equal(t, ssaapi.LanguageKindBinary, frontends[0].Kind)
		require.NotNil(t, frontends[0].Compile, "%s must register a compiler", language)
		require.NotNil(t, frontends[0].Match, "%s must register a matcher", language)
	}

	require.Len(t, ssaapi.LanguageBuilderCreater[ssaconfig.C], 1,
		"native compilation must not append a frontend to C")
	require.Len(t, ssaapi.LanguageBuilderCreater[ssaconfig.JAVA], 1,
		"archive decompilation must not append a frontend to Java")

	binaryFrontends := ssaapi.LanguageFrontends(ssaapi.LanguageKindBinary)
	require.Len(t, binaryFrontends, 2)
	require.Equal(t, ssaconfig.BINARY, binaryFrontends[0].Language)
	require.Equal(t, ssaconfig.JAR, binaryFrontends[1].Language)

	builder, ok := ssaapi.BuilderCreatorFor(ssaconfig.JAVA)
	require.True(t, ok, "Java keeps its source builder")
	require.NotNil(t, builder)
	_, ok = ssaapi.BuilderCreatorFor(ssaconfig.BINARY)
	require.False(t, ok, "an artifact frontend has no source builder")
	_, ok = ssaapi.BuilderCreatorFor(ssaconfig.JAR)
	require.False(t, ok, "an artifact frontend has no source builder")
}

func TestRegisterLanguageFrontendReplacesSameKind(t *testing.T) {
	language := ssaconfig.Language("test-frontend")
	t.Cleanup(func() { delete(ssaapi.LanguageBuilderCreater, language) })

	ssaapi.RegisterLanguageFrontend(language, ssaapi.LanguageBuilder{Kind: ssaapi.LanguageKindBinary})
	ssaapi.RegisterLanguageFrontend(language, ssaapi.LanguageBuilder{Kind: ssaapi.LanguageKindBinary})

	frontends := ssaapi.LanguageBuilderCreater[language]
	require.Len(t, frontends, 1, "registering the same kind replaces the earlier entry")
	require.Equal(t, ssaapi.LanguageKindBinary, frontends[0].Kind)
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

	nativeInputs, err := discoverBinaryInputs(ctx, cfg, dir, matchNativeBinary)
	require.NoError(t, err)
	require.Len(t, nativeInputs, 1)
	require.Equal(t, "app", filepath.Base(nativeInputs[0]))
	require.True(t, fileExists(t, elf))

	archiveInputs, err := discoverBinaryInputs(ctx, cfg, dir, matchJavaArchive)
	require.NoError(t, err)
	require.Len(t, archiveInputs, 1)
	require.Equal(t, "sample.jar", filepath.Base(archiveInputs[0]))
}

func TestDiscoverBinaryInputsNoMatch(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "readme.txt"), []byte("hello"), 0o644))
	cfg, err := ssaconfig.NewCLIScanConfig(ssaconfig.WithCodeSourceLocalFile(dir))
	require.NoError(t, err)

	inputs, err := discoverBinaryInputs(ctx, cfg, dir, matchNativeBinary)
	require.NoError(t, err)
	require.Empty(t, inputs)

	programs, _, err := compileNativeBinaries(ctx, cfg, dir)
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

func TestBuildJavaArchiveProgramEndToEnd(t *testing.T) {
	defer isolatedSSADB(t)()

	cfg, err := ssaconfig.NewCLIScanConfig(ssaconfig.WithCodeSourceLocalFile(testJarPath))
	require.NoError(t, err)

	name := "binary-jar-e2e"
	prog, coverage, err := buildJavaArchiveProgram(context.Background(), cfg, testJarPath, name)
	require.NoError(t, err)
	require.NotNil(t, prog)
	require.NotNil(t, coverage)
	require.Greater(t, coverage.Scanned, 0)
	require.False(t, coverage.Partial)
	require.Equal(t, testJarPath, coverage.Input)
	require.Equal(t, string(ssaconfig.JAR), coverage.Language,
		"coverage names the frontend that handled the archive")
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
