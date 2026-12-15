package rust2ssa

import (
	"fmt"

	rustparser "github.com/yaklang/yaklang/common/yak/rust/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Labeled blocks and loops can return a value on any matching break.
// Keep label resolution lexical, including when an inner block shadows
// an enclosing label or contains a closure with its own targets.
type breakTarget struct {
	outer         *breakTarget
	fn            *ssa.Function
	label, result string
	loop          bool
}

func (b *singleFileBuilder) labeledValue(label string, body func() ssa.Value) ssa.Value {
	target := &breakTarget{outer: b.breakTarget, fn: b.Function, label: label, result: fmt.Sprintf("$block.%d", b.CurrentBlock.GetId())}
	b.breakTarget = target
	defer func() { b.breakTarget = target.outer }()
	b.AssignVariable(b.CreateLocalVariable(target.result), b.EmitConstInstNil())
	block := b.CreateLabelBlockBuilder(label)
	block.SetMergeFallthrough(true)
	block.SetLabelBlock(func() {
		v := body()
		if v != nil && !b.IsBlockFinish() {
			b.AssignVariable(b.CreateVariable(target.result), v)
		}
	})
	block.Finish()
	if b.IsBlockFinish() {
		return nil
	}
	return b.ReadValue(target.result)
}

func (b *singleFileBuilder) visitBreak(ctx *rustparser.BreakExpressionContext) {
	var v ssa.Value
	if expr := ctx.Expression(); expr != nil {
		v = b.VisitExpression(expr)
	}
	if b.IsBlockFinish() {
		return
	}
	var label string
	if id := ctx.LIFETIME_OR_LABEL(); id != nil {
		label = id.GetText()
	}
	depth := 0
	for t := b.breakTarget; t != nil && t.fn == b.Function; t = t.outer {
		if t.loop {
			depth++
		}
		if label == "" && !t.loop || label != "" && t.label != label {
			continue
		}
		if v != nil && t.result != "" {
			b.AssignVariable(b.CreateVariable(t.result), v)
		}
		if t.loop {
			b.BreakLoop(depth)
		} else {
			b.BreakWithLabelName(label)
		}
		return
	}
}
