package aicommon

import (
	"bytes"
	"context"
	"io"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/chanx"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
)

type byteCountingReader struct {
	reader  io.Reader
	counter *atomic.Int64
}

func (r *byteCountingReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	if n > 0 {
		r.counter.Add(int64(n))
	}
	return n, err
}

type aiResponseStreamGuard struct {
	reader   *StreamIdleTimeoutReader
	response *AIResponse
	once     sync.Once
}

func (r *aiResponseStreamGuard) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	if IsStreamIdleTimeout(err) {
		r.once.Do(func() {
			r.response.SetError(err)
			LogStreamTimingSnapshot("AI_STREAM_IDLE_TIMEOUT", r.reader.Snapshot())
		})
	}
	return n, err
}

type AIResponseOutputStream struct {
	NodeType string
	IsReason bool
	out      io.Reader
}

type AIResponse struct {
	taskIndexMu         sync.RWMutex
	taskIndex           string
	ch                  *chanx.UnlimitedChan[*AIResponseOutputStream]
	enableDebug         bool
	consumptionCallback func(current int)
	onOutputFinished    func(string)
	onOutputFinishedMu  sync.Mutex

	respStartTime time.Time
	reqStartTime  time.Time

	modelInfoMu      sync.RWMutex
	providerName     string
	modelName        string
	modelVerboseName string
	modelContextKey  string
	thinkingLevel    string

	firstOutputByteTime time.Time
	totalOutputBytes    atomic.Int64
	totalOutputTokens   atomic.Int64
	streamTTFB          time.Duration
	streamIdle          time.Duration

	rawHTTPResponseHeaderMu sync.Mutex
	rawHTTPResponseHeader   []byte
	rawHTTPResponseBody     []byte

	usageInfoMu sync.RWMutex

	httpHeaderReady     chan struct{}
	httpHeaderReadyOnce sync.Once

	// httpBodyReady is closed when SetRawHTTPResponseData sets the body,
	// so callers waiting for the response body (e.g. 429 error parsing) can
	// block until the body arrives rather than racing with the header-only
	// SetRawHTTPResponseHeader path.
	httpBodyReady     chan struct{}
	httpBodyReadyOnce sync.Once
	httpBodySet       atomic.Bool

	usageInfo      *aispec.ChatUsage
	usageObservers []func(*aispec.ChatUsage)

	// plainOutput / plainReason hold the pure AI output / thinking text
	// captured automatically as the stream is consumed by
	// GetOutputStreamReader / the reason-stream goroutine. They are read via
	// GetPlainOutput / GetPlainReason so callers no longer need to register
	// custom callbacks to obtain the final AI text.
	plainOutput string
	plainReason string
	plainTextMu sync.RWMutex

	onReasonChunk   func([]byte)
	onReasonChunkMu sync.Mutex
	onReasonData    func([]byte)
	onReasonDataMu  sync.Mutex

	setErrorFunc func(error)  // 设置错误的函数，支持 TeeAIResponse 拷贝
	getErrorFunc func() error // 获取错误的函数，支持 TeeAIResponse 拷贝

	// asyncState tracks AIChatToAICallbackType goroutine completion (SetError + Close).
	// TeeAIResponse shares the same pointer so WaitForCallbackDone works on tee'd responses.
	asyncState *aiResponseAsyncState
}

type aiResponseAsyncState struct {
	callbackDoneOnce sync.Once
	callbackDone     chan struct{}
}

func newAIResponseAsyncState(alreadyDone bool) *aiResponseAsyncState {
	s := &aiResponseAsyncState{callbackDone: make(chan struct{})}
	if alreadyDone {
		s.markCallbackDone()
	}
	return s
}

func (s *aiResponseAsyncState) markCallbackDone() {
	if s == nil {
		return
	}
	s.callbackDoneOnce.Do(func() {
		close(s.callbackDone)
	})
}

func (s *aiResponseAsyncState) waitForCallbackDone(ctx context.Context) bool {
	if s == nil || s.callbackDone == nil {
		return true
	}
	select {
	case <-s.callbackDone:
		return true
	case <-ctx.Done():
		return false
	}
}

// markCallbackDone signals that the async AI callback goroutine has finished
// (including SetError). No-op for responses that were never async.
func (a *AIResponse) markCallbackDone() {
	if a == nil || a.asyncState == nil {
		return
	}
	a.asyncState.markCallbackDone()
}

