package asm2lowir

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestExtendHintBoundary(t *testing.T) {
	artifact := &core.Artifact{Hints: &core.BoundaryHints{ExecSections: []core.Region{{Address: 0x1000, Size: 0x10000}}}}
	boundary := core.FunctionBoundary{Address: 0x1000, Size: 0x20, Source: core.BoundaryScan, Confidence: core.BoundaryHint}

	extended := extendHintBoundary(artifact, []core.FunctionBoundary{
		boundary,
		{Address: 0x1800, Source: core.BoundarySymbol, Confidence: core.BoundaryTrusted},
	}, boundary, false)
	if !extended.Extended || extended.ExtensionCapped || extended.OriginalSize != 0x20 || extended.Size != 0x800 {
		t.Fatalf("trusted end: %+v", extended)
	}

	capped := extendHintBoundary(artifact, []core.FunctionBoundary{boundary, {Address: 0x9000, Source: core.BoundarySymbol, Confidence: core.BoundaryTrusted}}, boundary, false)
	if !capped.Extended || !capped.ExtensionCapped || capped.Size != maxHintExtension {
		t.Fatalf("capped: %+v", capped)
	}

	strict := extendHintBoundary(artifact, []core.FunctionBoundary{boundary, {Address: 0x1800, Source: core.BoundarySymbol, Confidence: core.BoundaryTrusted}}, boundary, true)
	if strict.Extended || strict.Size != 0x20 {
		t.Fatalf("strict: %+v", strict)
	}
}
