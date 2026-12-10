package ssaapi

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// Regression test for yaklang/yaklang#5690: GetValues read/wrote the
// r.symbol result cache without a lock, so concurrent first-time lookups of
// different variables raced (and could hit the unrecoverable
// `fatal error: concurrent map writes`). Run with -race.
func TestSyntaxFlowResultGetValuesConcurrentCacheRace(t *testing.T) {
	src := `package main
func f(x bool) {
	if x { return }
}
func main() { f(true) }`
	prog, err := Parse(src, WithLanguage(ssaconfig.GO))
	require.NoError(t, err)

	// Verify the rule yields both variables on a throwaway result.
	res, err := prog.SyntaxFlowWithError(`x as $start; $start --> as $target`)
	require.NoError(t, err)
	require.NotEmpty(t, res.GetValues("start"), "rule must produce $start values")
	require.NotEmpty(t, res.GetValues("target"), "rule must produce $target values")

	// Fresh result: symbol cache is empty, so every goroutine below takes
	// the cache-miss write path.
	res, err = prog.SyntaxFlowWithError(`x as $start; $start --> as $target`)
	require.NoError(t, err)

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(3)
		go func() { defer wg.Done(); _ = res.GetValues("start") }()
		go func() { defer wg.Done(); _ = res.GetValues("target") }()
		go func() { defer wg.Done(); _ = res.GetValues("_") }()
	}
	wg.Wait()

	require.NotEmpty(t, res.GetValues("start"))
	require.NotEmpty(t, res.GetValues("target"))
}
