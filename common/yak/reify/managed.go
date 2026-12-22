package reify

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/clr"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssairtext"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// liftManaged builds the managed result. The native instruction pipeline is
// not involved: the bytes at a method RVA are CIL, not machine code.
func liftManaged(ctx context.Context, artifact *core.Artifact, settings Config) (*Result, error) {
	session, methods, err := managedSessionMethods(artifact, settings)
	if err != nil {
		return nil, err
	}
	ir, diagnostics, err := session.LowIR(methods)
	if err != nil {
		return nil, err
	}
	result := &Result{
		Mode: settings.Mode, Artifact: artifact, Region: managedRegion(artifact),
		BoundaryStats: &core.BoundaryStats{Symbol: len(ir.Functions)},
		Diagnostics:   diagnostics,
	}
	if settings.Mode == ModeASM || settings.Mode == ModeAll {
		text, count, err := managedILText(session, methods)
		if err != nil {
			return nil, err
		}
		result.Assembly = text
		result.Instructions = count
	}
	if settings.Mode == ModeASM {
		return result, nil
	}
	result.IR = ir
	result.Functions = len(ir.Functions)
	result.Blocks = countBlocks(ir)
	result.Instructions = countInstructions(ir)
	result.Values = countValues(ir)
	if settings.Mode == ModeLowIR {
		return result, nil
	}
	program, machine, convertDiagnostics, err := convertManaged(ctx, artifact, ir, settings)
	if err != nil {
		return nil, err
	}
	result.Diagnostics = append(result.Diagnostics, convertDiagnostics...)
	result.Program = program
	result.ProgramName = program.GetProgramName()
	if settings.Mode == ModeSSAIR || settings.Mode == ModeAll {
		if settings.SkipText {
			return result, nil
		}
		result.SSAIR = lowir2ssa.Text(program)
	}
	if settings.Mode == ModeSource || settings.Mode == ModeAll {
		source, err := ssa2source.Render(ctx, program, artifact, machine)
		if err != nil {
			return result, err
		}
		result.Source = source
	}
	return result, nil
}

// convertManaged applies the same passes and program options as a native lift.
func convertManaged(ctx context.Context, artifact *core.Artifact, ir *core.LowIR, settings Config) (*ssa.Program, *ssamachine.Machine, []core.Diagnostic, error) {
	options := []lowir2ssa.Option{}
	if passes := effectiveLowIRPasses(settings); len(passes) > 0 {
		options = append(options, lowir2ssa.WithLowIRPasses(passes...))
	}
	if settings.DiscardIR {
		options = append(options, lowir2ssa.WithConsumeIR())
	}
	options = append(options,
		lowir2ssa.WithPointerReader(pointerReader(artifact)),
		lowir2ssa.WithLanguage(ssaconfig.C),
	)
	if settings.ProgramName != "" {
		options = append(options, lowir2ssa.WithProgramName(settings.ProgramName))
	}
	if settings.CacheKind != 0 {
		options = append(options, lowir2ssa.WithProgramCache(settings.CacheKind))
	}
	converted, err := lowir2ssa.Convert(ctx, ir, options...)
	if err != nil {
		return nil, nil, nil, err
	}
	if err := applySSAPasses(ctx, converted.Program, artifact, settings.SSAPasses); err != nil {
		if converted.Program.Cache != nil && !converted.Program.Cache.IsClosed() {
			converted.Program.Cache.CloseWithoutSave()
		}
		return nil, nil, nil, err
	}
	ssa2source.AnnotateArtifact(converted.Program, artifact)
	return converted.Program, converted.Machine, converted.Diagnostics, nil
}

// WriteManaged formats the managed header facts. It is shared by inspect and
// the managed command so both report the same runtime identity.
func WriteManaged(w io.Writer, image *core.ManagedImage) {
	if image == nil {
		return
	}
	summary := image.Summary()
	fmt.Fprintf(w, "Managed: %s, runtime %s, metadata %s\n", summary.Runtime, orUnknown(summary.RuntimeVersion), orUnknown(summary.MetadataVersion))
	if image.Assembly != nil {
		fmt.Fprintf(w, "Assembly: %s %s", image.Assembly.Name, image.Assembly.Version)
		if image.Assembly.PublicKeyToken != "" {
			fmt.Fprintf(w, ", public key token %s", image.Assembly.PublicKeyToken)
		}
		fmt.Fprintln(w)
	}
	if image.ModuleName != "" {
		fmt.Fprintf(w, "Module: %s\n", image.ModuleName)
	}
	fmt.Fprintf(w, "Managed types: %d\n", summary.Types)
	fmt.Fprintf(w, "Managed methods: %d (IL %d)\n", summary.Methods, summary.ILMethods)
	if image.EntryPoint != "" {
		fmt.Fprintf(w, "Managed entry: %s\n", image.EntryPoint)
	}
}

