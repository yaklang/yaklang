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