// WaitForCallbackDone blocks until the async AI callback goroutine completes or ctx is canceled.
// Returns true when the callback finished, false when ctx was canceled first.
func (a *AIResponse) WaitForCallbackDone(ctx context.Context) bool {
	if a == nil || a.asyncState == nil {
		return true
	}
	return a.asyncState.waitForCallbackDone(ctx)
}

// SetError 设置 AI 调用过程中的错误
func (a *AIResponse) SetError(err error) {
	if a == nil || a.setErrorFunc == nil {
		return
	}
	a.setErrorFunc(err)
}

// GetError 获取 AI 调用过程中的错误
func (a *AIResponse) GetError() error {
	if a == nil || a.getErrorFunc == nil {
		return nil
	}
	err := a.getErrorFunc()
	// The transaction layer may prefer the callback error over a classified
	// post-handler error. Preserve the configured-service identity on that path
	// without changing classification, retryability, or the original error text.
	if key := a.GetModelContextKey(); key != "" {
		if evidence, ok := PromptOverflowEvidenceFrom(err); ok && evidence.ContextKey == "" {
			evidence.ContextKey = key
			if evidence.Provider == "" {
				evidence.Provider = a.GetProviderName()
			}
			if evidence.Model == "" {
				evidence.Model = a.GetModelName()
			}
			return &aispec.PromptOverflowError{PromptOverflowEvidence: evidence, Cause: err}
		}
	}
	return err
}

// SetOnReasonChunk registers a callback invoked for each completed reason/thinking
// payload from the upstream (after ReadAll per channel chunk). Optional.
func (a *AIResponse) SetOnReasonChunk(fn func([]byte)) {
	if a == nil {
		return
	}
	a.onReasonChunkMu.Lock()
	a.onReasonChunk = fn
	a.onReasonChunkMu.Unlock()
}

// SetOnReasonData observes nonempty Reason bytes when consumed, before EOF.
// The callback must return promptly and must not retain or modify the bytes.
// Completed-payload capture (SetOnReasonChunk) remains independent.
func (a *AIResponse) SetOnReasonData(fn func([]byte)) {
	a.onReasonDataMu.Lock()
	a.onReasonData = fn
	a.onReasonDataMu.Unlock()
}

type reasonDataWriter struct{ response *AIResponse }

func (w reasonDataWriter) Write(p []byte) (int, error) {
	w.response.onReasonDataMu.Lock()
	fn := w.response.onReasonData
	w.response.onReasonDataMu.Unlock()
	if len(p) > 0 && fn != nil {
		fn(p)
	}
	return len(p), nil
}

// SetOnOutputFinished registers a callback invoked with the full plain output
// text once the output stream has been fully consumed (via
// GetOutputStreamReader). It replaces the default onOutputFinished callback
// (which calls CallAIResponseOutputFinishedCallback).
func (a *AIResponse) SetOnOutputFinished(fn func(string)) {
	if a == nil {
		return
	}
	a.onOutputFinishedMu.Lock()
	a.onOutputFinished = fn
	a.onOutputFinishedMu.Unlock()
}

func (a *AIResponse) invokeReasonChunk(b []byte) {
	if a == nil || len(b) == 0 {
		return
	}
	a.plainTextMu.Lock()
	a.plainReason += string(b)
	a.plainTextMu.Unlock()
	a.onReasonChunkMu.Lock()
	fn := a.onReasonChunk
	a.onReasonChunkMu.Unlock()
	if fn == nil {
		return
	}
	cp := make([]byte, len(b))
	copy(cp, b)
	fn(cp)
}

func (a *AIResponse) SetHeaderReady() {
	a.httpHeaderReadyOnce.Do(func() {
		if a.httpHeaderReady != nil {
			close(a.httpHeaderReady)
		}
	})
}

// SetHTTPBodyReady signals that the raw HTTP response body has been set
// (via SetRawHTTPResponseData). Callers waiting via WaitForHTTPBody will
// unblock. Safe to call multiple times (only the first takes effect).
func (a *AIResponse) SetHTTPBodyReady() {
	a.httpBodyReadyOnce.Do(func() {
		if a.httpBodyReady != nil {
			close(a.httpBodyReady)
		}
	})
}

