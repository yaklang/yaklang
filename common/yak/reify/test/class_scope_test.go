package test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core/structrecover"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// liftClassLayouts lifts one C++ method with the whole class scope and returns
// the recovered layouts with the image's RTTI base-class resolver.
func liftClassLayouts(t *testing.T, binary, function string) []*structrecover.Struct {
	t.Helper()
	return liftClassLayoutsWith(t, binary, function, false)
}

func liftClassLayoutsWith(t *testing.T, binary, function string, callers bool) []*structrecover.Struct {
	t.Helper()
	result, err := reify.Lift(context.Background(), binary,
		reify.WithMode(reify.ModeSSAIR),
		reify.WithFunction(function),
		reify.WithCallees(true),
		reify.WithCallers(callers),
		reify.WithClassScope(true),
	)
	if err != nil {
		t.Fatalf("lift %s: %v", function, err)
	}
	defer func() { _ = result.Close() }()
	knownClasses := map[string]bool(nil)
	typeInfo := map[string]bool(nil)
	if result.Artifact != nil && result.Artifact.Image != nil {
		knownClasses = symbol.KnownClassScopes(result.Artifact.Image.Symbols)
		typeInfo = structrecover.TypeInfoScopes(result.Artifact)
	}
	recovered, err := structrecover.RecoverDetailed(result.Program,
		structrecover.WithPointerSize(8),
		structrecover.WithClassBases(func(class string) []structrecover.ClassBase {
			if bases := structrecover.ClassBases(result.Artifact, class); len(bases) > 0 {
				return bases
			}
			if typeInfo[class] {
				return nil
			}
			return structrecover.ClassBasesFromIR(result.IR, class)
		}),
		structrecover.WithKnownClass(func(scope string) bool {
			return knownClasses[scope]
		}),
		structrecover.WithHasTypeInfo(func(class string) bool { return typeInfo[class] }),
		structrecover.WithVTableInfo(func(class string) structrecover.VTableInfo {
			return structrecover.VTableInfoOf(result.Artifact, class)
		}),
	)
	if err != nil {
		t.Fatalf("recover %s: %v", function, err)
	}
	return recovered.Structs
}

