package main

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/project"
)

func TestCLIProjectStoreUsesFunctionCache(t *testing.T) {
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	store := t.TempDir()
	code, out, errOut := runCLI("inspect", "--store", store, "--json", path)
	if code != 0 || errOut != "" {
		t.Fatalf("inspect --store: %d %s", code, errOut)
	}
	var overview project.UnitPage
	if err := json.Unmarshal([]byte(out), &overview); err != nil {
		t.Fatal(err)
	}
	if len(overview.Units) == 0 {
		t.Fatal("inspect --store returned no functions")
	}
	var ref string
	for _, unit := range overview.Units {
		if unit.Size > 0 {
			ref = unit.UnitID
			break
		}
	}
	if ref == "" {
		t.Fatal("no bounded function in overview")
	}

	code, out, errOut = runCLI("lift", "--store", store, "--func", ref, "--mode", "asm", "--json", path)
	if code != 0 || errOut != "" {
		t.Fatalf("lift --store: %d %s", code, errOut)
	}
	var first project.LiftResult
	if err := json.Unmarshal([]byte(out), &first); err != nil {
		t.Fatal(err)
	}
	if first.UnitID != ref || first.CacheHit {
		t.Fatalf("first lift: %+v", first)
	}
	code, out, errOut = runCLI("lift", "--store", store, "--func", ref, "--mode", "asm", "--json", path)
	if code != 0 || errOut != "" {
		t.Fatalf("cached lift --store: %d %s", code, errOut)
	}
	var second project.LiftResult
	if err := json.Unmarshal([]byte(out), &second); err != nil {
		t.Fatal(err)
	}
	if !second.CacheHit {
		t.Fatalf("second lift did not hit cache: %+v", second)
	}
}
