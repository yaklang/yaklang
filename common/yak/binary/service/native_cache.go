package service

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
)

func inspectUncached(ctx context.Context, path string, o nativeOptions, lite bool) (*core.Artifact, func(), error) {
	opts := liftOptions(o)
	if lite {
		opts = liteLiftOptions(o)
	}
	wantDebug := strings.TrimSpace(o.DebugFile) != "" || strings.EqualFold(strings.TrimSpace(o.Debuglink), "auto")
	if wantDebug {
		artifact, _, err := reify.Inspect(ctx, path, opts...)
		if err != nil {
			return nil, nil, err
		}
		applyDebugFile(artifact, o)
		var once sync.Once
		release := func() {
			once.Do(func() { _ = artifact.Close() })
		}
		return artifact, release, nil
	}
	artifact, release, err := reify.InspectCached(ctx, path, opts...)
	if err != nil {
		return nil, nil, err
	}
	return artifact, release, nil
}

// inspectArtifact returns a loaded artifact (with debug symbols already merged)
// using the artifact cache scoped to ctx.
func inspectArtifact(ctx context.Context, path string, o nativeOptions, lite bool) (*core.Artifact, func(), error) {
	return inspectUncached(ctx, path, o, lite)
}

type contextBoundaryDiscoverer interface {
	DiscoverBoundariesWithContext(ctx context.Context, reader *core.ByteReader, hints core.BoundaryHints, image *core.Image) (core.BoundaryResult, error)
}

func discoverBoundaries(ctx context.Context, artifact *core.Artifact) ([]core.FunctionBoundary, core.BoundaryStats, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, core.BoundaryStats{}, err
		}
	}
	if artifact == nil {
		return nil, core.BoundaryStats{}, errors.New("asm2lowir: nil artifact")
	}
	if cd, ok := any(artifact.Parser).(contextBoundaryDiscoverer); ok && artifact.Hints != nil {
		res, err := cd.DiscoverBoundariesWithContext(ctx, artifact.Reader, *artifact.Hints, artifact.Image)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return nil, core.BoundaryStats{}, err
			}
			return asm2lowir.DiscoverContext(ctx, artifact, asm2lowir.WithAll())
		}
		if len(res.Functions) > 0 {
			clipLocalPLTOverlaps(res.Functions)
			for i := range res.Functions {
				res.Functions[i].Confidence = core.ConfidenceForSource(res.Functions[i].Source)
			}
			return res.Functions, res.Stats, nil
		}
	}
	return asm2lowir.DiscoverContext(ctx, artifact, asm2lowir.WithAll())
}

func clipLocalPLTOverlaps(boundaries []core.FunctionBoundary) {
	var starts []uint64
	for _, b := range boundaries {
		if b.Source == core.BoundaryPLT && b.Size > 0 {
			starts = append(starts, b.Address)
		}
	}
	if len(starts) == 0 {
		return
	}
	sort.Slice(starts, func(i, j int) bool { return starts[i] < starts[j] })
	for i := range boundaries {
		b := &boundaries[i]
		if b.Source == core.BoundaryPLT || b.Size == 0 {
			continue
		}
		end := b.Address + b.Size
		pos := sort.Search(len(starts), func(k int) bool { return starts[k] > b.Address })
		if pos < len(starts) && starts[pos] < end {
			b.Size = starts[pos] - b.Address
		}
	}
}