func orUnknown(value string) string {
	if value == "" {
		return "unknown"
	}
	return value
}

// managedSessionMethods opens the IL session and resolves the selection flags.
func managedSessionMethods(artifact *core.Artifact, settings Config) (*clr.Session, []*core.ManagedMethod, error) {
	session, err := clr.NewSession(artifact)
	if err != nil {
		return nil, nil, err
	}
	methods, err := selectManagedMethods(artifact, settings)
	if err != nil {
		return nil, nil, err
	}
	return session, methods, nil
}

// selectManagedMethods applies --func and --address to the method table.
func selectManagedMethods(artifact *core.Artifact, settings Config) ([]*core.ManagedMethod, error) {
	if artifact == nil || artifact.Managed == nil {
		return nil, fmt.Errorf("managed lift: artifact has no CLI metadata")
	}
	if settings.Function != "" {
		methods := artifact.Managed.MethodsByName(settings.Function)
		if len(methods) == 0 {
			return nil, fmt.Errorf("managed lift: method %q does not exist", settings.Function)
		}
		return methods, nil
	}
	if settings.Address != "" {
		address, err := strconv.ParseUint(settings.Address, 0, 64)
		if err != nil {
			return nil, fmt.Errorf("managed lift: invalid --address %q", settings.Address)
		}
		var methods []*core.ManagedMethod
		for index := range artifact.Managed.Methods {
			method := &artifact.Managed.Methods[index]
			imageBase := uint64(0)
			if artifact.Image != nil {
				imageBase = artifact.Image.Base
			}
			if method.Token == uint32(address) || imageBase+uint64(method.RVA) == address || uint64(method.RVA) == address {
				methods = append(methods, method)
			}
		}
		if len(methods) == 0 {
			return nil, fmt.Errorf("managed lift: no method starts at 0x%x", address)
		}
		return methods, nil
	}
	var methods []*core.ManagedMethod
	for index := range artifact.Managed.Methods {
		if artifact.Managed.Methods[index].IsIL() {
			methods = append(methods, &artifact.Managed.Methods[index])
		}
	}
	if len(methods) == 0 {
		return nil, fmt.Errorf("managed lift: no method carries an IL body")
	}
	return methods, nil
}

// managedILText renders the selected methods as IL text and counts instructions.
func managedILText(session *clr.Session, methods []*core.ManagedMethod) (string, int, error) {
	var builder strings.Builder
	count := 0
	for _, method := range methods {
		text, err := session.Disassemble(method)
		if err != nil {
			return "", 0, err
		}
		builder.WriteString(text)
		builder.WriteString("\n")
		if method.Body != nil {
			count += len(method.Body.Instructions)
		}
	}
	return builder.String(), count, nil
}

// saveManaged persists a managed program through the same SSA cache as a
// native save. The whole IL payload is one conversion unit because the metadata
// already gives every function boundary.
func saveManaged(ctx context.Context, artifact *core.Artifact, stagedName string, settings Config) (*SaveResult, error) {
	session, methods, err := managedSessionMethods(artifact, settings)
	if err != nil {
		return nil, err
	}
	ir, diagnostics, err := session.LowIR(methods)
	if err != nil {
		return nil, err
	}
	result := &SaveResult{
		Parser: nil, Region: managedRegion(artifact),
		BoundaryStats: &core.BoundaryStats{Symbol: len(ir.Functions)},
		Functions:     len(ir.Functions), Blocks: countBlocks(ir),
		Instructions: countInstructions(ir), Values: countValues(ir),
		ProgramName: stagedName, Diagnostics: diagnostics,
	}
	options := []lowir2ssa.Option{
		lowir2ssa.WithProgramName(stagedName),
		lowir2ssa.WithProgramCache(ssa.ProgramCacheDBWrite),
		lowir2ssa.WithLanguage(ssaconfig.C),
		lowir2ssa.WithPointerReader(pointerReader(artifact)),
	}
	if passes := effectiveLowIRPasses(settings); len(passes) > 0 {
		options = append(options, lowir2ssa.WithLowIRPasses(passes...))
	}
	converted, err := lowir2ssa.Convert(ctx, ir, options...)
	if err != nil {
		return nil, err
	}
	result.Diagnostics = append(result.Diagnostics, converted.Diagnostics...)
	program := converted.Program
	saved := false
	defer func() {
		if !saved && program != nil && program.Cache != nil && !program.Cache.IsClosed() {
			program.Cache.CloseWithoutSave()
		}
	}()
	if err := applySSAPasses(ctx, program, artifact, settings.SSAPasses); err != nil {
		return nil, err
	}
	ssa2source.AnnotateArtifact(program, artifact)
	if err := program.SaveToDatabase(); err != nil {
		return nil, err
	}
	saved = true
	return result, nil
}

