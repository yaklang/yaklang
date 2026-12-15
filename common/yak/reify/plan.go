package reify

import (
	"fmt"
	"slices"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	lowirpass "github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa/pass"
	ssapass "github.com/yaklang/yaklang/common/yak/reify/core/ssa2source/pass"
)

// ExecutionPlanVersion tags derived artifacts whose semantics depend on the
// expanded MODE-01 execution plan (notably preserving stack frames for default
// Machine C and decoupling SkipText/DiscardIR from transform passes).
const ExecutionPlanVersion = "reify-plan-v2"

// DecodePlan describes the disassembly / LowIR decode stage configuration.
type DecodePlan struct {
	Mode                 Mode
	Format               string
	Function             string
	Address              string
	Size                 string
	Section              string
	AsmSyntax            core.AsmSyntax
	StrictBoundary       bool
	MaxInstructions      int
	MaxFunctions         int
	MaxScanBytes         int64
	IncludeAssembly      bool
	SkipInstructionBytes bool
}

// TransformPlan describes the LowIR-to-SSA conversion and pass pipeline.
type TransformPlan struct {
	PlanVersion           string
	LowIRPasses           []string
	ExplicitLowIRPasses   bool
	SSAPasses             []string
	ExplicitSSAPasses     bool
	MachineModel          bool
	PreserveFrame         bool
	SkipInstructionSource bool
	SummaryPolicy         string // "none", "fast-single", "two-pass"
	FastEffective         bool
	WorkersEffective      bool
}

// OutputPlan describes text rendering and IR ownership without altering
// transformation semantics.
type OutputPlan struct {
	Renderer        string // "asm", "lowir", "ssair", "csource", "stream-ssair", "stream-pseudocode"
	SkipText        bool
	DiscardIR       bool
	SourceMap       bool
	LineAddresses   bool
	CodeOnly        bool
	ExternalData    bool
	NoExterns       bool
	EntryMain       string
	InlineDataLimit uint64
}

// ExecutionPlan is the explicit, layer-separated contract for a Lift or
// LiftStream invocation.
type ExecutionPlan struct {
	Entry       string // "lift" or "stream"
	Mode        Mode
	Decode      DecodePlan
	Transform   TransformPlan
	Output      OutputPlan
	Diagnostics []core.Diagnostic
}

// EqualDecode reports whether two plans share identical decode inputs.
func (p ExecutionPlan) EqualDecode(other ExecutionPlan) bool {
	return p.Decode == other.Decode
}

// EqualTransform reports whether two plans produce identical SSA/machine
// transformation semantics. Output-only toggles (SkipText, DiscardIR) do not
// invalidate transform equality.
func (p ExecutionPlan) EqualTransform(other ExecutionPlan) bool {
	return p.Transform.PlanVersion == other.Transform.PlanVersion &&
		p.Transform.MachineModel == other.Transform.MachineModel &&
		p.Transform.PreserveFrame == other.Transform.PreserveFrame &&
		p.Transform.SkipInstructionSource == other.Transform.SkipInstructionSource &&
		p.Transform.SummaryPolicy == other.Transform.SummaryPolicy &&
		p.Transform.FastEffective == other.Transform.FastEffective &&
		p.Transform.WorkersEffective == other.Transform.WorkersEffective &&
		slices.Equal(p.Transform.LowIRPasses, other.Transform.LowIRPasses) &&
		slices.Equal(p.Transform.SSAPasses, other.Transform.SSAPasses)
}

// PlanLift resolves and returns the explicit ExecutionPlan for Lift(options...).
func PlanLift(options ...Option) ExecutionPlan {
	return buildExecutionPlan(config(options), false, false)
}

// PlanLiftStream resolves and returns the explicit ExecutionPlan for
// LiftStream(options...). multiBatch indicates whether whole-image summary
// planning applies.
func PlanLiftStream(multiBatch bool, options ...Option) ExecutionPlan {
	return buildExecutionPlan(config(options), true, multiBatch)
}

func defaultExpandedSSAPasses(selected []string) ([]string, bool) {
	if len(selected) > 0 {
		out := make([]string, len(selected))
		copy(out, selected)
		return out, true
	}
	all := ssapass.All()
	out := make([]string, 0, len(all))
	for _, p := range all {
		out = append(out, p.Name)
	}
	return out, false
}

