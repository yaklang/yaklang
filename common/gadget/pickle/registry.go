package pickle

import (
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/gadget"
)

const (
	providerLang  = "python"
	providerAlias = "pickle"
)

// provider implements both gadget.Provider and gadget.Disassembler.
type provider struct {
	entries []chainMetadata
	byName  map[string]int
}

var (
	_ gadget.Provider     = (*provider)(nil)
	_ gadget.Disassembler = (*provider)(nil)
)

// NewProvider returns the Python/pickle gadget provider. Chain metadata is
// loaded from static/chains.json and payload shapes from static/plans.json;
// this function only indexes the loaded names/aliases. The concrete value
// also implements gadget.Disassembler, so callers that need disassembly can
// type-assert the result.
func NewProvider() gadget.Provider {
	return newProvider()
}

func newProvider() *provider {
	metas := loadChainMetadata()
	p := &provider{
		entries: make([]chainMetadata, len(metas)),
		byName:  make(map[string]int, len(metas)),
	}
	for i, meta := range metas {
		p.entries[i] = meta
		names := append([]string{meta.Name}, meta.Aliases...)
		for _, name := range names {
			normalized := gadget.NormalizeName(name)
			if normalized == "" {
				continue
			}
			if _, exists := p.byName[normalized]; !exists {
				p.byName[normalized] = i
			}
		}
	}

	return p
}

// Lang reports the language namespace owned by this provider.
func (p *provider) Lang() string { return providerLang }

// Aliases reports alternate language namespaces accepted by the CLI.
func (p *provider) Aliases() []string { return []string{providerAlias} }

// List returns the registered presets in stable declaration order. The
// returned slice is a copy; the metadata itself is immutable.
func (p *provider) List() []gadget.ChainSpec {
	out := make([]gadget.ChainSpec, len(p.entries))
	for i, entry := range p.entries {
		out[i] = cloneSpec(entry.ChainSpec)
	}

	return out
}

// Get resolves name (canonical form or alias) to its spec.
func (p *provider) Get(name string) (gadget.ChainSpec, bool) {
	idx, ok := p.byName[gadget.NormalizeName(name)]
	if !ok {
		return gadget.ChainSpec{}, false
	}

	return cloneSpec(p.entries[idx].ChainSpec), true
}

// cloneSpec deep-copies a ChainSpec so callers cannot mutate provider
// state through the returned metadata.
func cloneSpec(spec gadget.ChainSpec) gadget.ChainSpec {
	spec.Aliases = append([]string(nil), spec.Aliases...)
	spec.Params = append([]gadget.ParamSpec(nil), spec.Params...)
	spec.Formatters = append([]string(nil), spec.Formatters...)

	return spec
}

// Generate resolves name through static metadata to an opaque plan ID and
// executes the generic opcode assembler. The only inputs considered are the
// declared parameter bindings; unknown Request fields are ignored.
func (p *provider) Generate(name string, req *gadget.Request) ([]byte, error) {
	idx, ok := p.byName[gadget.NormalizeName(name)]
	if !ok {
		return nil, fmt.Errorf("pickle: unknown gadget %q (available: %s)",
			name, strings.Join(p.names(), ", "))
	}
	entry := &p.entries[idx]
	if req == nil {
		req = &gadget.Request{}
	}

	doc := loadPlanDocument()
	plan, ok := doc.Plans[entry.Plan]
	if !ok {
		return nil, fmt.Errorf("pickle: %s: plan %q is missing", entry.Name, entry.Plan)
	}
	params, err := bindPlanParameters(entry.ChainSpec, entry.Bindings, req)
	if err != nil {
		return nil, err
	}
	payload, err := assemblePlan(doc, plan, params)
	if err != nil {
		return nil, fmt.Errorf("pickle: %s: %w", entry.Name, err)
	}

	return payload, nil
}

// GeneratePreset is the metadata-driven compatibility entry point for the
// original positional preset constructors. The
// name is resolved through static aliases; values are assigned to the plan's
// parameters in declaration order using the static request bindings. Extra
// values become positional Request.Args, matching the CLI behaviour.
func GeneratePreset(name string, values ...string) ([]byte, error) {
	p := newProvider()
	idx, ok := p.byName[gadget.NormalizeName(name)]
	if !ok {
		return nil, fmt.Errorf("pickle: unknown gadget %q (available: %s)",
			name, strings.Join(p.names(), ", "))
	}
	entry := &p.entries[idx]
	req := &gadget.Request{}
	next := 0
	for _, param := range entry.Params {
		binding, ok := entry.Bindings[param.Name]
		if !ok {
			return nil, fmt.Errorf("pickle: %s: parameter %q has no binding", entry.Name, param.Name)
		}
		if binding.Multi {
			req.Args = append(req.Args, values[next:]...)
			next = len(values)
			continue
		}
		if next >= len(values) {
			continue
		}
		if binding.Field != "" {
			if err := setRequestStringField(req, binding.Field, values[next]); err != nil {
				return nil, fmt.Errorf("pickle: %s: parameter %q: %w", entry.Name, param.Name, err)
			}
		} else {
			req.Args = append(req.Args, values[next])
		}
		next++
	}
	if next < len(values) {
		req.Args = append(req.Args, values[next:]...)
	}

	return p.Generate(entry.Name, req)
}

