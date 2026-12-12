package csource

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source/pass"
)

// An address can be derived from only part of a register. The address
// analysis must not walk past a truncation preserved by the SSA passes.
func TestPointerAddressExtension(t *testing.T) {
	var source strings.Builder
	for _, op := range []string{"zext", "sext"} {
		ir, err := lowirtext.Parse(fmt.Sprintf(`target: linux/amd64 (64-bit, little-endian)
registers: naming=x86 width=64 args=rdi return=rax
function probe @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = read_register %%rdi
  0x1001  v2:i8 = trunc v1
  0x1002  v3:i64 = %s v2
  0x1003  v4:ptr64 = copy v3
  0x1004  return v4`, op))
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		result, err := lowir2ssa.Convert(ctx, ir, lowir2ssa.WithMachineModel())
		if err != nil {
			t.Fatal(err)
		}
		pass.ApplyDefault(result.Program, nil)
		text, err := RenderSSA(ctx, result.Program, &core.Artifact{Format: core.FormatELF}, result.Machine)
		if err != nil {
			t.Fatal(err)
		}
		source.WriteString(strings.ReplaceAll(text, "reify_probe", op))
	}
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is unavailable")
	}
	source.WriteString(`
int main(void) {
    for (unsigned i = 0; i < 256; ++i) {
        uint64_t x = 0x123456789abcde00ULL | i;
        if ((uintptr_t)zext(x) != i) return 1;
        if ((uintptr_t)sext(x) != (uintptr_t)(int8_t)i) return 2;
    }
    return 0;
}
`)
	program := filepath.Join(t.TempDir(), "pointer")
	cmd := exec.Command(clang, "-x", "c", "-std=c11", "-O2", "-Werror", "-o", program, "-")
	cmd.Stdin = strings.NewReader(source.String())
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compile: %v\n%s\n%s", err, output, source.String())
	}
	if output, err := exec.Command(program).CombinedOutput(); err != nil {
		t.Fatalf("run: %v\n%s\n%s", err, output, source.String())
	}
}
