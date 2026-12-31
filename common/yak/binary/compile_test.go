package binary

import (
	"context"
	encbinary "encoding/binary"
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
	"github.com/yaklang/yaklang/common/yak/syntaxflow_scan"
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
	encbinary.LittleEndian.PutUint16(raw[16:], 2)  // ET_EXEC
	encbinary.LittleEndian.PutUint16(raw[18:], 62) // EM_X86_64
	encbinary.LittleEndian.PutUint32(raw[20:], 1)  // EV_CURRENT
	encbinary.LittleEndian.PutUint64(raw[24:], 0x401000)
	encbinary.LittleEndian.PutUint16(raw[52:], 64)
	encbinary.LittleEndian.PutUint16(raw[58:], 64)
	path := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(path, raw, 0o644))
	return path
}

func TestMatchJavaArchive(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	require.True(t, fileExists(t, testJarPath))
	matched, err := MatchJavaArchive(ctx, testJarPath)
	require.NoError(t, err)
	require.True(t, matched)

	// A .jar suffix alone is not enough: the zip magic must be present.
	fake := filepath.Join(dir, "fake.jar")
	require.NoError(t, os.WriteFile(fake, []byte("not a zip"), 0o644))
	matched, err = MatchJavaArchive(ctx, fake)
	require.NoError(t, err)
	require.False(t, matched)

	// A real zip without a Java suffix is not claimed by this sub-type.
	zipLike := filepath.Join(dir, "data.zip")
	require.NoError(t, os.WriteFile(zipLike, []byte{'P', 'K', 3, 4, 0, 0}, 0o644))
	matched, err = MatchJavaArchive(ctx, zipLike)
	require.NoError(t, err)
	require.False(t, matched)
}

func TestMatchNativeBinary(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	elf := minimalELFFile(t, dir, "sample")
	matched, err := MatchNative(ctx, elf)
	require.NoError(t, err)
	require.True(t, matched)

	text := filepath.Join(dir, "notes.txt")
	require.NoError(t, os.WriteFile(text, []byte("plain text"), 0o644))
	matched, err = MatchNative(ctx, text)
	require.NoError(t, err)
	require.False(t, matched)
}

// The artifact frontends register under their own language ids in the binary
// registry. C and Java keep their source builder; registration does not append
// to the language it decompiles or lifts to.
func TestBinaryFrontendsRegisterArtifactLanguages(t *testing.T) {
	for _, language := range []ssaconfig.Language{ssaconfig.BINARY, ssaconfig.JAR} {
		frontend, ok := ssaapi.BinaryFrontends[language]
		require.True(t, ok, "%s must register one frontend", language)
		require.NotNil(t, frontend.Compile, "%s must register a compiler", language)
		require.NotNil(t, frontend.Match, "%s must register a matcher", language)
	}

	require.NotContains(t, ssaapi.LanguageBuilderCreater, ssaconfig.BINARY,
		"native compilation must not add a source builder")
	require.NotContains(t, ssaapi.LanguageBuilderCreater, ssaconfig.JAR,
		"archive decompilation must not add a source builder")
	require.NotNil(t, ssaapi.LanguageBuilderCreater[ssaconfig.C])
	require.NotNil(t, ssaapi.LanguageBuilderCreater[ssaconfig.JAVA])

	require.Equal(t, []ssaconfig.Language{ssaconfig.BINARY, ssaconfig.JAR},
		ssaapi.SortedBinaryFrontendLanguages())

	builder, ok := ssaapi.BuilderCreatorFor(ssaconfig.JAVA)
	require.True(t, ok, "Java keeps its source builder")
	require.NotNil(t, builder)
	_, ok = ssaapi.BuilderCreatorFor(ssaconfig.BINARY)
	require.False(t, ok, "an artifact frontend has no source builder")
	_, ok = ssaapi.BuilderCreatorFor(ssaconfig.JAR)
	require.False(t, ok, "an artifact frontend has no source builder")
}

