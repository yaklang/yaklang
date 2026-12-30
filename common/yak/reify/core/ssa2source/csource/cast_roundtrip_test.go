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

func TestNarrowIntegerPointerConversion(t *testing.T) {
	ptr := voidPointerCType()
	for _, n := range []int64{1, 2, 4} {
		for _, typ := range []*CType{signedType(n), unsignedType(n)} {
			const want = "(void *)(uintptr_t)(v1)"
			if got := assignText(ptr, typ, "v1"); got != want {
				t.Fatalf("assigned %s as %s", CTypeName(typ), got)
			}
			if got := castText(ptr, typ, "v1"); got != want {
				t.Fatalf("converted %s as %s", CTypeName(typ), got)
			}
		}
	}
	if got := assignText(ptr, unsignedType(8), "v1"); got != "(void *)(v1)" {
		t.Fatalf("widened an existing address: %s", got)
	}
	if got := assignText(ptr, unsignedType(1), "0"); got != "0" {
		t.Fatalf("widened a null pointer constant: %s", got)
	}

	const addr = "((uint8_t *)((v1 & 0xffffffffULL)))"
	const want = "(int32_t)((v1 & 0xffffffffULL))"
	if got := (&ssaEmitter{}).callArgText(signedType(4), ptr, addr, nil); got != want {
		t.Fatalf("argument lost the signed conversion: %s", got)
	}
	if got := castText(signedType(4), ptr, addr); got != want {
		t.Fatalf("cast lost the signed conversion: %s", got)
	}
}

func TestRegisterPointerRoundTrip(t *testing.T) {
	e := &ssaEmitter{p: &platform{pointerSize: 8}, declNameTypes: map[string]*CType{
		"v1": voidPointerCType(), "p0": voidPointerCType(), "v2": unsignedType(8),
		"v3": {Kind: TypePointer, Size: 8, Elem: signedType(4)},
	}}
	for _, text := range []string{
		"v1 = (void *)((uint64_t)(p0));",
		"v1 = (void *)((uintptr_t)(p0));",
		"v1 = (void *)(uintptr_t)(p0);",
	} {
		if got := e.repairAssignment(text); got != "v1 = p0;" {
			t.Errorf("unexpected pointer copy %s", got)
		}
	}
	for _, text := range []string{
		"v1 = (void *)((uint32_t)(p0));",
		"v1 = (void *)((uint64_t)(v2));",
		"v1 = (void *)((uint64_t)(p0) + 1);",
		"v1 = (void *)((uint64_t)(f()));",
		"v3 = (void *)((uint64_t)(p0));",
	} {
		if got := e.repairAssignment(text); got != text {
			t.Errorf("lost conversion %s -> %s", text, got)
		}
	}
}

func TestPointerViewedAsRegister(t *testing.T) {
	ptr := voidPointerCType()
	for _, tc := range []struct {
		to       *CType
		in, want string
	}{
		{unsignedType(8), "(void *)(0x200ULL)", "0x200ULL"},
		{unsignedType(4), "(void *)(0x28ULL)", "0x28U"},
		{unsignedType(8), "(void *)((v1 >> 1))", "(uint64_t)((v1 >> 1))"},
		{unsignedType(8), "(void *)(uintptr_t)((uint32_t)(v1))", "(uintptr_t)((uint32_t)(v1))"},
		{unsignedType(4), "(void *)(0x100000000ULL)", "(uint32_t)(uintptr_t)((void *)(0x100000000ULL))"},
		{signedType(4), "(void *)(0xffffffffULL)", "(int32_t)(uintptr_t)((void *)(0xffffffffULL))"},
		{unsignedType(8), "(void *)(v1) + (v2)", "(uint64_t)((void *)(v1) + (v2))"},
	} {
		if got := (&ssaEmitter{}).callArgText(tc.to, ptr, tc.in, nil); got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.in, got, tc.want)
		}
	}
	ptr.Size = 4
	if got := assignText(unsignedType(8), ptr, "(void *)(0x100000000ULL)"); !strings.Contains(got, "(void *)") {
		t.Fatalf("elided pointer narrowing: %s", got)
	}
}
