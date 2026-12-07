package structrecover

import (
	"strings"
	"testing"
)

func TestNestStatLayout(t *testing.T) {
	layout := &Struct{Size: 208, Fields: []Field{
		{Offset: 0, Size: 8, Kind: KindPointer},
		{Offset: 8, Size: 8, Kind: KindInt},
		{Offset: 16, Size: 8, Kind: KindInt},
		{Offset: 24, Size: 4, Kind: KindInt},
		{Offset: 28, Size: 8, Kind: KindInt},
		{Offset: 40, Size: 8, Kind: KindPointer},
		{Offset: 48, Size: 8, Kind: KindArray},
		{Offset: 72, Size: 8, Kind: KindPointer},
		{Offset: 80, Size: 8, Kind: KindArray, Count: 5},
		{Offset: 168, Size: 4, Kind: KindInt},
		{Offset: 196, Size: 4, Kind: KindInt},
		{Offset: 200, Size: 8, Kind: KindInt},
	}}
	nestStructs([]*Struct{layout})
	if len(layout.Fields) != 7 {
		t.Fatalf("outer field count = %d, want 7: %+v", len(layout.Fields), layout.Fields)
	}
	var nested *Field
	for index := range layout.Fields {
		if layout.Fields[index].Offset == 24 {
			nested = &layout.Fields[index]
			break
		}
	}
	if nested == nil || nested.Kind != KindStruct || nested.Size != 144 || nested.Nested == nil {
		t.Fatalf("offset 24 is not a 144-byte nested aggregate: %+v", nested)
	}
	want := []int64{0, 4, 16, 24, 48, 56}
	if len(nested.Nested.Fields) != len(want) {
		t.Fatalf("nested field count = %d, want %d: %+v", len(nested.Nested.Fields), len(want), nested.Nested.Fields)
	}
	for index, offset := range want {
		if nested.Nested.Fields[index].Offset != offset {
			t.Fatalf("nested field %d offset = %d, want %d", index, nested.Nested.Fields[index].Offset, offset)
		}
	}
	source := RenderC([]*Struct{layout})
	if !strings.Contains(source, "} field_24;") || !strings.Contains(source, "int64_t field_56[5];") {
		t.Fatalf("nested C rendering missing:\n%s", source)
	}
}
