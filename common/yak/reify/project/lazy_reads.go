package project

import (
	"context"
)

// FunctionView is the one-call view an AI or UI uses: the function boundary plus
// both code layers. One parse fills the assembly and LowIR layers together.
type FunctionView struct {
	Function Function   `json:"function"`
	Assembly *ASMView   `json:"assembly,omitempty"`
	LowIR    *LowIRView `json:"lowir,omitempty"`
	CacheHit bool       `json:"cache_hit"`
}

// Assembly returns the assembly layer of one function, parsing it on first use.
func (p *Project) Assembly(ctx context.Context, ref string) (*ASMView, error) {
	fn, err := p.resolveUnit(ctx, ref)
	if err != nil {
		return nil, err
	}
	hit, err := p.hasLayer(ctx, fn.ID, LayerAssembly)
	if err != nil {
		return nil, err
	}
	if err := p.ensure(ctx, fn, LayerAssembly); err != nil {
		return nil, err
	}
	view, err := readASM(ctx, p.read, *fn, p.options.analyzerVersion, p.options.loaderVersion)
	if err != nil {
		return nil, err
	}
	view.CacheHit = hit
	return view, nil
}

// LowIR returns the LowIR layer of one function, parsing it on first use. The
// same parse also stores the assembly layer, so a later Assembly call is a
// cache hit.
func (p *Project) LowIR(ctx context.Context, ref string) (*LowIRView, error) {
	fn, err := p.resolveUnit(ctx, ref)
	if err != nil {
		return nil, err
	}
	hit, err := p.hasLayer(ctx, fn.ID, LayerLowIR)
	if err != nil {
		return nil, err
	}
	if err := p.ensure(ctx, fn, LayerLowIR); err != nil {
		return nil, err
	}
	view, err := readLowIR(ctx, p.read, *fn, p.options.analyzerVersion, p.options.loaderVersion)
	if err != nil {
		return nil, err
	}
	view.CacheHit = hit
	return view, nil
}

// FunctionContent is the second request: it resolves one function and lazily
// materialises only that function's assembly and LowIR. The first request is
// Overview (file metadata plus function list).
func (p *Project) FunctionContent(ctx context.Context, ref string) (*FunctionView, error) {
	return p.FunctionDetail(ctx, ref)
}

// FunctionDetail returns the boundary and both code layers in one call. It is
// the page an AI or UI opens: symbols stay cheap until this call.
func (p *Project) FunctionDetail(ctx context.Context, ref string) (*FunctionView, error) {
	fn, err := p.resolveUnit(ctx, ref)
	if err != nil {
		return nil, err
	}
	hit, err := p.hasLayer(ctx, fn.ID, LayerLowIR)
	if err != nil {
		return nil, err
	}
	if err := p.ensure(ctx, fn, LayerLowIR); err != nil {
		return nil, err
	}
	assembly, err := readASM(ctx, p.read, *fn, p.options.analyzerVersion, p.options.loaderVersion)
	if err != nil {
		return nil, err
	}
	lowIR, err := readLowIR(ctx, p.read, *fn, p.options.analyzerVersion, p.options.loaderVersion)
	if err != nil {
		return nil, err
	}
	if err := p.attachParsed(ctx, fn); err != nil {
		return nil, err
	}
	return &FunctionView{Function: *fn, Assembly: assembly, LowIR: lowIR, CacheHit: hit}, nil
}
