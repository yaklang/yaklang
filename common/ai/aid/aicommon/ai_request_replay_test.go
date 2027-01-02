package aicommon

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aiddb"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

func openReplayTestDB(t *testing.T) (*Config, string) {
	t.Helper()
	originDBPath := consts.GetCurrentProjectDatabasePath()
	dbPath := filepath.Join(t.TempDir(), "ai-request-replay.db")
	require.NoError(t, consts.SetGormProjectDatabase(dbPath))
	t.Cleanup(func() {
		require.NoError(t, consts.SetGormProjectDatabase(originDBPath))
		require.NoError(t, consts.CloseProjectDatabaseByPath(dbPath))
	})

	db := consts.GetGormProjectDatabase()
	require.NoError(t, db.AutoMigrate(&schema.AiCheckpoint{}).Error)

	cfg := NewTestConfig(context.Background())
	cfg.BaseCheckpointableStorage = NewCheckpointableStorageWithDB(cfg.id, db)
	return cfg, dbPath
}

func TestAIRequestReplay_RecordReplayAndSkip(t *testing.T) {
	cfg, _ := openReplayTestDB(t)
	db := cfg.GetDB()

	var providerCalls atomic.Int32
	cb := cfg.wrapper(func(c AICallerConfigIf, req *AIRequest) (*AIResponse, error) {
		n := providerCalls.Add(1)
		rsp := NewAIResponse(c)
		rsp.EmitReasonStream(bytes.NewBufferString(fmt.Sprintf("reason-%d", n)))
		rsp.EmitOutputStream(bytes.NewBufferString(fmt.Sprintf("output-%d", n)))
		rsp.Close()
		return rsp, nil
	}, consts.TierIntelligent)

	// 1. Skip-replay auxiliary request does not touch sequence or DB records.
	skipReq := NewAIRequest("aux", WithAIRequest_SkipReplay(), WithAIRequest_CallerLabel("replay-test"))
	skipRsp, err := cb(cfg, skipReq)
	require.NoError(t, err)
	reasonReader, outReader := skipRsp.GetUnboundStreamReaderEx(nil, nil, nil)
	_, _ = io.ReadAll(reasonReader)
	skipOut, err := io.ReadAll(outReader)
	require.NoError(t, err)
	require.Equal(t, "output-1", string(skipOut))
	require.Equal(t, int32(1), providerCalls.Load())

	var totalRows int64
	require.NoError(t, db.Model(&schema.AiCheckpoint{}).Count(&totalRows).Error)
	require.Zero(t, totalRows)

	// 2. First normal call allocates seq, persists prompt + response, and marks Finished.
	var seq int64
	req1 := NewAIRequest(
		"main-prompt",
		WithAIRequest_CallerLabel("replay-test"),
		WithAIRequest_OnAcquireSeq(func(s int64) { seq = s }),
	)
	rsp1, err := cb(cfg, req1)
	require.NoError(t, err)
	r1, o1 := rsp1.GetUnboundStreamReaderEx(nil, nil, nil)
	gotReason1, _ := io.ReadAll(r1)
	gotOut1, _ := io.ReadAll(o1)
	cfg.Wait()

	require.Greater(t, seq, int64(0))
	require.Equal(t, "reason-2", string(gotReason1))
	require.Equal(t, "output-2", string(gotOut1))

	stored, ok := yakit.GetAIRequestCheckpoint(db, cfg.id, seq)
	require.True(t, ok)
	require.Equal(t, schema.AiCheckpointType_AIRequest, stored.Type)
	require.True(t, stored.Finished)

	// 3. Re-invoking with the same seq replays deterministically without calling provider.
	reqReplay := NewAIRequest("main-prompt", WithAIRequest_SeqId(seq), WithAIRequest_CallerLabel("replay-test"))
	rspReplay, err := cb(cfg, reqReplay)
	require.NoError(t, err)
	require.Equal(t, int32(2), providerCalls.Load(), "finished step must replay without invoking provider")
	rReplay, oReplay := rspReplay.GetUnboundStreamReaderEx(nil, nil, nil)
	replayReason, _ := io.ReadAll(rReplay)
	replayOut, _ := io.ReadAll(oReplay)
	require.Equal(t, "reason-2", string(replayReason))
	require.Equal(t, "output-2", string(replayOut))
}

