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
	if !strings.Contains(source, "} field_0x18_sub;") || !strings.Contains(source, "int64_t field_0x38_arr[5];") {
		t.Fatalf("nested C rendering missing:\n%s", source)
	}
}

func TestNestStructsRejectsFarTail(t *testing.T) {
	// The Heap view: a run at 224..272 followed by the next observed field at
	// 1784. The tail is far longer than the run, so it is padding, not a
	// nested member.
	layout := &Struct{Size: 2608, Interior: true, Fields: []Field{
		{Offset: 24, Size: 8, Kind: KindPointer},
		{Offset: 208, Size: 8, Kind: KindPointer},
		{Offset: 216, Size: 8, Kind: KindPointer},
		{Offset: 224, Size: 8, Kind: KindPointer},
		{Offset: 240, Size: 8, Kind: KindPointer},
		{Offset: 248, Size: 8, Kind: KindPointer},
		{Offset: 272, Size: 8, Kind: KindPointer},
		{Offset: 1784, Size: 8, Kind: KindPointer},
		{Offset: 2592, Size: 1, Kind: KindInt},
		{Offset: 2600, Size: 8, Kind: KindPointer},
	}}
	nestStructs([]*Struct{layout})
	for _, field := range layout.Fields {
		if field.Offset == 224 {
			if field.Size != 8 || field.Kind != KindPointer {
				t.Fatalf("offset 224 = %+v, want an 8-byte field", field)
			}
			return
		}
	}
	t.Fatalf("offset 224 disappeared: %+v", layout.Fields)
}
