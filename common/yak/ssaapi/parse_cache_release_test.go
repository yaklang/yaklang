package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// A parse worker keeps its grammar tables between batches, so the batch
// barrier has to drop them. Resetting in place matters: a nil DFA slice would
// make the next AdaptivePredict index a nil decision table.
func TestReleaseParseCachesResetsWorkerDFA(t *testing.T) {
	vf := filesys.NewVirtualFs()
	vf.AddFile("a/A.java", `package a; class A { int f() { return 1; } }`)
	cfg, err := DefaultConfig(WithFileSystem(vf), WithLanguage(ssaconfig.JAVA), WithMemory())
	require.NoError(t, err)

	parser := newAntlrASTParseWorker(cfg)
	first := cfg.parseWorkerStore(parser)
	// The pool has one slot per worker; a serial compile reuses that slot.
	require.Same(t, first, cfg.parseWorkerStore(parser))
	state := parser.workerState(first)
	require.NotNil(t, state.cache)
	before := state.cache.ParserDfaCache
	state.filesParsed = 7
	state.bytesSinceReset = 1024

	require.Equal(t, 1, cfg.ReleaseParseCaches())

	after := state.cache.ParserDfaCache
	require.NotEmpty(t, after)
	require.NotSame(t, before[0], after[0], "the learned DFA must become unreachable")
	require.Zero(t, state.filesParsed)
	require.Zero(t, state.bytesSinceReset)
}

func TestReleaseParseCachesWithoutWorkers(t *testing.T) {
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile)
	require.NoError(t, err)
	config := &Config{Config: cfg}
	require.Zero(t, config.ReleaseParseCaches())
	var nilConfig *Config
	require.Zero(t, nilConfig.ReleaseParseCaches())
}
