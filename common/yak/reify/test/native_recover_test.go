package test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core/structrecover"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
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

// TestCrossArchStackLayouts builds the same stack aggregate for every target
// whose cross assembler and linker are installed, then checks that recovery
// sees two four-byte fields. The frame-pointer prologue differs per target, so
// this exercises the ABI facts and the frame offset resolution together.
func TestCrossArchStackLayouts(t *testing.T) {
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is not installed")
	}
	if _, err := exec.LookPath("ld.lld"); err != nil {
		t.Skip("ld.lld is not installed")
	}
	targets := []struct {
		triple string
		bits   int64
	}{
		{"x86_64-linux-gnu", 8}, {"aarch64-linux-gnu", 8}, {"riscv64-linux-gnu", 8},
		{"armv7-linux-gnueabihf", 4}, {"mips-linux-gnu", 4}, {"mipsel-linux-gnu", 4},
		{"powerpc64-linux-gnu", 8}, {"powerpc64le-linux-gnu", 8}, {"s390x-linux-gnu", 8},
		{"loongarch64-linux-gnu", 8},
	}
	const code = "struct pair { int first; int second; };\n" +
		"__attribute__((noinline)) int consume(struct pair *p) { return p->first + p->second; }\n" +
		"int main(void) { struct pair p = {1, 2}; return consume(&p) == 3 ? 0 : 1; }\n"
	for _, target := range targets {
		t.Run(target.triple, func(t *testing.T) {
			directory := t.TempDir()
			source := filepath.Join(directory, "pair.c")
			if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
				t.Fatal(err)
			}
			binary := filepath.Join(directory, "pair")
			build := exec.Command(clang, "--target="+target.triple, "-O0",
				"-fno-omit-frame-pointer", "-fno-pie", "-fno-stack-protector",
				"-nostdlib", "-static", "-fuse-ld=lld", "-Wl,-e,main",
				"-o", binary, source)
			if output, err := build.CombinedOutput(); err != nil {
				t.Skipf("cross build failed: %v\n%s", err, output)
			}
			result, err := reify.Lift(context.Background(), binary, reify.WithMode(reify.ModeAll))
			if err != nil {
				t.Fatalf("lift: %v", err)
			}
			defer func() { _ = result.Close() }()
			if result.Program == nil {
				t.Fatal("lift produced no SSA program")
			}
			if strings.TrimSpace(result.Source) == "" {
				t.Fatal("lift produced no C source")
			}
			cSource := filepath.Join(directory, "recovered.c")
			if err := os.WriteFile(cSource, []byte(result.Source), 0o644); err != nil {
				t.Fatal(err)
			}
			check := exec.Command(clang, "-fsyntax-only", "-Wno-int-conversion",
				"-Wno-incompatible-pointer-types", cSource)
			if output, err := check.CombinedOutput(); err != nil {
				t.Fatalf("clang rejects recovered C: %v\n%s", err, output)
			}
			recovered, err := structrecover.RecoverDetailed(result.Program,
				structrecover.WithPointerSize(target.bits))
			if err != nil {
				t.Fatal(err)
			}
			for _, candidate := range recovered.Structs {
				if len(candidate.Fields) < 2 {
					continue
				}
				first, second := candidate.Fields[0], candidate.Fields[1]
				if first.Offset == 0 && first.Size == 4 && second.Offset == 4 && second.Size == 4 {
					return
				}
			}
			t.Fatalf("no pair layout in %+v", recovered.Structs)
		})
	}
}

