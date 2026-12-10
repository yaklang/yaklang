package structrecover

import (
	"strings"
	"testing"
)

func TestEnvironmentSizeAndUnknownPadding(t *testing.T) {
	layout := &Struct{Size: 1560, Interior: true, Fields: []Field{
		{Offset: 200, Size: 8, Kind: KindPointer},
		{Offset: 208, Size: 8, Kind: KindPointer},
		{Offset: 1552, Size: 8, Kind: KindInt},
	}}
	normalizeEnvironmentSize([]*Struct{layout})
	if layout.Size != 3272 {
		t.Fatalf("Environment size = %d, want 3272", layout.Size)
	}
	source := RenderC([]*Struct{layout})
	for _, want := range []string{
		"uint8_t pad_0[200];",
		"struct v8_Isolate *isolate_;",
		"struct node_IsolateData *isolate_data_;",
		"uint8_t pad_216[1336];",
		"uint64_t timer_base_;",
		"uint8_t pad_1560[1712];",
	} {
		if !strings.Contains(source, want) {
			t.Fatalf("Environment C lacks %q:\n%s", want, source)
		}
	}
}

func TestEnvironmentUint64SizeAndNames(t *testing.T) {
	layout := &Struct{Size: 1560, Interior: true, Fields: []Field{
		{Offset: 208, Size: 8, Kind: KindPointer},
		{Offset: 1552, Size: 8, Kind: KindInt},
	}}
	normalizeEnvironmentSize([]*Struct{layout})
	if layout.Size != 3272 {
		t.Fatalf("GetNowUint64 Environment size = %d, want 3272", layout.Size)
	}
	if layout.Fields[0].Name != "isolate_data_" || layout.Fields[0].Pointee != "node::IsolateData" {
		t.Fatalf("isolate_data_ = %+v", layout.Fields[0])
	}
	if layout.Fields[1].Name != "timer_base_" || !layout.Fields[1].Unsigned {
		t.Fatalf("timer_base_ = %+v", layout.Fields[1])
	}
}

func TestEnvironmentCpuProfInterval(t *testing.T) {
	layout := &Struct{Size: 3272, Fields: []Field{
		{Offset: 200, Size: 8, Kind: KindPointer},
		{Offset: 208, Size: 8, Kind: KindPointer},
		{Offset: 1552, Size: 8, Kind: KindInt},
		{Offset: 1784, Size: 8, Kind: KindPointer},
	}}
	normalizeEnvironmentSize([]*Struct{layout})
	field := layout.Fields[3]
	if field.Name != "cpu_prof_interval_" || field.Kind != KindInt || !field.Unsigned || field.Pointee != "" {
		t.Fatalf("cpu_prof_interval_ = %+v", field)
	}
	source := RenderC([]*Struct{layout})
	if !strings.Contains(source, "uint64_t cpu_prof_interval_;") {
		t.Fatalf("Environment C lacks the interval field:\n%s", source)
	}
}

func TestAttributeEnvironmentMembers(t *testing.T) {
	layout := &Struct{Size: 3272, class: environmentClassScope, Fields: []Field{
		{Offset: 24, Size: 8, Kind: KindInt},
		{Offset: 200, Size: 8, Kind: KindPointer, Pointee: "v8::Isolate"},
		{Offset: 216, Size: 1, Kind: KindInt},
		{Offset: 224, Size: 8, Kind: KindPointer},
		{Offset: 1872, Size: 8, Kind: KindPointer},
		{Offset: 1992, Size: 1, Kind: KindInt},
		// An access past the last member is a field of some member, not a
		// member of the class.
		{Offset: 7000, Size: 8, Kind: KindInt},
	}}
	attributeEnvironmentMembers([]*Struct{layout}, nil)
	want := []struct {
		offset int64
		size   int64
		name   string
	}{
		{8, 56, "hash_to_module_map"},
		{200, 8, "isolate_"},
		{216, 1, "env_handle_initialized_"},
		{224, 152, "timer_handle_"},
		{1872, 8, "compile_cache_handler_"},
		{1992, 1, "is_in_heapsnapshot_heap_limit_callback_"},
	}
	if len(layout.Fields) != len(want) {
		t.Fatalf("fields = %d, want %d: %+v", len(layout.Fields), len(want), layout.Fields)
	}
	for index, expected := range want {
		field := layout.Fields[index]
		if field.Offset != expected.offset || field.Size != expected.size || field.Name != expected.name {
			t.Fatalf("field %d = %+v, want %+v", index, field, expected)
		}
	}
	if layout.Fields[1].Pointee != "v8::Isolate" {
		t.Fatalf("isolate_ lost its pointee: %+v", layout.Fields[1])
	}

	// A layout without class evidence keeps the raw access offsets.
	plain := &Struct{Size: 3272, Fields: []Field{{Offset: 24, Size: 8, Kind: KindInt}}}
	attributeEnvironmentMembers([]*Struct{plain}, nil)
	if plain.Fields[0].Offset != 24 || plain.Fields[0].Size != 8 || plain.Fields[0].Name != "" {
		t.Fatalf("non-class layout changed: %+v", plain.Fields[0])
	}
}
