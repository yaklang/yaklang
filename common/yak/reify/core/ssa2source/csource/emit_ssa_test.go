package csource

import (
	"context"
	"math"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestEmittedNameKeepsELFUnderscore(t *testing.T) {
	cases := []struct {
		format core.Format
		name   string
		want   string
	}{
		{core.FormatELF, "_Znwm", "_Znwm"},
		{core.FormatELF, "_start", "_start"},
		{core.FormatMachO, "_main", "_main"},
		{core.FormatPE, "_main", "main"},
		{core.FormatCOFF, "_main", "main"},
		{core.FormatPE, "__imp_puts", "__imp_puts"},
	}
	for _, tc := range cases {
		emitter := &ssaEmitter{artifact: &core.Artifact{Format: tc.format}}
		if got := emitter.emittedName(tc.name); got != tc.want {
			t.Fatalf("emittedName(%s, %q) = %q, want %q", tc.format, tc.name, got, tc.want)
		}
	}
}

// TestCFunctionNameDemanglesCxx checks that an Itanium name becomes a readable
// C identifier while a plain C name keeps its historical spelling.
func TestCFunctionNameDemanglesCxx(t *testing.T) {
	got := cFunctionName("_ZN2v815ArrayBufferView10ByteLengthEv")
	if !strings.Contains(got, "ArrayBufferView") || !strings.Contains(got, "ByteLength") {
		t.Fatalf("demangled name = %q, want ArrayBufferView and ByteLength", got)
	}
	if strings.Contains(got, "_ZN2v8") {
		t.Fatalf("demangled name still contains the encoding: %q", got)
	}
	if strings.Contains(got, "__") {
		t.Fatalf("demangled name contains a reserved double underscore: %q", got)
	}
	if got := cFunctionName("main"); got != "reify_main" {
		t.Fatalf("plain main = %q, want reify_main", got)
	}
	if got := cFunctionName("sub_0xd0b00"); got != "reify_sub_0xd0b00" {
		t.Fatalf("synthetic name = %q, want reify_sub_0xd0b00", got)
	}
}

func TestFitArgumentsDropsArgumentsForZeroParameterExtern(t *testing.T) {
	if got := fitArguments([]string{"v70"}, nil, false); len(got) != 0 {
		t.Fatalf("zero-parameter call kept arguments: %v", got)
	}
	if got := fitArguments([]string{"a", "b"}, []*Local{{Name: "x"}}, false); len(got) != 1 {
		t.Fatalf("one-parameter call = %v, want one argument", got)
	}
	if got := fitArguments([]string{"a", "b"}, nil, true); len(got) != 2 {
		t.Fatalf("variadic call = %v, want both arguments", got)
	}
}

func TestMissingVectorArgumentUsesTypedZero(t *testing.T) {
	e := &ssaEmitter{}
	params := []*Local{{Type: cTypeVec128}}
	args := e.callArguments(nil, nil, "consume", params, false, nil, nil)
	if len(args) != 1 || args[0] != "__reify_v128_zero()" || !e.usedVecHelpers["__reify_v128_zero"] {
		t.Fatalf("missing vector argument = %v, want a declared vector zero", args)
	}
}

func TestTLSBaseExpression(t *testing.T) {
	cases := []struct {
		name string
		want string
		ok   bool
	}{
		{"tls.base", "(uint64_t)__reify_tls", true},
		{"x86.segment.fs", "(uint64_t)__reify_tls", true},
		{"x86.segment.gs", "(uint64_t)__reify_gs", true},
		{"x86.segment.ds", "", false},
	}
	for _, tc := range cases {
		got, ok := tlsBaseExpression(tc.name)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("tlsBaseExpression(%q) = %q, %t; want %q, %t", tc.name, got, ok, tc.want, tc.ok)
		}
	}
}

