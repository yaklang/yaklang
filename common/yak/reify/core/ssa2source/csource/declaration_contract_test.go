package csource

import (
	"strings"
	"testing"
)

func TestSharedViewCountsOnlyLiveWriters(t *testing.T) {
	e := &ssaEmitter{
		written:  map[int64]string{1: "v1", 2: "v1", 3: "v1", 4: "v4", 5: "v4"},
		live:     map[int64][]liveUse{1: {{}}, 2: {{}}, 4: {{}}, 5: {{}}},
		aliasIDs: map[int64]int64{2: 1},
	}
	got := e.sharedValueNames()
	if got["v1"] || !got["v4"] {
		t.Fatalf("dead and aliased definitions are not additional writers: %v", got)
	}
}

func TestTempDeclarationUsesBodyPlan(t *testing.T) {
	e := &ssaEmitter{
		written:       map[int64]string{3: "v3", 8: "v3", 9: "v9"},
		declNameTypes: map[string]*CType{"v3": {Kind: TypePointer, Elem: signedType(1)}},
	}
	e.body.WriteString("    v9 = *v3;\n")
	e.writeTempDeclarations()
	if text := e.out.String(); !strings.Contains(text, "int8_t *v3;") || !strings.Contains(text, "uint64_t v9;") {
		t.Fatalf("declarations disagree with body plan:\n%s", text)
	}
	if got := CTypeName(e.declaredType("v9")); got != "uint64_t" {
		t.Fatalf("unplanned temporary: got %s", got)
	}
}

func TestPointerAssignmentFromLiteralAddress(t *testing.T) {
	e := &ssaEmitter{declNameTypes: map[string]*CType{"v1": {Kind: TypePointer, Bits: 64, Size: 8}}}
	for in, want := range map[string]string{
		"v1 = 0x1234ULL;": "v1 = (void *)(0x1234ULL);",
		"v1 = 0;":         "v1 = 0;",
		"v1 = 0x0ULL;":    "v1 = 0x0ULL;",
	} {
		if got := e.repairAssignment(in); got != want {
			t.Errorf("repairAssignment(%q) = %q, want %q", in, got, want)
		}
	}
}
