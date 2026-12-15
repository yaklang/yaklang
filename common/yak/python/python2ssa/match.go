package python2ssa

import (
	"sort"

	pythonparser "github.com/yaklang/yaklang/common/yak/python/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// case_pattern owns the pattern expression. The optional test directly
// under case_clause is its guard. Keep these separate so neither the guard
// nor the bindings of an unreachable clause are evaluated.
type matchItem struct {
	expr  pythonparser.IExprContext
	star  pythonparser.IStar_exprContext
	alias string
}

type matchResult struct {
	condition ssa.Value
	captures  map[string]ssa.Value
}

func testExpr(t pythonparser.ITestContext) pythonparser.IExprContext {
	if t == nil || t.GetChildCount() != 1 {
		return nil
	}
	logical := t.Logical_test(0)
	if logical == nil || logical.Comparison() == nil {
		return nil
	}
	return logical.Comparison().Expr()
}

func (b *singleFileBuilder) matchBool(result bool) matchResult {
	return matchResult{condition: b.EmitConstInst(result)}
}

func (b *singleFileBuilder) unknownMatch() matchResult {
	// Keep a real control-flow split for unsupported patterns. Executing
	// their suites sequentially would overwrite the earlier alternatives.
	return matchResult{condition: b.newDynamicPlaceholder("match.pattern")}
}

func (m *matchResult) capture(name string, value ssa.Value) {
	if name == "" || name == "_" || value == nil {
		return
	}
	if m.captures == nil {
		m.captures = make(map[string]ssa.Value)
	}
	m.captures[name] = value
}

func (m matchResult) names() []string {
	names := make([]string, 0, len(m.captures))
	for name := range m.captures {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (b *singleFileBuilder) bindMatch(m matchResult) {
	for _, name := range m.names() {
		b.AssignVariable(b.createVar(name), m.captures[name])
	}
}

func (b *singleFileBuilder) matchAnd(left, right matchResult) matchResult {
	if v, known := ssa.ConstantBoolean(left.condition); known {
		if !v {
			return left
		}
		left.condition = right.condition
	} else if v, known := ssa.ConstantBoolean(right.condition); known {
		if !v {
			return right
		}
	} else {
		left.condition = b.EmitBinOp(ssa.OpLogicAnd, left.condition, right.condition)
	}
	for k, v := range right.captures {
		left.capture(k, v)
	}
	return left
}

func (b *singleFileBuilder) matchOr(left matchResult, next func() matchResult) matchResult {
	if v, known := ssa.ConstantBoolean(left.condition); known {
		if v {
			return left
		}
		return next()
	}
	right := next()
	if v, known := ssa.ConstantBoolean(right.condition); known && !v {
		return left
	}
	// Valid alternatives bind the same names, but may project different
	// members. Select the first successful alternative's value per name.
	for _, name := range left.names() {
		x, y := left.captures[name], right.captures[name]
		if y != nil && x.GetId() != y.GetId() {
			left.captures[name] = b.conditionalValue(left.condition, func() ssa.Value { return x }, func() ssa.Value { return y })
		}
	}
	if v, known := ssa.ConstantBoolean(right.condition); known && v {
		left.condition = right.condition
	} else {
		left.condition = b.EmitBinOp(ssa.OpLogicOr, left.condition, right.condition)
	}
	return left
}

func (b *singleFileBuilder) matchPattern(subject ssa.Value, raw pythonparser.IExprContext) matchResult {
	expr, ok := raw.(*pythonparser.ExprContext)
	if !ok || expr == nil || subject == nil {
		return b.unknownMatch()
	}
	if expr.OR_OP() != nil {
		// The expression grammar consumes most OR patterns here. Visiting
		// the expression as a whole would compute a bitwise OR instead.
		return b.matchOr(b.matchPattern(subject, expr.Expr(0)), func() matchResult {
			return b.matchPattern(subject, expr.Expr(1))
		})
	}
	if atom := expr.Atom(); atom != nil && len(expr.AllTrailer()) == 0 {
		switch {
		case atom.OPEN_PAREN() != nil || atom.OPEN_BRACKET() != nil:
			return b.matchGroup(subject, atom)
		case atom.OPEN_BRACE() != nil:
			return b.matchMapping(subject, atom.Dictorsetmaker())
		case atom.NONE() != nil:
			if c, ok := ssa.ReachingConstant(subject); ok {
				return b.matchBool(c.GetRawValue() == nil)
			}
		case atom.Name() != nil:
			name := atom.Name().GetText()
			switch name {
			case "True", "False":
				// Singleton patterns use identity, unlike numeric equality.
				if c, ok := ssa.ReachingConstant(subject); ok {
					return b.matchBool(c.IsBoolean() && c.Boolean() == (name == "True"))
				}
			default:
				m := b.matchBool(true)
				m.capture(name, subject)
				return m
			}
		}
	}
	// A class pattern is not a call to a constructor. Leave an unknown
	// test until class projections can be resolved.
	for _, trailer := range expr.AllTrailer() {
		if trailer.Arguments() != nil {
			return b.unknownMatch()
		}
	}
	value, _ := b.VisitExpr(expr).(ssa.Value)
	if value == nil {
		return b.unknownMatch()
	}
	return matchResult{condition: b.EmitBinOp(ssa.OpEq, subject, value)}
}

func (b *singleFileBuilder) matchGroup(subject ssa.Value, atom pythonparser.IAtomContext) matchResult {
	var items []matchItem
	if list := atom.Testlist_comp(); list != nil {
		if atom.OPEN_PAREN() != nil && len(list.AllCOMMA()) == 0 {
			return b.matchPattern(subject, testExpr(list.Test(0)))
		}
		// Collect in source order, including a star between ordinary items.
		for _, child := range list.GetChildren() {
			switch t := child.(type) {
			case pythonparser.ITestContext:
				items = append(items, matchItem{expr: testExpr(t)})
			case pythonparser.IStar_exprContext:
				items = append(items, matchItem{star: t})
			}
		}
	}
	return b.matchSequence(subject, items)
}

func (b *singleFileBuilder) matchSequence(subject ssa.Value, items []matchItem) matchResult {
	if _, literal := ssa.ReachingConstant(subject); literal {
		// Strings and bytes do not participate in Python sequence patterns.
		return b.matchBool(false)
	}
	if typ := subject.GetType(); typ != nil && typ.GetTypeKind() == ssa.MapTypeKind {
		return b.matchBool(false)
	}
	star := -1
	for i, p := range items {
		if p.star != nil {
			if star >= 0 {
				return b.unknownMatch()
			}
			star = i
		}
	}
	values, known := b.extractStaticSequenceValues(subject)
	if known && ((star < 0 && len(values) != len(items)) || (star >= 0 && len(values) < len(items)-1)) {
		return b.matchBool(false)
	}
	var result matchResult
	if known {
		result = b.matchBool(true)
	} else {
		// An arbitrary parameter may have a different shape or length.
		result = b.unknownMatch()
	}
	for i, item := range items {
		if item.star != nil {
			target := b.extractAssignTargetFromExpr(item.star.Expr()).String()
			if target == "" || target == "_" {
				continue
			}
			suffix := len(items) - i - 1
			if known {
				result.capture(target, b.starredList(values[i:len(values)-suffix]))
			} else {
				var end ssa.Value
				if suffix != 0 {
					end = b.EmitConstInst(int64(-suffix))
				}
				result.capture(target, b.EmitMakeSlice(subject, b.EmitConstInst(int64(i)), end, nil))
			}
			continue
		}
		idx := i
		if star >= 0 && i > star {
			idx -= len(items)
			if known {
				idx += len(values)
			}
		}
		var value ssa.Value
		if known {
			value = values[idx]
		} else {
			value = b.ReadMemberCallValue(subject, b.EmitConstInst(int64(idx)))
		}
		result = b.matchAnd(result, b.matchPattern(value, item.expr))
		result.capture(item.alias, value)
		if v, ok := ssa.ConstantBoolean(result.condition); ok && !v {
			return result
		}
	}
	return result
}

func (b *singleFileBuilder) matchMapping(subject ssa.Value, mapping pythonparser.IDictorsetmakerContext) matchResult {
	if _, literal := ssa.ReachingConstant(subject); literal {
		return b.matchBool(false)
	}
	known := false
	if typ := subject.GetType(); typ != nil {
		switch typ.GetTypeKind() {
		case ssa.SliceTypeKind, ssa.TupleTypeKind:
			return b.matchBool(false)
		case ssa.MapTypeKind:
			_, known = ssa.ToMake(subject)
		}
	}
	result := b.matchBool(true)
	if !known {
		result = b.unknownMatch()
	}
	if mapping == nil {
		return result
	}
	tests := mapping.AllTest()
	if len(tests)%2 != 0 || len(mapping.AllPOWER()) > 1 || len(tests) != 2*len(mapping.AllCOLON()) {
		return b.unknownMatch()
	}
	// A **rest target is a new mapping containing only the unconsumed
	// entries. Avoid enumerating the source unless we need such a copy or
	// must distinguish a missing key from an unknown one.
	var used map[string]bool
	if len(mapping.AllPOWER()) == 1 {
		used = make(map[string]bool)
	}
	for i := 0; i < len(tests); i += 2 {
		keyExpr, ok := tests[i].(*pythonparser.TestContext)
		if !ok {
			return b.unknownMatch()
		}
		key, _ := b.VisitTest(keyExpr).(ssa.Value)
		if key == nil {
			return b.unknownMatch()
		}
		if used != nil {
			used[ssa.GetKeyString(key)] = true
		}
		var value ssa.Value
		if known {
			if _, found := ssa.GetLatestMemberByKey(subject, key); !found {
				var possible []ssa.Value
				_, keyKnown := ssa.ReachingConstant(key)
				for _, pair := range ssa.GetLastWinsMemberPairs(subject) {
					if _, ok := ssa.ReachingConstant(pair.Key); !ok || !keyKnown {
						possible = append(possible, pair.Member)
					}
				}
				if len(possible) == 0 {
					return b.matchBool(false)
				}
				result = b.matchAnd(result, b.unknownMatch())
				value = b.EmitCall(b.NewCall(b.newDynamicPlaceholder("mapping.get"), possible))
			}
		}
		if value == nil {
			value = b.ReadMemberCallValue(subject, key)
		}
		result = b.matchAnd(result, b.matchPattern(value, testExpr(tests[i+1])))
		if v, ok := ssa.ConstantBoolean(result.condition); ok && !v {
			return result
		}
	}
	if used != nil {
		expr := mapping.Expr(0)
		if expr == nil || expr.Atom() == nil || expr.Atom().Name() == nil {
			return b.unknownMatch()
		}
		rest := subject
		if known {
			rest = b.EmitMakeBuildWithType(subject.GetType(), nil, nil)
			pairs := ssa.GetLastWinsMemberPairs(subject)
			for i := len(pairs) - 1; i >= 0; i-- {
				pair := pairs[i]
				if !used[ssa.GetKeyString(pair.Key)] {
					v := b.ReadMemberCallValue(subject, pair.Key)
					b.AssignVariable(b.CreateMemberCallVariable(rest, pair.Key), v)
				}
			}
		}
		result.capture(expr.Atom().Name().GetText(), rest)
	}
	return result
}

func (b *singleFileBuilder) matchClause(subject ssa.Value, clause pythonparser.ICase_clauseContext) matchResult {
	defer b.SetRange(clause)()
	patterns := clause.AllCase_pattern()
	if len(patterns) == 0 {
		return b.unknownMatch()
	}
	var result matchResult
	if len(clause.AllCOMMA()) != 0 {
		items := make([]matchItem, 0, len(patterns))
		for _, p := range patterns {
			item := matchItem{expr: testExpr(p.Test()), star: p.Star_expr()}
			if p.Name() != nil {
				item.alias = p.Name().GetText()
			}
			items = append(items, item)
		}
		result = b.matchSequence(subject, items)
	} else {
		result = b.matchPattern(subject, testExpr(patterns[0].Test()))
		for _, p := range patterns[1:] {
			result = b.matchOr(result, func() matchResult { return b.matchPattern(subject, testExpr(p.Test())) })
		}
		// An alias following an OR pattern binds the whole subject.
		if alias := patterns[len(patterns)-1].Name(); alias != nil {
			result.capture(alias.GetText(), subject)
		}
	}
	guard, _ := clause.Test().(*pythonparser.TestContext)
	if guard == nil {
		return result
	}
	// Bind captures before evaluating the guard. A false guard allows the
	// next clause, while an unsuccessful pattern must skip the guard entirely.
	evaluate := func() ssa.Value {
		b.bindMatch(result)
		v, _ := b.VisitTest(guard).(ssa.Value)
		if v == nil {
			return b.unknownMatch().condition
		}
		return b.pythonCondition(v)
	}
	if matched, ok := ssa.ConstantBoolean(result.condition); ok {
		if matched {
			return matchResult{condition: evaluate()}
		}
		return result
	}
	result.condition = b.conditionalValue(result.condition, evaluate, func() ssa.Value { return b.EmitConstInst(false) })
	return result
}

// VisitMatchStmt evaluates the subject once and chooses the first successful
// pattern and guard. Build subsequent tests in the preceding false branch.
func (b *singleFileBuilder) VisitMatchStmt(raw *pythonparser.Match_stmtContext) interface{} {
	if b == nil || raw == nil || b.IsStop() {
		return nil
	}
	defer b.SetRange(raw)()
	test, _ := raw.Test().(*pythonparser.TestContext)
	if test == nil {
		return nil
	}
	subject, _ := b.VisitTest(test).(ssa.Value)
	if subject == nil {
		return nil
	}
	clauses := raw.AllCase_clause()
	visit := func(clause pythonparser.ICase_clauseContext, result matchResult) {
		b.bindMatch(result)
		b.VisitSuite(clause.Suite())
	}
	for i, clause := range clauses {
		result := b.matchClause(subject, clause)
		if matched, ok := ssa.ConstantBoolean(result.condition); ok {
			if matched {
				visit(clause, result)
				return nil
			}
			continue
		}
		b.prepareBranchBindings(raw)
		chain := b.CreateIfBuilder()
		chain.PruneConstantBranches = true
		chain.AppendItem(func() ssa.Value { return result.condition }, func() { visit(clause, result) })
		for _, next := range clauses[i+1:] {
			next := next
			var plan matchResult
			chain.AppendItem(func() ssa.Value {
				plan = b.matchClause(subject, next)
				return plan.condition
			}, func() { visit(next, plan) })
		}
		chain.Build()
		break
	}
	return nil
}
