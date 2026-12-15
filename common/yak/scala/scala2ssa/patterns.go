package scala2ssa

import (
	"strconv"

	scalaparser "github.com/yaklang/yaklang/common/yak/scala/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func (b *singleFileBuilder) scalaPatternCondition(subject ssa.Value, raw scalaparser.IPatternContext) (ssa.Value, []ssa.PatternBinding) {
	pattern, ok := raw.(*scalaparser.PatternContext)
	if !ok || pattern == nil || len(pattern.AllPattern1()) == 0 {
		return b.EmitConstInst(true), nil
	}
	var result ssa.Value
	var bindings []ssa.PatternBinding
	for _, rawPart := range pattern.AllPattern1() {
		part, ok := rawPart.(*scalaparser.Pattern1Context)
		if !ok || part == nil {
			continue
		}
		condition, names := b.scalaPattern1Condition(subject, part)
		bindings = append(bindings, names...)
		if result == nil {
			result = condition
		} else {
			result = b.EmitBinOp(ssa.OpOr, result, condition)
		}
	}
	if result == nil {
		result = b.EmitConstInst(true)
	}
	return result, bindings
}

func (b *singleFileBuilder) scalaPattern1Condition(subject ssa.Value, part *scalaparser.Pattern1Context) (ssa.Value, []ssa.PatternBinding) {
	if part.SimpleLiteral() != nil {
		if value := b.scalaSimpleLiteralValue(part.SimpleLiteral()); value != nil {
			return b.EmitBinOp(ssa.OpEq, subject, value), nil
		}
		return b.EmitConstInst(true), nil
	}
	if part.PatVar() != nil {
		variable, ok := part.PatVar().(*scalaparser.PatVarContext)
		if !ok || variable == nil {
			return b.EmitConstInst(true), nil
		}
		name := "_"
		if variable.Varid() != nil {
			name = variable.Varid().GetText()
		}
		var bindings []ssa.PatternBinding
		if name != "_" {
			bindings = []ssa.PatternBinding{{Name: name, Value: subject}}
		}
		types := part.AllRefinedType()
		if len(types) == 0 {
			return b.EmitConstInst(true), bindings
		}
		condition := b.emitScalaIsType(subject, types[0].GetText())
		for _, next := range types[1:] {
			condition = b.EmitBinOp(ssa.OpAnd, condition, b.emitScalaIsType(subject, next.GetText()))
		}
		return condition, bindings
	}
	if part.Pattern2() != nil {
		return b.scalaPattern2Condition(subject, part.Pattern2())
	}
	return b.EmitConstInst(true), nil
}

func (b *singleFileBuilder) scalaSimplePatternOneCondition(subject ssa.Value, simple scalaparser.ISimplePatternContext) (ssa.Value, []ssa.PatternBinding) {
	if simple.Literal() != nil {
		if value := b.visitLiteral(simple.Literal()); value != nil {
			return b.EmitBinOp(ssa.OpEq, subject, value), nil
		}
		return b.EmitConstInst(true), nil
	}
	if simple.PatVar() != nil {
		variable, ok := simple.PatVar().(*scalaparser.PatVarContext)
		if !ok || variable == nil {
			return b.EmitConstInst(true), nil
		}
		name := "_"
		if variable.Varid() != nil {
			name = variable.Varid().GetText()
		}
		if name == "_" {
			return b.EmitConstInst(true), nil
		}
		return b.EmitConstInst(true), []ssa.PatternBinding{{Name: name, Value: subject}}
	}
	if list := simple.Patterns(); list != nil {
		items := list.AllPattern()
		if len(items) == 1 {
			return b.scalaPatternCondition(subject, items[0])
		}
		return b.tupleCondition(subject, items)
	}
	if simple.SimplePattern1() != nil {
		name := extractorName(simple.SimplePattern1().GetText())
		args := simple.ArgumentPatterns()
		if name == "Nil" && args == nil {
			if kind := b.shape(subject).name; kind != "" && sequenceMismatch(kind, "Seq") {
				return b.EmitConstInst(false), nil
			}
			return b.sequenceLengthTest(subject, 0, false), nil
		}
		if args != nil {
			if scalaSequence(name) != "" {
				if sequenceMismatch(b.shape(subject).name, name) {
					return b.EmitConstInst(false), nil
				}
				return b.sequenceCondition(subject, args)
			}
			var items []scalaparser.IPatternContext
			if p := args.Patterns(); p != nil {
				items = p.AllPattern()
			}
			if name == "Tuple"+strconv.Itoa(len(items)) && len(items) > 0 {
				return b.tupleCondition(subject, items)
			}
			if layout := b.lookupClass(name, true); layout != nil && len(layout.clauses) > 0 && len(layout.clauses[0]) == len(items) {
				return b.caseClassCondition(subject, layout, items)
			}
		}
	}
	return b.EmitConstInst(true), nil
}

