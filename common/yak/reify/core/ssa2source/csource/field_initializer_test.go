package csource

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestFieldInitializer(t *testing.T) {
	ir, err := lowirtext.Parse(`target: linux/amd64 (64-bit, little-endian)
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax
function probe @ 0x1000
block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  v2:i64 = call @observe, v1 [call]
  0x1002  return v2`)
	if err != nil {
		t.Fatal(err)
	}
	prog, err := lowir2ssa.Convert(context.Background(), ir)
	if err != nil {
		t.Fatal(err)
	}
	fn := prog.Program.GetFunction("probe", "")
	b, _ := fn.GetBasicBlockByID(fn.Blocks[0])
	var result string
	for _, id := range b.Insts {
		v, _ := fn.GetValueById(id)
		if _, ok := ssa.ToCall(v); ok {
			result = fmt.Sprintf("v%d", id)
		}
	}
	if result == "" {
		t.Fatal("missing call")
	}
	const text = `    v100 = make_item();
    v101 = head();
    if (p0 != 0) {
        slot_10 = v101;
        result = observe(v101);
        v101 = slot_10;
        v100->flags = result;
    } else {
        v100->flags = 0;
    }
    return v100;
`
	body := strings.ReplaceAll(text, "result", result)
	emit := func(src string) *ssaEmitter {
		row := &CType{Kind: TypePointer, Elem: &CType{Kind: TypeStruct, Name: "item"}}
		e := &ssaEmitter{fn: fn, p: &platform{pointerSize: 8}, model: &Model{
			Recovered: map[int64]*CType{100: row},
			Structs:   map[string]*StructDef{"item": {Fields: []Field{{Name: "flags", Type: unsignedType(1)}}}},
		}, declNameTypes: map[string]*CType{"v100": row, "v101": voidPointerCType(), result: unsignedType(8)},
			locals: []*ssaLocal{{Name: "slot_10", Local: &Local{Type: signedType(8)}, spill: pointerSpill{active: true}}},
		}
		e.body.WriteString(src)
		return e
	}
	e := emit(body)
	for _, part := range []string{"if (p0", "slot_10 = ", "observe(v101)", "v101 = slot_10", "flags = " + result, "flags = 0"} {
		pos := strings.Index(body, part)
		e.sourceRanges = append(e.sourceRanges, sourceRange{start: pos, end: pos + len(part)})
	}
	e.selectFieldInitializers(0, e.returnedStruct())
	e.initializeTemps(0, true)
	got := e.body.String()
	const init = "v100->flags = (p0 != 0) ? observe(v101) : 0;"
	if !strings.Contains(got, init) || strings.Contains(got, "slot_") || strings.Count(got, "observe(") != 1 ||
		!strings.Contains(got, "struct item *v100 = make_item();") {
		t.Fatal(got)
	}
	for _, r := range e.sourceRanges {
		if !strings.Contains(got[r.start:r.end], init) {
			t.Fatalf("lost origin %+v", r)
		}
	}
	for _, tc := range [][2]string{
		{"flags = 0", "other = 0"}, {"flags = 0", "flags = 1"},
		{"v101 = slot_10", "v102 = slot_10"}, {"slot_10 = v101;", "slot_10 = v101;\n        update();"},
		{"head()", "head(&v101)"}, {"head()", "head(&v100)"}, {"if (p0", "use(slot_10);\n    if (p0"},
		{"return v100;", "use(" + result + ");\n    return v100;"}, {"observe(v101)", "observe(mutate())"},
		{"observe(v101)", "other(v101)"}, {"flags = " + result, "flags = v100"},
	} {
		src := strings.Replace(body, tc[0], tc[1], 1)
		e := emit(src)
		e.selectFieldInitializers(0, e.returnedStruct())
		if e.body.String() != src {
			t.Errorf("unexpected rewrite after %q to %q", tc[0], tc[1])
		}
	}
	e = emit(body)
	e.locals[0].spill.active = false
	e.selectFieldInitializers(0, e.returnedStruct())
	if e.body.String() != body {
		t.Error("unproven stack slot removed")
	}
}

func TestStructInitializerScope(t *testing.T) {
	e := copyTestEmitter()
	e.body.WriteString("    if (p0) {\n        v1 = 1;\n    }\n    v1 = 2;\n    v2 = v2 + 1;\n    v3 = f(v1);\n")
	locals := e.initializeTemps(0, true)
	if len(locals) != 1 || !locals["v3"] {
		t.Fatalf("declarations escaped their scope: %s", e.body.String())
	}
}