// TestDerivedClassLayoutIncludesBase compiles a single-inheritance class and
// checks three things at once: the RTTI typeinfo names Base, the base methods
// join the derived layout, and the derived member stays at its offset.
func TestDerivedClassLayoutIncludesBase(t *testing.T) {
	gxx, err := exec.LookPath("g++")
	if err != nil {
		t.Skip("g++ is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "inherit.cpp")
	code := "#include <cstdint>\n" +
		"struct Base {\n" +
		"  uint64_t pad0;\n" +
		"  uint64_t x;\n" +
		"  uint64_t y;\n" +
		"  virtual ~Base() {}\n" +
		"  void setx(uint64_t v) { x = v; }\n" +
		"  void sety(uint64_t v) { y = v; }\n" +
		"};\n" +
		"struct Derived : Base {\n" +
		"  uint64_t z;\n" +
		"  void setz(uint64_t v) { z = v; }\n" +
		"};\n" +
		"int main() { Derived d; d.setx(1); d.sety(2); d.setz(3); return 0; }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "inherit")
	build := exec.Command(gxx, "-O0", "-g", "-fno-pie", "-no-pie", "-o", binary, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("g++: %v\n%s", err, output)
	}

	layouts := liftClassLayouts(t, binary, "_ZN7Derived4setzEm")
	derived := layoutOfSize(layouts, 40)
	if derived == nil {
		t.Fatalf("no 40-byte Derived layout: %s", describeLayouts(layouts))
	}
	for _, offset := range []int64{0, 16, 24, 32} {
		if size := fieldSize(derived, offset); size != 8 {
			t.Fatalf("Derived offset %d = %d bytes, want 8: %s", offset, size, describeLayouts(layouts))
		}
	}
}

// TestClassScopeSplitsWithoutRTTI compiles two unrelated classes with
// -fno-rtti, removes debug information but keeps the symbol table, and checks
// that the same offset keeps the width each class proves: 4 bytes in Alpha,
// 8 bytes in Beta.
func TestClassScopeSplitsWithoutRTTI(t *testing.T) {
	gxx, err := exec.LookPath("g++")
	if err != nil {
		t.Skip("g++ is not installed")
	}
	strip, err := exec.LookPath("strip")
	if err != nil {
		t.Skip("strip is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "classes.cpp")
	code := "#include <cstdint>\n" +
		"struct Alpha {\n" +
		"  uint64_t pad0;\n" +
		"  uint64_t a0;\n" +
		"  uint32_t a1;\n" +
		"  uint32_t pad1;\n" +
		"  uint64_t pad2;\n" +
		"  uint64_t a2;\n" +
		"  uint64_t a3;\n" +
		"  virtual ~Alpha() {}\n" +
		"  void set0(uint64_t v) { a0 = v; }\n" +
		"  void set1(uint32_t v) { a1 = v; }\n" +
		"  void set2(uint64_t v) { a2 = v; }\n" +
		"  void set3(uint64_t v) { a3 = v; }\n" +
		"};\n" +
		"struct Beta {\n" +
		"  uint64_t pad0;\n" +
		"  uint64_t pad1;\n" +
		"  uint64_t pad2;\n" +
		"  uint64_t b0;\n" +
		"  uint64_t pad3;\n" +
		"  uint8_t  pad4[15];\n" +
		"  uint64_t b1;\n" +
		"  uint64_t b2;\n" +
		"  uint64_t b3;\n" +
		"  void put0(uint64_t v) { b0 = v; }\n" +
		"  void put1(uint64_t v) { b1 = v; }\n" +
		"  void put2(uint64_t v) { b2 = v; }\n" +
		"  void put3(uint64_t v) { b3 = v; }\n" +
		"};\n" +
		"int main() {\n" +
		"  Alpha a;\n" +
		"  Beta b;\n" +
		"  a.set0(1); a.set1(2); a.set2(3); a.set3(4);\n" +
		"  b.put0(5); b.put1(6); b.put2(7); b.put3(8);\n" +
		"  return 0;\n" +
		"}\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "classes")
	build := exec.Command(gxx, "-O0", "-g", "-fno-rtti", "-fno-pie", "-no-pie", "-o", binary, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("g++: %v\n%s", err, output)
	}
	if output, err := exec.Command(strip, "--strip-debug", binary).CombinedOutput(); err != nil {
		t.Fatalf("strip: %v\n%s", err, output)
	}

	alpha := layoutOfSize(liftClassLayouts(t, binary, "_ZN5Alpha4set1Ej"), 56)
	if alpha == nil {
		t.Fatal("no 56-byte Alpha layout")
	}
	if size := fieldSize(alpha, 24); size != 4 {
		t.Fatalf("Alpha offset 24 = %d bytes, want 4", size)
	}
	beta := layoutOfSize(liftClassLayouts(t, binary, "_ZN4Beta4put0Em"), 80)
	if beta == nil {
		t.Fatal("no 80-byte Beta layout")
	}
	if size := fieldSize(beta, 24); size != 8 {
		t.Fatalf("Beta offset 24 = %d bytes, want 8", size)
	}
}

func layoutOfSize(layouts []*structrecover.Struct, size int64) *structrecover.Struct {
	for _, layout := range layouts {
		if layout.Size == size {
			return layout
		}
	}
	return nil
}

func fieldSize(layout *structrecover.Struct, offset int64) int64 {
	for _, field := range layout.Fields {
		if field.Offset == offset {
			return field.Size
		}
	}
	return 0
}

// TestMultipleInheritanceShiftsBaseLayout compiles a class with two bases and
// checks that the second base subobject is shifted: First covers 0..23, Second
// starts at 24, and Combined adds z at 40.
func TestMultipleInheritanceShiftsBaseLayout(t *testing.T) {
	gxx, err := exec.LookPath("g++")
	if err != nil {
		t.Skip("g++ is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "mi.cpp")
	code := "#include <cstdint>\n" +
		"struct First { uint64_t a0; uint64_t a1; virtual ~First() {} void seta(uint64_t v){a0=v;} void setb(uint64_t v){a1=v;} };\n" +
		"struct Second { uint64_t b0; uint64_t b1; void setc(uint64_t v){b0=v;} void setd(uint64_t v){b1=v;} };\n" +
		"struct Combined : First, Second { uint64_t z; void setz(uint64_t v){z=v;} };\n" +
		"int main(){ Combined c; c.seta(1); c.setb(2); c.setc(3); c.setd(4); c.setz(5); return 0; }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "mi")
	build := exec.Command(gxx, "-O0", "-g", "-fno-pie", "-no-pie", "-o", binary, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("g++: %v\n%s", err, output)
	}
	layouts := liftClassLayouts(t, binary, "_ZN8Combined4setzEm")
	combined := layoutOfSize(layouts, 48)
	if combined == nil {
		t.Fatalf("no 48-byte Combined layout: %s", describeLayouts(layouts))
	}
	for _, offset := range []int64{0, 8, 16, 24, 32, 40} {
		if size := fieldSize(combined, offset); size != 8 {
			t.Fatalf("Combined offset %d = %d bytes, want 8: %s", offset, size, describeLayouts(layouts))
		}
	}
}

// TestDerivedClassLayoutFromConstructorCallsWithoutRTTI compiles with
// -fno-rtti, so no typeinfo names the base. The constructor call with a this
// pointer derived from arg0 is the only evidence, and the base methods still
// join the derived layout.
func TestDerivedClassLayoutFromConstructorCallsWithoutRTTI(t *testing.T) {
	gxx, err := exec.LookPath("g++")
	if err != nil {
		t.Skip("g++ is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "inherit.cpp")
	code := "#include <cstdint>\n" +
		"struct Base { uint64_t pad0; uint64_t x; uint64_t y; virtual ~Base() {} void setx(uint64_t v){x=v;} void sety(uint64_t v){y=v;} };\n" +
		"struct Derived : Base { uint64_t z; void setz(uint64_t v){z=v;} };\n" +
		"int main(){ Derived d; d.setx(1); d.sety(2); d.setz(3); return 0; }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "inherit-nortti")
	build := exec.Command(gxx, "-O0", "-g", "-fno-rtti", "-fno-pie", "-no-pie", "-o", binary, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("g++: %v\n%s", err, output)
	}
	layouts := liftClassLayouts(t, binary, "_ZN7Derived4setzEm")
	derived := layoutOfSize(layouts, 40)
	if derived == nil {
		t.Fatalf("no 40-byte Derived layout: %s", describeLayouts(layouts))
	}
	for _, offset := range []int64{16, 24, 32} {
		if size := fieldSize(derived, offset); size != 8 {
			t.Fatalf("Derived offset %d = %d bytes, want 8: %s", offset, size, describeLayouts(layouts))
		}
	}
}

// TestVirtualBaseLayout compiles a virtual base and checks that the vtable
// vbase offset places the base subobject: VDerived has its own pointer and d,
// then the shared VBase subobject at 16.
func TestVirtualBaseLayout(t *testing.T) {
	gxx, err := exec.LookPath("g++")
	if err != nil {
		t.Skip("g++ is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "virtual.cpp")
	code := "#include <cstdint>\n" +
		"struct VBase { uint64_t pad; uint64_t v; virtual ~VBase() {} void setv(uint64_t x){v=x;} };\n" +
		"struct VDerived : virtual VBase { uint64_t d; void setd(uint64_t x){d=x;} };\n" +
		"int main(){ VDerived o; o.setv(1); o.setd(2); return int(o.pad + o.v + o.d); }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "virtual")
	build := exec.Command(gxx, "-O0", "-g", "-fno-pie", "-no-pie", "-o", binary, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("g++: %v\n%s", err, output)
	}
	layouts := liftClassLayouts(t, binary, "_ZN8VDerived4setdEm")
	derived := layoutOfSize(layouts, 40)
	if derived == nil {
		t.Fatalf("no 40-byte VDerived layout: %s", describeLayouts(layouts))
	}
	for _, offset := range []int64{0, 8, 16, 32} {
		if size := fieldSize(derived, offset); size != 8 {
			t.Fatalf("VDerived offset %d = %d bytes, want 8: %s", offset, size, describeLayouts(layouts))
		}
	}
}

// TestMultipleInheritanceWithoutRTTIFromCallers lifts one derivated method and
// its direct caller. The caller takes the address of the second base subobject
// before calling Second::setc, which is the offset evidence RTTI would give.
func TestMultipleInheritanceWithoutRTTIFromCallers(t *testing.T) {
	gxx, err := exec.LookPath("g++")
	if err != nil {
		t.Skip("g++ is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "mi.cpp")
	code := "#include <cstdint>\n" +
		"struct First { uint64_t a0; uint64_t a1; virtual ~First() {} void seta(uint64_t v){a0=v;} void setb(uint64_t v){a1=v;} };\n" +
		"struct Second { uint64_t b0; uint64_t b1; void setc(uint64_t v){b0=v;} void setd(uint64_t v){b1=v;} };\n" +
		"struct Combined : First, Second { uint64_t z; void setz(uint64_t v){z=v;} };\n" +
		"int main(){ Combined c; c.seta(1); c.setb(2); c.setc(3); c.setd(4); c.setz(5); return 0; }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "mi-nortti")
	build := exec.Command(gxx, "-O0", "-g", "-fno-rtti", "-fno-pie", "-no-pie", "-o", binary, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("g++: %v\n%s", err, output)
	}
	layouts := liftClassLayoutsWith(t, binary, "_ZN8Combined4setzEm", true)
	combined := layoutOfSize(layouts, 48)
	if combined == nil {
		t.Fatalf("no 48-byte Combined layout: %s", describeLayouts(layouts))
	}
	for _, offset := range []int64{0, 8, 16, 24, 32, 40} {
		if size := fieldSize(combined, offset); size != 8 {
			t.Fatalf("Combined offset %d = %d bytes, want 8: %s", offset, size, describeLayouts(layouts))
		}
	}
}

// TestVirtualBaseChain checks a two-level virtual inheritance chain: the
// construction vtable of C names B at 16, and B's construction vtable names A,
// so A lands at 32.
func TestVirtualBaseChain(t *testing.T) {
	gxx, err := exec.LookPath("g++")
	if err != nil {
		t.Skip("g++ is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "vchain.cpp")
	code := "#include <cstdint>\n" +
		"struct A { uint64_t a; virtual ~A() {} void seta(uint64_t x){a=x;} };\n" +
		"struct B : virtual A { uint64_t b; void setb(uint64_t x){b=x;} };\n" +
		"struct C : virtual B { uint64_t c; void setc(uint64_t x){c=x;} };\n" +
		"int main(){ C o; o.seta(1); o.setb(2); o.setc(3); return int(o.a + o.b + o.c); }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "vchain")
	build := exec.Command(gxx, "-O0", "-g", "-fno-pie", "-no-pie", "-o", binary, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("g++: %v\n%s", err, output)
	}
	layouts := liftClassLayouts(t, binary, "_ZN1C4setcEm")
	derived := layoutOfSize(layouts, 48)
	if derived == nil {
		t.Fatalf("no 48-byte C layout: %s", describeLayouts(layouts))
	}
	for _, offset := range []int64{0, 8, 16, 24, 32, 40} {
		if size := fieldSize(derived, offset); size != 8 {
			t.Fatalf("C offset %d = %d bytes, want 8: %s", offset, size, describeLayouts(layouts))
		}
	}
}

// TestFreeFunctionObjectPointerJoinsClass checks that a free function which
// takes the class as an object pointer observes the same object as a method
// this. The class scope lifts it, and the parameter type in the mangled name
// names the class.
func TestFreeFunctionObjectPointerJoinsClass(t *testing.T) {
	gxx, err := exec.LookPath("g++")
	if err != nil {
		t.Skip("g++ is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "freeptr.cpp")
	code := "struct Obj {\n" +
		"    long a;\n" +
		"    long b;\n" +
		"    long c;\n" +
		"    void init();\n" +
		"};\n" +
		"void initObj(Obj* o) { o->a = 11; o->b = 22; o->c = 33; }\n" +
		"void Obj::init() { initObj(this); }\n" +
		"int main() { Obj o; o.init(); return (int)(o.a + o.b + o.c); }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "freeptr")
	build := exec.Command(gxx, "-O0", "-fno-rtti", "-no-pie", "-o", binary, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("g++: %v\n%s", err, output)
	}
	layouts := liftClassLayouts(t, binary, "_ZN3Obj4initEv")
	object := layoutOfSize(layouts, 24)
	if object == nil {
		t.Fatalf("no 24-byte Obj layout: %s", describeLayouts(layouts))
	}
	for _, offset := range []int64{0, 8, 16} {
		if size := fieldSize(object, offset); size != 8 {
			t.Fatalf("Obj offset %d = %d bytes, want 8: %s", offset, size, describeLayouts(layouts))
		}
	}
}

// CE-5: neither POD has RTTI, a constructor or a destructor symbol. Other::use
// receives two live integer arguments: its this and the explicit Target*.
func TestCE5ForeignThisDoesNotJoinTarget(t *testing.T) {
	gxx, err := exec.LookPath("g++")
	if err != nil {
		t.Skip("g++ is not installed")
	}
	dir := t.TempDir()
	src, binary := filepath.Join(dir, "foreign.cpp"), filepath.Join(dir, "foreign")
	const code = `
struct Target { unsigned long long a, b; void f() { a = 1; b = 2; } };
struct Other { unsigned long long x, y, z, w; void use(Target *t) { w = t->a; } };
int main() { Target t; Other o; t.f(); o.use(&t); return int(o.w); }`
	if err := os.WriteFile(src, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(gxx, "-O0", "-fno-rtti", "-no-pie", "-o", binary, src).CombinedOutput(); err != nil {
		t.Fatalf("g++: %v\n%s", err, out)
	}
	layouts := liftClassLayouts(t, binary, "_ZN6Target1fEv")
	target := layoutOfSize(layouts, 16)
	if target == nil || len(target.Fields) != 2 || fieldSize(target, 0) != 8 || fieldSize(target, 8) != 8 {
		t.Fatalf("want Target {0:8, 8:8}, got %s", describeLayouts(layouts))
	}
	// The same lift receives Other::use because its signature names Target*.
	// Its arg0 is Other's this, so the write at 24 stays in Other's own view
	// and must not widen Target.
	other := layoutOfSize(layouts, 32)
	if other == nil || len(other.Fields) != 1 || fieldSize(other, 24) != 8 {
		t.Fatalf("want Other {24:8}, got %s", describeLayouts(layouts))
	}
}

// TestVirtualCallerExpansion lifts a virtual method and its indirect caller.
// The dispatch site loads the vtable pointer and calls through the slot, so the
// caller is found without any E8 relative call.
func TestVirtualCallerExpansion(t *testing.T) {
	gxx, err := exec.LookPath("g++")
	if err != nil {
		t.Skip("g++ is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "vcall.cpp")
	code := "struct Base {\n" +
		"    long tag;\n" +
		"    long touch;\n" +
		"    virtual long f() { return tag; }\n" +
		"    virtual ~Base() {}\n" +
		"};\n" +
		"struct Derived : Base {\n" +
		"    long value;\n" +
		"    long f() override { return value; }\n" +
		"};\n" +
		"long callF(Base* b) { b->tag = 7; b->touch = 9; return b->f(); }\n" +
		"int main() { Derived d; d.value = 3; return (int)callF(&d); }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "vcall")
	// The default build is position independent: the vtable slot holds a
	// relocation, so the caller scan must read the loader value.
	build := exec.Command(gxx, "-O0", "-fno-rtti", "-o", binary, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("g++: %v\n%s", err, output)
	}
	if names := liftFunctionNames(t, binary, "_ZN7Derived1fEv", false); names["_Z5callFP4Base"] {
		t.Fatal("caller was lifted without --callers")
	}
	if names := liftFunctionNames(t, binary, "_ZN7Derived1fEv", true); !names["_Z5callFP4Base"] {
		t.Fatalf("virtual caller not expanded: %v", names)
	}
	with := liftClassLayoutsWith(t, binary, "_ZN7Derived1fEv", true)
	base := layoutOfSize(with, 32)
	if base == nil {
		t.Fatalf("no 32-byte Derived layout: %s", describeLayouts(with))
	}
	for _, offset := range []int64{0, 8, 16, 24} {
		if size := fieldSize(base, offset); size != 8 {
			t.Fatalf("Derived offset %d = %d bytes, want 8: %s", offset, size, describeLayouts(with))
		}
	}
}

// liftFunctionNames reports the functions in the lifted program.
func liftFunctionNames(t *testing.T, binary, function string, callers bool) map[string]bool {
	t.Helper()
	result, err := reify.Lift(context.Background(), binary,
		reify.WithMode(reify.ModeSSAIR),
		reify.WithFunction(function),
		reify.WithCallers(callers),
	)
	if err != nil {
		t.Fatalf("lift %s: %v", function, err)
	}
	defer func() { _ = result.Close() }()
	names := make(map[string]bool)
	result.Program.Funcs.ForEach(func(name string, _ *ssa.Function) bool {
		names[name] = true
		return true
	})
	return names
}

// TestVirtualBaseChainThreeLevels checks D : virtual C, C : virtual B,
// B : virtual A. Each construction vtable places the next virtual base, so all
// three subobjects land at their real offsets.
func TestVirtualBaseChainThreeLevels(t *testing.T) {
	gxx, err := exec.LookPath("g++")
	if err != nil {
		t.Skip("g++ is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "vchain3.cpp")
	code := "struct A {\n" +
		"    long a;\n" +
		"    virtual long geta() { return a; }\n" +
		"    virtual ~A() {}\n" +
		"};\n" +
		"struct B : virtual A { long b; virtual long getb() { return b; } };\n" +
		"struct C : virtual B { long c; virtual long getc() { return c; } };\n" +
		"struct D : virtual C { long d; virtual long getd() { return d; } };\n" +
		"int main() { D obj; obj.a = 1; obj.b = 2; obj.c = 3; obj.d = 4;\n" +
		"    return (int)(obj.geta() + obj.getb() + obj.getc() + obj.getd()); }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "vchain3")
	build := exec.Command(gxx, "-O0", "-fno-rtti", "-no-pie", "-o", binary, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("g++: %v\n%s", err, output)
	}
	layouts := liftClassLayouts(t, binary, "_ZN1D4getdEv")
	derived := layoutOfSize(layouts, 64)
	if derived == nil {
		t.Fatalf("no 64-byte D layout: %s", describeLayouts(layouts))
	}
	for offset := int64(0); offset < 64; offset += 8 {
		if size := fieldSize(derived, offset); size != 8 {
			t.Fatalf("D offset %d = %d bytes, want 8: %s", offset, size, describeLayouts(layouts))
		}
	}
}

// TestCStructCopySplitsVectorWords checks a C struct assignment compiled to
// SIMD moves. The copy has no member table, so the machine words stay separate
// members and the known ABI normalization (struct stat) drops them.
func TestCStructCopySplitsVectorWords(t *testing.T) {
	gcc, err := exec.LookPath("gcc")
	if err != nil {
		t.Skip("gcc is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, "ccopy.c")
	code := "typedef struct { long a; long b; long c; long d; } Pair;\n" +
		"Pair global_src = {1, 2, 3, 4};\n" +
		"void copy_pair(Pair* dst, Pair* src) { *dst = *src; }\n" +
		"int main(void) { Pair local; copy_pair(&local, &global_src);\n" +
		"    return (int)(local.a + local.d); }\n"
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, "ccopy")
	build := exec.Command(gcc, "-O2", "-o", binary, source)
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("gcc: %v\n%s", err, output)
	}
	layouts := liftClassLayouts(t, binary, "copy_pair")
	copied := layoutOfSize(layouts, 32)
	if copied == nil {
		t.Fatalf("no 32-byte Pair layout: %s", describeLayouts(layouts))
	}
	for _, offset := range []int64{0, 8, 16, 24} {
		if size := fieldSize(copied, offset); size != 8 {
			t.Fatalf("Pair offset %d = %d bytes, want 8: %s", offset, size, describeLayouts(layouts))
		}
	}
}
