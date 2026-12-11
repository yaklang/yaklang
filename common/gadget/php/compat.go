package php

import (
	"sync"

	"github.com/yaklang/yaklang/common/gadget"
)

// SymbolKind classifies an exported compatibility symbol.
type SymbolKind string

const (
	// SymbolChain is a public chain name (or alias) resolved through the
	// XOR-encoded static metadata to an opaque plan ID.
	SymbolChain SymbolKind = "chain"
	// SymbolConstructor is a chain-independent PHP serialization helper.
	SymbolConstructor SymbolKind = "constructor"
)

// ConstructorInfo describes a public serialization constructor. Fn carries
// the actual Go function value so callers (and tests) can verify the symbol
// still exists with the expected signature.
type ConstructorInfo struct {
	Name       string
	ParamNames []string
	Fn         any
}

// Symbol is the metadata-driven compatibility record for one public name.
// The original package exported 56 concrete chain functions plus a set of
// serialization constructors. Chain names now resolve through static
// metadata to an opaque plan ID; constructors remain ordinary Go functions.
type Symbol struct {
	Name        string
	Kind        SymbolKind
	PlanID      string
	Chain       gadget.ChainSpec
	GoParams    []string
	Constructor *ConstructorInfo
}

var constructorRegistry = []*ConstructorInfo{
	{Name: "ArrayOf", ParamNames: []string{"entries"}, Fn: ArrayOf},
	{Name: "Bool", ParamNames: []string{"v"}, Fn: Bool},
	{Name: "Custom", ParamNames: []string{"class", "payload"}, Fn: Custom},
	{Name: "Dump", ParamNames: []string{"n"}, Fn: Dump},
	{Name: "Entry", ParamNames: []string{"key", "value"}, Fn: Entry},
	{Name: "Enum", ParamNames: []string{"class", "kase"}, Fn: Enum},
	{Name: "Float", ParamNames: []string{"f"}, Fn: Float},
	{Name: "IndexedProp", ParamNames: []string{"idx", "value"}, Fn: IndexedProp},
	{Name: "Int", ParamNames: []string{"n"}, Fn: Int},
	{Name: "Null", Fn: Null},
	{Name: "Object", ParamNames: []string{"class", "props"}, Fn: Object},
	{Name: "Priv", ParamNames: []string{"class", "name", "value"}, Fn: Priv},
	{Name: "Private", ParamNames: []string{"class", "name"}, Fn: Private},
	{Name: "Prot", ParamNames: []string{"name", "value"}, Fn: Prot},
	{Name: "Protected", ParamNames: []string{"name"}, Fn: Protected},
	{Name: "Pub", ParamNames: []string{"name", "value"}, Fn: Pub},
	{Name: "Ref", ParamNames: []string{"idx"}, Fn: Ref},
	{Name: "RefBinding", ParamNames: []string{"idx"}, Fn: RefBinding},
	{Name: "Str", ParamNames: []string{"s"}, Fn: Str},
}

var (
	constructorByName = func() map[string]*ConstructorInfo {
		m := make(map[string]*ConstructorInfo, len(constructorRegistry))
		for _, c := range constructorRegistry {
			m[c.Name] = c
		}
		return m
	}()

	sharedProviderOnce sync.Once
	sharedProviderInst *provider
)

func sharedProvider() *provider {
	sharedProviderOnce.Do(func() {
		sharedProviderInst = newProvider()
	})
	return sharedProviderInst
}

// ResolveSymbol resolves a public compatibility name. Canonical chain names
// and aliases resolve through static metadata; serialization constructors
// resolve to their Go function metadata. This is the metadata-driven
// replacement for the original 56 concrete chain functions.
func ResolveSymbol(name string) (Symbol, bool) {
	p := sharedProvider()
	if e, ok := p.byName[gadget.NormalizeName(name)]; ok {
		return Symbol{
			Name:     e.spec.Name,
			Kind:     SymbolChain,
			PlanID:   e.planID,
			Chain:    cloneChainSpec(e.spec),
			GoParams: append([]string(nil), e.goParams...),
		}, true
	}
	if c, ok := constructorByName[name]; ok {
		return Symbol{
			Name:        c.Name,
			Kind:        SymbolConstructor,
			Constructor: c,
		}, true
	}
	return Symbol{}, false
}

// CompatibilitySymbols returns every resolvable public compatibility name:
// one entry per chain (keyed by canonical name, aliases are reachable through
// ResolveSymbol) followed by the serialization constructors.
func CompatibilitySymbols() []Symbol {
	p := sharedProvider()
	out := make([]Symbol, 0, len(p.specs)+len(constructorRegistry))
	seen := make(map[string]bool, len(p.specs))
	for _, spec := range p.specs {
		if seen[spec.Name] {
			continue
		}
		seen[spec.Name] = true
		sym, ok := ResolveSymbol(spec.Name)
		if ok {
			out = append(out, sym)
		}
	}
	for _, c := range constructorRegistry {
		out = append(out, Symbol{Name: c.Name, Kind: SymbolConstructor, Constructor: c})
	}
	return out
}