func TestRegisterBinaryFrontendReplacesSameLanguage(t *testing.T) {
	language := ssaconfig.Language("test-frontend")
	t.Cleanup(func() { delete(ssaapi.BinaryFrontends, language) })

	ssaapi.RegisterBinaryFrontend(language, ssaapi.BinaryFrontend{
		Match: func(context.Context, string) (bool, error) { return false, nil },
	})
	ssaapi.RegisterBinaryFrontend(language, ssaapi.BinaryFrontend{
		Compile: func(context.Context, *ssaconfig.Config, string, ...ssaconfig.Option) ([]*ssaapi.Program, []ssaconfig.InputCoverage, error) {
			return nil, nil, nil
		},
	})

	frontend, ok := ssaapi.BinaryFrontends[language]
	require.True(t, ok)
	require.Nil(t, frontend.Match, "registering the same language replaces the earlier frontend")
	require.NotNil(t, frontend.Compile)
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

	nativeInputs, err := discoverBinaryInputs(ctx, cfg, dir, MatchNative)
	require.NoError(t, err)
	require.Len(t, nativeInputs, 1)
	require.Equal(t, "app", filepath.Base(nativeInputs[0]))
	require.True(t, fileExists(t, elf))

	archiveInputs, err := discoverBinaryInputs(ctx, cfg, dir, MatchJavaArchive)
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

	inputs, err := discoverBinaryInputs(ctx, cfg, dir, MatchNative)
	require.NoError(t, err)
	require.Empty(t, inputs)

	programs, _, err := CompileNative(ctx, cfg, dir)
	require.ErrorIs(t, err, ssaapi.ErrNoFoundCompiledFile)
	require.Empty(t, programs)
}

func TestBinaryProgramNameIsUniqueAndSanitized(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "tree")
	require.NoError(t, os.MkdirAll(target, 0o755))

	used := map[string]struct{}{}
	first, firstDisplay := binaryProgramName("base", target, filepath.Join(target, "a", "app"), binaryKindNative, used)
	second, secondDisplay := binaryProgramName("base", target, filepath.Join(target, "b", "app"), binaryKindNative, used)
	require.Equal(t, "base-binary-a.app", firstDisplay)
	require.Equal(t, "base-binary-b.app", secondDisplay)
	require.NotEqual(t, first, second)
	require.Regexp(t, `-native-[0-9a-f]{10}$`, first)

	// A file target uses its base name for the display label and the digest.
	file := filepath.Join(dir, "tool")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o644))
	used = map[string]struct{}{}
	name, display := binaryProgramName("base", file, file, binaryKindNative, used)
	require.Equal(t, "base-binary-tool", display)
	require.Regexp(t, `-native-[0-9a-f]{10}$`, name)
}

// The display label drops the extension, so an executable and an archive with
// the same stem share it. The persisted key appends the frontend type and a
// digest of the full relative path, so the two rows never merge.
func TestBinaryProgramNameDistinguishesFrontendsAndTruncation(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "tree")
	require.NoError(t, os.MkdirAll(target, 0o755))

	used := map[string]struct{}{}
	native, nativeDisplay := binaryProgramName("base", target, filepath.Join(target, "app"), binaryKindNative, used)
	archive, archiveDisplay := binaryProgramName("base", target, filepath.Join(target, "app.jar"), binaryKindJar, used)
	require.Equal(t, "base-binary-app", nativeDisplay)
	require.Equal(t, "base-binary-app", archiveDisplay,
		"the display label stays human-readable and may collide")
	require.NotEqual(t, native, archive, "persisted names must not collide")
	require.Regexp(t, `-native-[0-9a-f]{10}$`, native)
	require.Regexp(t, `-jar-[0-9a-f]{10}$`, archive)

	// The same path built by different frontends also stays distinct.
	used = map[string]struct{}{}
	samePathNative, _ := binaryProgramName("base", target, filepath.Join(target, "same"), binaryKindNative, used)
	samePathArchive, _ := binaryProgramName("base", target, filepath.Join(target, "same"), binaryKindJar, used)
	require.NotEqual(t, samePathNative, samePathArchive)

	// A path long enough to truncate the human label keeps the digest. The two
	// inputs remain distinguishable after truncation.
	longRel := strings.Repeat("deep-segment-", 20)
	used = map[string]struct{}{}
	longNative, _ := binaryProgramName("base", target, filepath.Join(target, longRel, "app"), binaryKindNative, used)
	longArchive, _ := binaryProgramName("base", target, filepath.Join(target, longRel, "app.jar"), binaryKindJar, used)
	require.LessOrEqual(t, len(longNative), maxBinaryProgramNameLen)
	require.LessOrEqual(t, len(longArchive), maxBinaryProgramNameLen)
	require.NotEqual(t, longNative, longArchive)
	require.Regexp(t, `-native-[0-9a-f]{10}$`, longNative)
	require.Regexp(t, `-jar-[0-9a-f]{10}$`, longArchive)
}

