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

// liftNativeSource lifts one function from a native binary and checks that the
// recovered C is accepted by clang. Go, Rust and C++ binaries carry language
// runtime types and macros that the fallback renderer has to keep out of the
// way, so the syntax check catches name and declaration regressions.
func liftNativeSource(t *testing.T, binary, function string) string {
	t.Helper()
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is not installed")
	}
	result, err := reify.Lift(context.Background(), binary,
		reify.WithMode(reify.ModeSource),
		reify.WithFunction(function),
	)
	if err != nil {
		t.Fatalf("lift %s: %v", function, err)
	}
	defer func() { _ = result.Close() }()
	if strings.TrimSpace(result.Source) == "" {
		t.Fatalf("lift %s produced no C source", function)
	}
	source := filepath.Join(t.TempDir(), "recovered.c")
	if err := os.WriteFile(source, []byte(result.Source), 0o644); err != nil {
		t.Fatal(err)
	}
	check := exec.Command(clang, "-fsyntax-only",
		"-Wno-int-conversion", "-Wno-incompatible-pointer-types", source)
	if output, err := check.CombinedOutput(); err != nil {
		t.Fatalf("clang rejects recovered C: %v\n%s", err, output)
	}
	return result.Source
}

// TestRecoveredGoMainCompiles covers a Go binary with a struct pointer and a
// blank field. Go DWARF uses keywords as member names and includes types that
// collide with the C library headers.
func TestRecoveredGoMainCompiles(t *testing.T) {
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("go is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "main.go")
	code := "package main\n" +
		"type Person struct { Name string; Age int; _ [4]byte; Next *Person }\n" +
		"func main() { p := Person{Name: \"ann\", Age: 30}; p.Next = &p; println(p.Name, p.Age) }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "goprog")
	build := exec.Command(goTool, "build", "-o", binary, source)
	build.Env = append(os.Environ(), "GO111MODULE=off")
	if output, err := build.CombinedOutput(); err != nil {
		t.Skipf("go build failed: %v\n%s", err, output)
	}
	recovered := liftNativeSource(t, binary, "main.main")
	if !strings.Contains(recovered, "struct ") {
		t.Errorf("recovered C has no structure declaration")
	}
}

// TestRecoveredRustMainCompiles covers a Rust binary with a borrowed struct
// pointer and a Vec, whose symbols and types differ from C.
func TestRecoveredRustMainCompiles(t *testing.T) {
	rustc, err := exec.LookPath("rustc")
	if err != nil {
		t.Skip("rustc is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "main.rs")
	code := "struct Person { name: String, age: i64 }\n" +
		"fn main() { let p = Person { name: String::from(\"ann\"), age: 30 }; let v = vec![p.age, 40]; println!(\"{} {}\", p.name, v[1]); }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "rsprog")
	build := exec.Command(rustc, "-C", "opt-level=0", "-o", binary, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Skipf("rustc failed: %v\n%s", err, output)
	}
	liftNativeSource(t, binary, "main")
}

// TestRecoveredCppMainCompiles covers a C++ binary whose standard library types
// share names with the recovered declarations.
func TestRecoveredCppMainCompiles(t *testing.T) {
	gxx, err := exec.LookPath("g++")
	if err != nil {
		t.Skip("g++ is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "main.cpp")
	code := "#include <cstdio>\n#include <string>\n#include <vector>\n" +
		"struct Person { std::string name; long age; };\n" +
		"int main() { std::vector<Person> people{{\"ann\", 30}, {\"bob\", 40}}; long total = 0; for (const auto &p : people) total += p.age; std::printf(\"%s %ld\\n\", people[0].name.c_str(), total); return 0; }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "cppprog")
	build := exec.Command(gxx, "-O0", "-o", binary, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Skipf("g++ failed: %v\n%s", err, output)
	}
	liftNativeSource(t, binary, "main")
}
