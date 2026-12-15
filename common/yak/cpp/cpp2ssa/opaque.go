package cpp2ssa

import (
	"github.com/yaklang/yaklang/common/utils"
	cppparser "github.com/yaklang/yaklang/common/yak/cpp/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"strings"
)

func (b *singleFileBuilder) unsupportedOperation(message string) {
	file := ""
	if editor := b.GetEditor(); editor != nil {
		file = editor.GetUrl()
	}
	b.GetProgram().RecordCompileDiagnostic("unsupported", file, message)
}

func (b *singleFileBuilder) coroutineOperation(name string, operand ssa.Value) ssa.Value {
	b.unsupportedOperation(name + " depends on coroutine suspension and resumption")
	return b.EmitCall(b.NewCall(b.EmitUndefined(name), ssa.Values{operand}))
}

// Expose the source-language operands as one opaque operation. Output
// locations are evaluated once before committing any write. A read/write
// output also depends on its previous value.
func (b *singleFileBuilder) visitAsmDefinition(raw cppparser.IAsmDefinitionContext) {
	defer b.SetRange(raw)()
	b.unsupportedOperation("inline assembly may change memory or control flow")
	var args ssa.Values
	var targets []*ssa.Variable
	if lists := raw.AsmArguments(); lists != nil {
		if out := lists.GetOutputs(); out != nil {
			for _, op := range out.AllAsmOperand() {
				read := len(op.AllStringLiteral()) > 0 && strings.Contains(op.StringLiteral(0).GetText(), "+")
				value, target := b.evalLValue(op.Expression(), read)
				if read && !utils.IsNil(value) {
					args = append(args, value)
				}
				if target != nil {
					targets = append(targets, target)
				}
			}
		}
		if in := lists.GetInputs(); in != nil {
			for _, op := range in.AllAsmOperand() {
				if value := b.evalNode(op.Expression()); !utils.IsNil(value) {
					args = append(args, value)
				}
			}
		}
	}
	result := b.EmitCall(b.NewCall(b.EmitUndefined("asm"), args))
	for _, target := range targets {
		b.AssignVariable(target, result)
	}
}
