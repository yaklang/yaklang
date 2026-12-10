package dotnet

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/gadget"
)

// chainMetadata is the on-disk chain definition. Names, aliases,
// descriptions, params and formatters live in the XOR-encoded archive. Plan is
// an opaque ID into static/plans.json, so no chain-name string literal is
// compiled into Go.
type chainMetadata struct {
	gadget.ChainSpec
	Plan string `json:"plan"`
}

// chainSpecs loads chain metadata from the XOR-encoded static resource archive.
func chainSpecs() []chainMetadata {
	raw, err := readResource("chains.json")
	if err != nil {
		panic(fmt.Sprintf("dotnet: read chains.json failed: %v", err))
	}
	var specs []chainMetadata
	if err := json.Unmarshal(raw, &specs); err != nil {
		panic(fmt.Sprintf("dotnet: parse chains.json failed: %v", err))
	}
	return specs
}

// provider implements gadget.Provider and gadget.ViewStateWrapper for the .NET package.
type provider struct {
	entries []chainMetadata
	byName  map[string]int
}

var (
	_ gadget.Provider         = (*provider)(nil)
	_ gadget.ViewStateWrapper = (*provider)(nil)
)

// NewProvider returns the .NET gadget provider.
func NewProvider() gadget.Provider {
	return newProvider()
}

func newProvider() *provider {
	rawSpecs := chainSpecs()
	p := &provider{
		entries: make([]chainMetadata, len(rawSpecs)),
		byName:  make(map[string]int, len(rawSpecs)*3),
	}
	for idx, raw := range rawSpecs {
		if raw.Plan == "" {
			panic(fmt.Sprintf("dotnet: chain %q has no plan id", raw.Name))
		}
		if _, ok := lookupPlan(raw.Plan); !ok {
			panic(fmt.Sprintf("dotnet: chain %q references unknown plan %q", raw.Name, raw.Plan))
		}

		// Deep-copy the spec and expose the optional formatter as a trailing
		// positional parameter, so legacy positional calls such as
		// `Create<Name> value1 value2 Formatter` keep working through the CLI
		// positional fallback.
		spec := cloneChainSpec(raw.ChainSpec)
		if len(spec.Formatters) > 0 {
			spec.Params = append(spec.Params, gadget.ParamSpec{
				Name:    "Formatter",
				Desc:    "Serialization formatter (defaults to the first supported formatter)",
				Kind:    gadget.ParamString,
				Default: spec.Formatters[0],
			})
		}
		p.entries[idx] = chainMetadata{ChainSpec: spec, Plan: raw.Plan}

		p.byName[gadget.NormalizeName(spec.Name)] = idx
		// The upstream/pre-refactor API exposed every gadget as Create<Name>;
		// accept both spellings.
		p.byName[gadget.NormalizeName("Create"+spec.Name)] = idx
		for _, alias := range spec.Aliases {
			key := gadget.NormalizeName(alias)
			if _, exists := p.byName[key]; !exists {
				p.byName[key] = idx
			}
		}
	}

	return p
}

// cloneChainSpec deep-copies every slice so callers cannot mutate provider
// state through List/Get results.
func cloneChainSpec(spec gadget.ChainSpec) gadget.ChainSpec {
	spec.Aliases = append([]string(nil), spec.Aliases...)
	spec.Params = append([]gadget.ParamSpec(nil), spec.Params...)
	spec.Formatters = append([]string(nil), spec.Formatters...)
	return spec
}

// Lang returns the canonical language name.
func (p *provider) Lang() string { return "dotnet" }

// Aliases returns alternative names callers may use for this provider.
func (p *provider) Aliases() []string { return []string{"net", "csharp", "aspx"} }

// List returns a deep copy of all registered chain specifications.
func (p *provider) List() []gadget.ChainSpec {
	out := make([]gadget.ChainSpec, len(p.entries))
	for i, entry := range p.entries {
		out[i] = cloneChainSpec(entry.ChainSpec)
	}
	return out
}

// Get looks up a chain specification by forgiving name.
func (p *provider) Get(name string) (gadget.ChainSpec, bool) {
	idx, ok := p.byName[gadget.NormalizeName(name)]
	if !ok {
		return gadget.ChainSpec{}, false
	}

	return cloneChainSpec(p.entries[idx].ChainSpec), true
}

func (p *provider) resolveFormatter(spec gadget.ChainSpec, formatter string) (string, error) {
	if len(spec.Formatters) == 0 {
		return "", fmt.Errorf("dotnet: gadget %q does not declare any formatter", spec.Name)
	}
	if formatter == "" {
		return spec.Formatters[0], nil
	}

	key := gadget.NormalizeName(formatter)
	for _, supported := range spec.Formatters {
		if gadget.NormalizeName(supported) == key {
			return supported, nil
		}
	}

	return "", fmt.Errorf("dotnet: gadget %q does not support formatter %q (supported: %s)", spec.Name, formatter, strings.Join(spec.Formatters, ", "))
}