// managedRegion describes the managed payload for a summary line.
func managedRegion(artifact *core.Artifact) core.Region {
	region := core.Region{Size: uint64(artifact.Origin.Size)}
	if artifact.Image != nil {
		region.Address = artifact.Image.Base
	}
	return region
}

// liftManagedStream writes one representation without materializing the whole
// text. The IL and LowIR paths stream per function; the SSA paths use the same
// renderers as a native lift.
func liftManagedStream(ctx context.Context, artifact *core.Artifact, settings Config, w io.Writer) (*StreamResult, error) {
	session, methods, err := managedSessionMethods(artifact, settings)
	if err != nil {
		return nil, err
	}
	ir, diagnostics, err := session.LowIR(methods)
	if err != nil {
		return nil, err
	}
	res := &StreamResult{
		Mode: settings.Mode, Target: artifact.Target, Parser: nil,
		Region: managedRegion(artifact), Diagnostics: diagnostics,
		BoundaryStats: &core.BoundaryStats{Symbol: len(ir.Functions)},
		Language:      artifact.Language,
	}
	header := StreamHeader{
		Mode: settings.Mode, Target: artifact.Target, Parser: nil,
		Region: res.Region, BoundaryStats: res.BoundaryStats, Language: artifact.Language,
	}
	emitHeader := func() error {
		if settings.BeforeStream == nil {
			return nil
		}
		return settings.BeforeStream(w, header)
	}
	if settings.Mode == ModeASM {
		if err := emitHeader(); err != nil {
			return nil, err
		}
		for _, method := range methods {
			body := method.Body
			if body == nil {
				decoded, methodDiagnostics, err := session.DecodeMethod(method)
				res.Diagnostics = append(res.Diagnostics, methodDiagnostics...)
				if err != nil {
					res.Diagnostics = append(res.Diagnostics, core.Diagnostic{
						Code:    "il-decode-error",
						Message: fmt.Sprintf("method 0x%08x %s: %v", method.Token, method.Name, err),
					})
					continue
				}
				body = decoded
			}
			if _, err := io.WriteString(w, clr.FormatBody(method, body)); err != nil {
				return nil, err
			}
			res.Functions++
			res.Instructions += len(body.Instructions)
		}
		return res, nil
	}
	res.Functions = len(ir.Functions)
	res.Blocks = countBlocks(ir)
	res.Instructions = countInstructions(ir)
	res.Values = countValues(ir)
	if settings.Mode == ModeLowIR {
		if err := emitHeader(); err != nil {
			return nil, err
		}
		if err := lowirtext.FormatHeaderTo(w, ir); err != nil {
			return nil, err
		}
		for _, function := range ir.Functions {
			if err := lowirtext.FormatFunctionTo(w, function); err != nil {
				return nil, err
			}
		}
		return res, nil
	}
	// SSAIR and source consume the IR. Keep a copy of the counts because
	// conversion may clear the blocks in place.
	program, _, convertDiagnostics, err := convertManaged(ctx, artifact, ir, settings)
	res.Diagnostics = append(res.Diagnostics, convertDiagnostics...)
	if err != nil {
		return nil, err
	}
	if err := emitHeader(); err != nil {
		return nil, err
	}
	if settings.Mode == ModeSSAIR {
		return res, ssairtext.FormatProgramTo(w, program)
	}
	return res, ssa2source.RenderTo(ctx, w, program)
}
