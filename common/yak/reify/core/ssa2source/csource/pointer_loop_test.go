package csource

import (
	"strings"
	"testing"
)

func TestPointerLoop(t *testing.T) {
	const body = `    if (v1 != 0) {
        while (1) {
            v2 = next(v1);
            if (stop(v1)) return 1;
            if (v2 == 0) break;
            v1 = v2;
        }
    }
    return 0;
`
	emit := func(src string, next *CType) *ssaEmitter {
		e := copyTestEmitter()
		e.model = &Model{}
		e.declNameTypes["v1"] = voidPointerCType()
		e.declNameTypes["v2"] = next
		e.body.WriteString(src)
		for _, part := range []string{"v1 != 0", "v2 == 0", "v2 = next(v1)", "v1 = v2"} {
			if pos := strings.Index(src, part); pos >= 0 {
				e.sourceRanges = append(e.sourceRanges, sourceRange{start: pos, end: pos + len(part)})
			}
		}
		e.recoverPointerLoop(0)
		return e
	}
	const want = `    while (1) {
        if (v1 == 0) break;
        v2 = next(v1);
        if (stop(v1)) return 1;
        v1 = v2;
    }
    return 0;
`
	e := emit(body, voidPointerCType())
	if text := e.body.String(); text != want {
		t.Fatalf("unexpected pointer walk:\n%s", text)
	}
	for i, r := range e.sourceRanges {
		part := []string{"v1 == 0", "v1 == 0", "v2 = next(v1)", "v1 = v2"}[i]
		if !strings.Contains(want[r.start:r.end], part) {
			t.Errorf("missing origin: %s", part)
		}
	}
	for _, tc := range [][2]string{
		{"return 0;", "return v1;"},
		{"v1 = v2;", "v1 = v3;"},
		{"next(v1)", "next(&((v1)))"},
		{"return 1;", "continue;"},
		{"return 1;", "goto L_exit;"},
		{"v1 != 0", "v1 != 0 && valid(v1)"},
		{"v2 == 0", "v2 == 0 || stop(v1)"},
		{"v2 == 0", "v3 == 0"},
		{"v1 = v2;", "v1 = v2;\n            consume(v1);"},
		{"    return 0;", "    if (v1) consume(v1);"},
		{"    }\n    return", "    } else {\n        cleanup();\n    }\n    return"},
	} {
		src := strings.Replace(body, tc[0], tc[1], 1)
		if got := emit(src, voidPointerCType()).body.String(); got != src {
			t.Errorf("changed unsafe loop:\n%s", got)
		}
	}
	if got := emit(body, unsignedType(8)).body.String(); got != body {
		t.Fatalf("changed integer successor:\n%s", got)
	}
}

func TestLinkCursor(t *testing.T) {
	const source = `block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  v2:i64 = constant 0x20
  0x1002  v3:ptr64 = add v1, v2
  0x1003  v4:ptr64 = load v3 [read_memory]
  0x1004  write_register %rbx, v4
  0x1005  branch v4 -> b2, b4
block b2 @ 0x1006
  0x1006  v5:ptr64 = read_register %rbx
  0x1007  v6:i64 = constant 0x8
  0x1008  v7:ptr64 = add v5, v6
  0x1009  v8:ptr64 = load v7 [read_memory]
  0x100a  v9:i64 = constant 0x10
  0x100b  v10:ptr64 = add v5, v9
  0x100c  v11:i8 = load v10 [read_memory]
  0x100d  branch v11 -> b3, b4
block b3 @ 0x100e
  0x100e  write_register %rbx, v8
  0x100f  branch v8 -> b2, b4
block b4 @ 0x1010
  0x1010  return v1`
	got := renderControlFlow(t, source)
	if !strings.Contains(got, "void **v") || !strings.Contains(got, "[1];") || !strings.Contains(got, "))[16]") || strings.Contains(got, "void * * *") {
		t.Fatal(got)
	}
	for _, other := range []string{
		strings.Replace(source, "v10:ptr64 = add v5, v9", "v10:ptr64 = add v5, v1", 1),
		strings.Replace(source, "branch v11 -> b3, b4", "branch v10 -> b3, b4", 1),
		strings.Replace(source, "constant 0x8", "constant 0x7", 1),
		strings.Replace(source, "v7:ptr64 = add v5, v6", "v7:ptr64 = add v5, v1", 1),
	} {
		if s := renderControlFlow(t, other); strings.Contains(s, "void **v") {
			t.Fatal(s)
		}
	}
}
