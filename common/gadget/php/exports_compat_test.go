package php

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type baselineExport struct {
	Name       string   `json:"name"`
	Kind       string   `json:"kind"`
	Type       string   `json:"type"`
	Params     []string `json:"params"`
	ParamNames []string `json:"param_names"`
	Results    []string `json:"results"`
}

type baselineExportsFile struct {
	Languages map[string][]baselineExport `json:"languages"`
}

func loadBaselineExports(t *testing.T) []baselineExport {
	t.Helper()
	path := filepath.Join("..", "baseline", "exports.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read baseline exports %s: %v", path, err)
	}
	var file baselineExportsFile
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatalf("parse baseline exports %s: %v", path, err)
	}
	exports, ok := file.Languages["php"]
	if !ok {
		t.Fatal("baseline exports have no php language entry")
	}
	return exports
}

// TestExportedSymbolsResolvable verifies that every symbol recorded in the
// original export surface is still reachable: chain names through static
// metadata (canonical name plus aliases), constructors through their Go
// functions. Parameter counts, names and result types must match the baseline.
func TestExportedSymbolsResolvable(t *testing.T) {
	exports := loadBaselineExports(t)
	if len(exports) != 69 {
		t.Fatalf("baseline exports has %d symbols, want 69", len(exports))
	}
	p := NewProvider()

	for _, exp := range exports {
		exp := exp
		t.Run(exp.Name, func(t *testing.T) {
			sym, ok := ResolveSymbol(exp.Name)
			if !ok {
				t.Fatalf("ResolveSymbol(%q) failed", exp.Name)
			}
			switch exp.Kind {
			case "func":
			default:
				t.Fatalf("%s has unsupported baseline kind %q", exp.Name, exp.Kind)
			}

			switch sym.Kind {
			case SymbolChain:
				if len(exp.Params) != len(sym.Chain.Params) {
					t.Fatalf("%s: metadata has %d params, baseline Go signature has %d",
						exp.Name, len(sym.Chain.Params), len(exp.Params))
				}
				if len(sym.GoParams) != len(exp.ParamNames) {
					t.Fatalf("%s: metadata go_params = %v, baseline param_names = %v",
						exp.Name, sym.GoParams, exp.ParamNames)
				}
				for i := range exp.ParamNames {
					if sym.GoParams[i] != exp.ParamNames[i] {
						t.Errorf("%s: go_params[%d] = %q, want %q", exp.Name, i, sym.GoParams[i], exp.ParamNames[i])
					}
				}
				if sym.Chain.Name != exp.Name {
					t.Errorf("%s resolved to chain %q", exp.Name, sym.Chain.Name)
				}
				if sym.PlanID == "" {
					t.Errorf("%s has an empty plan id", exp.Name)
				}
				if _, ok := planByID(sym.PlanID); !ok {
					t.Errorf("%s references missing plan %q", exp.Name, sym.PlanID)
				}
				if sym.Chain.Family == "" || sym.Chain.Desc == "" {
					t.Errorf("%s has incomplete metadata: family=%q desc=%q", exp.Name, sym.Chain.Family, sym.Chain.Desc)
				}
				if len(sym.Chain.Aliases) == 0 {
					t.Errorf("%s has no aliases", exp.Name)
				}
				if _, ok := p.Get(exp.Name); !ok {
					t.Errorf("provider.Get(%q) failed", exp.Name)
				}
				for _, alias := range sym.Chain.Aliases {
					aliasSym, ok := ResolveSymbol(alias)
					if !ok || aliasSym.Kind != SymbolChain || aliasSym.Chain.Name != exp.Name {
						t.Errorf("alias %q of %s does not resolve through metadata", alias, exp.Name)
					}
					if _, ok := p.Get(alias); !ok {
						t.Errorf("provider.Get(alias %q) failed", alias)
					}
				}
				// A chain with Go parameters must expose matching request slots.
				if len(exp.Params) > 0 && len(sym.Chain.Params) == 0 {
					t.Errorf("%s has Go parameters but no metadata parameters", exp.Name)
				}
			case SymbolConstructor:
				if sym.Constructor == nil || sym.Constructor.Fn == nil {
					t.Fatalf("%s constructor metadata is incomplete", exp.Name)
				}
				if !reflect.DeepEqual(sym.Constructor.ParamNames, exp.ParamNames) {
					t.Errorf("%s param names = %v, want %v", exp.Name, sym.Constructor.ParamNames, exp.ParamNames)
				}
				fnType := reflect.TypeOf(sym.Constructor.Fn)
				if fnType == nil || fnType.Kind() != reflect.Func {
					t.Fatalf("%s is not a Go function", exp.Name)
				}
				if fnType.NumIn() != len(exp.Params) {
					t.Fatalf("%s Go function has %d params, baseline has %d", exp.Name, fnType.NumIn(), len(exp.Params))
				}
				for i, want := range exp.Params {
					if got := fnType.In(i).String(); got != want {
						t.Errorf("%s param %d type = %q, want %q", exp.Name, i, got, want)
					}
				}
				if fnType.NumOut() != len(exp.Results) {
					t.Fatalf("%s Go function has %d results, baseline has %d", exp.Name, fnType.NumOut(), len(exp.Results))
				}
				for i, want := range exp.Results {
					if got := fnType.Out(i).String(); got != want {
						t.Errorf("%s result %d type = %q, want %q", exp.Name, i, got, want)
					}
				}
			default:
				t.Fatalf("%s resolved to unexpected symbol kind %q", exp.Name, sym.Kind)
			}
		})
	}
}

// TestNoChainNameLiteralsInProductionGo enforces the assembler refactor: no
// public chain name (canonical or alias) may appear in production Go source.
// Chain names live only in the XOR-encoded static archive.
func TestNoChainNameLiteralsInProductionGo(t *testing.T) {
	names := make([]string, 0, 112)
	for _, spec := range NewProvider().List() {
		names = append(names, spec.Name)
		names = append(names, spec.Aliases...)
	}
	if len(names) == 0 {
		t.Fatal("provider exposes no chain names")
	}

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read package dir: %v", err)
	}
	scanned := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		raw, err := os.ReadFile(entry.Name())
		if err != nil {
			t.Fatalf("read %s: %v", entry.Name(), err)
		}
		scanned++
		for _, name := range names {
			if bytes.Contains(raw, []byte(name)) {
				t.Errorf("%s contains public chain name %q; chain names must live only in static metadata", entry.Name(), name)
			}
		}
	}
	if scanned == 0 {
		t.Fatal("no production Go files were scanned")
	}
}

// TestMetadataPlanCoverage guarantees the metadata registry and plan archive
// stay in sync: every chain has one unique plan and every plan is referenced.
func TestMetadataPlanCoverage(t *testing.T) {
	metas := loadChainMetadata()
	plans := loadPlans()
	seen := make(map[string]string, len(metas))
	for _, meta := range metas {
		if meta.Plan == "" {
			t.Errorf("%s has no plan id", meta.Name)
			continue
		}
		if other, dup := seen[meta.Plan]; dup {
			t.Errorf("%s and %s share plan %s", other, meta.Name, meta.Plan)
		}
		seen[meta.Plan] = meta.Name
		if _, ok := plans[meta.Plan]; !ok {
			t.Errorf("%s references missing plan %s", meta.Name, meta.Plan)
		}
	}
	for id := range plans {
		if _, ok := seen[id]; !ok {
			t.Errorf("plan %s is not referenced by any chain", id)
		}
	}
}