// A long base name must not push the unique suffix out of the bounded name.
func TestBinaryProgramNameKeepsDigestWhenBaseIsLong(t *testing.T) {
	target := t.TempDir()
	base := strings.Repeat("very-long-project-", 20)
	used := map[string]struct{}{}
	native, _ := binaryProgramName(base, target, filepath.Join(target, "app"), binaryKindNative, used)
	archive, _ := binaryProgramName(base, target, filepath.Join(target, "app.jar"), binaryKindJar, used)
	require.LessOrEqual(t, len(native), maxBinaryProgramNameLen)
	require.LessOrEqual(t, len(archive), maxBinaryProgramNameLen)
	require.NotEqual(t, native, archive)
	require.Regexp(t, `-native-[0-9a-f]{10}$`, native)
	require.Regexp(t, `-jar-[0-9a-f]{10}$`, archive)
}

// The reverse of TestBinaryProgramNameKeepsDigestWhenBaseIsLong: two program
// bases may share the whole truncated prefix and still name different rows.
// Each scan owns its own dedupe map, so only the digest can tell them apart.
func TestBinaryProgramNameDistinguishesLongBasesWithSharedPrefix(t *testing.T) {
	target := t.TempDir()
	input := filepath.Join(target, "app.jar")
	shared := strings.Repeat("a", 200)
	firstBase := shared + "-one"
	secondBase := shared + "-two"
	require.Equal(t, firstBase[:160], secondBase[:160],
		"the bases must share the whole truncated prefix")

	first, _ := binaryProgramName(firstBase, target, input, binaryKindJar, map[string]struct{}{})
	second, _ := binaryProgramName(secondBase, target, input, binaryKindJar, map[string]struct{}{})
	require.NotEqual(t, first, second, "independent scans must not collide")
	require.LessOrEqual(t, len(first), maxBinaryProgramNameLen)
	require.LessOrEqual(t, len(second), maxBinaryProgramNameLen)
	require.Regexp(t, `-jar-[0-9a-f]{10}$`, first)
	require.Regexp(t, `-jar-[0-9a-f]{10}$`, second)
}

// The persisted variant of the shared-prefix case: both scans write a row and
// a later process reloads each by its own name.
func TestLongSharedPrefixBasesPersistAndReloadSeparately(t *testing.T) {
	defer isolatedSSADB(t)()

	shared := strings.Repeat("b", 200)
	bases := []string{shared + "-one", shared + "-two"}
	require.Equal(t, bases[0][:160], bases[1][:160])

	names := make([]string, 0, len(bases))
	for _, base := range bases {
		cfg, err := ssaconfig.NewCLIScanConfig(
			ssaconfig.WithCodeSourceLocalFile(testJarPath),
			ssaconfig.WithSetProgramName(base),
		)
		require.NoError(t, err)
		programs, _, err := CompileJavaArchive(context.Background(), cfg, testJarPath)
		require.NoError(t, err)
		require.Len(t, programs, 1)
		names = append(names, programs[0].GetProgramName())
	}
	require.NotEqual(t, names[0], names[1],
		"two long bases sharing the truncated prefix must keep distinct keys")
	require.LessOrEqual(t, len(names[0]), maxBinaryProgramNameLen)
	require.LessOrEqual(t, len(names[1]), maxBinaryProgramNameLen)

	for _, name := range names {
		ssaapi.ProgramCache.Remove(name)
		reloaded, err := ssaapi.FromDatabase(name)
		require.NoError(t, err, "reload %s", name)
		require.Equal(t, name, reloaded.GetProgramName())
		require.Equal(t, ssaconfig.JAVA, reloaded.GetLanguage())

		result, err := syntaxflow_scan.ScanProject(context.Background(),
			syntaxflow_scan.WithMode(syntaxflow_scan.SSAMode),
			ssaconfig.WithProgramNames(name),
			ssaconfig.WithRuleInputRaw("desc(mode: ssa) * as $hit"),
		)
		require.NoError(t, err, "scan program %s", name)
		require.True(t, result.Succeeded, "scan program %s", name)
	}
}

