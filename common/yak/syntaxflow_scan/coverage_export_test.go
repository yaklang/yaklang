package syntaxflow_scan_test

import (
	"archive/zip"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	_ "github.com/yaklang/yaklang/common/yak/ssa_compile"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/sfreport"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
	"github.com/yaklang/yaklang/common/yak/syntaxflow_scan"
)

// buildPartiallyReadableJar copies the good class from the test fixture and
// adds two members: one deliberately corrupt class entry, which the archive
// filesystem can list but not read, and module-info.class, which the compiler
// excludes on purpose. Scanning this jar must keep the good class and report
// the failed and excluded members separately.
func readFixtureMainClass(t *testing.T) []byte {
	t.Helper()
	fixture, err := ssatest.GetJarFile()
	require.NoError(t, err)
	fixtureReader, err := zip.OpenReader(fixture)
	require.NoError(t, err)
	defer fixtureReader.Close()

	var mainClass []byte
	for _, file := range fixtureReader.File {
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
	return mainClass
}

func buildPartiallyReadableJar(t *testing.T) string {
	t.Helper()
	mainClass := readFixtureMainClass(t)

	jarPath := filepath.Join(t.TempDir(), "partial.jar")
	out, err := os.Create(jarPath)
	require.NoError(t, err)
	writer := zip.NewWriter(out)

	good, err := writer.CreateHeader(&zip.FileHeader{Name: "com/java/main/Main.class", Method: zip.Deflate})
	require.NoError(t, err)
	_, err = good.Write(mainClass)
	require.NoError(t, err)

	marker := []byte("YAK-BROKEN-CLASS")
	broken, err := writer.CreateHeader(&zip.FileHeader{Name: "com/java/main/Broken.class", Method: zip.Store})
	require.NoError(t, err)
	_, err = broken.Write(marker)
	require.NoError(t, err)

	moduleInfo, err := writer.CreateHeader(&zip.FileHeader{Name: "module-info.class", Method: zip.Store})
	require.NoError(t, err)
	_, err = moduleInfo.Write([]byte("module sample {}"))
	require.NoError(t, err)

	require.NoError(t, writer.Close())
	require.NoError(t, out.Close())

	// Corrupt the stored payload so listing succeeds but reading checksum
	// verification fails. A class payload starts with 0xCAFEBABE, so flipping
	// the first stored byte also makes it structurally unreadable.
	raw, err := os.ReadFile(jarPath)
	require.NoError(t, err)
	archive, err := zip.OpenReader(jarPath)
	require.NoError(t, err)
	var payloadOffset int64
	for _, file := range archive.File {
		if file.Name == "com/java/main/Broken.class" {
			payloadOffset, err = file.DataOffset()
			require.NoError(t, err)
			break
		}
	}
	require.NoError(t, archive.Close())
	require.NotZero(t, payloadOffset)
	raw[payloadOffset] ^= 0xff
	require.NoError(t, os.WriteFile(jarPath, raw, 0o644))

	// Prove the fixture matches the intended failure mode.
	check, err := zip.OpenReader(jarPath)
	require.NoError(t, err)
	defer check.Close()
	var brokenFile *zip.File
	for _, file := range check.File {
		if file.Name == "com/java/main/Broken.class" {
			brokenFile = file
			break
		}
	}
	require.NotNil(t, brokenFile)
	reader, err := brokenFile.Open()
	require.NoError(t, err)
	_, err = io.ReadAll(reader)
	require.Error(t, err, "the corrupt member must fail while its payload is read")
	require.NoError(t, reader.Close())
	return jarPath
}

func partialJarRule() string {
	return `desc(mode: "ssa", language: java, title: "input coverage hit")
System.out.println(,* as $hit)
alert $hit`
}

func scanPartialJar(t *testing.T, jarPath string, reporter sfreport.IReport) syntaxflow_scan.ProjectResult {
	t.Helper()
	result, err := syntaxflow_scan.ScanProject(context.Background(),
		ssaconfig.WithCodeSourceKind(ssaconfig.CodeSourceLocal),
		ssaconfig.WithCodeSourceLocalFile(jarPath),
		ssaconfig.WithSetProgramName(fmt.Sprintf("%s-%s", t.Name(), uuid.NewString())),
		syntaxflow_scan.WithMode(syntaxflow_scan.SSAMode),
		syntaxflow_scan.WithAllLanguages(ssaapi.LanguageKindBinary),
		syntaxflow_scan.WithReporter(reporter),
		ssaconfig.WithRuleInputRaw(partialJarRule()),
	)
	require.NoError(t, err)
	require.True(t, result.Succeeded)
	require.Len(t, result.Coverage, 1)
	require.True(t, result.Coverage[0].Partial)
	require.Equal(t, 1, result.Coverage[0].Scanned)
	require.Equal(t, 1, result.Coverage[0].Excluded)
	require.Equal(t, 1, result.Coverage[0].Failed)
	return result
}

func TestScanProjectReportsSourceCoverage(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(
		filepath.Join(dir, "Simple.java"),
		[]byte("public class Simple { int value = 1; }\n"), 0o644,
	))

	result, err := syntaxflow_scan.ScanProject(context.Background(),
		ssaconfig.WithCodeSourceKind(ssaconfig.CodeSourceLocal),
		ssaconfig.WithCodeSourceLocalFile(dir),
		ssaconfig.WithSetProgramName(fmt.Sprintf("%s-%s", t.Name(), uuid.NewString())),
		syntaxflow_scan.WithMode(syntaxflow_scan.SSAMode),
		ssaconfig.WithRuleInputRaw(partialJarRule()),
	)
	require.NoError(t, err)
	require.True(t, result.Succeeded)
	require.Len(t, result.Coverage, 1, "a default source scan also reports coverage")
	coverage := result.Coverage[0]
	require.Equal(t, dir, coverage.Input)
	require.Equal(t, string(ssaconfig.JAVA), coverage.Language)
	require.Equal(t, 1, coverage.Scanned, "the only source file is scanned")
	require.Zero(t, coverage.Failed)
	require.False(t, coverage.Partial)
}

