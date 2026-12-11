package pickle

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/yaklang/yaklang/common/gadget"
)

// pickleBaseline mirrors baseline/pickle.json. The file is immutable
// reference data generated from the original third-party import.
type pickleBaseline struct {
	Language     string             `json:"language"`
	SourceCommit string             `json:"source_commit"`
	Cases        []pickleCaseRecord `json:"cases"`
}

type pickleCaseRecord struct {
	Name   string         `json:"name"`
	Args   map[string]any `json:"args"`
	Size   int            `json:"size"`
	SHA256 string         `json:"sha256"`
}

// TestPicklePayloadBaseline regenerates every frozen pickle case through the
// data-driven provider and compares exact size and SHA256. It also fails when
// the baseline and provider disagree on the case set.
func TestPicklePayloadBaseline(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "baseline", "pickle.json"))
	if err != nil {
		t.Fatalf("read baseline: %v", err)
	}
	var baseline pickleBaseline
	if err := json.Unmarshal(raw, &baseline); err != nil {
		t.Fatalf("parse baseline: %v", err)
	}
	if baseline.Language != "pickle" {
		t.Fatalf("baseline language = %q, want pickle", baseline.Language)
	}
	if len(baseline.Cases) != 6 {
		t.Fatalf("baseline has %d cases, want 6", len(baseline.Cases))
	}

	p := NewProvider()
	seen := make(map[string]bool, len(baseline.Cases))
	casesByChain := make(map[string]int, len(baseline.Cases))
	for _, tc := range baseline.Cases {
		if seen[tc.Name] {
			t.Fatalf("duplicate baseline case %q", tc.Name)
		}
		seen[tc.Name] = true
		spec, ok := p.Get(tc.Name)
		if !ok {
			t.Fatalf("baseline case %q is not resolvable through the static registry", tc.Name)
		}
		casesByChain[spec.Name]++

		payload, err := p.Generate(tc.Name, baselineRequest(t, tc.Args))
		if err != nil {
			t.Fatalf("%s: Generate: %v", tc.Name, err)
		}
		if len(payload) != tc.Size {
			t.Errorf("%s: size = %d, want %d", tc.Name, len(payload), tc.Size)
		}
		sum := sha256.Sum256(payload)
		if got := hex.EncodeToString(sum[:]); got != tc.SHA256 {
			t.Errorf("%s: sha256 = %s, want %s", tc.Name, got, tc.SHA256)
		}
	}

	// Missing/extra case detection: every provider chain must be covered by
	// exactly one baseline case.
	specs := p.List()
	if len(specs) != len(baseline.Cases) {
		t.Fatalf("provider has %d chains, baseline has %d cases", len(specs), len(baseline.Cases))
	}
	for _, spec := range specs {
		if casesByChain[spec.Name] != 1 {
			t.Errorf("chain %q has %d baseline cases, want 1", spec.Name, casesByChain[spec.Name])
		}
	}
}

// baselineRequest maps the semantic baseline argument names onto a generic
// gadget.Request. This is test-only glue; production uses static bindings.
func baselineRequest(t *testing.T, args map[string]any) *gadget.Request {
	t.Helper()
	req := &gadget.Request{}
	for key, value := range args {
		switch key {
		case "cmd":
			req.Cmd = baselineString(t, key, value)
		case "code":
			req.Code = baselineString(t, key, value)
		case "module":
			req.Module = baselineString(t, key, value)
		case "attr":
			req.Attr = baselineString(t, key, value)
		case "args":
			req.Args = baselineStrings(t, key, value)
		default:
			t.Fatalf("unsupported baseline argument %q", key)
		}
	}

	return req
}

func baselineString(t *testing.T, key string, value any) string {
	t.Helper()
	s, ok := value.(string)
	if !ok {
		t.Fatalf("baseline argument %q = %T, want string", key, value)
	}

	return s
}

func baselineStrings(t *testing.T, key string, value any) []string {
	t.Helper()
	items, ok := value.([]any)
	if !ok {
		if direct, ok := value.([]string); ok {
			return append([]string(nil), direct...)
		}
		t.Fatalf("baseline argument %q = %T, want string list", key, value)
	}
	out := make([]string, len(items))
	for i, item := range items {
		s, ok := item.(string)
		if !ok {
			t.Fatalf("baseline argument %q[%d] = %T, want string", key, i, item)
		}
		out[i] = s
	}

	return out
}
