package test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestX86RealModeStackArgs runs a 16-bit real-mode caller/callee pair under
// qemu-system-i386. The callee reads both cdecl arguments from the caller's
// stack and returns their sum. qemu-i386 is not available on every host, so
// the boot-sector path is the executable oracle for the 16-bit ABI.
func TestX86RealModeStackArgs(t *testing.T) {
	as, err := exec.LookPath("as")
	if err != nil {
		t.Skip("as is not installed")
	}
	ld, err := exec.LookPath("ld")
	if err != nil {
		t.Skip("ld is not installed")
	}
	qemu, err := exec.LookPath("qemu-system-i386")
	if err != nil {
		t.Skip("qemu-system-i386 is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "boot.S")
	code := `.code16
.global _start
_start:
    mov $0x3f8, %dx
    mov $'A', %al
    out %al, %dx
    push $2
    push $1
    call add
    add $4, %sp
    cmp $3, %ax
    jne fail
    mov $'K', %al
    out %al, %dx
    mov $0x10, %ax
    mov $0xf4, %dx
    out %ax, %dx
1:  hlt
    jmp 1b
fail:
    mov $'F', %al
    out %al, %dx
    mov $0x11, %ax
    mov $0xf4, %dx
    out %ax, %dx
    hlt
add:
    push %bp
    mov %sp, %bp
    mov 4(%bp), %ax
    add 6(%bp), %ax
    pop %bp
    ret
`
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	object := filepath.Join(directory, "boot.o")
	build := exec.Command(as, "--32", "-o", object, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Skipf("as failed: %v\n%s", err, output)
	}
	binary := filepath.Join(directory, "boot.bin")
	link := exec.Command(ld, "-m", "elf_i386", "-Ttext", "0x7c00", "--oformat", "binary", "-o", binary, object)
	if output, err := link.CombinedOutput(); err != nil {
		t.Skipf("ld failed: %v\n%s", err, output)
	}
	image := filepath.Join(directory, "boot.img")
	data := make([]byte, 512)
	payload, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	copy(data, payload)
	data[510], data[511] = 0x55, 0xaa
	if err := os.WriteFile(image, data, 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	run := exec.CommandContext(ctx, qemu,
		"-drive", "format=raw,file="+image,
		"-display", "none", "-serial", "stdio",
		"-device", "isa-debug-exit,iobase=0xf4,iosize=0x04")
	output, err := run.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("qemu timed out: %v\n%s", err, output)
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 33 {
		t.Fatalf("qemu exit = %v, output %q", err, output)
	}
	if !strings.Contains(string(output), "AK") {
		t.Fatalf("16-bit stack argument result missing: %q", output)
	}
}