// bindPlanParameters maps a Request onto the plan parameters declared by the
// static chain metadata. The binder knows only generic Request fields and
// positional Args; it contains no chain-specific branches.
func bindPlanParameters(spec gadget.ChainSpec, bindings map[string]paramBinding, req *gadget.Request) (paramBindings, error) {
	out := make(paramBindings, len(spec.Params))
	for _, param := range spec.Params {
		binding, ok := bindings[param.Name]
		if !ok {
			return nil, fmt.Errorf("pickle: %s: parameter %q has no binding", spec.Name, param.Name)
		}
		values, err := resolveBinding(binding, req)
		if err != nil {
			return nil, fmt.Errorf("pickle: %s: parameter %q: %w", spec.Name, param.Name, err)
		}
		if !binding.Multi {
			if len(values) == 0 {
				values = []string{""}
			}
			if param.Required && values[0] == "" {
				return nil, missingParameterError(spec.Name, param, binding)
			}
		} else if param.Required && len(values) == 0 {
			return nil, missingParameterError(spec.Name, param, binding)
		}
		out[param.Name] = boundParam{Name: param.Name, Values: values, Multi: binding.Multi}
	}

	return out, nil
}

// resolveBinding reads one declared binding from req. Single-valued bindings
// prefer the named Request field and fall back to the positional Args index;
// repeatable bindings use Request.Args verbatim.
func resolveBinding(binding paramBinding, req *gadget.Request) ([]string, error) {
	if binding.Multi {
		return append([]string(nil), req.Args...), nil
	}
	if binding.Field != "" {
		field, ok := requestStringField(req, binding.Field)
		if !ok {
			return nil, fmt.Errorf("unknown request field %q", binding.Field)
		}
		if field != "" {
			return []string{field}, nil
		}
	}
	if binding.ArgIndex != nil {
		index := *binding.ArgIndex
		if index >= 0 && index < len(req.Args) {
			return []string{req.Args[index]}, nil
		}
	}

	return nil, nil
}

// requestStringField looks up a string-valued Request field generically.
func requestStringField(req *gadget.Request, field string) (string, bool) {
	accessor, ok := requestStringFields[strings.ToLower(strings.TrimSpace(field))]
	if !ok {
		return "", false
	}

	return accessor(req), true
}

// setRequestStringField assigns a string-valued Request field generically.
func setRequestStringField(req *gadget.Request, field, value string) error {
	setter, ok := requestStringSetters[strings.ToLower(strings.TrimSpace(field))]
	if !ok {
		return fmt.Errorf("unknown request field %q", field)
	}
	setter(req, value)

	return nil
}

// requestStringSetters is the write-side counterpart of requestStringFields.
var requestStringSetters = map[string]func(*gadget.Request, string){
	"func":       func(r *gadget.Request, v string) { r.Func = v },
	"param":      func(r *gadget.Request, v string) { r.Param = v },
	"cmd":        func(r *gadget.Request, v string) { r.Cmd = v },
	"code":       func(r *gadget.Request, v string) { r.Code = v },
	"program":    func(r *gadget.Request, v string) { r.Program = v },
	"programarg": func(r *gadget.Request, v string) { r.ProgramArg = v },
	"remotepath": func(r *gadget.Request, v string) { r.RemotePath = v },
	"url":        func(r *gadget.Request, v string) { r.URL = v },
	"module":     func(r *gadget.Request, v string) { r.Module = v },
	"attr":       func(r *gadget.Request, v string) { r.Attr = v },
	"formatter":  func(r *gadget.Request, v string) { r.Formatter = v },
}

func missingParameterError(chain string, param gadget.ParamSpec, binding paramBinding) error {
	return fmt.Errorf("pickle: %s: missing required parameter %q%s",
		chain, param.Name, describeBinding(binding))
}

// describeBinding renders the generic Request sources a user can set.
func describeBinding(binding paramBinding) string {
	var sources []string
	if binding.Multi {
		sources = append(sources, "Request.Args")
	} else {
		if binding.Field != "" {
			sources = append(sources, "Request."+binding.Field)
		}
		if binding.ArgIndex != nil {
			sources = append(sources, fmt.Sprintf("Request.Args[%d]", *binding.ArgIndex))
		}
	}
	if len(sources) == 0 {
		return ""
	}

	return " (set " + strings.Join(sources, " or ") + ")"
}

// Disassemble decodes data into human-readable opcode lines.
func (p *provider) Disassemble(data []byte) ([]string, error) {
	ops, err := Disassemble(data)
	if err != nil {
		return nil, err
	}
	lines := make([]string, len(ops))
	for i, op := range ops {
		lines[i] = op.String()
	}

	return lines, nil
}

// names returns the canonical gadget names in declaration order.
func (p *provider) names() []string {
	names := make([]string, len(p.entries))
	for i, entry := range p.entries {
		names[i] = entry.Name
	}

	return names
}
