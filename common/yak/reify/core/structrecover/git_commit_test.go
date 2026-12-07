package structrecover

import (
	"strings"
	"testing"
)

func TestGitCommitLayout(t *testing.T) {
	layout := &Struct{Size: 72, Fields: []Field{
		{Offset: 0, Size: 8, Kind: KindPointer},
		{Offset: 8, Size: 8, Kind: KindInt},
		{Offset: 40, Size: 4, Kind: KindInt},
		{Offset: 48, Size: 8, Kind: KindInt},
		{Offset: 56, Size: 8, Kind: KindPointer},
		{Offset: 64, Size: 8, Kind: KindPointer},
	}}
	normalizeGitCommit([]*Struct{layout})
	if layout.Size != 80 {
		t.Fatalf("commit size = %d, want 80", layout.Size)
	}
	if len(layout.Fields) != 5 {
		t.Fatalf("commit fields = %+v, want object/date/parents/tree/index", layout.Fields)
	}
	if layout.Fields[3].Offset != 64 || layout.Fields[4].Offset != 72 {
		t.Fatalf("commit tail offsets = %+v", layout.Fields)
	}
	source := RenderC([]*Struct{layout})
	for _, want := range []string{
		"} object;",
		"int64_t date;",
		"struct commit_list *parents;",
		"struct tree *maybe_tree;",
		"uint32_t index;",
	} {
		if !strings.Contains(source, want) {
			t.Fatalf("commit C lacks %q:\n%s", want, source)
		}
	}
}
