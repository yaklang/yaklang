package structrecover

import "testing"

func TestNormalizeZendStringRemovesDisplacedLen(t *testing.T) {
	layout := &Struct{Fields: []Field{
		{Offset: 8, Size: 8, Kind: KindInt},
		{Offset: 17, Size: 8, Kind: KindInt},
	}}
	if !normalizeZendString(layout, 8) {
		t.Fatalf("zend_string header not recognized: %+v", layout.Fields)
	}
	want := map[int64]int64{0: 8, 8: 8, 16: 8, 24: 1}
	if len(layout.Fields) != len(want) || layout.Size != 32 {
		t.Fatalf("unexpected zend_string layout: %+v size=%d", layout.Fields, layout.Size)
	}
	for _, field := range layout.Fields {
		if want[field.Offset] != field.Size {
			t.Fatalf("field %d has size %d, want %d", field.Offset, field.Size, want[field.Offset])
		}
	}
}

func TestNormalizeZendStringLeavesBufferPointer(t *testing.T) {
	layout := &Struct{Size: 24, Fields: []Field{
		{Offset: 0, Size: 8, Kind: KindInt},
		{Offset: 8, Size: 8, Kind: KindPointer},
		{Offset: 16, Size: 8, Kind: KindInt},
	}}
	if normalizeZendString(layout, 8) || layout.Size != 24 || len(layout.Fields) != 3 {
		t.Fatalf("buffer pointer mistaken for a hash: %+v", layout)
	}
}

func TestNormalizeZendStringLeavesSlice(t *testing.T) {
	layout := &Struct{Fields: []Field{
		{Offset: 0, Size: 8, Kind: KindPointer},
		{Offset: 8, Size: 8, Kind: KindInt},
		{Offset: 16, Size: 8, Kind: KindInt},
	}}
	if normalizeZendString(layout, 8) {
		t.Fatalf("slice-like layout was treated as zend_string: %+v", layout.Fields)
	}
}
