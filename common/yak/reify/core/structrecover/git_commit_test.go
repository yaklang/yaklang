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

// A caller that zeroes or copies struct commit with 16-byte moves leaves
// 8-byte machine words over the object. The words are real writes, and the
// ABI table supplies the member types the SIMD move cannot express.
func TestGitCommitLayoutFromSIMDCopy(t *testing.T) {
	var fields []Field
	for offset := int64(0); offset <= 72; offset += 8 {
		fields = append(fields, Field{Offset: offset, Size: 8, Kind: KindInt, vector: true})
	}
	layout := &Struct{Size: 80, Fields: fields, Union: true}
	normalizeGitCommit([]*Struct{layout})
	if layout.Size != 80 || layout.Union {
		t.Fatalf("commit = size %d union %v, want 80 and no union", layout.Size, layout.Union)
	}
	if len(layout.Fields) != 5 {
		t.Fatalf("commit fields = %+v, want object/date/parents/tree/index", layout.Fields)
	}
	parents := layout.Fields[2]
	tree := layout.Fields[3]
	index := layout.Fields[4]
	if parents.Offset != 56 || parents.Kind != KindPointer || parents.Pointee != "struct commit_list" {
		t.Fatalf("parents = %+v", parents)
	}
	if tree.Offset != 64 || tree.Kind != KindPointer || tree.Pointee != "struct tree" {
		t.Fatalf("maybe_tree = %+v", tree)
	}
	if index.Offset != 72 || index.Size != 4 || !index.Unsigned {
		t.Fatalf("index = %+v", index)
	}
}
