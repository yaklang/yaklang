package aireact

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
)

// TestAICacheSoak500kLimitTwoCompressions is a fully mocked long-chain soak
// test for prompt-prefix cache efficiency.
//
// It grows the timeline with one simple action (directly_call_tool returning a
// fixed ~16k-token payload) until the default whole-prompt overflow path fires
// twice under WithTimelineContentLimit(500*1024).
//
// Cache accounting is intentionally provider-independent and byte based:
// for every primary decision / context-compression request we keep the last
// three counted prompts, take the longest common byte prefix against them, and
// convert that prefix to tokens with the same tokenizer the compressor uses.
// Auxiliary requests (verify, tool-result summarization, ...) are excluded.
//
// Run with:
//
//	go test -run TestAICacheSoak500k -count=1 -timeout 20m -v ./common/ai/aid/aireact
func TestAICacheSoak500kLimitTwoCompressions(t *testing.T) {
	const (
		promptTokenLimit   = 500 * 1024
		payloadRepeats     = 3500 // 56KB of hex text, measured ~15.7k tokens per turn
		prefixWindow       = 3
		maxLoopIterations  = 256
		minCacheHitRatio   = 0.90
		soakExecutionLimit = 15 * time.Minute
	)

	state := newAICacheSoakState(prefixWindow)
	payload := strings.Repeat("0123456789abcdef", payloadRepeats)

	bulkTool, err := aitool.New(
		"bulk_probe",
		aitool.WithDangerousNoNeedUserReview(true),
		aitool.WithStringParam("step", aitool.WithParam_Required(true)),
		aitool.WithSimpleCallback(func(params aitool.InvokeParams, _, _ io.Writer) (any, error) {
			return "STEP=" + params.GetString("step") + "\n" + payload, nil
		}),
	)
	require.NoError(t, err)

	react, err := NewTestReAct(
		aicommon.WithWorkdir(t.TempDir()),
		aicommon.WithDisableCreateDBRuntime(true),
		aicommon.WithTools(bulkTool),
		aicommon.WithAgreeYOLO(),
		aicommon.WithDisableToolCallerIntervalReview(true),
		aicommon.WithTimelineContentLimit(promptTokenLimit),
		aicommon.WithAIAutoRetry(1),
		aicommon.WithAITransactionAutoRetry(1),
		aicommon.WithAICallback(func(cfg aicommon.AICallerConfigIf, req *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			prompt := req.GetPrompt()

			// The only place the mock is allowed to emit compress_context.
			// This caller label is set by the whole-prompt overflow path.
			if req.GetCallerLabel() == aicommon.CallerLabelContextCompress {
				epoch := state.beginCompression()
				state.record("compress", prompt)
				summary := fmt.Sprintf("CACHE-SOAK-EPOCH-%d-%s", epoch, uuid.NewString())
				body, _ := json.Marshal(map[string]any{
					"@action":             aicommon.ContextCompressionAction,
					"summary":             summary,
					"retain_timeline":     "",
					"retire_skill_names":  []string{},
					"retire_evidence_ids": []string{},
				})
				return aiCacheSoakTextResponse(cfg, string(body)), nil
			}

			if aicommon.IsPrimaryDecisionPrompt(prompt) {
				finished, step := state.beginPrimary()
				if finished {
					// The second compression request is the measuring endpoint:
					// do not record this post-endpoint finish request.
					return aiCacheSoakTextResponse(cfg, `{"@action":"finish"}`), nil
				}
				state.record("primary", prompt)
				body := fmt.Sprintf(
					`{"@action":"directly_call_tool","directly_call_tool_name":"bulk_probe","directly_call_tool_params":{"step":"s%d"}}`,
					step,
				)
				return aiCacheSoakTextResponse(cfg, body), nil
			}

			// Auxiliary requests are excluded from cache accounting.
			if aicommon.IsToolCallReasonLiteForgePrompt(prompt) {
				return aiCacheSoakTextResponse(cfg, aicommon.MockedToolCallReasonActionJSON), nil
			}
			return aiCacheSoakTextResponse(cfg,
				`{"@action":"verify-satisfaction","user_satisfied":true,"reasoning":"ok"}`), nil
		}),
	)
	require.NoError(t, err)

	loop, err := reactloops.NewReActLoop(
		"cache-soak",
		react,
		reactloops.WithDisablePeriodicVerification(true),
		reactloops.WithDisableLoopPerception(true),
		reactloops.WithMaxIterations(maxLoopIterations),
	)
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), soakExecutionLimit)
	defer cancel()
	require.NoError(t, loop.Execute("cache-soak", ctx, "grow the timeline and compact twice"))

	compressions, rows, cached, uncached := state.snapshot()
	total := cached + uncached

	t.Logf("cache soak: compressions=%d countedRequests=%d cachedTokens=%d uncachedTokens=%d totalTokens=%d",
		compressions, len(rows), cached, uncached, total)
	for _, row := range rows {
		t.Logf("turn=%02d epoch=%d kind=%-8s tokens=%7d lcpBytes=%7d cached=%7d uncached=%6d cumRatio=%.4f",
			row.turn, row.epoch, row.kind, row.tokens, row.prefixBytes, row.cached, row.uncached, row.cumRatio)
	}

	require.Equal(t, 2, compressions, "expected exactly two natural prompt-overflow compressions")
	require.NotEmpty(t, rows, "no counted requests were recorded")
	require.Equal(t, "compress", rows[len(rows)-1].kind,
		"the second compression request must be the last counted request")
	require.Equal(t, 2, rows[len(rows)-1].epoch)

	// Both compressions must have been triggered by the whole-prompt overflow
	// path: the previous primary prompt is below the limit, the compression
	// request itself is above it.
	var lastPrimary *aiCacheSoakRow
	for i := range rows {
		row := &rows[i]
		if row.kind == "primary" {
			lastPrimary = row
			continue
		}
		require.NotNil(t, lastPrimary, "compression recorded before any primary prompt")
		require.Less(t, lastPrimary.tokens, promptTokenLimit,
			"compression %d was not triggered by natural overflow", row.epoch)
		require.Greater(t, row.tokens, promptTokenLimit,
			"compression %d prompt does not exceed the configured limit", row.epoch)
	}

	require.Greater(t, total, int64(2*promptTokenLimit),
		"not enough prompt tokens were consumed to cover two full compaction epochs")
	ratio := float64(cached) / float64(total)
	require.Greater(t, ratio, minCacheHitRatio,
		"prefix cache hit ratio %.4f is not above %.2f (cached=%d uncached=%d)",
		ratio, minCacheHitRatio, cached, uncached)
}

