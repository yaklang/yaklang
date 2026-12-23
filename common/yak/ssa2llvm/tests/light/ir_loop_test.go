package light

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssa2llvm/runtime/abi"
)

func TestLight_IR_LoopEmitsBranchesAndCalls(t *testing.T) {
	code := `
		func main() {
			i = 0
			for {
				if i > 3 { break }
				a = getObject(i)
				i = i + 1
			}
			println(999)
		}
		`
	ir := compileToIR(t, code, testInteropExternBindings())
	requireIRContainsInOrder(t, ir,
		"br i1",
		"@yak_runtime_get_object",
		"call void @"+abi.InvokeSymbol,
		"call void @"+abi.InvokeSymbol,
	)
	requireIRAvoidsLegacyCallEntrypoints(t, ir)
}
