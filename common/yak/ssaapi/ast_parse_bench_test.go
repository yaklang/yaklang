//go:build !irify_exclude

package ssaapi_test

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/antlr/v4"
	js2ssa "github.com/yaklang/yaklang/common/yak/JS2ssa"
	"github.com/yaklang/yaklang/common/yak/antlr4ast"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

type astParseFixture struct {
	language ssaconfig.Language
	source   string
	corpus   string
	suffixes string
}

var astParseFixtures = []astParseFixture{
	{ssaconfig.JAVA, "package demo; class Counter { int inc(int n) { return n + 1; } }\n", "commons-lang/src/main", ".java"},
	{ssaconfig.PYTHON, "def inc(n: int) -> int:\n    return n + 1\n", "flask/src", ".py"},
	{ssaconfig.GO, "package demo\nfunc inc(n int) int { return n + 1 }\n", "gin", ".go"},
	{ssaconfig.PHP, "<?php function inc(int $n): int { return $n + 1; }\n", "Slim/Slim", ".php"},
	{ssaconfig.TS, "export function inc(n: number): number { return n + 1; }\n", "juice-shop/lib", ".ts"},
	{"js", "function inc(n) { return n + 1; }\nmodule.exports = inc;\n", "express/lib", ".js"},
	{ssaconfig.C, "int inc(int n) { return n + 1; }\n", "cJSON", ".c"},
	{ssaconfig.CPP, "namespace demo { int inc(int n) { return n + 1; } }\n", "itc-cpp", ".cpp .cc .cxx"},
	{ssaconfig.CSHARP, "class Counter { static int Inc(int n) { return n + 1; } }\n", "WebGoat.NET/WebGoat", ".cs"},
	{ssaconfig.RUST, "pub fn inc(n: i32) -> i32 { n + 1 }\n", "ripgrep/crates", ".rs"},
	{ssaconfig.KOTLIN, "package demo\nfun inc(n: Int): Int = n + 1\n", "okhttp/okhttp", ".kt"},
	{ssaconfig.SCALA, "object Counter { def inc(n: Int): Int = n + 1 }\n", "scala", ".scala"},
	{ssaconfig.LUA, "local function inc(n)\n    return n + 1\nend\nreturn inc(4)\n", "lua-resty-core/lib", ".lua"},
	{ssaconfig.BASH, "inc() {\n    echo $(( $1 + 1 ))\n}\ninc 4\n", "nvm", ".sh"},
	{ssaconfig.OBJC, "@interface Counter : NSObject\n@end\n@implementation Counter\n- (int)inc:(int)n { return n + 1; }\n@end\n", "objective-c", ".m"},
	{ssaconfig.SWIFT, "func inc(_ n: Int) -> Int { return n + 1 }\n", "swift", ".swift"},
	{ssaconfig.Yak, "inc = func(n) { return n + 1 }\nprintln(inc(4))\n", "", ".yak"},
	{ssaconfig.PERL, "sub inc { my ($n) = @_; return $n + 1; }\nmy $x = inc(4);\n", "perl", ".pl .pm .t"},
	{ssaconfig.ERLANG, "-module(demo).\ninc(N) -> N + 1.\n", "erlang", ".erl .hrl"},
	{ssaconfig.RUBY, "def inc(n)\n  n + 1\nend\n", "ruby", ".rb .rake"},
	{ssaconfig.R, "inc <- function(n) {\n  n + 1\n}\n", "r", ".r .R"},
	{ssaconfig.FORTRAN, "integer function inc(n)\ninteger :: n\ninc = n + 1\nend function inc\n", "fortran", ".f90 .f .F90"},
}

func astParseBuilder(t testing.TB, language ssaconfig.Language) ssa.Builder {
	t.Helper()
	create, ok := ssaapi.BuilderCreatorFor(language)
	require.True(t, ok, "no SSA frontend for %s", language)
	return create()
}

