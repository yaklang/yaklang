package csource

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestIndexedPointerArray(t *testing.T) {
	e := &ssaEmitter{p: &platform{pointerSize: 8}, model: &Model{}, declNameTypes: map[string]*CType{"v2": voidPointerCType()}}
	info := addressInfo{base: "v2", baseType: voidPointerCType(), index: "i", stride: 8, disp: 8}
	elem := voidPointerCType()
	e.memoryLvalue(info, elem)
	if got := e.elementUses["v2"]; got.pointee != "void *" || got.count != 1 {
		t.Fatalf("array element: %+v", got)
	}
	e.declNameTypes["v2"] = &CType{Kind: TypePointer, Alias: "void * *", Size: 8}
	if got := e.memoryLvalue(info, elem); got != "v2[(i + 0x1)]" {
		t.Fatalf("index: %s", got)
	}
	info.baseType = &CType{Kind: TypePointer, Elem: &CType{Kind: TypeStruct, Name: "cell", Size: 8}}
	if e.pointerArrayAccess(info, elem) {
		t.Fatal("lost recovered struct")
	}
	info.baseType = voidPointerCType()
	e.model.HasDWARF = true
	if e.pointerArrayAccess(info, elem) {
		t.Fatal("replaced debug type")
	}
	e.model.HasDWARF = false
	info.stride = 4
	if e.pointerArrayAccess(info, elem) {
		t.Fatal("mismatched stride")
	}
	e.p.pointerSize = 4
	if e.pointerArrayAccess(info, e.p.pointerType()) {
		t.Fatal("used 64-bit declaration on a 32-bit target")
	}
}

func TestNarrowLoadMerge(t *testing.T) {
	const ir = `target: linux/amd64 (64-bit, little-endian)
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx return=rax
function probe @ 0x1000
block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  v2:ptr64 = read_register %rsi
  0x1002  v3:i64 = read_register %rdx
  0x1003  branch v3 -> b2, b3
block b2 @ 0x1004
  0x1004  v4:i32 = load v1 [read_memory]
  0x1005  v5:ptr64 = zext v4
  0x1006  write_register %rbx, v5
  0x1007  jump -> b4
block b3 @ 0x1008
  0x1008  v6:i32 = load v2 [read_memory]
  0x1009  v7:ptr64 = zext v6
  0x100a  write_register %rbx, v7
  0x100b  jump -> b4
block b4 @ 0x100c
  0x100c  v8:ptr64 = read_register %rbx
  0x100d  v9:i32 = trunc v8
  0x100e  v10:i64 = zext v9
  0x100f  call @observe, v10 [call]
  0x1010  return`
	if code := renderPointerLoad(t, ir, 32); !strings.Contains(code, "uintptr_t v") || strings.Contains(code, "(void *)") {
		t.Errorf("narrow input:\n%s", code)
	}
	full := strings.Replace(ir, "@observe, v10", "@observe, v8", 1)
	if code := renderPointerLoad(t, full, 32); !strings.Contains(code, "(void *)") {
		t.Errorf("lost pointer read:\n%s", code)
	}
}

func renderPointerLoad(t *testing.T, body string, width uint16) string {
	t.Helper()
	ctx := context.Background()
	parsed, err := lowirtext.Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	r, err := lowir2ssa.Convert(ctx, parsed, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatal(err)
	}
	defer r.Program.Cache.CloseWithoutSave()
	// Simulate pointer inference on the register without changing the
	// width of either machine read.
	for _, effects := range r.Machine.Effects {
		for _, fx := range effects {
			if fx.Width == width && fx.Result != nil {
				fx.Result.SetType(ssa.NewBasicType(ssa.NumberTypeKind, "ptr64"))
			}
		}
	}
	code, err := RenderSSA(ctx, r.Program, &core.Artifact{Format: core.FormatELF}, r.Machine)
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func TestNarrowIntegerRead(t *testing.T) {
	const ir = `target: linux/amd64 (64-bit, little-endian)
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx return=rax
function probe @ 0x1000
block b1 @ 0x1000
  0x1000  v1:ptr64 = constant 0x4000
  0x1001  v2:i%d = load v1 [read_memory]
  0x1002  v3:ptr64 = zext v2
  0x1003  v4:i64 = zext v3
  0x1004  call @observe, v4 [call]
  0x1005  return`
	for _, width := range []uint16{8, 16, 32} {
		body := fmt.Sprintf(ir, width)
		code := renderPointerLoad(t, body, width)
		if !strings.Contains(code, "uintptr_t v") || !strings.Contains(code, fmt.Sprintf("(uint%d_t *)", width)) || strings.Contains(code, "(void *)") {
			t.Errorf("integer input %d:\n%s", width, code)
		}
		ptr := renderPointerLoad(t, strings.Replace(body, "@observe, v4", "@observe, v3", 1), width)
		if !strings.Contains(ptr, "(void *)") {
			t.Errorf("pointer input %d:\n%s", width, ptr)
		}
	}
}
