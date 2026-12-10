// Package ssa2source renders a converted YakSSA program as source code.
package ssa2source

import (
	"context"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source/csource"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Render emits the source language for a converted program. C is the only
// target, so this is the default and single source renderer.
func Render(ctx context.Context, program *ssa.Program, artifact *core.Artifact, machine *ssamachine.Machine) (string, error) {
	return csource.RenderSSA(ctx, program, artifact, machine)
}

// RenderOptions controls optional source rendering behaviour.
type RenderOptions = csource.RenderOptions

// RenderResult is one source render with the data blobs it externalized and
// the places the renderer could not resolve exactly. Partial is true when a
// diagnostic reports a lossy decision, such as a member chain that closes into
// a cycle.
type RenderResult struct {
	Text        string
	Data        []csource.DataBlobOutput
	Diagnostics []core.Diagnostic
	Partial     bool
	// SourceMap maps every rendered line to its LowIR instruction origins.
	SourceMap []core.SourceMapLine
}

// RenderDetailed is RenderWithOptions with the diagnostics and the partial
// flag kept.
func RenderDetailed(ctx context.Context, program *ssa.Program, artifact *core.Artifact, machine *ssamachine.Machine, options RenderOptions) (*RenderResult, error) {
	rendered, err := csource.RenderSSAWithOptions(ctx, program, artifact, machine, options)
	if err != nil {
		return nil, err
	}
	return &RenderResult{
		Text: rendered.Text, Data: rendered.Data,
		Diagnostics: rendered.Diagnostics, Partial: rendered.Partial,
		SourceMap: rendered.SourceMap,
	}, nil
}

// RenderWithOptions emits source and, for external data, the blobs it refers
// to.
func RenderWithOptions(ctx context.Context, program *ssa.Program, artifact *core.Artifact, machine *ssamachine.Machine, options RenderOptions) (string, []csource.DataBlobOutput, error) {
	rendered, err := RenderDetailed(ctx, program, artifact, machine, options)
	if err != nil {
		return "", nil, err
	}
	return rendered.Text, rendered.Data, nil
}
