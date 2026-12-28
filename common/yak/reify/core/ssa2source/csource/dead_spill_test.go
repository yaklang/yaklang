package csource

import (
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa/pass"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
)

func TestDeadFrameConstantStoreIsRemoved(t *testing.T) {
	ir, err := lowirtext.Parse(`target: linux/amd64 (64-bit, little-endian)
frame: sp=rsp fp=rbp flags=rflags saved=rbp,r12 growth=-1
registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax
function probe @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rsp
  0x1000  write_register %rbp, v1
  0x1001  jump -> b2
block b2 @ 0x1002
  0x1002  v2:i64 = read_register %rbp
  0x1002  v3:i64 = constant 0x10
  0x1002  v4:ptr64 = sub v2, v3
  0x1003  v5:i64 = read_register %rsi
  0x1004  store v4, v5 [write_memory]
  0x1005  call @opaque [call]
  0x1007  v7:i64 = read_register %rdi
  0x1008  return v7`)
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
	if strings.Contains(text, "__reify_store_u64") || strings.Contains(text, "frame_data.u64") {
		t.Fatalf("dead frame store survived:\n%s", text)
	}
}

func TestDeadPrologueSpillRemovedWhenAnotherFrameSlotEscapes(t *testing.T) {
	cases := []struct {
		name   string
		header string
		sp     string
		fp     string
		arg    string
		depth  string
		ptr    string
	}{
		{
			name: "x86_64",
			header: "target: linux/amd64 (64-bit, little-endian)\n" +
				"frame: sp=rsp fp=rbp flags=rflags saved=rbp growth=-1\n" +
				"registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax",
			sp: "rsp", fp: "rbp", arg: "rdi", depth: "i64", ptr: "ptr64",
		},
		{
			name: "aarch64",
			header: "target: darwin/arm64 (64-bit, little-endian)\n" +
				"frame: sp=sp fp=x29 lr=x30 saved=x29 growth=-1\n" +
				"registers: naming=aarch64 width=64 flags=nzcv flags_width=4 args=x0,x1,x2,x3,x4,x5,x6,x7 return=x0",
			sp: "sp", fp: "x29", arg: "x0", depth: "i64", ptr: "ptr64",
		},
		{
			name: "x86",
			header: "target: linux/i386 (32-bit, little-endian)\n" +
				"frame: sp=esp fp=ebp flags=eflags saved=ebp growth=-1\n" +
				"registers: naming=x86 width=32 flags=eflags flags_width=32 args=eax,ecx,edx return=eax",
			sp: "esp", fp: "ebp", arg: "eax", depth: "i32", ptr: "ptr32",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := tc.header + "\n" +
				"function probe @ 0x1000\nblock b1 @ 0x1000\n" +
				"  0x1000  v1:" + tc.depth + " = read_register %" + tc.sp + "\n" +
				"  0x1000  write_register %" + tc.fp + ", v1\n" +
				"  0x1001  v2:" + tc.depth + " = read_register %" + tc.fp + "\n" +
				"  0x1001  v3:" + tc.depth + " = constant 0x50\n" +
				"  0x1001  v4:" + tc.ptr + " = sub v2, v3\n" +
				"  0x1001  v5:" + tc.depth + " = read_register %" + tc.arg + "\n" +
				"  0x1002  store v4, v5 [write_memory]\n" +
				"  0x1003  v6:" + tc.depth + " = read_register %" + tc.fp + "\n" +
				"  0x1003  v7:" + tc.depth + " = constant 0x20\n" +
				"  0x1003  v8:" + tc.ptr + " = sub v6, v7\n" +
				"  0x1004  call @consume, v8 [call]\n" +
				"  0x1005  v9:" + tc.depth + " = read_register %" + tc.arg + "\n" +
				"  0x1007  return v9\n"
			ir, err := lowirtext.Parse(src)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			ctx := context.Background()
			result, err := lowir2ssa.Convert(ctx, ir, lowir2ssa.WithMachineModel(), lowir2ssa.WithLowIRPasses(pass.DefaultNames()...))
			if err != nil {
				t.Fatalf("convert: %v", err)
			}
			text, err := RenderSSA(ctx, result.Program, &core.Artifact{Format: core.FormatELF}, result.Machine)
			if err != nil {
				t.Fatalf("render: %v", err)
			}
			if strings.Contains(text, "0x50") && strings.Contains(text, "frame") {
				t.Fatalf("dead prologue spill at frame - 0x50 survived:\n%s", text)
			}
			if !strings.Contains(text, "0x20") {
				t.Fatalf("escaped frame argument was dropped:\n%s", text)
			}
		})
	}
}