func (a *AIResponse) SetResponseStartTime(t time.Time) {
	if a == nil {
		return
	}
	a.respStartTime = t
}

func (a *AIResponse) GetResponseStartTime() time.Time {
	if a == nil {
		return time.Time{}
	}
	return a.respStartTime
}

func (a *AIResponse) SetRequestStartTime(t time.Time) {
	if a == nil {
		return
	}
	a.reqStartTime = t
}

func (a *AIResponse) GetRequestStartTime() time.Time {
	if a == nil {
		return time.Time{}
	}
	return a.reqStartTime
}

func (a *AIResponse) SetModelInfo(provider, model string) {
	if a == nil {
		return
	}
	a.modelInfoMu.Lock()
	defer a.modelInfoMu.Unlock()
	a.providerName = provider
	a.modelName = model
	a.modelVerboseName = aispec.ModelVerboseName(model)
}

func (a *AIResponse) SetModelContextKey(key string) {
	if a == nil {
		return
	}
	a.modelInfoMu.Lock()
	defer a.modelInfoMu.Unlock()
	a.modelContextKey = key
}
func (a *AIResponse) GetModelContextKey() string {
	if a == nil {
		return ""
	}
	a.modelInfoMu.RLock()
	defer a.modelInfoMu.RUnlock()
	return a.modelContextKey
}

func (a *AIResponse) GetProviderName() string {
	if a == nil {
		return ""
	}
	a.modelInfoMu.RLock()
	defer a.modelInfoMu.RUnlock()
	return a.providerName
}

func (a *AIResponse) GetModelName() string {
	if a == nil {
		return ""
	}
	a.modelInfoMu.RLock()
	defer a.modelInfoMu.RUnlock()
	return a.modelName
}

func (a *AIResponse) GetModelVerboseName() string {
	if a == nil {
		return ""
	}
	a.modelInfoMu.RLock()
	defer a.modelInfoMu.RUnlock()
	return a.modelVerboseName
}

func (a *AIResponse) SetThinkingLevel(level string) {
	if a == nil {
		return
	}
	a.modelInfoMu.Lock()
	a.thinkingLevel = level
	a.modelInfoMu.Unlock()
}

func (a *AIResponse) GetThinkingLevel() string {
	if a == nil {
		return ""
	}
	a.modelInfoMu.RLock()
	defer a.modelInfoMu.RUnlock()
	return a.thinkingLevel
}

func (a *AIResponse) GetAIEventMeta() AIEventMeta {
	if a == nil {
		return AIEventMeta{}
	}
	a.modelInfoMu.RLock()
	defer a.modelInfoMu.RUnlock()
	return AIEventMeta{
		Service:          a.providerName,
		ModelName:        a.modelName,
		ModelVerboseName: a.modelVerboseName,
	}
}

func (a *AIResponse) BindEmitter(base *Emitter) *Emitter {
	if base == nil {
		return nil
	}
	if a == nil {
		return base
	}
	return base.WithAIInfoProvider(func() AIEventMeta {
		return a.GetAIEventMeta()
	})
}

// WaitForHTTPHeaders blocks until the raw HTTP response headers have been set
// (via SetRawHTTPResponseData) or the context is cancelled. Returns true if
// headers arrived, false if the context was cancelled or the response was closed
// before headers could be set.
func (a *AIResponse) WaitForHTTPHeaders(ctx context.Context) bool {
	if a == nil || a.httpHeaderReady == nil {
		return false
	}
	select {
	case <-a.httpHeaderReady:
		return true
	default:
	}
	select {
	case <-a.httpHeaderReady:
		return true
	case <-ctx.Done():
		return false
	}
}

// WaitForHTTPBody blocks until the raw HTTP response body has been set
// (via SetRawHTTPResponseData) or the context is cancelled. This is needed
// because the header callback (SetRawHTTPResponseHeader) fires before the
// body callback (SetRawHTTPResponseData) — the 429 handler must wait for
// the body to arrive before parsing the error JSON.
//
// Returns true if the body arrived, false if the context was cancelled or
// the response was closed before the body could be set.
func (a *AIResponse) WaitForHTTPBody(ctx context.Context) bool {
	if a == nil || a.httpBodyReady == nil {
		return false
	}
	select {
	case <-a.httpBodyReady:
		return true
	default:
	}
	select {
	case <-a.httpBodyReady:
		return true
	case <-ctx.Done():
		return false
	}
}