// TestScanProjectExportsPartialCoverageToSarif reads the real exported
// file. It proves a consumer that only receives the artifact can see both the
// successful class findings and the partial coverage.
func TestScanProjectExportsPartialCoverageToSarif(t *testing.T) {
	jarPath := buildPartiallyReadableJar(t)
	reportPath := filepath.Join(t.TempDir(), "report.sarif")
	file, err := os.Create(reportPath)
	require.NoError(t, err)
	reporter, err := sfreport.NewSarifReport()
	require.NoError(t, err)
	require.NoError(t, reporter.SetWriter(file))

	scanPartialJar(t, jarPath, reporter)
	require.NoError(t, file.Close())

	exported, err := os.ReadFile(reportPath)
	require.NoError(t, err)
	var document struct {
		Runs []struct {
			Properties map[string]json.RawMessage `json:"properties"`
			Results    []json.RawMessage          `json:"results"`
		} `json:"runs"`
	}
	require.NoError(t, json.Unmarshal(exported, &document))
	require.Len(t, document.Runs, 1)
	require.NotEmpty(t, document.Runs[0].Results, "the good class must still produce findings")

	rawCoverage, ok := document.Runs[0].Properties["coverage"]
	require.True(t, ok, "exported SARIF must carry coverage")
	var coverage []ssaconfig.InputCoverage
	require.NoError(t, json.Unmarshal(rawCoverage, &coverage))
	require.Len(t, coverage, 1)
	require.True(t, coverage[0].Partial)
	require.Equal(t, 1, coverage[0].Scanned)
	require.Equal(t, 1, coverage[0].Excluded)
	require.Equal(t, 1, coverage[0].Failed)
	require.Contains(t, strings.Join(coverage[0].Reasons, "\n"), "Broken")
}

// TestScanProjectExportsPartialCoverageToIRify reads the real IRify
// artifact. The same failed member and the same successful class results must
// be visible there.
func TestScanProjectExportsPartialCoverageToIRify(t *testing.T) {
	jarPath := buildPartiallyReadableJar(t)
	reportPath := filepath.Join(t.TempDir(), "report.json")
	file, err := os.Create(reportPath)
	require.NoError(t, err)
	reporter := sfreport.NewReport(sfreport.IRifyReportType)
	require.NoError(t, reporter.SetWriter(file))

	scanPartialJar(t, jarPath, reporter)
	require.NoError(t, file.Close())

	exported, err := os.ReadFile(reportPath)
	require.NoError(t, err)
	var document struct {
		Coverage []ssaconfig.InputCoverage  `json:"coverage"`
		Risks    map[string]json.RawMessage `json:"Risks"`
		File     []struct{ Path string }    `json:"File"`
	}
	require.NoError(t, json.Unmarshal(exported, &document))
	require.Len(t, document.Coverage, 1)
	require.True(t, document.Coverage[0].Partial)
	require.Equal(t, 1, document.Coverage[0].Scanned)
	require.Equal(t, 1, document.Coverage[0].Excluded)
	require.Equal(t, 1, document.Coverage[0].Failed)
	require.Contains(t, strings.Join(document.Coverage[0].Reasons, "\n"), "Broken")
	require.NotEmpty(t, document.Risks, "the good class must still produce findings")
	var sawMain bool
	for _, file := range document.File {
		if strings.Contains(file.Path, "Main") {
			sawMain = true
		}
	}
	require.True(t, sawMain, "the successfully converted class must remain in File")
}

