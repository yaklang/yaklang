package ssaapi

import (
	"runtime/debug"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/antlr/v4"

	"github.com/yaklang/yaklang/common/utils/diagnostics"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

type fakeAntlrAnalyzer struct {
	newCache func() *ssa.AntlrCache
	parseAST func(*ssa.AntlrCache)
}

func (f *fakeAntlrAnalyzer) WrapWithPreprocessedFS(fs fi.FileSystem, _ bool) fi.FileSystem {
	return fs
}

func (f *fakeAntlrAnalyzer) InitHandler(*ssa.FunctionBuilder) {}

func (f *fakeAntlrAnalyzer) FilterPreHandlerFile(string) bool {
	return false
}

func (f *fakeAntlrAnalyzer) FilterParseAST(string) bool {
	return true
}

func (f *fakeAntlrAnalyzer) ParseAST(src string, cache *ssa.AntlrCache) (ssa.FrontAST, error) {
	if f.parseAST != nil {
		f.parseAST(cache)
	}
	return src, nil
}

func (f *fakeAntlrAnalyzer) GetAntlrCache() *ssa.AntlrCache {
	if f.newCache != nil {
		return f.newCache()
	}
	return newTestAntlrCache()
}

func (f *fakeAntlrAnalyzer) PreHandlerProject(fi.FileSystem, ssa.FrontAST, *ssa.FunctionBuilder, *memedit.MemEditor) error {
	return nil
}

func (f *fakeAntlrAnalyzer) PreHandlerFile(ssa.FrontAST, *memedit.MemEditor, *ssa.FunctionBuilder) {}

func (f *fakeAntlrAnalyzer) AfterPreHandlerProject(*ssa.FunctionBuilder) {}

func (f *fakeAntlrAnalyzer) UsesDeferredFileBuild() bool {
	return false
}

func (f *fakeAntlrAnalyzer) Clearup() {}

func resetAntlrCacheResetConfigForTest() {
	antlrCacheResetEveryFilesOnce = sync.Once{}
	antlrCacheResetEveryFilesCached = 0
	antlrCacheResetEveryBytesOnce = sync.Once{}
	antlrCacheResetEveryBytesCached = 0
}

func newTestAntlrCache() *ssa.AntlrCache {
	return &ssa.AntlrCache{
		ParserATN: &antlr.ATN{
			DecisionToState: []antlr.DecisionState{antlr.NewBaseDecisionState()},
		},
		ParserDfaCache:               []*antlr.DFA{antlr.NewDFA(antlr.NewBaseDecisionState(), 0)},
		ParserPredictionContextCache: antlr.NewPredictionContextCache(),
	}
}

func TestAntlrCacheResetDefaults(t *testing.T) {
	t.Cleanup(resetAntlrCacheResetConfigForTest)
	resetAntlrCacheResetConfigForTest()

	require.Equal(t, 0, antlrCacheResetEveryFiles())
	require.Equal(t, int64(64*1024*1024), antlrCacheResetEveryBytes())
}

func TestAntlrCacheResetEnvParsing(t *testing.T) {
	t.Cleanup(resetAntlrCacheResetConfigForTest)
	resetAntlrCacheResetConfigForTest()
	t.Setenv("YAK_ANTLR_CACHE_RESET_FILES", "7")
	t.Setenv("YAK_ANTLR_CACHE_RESET_BYTES", "2MB")

	require.Equal(t, 7, antlrCacheResetEveryFiles())
	require.Equal(t, int64(2*1024*1024), antlrCacheResetEveryBytes())

	resetAntlrCacheResetConfigForTest()
	t.Setenv("YAK_ANTLR_CACHE_RESET_FILES", "0")
	t.Setenv("YAK_ANTLR_CACHE_RESET_BYTES", "off")
	require.Equal(t, 0, antlrCacheResetEveryFiles())
	require.Equal(t, int64(0), antlrCacheResetEveryBytes())
}

func TestAntlrASTParseWorker_ResetRuntimeCachesByFileCount(t *testing.T) {
	parser := &antlrASTParseWorker{
		language:        &fakeAntlrAnalyzer{},
		languageName:    "test",
		resetEveryFiles: 2,
		resetEveryBytes: 0,
	}
	cache := parser.loadWorkerCache()
	firstDFA := cache.ParserDfaCache[0]
	firstPredictionCache := cache.ParserPredictionContextCache

	_, err := parser.parseFileAST("a.test", "1")
	require.NoError(t, err)
	require.Same(t, firstDFA, cache.ParserDfaCache[0])
	require.Same(t, firstPredictionCache, cache.ParserPredictionContextCache)

	_, err = parser.parseFileAST("b.test", "2")
	require.NoError(t, err)
	require.Same(t, firstDFA, cache.ParserDfaCache[0])
	require.Same(t, firstPredictionCache, cache.ParserPredictionContextCache)
	require.NotSame(t, cache, parser.loadWorkerCache())
}

func TestAntlrASTParseWorker_ResetRuntimeCachesBySourceBytes(t *testing.T) {
	parser := &antlrASTParseWorker{
		language:        &fakeAntlrAnalyzer{},
		languageName:    "test",
		resetEveryFiles: 0,
		resetEveryBytes: 4,
	}
	cache := parser.loadWorkerCache()

	_, err := parser.parseFileAST("a.test", "12")
	require.NoError(t, err)
	require.Same(t, cache, parser.loadWorkerCache())

	_, err = parser.parseFileAST("b.test", "34")
	require.NoError(t, err)
	require.NotSame(t, cache, parser.loadWorkerCache())
}

func TestAntlrASTParseWorker_PreservesSmallCacheAtWatermarkCheck(t *testing.T) {
	worker := &antlrASTParseWorker{
		language:        &fakeAntlrAnalyzer{},
		languageName:    "test",
		resetEveryBytes: 4,
		cacheMaxBytes:   antlrCacheMaxRuntimeBytes,
	}
	cache := worker.loadWorkerCache()
	_, err := worker.parseFileAST("a.test", "1234")
	require.NoError(t, err)
	require.Same(t, cache, worker.loadWorkerCache())
	require.Zero(t, worker.bytesSinceCheck)
}

func TestAntlrASTParseWorker_ConcurrentGenerationSwap(t *testing.T) {
	const workers = 8
	started := make(chan *ssa.AntlrCache, workers)
	resume := make(chan struct{})
	var created int
	worker := &antlrASTParseWorker{
		language: &fakeAntlrAnalyzer{
			newCache: func() *ssa.AntlrCache {
				created++
				return newTestAntlrCache()
			},
			parseAST: func(cache *ssa.AntlrCache) {
				started <- cache
				<-resume
				cache.ApproxBytes()
			},
		},
		resetEveryFiles: 1,
		cacheMaxBytes:   1,
	}
	var group sync.WaitGroup
	for i := 0; i < workers; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			_, _ = worker.parseFileAST("file.test", "source")
		}()
	}
	first := <-started
	var shared []*ssa.AntlrCache
	for i := 1; i < workers; i++ {
		shared = append(shared, <-started)
	}
	firstDFA := first.ParserDfaCache[0]
	firstContextCache := first.ParserPredictionContextCache
	// Force rotation with all workers still using the old generation. Their
	// subsequent watermark checks must not rotate the new generation again.
	worker.noteCacheUsage(first, 0)
	close(resume)
	group.Wait()
	for _, cache := range shared {
		require.Same(t, first, cache)
	}
	require.NotSame(t, first, worker.loadWorkerCache())
	require.Same(t, firstDFA, first.ParserDfaCache[0])
	require.Same(t, firstContextCache, first.ParserPredictionContextCache)
	require.Equal(t, 2, created)
}

