package csource

import (
	"strings"
	"testing"
)

func TestReadablePointerCastEdits(t *testing.T) {
	e := &ssaEmitter{p: &platform{pointerSize: 8, bits: 64}, readableC: true}
	text := `void f(void) {
    v1 = (void *)(uintptr_t)(v0);
    v2 = (void *)((uint64_t)(__reify_data_0 + 0x20));
    v3 = (char *)((uint64_t)(__reify_data_1 + 0x30));
    v4 = (void *)(0);
    v5 = (void *)(uintptr_t)(((void)(f()), 0));
    v6 = (void *)(v0) + 4;
    v7 = (void *)(uintptr_t)(v0 + 0x8);
}`
	edits := collectReadablePointerCastEdits(e, text)
	if len(edits) != 7 {
		t.Fatalf("got %d edits, want 7", len(edits))
	}
	out := applyTextEdits(text, edits)
	for _, want := range []string{
		"v1 = __reify_ptr(v0);",
		"v2 = __reify_ptr(__reify_data_0 + 0x20);",
		"v3 = __reify_char_ptr(__reify_data_1 + 0x30);",
		"v4 = __reify_ptr(0);",
		"v5 = __reify_ptr(((void)(f()), 0));",
		"v6 = __reify_ptr(v0) + 4;",
		"v7 = __reify_ptr(v0 + 0x8);",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if edits := collectReadablePointerCastEdits(e, `v = "(void *)(uintptr_t)(x)";`); len(edits) != 0 {
		t.Fatalf("string literal must not rewrite: %+v", edits)
	}
}