func buildExecutionPlan(settings Config, isStream, multiBatch bool) ExecutionPlan {
	entry := "lift"
	if isStream {
		entry = "stream"
	}
	plan := ExecutionPlan{
		Entry: entry,
		Mode:  settings.Mode,
		Decode: DecodePlan{
			Mode:                 settings.Mode,
			Format:               settings.Format,
			Function:             settings.Function,
			Address:              settings.Address,
			Size:                 settings.Size,
			Section:              settings.Section,
			AsmSyntax:            settings.AsmSyntax,
			StrictBoundary:       settings.StrictBoundary,
			MaxInstructions:      settings.MaxInstructions,
			MaxFunctions:         settings.MaxFunctions,
			MaxScanBytes:         settings.MaxScanBytes,
			IncludeAssembly:      settings.Mode == ModeAll,
			SkipInstructionBytes: !isStream && settings.Mode == ModeSource && settings.SkipSourceMap && !settings.LineAddresses,
		},
		Transform: TransformPlan{
			PlanVersion:   ExecutionPlanVersion,
			SummaryPolicy: "none",
		},
		Output: OutputPlan{
			SkipText:        settings.SkipText,
			DiscardIR:       settings.DiscardIR,
			SourceMap:       !settings.SkipSourceMap || settings.LineAddresses,
			LineAddresses:   settings.LineAddresses,
			CodeOnly:        settings.CodeOnly,
			ExternalData:    settings.ExternalData,
			NoExterns:       settings.NoExterns,
			EntryMain:       settings.EntryMain,
			InlineDataLimit: settings.InlineDataLimit,
		},
	}

	switch settings.Mode {
	case ModeASM:
		plan.Output.Renderer = "asm"
		return plan
	case ModeLowIR:
		plan.Output.Renderer = "lowir"
		return plan
	}

	// Machine C rendering applies to non-streaming ModeSource and ModeAll.
	// Stream ModeSource renders inspection pseudocode without the machine model.
	machineModel := !isStream && (settings.Mode == ModeSource || settings.Mode == ModeAll)
	plan.Transform.MachineModel = machineModel
	plan.Transform.SkipInstructionSource = !isStream && settings.Mode == ModeSource && settings.SkipSourceMap && !settings.LineAddresses

	if len(settings.LowIRPasses) > 0 {
		plan.Transform.LowIRPasses = append([]string(nil), settings.LowIRPasses...)
		plan.Transform.ExplicitLowIRPasses = true
		plan.Transform.PreserveFrame = !slices.Contains(settings.LowIRPasses, lowirpass.PassRemoveStackFrame)
		if machineModel && !plan.Transform.PreserveFrame {
			// Preserve caller's explicit selection while diagnosing the conflict
			// with default Machine C frame preservation.
			plan.Diagnostics = append(plan.Diagnostics, core.Diagnostic{
				Code:    "mode-plan-conflict",
				Message: fmt.Sprintf("explicit LowIR pass %q conflicts with default frame preservation for machine C mode %q; preserving caller selection", lowirpass.PassRemoveStackFrame, settings.Mode),
			})
		}
	} else {
		var base []string
		if machineModel {
			base = lowirpass.MachineNames()
			plan.Transform.PreserveFrame = true
		} else {
			base = lowirpass.DefaultNames()
			plan.Transform.PreserveFrame = false
		}
		passes := make([]string, 0, len(base)+1)
		passes = append(passes, base...)
		passes = append(passes, lowirpass.PassDropDeadFlags)
		plan.Transform.LowIRPasses = passes
	}

	ssaPasses, explicitSSA := defaultExpandedSSAPasses(settings.SSAPasses)
	plan.Transform.SSAPasses = ssaPasses
	plan.Transform.ExplicitSSAPasses = explicitSSA

	if isStream {
		plan.Transform.WorkersEffective = true
		if multiBatch {
			plan.Transform.FastEffective = true
			if settings.Fast {
				plan.Transform.SummaryPolicy = "fast-single"
			} else {
				plan.Transform.SummaryPolicy = "two-pass"
			}
		}
		if settings.Mode == ModeSource {
			plan.Output.Renderer = "stream-pseudocode"
		} else {
			plan.Output.Renderer = "stream-ssair"
		}
	} else {
		// Non-streaming Lift does not use streaming Fast/Workers policies.
		plan.Transform.FastEffective = false
		plan.Transform.WorkersEffective = false
		switch settings.Mode {
		case ModeSource:
			plan.Output.Renderer = "csource"
		case ModeAll:
			plan.Output.Renderer = "csource+ssair"
		case ModeSSAIR:
			plan.Output.Renderer = "ssair"
		}
	}

	return plan
}
