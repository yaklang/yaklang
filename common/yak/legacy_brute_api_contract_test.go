package yak

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/bruteutils"
	"github.com/yaklang/yaklang/common/yak/antlr4yak"
)

func TestYakLegacyBruteProgressKeepsCompletedItems(t *testing.T) {
	const target = "audit-fixture.invalid"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	util, err := bruteutils.NewMultiTargetBruteUtilEx(bruteutils.WithBruteCallback(
		func(item *bruteutils.BruteItem) *bruteutils.BruteItemResult { return item.Result() },
	))
	require.NoError(t, err)
	util.Feed(&bruteutils.BruteItem{Target: target, Username: "fixture"})

	engine := antlr4yak.New()
	engine.SetVars(map[string]any{
		"fixture": util, "fixtureCtx": ctx, "target": target,
	})
	require.NoError(t, engine.SafeEvalWithoutCache(ctx, `
err = fixture.RunWithContext(fixtureCtx)
assert err == nil
progress, err = fixture.GetProcessingByTarget(target)
assert err == nil
assert progress.Finished
assert progress.GetCurrentCount() == 1
assert progress.Items[0].Target == target
assert progress.Items[0].Username == "fixture"
allProgress = fixture.GetAllTargetsProcessing()
assert allProgress[0].Items[0].Target == target
`))
}
