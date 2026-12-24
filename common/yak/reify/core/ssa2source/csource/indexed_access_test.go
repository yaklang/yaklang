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
		{ptr, 8, -8},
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
		if tc.base == ptr && tc.stride == 8 && tc.disp == 16 && strings.Contains(expr, "*") {
			t.Fatalf("unnecessary cast: %s", expr)
		}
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

func TestDeclaredElementDisplacement(t *testing.T) {
	word := unsignedType(8)
	ptr := &CType{Kind: TypePointer, Size: 8, Elem: word}
	e := &ssaEmitter{p: &platform{pointerSize: 8}, model: &Model{}, declNameTypes: map[string]*CType{"p": ptr}}
	info := addressInfo{base: "p", baseType: ptr}
	for delta, want := range map[int64]string{-16: "p[-2]", 0: "(*p)", 8: "p[1]"} {
		info.disp = delta
		if got := e.lvalue(info, word); got != want {
			t.Errorf("%d bytes: %q, want %s", delta, got, want)
		}
	}
	info.disp = 4
	info.baseType = voidPointerCType()
	if got := e.lvalue(info, word); !strings.Contains(got, "uint8_t *") || !strings.Contains(got, "0x4") {
		t.Fatalf("unaligned offset must stay in bytes: %s", got)
	}
	info.baseType = ptr
	info.disp = 0
	half := unsignedType(4)
	if got := e.lvalue(info, half); !strings.Contains(got, "uint32_t *") || e.lvalueType(info, half) != half {
		t.Fatalf("narrow load lost its access type: %s", got)
	}
	e.declNameTypes["p"] = voidPointerCType()
	if got := e.lvalue(info, word); !strings.Contains(got, "uint64_t *") {
		t.Fatalf("inferred pointer overrode declaration: %s", got)
	}
}

func TestByteAccessThroughWiderPointer(t *testing.T) {
	e := &ssaEmitter{p: &platform{pointerSize: 8}, model: &Model{}}
	info := addressInfo{base: "(p + i)", baseType: &CType{Kind: TypePointer, Size: 8, Elem: unsignedType(8)}}
	for _, offset := range []int64{-1, 3} {
		info.disp = offset
		if got, want := e.lvalue(info, unsignedType(1)), fmt.Sprintf("((uint8_t *)((p + i)))[%d]", offset); got != want {
			t.Errorf("byte offset %d: %s, want %s", offset, got, want)
		}
		for _, typ := range []*CType{signedType(1), unsignedType(4)} {
			if got := e.lvalue(info, typ); !strings.Contains(got, "("+CTypeName(typ)+" *)") {
				t.Errorf("lost %s access at offset %d: %s", CTypeName(typ), offset, got)
			}
		}
	}
	info.disp = -1 << 63
	if got := e.lvalue(info, unsignedType(1)); !strings.Contains(got, " - 0x8000000000000000") {
		t.Errorf("lost displacement at signed limit: %s", got)
	}
}

// The trial pass must keep observing a load after the cast disappears.
func TestLoadedAddressElementViews(t *testing.T) {
	word := unsignedType(8)
	e := &ssaEmitter{p: &platform{pointerSize: 8}, model: &Model{}, declNameTypes: map[string]*CType{"v8": voidPointerCType()}, written: map[int64]string{8: "v8"}, loadResultIDs: map[int64]bool{8: true}}
	info := addressInfo{base: "v8", baseType: voidPointerCType(), disp: 16}
	counts := map[string]*valueNameUse{"v8": {all: 2, writes: 1}}
	for pass := 0; pass < 3; pass++ {
		if pass > 0 {
			e.resetEmissionPass(0)
			e.written[8] = "v8"
		}
		expr := e.memoryLvalue(info, word)
		e.planDerefPointees(counts, nil)
		if e.derefPointees["v8"] != "uint64_t" || pass > 0 && expr != "v8[2]" {
			t.Fatalf("pass %d: %s %v", pass, expr, e.derefPointees)
		}
		e.declNameTypes["v8"] = &CType{Kind: TypePointer, Size: 8, Alias: "uint64_t *"}
	}
	e.memoryLvalue(info, unsignedType(4))
	counts["v8"].all++
	e.planDerefPointees(counts, nil)
	if len(e.derefPointees) != 0 {
		t.Fatal("mixed-width reads changed the address type")
	}
}

func TestCursorViewLeavesSharedRecoveryIntact(t *testing.T) {
	aggregate := &CType{Kind: TypePointer, Elem: &CType{Kind: TypeStruct, Name: "record"}}
	model := &Model{Recovered: map[int64]*CType{7: aggregate, 8: aggregate}}
	a, b := &ssaEmitter{model: model}, &ssaEmitter{model: model}
	a.markByteCursor(7)
	if a.recoveredType(7) != nil || a.recoveredType(8) != aggregate || b.recoveredType(7) != aggregate {
		t.Fatal("a local byte cursor changed another value or renderer")
	}
}

func TestOnlyActualDereferencesInferElementType(t *testing.T) {
	for _, test := range []struct {
		body string
		raw  bool
	}{
		{"v1 = p0;\nif (v1 == 0) return;\nx = *v1;", false},
		{"v1 = p0;\nmemcpy(&x, v1, 8);", true},
	} {
		e := &ssaEmitter{p: &platform{pointerSize: 8}, model: &Model{}, written: map[int64]string{1: "v1"},
			declNameTypes: map[string]*CType{"v1": voidPointerCType()}, loadResultIDs: map[int64]bool{1: true}}
		info := addressInfo{base: "v1", baseType: voidPointerCType()}
		e.memoryLvalue(info, unsignedType(8))
		if test.raw {
			e.rawAddressExpr(info)
		} else {
			e.memoryLvalue(info, unsignedType(8))
		}
		e.planIntegerViews(test.body)
		if e.derefPointees["v1"] != "" {
			t.Fatalf("inferred an element type from %q", test.body)
		}
	}
}
