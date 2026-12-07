package test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestQEMUI386UserMode runs a 32-bit Linux ELF under qemu-i386. The guest uses
// cdecl stack arguments on a real user-mode loader; qemu-system-i386 cannot
// provide the Linux syscall/ELF path. The binary is dynamically linked, which
// also checks that qemu-i386 finds the host's 32-bit ld.so and libc.
func TestQEMUI386UserMode(t *testing.T) {
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc is not installed")
	}
	qemu, err := exec.LookPath("qemu-i386")
	if err != nil {
		t.Skip("qemu-i386 is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "user32.c")
	code := "#include <stdio.h>\n" +
		"__attribute__((noinline)) int add(int a, int b) { return a + b; }\n" +
		"int main(void) { printf(\"%d\\n\", add(20, 22)); return add(20, 22) == 42 ? 0 : 1; }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "user32")
	build := exec.Command(gcc, "-m32", "-O0", "-fno-pie", "-no-pie", "-o", binary, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Skipf("gcc -m32 failed: %v\n%s", err, output)
	}
	output, err := exec.Command(qemu, binary).CombinedOutput()
	if err != nil {
		t.Fatalf("qemu-i386 failed: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), "42") {
		t.Fatalf("qemu-i386 output = %q, want 42", output)
	}
}
