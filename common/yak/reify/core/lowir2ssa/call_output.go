package lowir2ssa

import (
	"fmt"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// checkCallOutputs recognizes two direct transfers immediately after a
// call, one from the scalar return and one from an unsaved argument
// register. No signature establishes a second return, but the pre-call
// value of that register is no longer a reliable input.
func (c *converter) checkCallOutputs(call core.Instruction, next []core.Instruction) {
	if len(next) < 4 || len(call.Results) > 1 || c.returnRegister() == "" || len(c.facts.Frame.CalleeSaved) == 0 {
		return
	}
	ret := c.registerView(c.returnRegister(), 0).canonical
	var source, dest [2]string
	for i := range source {
		read, write := next[i*2], next[i*2+1]
		if read.Kind != core.OpReadRegister || write.Kind != core.OpWriteRegister ||
			len(read.Results) != 1 || len(read.Operands) != 1 || len(write.Operands) != 2 ||
			write.Operands[1].Kind != core.OperandValue || write.Operands[1].Value != read.Results[0].ID {
			return
		}
		src := c.registerView(read.Operands[0].Name, read.Results[0].Type.Bits)
		dst := c.registerView(write.Operands[0].Name, 0)
		source[i], dest[i] = src.canonical, dst.canonical
		if dst.partial() || src.partial() || c.argumentIndex(dest[i]) < 0 || source[i] == dest[i] || (source[i] != ret && src.narrow()) {
			return
		}
	}
	if dest[0] == dest[1] || dest[0] == source[1] || (source[0] == ret) == (source[1] == ret) {
		return
	}
	i := 0
	if source[0] == ret {
		i = 1
	}
	reg := source[i]
	if c.argumentIndex(reg) < 0 {
		return
	}
	for _, saved := range c.facts.Frame.CalleeSaved {
		if c.registerView(saved, 0).canonical == reg {
			return
		}
	}
	c.diagnostics = append(c.diagnostics, core.Diagnostic{
		Code:    "lowir2ssa-post-call-register",
		Message: fmt.Sprintf("read of %s at 0x%x follows call at 0x%x. Only %s is modeled as a result. The pre-call value of %s may be stale", reg, next[i*2].Address, call.Address, ret, reg),
		Partial: true,
	})
}
