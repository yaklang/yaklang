package csource

import (
	"strings"
	"testing"
)

func TestStoreUnalignedPointerRepresentation(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  v2:ptr64 = read_register %rsi
  0x1002  v3:i64 = constant 0x1
  0x1003  v4:ptr64 = add v1, v3
  0x1004  store v4, v2 [write_memory]
  0x1005  return v2
`)
	if !strings.Contains(text, "memcpy((p0 + 0x1), (void *[]){ p1 }, sizeof p1);") || !strings.Contains(text, "#include <string.h>") {
		t.Fatalf("pointer bytes must reach the unaligned destination:\n%s", text)
	}
}

func TestRawPointerStorePreservesTypedAndPartialWrites(t *testing.T) {
	ptr := voidPointerCType()
	e := &ssaEmitter{
		p: &platform{pointerSize: 8},
		declNameTypes: map[string]*CType{
			"dst": ptr, "src": ptr, "word": unsignedType(8),
			"narrow": {Kind: TypePointer, Size: 4},
			"typed":  {Kind: TypePointer, Size: 8, Elem: signedType(8)},
		},
		model: &Model{Recovered: map[int64]*CType{1: {Kind: TypeStruct}}},
	}
	dest := addressInfo{base: "dst", baseType: ptr}
	for _, tc := range []struct {
		info  addressInfo
		value string
		width uint16
	}{
		{dest, "src", 0}, {dest, "src", 32}, {dest, "src", 128},
		{dest, "word", 64}, {dest, "typed", 64}, {dest, "narrow", 64}, {dest, "make()", 64},
		{addressInfo{base: "dst", baseType: ptr, local: &ssaLocal{}}, "src", 64},
		{addressInfo{base: "dst", baseType: ptr, id: 1}, "src", 64},
		{addressInfo{base: "dst", baseType: ptr, index: "i"}, "src", 64},
		{addressInfo{base: "typed", baseType: ptr}, "src", 64},
		{addressInfo{base: "dst", baseType: e.declNameTypes["typed"]}, "src", 64},
	} {
		if got, ok := e.rawPointerStore(tc.info, tc.value, tc.width); ok {
			t.Errorf("unexpected byte copy for %+v: %s", tc, got)
		}
	}
}
