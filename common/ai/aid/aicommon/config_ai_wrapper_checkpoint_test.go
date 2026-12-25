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
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

func TestWrapperInteractiveCheckpointLifecycle(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, db.AutoMigrate(&schema.AiCheckpoint{}).Error)

	cfg := NewTestConfig(ctx)
	cfg.BaseCheckpointableStorage = NewCheckpointableStorageWithDB(cfg.id, db)

	calls := 0
	cb := cfg.wrapper(func(c AICallerConfigIf, req *AIRequest) (*AIResponse, error) {
		calls++
		rsp := c.NewAIResponse()
		rsp.EmitReasonStream(strings.NewReader("reason-" + req.GetPrompt()))
		rsp.EmitOutputStream(strings.NewReader("output-" + req.GetPrompt()))
		rsp.Close()
		return rsp, nil
	}, consts.TierIntelligent)

	// 1. Detached request does not allocate or persist an interactive checkpoint.
	detachedReq := NewAIRequest("detached", WithAIRequest_DetachCheckpoint())
	detachedRsp, err := cb(cfg, detachedReq)
	require.NoError(t, err)
	detachedReasonR, detachedOutR := detachedRsp.GetUnboundStreamReaderEx(nil, nil, nil)
	detachedReason, err := io.ReadAll(detachedReasonR)
	require.NoError(t, err)
	detachedOut, err := io.ReadAll(detachedOutR)
	require.NoError(t, err)
	cfg.Wait()
	require.Equal(t, "reason-detached", string(detachedReason))
	require.Equal(t, "output-detached", string(detachedOut))
	require.Zero(t, detachedReq.GetSeqId())
	require.Equal(t, 1, calls)

	// 2. Deferred transaction save keeps Finished=false until commit callback runs, then replays cleanly.
	var acquiredSeq int64
	var commitSaver CheckpointCommitHandler
	txReq := NewAIRequest(
		"interactive",
		WithAIRequest_CallerLabel("checkpoint-test"),
		WithAIRequest_OnAcquireSeq(func(seq int64) { acquiredSeq = seq }),
		WithAIRequest_SaveCheckpointCallback(func(h CheckpointCommitHandler) { commitSaver = h }),
	)
	txRsp, err := cb(cfg, txReq)
	require.NoError(t, err)
	txReasonR, txOutR := txRsp.GetUnboundStreamReaderEx(nil, nil, nil)
	txReason, err := io.ReadAll(txReasonR)
	require.NoError(t, err)
	txOut, err := io.ReadAll(txOutR)
	require.NoError(t, err)
	cfg.Wait()
	require.Equal(t, "reason-interactive", string(txReason))
	require.Equal(t, "output-interactive", string(txOut))
	require.NotZero(t, acquiredSeq)
	require.NotNil(t, commitSaver)
	require.Equal(t, 2, calls)

	savedBeforeCommit, ok := yakit.GetAIInteractiveCheckpoint(db, cfg.id, acquiredSeq)
	require.True(t, ok)
	require.False(t, savedBeforeCommit.Finished, "checkpoint must remain unfinished before transaction commits")

	_, err = commitSaver()
	require.NoError(t, err)

	replayRsp, err := cb(cfg, NewAIRequest("interactive", WithAIRequest_SeqId(acquiredSeq), WithAIRequest_CallerLabel("checkpoint-test")))
	require.NoError(t, err)
	replayReasonReader, replayOutReader := replayRsp.GetUnboundStreamReaderEx(nil, nil, nil)
	replayReason, err := io.ReadAll(replayReasonReader)
	require.NoError(t, err)
	replayOut, err := io.ReadAll(replayOutReader)
	require.NoError(t, err)
	require.Equal(t, "reason-interactive", string(replayReason))
	require.Equal(t, "output-interactive", string(replayOut))
	require.Equal(t, 2, calls, "finished checkpoint replay must not invoke upstream provider again")
}
