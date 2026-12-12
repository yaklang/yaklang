// Package x86 implements the x86 machine-code parser shared by the AMD64 and
// 386 architectures. The instruction encoding is the same; only the default
// operand width, register names and the addressing base differ, so one decoder
// and one lifter serve both through Profile.
package x86

import (
	"context"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/internal/diag"
)

const maxDiagnostics = 64

type diagnostics struct {
	profile        Profile
	items          []core.Diagnostic
	dropped        int
	droppedPartial bool
}

func (d *diagnostics) add(code, message string) {
	d.report(core.Diagnostic{Code: code, Message: message})
}

func (d *diagnostics) report(item core.Diagnostic) {
	if len(d.items) < maxDiagnostics || diag.Unbounded(item.Code) {
		d.items = append(d.items, item)
		return
	}
	d.dropped++
	d.droppedPartial = d.droppedPartial || item.Partial
}

func (d *diagnostics) finish() []core.Diagnostic {
	if d.dropped == 0 {
		return d.items
	}
	return append(d.items, core.Diagnostic{
		Code:    "diagnostics-truncated",
		Partial: d.droppedPartial,
		Message: "further " + d.profile.Name + " diagnostics were omitted",
	})
}

// Parse decodes one code region with the profile that matches the target.
func Parse(ctx context.Context, profile Profile, request core.ParseRequest) (*core.ParseResult, error) {
	if err := profile.Check(request.Target); err != nil {
		return nil, err
	}
	return parse(ctx, profile, request)
}

// Disassemble renders one code region as assembly text.
func Disassemble(ctx context.Context, profile Profile, request core.ParseRequest) (*core.Disassembly, error) {
	if err := profile.Check(request.Target); err != nil {
		return nil, err
	}
	return disassemble(ctx, profile, request)
}

// DiscoverBoundaries finds function starts with the profile's decoder.
func DiscoverBoundaries(profile Profile, reader *core.ByteReader, hints core.BoundaryHints, image *core.Image) (core.BoundaryResult, error) {
	return discoverBoundaries(profile, reader, hints, image)
}

// DiscoverBoundariesWithContext finds function starts and stops promptly when ctx is canceled.
func DiscoverBoundariesWithContext(ctx context.Context, profile Profile, reader *core.ByteReader, hints core.BoundaryHints, image *core.Image) (core.BoundaryResult, error) {
	hints.Context = ctx
	return discoverBoundaries(profile, reader, hints, image)
}

// ExtractXrefs decodes direct references for one region.
func ExtractXrefs(ctx context.Context, profile Profile, request core.XrefRequest) ([]core.Xref, error) {
	return ScanXrefs(ctx, profile, request)
}
