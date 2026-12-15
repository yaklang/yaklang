package python2ssa

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	pythonparser "github.com/yaklang/yaklang/common/yak/python/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// parseRangeArgs extracts start/end/step from a text like range(3) / range(1,4) / range(1,4,2).
// Returns ok=false when the pattern is not a simple range call.
func parseRangeArgs(exprText string) (start, end, step int64, ok bool) {
	text := strings.TrimSpace(exprText)
	if !strings.HasPrefix(text, "range(") || !strings.HasSuffix(text, ")") {
		return
	}
	inner := strings.TrimSuffix(strings.TrimPrefix(text, "range("), ")")
	if inner == "" {
		return
	}
	parts := strings.Split(inner, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	switch len(parts) {
	case 1:
		val, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil {
			return
		}
		start, end, step, ok = 0, val, 1, true
	case 2:
		var err error
		start, err = strconv.ParseInt(parts[0], 10, 64)
		if err != nil {
			return
		}
		end, err = strconv.ParseInt(parts[1], 10, 64)
		if err != nil {
			return
		}
		step, ok = 1, true
	case 3:
		var err error
		start, err = strconv.ParseInt(parts[0], 10, 64)
		if err != nil {
			return
		}
		end, err = strconv.ParseInt(parts[1], 10, 64)
		if err != nil {
			return
		}
		step, err = strconv.ParseInt(parts[2], 10, 64)
		if err != nil || step == 0 {
			return
		}
		ok = true
	default:
		return
	}
	return
}

// parseSimpleCompare parses text like `i<3`, `count>=10`, `idx!=0`.
func parseSimpleCompare(text string) (name, op string, rhs int64, ok bool) {
	text = strings.TrimSpace(text)
	// ordered by two-char operators first
	operators := []string{"<=", ">=", "==", "!=", "<", ">"}
	for _, candidate := range operators {
		if !strings.Contains(text, candidate) {
			continue
		}
		parts := strings.SplitN(text, candidate, 2)
		if len(parts) != 2 {
			continue
		}
		lhs := strings.TrimSpace(parts[0])
		rhsStr := strings.TrimSpace(parts[1])
		if lhs == "" || rhsStr == "" {
			continue
		}
		val, err := strconv.ParseInt(rhsStr, 10, 64)
		if err != nil {
			continue
		}
		return lhs, candidate, val, true
	}
	return
}

// simpleLoopStep recognizes a single, unconditional update of the
// induction variable. A branch may exit or continue after that update.
// All other compound statements and ambiguous stores use the CFG.
func simpleLoopStep(body pythonparser.ISuiteContext, name string) (int64, bool) {
	var step int64
	simple := func(stmt pythonparser.ISimple_stmtContext) bool {
		for _, raw := range stmt.AllSmall_stmt() {
			expr, ok := raw.(*pythonparser.Expr_stmtContext)
			if !ok || expr.Testlist_star_expr() == nil || strings.Contains(expr.GetText(), ":=") {
				return false
			}
			if expr.Assign_part() == nil {
				continue
			}
			lhs := expr.Testlist_star_expr().GetText()
			if !isIdentifierString(lhs) {
				return false
			}
			rhs := expr.Assign_part().GetText()
			if lhs != name {
				if strings.Count(rhs, "=") > 1 {
					return false
				}
				continue
			}
			if step != 0 {
				return false
			}
			for _, prefix := range []string{"+=", "-=", "=" + name + "+", "=" + name + "-"} {
				if !strings.HasPrefix(rhs, prefix) {
					continue
				}
				delta, err := strconv.ParseInt(rhs[len(prefix):], 10, 64)
				if err != nil || delta <= 0 {
					return false
				}
				if strings.HasSuffix(prefix, "-") || prefix == "-=" {
					delta = -delta
				}
				step = delta
				break
			}
			if step == 0 {
				return false
			}
		}
		return true
	}
	if stmt := body.Simple_stmt(); stmt != nil && !simple(stmt) {
		return 0, false
	}
	for _, stmt := range body.AllStmt() {
		if line := stmt.Simple_stmt(); line != nil {
			if !simple(line) {
				return 0, false
			}
			continue
		}
		branch, ok := stmt.Compound_stmt().(*pythonparser.If_stmtContext)
		if !ok || step == 0 || branch.Test() == nil || branch.Suite() == nil || branch.Else_clause() != nil || len(branch.AllElif_clause()) != 0 {
			return 0, false
		}
		lhs, _, _, ok := parseSimpleCompare(branch.Test().GetText())
		if !ok || lhs != name {
			return 0, false
		}
		switch strings.TrimSpace(branch.Suite().GetText()) {
		case "break", "continue":
		default:
			return 0, false
		}
	}
	return step, step != 0
}

func loopComparison(n int64, op string, bound int64) bool {
	switch op {
	case "<":
		return n < bound
	case "<=":
		return n <= bound
	case ">":
		return n > bound
	case ">=":
		return n >= bound
	case "==":
		return n == bound
	case "!=":
		return n != bound
	}
	return false
}

// Determine the entire trip count before emitting a single iteration.
// Exceeding the budget, an unproven step or an overflow is not an exit.
func (b *singleFileBuilder) whileTripCount(test pythonparser.ITestContext, body pythonparser.ISuiteContext) (int, bool) {
	name, op, rhs, ok := parseSimpleCompare(test.GetText())
	if !ok || !isIdentifierString(name) {
		return 0, false
	}
	initial := b.PeekValue(name)
	if initial == nil {
		return 0, false
	}
	start, ok := constantInt(initial)
	if !ok {
		return 0, false
	}
	if !loopComparison(start, op, rhs) {
		return 0, true
	}
	step, ok := simpleLoopStep(body, name)
	if !ok {
		return 0, false
	}
	limit := b.loopUnrollLimit(body)
	count := 0
	for n := start; loopComparison(n, op, rhs); n += step {
		if count >= limit || (step > 0 && n+step < n) || (step < 0 && n+step > n) {
			return 0, false
		}
		count++
	}
	return count, true
}

type loopAssignTarget struct {
	assignTarget
	starred bool
}

func (b *singleFileBuilder) extractLoopTargets(raw pythonparser.IExprlistContext) []loopAssignTarget {
	exprlistCtx, ok := raw.(*pythonparser.ExprlistContext)
	if !ok || exprlistCtx == nil {
		return nil
	}

	targets := make([]loopAssignTarget, 0, len(exprlistCtx.GetChildren()))
	for _, child := range exprlistCtx.GetChildren() {
		switch node := child.(type) {
		case *pythonparser.ExprContext:
			target := b.extractAssignTargetFromExpr(node)
			if target.String() != "" {
				targets = append(targets, loopAssignTarget{assignTarget: target})
			}
		case *pythonparser.Star_exprContext:
			exprCtx, ok := node.Expr().(*pythonparser.ExprContext)
			if !ok || exprCtx == nil {
				continue
			}
			target := b.extractAssignTargetFromExpr(exprCtx)
			if target.String() != "" {
				targets = append(targets, loopAssignTarget{assignTarget: target, starred: true})
			}
		}
	}
	return targets
}

func (b *singleFileBuilder) unboundLocal(name string) ssa.Value {
	value := b.EmitUndefined(name)
	if value != nil {
		value.Kind = ssa.UndefinedValueValid
		ssa.MarkUninitValue(value)
	}
	return value
}

func (b *singleFileBuilder) extractStaticSequenceValues(value ssa.Value) ([]ssa.Value, bool) {
	inst, ok := value.(ssa.Instruction)
	if !ok {
		return nil, false
	}
	makeValue, ok := ssa.ToMake(inst)
	if !ok || makeValue == nil || makeValue.Len == 0 {
		return nil, false
	}
	lenValue, ok := makeValue.GetValueById(makeValue.Len)
	if !ok || lenValue == nil {
		return nil, false
	}
	if size := b.PeekValueInThisFunction(listLengthName(value)); size != nil {
		lenValue = size
	}
	lengthConst, ok := lenValue.(*ssa.ConstInst)
	if !ok {
		return nil, false
	}

	length, ok := lengthConst.IntInRange(0, 256)
	if !ok {
		return nil, false
	}

	values := make([]ssa.Value, 0, length)
	for idx := 0; idx < length; idx++ {
		member := b.ReadMemberCallValue(value, b.EmitConstInst(int64(idx)))
		if member == nil {
			return nil, false
		}
		values = append(values, member)
	}
	return values, true
}

func staticValueSortKey(value ssa.Value) string {
	if value == nil {
		return ""
	}
	if constant, ok := value.(*ssa.ConstInst); ok {
		if n, ok := constant.Int64(); ok {
			return fmt.Sprintf("n:%020d", n)
		}
		if n, ok := constant.Uint64(); ok {
			return fmt.Sprintf("n:%020d", n)
		}
		switch {
		case constant.IsString():
			return "s:" + constant.VarString()
		case constant.IsBoolean():
			if constant.Boolean() {
				return "b:1"
			}
			return "b:0"
		}
	}
	return value.String()
}

func (b *singleFileBuilder) extractStaticMapKeys(value ssa.Value) ([]ssa.Value, bool) {
	if value == nil || value.GetType() == nil || value.GetType().GetTypeKind() != ssa.MapTypeKind {
		return nil, false
	}
	members := ssa.GetLastWinsMemberPairs(value)
	if len(members) == 0 {
		return nil, false
	}

	keys := make([]ssa.Value, 0, len(members))
	for _, pair := range members {
		if pair.Key != nil {
			keys = append(keys, pair.Key)
		}
	}
	if len(keys) == 0 {
		return nil, false
	}

	sort.Slice(keys, func(i, j int) bool {
		return staticValueSortKey(keys[i]) < staticValueSortKey(keys[j])
	})
	return keys, true
}

func (b *singleFileBuilder) buildSliceValueFromValues(values []ssa.Value) ssa.Value {
	sliceType := ssa.NewSliceType(ssa.CreateAnyType())
	lst := b.EmitMakeBuildWithType(sliceType, b.EmitConstInst(int64(len(values))), b.EmitConstInst(int64(len(values))))
	for idx, val := range values {
		member := b.CreateMemberCallVariable(lst, b.EmitConstInst(int64(idx)))
		b.AssignVariable(member, val)
	}
	return lst
}

func (b *singleFileBuilder) assignLoopTargets(targets []loopAssignTarget, itemValue ssa.Value) {
	if len(targets) == 0 || itemValue == nil {
		return
	}

	if len(targets) == 1 && !targets[0].starred {
		b.assignToTarget(targets[0].assignTarget, itemValue)
		return
	}

	b.unpackTargets(targets, itemValue)
}

func (b *singleFileBuilder) unpackValues(value ssa.Value) ([]ssa.Value, bool) {
	if text, ok := constStringValue(value); ok {
		n := utf8.RuneCountInString(text)
		if n > 256 {
			return nil, false
		}
		items := make([]ssa.Value, 0, n)
		for _, r := range text {
			items = append(items, b.EmitConstInst(string(r)))
		}
		return items, true
	}
	return b.extractStaticSequenceValues(value)
}

func (b *singleFileBuilder) unpackTargets(targets []loopAssignTarget, itemValue ssa.Value) {
	if len(targets) == 0 || itemValue == nil {
		return
	}
	starIndex := -1
	for index, target := range targets {
		if target.starred {
			starIndex = index
			break
		}
	}

	if staticValues, ok := b.unpackValues(itemValue); ok {
		if starIndex < 0 {
			for index, target := range targets {
				if index < len(staticValues) {
					b.assignToTarget(target.assignTarget, staticValues[index])
				} else {
					b.assignToTarget(target.assignTarget, b.unboundLocal(target.String()))
				}
			}
			return
		}

		prefix := starIndex
		suffix := len(targets) - starIndex - 1
		for index := 0; index < prefix; index++ {
			target := targets[index]
			if index < len(staticValues) {
				b.assignToTarget(target.assignTarget, staticValues[index])
			} else {
				b.assignToTarget(target.assignTarget, b.unboundLocal(target.String()))
			}
		}

		restStart := prefix
		if restStart > len(staticValues) {
			restStart = len(staticValues)
		}
		restEnd := len(staticValues) - suffix
		if restEnd < restStart {
			restEnd = restStart
		}
		b.assignToTarget(targets[starIndex].assignTarget, b.starredList(staticValues[restStart:restEnd]))

		for offset := 0; offset < suffix; offset++ {
			target := targets[starIndex+1+offset]
			sourceIndex := len(staticValues) - suffix + offset
			if sourceIndex >= 0 && sourceIndex < len(staticValues) {
				b.assignToTarget(target.assignTarget, staticValues[sourceIndex])
			} else {
				b.assignToTarget(target.assignTarget, b.unboundLocal(target.String()))
			}
		}
		return
	}

	if starIndex < 0 {
		for index, target := range targets {
			value := b.ReadMemberCallValue(itemValue, b.EmitConstInst(int64(index)))
			if value == nil {
				value = b.unboundLocal(target.String())
			}
			b.assignToTarget(target.assignTarget, value)
		}
		return
	}

	for index := 0; index < starIndex; index++ {
		target := targets[index]
		value := b.ReadMemberCallValue(itemValue, b.EmitConstInst(int64(index)))
		if value == nil {
			value = b.unboundLocal(target.String())
		}
		b.assignToTarget(target.assignTarget, value)
	}

	// For a dynamic sequence, suffix offsets are relative to the end.
	// Keep them symbolic until the callee or object shape is known.
	var end ssa.Value
	if suffix := len(targets) - 1 - starIndex; suffix > 0 {
		end = b.EmitConstInst(int64(-suffix))
	}
	rest := itemValue
	if slice := b.EmitMakeSlice(itemValue, b.EmitConstInst(int64(starIndex)), end, nil); slice != nil {
		rest = slice
	}
	b.assignToTarget(targets[starIndex].assignTarget, rest)
	for i := starIndex + 1; i < len(targets); i++ {
		value := b.ReadMemberCallValue(itemValue, b.EmitConstInst(int64(i-len(targets))))
		if value == nil {
			value = b.unboundLocal(targets[i].String())
		}
		b.assignToTarget(targets[i].assignTarget, value)
	}
}

// VisitIfStmt visits an if_stmt node.
func (b *singleFileBuilder) VisitIfStmt(raw *pythonparser.If_stmtContext) interface{} {
	if b == nil || raw == nil || b.IsStop() {
		return nil
	}

	recoverRange := b.SetRange(raw)
	defer recoverRange()

	type branch struct {
		test  *pythonparser.TestContext
		suite pythonparser.ISuiteContext
	}
	var branches []branch
	appendBranch := func(test pythonparser.ITestContext, suite pythonparser.ISuiteContext) {
		if test, ok := test.(*pythonparser.TestContext); ok && suite != nil {
			branches = append(branches, branch{test, suite})
		}
	}
	appendBranch(raw.Test(), raw.Suite())
	for _, clause := range raw.AllElif_clause() {
		if elif, ok := clause.(*pythonparser.Elif_clauseContext); ok {
			appendBranch(elif.Test(), elif.Suite())
		}
	}
	var elseSuite pythonparser.ISuiteContext
	if clause, ok := raw.Else_clause().(*pythonparser.Else_clauseContext); ok && clause != nil {
		elseSuite = clause.Suite()
	}
	condition := func(test *pythonparser.TestContext) ssa.Value {
		value, _ := b.visitTest(test, true).(ssa.Value)
		return b.pythonCondition(value)
	}
	for index, current := range branches {
		value := condition(current.test)
		if truth, known := ssa.ConstantBoolean(value); known {
			if truth {
				b.VisitSuite(current.suite)
				return nil
			}
			continue
		}
		b.prepareBranchBindings(raw)
		ifBuilder := b.CreateIfBuilder()
		ifBuilder.PruneConstantBranches = true
		ifBuilder.AppendItem(func() ssa.Value { return value }, func() { b.VisitSuite(current.suite) })
		for _, next := range branches[index+1:] {
			next := next
			ifBuilder.AppendItem(func() ssa.Value { return condition(next.test) }, func() { b.VisitSuite(next.suite) })
		}
		if elseSuite != nil {
			ifBuilder.SetElse(func() { b.VisitSuite(elseSuite) })
		}
		ifBuilder.Build()
		return nil
	}
	if elseSuite != nil {
		b.VisitSuite(elseSuite)
	}
	return nil
}

// VisitWhileStmt visits a while_stmt node.
func (b *singleFileBuilder) VisitWhileStmt(raw *pythonparser.While_stmtContext) interface{} {
	if b == nil || raw == nil || b.IsStop() {
		return nil
	}

	recoverRange := b.SetRange(raw)
	defer recoverRange()

	// Get the condition
	cond := raw.Test()
	if cond == nil {
		return nil
	}

	suite := raw.Suite()
	if suite == nil {
		return nil
	}
	if count, ok := b.whileTripCount(cond, suite); ok {
		if b.unrollLoop(count, func(_ int) { b.VisitSuite(suite) }) {
			if clause := raw.Else_clause(); clause != nil {
				b.VisitSuite(clause.Suite())
			}
		}
		return nil
	}
	// Build the condition once, in the loop header. Evaluating it here
	// as well would duplicate calls and assignments in the condition.
	b.staticLoopControls = append(b.staticLoopControls, nil)
	defer b.popStaticLoopControl()
	loopBuilder := b.CreateLoopBuilder()
	loopBuilder.SetCondition(func() ssa.Value {
		test, _ := cond.(*pythonparser.TestContext)
		value, _ := b.VisitTest(test).(ssa.Value)
		return value
	})

	// Set loop body
	loopBuilder.SetBody(func() {
		b.VisitSuite(suite)
	})

	// Finish the loop
	loopBuilder.Finish()

	// Handle else clause (executed when loop exits normally, not via break)
	if elseClause := raw.Else_clause(); elseClause != nil {
		if elseCtx, ok := elseClause.(*pythonparser.Else_clauseContext); ok {
			elseSuite := elseCtx.Suite()
			if elseSuite != nil {
				b.VisitSuite(elseSuite)
			}
		}
	}

	return nil
}

// Return true only for a normal loop exit (including an empty loop).
func (b *singleFileBuilder) unrollLoop(count int, body func(int)) bool {
	if count == 0 {
		return true
	}
	prev := b.staticLoopProduct
	b.staticLoopProduct = max(1, prev) * count
	defer func() { b.staticLoopProduct = prev }()
	control := b.pushStaticLoopControl()
	defer b.popStaticLoopControl()
	for i := 0; i < count; i++ {
		if b.IsStop() || b.IsBlockFinish() {
			return false
		}
		control.state = staticLoopControlNone
		body(i)
		if control.state == staticLoopControlBreak {
			return false
		}
	}
	return !b.IsBlockFinish()
}

// Share the expansion budget across nested loops. Token count also
// bounds expansion of a large body repeated a modest number of times.
func (b *singleFileBuilder) loopUnrollLimit(body pythonparser.ISuiteContext) int {
	const maxIterations = 256
	const maxTokens = 4096
	limit := maxIterations
	if start, stop := body.GetStart(), body.GetStop(); start != nil && stop != nil {
		if width := stop.GetTokenIndex() - start.GetTokenIndex() + 1; width > 0 {
			limit = min(limit, maxTokens/width)
		}
	}
	return limit / max(1, b.staticLoopProduct)
}

// An unresolved builtin in a nested function is represented by an
// unbound free value. A local parameter or a captured user definition
// with the same spelling must retain its own behavior.
func builtinRange(method ssa.Value) bool {
	if method == nil || method.GetName() != "range" {
		return false
	}
	if method.GetOpcode() == ssa.SSAOpcodeUndefined {
		return true
	}
	p, ok := ssa.ToParameter(method)
	return ok && p.IsFreeValue && p.GetDefault() == nil
}

// A fresh call that returns a list of literals can have a known
// iteration count, even when the callee shadows a builtin. Keep other
// calls in the ordinary loop CFG. Never import a callee's SSA values
// directly into the caller.
func (b *singleFileBuilder) returnedLiteralItems(call *ssa.Call, limit int) ([]ssa.Value, bool) {
	if len(call.GetUsers()) != 0 || call.GetLastVariable() != nil {
		return nil, false
	}
	target, _ := call.GetValueById(call.Method)
	fn, ok := ssa.ToFunction(target)
	if !ok || len(fn.Blocks) != 1 || len(fn.SideEffects) != 0 || len(fn.Return) != 1 {
		return nil, false
	}
	inst, _ := fn.GetValueById(fn.Return[0])
	ret, ok := ssa.ToReturn(inst)
	if !ok || len(ret.Results) != 1 {
		return nil, false
	}
	value, _ := fn.GetValueById(ret.Results[0])
	list, ok := ssa.ToMake(value)
	if !ok || list.GetType() == nil || list.GetType().GetTypeKind() != ssa.SliceTypeKind || list.GetLastVariable() != nil {
		return nil, false
	}
	for _, user := range list.GetUsers() {
		if user == nil || user.GetId() != ret.GetId() {
			return nil, false
		}
	}
	size, _ := list.GetValueById(list.Len)
	length, ok := constantInt(size)
	if !ok || length < 0 || length > int64(limit) {
		return nil, false
	}
	pairs := ssa.GetMemberPairs(list)
	if len(pairs) != int(length) {
		return nil, false
	}
	constants := make([]*ssa.ConstInst, length)
	for _, pair := range pairs {
		i, ok := constantInt(pair.Key)
		if !ok || i < 0 || i >= length || constants[i] != nil {
			return nil, false
		}
		elem, ok := ssa.ToConstInst(pair.Member)
		if !ok {
			return nil, false
		}
		constants[i] = elem
	}
	items := make([]ssa.Value, len(constants))
	for i, elem := range constants {
		items[i] = b.EmitConstInst(elem.GetRawValue())
	}
	return items, true
}

func (b *singleFileBuilder) staticForItems(value ssa.Value, text string, limit int) ([]ssa.Value, bool) {
	if start, end, step, ok := parseRangeArgs(text); ok {
		// A local function named range must retain its own behavior.
		if call, ok := ssa.ToCall(value); ok {
			if target, ok := call.GetValueById(call.Method); ok && builtinRange(target) {
				var count int
				for i := start; step > 0 && i < end || step < 0 && i > end; i += step {
					if count >= limit {
						return nil, false
					}
					count++
					if step > 0 && i+step < i || step < 0 && i+step > i {
						break
					}
				}
				items := make([]ssa.Value, count)
				for i := range items {
					items[i] = b.EmitConstInst(start)
					start += step
				}
				return items, true
			}
		}
	}
	if limit == 0 {
		return nil, false
	}
	if call, ok := ssa.ToCall(value); ok {
		return b.returnedLiteralItems(call, limit)
	}
	items, ok := b.extractStaticIterableItems(value)
	return items, ok && len(items) <= limit
}

// VisitForStmt visits a for_stmt node.
func (b *singleFileBuilder) VisitForStmt(raw *pythonparser.For_stmtContext) interface{} {
	if b == nil || raw == nil || b.IsStop() {
		return nil
	}

	recoverRange := b.SetRange(raw)
	defer recoverRange()

	// Get the exprlist (loop variables)
	exprlist := raw.Exprlist()
	if exprlist == nil {
		return nil
	}

	// Get the testlist (iterable)
	testlist := raw.Testlist()
	if testlist == nil {
		return nil
	}

	// Get the suite
	suite := raw.Suite()
	if suite == nil {
		return nil
	}

	targets := b.extractLoopTargets(exprlist)
	if len(targets) == 0 {
		return nil
	}

	// Visit the iterable (e.g., range(3))
	var iterableValue ssa.Value
	var iterableText string
	if testlistCtx, ok := testlist.(*pythonparser.TestlistContext); ok {
		tests := testlistCtx.AllTest()
		if len(tests) > 0 {
			if testCtx, ok := tests[0].(*pythonparser.TestContext); ok {
				iterableText = testCtx.GetText()
				val := b.VisitTest(testCtx)
				if v, ok := val.(ssa.Value); ok {
					iterableValue = v
				}
			}
		}
	}

	// Never commit a prefix of a large loop as its final state. Plan
	// all iterations first, otherwise lower the entire loop into the CFG.
	limit := b.loopUnrollLimit(suite)
	if items, ok := b.staticForItems(iterableValue, iterableText, limit); ok {
		if b.unrollLoop(len(items), func(i int) {
			b.assignLoopTargets(targets, items[i])
			b.VisitSuite(suite)
		}) {
			if clause := raw.Else_clause(); clause != nil {
				b.VisitSuite(clause.Suite())
			}
		}
		return nil
	}

	if iterableValue == nil {
		return nil
	}

	// Dynamic break/continue must not alter an enclosing unrolled loop.
	b.staticLoopControls = append(b.staticLoopControls, nil)
	defer b.popStaticLoopControl()
	// Build loop
	loopBuilder := b.CreateLoopBuilder()

	loopBuilder.SetFirst(func() []ssa.Value {
		return []ssa.Value{iterableValue}
	})

	loopBuilder.SetCondition(func() ssa.Value {
		itemValue, _, ok := b.EmitNext(iterableValue, true)
		if itemValue != nil {
			b.assignLoopTargets(targets, itemValue)
		}
		if ok == nil {
			ok = b.EmitConstInst(true)
		}
		return ok
	})

	// Set body: visit suite
	loopBuilder.SetBody(func() {
		b.VisitSuite(suite)
	})

	// Finish the loop
	loopBuilder.Finish()

	return nil
}

// VisitTryStmt visits a try_stmt node.
func (b *singleFileBuilder) VisitTryStmt(raw *pythonparser.Try_stmtContext) interface{} {
	if b == nil || raw == nil || b.IsStop() {
		return nil
	}

	recoverRange := b.SetRange(raw)
	defer recoverRange()

	trySuite := raw.Suite()
	if trySuite == nil {
		return nil
	}

	var elseSuite pythonparser.ISuiteContext
	if elseClause := raw.Else_clause(); elseClause != nil {
		if elseCtx, ok := elseClause.(*pythonparser.Else_clauseContext); ok && elseCtx != nil {
			elseSuite = elseCtx.Suite()
		}
	}

	control := b.pushTryControl()
	defer b.popTryControl()
	staticRaisedType := inferStaticRaisedTypeFromSuite(trySuite)

	tryBuilder := b.BuildTry()
	tryBuilder.BuildTryBlock(func() {
		control.raised = false
		control.lastRaised = nil
		control.lastRaisedType = ""
		b.VisitSuite(trySuite)
		if elseSuite != nil && !control.raised && !b.IsBlockFinish() {
			b.VisitSuite(elseSuite)
		}
	})

	staticCatchSelected := false
	staticSelector := &tryControl{lastRaisedType: staticRaisedType}
	for index, exceptClause := range raw.AllExcept_clause() {
		exceptCtx, ok := exceptClause.(*pythonparser.Except_clauseContext)
		if !ok || exceptCtx == nil {
			continue
		}
		if !shouldBuildStaticCatch(staticSelector, exceptCtx, &staticCatchSelected) {
			continue
		}

		exceptionName := fmt.Sprintf("python_exception_%d", index)
		if name := exceptCtx.Name(); name != nil {
			exceptionName = name.GetText()
		}

		tryBuilder.BuildErrorCatch(func() string {
			return exceptionName
		}, func() {
			if exceptCtx.Name() != nil && control.lastRaised != nil {
				catchVar := b.CreateLocalVariable(exceptionName)
				b.AssignVariable(catchVar, control.lastRaised)
			}
			if suite := exceptCtx.Suite(); suite != nil {
				b.VisitSuite(suite)
			}
		})
	}

	if finallyClause := raw.Finally_clause(); finallyClause != nil {
		if finallyCtx, ok := finallyClause.(*pythonparser.Finally_clauseContext); ok && finallyCtx != nil {
			tryBuilder.BuildFinally(func() {
				if suite := finallyCtx.Suite(); suite != nil {
					b.VisitSuite(suite)
				}
			})
		}
	}

	tryBuilder.Finish()

	return nil
}

func isIdentifierString(text string) bool {
	if text == "" {
		return false
	}
	for index, ch := range text {
		if ch == '_' || unicode.IsLetter(ch) {
			continue
		}
		if index > 0 && unicode.IsDigit(ch) {
			continue
		}
		return false
	}
	return true
}

func shouldBuildStaticCatch(control *tryControl, exceptCtx *pythonparser.Except_clauseContext, matched *bool) bool {
	// Exception groups can be split across several handlers. A scalar
	// first-match test cannot safely exclude the remaining subgroups.
	if control == nil || exceptCtx == nil || matched == nil || exceptCtx.STAR() != nil {
		return true
	}
	if control.lastRaisedType == "" {
		return true
	}
	if *matched {
		return false
	}
	if exceptCtx.Test() == nil {
		*matched = true
		return true
	}
	testCtx, ok := exceptCtx.Test().(*pythonparser.TestContext)
	if !ok || testCtx == nil {
		return true
	}
	catchTypes := extractSimpleQualifiedNamesFromTest(testCtx)
	if len(catchTypes) == 0 {
		return true
	}
	for _, catchType := range catchTypes {
		if catchType == control.lastRaisedType {
			*matched = true
			return true
		}
	}
	return false
}

func inferStaticRaisedTypeFromSmallStmt(raw pythonparser.ISmall_stmtContext) string {
	raiseStmt, ok := raw.(*pythonparser.Raise_stmtContext)
	if !ok || raiseStmt == nil {
		return ""
	}
	tests := raiseStmt.AllTest()
	if len(tests) == 0 {
		return ""
	}
	testCtx, ok := tests[0].(*pythonparser.TestContext)
	if !ok || testCtx == nil {
		return ""
	}
	return inferRaisedTypeName(testCtx)
}

func inferStaticRaisedTypeFromSuite(raw pythonparser.ISuiteContext) string {
	suiteCtx, ok := raw.(*pythonparser.SuiteContext)
	if !ok || suiteCtx == nil {
		return ""
	}

	if simpleStmt := suiteCtx.Simple_stmt(); simpleStmt != nil {
		if simpleCtx, ok := simpleStmt.(*pythonparser.Simple_stmtContext); ok && simpleCtx != nil {
			for _, small := range simpleCtx.AllSmall_stmt() {
				if raisedType := inferStaticRaisedTypeFromSmallStmt(small); raisedType != "" {
					return raisedType
				}
			}
		}
		return ""
	}

	for _, stmt := range suiteCtx.AllStmt() {
		stmtCtx, ok := stmt.(*pythonparser.StmtContext)
		if !ok || stmtCtx == nil {
			continue
		}
		if simple := stmtCtx.Simple_stmt(); simple != nil {
			if simpleCtx, ok := simple.(*pythonparser.Simple_stmtContext); ok && simpleCtx != nil {
				for _, small := range simpleCtx.AllSmall_stmt() {
					if raisedType := inferStaticRaisedTypeFromSmallStmt(small); raisedType != "" {
						return raisedType
					}
				}
			}
		} else {
			// Stop once control flow becomes non-trivial; keep the optimization conservative.
			return ""
		}
	}
	return ""
}

// VisitWithStmt visits a with_stmt node.
func (b *singleFileBuilder) VisitWithStmt(raw *pythonparser.With_stmtContext) interface{} {
	if b == nil || raw == nil || b.IsStop() {
		return nil
	}

	recoverRange := b.SetRange(raw)
	defer recoverRange()

	for _, item := range raw.AllWith_item() {
		itemCtx, ok := item.(*pythonparser.With_itemContext)
		if !ok || itemCtx == nil {
			continue
		}
		testCtx, ok := itemCtx.Test().(*pythonparser.TestContext)
		if !ok || testCtx == nil {
			continue
		}
		value, ok := b.VisitTest(testCtx).(ssa.Value)
		if !ok || value == nil {
			continue
		}
		if _, ok := ssa.ToBluePrintType(value.GetType()); ok {
			method := "__enter__"
			if raw.ASYNC() != nil {
				method = "__aenter__"
			}
			if bound := b.instanceMethod(value, method); bound != nil {
				value = b.EmitCall(b.NewCall(bound, nil))
			}
		}
		if expr := itemCtx.Expr(); expr != nil {
			target := b.extractAssignTargetFromExpr(expr)
			if target.String() != "" {
				b.assignToTarget(target, value)
			}
		}
	}
	if suite := raw.Suite(); suite != nil {
		b.VisitSuite(suite)
	}
	return nil
}

// VisitSuite visits a suite node.
func (b *singleFileBuilder) VisitSuite(raw pythonparser.ISuiteContext) interface{} {
	if b == nil || raw == nil || b.IsStop() {
		return nil
	}

	recoverRange := b.SetRange(raw)
	defer recoverRange()

	suite, ok := raw.(*pythonparser.SuiteContext)
	if !ok || suite == nil {
		return nil
	}

	// Handle simple_stmt or stmt+
	if simpleStmt := suite.Simple_stmt(); simpleStmt != nil {
		return b.VisitSimpleStmt(simpleStmt)
	} else if stmts := suite.AllStmt(); len(stmts) > 0 {
		for _, stmt := range stmts {
			b.VisitStmt(stmt)
			if b.shouldStopStatementWalk() {
				break
			}
		}
	}

	return nil
}

func compoundStmtTopLevelFuncdef(comp pythonparser.ICompound_stmtContext) *pythonparser.FuncdefContext {
	if comp == nil {
		return nil
	}
	cof, ok := comp.(*pythonparser.Class_or_func_def_stmtContext)
	if !ok || cof == nil {
		return nil
	}
	if fd := cof.Funcdef(); fd != nil {
		if fdc, ok := fd.(*pythonparser.FuncdefContext); ok {
			return fdc
		}
	}
	return nil
}

func stmtTopLevelFuncdef(stmt pythonparser.IStmtContext) *pythonparser.FuncdefContext {
	s, ok := stmt.(*pythonparser.StmtContext)
	if !ok || s == nil {
		return nil
	}
	return compoundStmtTopLevelFuncdef(s.Compound_stmt())
}

// predeclareTopLevelFuncShells creates SSA function shells and module bindings for every
// top-level def before statement visitation, so a def that appears earlier in the file can
// call a function defined later (Python forward reference within the same module).
func (b *singleFileBuilder) predeclareTopLevelFuncShells(stmts []pythonparser.IStmtContext) {
	if b == nil || len(stmts) == 0 {
		return
	}
	m := make(map[*pythonparser.FuncdefContext]*ssa.Function)
	for _, raw := range stmts {
		fd := stmtTopLevelFuncdef(raw)
		if fd == nil {
			continue
		}
		nameCtx := fd.Name()
		if nameCtx == nil {
			continue
		}
		funcName := nameCtx.GetText()
		if funcName == "" || fd.Suite() == nil {
			continue
		}
		newFunc := b.NewFunc(funcName)
		funcVar := b.CreateVariable(funcName)
		b.AssignVariable(funcVar, newFunc)
		b.GetProgram().SetExportValue(funcName, newFunc)
		b.syncPythonVirtualModuleExport(funcName, newFunc.GetType(), newFunc)
		m[fd] = newFunc
	}
	b.topLevelFuncShells = m
}

// VisitClassOrFuncDefStmt visits a class_or_func_def_stmt node.
// This handles decorated class and function definitions.
func (b *singleFileBuilder) VisitClassOrFuncDefStmt(raw *pythonparser.Class_or_func_def_stmtContext) interface{} {
	if b == nil || raw == nil || b.IsStop() {
		return nil
	}

	recoverRange := b.SetRange(raw)
	defer recoverRange()

	// Check for function definition
	if funcdef := raw.Funcdef(); funcdef != nil {
		b.VisitFuncdef(funcdef)
		if decorators := raw.AllDecorator(); len(decorators) > 0 {
			funcdefCtx, ok := funcdef.(*pythonparser.FuncdefContext)
			if ok && funcdefCtx.Name() != nil {
				funcName := funcdefCtx.Name().GetText()
				if funcVal := b.ReadValue(funcName); funcVal != nil {
					wrapped := b.applyDecorators(decorators, funcVal)
					if wrapped != nil && wrapped != funcVal {
						funcVar := b.CreateVariable(funcName)
						b.AssignVariable(funcVar, wrapped)
						b.GetProgram().SetExportValue(funcName, wrapped)
						b.syncPythonVirtualModuleExport(funcName, wrapped.GetType(), wrapped)
					}
				}
			}
		}
		return nil
	}

	// Check for class definition
	if classdef := raw.Classdef(); classdef != nil {
		return b.VisitClassdef(classdef)
	}

	return nil
}

// VisitClassdef visits a classdef node.
func (b *singleFileBuilder) VisitClassdef(raw pythonparser.IClassdefContext) interface{} {
	if b == nil || raw == nil || b.IsStop() {
		return nil
	}

	recoverRange := b.SetRange(raw)
	defer recoverRange()

	classdef, ok := raw.(*pythonparser.ClassdefContext)
	if !ok {
		return nil
	}

	nameCtx := classdef.Name()
	if nameCtx == nil {
		return nil
	}
	className := nameCtx.GetText()

	arglist := classdef.Arglist()

	suite := classdef.Suite()
	if suite == nil {
		return nil
	}

	blueprint := b.CreateBlueprint(className, classdef)
	blueprint.SetKind(ssa.BlueprintClass)
	if b.Function != nil && b.Function.IsMain() {
		b.GetProgram().SetExportType(className, blueprint)
		b.syncPythonVirtualModuleExport(className, blueprint, blueprint.Container())
	}
	b.ensureBlueprintConstructorSlot(blueprint)

	b.handleClassInheritance(blueprint, arglist)

	b.visitClassBody(suite, blueprint)

	return nil
}

// VisitFuncdef visits a funcdef node and builds SSA representation for function definition.
// It creates a function blueprint, parses parameters, builds function body, and registers it in scope.
// Example Python code: `def foo(a, b): return a + b`
func (b *singleFileBuilder) VisitFuncdef(raw pythonparser.IFuncdefContext) interface{} {
	if b == nil || raw == nil || b.IsStop() {
		return nil
	}

	recoverRange := b.SetRange(raw)
	defer recoverRange()

	funcdef, ok := raw.(*pythonparser.FuncdefContext)
	if !ok {
		return nil
	}

	nameCtx := funcdef.Name()
	if nameCtx == nil {
		return nil
	}
	funcName := nameCtx.GetText()

	suite := funcdef.Suite()
	if suite == nil {
		return nil
	}

	var newFunc *ssa.Function
	if b.topLevelFuncShells != nil {
		if shell, ok := b.topLevelFuncShells[funcdef]; ok {
			newFunc = shell
			delete(b.topLevelFuncShells, funcdef)
		}
	}
	if newFunc == nil {
		newFunc = b.NewFunc(funcName)
	}

	b.recordSignature(newFunc, funcdef.Typedargslist())
	if b.PreHandler() {
		store := b.StoreFunctionBuilder()
		params := ssa.DetachAST(funcdef.Typedargslist())
		bodySuite := ssa.DetachAST(suite)
		newFunc.AddLazyBuilder(func() {
			switchHandler := b.SwitchFunctionBuilder(store)
			defer switchHandler()
			b.FunctionBuilder = b.PushFunction(newFunc)
			if params != nil {
				b.buildFuncParams(params)
			}
			b.VisitSuite(bodySuite)
			b.Finish()
			b.FunctionBuilder = b.PopFunction()
		}, false)
	} else {
		b.FunctionBuilder = b.PushFunction(newFunc)
		if params := funcdef.Typedargslist(); params != nil {
			b.buildFuncParams(params)
		}
		b.VisitSuite(suite)
		b.Finish()
		b.FunctionBuilder = b.PopFunction()
	}

	funcVar := b.CreateVariable(funcName)
	b.AssignVariable(funcVar, newFunc)

	b.GetProgram().SetExportValue(funcName, newFunc)
	b.syncPythonVirtualModuleExport(funcName, newFunc.GetType(), newFunc)

	return nil
}

// extractNameFromNamedParameter extracts the identifier from a named_parameter node.
// named_parameter : name (COLON test)?
func extractNameFromNamedParameter(np pythonparser.INamed_parameterContext) string {
	if np == nil {
		return ""
	}
	ctx, ok := np.(*pythonparser.Named_parameterContext)
	if !ok {
		return ""
	}
	if n := ctx.Name(); n != nil {
		return n.GetText()
	}
	return ""
}

func extractAnnotationTextFromNamedParameter(np pythonparser.INamed_parameterContext) string {
	ctx, ok := np.(*pythonparser.Named_parameterContext)
	if !ok || ctx == nil || ctx.COLON() == nil || ctx.Test() == nil {
		return ""
	}
	return strings.TrimSpace(ctx.Test().GetText())
}

func (b *singleFileBuilder) resolveAnnotationType(annotation string) ssa.Type {
	if b == nil || annotation == "" {
		return nil
	}
	annotation = strings.Trim(annotation, "\"'")
	if annotation == "" {
		return nil
	}
	if bp := b.GetBluePrint(annotation); bp != nil {
		return bp
	}
	if typ, ok := b.GetProgram().ReadImportType(annotation); ok {
		return typ
	}
	parts := strings.FieldsFunc(annotation, func(r rune) bool {
		return r == '.' || r == '/' || r == '\\'
	})
	if len(parts) > 0 {
		shortName := parts[len(parts)-1]
		if bp := b.GetBluePrint(shortName); bp != nil {
			return bp
		}
		if typ, ok := b.GetProgram().ReadImportType(shortName); ok {
			return typ
		}
	}
	return nil
}

// collectParamNames collects parameter names from a typedargslist.
// *args names are prefixed with "*", **kwargs names with "**".
func collectParamNames(paramsCtx *pythonparser.TypedargslistContext) []string {
	var names []string

	addFromDefParams := func(dp pythonparser.IDef_parametersContext) {
		ctx, ok := dp.(*pythonparser.Def_parametersContext)
		if !ok {
			return
		}
		for _, defParam := range ctx.AllDef_parameter() {
			dp2, ok := defParam.(*pythonparser.Def_parameterContext)
			if !ok {
				continue
			}
			if np := dp2.Named_parameter(); np != nil { // bare STAR separator has no name
				if name := extractNameFromNamedParameter(np); name != "" {
					names = append(names, name)
				}
			}
		}
	}

	for _, dp := range paramsCtx.AllDef_parameters() {
		addFromDefParams(dp)
	}

	if argsCtx := paramsCtx.Args(); argsCtx != nil {
		if ac, ok := argsCtx.(*pythonparser.ArgsContext); ok {
			if name := extractNameFromNamedParameter(ac.Named_parameter()); name != "" {
				names = append(names, "*"+name)
			}
		}
	}

	if kwargsCtx := paramsCtx.Kwargs(); kwargsCtx != nil {
		if kc, ok := kwargsCtx.(*pythonparser.KwargsContext); ok {
			if name := extractNameFromNamedParameter(kc.Named_parameter()); name != "" {
				names = append(names, "**"+name)
			}
		}
	}

	return names
}

// registerParam strips the leading "*"/"**" prefix and registers the name as an SSA parameter.
func (b *singleFileBuilder) registerParam(name string, typ ...ssa.Type) {
	clean := strings.TrimLeft(name, "*")
	if clean != "" {
		param := b.NewParam(clean)
		if param != nil {
			switch {
			case len(typ) > 0 && typ[0] != nil:
				param.SetType(typ[0])
			case param.GetType() == nil:
				param.SetType(ssa.CreateAnyType())
			}
			for _, p := range b.signatures[b.Function] {
				if p.name != clean {
					continue
				}
				if p.defaultValue != nil {
					param.SetDefault(p.defaultValue)
				}
				if p.star || p.doubleStar {
					pack := b.BuildFreeValue(packedName(clean))
					pack.SetDefault(param)
					b.AssignVariable(b.CreateLocalVariable(clean), pack)
				}
				break
			}
		}

	}
}

func (b *singleFileBuilder) registerNamedParameter(np pythonparser.INamed_parameterContext, prefix string) {
	name := extractNameFromNamedParameter(np)
	if name == "" {
		return
	}
	b.registerParam(prefix+name, b.resolveAnnotationType(extractAnnotationTextFromNamedParameter(np)))
}

// buildFuncParams builds function parameters from typedargslist.
// Handles: positional params, params with defaults, *args, **kwargs, type annotations.
func (b *singleFileBuilder) buildFuncParams(params pythonparser.ITypedargslistContext) {
	if params == nil {
		return
	}
	paramsCtx, ok := params.(*pythonparser.TypedargslistContext)
	if !ok {
		return
	}
	b.buildFuncParamsFromIndex(paramsCtx, 0)
}

func (b *singleFileBuilder) buildFuncParamsFromIndex(paramsCtx *pythonparser.TypedargslistContext, start int) {
	if paramsCtx == nil {
		return
	}
	index := 0
	addFromDefParams := func(dp pythonparser.IDef_parametersContext) {
		ctx, ok := dp.(*pythonparser.Def_parametersContext)
		if !ok {
			return
		}
		for _, defParam := range ctx.AllDef_parameter() {
			dp2, ok := defParam.(*pythonparser.Def_parameterContext)
			if !ok {
				continue
			}
			if np := dp2.Named_parameter(); np != nil {
				if index >= start {
					b.registerNamedParameter(np, "")
				}
				index++
			}
		}
	}

	for _, dp := range paramsCtx.AllDef_parameters() {
		addFromDefParams(dp)
	}

	if argsCtx := paramsCtx.Args(); argsCtx != nil {
		if ac, ok := argsCtx.(*pythonparser.ArgsContext); ok {
			if np := ac.Named_parameter(); np != nil {
				if index >= start {
					b.registerNamedParameter(np, "*")
				}
				index++
			}
		}
	}

	if kwargsCtx := paramsCtx.Kwargs(); kwargsCtx != nil {
		if kc, ok := kwargsCtx.(*pythonparser.KwargsContext); ok {
			if np := kc.Named_parameter(); np != nil {
				if index >= start {
					b.registerNamedParameter(np, "**")
				}
			}
		}
	}
}

// buildFuncParamsSkipFirst builds function parameters, skipping the first one (self/cls).
// Used for class methods where the first parameter is implicitly handled.
func (b *singleFileBuilder) buildFuncParamsSkipFirst(params pythonparser.ITypedargslistContext) {
	if params == nil {
		return
	}
	paramsCtx, ok := params.(*pythonparser.TypedargslistContext)
	if !ok {
		return
	}
	b.buildFuncParamsFromIndex(paramsCtx, 1)
}
