package structrecover

import (
	"bytes"
	"context"
	"encoding/binary"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

func recoverFromLowIR(t *testing.T, lines ...string) *Result {
	t.Helper()
	parsed, err := lowirtext.Parse(strings.Join(lines, "\n"))
	if err != nil {
		t.Fatalf("lowirtext.Parse failed: %v", err)
	}
	conv, err := lowir2ssa.Convert(context.Background(), parsed)
	if err != nil {
		t.Fatalf("lowir2ssa.Convert failed: %v", err)
	}
	res, err := RecoverDetailed(conv.Program, WithPointerSize(8))
	if err != nil {
		t.Fatalf("RecoverDetailed failed: %v", err)
	}
	return res
}

func TestClassBasesPEIATAndStructuralFallback(t *testing.T) {
	// Build a minimal .rdata image containing _ZTI4Both (__vmi_class_type_info)
	// with two bases: _ZTI4Left at offset 0 and _ZTI5Right at offset 16.
	const (
		rdataVA    = uint64(0x140003000)
		ztiBothVA  = uint64(0x140003158)
		ztiLeftVA  = uint64(0x140003198)
		ztiRightVA = uint64(0x1400031b0)
		iatSlotVA  = uint64(0x1400039a0)
	)
	raw := make([]byte, 0x200)
	off := int(ztiBothVA - rdataVA)
	binary.LittleEndian.PutUint64(raw[off+0:], iatSlotVA)  // vtable -> PE IAT slot
	binary.LittleEndian.PutUint64(raw[off+8:], 0)          // __type_name
	binary.LittleEndian.PutUint32(raw[off+16:], 0)         // __flags
	binary.LittleEndian.PutUint32(raw[off+20:], 2)         // __base_count = 2
	binary.LittleEndian.PutUint64(raw[off+24:], ztiLeftVA) // base[0].__base_type
	binary.LittleEndian.PutUint64(raw[off+32:], 0x0002)    // base[0]: offset=0, public
	binary.LittleEndian.PutUint64(raw[off+40:], ztiRightVA)
	binary.LittleEndian.PutUint64(raw[off+48:], 0x1002) // base[1]: offset=16, public

	makeArtifact := func(withIAT bool) *core.Artifact {
		img := &core.Image{
			Sections: []core.Section{{
				Name:           ".rdata",
				VirtualAddress: rdataVA,
				FileOffset:     0,
				FileSize:       uint64(len(raw)),
				MemorySize:     uint64(len(raw)),
			}},
			Symbols: []symbol.Symbol{
				{Name: "_ZTI4Both", Mangled: "_ZTI4Both", Address: ztiBothVA},
				{Name: "_ZTI4Left", Mangled: "_ZTI4Left", Address: ztiLeftVA},
				{Name: "_ZTI5Right", Mangled: "_ZTI5Right", Address: ztiRightVA},
			},
		}
		if withIAT {
			img.IATSlots = map[uint64]string{
				iatSlotVA: "_ZTVN10__cxxabiv121__vmi_class_type_infoE",
			}
		}
		reader, err := core.NewByteReader("test.rdata", bytes.NewReader(raw), int64(len(raw)))
		if err != nil {
			t.Fatalf("NewByteReader failed: %v", err)
		}
		return &core.Artifact{
			Target: core.Target{Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
			Image:  img,
			Reader: reader,
		}
	}

	for _, withIAT := range []bool{true, false} {
		bases := ClassBases(makeArtifact(withIAT), "_ZN4Both")
		if len(bases) != 2 {
			t.Fatalf("withIAT=%v: ClassBases len = %d, want 2 (%+v)", withIAT, len(bases), bases)
		}
		if bases[0].Class != "_ZN4Left" || bases[0].Offset != 0 {
			t.Fatalf("withIAT=%v: base[0] = %+v, want _ZN4Left@0", withIAT, bases[0])
		}
		if bases[1].Class != "_ZN5Right" || bases[1].Offset != 16 {
			t.Fatalf("withIAT=%v: base[1] = %+v, want _ZN5Right@16", withIAT, bases[1])
		}
	}
}

func TestSIMDLoadAnd128BitLoadRecovery(t *testing.T) {
	// X86 SIMD loads: movq at +0 (8B), movdqu at +8 (16B -> +8,+16), movdqu at +24 (16B -> +24,+32).
	res := recoverFromLowIR(t,
		"target: linux/amd64 (64-bit, little-endian)",
		"frame: sp=rsp fp=rbp flags=rflags saved=rbp growth=-1",
		"registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi return=rax",
		"function simd_reader @ 0x1000",
		"block b1 @ 0x1000",
		"  0x1000  v1:ptr64 = read_register %rdi [read_register]",
		"  0x1001  v2:i128 = intrinsic @x86.movq, %xmm0, v1 [read_memory]",
		"  0x1002  v3:i64 = constant 0x8",
		"  0x1003  v4:ptr64 = add v1, v3",
		"  0x1004  v5:i128 = intrinsic @x86.movdqu, %xmm1, v4 [read_memory]",
		"  0x1005  v6:i64 = constant 0x18",
		"  0x1006  v7:ptr64 = add v1, v6",
		"  0x1007  v8:i128 = intrinsic @x86.movdqu, %xmm2, v7 [read_memory]",
		"  0x1008  return",
	)
	if len(res.Structs) != 1 {
		t.Fatalf("got %d structs, want 1: %+v", len(res.Structs), res.Structs)
	}
	s := res.Structs[0]
	if s.Size != 40 || len(s.Fields) != 5 {
		t.Fatalf("got size=%d fields=%+v, want size=40 with 5 8-byte words", s.Size, s.Fields)
	}

	// AArch64-style 128-bit load (LDR q0, [x0]; LDUR q1, [x0, #24]) covers +0,+8 and +24,+32.
	resArm := recoverFromLowIR(t,
		"target: linux/arm64 (64-bit, little-endian)",
		"frame: sp=sp fp=x29 link=x30 flags=nzcv saved=x19,x20 growth=-1",
		"registers: naming=arm64 width=64 flags=nzcv flags_width=4 args=x0,x1 return=x0",
		"function arm_qload @ 0x2000",
		"block b1 @ 0x2000",
		"  0x2000  v1:ptr64 = read_register %x0 [read_register]",
		"  0x2001  v2:i128 = load v1 [read_memory]",
		"  0x2002  v3:i64 = constant 0x18",
		"  0x2003  v4:ptr64 = add v1, v3",
		"  0x2004  v5:i128 = load v4 [read_memory]",
		"  0x2005  return",
	)
	if len(resArm.Structs) != 1 || resArm.Structs[0].Size != 40 {
		t.Fatalf("arm 128-bit load recovered %+v, want 1 struct of size 40", resArm.Structs)
	}
}

func TestFunctionPointerThroughCastAndUnify(t *testing.T) {
	res := recoverFromLowIR(t,
		"target: linux/amd64 (64-bit, little-endian)",
		"frame: sp=rsp fp=rbp flags=rflags saved=rbp growth=-1",
		"registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi return=rax",
		"function invoke_cb @ 0x1000",
		"block b1 @ 0x1000",
		"  0x1000  v1:ptr64 = read_register %rdi [read_register]",
		"  0x1001  v2:i64 = load v1 [read_memory]",
		"  0x1002  v3:i64 = constant 0x8",
		"  0x1003  v4:ptr64 = add v1, v3",
		"  0x1004  v5:i64 = load v4 [read_memory]",
		"  0x1005  v6:ptr64 = copy v5",
		"  0x1006  call v6 [call]",
		"  0x1007  return",
	)
	if len(res.Structs) != 1 {
		t.Fatalf("got %d structs, want 1", len(res.Structs))
	}
	found := false
	for _, f := range res.Structs[0].Fields {
		if f.Offset == 8 {
			found = true
			if f.Kind != KindPointer || !f.FunctionPointer {
				t.Fatalf("field +8 = %+v, want KindPointer with FunctionPointer=true", f)
			}
		}
	}
	if !found {
		t.Fatalf("missing field +8 in %+v", res.Structs[0].Fields)
	}
}

func TestRecursivePhiAndRecursiveCallRecovery(t *testing.T) {
	// Iterative linked-list traversal: while (p) { sum += p->val; p = p->next; }
	resList := recoverFromLowIR(t,
		"target: linux/amd64 (64-bit, little-endian)",
		"frame: sp=rsp fp=rbp flags=rflags saved=rbp growth=-1",
		"registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi return=rax",
		"function sum_list @ 0x1000",
		"block b1 @ 0x1000",
		"  0x1000  v1:ptr64 = read_register %rdi [read_register]",
		"  0x1001  v2:i64 = constant 0x0",
		"  0x1002  write_register %rax, v2 [write_register]",
		"  0x1003  v3:i1 = equal v1, v2",
		"  0x1004  branch v3 -> b3, b2",
		"block b2 @ 0x1010",
		"  0x1010  v4:ptr64 = read_register %rdi [read_register]",
		"  0x1011  v5:i64 = constant 0x8",
		"  0x1012  v6:ptr64 = add v4, v5",
		"  0x1013  v7:i64 = load v6 [read_memory]",
		"  0x1014  v8:i64 = read_register %rax [read_register]",
		"  0x1015  v9:i64 = add v8, v7",
		"  0x1016  write_register %rax, v9 [write_register]",
		"  0x1017  v10:ptr64 = load v4 [read_memory]",
		"  0x1018  write_register %rdi, v10 [write_register]",
		"  0x1019  v11:i64 = constant 0x0",
		"  0x101a  v12:i1 = equal v10, v11",
		"  0x101b  branch v12 -> b3, b2",
		"block b3 @ 0x1020",
		"  0x1020  v13:i64 = read_register %rax [read_register]",
		"  0x1021  return v13",
	)
	if len(resList.Structs) != 1 || !resList.Structs[0].Recursive {
		t.Fatalf("sum_list recovered %+v, want 1 recursive struct", resList.Structs)
	}

	// Recursive tree traversal: sum_tree(n->left) + n->val
	resTree := recoverFromLowIR(t,
		"target: linux/amd64 (64-bit, little-endian)",
		"frame: sp=rsp fp=rbp flags=rflags saved=rbp growth=-1",
		"registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi return=rax",
		"function sum_tree @ 0x2000",
		"block b1 @ 0x2000",
		"  0x2000  v1:ptr64 = read_register %rdi [read_register]",
		"  0x2001  v2:i64 = constant 0x10",
		"  0x2002  v3:ptr64 = add v1, v2",
		"  0x2003  v4:i32 = load v3 [read_memory]",
		"  0x2004  v5:ptr64 = load v1 [read_memory]",
		"  0x2005  write_register %rdi, v5 [write_register]",
		"  0x2006  call @sum_tree [call]",
		"  0x2007  return",
	)
	if len(resTree.Structs) != 1 || !resTree.Structs[0].Recursive {
		t.Fatalf("sum_tree recovered %+v, want 1 recursive struct", resTree.Structs)
	}
}

func TestBiasedInductionPhiAndUnrollTrimming(t *testing.T) {
	// 2x-unrolled array-of-16B-structs loop with biased pointer r10 = rdi + 28, r10 += 32.
	res := recoverFromLowIR(t,
		"target: linux/amd64 (64-bit, little-endian)",
		"frame: sp=rsp fp=rbp flags=rflags saved=rbp growth=-1",
		"registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi return=rax",
		"function scan_entries @ 0x1000",
		"block b1 @ 0x1000",
		"  0x1000  v1:ptr64 = read_register %rdi [read_register]",
		"  0x1001  v2:i64 = constant 0x1c",
		"  0x1002  v3:ptr64 = add v1, v2",
		"  0x1003  write_register %r10, v3 [write_register]",
		"  0x1004  jump -> b2",
		"block b2 @ 0x1010",
		"  0x1010  v4:ptr64 = read_register %r10 [read_register]",
		"  0x1011  v5:i64 = constant 0x1c",
		"  0x1012  v6:ptr64 = sub v4, v5",
		"  0x1013  v7:i64 = load v6 [read_memory]",
		"  0x1014  v8:i64 = constant 0x14",
		"  0x1015  v9:ptr64 = sub v4, v8",
		"  0x1016  v10:i32 = load v9 [read_memory]",
		"  0x1017  v11:i64 = constant 0x10",
		"  0x1018  v12:ptr64 = sub v4, v11",
		"  0x1019  v13:i8 = load v12 [read_memory]",
		"  0x101a  v14:i64 = constant 0xc",
		"  0x101b  v15:ptr64 = sub v4, v14",
		"  0x101c  v16:i64 = load v15 [read_memory]",
		"  0x101d  v17:i64 = constant 0x4",
		"  0x101e  v18:ptr64 = sub v4, v17",
		"  0x101f  v19:i32 = load v18 [read_memory]",
		"  0x1020  v20:i8 = load v4 [read_memory]",
		"  0x1021  v21:i64 = constant 0x20",
		"  0x1022  v22:ptr64 = add v4, v21",
		"  0x1023  write_register %r10, v22 [write_register]",
		"  0x1024  v23:i64 = read_register %rsi [read_register]",
		"  0x1025  v24:i64 = constant 0x0",
		"  0x1026  v25:i1 = equal v23, v24",
		"  0x1027  branch v25 -> b3, b2",
		"block b3 @ 0x1030",
		"  0x1030  return",
	)
	if len(res.Structs) != 1 {
		t.Fatalf("got %d structs, want 1: %+v", len(res.Structs), res.Structs)
	}
	s := res.Structs[0]
	if s.Size != 16 || len(s.Fields) != 3 {
		t.Fatalf("got size=%d fields=%+v, want size=16 with offsets 0,8,12", s.Size, s.Fields)
	}
	wantOffs := []int64{0, 8, 12}
	for i, w := range wantOffs {
		if s.Fields[i].Offset != w {
			t.Fatalf("field[%d].Offset = %d, want %d", i, s.Fields[i].Offset, w)
		}
	}
}

func TestNonNegativeFrameSpillRecovery(t *testing.T) {
	// Win64 -O0 style: spill rcx to [rsp+0x20], write [p+0], reload p from [rsp+0x20],
	// read [p+4] (1B) and [p+8] (8B), then reload p and read [p+0] (4B).
	res := recoverFromLowIR(t,
		"target: windows/amd64 (64-bit, little-endian)",
		"frame: sp=rsp fp=rbp flags=rflags saved=rbp,rbx,rdi,rsi growth=-1",
		"registers: naming=x86 width=64 flags=rflags flags_width=64 args=rcx,rdx,r8,r9 return=rax",
		"function use_pod_o0 @ 0x1000",
		"block b1 @ 0x1000",
		"  0x1000  v1:ptr64 = read_register %rsp [read_register]",
		"  0x1001  v2:i64 = constant 0x28",
		"  0x1002  v3:ptr64 = sub v1, v2",
		"  0x1003  write_register %rsp, v3 [write_register]",
		"  0x1004  v4:ptr64 = read_register %rcx [read_register]",
		"  0x1005  v5:i64 = constant 0x20",
		"  0x1006  v6:ptr64 = add v3, v5",
		"  0x1007  store v6, v4 [write_memory]",
		"  0x1008  v7:ptr64 = load v6 [read_memory]",
		"  0x1009  v8:i32 = load v7 [read_memory]",
		"  0x100a  v9:i32 = constant 0x1",
		"  0x100b  v10:i32 = add v8, v9",
		"  0x100c  store v7, v10 [write_memory]",
		"  0x100d  v11:ptr64 = load v6 [read_memory]",
		"  0x100e  v12:i64 = constant 0x4",
		"  0x100f  v13:ptr64 = add v11, v12",
		"  0x1010  v14:i8 = load v13 [read_memory]",
		"  0x1011  v15:i64 = constant 0x8",
		"  0x1012  v16:ptr64 = add v11, v15",
		"  0x1013  v17:i64 = load v16 [read_memory]",
		"  0x1014  v18:ptr64 = load v6 [read_memory]",
		"  0x1015  v19:i32 = load v18 [read_memory]",
		"  0x1016  return v17",
	)
	if len(res.Structs) != 1 {
		t.Fatalf("got %d structs, want 1: %+v", len(res.Structs), res.Structs)
	}
	s := res.Structs[0]
	if s.Size != 16 || s.Union || len(s.Fields) != 3 {
		t.Fatalf("got size=%d union=%v fields=%+v, want size=16 union=false 3 fields (0:4, 4:1, 8:8)", s.Size, s.Union, s.Fields)
	}
	if s.Fields[0].Offset != 0 || s.Fields[0].Size != 4 || s.Fields[1].Offset != 4 || s.Fields[1].Size != 1 || s.Fields[2].Offset != 8 || s.Fields[2].Size != 8 {
		t.Fatalf("unexpected fields: %+v", s.Fields)
	}
}

func TestGlobalScalarFunctionPointerNotRecoveredAsStruct(t *testing.T) {
	// ELF _init pattern: `mov rax, [0x403fe8]; call rax` loads a single scalar
	// global function pointer (e.g. __gmon_start__@GOTPCREL). It must not be
	// emitted as a bogus 1-field `struct recovered_0x8`.
	res := recoverFromLowIR(t,
		"target: linux/amd64 (64-bit, little-endian)",
		"frame: sp=rsp fp=rbp flags=rflags saved=rbp growth=-1",
		"registers: naming=x86 width=64 flags=rflags flags_width=64 args=rdi,rsi return=rax",
		"function _init @ 0x401000",
		"block b1 @ 0x401000",
		"  0x401000  v1:ptr64 = constant 0x403fe8",
		"  0x401004  v2:i64 = load v1 [read_memory]",
		"  0x401008  v3:ptr64 = copy v2",
		"  0x401009  call v3 [call]",
		"  0x40100c  return",
	)
	if len(res.Structs) != 0 {
		t.Fatalf("got %d structs for scalar global fn ptr, want 0: %+v", len(res.Structs), res.Structs)
	}
}
