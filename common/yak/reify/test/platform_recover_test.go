package test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify"
)

// crossTarget is one entry of the recovery matrix. Every target compiles the
// same example into a relocatable object, so the test exercises the DWARF
// attachment of each container format: ELF, COFF and Mach-O.
type crossTarget struct {
	name      string
	triple    string
	pointer   int
	little    bool
	container string
}

var crossTargets = []crossTarget{
	{"x86_64-linux-gnu", "x86_64-linux-gnu", 8, true, "ELF"},
	{"i386-linux-gnu", "i386-linux-gnu", 4, true, "ELF"},
	{"aarch64-linux-gnu", "aarch64-linux-gnu", 8, true, "ELF"},
	{"armv7-linux-gnueabihf", "armv7-linux-gnueabihf", 4, true, "ELF"},
	{"riscv64-linux-gnu", "riscv64-linux-gnu", 8, true, "ELF"},
	{"mips-linux-gnu", "mips-linux-gnu", 4, false, "ELF"},
	{"mipsel-linux-gnu", "mipsel-linux-gnu", 4, true, "ELF"},
	{"powerpc64-linux-gnu", "powerpc64-linux-gnu", 8, false, "ELF"},
	{"powerpc64le-linux-gnu", "powerpc64le-linux-gnu", 8, true, "ELF"},
	{"s390x-linux-gnu", "s390x-linux-gnu", 8, false, "ELF"},
	{"loongarch64-linux-gnu", "loongarch64-linux-gnu", 8, true, "ELF"},
	{"x86_64-w64-windows-gnu", "x86_64-w64-windows-gnu", 8, true, "PE"},
	{"aarch64-w64-windows-gnu", "aarch64-w64-windows-gnu", 8, true, "PE"},
	{"x86_64-apple-macos11", "x86_64-apple-macos11", 8, true, "Mach-O"},
	{"arm64-apple-macos11", "arm64-apple-macos11", 8, true, "Mach-O"},
}

// TestCrossPlatformStructRecovery lifts the linked-list example for every
// supported container and architecture combination. The emitted C must carry
// the recovered structure definitions and field access, and clang must accept
// it for the same target.
func TestCrossPlatformStructRecovery(t *testing.T) {
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is not installed")
	}
	shim, err := filepath.Abs(filepath.Join("testdata", "cross", "shim"))
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	for _, target := range crossTargets {
		target := target
		t.Run(target.name, func(t *testing.T) {
			object := buildTarget(t, clang, directory, shim, target)
			result, err := reify.Lift(context.Background(), object, reify.WithMode(reify.ModeSource))
			if err != nil {
				t.Fatalf("lift %s: %v", target.name, err)
			}
			defer func() { _ = result.Close() }()
			source := result.Source
			for _, want := range []string{
				"struct Point {",
				"struct Node {",
				"struct Node *next;",
				"struct Point point;",
				"char name[16];",
				"node->next",
				"points[",
			} {
				if !strings.Contains(source, want) {
					t.Errorf("%s: recovered C lacks %q", target.name, want)
				}
			}
			fields := []string{".x", "->x", ".y", "->y"}
			named := false
			for _, field := range fields {
				if strings.Contains(source, field) {
					named = true
					break
				}
			}
			if !named {
				t.Errorf("%s: recovered C lacks a named Point field access", target.name)
			}
			recovered := filepath.Join(directory, target.name+".c")
			if err := os.WriteFile(recovered, []byte(source), 0o644); err != nil {
				t.Fatal(err)
			}
			check := exec.Command(clang,
				"-target", target.triple,
				"-fsyntax-only", "-ffreestanding",
				"-Werror=int-conversion", "-Wno-incompatible-pointer-types",
				"-I", shim, recovered)
			if output, err := check.CombinedOutput(); err != nil {
				t.Fatalf("syntax check %s: %v\n%s", target.name, err, output)
			}
		})
	}
}

// TestCrossPlatformStructLayout checks the recovered declarations preserve the
// member offsets and the aggregate size of the original translation unit. A
// wrong pointer width or a wrong member type changes the printed layout.
func TestCrossPlatformStructLayout(t *testing.T) {
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is not installed")
	}
	shim, err := filepath.Abs(filepath.Join("testdata", "cross", "shim"))
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	for _, target := range crossTargets {
		if target.container == "Mach-O" {
			// clang refuses -fdump-record-layouts for a Mach-O object on a
			// Linux host when the target needs the Apple SDK for anything
			// beyond the recovered file; the syntax check above still covers
			// the declaration syntax.
			continue
		}
		target := target
		t.Run(target.name, func(t *testing.T) {
			object := buildTarget(t, clang, directory, shim, target)
			result, err := reify.Lift(context.Background(), object, reify.WithMode(reify.ModeSource))
			if err != nil {
				t.Fatalf("lift %s: %v", target.name, err)
			}
			defer func() { _ = result.Close() }()
			recovered := filepath.Join(directory, target.name+".c")
			if err := os.WriteFile(recovered, []byte(result.Source), 0o644); err != nil {
				t.Fatal(err)
			}
			dump := exec.Command(clang,
				"-target", target.triple, "-c", "-o", filepath.Join(directory, target.name+".layout.o"),
				"-ffreestanding",
				"-Wno-int-conversion", "-Wno-incompatible-pointer-types",
				"-I", shim, "-Xclang", "-fdump-record-layouts", recovered)
			output, err := dump.CombinedOutput()
			if err != nil {
				t.Fatalf("layout dump %s: %v\n%s", target.name, err, output)
			}
			node := recordLayout(string(output), "struct Node")
			if node == "" {
				t.Fatalf("%s: no struct Node layout in:\n%s", target.name, output)
			}
			nameOffset := target.pointer + 8
			size := alignTo(nameOffset+16, target.pointer)
			assertLayoutLine(t, target.name, node, 0, `struct Node \* ?next`)
			assertLayoutLine(t, target.name, node, target.pointer, `struct Point point`)
			assertLayoutLine(t, target.name, node, nameOffset, `char\[16\] name`)
			if want := fmt.Sprintf("[sizeof=%d, align=%d]", size, target.pointer); !strings.Contains(node, want) {
				t.Errorf("%s: struct Node layout lacks %s:\n%s", target.name, want, node)
			}
		})
	}
}

