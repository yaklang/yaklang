package syntaxflow_scan_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	_ "github.com/yaklang/yaklang/common/yak/ssa_compile"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
	"github.com/yaklang/yaklang/common/yak/syntaxflow_scan"
)

func TestWithAllBinaryOption(t *testing.T) {
	cfg, err := ssaconfig.NewCLIScanConfig(syntaxflow_scan.WithAllBinary(true))
	require.NoError(t, err)
	require.Equal(t, []ssaconfig.FrontendKind{ssaconfig.FrontendKindSource, ssaconfig.FrontendKindBinary}, cfg.GetFrontendKinds())

	// Disabled keeps whatever the config already requested, so an omitted flag
	// never drops a kind a JSON config asked for.
	cfg, err = ssaconfig.NewCLIScanConfig(ssaconfig.WithFrontendKinds(ssaconfig.FrontendKindBinary), syntaxflow_scan.WithAllBinary(false))
	require.NoError(t, err)
	require.Equal(t, []ssaconfig.FrontendKind{ssaconfig.FrontendKindBinary}, cfg.GetFrontendKinds())

	// Enabling twice does not duplicate the kind.
	cfg, err = ssaconfig.NewCLIScanConfig(
		syntaxflow_scan.WithAllBinary(true),
		ssaconfig.WithFrontendKinds(ssaconfig.FrontendKindSource, ssaconfig.FrontendKindBinary),
		syntaxflow_scan.WithAllBinary(true),
	)
	require.NoError(t, err)
	require.Equal(t, []ssaconfig.FrontendKind{ssaconfig.FrontendKindSource, ssaconfig.FrontendKindBinary}, cfg.GetFrontendKinds())
}

func TestScanProjectDefaultDoesNotRunBinaryFrontend(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644))

	originalBinary := syntaxflow_scan.CompileBinaryProject
	t.Cleanup(func() { syntaxflow_scan.CompileBinaryProject = originalBinary })
	syntaxflow_scan.CompileBinaryProject = func(context.Context, *ssaconfig.Config, string, ...ssaconfig.Option) ([]*ssaapi.Program, error) {
		t.Fatal("the binary frontend must not run without --all-binary")
		return nil, nil
	}

	result, err := syntaxflow_scan.ScanProject(context.Background(),
		ssaconfig.WithCodeSourceKind(ssaconfig.CodeSourceLocal),
		ssaconfig.WithCodeSourceLocalFile(dir),
		ssaconfig.WithProjectRawLanguage("golang"),
		ssaconfig.WithSetProgramName(fmt.Sprintf("%s-%s", t.Name(), uuid.NewString())),
		syntaxflow_scan.WithMode(syntaxflow_scan.SSAMode),
	)
	require.NoError(t, err)
	require.True(t, result.Succeeded)
	require.NotEmpty(t, result.FrontendPrograms["source"])
	require.Empty(t, result.FrontendPrograms["binary"])
}

func TestScanProjectAllBinarySurvivesSourceFailure(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644))

	originalCompile := syntaxflow_scan.CompileProject
	originalBinary := syntaxflow_scan.CompileBinaryProject
	t.Cleanup(func() {
		syntaxflow_scan.CompileProject = originalCompile
		syntaxflow_scan.CompileBinaryProject = originalBinary
	})

	sourceCalled := false
	syntaxflow_scan.CompileProject = func(context.Context, *ssaconfig.Config, ...ssaconfig.Option) (*ssaapi.Program, error) {
		sourceCalled = true
		return nil, fmt.Errorf("source compile exploded")
	}

	programName := fmt.Sprintf("%s-%s", t.Name(), uuid.NewString())
	binaryCalled := false
	syntaxflow_scan.CompileBinaryProject = func(_ context.Context, _ *ssaconfig.Config, target string, _ ...ssaconfig.Option) ([]*ssaapi.Program, error) {
		binaryCalled = true
		require.Equal(t, dir, target, "the binary frontend receives the original target")
		prog, err := ssaapi.Parse("a = 1")
		require.NoError(t, err)
		prog.Program.Name = programName
		prog.Program.FrontendKind = ssaconfig.FrontendKindBinary
		return []*ssaapi.Program{prog}, nil
	}

	result, err := syntaxflow_scan.ScanProject(context.Background(),
		ssaconfig.WithCodeSourceKind(ssaconfig.CodeSourceLocal),
		ssaconfig.WithCodeSourceLocalFile(dir),
		ssaconfig.WithProjectRawLanguage("golang"),
		ssaconfig.WithSetProgramName(fmt.Sprintf("%s-root-%s", t.Name(), uuid.NewString())),
		syntaxflow_scan.WithMode(syntaxflow_scan.SSAMode),
		syntaxflow_scan.WithAllBinary(true),
	)
	require.True(t, sourceCalled)
	require.True(t, binaryCalled)
	require.NoError(t, err, "one failed kind must not discard the other kind's program")
	require.True(t, result.Succeeded)
	require.Contains(t, result.FrontendPrograms["binary"], programName)
}

func TestScanProjectAllBinaryClaimsJarTargetFromSource(t *testing.T) {
	jarPath, err := ssatest.GetJarFile()
	require.NoError(t, err)

	originalCompile := syntaxflow_scan.CompileProject
	originalBinary := syntaxflow_scan.CompileBinaryProject
	t.Cleanup(func() {
		syntaxflow_scan.CompileProject = originalCompile
		syntaxflow_scan.CompileBinaryProject = originalBinary
	})
	syntaxflow_scan.CompileProject = func(context.Context, *ssaconfig.Config, ...ssaconfig.Option) (*ssaapi.Program, error) {
		t.Fatal("a jar target claimed by the binary kind must not compile as source")
		return nil, nil
	}

	programName := fmt.Sprintf("%s-%s", t.Name(), uuid.NewString())
	var gotTarget string
	syntaxflow_scan.CompileBinaryProject = func(_ context.Context, _ *ssaconfig.Config, target string, _ ...ssaconfig.Option) ([]*ssaapi.Program, error) {
		gotTarget = target
		prog, err := ssaapi.Parse("a = 1")
		require.NoError(t, err)
		prog.Program.Name = programName
		prog.Program.FrontendKind = ssaconfig.FrontendKindBinary
		return []*ssaapi.Program{prog}, nil
	}

	result, err := syntaxflow_scan.ScanProject(context.Background(),
		ssaconfig.WithCodeSourceKind(ssaconfig.CodeSourceLocal),
		ssaconfig.WithCodeSourceLocalFile(jarPath),
		ssaconfig.WithSetProgramName(fmt.Sprintf("%s-root-%s", t.Name(), uuid.NewString())),
		syntaxflow_scan.WithMode(syntaxflow_scan.SSAMode),
		syntaxflow_scan.WithAllBinary(true),
	)
	require.NoError(t, err)
	require.Equal(t, jarPath, gotTarget)
	require.True(t, result.Succeeded)
	require.Contains(t, result.FrontendPrograms["binary"], programName)
}
