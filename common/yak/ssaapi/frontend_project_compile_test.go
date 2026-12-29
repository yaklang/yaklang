//go:build !irify_exclude

package ssaapi_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// A deferred file build can recover a panic without failing ParseProject.
// Check both diagnostic channels and actual source-backed IR, not just err.
func checkProjectBuild(t *testing.T, progs ssaapi.Programs, err error) map[string]int {
	t.Helper()
	require.NoError(t, err)
	require.NotEmpty(t, progs)
	calls := make(map[string]int)
	for _, p := range progs {
		d := p.Program.CompileDiagnostics()
		require.False(t, d.Incomplete(), "incomplete project: %+v", d)
		require.Positive(t, d.Inputs.PlannedFiles)
		for _, diagnostic := range p.GetErrors() {
			if diagnostic.Kind == ssa.Error {
				t.Errorf("%s", diagnostic.String())
			}
		}
		insts := ssa.MatchInstructionByOpcodesResident(p.Program, ssa.SSAOpcodeCall)
		for _, inst := range insts {
			if path := ssa.InstructionFilePath(inst); path != "" {
				calls[filepath.Base(path)]++
			}
		}
		t.Logf("planned=%d instructions=%d calls=%d", d.Inputs.PlannedFiles, p.Program.Cache.CountInstruction(), len(insts))
	}
	require.NotEmpty(t, calls, "no calls with source locations; check for a token-only parse")
	return calls
}

func TestFrontendProjectBodies(t *testing.T) {
	for _, tc := range []struct {
		language ssaconfig.Language
		files    map[string]string
	}{
		{ssaconfig.SWIFT, map[string]string{
			"Sources/Report.swift": `func report(_ n: Int) { print(n) }`,
			"Sources/main.swift":   `report(42)`,
		}},
		{ssaconfig.OBJC, map[string]string{
			"Report.m": `@implementation Report
- (void)emit:(int)n { println(n); }
@end`,
			"main.m": `void run(Report *report) { [report emit:42]; }`,
		}},
		{ssaconfig.ERLANG, map[string]string{
			"multi.erl": `-module(multi).
fetch() -> ok.
fetch(0) -> zero;
fetch(X) -> case input(X) of yes -> println(X); _ -> no end.
run() -> fetch(), fetch(1).`,
			"match.erl": `-module(match).
f({tag, X}) -> println(X);
f(_) -> ok.
run() -> f(false).`,
		}},
		{ssaconfig.R, map[string]string{
			"returns.R": "f <- function(x) { return(x); unreachable()() }\nprint(f(7))\n",
			"members.R": "opts <- NULL\nopts$fn <- function(x) x\nprint(opts$fn(42))\n",
		}},
		{ssaconfig.PERL, map[string]string{
			"scripts/report": "#!/usr/bin/env -S perl -w\nuse strict; local $ENV{MODE} = 'ok'; print $ENV{MODE};\n",
			"lib/report.pm":  "package Report; my $pattern = qr/abc/; sub emit { print 42; }\n",
		}},
		{ssaconfig.RUBY, map[string]string{
			"service.rb": "require 'demo'\nclass Service\n  def send_value(x)\n    x.emit(42)\n  end\nend\n",
			"app.rb":     "require_relative 'service'\nputs 7\n",
		}},
		{ssaconfig.FORTRAN, map[string]string{
			"long.f90": strings.Repeat("! padding\n", 7000) + "program demo\ninteger :: c\nc = 7\ncall show(c)\nend program demo\n",
			"show.f90": "subroutine show(x)\ninteger :: x\nprint *, x\nend subroutine show\n",
		}},
	} {
		t.Run(string(tc.language), func(t *testing.T) {
			fs := filesys.NewVirtualFs()
			for name, src := range tc.files {
				fs.AddFile(name, src)
			}
			progs, err := ssaapi.ParseProjectWithFS(fs, ssaapi.WithLanguage(tc.language), ssaapi.WithMemory(), ssaapi.WithStrictMode(true))
			calls := checkProjectBuild(t, progs, err)
			require.Equal(t, len(tc.files), progs[0].Program.CompileDiagnostics().Inputs.PlannedFiles)
			for name := range tc.files {
				require.Positive(t, calls[filepath.Base(name)], "missing body in %s", name)
			}
		})
	}
}

// YAK_SSA_PROJECT_CORPUS points at <language>/<repository>/ checkouts.
// Compile each repository separately, including tests and fixtures, unlike
// the normal production default that prunes test directories.
func TestFrontendProjectCorpus(t *testing.T) {
	root := os.Getenv("YAK_SSA_PROJECT_CORPUS")
	if root == "" {
		t.Skip("set YAK_SSA_PROJECT_CORPUS to the local corpus root")
	}
	for _, lang := range []ssaconfig.Language{ssaconfig.PERL, ssaconfig.ERLANG, ssaconfig.RUBY, ssaconfig.R, ssaconfig.FORTRAN} {
		t.Run(string(lang), func(t *testing.T) {
			dir := filepath.Join(root, string(lang))
			repos, err := os.ReadDir(dir)
			require.NoError(t, err)
			projects := 0
			for _, repo := range repos {
				if !repo.IsDir() || strings.HasPrefix(repo.Name(), ".") {
					continue
				}
				projects++
				t.Run(repo.Name(), func(t *testing.T) {
					progs, err := ssaapi.ParseProjectFromPath(filepath.Join(dir, repo.Name()), ssaapi.WithLanguage(lang),
						ssaapi.WithMemory(), ssaapi.WithStrictMode(true), ssaconfig.WithCompileDisableDefaultExcludes(true))
					checkProjectBuild(t, progs, err)
				})
			}
			require.Positive(t, projects, "no projects under %s", dir)
		})
	}
}
