package aicommon

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"google.golang.org/protobuf/proto"
)

type ImageData struct {
	Data     []byte
	IsBase64 bool
}

type AIRequest struct {
	taskIndex              string
	detachCheckpoint       bool
	prompt                 string
	startTime              time.Time
	seqId                  int64
	saveCheckpointCallback func(CheckpointCommitHandler)
	onAcquireSeq           func(int64)
	imageDataList          []*ImageData
	imageModelConfig       *ypb.AIModelConfig
	imageBudget            *ImageRequestBudget
	modelTier              string
	callerLabel            string
	ctx                    context.Context

	// extraSpecOpts carries additional aispec.AIConfigOption values that
	// AIChatToAICallbackType will append to its option list when calling the
	// underlying AI service. This is used by functioncall mode to inject
	// WithTools / WithToolChoice / WithToolCallCallback.
	extraSpecOpts []aispec.AIConfigOption

	// Installed by the transaction, not inherited from a parent loop's mode.
	retryTrace *retryResponseTrace

	// enableToolCallArgumentsStream, when true, tells aicaller.go to wire
	// up ToolCallArgumentsStreamHandler → resp.EmitOutputStream so that
	// tool_call arguments flow through the same output channel as regular
	// content. Used by functioncall mode to unify the action parsing pipeline.
	enableToolCallArgumentsStream bool
}

func (a *AIRequest) GetStartTime() time.Time {
	if a == nil {
		return time.Time{}
	}
	return a.startTime
}

func (a *AIRequest) SetStartTime(t time.Time) {
	if a == nil {
		return
	}
	a.startTime = t
}

func (a *AIRequest) GetSeqId() int64 {
	if a == nil {
		return 0
	}
	return a.seqId
}

func NewAIRequest(prompt string, opt ...AIRequestOption) *AIRequest {
	req := &AIRequest{
		prompt:        prompt,
		startTime:     time.Now(),
		imageDataList: make([]*ImageData, 0),
	}
	for _, i := range opt {
		i(req)
	}
	return req
}

type AIRequestOption func(req *AIRequest)

// WithAIRequest_SkipReplay marks an auxiliary AI request as independent from
// the runtime's deterministic replay sequence (for example background progress
// or interval reviews whose count is timing-dependent).
func WithAIRequest_SkipReplay() AIRequestOption {
	return func(req *AIRequest) {
		req.SetSkipReplay(true)
	}
}

// WithAIRequest_DetachCheckpoint is retained as a compatible alias for
// WithAIRequest_SkipReplay.
func WithAIRequest_DetachCheckpoint() AIRequestOption {
	return WithAIRequest_SkipReplay()
}

func (a *AIRequest) HasDeferredReplayCommit() bool {
	if a == nil {
		return false
	}
	return a.saveCheckpointCallback != nil
}

func (a *AIRequest) BindDeferredReplayCommit(commitFn AIRequestReplayCommitFunc) {
	if a == nil || a.saveCheckpointCallback == nil {
		return
	}
	a.saveCheckpointCallback(commitFn)
}

func (a *AIRequest) HaveSaveCheckpointCallback() bool {
	return a.HasDeferredReplayCommit()
}

func (a *AIRequest) CallSaveCheckpointCallback(handler CheckpointCommitHandler) {
	a.BindDeferredReplayCommit(handler)
}

func (a *AIRequest) GetImageList() []*ImageData {
	if a == nil {
		return nil
	}
	return a.imageDataList
}

// A pinned image model keeps capability checks, estimates and provider routing
// on the same configuration even if the global tier is hot-patched mid-call.
func WithAIRequest_ImageModel(config *ypb.AIModelConfig) AIRequestOption {
	return func(req *AIRequest) {
		if config != nil {
			req.imageModelConfig = proto.Clone(config).(*ypb.AIModelConfig)
		}
	}
}
func (a *AIRequest) GetImageModel() *ypb.AIModelConfig { return a.imageModelConfig }

type ImageRequestBudget struct {
	InputLimit    int64
	NonTextTokens int64 // Image or other non-text input; tool schemas are counted separately.
	OutputReserve int64
	MediaBytes    int64
	MaxBytes      int64
}

func WithAIRequest_ImageBudget(budget ImageRequestBudget) AIRequestOption {
	return func(req *AIRequest) { v := budget; req.imageBudget = &v }
}

func (a *AIRequest) CheckImageBudget() error {
	if a.imageBudget == nil {
		return nil
	}
	b := a.imageBudget
	tokens := int64(MeasureTokens(a.prompt)) + b.NonTextTokens + a.extraToolSchemaTokenCount()
	if tokens+b.OutputReserve > b.InputLimit {
		return &aispec.PromptOverflowError{PromptOverflowEvidence: aispec.PromptOverflowEvidence{Source: aispec.PromptOverflowSourceCallback, MaxContextTokens: b.InputLimit, InputTokens: tokens, RequestTokens: tokens + b.OutputReserve, Message: "complete image request exceeds context budget"}}
	}
	if int64(len(a.prompt))+b.MediaBytes > b.MaxBytes {
		return fmt.Errorf("%w: complete image request exceeds byte budget", aispec.ErrRequestSizeLimit)
	}
	return nil
}

func (a *AIRequest) GetTaskIndex() string {
	return a.taskIndex
}

func (a *AIRequest) SetTaskIndex(taskIndex string) {
	a.taskIndex = taskIndex
}

