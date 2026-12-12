package csource

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise the generated expressions at both sides of each sign bit. Use a
// separate, correctly sized object for each read, including the high-bit cases.
func TestLoadExtensionBehavior(t *testing.T) {
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is unavailable")
	}
	var source, checks strings.Builder
	for _, bits := range []int{8, 16, 32} {
		for _, tc := range []struct{ op, ir, want string }{
			{"zero", "v4:i64 = zext v2", "x"},
			{"sign", "v4:i64 = sext v2", "(int%d_t)x"},
			{"signThenZero", "v3:i32 = sext v2\n  0x1003  v4:i64 = zext v3", "(uint32_t)(int%d_t)x"},
		} {
			if tc.op == "signThenZero" && bits == 32 {
				continue
			}
			body := renderControlFlow(t, fmt.Sprintf(`block b1 @ 0x1000
  0x1000  v1:i64 = read_register %%rdi
  0x1001  v2:i%d = load v1 [read_memory]
  0x1002  %s
  0x1004  return v4`, bits, tc.ir))
			name := fmt.Sprintf("%s%d", tc.op, bits)
			source.WriteString(strings.ReplaceAll(body, "reify_probe", name))
			want := tc.want
			if strings.Contains(want, "%d") {
				want = fmt.Sprintf(want, bits)
			}
			fmt.Fprintf(&checks, `{
    uint%d_t x = values[k];
    uint64_t got = (uint64_t)%s((uintptr_t)&x);
    if (got != (uint64_t)(%s)) {
        fprintf(stderr, "%s(%%llu) returned %%llu\n", (unsigned long long)x, (unsigned long long)got);
        return 1;
    }
}
`, bits, name, want, name)
		}
	}
	fmt.Fprintf(&source, `
#include <stdio.h>
int main(void) {
    uint32_t values[] = {0, 1, 0x7f, 0x80, 0xff, 0x7fff, 0x8000, 0xffff, 0x7fffffff, 0x80000000, 0xffffffff};
    for (unsigned k = 0; k < sizeof(values) / sizeof(values[0]); k++) {
        %s
    }
    return 0;
}
`, checks.String())
	for _, opt := range []string{"-O0", "-O2"} {
		program := filepath.Join(t.TempDir(), "probe")
		cmd := exec.Command(clang, "-x", "c", "-std=c11", opt, "-Werror", "-o", program, "-")
		cmd.Stdin = strings.NewReader(source.String())
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("compile %s: %v\n%s\n%s", opt, err, output, source.String())
		}
		if output, err := exec.Command(program).CombinedOutput(); err != nil {
			t.Fatalf("run %s: %v\n%s\n%s", opt, err, output, source.String())
		}
	}
}

func TestLoadExtensionAtRegisterJoin(t *testing.T) {
	for _, tc := range []struct {
		name, source, op, read, typ string
		mask                        bool
	}{
		{"read low byte", "i8", "zext", "al", "i8", false},
		{"read low word", "i16", "zext", "ax", "i16", false},
		{"read full register", "i8", "zext", "rax", "i64", true},
		{"retain truncation", "i64", "trunc", "rax", "i64", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  v2:`+tc.source+` = load v1 [read_memory]
  0x1002  v3:i32 = `+tc.op+` v2
  0x1003  write_register %eax, v3
  0x1004  v4:i8 = read_register %al
  0x1005  branch v4 -> b2, b3
block b2 @ 0x1006
  0x1006  v5:ptr64 = read_register %rsi
  0x1007  v6:`+tc.source+` = load v5 [read_memory]
  0x1008  v7:i32 = `+tc.op+` v6
  0x1009  write_register %eax, v7
  0x100a  jump -> b3
block b3 @ 0x100b
  0x100b  v8:`+tc.typ+` = read_register %`+tc.read+`
  0x100c  return v8`)
			load := "uint" + tc.source[1:] + "_t *)(p"
			if !strings.Contains(text, load+"0)") || !strings.Contains(text, load+"1)") ||
				strings.Contains(text, "& 0xffffffffULL") != tc.mask {
				t.Fatalf("unexpected load or register conversion:\n%s", text)
			}
		})
	}
}
