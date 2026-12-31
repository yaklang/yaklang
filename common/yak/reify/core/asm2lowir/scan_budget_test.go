package asm2lowir

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

func budgetBoundaries(count int, size uint64) []core.FunctionBoundary {
	result := make([]core.FunctionBoundary, 0, count)
	for index := 0; index < count; index++ {
		result = append(result, core.FunctionBoundary{Address: uint64(index) * 0x1000, Size: size})
	}
	return result
}

func TestTruncateBoundariesSamplesAcrossTheImage(t *testing.T) {
	boundaries := budgetBoundaries(100, 64)
	kept, truncated := truncateBoundaries(boundaries, 10, 0)
	require.Len(t, kept, 10)
	require.Equal(t, 90, truncated)
	// The sample must not stop at the startup prefix.
	require.Equal(t, uint64(0), kept[0].Address)
	require.Greater(t, kept[len(kept)-1].Address, boundaries[50].Address)
}

func TestTruncateBoundariesSkipsStubsWithoutClaimingPartial(t *testing.T) {
	boundaries := budgetBoundaries(10, 8)
	boundaries = append(boundaries, budgetBoundaries(5, 64)...)
	kept, truncated := truncateBoundaries(boundaries, 5, 0)
	require.Len(t, kept, 5)
	require.Zero(t, truncated, "a size filter alone does not drop real functions")
}

func TestTruncateBoundariesScalesToTheByteBudget(t *testing.T) {
	boundaries := budgetBoundaries(100, 1000)
	kept, truncated := truncateBoundaries(boundaries, 100, 5000)
	require.LessOrEqual(t, len(kept), 5)
	require.Greater(t, truncated, 0)
	var total uint64
	for _, boundary := range kept {
		total += boundary.Size
	}
	require.LessOrEqual(t, total, uint64(5000))
}

func TestTruncateBoundariesUnlimitedKeepsAll(t *testing.T) {
	boundaries := budgetBoundaries(3, 1)
	kept, truncated := truncateBoundaries(boundaries, 0, 0)
	require.Equal(t, boundaries, kept)
	require.Zero(t, truncated)
}

type spyBoundaryDiscoverer struct {
	seenHints core.BoundaryHints
	called    bool
}

func (s *spyBoundaryDiscoverer) Name() string            { return "spy" }
func (s *spyBoundaryDiscoverer) Kind() core.Architecture { return core.ArchARM }
func (s *spyBoundaryDiscoverer) Available() bool         { return true }
func (s *spyBoundaryDiscoverer) Check(core.Target) error { return nil }
func (s *spyBoundaryDiscoverer) Parse(_ context.Context, _ core.ParseRequest) (*core.ParseResult, error) {
	return &core.ParseResult{}, nil
}
func (s *spyBoundaryDiscoverer) DiscoverBoundaries(_ *core.ByteReader, hints core.BoundaryHints, _ *core.Image) (core.BoundaryResult, error) {
	s.called = true
	s.seenHints = hints
	return core.BoundaryResult{
		Functions: []core.FunctionBoundary{{Address: 0x1000, Size: 0x40, Source: core.BoundaryCall}},
	}, nil
}

func TestDiscoverBudgetedFlagRespectsActualImageSizeAndBoundaryCount(t *testing.T) {
	ctx := context.Background()

	newArtifact := func(objectType string, execSize uint64, pltCount int, symCount int, spy *spyBoundaryDiscoverer) *core.Artifact {
		plts := make([]core.PLTEntry, pltCount)
		for i := range plts {
			plts[i] = core.PLTEntry{Address: 0x1000 + uint64(i)*16, Name: "imp"}
		}
		syms := make([]sym.Symbol, symCount)
		for i := range syms {
			syms[i] = sym.Symbol{
				Name:    "fn",
				Address: 0x10000 + uint64(i)*16,
				Size:    16,
				Kind:    sym.SymbolFunction,
			}
		}
		return &core.Artifact{
			Target: core.Target{Architecture: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian},
			Image: &core.Image{
				ObjectType: objectType,
				Symbols:    syms,
			},
			Hints: &core.BoundaryHints{
				ExecSections: []core.Region{{Address: 0x1000, Size: execSize}},
				PLTTargets:   plts,
			},
			Parser: spy,
		}
	}

	t.Run("small stripped binary under default budget stays unbudgeted", func(t *testing.T) {
		spy := &spyBoundaryDiscoverer{}
		artifact := newArtifact("ET_EXEC", 18<<10, 61, 0, spy)
		_, _, err := DiscoverContext(ctx, artifact, WithAll(), WithScanBudget(512, 512<<10))
		require.NoError(t, err)
		require.True(t, spy.called)
		require.False(t, spy.seenHints.Budgeted, "small image within MaxBytes and MaxFunctions must run full discovery")
	})

	t.Run("exec bytes exceeding MaxBytes enables budgeted discovery", func(t *testing.T) {
		spy := &spyBoundaryDiscoverer{}
		artifact := newArtifact("ET_EXEC", 1<<20, 10, 0, spy)
		_, _, err := DiscoverContext(ctx, artifact, WithAll(), WithScanBudget(512, 512<<10))
		require.NoError(t, err)
		require.True(t, spy.called)
		require.True(t, spy.seenHints.Budgeted)
	})

	t.Run("known boundaries exceeding MaxFunctions enables budgeted discovery", func(t *testing.T) {
		spy := &spyBoundaryDiscoverer{}
		artifact := newArtifact("ET_EXEC", 32<<10, 0, 600, spy)
		_, _, err := DiscoverContext(ctx, artifact, WithAll(), WithScanBudget(512, 512<<10))
		require.NoError(t, err)
		require.True(t, spy.called)
		require.True(t, spy.seenHints.Budgeted)
	})

	t.Run("explicit WithBudgetedDiscovery always enables budgeted discovery", func(t *testing.T) {
		spy := &spyBoundaryDiscoverer{}
		artifact := newArtifact("ET_EXEC", 4<<10, 2, 0, spy)
		_, _, err := DiscoverContext(ctx, artifact, WithAll(), WithBudgetedDiscovery())
		require.NoError(t, err)
		require.True(t, spy.called)
		require.True(t, spy.seenHints.Budgeted)
	})

	t.Run("relocatable object enables budgeted discovery", func(t *testing.T) {
		spy := &spyBoundaryDiscoverer{}
		artifact := newArtifact("ET_REL", 4<<10, 0, 5, spy)
		_, _, err := DiscoverContext(ctx, artifact, WithAll())
		require.NoError(t, err)
		require.True(t, spy.called)
		require.True(t, spy.seenHints.Budgeted)
	})
}