func newASTWindowTestConfig(t *testing.T, language ssaconfig.Language, concurrency int, projectBytes int64, diag bool) *Config {
	t.Helper()

	cfg, err := ssaconfig.NewCLIScanConfig(
		ssaconfig.WithProjectLanguage(language),
		ssaconfig.WithCompileConcurrency(concurrency),
		ssaconfig.WithCompileDiagnostics(diag),
	)
	require.NoError(t, err)
	cfg.SetCompileProjectBytes(projectBytes)
	return &Config{Config: cfg}
}

func TestResolveASTBuildWindow_PHPTraceKeepsBalancedWindow(t *testing.T) {
	oldLevel := diagnostics.GetLevel()
	diagnostics.SetLevel(diagnostics.LevelLow)
	t.Cleanup(func() {
		diagnostics.SetLevel(oldLevel)
	})
	t.Setenv("YAK_SSA_AST_MEMORY_BUDGET", "10GiB")

	cfg := newASTWindowTestConfig(t, ssaconfig.PHP, 12, 60*1024*1024, true)
	decision := cfg.resolveASTBuildWindow(cfg.GetCompileConcurrency())

	require.True(t, decision.largeProject)
	require.False(t, decision.diagnosticsHeavy) // diagnostics monitoring removed
	require.Equal(t, 2, decision.window)
	require.Equal(t, int64(10*1024*1024*1024), decision.budgetBytes)
	require.Equal(t, int64(4*1024*1024*1024), decision.slotCostBytes)
}

