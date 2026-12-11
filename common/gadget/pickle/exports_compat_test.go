package pickle

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// baselineExportRecord mirrors the subset of baseline/exports.json used by
// the compatibility check.
type baselineExportRecord struct {
	Name       string   `json:"name"`
	Kind       string   `json:"kind"`
	Params     []string `json:"params"`
	ParamNames []string `json:"param_names"`
	Results    []string `json:"results"`
}

type baselineExports struct {
	Languages map[string][]baselineExportRecord `json:"languages"`
}

// exportedPickleSymbols are the generic builders that must stay available as
// Go symbols. The five original Create* presets are intentionally absent:
// they resolve through static metadata and GeneratePreset instead.
var exportedPickleSymbols = map[string]any{
	"BinBytes":        BinBytes,
	"BinUnicode":      BinUnicode,
	"Bool":            Bool,
	"Build":           Build,
	"Call":            Call,
	"DictOf":          DictOf,
	"Disassemble":     Disassemble,
	"Dump":            Dump,
	"Global":          Global,
	"Int":             Int,
	"ListOf":          ListOf,
	"Method":          Method,
	"None":            None,
	"ShortBinBytes":   ShortBinBytes,
	"ShortBinUnicode": ShortBinUnicode,
	"Str":             Str,
	"TupleOf":         TupleOf,
}

// TestPickleExportedSurfaceIsResolvable checks every exported symbol recorded
// in the baseline is still reachable, either as a Go symbol with the same
// argument/result count, or through the static metadata registry with the
// original parameter names. This is the compatibility guard for dropping the
// concrete Create* functions.
func TestPickleExportedSurfaceIsResolvable(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "baseline", "exports.json"))
	if err != nil {
		t.Fatalf("read exports baseline: %v", err)
	}
	var exports baselineExports
	if err := json.Unmarshal(raw, &exports); err != nil {
		t.Fatalf("parse exports baseline: %v", err)
	}
	records := exports.Languages["pickle"]
	if len(records) == 0 {
		t.Fatal("exports baseline contains no pickle records")
	}

	p := NewProvider()
	for _, record := range records {
		t.Run(record.Name, func(t *testing.T) {
			if symbol, ok := exportedPickleSymbols[record.Name]; ok {
				typ := reflect.TypeOf(symbol)
				if typ.Kind() != reflect.Func {
					t.Fatalf("%s is %T, want func", record.Name, symbol)
				}
				if typ.NumIn() != len(record.Params) {
					t.Errorf("%s has %d parameters, baseline records %d", record.Name, typ.NumIn(), len(record.Params))
				}
				if typ.NumOut() != len(record.Results) {
					t.Errorf("%s has %d results, baseline records %d", record.Name, typ.NumOut(), len(record.Results))
				}

				return
			}

			spec, ok := p.Get(record.Name)
			if !ok {
				t.Fatalf("%s is neither a Go symbol nor resolvable through static metadata", record.Name)
			}
			if len(record.ParamNames) == 0 {
				return
			}
			got := make([]string, len(spec.Params))
			for i, param := range spec.Params {
				got[i] = param.Name
			}
			if len(got) != len(record.ParamNames) {
				t.Fatalf("%s metadata has %d parameters %v, baseline records %v", record.Name, len(got), got, record.ParamNames)
			}
			for i := range got {
				if got[i] != record.ParamNames[i] {
					t.Errorf("%s parameter %d = %q, baseline records %q", record.Name, i, got[i], record.ParamNames[i])
				}
			}
		})
	}
}
