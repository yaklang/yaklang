package scala2ssa

import (
	"github.com/yaklang/antlr/v4"
	scalaparser "github.com/yaklang/yaklang/common/yak/scala/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A comprehension can be empty if any generator is empty or a guard
// filters out its last element. Unknown iterable sizes keep both paths.
type cardinality uint8

const (
	nonEmpty cardinality = iota
	uncertain
	empty
)

func countOf(ok bool) cardinality {
	if ok {
		return nonEmpty
	}
	return empty
}

type yieldValue struct {
	element ssa.Value
	count   cardinality
}

func (b *singleFileBuilder) iterableCount(value ssa.Value) cardinality {
	if value == nil {
		return uncertain
	}
	if y, ok := b.yields[value.GetId()]; ok {
		return y.count
	}
	call, ok := ssa.ToCall(value)
	if !ok {
		return uncertain
	}
	method, _ := call.GetValueById(call.Method)
	if method == nil || method.GetOpcode() != ssa.SSAOpcodeUndefined || method.IsMember() {
		return uncertain
	}
	switch method.GetName() {
	case "Some":
		if len(call.Args) == 1 {
			return nonEmpty
		}
	case "Option":
		if len(call.Args) == 1 {
			arg, _ := call.GetValueById(call.Args[0])
			if c, ok := ssa.ReachingConstant(arg); ok {
				return countOf(c.GetTypeKind() != ssa.NullTypeKind)
			}
		}
	case "List", "Vector", "Seq", "IndexedSeq", "Array":
		return countOf(len(call.Args) > 0)
	}
	return uncertain
}

func (b *singleFileBuilder) forGenerator(loop *ssa.LoopBuilder, name string, expr scalaparser.IExprContext) (cardinality, ssa.Value) {
	// Other receivers (including user-defined "to" methods) are iterables.
	integer := func(c scalaparser.IInfixExprContext) bool {
		return c != nil && c.GetStart() != nil && c.GetStart() == c.GetStop() &&
			c.GetStart().GetTokenType() == scalaparser.ScalaLexerIntegerLiteral
	}
	for node := antlr.Tree(expr); node != nil; {
		if r, ok := node.(*scalaparser.InfixExprContext); ok && len(r.AllInfixExpr()) == 2 && r.Id() != nil &&
			integer(r.InfixExpr(0)) && integer(r.InfixExpr(1)) {
			if op := r.Id().GetText(); op == "until" || op == "to" {
				first := b.visitInfixExpr(r.InfixExpr(0))
				last := b.visitInfixExpr(r.InfixExpr(1))
				inclusive := op == "to"
				loop.SetIntegerRange(name, first, last, inclusive)
				lo, ok := ssa.ReachingConstant(first)
				if hi, ok2 := ssa.ReachingConstant(last); ok && ok2 {
					if cmp, ok := lo.CompareInt(hi.Const); ok {
						return countOf(cmp < 0 || cmp == 0 && inclusive), nil
					}
				}
				return uncertain, nil
			}
		}
		if node.GetChildCount() != 1 {
			break
		}
		node = node.GetChild(0)
	}
	value := b.VisitExpr(expr)
	loop.SetIterator(name, value)
	if value == nil {
		return uncertain, nil
	}
	return nonEmpty, value
}

func (b *singleFileBuilder) visitForExpr(expr scalaparser.IForExprContext) ssa.Value {
	if expr == nil || expr.Enumerators0() == nil || expr.Enumerators0().Enumerators() == nil {
		return b.EmitConstInstNil()
	}
	list := expr.Enumerators0().Enumerators()
	var y yieldValue
	var iterables ssa.Values
	var item *ssa.TypeCast
	// Each generator introduces a loop, with bindings and guards nested
	// inside it. Evaluate later iterables in the earlier generator's scope.
	var generator func(scalaparser.IGeneratorContext, []scalaparser.IEnumeratorContext)
	var rest func([]scalaparser.IEnumeratorContext, []scalaparser.IGuard_Context)
	generator = func(gen scalaparser.IGeneratorContext, tail []scalaparser.IEnumeratorContext) {
		if gen == nil || gen.Pattern1() == nil || gen.Expr() == nil {
			return
		}
		loop := b.CreateLoopBuilder()
		count, value := b.forGenerator(loop, gen.Pattern1().GetText(), gen.Expr())
		y.count = max(y.count, count)
		if value != nil {
			iterables = append(iterables, value)
		}

		loop.SetBody(func() { rest(tail, nil) })
		loop.Finish()
	}
	rest = func(tail []scalaparser.IEnumeratorContext, guards []scalaparser.IGuard_Context) {
		if len(guards) > 0 {
			branch := b.CreateIfBuilder()
			branch.SetCondition(func() ssa.Value {
				test := b.visitPostfixExpr(guards[0].PostfixExpr())
				count := uncertain
				if c, ok := ssa.ReachingConstant(test); ok {
					if value, ok := c.GetRawValue().(bool); ok {
						count = countOf(value)
					}
				}
				y.count = max(y.count, count)
				return test
			}, func() { rest(tail, guards[1:]) })
			branch.Build()
			return
		}
		if len(tail) > 0 {
			e := tail[0]
			switch {
			case e.Generator() != nil:
				generator(e.Generator(), tail[1:])
			case e.Pattern1() != nil && e.Expr() != nil:
				val := b.visitExprValue(e.Expr())
				if pattern := e.Pattern1().Pattern2(); pattern != nil && val != nil {
					b.bindPattern(pattern, val)
				}
				rest(tail[1:], nil)
			default:
				rest(tail[1:], e.AllGuard_())
			}
			return
		}
		if body := expr.Expr(); body != nil {
			if expr.YIELD() != nil {
				y.element = b.visitExprValue(body)
			} else {
				b.VisitExpr(body)
			}
		} else {
			y.element = b.blockStatements(expr.AllBlockStat())
		}
		// Materialize a use before Finish simplifies loop phis. Keeping a
		// raw reference here can point at a removed outer-loop binding.
		if expr.YIELD() != nil && y.count != empty && y.element != nil && !b.IsBlockFinish() {
			item = b.EmitTypeCast(y.element, y.element.GetType())
		}
	}
	generator(list.Generator(), list.AllEnumerator())
	if expr.YIELD() == nil || b.IsBlockFinish() {
		return b.EmitConstInstNil()
	}
	result := b.EmitEmptyContainer()
	result.SetType(ssa.NewSliceType(ssa.CreateAnyType()))
	// A nested generator's factory can itself be a loop phi until
	// its enclosing loop has finished.
	for _, iterable := range iterables {
		y.count = max(y.count, b.iterableCount(iterable))
	}
	if y.count != empty && item != nil {
		y.element, _ = item.GetValueById(item.Value)
		b.AssignVariable(b.CreateMemberCallVariable(result, b.EmitUndefined("index")), item)
	}
	if b.yields == nil {
		b.yields = make(map[int64]yieldValue)
	}
	b.yields[result.GetId()] = y
	return result
}

func (b *singleFileBuilder) selectMember(value ssa.Value, name string) ssa.Value {
	// A comprehension carries a projected element even when its
	// container is represented by a synthetic slice.
	if len(b.yields) > 0 && value != nil && (name == "head" || name == "last" || name == "get") {
		if y, ok := b.yields[value.GetId()]; ok && y.count != empty && y.element != nil {
			return y.element
		}
	}
	if name == "empty" {
		if kind := sequenceCompanion(value); kind != "" {
			empty := b.ReadMemberCallValue(value, b.EmitConstInst(name))
			b.bindSequence(empty, kind, nil)
			return empty
		}
	}
	if name == "head" && b.sequenceValue(value) {
		return b.sequenceElement(value, 0)
	}
	if name == "last" {
		if n, ok := b.indexed.Length(value); ok && n > 0 && value.GetType() != nil && value.GetType().GetTypeKind() == ssa.SliceTypeKind {
			index := n - 1
			return b.indexed.ReadSlice(b.FunctionBuilder, value, b.EmitConstInst(int64(index)))
		}
	}
	return b.ReadMemberCallValue(value, b.EmitConstInst(name))
}

func (b *singleFileBuilder) yieldDefault(callee ssa.Value, args []ssa.Value) ssa.Value {
	if len(b.yields) == 0 || callee == nil || len(args) != 1 || args[0] == nil {
		return nil
	}
	pair, ok := ssa.GetLatestObjectKeyPair(callee)
	if !ok || pair.Object == nil {
		return nil
	}
	y, ok := b.yields[pair.Object.GetId()]
	if !ok {
		return nil
	}
	key, ok := ssa.ToConstInst(pair.Key)
	if !ok || !key.IsString() || key.VarString() != "getOrElse" {
		return nil
	}
	if y.count == empty {
		return args[0]
	}
	if y.count == nonEmpty || y.element == nil {
		return y.element
	}
	return b.EmitPhi("getOrElse", ssa.Values{y.element, args[0]})
}
