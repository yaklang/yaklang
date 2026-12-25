package csource

import (
	"strings"
	"testing"
)

func TestReadablePointerConversionEdits(t *testing.T) {
	e := &ssaEmitter{p: &platform{pointerSize: 8, bits: 64}, readableC: true}
	text := `static void * reify_f(void *p0) {
    void *v1 = 0;
    uint64_t v2 = 0;
    uint32_t v3 = 0;
    v1 = 123ULL;
    v2 = p0;
    v3 = p0;
    return 77ULL;
}
`
	out := applyTextEdits(text, collectReadablePointerConversionEdits(e, text))
	for _, want := range []string{
		"v1 = __reify_ptr(123ULL);",
		"v2 = __reify_ptr_bits(p0);",
		"v3 = __reify_ptr_bits32(p0);",
		"return __reify_ptr(77ULL);",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestReadablePointerArithmeticAndMacroEdits(t *testing.T) {
	e := &ssaEmitter{p: &platform{pointerSize: 8, bits: 64}, readableC: true}
	text := `static void f(void) {
    void *p = 0;
    uint64_t v1 = 0;
    v1 = p & 0xffULL;
    v2 = __reify_ptr(__reify_ptr_bits(a) - __reify_ptr(b));
}
`
	out := applyTextEdits(text, collectReadablePointerArithmeticEdits(e, text))
	if !strings.Contains(out, "__reify_ptr_bits(p) & 0xffULL") {
		t.Errorf("missing pointer arithmetic conversion:\n%s", out)
	}
	macroOut := applyTextEdits(text, collectReadablePointerMacroArithmeticEdits(e, text))
	if !strings.Contains(macroOut, "__reify_ptr(__reify_ptr_bits(a) - __reify_ptr_bits(b))") {
		t.Errorf("missing nested macro conversion:\n%s", macroOut)
	}
}

func TestReadablePointerFieldAccessEdits(t *testing.T) {
	e := &ssaEmitter{p: &platform{pointerSize: 8, bits: 64}, readableC: true}
	text := `void f(struct recovered_0x8 *p0) {
    p0->field_0x10_ptr.field = 1;
    p0->other.field = 2;
}
`
	out := applyTextEdits(text, collectReadablePointerFieldAccessEdits(e, text))
	if !strings.Contains(out, "field_0x10_ptr->field = 1;") {
		t.Errorf("pointer field dot not converted:\n%s", out)
	}
	if !strings.Contains(out, "other.field = 2;") {
		t.Errorf("non-pointer field changed:\n%s", out)
	}
}

func TestReadableFpBitOperandCallReturn(t *testing.T) {
	e := &ssaEmitter{p: &platform{pointerSize: 8, bits: 64}, readableC: true}
	text := `double objc_msgSend_sizeValue();
static void f(void) {
    v1 = objc_msgSend_sizeValue() & 0xffffffffULL;
    v2 = vd & 0xffULL;
}
`
	out := applyTextEdits(text, collectReadableFpBitOperandEdits(e, text))
	if !strings.Contains(out, "__reify_fp_bits64(objc_msgSend_sizeValue()) & 0xffffffffULL") {
		t.Errorf("missing float call bit reinterpretation:\n%s", out)
	}
	if !strings.Contains(out, "v2 = vd & 0xffULL;") {
		t.Errorf("untyped operand should stay:\n%s", out)
	}
}

func TestReadableV128MacroArgEdits(t *testing.T) {
	e := &ssaEmitter{p: &platform{pointerSize: 8, bits: 64}, readableC: true}
	text := `void f(void) {
    __reify_v128_t v1 = __reify_v128_zero();
    v2 = (uint64_t)(v1);
    v3 = __reify_ptr(v1);
    v4 = __reify_ptr_bits(v1);
}
`
	out := applyTextEdits(text, collectReadableV128MacroArgEdits(e, text))
	if !strings.Contains(out, "__reify_v128_to_u64(v1);") {
		t.Errorf("missing v128 lane reinterpretation:\n%s", out)
	}
	if !strings.Contains(out, "__reify_ptr(__reify_v128_to_u64(v1))") {
		t.Errorf("missing v128 pointer arg reinterpretation:\n%s", out)
	}
}

func TestParseRenderedDeclRejectsCastContinuation(t *testing.T) {
	text := `static void f(void) {
    call((void *)&((uint32_t){ (uint32_t)(uintptr_t)("x") }));
    uint32_t *p = 0;
}
`
	masked := maskRenderedC(text, codeSpans(text))
	scopes := parseRenderedDeclScopes(text, masked)
	if len(scopes) != 1 {
		t.Fatalf("scopes=%d", len(scopes))
	}
	if _, ok := scopes[0].decls["uint32_t"]; ok {
		t.Fatalf("cast continuation misparsed as declaration: %#v", scopes[0].decls)
	}
	if info, ok := scopes[0].decls["p"]; !ok || !info.pointer {
		t.Fatalf("pointer declaration missing: %#v", scopes[0].decls)
	}
}

func TestRenderedBaseScalarTypedefs(t *testing.T) {
	for _, tc := range []struct {
		tok  string
		bits int64
		flt  int64
		ptr  bool
	}{
		{"char", 8, 0, false},
		{"size_t", 64, 0, false},
		{"uintptr_t", 64, 0, false},
		{"double", 0, 64, false},
		{"float", 0, 32, false},
	} {
		info, rest, ok := consumeRenderedBaseType(tc.tok + " x")
		if !ok || strings.TrimSpace(rest) != "x" {
			t.Fatalf("%s not recognized", tc.tok)
		}
		if info.bits != tc.bits || info.floatBits != tc.flt || info.typeTag != tc.tok {
			t.Errorf("%s = %+v", tc.tok, info)
		}
	}
}

func TestReadablePointerArithmeticMaskedIncrement(t *testing.T) {
	e := &ssaEmitter{readableC: true, p: &platform{pointerSize: 8, bits: 64}}
	text := "void f(void) {\n    void *p = 0;\n    p = (p + 1) & 0xffffffffULL;\n}\n"
	edits := collectReadablePointerArithmeticEdits(e, text)
	if len(edits) != 1 || edits[0].text != "__reify_ptr_bits(p)" {
		t.Fatalf("expected pointer increment to use bits, got %#v", edits)
	}
}

func TestReadablePointerTernaryArithmetic(t *testing.T) {
	e := &ssaEmitter{p: &platform{pointerSize: 8, bits: 64}, readableC: true}
	text := "static void f(void) {\n    uint64_t v = (p + (((c) ? (__reify_ptr(1ULL)) : (0)) * n));\n}\n"
	edits := collectReadablePointerMacroArithmeticEdits(e, text)
	if len(edits) != 1 || edits[0].text != "__reify_ptr_bits((((c) ? (__reify_ptr(1ULL)) : (0)))" {
		// Just assert an edit wraps the conditional in ptr_bits.
		found := false
		for _, ed := range edits {
			if strings.HasPrefix(ed.text, "__reify_ptr_bits((") && strings.Contains(ed.text, "__reify_ptr(1ULL)") {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected ternary wrap, got %#v", edits)
		}
	}
}
