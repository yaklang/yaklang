package reify

import (
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch"
)

// SymbolBoundaries returns the function boundaries the loader already has:
// symbol ranges and .eh_frame FDE ranges. It decodes no instruction, so it
// costs milliseconds where the full boundary pass walks every executable byte.
// Reference attribution uses it to name a hit without a boundary discovery.
func SymbolBoundaries(artifact *core.Artifact) []core.FunctionBoundary {
	boundaries := asm2lowir.SymbolBoundaries(artifact)
	boundaries = append(boundaries, frameBoundaries(artifact)...)
	return asm2lowir.NormalizeBoundaries(boundaries)
}

// frameBoundaries converts the raw .eh_frame ranges the loader retained. CFI is
// not executed; only the FDE start and range are used.
func frameBoundaries(artifact *core.Artifact) []core.FunctionBoundary {
	if artifact == nil || artifact.Hints == nil || len(artifact.Hints.EHFrame) == 0 {
		return nil
	}
	entries := arch.FrameDescriptionEntries(artifact.Hints.EHFrame, artifact.Hints.EHFrameAddr)
	result := make([]core.FunctionBoundary, 0, len(entries))
	for _, entry := range entries {
		if entry.Location == 0 || entry.Range == 0 {
			continue
		}
		result = append(result, core.FunctionBoundary{
			Address: entry.Location, Size: entry.Range, Source: core.BoundaryEHFrame,
		})
	}
	return result
}
