package syntaxflow_scan

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func newTestProjectConfig(t *testing.T, target string, opts ...ssaconfig.Option) *Config {
	t.Helper()
	base, err := ssaconfig.NewCLIScanConfig(append([]ssaconfig.Option{
		ssaconfig.WithCodeSourceKind(ssaconfig.CodeSourceLocal),
		ssaconfig.WithCodeSourceLocalFile(target),
	}, opts...)...)
	require.NoError(t, err)
	cfg := &Config{Config: base, ScanTaskCallback: &ScanTaskCallback{}}
	ssaconfig.ApplyExtraOptions(cfg, cfg.Config)
	return cfg
}

// registerStubBinaryFrontend adds a binary form of a language that has none in
// this build, so a scheduling test can observe binary jobs without ssa_compile.
func registerStubBinaryFrontend(t *testing.T, language ssaconfig.Language, match func(string) bool) {
	t.Helper()
	original := ssaapi.LanguageBuilderCreater[language]
	stub := ssaapi.LanguageBuilder{
		Kind:  ssaapi.LanguageKindBinary,
		Match: func(_ context.Context, path string) (bool, error) { return match(path), nil },
		Compile: func(context.Context, *ssaconfig.Config, string, ...ssaconfig.Option) ([]*ssaapi.Program, []ssaconfig.InputCoverage, error) {
			return nil, nil, nil
		},
	}
	ssaapi.LanguageBuilderCreater[language] = append(append([]ssaapi.LanguageBuilder{}, original...), stub)
	t.Cleanup(func() { ssaapi.LanguageBuilderCreater[language] = original })
}

func TestProjectCompileJobsDefaultIsSingleSourceJob(t *testing.T) {
	cfg := newTestProjectConfig(t, t.TempDir())
	request, err := resolveProjectFrontendRequest(context.Background(), cfg)
	require.NoError(t, err)
	jobs, err := projectCompileJobs(cfg, request)
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	require.False(t, jobs[0].isBinary())
	require.Equal(t, cfg.GetLanguage(), jobs[0].Frontend.Language)
}

func TestProjectCompileJobsAllKindsOnDirectory(t *testing.T) {
	registerStubBinaryFrontend(t, ssaconfig.PHP, func(string) bool { return false })

	target := t.TempDir()
	cfg := newTestProjectConfig(t, target, WithAllLanguages(ssaapi.LanguageKindAll))
	ssaconfig.ApplyExtraOptions(cfg, cfg.Config)
	require.Equal(t, ssaapi.LanguageKindAll, cfg.allLanguages)

	request, err := resolveProjectFrontendRequest(context.Background(), cfg)
	require.NoError(t, err)
	require.True(t, request.TargetIsDir)

	jobs, err := projectCompileJobs(cfg, request)
	require.NoError(t, err)
	sourceJobs, binaryJobs := 0, 0
	for _, job := range jobs {
		if job.isBinary() {
			binaryJobs++
			require.Equal(t, target, job.Target)
			continue
		}
		sourceJobs++
		require.False(t, job.Config.GetCodeSourceJarRecursiveParse(),
			"archives belong to the binary frontends")
	}
	require.Equal(t, len(ssaapi.LanguageFrontends(ssaapi.LanguageKindSource)), sourceJobs)
	require.Equal(t, len(ssaapi.LanguageFrontends(ssaapi.LanguageKindBinary)), binaryJobs)
	require.Greater(t, binaryJobs, 0)
}

func TestProjectCompileJobsBinaryClaimsFileTarget(t *testing.T) {
	file := filepath.Join(t.TempDir(), "sample")
	require.NoError(t, os.WriteFile(file, []byte("binary"), 0o644))
	registerStubBinaryFrontend(t, ssaconfig.PHP, func(path string) bool { return path == file })

	cfg := newTestProjectConfig(t, file, WithAllLanguages(ssaapi.LanguageKindAll))
	request, err := resolveProjectFrontendRequest(context.Background(), cfg)
	require.NoError(t, err)
	require.False(t, request.Source, "a binary frontend claims the file")
}

func TestResolveProjectFrontendRequestUnknownKind(t *testing.T) {
	cfg := newTestProjectConfig(t, t.TempDir(), WithAllLanguages(ssaapi.LanguageKind("bogus")))
	_, err := resolveProjectFrontendRequest(context.Background(), cfg)
	require.ErrorContains(t, err, "unknown language kind")
}
