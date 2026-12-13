package csource

import (
	"strings"
	"testing"
)

func TestPointerSlotPreservesAccessWidth(t *testing.T) {
	row := &CType{Kind: TypeStruct, Name: "row", Size: 8}
	ptr := &CType{Kind: TypePointer, Elem: row, Size: 8}
	slot := &CType{Kind: TypePointer, Elem: ptr, Size: 8}
	byteType := unsignedType(1)
	e := ssaEmitter{p: &platform{pointerSize: 8},
		model: &Model{Structs: map[string]*StructDef{
			"row": {Name: "row", Size: 8, Fields: []Field{{Name: "value", Type: unsignedType(8), Offset: 0, Size: 8}}},
		}},
		declNameTypes: map[string]*CType{"cursor": slot, "rowp": ptr},
	}
	for _, offset := range []int64{0, 1} {
		info := addressInfo{base: "cursor", baseType: slot, disp: offset}
		got := e.memoryLvalue(info, byteType)
		if strings.Contains(got, "->") || !strings.Contains(got, "uint8_t") || e.lvalueType(info, byteType) != byteType {
			t.Fatalf("byte at offset %d became a field of an indirect object: %s", offset, got)
		}
	}
	info := addressInfo{base: "rowp", baseType: ptr}
	if got := e.memoryLvalue(info, unsignedType(8)); got != "rowp->value" {
		t.Fatalf("lost direct field: %s", got)
	}
}
