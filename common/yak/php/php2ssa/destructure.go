package php2ssa

import (
	antlr "github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/utils"
	phpparser "github.com/yaklang/yaklang/common/yak/php/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type destructuredItem struct {
	chain    phpparser.IChainContext
	variable phpparser.IFlexiVariableContext
	value    ssa.Value
	ref      *referenceCell
}

// Capture the selected values before assigning any targets. A later
// element can read a slot overwritten by an earlier target.
func (y *builder) unpackArray(source ssa.Value, nodes []antlr.Tree) {
	y.assignArrayItems(y.selectArrayItems(source, nodes))
}
func (y *builder) selectArrayItems(source ssa.Value, nodes []antlr.Tree) []destructuredItem {
	var items []destructuredItem
	var budget ssa.AggregateCopyBudget
	y.collectArrayItems(source, nodes, &items, &budget)
	return items
}
func (y *builder) assignArrayItems(items []destructuredItem) {
	for _, item := range items {
		if item.ref != nil && item.variable != nil {
			if name, ok := y.getSimpleFlexiVariableRawName(item.variable); ok {
				y.bindName(name, item.ref)
				y.assignReference(y.CreateVariable(y.resolveReferenceAlias(name)), item.value, item.ref)
				continue
			}
		}
		var left *ssa.Variable
		if item.chain != nil {
			left = y.VisitChainLeft(item.chain)
		} else if item.variable != nil {
			left = y.VisitLeftVariable(item.variable)
		}
		if item.ref != nil {
			y.assignReference(left, item.value, item.ref)
		} else {
			y.assignPHPValue(left, item.value)
		}
	}
}

func (y *builder) collectArrayItems(array ssa.Value, children []antlr.Tree, items *[]destructuredItem, budget *ssa.AggregateCopyBudget) {
	if !budget.Reserve(y.FunctionBuilder, len(children)) {
		return
	}
	known := y.isArray(array)
	var index int64
	for _, child := range children {
		if y.IsStop() {
			return
		}
		var binding destructuredItem
		var ref bool
		var selector phpparser.IExpressionContext
		var item phpparser.IArrayItemContext
		var target phpparser.IExpressionContext
		var nested antlr.Tree
		switch n := child.(type) {
		case antlr.TerminalNode:
			// Holes count towards the next implicit key.
			if n.GetSymbol().GetTokenType() == phpparser.PHPParserComma {
				index++
			}
			continue
		case *phpparser.IndexedDestructItemContext:
			binding.chain, ref, nested = n.Chain(), n.Ampersand() != nil, n.ArrayDestructuring()
		case *phpparser.KeyedDestructItemContext:
			selector = n.Expression()
			binding.chain, ref, nested = n.Chain(), n.Ampersand() != nil, n.ArrayDestructuring()
		case *phpparser.AssignmentListElementContext:
			binding.chain, item, nested = n.Chain(), n.ArrayItem(), n.AssignmentList()
		case *phpparser.ActualArgumentContext:
			target = n.Expression()
			binding.chain, ref = n.Chain(), n.Ampersand() != nil
		case *phpparser.ArrayItemContext:
			item = n
		default:
			continue
		}
		if item != nil {
			if item.DoubleArrow() != nil {
				selector = item.Expression(0)
			}
			binding.chain, ref = item.Chain(), item.Ampersand() != nil
			if exprs := item.AllExpression(); binding.chain == nil && len(exprs) > 0 {
				target = exprs[len(exprs)-1]
			}
		}
		switch t := target.(type) {
		case *phpparser.VariableExpressionContext:
			binding.variable, ref = t.FlexiVariable(), t.Ampersand() != nil
		case *phpparser.ArrayCreationExpressionContext:
			if a := t.ArrayCreation(); a != nil {
				nested = a.ArrayItemList()
			}
		case *phpparser.DirectFunctionCallExpressionContext:
			// In the arrayCreation alternative of foreach, a nested list(...)
			// is parsed as a call. Only the reserved list token can denote targets.
			if call := t.FunctionCall(); call != nil && t.GetStart() != nil && t.GetStart().GetTokenType() == phpparser.PHPParserList {
				if args := call.ActualArguments(); args != nil && len(args.AllArguments()) == 1 {
					nested = args.Arguments(0)
				}
			}
		}
		if binding.chain != nil {
			binding.variable = binding.chain.FlexiVariable()
		}
		binding.value = array
		var slot ssa.Value
		if selector != nil {
			slot = y.VisitExpression(selector)
		} else if known {
			slot = y.EmitConstInstPlaceholder(index)
		}
		if known && !utils.IsNil(slot) {
			binding.value = y.ReadMemberCallValue(array, slot)
			if ref {
				binding.ref = y.slotCell(array, slot)
			}
		}
		if nested != nil {
			y.collectArrayItems(binding.value, nested.GetChildren(), items, budget)
			continue
		}
		if binding.ref == nil {
			binding.value = y.copyArray(binding.value)
		}
		*items = append(*items, binding)
	}
}