func TestFrontendParseASTSmoke(t *testing.T) {
	covered := make(map[ssaconfig.Language]bool)
	for _, fixture := range astParseFixtures {
		covered[ssaconfig.CanonicalLanguage(fixture.language)] = true
		t.Run(fixture.language.String(), func(t *testing.T) {
			builder := astParseBuilder(t, fixture.language)
			ast, err := builder.ParseAST(fixture.source, builder.GetAntlrCache())
			require.NoError(t, err)
			require.NotNil(t, ast)
			if wrapped, ok := ast.(*antlr4ast.AST); ok {
				require.NotNil(t, wrapped.Context)
				releaser, ok := wrapped.GetParser().(interface{ ReleaseParseState() })
				require.True(t, ok)
				releaser.ReleaseParseState()
				require.Nil(t, wrapped.Context)
				return
			}
			switch fixture.language {
			case ssaconfig.Yak, ssaconfig.TS, "js", ssaconfig.BASH:
			default:
				requireReleasedParseState(t, ast)
			}
		})
	}
	for language := range ssaapi.LanguageBuilderCreater {
		require.True(t, covered[language], "missing AST fixture for %s", language)
	}
	t.Run("legacy_js", func(t *testing.T) {
		const source = "function inc(n) { return n + 1; }\n"
		raw, err := js2ssa.Frontend(source)
		require.NoError(t, err)
		tree, err := js2ssa.ParseAST(source)
		require.NoError(t, err)
		requireReleasedParseState(t, tree)
		require.Equal(t, raw.ToStringTree(nil, raw.GetParser()), tree.ToStringTree(nil, tree.GetParser()))
	})
}

func requireReleasedParseState(t *testing.T, ast ssa.FrontAST) {
	t.Helper()
	tree, ok := ast.(interface {
		antlr.ParserRuleContext
		GetParser() antlr.Parser
	})
	require.True(t, ok, "expected an ANTLR tree, got %T", ast)
	parser := tree.GetParser()
	require.NotNil(t, parser)
	require.Nil(t, parser.GetTokenStream())
	require.Nil(t, parser.GetInterpreter())
	require.False(t, parser.HasError())
	require.NotEmpty(t, parser.GetRuleNames())
	require.NotEmpty(t, tree.GetText())
	require.NotEmpty(t, tree.GetStart().GetText())
	require.Equal(t, 1, tree.GetStart().GetLine())
}

func BenchmarkFrontendParseAST(b *testing.B) {
	for _, fixture := range astParseFixtures {
		b.Run(fixture.language.String(), func(b *testing.B) {
			builder := astParseBuilder(b, fixture.language)
			cache := builder.GetAntlrCache()
			ast, err := builder.ParseAST(fixture.source, cache)
			require.NoError(b, err)
			require.NotNil(b, ast)
			b.SetBytes(int64(len(fixture.source)))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				ast, err := builder.ParseAST(fixture.source, cache)
				if err != nil || ast == nil {
					b.Fatalf("ParseAST returned %T, %v", ast, err)
				}
			}
		})
	}
}

// TestFrontendParseASTCorpusReport samples up to this many evenly spaced paths
// from each lexically ordered corpus. Keep the input digest and GOMAXPROCS fixed
// when comparing runs. The report uses decimal kB and MB, like testing.B.
const astCorpusSampleSize = 32

func TestFrontendParseASTCorpusReport(t *testing.T) {
	root := os.Getenv("YAK_AST_BENCH_ROOT")
	if root == "" {
		t.Skip("set YAK_AST_BENCH_ROOT to the benchmarks directory")
	}
	info, err := os.Stat(root)
	require.NoError(t, err)
	require.True(t, info.IsDir(), "YAK_AST_BENCH_ROOT must be a directory")
	t.Logf("go=%s os=%s arch=%s gomaxprocs=%d", runtime.Version(), runtime.GOOS, runtime.GOARCH, runtime.GOMAXPROCS(0))
	for _, fixture := range astParseFixtures {
		t.Run(fixture.language.String(), func(t *testing.T) {
			measureASTCorpus(t, root, fixture)
		})
	}
}