func TestResolveASTBuildWindow_PHPWithoutTraceAllowsMoreCPU(t *testing.T) {
	oldLevel := diagnostics.GetLevel()
	diagnostics.SetLevel(diagnostics.LevelNormal)
	t.Cleanup(func() {
		diagnostics.SetLevel(oldLevel)
	})
	t.Setenv("YAK_SSA_AST_MEMORY_BUDGET", "10GiB")

	cfg := newASTWindowTestConfig(t, ssaconfig.PHP, 12, 60*1024*1024, false)
	decision := cfg.resolveASTBuildWindow(cfg.GetCompileConcurrency())

	require.True(t, decision.largeProject)
	require.False(t, decision.diagnosticsHeavy)
	require.Equal(t, 2, decision.window)
	require.Equal(t, int64(4*1024*1024*1024), decision.slotCostBytes)
}

func TestResolveASTBuildWindow_PHPLowBudgetFallsBackToOne(t *testing.T) {
	t.Setenv("YAK_SSA_AST_MEMORY_BUDGET", "6GiB")

	cfg := newASTWindowTestConfig(t, ssaconfig.PHP, 12, 60*1024*1024, true)
	decision := cfg.resolveASTBuildWindow(cfg.GetCompileConcurrency())

	require.True(t, decision.largeProject)
	require.Equal(t, 1, decision.window)
	require.Equal(t, int64(4*1024*1024*1024), decision.slotCostBytes)
}

func TestResolveASTBuildWindow_ManualWindowEnvWins(t *testing.T) {
	t.Setenv("YAK_SSA_AST_MEMORY_BUDGET", "10GiB")
	t.Setenv("YAK_SSA_AST_BUILD_WINDOW_FILES", "6")

	cfg := newASTWindowTestConfig(t, ssaconfig.PHP, 12, 60*1024*1024, true)
	decision := cfg.resolveASTBuildWindow(cfg.GetCompileConcurrency())

	require.True(t, decision.largeProject)
	require.True(t, decision.manualOverride)
	require.Zero(t, decision.window)
}

func TestResolveASTBuildWindow_SkipsSmallProjects(t *testing.T) {
	t.Setenv("YAK_SSA_AST_MEMORY_BUDGET", "10GiB")

	cfg := newASTWindowTestConfig(t, ssaconfig.PHP, 12, 4*1024*1024, true)
	decision := cfg.resolveASTBuildWindow(cfg.GetCompileConcurrency())

	require.False(t, decision.largeProject)
	require.Zero(t, decision.window)
}

func TestResolveASTBuildWindow_CFamilyUsesMemoryBudget(t *testing.T) {
	t.Setenv("YAK_SSA_AST_BUILD_WINDOW_FILES", "")
	t.Setenv("YAK_SSA_AST_MEMORY_BUDGET", "10GiB")
	for _, language := range []ssaconfig.Language{ssaconfig.C, ssaconfig.CSHARP} {
		small := newASTWindowTestConfig(t, language, 12, 4<<20, false)
		require.Zero(t, small.resolveASTBuildWindow(12).window)
		large := newASTWindowTestConfig(t, language, 12, 60<<20, false)
		require.Greater(t, large.resolveASTBuildWindow(12).window, 2)
	}
}