func (b *singleFileBuilder) scalaPattern2Condition(subject ssa.Value, pat scalaparser.IPattern2Context) (ssa.Value, []ssa.PatternBinding) {
	var names []ssa.PatternBinding
	if pat.AT() != nil && pat.Id() != nil {
		names = append(names, ssa.PatternBinding{Name: pat.Id().GetText(), Value: subject})
	}
	infix := pat.InfixPattern()
	if infix == nil {
		return b.EmitConstInst(true), names
	}
	parts := infix.AllSimplePattern()
	if len(parts) == 1 {
		condition, bindings := b.scalaSimplePatternOneCondition(subject, parts[0])
		return condition, append(names, bindings...)
	}
	for _, op := range infix.AllId() {
		if op.GetText() != "::" {
			return b.EmitConstInst(true), names
		}
	}
	// A :: chain extracts one head per operator, followed by the remaining list.
	if sequenceMismatch(b.shape(subject).name, "List") {
		return b.EmitConstInst(false), nil
	}
	count := len(parts) - 1
	if count < 1 {
		return b.EmitConstInst(true), names
	}
	if n, known := b.sequenceLength(subject); known && n < count {
		return b.EmitConstInst(false), nil
	}
	condition := b.sequenceLengthTest(subject, count, true)
	for i, part := range parts {
		var member ssa.Value
		if i < count {
			member = b.sequenceElement(subject, i)
		} else {
			if part.GetText() == "_" {
				break
			}
			member = b.sequenceTail(subject, count)
		}
		test, bindings := b.scalaSimplePatternOneCondition(member, part)
		condition = b.EmitBinOp(ssa.OpAnd, condition, test)
		names = append(names, bindings...)
	}
	return condition, names
}

func (b *singleFileBuilder) sequenceElement(value ssa.Value, index int) ssa.Value {
	return b.indexed.ReadSlice(b.FunctionBuilder, value, b.EmitConstInst(int64(index)))
}

func (b *singleFileBuilder) sequenceLengthTest(value ssa.Value, count int, rest bool) ssa.Value {
	if n, known := b.sequenceLength(value); known {
		return b.EmitConstInst(n == count || rest && n > count)
	}
	length := b.ReadMemberCallValue(value, b.EmitConstInst("length"))
	var op ssa.BinaryOpcode = ssa.OpEq
	if rest {
		op = ssa.OpGtEq
	}
	return b.EmitBinOp(op, length, b.EmitConstInst(int64(count)))
}

