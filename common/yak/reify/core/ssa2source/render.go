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
