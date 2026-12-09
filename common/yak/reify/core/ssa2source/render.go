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

// RenderWithOptions emits source and, for external data, the blobs it refers
// to.
func RenderWithOptions(ctx context.Context, program *ssa.Program, artifact *core.Artifact, machine *ssamachine.Machine, options RenderOptions) (string, []csource.DataBlobOutput, error) {
	rendered, err := csource.RenderSSAWithOptions(ctx, program, artifact, machine, csource.RenderOptions{ExternalData: options.ExternalData, CodeOnly: options.CodeOnly})
	if err != nil {
		return "", nil, err
	}
	return rendered.Text, rendered.Data, nil
}
