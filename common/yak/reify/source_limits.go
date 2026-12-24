package reify

import (
	"context"
	"fmt"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
)

// InstructionLimitError is returned before constructing an SSA program. Count
// counts decoded machine instructions, not register operations in LowIR.
type InstructionLimitError struct{ Count, Limit int }

func (e *InstructionLimitError) Error() string {
	return fmt.Sprintf("source: %d machine instructions exceed the limit of %d; use disasm", e.Count, e.Limit)
}
func (*InstructionLimitError) ExitCode() int { return 6 }

// SourceSummary is a bounded alternative to source rendering. Calls are the
// distinct direct callees identifiable in the selected LowIR.
type SourceSummary struct {
	Boundaries []core.FunctionBoundary `json:"boundaries"`
	Calls      []RelatedFunction       `json:"calls"`
}

func WithMaxInstructions(n int) Option { return func(c *Config) { c.MaxInstructions = n } }
func WithSourceSummary() Option        { return func(c *Config) { c.SourceSummary = true } }

func sourceBudget(ctx context.Context, result *Result, parsed *asm2lowir.Result, config Config) (bool, error) {
	limit := config.MaxInstructions
	if limit == 0 && config.SourceSummary {
		limit = 1024
	}
	if limit == 0 {
		return false, nil
	}
	// Include bodies appended by caller/callee expansion, not just the original
	// boundaries. Count machine instructions, not the operations they expanded to.
	total := 0
	for _, f := range parsed.IR.Functions {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		if f.MachineInstructions == 0 {
			return false, fmt.Errorf("count instructions: no decoded count for %s at %#x", f.Name, f.Address)
		}
		total += f.MachineInstructions
	}
	if total <= limit {
		return false, nil
	}
	if !config.SourceSummary {
		return false, &InstructionLimitError{Count: total, Limit: limit}
	}
	boundaries := make([]core.FunctionBoundary, 0, len(parsed.IR.Functions))
	known := make(map[uint64]core.FunctionBoundary, len(parsed.Boundaries))
	for _, b := range parsed.Boundaries {
		known[b.Address] = b
	}
	for _, f := range parsed.IR.Functions {
		b, ok := known[f.Address]
		if !ok {
			b = core.FunctionBoundary{Address: f.Address, Name: f.Name, Size: f.Size, Source: f.Boundary, Confidence: core.ConfidenceForSource(f.Boundary)}
		}
		b.Size = f.Size
		boundaries = append(boundaries, b)
	}
	result.Instructions = total
	result.Functions = len(boundaries)
	result.Region = boundariesRegion(boundaries)
	result.BoundaryStats = &parsed.BoundaryStats
	result.Summary = &SourceSummary{Boundaries: boundaries, Calls: append([]RelatedFunction{}, collectCallees(result.Artifact, parsed)...)}
	return true, nil
}

// WithCodeOnly drops the rendered data initializers. The C bodies and their
// references stay; each data object becomes a one-line note with its address
// and size. It takes precedence over WithExternalData.
func WithCodeOnly() Option { return func(c *Config) { c.CodeOnly = true } }

// WithLineAddresses appends the machine address of each rendered source line.
func WithLineAddresses() Option { return func(c *Config) { c.LineAddresses = true } }

// WithReadableC enables the readable default source rendering used by
// `reify lift --mode source` unless --compilable is requested.
func WithReadableC() Option { return func(c *Config) { c.ReadableC = true } }
