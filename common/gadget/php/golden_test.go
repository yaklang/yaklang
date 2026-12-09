package php

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/yaklang/yaklang/common/gadget"
)

// TestGoldenPayloadHashes freezes all 56 chain outputs with fixed arguments.
// The golden map is generated before externalization and must keep matching
// after class names/templates are moved into XOR-gzip resources.
func TestGoldenPayloadHashes(t *testing.T) {
	codeChains := map[string]bool{
		"LaravelRCE5": true, "LaravelRCE6": true, "LaravelRCE18": true,
		"SymfonyRCE2": true, "SymfonyRCE3": true, "DoctrineRCE1": true,
	}
	cmdChains := map[string]bool{
		"LaravelRCE19": true, "SymfonyRCE1": true, "SymfonyRCE6": true, "MonologRCE4": true,
	}
	remoteChains := map[string]bool{"Magento2FD1": true, "Magento2FD2": true}

	p := NewProvider()
	got := map[string]string{}
	for _, spec := range p.List() {
		req := &gadget.Request{}
		switch {
		case spec.Name == "MonologFW1":
			req.RemotePath, req.Data, req.Timestamp = "/tmp/x", []byte("hello"), 1700000000
		case spec.Name == "SymfonyRCE14":
			req.Func, req.Param, req.Timestamp = "system", "id", 1700000000
		case spec.Name == "GuzzleINFO1":
		case codeChains[spec.Name]:
			req.Code = "system('id')"
		case cmdChains[spec.Name]:
			req.Cmd = "id"
		case remoteChains[spec.Name]:
			req.RemotePath = "/tmp/x"
		default:
			req.Func, req.Param = "system", "id"
		}
		data, err := p.Generate(spec.Name, req)
		if err != nil {
			t.Fatalf("%s: %v", spec.Name, err)
		}
		sum := sha256.Sum256(data)
		got[spec.Name] = hex.EncodeToString(sum[:])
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
	if len(got) != 56 || len(want) != 56 {
		t.Fatalf("golden chain count changed: got %d, want %d", len(got), len(want))
	}
	for key, wantHash := range want {
		if got[key] != wantHash {
			t.Errorf("%s output changed: got %s, want %s", key, got[key], wantHash)
		}
	}
}
