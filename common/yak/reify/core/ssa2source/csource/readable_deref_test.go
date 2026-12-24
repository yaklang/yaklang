package csource

import (
	"strings"
	"testing"
)

func TestReadableCastDerefEdits(t *testing.T) {
	e := &ssaEmitter{p: &platform{pointerSize: 8, bits: 64}, readableC: true}
	text := `void f(void) {
    v1 = (*((uint32_t *)(v0)));
    (*(uint32_t *)(v0 + 0x8)) = (uint64_t)(v2);
    v3 = (*((uint16_t *)(frame - 0x10)));
    __reify_store_u32((v0 + 4), v2);
    if ((*((uint32_t *)(v0))) == 3) { v4 = 1; }
    v5 = (*((uint8_t *)((char *)("abc"))));
    (*(uint8_t *)(uintptr_t)(v6)) = 0;
    v7 = (*((uint32_t *)(((void)(f()), 0))));
}`
	edits := collectReadableDerefEdits(e, text)
	if len(edits) != 7 {
		for _, ed := range edits {
			t.Logf("edit %d..%d: %q", ed.start, ed.end, ed.text)
		}
		t.Fatalf("got %d edits, want 7", len(edits))
	}
	out := applyTextEdits(text, edits)
	for _, want := range []string{
		"v1 = __reify_load_u32(v0);",
		"__reify_store_u32(v0 + 0x8, (uint64_t)(v2));",
		"v3 = __reify_load_u16(frame - 0x10);",
		"__reify_store_u32((v0 + 4), v2);",
		"if (__reify_load_u32(v0) == 3)",
		"v5 = __reify_load_u8((char *)(\"abc\"));",
		"__reify_store_u8((uintptr_t)(v6), 0);",
		"v7 = __reify_load_u32(((void)(f()), 0));",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestReadableCastDerefSkipsUnsupported(t *testing.T) {
	e := &ssaEmitter{p: &platform{pointerSize: 8, bits: 64}, readableC: true}
	text := `void f(void) {
    v1 = (*((float *)(v0)));
    (*((uint32_t *)(v0))) += 1;
    v2 = (*((struct recovered_0x4 *)(v0))).field;
}`
	if edits := collectReadableDerefEdits(e, text); len(edits) != 0 {
		t.Fatalf("expected no edits, got %+v", edits)
	}
	// 32-bit targets keep the original pointer bridge.
	e32 := &ssaEmitter{p: &platform{pointerSize: 4, bits: 32}, readableC: true}
	if edits := collectReadableDerefEdits(e32, "void f(void) { v1 = (*((uint32_t *)(v0))); }"); len(edits) != 0 {
		t.Fatalf("32-bit target should not rewrite, got %+v", edits)
	}
}