// buildTarget produces one example image. A linked ELF or PE image keeps the
// debug sections and the original addresses. The Mach-O linker on this host
// drops DWARF, so a Mach-O target stays a relocatable object.
func buildTarget(t *testing.T, clang, directory, shim string, target crossTarget) string {
	t.Helper()
	source := filepath.Join("examples", "linked_list.c")
	if target.container == "Mach-O" {
		object := filepath.Join(directory, target.name+".o")
		compile := exec.Command(clang,
			"-target", target.triple,
			"-O0", "-g", "-gdwarf-4",
			"-fno-omit-frame-pointer", "-fno-stack-protector", "-ffreestanding",
			"-I", shim, "-c", "-o", object, source)
		if output, err := compile.CombinedOutput(); err != nil {
			t.Skipf("clang cannot build %s on this host: %v\n%s", target.name, err, output)
		}
		return object
	}
	name := target.name
	if target.container == "PE" {
		name += ".exe"
	}
	binary := filepath.Join(directory, name)
	arguments := []string{
		"-target", target.triple,
		"-O0", "-g", "-gdwarf-4",
		"-fno-omit-frame-pointer", "-fno-stack-protector", "-ffreestanding",
		"-nostdlib", "-fuse-ld=lld",
	}
	switch target.container {
	case "PE":
		arguments = append(arguments, "-Wl,-e,main", "-Wl,--subsystem,console", "-Wl,--export-all-symbols")
	default:
		arguments = append(arguments, "-fno-pic", "-no-pie", "-Wl,-e,main")
	}
	arguments = append(arguments,
		"-I", shim,
		"-o", binary,
		source,
		filepath.Join("testdata", "cross", "runtime.c"))
	if output, err := exec.Command(clang, arguments...).CombinedOutput(); err != nil {
		t.Skipf("clang cannot build %s on this host: %v\n%s", target.name, err, output)
	}
	return binary
}

// TestCOFFObjectDebugInfo checks that a COFF object carries its DWARF sections
// through the same recovery path. Windows COFF stores long section names in the
// string table, so the loader has to resolve them before it can read DWARF.
func TestCOFFObjectDebugInfo(t *testing.T) {
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is not installed")
	}
	shim, err := filepath.Abs(filepath.Join("testdata", "cross", "shim"))
	if err != nil {
		t.Fatal(err)
	}
	object := filepath.Join(t.TempDir(), "linked_list.o")
	compile := exec.Command(clang,
		"-target", "x86_64-w64-windows-gnu",
		"-O0", "-g", "-gdwarf-4",
		"-fno-omit-frame-pointer", "-fno-stack-protector", "-ffreestanding",
		"-I", shim, "-c", "-o", object,
		filepath.Join("examples", "linked_list.c"))
	if output, err := compile.CombinedOutput(); err != nil {
		t.Skipf("clang cannot build a COFF object on this host: %v\n%s", err, output)
	}
	result, err := reify.Lift(context.Background(), object, reify.WithMode(reify.ModeSource))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = result.Close() }()
	for _, want := range []string{"struct Point {", "struct Node {", "struct Node *next;"} {
		if !strings.Contains(result.Source, want) {
			t.Errorf("COFF recovered C lacks %q", want)
		}
	}
}

// recordLayout returns the layout block clang prints for the named record.
func recordLayout(output, name string) string {
	lines := strings.Split(output, "\n")
	start := -1
	for index, line := range lines {
		if strings.Contains(line, "| "+name) && strings.Contains(line, "| ") {
			if fields := strings.SplitN(line, "|", 2); len(fields) == 2 && strings.TrimSpace(fields[1]) == name {
				start = index
				break
			}
		}
	}
	if start < 0 {
		return ""
	}
	end := start + 1
	for end < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[end]), "| [sizeof=") {
		end++
	}
	return strings.Join(lines[start:end+1], "\n")
}

// assertLayoutLine checks that the block prints offset for a member pattern.
func assertLayoutLine(t *testing.T, target string, block string, offset int, pattern string) {
	t.Helper()
	expression := regexp.MustCompile(fmt.Sprintf(`(?m)^\s*%d \|\s+%s\s*$`, offset, pattern))
	if !expression.MatchString(block) {
		t.Errorf("%s: struct layout lacks offset %d for %s:\n%s", target, offset, pattern, block)
	}
}

func alignTo(value, alignment int) int {
	return (value + alignment - 1) / alignment * alignment
}
