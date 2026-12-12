package csource

import (
	"regexp"
	"strings"
	"testing"
)

func TestParallelPhiBackedge(t *testing.T) {
	for _, tc := range []struct{ name, next string }{
		{"swap", "v6"},
		{"shift", "v7"},
		{"computed", "v8"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = read_register %rsi
  0x1002  v3:i64 = read_register %rdx
  0x1003  write_register %rax, v1
  0x1004  write_register %rbx, v2
  0x1005  write_register %rcx, v3
  0x1006  jump -> b2
block b2 @ 0x1007
  0x1007  v4:i64 = read_register %rcx
  0x1008  branch v4 -> b3, b4
block b3 @ 0x1009
  0x1009  v5:i64 = read_register %rax
  0x100a  v6:i64 = read_register %rbx
  0x100b  v7:i64 = constant 0x1
  0x100c  v8:i64 = add v5, v6
  0x100d  write_register %rax, `+tc.next+`
  0x100e  write_register %rbx, v5
  0x100f  v9:i64 = sub v4, v7
  0x1010  write_register %rcx, v9
  0x1011  jump -> b2
block b4 @ 0x1012
  0x1012  v10:i64 = read_register %rax
  0x1013  v11:i64 = read_register %rbx
  0x1014  v12:i64 = sub v10, v11
  0x1015  return v12
`)
			// Identify the two loop variables by their initializers. The
			// second variable needs the first variable's old value.
			match := regexp.MustCompile(`(v[0-9]+) = p0;\s+(v[0-9]+) = p1;`).FindStringSubmatch(text)
			_, body, ok := strings.Cut(text, "while (1) {")
			if !ok || len(match) != 3 {
				t.Fatalf("missing loop initializers:\n%s", text)
			}
			a, b := match[1], match[2]
			read := strings.Index(body, b+" = "+a+";")
			write := strings.Index(body, a+" = ")
			if read < 0 || write <= read {
				t.Fatalf("first variable overwritten before the second could read it:\n%s", text)
			}
			if tc.name != "swap" && strings.Contains(text, "phi_tmp") {
				t.Fatalf("a non-cyclic update needs no temporary:\n%s", text)
			}
			if tc.name == "swap" {
				saved := regexp.MustCompile(`(\w+) = ` + b + `;`).FindStringSubmatch(body[:read])
				if len(saved) != 2 || !strings.Contains(body[write:], a+" = "+saved[1]+";") {
					t.Fatalf("the exchange must preserve both old values:\n%s", text)
				}
			}
		})
	}
}

func TestParallelCopyExpressions(t *testing.T) {
	ptr := voidPointerCType()
	e := &ssaEmitter{declNameTypes: map[string]*CType{
		"v1": ptr, "v2": ptr, "phi_tmp1": ptr,
	}}
	lines := e.parallelCopies([]edgeMove{
		{"v1", "next(v2)"},
		{"v2", "select_ptr(v10, v1)"},
	})
	if len(e.edgeTemps) != 1 || e.edgeTemps[0] != "void *phi_tmp2" ||
		strings.Join(lines, " ") != "phi_tmp2 = next(v2); v2 = select_ptr(v10, v1); v1 = phi_tmp2;" {
		t.Fatalf("preserve expression order and the pointer declaration: %v %v", e.edgeTemps, lines)
	}
}
