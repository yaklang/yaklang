package php2ssa

import (
	phpparser "github.com/yaklang/yaklang/common/yak/php/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A PHP match evaluates its subject once. Try labels in order and run the
// default only when every ordinary label failed, regardless of its position.
func (y *builder) visitMatch(raw phpparser.IMatchExprContext) ssa.Value {
	if raw == nil {
		return nil
	}
	subject := y.VisitExpression(raw.Expression())
	var cases []ssa.MatchCase
	var otherwise func() ssa.Value
	for _, arm := range raw.AllMatchItem() {
		parts := arm.AllExpression()
		if len(parts) == 0 {
			continue
		}
		body := func() ssa.Value { return y.VisitExpression(parts[len(parts)-1]) }
		if len(parts) == 2 && parts[0].GetStart() != nil && parts[0].GetStart() == parts[0].GetStop() && parts[0].GetStart().GetTokenType() == phpparser.PHPParserDefault {
			otherwise = body
			continue
		}
		if len(parts) < 2 {
			continue
		}
		cases = append(cases, ssa.MatchCase{
			Condition: func() ssa.Value {
				compare := func(expr phpparser.IExpressionContext) ssa.Value {
					v := y.VisitExpression(expr)
					if subject == nil || v == nil {
						return y.EmitUndefined("match.label")
					}
					// Match uses strict identity. Different scalar kinds never match.
					if left, ok := ssa.ReachingConstant(subject); ok {
						if right, known := ssa.ReachingConstant(v); known && (left.GetTypeKind() != right.GetTypeKind() || left.IsFloat() != right.IsFloat()) {
							return y.EmitConstInst(false)
						}
					}
					return y.EmitBinOp(ssa.OpEq, subject, v)
				}
				cond := compare(parts[0])
				for _, label := range parts[1 : len(parts)-1] {
					cond = y.BuildShortCircuit(func() ssa.Value { return cond }, func() ssa.Value { return compare(label) }, false)
				}
				return cond
			},
			Body: body,
		})
	}
	return y.BuildMatchValue(cases, otherwise)
}