func (a *AIResponse) SetRawHTTPResponseData(header []byte, body []byte) {
	if a == nil {
		return
	}
	a.rawHTTPResponseHeaderMu.Lock()
	a.rawHTTPResponseHeader = header
	a.rawHTTPResponseBody = body
	a.rawHTTPResponseHeaderMu.Unlock()

	a.httpBodySet.Store(true)
	a.SetHeaderReady()
	a.SetHTTPBodyReady()
}

// HasHTTPBodyData reports whether SetRawHTTPResponseData was called for this
// response (as opposed to a header-only response closed due to transport error).
func (a *AIResponse) HasHTTPBodyData() bool {
	if a == nil {
		return false
	}
	return a.httpBodySet.Load()
}

func (a *AIResponse) SetRawHTTPResponseHeader(header []byte) {
	if a == nil {
		return
	}
	a.rawHTTPResponseHeaderMu.Lock()
	a.rawHTTPResponseHeader = header
	a.rawHTTPResponseHeaderMu.Unlock()

	a.SetHeaderReady()
}

func (a *AIResponse) GetRawHTTPResponseDump() string {
	if a == nil {
		return ""
	}
	a.rawHTTPResponseHeaderMu.Lock()
	defer a.rawHTTPResponseHeaderMu.Unlock()
	if len(a.rawHTTPResponseHeader) == 0 && len(a.rawHTTPResponseBody) == 0 {
		return ""
	}
	var buf bytes.Buffer
	if len(a.rawHTTPResponseHeader) > 0 {
		buf.Write(a.rawHTTPResponseHeader)
	}
	if len(a.rawHTTPResponseBody) > 0 {
		buf.Write(a.rawHTTPResponseBody)
	}
	return buf.String()
}

func (a *AIResponse) SetUsageInfo(usage *aispec.ChatUsage) {
	if a == nil {
		return
	}
	a.usageInfoMu.Lock()
	if usage == nil {
		a.usageInfo = nil
		a.usageInfoMu.Unlock()
		return
	}
	usageCopy := *usage
	if usage.PromptTokensDetails != nil {
		detailsCopy := *usage.PromptTokensDetails
		usageCopy.PromptTokensDetails = &detailsCopy
	}
	a.usageInfo = &usageCopy
	observers := a.usageObservers
	a.usageObservers = nil
	a.usageInfoMu.Unlock()
	for _, observe := range observers {
		value := usageCopy
		if value.PromptTokensDetails != nil {
			details := *value.PromptTokensDetails
			value.PromptTokensDetails = &details
		}
		observe(&value)
	}
}

// OnUsage observes the first available usage without waiting for provider EOF.
// It also handles providers reporting usage after an action has been accepted.
// Observers run outside the response lock and never replace user callbacks.
func (a *AIResponse) OnUsage(observe func(*aispec.ChatUsage)) {
	if a == nil || observe == nil {
		return
	}
	a.usageInfoMu.Lock()
	usage := a.usageInfo
	if usage == nil {
		a.usageObservers = append(a.usageObservers, observe)
		a.usageInfoMu.Unlock()
		return
	}
	copy := *usage
	if usage.PromptTokensDetails != nil {
		details := *usage.PromptTokensDetails
		copy.PromptTokensDetails = &details
	}
	a.usageInfoMu.Unlock()
	observe(&copy)
}

func (a *AIResponse) GetUsageInfo() *aispec.ChatUsage {
	if a == nil {
		return nil
	}
	a.usageInfoMu.RLock()
	defer a.usageInfoMu.RUnlock()
	if a.usageInfo == nil {
		return nil
	}
	usageCopy := *a.usageInfo
	if a.usageInfo.PromptTokensDetails != nil {
		detailsCopy := *a.usageInfo.PromptTokensDetails
		usageCopy.PromptTokensDetails = &detailsCopy
	}
	return &usageCopy
}

// GetHTTPStatusCode extracts the HTTP status code from the raw response header.
func (a *AIResponse) GetHTTPStatusCode() int {
	if a == nil {
		return 0
	}
	a.rawHTTPResponseHeaderMu.Lock()
	header := a.rawHTTPResponseHeader
	a.rawHTTPResponseHeaderMu.Unlock()
	if len(header) == 0 {
		return 0
	}
	return lowhttp.GetStatusCodeFromResponse(header)
}

