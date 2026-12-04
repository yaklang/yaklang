package syntaxflow_scan_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	_ "github.com/yaklang/yaklang/common/yak/ssa_compile"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/syntaxflow_scan"
)

// registerBinaryStub upgrades the PHP registration with a binary form, so the
// scan can be observed running a binary frontend that this build has none of.
func registerBinaryStub(t *testing.T, compile func(ctx context.Context, target string) ([]*ssaapi.Program, error)) {
	t.Helper()
	registerBinaryStubWithCoverage(t, func(ctx context.Context, target string) ([]*ssaapi.Program, []ssaconfig.InputCoverage, error) {
		programs, err := compile(ctx, target)
		return programs, nil, err
	})
}

// registerBinaryStubWithCoverage is registerBinaryStub plus the coverage record
// the scan is expected to persist.
func registerBinaryStubWithCoverage(t *testing.T, compile func(ctx context.Context, target string) ([]*ssaapi.Program, []ssaconfig.InputCoverage, error)) {
	t.Helper()
	original := ssaapi.LanguageBuilderCreater[ssaconfig.PHP]
	stub := ssaapi.LanguageBuilder{
		Kind: ssaapi.LanguageKindBinary,
		Compile: func(ctx context.Context, _ *ssaconfig.Config, target string, _ ...ssaconfig.Option) ([]*ssaapi.Program, []ssaconfig.InputCoverage, error) {
			return compile(ctx, target)
		},
	}
	ssaapi.LanguageBuilderCreater[ssaconfig.PHP] = append(append([]ssaapi.LanguageBuilder{}, original...), stub)
	t.Cleanup(func() { ssaapi.LanguageBuilderCreater[ssaconfig.PHP] = original })
}

func TestScanProjectLanguageKindAllSurvivesSourceFailure(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644))

	originalCompile := syntaxflow_scan.CompileProject
	t.Cleanup(func() { syntaxflow_scan.CompileProject = originalCompile })
	sourceCalled := false
	syntaxflow_scan.CompileProject = func(context.Context, *ssaconfig.Config, ...ssaconfig.Option) (*ssaapi.Program, error) {
		sourceCalled = true
		return nil, fmt.Errorf("source compile exploded")
	}

	binaryCalled := false
	registerBinaryStub(t, func(_ context.Context, target string) ([]*ssaapi.Program, error) {
		binaryCalled = true
		require.Equal(t, dir, target, "the binary frontend receives the original target")
		prog, err := ssaapi.Parse("a = 1")
		require.NoError(t, err)
		prog.Program.Name = fmt.Sprintf("%s-%s", t.Name(), uuid.NewString())
		return []*ssaapi.Program{prog}, nil
	})

	result, err := syntaxflow_scan.ScanProject(context.Background(),
		ssaconfig.WithCodeSourceKind(ssaconfig.CodeSourceLocal),
		ssaconfig.WithCodeSourceLocalFile(dir),
		ssaconfig.WithSetProgramName(fmt.Sprintf("%s-%s", t.Name(), uuid.NewString())),
		syntaxflow_scan.WithMode(syntaxflow_scan.SSAMode),
		syntaxflow_scan.WithAllLanguages(ssaapi.LanguageKindAll),
	)
	require.NoError(t, err, "one failed frontend must not discard the other frontend's program")
	require.True(t, sourceCalled)
	require.True(t, binaryCalled)
	require.True(t, result.Succeeded)
}

func TestScanProjectRecordsPartialBinaryCoverage(t *testing.T) {
	dir := t.TempDir()
	registerBinaryStubWithCoverage(t, func(_ context.Context, target string) ([]*ssaapi.Program, []ssaconfig.InputCoverage, error) {
		require.Equal(t, dir, target)
		prog, err := ssaapi.Parse("a = 1")
		require.NoError(t, err)
		prog.Program.Name = fmt.Sprintf("%s-%s", t.Name(), uuid.NewString())
		coverage := []ssaconfig.InputCoverage{{
			Input:    target + "/lib.jar",
			Language: "java",
			Scanned:  2,
			Excluded: 1,
			Failed:   1,
			Reasons:  []string{"pkg/Broken.class: class conversion failed"},
			Partial:  true,
		}}
		return []*ssaapi.Program{prog}, coverage, nil
	})

	result, err := syntaxflow_scan.ScanProject(context.Background(),
		ssaconfig.WithCodeSourceKind(ssaconfig.CodeSourceLocal),
		ssaconfig.WithCodeSourceLocalFile(dir),
		ssaconfig.WithSetProgramName(fmt.Sprintf("%s-%s", t.Name(), uuid.NewString())),
		syntaxflow_scan.WithMode(syntaxflow_scan.SSAMode),
		syntaxflow_scan.WithAllLanguages(ssaapi.LanguageKindBinary),
	)
	require.NoError(t, err)
	require.True(t, result.Succeeded, "a partial archive still keeps its scanned result")
	require.Len(t, result.BinaryCoverage, 1)
	got := result.BinaryCoverage[0]
	require.True(t, got.Partial)
	require.Equal(t, 2, got.Scanned)
	require.Equal(t, 1, got.Excluded)
	require.Equal(t, 1, got.Failed)
	require.Contains(t, strings.Join(got.Reasons, " "), "Broken.class")
}