// TestMIPSFrameCalleeStruct checks a MIPS o32 callee that receives the
// caller's stack aggregate. MIPS keeps locals at positive frame offsets, so
// the pair must stay a two-field 8-byte layout instead of collapsing into the
// frame view with only the outgoing argument pointer at offset 20.
func TestMIPSFrameCalleeStruct(t *testing.T) {
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is not installed")
	}
	if _, err := exec.LookPath("ld.lld"); err != nil {
		t.Skip("ld.lld is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "pair.c")
	code := "struct pair { int first; int second; };\n" +
		"__attribute__((noinline)) int consume(struct pair *p) { p->first = 1; p->second = 2; return p->first + p->second; }\n" +
		"int main(void) { struct pair p; return consume(&p) == 3 ? 0 : 1; }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "pair")
	build := exec.Command(clang, "--target=mips-linux-gnu", "-O0",
		"-fno-omit-frame-pointer", "-fno-pie", "-fno-stack-protector",
		"-nostdlib", "-static", "-fuse-ld=lld", "-Wl,-e,main",
		"-o", binary, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Skipf("mips cross build failed: %v\n%s", err, output)
	}
	result, err := reify.Lift(context.Background(), binary,
		reify.WithMode(reify.ModeAll), reify.WithFunction("main"), reify.WithCallees(true))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = result.Close() }()
	recovered, err := structrecover.RecoverDetailed(result.Program, structrecover.WithPointerSize(4))
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range recovered.Structs {
		if len(candidate.Fields) == 1 && candidate.Fields[0].Offset == 20 {
			t.Fatalf("outgoing argument slot leaked as a struct: %+v", recovered.Structs)
		}
		if len(candidate.Fields) == 2 &&
			candidate.Fields[0].Offset == 0 && candidate.Fields[0].Size == 4 &&
			candidate.Fields[1].Offset == 4 && candidate.Fields[1].Size == 4 {
			return
		}
	}
	t.Fatalf("MIPS pair layout missing: %+v", recovered.Structs)
}

// TestCrossProcedureHeapPointer checks the two common ways a pointer crosses a
// call boundary: a return value and an out-parameter. The callee bodies are
// appended by the focused call expansion; no full call graph is available.
func TestCrossProcedureHeapPointer(t *testing.T) {
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "cross.c")
	code := "struct pair { int first; int second; };\n" +
		"__attribute__((noinline)) struct pair *make(void) { struct pair *p = __builtin_malloc(sizeof *p); p->first = 1; p->second = 2; return p; }\n" +
		"__attribute__((noinline)) void get(struct pair **out) { struct pair *p = __builtin_malloc(sizeof *p); p->first = 3; p->second = 4; *out = p; }\n" +
		"int main(void) { struct pair *p = make(); int x = p->first; struct pair *q; get(&q); return x + q->second; }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "cross")
	build := exec.Command(gcc, "-O0", "-fno-pie", "-no-pie", "-fno-inline", "-o", binary, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Skipf("gcc failed: %v\n%s", err, output)
	}
	result, err := reify.Lift(context.Background(), binary,
		reify.WithMode(reify.ModeAll),
		reify.WithFunction("main"),
		reify.WithCallees(true),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = result.Close() }()
	if result.Program == nil {
		t.Fatal("lift produced no SSA program")
	}
	recovered, err := structrecover.RecoverDetailed(result.Program, structrecover.WithPointerSize(8))
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range recovered.Structs {
		if len(candidate.Fields) == 2 &&
			candidate.Fields[0].Offset == 0 && candidate.Fields[0].Size == 4 &&
			candidate.Fields[1].Offset == 4 && candidate.Fields[1].Size == 4 {
			return
		}
	}
	t.Fatalf("cross-procedure pair layout missing: %+v", recovered.Structs)
}