func measureASTCorpus(t *testing.T, root string, fixture astParseFixture) {
	sample := readASTCorpusSample(t, root, fixture)
	builder := astParseBuilder(t, fixture.language)
	cache := builder.GetAntlrCache()
	_, err := builder.ParseAST(fixture.source, cache)
	require.NoError(t, err)

	trees := make([]ssa.FrontAST, len(sample.sources))
	parseErrors := 0
	var before, after, retained, released runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	start := time.Now()
	for i, source := range sample.sources {
		ast, err := builder.ParseAST(source, cache)
		if err != nil || ast == nil {
			parseErrors++
			continue
		}
		trees[i] = ast
	}
	elapsed := time.Since(start)
	runtime.ReadMemStats(&after)

	// Allow the same worker cache to survive both GCs. The difference measures
	// live heap held by the successful AST batch, including parser state they retain.
	runtime.GC()
	runtime.ReadMemStats(&retained)
	clear(trees)
	runtime.GC()
	runtime.ReadMemStats(&released)
	runtime.KeepAlive(cache)
	runtime.KeepAlive(sample.sources)
	t.Logf("language=%s corpus=%q sha256=%x files=%d total_kb=%.3f elapsed_ms=%.3f mb_per_sec=%.3f alloc_mb=%.3f parse_errors=%d retained_mb=%.3f",
		fixture.language, sample.corpus, sample.digest[:], len(sample.paths), float64(sample.totalBytes)/1e3, float64(elapsed)/float64(time.Millisecond),
		float64(sample.totalBytes)/1e6/elapsed.Seconds(), float64(after.TotalAlloc-before.TotalAlloc)/1e6, parseErrors,
		float64(int64(retained.HeapAlloc)-int64(released.HeapAlloc))/1e6)
}

type astCorpusSample struct {
	corpus     string
	paths      []string
	sources    []string
	totalBytes int
	digest     [sha256.Size]byte
}

func readASTCorpusSample(t *testing.T, root string, fixture astParseFixture) astCorpusSample {
	t.Helper()
	return readASTCorpusSampleSize(t, root, fixture, astCorpusSampleSize)
}

func readASTCorpusSampleSize(t *testing.T, root string, fixture astParseFixture, limit int) astCorpusSample {
	t.Helper()
	corpus := astCorpusPath(t, root, fixture)
	suffixes := strings.Fields(fixture.suffixes)
	var paths []string
	err := fs.WalkDir(os.DirFS(corpus), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && path != "." && (strings.HasPrefix(entry.Name(), ".") || entry.Name() == "node_modules") {
			return fs.SkipDir
		}
		if entry.Type().IsRegular() && slices.Contains(suffixes, strings.ToLower(filepath.Ext(path))) {
			paths = append(paths, path)
		}
		return nil
	})
	require.NoError(t, err)
	require.NotEmpty(t, paths, "no %s files under %s", fixture.suffixes, corpus)
	slices.Sort(paths)
	if len(paths) > limit {
		sample := make([]string, limit)
		for i := range sample {
			sample[i] = paths[i*(len(paths)-1)/(len(sample)-1)]
		}
		paths = sample
	}

	// Keep filesystem I/O and source allocation outside the measured interval.
	digest := sha256.New()
	sources := make([]string, len(paths))
	totalBytes := 0
	for i, path := range paths {
		data, err := fs.ReadFile(os.DirFS(corpus), path)
		require.NoError(t, err)
		sources[i] = string(data)
		totalBytes += len(data)
		fmt.Fprintf(digest, "%q %x\n", path, sha256.Sum256(data))
	}

	return astCorpusSample{corpus: corpus, paths: paths, sources: sources, totalBytes: totalBytes, digest: [sha256.Size]byte(digest.Sum(nil))}
}

func astCorpusPath(t *testing.T, root string, fixture astParseFixture) string {
	t.Helper()
	if fixture.language == ssaconfig.Yak {
		return repoRootPath(t, "common/yak/yak2ssa/test/code")
	}
	path := filepath.Join(root, filepath.FromSlash(fixture.corpus))
	_, err := os.Stat(path)
	if os.IsNotExist(err) {
		switch fixture.language {
		case ssaconfig.CPP:
			return filepath.Join(root, "itc-benchmarks")
		case ssaconfig.TS:
			return repoRootPath(t, "common/yak/typescript/ts2ssa/tests/code")
		case ssaconfig.SCALA:
			return repoRootPath(t, "common/yak/scala/scala2ssa/test/code")
		}
	}
	require.NoError(t, err)
	return path
}
