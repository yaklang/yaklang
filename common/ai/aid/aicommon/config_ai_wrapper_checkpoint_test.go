package aicommon

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
)

func TestUserInputSkipCheckpointReplay(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, db.AutoMigrate(&schema.AiCheckpoint{}).Error)
	cfg := NewTestConfig(ctx)
	cfg.BaseCheckpointableStorage = NewCheckpointableStorageWithDB(cfg.id, db)
	const seq = 123
	checkpoint := cfg.CreateAIInteractiveCheckpoint(seq)
	require.NoError(t, cfg.SubmitCheckpointRequest(checkpoint, "old prompt"))
	require.NoError(t, cfg.SubmitCheckpointResponse(checkpoint, &AIResponseSimple{Output: "old finish"}))

	calls := 0
	cb := cfg.wrapper(func(c AICallerConfigIf, req *AIRequest) (*AIResponse, error) {
		calls++
		rsp := c.NewAIResponse()
		rsp.EmitOutputStream(strings.NewReader("fresh decision"))
		rsp.Close()
		return rsp, nil
	}, consts.TierIntelligent)
	run := func(prompt string, opts ...AIRequestOption) string {
		t.Helper()
		req := NewAIRequest(prompt, append(opts, WithAIRequest_SeqId(seq))...)
		rsp, err := cb(cfg, req)
		require.NoError(t, err)
		output, err := io.ReadAll(rsp.GetUnboundStreamReader(false))
		require.NoError(t, err)
		cfg.Wait()
		return string(output)
	}
	require.Equal(t, "old finish", run("old prompt"))
	require.Equal(t, 0, calls)
	require.Equal(t, "fresh decision", run("with user answer", WithAIRequest_SkipCheckpointReplay()))
	require.Equal(t, "fresh decision", run("with user answer"))
	require.Equal(t, 1, calls, "a fresh decision must still be written for recovery")
}
