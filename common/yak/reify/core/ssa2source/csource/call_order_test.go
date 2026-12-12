package csource

import (
	"context"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
)

func renderCallOrder(t *testing.T, insts string) string {
	t.Helper()
	ir, err := lowirtext.Parse(`target: linux/amd64 (64-bit, little-endian)
function probe @ 0x1000
block b1 @ 0x1000
  0x1000  v1:i64 = call @produce [call]
` + insts)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	result, err := lowir2ssa.Convert(ctx, ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatal(err)
	}
	text, err := RenderSSA(ctx, result.Program, &core.Artifact{Format: core.FormatELF}, result.Machine)
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ := strings.Cut(text, "{\n")
	return body
}

func TestCallOrderThroughInlinedReaders(t *testing.T) {
	body := renderCallOrder(t, `  0x1001  v2:i64 = constant 0x1
  0x1002  v3:i64 = add v1, v2
  0x1003  call @observe [call]
  0x1004  return v3
`)
	first, second := strings.Index(body, "produce("), strings.Index(body, "observe(")
	if first < 0 || second < first || strings.Count(body, "produce(") != 1 || strings.Index(body, "return ") < second {
		t.Fatalf("call moved past observer:\n%s", body)
	}
}

func TestCallOrderDirectReturn(t *testing.T) {
	body := renderCallOrder(t, `  0x1001  call @observe [call]
  0x1002  return v1
`)
	first, second := strings.Index(body, "produce("), strings.Index(body, "observe(")
	if first < 0 || second < first || strings.Count(body, "produce(") != 1 || strings.Index(body, "return ") < second {
		t.Fatalf("return call moved past observer:\n%s", body)
	}
}

func TestCallOrderKeepsSafeReturnInline(t *testing.T) {
	body := renderCallOrder(t, `  0x1001  return v1
`)
	if !strings.Contains(body, "return produce(") {
		t.Fatalf("safe direct return lost:\n%s", body)
	}
}
