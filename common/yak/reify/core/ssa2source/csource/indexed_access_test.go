package csource

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Compile both the load and the store. A correct index on a typed base
// can still be wrong when a later access sees a different declaration.
func TestIndexedMemoryLocations(t *testing.T) {
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is unavailable")
	}
	var c strings.Builder
	c.WriteString(`#include <stdint.h>
struct pair { uint64_t a, b; };
int main(void) {
    uint64_t data[24];
    const uint64_t i = 3;
`)
	word := unsignedType(8)
	ptr := &CType{Kind: TypePointer, Elem: word, Size: 8}
	row := &CType{Kind: TypePointer, Elem: &CType{Kind: TypeStruct, Name: "pair", Size: 16}, Size: 8}
	for k, tc := range []struct {
		base         *CType
		stride, disp int64
	}{
		{voidPointerCType(), 8, 8},
		{voidPointerCType(), 8, -8},
		{voidPointerCType(), 16, 8},
		{ptr, 8, 16},
		{ptr, 16, 0},
		{row, 16, 8},
		{row, 8, 0},
		{row, 16, 16},
	} {
		e := &ssaEmitter{
			p: &platform{pointerSize: 8},
			model: &Model{Structs: map[string]*StructDef{"pair": {Name: "pair", Size: 16, Fields: []Field{
				{Name: "a", Offset: 0, Size: 8, Type: word}, {Name: "b", Offset: 8, Size: 8, Type: word},
			}}}},
			declNameTypes: map[string]*CType{"v1": tc.base, "i": word},
		}
		info := addressInfo{base: "v1", baseType: tc.base, index: "i", stride: tc.stride, disp: tc.disp}
		expr := e.lvalue(info, word)
		if !sameCType(e.lvalueType(info, word), word) {
			t.Errorf("case %d: wrong result type for %s", k, expr)
		}
		fmt.Fprintf(&c, `    {
        %s = (void *)&data[4];
        for (int n=0; n<24; ++n) data[n]=n;
        if ((uint64_t)(%s) != %d) return %d;
        %s = 99;
        if (data[%d] != 99) return %d;
    }
`, Declare(tc.base, "v1"), expr, 4+(3*tc.stride+tc.disp)/8, 2*k+1, expr, 4+(3*tc.stride+tc.disp)/8, 2*k+2)
	}
	c.WriteString("    return 0;\n}\n")
	exe := filepath.Join(t.TempDir(), "index")
	for _, opt := range []string{"-O0", "-O2"} {
		cmd := exec.Command(clang, "-std=gnu11", "-fno-strict-aliasing", "-Werror", opt, "-x", "c", "-", "-o", exe)
		cmd.Stdin = strings.NewReader(c.String())
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s\n%s", opt, err, out, c.String())
		}
		if err := exec.Command(exe).Run(); err != nil {
			t.Errorf("%s: %v\n%s", opt, err, c.String())
		}
	}
}