func (ai *AIRequest) SetSkipReplay(skip bool) {
	if ai == nil {
		return
	}
	ai.detachCheckpoint = skip
}

func (ai *AIRequest) ShouldSkipReplay() bool {
	if ai == nil {
		return false
	}
	return ai.detachCheckpoint
}

func (ai *AIRequest) SetDetachCheckpoint(b bool) {
	ai.SetSkipReplay(b)
}

func (ai *AIRequest) IsDetachedCheckpoint() bool {
	return ai.ShouldSkipReplay()
}

// AIRequestReplayCommitFunc persists the captured response of a validated AI
// request attempt and marks its replay record as finished.
type AIRequestReplayCommitFunc func() (*schema.AiCheckpoint, error)

type CheckpointCommitHandler = AIRequestReplayCommitFunc

func (r *AIRequest) GetPrompt() string {
	return r.prompt
}

func (r *AIRequest) SetPrompt(prompt string) {
	r.prompt = prompt
}

func (r *AIRequest) CallOnAcquireSeq(seq int64) {
	if r == nil || r.onAcquireSeq == nil {
		return
	}
	if r.onAcquireSeq != nil {
		r.onAcquireSeq(seq)
	}
}

func WithAIRequest_DeferReplayCommit(callback func(AIRequestReplayCommitFunc)) AIRequestOption {
	return func(req *AIRequest) {
		req.saveCheckpointCallback = callback
	}
}

func WithAIRequest_SaveCheckpointCallback(callback func(CheckpointCommitHandler)) AIRequestOption {
	return WithAIRequest_DeferReplayCommit(callback)
}

func WithAIRequest_OnAcquireSeq(callback func(int64)) AIRequestOption {
	return func(req *AIRequest) {
		req.onAcquireSeq = callback
	}
}

func WithAIRequest_SeqId(i int64) AIRequestOption {
	return func(req *AIRequest) {
		req.seqId = i
	}
}

func WithAIRequest_ImageData(data *ImageData) AIRequestOption {
	return func(req *AIRequest) {
		if req.imageDataList == nil {
			req.imageDataList = make([]*ImageData, 0, 1)
		}
		req.imageDataList = append(req.imageDataList, data)
	}
}

func (a *AIRequest) GetModelTier() string {
	if a == nil {
		return ""
	}
	return a.modelTier
}

func (a *AIRequest) SetModelTier(tier string) {
	if a == nil {
		return
	}
	a.modelTier = tier
}

func (a *AIRequest) GetCallerLabel() string {
	if a == nil {
		return ""
	}
	return a.callerLabel
}

func (a *AIRequest) SetCallerLabel(label string) {
	if a == nil {
		return
	}
	a.callerLabel = label
}

// GetContext returns the request-scoped context when the caller supplied one.
// It lets concurrent child transactions be cancelled independently instead of
// inheriting only the much longer-lived session config context.
func (a *AIRequest) GetContext() context.Context {
	if a == nil {
		return nil
	}
	return a.ctx
}

func WithAIRequest_Context(ctx context.Context) AIRequestOption {
	return func(req *AIRequest) {
		req.ctx = ctx
	}
}

func WithAIRequest_CallerLabel(label string) AIRequestOption {
	return func(req *AIRequest) {
		req.callerLabel = label
	}
}

// WithAIRequest_ExtraSpecOpts sets additional aispec.AIConfigOption values
// that AIChatToAICallbackType will append to its option list when calling the
// underlying AI service. Used by functioncall mode to inject WithTools /
// WithToolChoice / WithToolCallCallback.
func WithAIRequest_ExtraSpecOpts(opts ...aispec.AIConfigOption) AIRequestOption {
	return func(req *AIRequest) {
		req.extraSpecOpts = append(req.extraSpecOpts, opts...)
	}
}

// GetExtraSpecOpts returns the extra aispec options carried by this request.
func (a *AIRequest) GetExtraSpecOpts() []aispec.AIConfigOption {
	if a == nil {
		return nil
	}
	if a.retryTrace == nil {
		return a.extraSpecOpts
	}
	// Copy so repeated reads cannot grow or mutate the request's option list.
	opts := append([]aispec.AIConfigOption(nil), a.extraSpecOpts...)
	return append(opts, a.retryTrace.option())
}

func (a *AIRequest) extraToolSchemaTokenCount() int64 {
	if a == nil || len(a.extraSpecOpts) == 0 {
		return 0
	}
	config := &aispec.AIConfig{}
	for _, option := range a.extraSpecOpts {
		if option != nil {
			option(config)
		}
	}
	if len(config.Tools) == 0 {
		return 0
	}
	encoded, err := json.Marshal(config.Tools)
	if err != nil {
		return 0
	}
	return int64(MeasureTokens(string(encoded)))
}

// WithAIRequest_EnableToolCallArgumentsStream tells aicaller.go to stream
// tool_call arguments through resp.EmitOutputStream (in addition to the
// ToolCallCallback). Used by functioncall mode so the postHandler can parse
// tool_call arguments via the same ExtractActionFromStream path as text mode.
func WithAIRequest_EnableToolCallArgumentsStream() AIRequestOption {
	return func(req *AIRequest) {
		req.enableToolCallArgumentsStream = true
	}
}

// IsToolCallArgumentsStreamEnabled returns whether the request asked
// aicaller.go to stream tool_call arguments into the output channel.
func (a *AIRequest) IsToolCallArgumentsStreamEnabled() bool {
	if a == nil {
		return false
	}
	return a.enableToolCallArgumentsStream
}
