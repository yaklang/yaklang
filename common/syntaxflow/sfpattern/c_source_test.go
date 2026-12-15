package sfpattern

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
)

func TestCSourceRanges(t *testing.T) {
	src := "/*中文*/ goto\r\n ok;\r\n#define STOP goto end\r\n  STOP;\r\n"
	view, lines, err := activeSource(src, nil)
	require.NoError(t, err)
	for _, tc := range []struct{ match, original string }{
		{"goto\n ok;", "goto\r\n ok;"},
		{"goto end;", "  STOP;"},
	} {
		offset := strings.Index(view, tc.match)
		require.GreaterOrEqual(t, offset, 0)
		start := lines.sourceOffset(offset, false)
		end := lines.sourceOffset(offset+len(tc.match), true)
		require.Equal(t, tc.original, src[start:end])
	}
}

func TestCSourceSearchIsolation(t *testing.T) {
	frames := sourceFrames(t,
		`${*.h}.pattern_regex(/goto/) as $hit
alert $hit`,
		`${*.h}.pattern_regex(/goto/, preprocess: "cpp") as $hit
alert $hit`,
		`${*.h}.pattern_regex(/goto/, preprocess: "c") as $hit
alert $hit`,
		`${*.h}.pattern_regex_not(/goto/, /goto stop/, preprocess: "cpp") as $hit
alert $hit`,
	)
	plan, err := NewSourceScanPlan(frames)
	require.NoError(t, err)
	defer plan.Close()
	require.Len(t, plan.searches, 1)
	files := map[string]string{"sample.h": `// goto
#define EXIT goto stop
#ifdef __cplusplus
EXIT;
goto keep;
#else
goto other;
#endif
`}
	ctx := context.Background()
	runtime := plan.Start(ctx, files)
	defer runtime.Close()
	for _, batched := range []bool{false, true} {
		root := NewRoot(files)
		if batched {
			runtime.Use(root)
			root.SetFileFilterMatcher(runtime.Matcher(ctx))
		}
		for _, i := range []int{0, 1, 2, 3, 1, 0} {
			result, err := frames[i].Feed(sfvm.ValuesOf(root))
			require.NoError(t, err)
			hits := sourceAlertSnapshot(result)
			require.Len(t, hits, []int{4, 2, 1, 1}[i], "frame %d: %v", i, hits)
			if i == 1 {
				require.Contains(t, strings.Join(hits, "\n"), "EXIT;")
			}
		}
	}
}
