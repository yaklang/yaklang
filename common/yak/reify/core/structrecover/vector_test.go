package structrecover

import "testing"

// A C struct copy has no member table: the SIMD words are the members. The
// known struct stat layout drops them, so the scalar ABI table is unchanged.
func TestVectorFieldsAreDroppedBeforeStatNormalization(t *testing.T) {
	layout := &Struct{Size: 208, Fields: []Field{
		{Offset: 0, Size: 8, Kind: KindPointer},
		{Offset: 8, Size: 8, Kind: KindInt, vector: true},
		{Offset: 16, Size: 8, Kind: KindInt, vector: true},
		{Offset: 24, Size: 144, Kind: KindStruct},
	}}
	normalizeFileinfoStat([]*Struct{layout})
	for _, field := range layout.Fields {
		if field.vector {
			t.Fatalf("vector field survived normalization: %+v", field)
		}
	}
	if len(layout.Fields) != 2 {
		t.Fatalf("fields = %+v, want the scalar table", layout.Fields)
	}
	nested := layout.Fields[1].Nested
	if layout.Fields[1].Name != "stat" || nested == nil || len(nested.Fields) == 0 {
		t.Fatalf("stat table not named: %+v", layout.Fields[1])
	}
}

func TestRefineKeepsVectorWords(t *testing.T) {
	layout := &Struct{Size: 32, Fields: []Field{
		{Offset: 0, Size: 8, Kind: KindInt, vector: true},
		{Offset: 8, Size: 8, Kind: KindInt, vector: true},
		{Offset: 16, Size: 8, Kind: KindInt, vector: true},
		{Offset: 24, Size: 8, Kind: KindInt, vector: true},
	}}
	refine([]*Struct{layout}, 8, nil)
	if len(layout.Fields) != 4 {
		t.Fatalf("vector words folded: %+v", layout.Fields)
	}
	for _, field := range layout.Fields {
		if field.Size != 8 {
			t.Fatalf("field %d size = %d, want 8", field.Offset, field.Size)
		}
	}
}

func TestScalarRunStillFoldsIntoArray(t *testing.T) {
	layout := &Struct{Size: 32, Fields: []Field{
		{Offset: 0, Size: 8, Kind: KindInt},
		{Offset: 8, Size: 8, Kind: KindInt},
		{Offset: 16, Size: 8, Kind: KindInt},
		{Offset: 24, Size: 8, Kind: KindInt},
	}}
	refine([]*Struct{layout}, 8, nil)
	if len(layout.Fields) != 1 || layout.Fields[0].Kind != KindArray {
		t.Fatalf("scalar run = %+v, want one array", layout.Fields)
	}
}
