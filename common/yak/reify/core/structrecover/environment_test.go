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