// GetHTTPHeader extracts a specific header value from the raw response header.
func (a *AIResponse) GetHTTPHeader(name string) string {
	if a == nil {
		return ""
	}
	a.rawHTTPResponseHeaderMu.Lock()
	header := a.rawHTTPResponseHeader
	a.rawHTTPResponseHeaderMu.Unlock()
	if len(header) == 0 {
		return ""
	}
	return lowhttp.GetHTTPPacketHeader(header, name)
}

// GetHTTPResponseBody returns the cached raw HTTP response body preview that was
// set via SetRawHTTPResponseData. For non-streaming / error responses (e.g. 429)
// the full body up to maxBodyPreview (4KB) is captured by the upstream stream
// reader, so callers can inspect structured error payloads.
func (a *AIResponse) GetHTTPResponseBody() []byte {
	if a == nil {
		return nil
	}
	a.rawHTTPResponseHeaderMu.Lock()
	defer a.rawHTTPResponseHeaderMu.Unlock()
	if len(a.rawHTTPResponseBody) == 0 {
		return nil
	}
	out := make([]byte, len(a.rawHTTPResponseBody))
	copy(out, a.rawHTTPResponseBody)
	return out
}

func (a *AIResponse) SetFirstOutputByteTime(t time.Time) {
	if a == nil {
		return
	}
	a.firstOutputByteTime = t
}

func (a *AIResponse) GetFirstOutputByteTime() time.Time {
	if a == nil {
		return time.Time{}
	}
	return a.firstOutputByteTime
}

func (a *AIResponse) GetTotalOutputBytes() int64 {
	if a == nil {
		return 0
	}
	return a.totalOutputBytes.Load()
}

func (a *AIResponse) GetTotalOutputTokens() int64 {
	if a == nil {
		return 0
	}
	return a.totalOutputTokens.Load()
}

func (a *AIResponse) GetTaskIndex() string {
	a.taskIndexMu.RLock()
	defer a.taskIndexMu.RUnlock()
	return a.taskIndex
}

func (a *AIResponse) SetTaskIndex(taskIndex string) {
	if a == nil {
		return
	}
	a.taskIndexMu.Lock()
	defer a.taskIndexMu.Unlock()
	a.taskIndex = taskIndex
}

func (a *AIResponse) Debug(i ...bool) {
	if len(i) <= 0 {
		a.enableDebug = true
		return
	}

	a.enableDebug = i[0]
}

// GetPlainOutput returns the pure AI output text captured automatically
// while the output stream is consumed. Unbound readers retain a bounded prefix
// for retry diagnostics without invoking output callbacks. It may be
// empty when the stream was never consumed or callAi failed before any output
// arrived.
func (a *AIResponse) GetPlainOutput() string {
	if a == nil {
		return ""
	}
	a.plainTextMu.RLock()
	defer a.plainTextMu.RUnlock()
	return a.plainOutput
}

// GetPlainReason returns the pure AI thinking / reason text captured
// automatically while the reason stream is consumed. It may be empty when no
// reason payload was produced.
func (a *AIResponse) GetPlainReason() string {
	if a == nil {
		return ""
	}
	a.plainTextMu.RLock()
	defer a.plainTextMu.RUnlock()
	return a.plainReason
}