// TestMultiLevelHeapPointer checks a pointer returned through two callees.
// The focused expansion follows direct calls of a callee, not only the root
// function, so the intermediate helper does not hide the heap layout.
func TestMultiLevelHeapPointer(t *testing.T) {
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "levels.c")
	code := "struct pair { int first; int second; };\n" +
		"__attribute__((noinline)) struct pair *base(void) { struct pair *p = __builtin_malloc(sizeof *p); p->first = 5; p->second = 6; return p; }\n" +
		"__attribute__((noinline)) struct pair *middle(void) { return base(); }\n" +
		"int main(void) { struct pair *p = middle(); return p->first + p->second; }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "levels")
	build := exec.Command(gcc, "-O0", "-fno-pie", "-no-pie", "-fno-inline", "-o", binary, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Skipf("gcc failed: %v\n%s", err, output)
	}
	result, err := reify.Lift(context.Background(), binary,
		reify.WithMode(reify.ModeAll),
		reify.WithFunction("main"),
		reify.WithCallees(true),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = result.Close() }()
	recovered, err := structrecover.RecoverDetailed(result.Program, structrecover.WithPointerSize(8))
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range recovered.Structs {
		if len(candidate.Fields) == 2 &&
			candidate.Fields[0].Offset == 0 && candidate.Fields[0].Size == 4 &&
			candidate.Fields[1].Offset == 4 && candidate.Fields[1].Size == 4 {
			return
		}
	}
	t.Fatalf("multi-level pair layout missing: %+v", recovered.Structs)
}

