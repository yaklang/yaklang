package php

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func assertValidPHP(t *testing.T, n Node) {
	t.Helper()
	if len(n) == 0 {
		t.Fatal("serialized node is empty")
	}
	if err := validatePHP([]byte(n)); err != nil {
		t.Fatalf("invalid PHP serialization %q: %v", string(n), err)
	}
}

func TestSerializeScalars(t *testing.T) {
	cases := []struct {
		name string
		node Node
		want string
	}{
		{"null", Null(), "N;"},
		{"bool true", Bool(true), "b:1;"},
		{"bool false", Bool(false), "b:0;"},
		{"int positive", Int(42), "i:42;"},
		{"int negative", Int(-7), "i:-7;"},
		{"int zero", Int(0), "i:0;"},
		{"float fraction", Float(1.5), "d:1.5;"},
		{"float integer", Float(3), "d:3;"},
		{"float negative", Float(-0.25), "d:-0.25;"},
		{"string ascii", Str("hello"), `s:5:"hello";`},
		{"string empty", Str(""), `s:0:"";`},
		{"string utf8", Str("世界"), `s:6:"世界";`},
		{"string with NUL", Str("a\x00b"), "s:3:\"a\x00b\";"},
		{"ref", Ref(2), "r:2;"},
		{"ref binding", RefBinding(4), "R:4;"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := string(tc.node); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
			assertValidPHP(t, tc.node)
		})
	}
}

func TestSerializeEnum(t *testing.T) {
	class, kase := "Monolog\\Level", "Debug"
	got := string(Enum(class, kase))
	full := class + ":" + kase
	want := fmt.Sprintf(`E:%d:"%s";`, len(full), full)
	if got != want {
		t.Errorf("Enum() = %q, want %q", got, want)
	}
	assertValidPHP(t, Enum(class, kase))
}

func TestSerializeStringByteLength(t *testing.T) {
	cases := []string{
		"",
		"ascii",
		"héllo",
		"世界",
		"héllo世界",
		"emoji-😀",
		"nul\x00inside",
	}
	for _, s := range cases {
		got := string(Str(s))
		want := fmt.Sprintf(`s:%d:"%s";`, len([]byte(s)), s)
		if got != want {
			t.Errorf("Str(%q) = %q, want %q (byte length, not rune length)", s, got, want)
		}
		assertValidPHP(t, Str(s))
	}

	// Rune count differs from byte count for this string; make sure the
	// serialized length tracks bytes.
	s := "世界"
	if len([]byte(s)) == len([]rune(s)) {
		t.Fatalf("test string %q does not exercise multi-byte length", s)
	}
	if !strings.Contains(string(Str(s)), `s:6:`) {
		t.Errorf("Str(%q) did not use 6-byte length: %s", s, Str(s))
	}
}

func TestSerializeVisibilityNames(t *testing.T) {
	if got, want := Protected("name"), "\x00*\x00name"; got != want {
		t.Errorf("Protected() = %q, want %q", got, want)
	}
	if got, want := Private("Demo\\Class", "name"), "\x00Demo\\Class\x00name"; got != want {
		t.Errorf("Private() = %q, want %q", got, want)
	}

	protected := Str(Protected("name"))
	if want := fmt.Sprintf("s:%d:\"%s\";", len(Protected("name")), Protected("name")); string(protected) != want {
		t.Errorf("Str(Protected(name)) = %q, want %q", protected, want)
	}
	private := Str(Private("Demo\\Class", "name"))
	if want := fmt.Sprintf("s:%d:\"%s\";", len(Private("Demo\\Class", "name")), Private("Demo\\Class", "name")); string(private) != want {
		t.Errorf("Str(Private(...)) = %q, want %q", private, want)
	}
	assertValidPHP(t, protected)
	assertValidPHP(t, private)

	if !bytes.Contains([]byte(protected), []byte("\x00*\x00name")) {
		t.Error("protected property name lost NUL ' * ' NUL prefix")
	}
	if !bytes.Contains([]byte(private), []byte("\x00Demo\\Class\x00name")) {
		t.Error("private property name lost NUL class NUL prefix")
	}
}