// aiCacheSoakSample is one of the last N counted prompts kept for prefix matching.
type aiCacheSoakSample struct {
	prompt string
}

// aiCacheSoakRow is a compact, prompt-free record used for assertions and
// failure diagnostics. Full prompts are not retained beyond the match window.
type aiCacheSoakRow struct {
	turn        int
	epoch       int
	kind        string
	tokens      int
	prefixBytes int
	cached      int
	uncached    int
	cumRatio    float64
}

type aiCacheSoakState struct {
	mu           sync.Mutex
	windowSize   int
	compressions int
	step         int
	rows         []aiCacheSoakRow
	prev         []aiCacheSoakSample
	cached       int64
	uncached     int64
}

func newAICacheSoakState(windowSize int) *aiCacheSoakState {
	return &aiCacheSoakState{windowSize: windowSize}
}

func (s *aiCacheSoakState) beginCompression() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.compressions++
	return s.compressions
}

// beginPrimary records nothing; it only decides whether the measuring endpoint
// has already been reached and allocates the next deterministic tool step.
func (s *aiCacheSoakState) beginPrimary() (finished bool, step int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.step++
	return s.compressions >= 2, s.step
}

// record computes the best prefix against the last windowSize counted prompts.
// It is called from the model callback, so it must not use testing helpers.
func (s *aiCacheSoakState) record(kind, prompt string) {
	tokens := aicommon.MeasureTokens(prompt)

	s.mu.Lock()
	defer s.mu.Unlock()

	bestBytes := 0
	for _, prev := range s.prev {
		if n := aiCacheCommonPrefix(prev.prompt, prompt); n > bestBytes {
			bestBytes = n
		}
	}
	for bestBytes > 0 && !utf8.RuneStart(prompt[bestBytes]) {
		bestBytes--
	}

	cached := aicommon.MeasureTokens(prompt[:bestBytes])
	uncached := tokens - cached
	if uncached < 0 {
		uncached = 0
	}

	s.cached += int64(cached)
	s.uncached += int64(uncached)

	row := aiCacheSoakRow{
		turn:        len(s.rows) + 1,
		epoch:       s.compressions,
		kind:        kind,
		tokens:      tokens,
		prefixBytes: bestBytes,
		cached:      cached,
		uncached:    uncached,
	}
	if total := s.cached + s.uncached; total > 0 {
		row.cumRatio = float64(s.cached) / float64(total)
	}
	s.rows = append(s.rows, row)

	s.prev = append(s.prev, aiCacheSoakSample{prompt: prompt})
	if len(s.prev) > s.windowSize {
		s.prev = s.prev[1:]
	}
}

func (s *aiCacheSoakState) snapshot() (int, []aiCacheSoakRow, int64, int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := make([]aiCacheSoakRow, len(s.rows))
	copy(rows, s.rows)
	return s.compressions, rows, s.cached, s.uncached
}

func aiCacheCommonPrefix(a, b string) int {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	i := 0
	for i < n && a[i] == b[i] {
		i++
	}
	return i
}

func aiCacheSoakTextResponse(cfg aicommon.AICallerConfigIf, body string) *aicommon.AIResponse {
	resp := cfg.NewAIResponse()
	resp.EmitOutputStream(strings.NewReader(body))
	resp.Close()
	return resp
}