func positionalArg(req *gadget.Request, idx int) string {
	if idx < 0 || idx >= len(req.Args) {
		return ""
	}

	return req.Args[idx]
}

func missingParam(spec gadget.ChainSpec, name string) error {
	names := make([]string, 0, len(spec.Params))
	for _, param := range spec.Params {
		names = append(names, param.Name)
	}

	return fmt.Errorf("dotnet: gadget %q requires parameter %q (expected parameters: %s)", spec.Name, name, strings.Join(names, ", "))
}

// requestBindings maps the public Request fields onto the generic plan
// parameter names. Positional Args remain a fallback exactly as before.
func requestBindings(req *gadget.Request, formatter string) map[string]any {
	program := req.Program
	if program == "" {
		program = positionalArg(req, 0)
	}
	programArg := req.ProgramArg
	if programArg == "" {
		programArg = positionalArg(req, 1)
	}
	url := req.URL
	if url == "" {
		url = positionalArg(req, 0)
	}
	data := string(req.Data)

	return map[string]any{
		"program":     program,
		"program_arg": programArg,
		"url":         url,
		"data":        data,
		"payload":     data,
		"formatter":   formatter,
		"timestamp":   req.Timestamp,
	}
}

func bindingKey(paramName string) string {
	switch gadget.NormalizeName(paramName) {
	case "program":
		return "program"
	case "programarg":
		return "program_arg"
	case "url":
		return "url"
	case "data", "payload":
		return "data"
	case "formatter":
		return "formatter"
	default:
		return gadget.NormalizeName(paramName)
	}
}

func checkRequiredParams(spec gadget.ChainSpec, bindings map[string]any) error {
	for _, param := range spec.Params {
		if !param.Required {
			continue
		}
		key := bindingKey(param.Name)
		value, ok := bindings[key]
		if !ok {
			return missingParam(spec, param.Name)
		}
		switch v := value.(type) {
		case string:
			if v == "" {
				return missingParam(spec, param.Name)
			}
		case []byte:
			if len(v) == 0 {
				return missingParam(spec, param.Name)
			}
		case nil:
			return missingParam(spec, param.Name)
		}
	}
	return nil
}

// Generate builds a payload for the named gadget using req. The name is
// resolved through the static metadata registry to an opaque plan ID; the
// generic plan assembler does the rest.
func (p *provider) Generate(name string, req *gadget.Request) ([]byte, error) {
	if req == nil {
		return nil, fmt.Errorf("dotnet: nil request for gadget %q", name)
	}

	idx, ok := p.byName[gadget.NormalizeName(name)]
	if !ok {
		names := make([]string, 0, len(p.entries))
		for _, entry := range p.entries {
			names = append(names, entry.Name)
		}
		sort.Strings(names)

		return nil, fmt.Errorf("dotnet: unknown gadget %q (available: %s)", name, strings.Join(names, ", "))
	}
	entry := p.entries[idx]
	formatter, err := p.resolveFormatter(entry.ChainSpec, req.Formatter)
	if err != nil {
		return nil, err
	}

	bindings := requestBindings(req, formatter)
	if err := checkRequiredParams(entry.ChainSpec, bindings); err != nil {
		return nil, err
	}

	payload, err := executePlan(entry.Plan, bindings, formatter)
	if err != nil {
		return nil, fmt.Errorf("dotnet: gadget %q: %w", entry.Name, err)
	}
	return payload, nil
}

// WrapViewState signs (legacy machineKey mode) or encrypts (modern Protect mode) an ASP.NET ViewState payload.
func (p *provider) WrapViewState(req *gadget.ViewStateRequest) (string, error) {
	if req == nil {
		return "", fmt.Errorf("dotnet: nil ViewState request")
	}
	if req.ValidationKey == "" {
		return "", fmt.Errorf("dotnet: ViewState validation key is required")
	}

	if req.DecryptionKey == "" {
		if req.Generator == "" {
			return "", fmt.Errorf("dotnet: ViewState generator is required for legacy MAC mode")
		}

		validationAlg := req.ValidationAlg
		if validationAlg == "" {
			validationAlg = "sha256"
		}

		return CreateViewstatePayloadWithAlg(string(req.Payload), req.ValidationKey, req.Generator, validationAlg)
	}

	if req.WebPath == "" {
		return "", fmt.Errorf("dotnet: ViewState web path is required for Protect mode")
	}

	validationAlg := req.ValidationAlg
	if validationAlg == "" {
		validationAlg = "sha256"
	}
	encryptionAlg := req.EncryptionAlg
	if encryptionAlg == "" {
		encryptionAlg = "aes"
	}

	return Protect(req.DecryptionKey, req.ValidationKey, validationAlg, encryptionAlg, req.WebPath, req.Payload)
}
