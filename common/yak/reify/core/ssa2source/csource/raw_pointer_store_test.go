package csource

import (
	"testing"
)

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
