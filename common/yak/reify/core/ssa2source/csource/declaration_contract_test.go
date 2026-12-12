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

func TestMemberAccessUsesDeclaredStructPointer(t *testing.T) {
	row := &CType{Kind: TypePointer, Elem: &CType{Kind: TypeStruct, Name: "row", Size: 8}, Size: 8}
	other := &CType{Kind: TypePointer, Elem: &CType{Kind: TypeStruct, Name: "other", Size: 8}, Size: 8}
	for _, tc := range []struct {
		name     string
		declared *CType
		want     string
	}{
		{"same", row, "v8"},
		{"different", other, "((struct row *)(v8))"},
		{"generic", voidPointerCType(), "((struct row *)(v8))"},
		{"integer", unsignedType(8), "((struct row *)(v8))"},
		{"unknown", nil, "((struct row *)(v8))"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := &ssaEmitter{
				declNameTypes: map[string]*CType{"v8": tc.declared},
				model: &Model{
					Recovered: map[int64]*CType{8: row},
					Structs:   map[string]*StructDef{"row": {Name: "row", Size: 8, Fields: []Field{{Name: "count", Type: unsignedType(8), Size: 8}}}},
				},
			}
			info := addressInfo{id: 8, base: "v8", baseType: row}
			if got := e.lvalue(info, unsignedType(8)); got != tc.want+"->count" {
				t.Errorf("member on %s: %s", tc.name, got)
			}
			info.index = "1"
			info.stride = 8
			if got := e.lvalue(info, unsignedType(8)); got != tc.want+"[1].count" {
				t.Errorf("indexed member on %s: %s", tc.name, got)
			}
			e.params = []*Local{{Name: "v8", Type: tc.declared}}
			if got := e.lvalue(info, unsignedType(8)); got != tc.want+"[1].count" {
				t.Errorf("indexed parameter on %s: %s", tc.name, got)
			}
		})
	}
}

func TestNarrowPointerRegisterAtAddressWidth(t *testing.T) {
	p := &CType{Kind: TypePointer, Size: 8}
	for _, tc := range []struct {
		width int64
		to    *CType
		want  string
	}{
		{8, signedType(4), "(int32_t)(uintptr_t)(p0)"},
		{8, unsignedType(1), "(uint8_t)(uintptr_t)(p0)"},
		{8, unsignedType(8), "(uint64_t)(p0)"},
		{4, unsignedType(4), "(uint32_t)(p0)"},
		{4, unsignedType(2), "(uint16_t)(uintptr_t)(p0)"},
	} {
		p.Size = tc.width
		if got := explicitCastText(tc.to, p, "p0"); got != tc.want {
			t.Errorf("pointer size %d: got %s, want %s", tc.width, got, tc.want)
		}
	}
}
