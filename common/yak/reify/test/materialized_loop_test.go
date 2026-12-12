package test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/yak/reify"
)

// The increment feeds both the comparison and a phi edge. Re-evaluating it
// in the comparison after coalescing the destination skips the last iteration.
func TestMaterializedLoopIncrement(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("SysV x86-64 fixture")
	}
	cc, err := exec.LookPath("cc")
	if err != nil {
		t.Skip("no C compiler")
	}
	d := t.TempDir()
	asm := filepath.Join(d, "count.S")
	if err := os.WriteFile(asm, []byte(`.text
.global count_items
.type count_items,@function
count_items:
  xor %eax,%eax
  test %rdi,%rdi
  jz .Lend
.Lagain:
  inc %rax
  cmp %rdi,%rax
  jb .Lagain
.Lend:
  ret
.size count_items,.-count_items
.section .note.GNU-stack,"",@progbits
`), 0600); err != nil {
		t.Fatal(err)
	}
	image := filepath.Join(d, "original")
	if out, err := exec.Command(cc, "-nostdlib", "-no-pie", "-Wl,-e,count_items", asm, "-o", image).CombinedOutput(); err != nil {
		t.Fatalf("assemble: %v\n%s", err, out)
	}
	r, err := reify.Lift(context.Background(), image, reify.WithMode(reify.ModeSource), reify.WithFunction("count_items"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if n := strings.Count(r.Source, "+ 0x1ULL"); n != 1 {
		t.Fatalf("expected one evaluation of the loop increment, got %d:\n%s", n, r.Source)
	}
	source := filepath.Join(d, "check.c")
	if err := os.WriteFile(source, []byte(r.Source+`
extern uint64_t count_items(uint64_t);
int main(void) { for (uint64_t n=0; n<=13; ++n) if (reify_count_items(n)!=count_items(n)) return 1; return 0; }
`), 0600); err != nil {
		t.Fatal(err)
	}
	oracle := filepath.Join(d, "oracle")
	if out, err := exec.Command(cc, source, asm, "-o", oracle).CombinedOutput(); err != nil {
		t.Fatalf("compile oracle: %v\n%s", err, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, oracle).Run(); err != nil {
		t.Fatalf("lifted loop disagrees with machine loop: %v", err)
	}
}
