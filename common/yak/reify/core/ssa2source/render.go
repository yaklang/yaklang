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
type RenderOptions struct {
	// ExternalData writes data sections as extern declarations and returns
	// their bytes so the caller can save them beside the source.
	ExternalData bool
	// CodeOnly replaces every data initializer with a one-line note so the
	// rendered source stays code.
	CodeOnly bool
}

// RenderResult is one source render with the data blobs it externalized and
// the places the renderer could not resolve exactly. Partial is true when a
// diagnostic reports a lossy decision, such as a member chain that closes into
// a cycle.
type RenderResult struct {
	Text        string
	Data        []csource.DataBlobOutput
	Diagnostics []core.Diagnostic
	Partial     bool
}

// RenderDetailed is RenderWithOptions with the diagnostics and the partial
// flag kept.
func RenderDetailed(ctx context.Context, program *ssa.Program, artifact *core.Artifact, machine *ssamachine.Machine, options RenderOptions) (*RenderResult, error) {
	rendered, err := csource.RenderSSAWithOptions(ctx, program, artifact, machine, csource.RenderOptions{ExternalData: options.ExternalData, CodeOnly: options.CodeOnly})
	if err != nil {
		return nil, err
	}
	return &RenderResult{
		Text: rendered.Text, Data: rendered.Data,
		Diagnostics: rendered.Diagnostics, Partial: rendered.Partial,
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
