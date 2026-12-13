package csource

import (
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
)

func TestUnresolvedMemberStore(t *testing.T) {
	ir, err := lowirtext.Parse(`target: linux/amd64 (64-bit, little-endian)
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx return=rax
function probe @ 0x1000
block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  v2:ptr64 = read_register %rsi
  0x1002  v3:i64 = read_register %rdx
  0x1003  v4:ptr64 = sub v2, v3
  0x1004  store v1, v4 [write_memory]
  0x1005  return`)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	prog, err := lowir2ssa.Convert(ctx, ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatal(err)
	}
	fn := prog.Program.GetFunction("probe", "")
	// The recovered layout has no field at offset 0. Copying the
	// whole row here would try to take the address of ptr - off.
	row := &CType{Kind: TypePointer, Size: 8, Elem: &CType{Kind: TypeStruct, Name: "row", Size: 16}}
	dst, ptr, off := fn.Params[0], fn.Params[1], fn.Params[2]
	e := ssaEmitter{
		ctx: ctx, fn: fn, p: &platform{pointerSize: 8},
		activeExpr:    map[int64]int{},
		valueTypes:    map[int64]*CType{},
		paramNames:    map[int64]string{dst: "dst", ptr: "ptr", off: "off"},
		paramCType:    map[int64]*CType{dst: row, ptr: voidPointerCType(), off: unsignedType(8)},
		declNameTypes: map[string]*CType{"dst": row, "ptr": voidPointerCType(), "off": unsignedType(8)},
		model: &Model{
			Recovered: map[int64]*CType{dst: row},
			Structs: map[string]*StructDef{
				"row": {Name: "row", Size: 16, Fields: []Field{{Name: "tail", Offset: 8, Size: 8, Type: unsignedType(8)}}},
			},
		},
	}
	for _, fx := range prog.Machine.Effects[fn] {
		if fx.Kind == ssamachine.Store {
			e.effect(&fx)
		}
	}
	text := e.out.String()
	lhs, rhs, ok := strings.Cut(text, " = ")
	if !ok || !strings.Contains(lhs, "dst") || !strings.Contains(lhs, "uint64_t *") ||
		!strings.Contains(rhs, "(ptr)") || !strings.Contains(rhs, "(off)") || strings.Count(rhs, " - ") != 1 || strings.Contains(text, "memcpy(") {
		t.Fatalf("expected a single 64-bit store through dst, got %s", text)
	}
	// A known member still supplies its declared type.
	info := addressInfo{id: dst, base: "dst", baseType: voidPointerCType(), disp: 8}
	access := unsignedType(4)
	if got := e.lvalueType(info, access); got != e.model.Structs["row"].Fields[0].Type {
		t.Errorf("tail: got %s", CTypeName(got))
	}
	info.disp = 4
	if got := e.lvalueType(info, access); got != access {
		t.Errorf("layout gap: got %s", CTypeName(got))
	}
}
