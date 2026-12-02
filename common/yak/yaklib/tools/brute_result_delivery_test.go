package tools

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/bruteutils"
)

func TestBruteResultReceiverOwnsPublishedResult(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	client, err := _yakitBruterNew("fixture", WithBruteCtx(ctx), yakBruteOpt_minDelay(0), yakBruteOpt_maxDelay(0),
		yakBruteOpt_coreHandler(func(item *bruteutils.BruteItem) *bruteutils.BruteItemResult {
			return item.Result()
		}))
	require.NoError(t, err)

	results, err := client.Start("fixture.invalid")
	require.NoError(t, err)
	received := 0
	for result := range results {
		result.Ok = false
		result.Username = "reviewed"
		result.Password = ""
		received++
	}
	require.Equal(t, 1, received)
}
