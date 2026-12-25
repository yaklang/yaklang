package aicommon

import (
	"bytes"
	"io"

	"github.com/yaklang/yaklang/common/ai/aid/aiddb"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

type AIResponseSimple struct {
	Reason string `json:"reason"`
	Output string `json:"output"`
}

// interactiveCheckpoint encapsulates sequence allocation, finished-checkpoint
// replay, request recording, and deferred/immediate response persistence for a
// single non-detached Config.wrapper AI invocation.
type interactiveCheckpoint struct {
	config  *Config
	request *AIRequest
	record  *schema.AiCheckpoint
}

func (c *Config) beginInteractiveCheckpoint(
	caller AICallerConfigIf,
	request *AIRequest,
) (*interactiveCheckpoint, *AIResponse) {
	if request.IsDetachedCheckpoint() {
		return nil, nil
	}

	seq := request.GetSeqId()
	if seq <= 0 {
		seq = c.AcquireId()
		request.CallOnAcquireSeq(seq)
	} else {
		c.EmitInfo("prepare to retry call ai, with an existed seq: %v", seq)
	}

	if existing, ok := yakit.GetAIInteractiveCheckpoint(c.GetDB(), c.id, seq); ok && existing.Finished {
		return nil, replayInteractiveCheckpointResponse(caller, request, existing)
	}

	record := c.CreateAIInteractiveCheckpoint(seq)
	if err := c.SubmitCheckpointRequest(record, request.GetPrompt()); err != nil {
		c.EmitWarning("ai request save request checkpoint failed err: %v", err)
	}
	return &interactiveCheckpoint{
		config:  c,
		request: request,
		record:  record,
	}, nil
}

func replayInteractiveCheckpointResponse(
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

func (cp *interactiveCheckpoint) saveResponseAsync(teeResp *AIResponse) {
	if cp == nil || cp.config == nil {
		return
	}
	cp.config.Add(1)
	go func() {
		defer cp.config.Done()
		cp.saveResponse(teeResp)
	}()
}

func (cp *interactiveCheckpoint) saveResponse(teeResp *AIResponse) {
	reasonReader, outputReader := teeResp.GetUnboundStreamReaderEx(nil, nil, nil)
	reason, _ := io.ReadAll(reasonReader)
	output, _ := io.ReadAll(outputReader)
	payload := &AIResponseSimple{
		Reason: string(reason),
		Output: string(output),
	}

	if !cp.request.HaveSaveCheckpointCallback() {
		if err := cp.config.SubmitCheckpointResponse(cp.record, payload); err != nil {
			cp.config.EmitError("ai request save response checkpoint failed err: %v", err)
		}
		return
	}

	cp.request.CallSaveCheckpointCallback(func() (*schema.AiCheckpoint, error) {
		return cp.record, cp.config.SubmitCheckpointResponse(cp.record, payload)
	})
}
