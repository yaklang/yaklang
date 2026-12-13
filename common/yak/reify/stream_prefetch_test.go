package reify

import (
	"context"
	"io"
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
