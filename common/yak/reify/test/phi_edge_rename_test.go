package test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify"
)

// A phi whose incoming value has no other reader writes the phi's variable
// directly. The rewrite removes a name and an edge copy, so the two ways it
// can go wrong are visible in the text: an edge copy that assigns a variable
// to itself, and a name that is used but never declared.
func TestPhiEdgeRenameKeepsNamesDeclared(t *testing.T) {
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc is not installed")
	}
	const source = `int classify(int x, int n) {
	int acc = 0;
	for (int i = 0; i < n; i++) {
		if (i % 2 == 0) {
			acc += x;
		} else {
			acc -= x;
		}
	}
	return acc;
}
int main(void) { return classify(3, 4); }`
	directory := t.TempDir()
	file := filepath.Join(directory, "loop.c")
	if err := os.WriteFile(file, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "loop")
	compile := exec.Command(gcc, "-O0", "-fno-pie", "-no-pie", "-fno-stack-protector", "-o", binary, file)
	if output, err := compile.CombinedOutput(); err != nil {
		t.Skipf("cannot build fixture: %v\n%s", err, output)
	}
	result, err := reify.Lift(context.Background(), binary, reify.WithMode(reify.ModeSource))
	if err != nil {
		t.Fatalf("lift failed: %v", err)
	}
	defer func() { _ = result.Close() }()

	assignment := regexp.MustCompile(`^\s*(v\d+) = ([^;]+);`)
	for _, line := range strings.Split(result.Source, "\n") {
		if match := assignment.FindStringSubmatch(line); match != nil && strings.TrimSpace(match[2]) == match[1] {
			t.Errorf("edge copy survived the rename: %q", strings.TrimSpace(line))
		}
	}
	clang, err := exec.LookPath("clang")
	if err != nil {
		return
	}
	lifted := filepath.Join(directory, "lifted.c")
	if err := os.WriteFile(lifted, []byte(result.Source), 0o644); err != nil {
		t.Fatal(err)
	}
	check := exec.Command(clang, "-fsyntax-only", lifted)
	output, _ := check.CombinedOutput()
	for _, line := range strings.Split(string(output), "\n") {
		if strings.Contains(line, "error:") {
			t.Errorf("lifted C does not compile: %s", line)
		}
	}
}
