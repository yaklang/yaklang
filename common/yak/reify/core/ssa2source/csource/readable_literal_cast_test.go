package csource

import (
	"strings"
	"testing"
)

func TestReadableLiteralCastEdits64(t *testing.T) {
	e := &ssaEmitter{p: &platform{pointerSize: 8, bits: 64}, readableC: true}
	text := `void f(void) {
    v0 = (uint32_t)(0);
    v1 = (uint64_t)(0xffffffffffffffffULL);
    v2 = (int32_t)(0xffffffffULL);
    v3 = (uint16_t)(0x10001);
    v4 = (uint8_t)(0x1ff);
    v5 = (int64_t)(0xffffffffffffffffULL);
    v6 = (double)(0x10);
    p = (struct recovered_0x8 *)(0);
    q = (void *)(0x3ULL);
    r = (void *)(0);
    s = "(uint32_t)(0)";
    v7 = (uint32_t)(v0);
    v8 = (int)(0x80000000ULL);
}`
	out := applyTextEdits(text, collectReadableLiteralCastEdits(e, text))
	for _, want := range []string{
		"v0 = 0U;",
		"v1 = 18446744073709551615ULL;",
		"v2 = -1;",
		"v3 = 1;",
		"v4 = 255;",
		"v5 = -1LL;",
		"v6 = 16.0;",
		"p = (struct recovered_0x8 *)(0);",
		"q = (void *)(0x3ULL);",
		"r = NULL;",
		`s = "(uint32_t)(0)";`,
		"v7 = (uint32_t)(v0);",
		"v8 = (-2147483647 - 1);",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestReadableLiteralCastEdits32PointerWidth(t *testing.T) {
	e := &ssaEmitter{p: &platform{pointerSize: 4, bits: 32}, readableC: true}
	text := `void f(void) { a = (uintptr_t)(0x100000001ULL); b = (uintptr_t)(0); }`
	out := applyTextEdits(text, collectReadableLiteralCastEdits(e, text))
	if !strings.Contains(out, "a = 1U;") || !strings.Contains(out, "b = 0U;") {
		t.Fatalf("unexpected 32-bit pointer literal casts:\n%s", out)
	}
}

func TestReadableLiteralCastSkipsNullMemberAccess(t *testing.T) {
	e := &ssaEmitter{p: &platform{pointerSize: 8, bits: 64}, readableC: true}
	text := `void f(void) { x = ((struct recovered_0x8 *)(0))->field; }`
	out := applyTextEdits(text, collectReadableLiteralCastEdits(e, text))
	if out != text {
		t.Fatalf("pointer null cast before member access must stay:\n%s", out)
	}
}
