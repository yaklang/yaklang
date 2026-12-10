package utils

import (
	"reflect"
	"testing"
)

type reflectSafeFixture struct {
	Exported int
	hidden   int
}

func (f reflectSafeFixture) ValueMethod(int) string { return "value" } //nolint:unused
func (f *reflectSafeFixture) PtrMethod() string     { return "ptr" }   //nolint:unused

type reflectSafeIface interface {
	ValueMethod(int) string
}

func TestSafeReflectMethod(t *testing.T) {
	typ := reflect.TypeOf(reflectSafeFixture{})

	// Out-of-range and negative indices are reported as unavailable.
	if _, ok := SafeReflectMethod(typ, -1); ok {
		t.Fatal("negative index reported a method")
	}
	if _, ok := SafeReflectMethod(typ, typ.NumMethod()); ok {
		t.Fatal("out-of-range index reported a method")
	}
	if _, ok := SafeReflectMethod(nil, 0); ok {
		t.Fatal("nil type reported a method")
	}

	m, ok := SafeReflectMethod(typ, 0)
	if !ok || m.Name != "ValueMethod" {
		t.Fatalf("SafeReflectMethod(value, 0) = %q, %v; want ValueMethod, true", m.Name, ok)
	}
	if m.Type == nil || m.Type.Kind() != reflect.Func {
		t.Fatalf("SafeReflectMethod returned a nil/invalid signature: %v", m.Type)
	}

	// pointer method sets are independent from value method sets.
	ptrTyp := reflect.PointerTo(typ)
	found := false
	for i := 0; i < ptrTyp.NumMethod(); i++ {
		pm, ok := SafeReflectMethod(ptrTyp, i)
		if ok && pm.Name == "PtrMethod" {
			found = true
		}
	}
	if !found {
		t.Fatal("SafeReflectMethod did not find PtrMethod on the pointer method set")
	}
}

func TestSafeReflectTypeMethodByName(t *testing.T) {
	typ := reflect.TypeOf(reflectSafeFixture{})
	m, ok := SafeReflectTypeMethodByName(typ, "ValueMethod")
	if !ok || m.Name != "ValueMethod" {
		t.Fatalf("SafeReflectTypeMethodByName(ValueMethod) = %q, %v", m.Name, ok)
	}
	if _, ok := SafeReflectTypeMethodByName(typ, "Hidden"); ok {
		t.Fatal("unexported method reported as available")
	}
	if _, ok := SafeReflectTypeMethodByName(typ, ""); ok {
		t.Fatal("empty method name reported as available")
	}
	if _, ok := SafeReflectTypeMethodByName(nil, "ValueMethod"); ok {
		t.Fatal("nil type reported as available")
	}
}

func TestSafeReflectMethodByName(t *testing.T) {
	val := reflect.ValueOf(&reflectSafeFixture{})
	mv, ok := SafeReflectMethodByName(val, "PtrMethod")
	if !ok || !mv.IsValid() {
		t.Fatalf("SafeReflectMethodByName(PtrMethod) = %v, %v", mv, ok)
	}
	if got := mv.Call(nil)[0].String(); got != "ptr" {
		t.Fatalf("bound method result = %q, want ptr", got)
	}
	if _, ok := SafeReflectMethodByName(val, "Missing"); ok {
		t.Fatal("missing method reported as available")
	}
	if _, ok := SafeReflectMethodByName(reflect.Value{}, "PtrMethod"); ok {
		t.Fatal("invalid value reported as available")
	}
}

func TestSafeReflectValueMethodRecovers(t *testing.T) {
	val := reflect.ValueOf(reflectSafeFixture{})
	if _, ok := SafeReflectValueMethod(val, -1); ok {
		t.Fatal("negative index reported a method")
	}
	if _, ok := SafeReflectValueMethod(val, val.NumMethod()); ok {
		t.Fatal("out-of-range index reported a method")
	}
	mv, ok := SafeReflectValueMethod(val, 0)
	if !ok || !mv.IsValid() {
		t.Fatalf("SafeReflectValueMethod(0) = %v, %v", mv, ok)
	}

	// Interface method metadata must stay available.
	iface := reflect.TypeOf((*reflectSafeIface)(nil)).Elem()
	if n, ok := SafeReflectNumMethod(iface); !ok || n != 1 {
		t.Fatalf("SafeReflectNumMethod(iface) = %d, %v", n, ok)
	}
}
