package test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify"
	ssapass "github.com/yaklang/yaklang/common/yak/reify/core/ssa2source/pass"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// TestSourceModeAppliesSSAPasses guards the lift order: selected SSA passes
// must run before the C renderer and must run in source mode too. Rendering
// first and returning early left --ssa-pass without any effect and silently
// ignored unknown pass names.
func TestSourceModeAppliesSSAPasses(t *testing.T) {
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "empty.c")
	if err := os.WriteFile(source, []byte("int main(void) { return 0; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "empty")
	compile := exec.Command(gcc, "-O0", "-fno-pie", "-no-pie", "-o", binary, source)
	if output, err := compile.CombinedOutput(); err != nil {
		t.Fatalf("build probe: %v\n%s", err, output)
	}

	const passName = "test-source-pass-order"
	ssapass.Register(ssapass.Pass{
		Name:        passName,
		Description: "test-only pass that reports it ran",
		Apply: func(*ssa.Program) error {
			return errors.New("source pass ran")
		},
	})

	_, err = reify.Lift(context.Background(), binary,
		reify.WithMode(reify.ModeSource), reify.WithSSAPasses(passName))
	if err == nil || !strings.Contains(err.Error(), "source pass ran") {
		t.Fatalf("source mode did not run the selected pass: err=%v", err)
	}

	_, err = reify.Lift(context.Background(), binary,
		reify.WithMode(reify.ModeSource), reify.WithSSAPasses("no-such-pass"))
	if err == nil || !strings.Contains(err.Error(), "unknown SSA pass") {
		t.Fatalf("source mode ignored an unknown pass: err=%v", err)
	}
}