// The regression requested on PR #5549: an executable app and an archive
// app.jar in one directory must persist under different names and be readable
// one by one after the in-memory programs are gone.
func TestSameStemNativeAndArchivePersistAndReloadSeparately(t *testing.T) {
	defer isolatedSSADB(t)()

	dir := t.TempDir()
	buildNativeFixture(t, filepath.Join(dir, "app"))
	require.NoError(t, copyFile(testJarPath, filepath.Join(dir, "app.jar")))

	cfg, err := ssaconfig.NewCLIScanConfig(
		ssaconfig.WithCodeSourceLocalFile(dir),
		ssaconfig.WithSetProgramName("same-stem"),
	)
	require.NoError(t, err)

	nativePrograms, _, err := CompileNative(context.Background(), cfg, dir)
	require.NoError(t, err)
	require.Len(t, nativePrograms, 1)
	archivePrograms, _, err := CompileJavaArchive(context.Background(), cfg, dir)
	require.NoError(t, err)
	require.Len(t, archivePrograms, 1)

	nativeName := nativePrograms[0].GetProgramName()
	archiveName := archivePrograms[0].GetProgramName()
	require.NotEqual(t, nativeName, archiveName,
		"the same stem must not merge the native and archive programs")
	require.Regexp(t, `-native-[0-9a-f]{10}$`, nativeName)
	require.Regexp(t, `-jar-[0-9a-f]{10}$`, archiveName)

	// A later process starts with an empty program cache; the names are the
	// only handle it has.
	ssaapi.ProgramCache.Remove(nativeName)
	ssaapi.ProgramCache.Remove(archiveName)

	nativeReloaded, err := ssaapi.FromDatabase(nativeName)
	require.NoError(t, err)
	require.Equal(t, nativeName, nativeReloaded.GetProgramName())
	require.NotEmpty(t, nativeReloaded.Program.Funcs, "native content must survive the reload")

	archiveReloaded, err := ssaapi.FromDatabase(archiveName)
	require.NoError(t, err)
	require.Equal(t, archiveName, archiveReloaded.GetProgramName())
	require.Equal(t, ssaconfig.JAVA, archiveReloaded.GetLanguage())

	// --program loads through ScanProject, which is the CLI path. Each name is
	// a separate reload, as a user would run it.
	for _, name := range []string{nativeName, archiveName} {
		result, err := syntaxflow_scan.ScanProject(context.Background(),
			syntaxflow_scan.WithMode(syntaxflow_scan.SSAMode),
			ssaconfig.WithProgramNames(name),
			ssaconfig.WithRuleInputRaw("desc(mode: ssa) * as $hit"),
		)
		require.NoError(t, err, "reload %s", name)
		require.True(t, result.Succeeded, "reload %s", name)
	}
}

// Legacy rows keep their old names: the loader is name-based, so a row written
// before the naming change still loads under the name it was saved with.
func TestLegacyBinaryProgramNameStillLoads(t *testing.T) {
	defer isolatedSSADB(t)()

	legacyName := "legacy-binary-app"
	cfg, err := ssaconfig.NewCLIScanConfig(ssaconfig.WithCodeSourceLocalFile(testJarPath))
	require.NoError(t, err)
	prog, _, err := buildJavaArchiveProgram(context.Background(), cfg, testJarPath, legacyName)
	require.NoError(t, err)
	require.NotNil(t, prog)

	ssaapi.ProgramCache.Remove(legacyName)
	reloaded, err := ssaapi.FromDatabase(legacyName)
	require.NoError(t, err)
	require.Equal(t, legacyName, reloaded.GetProgramName())
}

// buildNativeFixture compiles the small Go example the reify tests use, so the
// lift reads a real executable on every supported host.
func buildNativeFixture(t *testing.T, output string) {
	t.Helper()
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go toolchain is not installed")
	}
	source := filepath.Join("..", "reify", "test", "examples", "go_hello.go")
	cmd := exec.Command(goTool, "build", "-gcflags=-N -l", "-o", output, source)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, buildErr := cmd.CombinedOutput(); buildErr != nil {
		t.Fatalf("build native fixture: %v\n%s", buildErr, out)
	}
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
