package test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core/structrecover"
)

// buildCXXFlags compiles one C++ sample without debug information and with
// explicit flags. A test that needs RTTI or a non-PIE image passes them here.
func buildCXXFlags(t *testing.T, name, code string, flags ...string) string {
	t.Helper()
	compiler, err := exec.LookPath("g++")
	if err != nil {
		t.Skip("g++ is not installed")
	}
	directory := t.TempDir()
	source := filepath.Join(directory, name+".cpp")
	if err := os.WriteFile(source, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(directory, name)
	args := append([]string{}, flags...)
	args = append(args, "-o", binary, source)
	if output, err := exec.Command(compiler, args...).CombinedOutput(); err != nil {
		t.Fatalf("g++: %v\n%s", err, output)
	}
	return binary
}

// CE-2: Outer has full RTTI and no base class. `m.touch()` passes &this->m, so
// the call site proves a subobject at 32. RTTI is authoritative: Member is a
// member, not a base, and keeps its own 16-byte layout.
func TestCE2RTTILocksOutMemberAsBase(t *testing.T) {
	const code = `
struct Member {
  unsigned long long mx, my;
  __attribute__((noinline)) void touch() { mx = 1; my = 2; }
};
struct Outer {
  unsigned long long a, b, c;
  Member m;
  unsigned long long tail;
  virtual ~Outer() {}
  __attribute__((noinline)) void touchSelf() { a = 9; }
  __attribute__((noinline)) void run() { a = 1; b = 2; c = 3; tail = 4; m.touch(); touchSelf(); }
};
int main() { Outer o; o.run(); return int(o.a + o.m.mx + o.tail); }`
	binary := buildCXXFlags(t, "ce2-rtti-member", code, "-O0", "-frtti", "-no-pie")
	layouts := liftClassLayouts(t, binary, "_ZN5Outer3runEv")
	member := layoutOfSize(layouts, 16)
	if member == nil {
		t.Fatalf("want an independent 16-byte Member, got %s", describeLayouts(layouts))
	}
	if len(member.Fields) != 2 || fieldSize(member, 0) != 8 || fieldSize(member, 8) != 8 {
		t.Fatalf("want Member {0:8, 8:8}, got %s", describeLayouts(layouts))
	}
}

// CE-3: Holder embeds Item twice. The two constructor calls name offsets 8 and
// 24, so the pair cannot be a base edge. Item keeps its own 16-byte layout.
func TestCE3RepeatedMemberIsNotABase(t *testing.T) {
	const code = `
struct Item {
  unsigned long long k, v;
  __attribute__((noinline)) void set(unsigned long long a, unsigned long long b) { k = a; v = b; }
};
struct Holder {
  unsigned long long hdr;
  Item first;
  Item second;
  unsigned long long tail;
  __attribute__((noinline)) void touchSelf() { hdr = 9; }
  __attribute__((noinline)) void init() { hdr = 1; tail = 2; first.set(3, 4); second.set(5, 6); touchSelf(); }
};
int main() { Holder h; h.init(); return int(h.hdr + h.first.k + h.second.v + h.tail); }`
	binary := buildCXXFlags(t, "ce3-repeated-member", code, "-O0", "-fno-rtti", "-no-pie")
	layouts := liftClassLayouts(t, binary, "_ZN6Holder4initEv")
	item := layoutOfSize(layouts, 16)
	if item == nil {
		t.Fatalf("want an independent 16-byte Item, got %s", describeLayouts(layouts))
	}
	if len(item.Fields) != 2 || fieldSize(item, 0) != 8 || fieldSize(item, 8) != 8 {
		t.Fatalf("want Item {0:8, 8:8}, got %s", describeLayouts(layouts))
	}
}

// CE-4: a non-polymorphic class cannot inherit a polymorphic one. Wrap has no
// vtable, Poly does, so Poly is a member and keeps its own layout.
func TestCE4PolymorphicMemberIsNotABase(t *testing.T) {
	const code = `
struct Poly {
  unsigned long long v;
  virtual ~Poly() {}
  __attribute__((noinline)) void setv(unsigned long long x) { v = x; }
};
struct Wrap {
  unsigned long long tag;
  Poly p;
  unsigned long long tail;
  __attribute__((noinline)) void run() { tag = 1; tail = 2; p.setv(3); }
};
int main() { Wrap w; w.run(); return int(w.tag + w.p.v + w.tail); }`
	binary := buildCXXFlags(t, "ce4-polymorphic-member", code, "-O0", "-fno-rtti", "-no-pie")
	layouts := liftClassLayouts(t, binary, "_ZN4Wrap3runEv")
	poly := layoutOfSize(layouts, 16)
	if poly == nil {
		t.Fatalf("want an independent 16-byte Poly, got %s", describeLayouts(layouts))
	}
	if fieldSize(poly, 8) != 8 {
		t.Fatalf("want Poly {8:8}, got %s", describeLayouts(layouts))
	}
}

// A namespace makes the type symbol a nested name: the typeinfo is
// _ZTIN2ns3FooE, not _ZTI2ns3Foo. RTTI must still name the base, or the class
// loses the layout inherited from it.
func TestP2NamespacedRTTIBase(t *testing.T) {
	const code = `
namespace ns {
struct Base {
  unsigned long long b;
  virtual ~Base() {}
};
struct Foo : Base {
  unsigned long long f;
  virtual ~Foo() {}
};
}
int main() { ns::Foo x; x.b = 1; x.f = 2; return 0; }`
	binary := buildCXXFlags(t, "p2-namespaced-rtti", code, "-O0", "-frtti", "-no-pie")
	result, err := reify.Lift(context.Background(), binary, reify.WithMode(reify.ModeSSAIR), reify.WithFunction("main"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = result.Close() }()
	scopes := structrecover.TypeInfoScopes(result.Artifact)
	if !scopes["_ZN2ns4Base"] || !scopes["_ZN2ns3Foo"] {
		t.Fatalf("want typeinfo for _ZN2ns4Base and _ZN2ns3Foo, got %v", scopes)
	}
	bases := structrecover.ClassBases(result.Artifact, "_ZN2ns3Foo")
	if len(bases) != 1 || bases[0].Class != "_ZN2ns4Base" || bases[0].Offset != 0 {
		t.Fatalf("want Foo : Base at 0, got %+v", bases)
	}
}
