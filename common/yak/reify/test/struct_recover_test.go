package test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify"
)

// TestStructAndStackRecovery builds the linked-list example with debug
// information, renders it back to C, rebuilds that C and compares its output
// with the original binary. The example covers an embedded structure, a
// pointer field and a character array, so field access and named stack slots
// have to survive the round trip.
func TestStructAndStackRecovery(t *testing.T) {
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc is not installed")
	}
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is not installed")
	}
	source := filepath.Join("examples", "linked_list.c")
	if _, err := os.Stat(source); err != nil {
		t.Fatalf("example source: %v", err)
	}
	directory := t.TempDir()
	original := filepath.Join(directory, "linked_list")
	compile := exec.Command(gcc, "-O0", "-fno-pie", "-no-pie", "-fstack-protector-strong", "-g", "-o", original, source)
	if output, err := compile.CombinedOutput(); err != nil {
		t.Fatalf("build original: %v\n%s", err, output)
	}

	result, err := reify.Lift(context.Background(), original, reify.WithMode(reify.ModeSource))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = result.Close() }()
	if result.Source == "" {
		t.Fatal("no C source produced")
	}
	for _, want := range []string{
		"struct Point {",
		"struct Node {",
		"struct Node *next;",
		"struct Point point;",
		"char name[16];",
		"points[",
		"node->next",
		"node->point",
		"node->name",
		"head->next",
	} {
		if !strings.Contains(result.Source, want) {
			t.Errorf("recovered C does not contain %q", want)
		}
	}
	for _, local := range []string{"points", "total", "head", "node"} {
		if !strings.Contains(result.Source, local) {
			t.Errorf("recovered C has no local %q", local)
		}
	}

	recoveredSource := filepath.Join(directory, "recovered.c")
	if err := os.WriteFile(recoveredSource, []byte(result.Source), 0o644); err != nil {
		t.Fatal(err)
	}
	recovered := filepath.Join(directory, "recovered")
	compile = exec.Command(clang, "-O0", "-fno-pie", "-no-pie", "-o", recovered, recoveredSource)
	if output, err := compile.CombinedOutput(); err != nil {
		t.Fatalf("build recovered C: %v\n%s", err, output)
	}

	want := runProgram(t, original)
	got := runProgram(t, recovered)
	if want != got {
		t.Fatalf("behavior differs:\noriginal: %q\nrecovered: %q", want, got)
	}
}

// TestNoDebugInfoKeepsBehavior checks the fallback path. Without DWARF the
// renderer cannot name structures or locals, but the machine state still has to
// produce the same result.
func TestNoDebugInfoKeepsBehavior(t *testing.T) {
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc is not installed")
	}
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is not installed")
	}
	source := filepath.Join("examples", "linked_list.c")
	directory := t.TempDir()
	original := filepath.Join(directory, "linked_list")
	compile := exec.Command(gcc, "-O0", "-fno-pie", "-no-pie", "-fstack-protector-strong", "-o", original, source)
	if output, err := compile.CombinedOutput(); err != nil {
		t.Fatalf("build original: %v\n%s", err, output)
	}
	result, err := reify.Lift(context.Background(), original, reify.WithMode(reify.ModeSource))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = result.Close() }()
	for _, want := range []string{"struct recovered_", "->field_", "field_16"} {
		if !strings.Contains(result.Source, want) {
			t.Errorf("fallback output does not use the recovered layout: missing %q", want)
		}
	}
	if strings.Contains(result.Source, "struct Point") {
		t.Fatal("structure names appeared without debug information")
	}
	recoveredSource := filepath.Join(directory, "recovered.c")
	if err := os.WriteFile(recoveredSource, []byte(result.Source), 0o644); err != nil {
		t.Fatal(err)
	}
	recovered := filepath.Join(directory, "recovered")
	compile = exec.Command(clang, "-O0", "-fno-pie", "-no-pie", "-o", recovered, recoveredSource)
	if output, err := compile.CombinedOutput(); err != nil {
		t.Fatalf("build recovered C: %v\n%s", err, output)
	}
	if want, got := runProgram(t, original), runProgram(t, recovered); want != got {
		t.Fatalf("behavior differs:\noriginal: %q\nrecovered: %q", want, got)
	}
}

func runProgram(t *testing.T, path string) string {
	t.Helper()
	output, err := exec.Command(path).CombinedOutput()
	if err != nil {
		t.Fatalf("run %s: %v\n%s", path, err, output)
	}
	return string(output)
}
