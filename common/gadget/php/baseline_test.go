package php

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"testing"

	"github.com/yaklang/yaklang/common/gadget"
)

// baselineCase is one frozen case from common/gadget/baseline/php.json.
type baselineCase struct {
	Name string         `json:"name"`
	Args map[string]any `json:"args"`
	Size int            `json:"size"`
	SHA  string         `json:"sha256"`
}

type baselineFile struct {
	Language string         `json:"language"`
	Cases    []baselineCase `json:"cases"`
}

func loadPHPBaseline(t *testing.T) baselineFile {
	t.Helper()
	path := filepath.Join("..", "baseline", "php.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read baseline %s: %v", path, err)
	}
	var file baselineFile
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&file); err != nil {
		t.Fatalf("parse baseline %s: %v", path, err)
	}
	if file.Language != "php" {
		t.Fatalf("baseline language = %q, want php", file.Language)
	}
	return file
}

func baselineRequest(t *testing.T, name string, args map[string]any) *gadget.Request {
	t.Helper()
	req := &gadget.Request{}
	for key, raw := range args {
		switch key {
		case "function":
			req.Func = baselineString(t, name, key, raw)
		case "parameter":
			req.Param = baselineString(t, name, key, raw)
		case "command":
			req.Cmd = baselineString(t, name, key, raw)
		case "code":
			req.Code = baselineString(t, name, key, raw)
		case "remote_path":
			req.RemotePath = baselineString(t, name, key, raw)
		case "data":
			req.Data = []byte(baselineString(t, name, key, raw))
		case "timestamp":
			req.Timestamp = baselineInt64(t, name, key, raw)
		default:
			t.Fatalf("%s: unsupported baseline argument %q", name, key)
		}
	}
	return req
}

func baselineString(t *testing.T, name, key string, raw any) string {
	t.Helper()
	switch v := raw.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	default:
		t.Fatalf("%s: argument %q has unsupported type %T", name, key, raw)
		return ""
	}
}

func baselineInt64(t *testing.T, name, key string, raw any) int64 {
	t.Helper()
	switch v := raw.(type) {
	case json.Number:
		n, err := strconv.ParseInt(v.String(), 10, 64)
		if err != nil {
			t.Fatalf("%s: argument %q is not an int64: %v", name, key, err)
		}
		return n
	case float64:
		return int64(v)
	default:
		t.Fatalf("%s: argument %q has unsupported type %T", name, key, raw)
		return 0
	}
}

// TestBaselinePayloadHashes checks every frozen baseline case against the
// generic assembler. It also fails on missing or extra chain names so the
// baseline cannot silently drift.
func TestBaselinePayloadHashes(t *testing.T) {
	baseline := loadPHPBaseline(t)
	p := NewProvider()

	providerNames := make([]string, 0, len(p.List()))
	providerSet := make(map[string]bool, len(p.List()))
	for _, spec := range p.List() {
		providerNames = append(providerNames, spec.Name)
		providerSet[spec.Name] = true
	}
	baselineSet := make(map[string]bool, len(baseline.Cases))
	for _, tc := range baseline.Cases {
		if baselineSet[tc.Name] {
			t.Fatalf("baseline contains duplicate case %q", tc.Name)
		}
		baselineSet[tc.Name] = true
	}
	if len(baseline.Cases) != 56 {
		t.Fatalf("baseline has %d cases, want 56", len(baseline.Cases))
	}
	var missing, extra []string
	for name := range baselineSet {
		if !providerSet[name] {
			missing = append(missing, name)
		}
	}
	for name := range providerSet {
		if !baselineSet[name] {
			extra = append(extra, name)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(missing) > 0 {
		t.Errorf("baseline cases missing from provider: %v", missing)
	}
	if len(extra) > 0 {
		t.Errorf("provider exposes chains missing from baseline: %v", extra)
	}
	if len(providerNames) != len(baseline.Cases) {
		t.Errorf("provider exposes %d chains, baseline has %d", len(providerNames), len(baseline.Cases))
	}

	for _, tc := range baseline.Cases {
		tc := tc
		t.Run(tc.Name, func(t *testing.T) {
			req := baselineRequest(t, tc.Name, tc.Args)
			data, err := p.Generate(tc.Name, req)
			if err != nil {
				t.Fatalf("Generate(%s): %v", tc.Name, err)
			}
			if len(data) != tc.Size {
				t.Fatalf("Generate(%s) size = %d, want %d", tc.Name, len(data), tc.Size)
			}
			sum := sha256.Sum256(data)
			got := hex.EncodeToString(sum[:])
			if got != tc.SHA {
				t.Fatalf("Generate(%s) sha256 = %s, want %s\npayload: %q", tc.Name, got, tc.SHA, data)
			}
			if err := validatePHP(data); err != nil {
				t.Fatalf("Generate(%s) invalid serialization: %v", tc.Name, err)
			}
		})
	}
}
