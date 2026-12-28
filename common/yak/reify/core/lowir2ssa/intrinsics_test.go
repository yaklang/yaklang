package lowir2ssa

import (
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

func convertAndRender(t *testing.T, irText string) (string, string, *ssa.Program) {
	t.Helper()
	ir, err := lowirtext.Parse(irText)
	if err != nil {
		t.Fatal(err)
	}
	res, err := Convert(context.Background(), ir)
	if err != nil {
		t.Fatal(err)
	}
	ssair := Text(res.Program)
	src, err := ssa2source.RenderText(context.Background(), res.Program)
	if err != nil {
		t.Fatal(err)
	}
	return ssair, src, res.Program
}

const x86Header = `target: linux/amd64 (64-bit, little-endian)
frame: sp=rsp fp=rbp flags=rflags saved=rbp,rbx,r12,r13,r14,r15 growth=-1
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax
`

const arm64Header = `target: linux/arm64 (64-bit, little-endian)
frame: sp=sp fp=x29 link=x30 flags=nzcv saved=x19,x20,x21,x22,x23,x24,x25,x26,x27,x28,x29,x30 growth=-1
registers: naming=aarch64 width=64 flags=nzcv flags_width=32 args=x0,x1,x2,x3,x4,x5,x6,x7 return=x0
`

func TestIndexedStackStoreNotElidedAndSingleBlockSelfLoop(t *testing.T) {
	irText := x86Header + `function indexed_loop @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = constant 0x0
  0x1001  write_register %rcx, v1
  0x1002  jump -> b2
block b2 @ 0x1010
  0x1010  v2:i64 = read_register %rcx
  0x1011  v3:i64 = read_register %rsp
  0x1012  v4:i64 = add v3, v2
  0x1013  v5:i64 = constant 0x18
  0x1014  v6:i64 = add v4, v5
  0x1015  store v6, v2
  0x1016  v7:i64 = constant 0x1
  0x1017  v8:i64 = add v2, v7
  0x1018  write_register %rcx, v8
  0x1019  v9:i64 = constant 0x100
  0x101a  v10:i1 = s_lt v8, v9
  0x101b  branch v10 -> b2, b3
block b3 @ 0x1030
  0x1030  v11:i64 = read_register %rcx
  0x1031  return v11`
	ssair, src, prog := convertAndRender(t, irText)
	stores := 0
	for _, op := range prog.MemFacts().AllOps() {
		if op != nil && op.OpKind == int64(ssadb.MemOpStore) {
			stores++
		}
	}
	if stores == 0 {
		t.Fatalf("indexed stack store was elided:\n%s", ssair)
	}
	if !strings.Contains(src, "while (") {
		t.Fatalf("single-block self-loop lost while:\n%s", src)
	}
}

const ppc64Header = `target: linux/ppc64 (64-bit, big-endian)
frame: sp=r1 fp=r31 flags=cr saved=r31 growth=-1
registers: naming=plain width=64 flags=cr flags_width=32 args=r3,r4,r5,r6,r7,r8 return=r3
`

// TestSIMDStoreRecordsMemoryOp checks that a 16-byte SIMD move to memory is a
// store, not an opaque intrinsic: the layout needs the written byte ranges.
func TestSIMDStoreRecordsMemoryOp(t *testing.T) {
	irText := x86Header + `function _ZN5PanelC1Ev @ 0x1000
block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  v2:i64 = constant 0x10
  0x1002  v3:ptr64 = add v1, v2
  0x1003  v4:i128 = read_register %xmm0
  0x1004  intrinsic @x86.movups, v3, %xmm0
`
	_, _, program := convertAndRender(t, irText)
	widths := make(map[int64]int)
	for _, op := range program.MemFacts().AllOps() {
		if op == nil || ssadb.MemOpKind(op.OpKind) != ssadb.MemOpStore {
			continue
		}
		widths[op.ByteWidth]++
	}
	if widths[8] != 2 {
		t.Fatalf("SIMD store recorded widths %v, want two 8-byte stores", widths)
	}
}