func TestMergeCallParams(t *testing.T) {
	u64 := unsignedType(8)
	ptr := &CType{Kind: TypePointer, Elem: &CType{Kind: TypeVoid}, Size: 8}
	got := mergeCallParams(
		[]*Local{{Name: "p0", Type: u64}},
		[]*Local{{Name: "p0", Type: u64}, {Name: "p1", Type: ptr}},
	)
	if len(got) != 2 {
		t.Fatalf("merged parameter count = %d, want 2", len(got))
	}
	if CTypeName(got[1].Type) != "void *" {
		t.Fatalf("second parameter type = %q, want void *", CTypeName(got[1].Type))
	}
	conflict := mergeCallParams(
		[]*Local{{Name: "p0", Type: ptr}},
		[]*Local{{Name: "p0", Type: u64}},
	)
	if CTypeName(conflict[0].Type) != "uint64_t" {
		t.Fatalf("conflicting parameter type = %q, want uint64_t", CTypeName(conflict[0].Type))
	}
}

func TestTrimTrailingUnusedParams(t *testing.T) {
	cases := []struct {
		users []int
		want  int
	}{
		{[]int{1, 2, 0, 0, 0, 0}, 2},
		{[]int{0, 2, 0}, 2},
		{[]int{0, 0}, 0},
		{[]int{1, 0, 3}, 3},
	}
	for _, test := range cases {
		if got := trimTrailingUnusedParams(test.users); got != test.want {
			t.Fatalf("trimTrailingUnusedParams(%v) = %d, want %d", test.users, got, test.want)
		}
	}
}

func TestSSADataCoalescesAdjacentWindows(t *testing.T) {
	first := &dataBlob{name: "__reify_data_0", base: 0x1000, size: 0x2000, bytes: make([]byte, 0x2000)}
	first.bytes[0x1fff] = 0xaa
	second := &dataBlob{name: "__reify_data_1", base: 0x3000, size: 0x2000, bytes: make([]byte, 0x2000)}
	second.bytes[0] = 0xbb
	data := &ssaData{blobs: []*dataBlob{second, first}}
	data.coalesce()
	if len(data.blobs) != 1 {
		t.Fatalf("coalesced blob count = %d, want 1", len(data.blobs))
	}
	blob := data.blobs[0]
	if blob.base != 0x1000 || blob.size != 0x4000 {
		t.Fatalf("coalesced range = %#x+%#x, want 0x1000+0x4000", blob.base, blob.size)
	}
	if blob.bytes[0x1fff] != 0xaa || blob.bytes[0x2000] != 0xbb {
		t.Fatal("coalesced bytes do not preserve both windows")
	}
	if _, offset, ok := data.containing(0x3100); !ok || offset != 0x2100 {
		t.Fatalf("containing offset = %#x, ok=%v, want 0x2100, true", offset, ok)
	}
}

func TestSSADataKeepsDistantWindows(t *testing.T) {
	first := &dataBlob{name: "__reify_data_0", base: 0x1000, size: 0x2000, bytes: make([]byte, 0x2000)}
	second := &dataBlob{name: "__reify_data_1", base: 0x1000 + 0x2000 + dataMergeGap + 0x1000, size: 0x2000, bytes: make([]byte, 0x2000)}
	data := &ssaData{blobs: []*dataBlob{first, second}}
	data.coalesce()
	if len(data.blobs) != 2 {
		t.Fatalf("distant blob count = %d, want 2", len(data.blobs))
	}
}

func TestNegativeConstantNormalizesU32AndSigned(t *testing.T) {
	for _, test := range []struct {
		name string
		raw  any
		want uint64
		ok   bool
	}{
		{"int64 negative", int64(-4096), 4096, true},
		{"int32 negative", int32(-16), 16, true},
		{"u32 high bit", uint32(0xfffff000), 0x1000, true},
		{"u64 small", uint64(8), 0, false},
		{"u32 small", uint32(8), 0, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			magnitude, ok := negativeConstant(ssa.NewConst(test.raw), 32)
			if ok != test.ok || magnitude != test.want {
				t.Fatalf("negativeConstant(%v) = %#x, %v; want %#x, %v", test.raw, magnitude, ok, test.want, test.ok)
			}
		})
	}
}

func TestOffsetExpressionUsesSubtraction(t *testing.T) {
	if got := offsetExpression("base", -0x1000); got != "(base - 0x1000)" {
		t.Fatalf("negative offset = %q", got)
	}
	if got := offsetExpression("base", 0x20); got != "(base + 0x20)" {
		t.Fatalf("positive offset = %q", got)
	}
	if got := offsetExpression("base", 0); got != "base" {
		t.Fatalf("zero offset = %q", got)
	}
}

