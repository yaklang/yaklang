package csource

import (
	"fmt"
	"strings"
	"testing"
)

func TestMergeGotoArmsJoinsSameTarget(t *testing.T) {
	body := "    if ((a == 1)) {\n        goto L_x;\n    }\n    if ((a == 2)) {\n        goto L_x;\n    }\n    if ((a == 3)) {\n        goto L_y;\n    }\n"
	e := &ssaEmitter{}
	e.body.WriteString(body)
	e.mergeGotoArms(0)
	text := e.body.String()
	if !strings.Contains(text, "if ((a == 1) || (a == 2)) {") {
		t.Fatalf("did not join the same-target branches:\n%s", text)
	}
	if strings.Count(text, "goto L_x;") != 1 || strings.Count(text, "goto L_y;") != 1 {
		t.Fatalf("wrote the wrong jumps:\n%s", text)
	}
}

func TestApplyAndRemapEdits(t *testing.T) {
	const text = "abcdef"
	edits := []textEdit{{start: 2, end: 4, text: "XYZW"}}
	if got := applyTextEdits(text, edits); got != "abXYZWef" {
		t.Fatalf("apply: %q", got)
	}
	if got := remapEdited(5, edits); got != 7 {
		t.Fatalf("remap after: %d", got)
	}
	if got := remapEdited(3, edits); got != 2 {
		t.Fatalf("remap inside: %d", got)
	}
}

func TestEditBodyRemapsUnorderedRanges(t *testing.T) {
	e := &ssaEmitter{}
	e.body.WriteString(strings.Repeat("01234567", 32))
	var edits []textEdit
	for pos := 0; pos < e.body.Len(); pos += 8 {
		edits = append(edits, textEdit{pos, pos, "+"}, textEdit{pos, pos + 2, ""}, textEdit{pos + 2, pos + 6, "abc"})
	}
	e.sourceRanges = append(e.sourceRanges, sourceRange{start: 3, end: 9})
	for i := e.body.Len(); i >= 0; i-- {
		e.sourceRanges = append(e.sourceRanges, sourceRange{start: i, end: min(i+7, e.body.Len())})
	}
	before := append([]sourceRange(nil), e.sourceRanges...)
	e.editBody(1, edits)
	for i, r := range before {
		start, end := r.start, r.end
		if i > 0 {
			start, end = remapEdited(start, edits), remapEdited(end, edits)
		}
		if got := e.sourceRanges[i]; got.start != start || got.end != end {
			t.Fatalf("range %d: got [%d,%d), want [%d,%d)", i, got.start, got.end, start, end)
		}
	}
}

func TestTailReturnEdits(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"fallthrough", "    if (x) {\n        goto L_x;\n    }\n    f();\nL_x: ;\n    return 1;\n", "    if (x) {\n        return 1;\n    }\n    f();\n    return 1;\n"},
		{"chain", "    goto L_a;\nL_b: ;\n    return 7;\nL_a: ;\n    goto L_b;\n", "    return 7;\n"},
		{"indented-chain", "    if (x) goto L_a;\n    f();\n    L_b: ;\n    return 7;\n    L_a: ;\n    goto L_b;\n", "    if (x) return 7;\n    f();\n    return 7;\n"},
		{"mixed", "if (x) goto L_1;\n\tgoto L_1;\nL_1: ;\n    return;\n", "if (x) return;\n\treturn;\n"},
		{"literal", "    goto L_x;\nL_x: ;\n    return \"$1\";\n", "    return \"$1\";\n"},
		{"cycle", "L_x: ;\n    goto L_y;\nL_y: ;\n    goto L_x;\nL_z: ;\n    return;\n", "L_x: ;\n    goto L_y;\nL_y: ;\n    goto L_x;\nL_z: ;\n    return;\n"},
		{"unrelated", "    goto L_10;\nL_1: ;\n    return;\n", "    goto L_10;\nL_1: ;\n    return;\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := applyTextEdits(tc.body, tailReturnEdits(tc.body)); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func BenchmarkEditBodyRanges(b *testing.B) {
	for _, n := range []int{64, 1024, 8192} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			base := strings.Repeat("abcdef\n", n)
			ranges := make([]sourceRange, n)
			edits := make([]textEdit, n)
			e := &ssaEmitter{sourceRanges: make([]sourceRange, n)}
			for i := range ranges {
				ranges[i] = sourceRange{start: i*7 + 1, end: i*7 + 6}
				edits[i] = textEdit{start: i*7 + 2, end: i*7 + 4, text: "x"}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				e.body.Reset()
				e.body.WriteString(base)
				copy(e.sourceRanges, ranges)
				e.editBody(0, edits)
			}
		})
	}
}