func (a *AIResponse) GetUnboundStreamReaderEx(onFirstByte func(), onClose func(), onError func()) (io.Reader, io.Reader) {
	reasonReader, reasonWriter := utils.NewBufPipe(nil)
	outputReader, outputWriter := utils.NewBufPipe(nil)

	callFirstByte := new(sync.Once)
	callClose := new(sync.Once)
	callError := new(sync.Once)

	// Retain readiness even if the stream goroutine produces its first byte
	// (or closes empty) before the caller reaches the receive below.
	syncCh := make(chan struct{}, 1)
	haveFirstByte := utils.NewBool(false)
	go func() {
		defer func() {
			select {
			case syncCh <- struct{}{}:
			default:
			}

			if !haveFirstByte.IsSet() {
				callError.Do(func() {
					if onError != nil {
						onError()
					}
				})
			}

			callClose.Do(func() {
				if onClose != nil {
					onClose()
				}
			})
		}()
		defer reasonWriter.Close()
		defer outputWriter.Close()

		// callEmptyOnce := new(sync.Once)

		for i := range a.ch.OutputChannel() {
			if i == nil {
				continue
			}
			// Unbound readers are used by native loops and tee responses too.
			// Capture them without invoking output/field callbacks a second time.
			i.out = io.TeeReader(i.out, unboundResponseTextWriter{response: a, reason: i.IsReason})

			if !haveFirstByte.IsSet() {
				var buf = make([]byte, 1)
				n, _ := io.ReadFull(i.out, buf)
				if n > 0 {
					haveFirstByte.SetTo(true)
					select {
					case syncCh <- struct{}{}:
					default:
					}
					callFirstByte.Do(func() {
						if onFirstByte != nil {
							onFirstByte()
						}
					})
					if i.IsReason {
						io.Copy(reasonWriter, io.MultiReader(bytes.NewReader(buf[:n]), i.out))
					} else {
						io.Copy(outputWriter, io.MultiReader(bytes.NewReader(buf[:n]), i.out))
					}
				}
				continue
			}

			if i.IsReason {
				io.Copy(reasonWriter, i.out)
			} else {
				io.Copy(outputWriter, i.out)
			}
		}
	}()
	<-syncCh
	return reasonReader, outputReader
}

func (a *AIResponse) GetUnboundStreamReader(haveReason bool) io.Reader {
	pr, pw := utils.NewBufPipe(nil)
	go func() {
		defer pw.Close()
		for i := range a.ch.OutputChannel() {
			if i == nil {
				continue
			}

			if haveReason && !i.IsReason {
				continue
			}
			targetStream := io.TeeReader(i.out, unboundResponseTextWriter{response: a, reason: i.IsReason})
			io.Copy(pw, targetStream)
		}
	}()
	return pr
}

type unboundResponseTextWriter struct {
	response *AIResponse
	reason   bool
}

func (w unboundResponseTextWriter) Write(p []byte) (int, error) {
	w.response.plainTextMu.Lock()
	defer w.response.plainTextMu.Unlock()
	target := &w.response.plainOutput
	if w.reason {
		target = &w.response.plainReason
	}
	part, _ := clipRetryText(string(p), retryResponseLimit-len(*target))
	*target += part
	return len(p), nil
}

func (a *AIResponse) GetOutputStreamReader(nodeId string, system bool, emitter *Emitter) io.Reader {
	pr, pw := utils.NewBufPipe(nil)
	emitter = a.BindEmitter(emitter)
	go func() {
		cbBuffer := bytes.NewBuffer(make([]byte, 0, 4096))
		// 关键词: AIResponse output stream goroutine panic 兜底
		// 这个后台 goroutine 在测试 cleanup / config ctx 取消后仍可能在循环
		// 发 EmitSystemStreamEvent / EmitStreamEvent. 任何 emitter 路径下游
		// (channel send 等) 触发的 panic 都不应让整个进程退出.
		defer func() {
			if rec := recover(); rec != nil {
				log.Warnf("AIResponse output stream goroutine panic recovered: %v", rec)
			}
		}()
		defer func() {
			outputText := cbBuffer.String()
			a.plainTextMu.Lock()
			a.plainOutput = outputText
			a.plainTextMu.Unlock()
			a.onOutputFinishedMu.Lock()
			fn := a.onOutputFinished
			a.onOutputFinishedMu.Unlock()
			if fn != nil {
				fn(outputText)
			}
		}()
		defer pw.Close()
		wg := new(sync.WaitGroup)
		for i := range a.ch.OutputChannel() {
			if i == nil {
				continue
			}
			if i.IsReason {
				wg.Add(1)
				// 关键词: reason stream tee, 思考流 tee 收集
				// emit 拿到的必须是真正的流 (边读边发, 保持流式 SSE 语义),
				// 同时用 io.TeeReader 把原始字节旁路到 reasonBuf, 等
				// emitStreamEvent 内部 io.Copy 完成后, finishCallback 串
				// 行触发, 此时 reasonBuf 已包含完整 reason payload, 再
				// 一次性 invokeReasonChunk (保持原"一段 reason 一次完整
				// 回调"语义). 不能再用 ReadAll + bytes.NewReader 的方式.
				reasonBuf := new(bytes.Buffer)
				teedReason := io.TeeReader(i.out, reasonBuf)
				emitter.EmitDefaultStreamEvent("thought", teedReason, a.GetTaskIndex(), func() {
					reasonBytes := reasonBuf.Bytes()
					a.invokeReasonChunk(reasonBytes)
					wg.Done()
				})
				continue
			}

			targetStream := io.TeeReader(i.out, cbBuffer)
			if a.enableDebug {
				targetStream = io.TeeReader(targetStream, os.Stdout)
			}
			targetStream = io.TeeReader(targetStream, pw)
			if system {
				wg.Add(1)
				emitter.EmitSystemStreamEvent(nodeId, a.respStartTime, targetStream, a.GetTaskIndex(), func() {
					wg.Done()
				})
			} else {
				wg.Add(1)
				emitter.EmitStreamEvent(nodeId, a.respStartTime, targetStream, a.GetTaskIndex(), func() {
					wg.Done()
				})
			}
		}
		wg.Wait()
	}()
	return pr
}

