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
			_, afterLoop, ok := strings.Cut(text, "while (")
			if ok {
				if brace := strings.IndexByte(afterLoop, '{'); brace >= 0 {
					afterLoop = afterLoop[brace+1:]
				}
			}
			body := afterLoop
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

func TestPointerLoopKeepsBaseArgument(t *testing.T) {
	// The cursor starts at the argument, but the distance after the loop
	// still uses the original pointer, even when the loop ran several times.
	body := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  write_register %rbx, v1
  0x1002  jump -> b2
block b2 @ 0x1003
  0x1003  v2:ptr64 = read_register %rbx
  0x1004  v3:i64 = constant 0x1
  0x1005  v4:ptr64 = add v2, v3
  0x1006  write_register %rbx, v4
  0x1007  v5:i8 = load v4 [read_memory]
  0x1008  branch v5 -> b2, b3
block b3 @ 0x1009
  0x1009  v6:ptr64 = read_register %rbx
  0x100a  v7:i64 = sub v6, v1
  0x100b  return v7
`)
	if strings.Contains(body, "p0 = ") || !strings.Contains(body, " = p0;") || !strings.Contains(body, " - p0") {
		t.Fatalf("cursor overwrote its base pointer:\n%s", body)
	}
}

func TestEntryPhiUseRequiresExclusiveTransfer(t *testing.T) {
	spill := liveUse{block: 1, at: 2, effect: true}
	edge := liveUse{block: 1, at: 3, edge: true}
	for _, tc := range []struct {
		name  string
		reads []liveUse
		want  int64
	}{
		{"entry spill", []liveUse{spill, edge}, 3},
		{"no transfer", []liveUse{spill}, 0},
		{"later store", []liveUse{edge, {block: 2, at: 5, effect: true}}, 0},
		{"other phi", []liveUse{edge, {block: 1, at: 4, edge: true}}, 0},
		{"back edge", []liveUse{edge, {block: 2, at: 3, edge: true}}, 0},
		{"other reader", []liveUse{edge, {block: 1, at: 2}}, 0},
	} {
		if got := entryPhiUse(1, tc.reads); got != tc.want {
			t.Errorf("%s: got phi %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestParallelPhisSelectedAfterBranch(t *testing.T) {
	// Both values reach b4 together. Lowering the select splits the block.
	// Assigning both inputs to the result variable loses the first.
	const blocks = `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = constant 0x1
  0x1002  v3:i64 = and v1, v2
  0x1003  branch v3 -> b2, b3
block b2 @ 0x1004
  0x1004  v4:i64 = constant 0x11
  0x1005  v5:i64 = constant 0x12
  0x1006  write_register %rbx, v4
  0x1007  write_register %rcx, v5
  0x1008  jump -> b4
block b3 @ 0x1009
  0x1009  v6:i64 = constant 0x21
  0x100a  v7:i64 = constant 0x22
  0x100b  write_register %rbx, v6
  0x100c  write_register %rcx, v7
  0x100d  jump -> b4
block b4 @ 0x100e
  0x100e  v8:i64 = constant 0x2
  0x100f  v9:i64 = and v1, v8
  0x1010  v10:i64 = read_register %rbx
  0x1011  v11:i64 = read_register %rcx
  0x1012  v12:i64 = select v9, v10, v11
  0x1013  jump -> b5
block b5 @ 0x1014
  0x1014  v13:i64 = add v12, v2
  0x1015  return v13`
	checkWordCases(t, []wordCase{
		{"pick00", blocks, 0, 0x23},
		{"pick01", blocks, 1, 0x13},
		{"pick10", blocks, 2, 0x22},
		{"pick11", blocks, 3, 0x12},
	})
}

func TestPhiInputLiveAfterSelect(t *testing.T) {
	// An earlier merge holds the full length. A select caps the chunk
	// but the subtraction must read both the length and the chunk.
	const blocks = `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  branch v1 -> b2, b3
block b2 @ 0x1002
  0x1002  v2:i64 = constant 0x201
  0x1003  write_register %r13, v2
  0x1004  jump -> b4
block b3 @ 0x1005
  0x1005  v3:i64 = constant 0x1ff
  0x1006  write_register %r13, v3
  0x1007  jump -> b4
block b4 @ 0x1008
  0x1008  v4:i64 = read_register %r13
  0x1009  v5:i64 = constant 0x200
  0x100a  v6:i64 = intrinsic @flags.cmp, v4, v5
  0x100b  v7:i1 = intrinsic @cond.be, v6
  0x100c  v8:i64 = select v7, v4, v5
  0x100d  jump -> b5
block b5 @ 0x100e
  0x100e  v9:i64 = sub v4, v8
  0x100f  return v9`
	checkWordCases(t, []wordCase{
		{"partial_chunk", blocks, 0, 0},
		{"full_chunk", blocks, 1, 1},
	})
}
