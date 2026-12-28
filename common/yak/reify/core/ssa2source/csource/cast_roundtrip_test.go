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
