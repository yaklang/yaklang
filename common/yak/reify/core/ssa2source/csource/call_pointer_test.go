package csource

import (
	"strings"
	"testing"
)

func TestPointerLoadArgument(t *testing.T) {
	text := renderCallOrder(t, `  0x1001  v2:ptr64 = load v1 [read_memory]
  0x1002  call @free, v2 [call]
  0x1003  return`)
	if !strings.Contains(text, "free(v") || !strings.Contains(text, "->field_0x0_ptr);") {
		t.Fatalf("expected a single typed pointer read:\n%s", text)
	}
}

func TestPlainCharPointerArgument(t *testing.T) {
	ptr := func(elem *CType) *CType { return &CType{Kind: TypePointer, Size: 8, Elem: elem} }
	to := ptr(&CType{Kind: TypeChar})
	actual := ptr(&CType{Kind: TypeChar, Size: 1, Bits: 8})
	e := &ssaEmitter{declNameTypes: map[string]*CType{"s": actual, "bytes": ptr(unsignedType(1))}}
	if got := e.callArgument(to, actual, "s"); got != "s" {
		t.Fatalf("plain char: %s", got)
	}
	if got := e.callArgument(to, ptr(unsignedType(1)), "bytes"); got == "bytes" {
		t.Fatal("lost byte pointer conversion")
	}
	if got := e.callArgument(to, actual, "(&(node->name))"); got == "(&(node->name))" {
		t.Fatal("lost pointer-to-array conversion")
	}
}
