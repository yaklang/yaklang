package cpp

import (
	"strings"
	"testing"
)

func TestDemangleMethod(t *testing.T) {
	got := Demangle("_ZN4node11Environment6GetNowEv")
	if !strings.Contains(got, "node::Environment::GetNow") {
		t.Fatalf("Demangle = %q, want a node::Environment::GetNow signature", got)
	}
}

func TestDemangleMachOAndRust(t *testing.T) {
	if got := Demangle("__Z3foov"); got != "foo()" {
		t.Fatalf("Demangle(__Z3foov) = %q, want foo()", got)
	}
	const rustName = "_RNvCs15kBYyAo9fc_7mycrate3add"
	if got := Demangle(rustName); got != rustName {
		t.Fatalf("Demangle(v0) = %q, want the input unchanged", got)
	}
}

func TestDemangleKeepsPlainName(t *testing.T) {
	const name = "plain_c_function"
	if got := Demangle(name); got != name {
		t.Fatalf("Demangle(%q) = %q, want the input unchanged", name, got)
	}
}

func TestEncoded(t *testing.T) {
	cases := map[string]bool{
		"_ZN3Foo3barEv":      true,
		"__Z3foov":           true,
		"_RNvNtCs1_3foo3bar": true,
		"main":               false,
		"":                   false,
	}
	for name, want := range cases {
		if got := Encoded(name); got != want {
			t.Errorf("Encoded(%q) = %v, want %v", name, got, want)
		}
	}
}
