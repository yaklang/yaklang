package ssa_compile

import (
	"archive/zip"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	javaclassparser "github.com/yaklang/javajive/classparser"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/utils/filesys"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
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

	require.NotEmpty(t, prepared.Dir)

	var javaFiles []string
	require.NoError(t, filepath.WalkDir(prepared.Dir, func(path string, d os.DirEntry, walkErr error) error {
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

	require.False(t, prepared.Coverage.Partial)
	require.Equal(t, len(javaFiles), prepared.Coverage.Scanned)
	require.Equal(t, 0, prepared.Coverage.Failed)
	require.Equal(t, string(ssaconfig.JAR), prepared.Coverage.Language,
		"coverage names the artifact frontend that handled the input")

	dir := prepared.Dir
	prepared.Cleanup()
	_, statErr := os.Stat(dir)
	require.True(t, os.IsNotExist(statErr), "cleanup removes the temporary tree")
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

// readFailureFS fails ReadFile for one archive member and delegates the rest, so
// a test can simulate a decompiler error on a single class.
type readFailureFS struct {
	fi.FileSystem
	failName string
	err      error
}

func (f readFailureFS) ReadFile(name string) ([]byte, error) {
	if name == f.failName {
		return nil, f.err
	}
	return f.FileSystem.ReadFile(name)
}

func TestMaterializeJavaSourcesKeepsScannedClassesOnMemberFailure(t *testing.T) {
	archive := filesys.NewVirtualFs()
	archive.AddFile("pkg/Good.class", "public class Good {\n    int value = 1;\n}\n")
	archive.AddFile("pkg/Broken.class", "placeholder")
	archive.AddFile("module-info.class", "module sample {}")

	broken := "pkg/Broken.class"
	failing := readFailureFS{
		FileSystem: archive,
		failName:   broken,
		err:        errors.New("class conversion failed"),
	}
	dir := t.TempDir()

	stats, err := materializeJavaSources(context.Background(), failing, nil, dir)
	require.NoError(t, err)
	require.Equal(t, 1, stats.Written, "the readable class is still converted")
	require.Equal(t, 0, stats.Degraded)
	require.Equal(t, 1, stats.Excluded, "module-info is counted separately")
	require.Len(t, stats.Failures, 1)
	require.Contains(t, stats.Failures[0], "Broken.class")
	require.Contains(t, stats.Failures[0], "class conversion failed")

	source, readErr := os.ReadFile(filepath.Join(dir, "pkg", "Good.java"))
	require.NoError(t, readErr)
	require.Contains(t, string(source), "class Good")
	_, statErr := os.Stat(filepath.Join(dir, "pkg", "Broken.java"))
	require.True(t, os.IsNotExist(statErr))

	coverage := newArchiveCoverage("lib.jar", stats)
	require.True(t, coverage.Partial)
	require.Equal(t, 1, coverage.Scanned)
	require.Equal(t, 1, coverage.Excluded)
	require.Equal(t, 1, coverage.Failed)
	require.Contains(t, strings.Join(coverage.Reasons, " "), "Broken.class")
}

// fixtureMainClass copies the fixture jar's Main.class bytes, the base for
// every synthetic class member below.
func fixtureMainClass(t *testing.T) []byte {
	t.Helper()
	fixture, err := zip.OpenReader(testJarPath)
	require.NoError(t, err)
	defer fixture.Close()

	var mainClass []byte
	for _, file := range fixture.File {
		if file.Name != "com/java/main/Main.class" {
			continue
		}
		reader, err := file.Open()
		require.NoError(t, err)
		mainClass, err = io.ReadAll(reader)
		require.NoError(t, err)
		require.NoError(t, reader.Close())
	}
	require.NotEmpty(t, mainClass)
	require.GreaterOrEqual(t, len(mainClass), 8)
	return mainClass
}

// writeClassVersionJar writes the fixture class under each entry name with the
// requested class-file major version, so a test controls which members the
// decompiler accepts.
func writeClassVersionJar(t *testing.T, path string, entries map[string]uint16) {
	t.Helper()
	mainClass := fixtureMainClass(t)
	file, err := os.Create(path)
	require.NoError(t, err)
	writer := zip.NewWriter(file)
	for name, major := range entries {
		data := append([]byte(nil), mainClass...)
		binary.BigEndian.PutUint16(data[6:8], major)
		entry, err := writer.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate})
		require.NoError(t, err)
		_, err = entry.Write(data)
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())
	require.NoError(t, file.Close())
}

// buildMixedClassVersionJar copies the fixture's supported class and adds a
// sibling whose class-file version is newer than the decompiler supports. The
// bytes are otherwise valid, so the archive lists and reads the entry; the
// decompiler is the layer that rejects it.
func buildMixedClassVersionJar(t *testing.T, unsupportedMajor uint16) string {
	t.Helper()
	jarPath := filepath.Join(t.TempDir(), "mixed.jar")
	// Present the fixture as an ordinary Java 21 class (major 65), the newest
	// version this decompiler supports, next to the unsupported sibling.
	writeClassVersionJar(t, jarPath, map[string]uint16{
		"com/java/main/Main.class":   65,
		"com/java/main/Modern.class": unsupportedMajor,
	})
	return jarPath
}

func TestPrepareJavaArchiveKeepsCoverageWhenNoClassIsSupported(t *testing.T) {
	jarPath := filepath.Join(t.TempDir(), "modern-only.jar")
	writeClassVersionJar(t, jarPath, map[string]uint16{
		"com/java/main/Modern.class": 69,
	})

	prepared, err := prepareJavaArchive(context.Background(), jarPath)
	require.Error(t, err, "a single unsupported archive keeps its original error")
	require.NotNil(t, prepared, "the coverage record must survive the error")
	require.Empty(t, prepared.Dir, "there is no source tree to scan")
	require.Nil(t, prepared.Cleanup)

	coverage := prepared.Coverage
	require.Equal(t, jarPath, coverage.Input)
	require.Equal(t, 0, coverage.Scanned)
	require.Equal(t, 0, coverage.Excluded)
	require.Equal(t, 1, coverage.Failed)
	require.True(t, coverage.Partial)
	reasons := strings.Join(coverage.Reasons, "\n")
	require.Contains(t, reasons, "Modern.class")
	require.Contains(t, strings.ToLower(reasons), "unsupported")
	require.Contains(t, err.Error(), "produced no Java source")
}

func TestPrepareJavaArchiveTreatsUnsupportedClassAsFailure(t *testing.T) {
	jarPath := buildMixedClassVersionJar(t, 69) // Java 25; the decompiler supports up to Java 21 (65).

	prepared, err := prepareJavaArchive(context.Background(), jarPath)
	require.NoError(t, err)
	require.NotNil(t, prepared)
	t.Cleanup(prepared.Cleanup)

	require.Equal(t, 1, prepared.Coverage.Scanned, "only the supported class produced scannable source")
	require.Equal(t, 0, prepared.Coverage.Excluded)
	require.Equal(t, 1, prepared.Coverage.Failed, "the unsupported class is not a successful scan member")
	require.True(t, prepared.Coverage.Partial)
	reasons := strings.Join(prepared.Coverage.Reasons, "\n")
	require.Contains(t, reasons, "Modern.class")
	require.Contains(t, strings.ToLower(reasons), "unsupported")

	require.True(t, fileExists(t, filepath.Join(prepared.Dir, "com", "java", "main", "Main.java")))
	_, statErr := os.Stat(filepath.Join(prepared.Dir, "com", "java", "main", "Modern.java"))
	require.True(t, os.IsNotExist(statErr), "a fallback comment is not scannable source")
}

// partialOutcomeFS returns a degraded outcome for one named member and complete
// outcomes for the rest.
type partialOutcomeFS struct {
	fi.FileSystem
	name    string
	outcome javaclassparser.ClassDecompileOutcome
}

func (f partialOutcomeFS) ReadClassOutcome(name string) (javaclassparser.ClassDecompileOutcome, error) {
	if name == f.name {
		return f.outcome, nil
	}
	source, err := f.ReadFile(name)
	if err != nil {
		return javaclassparser.ClassDecompileOutcome{}, err
	}
	return javaclassparser.ClassDecompileOutcome{
		Source: source,
		Status: javaclassparser.ClassDecompileComplete,
	}, nil
}

func TestMaterializeJavaSourcesCountsDegradedSourceAsPartial(t *testing.T) {
	archive := filesys.NewVirtualFs()
	archive.AddFile("pkg/Good.class", "public class Good { int value = 1; }\n")
	archive.AddFile("pkg/Partial.class", "public class Partial { int value = 2; }\n")
	archive.AddFile("module-info.class", "module sample {}")

	reader := partialOutcomeFS{
		FileSystem: archive,
		name:       "pkg/Partial.class",
		outcome: javaclassparser.ClassDecompileOutcome{
			Source:      []byte("public class Partial { int value = 2; }\n"),
			Status:      javaclassparser.ClassDecompilePartial,
			StubMethods: []string{"missing"},
		},
	}
	dir := t.TempDir()

	stats, err := materializeJavaSources(context.Background(), archive, reader, dir)
	require.NoError(t, err)
	require.Equal(t, 2, stats.Written, "degraded source is still scannable")
	require.Equal(t, 1, stats.Degraded)
	require.Equal(t, 1, stats.Excluded)
	require.Empty(t, stats.Failures)
	require.Contains(t, strings.Join(stats.Warnings, "\n"), "Partial.class")

	coverage := newArchiveCoverage("lib.jar", stats)
	require.True(t, coverage.Partial, "a degraded member makes the archive partial")
	require.Equal(t, 2, coverage.Scanned)
	require.Equal(t, 0, coverage.Failed)
	require.Equal(t, 1, coverage.Excluded)
	require.Contains(t, strings.Join(coverage.Reasons, "\n"), "decompiled partially")

	require.True(t, fileExists(t, filepath.Join(dir, "pkg", "Good.java")))
	require.True(t, fileExists(t, filepath.Join(dir, "pkg", "Partial.java")))
}
