package lowir2ssa

import (
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source"
)

func TestRegisterCopyThrough32BitViewClearsHighBits(t *testing.T) {
	ir, err := lowirtext.Parse(x86Header + `function copy_arg @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i32 = read_register %edi
  0x1001  write_register %eax, v1
  0x1002  v2:i64 = read_register %rax
  0x1003  return v2`)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	result, err := Convert(ctx, ir, WithMachineModel())
	if err != nil {
		t.Fatal(err)
	}
	src, err := ssa2source.Render(ctx, result.Program, &core.Artifact{Target: ir.Target}, result.Machine)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(src, "(p0 & 0xffffffffULL)") && !strings.Contains(src, "(uint32_t)(p0)") {
		t.Fatalf("incoming high bits not discarded:\n%s", src)
	}
}