func TestAnnotateIntegerSemantics(t *testing.T) {
	blob := &dataBlob{name: "__reify_data_0", base: 0x404000, size: 5120, section: ".bss"}
	text := "static uint8_t __reify_data_0[5120];\n" +
		"    v1 = 0x54445351ULL;\n" +
		"    v2 = ((uint8_t *)(uintptr_t)(p0) - 0x1000);\n" +
		"    v3 = (index << 0x4) + (__reify_data_0 + 76);\n"
	sourceMap := make([]core.SourceMapLine, 4)
	for index, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		sourceMap[index].Text = line
	}
	got, annotatedMap := annotateIntegerSemantics(text, sourceMap, []*dataBlob{blob}, nil)
	if !strings.Contains(got, `/* 4CC "QSDT" */`) {
		t.Fatalf("missing 4CC comment:\n%s", got)
	}
	if strings.Contains(got, "static uint8_t __reify_data_0[5120];  /* table") {
		t.Fatalf("declaration must not be annotated as a table access:\n%s", got)
	}
	if !strings.Contains(got, "table 0x40404c .bss") {
		t.Fatalf("missing table base comment:\n%s", got)
	}
	if len(annotatedMap) != 4 || !strings.Contains(annotatedMap[1].Text, "4CC") || !strings.Contains(annotatedMap[3].Text, "table") {
		t.Fatalf("source map text was not updated: %#v", annotatedMap)
	}
}

func TestImportSlotValueNamesDeclaredFunction(t *testing.T) {
	image := func(kind string) *core.Artifact {
		return &core.Artifact{Image: &core.Image{Symbols: []symbol.Symbol{{
			Name:     "_imp_stdout",
			Address:  0x4ac898,
			Kind:     symbol.SymbolKind(kind),
			Imported: true,
		}}}}
	}

	function := image("function")
	emitter := &ssaEmitter{artifact: function, declaredExterns: map[string]bool{"_imp_stdout": true}}
	got, ok := emitter.importSlotValue(0x4ac898)
	if !ok || got != "(uint64_t)_imp_stdout" {
		t.Fatalf("function slot: ok=%v text=%q", ok, got)
	}
	emitter.declaredExterns = nil
	if _, ok := emitter.importSlotValue(0x4ac898); ok {
		t.Fatalf("an undeclared import must keep the literal")
	}

	object := image("object")
	emitter = &ssaEmitter{artifact: object, declaredExterns: map[string]bool{"_imp_stdout": true}}
	if _, ok := emitter.importSlotValue(0x4ac898); ok {
		t.Fatalf("an object slot must keep the literal")
	}

	emitter = &ssaEmitter{artifact: function}
	if _, ok := emitter.importSlotValue(0x0); ok {
		t.Fatalf("address zero is not a slot")
	}
}

func TestDeclarationLinesGroupByType(t *testing.T) {
	got := declarationLines([]string{"uint64_t v1", "void *v2", "uint64_t v3", "char *v4", "void * *v5", "void * *v6"})
	want := []string{"uint64_t v1, v3;", "void *v2, **v5, **v6;", "char *v4;"}
	if len(got) != len(want) {
		t.Fatalf("lines=%q, want %q", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("line %d = %q, want %q", index, got[index], want[index])
		}
	}
}

func TestLvalueRelocatesDataSectionDispWithBase(t *testing.T) {
	rdata := &core.Section{
		Name:           ".rdata",
		VirtualAddress: 0x140003000,
		FileOffset:     0,
		FileSize:       0x200,
		MemorySize:     0x200,
	}
	artifact := &core.Artifact{
		Image: &core.Image{Sections: []core.Section{*rdata}},
	}
	data := newSSAData(artifact, false)
	data.blobs = []*dataBlob{{name: "__reify_data_0", base: 0x140003000, size: 0x200}}
	data.reindex()
	emitter := &ssaEmitter{
		artifact: artifact,
		data:     data,
		model:    &Model{Recovered: map[int64]*CType{}},
	}
	got := emitter.lvalue(addressInfo{base: "v67", disp: 0x1400030d0}, unsignedType(1))
	if !strings.Contains(got, "__reify_data_0") {
		t.Fatalf("expected __reify_data_0 relocation for base+rdata disp, got %q", got)
	}
	if strings.Contains(got, "0x1400030d0") {
		t.Fatalf("raw virtual address 0x1400030d0 leaked into lvalue: %q", got)
	}
}

