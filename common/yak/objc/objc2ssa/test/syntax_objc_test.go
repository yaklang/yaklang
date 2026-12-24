package test

import (
	"embed"
	"os"
	"path"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/objc/objc2ssa"
)

//go:embed all:code
var codeFS embed.FS

// TestAllSyntaxForObjC_G4 checks the grammar and frontend without lowering to SSA.
func TestAllSyntaxForObjC_G4(t *testing.T) {
	budget := 5 * time.Second
	if raw := os.Getenv("YAK_OBJC_FIXTURE_PARSE_BUDGET_SEC"); raw != "" {
		seconds, err := strconv.Atoi(raw)
		require.NoError(t, err, "invalid YAK_OBJC_FIXTURE_PARSE_BUDGET_SEC")
		require.Positive(t, seconds, "invalid YAK_OBJC_FIXTURE_PARSE_BUDGET_SEC")
		budget = time.Duration(seconds) * time.Second
	}

	entries, err := codeFS.ReadDir("code")
	require.NoError(t, err)
	count := 0
	for _, entry := range entries {
		ext := path.Ext(entry.Name())
		if entry.IsDir() || (ext != ".m" && ext != ".mm") {
			continue
		}
		count++
		name := entry.Name()
		t.Run(name, func(t *testing.T) {
			raw, err := codeFS.ReadFile("code/" + name)
			require.NoError(t, err)

			start := time.Now()
			ast, err := objc2ssa.Frontend(string(raw))
			elapsed := time.Since(start)
			require.NoError(t, err, "parse %s failed after %s", name, elapsed)
			require.NotNil(t, ast)
			if elapsed > budget {
				t.Fatalf("parse %s took %s, over budget %s", name, elapsed, budget)
			}
		})
	}
	require.Positive(t, count, "no Objective-C fixtures found in code/")
}
