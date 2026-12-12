package csource

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
)

func TestAbsoluteViewPreservesEffects(t *testing.T) {
	ir, err := lowirtext.Parse(`target: linux/amd64 (64-bit, little-endian)
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax
function probe @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:ptr64 = constant 0x8000
  0x1002  v3:i64 = load v2 [read_memory]
  0x1003  v4:i64 = add v1, v3
  0x1004  store v2, v4 [write_memory]
  0x1005  call @observe [call]
  0x1006  v5:i64 = load v2 [read_memory]
  0x1007  return v5`)
	if err != nil {
		t.Fatal(err)
	}
	insts := ir.Functions[0].Blocks[0].Instructions
	for i := range insts {
		insts[i].ID, insts[i].Size, insts[i].Bytes = core.InstructionID(i+1), 1, []byte{byte(i + 1)}
	}
	ctx := context.Background()
	result, err := lowir2ssa.Convert(ctx, ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatal(err)
	}
	render := func(image *core.Image) *RenderedSource {
		a := &core.Artifact{Format: core.FormatELF, Image: image}
		r, err := RenderSSAWithOptions(ctx, result.Program, a, result.Machine, RenderOptions{CodeOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	plain := render(nil)
	mapped := render(&core.Image{Sections: []core.Section{
		{Name: ".bss", VirtualAddress: 0x8000, MemorySize: 32, Writable: true},
	}})
	const access = "(*p_8000)"
	if strings.Count(mapped.Text, access) != 3 ||
		!strings.Contains(mapped.Text, "uint64_t *const p_8000 = (uint64_t *)(0x8000ULL);") ||
		!strings.Contains(mapped.Text, "(*p_8000) = ") ||
		!strings.Contains(mapped.Text, "observe();\n    return (*p_8000);") {
		t.Fatalf("load, store, call and fresh load:\n%s", mapped.Text)
	}
	// The same accesses without an image stay literal. Expanding the pointer
	// should recover every statement and its original instruction locations.
	statements := func(r *RenderedSource) []core.SourceMapLine {
		var lines []core.SourceMapLine
		for _, l := range r.SourceMap {
			if len(l.Instructions) > 0 {
				l.Line = 0
				l.Text = strings.ReplaceAll(l.Text, access, "(*((uint64_t *)(0x8000ULL)))")
				lines = append(lines, l)
			}
		}
		return lines
	}

	got, want := statements(mapped), statements(plain)
	if len(got) == 0 || !reflect.DeepEqual(got, want) {
		t.Fatal("instruction mappings changed")
	}
}

func TestAbsoluteElementBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name            string
		addr, remaining uint64
		n               int
		collision, want bool
	}{
		{"twice", 0x8000, 8, 2, false, false},
		{"three", 0x8000, 8, 3, false, true},
		{"unaligned", 0x8004, 8, 3, false, false},
		{"short", 0x8000, 7, 3, false, false},
		{"wide", 0x100008000, 8, 3, false, false},
		{"collision", 0x8000, 8, 3, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := &ssaEmitter{p: &platform{pointerSize: 4}, absoluteUses: make(map[absoluteAccess]int)}
			if tc.collision {
				e.body.WriteString("p_8000();\n")
			}
			for i := 0; i < tc.n; i++ {
				e.absoluteElement(tc.addr, tc.remaining, unsignedType(8))
			}
			e.planAbsoluteViews()
			name, ok := e.absoluteElement(tc.addr, tc.remaining, unsignedType(8))
			if ok != tc.want || ok && name != fmt.Sprintf("(*p_%x)", tc.addr) {
				t.Errorf("got %q %t", name, ok)
			}
			if _, ok := e.absoluteElement(tc.addr, tc.remaining, unsignedType(4)); ok {
				t.Fatal("changed access width")
			}
		})
	}
}