func TestFormatFloatLiteralsAndFPArgBits(t *testing.T) {
	if got := formatFloat64(math.Float64frombits(0x8000000000000000)); got != "(-0.0)" {
		t.Fatalf("formatFloat64(-0.0) = %q, want (-0.0)", got)
	}
	if got := formatFloat64(100.0); got != "100.0" {
		t.Fatalf("formatFloat64(100.0) = %q, want 100.0", got)
	}
	if got := formatFloat32(math.Float32frombits(0x80000000)); got != "(-0.0f)" {
		t.Fatalf("formatFloat32(-0.0f) = %q, want (-0.0f)", got)
	}
	if got := formatFloat32(1.0); got != "1.0f" {
		t.Fatalf("formatFloat32(1.0f) = %q, want 1.0f", got)
	}
	// Preserve exact IEEE-754 quiet-NaN abs mask payload (0x7fffffffffffffff).
	maskConst := ssa.NewConst(math.Float64frombits(0x7fffffffffffffff))
	if got := fpArgBitsExpr(maskConst, "(0.0 / 0.0)", false); got != "0x7fffffffffffffffULL" {
		t.Fatalf("fpArgBitsExpr(abs mask) = %q, want 0x7fffffffffffffffULL", got)
	}
	if got := fpArgBitsExpr(nil, "(double)(p0->field_0x28_ptr)", false); got != "(uint64_t)(uintptr_t)(p0->field_0x28_ptr)" {
		t.Fatalf("fpArgBitsExpr(pointer float cast) = %q", got)
	}
}

func TestSanitizeReservedMSVCKeywordsAndAnnexKExterns(t *testing.T) {
	for _, kw := range []string{"__int8", "__int16", "__int32", "__int64", "__declspec"} {
		if got := sanitize(kw); got == kw {
			t.Fatalf("sanitize(%q) did not escape MSVC reserved keyword", kw)
		}
	}
	for _, fn := range []string{"strncpy_s", "strcpy_s", "memcpy_s", "sprintf_s", "fopen_s"} {
		if !headerExterns[fn] {
			t.Fatalf("headerExterns missing Annex K function %q", fn)
		}
	}
	for _, st := range []string{"localeinfo_struct", "_iobuf", "_IO_FILE"} {
		if !headerStructs[st] {
			t.Fatalf("headerStructs missing CRT struct %q", st)
		}
	}
}

