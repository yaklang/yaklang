package ssa2source

import (
	"context"
	"fmt"
	"sync"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/csource"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Renderer turns a converted SSA program into one output language. The machine
// side table carries the memory effects and frame layout the conversion folded
// into SSA; the pseudocode renderer ignores it.
type Renderer func(ctx context.Context, program *ssa.Program, artifact *core.Artifact, machine *ssamachine.Machine) (string, error)

var (
	renderersMu sync.RWMutex
	renderers   = map[string]Renderer{}
)

// Register adds a named renderer. Registration is explicit and idempotent for
// the same name.
func Register(name string, renderer Renderer) {
	if name == "" || renderer == nil {
		return
	}
	renderersMu.Lock()
	defer renderersMu.Unlock()
	if _, exists := renderers[name]; exists {
		return
	}
	renderers[name] = renderer
}

// RenderWith renders program with the named renderer.
func RenderWith(ctx context.Context, name string, program *ssa.Program, artifact *core.Artifact, machine *ssamachine.Machine) (string, error) {
	renderersMu.RLock()
	renderer := renderers[name]
	renderersMu.RUnlock()
	if renderer == nil {
		return "", fmt.Errorf("ssa2source: unknown renderer %q", name)
	}
	return renderer(ctx, program, artifact, machine)
}

func init() {
	Register("pseudocode", func(ctx context.Context, program *ssa.Program, _ *core.Artifact, _ *ssamachine.Machine) (string, error) {
		return Render(ctx, program)
	})
	Register("c", csource.RenderSSA)
}
