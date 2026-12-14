package csource

import (
	"bytes"
	"context"
	"debug/dwarf"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// TestAuditDWARFAnonymousSelfReferentialStructNoStackOverflow guards REC-01:
// typedef struct { Node *next; } Node; (StructName == "") creates a pointer
// cycle in Go's dwarf.StructType; converting it must terminate without infinite
// recursion.
func TestAuditDWARFAnonymousSelfReferentialStructNoStackOverflow(t *testing.T) {
	node := &dwarf.StructType{
		CommonType: dwarf.CommonType{ByteSize: 8},
		StructName: "", // anonymous struct
		Kind:       "struct",
	}
	ptr := &dwarf.PtrType{
		CommonType: dwarf.CommonType{ByteSize: 8},
		Type:       node,
	}
	node.Field = []*dwarf.StructField{{
		Name:       "next",
		Type:       ptr,
		ByteOffset: 0,
	}}

	loader := &dwarfLoader{
		model:      &Model{Structs: make(map[string]*StructDef), Functions: make(map[string]*Function)},
		types:      make(map[dwarf.Offset]*CType),
		building:   make(map[dwarf.Offset]bool),
		byType:     make(map[dwarf.Type]*CType),
		inProgress: make(map[dwarf.Type]*CType),
		anonNames:  make(map[*dwarf.StructType]string),
		structOrig: make(map[string]*dwarf.StructType),
	}
	got := loader.convert(node, 0)
	if got == nil || got.Kind != TypeStruct || got.Name == "" {
		t.Fatalf("unexpected converted anonymous self-ref struct: %+v", got)
	}
	if len(loader.model.Structs) != 1 {
		t.Fatalf("expected exactly 1 struct definition, got %d", len(loader.model.Structs))
	}
}

// TestAuditNegativeConstant64BitUnsignedPreserved guards SEM-05:
// 64-bit constants in [0x80000000, 0xffffffff] (such as xxHash/golden-ratio
// 0x9e3779b9ULL) must NOT be rewritten as negative 32-bit subtractions when
// width == 64, and (-5) + x must never flip sign to (5 - x).
func TestAuditNegativeConstant64BitUnsignedPreserved(t *testing.T) {
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName("audit-neg-const"))
	if err != nil {
		t.Fatal(err)
	}
	prog := ssa.NewProgram(cfg, ssa.ProgramCacheMemory, ssa.Application, nil, "", 0)
	fn := prog.NewFunction("f")
	b := fn.GetOrCreateBuilder()

	cGolden := b.EmitConstInst(int64(0x9e3779b9))
	if _, neg := negativeConstantForWidth(cGolden, 64); neg {
		t.Fatal("64-bit constant 0x9e3779b9ULL was misclassified as negative!")
	}
	cNeg5_32 := b.EmitConstInst(int64(0xfffffffb))
	if mag, neg := negativeConstantForWidth(cNeg5_32, 32); !neg || mag != 5 {
		t.Fatalf("32-bit -5 = (%d, %v), want (5, true)", mag, neg)
	}
	cNeg5_64 := b.EmitConstInst(int64(-5))
	if mag, neg := negativeConstantForWidth(cNeg5_64, 64); !neg || mag != 5 {
		t.Fatalf("64-bit -5 = (%d, %v), want (5, true)", mag, neg)
	}

	// Verify (-5) + arg0 renders subtraction in the right direction (arg0 - 5),
	// NOT (0x5ULL - arg0).
	text := strings.Join([]string{
		"target: linux/amd64 (64-bit, little-endian)",
		"frame: sp=rsp fp=rbp",
		"registers: args=rdi returns=rax",
		"function add_neg_left @ 0x1000",
		"block b1 @ 0x1000",
		"  0x1000  v1:i64 = constant 0xfffffffffffffffb",
		"  0x1004  v2:i64 = read_register %rdi [read_register]",
		"  0x1008  v3:i64 = add v1, v2",
		"  0x100c  write_register %rax, v3 [write_register]",
		"  0x1010  return",
	}, "\n")
	ir, err := lowirtext.Parse(text)
	if err != nil {
		t.Fatalf("parse lowir: %v", err)
	}
	res, err := lowir2ssa.Convert(context.Background(), ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	code, err := RenderSSA(context.Background(), res.Program, &core.Artifact{Target: ir.Target}, res.Machine)
	if err != nil {
		t.Fatalf("RenderSSA: %v", err)
	}
	if strings.Contains(code, "0x5ULL - ") || strings.Contains(code, "5ULL - ") {
		t.Fatalf("(-5) + x inverted sign to (5 - x):\n%s", code)
	}
}

// TestAuditNonEntryGuardedStoreNotHoisted guards SEM-05:
// A store inside a guarded non-entry block (if (p != NULL) *p = 1;) with no
// prior SSA value in that block must stay inside the if-branch, never hoisted
// to the function entry block before the null check!
func TestAuditNonEntryGuardedStoreNotHoisted(t *testing.T) {
	text := strings.Join([]string{
		"target: linux/amd64 (64-bit, little-endian)",
		"frame: sp=rsp fp=rbp",
		"registers: args=rdi,rsi returns=rax",
		"function guarded_store @ 0x1000",
		"block b1 @ 0x1000",
		"  0x1000  v1:i64 = read_register %rdi [read_register]",
		"  0x1004  v2:i64 = read_register %rsi [read_register]",
		"  0x1008  v3:i64 = constant 0x0",
		"  0x100c  v4:i1 = eq v1, v3",
		"  0x1010  branch v4 -> b3, b2",
		"block b2 @ 0x1020",
		"  0x1020  store v1, v2 [write_memory]",
		"  0x1024  jump -> b3",
		"block b3 @ 0x1030",
		"  0x1030  write_register %rax, v3 [write_register]",
		"  0x1034  return",
	}, "\n")
	ir, err := lowirtext.Parse(text)
	if err != nil {
		t.Fatalf("parse lowir: %v", err)
	}
	res, err := lowir2ssa.Convert(context.Background(), ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	code, err := RenderSSA(context.Background(), res.Program, &core.Artifact{Target: ir.Target}, res.Machine)
	if err != nil {
		t.Fatalf("RenderSSA: %v", err)
	}
	ifIdx := strings.Index(code, "if (")
	storeIdx := strings.Index(code, "*(uint64_t *)")
	if storeIdx == -1 {
		storeIdx = strings.Index(code, "*(int64_t *)")
	}
	if ifIdx == -1 || storeIdx == -1 {
		t.Fatalf("expected both if-guard and memory store in emitted C:\n%s", code)
	}
	if storeIdx < ifIdx {
		t.Fatalf("guarded store was hoisted BEFORE the null check!\n%s", code)
	}
}

// TestAuditAMD64ETDYNPureArithConstAndNoopShim guards two v0.3.0 C-emitter fixes:
//  1. Pure-arithmetic i64 constants (< 0x100000) in AMD64 ET_DYN images that
//     happen to fall inside .text or .rodata must render as hex literals (never
//     as decoded machine-code C strings or __reify_data_N addresses), while direct
//     Call argument constants still resolve to string/rodata symbols.
//  2. Unprototyped noop runtime shims (such as __cxa_finalize) must emit empty `()`
//     declarators rather than `(void)` so gnu11 call sites with args compile cleanly.
func TestAuditAMD64ETDYNPureArithConstAndNoopShim(t *testing.T) {
	// Construct a backing byte image where:
	//   - .text   @ 0x1000..0x1100 holds printable ASCII "H5(2\x00" at 0x1050 (mimicking xor rax, imm32 machine bytes)
	//   - .rodata @ 0x2000..0x2100 holds "arith_hit\x00" at 0x2010 and "call_msg\x00" at 0x2040
	img := make([]byte, 0x2100)
	copy(img[0x1050:], "H5(2\x00")
	copy(img[0x2010:], "arith_hit\x00")
	copy(img[0x2040:], "call_msg\x00")
	reader, err := core.NewByteReader("etdyn-test", bytes.NewReader(img), int64(len(img)))
	if err != nil {
		t.Fatal(err)
	}
	artifact := &core.Artifact{
		Format: core.FormatELF,
		Target: core.Target{OS: core.OSLinux, Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Reader: reader,
		Image: &core.Image{
			ObjectType: "ET_DYN",
			Sections: []core.Section{
				{Name: ".text", VirtualAddress: 0x1000, FileOffset: 0x1000, FileSize: 0x100, MemorySize: 0x100, Flags: 0x6, Alloc: true},
				{Name: ".rodata", VirtualAddress: 0x2000, FileOffset: 0x2000, FileSize: 0x100, MemorySize: 0x100, Flags: 0x2, Alloc: true},
			},
		},
		Hints: &core.BoundaryHints{
			ExecSections: []core.Region{{Address: 0x1000, Offset: 0x1000, Size: 0x100}},
		},
	}

	text := strings.Join([]string{
		"target: linux/amd64 (64-bit, little-endian)",
		"frame: sp=rsp fp=rbp",
		"registers: args=rdi return=rax",
		"function etdyn_arith @ 0x1000",
		"block b1 @ 0x1000",
		"  0x1000  v1:i64 = read_register %rdi [read_register]",
		"  0x1004  v2:i64 = constant 0x1050",
		"  0x1008  v3:i64 = xor v1, v2",
		"  0x100c  v4:i64 = constant 0x2010",
		"  0x1010  v5:i64 = add v3, v4",
		"  0x1014  v6:i64 = constant 0x2040",
		"  0x1018  v7:i64 = call @puts, v6 [call]",
		"  0x101c  v8:i64 = call @__cxa_finalize [call]",
		"  0x1020  write_register %rax, v5 [write_register]",
		"  0x1024  return",
	}, "\n")
	ir, err := lowirtext.Parse(text)
	if err != nil {
		t.Fatalf("parse lowir: %v", err)
	}
	res, err := lowir2ssa.Convert(context.Background(), ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	code, err := RenderSSA(context.Background(), res.Program, artifact, res.Machine)
	if err != nil {
		t.Fatalf("RenderSSA: %v", err)
	}
	if strings.Contains(code, `"H5(2"`) {
		t.Fatalf("executable .text bytes were rendered as C string literal:\n%s", code)
	}
	if strings.Contains(code, `"arith_hit"`) || !strings.Contains(code, "0x2010ULL") {
		t.Fatalf("pure-arithmetic .rodata constant 0x2010 was mis-symbolized:\n%s", code)
	}
	if !strings.Contains(code, "0x1050ULL") {
		t.Fatalf("expected 0x1050ULL hex literal for xor operand:\n%s", code)
	}
	if !strings.Contains(code, `"call_msg"`) {
		t.Fatalf("expected direct Call argument 0x2040 to preserve string literal \"call_msg\":\n%s", code)
	}
	if !strings.Contains(code, "uint64_t __cxa_finalize() {") {
		t.Fatalf("expected unprototyped noop shim for __cxa_finalize:\n%s", code)
	}
}

// TestAuditCppRuntimeShimsGuardedOnLinuxAndDarwin guards CRT symbol linking
// when recompiling lifted Linux/macOS ELFs: __libc_start_main must be guarded by
// #ifndef __linux__ and __cxa_finalize/__cxa_atexit by #ifdef _WIN32 so the
// host libc symbols are never overridden by weak no-op shims.
func TestAuditCppRuntimeShimsGuardedOnLinuxAndDarwin(t *testing.T) {
	e := &ssaEmitter{
		declaredExterns: map[string]bool{
			"__libc_start_main": true,
			"__cxa_finalize":    true,
			"__cxa_atexit":      true,
			"_Znwm":             true,
			"__gmon_start__":    true,
		},
		externDecls: map[string]string{
			"__libc_start_main": "uint64_t|",
			"__cxa_finalize":    "uint64_t|",
			"__cxa_atexit":      "uint64_t|",
			"_Znwm":             "uint64_t|uint64_t p0",
			"__gmon_start__":    "uint64_t|",
		},
	}
	e.emitCppRuntimeShims()
	out := e.out.String()
	for _, want := range []string{
		"#ifndef __linux__\n#ifndef _WIN32\n__attribute__((weak))\n#endif\nuint64_t __libc_start_main() {\n    return 0;\n}\n#endif\n",
		"#ifdef _WIN32\nuint64_t __cxa_finalize() {\n    return 0;\n}\n#endif\n",
		"#ifdef _WIN32\nuint64_t __cxa_atexit() {\n    return 0;\n}\n#endif\n",
		"#ifndef _WIN32\n__attribute__((weak))\n#endif\nuint64_t _Znwm(uint64_t p0) {",
		"#ifndef _WIN32\n__attribute__((weak))\n#endif\nuint64_t __gmon_start__() {",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("emitCppRuntimeShims missing %q in:\n%s", want, out)
		}
	}
}

// TestAuditLocalRemainingBytesAndSubfieldStoreWidth verifies that wide (8-byte)
// loads/stores targeting the first 4-byte field of an 8-byte struct element inside
// a DWARF stack array (e.g. Point points[3]) are clamped against the owning
// local's remaining bytes rather than truncated to the 4-byte subfield, while
// wide accesses to a 1-byte scalar stack local remain clamped to 1 byte.
func TestAuditLocalRemainingBytesAndSubfieldStoreWidth(t *testing.T) {
	pointStruct := &StructDef{
		Name: "Point",
		Size: 8,
		Fields: []Field{
			{Name: "x", Offset: 0, Size: 4, Type: signedType(4)},
			{Name: "y", Offset: 4, Size: 4, Type: signedType(4)},
		},
	}
	pointsType := &CType{
		Kind: TypeArray,
		Elem: &CType{Kind: TypeStruct, Name: "Point", Size: 8, Bits: 64},
		Len:  3,
		Size: 24,
	}
	pointsLocal := &ssaLocal{
		Name:   "points",
		Offset: -48,
		Local:  &Local{Name: "points", Type: pointsType, Size: 24},
	}
	narrowLocal := &ssaLocal{
		Name:   "slot",
		Offset: -8,
		Local:  &Local{Name: "slot", Type: unsignedType(1), Size: 1},
	}

	if got := localRemainingBytes(addressInfo{base: "frame", disp: -48, local: pointsLocal}); got != 24 {
		t.Fatalf("points[0].x remaining = %d, want 24", got)
	}
	if got := localRemainingBytes(addressInfo{base: "frame", disp: -40, local: pointsLocal}); got != 16 {
		t.Fatalf("points[1].x remaining = %d, want 16", got)
	}
	if got := localRemainingBytes(addressInfo{base: "frame", disp: -32, local: pointsLocal}); got != 8 {
		t.Fatalf("points[2].x remaining = %d, want 8", got)
	}
	if got := localRemainingBytes(addressInfo{base: "frame", disp: -28, local: pointsLocal}); got != 4 {
		t.Fatalf("points[2].y remaining = %d, want 4", got)
	}
	if got := localRemainingBytes(addressInfo{base: "frame", disp: -48, index: "i", local: pointsLocal}); got != 8 {
		t.Fatalf("points[i].x element remaining = %d, want 8", got)
	}
	if got := localRemainingBytes(addressInfo{base: "frame", disp: -8, local: narrowLocal}); got != 1 {
		t.Fatalf("1-byte scalar slot remaining = %d, want 1", got)
	}

	// Verify end-to-end C statement emission through e.effect() uses memcpy(..., 8)
	// for points[0].x when storing a 64-bit packed {x,y} pair, whereas a 64-bit
	// store into a 1-byte scalar slot clamps to memcpy(..., 1).
	cfg, err := ssaconfig.New(ssaconfig.ModeSSACompile, ssaconfig.WithSetProgramName("audit-local-width"))
	if err != nil {
		t.Fatal(err)
	}
	prog := ssa.NewProgram(cfg, ssa.ProgramCacheMemory, ssa.Application, nil, "", 0)
	fn := prog.NewFunction("f")
	b := fn.GetOrCreateBuilder()
	addrPts := b.EmitConstInst(int64(-48))
	addrNarrow := b.EmitConstInst(int64(-8))
	pairConst := b.EmitConstInst(int64(0x200000001))
	wideConst := b.EmitConstInst(int64(0x1122334455667788))

	e := &ssaEmitter{
		program: prog,
		p:       &platform{bits: 64, pointerSize: 8},
		model: &Model{
			Structs: map[string]*StructDef{"Point": pointStruct},
		},
		fn:     fn,
		locals: []*ssaLocal{pointsLocal, narrowLocal},
		analyzeCache: map[int64]cachedAnalyze{
			addrPts.GetId():    {info: addressInfo{base: "frame", disp: -48}},
			addrNarrow.GetId(): {info: addressInfo{base: "frame", disp: -8}},
		},
		valueNames: make(map[int64]string),
		names:      make(map[string]int),
	}
	e.effect(&ssamachine.Effect{
		Kind:    ssamachine.Store,
		Address: addrPts,
		Value:   pairConst,
		Width:   64,
	})
	e.effect(&ssamachine.Effect{
		Kind:    ssamachine.Store,
		Address: addrNarrow,
		Value:   wideConst,
		Width:   64,
	})
	emitted := e.out.String()
	if !strings.Contains(emitted, "memcpy((void *)&(points[0].x),") || !strings.Contains(emitted, ", 8);") {
		t.Fatalf("expected 8-byte memcpy into points[0].x, got:\n%s", emitted)
	}
	if !strings.Contains(emitted, "memcpy((void *)&(slot),") || !strings.Contains(emitted, ", 1);") {
		t.Fatalf("expected 1-byte clamped memcpy into narrow slot, got:\n%s", emitted)
	}
}
