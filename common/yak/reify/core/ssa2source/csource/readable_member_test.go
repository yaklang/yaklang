package csource

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestReadableVoidPointerMemberInference(t *testing.T) {
	sub := &CType{Kind: TypeStruct, Name: "recovered_B"}
	p := testPlatform(t, core.ArchAMD64, 64)
	e := &ssaEmitter{
		readableC:               true,
		p:                       p,
		declNameTypes:           map[string]*CType{},
		readableStructPtrMacros: map[string]string{},
		model: &Model{Structs: map[string]*StructDef{
			"recovered_A": {Name: "recovered_A", Fields: []Field{{Name: "field_0x18_sub", Type: sub}}},
			"recovered_B": {Name: "recovered_B", Fields: []Field{{Name: "field_0x20_ptr", Type: p.pointerType()}}},
		}},
	}
	text := `static uint64_t f(struct recovered_A *p0) {
    void *v1 = 0;
    { void * __reify_lv = 0; memcpy(__reify_ptr(&__reify_lv), __reify_ptr(&(p0->field_0x18_sub)), 8); v1 = (__reify_lv); }
    return __reify_ptr_bits(v1.field_0x20_ptr);
}
`
	edits := collectReadableVoidPointerMemberEdits(e, text)
	if len(edits) != 1 {
		t.Fatalf("edits = %d, want 1", len(edits))
	}
	out := applyTextEditsForTest(text, edits)
	if !strings.Contains(out, "__reify_ptr_struct_recovered_B(v1)->field_0x20_ptr") {
		t.Fatalf("unexpected output:\n%s", out)
	}
}

func applyTextEditsForTest(s string, edits []textEdit) string {
	out := s
	for i := len(edits) - 1; i >= 0; i-- {
		e := edits[i]
		out = out[:e.start] + e.text + out[e.end:]
	}
	return out
}
