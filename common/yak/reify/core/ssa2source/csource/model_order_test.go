package csource

import (
	"slices"
	"testing"
)

func TestStructOrderIncludesDependenciesOnce(t *testing.T) {
	model := &Model{Structs: map[string]*StructDef{
		"B": {Name: "B"},
		"C": {Name: "C", Fields: []Field{{Type: &CType{Kind: TypePointer, Elem: &CType{Kind: TypeStruct, Name: "A"}}}}},
		"A": {Name: "A", Fields: []Field{{Type: &CType{Kind: TypeArray, Elem: &CType{Kind: TypeStruct, Name: "C"}}}}},
	}}
	for range 2 {
		model.finishOrder()
		if !slices.Equal(model.Order, []string{"C", "A", "B"}) {
			t.Fatalf("unexpected struct order %v", model.Order)
		}
	}
}
