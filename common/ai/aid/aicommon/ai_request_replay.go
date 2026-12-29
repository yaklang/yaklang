package aicommon

import (
	"bytes"
	"io"
	"sync"

	"github.com/yaklang/yaklang/common/ai/aid/aiddb"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

// AIRequestReplayPayload stores the plain reasoning and output streams of a
// single LLM invocation in the durable "ai-request" step journal.
type AIRequestReplayPayload struct {
	Reason string `json:"reason"`
	Output string `json:"output"`
}

// Deprecated: use AIRequestReplayPayload.
type AIResponseSimple = AIRequestReplayPayload

// aiRequestReplay owns sequence allocation, finished-step replay lookup, and
// request/response journaling for a single non-skipped Config.wrapper call.
type aiRequestReplay struct {
	config  *Config
	request *AIRequest
	record  *schema.AiCheckpoint
}

// aiRequestReplayCapture synchronizes background tee-stream draining with
// either immediate persistence or deferred post-validation transaction commit.
type aiRequestReplayCapture struct {
	replay   *aiRequestReplay
	deferred bool
	done     chan struct{}

	mu      sync.Mutex
	started bool
	settled bool
	payload *AIRequestReplayPayload
}

func (c *Config) beginAIRequestReplay(
	caller AICallerConfigIf,
	request *AIRequest,
) (*aiRequestReplay, *AIResponse) {
	if request.ShouldSkipReplay() {
		return nil, nil
	}

	seq := request.GetSeqId()
	if seq <= 0 {
		seq = c.AcquireId()
		request.CallOnAcquireSeq(seq)
	} else {
		c.EmitInfo("prepare to retry call ai, with an existed seq: %v", seq)
	}

	if existing, ok := yakit.GetAIRequestCheckpoint(c.GetDB(), c.id, seq); ok && existing.Finished {
		rspParams := aiddb.AiCheckPointGetResponseParams(existing)
		if rspParams.GetString("reason") != "" || rspParams.GetString("output") != "" {
			return nil, replayRecordedAIResponse(caller, request, existing)
		}
	}

	record := c.CreateAIRequestCheckpoint(seq)
	if err := c.SubmitCheckpointRequest(record, request.GetPrompt()); err != nil {
		c.EmitWarning("ai request save replay request failed err: %v", err)
		return nil, nil
	}
	return &aiRequestReplay{
		config:  c,
		request: request,
		record:  record,
	}, nil
}

func replayRecordedAIResponse(
	caller AICallerConfigIf,
	request *AIRequest,
	existing *schema.AiCheckpoint,
) *AIResponse {
	var rsp *AIResponse
	if caller != nil {
		rsp = NewAIResponse(caller)
	} else {
		rsp = NewUnboundAIResponse()
	}
	rsp.SetTaskIndex(request.GetTaskIndex())
	rspParams := aiddb.AiCheckPointGetResponseParams(existing)
	rsp.EmitReasonStream(bytes.NewBufferString(rspParams.GetString("reason")))
	rsp.EmitOutputStream(bytes.NewBufferString(rspParams.GetString("output")))
	rsp.Close()
	return rsp
}

func (r *aiRequestReplay) newAttemptCapture() *aiRequestReplayCapture {
	if r == nil || r.config == nil {
		return nil
	}
	capture := &aiRequestReplayCapture{
		replay:   r,
		deferred: r.request.HasDeferredReplayCommit(),
		done:     make(chan struct{}),
	}
	if capture.deferred {
		// Register synchronously before the response returns to CallAITransaction
		// so fast post-handlers never miss the commit handle or read a stale one.
		r.request.BindDeferredReplayCommit(capture.commit)
	}
	return capture
}

func (c *aiRequestReplayCapture) startStreamCapture(teeResp *AIResponse) {
	if c == nil || c.replay == nil || c.replay.config == nil || teeResp == nil {
		return
	}
	c.mu.Lock()
	if c.started || c.settled {
		c.mu.Unlock()
		return
	}
	c.started = true
	c.mu.Unlock()

	c.replay.config.Add(1)
	go func() {
		defer c.replay.config.Done()
		reasonReader, outputReader := teeResp.GetUnboundStreamReaderEx(nil, nil, nil)
		reason, _ := io.ReadAll(reasonReader)
		output, _ := io.ReadAll(outputReader)
		payload := &AIRequestReplayPayload{
			Reason: string(reason),
			Output: string(output),
		}
		c.completeCapture(payload, !c.deferred)
	}()
}

// onSourceClosed unblocks deferred committers when an attempt emits zero text
// or reasoning bytes (for example a pure native tool-call response), so
// onFirstByte never fired.
func (c *aiRequestReplayCapture) onSourceClosed() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.started || c.settled {
		return
	}
	c.settled = true
	c.payload = &AIRequestReplayPayload{}
	close(c.done)
}

func (c *aiRequestReplayCapture) completeCapture(payload *AIRequestReplayPayload, persistNow bool) {
	c.mu.Lock()
	if !c.settled {
		c.settled = true
		c.payload = payload
		close(c.done)
	}
	c.mu.Unlock()

	if persistNow {
		if err := c.replay.config.SubmitCheckpointResponse(c.replay.record, payload); err != nil {
			c.replay.config.EmitError("ai request save replay response failed err: %v", err)
		}
	}
}

func (c *aiRequestReplayCapture) commit() (*schema.AiCheckpoint, error) {
	if c == nil || c.replay == nil || c.replay.config == nil {
		return nil, nil
	}
	select {
	case <-c.done:
	default:
		waitCtx, stopWaitCtx := combineAIRequestAndConfigContext(c.replay.config.Ctx, c.replay.request.GetContext())
		select {
		case <-c.done:
			stopWaitCtx()
		case <-waitCtx.Done():
			err := waitCtx.Err()
			stopWaitCtx()
			return nil, err
		}
	}

	c.mu.Lock()
	payload := c.payload
	c.mu.Unlock()
	if payload == nil {
		payload = &AIRequestReplayPayload{}
	}
	return c.replay.record, c.replay.config.SubmitCheckpointResponse(c.replay.record, payload)
}
