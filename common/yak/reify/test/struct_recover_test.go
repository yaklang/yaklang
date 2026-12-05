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

// TestRecoveredStackLocalsAndStringFields checks the fallback path for a
// stack aggregate whose address escapes to a callee, plus a char* member used
// by strlen. The recovered C must declare the frame slot as a local structure
// and spell the string field as char *.
func TestRecoveredStackLocalsAndStringFields(t *testing.T) {
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc is not installed")
	}
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "person.c")
	code := "#include <string.h>\n#include <stdio.h>\n" +
		"struct person { char *name; int age; };\n" +
		"static int describe(struct person *p) { return (int)strlen(p->name) + p->age; }\n" +
		"int main(void) { struct person p = {\"abcd\", 3}; printf(\"%d\\n\", describe(&p)); return 0; }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(directory, "person")
	if output, err := exec.Command(gcc, "-O0", "-fno-pie", "-no-pie", "-o", original, source).CombinedOutput(); err != nil {
		t.Fatalf("build original: %v\n%s", err, output)
	}
	result, err := reify.Lift(context.Background(), original, reify.WithMode(reify.ModeSource))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = result.Close() }()
	for _, want := range []string{"struct recovered_stack_", "recovered_stack_1.field_", "char *field_"} {
		if !strings.Contains(result.Source, want) {
			t.Errorf("recovered C does not use %q:\n%s", want, result.Source)
		}
	}
	recoveredSource := filepath.Join(directory, "recovered.c")
	if err := os.WriteFile(recoveredSource, []byte(result.Source), 0o644); err != nil {
		t.Fatal(err)
	}
	recovered := filepath.Join(directory, "recovered")
	if output, err := exec.Command(clang, "-O0", "-fno-pie", "-no-pie", "-o", recovered, recoveredSource).CombinedOutput(); err != nil {
		t.Fatalf("build recovered C: %v\n%s", err, output)
	}
	want := runProgram(t, original)
	got := runProgram(t, recovered)
	if want != got {
		t.Fatalf("behavior differs:\noriginal: %q\nrecovered: %q", want, got)
	}
}

// TestRecoveredNestedPointerTable covers a structure whose only member is a
// char ** table. The table itself is a second structure, and the frame pointer
// is read through the saved rbp slot, so the recovered C has to keep the two
// layouts apart and return the value of main.
func TestRecoveredNestedPointerTable(t *testing.T) {
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc is not installed")
	}
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "table.c")
	code := "#include <string.h>\n" +
		"struct bundle { char **names; };\n" +
		"static int first(struct bundle *b) { return (int)strlen(b->names[0]); }\n" +
		"int main(void) { char *names[2] = {\"ab\", \"cd\"}; struct bundle b = {names}; return first(&b); }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(directory, "table")
	if output, err := exec.Command(gcc, "-O0", "-fno-pie", "-no-pie", "-o", original, source).CombinedOutput(); err != nil {
		t.Fatalf("build original: %v\n%s", err, output)
	}
	result, err := reify.Lift(context.Background(), original, reify.WithMode(reify.ModeSource))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = result.Close() }()
	for _, want := range []string{"char **field_", "return (int)reify_main();"} {
		if !strings.Contains(result.Source, want) {
			t.Errorf("recovered C does not contain %q:\n%s", want, result.Source)
		}
	}
	recoveredSource := filepath.Join(directory, "recovered.c")
	if err := os.WriteFile(recoveredSource, []byte(result.Source), 0o644); err != nil {
		t.Fatal(err)
	}
	recovered := filepath.Join(directory, "recovered")
	if output, err := exec.Command(clang, "-O0", "-fno-pie", "-no-pie", "-o", recovered, recoveredSource).CombinedOutput(); err != nil {
		t.Fatalf("build recovered C: %v\n%s", err, output)
	}
	originalStatus, recoveredStatus := programStatus(t, original), programStatus(t, recovered)
	if originalStatus != recoveredStatus {
		t.Fatalf("exit status differs: original=%d recovered=%d", originalStatus, recoveredStatus)
	}
	if originalStatus != 2 {
		t.Fatalf("unexpected original exit status %d", originalStatus)
	}
}

// programStatus returns the exit status of a program and tolerates a non-zero
// exit, which runProgram rejects.
func programStatus(t *testing.T, path string) int {
	t.Helper()
	err := exec.Command(path).Run()
	if err == nil {
		return 0
	}
	exit, ok := err.(*exec.ExitError)
	if !ok {
		t.Fatalf("run %s: %v", path, err)
	}
	return exit.ExitCode()
}

// TestRecoveredX86StackArguments checks the 32-bit cdecl convention. The
// callee reads its argument at a positive frame offset, so the recovered
// signature must carry a parameter and the caller must pass the stack
// structure the same way.
func TestRecoveredX86StackArguments(t *testing.T) {
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc is not installed")
	}
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "pair32.c")
	code := "struct pair { int a; int b; };\n" +
		"static int sum(struct pair *p) { return p->a + p->b; }\n" +
		"int main(void) { struct pair p = {3, 4}; return sum(&p) == 7 ? 0 : 1; }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(directory, "pair32")
	build := exec.Command(gcc, "-m32", "-O0", "-fno-pie", "-no-pie", "-fno-stack-protector", "-o", original, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Skipf("gcc -m32 is unavailable: %v\n%s", err, output)
	}
	result, err := reify.Lift(context.Background(), original, reify.WithMode(reify.ModeSource))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = result.Close() }()
	for _, want := range []string{"struct recovered_", "p0->field_", "reify_sum((struct recovered_"} {
		if !strings.Contains(result.Source, want) {
			t.Errorf("recovered C does not contain %q:\n%s", want, result.Source)
		}
	}
	recoveredSource := filepath.Join(directory, "recovered.c")
	if err := os.WriteFile(recoveredSource, []byte(result.Source), 0o644); err != nil {
		t.Fatal(err)
	}
	recovered := filepath.Join(directory, "recovered")
	compile := exec.Command(clang, "-m32", "-O0", "-fno-pie", "-no-pie", "-o", recovered, recoveredSource)
	if output, err := compile.CombinedOutput(); err != nil {
		t.Fatalf("build recovered C: %v\n%s", err, output)
	}
	if want, got := programStatus(t, original), programStatus(t, recovered); want != got {
		t.Fatalf("exit status differs: original=%d recovered=%d", want, got)
	}
}