func (b *singleFileBuilder) sequenceCondition(value ssa.Value, args scalaparser.IArgumentPatternsContext) (ssa.Value, []ssa.PatternBinding) {
	var patterns []scalaparser.IPatternContext
	if list := args.Patterns(); list != nil {
		patterns = list.AllPattern()
	}
	count := len(patterns)
	condition := b.sequenceLengthTest(value, count, args.Op() != nil)
	if c, ok := ssa.ToConstInst(condition); ok && c.IsBoolean() && !c.Boolean() {
		return condition, nil
	}
	var bindings []ssa.PatternBinding
	for i, p := range patterns {
		test, names := b.scalaPatternCondition(b.sequenceElement(value, i), p)
		bindings = append(bindings, names...)
		condition = b.EmitBinOp(ssa.OpAnd, condition, test)
	}
	var rest string
	if variable := args.PatVar(); variable != nil {
		rest = variable.GetText()
	} else if v := args.Varid(); v != nil {
		rest = v.GetText()
	}
	if rest != "" && rest != "_" {
		tail := b.sequenceTail(value, count)
		bindings = append(bindings, ssa.PatternBinding{Name: rest, Value: tail})
	}
	return condition, bindings
}

func (b *singleFileBuilder) sequenceTail(value ssa.Value, offset int) ssa.Value {
	length, known := b.sequenceLength(value)
	if !known {
		if tail := b.EmitMakeSlice(value, b.EmitConstInst(int64(offset)), nil, nil); tail != nil {
			tail.SetType(ssa.NewSliceType(ssa.CreateAnyType()))
			return tail
		}
		b.unsupported("Scala sequence tail")
		return b.EmitUndefined("sequence tail")
	}
	// A star binding snapshots the remaining elements at match time.
	items := make(ssa.Values, 0, max(0, length-offset))
	for i := offset; i < length; i++ {
		items = append(items, b.sequenceElement(value, i))
	}
	result := b.EmitEmptyContainer()
	result.SetType(ssa.NewSliceType(ssa.CreateAnyType()))
	kind := b.shape(value).name
	if kind == "Array" {
		kind = "IndexedSeq"
	}
	b.bindSequence(result, kind, items)
	return result
}

func (b *singleFileBuilder) tupleCondition(subject ssa.Value, items []scalaparser.IPatternContext) (ssa.Value, []ssa.PatternBinding) {
	if name := b.shape(subject).name; name != "" && name != "Tuple" {
		return b.EmitConstInst(false), nil
	}
	if typ, ok := ssa.ToObjectType(subject.GetType()); ok && typ.Kind == ssa.TupleTypeKind && typ.Len != len(items) {
		return b.EmitConstInst(false), nil
	}
	return b.fieldConditions(subject, items, b.EmitConstInst(true), b.tupleKey)
}

func (b *singleFileBuilder) caseClassCondition(subject ssa.Value, layout *classLayout, items []scalaparser.IPatternContext) (ssa.Value, []ssa.PatternBinding) {
	var test ssa.Value
	if typ, ok := ssa.ToBluePrintType(subject.GetType()); ok {
		if typ == layout.typ {
			test = b.EmitConstInst(true)
		} else if other := b.lookupClass(typ.Name, true); other != nil && other.typ == typ {
			// Distinct case classes cannot inherit from one another.
			return b.EmitConstInst(false), nil
		}
	}
	if test == nil {
		if declared := b.parameterTypes[subject.GetId()]; declared != "" && b.lookupClass(declared, true) == layout {
			test = b.EmitConstInst(true)
		} else {
			test = b.emitScalaIsType(subject, layout.typ.Name)
		}
	}
	return b.fieldConditions(subject, items, test, func(i int) ssa.Value { return b.EmitConstInst(layout.clauses[0][i]) })
}

func (b *singleFileBuilder) fieldConditions(subject ssa.Value, items []scalaparser.IPatternContext, condition ssa.Value, key func(int) ssa.Value) (ssa.Value, []ssa.PatternBinding) {
	var bindings []ssa.PatternBinding
	for i, p := range items {
		field := b.ReadMemberCallValue(subject, key(i))
		test, names := b.scalaPatternCondition(field, p)
		condition = b.EmitBinOp(ssa.OpAnd, condition, test)
		bindings = append(bindings, names...)
	}
	return condition, bindings
}