// TestStaticGlobalStructRecovery checks a factory that returns a pointer to a
// static global. The callee writes through absolute addresses, so recovery
// needs symbol-based address folding rather than heap call ids.
func TestStaticGlobalStructRecovery(t *testing.T) {
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "global.c")
	code := "struct pair { int first; int second; };\n" +
		"static struct pair global_pair;\n" +
		"__attribute__((noinline)) struct pair *make(void) { global_pair.first = 1; global_pair.second = 2; return &global_pair; }\n" +
		"int main(void) { struct pair *p = make(); return p->first + p->second; }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "global")
	build := exec.Command(gcc, "-O0", "-fno-pie", "-no-pie", "-fno-inline", "-o", binary, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Skipf("gcc failed: %v\n%s", err, output)
	}
	result, err := reify.Lift(context.Background(), binary,
		reify.WithMode(reify.ModeAll),
		reify.WithFunction("main"),
		reify.WithCallees(true),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = result.Close() }()
	if result.Program == nil || result.Artifact == nil || result.Artifact.Image == nil {
		t.Fatal("lift produced no program or image")
	}
	image := result.Artifact.Image
	recovered, err := structrecover.RecoverDetailed(result.Program,
		structrecover.WithPointerSize(8),
		structrecover.WithAddressBase(func(address uint64) (uint64, uint64, bool) {
			entry, ok := image.SymbolAt(address)
			if !ok || entry.Imported || entry.Address == 0 || entry.Kind != symbol.SymbolObject {
				return 0, 0, false
			}
			return entry.Address, entry.Size, true
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range recovered.Structs {
		if len(candidate.Fields) == 2 &&
			candidate.Fields[0].Offset == 0 && candidate.Fields[0].Size == 4 &&
			candidate.Fields[1].Offset == 4 && candidate.Fields[1].Size == 4 {
			return
		}
	}
	t.Fatalf("static global pair layout missing: %+v", recovered.Structs)
}

// TestStaticGlobalStructRecoveryWithoutSymbol strips the object symbol and
// checks the address-adjacency fallback. The function symbols stay so the
// focused lift can select main.
func TestStaticGlobalStructRecoveryWithoutSymbol(t *testing.T) {
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc is not installed")
	}
	objcopy, err := exec.LookPath("objcopy")
	if err != nil {
		t.Skip("objcopy is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "global.c")
	code := "struct pair { int first; int second; };\n" +
		"static struct pair global_pair;\n" +
		"__attribute__((noinline)) struct pair *make(void) { global_pair.first = 1; global_pair.second = 2; return &global_pair; }\n" +
		"int main(void) { struct pair *p = make(); return p->first + p->second; }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "global")
	build := exec.Command(gcc, "-O0", "-fno-pie", "-no-pie", "-fno-inline", "-o", binary, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Skipf("gcc failed: %v\n%s", err, output)
	}
	stripped := filepath.Join(directory, "global-nosym")
	if output, err := exec.Command(objcopy, "--strip-symbol=global_pair", binary, stripped).CombinedOutput(); err != nil {
		t.Skipf("objcopy failed: %v\n%s", err, output)
	}
	result, err := reify.Lift(context.Background(), stripped,
		reify.WithMode(reify.ModeAll),
		reify.WithFunction("main"),
		reify.WithCallees(true),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = result.Close() }()
	recovered, err := structrecover.RecoverDetailed(result.Program, structrecover.WithPointerSize(8))
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range recovered.Structs {
		if len(candidate.Fields) == 2 &&
			candidate.Fields[0].Offset == 0 && candidate.Fields[0].Size == 4 &&
			candidate.Fields[1].Offset == 4 && candidate.Fields[1].Size == 4 {
			return
		}
	}
	t.Fatalf("stripped static pair layout missing: %+v", recovered.Structs)
}

// TestFileinfoNestedLayout checks the real coreutils fileinfo layout when
// REIFY_LS_BINARY points at an unstripped ls. The embedded stat begins at 24
// and must remain a nested 144-byte aggregate, not a flat field run.
func TestFileinfoNestedLayout(t *testing.T) {
	binary := os.Getenv("REIFY_LS_BINARY")
	if binary == "" {
		t.Skip("set REIFY_LS_BINARY to an unstripped ls")
	}
	result, err := reify.Lift(context.Background(), binary,
		reify.WithMode(reify.ModeAll),
		reify.WithFunction("print_dir"),
		reify.WithCallees(true),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = result.Close() }()
	if result.Program == nil || result.Artifact == nil || result.Artifact.Image == nil {
		t.Fatal("lift produced no program or image")
	}
	image := result.Artifact.Image
	recovered, err := structrecover.RecoverDetailed(result.Program,
		structrecover.WithPointerSize(8),
		structrecover.WithAddressBase(func(address uint64) (uint64, uint64, bool) {
			entry, ok := image.SymbolAt(address)
			if !ok || entry.Imported || entry.Address == 0 || entry.Kind != symbol.SymbolObject {
				return 0, 0, false
			}
			return entry.Address, entry.Size, true
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range recovered.Structs {
		if candidate.Size != 208 {
			continue
		}
		for _, field := range candidate.Fields {
			if field.Offset != 24 || field.Kind != structrecover.KindStruct || field.Size != 144 || field.Nested == nil {
				continue
			}
			if len(field.Nested.Fields) == 0 {
				t.Fatalf("nested stat has no fields")
			}
			want := []int64{0, 8, 16, 24, 28, 32, 36, 40, 48, 56, 64, 72, 88, 104, 120}
			if len(field.Nested.Fields) != len(want) {
				t.Fatalf("nested stat field count = %d, want %d: %+v", len(field.Nested.Fields), len(want), field.Nested.Fields)
			}
			lastEnd := int64(0)
			for index, offset := range want {
				member := field.Nested.Fields[index]
				if member.Offset != offset {
					t.Fatalf("nested stat field %d offset = %d, want %d", index, member.Offset, offset)
				}
				if member.Offset < lastEnd {
					t.Fatalf("nested stat field %d overlaps previous field", index)
				}
				lastEnd = member.End()
			}
			for _, offset := range []int64{72, 88, 104} {
				for _, member := range field.Nested.Fields {
					if member.Offset != offset {
						continue
					}
					if member.Kind != structrecover.KindStruct || member.Nested == nil || len(member.Nested.Fields) != 2 {
						t.Fatalf("nested stat offset %d is not a two-field timespec: %+v", offset, member)
					}
					if member.Nested.Fields[0].Offset != 0 || member.Nested.Fields[0].Size != 8 ||
						member.Nested.Fields[1].Offset != 8 || member.Nested.Fields[1].Size != 8 {
						t.Fatalf("nested stat offset %d timespec fields are wrong: %+v", offset, member.Nested.Fields)
					}
				}
			}
			return
		}
		t.Fatalf("fileinfo has no nested stat at 24: %+v", candidate.Fields)
	}
	t.Fatalf("208-byte fileinfo view missing: %+v", recovered.Structs)
}

// TestPHPStructRecovery checks a real PHP CLI when REIFY_PHP_BINARY points at
// one. PHP is a large C program and its HashTable layout is a good no-debug
// oracle: every accessed offset must match _zend_array.
func TestPHPStructRecovery(t *testing.T) {
	binary := os.Getenv("REIFY_PHP_BINARY")
	if binary == "" {
		t.Skip("set REIFY_PHP_BINARY to a PHP CLI binary")
	}
	result, err := reify.Lift(context.Background(), binary,
		reify.WithMode(reify.ModeAll),
		reify.WithFunction("php_array_merge"),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = result.Close() }()
	if result.Program == nil {
		t.Fatal("lift produced no SSA program")
	}
	recovered, err := structrecover.RecoverDetailed(result.Program, structrecover.WithPointerSize(8))
	if err != nil {
		t.Fatal(err)
	}
	arrayLayout := map[int64]int64{0: 8, 8: 4, 16: 8, 24: 4, 28: 4, 36: 4, 40: 8}
	bucketLayout := map[int64]int64{0: 8, 8: 1, 16: 8, 24: 8}
	zendStringLayout := map[int64]int64{0: 8, 8: 8, 16: 8, 24: 1}
	foundArray, foundBucket, foundZendString := false, false, false
	for _, candidate := range recovered.Structs {
		if len(candidate.Fields) == len(arrayLayout) {
			matched := true
			for _, field := range candidate.Fields {
				if arrayLayout[field.Offset] != field.Size {
					matched = false
					break
				}
			}
			foundArray = foundArray || matched
		}
		if len(candidate.Fields) == len(bucketLayout) {
			matched := true
			for _, field := range candidate.Fields {
				if bucketLayout[field.Offset] != field.Size {
					matched = false
					break
				}
			}
			foundBucket = foundBucket || matched
		}
		if len(candidate.Fields) == len(zendStringLayout) && candidate.Flavor == "zend-string" {
			matched := true
			for _, field := range candidate.Fields {
				if zendStringLayout[field.Offset] != field.Size {
					matched = false
					break
				}
			}
			foundZendString = foundZendString || matched
		}
	}
	if !foundArray || !foundBucket || !foundZendString {
		t.Fatalf("_zend_array=%v _Bucket=%v _zend_string=%v in %+v", foundArray, foundBucket, foundZendString, recovered.Structs)
	}
}

// TestMuxtermThemeRecovery checks a real Rust muxterm release binary when
// REIFY_MUXTERM_BINARY points at one. ClientTheme is 88 bytes with sixteen
// three-byte RGB values; recovery sees the accessed 81-byte prefix.
func TestMuxtermThemeRecovery(t *testing.T) {
	binary := os.Getenv("REIFY_MUXTERM_BINARY")
	if binary == "" {
		t.Skip("set REIFY_MUXTERM_BINARY to a muxterm binary")
	}
	result, err := reify.Lift(context.Background(), binary,
		reify.WithMode(reify.ModeAll),
		reify.WithFunction("<muxterm::frontend::gpui::theme::Theme>::from_palette"),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = result.Close() }()
	if result.Program == nil {
		t.Fatal("lift produced no SSA program")
	}
	recovered, err := structrecover.RecoverDetailed(result.Program, structrecover.WithPointerSize(8))
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range recovered.Structs {
		if candidate.Size != 81 || len(candidate.Fields) < 30 {
			continue
		}
		if candidate.Fields[0].Offset != 24 {
			continue
		}
		// The first 48 bytes are sixteen packed three-byte colors, and the
		// following three ClientRgb values occupy 72-80. A u16 load or a folded
		// byte array must not hide any of those bytes.
		for offset := int64(24); offset < 81; offset++ {
			found := false
			for _, field := range candidate.Fields {
				if field.Offset == offset {
					found = true
					if field.Size != 1 {
						t.Fatalf("ClientTheme byte at %d has size %d, want 1", offset, field.Size)
					}
					break
				}
			}
			if !found {
				t.Fatalf("ClientTheme byte at %d is missing: %+v", offset, candidate.Fields)
			}
		}
		return
	}
	t.Fatalf("no ClientTheme layout in %+v", recovered.Structs)
}

// TestStaticGlobalStructRecoveryFullyStripped removes the entire symbol table.
// Function selection is impossible, so the whole program is lifted and the
// address-adjacency fallback must still keep the pair fields relative to the
// pair object instead of merging a preceding 8-byte store.
func TestStaticGlobalStructRecoveryFullyStripped(t *testing.T) {
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc is not installed")
	}
	objcopy, err := exec.LookPath("objcopy")
	if err != nil {
		t.Skip("objcopy is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "global.c")
	code := "struct pair { int first; int second; };\n" +
		"static struct pair global_pair;\n" +
		"__attribute__((noinline)) struct pair *make(void) { global_pair.first = 1; global_pair.second = 2; return &global_pair; }\n" +
		"int main(void) { struct pair *p = make(); return p->first + p->second; }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "global")
	build := exec.Command(gcc, "-O0", "-fno-pie", "-no-pie", "-fno-inline", "-o", binary, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Skipf("gcc failed: %v\n%s", err, output)
	}
	stripped := filepath.Join(directory, "global-stripped")
	if output, err := exec.Command(objcopy, "--strip-all", binary, stripped).CombinedOutput(); err != nil {
		t.Skipf("objcopy failed: %v\n%s", err, output)
	}
	result, err := reify.Lift(context.Background(), stripped, reify.WithMode(reify.ModeAll))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = result.Close() }()
	recovered, err := structrecover.RecoverDetailed(result.Program, structrecover.WithPointerSize(8))
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range recovered.Structs {
		if len(candidate.Fields) == 2 &&
			candidate.Fields[0].Offset == 0 && candidate.Fields[0].Size == 4 &&
			candidate.Fields[1].Offset == 4 && candidate.Fields[1].Size == 4 {
			return
		}
	}
	t.Fatalf("fully stripped global pair layout missing: %+v", recovered.Structs)
}

// TestRelocationSplitRealPIE checks that relative relocations split two
// adjacent globals that the address-gap heuristic would merge.
func TestRelocationSplitRealPIE(t *testing.T) {
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "pie.c")
	code := "struct pair { int a; int b; };\n" +
		"static struct pair g1;\n" +
		"static struct pair g2;\n" +
		"struct pair *p1 = &g1;\n" +
		"struct pair *p2 = &g2;\n" +
		"__attribute__((noinline)) struct pair *make(void) { g1.a=1; g1.b=2; g2.a=3; g2.b=4; return p1; }\n" +
		"int main(void) { struct pair *p = make(); return p->a + p->b; }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "pie")
	build := exec.Command(gcc, "-O0", "-fPIE", "-pie", "-fno-inline", "-o", binary, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Skipf("gcc failed: %v\n%s", err, output)
	}
	result, err := reify.Lift(context.Background(), binary,
		reify.WithMode(reify.ModeAll),
		reify.WithFunction("make"),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = result.Close() }()
	if result.Artifact == nil || result.Artifact.Image == nil {
		t.Fatal("no image")
	}
	var hints []structrecover.RelocationHint
	for _, relocation := range result.Artifact.Image.Relocations {
		hints = append(hints, structrecover.RelocationHint{Address: relocation.Address, Value: relocation.Value})
	}
	recovered, err := structrecover.RecoverDetailed(result.Program,
		structrecover.WithPointerSize(8),
		structrecover.WithMinFields(1),
		structrecover.WithRelocationHints(hints),
	)
	if err != nil {
		t.Fatal(err)
	}
	fixed := 0
	for _, candidate := range recovered.Structs {
		if candidate.Size == 8 && len(candidate.Fields) == 2 &&
			candidate.Fields[0].Offset == 0 && candidate.Fields[0].Size == 4 &&
			candidate.Fields[1].Offset == 4 && candidate.Fields[1].Size == 4 {
			fixed++
		}
	}
	if fixed < 2 {
		t.Fatalf("relocation split produced %d pair views, want at least 2: %+v", fixed, recovered.Structs)
	}
}

// TestGitCommitRecovery checks the 80-byte git struct commit when
// REIFY_GIT_BINARY points at an unstripped git with DWARF/symbols. The
// parse_commit_buffer view is 72 bytes because index is not touched; recovery
// fills the known object/date/parents/tree/index ABI.
func TestGitCommitRecovery(t *testing.T) {
	binary := os.Getenv("REIFY_GIT_BINARY")
	if binary == "" {
		t.Skip("set REIFY_GIT_BINARY to an unstripped git")
	}
	result, err := reify.Lift(context.Background(), binary,
		reify.WithMode(reify.ModeAll),
		reify.WithFunction("parse_commit_buffer"),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = result.Close() }()
	recovered, err := structrecover.RecoverDetailed(result.Program, structrecover.WithPointerSize(8))
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range recovered.Structs {
		if candidate.Size != 80 || len(candidate.Fields) != 5 {
			continue
		}
		if candidate.Fields[0].Offset != 0 || candidate.Fields[0].Size != 44 ||
			candidate.Fields[1].Offset != 48 || candidate.Fields[1].Size != 8 ||
			candidate.Fields[2].Offset != 56 || candidate.Fields[2].Kind != structrecover.KindPointer ||
			candidate.Fields[3].Offset != 64 ||
			candidate.Fields[4].Offset != 72 || candidate.Fields[4].Size != 4 {
			t.Fatalf("commit fields = %+v", candidate.Fields)
		}
		return
	}
	t.Fatalf("80-byte commit layout missing: %+v", recovered.Structs)
}

// TestNodeEnvironmentRecovery checks node::Environment in a real node binary.
// The GetNow view touches isolate_ at 200, isolate_data_ at 208, and
// timer_base_ at 1552; recovery extends it to the 3272-byte allocation and
// keeps untouched ranges as padding.
func TestNodeEnvironmentRecovery(t *testing.T) {
	binary := os.Getenv("REIFY_NODE_BINARY")
	if binary == "" {
		t.Skip("set REIFY_NODE_BINARY to an unstripped node")
	}
	result, err := reify.Lift(context.Background(), binary,
		reify.WithMode(reify.ModeAll),
		reify.WithFunction("_ZN4node11Environment6GetNowEv"),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = result.Close() }()
	recovered, err := structrecover.RecoverDetailed(result.Program, structrecover.WithPointerSize(8))
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range recovered.Structs {
		if candidate.Size != 3272 {
			continue
		}
		want := map[int64]string{200: "isolate_", 208: "isolate_data_", 1552: "timer_base_"}
		found := map[int64]structrecover.Field{}
		for _, field := range candidate.Fields {
			if _, ok := want[field.Offset]; ok {
				found[field.Offset] = field
			}
		}
		if len(found) != len(want) {
			t.Fatalf("Environment fields = %+v, want %v", found, want)
		}
		for offset, name := range want {
			field := found[offset]
			if field.Name != name || field.Size != 8 {
				t.Fatalf("Environment offset %d = %+v, want %s/8", offset, field, name)
			}
		}
		if found[200].Kind != structrecover.KindPointer || found[208].Kind != structrecover.KindPointer {
			t.Fatalf("Environment isolate fields are not pointers: %+v", found)
		}
		if found[1552].Kind != structrecover.KindInt {
			t.Fatalf("Environment timer_base_ is not an integer: %+v", found[1552])
		}
		source := structrecover.RenderC([]*structrecover.Struct{candidate})
		for _, wantSource := range []string{
			"struct v8_Isolate *isolate_;",
			"struct node_IsolateData *isolate_data_;",
			"uint64_t timer_base_;",
			"uint8_t pad_1560[1712];",
		} {
			if !strings.Contains(source, wantSource) {
				t.Fatalf("Environment C lacks %q:\n%s", wantSource, source)
			}
		}
		return
	}
	t.Fatalf("3272-byte Environment layout missing: %+v", recovered.Structs)
}
