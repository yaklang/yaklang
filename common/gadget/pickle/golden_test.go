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

// TestGoldenPayloadHashes freezes every Provider entry so the
// module/attr externalization cannot change bytes on the wire.
func TestGoldenPayloadHashes(t *testing.T) {
	cases := map[string]*gadget.Request{
		"CreateOSSystem":        {Cmd: "id"},
		"CreateNTSystem":        {Cmd: "id"},
		"CreateExec":            {Code: "import os;os.system('id')"},
		"CreateEval":            {Code: "__import__('os').system('id')"},
		"CreateSubprocessPopen": {Args: []string{"id", "-a"}},
		"custom":                {Module: "os", Attr: "system", Args: []string{"a,b", " c ", ""}},
	}

	p := NewProvider()
	got := map[string]string{}
	for name, req := range cases {
		data, err := p.Generate(name, req)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		sum := sha256.Sum256(data)
		got[name] = hex.EncodeToString(sum[:])
	}

	path := filepath.Join("testdata", "golden_sha256.json")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		raw, err := json.MarshalIndent(got, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(raw, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden file: %v", err)
	}
	want := map[string]string{}
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatalf("parse golden file: %v", err)
	}
	if len(got) != len(want) {
		t.Fatalf("golden case count changed: got %d, want %d", len(got), len(want))
	}
	for key, wantHash := range want {
		if got[key] != wantHash {
			t.Errorf("%s output changed: got %s, want %s", key, got[key], wantHash)
		}
	}
}
