package csource

import "testing"

// TestEmitIndentedInstTranslatesSourceRanges checks that source ranges
// recorded while a statement renders into the scratch buffer are moved to the
// offsets of the indented text in the real output. Before the fix every range
// pointed at the start of the file, so the source map came back empty.
func TestEmitIndentedInstTranslatesSourceRanges(t *testing.T) {
	e := &ssaEmitter{}
	e.out.WriteString("/* header */\n")
	s := &cStructurer{e: e}
	s.emitIndentedInst("    ", func() {
		start := e.out.Len()
		e.out.WriteString("a = 1;\n")
		e.sourceRanges = append(e.sourceRanges, sourceRange{start: start, end: e.out.Len() - 1})
		start = e.out.Len()
		e.out.WriteString("b = 2;\n")
		e.sourceRanges = append(e.sourceRanges, sourceRange{start: start, end: e.out.Len() - 1})
	})
	text := e.out.String()
	if text != "/* header */\n    a = 1;\n    b = 2;\n" {
		t.Fatalf("unexpected output %q", text)
	}
	want := []string{"a = 1;", "b = 2;"}
	if len(e.sourceRanges) != len(want) {
		t.Fatalf("ranges = %d, want %d", len(e.sourceRanges), len(want))
	}
	for i, r := range e.sourceRanges {
		if r.start < 0 || r.end > len(text) || r.start >= r.end {
			t.Fatalf("range %d out of bounds: %+v", i, r)
		}
		if got := text[r.start:r.end]; got != want[i] {
			t.Fatalf("range %d covers %q, want %q", i, got, want[i])
		}
	}
}
