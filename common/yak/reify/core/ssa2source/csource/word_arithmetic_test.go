package csource

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type wordCase struct {
	name, blocks string
	input, want  uint64
}

// Execute the whole emitted expression. A correct cast on one operand
// is insufficient if the other operand still changes the operation.
func checkWordCases(t *testing.T, cases []wordCase) {
	t.Helper()
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is unavailable")
	}
	var functions, checks strings.Builder
	for i, tc := range cases {
		code := renderControlFlow(t, tc.blocks)
		functions.WriteString(strings.ReplaceAll(code, "reify_probe", tc.name))
		fmt.Fprintf(&checks, "    if ((uint64_t)%s(%#xULL) != %#xULL) return %d;\n", tc.name, tc.input, tc.want, i+1)
	}
	source := functions.String() + "\nint main(void) {\n" + checks.String() + "    return 0;\n}\n"
	binary := filepath.Join(t.TempDir(), "arithmetic")
	for _, opt := range []string{"-O0", "-O2"} {
		cmd := exec.Command(clang, "-std=c11", "-Werror", opt, "-x", "c", "-", "-o", binary)
		cmd.Stdin = strings.NewReader(source)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s compile: %v\n%s\n%s", opt, err, out, source)
		}
		if out, err := exec.Command(binary).CombinedOutput(); err != nil {
			t.Errorf("%s arithmetic: %v\n%s\n%s", opt, err, out, source)
		}
	}
}

func TestSignedWordOperations(t *testing.T) {
	var cases []wordCase
	for i, reg := range []string{"dil", "di", "edi", "rdi"} {
		bits := 8 << i
		mask := uint64(1)<<bits - 1
		for _, op := range []string{"ashr", "lshr", "sdiv", "udiv"} {
			text := fmt.Sprintf(`block b1 @ 0x1000
  0x1000  v1:i%[1]d = read_register %%%[2]s
  0x1001  v2:i%[1]d = constant 0x3
  0x1002  v3:i%[1]d = %[3]s v1, v2
`, bits, reg, op)
			if bits < 64 {
				text += "  0x1003  v4:i64 = zext v3\n  0x1004  return v4"
			} else {
				text += "  0x1003  return v3"
			}
			x := int64(-25)
			u := uint64(x) & mask
			want := map[string]uint64{"ashr": uint64(x >> 3), "lshr": u >> 3, "sdiv": uint64(x / 3), "udiv": u / 3}
			cases = append(cases, wordCase{fmt.Sprintf("probe_%s%d", op, bits), text, u, want[op] & mask})
		}
	}
	cases = append(cases, wordCase{"probe_remainder", `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = constant 0x3f
  0x1002  v3:i64 = ashr v1, v2
  0x1003  v4:i64 = constant 0x3
  0x1004  v5:i64 = intrinsic @x86.idiv.rem, v3, v1, v4
  0x1005  return v5`, ^uint64(24), ^uint64(0)})
	checkWordCases(t, cases)
}

func TestNarrowArithmeticWrapsBeforeExtension(t *testing.T) {
	var cases []wordCase
	for i, reg := range []string{"dil", "di", "edi"} {
		bits := 8 << i
		mask := uint64(1)<<bits - 1
		for _, op := range []string{"add", "sub", "mul", "shl"} {
			input := mask - 1
			if op == "sub" {
				input = 1
			}
			want := map[string]uint64{"add": input + 3, "sub": input - 3, "mul": input * 3, "shl": input << 3}
			text := fmt.Sprintf(`block b1 @ 0x1000
  0x1000  v1:i%[1]d = read_register %%%[2]s
  0x1001  v2:i%[1]d = constant 0x3
  0x1002  v3:i%[1]d = %[3]s v1, v2
  0x1003  v4:i64 = zext v3
  0x1004  return v4`, bits, reg, op)
			cases = append(cases, wordCase{fmt.Sprintf("probe_%s%d", op, bits), text, input, want[op] & mask})
		}
	}
	checkWordCases(t, cases)
}

func TestWidenBeforeShift(t *testing.T) {
	checkWordCases(t, []wordCase{
		{"flag_shift", `block b1 @ 0x1000
  0x1000  v1:i64 = read_register %rdi
  0x1001  v2:i64 = constant 0x7
  0x1002  v3:i1 = eq v1, v2
  0x1003  v4:i64 = zext v3
  0x1004  v5:i64 = constant 0x28
  0x1005  v6:i64 = shl v4, v5
  0x1006  return v6`, 7, 1 << 40},
		{"word_shift", `block b1 @ 0x1000
  0x1000  v1:i32 = read_register %edi
  0x1001  v2:i64 = zext v1
  0x1002  v3:i64 = constant 0x28
  0x1003  v4:i64 = shl v2, v3
  0x1004  return v4`, 0xab, 0xab << 40},
	})
}
