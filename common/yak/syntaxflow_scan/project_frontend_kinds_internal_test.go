package syntaxflow_scan

import (
	"context"
	"encoding/binary"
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
	return &Config{Config: base, ScanTaskCallback: &ScanTaskCallback{}}
}

func writeTestELF(t *testing.T, dir string) string {
	t.Helper()
	raw := make([]byte, 64)
	copy(raw, []byte{0x7f, 'E', 'L', 'F', 2, 1, 1})
	binary.LittleEndian.PutUint16(raw[16:], 2)
	binary.LittleEndian.PutUint16(raw[18:], 62)
	binary.LittleEndian.PutUint32(raw[20:], 1)
	binary.LittleEndian.PutUint64(raw[24:], 0x401000)
	binary.LittleEndian.PutUint16(raw[52:], 64)
	binary.LittleEndian.PutUint16(raw[58:], 64)
	path := filepath.Join(dir, "sample")
	require.NoError(t, os.WriteFile(path, raw, 0o644))
	return path
}

func TestProjectCompileJobsDefaultIsSingleSourceJob(t *testing.T) {
	target := t.TempDir()
	cfg := newTestProjectConfig(t, target)
	jobs, plans, err := projectCompileJobs(context.Background(), cfg)
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	require.Equal(t, ssaconfig.FrontendKindSource, jobs[0].Kind)
	require.False(t, jobs[0].HideArchives)
	require.Len(t, plans, 1)
}

func TestProjectCompileJobsBinaryOnDirectoryHidesArchives(t *testing.T) {
	target := t.TempDir()
	cfg := newTestProjectConfig(t, target, WithAllBinary(true))
	jobs, _, err := projectCompileJobs(context.Background(), cfg)
	require.NoError(t, err)
	require.Len(t, jobs, 2)
	require.Equal(t, ssaconfig.FrontendKindSource, jobs[0].Kind)
	require.True(t, jobs[0].HideArchives, "archives belong to the binary kind")
	require.Equal(t, ssaconfig.FrontendKindBinary, jobs[1].Kind)
	require.Equal(t, target, jobs[1].Target)
}

func TestProjectCompileJobsAllLanguageAndBinary(t *testing.T) {
	target := t.TempDir()
	cfg := newTestProjectConfig(t, target, WithAllBinary(true))
	cfg.allLanguages = true
	cfg.SetProgramName("all-language-binary")

	jobs, plans, err := projectCompileJobs(context.Background(), cfg)
	require.NoError(t, err)
	require.Greater(t, len(jobs), 1, "one source job per language plus one binary job")
	last := jobs[len(jobs)-1]
	require.Equal(t, ssaconfig.FrontendKindBinary, last.Kind)

	sourceJobs := 0
	for _, job := range jobs {
		if job.Kind.IsSource() {
			sourceJobs++
			require.True(t, job.HideArchives)
			require.False(t, job.Config.GetCodeSourceJarRecursiveParse(),
				"the source compile must not expand archives the binary kind decompiles")
		}
	}
	require.Equal(t, len(ssaapi.LanguageBuilderCreater), sourceJobs)
	require.Len(t, plans, 2)
}

func TestProjectCompileJobsBinaryClaimsFileTarget(t *testing.T) {
	elf := writeTestELF(t, t.TempDir())
	cfg := newTestProjectConfig(t, elf, WithAllBinary(true))
	jobs, plans, err := projectCompileJobs(context.Background(), cfg)
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	require.Equal(t, ssaconfig.FrontendKindBinary, jobs[0].Kind)
	require.Len(t, plans, 2)
	require.False(t, plans[0].Run, "the source kind is claimed by the binary kind")
}

func TestProjectCompileJobsBinaryClaimsJarTarget(t *testing.T) {
	jarPath, err := filepath.Abs("../ssaapi/test/ssatest/testfile/test.jar")
	require.NoError(t, err)
	require.FileExists(t, jarPath)
	cfg := newTestProjectConfig(t, jarPath, WithAllBinary(true))
	jobs, plans, err := projectCompileJobs(context.Background(), cfg)
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	require.Equal(t, ssaconfig.FrontendKindBinary, jobs[0].Kind)
	require.Equal(t, "java-archive", jobs[0].Subtype)
	require.False(t, plans[0].Run)
}