func (r *AIResponse) EmitOutputStream(reader io.Reader) {
	reader = r.guardStream(reader)
	counted := &byteCountingReader{reader: reader, counter: &r.totalOutputBytes}
	r.ch.SafeFeed(&AIResponseOutputStream{
		out: CreateConsumptionReader(counted, r.consumptionCallback, &r.totalOutputTokens),
	})
}

func (r *AIResponse) EmitReasonStream(reader io.Reader) {
	reader = r.guardStream(reader)
	reader = io.TeeReader(reader, reasonDataWriter{r})
	counted := &byteCountingReader{reader: reader, counter: &r.totalOutputBytes}
	r.ch.SafeFeed(&AIResponseOutputStream{
		IsReason: true,
		out:      CreateConsumptionReader(counted, r.consumptionCallback, &r.totalOutputTokens),
	})
}

func (r *AIResponse) guardStream(reader io.Reader) io.Reader {
	if r == nil || reader == nil || (r.streamTTFB <= 0 && r.streamIdle <= 0) {
		return reader
	}
	return &aiResponseStreamGuard{
		reader:   NewStreamIdleTimeoutReader(reader, r.streamTTFB, r.streamIdle),
		response: r,
	}
}

func (r *AIResponse) EmitReasonStreamWithoutConsumption(reader io.Reader) {
	r.ch.SafeFeed(&AIResponseOutputStream{
		IsReason: true,
		out:      io.TeeReader(reader, reasonDataWriter{r}),
	})
}

func (r *AIResponse) EmitOutputStreamWithoutConsumption(reader io.Reader) {
	r.ch.SafeFeed(&AIResponseOutputStream{
		out: reader,
	})
}

func (r *AIResponse) Close() {
	if r == nil {
		return
	}
	if r.ch == nil {
		return
	}

	defer func() {
		if err := recover(); err != nil {
			log.Errorf("recover from panic when closing AIResponse: %v", err)
			utils.PrintCurrentGoroutineRuntimeStack()
		}
	}()

	r.markCallbackDone()
	r.SetHeaderReady()
	r.SetHTTPBodyReady()
	r.ch.Close()
}

func NewAIResponse(caller AICallerConfigIf) *AIResponse {
	var errMu sync.RWMutex
	var err error
	streamTTFB, streamIdle := ResolveAIStreamIdleThresholds(caller)
	return &AIResponse{
		ch: chanx.NewUnlimitedChan[*AIResponseOutputStream](context.TODO(), 2),
		consumptionCallback: func(current int) {
			if utils.IsNil(caller) {
				return
			}
			caller.CallAIResponseConsumptionCallback(current)
		},
		onOutputFinished: func(s string) {
			if utils.IsNil(caller) {
				return
			}
			caller.CallAIResponseOutputFinishedCallback(s)
		},
		httpHeaderReady: make(chan struct{}),
		httpBodyReady:   make(chan struct{}),
		asyncState:      newAIResponseAsyncState(false),
		streamTTFB:      streamTTFB,
		streamIdle:      streamIdle,
		setErrorFunc: func(e error) {
			errMu.Lock()
			err = e
			errMu.Unlock()
		},
		getErrorFunc: func() error {
			errMu.RLock()
			defer errMu.RUnlock()
			return err
		},
	}
}

