package csource

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// Identical register writes keep the base constant across the join without
// exposing the subsequent additions to the LowIR constant folder.
const absoluteOffsetIR = `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  branch v1 -> b2, b3
block b2 @ 0x1002
  0x1002  v2:ptr64 = constant 0x8000
  0x1003  write_register %rax, v2
  0x1004  jump -> b4
block b3 @ 0x1005
  0x1005  v3:ptr64 = constant 0x8000
  0x1006  write_register %rax, v3
  0x1007  jump -> b4
block b4 @ 0x1008
  0x1008  v4:ptr64 = read_register %rax
  0x1009  v5:i64 = constant 0x20
  0x100a  v6:ptr64 = sub v4, v5
  0x100b  store v6, v1 [write_memory]
  0x100c  v7:ptr64 = add v5, v4
  0x100d  v8:i64 = load v7 [read_memory]
  0x100e  return v8`

func TestAbsoluteOffset(t *testing.T) {
	text := renderControlFlow(t, absoluteOffsetIR)
	if !strings.Contains(text, "(0x7fe0ULL))) = p0;") || !strings.Contains(text, "(0x8020ULL)))") {
		t.Fatalf("expected a store below and a load above the base:\n%s", text)
	}
}

func TestAbsoluteOffsetImport(t *testing.T) {
	a := &core.Artifact{Format: core.FormatELF, Image: &core.Image{Symbols: []symbol.Symbol{
		{Name: "memcpy", Address: 0x8000, Kind: "function", Imported: true},
		{Name: "memset", Address: 0x8020, Kind: "function", Imported: true},
	}}}
	text := renderControlFlowIn(t, a, absoluteOffsetIR)
	if !strings.Contains(text, "(uint64_t)memset") || strings.Contains(text, "(uint64_t)memcpy") {
		t.Errorf("expected the displaced import slot:\n%s", text)
	}
	call := strings.Replace(absoluteOffsetIR, "return v8", "v9:i64 = call v8, v1, v1, v1 [call]\n  0x100f  return v9", 1)
	if text := renderControlFlowIn(t, a, call); !strings.Contains(text, "memset(") || strings.Contains(text, "memcpy(") {
		t.Errorf("wrong indirect call target:\n%s", text)
	}
	a.Image.Symbols = a.Image.Symbols[:1]
	if text := renderControlFlowIn(t, a, absoluteOffsetIR); !strings.Contains(text, "(0x8020ULL)))") || strings.Contains(text, "(uint64_t)memcpy") {
		t.Fatalf("an unrelated slot must not supply the import:\n%s", text)
	}
}

func TestAbsoluteOffsetChained(t *testing.T) {
	ir := strings.Replace(absoluteOffsetIR, "v8:i64 = load v7", "v9:ptr64 = add v7, v5\n  0x100d  v8:i64 = load v9", 1)
	if text := renderControlFlow(t, ir); !strings.Contains(text, "(0x8040ULL)))") {
		t.Fatalf("chained address offset:\n%s", text)
	}
}

func TestAbsoluteOffsetDifferentBases(t *testing.T) {
	ir := strings.Replace(absoluteOffsetIR, "v3:ptr64 = constant 0x8000", "v3:ptr64 = constant 0x9000", 1)
	text := renderControlFlow(t, ir)
	if !strings.Contains(text, "0x8000") || !strings.Contains(text, "0x9000") || strings.Contains(text, "(0x8020ULL)))") {
		t.Fatalf("distinct incoming bases must remain dynamic:\n%s", text)
	}
}

func TestAbsoluteOffset32(t *testing.T) {
	ir := strings.NewReplacer("ptr64", "ptr32", "i64", "i32", "%rdi", "%r0", "%rax", "%r1", "0x8000", "0xfffffff0").Replace(absoluteOffsetIR)
	text := renderSizeCall(t, `target: linux/arm (32-bit, little-endian)
registers: naming=arm width=32 args=r0 return=r0
function probe @ 0x1000
`+ir)
	if !strings.Contains(text, "(0x10ULL)))") || !strings.Contains(text, "(0xffffffd0ULL)))") {
		t.Fatalf("32-bit absolute address overflow:\n%s", text)
	}
}

func TestAbsoluteAccessUsesInstructionType(t *testing.T) {
	word, ptr := unsignedType(8), voidPointerCType()
	for _, tc := range []struct{ field, access *CType }{{ptr, word}, {word, ptr}, {word, unsignedType(1)}} {
		e := &ssaEmitter{model: &Model{Recovered: map[int64]*CType{
			1: {Kind: TypePointer, Size: 8, Elem: tc.field},
		}}}
		info := addressInfo{isAbsolute: true, absolute: 0x8000, id: 1}
		expr := e.lvalue(info, tc.access)
		actual := e.lvalueType(info, tc.access)
		if !strings.Contains(expr, CTypeName(tc.access)+" *") || !sameCType(actual, tc.access) {
			t.Errorf("%s has type %s, want %s", expr, CTypeName(actual), CTypeName(tc.access))
		}
	}
}