func TestResolveLargeProjectGCPercent_AutoForLargePreHandlerProject(t *testing.T) {
	t.Setenv("GOGC", "")
	cfg := newASTWindowTestConfig(t, ssaconfig.PHP, 12, 60*1024*1024, true)

	decision := cfg.resolveCompileProjectGCPercent(32 << 30)

	require.True(t, decision.eligible)
	require.True(t, decision.largeProject)
	require.False(t, decision.manualOverride)
	require.Equal(t, defaultLargeProjectGC, decision.percent)
	require.Equal(t, "auto:large-project", decision.source)
}

func TestResolveLargeProjectGCPercent_RespectsGOGC(t *testing.T) {
	t.Setenv("GOGC", "50")
	cfg := newASTWindowTestConfig(t, ssaconfig.PHP, 12, 60*1024*1024, true)

	decision := cfg.resolveCompileProjectGCPercent(32 << 30)

	require.True(t, decision.eligible)
	require.True(t, decision.largeProject)
	require.True(t, decision.manualOverride)
	require.Zero(t, decision.percent)
	require.Equal(t, "env:GOGC", decision.source)
}

func TestResolveLargeProjectGCPercent_EnvOverride(t *testing.T) {
	t.Setenv("GOGC", "")
	t.Setenv("YAK_SSA_GC_PERCENT", "150")
	cfg := newASTWindowTestConfig(t, ssaconfig.PHP, 12, 60*1024*1024, true)

	decision := cfg.resolveCompileProjectGCPercent(32 << 30)

	require.True(t, decision.eligible)
	require.True(t, decision.largeProject)
	require.False(t, decision.manualOverride)
	require.Equal(t, 150, decision.percent)
	require.Equal(t, "env:YAK_SSA_GC_PERCENT", decision.source)
}

func TestResolveLargeProjectGCPercent_DisabledByEnv(t *testing.T) {
	t.Setenv("GOGC", "")
	t.Setenv("YAK_SSA_GC_PERCENT", "off")
	cfg := newASTWindowTestConfig(t, ssaconfig.PHP, 12, 60*1024*1024, true)

	decision := cfg.resolveCompileProjectGCPercent(32 << 30)

	require.True(t, decision.eligible)
	require.True(t, decision.largeProject)
	require.True(t, decision.manualOverride)
	require.Zero(t, decision.percent)
	require.Equal(t, "env:YAK_SSA_GC_PERCENT", decision.source)
}

func TestResolveCompileProjectGCPercent_TunesMediumProjectWithMemoryHeadroom(t *testing.T) {
	t.Setenv("GOGC", "")
	// Exercise the automatic decision for the supplied machine budget without
	// inheriting the runner's explicit limit. This does not change Go's active
	// runtime/debug memory limit.
	t.Setenv("GOMEMLIMIT", "")
	t.Setenv(ssaCompileMemLimitEnv, "")
	t.Setenv("YAK_SSA_GC_PERCENT", "")
	t.Setenv(ssaCompileAdaptiveGCEnv, "")
	t.Setenv(ssaCompileGOGCEnv, "")
	cfg := newASTWindowTestConfig(t, ssaconfig.PHP, 12, 339173, true)

	decision := cfg.resolveCompileProjectGCPercent(32 << 30)

	require.False(t, decision.largeProject)
	require.True(t, decision.eligible)
	require.Equal(t, 100, decision.percent)
	require.Equal(t, "auto:ssa-compile", decision.source)

	// An explicit runner limit must still suppress automatic tuning.
	t.Setenv("GOMEMLIMIT", "2GiB")
	require.False(t, cfg.resolveCompileProjectGCPercent(32<<30).eligible)
}

func TestResolveCompileProjectGCPercent_KeepsLowMemoryAndTinyProjects(t *testing.T) {
	t.Setenv("GOGC", "")
	medium := newASTWindowTestConfig(t, ssaconfig.PHP, 12, 4*1024*1024, true)
	require.False(t, medium.resolveCompileProjectGCPercent(4<<30).eligible)
	tiny := newASTWindowTestConfig(t, ssaconfig.PHP, 12, 32*1024-1, true)
	require.False(t, tiny.resolveCompileProjectGCPercent(32<<30).eligible)
}

