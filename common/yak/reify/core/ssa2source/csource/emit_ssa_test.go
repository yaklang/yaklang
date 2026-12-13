package csource

import (
	"math"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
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

func TestTLSBaseExpression(t *testing.T) {
	cases := []struct {
		name string
		want string
		ok   bool
	}{
		{"tls.base", "(uint64_t)(uintptr_t)__reify_tls", true},
		{"x86.segment.fs", "(uint64_t)(uintptr_t)__reify_tls", true},
		{"x86.segment.gs", "(uint64_t)(uintptr_t)__reify_gs", true},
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
			magnitude, ok := negativeConstant(ssa.NewConst(test.raw))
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
	if !ok || got != "(uint64_t)(uintptr_t)_imp_stdout" {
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
	got := declarationLines([]string{"uint64_t v1", "void *v2", "uint64_t v3", "char *v4"})
	want := []string{"uint64_t v1, v3;", "void *v2;", "char *v4;"}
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
