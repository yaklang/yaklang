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
		"void *field_200;",
		"void *field_208;",
		"uint8_t pad_216[1336];",
		"int64_t field_1552;",
		"uint8_t pad_1560[1712];",
	} {
		if !strings.Contains(source, want) {
			t.Fatalf("Environment C lacks %q:\n%s", want, source)
		}
	}
}
