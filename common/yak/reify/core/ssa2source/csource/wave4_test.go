package csource

import (
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestWave4PPC64TLSBaseExprAndPointerUsed32(t *testing.T) {
	ppcEmitter := &ssaEmitter{artifact: &core.Artifact{Target: core.Target{Architecture: core.ArchPPC64}}}
	if got, ok := ppcEmitter.tlsBaseExpr(core.TLSBaseIntrinsic); !ok || got != "(uint64_t)(uintptr_t)(__reify_tls + 32768)" {
		t.Fatalf("ppc64 tlsBaseExpr = %q, %v; want __reify_tls + 32768", got, ok)
	}
	amd64Emitter := &ssaEmitter{artifact: &core.Artifact{Target: core.Target{Architecture: core.ArchAMD64}}}
	if got, ok := amd64Emitter.tlsBaseExpr(core.TLSBaseIntrinsic); !ok || got != "(uint64_t)(uintptr_t)__reify_tls" {
		t.Fatalf("amd64 tlsBaseExpr = %q, %v; want __reify_tls", got, ok)
	}

	// Verify computePointerUsed32 marks a 32-bit pointer param used in load,
	// while NOT marking an integer index added to an image constant address.
	src := `target: linux/i386 (32-bit, little-endian)
function f1 @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i32 = read_register %eax [read_register]
  0x1000  v2:i32 = read_register %edx [read_register]
  0x1000  v3:i32 = constant 0x10000
  0x1000  v4:i32 = add v1, v3
  0x1000  v5:i32 = load v4 [read_memory]
  0x1000  v6:i32 = load v2 [read_memory]
  0x1000  v7:i32 = add v5, v6
  0x1000  write_register %eax, v7 [write_register]
  0x1004  return [may_trap, unknown]
`
	ir, err := lowirtext.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	ir.Registers = core.RegisterModel{
		Naming:    core.RegisterNamingPlain,
		Width:     32,
		Arguments: []string{"eax", "edx"},
		Return:    "eax",
	}
	ir.Frame = core.FrameModel{StackPointer: "esp", FramePointer: "ebp"}
	res, err := lowir2ssa.Convert(context.Background(), ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatalf("Convert failed: %v", err)
	}
	var fn *ssa.Function
	res.Program.Funcs.ForEach(func(_ string, f *ssa.Function) bool {
		if f != nil && !f.IsExtern() {
			fn = f
			return false
		}
		return true
	})
	if fn == nil || len(fn.Params) < 2 {
		t.Fatalf("expected function with >= 2 params, got %v", fn)
	}
	emitter := &ssaEmitter{
		artifact: &core.Artifact{
			Target: core.Target{Architecture: core.Arch386, Bits: 32},
			Image: &core.Image{
				Sections: []core.Section{{Name: ".rodata", VirtualAddress: 0x10000, MemorySize: 0x100, FileSize: 0x100, Alloc: true}},
			},
		},
		machine:        res.Machine,
		ptrUsed32Cache: make(map[int64]map[int64]bool),
	}
	used := emitter.computePointerUsed32(fn)
	if used[fn.Params[0]] {
		t.Fatalf("integer offset param added to image constant address must NOT be in ptrUsed32")
	}
	if !used[fn.Params[1]] {
		t.Fatalf("directly dereferenced param must be in ptrUsed32")
	}
}

func TestWave4CBigEndianAndPtr32Helpers(t *testing.T) {
	if got := wrapBSwap("x", 8); got != "__builtin_bswap64((uint64_t)(x))" {
		t.Fatalf("wrapBSwap(8) = %q", got)
	}
	nodeStruct := &CType{Kind: TypeStruct, Name: "ItemNode"}
	em := &ssaEmitter{model: &Model{Structs: map[string]*StructDef{
		"ItemNode": {
			Name: "ItemNode",
			Size: 8,
			Fields: []Field{
				{Name: "val", Type: unsignedType(4), Offset: 0, Size: 4},
				{Name: "next", Type: &CType{Kind: TypePointer, Elem: unsignedType(1)}, Offset: 4, Size: 4},
			},
		},
	}}}
	if !em.typeContainsPointer(nodeStruct) {
		t.Fatal("expected typeContainsPointer to detect nested pointer field")
	}
	arrOfNode := &CType{Kind: TypeArray, Elem: nodeStruct, Len: 4}
	if !em.typeContainsPointer(arrOfNode) {
		t.Fatal("expected typeContainsPointer to detect pointer inside array-of-struct")
	}
	scalarArr := &CType{Kind: TypeArray, Elem: unsignedType(4), Len: 6}
	if em.typeContainsPointer(scalarArr) {
		t.Fatal("expected scalar array to report typeContainsPointer == false")
	}

	// Render a big-endian 64-bit load+store and verify bswap64 is emitted.
	beSrc := `target: linux/s390x (64-bit, big-endian)
function f_be @ 0x1000
block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %r2 [read_register]
  0x1000  v2:i64 = load v1 [read_memory]
  0x1004  v3:i64 = constant 0x1
  0x1004  v4:i64 = add v2, v3
  0x1004  store v1, v4 [write_memory]
  0x1008  write_register %r2, v4 [write_register]
  0x1008  return [may_trap, unknown]
`
	ir, err := lowirtext.Parse(beSrc)
	if err != nil {
		t.Fatal(err)
	}
	ir.Registers = core.RegisterModel{
		Naming:    core.RegisterNamingPlain,
		Width:     64,
		Arguments: []string{"r2"},
		Return:    "r2",
	}
	ir.Frame = core.FrameModel{StackPointer: "r15"}
	res, err := lowir2ssa.Convert(context.Background(), ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatalf("Convert failed: %v", err)
	}
	art := &core.Artifact{Target: core.Target{OS: core.OSLinux, Architecture: core.ArchS390X, Bits: 64, ByteOrder: core.BigEndian}}
	out, err := RenderSSAWithOptions(context.Background(), res.Program, art, res.Machine, RenderOptions{})
	if err != nil {
		t.Fatalf("Render failed: %v", err)
	}
	if !containsAll(out.Text, "__builtin_bswap64") {
		t.Fatalf("expected BE 64-bit load/store to emit __builtin_bswap64, got:\n%s", out.Text)
	}

	// Render a 32-bit function with frame and signed negative offset pointer arithmetic.
	armSrc := `target: linux/arm (32-bit, little-endian)
function f_arm32 @ 0x2000
block b1 @ 0x2000
  0x2000  v1:ptr32 = read_register %r0 [read_register]
  0x2000  v2:i32 = read_register %r1 [read_register]
  0x2000  v3:ptr32 = sub v1, v2
  0x2000  v4:i8 = load v3 [read_memory]
  0x2004  v5:i32 = zext v4
  0x2004  v6:i32 = read_register %sp [read_register]
  0x2004  v7:i32 = constant 0x10
  0x2004  v8:ptr32 = sub v6, v7
  0x2004  store v8, v5 [write_memory]
  0x2008  write_register %r0, v5 [write_register]
  0x2008  return [may_trap, unknown]
`
	armIR, err := lowirtext.Parse(armSrc)
	if err != nil {
		t.Fatal(err)
	}
	armIR.Registers = core.RegisterModel{
		Naming:    core.RegisterNamingPlain,
		Width:     32,
		Arguments: []string{"r0", "r1"},
		Return:    "r0",
	}
	armIR.Frame = core.FrameModel{StackPointer: "sp"}
	armRes, err := lowir2ssa.Convert(context.Background(), armIR, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatalf("Convert arm32 failed: %v", err)
	}
	armArt := &core.Artifact{Target: core.Target{OS: core.OSLinux, Architecture: core.ArchARM, Bits: 32, ByteOrder: core.LittleEndian}}
	armOut, err := RenderSSAWithOptions(context.Background(), armRes.Program, armArt, armRes.Machine, RenderOptions{})
	if err != nil {
		t.Fatalf("Render arm32 failed: %v", err)
	}
	if !containsAll(armOut.Text, "__reify_stack32", "__reify_p32(", "(uintptr_t)(intptr_t)(int32_t)(") {
		t.Fatalf("expected 32-bit stack32, p32, and signed 32-bit pointer offset, got:\n%s", armOut.Text)
	}
}

func TestWave4DPtr32SignExtAndStructPtrFieldLayout(t *testing.T) {
	em := &ssaEmitter{
		p: &platform{arch: core.ArchARM, bits: 32, pointerSize: 4},
	}
	em.emitPtr32Helper()
	p32 := em.out.String()
	if !containsAll(p32, "0xffffffff80000000ULL") {
		t.Fatalf("expected __reify_p32 to handle sign-extended 32-bit pointers, got:\n%s", p32)
	}
	em.out.Reset()
	sd := &StructDef{
		Name: "ListNode32",
		Size: 8,
		Fields: []Field{
			{Name: "val", Type: unsignedType(4), Offset: 0, Size: 4},
			{Name: "next", Type: &CType{Kind: TypePointer, Elem: unsignedType(1), Size: 4}, Offset: 4, Size: 4},
		},
	}
	em.structDef(sd)
	got := em.out.String()
	if !containsAll(got, "__SIZEOF_POINTER__ == 4", "uint8_t *next;", "uint32_t next;") {
		t.Fatalf("expected 32-bit struct pointer field to guard pointer vs uint32_t, got:\n%s", got)
	}
}

func TestWave4GPPC64BEBackChainDoesNotBlockLocalPromotion(t *testing.T) {
	ppcSrc := `target: linux/ppc64 (64-bit, big-endian)
function f_ppc_bc @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %r1 [read_register]
  0x1000  v2:i64 = constant 0x90
  0x1000  v3:ptr64 = sub v1, v2
  0x1000  store v3, v1 [write_memory]
  0x1004  v4:i64 = read_register %r3 [read_register]
  0x1004  v5:i64 = constant 0x20
  0x1004  v6:ptr64 = sub v1, v5
  0x1004  store v6, v4 [write_memory]
  0x1008  v7:i64 = constant 0x10
  0x1008  v8:ptr64 = sub v1, v7
  0x1008  call 0x2000, v8 [call]
  0x100c  write_register %r3, v4 [write_register]
  0x100c  return [may_trap, unknown]
`
	ir, err := lowirtext.Parse(ppcSrc)
	if err != nil {
		t.Fatal(err)
	}
	ir.Registers = core.RegisterModel{
		Naming:    core.RegisterNamingPlain,
		Width:     64,
		Arguments: []string{"r3", "r4"},
		Return:    "r3",
	}
	ir.Frame = core.FrameModel{StackPointer: "r1"}
	res, err := lowir2ssa.Convert(context.Background(), ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatalf("Convert failed: %v", err)
	}
	var fn *ssa.Function
	res.Program.Funcs.ForEach(func(_ string, f *ssa.Function) bool {
		if f != nil && !f.IsExtern() {
			fn = f
			return false
		}
		return true
	})
	if fn == nil {
		t.Fatal("expected non-nil function")
	}
	em := &ssaEmitter{
		artifact: &core.Artifact{Target: core.Target{OS: core.OSLinux, Architecture: core.ArchPPC64, Bits: 64, ByteOrder: core.BigEndian}},
		p:        &platform{arch: core.ArchPPC64, bits: 64, pointerSize: 8},
		machine:  res.Machine,
		fn:       fn,
	}
	fe := em.computeFrameEscapes()
	if fe.allEscape {
		t.Fatalf("expected back-chain store and direct frame arg NOT to set allEscape; got offsets=%v", fe.offsets)
	}
	if fe.escapesSlot(-0x20, 8) {
		t.Fatalf("expected non-escaping pointer local at -0x20 NOT to be blocked by back-chain store; got offsets=%v", fe.offsets)
	}
	if !fe.escapesSlot(-0x10, 4) {
		t.Fatalf("expected escaping scalar local at -0x10 to be blocked from promotion; got offsets=%v", fe.offsets)
	}
}

func TestWave4GMIPSOrFPForwardsPointsArrayIndex(t *testing.T) {
	for _, tc := range []struct {
		name  string
		order string
		bo    core.ByteOrder
	}{
		{name: "mips", order: "big-endian", bo: core.BigEndian},
		{name: "mipsel", order: "little-endian", bo: core.LittleEndian},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := `target: linux/mips (32-bit, ` + tc.order + `)
function sum_points @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i32 = read_register %sp [read_register]
  0x1000  v2:i32 = constant 0x20
  0x1000  v3:i32 = sub v1, v2
  0x1000  write_register %sp, v3 [write_register]
  0x1004  v4:i32 = constant 0x1c
  0x1004  v5:ptr32 = add v3, v4
  0x1004  v6:i32 = read_register %fp [read_register]
  0x1004  store v5, v6 [write_memory]
  0x1008  v7:i32 = constant 0x0
  0x1008  v8:i32 = or v3, v7
  0x1008  write_register %fp, v8 [write_register]
  0x100c  v9:i32 = read_register %a0 [read_register]
  0x100c  v10:i32 = constant 0x18
  0x100c  v11:ptr32 = add v8, v10
  0x100c  store v11, v9 [write_memory]
  0x1010  v12:i32 = read_register %a1 [read_register]
  0x1010  v13:i32 = constant 0x14
  0x1010  v14:ptr32 = add v8, v13
  0x1010  store v14, v12 [write_memory]
  0x1014  v15:i32 = constant 0x10
  0x1014  v16:ptr32 = add v8, v15
  0x1014  store v16, v7 [write_memory]
  0x1018  v17:i32 = constant 0xc
  0x1018  v18:ptr32 = add v8, v17
  0x1018  store v18, v7 [write_memory]
  0x101c  jump -> b2
block b2 @ 0x1020
  0x1020  v19:i32 = read_register %fp [read_register]
  0x1020  v20:i32 = constant 0xc
  0x1020  v21:ptr32 = add v19, v20
  0x1020  v22:i32 = load v21 [read_memory]
  0x1024  v23:i32 = constant 0x14
  0x1024  v24:ptr32 = add v19, v23
  0x1024  v25:i32 = load v24 [read_memory]
  0x1028  v26:i1 = slt v22, v25
  0x1028  branch v26 -> b3, b4
block b3 @ 0x102c
  0x102c  v27:i32 = read_register %fp [read_register]
  0x102c  v28:i32 = constant 0x18
  0x102c  v29:ptr32 = add v27, v28
  0x102c  v30:i32 = load v29 [read_memory]
  0x1030  v31:i32 = constant 0xc
  0x1030  v32:ptr32 = add v27, v31
  0x1030  v33:i32 = load v32 [read_memory]
  0x1034  v34:i32 = constant 0x3
  0x1034  v35:i32 = shl v33, v34
  0x1034  v36:ptr32 = add v30, v35
  0x1034  v37:i32 = load v36 [read_memory]
  0x1038  v38:i32 = constant 0x4
  0x1038  v39:ptr32 = add v36, v38
  0x1038  v40:i32 = load v39 [read_memory]
  0x103c  v41:i32 = add v37, v40
  0x1040  v42:i32 = constant 0x10
  0x1040  v43:ptr32 = add v27, v42
  0x1040  v44:i32 = load v43 [read_memory]
  0x1044  v45:i32 = add v44, v41
  0x1044  store v43, v45 [write_memory]
  0x1048  v46:i32 = constant 0x1
  0x1048  v47:i32 = add v33, v46
  0x1048  store v32, v47 [write_memory]
  0x104c  jump -> b2
block b4 @ 0x1050
  0x1050  v48:i32 = read_register %fp [read_register]
  0x1050  v49:i32 = constant 0x10
  0x1050  v50:ptr32 = add v48, v49
  0x1050  v51:i32 = load v50 [read_memory]
  0x1050  write_register %v0, v51 [write_register]
  0x1054  return [may_trap, unknown]
`
			ir, err := lowirtext.Parse(src)
			if err != nil {
				t.Fatal(err)
			}
			ir.Registers = core.RegisterModel{
				Naming:    core.RegisterNamingPlain,
				Width:     32,
				Arguments: []string{"a0", "a1"},
				Return:    "v0",
			}
			ir.Frame = core.FrameModel{
				StackPointer: "sp",
				FramePointer: "fp",
				StackGrowth:  -1,
			}
			res, err := lowir2ssa.Convert(context.Background(), ir, lowir2ssa.WithMachineModel())
			if err != nil {
				t.Fatalf("Convert failed: %v", err)
			}
			var fn *ssa.Function
			res.Program.Funcs.ForEach(func(_ string, f *ssa.Function) bool {
				if f != nil && !f.IsExtern() {
					fn = f
					return false
				}
				return true
			})
			if fn == nil {
				t.Fatal("converted function not found")
			}
			pointDef := &StructDef{
				Name: "Point",
				Size: 8,
				Fields: []Field{
					{Name: "x", Type: signedType(4), Offset: 0, Size: 4},
					{Name: "y", Type: signedType(4), Offset: 4, Size: 4},
				},
			}
			pointPtr := &CType{Kind: TypePointer, Elem: &CType{Kind: TypeStruct, Name: "Point", Size: 8}, Size: 4}
			model := &Model{
				HasDWARF: true,
				Structs:  map[string]*StructDef{"Point": pointDef},
				Order:    []string{"Point"},
				Functions: map[string]*Function{
					fn.GetName(): {
						Name:   fn.GetName(),
						Return: signedType(4),
						Params: []*Local{
							{Name: "points", Type: pointPtr, Param: true},
							{Name: "count", Type: signedType(4), Param: true},
						},
						Locals: []*Local{
							{Name: "total", Type: signedType(4), Base: "fp", Offset: 0x10, Size: 4},
							{Name: "i", Type: signedType(4), Base: "fp", Offset: 0x0c, Size: 4},
						},
					},
				},
				Externs:   map[string]*Function{},
				Recovered: map[int64]*CType{},
			}
			art := &core.Artifact{Target: core.Target{OS: core.OSLinux, Architecture: core.ArchMIPS, Bits: 32, ByteOrder: tc.bo}}
			p := newPlatform(art, ir)
			em := &ssaEmitter{
				ctx:            context.Background(),
				program:        res.Program,
				artifact:       art,
				machine:        res.Machine,
				p:              p,
				model:          model,
				data:           newSSAData(art, false),
				names:          make(map[string]int),
				functions:      []*ssa.Function{fn},
				selected:       map[string]bool{fn.GetName(): true},
				functionByName: map[string]*ssa.Function{fn.GetName(): fn},
			}
			em.assignCNames()
			em.function(fn)
			got := em.out.String()
			if !strings.Contains(got, "points[") {
				t.Fatalf("%s: expected rendered C to contain %q, got:\n%s", tc.name, "points[", got)
			}
		})
	}
}

func TestEmitCppRuntimeShimsSizedDeleteTakesTwoArgs(t *testing.T) {
	e := &ssaEmitter{
		declaredExterns: map[string]bool{
			"_ZdlPvm": true,
			"_ZdlPv":  true,
		},
		externDecls: map[string]string{
			"_ZdlPvm": "uint64_t|",
			"_ZdlPv":  "uint64_t|",
		},
	}
	e.emitCppRuntimeShims()
	got := e.out.String()
	for _, want := range []string{
		"uint64_t _ZdlPvm(uint64_t p0, uint64_t p1) {",
		"(void)p1;",
		"uint64_t _ZdlPv(uint64_t p0) {",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("emitCppRuntimeShims() missing %q:\n%s", want, got)
		}
	}
}

func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		found := false
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