func BenchmarkTailReturnLabels(b *testing.B) {
	for _, n := range []int{8, 64, 512} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			var body strings.Builder
			for i := 0; i < n; i++ {
				fmt.Fprintf(&body, "    goto L_%d;\n", i)
			}
			for i := 0; i < n; i++ {
				fmt.Fprintf(&body, "L_%d: ;\n    return %d;\n", i, i)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				applyTextEdits(body.String(), tailReturnEdits(body.String()))
			}
		})
	}
}

func TestTailBlockGotoEdits(t *testing.T) {
	body := "    if (a == 0) goto L_done;\n" +
		"    if (b == 0) goto L_clean;\n" +
		"    use(a);\n" +
		"L_clean: ;\n" +
		"    save = b;\n" +
		"L_done: ;\n" +
		"    out = save;\n" +
		"    return out;\n"
	got := applyTextEdits(body, tailBlockGotoEdits(body))
	want := "    if (a == 0) { out = save; return out; }\n" +
		"    if (b == 0) { save = b; out = save; return out; }\n" +
		"    use(a);\n" +
		"L_clean: ;\n" +
		"    save = b;\n" +
		"L_done: ;\n" +
		"    out = save;\n" +
		"    return out;\n"
	if got != want {
		t.Fatalf("unexpected tail-block inline:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestInvertGotoBranchEdits(t *testing.T) {
	for _, tc := range []struct {
		name, body, want string
	}{
		{
			name: "standalone",
			body: "    if (p1 == 0) goto L_b3_3;\n    x = 1;\nL_b3_3: ;\n    y = 2;\n",
			want: "    if (!(p1 == 0)) {\n        x = 1;\n    }\n    y = 2;\n",
		},
		{
			name: "block-tail",
			body: "    if (p0 == 0) {\n        x = 1;\n        goto L_b3_4;\n    }\n    y = 2;\nL_b3_4: ;\n    z = 3;\n",
			want: "    if (p0 == 0) {\n        x = 1;\n    } else {\n        y = 2;\n    }\n    z = 3;\n",
		},
		{
			name: "block-empty-gap",
			body: "    if (p0 == 0) {\n        x = 1;\n        goto L_b3_4;\n    }\nL_b3_4: ;\n    z = 3;\n",
			want: "    if (p0 == 0) {\n        x = 1;\n    }\n    z = 3;\n",
		},
	} {
		got := applyTextEdits(tc.body, invertGotoBranchEdits(tc.body))
		if got != tc.want {
			t.Errorf("%s:\ngot:\n%s\nwant:\n%s", tc.name, got, tc.want)
		}
	}
	shared := "    if (a) goto L_x;\n    b();\n    if (c) goto L_x;\nL_x: ;\n"
	sharedGot := applyTextEdits(shared, invertGotoBranchEdits(shared))
	sharedWant := "    if (!(a)) {\n        b();\n        if (c) goto L_x;\n    }\nL_x: ;\n"
	if sharedGot != sharedWant {
		t.Fatalf("shared standalone guard:\ngot:\n%s\nwant:\n%s", sharedGot, sharedWant)
	}
	multi := "    if (a) {\n        x = 1;\n        goto L_x;\n    }\n    y = 2;\n    if (c) goto L_x;\nL_x: ;\n    z = 3;\n"
	got := applyTextEdits(multi, invertGotoBranchEdits(multi))
	want := "    if (a) {\n        x = 1;\n    } else {\n        y = 2;\n        if (c) goto L_x;\n    }\nL_x: ;\n    z = 3;\n"
	if got != want {
		t.Fatalf("shared block-end jump:\ngot:\n%s\nwant:\n%s", got, want)
	}
}