func TestDeclarationLinesWithInitZeroesRequestedLocals(t *testing.T) {
	got := declarationLinesWithInit(
		[]string{"uint64_t v1", "void *v2", "uint64_t v3"},
		[]bool{true, false, true},
	)
	want := []string{"uint64_t v1 = {0}, v3 = {0};", "void *v2;"}
	if len(got) != len(want) {
		t.Fatalf("lines=%q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("line %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestValueDependsOnFrameDetectsPhiDerivedFramePointer(t *testing.T) {
	ctx := context.Background()
	lowir := strings.Join([]string{
		"target: windows/amd64 (64-bit, little-endian)",
		"frame: sp=rsp fp=rbp flags=rflags saved=rbp growth=-1",
		"registers: naming=x86 width=64 flags=rflags flags_width=64 args=rcx,rdx,r8,r9 return=rax",
		"function aliased_frame @ 0x140001000",
		"block b1 @ 0x140001000",
		"  0x140001000  v1:i64 = read_register %rsp",
		"  0x140001001  v2:i64 = constant 0x40",
		"  0x140001002  v3:i64 = sub v1, v2",
		"  0x140001003  write_register %rsp, v3",
		"  0x140001004  write_register %rbx, v3",
		"  0x140001005  jump -> b2",
		"block b2 @ 0x140001010",
		"  0x140001010  v4:ptr64 = read_register %rbx",
		"  0x140001011  v5:i32 = load v4",
		"  0x140001012  v6:i64 = constant 0x4",
		"  0x140001013  v7:ptr64 = add v4, v6",
		"  0x140001014  write_register %rbx, v7",
		"  0x140001015  v8:i64 = read_register %rcx",
		"  0x140001016  v9:i64 = constant 0x1",
		"  0x140001017  v10:i64 = sub v8, v9",
		"  0x140001018  write_register %rcx, v10",
		"  0x140001019  v11:i64 = constant 0x0",
		"  0x14000101a  v12:i1 = neq v10, v11",
		"  0x14000101b  branch v12 -> b2, b3",
		"block b3 @ 0x140001030",
		"  0x140001030  v13:i64 = read_register %rsp",
		"  0x140001031  v14:i32 = load v13",
		"  0x140001032  return v14",
	}, "\n")
	ir, err := lowirtext.Parse(lowir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := lowir2ssa.Convert(ctx, ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatal(err)
	}
	fn := res.Program.GetFunction("aliased_frame", "")
	if fn == nil {
		t.Fatal("missing aliased_frame SSA function")
	}
	emitter := &ssaEmitter{fn: fn}
	foundPhiDependingOnFrame := false
	for _, blockID := range fn.Blocks {
		block, ok := fn.GetBasicBlockByID(blockID)
		if !ok {
			continue
		}
		for _, phiID := range block.Phis {
			v, ok := fn.GetValueById(phiID)
			if !ok {
				continue
			}
			if _, ok := ssa.ToPhi(v); ok && emitter.valueDependsOnFrame(v, 0, nil) {
				foundPhiDependingOnFrame = true
				break
			}
		}
		if foundPhiDependingOnFrame {
			break
		}
	}
	if !foundPhiDependingOnFrame {
		t.Fatal("expected valueDependsOnFrame to detect loop Phi derived from frame pointer")
	}
}

func TestReturnFloatConstInPointerFunctionDoesNotEmitInvalidCast(t *testing.T) {
	// Ensure returning a float constant/value from a pointer-returning function
	// (e.g. ffmpeg::av_packet_alloc returning 0.0) uses a valid union+uintptr_t
	// conversion instead of invalid C `(void *)(0.0)`.
	fn := &ssa.Function{}
	emitter := &ssaEmitter{
		fn:            fn,
		valueNames:    map[int64]string{},
		valueTypes:    map[int64]*CType{},
		loadResultIDs: map[int64]bool{},
		stmtValues:    map[int64]bool{},
		model:         &Model{Recovered: map[int64]*CType{}},
		p:             &platform{pointerSize: 8},
	}
	c := ssa.NewConst(float64(0.0))
	if got := emitter.constantExpression(c); got != "0.0" {
		t.Fatalf("constantExpression(0.0) = %q, want 0.0", got)
	}
	// Direct returnValue check via synthetic LowIR returning float64 from pointer-typed function.
	lowir := strings.Join([]string{
		"target: windows/amd64 (64-bit, little-endian)",
		"frame: sp=rsp fp=rbp flags=rflags saved=rbp growth=-1",
		"registers: naming=x86 width=64 flags=rflags flags_width=64 args=rcx,rdx,r8,r9 return=rax",
		"function ret_ptr_or_zero @ 0x140001000",
		"block b1 @ 0x140001000",
		"  0x140001000  v1:ptr64 = read_register %rcx",
		"  0x140001004  v2:i64 = constant 0x0",
		"  0x140001004  v3:i1 = eq v1, v2",
		"  0x140001008  branch v3 -> b2, b3",
		"block b2 @ 0x140001010",
		"  0x140001010  v4:f64 = constant 0x0",
		"  0x140001014  return v4",
		"block b3 @ 0x140001020",
		"  0x140001020  return v1",
	}, "\n")
	ir, err := lowirtext.Parse(lowir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := lowir2ssa.Convert(context.Background(), ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatal(err)
	}
	out, err := RenderSSAWithOptions(context.Background(), res.Program, nil, res.Machine, RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.Text, "(void *)(0.0)") {
		t.Fatalf("emitted invalid C cast `(void *)(0.0)`:\n%s", out.Text)
	}
}

func TestRV64Unsigned32ParamSignExtendAndLibcShimAndVecBinop(t *testing.T) {
	// 1. RV64 uint32_t DWARF param sign-extends when SSA param is 64-bit.
	rvLowIR := strings.Join([]string{
		"target: linux/riscv64 (64-bit, little-endian)",
		"frame: sp=sp fp=s0 link=ra saved=s0,ra growth=-1",
		"registers: naming=plain width=64 args=a0,a1 return=a0",
		"function f @ 0x10000",
		"block b1 @ 0x10000",
		"  0x10000  v1:i64 = read_register %a0 [read_register]",
		"  0x10004  return v1",
	}, "\n")
	ir, err := lowirtext.Parse(rvLowIR)
	if err != nil {
		t.Fatal(err)
	}
	res, err := lowir2ssa.Convert(context.Background(), ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatal(err)
	}
	fn, _ := res.Program.Funcs.Get("f")
	if fn == nil || len(fn.Params) == 0 {
		t.Fatal("expected converted function f with a0 param")
	}
	pVal, _ := fn.GetValueById(fn.Params[0])
	param, ok := pVal.(*ssa.Parameter)
	if !ok {
		t.Fatalf("expected *ssa.Parameter, got %T", pVal)
	}
	e := &ssaEmitter{
		program:    res.Program,
		fn:         fn,
		p:          &platform{arch: core.ArchRISCV64, pointerSize: 8},
		model:      &Model{HasDWARF: true},
		params:     []*Local{{Name: "op", Type: &CType{Kind: TypeUInt, Bits: 32, Size: 4}}},
		paramNames: map[int64]string{param.GetId(): "op"},
	}
	if !e.needsSignExtend32Param("op", param) {
		t.Fatal("expected needsSignExtend32Param=true for RV64 uint32_t DWARF param with i64 SSA param")
	}
	if got := e.operandExpression(param, 0); got != "((uint64_t)(int64_t)(int32_t)(op))" {
		t.Fatalf("RV64 param expr = %q, want sign-extended 64-bit rvalue", got)
	}

	// 2. __libc_start_main keeps unprototyped K&R declaration even when callParams has args.
	libcLowIR := strings.Join([]string{
		"target: linux/amd64 (64-bit, little-endian)",
		"frame: sp=rsp fp=rbp growth=-1",
		"registers: naming=x86 width=64 args=rdi,rsi,rdx,rcx,r8,r9 return=rax",
		"function caller @ 0x1000",
		"block b1 @ 0x1000",
		"  0x1000  v1:i64 = constant 0x0",
		"  0x1000  call @__libc_start_main, v1 [call]",
		"  0x1005  return",
	}, "\n")
	lIR, err := lowirtext.Parse(libcLowIR)
	if err != nil {
		t.Fatal(err)
	}
	lRes, err := lowir2ssa.Convert(context.Background(), lIR, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatal(err)
	}
	eExt := &ssaEmitter{
		program:    lRes.Program,
		p:          &platform{arch: core.ArchAMD64, pointerSize: 8},
		model:      &Model{},
		selected:   map[string]bool{"caller": true},
		callParams: map[string][]*Local{"__libc_start_main": {{Name: "p0", Type: unsignedType(8)}}},
	}
	eExt.externPrototypes()
	if got := eExt.out.String(); !strings.Contains(got, "uint64_t __libc_start_main();") {
		t.Fatalf("expected unprototyped __libc_start_main declaration, got:\n%s", got)
	}

	// 3. v128 compared with double extracts .f64[0] (not .u64[0]).
	vecLowIR := strings.Join([]string{
		"target: linux/amd64 (64-bit, little-endian)",
		"frame: sp=rsp fp=rbp growth=-1",
		"registers: naming=x86 width=64 args=rdi,rsi return=rax",
		"function vcmp @ 0x1000",
		"block b1 @ 0x1000",
		"  0x1000  v1:f64 = read_register %xmm0 [read_register]",
		"  0x1000  v2:i64 = read_register %rdi [read_register]",
		"  0x1004  v3:f64 = intrinsic @fp.from_bits, v2",
		"  0x1008  v4:i1 = intrinsic @fp.cmp.lt, v1, v3",
		"  0x100c  return v4",
	}, "\n")
	vIR, err := lowirtext.Parse(vecLowIR)
	if err != nil {
		t.Fatal(err)
	}
	vRes, err := lowir2ssa.Convert(context.Background(), vIR, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatal(err)
	}
	vFn, _ := vRes.Program.Funcs.Get("vcmp")
	var cmpVal ssa.Value
	for _, bid := range vFn.Blocks {
		blk, _ := vFn.GetBasicBlockByID(bid)
		for _, iid := range blk.Insts {
			val, _ := vFn.GetValueById(iid)
			if b, ok := ssa.ToBinOp(val); ok && b.Op == ssa.OpLt {
				cmpVal = val
			}
		}
	}
	if cmpVal == nil {
		t.Fatal("expected OpLt comparison in vcmp")
	}
	rhsVal, _ := vFn.GetValueById(cmpVal.(*ssa.BinOp).Y)
	ev := &ssaEmitter{
		program:    vRes.Program,
		fn:         vFn,
		p:          &platform{arch: core.ArchAMD64, pointerSize: 8},
		model:      &Model{},
		paramNames: map[int64]string{},
	}
	ev.setCachedType(rhsVal.GetId(), &CType{Kind: TypeVec128, Bits: 128, Size: 16})
	if got := ev.operandExpression(cmpVal, 0); !strings.Contains(got, ".f64[0]") || strings.Contains(got, ".u64[0]") {
		t.Fatalf("expected v128 vs double comparison to extract .f64[0], got %q", got)
	}
}

func TestAddendUsesResultWidth(t *testing.T) {
	for _, tc := range []struct{ constant, order, want string }{
		{"0xfffff000", "v2, v1", "(0xfffff000ULL + p0)"},
		{"0xfffff000", "v1, v2", "(p0 + 0xfffff000ULL)"},
		{"0xfffffffffffff000", "v2, v1", "(p0 - 0x1000ULL)"},
		{"0xfffffffffffff000", "v1, v2", "(p0 - 0x1000ULL)"},
	} {
		text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = constant `+tc.constant+`
  0x1002  v3:i64 = add `+tc.order+`
  0x1003  return v3`)
		if !strings.Contains(text, tc.want) {
			t.Errorf("missing %s in:\n%s", tc.want, text)
		}
	}
}

func TestDeclaredIntegerArgumentKeepsItsWidth(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = constant 0x100000002
  0x1002  call @close, v1 [call]
  0x1003  call @close, v2 [call]
  0x1004  return v1`)
	if strings.Count(text, "close((int32_t)(") != 2 || !strings.Contains(text, "return p0;") {
		t.Fatalf("argument conversion must not narrow the other use:\n%s", text)
	}
}

func TestEmitExternalCallTrimsCppRuntimeShimArgs(t *testing.T) {
	e := &ssaEmitter{
		p:            &platform{pointerSize: 8, bits: 64},
		model:        &Model{Externs: map[string]*Function{}},
		typedExterns: map[string]*Function{},
		cNames:       map[string]string{},
	}
	got := e.emitExternalCall("_Znwm", []string{"0x18ULL", "0", "0", "0"}, []*CType{unsignedType(8), unsignedType(8), unsignedType(8), unsignedType(8)}, 0)
	if strings.Contains(got, ",") {
		t.Fatalf("alloc shim kept extra arguments: %s", got)
	}
	got = e.emitExternalCall("_ZdlPvm", []string{"0x18ULL", "0", "0", "0"}, []*CType{unsignedType(8), unsignedType(8), unsignedType(8), unsignedType(8)}, 0)
	if strings.Count(got, ",") != 1 {
		t.Fatalf("sized delete shim arg count wrong: %s", got)
	}
}

func TestIsRenderedStringLiteral(t *testing.T) {
	for _, text := range []string{`"hello"`, `("x")`, `  "a;b"  `} {
		if !isRenderedStringLiteral(text) {
			t.Fatalf("isRenderedStringLiteral(%q) = false", text)
		}
	}
	for _, text := range []string{`v1`, `__reify_ptr("x")`, `"" + x`} {
		if isRenderedStringLiteral(text) {
			t.Fatalf("isRenderedStringLiteral(%q) = true", text)
		}
	}
}
