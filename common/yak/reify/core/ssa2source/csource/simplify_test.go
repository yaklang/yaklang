package csource

import (
	"strings"
	"testing"
)

func TestSimplifyRenderedC64(t *testing.T) {
	src := "    memcpy((void *)&dst, (const void *)&srcv, 8);\n" +
		"    v = (uint64_t)(uintptr_t)(v0);\n" +
		"    v = (uint64_t)((uintptr_t)(v0));\n" +
		"    { uint32_t __reify_lv = 0; memcpy(&__reify_lv, (const void *)&srcv, 4); v = (uint64_t)(__reify_lv); }\n" +
		"    s = \"memcpy((void *)&dst, (uint64_t)(uintptr_t)(x))\";\n"
	got, _ := simplifyRenderedC(src, nil, 64)
	for _, unwanted := range []string{
		"\n    memcpy((void *)&dst", "(const void *)&srcv",
		"\n    v = (uint64_t)(uintptr_t)", "\n    v = (uint64_t)((uintptr_t)",
		"(uint64_t)(__reify_lv)",
	} {
		if strings.Contains(got, unwanted) {
			t.Fatalf("64-bit output still contains %q:\n%s", unwanted, got)
		}
	}
	if !strings.Contains(got, `s = "memcpy((void *)&dst, (uint64_t)(uintptr_t)(x))";`) {
		t.Fatalf("string literal was rewritten:\n%s", got)
	}
	if !strings.Contains(got, "memcpy(&dst, &srcv, 8);") {
		t.Fatalf("memcpy arguments were not simplified:\n%s", got)
	}
}

func TestSimplifyRenderedC32KeepsPointerBridge(t *testing.T) {
	src := "    v = (uint64_t)(uintptr_t)(v0);\n"
	got, _ := simplifyRenderedC(src, nil, 32)
	if !strings.Contains(got, "(uint64_t)(uintptr_t)(v0)") {
		t.Fatalf("32-bit pointer bridge was changed:\n%s", got)
	}
}