func TestSerializeArrayOf(t *testing.T) {
	arr := ArrayOf(
		Entry(Str("a"), Int(1)),
		Entry(Int(2), Str("b")),
	)
	want := `a:2:{s:1:"a";i:1;i:2;s:1:"b";}`
	if got := string(arr); got != want {
		t.Errorf("ArrayOf() = %q, want %q", got, want)
	}
	assertValidPHP(t, arr)

	empty := ArrayOf()
	if got, want := string(empty), "a:0:{}"; got != want {
		t.Errorf("ArrayOf() empty = %q, want %q", got, want)
	}
	assertValidPHP(t, empty)

	nested := ArrayOf(Entry(Str("outer"), ArrayOf(Entry(Str("inner"), Bool(true)))))
	if got, want := string(nested), `a:1:{s:5:"outer";a:1:{s:5:"inner";b:1;}}`; got != want {
		t.Errorf("nested ArrayOf() = %q, want %q", got, want)
	}
	assertValidPHP(t, nested)
}

func TestSerializeObjectAndProps(t *testing.T) {
	obj := Object("Demo\\Class",
		Pub("pub", Str("v1")),
		Prot("prot", Int(2)),
		Priv("Demo\\Class", "priv", Bool(true)),
		IndexedProp(0, Null()),
	)
	assertValidPHP(t, obj)

	classLen := len("Demo\\Class")
	if !bytes.HasPrefix([]byte(obj), []byte(fmt.Sprintf("O:%d:\"Demo\\Class\":4:{", classLen))) {
		t.Errorf("Object() has wrong header: %q", obj)
	}
	for _, want := range []string{
		`s:3:"pub";s:2:"v1";`,
		"s:7:\"\x00*\x00prot\";i:2;",
		"s:16:\"\x00Demo\\Class\x00priv\";b:1;",
		`i:0;N;`,
	} {
		if !bytes.Contains([]byte(obj), []byte(want)) {
			t.Errorf("Object() missing %q: %q", want, obj)
		}
	}
	if !bytes.HasSuffix([]byte(obj), []byte("}")) {
		t.Errorf("Object() does not end with '}': %q", obj)
	}

	empty := Object("Foo")
	if got, want := string(empty), `O:3:"Foo":0:{}`; got != want {
		t.Errorf("empty Object() = %q, want %q", got, want)
	}
	assertValidPHP(t, empty)
}

func TestSerializeObjectRepeatedPropertyOrder(t *testing.T) {
	obj := Object("Order",
		Pub("z", Int(1)),
		Prot("a", Int(2)),
		Priv("Order", "m", Int(3)),
	)
	got := string(obj)
	z := strings.Index(got, `s:1:"z"`)
	a := strings.Index(got, "\x00*\x00a")
	m := strings.Index(got, "\x00Order\x00m")
	if z < 0 || a < 0 || m < 0 {
		t.Fatalf("missing properties in %q", got)
	}
	if !(z < a && a < m) {
		t.Errorf("property declaration order not preserved: z=%d a=%d m=%d", z, a, m)
	}
}

func TestSerializeCustom(t *testing.T) {
	payload := []byte("raw\x00payload")
	got := string(Custom("MyClass", payload))
	want := fmt.Sprintf(`C:%d:"MyClass":%d:{%s}`, len("MyClass"), len(payload), payload)
	if got != want {
		t.Errorf("Custom() = %q, want %q", got, want)
	}
	assertValidPHP(t, Custom("MyClass", payload))

	nested := Custom("Outer", []byte(Object("Inner", Pub("x", Int(1)))))
	assertValidPHP(t, nested)
	if !bytes.Contains([]byte(nested), []byte(`O:5:"Inner":1:{s:1:"x";i:1;}`)) {
		t.Errorf("Custom() nested object payload lost: %q", nested)
	}
}

func TestSerializeRefsAndBindings(t *testing.T) {
	node := Object("Refs",
		Prot("value", Str("v")),
		Prot("same", Ref(2)),
		Prot("bound", RefBinding(2)),
	)
	assertValidPHP(t, node)
	if !bytes.Contains([]byte(node), []byte("r:2;")) || !bytes.Contains([]byte(node), []byte("R:2;")) {
		t.Errorf("references missing from %q", node)
	}

	arr := ArrayOf(Entry(Str("a"), Ref(1)), Entry(Str("b"), RefBinding(1)))
	assertValidPHP(t, arr)
	if got, want := string(arr), `a:2:{s:1:"a";r:1;s:1:"b";R:1;}`; got != want {
		t.Errorf("reference array = %q, want %q", got, want)
	}
}

func TestDumpReturnsNodeBytes(t *testing.T) {
	node := Object("Foo", Pub("x", Int(1)))
	if got, want := Dump(node), []byte(node); !bytes.Equal(got, want) {
		t.Errorf("Dump(node) = %q, want %q", got, want)
	}
	if Dump(Null())[0] != 'N' {
		t.Error("Dump(Null()) did not preserve bytes")
	}
}
