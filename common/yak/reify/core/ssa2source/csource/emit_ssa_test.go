package csource

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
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