// writeFixtureJar writes the fixture class under each entry name with the
// requested class-file major version, so a test can build several archives in
// one directory: a good.jar with a supported class and a bad.jar whose only
// class the decompiler rejects.
func writeFixtureJar(t *testing.T, path string, entries map[string]uint16) {
	t.Helper()
	mainClass := readFixtureMainClass(t)
	require.GreaterOrEqual(t, len(mainClass), 8)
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

// buildMixedClassVersionJar keeps the supported class and adds a sibling whose
// class-file version the decompiler rejects. Reading the member succeeds; the
// decompiler returns a fallback comment, which must not be counted as a
// scannable class.
func buildMixedClassVersionJar(t *testing.T, unsupportedMajor uint16) string {
	t.Helper()
	jarPath := filepath.Join(t.TempDir(), "mixed.jar")
	// Present the fixture as an ordinary Java 21 class (major 65), the newest
	// version this decompiler supports, next to the unsupported sibling.
	writeFixtureJar(t, jarPath, map[string]uint16{
		"com/java/main/Main.class":   65,
		"com/java/main/Modern.class": unsupportedMajor,
	})
	return jarPath
}

func scanMixedVersionJar(t *testing.T, jarPath string, reporter sfreport.IReport) syntaxflow_scan.ProjectResult {
	t.Helper()
	result, err := syntaxflow_scan.ScanProject(context.Background(),
		ssaconfig.WithCodeSourceKind(ssaconfig.CodeSourceLocal),
		ssaconfig.WithCodeSourceLocalFile(jarPath),
		ssaconfig.WithSetProgramName(fmt.Sprintf("%s-%s", t.Name(), uuid.NewString())),
		syntaxflow_scan.WithMode(syntaxflow_scan.SSAMode),
		syntaxflow_scan.WithAllLanguages(ssaapi.LanguageKindBinary),
		syntaxflow_scan.WithReporter(reporter),
		ssaconfig.WithRuleInputRaw(partialJarRule()),
	)
	require.NoError(t, err)
	require.True(t, result.Succeeded)
	require.Len(t, result.Coverage, 1)
	coverage := result.Coverage[0]
	require.True(t, coverage.Partial)
	require.Equal(t, 1, coverage.Scanned, "only the supported class is scannable")
	require.Equal(t, 0, coverage.Excluded)
	require.Equal(t, 1, coverage.Failed, "the unsupported class must not count as scanned")
	reasons := strings.Join(coverage.Reasons, "\n")
	require.Contains(t, reasons, "Modern.class")
	require.Contains(t, strings.ToLower(reasons), "unsupported")
	return result
}

// TestScanProjectExportsUnsupportedClassToSarif proves the exported SARIF
// keeps the supported class findings and marks the archive partial because a
// newer class compiled to a fallback comment only.
func TestScanProjectExportsUnsupportedClassToSarif(t *testing.T) {
	jarPath := buildMixedClassVersionJar(t, 69) // Java 25; JavaJive v0.8.2 supports up to Java 21 (65).
	reportPath := filepath.Join(t.TempDir(), "report.sarif")
	file, err := os.Create(reportPath)
	require.NoError(t, err)
	reporter, err := sfreport.NewSarifReport()
	require.NoError(t, err)
	require.NoError(t, reporter.SetWriter(file))

	scanMixedVersionJar(t, jarPath, reporter)
	require.NoError(t, file.Close())

	exported, err := os.ReadFile(reportPath)
	require.NoError(t, err)
	var document struct {
		Runs []struct {
			Properties map[string]json.RawMessage `json:"properties"`
			Results    []json.RawMessage          `json:"results"`
		} `json:"runs"`
	}
	require.NoError(t, json.Unmarshal(exported, &document))
	require.Len(t, document.Runs, 1)
	require.NotEmpty(t, document.Runs[0].Results, "the supported class must still produce findings")

	rawCoverage, ok := document.Runs[0].Properties["coverage"]
	require.True(t, ok, "exported SARIF must carry coverage")
	var coverage []ssaconfig.InputCoverage
	require.NoError(t, json.Unmarshal(rawCoverage, &coverage))
	require.Len(t, coverage, 1)
	require.True(t, coverage[0].Partial)
	require.Equal(t, 1, coverage[0].Scanned)
	require.Equal(t, 0, coverage[0].Excluded)
	require.Equal(t, 1, coverage[0].Failed)
	reasons := strings.Join(coverage[0].Reasons, "\n")
	require.Contains(t, reasons, "Modern.class")
	require.Contains(t, strings.ToLower(reasons), "unsupported")
}

// TestScanProjectExportsUnsupportedClassToIRify checks the same boundary in
// the exported IRify document.
func TestScanProjectExportsUnsupportedClassToIRify(t *testing.T) {
	jarPath := buildMixedClassVersionJar(t, 69)
	reportPath := filepath.Join(t.TempDir(), "report.json")
	file, err := os.Create(reportPath)
	require.NoError(t, err)
	reporter := sfreport.NewReport(sfreport.IRifyReportType)
	require.NoError(t, reporter.SetWriter(file))

	scanMixedVersionJar(t, jarPath, reporter)
	require.NoError(t, file.Close())

	exported, err := os.ReadFile(reportPath)
	require.NoError(t, err)
	var document struct {
		Coverage []ssaconfig.InputCoverage  `json:"coverage"`
		Risks    map[string]json.RawMessage `json:"Risks"`
		File     []struct{ Path string }    `json:"File"`
	}
	require.NoError(t, json.Unmarshal(exported, &document))
	require.Len(t, document.Coverage, 1)
	coverage := document.Coverage[0]
	require.True(t, coverage.Partial)
	require.Equal(t, 1, coverage.Scanned)
	require.Equal(t, 0, coverage.Excluded)
	require.Equal(t, 1, coverage.Failed)
	reasons := strings.Join(coverage.Reasons, "\n")
	require.Contains(t, reasons, "Modern.class")
	require.Contains(t, strings.ToLower(reasons), "unsupported")
	require.NotEmpty(t, document.Risks, "the supported class must still produce findings")

	var sawMain, sawModern bool
	for _, file := range document.File {
		if strings.Contains(file.Path, "Main") {
			sawMain = true
		}
		if strings.Contains(file.Path, "Modern") {
			sawModern = true
		}
	}
	require.True(t, sawMain, "the successfully converted class must remain in File")
	require.False(t, sawModern, "a fallback comment must not be materialized as source")
}

// scanArchiveDirectory scans a directory with one archive that decompiles and
// one whose every class is rejected. The successful input keeps its findings;
// the failed input must still appear in the exported coverage instead of being
// silently omitted from the report.
func scanArchiveDirectory(t *testing.T, dir string, reporter sfreport.IReport) syntaxflow_scan.ProjectResult {
	t.Helper()
	result, err := syntaxflow_scan.ScanProject(context.Background(),
		ssaconfig.WithCodeSourceKind(ssaconfig.CodeSourceLocal),
		ssaconfig.WithCodeSourceLocalFile(dir),
		ssaconfig.WithSetProgramName(fmt.Sprintf("%s-%s", t.Name(), uuid.NewString())),
		syntaxflow_scan.WithMode(syntaxflow_scan.SSAMode),
		syntaxflow_scan.WithAllLanguages(ssaapi.LanguageKindBinary),
		syntaxflow_scan.WithReporter(reporter),
		ssaconfig.WithRuleInputRaw(partialJarRule()),
	)
	require.NoError(t, err, "one successful input keeps the batch scan a success")
	require.True(t, result.Succeeded)
	require.Len(t, result.Coverage, 2, "both inputs must be reported")

	good := coverageForInput(t, result.Coverage, "good.jar")
	require.False(t, good.Partial)
	require.Equal(t, 1, good.Scanned)
	require.Equal(t, 0, good.Failed)

	bad := coverageForInput(t, result.Coverage, "modern-only.jar")
	require.True(t, bad.Partial, "an archive with no scannable source is partial")
	require.Equal(t, 0, bad.Scanned)
	require.Equal(t, 1, bad.Failed)
	reasons := strings.Join(bad.Reasons, "\n")
	require.Contains(t, reasons, "Modern.class")
	require.Contains(t, strings.ToLower(reasons), "unsupported")
	return result
}

func coverageForInput(t *testing.T, coverages []ssaconfig.InputCoverage, base string) ssaconfig.InputCoverage {
	t.Helper()
	for _, coverage := range coverages {
		if filepath.Base(coverage.Input) == base {
			return coverage
		}
	}
	t.Fatalf("no coverage record for %s in %+v", base, coverages)
	return ssaconfig.InputCoverage{}
}

// TestScanProjectExportsFailedDirectoryArchiveToSarif proves the exported SARIF
// names the archive whose classes were all rejected while keeping the findings
// from the archive that scanned.
func TestScanProjectExportsFailedDirectoryArchiveToSarif(t *testing.T) {
	dir := t.TempDir()
	writeFixtureJar(t, filepath.Join(dir, "good.jar"), map[string]uint16{
		"com/java/main/Main.class": 65,
	})
	writeFixtureJar(t, filepath.Join(dir, "modern-only.jar"), map[string]uint16{
		"com/java/main/Modern.class": 69, // Java 25; JavaJive v0.8.2 supports up to Java 21 (65).
	})

	reportPath := filepath.Join(t.TempDir(), "report.sarif")
	file, err := os.Create(reportPath)
	require.NoError(t, err)
	reporter, err := sfreport.NewSarifReport()
	require.NoError(t, err)
	require.NoError(t, reporter.SetWriter(file))

	scanArchiveDirectory(t, dir, reporter)
	require.NoError(t, file.Close())

	exported, err := os.ReadFile(reportPath)
	require.NoError(t, err)
	var document struct {
		Runs []struct {
			Properties map[string]json.RawMessage `json:"properties"`
			Results    []json.RawMessage          `json:"results"`
		} `json:"runs"`
	}
	require.NoError(t, json.Unmarshal(exported, &document))
	require.Len(t, document.Runs, 1)
	require.NotEmpty(t, document.Runs[0].Results, "the successful archive keeps its findings")

	rawCoverage, ok := document.Runs[0].Properties["coverage"]
	require.True(t, ok, "exported SARIF must carry coverage")
	var coverage []ssaconfig.InputCoverage
	require.NoError(t, json.Unmarshal(rawCoverage, &coverage))
	require.Len(t, coverage, 2)

	failed := coverageForInput(t, coverage, "modern-only.jar")
	require.Equal(t, 0, failed.Scanned)
	require.Equal(t, 1, failed.Failed)
	require.True(t, failed.Partial)
	reasons := strings.Join(failed.Reasons, "\n")
	require.Contains(t, reasons, "Modern.class")
	require.Contains(t, strings.ToLower(reasons), "unsupported")
}

// TestScanProjectExportsFailedDirectoryArchiveToIRify checks the same boundary
// in the exported IRify document.
func TestScanProjectExportsFailedDirectoryArchiveToIRify(t *testing.T) {
	dir := t.TempDir()
	writeFixtureJar(t, filepath.Join(dir, "good.jar"), map[string]uint16{
		"com/java/main/Main.class": 65,
	})
	writeFixtureJar(t, filepath.Join(dir, "modern-only.jar"), map[string]uint16{
		"com/java/main/Modern.class": 69,
	})

	reportPath := filepath.Join(t.TempDir(), "report.json")
	file, err := os.Create(reportPath)
	require.NoError(t, err)
	reporter := sfreport.NewReport(sfreport.IRifyReportType)
	require.NoError(t, reporter.SetWriter(file))

	scanArchiveDirectory(t, dir, reporter)
	require.NoError(t, file.Close())

	exported, err := os.ReadFile(reportPath)
	require.NoError(t, err)
	var document struct {
		Coverage []ssaconfig.InputCoverage  `json:"coverage"`
		Risks    map[string]json.RawMessage `json:"Risks"`
		File     []struct{ Path string }    `json:"File"`
	}
	require.NoError(t, json.Unmarshal(exported, &document))
	require.Len(t, document.Coverage, 2)

	failed := coverageForInput(t, document.Coverage, "modern-only.jar")
	require.Equal(t, 0, failed.Scanned)
	require.Equal(t, 1, failed.Failed)
	require.True(t, failed.Partial)
	reasons := strings.Join(failed.Reasons, "\n")
	require.Contains(t, reasons, "Modern.class")
	require.Contains(t, strings.ToLower(reasons), "unsupported")
	require.NotEmpty(t, document.Risks, "the successful archive keeps its findings")

	var sawMain, sawModern bool
	for _, file := range document.File {
		if strings.Contains(file.Path, "Main") {
			sawMain = true
		}
		if strings.Contains(file.Path, "Modern") {
			sawModern = true
		}
	}
	require.True(t, sawMain, "the successfully converted class must remain in File")
	require.False(t, sawModern, "a failed archive must not materialize source")
}
