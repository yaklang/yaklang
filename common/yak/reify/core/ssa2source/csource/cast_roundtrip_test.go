package csource

import (
	"strings"
	"testing"
)

func TestIntegerStorageKeepsOnlyFinalConversion(t *testing.T) {
	e := &ssaEmitter{p: &platform{pointerSize: 8}, declNameTypes: map[string]*CType{"v1": unsignedType(8)}}
	input := "    v1 = (void *)((p0 >> 1));"
	if got := e.repairAssignment(input); got != "    v1 = (uint64_t)((p0 >> 1));" {
		t.Fatal(got)
	}
	for _, s := range []string{"(void *)(p0) + (p1)", "(void *)(f(\"x\"))", "(int *)(x)", "(void *)(a) == (void *)(b)"} {
		if got := e.pointerBits(s); got != s {
			t.Fatalf("changed a composite or typed expression %q to %q", s, got)
		}
	}
	e.p.pointerSize = 4
	if got := e.repairAssignment(input); !strings.Contains(got, "(void *)") {
		t.Fatalf("lost a narrowing pointer conversion: %s", got)
	}
	if got := assignText(voidPointerCType(), voidPointerCType(), "(void *)(0)"); got != "0" {
		t.Fatal(got)
	}
}

func TestMaskedRegisterAddress(t *testing.T) {
	dst, ptr := unsignedType(8), voidPointerCType()
	for _, mask := range []string{"0xff", "0xffff", "0xffffffff"} {
		bits := "((uint64_t)(v1) & " + mask + "ULL)"
		text := "((uint8_t *)(" + bits + "))"
		if got := assignText(dst, ptr, text); got != bits {
			t.Fatalf("lost masked bits: %s", got)
		}
		if got := assignText(ptr, ptr, text); got != text {
			t.Fatalf("changed a pointer assignment: %s", got)
		}
	}
	for _, text := range []string{
		"((uint8_t *)(v1))",
		"((uint8_t *)((v1 & 0xffULL))) + ((uint8_t *)((v2 & 0xffULL)))",
		"((uint8_t *)((v1 & 0xffULL))) + 1",
		`((uint8_t *)((f("(") & 0xffULL)))`,
	} {
		if _, ok := maskedRegister(text); ok {
			t.Fatalf("accepted %q", text)
		}
	}
	ptr.Size = 4
	if got := assignText(dst, ptr, "((uint8_t *)((v1 & 0xffULL)))"); !strings.Contains(got, "(uint8_t *)") {
		t.Fatalf("lost the narrowing pointer conversion: %s", got)
	}
}
