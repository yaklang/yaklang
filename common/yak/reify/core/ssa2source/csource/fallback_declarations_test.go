package csource

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func TestFallbackDeclarationsInValueOrder(t *testing.T) {
	ir := &core.LowIR{Functions: []core.Function{{Name: "lookup", Blocks: []core.Block{{
		ID: 1, Instructions: []core.Instruction{{Kind: core.OpReturn}},
	}}}}}
	result, err := lowir2ssa.Convert(context.Background(), ir)
	if err != nil {
		t.Fatal(err)
	}
	fn := result.Program.GetFunction("lookup", "")
	block, ok := fn.GetBasicBlockByID(fn.Blocks[0])
	if !ok {
		t.Fatal("missing entry block")
	}
	var names []string
	for i := 0; i < 12; i++ {
		v := ssa.NewUndefined("unplanned")
		v.SetBlock(block)
		v.SetFunc(fn)
		result.Program.SetVirtualRegister(v)
		names = append(names, fmt.Sprintf("v%d", v.GetId()))
	}
	// Keep the regular assignment first and discover the other declarations
	// in reverse order. Duplicate uses must not introduce duplicate names.
	e := &ssaEmitter{fn: fn, written: map[int64]string{1000: "regular"}}
	e.body.WriteString("    regular = 0;\n")
	for i := len(names) - 1; i >= 0; i-- {
		fmt.Fprintf(&e.body, "    regular += %s + %s;\n", names[i], names[i])
	}
	e.writeTempDeclarations()
	want := "uint64_t regular, " + strings.Join(names, ", ") + ";"
	if got := strings.Join(strings.Fields(e.out.String()), " "); got != want {
		t.Fatalf("declarations = %q, want %q", got, want)
	}
}
