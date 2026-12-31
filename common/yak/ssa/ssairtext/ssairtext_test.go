package ssairtext

import (
	"embed"
	"strings"
	"testing"
)

//go:embed testdata/base.ssair
var testdata embed.FS

// TestRoundTrip is the only contract of this package: text to program to text.
// It does not depend on any renderer, so a failure points at the format itself.
func TestRoundTrip(t *testing.T) {
	data, err := testdata.ReadFile("testdata/base.ssair")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.TrimRight(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	program, err := Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	if got := FormatProgram(program); got != text+"\n" {
		t.Fatalf("round trip changed the text:\n--- want ---\n%s\n--- got ---\n%s", text, got)
	}
}

func TestParseRejectsUnsupportedForms(t *testing.T) {
	if _, err := Parse(""); err == nil {
		t.Fatal("empty input was accepted")
	}
	if _, err := Parse("sub\n\tret\nb9:\n\tjump -> b404\n"); err == nil {
		t.Fatal("jump to an unknown block was accepted")
	}
	if _, err := Parse("sub\n\tunknown instruction\n"); err == nil {
		t.Fatal("unknown instruction was accepted")
	}
}

func TestBoundaryCommentStoredOutsideVerboseName(t *testing.T) {
	input := "; boundary: plt;frame-cleanup\nsystem\ntype: () -> void\nentry_0:\n\tret\n"
	program, err := Parse(input)
	if err != nil {
		t.Fatal(err)
	}
	defer program.Close()
	fn, ok := program.Funcs.Get("system")
	if !ok || fn == nil {
		t.Fatal("missing parsed function system")
	}
	if got := fn.GetVerboseName(); got != "system" {
		t.Fatalf("GetVerboseName() = %q, want %q", got, "system")
	}
	if got := fn.GetBoundaryMeta(); got != "boundary: plt;frame-cleanup" {
		t.Fatalf("GetBoundaryMeta() = %q, want %q", got, "boundary: plt;frame-cleanup")
	}
	formatted := Format(fn)
	if !strings.HasPrefix(formatted, "; boundary: plt;frame-cleanup\n") {
		t.Fatalf("Format(fn) lost boundary comment:\n%s", formatted)
	}
}

func TestFormatProgramSkipsExterns(t *testing.T) {
	program, err := Parse("extern puts\ncaller\ntype: () -> void\nentry_0:\n\tret")
	if err != nil {
		t.Fatal(err)
	}
	text := FormatProgram(program)
	if !strings.HasPrefix(text, "extern puts\n") {
		t.Fatalf("extern declaration is missing:\n%s", text)
	}
	if strings.Count(text, "extern puts") != 1 {
		t.Fatalf("extern declaration is duplicated:\n%s", text)
	}
}

// TestMemoryTextRoundTrip checks that a load/store line still parses, but is
// represented by memory facts rather than by an instruction opcode.
func TestMemoryTextRoundTrip(t *testing.T) {
	const text = `sub_0x1000 <i64> (1) arg0
type: (i64) -> i32
entry_0:
	<ptr64> t2 = type_cast[ptr64] <i64> arg0
	<i32> t3   = load <ptr64> t2
	<i32> t5   = <ptr64> t2 store <i32> 2
	ret <i32> t3`
	program, err := Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	formatted := FormatProgram(program)
	for _, forbidden := range []string{"= load ", " store "} {
		if strings.Contains(formatted, forbidden) {
			t.Fatalf("memory operation still emits an instruction %q:\n%s", forbidden, formatted)
		}
	}
	var loads, stores int
	for _, op := range program.MemFacts().AllOps() {
		switch op.OpKind {
		case 4:
			loads++
		case 5:
			stores++
		}
	}
	if loads != 1 || stores != 1 {
		t.Fatalf("memory facts loads=%d stores=%d:\n%s", loads, stores, formatted)
	}
}

// TestStoreWordInStringConstant checks that only a real store parses as one. A
// string constant can contain the separator, and it must stay a constant.
func TestStoreWordInStringConstant(t *testing.T) {
	program, err := Parse("f\ntype: () -> void\nentry_0:\n\t<string> t1 = <string> \"a store b\"\n\tret")
	if err != nil {
		t.Fatal(err)
	}
	formatted := FormatProgram(program)
	if !strings.Contains(formatted, "<string> a store b") {
		t.Fatalf("string constant was not preserved:\n%s", formatted)
	}
	// A store line always names a typed operand after the mnemonic.
	if strings.Contains(formatted, " store <") {
		t.Fatalf("string constant was parsed as a store:\n%s", formatted)
	}
}
