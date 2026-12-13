package csource

import (
	"strings"
	"testing"
)

func TestMaskedRegisterSubscript(t *testing.T) {
	word := unsignedType(8)
	e := ssaEmitter{p: &platform{pointerSize: 8}, model: &Model{}, declNameTypes: map[string]*CType{
		"items": {Kind: TypePointer, Elem: word, Size: 8}, "n": word,
	}}
	for _, mask := range []string{"0xffULL", "0xffffULL", "0xffffffffULL"} {
		inner := "(n & " + mask + ")"
		index := "((uint8_t *)(" + inner + "))"
		info := addressInfo{base: "items", stride: 8, index: index}
		if got := e.memoryLvalue(info, word); got != "items["+inner+"]" {
			t.Fatalf("masked register used as pointer index: %s", got)
		}
		if got := e.indexText(index + " != 0"); got != index+" != 0" {
			t.Fatalf("changed comparison to %s", got)
		}
		e.p.pointerSize = 4
		if got := e.indexText(index); got != "((uintptr_t)("+index+"))" {
			t.Fatalf("lost narrow pointer conversion: %s", got)
		}
		e.p.pointerSize = 8
	}
}

func TestRecoveredOffsetDifference(t *testing.T) {
	// A library size may pass through a pointer-typed register before
	// subtraction. The restored offset must not become pointer distance.
	got := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  v2:ptr64 = read_register %rsi
  0x1002  v3:i64 = call @strlen, v2 [call]
  0x1003  v4:i64 = constant 0x1
  0x1004  v5:ptr64 = add v3, v4
  0x1005  v6:ptr64 = sub v1, v5
  0x1006  return v6`)
	if !strings.Contains(got, "(uint64_t)(p0) - (uint64_t)") || !strings.Contains(got, "strlen(p1)") {
		t.Fatalf("invalid offset subtraction:\n%s", got)
	}
}