func TestFallthroughGotoEdits(t *testing.T) {
	body := "    goto L_a;\n" +
		"L_a: ;\n" +
		"    goto L_b;\n" +
		"    return 0;\n" +
		"L_b: ;\n" +
		"    if (cond) goto L_c;\n" +
		"L_c: ;\n"
	edits := fallthroughGotoEdits(body)
	if len(edits) != 2 {
		t.Fatalf("got %d edits, want 2: %#v", len(edits), edits)
	}
	got := applyTextEdits(body, edits)
	want := "L_a: ;\nL_b: ;\n    if (cond) goto L_c;\nL_c: ;\n"
	if got != want {
		t.Fatalf("unexpected fallthrough rewrite:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestSimplifyRenderedCSimpleCasts64(t *testing.T) {
	src := "static uint64_t f(void *p0) {\n" +
		"    int64_t slot_40 = {0};\n" +
		"    uint32_t v = (uint32_t)((uint32_t)(slot_40));\n" +
		"    uint64_t w = (uint64_t)(0x8ULL);\n" +
		"    uint32_t x = (uint32_t)(0x1U);\n" +
		"    uint32_t keep = (uint32_t)(0x1ULL);\n" +
		"    void *q = (void *)(uintptr_t)(0x1000ULL);\n" +
		"    return (uintptr_t)(slot_40) + (uint64_t)(0) + keep;\n" +
		"}\n"
	got, _ := simplifyRenderedC(src, nil, 64)
	for _, unwanted := range []string{
		"(uint32_t)((uint32_t)(slot_40))",
		"(uint64_t)(0x8ULL)",
		"(uint32_t)(0x1U)",
		"(void *)(uintptr_t)(0x1000ULL)",
	} {
		if strings.Contains(got, unwanted) {
			t.Fatalf("64-bit output still contains %q:\n%s", unwanted, got)
		}
	}
	for _, wanted := range []string{
		"(uint32_t)(0x1ULL)",
		"(uint64_t)(0)",
		"(uintptr_t)(slot_40)",
	} {
		if !strings.Contains(got, wanted) {
			t.Fatalf("64-bit output lost required %q:\n%s", wanted, got)
		}
	}
	got32, _ := simplifyRenderedC(src, nil, 32)
	if !strings.Contains(got32, "(uint64_t)(0x8ULL)") {
		t.Fatalf("32-bit output changed literal casts:\n%s", got32)
	}
}

func TestSimplifyRenderedCVolatileBridgeAndNestedIntegerCasts(t *testing.T) {
	src := "static uint64_t f(void *p0, uint64_t p1) {\n" +
		"    volatile void *v = 0;\n" +
		"    uint64_t a = (uint8_t)((uint32_t)(p1));\n" +
		"    uint64_t b = (uint64_t)((uint32_t)(p1));\n" +
		"    uint64_t c = (uint64_t)((double)(p1));\n" +
		"    void *q = *(void * *)(uintptr_t)(v);\n" +
		"    return a + b + c;\n" +
		"}\n"
	got, _ := simplifyRenderedC(src, nil, 64)
	for _, unwanted := range []string{
		"(uint8_t)((uint32_t)(p1))",
		"(uintptr_t)(v)",
	} {
		if strings.Contains(got, unwanted) {
			t.Fatalf("64-bit output still contains %q:\n%s", unwanted, got)
		}
	}
	for _, wanted := range []string{
		"(uint64_t)((uint32_t)(p1))",
		"(uint64_t)((double)(p1))",
		"(uint8_t)((p1))",
	} {
		if !strings.Contains(got, wanted) {
			t.Fatalf("64-bit output lost %q:\n%s", wanted, got)
		}
	}
}

func TestSimplifyRenderedCByteStoreAndRepeatedBridges(t *testing.T) {
	src := "static uint64_t f(void *p0, uint64_t p1) {\n" +
		"    uint8_t *frame = 0;\n" +
		"    uint64_t v = ((uintptr_t)((uintptr_t)((uintptr_t)(p1))));\n" +
		"    frame[-36] = (uint32_t)((p1));\n" +
		"    frame[-35] = (uint8_t)(p1);\n" +
		"    return v;\n" +
		"}\n"
	got, _ := simplifyRenderedC(src, nil, 64)
	for _, unwanted := range []string{
		"(uintptr_t)((uintptr_t)",
		"frame[-36] = (uint32_t)",
		"frame[-35] = (uint8_t)",
	} {
		if strings.Contains(got, unwanted) {
			t.Fatalf("64-bit output still contains %q:\n%s", unwanted, got)
		}
	}
}

func TestSimplifyIdentityUnsigned64Casts(t *testing.T) {
	src := "static uint64_t f(uint64_t p0, uint64_t p1) {\n" +
		"    uint32_t narrow = 0;\n" +
		"    uint64_t a = (uintptr_t)((p0 & 0xffffffffULL));\n" +
		"    uint64_t b = (uint64_t)(((p1 * 7ULL) + (p0 >> 2)));\n" +
		"    uint64_t c = (uintptr_t)((narrow & 3ULL));\n" +
		"    return a + b + c;\n" +
		"}\n"
	got, _ := simplifyRenderedC(src, nil, 64)
	for _, unwanted := range []string{
		"(uintptr_t)((p0 & 0xffffffffULL))",
		"(uint64_t)(((p1 * 7ULL) + (p0 >> 2)))",
	} {
		if strings.Contains(got, unwanted) {
			t.Fatalf("64-bit output still contains %q:\n%s", unwanted, got)
		}
	}
	if !strings.Contains(got, "(uintptr_t)((narrow & 3ULL))") {
		t.Fatalf("narrow operand cast was unexpectedly removed:\n%s", got)
	}
	got32, _ := simplifyRenderedC(src, nil, 32)
	if !strings.Contains(got32, "(uintptr_t)((p0 & 0xffffffffULL))") {
		t.Fatalf("32-bit output removed a 64-bit cast:\n%s", got32)
	}
}
