package csource

import (
	"strings"
	"testing"
)

func TestReadableCastEdits(t *testing.T) {
	e := &ssaEmitter{
		p:         &platform{pointerSize: 8, bits: 64},
		readableC: true,
		declNameTypes: map[string]*CType{
			"v1": unsignedType(4),
			"v2": signedType(4),
			"v3": &CType{Kind: TypePointer, Bits: 64, Size: 8, Alias: "void *"},
			"v4": unsignedType(8),
		},
	}
	text := `void f(void) {
    if ((uint32_t)(v1) >= 3) { v5 = (uint32_t)((v1)); }
    v6 = (int32_t)(v2);
    v7 = (uint64_t)(v3);
    v8 = (uint32_t)(v3);
    v9 = (uint64_t)((v4));
    v10 = (uint32_t)((__reify_load_u32(v1)));
    v11 = (uint64_t)(__reify_load_u32(v1));
    v12 = (uint32_t)((__reify_load_u32(v1)) >> 1);
}`
	edits := collectReadableCastEdits(e, text)
	out := applyTextEdits(text, edits)
	for _, want := range []string{
		"if (v1 >= 3) { v5 = v1; }",
		"v6 = v2;",
		"v7 = __reify_ptr_bits(v3);",
		"v8 = __reify_ptr_bits32(v3);",
		"v9 = v4;",
		"v10 = __reify_load_u32(v1);",
		"v11 = (uint64_t)(__reify_load_u32(v1));",
		"v12 = (uint32_t)((__reify_load_u32(v1)) >> 1);",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestReadableCastEditsFromRenderedDecls(t *testing.T) {
	e := &ssaEmitter{p: &platform{pointerSize: 8, bits: 64}, readableC: true}
	text := `static uint64_t reify_sub_0x10(struct recovered_0x8 *p0, void *p1) {
    uint64_t v1 = 0;
    uint32_t v2 = 0, *p2 = 0;
    void *v3 = 0, *v4 = 0;
    v1 = (uint64_t)(v3);
    v2 = (uint32_t)(v2);
    v3 = (uint64_t)(p1);
    v5 = (uint64_t)(p0);
    v6 = (uint32_t)(p2);
    (uint64_t)(0);
}
`
	edits := collectReadableCastEdits(e, text)
	out := applyTextEdits(text, edits)
	for _, want := range []string{
		"v1 = __reify_ptr_bits(v3);",
		"v2 = v2;",
		"v3 = __reify_ptr_bits(p1);",
		"v5 = __reify_ptr_bits(p0);",
		"v6 = __reify_ptr_bits32(p2);",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestReadablePointerExpressionCastEdits(t *testing.T) {
	e := &ssaEmitter{p: &platform{pointerSize: 8, bits: 64}, readableC: true}
	text := `static uint64_t reify_sub_0x10(struct recovered_0x8 *p0, uint8_t *frame) {
    uint64_t v1 = 0, v2 = 0;
    v1 = (uint64_t)(p0->field_0x18_ptr);
    v2 = (uint32_t)(frame + 0x10);
    v3 = (uint32_t)(&p0->field_0x8);
}
`
	edits := collectReadableCastEdits(e, text)
	out := applyTextEdits(text, edits)
	for _, want := range []string{
		"v1 = __reify_ptr_bits(p0->field_0x18_ptr);",
		"v2 = __reify_ptr_bits32(frame + 0x10);",
		"v3 = __reify_ptr_bits32(&p0->field_0x8);",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}
