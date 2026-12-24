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
    v8 = *(uint32_t *)((frame - 0x20));
    *(uint64_t *)((frame - 0x28)) = (uint64_t)(v8);
    if (*(uint8_t *)((v0 + 1))) { v9 = 1; }
    v10 = (*((void * *)((v0 + 0x10))));
    (*((void * *)((v0 + 0x18)))) = v10;
    v11 = (*((uint64_t *)(uintptr_t)__reify_data_2));
}`
	edits := collectReadableDerefEdits(e, text)
	if len(edits) != 13 {
		for _, ed := range edits {
			t.Logf("edit %d..%d: %q", ed.start, ed.end, ed.text)
		}
		t.Fatalf("got %d edits, want 13", len(edits))
	}
	out := applyTextEdits(text, edits)
	for _, want := range []string{
		"v1 = (__reify_load_u32(v0));",
		"__reify_store_u32(v0 + 0x8, (uint64_t)(v2));",
		"v3 = (__reify_load_u16(frame - 0x10));",
		"__reify_store_u32((v0 + 4), v2);",
		"if ((__reify_load_u32(v0)) == 3)",
		"v5 = (__reify_load_u8((char *)(\"abc\")));",
		"__reify_store_u8((uintptr_t)(v6), 0);",
		"v7 = (__reify_load_u32(((void)(f()), 0)));",
		"v8 = __reify_load_u32(frame - 0x20);",
		"__reify_store_u64(frame - 0x28, (uint64_t)(v8));",
		"if (__reify_load_u8(v0 + 1)) { v9 = 1; }",
		"v10 = (__reify_ptr_load(v0 + 0x10));",
		"__reify_ptr_store(v0 + 0x18, v10);",
		"v11 = (__reify_load_u64((uintptr_t)__reify_data_2));",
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

func TestReadableArrayCastEdits(t *testing.T) {
	e := &ssaEmitter{p: &platform{pointerSize: 8, bits: 64}, readableC: true}
	text := `void f(void) {
    v1 = ((uint32_t *)(v0))[v2 + 2];
    ((uint64_t *)(v0))[3] = v2;
    ((void * *)(v0))[v3] = v4;
    v5 = ((uint8_t *)((frame - 0x10)))[-2];
    v6 = ((uint32_t *)(v0))[v1][v2];
    if (((uint16_t *)(v0))[0] == 3) { v7 = 1; }
}`
	edits := collectReadableArrayCastEdits(e, text)
	if len(edits) != 5 {
		for _, ed := range edits {
			t.Logf("edit %d..%d: %q", ed.start, ed.end, ed.text)
		}
		t.Fatalf("got %d edits, want 5", len(edits))
	}
	out := applyTextEdits(text, edits)
	for _, want := range []string{
		"v1 = __reify_load_u32_at(v0, v2 + 2);",
		"__reify_store_u64_at(v0, 3, v2);",
		"__reify_ptr_store_at(v0, v3, v4);",
		"v5 = __reify_load_u8_at(frame - 0x10, -2);",
		"v6 = ((uint32_t *)(v0))[v1][v2];",
		"if (__reify_load_u16_at(v0, 0) == 3) { v7 = 1; }",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestReadableBytePointerEdits(t *testing.T) {
	e := &ssaEmitter{p: &platform{pointerSize: 8, bits: 64}, readableC: true}
	text := `void f(void) {
    v1 = __reify_load_u32(((uint8_t *)(v0) + 8));
    v2 = (uint8_t *)(uintptr_t)(v1 + 3);
    v3 = (char *)(v0);
    v4 = (uint8_t *)(((uint64_t)((frame - 0x78)) | 0x1ULL));
    v5 = (uint8_t *)(((uint64_t)((frame - 0x8)) & 0xffffffffffffffe0ULL));
}`
	edits := collectReadableBytePointerEdits(e, text)
	if len(edits) != 4 {
		for _, ed := range edits {
			t.Logf("edit %d..%d: %q", ed.start, ed.end, ed.text)
		}
		t.Fatalf("got %d edits, want 4", len(edits))
	}
	out := applyTextEdits(text, edits)
	for _, want := range []string{
		"v1 = __reify_load_u32((__reify_byte_ptr(v0) + 8));",
		"v2 = __reify_byte_ptr(v1 + 3);",
		"v3 = (char *)(v0);",
		"v4 = __reify_byte_ptr((uint64_t)((frame - 0x78)) | 0x1ULL);",
		"v5 = __reify_byte_ptr((uint64_t)((frame - 0x8)) & 0xffffffffffffffe0ULL);",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}
