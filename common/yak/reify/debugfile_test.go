package reify

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

func TestDebuglinkAndApplyDebugFile(t *testing.T) {
	target := "/bin/true"
	if _, err := os.Stat(target); err != nil {
		exe, exeErr := os.Executable()
		if exeErr != nil {
			t.Skipf("no ELF target: %v", exeErr)
		}
		target = exe
	}
	artifact, _, err := Inspect(context.Background(), target, WithSkipSymbols())
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	defer artifact.Close()
	info := InspectDebuglink(artifact, true)
	if info == nil {
		t.Fatal("InspectDebuglink returned nil")
	}
	_ = DiscoverDebugFile(artifact)
	if path, added, err := ApplyDebugFile(artifact, ""); err != nil || path != "" || added != 0 {
		t.Fatalf("empty ApplyDebugFile = (%q, %d, %v)", path, added, err)
	}
	gcc, gccErr := exec.LookPath("gcc")
	if gccErr != nil {
		t.Skipf("gcc unavailable for debug fixture: %v", gccErr)
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "debug_fixture.c")
	if err := os.WriteFile(src, []byte("int debug_fixture_symbol(int x) { return x + 1; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	obj := filepath.Join(dir, "debug_fixture.o")
	if out, err := exec.Command(gcc, "-g", "-c", "-o", obj, src).CombinedOutput(); err != nil {
		t.Fatalf("compile debug fixture: %v: %s", err, out)
	}
	path, added, err := ApplyDebugFile(artifact, obj)
	if err != nil {
		t.Fatalf("ApplyDebugFile: %v", err)
	}
	if path != obj || added == 0 {
		t.Fatalf("ApplyDebugFile = (%q, %d), want symbols added", path, added)
	}
	foundDebuglinkSource := false
	for _, item := range artifact.Image.Symbols {
		if item.Name == "debug_fixture_symbol" && item.Source == symbol.SourceDebuglink {
			foundDebuglinkSource = true
			break
		}
	}
	if !foundDebuglinkSource {
		t.Fatal("merged symbol is not marked SourceDebuglink")
	}
	if _, _, err := ApplyDebugFile(artifact, obj+".missing"); err == nil {
		t.Fatal("missing debug file did not return an error")
	}
	if _, _, err := ApplyDebugFile(nil, obj); err == nil {
		t.Fatal("nil artifact did not return an error")
	}
}