func TeeAIResponse(
	aiCaller AICallerConfigIf,
	src *AIResponse,
	onFirstByte func(teeResp *AIResponse),
	onClose func(),
) *AIResponse {
	first := NewAIResponse(aiCaller)
	first.SetTaskIndex(src.GetTaskIndex())
	first.SetModelContextKey(src.GetModelContextKey())
	first.consumptionCallback = nil
	firstReasonReader, firstReasonWriter := utils.NewPipe()
	firstOutputReader, firstOutputWriter := utils.NewPipe()

	second := NewAIResponse(aiCaller)
	second.SetTaskIndex(src.GetTaskIndex())
	second.SetModelContextKey(src.GetModelContextKey())
	secondReasonReader, secondReasonWriter := utils.NewPipe()
	secondOutputReader, secondOutputWriter := utils.NewPipe()

	// 拷贝错误函数，确保 TeeAIResponse 能获取到 src 的错误
	first.setErrorFunc = src.setErrorFunc
	first.getErrorFunc = src.getErrorFunc
	second.setErrorFunc = src.setErrorFunc
	second.getErrorFunc = src.getErrorFunc
	if src.asyncState != nil {
		first.asyncState = src.asyncState
		second.asyncState = src.asyncState
	}

	refreshFromSrc := func() {
		first.SetModelInfo(src.GetProviderName(), src.GetModelName())
		first.SetModelContextKey(src.GetModelContextKey())
		second.SetModelContextKey(src.GetModelContextKey())
		second.SetModelInfo(src.GetProviderName(), src.GetModelName())
		first.SetThinkingLevel(src.GetThinkingLevel())
		second.SetThinkingLevel(src.GetThinkingLevel())
		src.rawHTTPResponseHeaderMu.Lock()
		headerCopy := src.rawHTTPResponseHeader
		bodyCopy := src.rawHTTPResponseBody
		src.rawHTTPResponseHeaderMu.Unlock()
		first.SetRawHTTPResponseData(headerCopy, bodyCopy)
		second.SetRawHTTPResponseData(headerCopy, bodyCopy)
		srcBytes := src.totalOutputBytes.Load()
		first.totalOutputBytes.Store(srcBytes)
		second.totalOutputBytes.Store(srcBytes)
		srcTokens := src.totalOutputTokens.Load()
		first.totalOutputTokens.Store(srcTokens)
		second.totalOutputTokens.Store(srcTokens)
		srcUsage := src.GetUsageInfo()
		first.SetUsageInfo(srcUsage)
		second.SetUsageInfo(srcUsage)
	}

	reasonReader, outputReader := src.GetUnboundStreamReaderEx(func() {
		refreshFromSrc()
		if onFirstByte != nil {
			onFirstByte(second)
		}
	}, func() {
		refreshFromSrc()
		if onClose != nil {
			onClose()
		}
	}, nil)

	wg := new(sync.WaitGroup)
	wg.Add(2)

	go func() {
		defer wg.Done()
		io.Copy(
			io.MultiWriter(firstReasonWriter, secondReasonWriter),
			reasonReader,
		)
	}()

	go func() {
		defer wg.Done()

		io.Copy(
			secondOutputWriter,
			io.TeeReader(outputReader, firstOutputWriter),
		)
	}()

	go func() {
		wg.Wait()
		firstReasonWriter.Close()
		firstOutputWriter.Close()
		secondReasonWriter.Close()
		secondOutputWriter.Close()
	}()

	copyWg := new(sync.WaitGroup)
	copyWg.Add(1)
	go func() {
		defer copyWg.Done()
		first.EmitOutputStreamWithoutConsumption(firstOutputReader)
		first.EmitReasonStreamWithoutConsumption(firstReasonReader)
		first.Close()
	}()

	second.EmitOutputStreamWithoutConsumption(secondOutputReader)
	second.EmitReasonStreamWithoutConsumption(secondReasonReader)
	second.Close()

	copyWg.Wait()
	return first
}

func NewUnboundAIResponse() *AIResponse {
	return newUnboundAIResponse()
}

func newUnboundAIResponse() *AIResponse {
	return &AIResponse{
		ch:                  chanx.NewUnlimitedChan[*AIResponseOutputStream](context.TODO(), 2),
		consumptionCallback: func(current int) {},
		onOutputFinished:    func(s string) {},
		httpHeaderReady:     make(chan struct{}),
		httpBodyReady:       make(chan struct{}),
		asyncState:          newAIResponseAsyncState(true),
	}
}
