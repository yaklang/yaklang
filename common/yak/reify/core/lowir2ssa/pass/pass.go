package pass

import (
	"context"
	"fmt"
	"sync"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// The pass names are constants so registration and the default pipeline cannot
// disagree about a spelling.
const (
	PassRemoveCanary     = "remove-canary"
	PassCleanRuntimeCFG  = "clean-runtime-cfg"
	PassFoldConstants    = "fold-constants"
	PassDuplicateReturns = "duplicate-return-blocks"
	PassRemoveStackFrame = "remove-stackframe"
	PassFoldReturnTails  = "fold-return-tails"
	PassSplitSelect      = "split-select"
	PassDropUnreachable  = "drop-unreachable-blocks"
	PassReversePostorder = "reverse-postorder"
	PassDropDeadFlags    = "drop-dead-flags"
)

// Pass is one selectable LowIR transformation. A pass receives the frame model of
// the target architecture, so it can name the stack and frame registers without
// matching architecture-specific spellings.
type Pass struct {
	Name        string
	Description string
	Apply       func(*core.Function, core.ArchFacts) error
}

var (
	mu     sync.RWMutex
	byName = make(map[string]Pass)
	order  = make([]string, 0)
)

// Register makes a pass selectable by name. Registration is explicit and
// idempotent for identical names.
func Register(pass Pass) {
	if pass.Name == "" || pass.Apply == nil {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	if _, exists := byName[pass.Name]; exists {
		return
	}
	byName[pass.Name] = pass
	order = append(order, pass.Name)
}

// Get returns a registered pass.
func Get(name string) (Pass, bool) {
	mu.RLock()
	defer mu.RUnlock()
	pass, ok := byName[name]
	return pass, ok
}

// All returns registered passes in registration order.
func All() []Pass {
	mu.RLock()
	defer mu.RUnlock()
	result := make([]Pass, 0, len(order))
	for _, name := range order {
		result = append(result, byName[name])
	}
	return result
}

// Apply runs the named passes in the given order.
func Apply(function *core.Function, facts core.ArchFacts, names ...string) error {
	return ApplyContext(context.Background(), function, facts, names...)
}

// ApplyContext stops the pipeline at a pass boundary on cancellation.
func ApplyContext(ctx context.Context, function *core.Function, facts core.ArchFacts, names ...string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return err
		}
		pass, ok := Get(name)
		if !ok {
			return fmt.Errorf("unknown LowIR pass %q", name)
		}
		if err := pass.Apply(function, facts); err != nil {
			return fmt.Errorf("LowIR pass %s: %w", name, err)
		}
	}
	return ctx.Err()
}

func init() {
	Register(Pass{Name: PassRemoveCanary, Description: "remove stack-protector canary checks", Apply: func(function *core.Function, facts core.ArchFacts) error {
		RemoveStackCanary(function, facts)
		return nil
	}})
	Register(Pass{Name: PassCleanRuntimeCFG, Description: "remove runtime morestack guards and noreturn fallthroughs", Apply: func(function *core.Function, facts core.ArchFacts) error {
		CleanRuntimeCFG(function, facts)
		return nil
	}})
	Register(Pass{Name: PassFoldConstants, Description: "fold arithmetic on constants", Apply: func(function *core.Function, _ core.ArchFacts) error {
		FoldConstants(function)
		return nil
	}})
	Register(Pass{Name: PassDuplicateReturns, Description: "duplicate shared return epilogues", Apply: func(function *core.Function, _ core.ArchFacts) error {
		DuplicateReturnBlocks(function)
		return nil
	}})
	Register(Pass{Name: PassRemoveStackFrame, Description: "remove standard stack frame setup and teardown", Apply: func(function *core.Function, facts core.ArchFacts) error {
		RemoveFrame(function, facts)
		return nil
	}})
	Register(Pass{Name: PassSplitSelect, Description: "rewrite a conditional move as control flow", Apply: func(function *core.Function, _ core.ArchFacts) error {
		SplitSelect(function)
		return nil
	}})
	Register(Pass{Name: PassFoldReturnTails, Description: "fold acyclic return-only tails", Apply: func(function *core.Function, facts core.ArchFacts) error {
		FoldReturnTails(function, facts)
		return nil
	}})
	Register(Pass{Name: PassDropUnreachable, Description: "remove blocks no path reaches", Apply: func(function *core.Function, _ core.ArchFacts) error {
		DropUnreachable(function)
		return nil
	}})
	Register(Pass{Name: PassReversePostorder, Description: "order blocks for loop construction", Apply: func(function *core.Function, _ core.ArchFacts) error {
		ReorderReversePostorder(function)
		return nil
	}})
	Register(Pass{Name: PassDropDeadFlags, Description: "remove dead CPU flag computations and writes", Apply: func(function *core.Function, facts core.ArchFacts) error {
		DropDeadFlags(function, facts)
		return nil
	}})
}

// DefaultNames returns the default LowIR pass pipeline.
func DefaultNames() []string {
	return []string{PassFoldConstants, PassRemoveCanary, PassCleanRuntimeCFG, PassDuplicateReturns, PassRemoveStackFrame, PassFoldReturnTails, PassDropUnreachable, PassSplitSelect, PassReversePostorder}
}

// MachineNames is the default pipeline for a source renderer that emits memory
// accesses. It keeps the stack frame, because a C renderer addresses locals
// through the frame the prologue establishes.
func MachineNames() []string {
	names := DefaultNames()
	kept := names[:0]
	for _, name := range names {
		if name == PassRemoveStackFrame {
			continue
		}
		kept = append(kept, name)
	}
	return kept
}