func TestResolveCompileProjectGCPercent_TunesSmallANTLRProjects(t *testing.T) {
	for _, name := range []string{"GOGC", "GOMEMLIMIT", "YAK_SSA_GC_PERCENT", ssaCompileMemLimitEnv, ssaCompileAdaptiveGCEnv, ssaCompileGOGCEnv} {
		t.Setenv(name, "")
	}
	for _, language := range []ssaconfig.Language{ssaconfig.GO, ssaconfig.RUST, ssaconfig.KOTLIN, ssaconfig.CSHARP, ssaconfig.C, ssaconfig.CPP} {
		if _, ok := BuilderCreatorFor(language); !ok {
			continue
		}
		cfg := newASTWindowTestConfig(t, language, 12, 32<<10, false)
		decision := cfg.resolveCompileProjectGCPercent(32 << 30)
		require.True(t, decision.eligible, language)
		require.Equal(t, "auto:ssa-compile", decision.source)
		percent := 100
		switch language {
		case ssaconfig.C:
			percent = 80
		case ssaconfig.GO:
			// Go builds the largest live graphs here; 40 keeps the GC goal close
			// to the live set instead of waiting for another live-set of garbage.
			percent = 40
		}
		require.Equal(t, percent, decision.percent)
	}
}

func TestResolveCompileProjectGCPercent_RespectsAdaptiveGC(t *testing.T) {
	t.Setenv("GOGC", "")
	t.Setenv(ssaCompileAdaptiveGCEnv, "1")
	cfg := newASTWindowTestConfig(t, ssaconfig.JAVA, 12, 931225, true)
	decision := cfg.resolveCompileProjectGCPercent(32 << 30)
	require.True(t, decision.manualOverride)
	require.Equal(t, "env:YAK_SSA_COMPILE_ADAPTIVE_GC", decision.source)
}

func TestCompileGCPercentScopesRestoreActiveTarget(t *testing.T) {
	original := debug.SetGCPercent(200)
	t.Cleanup(func() { debug.SetGCPercent(original) })

	previous, restoreLow := beginCompileGCPercent(100)
	require.Equal(t, 200, previous)
	previous, restoreHigh := beginCompileGCPercent(150)
	require.Equal(t, 100, previous)
	require.Equal(t, 150, debug.SetGCPercent(150))

	// The original process setting must not override a still-active scope.
	restoreHigh()
	require.Equal(t, 100, debug.SetGCPercent(100))
	restoreHigh() // Restoring twice is harmless.
	restoreLow()
	require.Equal(t, 200, debug.SetGCPercent(200))
}

func TestCompileGCPercentScopesRestoreOutOfOrder(t *testing.T) {
	original := debug.SetGCPercent(8)
	t.Cleanup(func() { debug.SetGCPercent(original) })

	_, restoreFirst := beginCompileGCPercent(100)
	_, restoreSecond := beginCompileGCPercent(150)
	restoreFirst()
	require.Equal(t, 150, debug.SetGCPercent(150))
	restoreSecond()
	require.Equal(t, 8, debug.SetGCPercent(8))
}

type sizedAntlrAnalyzer struct {
	fakeAntlrAnalyzer
	sizes []int64
}

func (f *sizedAntlrAnalyzer) GetAntlrCacheForProject(n int64) *ssa.AntlrCache {
	f.sizes = append(f.sizes, n)
	return newTestAntlrCache()
}

func TestAntlrASTParseWorker_ProjectSizeAcrossGenerations(t *testing.T) {
	analyzer := &sizedAntlrAnalyzer{}
	parser := &antlrASTParseWorker{language: analyzer, projectBytes: 25000, resetEveryFiles: 2}
	for _, name := range []string{"a.test", "b.test", "c.test"} {
		_, err := parser.parseFileAST(name, "small file")
		require.NoError(t, err)
	}
	require.Equal(t, []int64{25000, 25000}, analyzer.sizes)
	unknown := &antlrASTParseWorker{language: analyzer}
	require.NotNil(t, unknown.loadWorkerCache())
	require.Len(t, analyzer.sizes, 2)
}
