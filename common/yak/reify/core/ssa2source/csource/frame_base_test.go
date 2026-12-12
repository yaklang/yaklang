package csource

import (
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa/pass"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func renderFrameHome(t *testing.T, tail string) string {
	t.Helper()
	ir, err := lowirtext.Parse(`target: linux/amd64 (64-bit, little-endian)
frame: sp=rsp fp=rbp flags=rflags saved=rbp,rbx growth=-1
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax
function home @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rsp
  0x1000  write_register %rbp, v1
  0x1001  jump -> b2
block b2 @ 0x1002
  0x1002  v2:i64 = read_register %rbp
  0x1002  v3:i64 = constant 0x18
  0x1002  v4:ptr64 = sub v2, v3
  0x1002  v5:i64 = read_register %rdi
  0x1002  store v4, v5 [write_memory]
` + tail)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	result, err := lowir2ssa.Convert(ctx, ir, lowir2ssa.WithMachineModel(), lowir2ssa.WithLowIRPasses(pass.DefaultNames()...))
	if err != nil {
		t.Fatal(err)
	}
	text, err := RenderSSA(ctx, result.Program, &core.Artifact{Format: core.FormatELF}, result.Machine)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func TestFrameArgumentSpill(t *testing.T) {
	text := renderFrameHome(t, "  0x1003  return v5\n")
	if strings.Contains(text, " = p0;") || !strings.Contains(text, "return p0;") {
		t.Fatalf("unused parameter home survived:\n%s", text)
	}
}

func TestFrameArgumentSpillEscapes(t *testing.T) {
	text := renderFrameHome(t, `  0x1003  write_register %rdi, v4
  0x1004  call @consume
  0x1005  return
`)
	if !strings.Contains(text, " = p0;") || !strings.Contains(text, "frame") || !strings.Contains(text, "consume(") {
		t.Fatalf("escaped home lost its initialization:\n%s", text)
	}
}

// A later write can replace a stack slot, and a merge can also skip the
// store that initialized it. A materialized load must use its own result.
func TestLoadedPointerKeepsItsAddress(t *testing.T) {
	var frame ssa.Parameter
	frame.SetId(1)
	var load ssa.Undefined
	load.SetId(2)
	e := &ssaEmitter{
		p:             &platform{pointerSize: 8},
		model:         &Model{},
		paramNames:    map[int64]string{1: "frame"},
		valueNames:    map[int64]string{2: "v2"},
		valueTypes:    map[int64]*CType{2: voidPointerCType()},
		locals:        []*ssaLocal{{Name: "slot_8", Local: &Local{Type: signedType(8)}}},
		loadResultIDs: map[int64]bool{2: true},
		loadResults:   map[int64]*ssamachine.Effect{2: {Address: &frame, Result: &load}},
	}
	info := e.analyze(&load, 0)
	if got := e.lvalue(info, signedType(8)); !strings.Contains(got, "v2") || strings.Contains(got, "slot_8") {
		t.Fatalf("dereference must use the materialized load: %s", got)
	}
	e.inlineLoads = map[int64]bool{2: true}
	// A new pass must recompute the address using the new load plan.
	e.resetEmissionPass(0)
	if got := e.lvalue(e.analyze(&load, 0), signedType(8)); !strings.Contains(got, "slot_8") {
		t.Fatalf("inline load must still read the stack slot: %s", got)
	}
}