func TestAIRequestReplay_TransactionDeferredCommitAndRetryIsolation(t *testing.T) {
	cfg, _ := openReplayTestDB(t)
	db := cfg.GetDB()

	var attempt atomic.Int32
	cb := cfg.wrapper(func(c AICallerConfigIf, req *AIRequest) (*AIResponse, error) {
		n := attempt.Add(1)
		rsp := NewAIResponse(c)
		if n == 1 {
			// Attempt 1 produces malformed output that postHandler will reject.
			rsp.EmitReasonStream(bytes.NewBufferString("bad-reason"))
			rsp.EmitOutputStream(bytes.NewBufferString("malformed-output"))
		} else {
			// Attempt 2 produces valid output and must overwrite any stale committer.
			rsp.EmitReasonStream(bytes.NewBufferString("good-reason"))
			rsp.EmitOutputStream(bytes.NewBufferString(`{"@action":"finish"}`))
		}
		rsp.Close()
		return rsp, nil
	}, consts.TierIntelligent)

	var recordedSeq int64
	err := CallAITransaction(
		cfg,
		"solve task",
		func(req *AIRequest) (*AIResponse, error) {
			return cb(cfg, req)
		},
		func(rsp *AIResponse) error {
			_, outReader := rsp.GetUnboundStreamReaderEx(nil, nil, nil)
			body, readErr := io.ReadAll(outReader)
			if readErr != nil {
				return readErr
			}
			if string(body) == "malformed-output" {
				// Before failing attempt 1, verify DB record is NOT prematurely Finished.
				if recordedSeq > 0 {
					pending, ok := yakit.GetAIRequestCheckpoint(db, cfg.id, recordedSeq)
					require.True(t, ok)
					require.False(t, pending.Finished)
				}
				return fmt.Errorf("malformed action output")
			}
			return nil
		},
		WithAIRequest_CallerLabel("tx-replay-test"),
		WithAIRequest_OnAcquireSeq(func(s int64) { recordedSeq = s }),
	)
	require.NoError(t, err)
	require.Equal(t, int32(2), attempt.Load())
	require.Greater(t, recordedSeq, int64(0))

	// Immediately after CallAITransaction returns (without needing cfg.Wait()),
	// the winning attempt's response must be committed with no race!
	committed, ok := yakit.GetAIRequestCheckpoint(db, cfg.id, recordedSeq)
	require.True(t, ok)
	require.True(t, committed.Finished)
	params := aiddb.AiCheckPointGetResponseParams(committed)
	require.Equal(t, "good-reason", params.GetString("reason"))
	require.Equal(t, `{"@action":"finish"}`, params.GetString("output"))
}

func TestAIRequestReplay_ZeroByteNativeResponseAndCompositeTypeIsolation(t *testing.T) {
	cfg, _ := openReplayTestDB(t)
	db := cfg.GetDB()

	// Seed a tool-call checkpoint and review checkpoint sharing seq=7 to verify
	// GetCheckpointByType never shadows "ai-request" at the same sequence number.
	toolCP := cfg.CreateToolCallCheckpoint(7)
	require.NoError(t, cfg.SubmitCheckpointRequest(toolCP, map[string]any{"tool": "ping"}))
	reviewCP := cfg.CreateReviewCheckpoint(7)
	require.NoError(t, cfg.SubmitCheckpointRequest(reviewCP, map[string]any{"review": "approve"}))

	cb := cfg.wrapper(func(c AICallerConfigIf, req *AIRequest) (*AIResponse, error) {
		// Simulate pure native tool_calls response with 0 text/reasoning stream bytes.
		rsp := NewAIResponse(c)
		rsp.Close()
		return rsp, nil
	}, consts.TierIntelligent)

	err := CallAITransaction(
		cfg,
		"native-fc-prompt",
		func(req *AIRequest) (*AIResponse, error) {
			return cb(cfg, req)
		},
		func(rsp *AIResponse) error {
			return nil
		},
		WithAIRequest_SeqId(7),
		WithAIRequest_CallerLabel("zero-byte-fc-test"),
	)
	require.NoError(t, err)

	reqCP, ok := yakit.GetAIRequestCheckpoint(db, cfg.id, 7)
	require.True(t, ok)
	require.Equal(t, schema.AiCheckpointType_AIRequest, reqCP.Type)
	require.True(t, reqCP.Finished)

	gotTool, ok := yakit.GetToolCallCheckpoint(db, cfg.id, 7)
	require.True(t, ok)
	require.Equal(t, schema.AiCheckpointType_ToolCall, gotTool.Type)

	gotReview, ok := yakit.GetReviewCheckpoint(db, cfg.id, 7)
	require.True(t, ok)
	require.Equal(t, schema.AiCheckpointType_Review, gotReview.Type)
}
