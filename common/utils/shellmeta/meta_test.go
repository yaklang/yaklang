package shellmeta

import (
	"encoding/json"
	"os"
	"testing"
)

func TestLoad(t *testing.T) {
	meta, err := Load()
	if err != nil {
		t.Fatalf("load embedded metadata: %v", err)
	}
	if meta.Toolset == "" || meta.Tool == "" {
		t.Fatalf("embedded metadata is missing tool identifiers: %+v", meta)
	}
	if meta.Description == "" || meta.ProgramDescription == "" || meta.ShellDescription == "" {
		t.Fatalf("embedded metadata is missing descriptions: %+v", meta)
	}
	if meta.I18nZh == "" || meta.I18nEn == "" {
		t.Fatalf("embedded metadata is missing i18n entries: %+v", meta)
	}
}

func TestProgramsAndShells(t *testing.T) {
	programs, err := Programs()
	if err != nil {
		t.Fatalf("load programs: %v", err)
	}
	if len(programs) < 60 {
		t.Fatalf("unexpectedly few programs (%d); templates asset may be incomplete", len(programs))
	}
	if !contains(programs, "Bash -i") {
		t.Fatalf("program list does not contain Bash -i: %v", programs)
	}
	seen := make(map[string]struct{}, len(programs))
	for _, program := range programs {
		if _, ok := seen[program]; ok {
			t.Fatalf("duplicate program %q", program)
		}
		seen[program] = struct{}{}
	}

	shells, err := Shells()
	if err != nil {
		t.Fatalf("load shells: %v", err)
	}
	if !contains(shells, "bash") {
		t.Fatalf("shell list does not contain bash: %v", shells)
	}
}

func TestEmbeddedMetaMatchesSource(t *testing.T) {
	raw, err := os.ReadFile("meta.json")
	if err != nil {
		t.Fatalf("read metadata source: %v", err)
	}
	var source Meta
	if err := json.Unmarshal(raw, &source); err != nil {
		t.Fatalf("parse metadata source: %v", err)
	}
	loaded, err := Load()
	if err != nil {
		t.Fatalf("load embedded metadata: %v", err)
	}
	if *loaded != source {
		t.Fatalf("embedded metadata is stale; run go generate ./common/utils/shellmeta\nembedded: %+v\nsource:   %+v", *loaded, source)
	}
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
