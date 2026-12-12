package csource

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func TestLoopCopiesKeepExitOrigins(t *testing.T) {
	const body = `    while (1) {
        step();
        if (v1 == 0) {
            v2 = v1;
            v3 = v2;
            break;
        }
        v2 = v1;
        v3 = v2;
        if (v2 != p0) {
            v4 = p0;
        } else {
            v4 = p0;
            continue;
        }
        use(v3, v4);
    }
`
	const want = `    while (1) {
        step();
        v2 = v1;
        v3 = v2;
        if (v1 == 0) break;
        v4 = p0;
        if (v2 == p0) continue;
        use(v3, v4);
    }
`
	e := copyTestEmitter()
	e.body.WriteString(body)
	// Earlier functions already have translation-unit offsets.
	prev := sourceRange{start: 20, end: 30}
	e.sourceRanges = []sourceRange{prev}
	mark := func(id core.InstructionID, text string) {
		i := strings.Index(body, text)
		if i < 0 {
			t.Fatal(text)
		}
		e.sourceRanges = append(e.sourceRanges, sourceRange{start: i, end: i + len(text), origin: core.InstructionLocation{ID: id, Address: uint64(id)}})
	}
	mark(1, "step();\n")
	mark(2, "if (v1 == 0)")
	mark(3, "v2 = v1;\n            v3 = v2;\n            break;\n")
	mark(4, "v2 = v1;\n        v3 = v2;\n")
	mark(5, "if (v2 != p0)")
	mark(6, "v4 = p0;\n        } else")
	mark(7, "v4 = p0;\n            continue;\n")
	mark(8, "use(v3, v4);")
	e.shareLoopCopies(1)
	e.compactGuards(1)
	if e.body.String() != want || e.sourceRanges[0].start != prev.start || e.sourceRanges[0].end != prev.end {
		t.Fatalf("unexpected rewrite:\n%s", e.body.String())
	}
	expected := []string{"", "1", "34", "34", "23", "67", "57", "8", ""}
	for i, line := range buildSourceMap(want, e.sourceRanges[1:]) {
		var ids string
		for _, ins := range line.Instructions {
			ids += string('0' + rune(ins.ID))
		}
		if ids != expected[i] {
			t.Errorf("line %q got origins %s, want %s", line.Text, ids, expected[i])
		}
	}
}

func TestLoopCopiesRejectChangedConditionsAndEffects(t *testing.T) {
	for _, pair := range [][2]string{
		{"v1 = v2;", "v1 = v2;"},
		{"v2 = v1;", "v2 = v3;"},
		{"v2 = f();", "v2 = f();"},
		{"v2 = *v1;", "v2 = *v1;"},
		{"*v2 = v1;", "*v2 = v1;"},
		{"v2 = v9;", "v2 = v9;"},
		{"v2 = v1;", "L_join: ;\n    v2 = v1;"},
	} {
		e := copyTestEmitter()
		s := "    if (v1 == 0) {\n        " + pair[0] + "\n        break;\n    }\n    " + pair[1] + "\n"
		e.body.WriteString(s)
		e.shareLoopCopies(0)
		if e.body.String() != s {
			t.Errorf("changed %s", s)
		}
	}
}
