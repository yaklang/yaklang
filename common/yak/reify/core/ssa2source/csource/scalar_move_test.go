package csource

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestScalarMoveOverlap(t *testing.T) {
	var source strings.Builder
	for _, bits := range []int{8, 16, 32, 64} {
		text := renderControlFlow(t, fmt.Sprintf(`block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %%rdi
  0x1001  v2:i%d = load v1 [read_memory]
  0x1002  v3:ptr64 = read_register %%rsi
  0x1003  store v3, v2 [write_memory]
  0x1004  return
`, bits))
		if !strings.Contains(text, fmt.Sprintf("memmove(p1, p0, %d);", bits/8)) {
			t.Errorf("%d bits:\n%s", bits, text)
		}
		source.WriteString(strings.ReplaceAll(text, "reify_probe", fmt.Sprintf("copy%d", bits/8)))
	}
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is unavailable")
	}
	source.WriteString(`
int main(void) {
    for (int n = 1; n <= 8; n *= 2) {
        for (int src = 0; src <= 16; ++src) {
            for (int dst = 0; dst <= 16; ++dst) {
                unsigned char buf[24];
                for (int i = 0; i < 24; ++i) buf[i] = i;
                switch (n) {
                case 1: copy1(buf + src, buf + dst); break;
                case 2: copy2(buf + src, buf + dst); break;
                case 4: copy4(buf + src, buf + dst); break;
                case 8: copy8(buf + src, buf + dst); break;
                }
                for (int i = 0; i < 24; ++i) {
                    int expected = (dst <= i && i < dst + n) ? src + i - dst : i;
                    if (buf[i] != expected) return n;
                }
            }
        }
    }
    return 0;
}
`)
	for _, opt := range []string{"-O0", "-O2"} {
		exe := filepath.Join(t.TempDir(), "overlap")
		cmd := exec.Command(clang, "-x", "c", "-std=c11", "-Werror", opt, "-o", exe, "-")
		cmd.Stdin = strings.NewReader(source.String())
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", opt, err, out)
		}
		if err := exec.Command(exe).Run(); err != nil {
			t.Errorf("%s: %v", opt, err)
		}
	}
}

func TestScalarMoveKeepsSeparateReads(t *testing.T) {
	const start = `block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  v2:i32 = load v1 [read_memory]
  0x1002  v3:ptr64 = read_register %rsi
`
	for _, tail := range []string{
		"  0x1003  store v3, v2 [write_memory]\n  0x1004  return v2",
		"  0x1003  call @observe [call]\n  0x1004  store v3, v2 [write_memory]\n  0x1005  return",
		"  0x1003  v4:i16 = trunc v2\n  0x1004  store v3, v4 [write_memory]\n  0x1005  return",
		"  0x1003  v4:i16 = trunc v2\n  0x1004  v5:i32 = zext v4\n  0x1005  store v3, v5 [write_memory]\n  0x1006  return",
		"  0x1003  v4:i32 = constant 0x1\n  0x1004  store v1, v4 [write_memory]\n  0x1005  store v3, v2 [write_memory]\n  0x1006  return",
	} {
		if text := renderControlFlow(t, start+tail); strings.Contains(text, "memmove(") || !strings.Contains(text, "uint32_t *") {
			t.Errorf("expected a separate load:\n%s", text)
		}
	}
}

func TestScalarMoveKeepsFixedFieldAccess(t *testing.T) {
	text := renderControlFlow(t, `block b1 @ 0x1000
  0x1000  v1:ptr64 = read_register %rdi
  0x1001  v2:ptr64 = read_register %rsi
  0x1002  v3:i64 = constant 0x4
  0x1003  v4:ptr64 = add v1, v3
  0x1004  v5:i32 = load v4 [read_memory]
  0x1005  v6:i64 = constant 0x8
  0x1006  v7:ptr64 = add v2, v6
  0x1007  store v7, v5 [write_memory]
  0x1008  return`)
	if strings.Contains(text, "memmove(") || !strings.Contains(text, "uint32_t *") {
		t.Fatal(text)
	}
}
