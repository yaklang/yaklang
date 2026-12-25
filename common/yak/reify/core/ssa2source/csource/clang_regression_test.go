package csource

import "testing"

func TestCastCoversWholeExpressionRequiresFullOperand(t *testing.T) {
	if !castCoversWholeExpression("void *", "((void *)(uintptr_t)(x))") {
		t.Fatal("complete nested cast must be recognized")
	}
	if !castCoversWholeExpression("void *", "((void *)(uintptr_t)(a))") {
		t.Fatal("nested uintptr pivot cast must be recognized")
	}
	if castCoversWholeExpression("void *", "((void *)(uintptr_t)(a)) - (void *)(b)") {
		t.Fatal("binary expression starting with a cast must not be treated as complete cast")
	}
	if castCoversWholeExpression("void *", "((void *)(a) - (void *)(b))") {
		t.Fatal("compound expression inside parentheses must not be treated as complete cast")
	}
}

func TestIndexTextWrapsPointerDerefExpression(t *testing.T) {
	e := &ssaEmitter{}
	index := "(*((void * *)((frame - 0x68))))"
	got := e.indexText(index)
	want := "((uint64_t)(" + index + "))"
	if got != want {
		t.Fatalf("indexText = %q, want %q", got, want)
	}
}

func TestVec128ResultTextDistinguishesScalarHelpers(t *testing.T) {
	if !isVec128ResultText("__reify_v128_or(__reify_v128_from_u32(a), __reify_v128_from_u32(b))") {
		t.Fatal("vector helper result must be recognized")
	}
	for _, scalar := range []string{
		"__reify_v128_to_u64(a)",
		"__reify_v128_to_u32(a)",
		"__reify_v128_movmskb(a)",
		"__reify_v128_pextr_u32(a, 1)",
	} {
		if isVec128ResultText(scalar) {
			t.Fatalf("scalar helper %q must not be classified as vector result", scalar)
		}
	}
}
