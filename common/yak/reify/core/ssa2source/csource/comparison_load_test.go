package csource

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestComparisonUnsignedLoadJoin(t *testing.T) {
	var source strings.Builder
	for _, tc := range []struct {
		name               string
		width              int
		extend, cond, cast string
	}{
		{"both_bytes", 8, "zext", "e", ""},
		{"signed_compare", 8, "zext", "l", "(int8_t)("},
		{"mixed_width", 32, "zext", "e", "(uint8_t)("},
		{"signed_edge", 8, "sext", "e", "(uint8_t)("},
	} {
		body := renderControlFlow(t, fmt.Sprintf(`block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %%rdi
  0x1001  v2:i8 = load v1 [read_memory]
  0x1002  v3:i64 = zext v2
  0x1003  write_register %%rax, v3
  0x1004  v4:i64 = read_register %%rdx
  0x1005  branch v4 -> b2, b3
block b2 @ 0x1006
  0x1006  v5:ptr64 = read_register %%rsi
  0x1007  v6:i%d = load v5 [read_memory]
  0x1008  v7:i64 = %s v6
  0x1009  write_register %%rax, v7
  0x100a  jump -> b3
block b3 @ 0x100b
  0x100b  v8:i8 = read_register %%al
  0x100c  v9:i8 = constant 0xff
  0x100d  v10:i64 = intrinsic @flags.cmp, v8, v9
  0x100e  v11:i1 = intrinsic @cond.%s, v10
  0x100f  return v11`, tc.width, tc.extend, tc.cond))
		if tc.cast == "" && strings.Contains(body, "(uint8_t)(") || tc.cast != "" && !strings.Contains(body, tc.cast) {
			t.Errorf("%s: incorrect comparison width:\n%s", tc.name, body)
		}
		source.WriteString(strings.ReplaceAll(body, "reify_probe", tc.name))
	}
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is unavailable")
	}
	source.WriteString(`
int main(void) {
    for (unsigned i = 0; i < 256; i++) {
        uint8_t a = i, b = 255 - i;
        uint32_t wide = 0x80000000u | b;
        for (unsigned choose = 0; choose < 2; choose++) {
            uint8_t v = choose ? b : a;
            if (both_bytes(&a, &b, choose) != (v == 255)) return 1;
            if (signed_compare(&a, &b, choose) != ((int8_t)v < -1)) return 2;
            if (mixed_width(&a, &wide, choose) != (v == 255)) return 3;
            if (signed_edge(&a, &b, choose) != (v == 255)) return 4;
        }
    }
    return 0;
}
`)
	for _, opt := range []string{"-O0", "-O2"} {
		exe := filepath.Join(t.TempDir(), "compare")
		cmd := exec.Command(clang, "-x", "c", "-std=c11", opt, "-Werror", "-o", exe, "-")
		cmd.Stdin = strings.NewReader(source.String())
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s compile: %v\n%s\n%s", opt, err, output, source.String())
		}
		if err := exec.Command(exe).Run(); err != nil {
			t.Errorf("%s compare: %v\n%s", opt, err, source.String())
		}
	}
}
