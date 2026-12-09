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
