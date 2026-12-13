package reify

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify/core"
)

type streamContextParser struct {
	core.Parser
	seen chan context.Context
}

func (p *streamContextParser) Parse(ctx context.Context, req core.ParseRequest) (*core.ParseResult, error) {
	p.seen <- ctx
	return p.Parser.Parse(ctx, req)
}

type closedStreamWriter struct{}

func (closedStreamWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestStreamPrefetchStopsOnWriteError(t *testing.T) {
	artifact := prefixedCallArtifact(t)
	bounds := []core.FunctionBoundary{
		{Address: 0x1000, Size: 6, Name: "f"},
		{Address: 0x1020, Size: 1, Name: "g"},
	}
	// A successful summary and the first rendered body exercise both passes.
	parser := &streamContextParser{Parser: artifact.Parser, seen: make(chan context.Context, 2*len(bounds))}
	artifact.Parser = parser
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := streamSSAOrSource(ctx, closedStreamWriter{}, func() error { return nil }, artifact, bounds, nil,
		config([]Option{WithMode(ModeSource), WithBatchSize(1)}), 1, &StreamResult{})
	require.ErrorIs(t, err, io.ErrClosedPipe)
	require.NoError(t, ctx.Err())
	require.Greater(t, len(parser.seen), len(bounds))
	for len(parser.seen) > 0 {
		require.ErrorIs(t, (<-parser.seen).Err(), context.Canceled)
	}
}

type batchCountParser struct {
	core.Parser
	mu     sync.Mutex
	counts map[uint64]int
}

func (p *batchCountParser) Parse(ctx context.Context, req core.ParseRequest) (*core.ParseResult, error) {
	p.mu.Lock()
	p.counts[req.Address]++
	p.mu.Unlock()
	return p.Parser.Parse(ctx, req)
}

func TestStreamPreparesEachBatchOncePerPass(t *testing.T) {
	// More boundaries than prefetch slots, with one instruction per batch.
	var bounds []core.FunctionBoundary
	for i := 6; i <= 32; i++ {
		bounds = append(bounds, core.FunctionBoundary{Address: 0x1000 + uint64(i), Size: 1, Name: fmt.Sprintf("f%d", i)})
	}
	var want string
	for _, workers := range []int{1, 2, 4} {
		artifact := prefixedCallArtifact(t)
		p := &batchCountParser{Parser: artifact.Parser, counts: make(map[uint64]int)}
		artifact.Parser = p
		var out bytes.Buffer
		var result StreamResult
		err := streamSSAOrSource(context.Background(), &out, func() error { return nil }, artifact, bounds, nil,
			config([]Option{WithMode(ModeSource), WithBatchSize(1)}), workers, &result)
		require.NoError(t, err)
		require.Len(t, p.counts, len(bounds))
		for _, bound := range bounds {
			require.Equal(t, 2, p.counts[bound.Address])
		}
		require.NotEmpty(t, out.String())
		if workers == 1 {
			want = out.String()
		} else {
			require.Equal(t, want, out.String())
		}
	}
}

func TestStreamSummaryHandoff(t *testing.T) {
	var bounds []core.FunctionBoundary
	for i := 6; i <= 32; i++ {
		bounds = append(bounds, core.FunctionBoundary{Address: 0x1000 + uint64(i), Size: 1, Name: fmt.Sprintf("f%d", i)})
	}
	for _, stop := range []int{0, 1, len(bounds)} {
		t.Run(fmt.Sprintf("cancel-after-%d", stop), func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			count := 0
			progress := func(p ProgressInfo) {
				if p.Phase != "summary" {
					return
				}
				count++
				require.Equal(t, count, p.Completed)
				require.Equal(t, len(bounds), p.Total)
				if count == stop {
					cancel()
				}
			}
			settings := config([]Option{WithMode(ModeSource), WithBatchSize(1), WithProgress(progress)})
			var out bytes.Buffer
			err := streamSSAOrSource(ctx, &out, func() error { return nil }, prefixedCallArtifact(t), bounds, nil, settings, 1, &StreamResult{})
			if stop == 0 {
				require.NoError(t, err)
				require.Equal(t, len(bounds), count)
				require.NotEmpty(t, out.String())
			} else {
				require.ErrorIs(t, err, context.Canceled)
				require.Equal(t, stop, count)
				require.Empty(t, out.String())
			}
		})
	}
	settings := config([]Option{WithMode(ModeSource), WithBatchSize(1), WithLowIRPasses("invalid-test-pass")})
	err := streamSSAOrSource(context.Background(), io.Discard, func() error { return nil }, prefixedCallArtifact(t), bounds, nil, settings, 1, &StreamResult{})
	require.ErrorContains(t, err, "unknown LowIR pass")
}

func TestSummaryPartHandoff(t *testing.T) {
	bounds := []core.FunctionBoundary{{Size: summaryPartBytes}, {Size: 1}, {Size: ^uint64(0)}, {Size: 4}, {Size: 5}}
	require.Equal(t, []funcBatch{{0, 1, summaryPartBytes}, {1, 2, 1}, {2, 3, ^uint64(0)}, {3, 5, 9}}, buildBatches(bounds, 0, len(bounds), summaryPartBytes))
	ctx := context.Background()
	ready := make(chan summaryInput, 4)
	ready <- summaryInput{}
	ready <- summaryInput{last: true}
	ready <- summaryInput{last: true}
	var done []int
	summary, err := collectPrefetchedSummary(ctx, 2, ready, func(p ProgressInfo) { done = append(done, p.Completed) })
	require.NoError(t, err)
	require.NotNil(t, summary)
	require.Equal(t, []int{1, 2}, done)
	ready <- summaryInput{}
	ready <- summaryInput{err: io.ErrUnexpectedEOF}
	_, err = collectPrefetchedSummary(ctx, 1, ready, nil)
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
}

func TestSummaryPartsMatchWholeBatch(t *testing.T) {
	ctx := context.Background()
	artifact := prefixedCallArtifact(t)
	bounds := []core.FunctionBoundary{{Address: 0x1000, Size: 6, Name: "f"}, {Address: 0x1020, Size: 1, Name: "g"}}
	batches := buildBatches(bounds, 0, 2, 0)
	want, err := buildProgramSummary(ctx, artifact, bounds, batches, nil, nil, 1, nil)
	require.NoError(t, err)
	ready := make(chan summaryInput, 2)
	require.NoError(t, prefetchSummary(ctx, artifact, bounds, batches, nil, nil, 1, ready))
	require.Len(t, ready, 2)
	done := 0
	got, err := collectPrefetchedSummary(ctx, 1, ready, func(p ProgressInfo) {
		done++
		require.Equal(t, 1, p.Completed)
		require.Equal(t, 1, p.Total)
	})
	require.NoError(t, err)
	require.Equal(t, 1, done)
	require.Equal(t, want, got)
	require.Empty(t, ready)
}
