package ssaapi

import (
	"cmp"
	"context"
	"reflect"
	"slices"
	"strings"

	"github.com/samber/lo"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

const objectAnalyzeLevel = 50

// memoryAliasTopDefs follows relational memory facts for a value. A load site is
// an Undefined SSA value, so its dataflow must start from the recorded address
// rather than from the load site itself.
func (i *Value) memoryAliasTopDefs(actx *AnalyzeContext, opt ...OperationOption) Values {
	if i == nil || actx == nil || actx.config == nil || !actx.config.memoryAlias {
		return nil
	}
	raw := i.getValue()
	if utils.IsNil(raw) {
		return nil
	}
	prog := raw.GetProgram()
	if prog == nil {
		return nil
	}
	var extra Values
	aliasIDs := []int64{raw.GetId()}
	for _, op := range prog.MemFacts().OpsBySite(raw.GetId()) {
		if op != nil && op.OpKind == int64(ssadb.MemOpLoad) && op.TargetID > 0 {
			aliasIDs = []int64{op.TargetID}
			break
		}
	}
	seen := make(map[int64]struct{}, len(aliasIDs)*2)
	addAlias := func(id int64) {
		if id <= 0 {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		resolved, ok := actx.getResolvedValue(raw, id)
		if !ok || utils.IsNil(resolved) {
			return
		}
		if aliasValue := i.NewValue(resolved); aliasValue != nil {
			extra = append(extra, aliasValue.getTopDefs(actx, opt...)...)
		}
	}
	addWithStores := func(id int64) {
		addAlias(id)
		for _, stored := range ssa.MemIndirectStoreSources(prog, id) {
			addAlias(stored)
		}
	}
	for _, aliasID := range aliasIDs {
		addWithStores(aliasID)
		for _, sibling := range ssa.MemAliasSiblings(prog, aliasID) {
			addWithStores(sibling)
		}
	}
	return extra
}

// GetTopDefs desc all of 'Defs' is not used by any other value
func (i *Value) GetTopDefs(opt ...OperationOption) (ret Values) {
	var actx *AnalyzeContext
	defer func() {
		if r := recover(); r != nil {
			if r == errRecursiveDepth {
				actx.interrupted(DataflowVisitLimit)
				log.Warnf("Value GetTopDefs recursive call too deep, stop it: %s", i.String())
				ret = nil
				return
			}
			if r == context.Canceled || r == context.DeadlineExceeded {
				actx.interrupted(DataflowCancelled)
				log.Warnf("Value GetTopDefs context canceled, stop it: %s", i.String())
				ret = nil
				return
			}
			actx.interrupted(DataflowFailure)
			log.Errorf("Value GetTopDefs panic: %v", r)
			utils.PrintCurrentGoroutineRuntimeStack()
			ret = nil
		}
	}()
	actx = NewAnalyzeContext(opt...)
	actx.Self = i
	actx.direct = TopDefAnalysis
	if actx.widen != nil {
		defer func() { lastWidenTrace.Store(actx.widen) }()
	}
	// Both endpoints of a bounded flow query must be reachable.
	if actx.HasUntilNode() && i != nil && i.IsCall() && actx.excludedByGuard(i.getValue()) {
		return nil
	}
	ret = i.getTopDefs(actx, opt...)
	if actx.HasUntilNode() {
		ret = actx.untilMatch
	}
	ret = MergeValues(ret)
	if ret.Count() > dataflowValueLimit {
		log.Warnf("Value TopDef too many: %d: %s", ret.Count(), i.StringForDataflowWarn())
		if report := actx.widenReport(); report != "" {
			log.Warnf("Value TopDef widening: %s", report)
		}
	}
	return
}

func (v Values) GetTopDefs(opts ...OperationOption) Values {
	ret := make(Values, 0)
	for _, sub := range v {
		ret = append(ret, sub.GetTopDefs(opts...)...)
	}
	return MergeValues(ret)
}

func phiHasLiteralInputs(phi *ssa.Phi) bool {
	for _, id := range phi.Edge {
		value, ok := phi.GetValueById(id)
		if !ok || !ssa.IsConstInst(value) {
			return false
		}
	}
	return len(phi.Edge) > 0
}

func (a *AnalyzeContext) selectedPhiInput(phi *ssa.Phi) ssa.Value {
	return a.phiInputFrom(phi, a.getLastRecursiveNode())
}
func (a *AnalyzeContext) phiInputFrom(phi *ssa.Phi, prev *Value) ssa.Value {
	if phi.SelectBranch <= 0 {
		if len(phi.Edge) == 2 && a.HasUntilNode() && phi.GetName() == ssa.MapDefaultPhi {
			if entry := a.getLastCauseCall(a.direct); entry != nil {
				call, _ := ssa.ToCall(entry.getValue())
				return ssa.MapDefaultInput(phi, call)
			}
		}
		return a.loopEntryInput(phi, prev)
	}
	if len(phi.Edge) < 2 || phi.IsMember() {
		return nil
	}
	// A merge of identical inputs is independent of its predicate. Re-entering
	// both arms here doubles work at every join, even for a one-value search.
	if len(phi.Edge) == 2 && a.HasUntilNode() && phi.Edge[0] == phi.Edge[1] && phi.Edge[0] != phi.GetId() && !phi.Masked() {
		if v, ok := a.getResolvedValue(phi, phi.Edge[0]); ok {
			return v
		}
	}
	branchInst, _ := phi.GetInstructionById(phi.SelectBranch)
	branch, ok := ssa.ToIfInstruction(branchInst)
	if !ok {
		if a.HasUntilNode() {
			return a.switchInput(phi, branchInst)
		}
		return nil
	}
	if len(phi.Edge) != 2 {
		return nil
	}
	// Some frontends preserve both sides of a constant branch in the CFG.
	// For a source search, follow only the feasible input of a two-way join.
	// A named predicate can restrict another use only when both adjacent
	// conditionals read the same stable parameter.
	if a.config.UntilNode != nil {
		if a.direct == TopDefAnalysis {
			if selected := a.adjacentBranchInput(phi, prev); selected != nil {
				return selected
			}
		}
		if truth, known := a.staticBranch(branch); known {
			return a.phiInputForTruth(phi, truth)
		}
	}
	return a.javaCallPhiInput(phi, branch)
}

func (a *AnalyzeContext) javaCallPhiInput(phi *ssa.Phi, branch *ssa.If) ssa.Value {
	entry := a.getLastCauseCall(TopDefAnalysis)
	if entry == nil || entry.ParentProgram == nil || entry.ParentProgram.GetLanguage() != ssaconfig.JAVA {
		return nil
	}
	call, ok := ssa.ToCall(entry.getValue())
	if !ok {
		return nil
	}
	callee, ok := a.getResolvedValue(call, call.Method)
	if !ok {
		return nil
	}
	if _, isFunc := ssa.ToFunction(callee); !isFunc {
		callee = callee.GetReference()
	}
	function := phi.GetFunc()
	if function == nil || utils.IsNil(callee) || callee.GetId() != function.GetId() {
		return nil
	}
	operand := func(id int64, integralCompare bool) (*ssa.ConstInst, bool) {
		value, ok := a.getResolvedValue(phi, id)
		if !ok {
			return nil, false
		}
		param, isParam := ssa.ToParameter(value)
		if isParam && !param.IsFreeValue {
			if integralCompare && !javaPrimitiveIntegralParameter(param) {
				return nil, false
			}
			index := param.FormalParameterIndex
			if index < 0 || index >= len(call.Args) || index == function.VariadicParameterIndex() {
				return nil, false
			}
			value, _ = a.getResolvedValue(call, call.Args[index])
		}
		constant, _ := ssa.ReachingConstant(value)
		return constant, isParam
	}
	condition, _ := operand(branch.Cond, false)
	if condition == nil {
		raw, _ := a.getResolvedValue(phi, branch.Cond)
		if negate, ok := ssa.ToUnOp(raw); ok && negate.Op == ssa.OpNot {
			if value, _ := operand(negate.X, false); value != nil && value.IsBoolean() {
				condition = ssa.NewConst(!value.Boolean())
			}
		}
		if compare, ok := ssa.ToBinOp(raw); ok && ssa.IsCompareOpcode(compare.Op) {
			left, leftParam := operand(compare.X, true)
			right, rightParam := operand(compare.Y, true)
			if left != nil && right != nil && left.IsInteger() && right.IsInteger() {
				if leftParam || rightParam || reflect.TypeOf(left.GetRawValue()) == reflect.TypeOf(right.GetRawValue()) {
					condition = ssa.CalcConstBinary(left, right, compare.Op)
				}
			}
		}
	}
	if condition == nil {
		return nil
	}
	truth, ok := condition.GetRawValue().(bool)
	if !ok {
		return nil
	}
	return a.phiInputForTruth(phi, truth)
}

func (a *AnalyzeContext) phiInputForTruth(phi *ssa.Phi, truth bool) ssa.Value {
	index := 1
	if truth {
		index = 0
	}
	selected, _ := a.getResolvedValue(phi, phi.Edge[index])
	return selected
}

func javaPrimitiveIntegralParameter(param *ssa.Parameter) bool {
	typ := param.GetType()
	if typ == nil {
		return false
	}
	// Java's frontend records the declared spelling as a full type name.
	// A numeric SSA kind alone cannot distinguish primitives from wrappers.
	names := typ.GetFullTypeNames()
	if len(names) != 1 {
		return false
	}
	switch names[0] {
	case "byte", "short", "char", "int", "long":
		return true
	default:
		return false
	}
}

func (i *Value) visitedDefs(actx *AnalyzeContext, opt ...OperationOption) (result Values) {
	var vals Values
	if i.getValue() == nil {
		return vals
	}
	for _, def := range i.getValue().GetValues() {
		if utils.IsNil(def) {
			continue
		}
		if ret := i.NewValue(def).getTopDefs(actx, opt...); len(ret) > 0 {
			vals = append(vals, ret...)
		}
	}
	if len(vals) == 0 {
		vals = append(vals, i)
	}

	if maskable, ok := i.getValue().(ssa.Maskable); ok {
		if len(maskable.GetMask()) == 0 {
			return vals
		}
		// 拿到上次递归的节点
		last := actx.getLastRecursiveNode()
		var shadow *Value
		// 新建个ssa.Value和i一样的ssaapi.Value,
		// 用以作为下个topdef的effecton的边
		// 而不影响i作为结果result有多出来的边
		if last != nil {
			shadow = last.NewValue(i.getValue())
		} else {
			shadow = i.NewValue(i.getValue())
		}
		for _, def := range maskable.GetMask() {
			if utils.IsNil(def) || actx.HasUntilNode() && deferredMask(i, def) || closureMaskUninvoked(i, def) {
				continue
			}
			if ret := shadow.NewValue(def).getTopDefs(actx, opt...); len(ret) > 0 {
				vals = append(vals, ret...)
			}
		}
		// shadow is a pure factory shell used only as a ParentProgram carrier for
		// the mask defs; it is never appended to vals/edges/results itself, so it
		// is unreachable after this loop. Release it.
		releaseValue(shadow)
	}
	return vals
}

// memberWriteFanoutLimit bounds how many sibling writers one member read may
// follow. A field with more writers than this has no single useful definition,
// and following all of them only adds cost without adding certainty.
const memberWriteFanoutLimit = 32

// isPackageLevelObject reports whether the object lives in the program-wide
// scope rather than inside one function body. Only such an object is shared
// between functions; a function-local instance is reached through its own call
// path and must not pick up writes from unrelated functions.
func isPackageLevelObject(obj ssa.Value) bool {
	if utils.IsNil(obj) {
		return false
	}
	if prog := obj.GetProgram(); prog != nil {
		if global := prog.GlobalVariablesBlueprint; global != nil {
			if container := global.Container(); !utils.IsNil(container) && container.GetId() == obj.GetId() {
				return true
			}
		}
	}
	// A class blueprint holds the method table, not shared mutable state. Its
	// members are overload definitions, so widening a read to "every writer"
	// would report every overload as a possible definition of one call site.
	if typ := obj.GetType(); !utils.IsNil(typ) {
		if _, ok := ssa.ToClassBluePrintType(typ); ok {
			return false
		}
	}
	// A function is created in the package entry function too, but it is a
	// definition site, not shared mutable state.
	if _, ok := ssa.ToFunction(obj); ok {
		return false
	}
	// Package-level declarations are emitted into the package entry function,
	// so an object created there belongs to every function of the package.
	fn := obj.GetFunc()
	return fn != nil && fn.IsMain()
}

// isDeclarationDefaultMember reports whether a member was materialised by the
// package initializer when the field was declared. Such a member is a const
// with no source range: it does not come from an assignment in the source. An
// explicit write, even of a const value, keeps the range of its expression and
// counts as a real definition.
func isDeclarationDefaultMember(member ssa.Value) bool {
	if utils.IsNil(member) || !ssa.IsConstInst(member) {
		return false
	}
	return member.GetRange() == nil
}

// crossFunctionMemberTopDefs reports the writers of the same field when the
// read reads a package-level object, plus whether the read value is itself the
// field's declaration default.
//
// A field read is bound to the member that already existed when its function
// was compiled, so a write emitted by a function compiled later is not part of
// the read's own chain. Without this step the answer depends on compile order:
// a read compiled first resolves to the struct zero value or to an older write,
// while the same read compiled last resolves to the newest one.
//
// Only a package-level object is widened. Its field is genuinely shared, so a
// writer in another function is a possible definition. The widening is a
// best-effort over-approximation: the bound member carries no identity of the
// function that reads it, so a write that follows the read inside the reading
// function is reported too. Keeping it is the price of an answer that does not
// depend on compile order; dropping it would require the read to keep its own
// function, which the IR does not record.
func crossFunctionMemberTopDefs(i *Value, actx *AnalyzeContext, opt ...OperationOption) (writers Values, readIsDefault bool) {
	raw := i.getValue()
	if utils.IsNil(raw) || !raw.IsMember() {
		return nil, false
	}
	obj := raw.GetObject()
	key := raw.GetKey()
	if utils.IsNil(obj) || utils.IsNil(key) {
		return nil, false
	}
	if !isPackageLevelObject(obj) {
		return nil, false
	}
	if !actx.beginMemberWiden(i) {
		return nil, false
	}
	members := actx.memberWrites(obj, key)
	if len(members) <= 1 {
		// The field has a single writer, which is this value itself; there is
		// nothing outside its own chain to follow.
		return nil, false
	}
	if len(members) > memberWriteFanoutLimit {
		actx.interrupted(DataflowFanoutLimit)
		log.Debugf("member %q has %d writers, skip cross-function widening", ssa.GetKeyString(key), len(members))
		return nil, false
	}
	// The oldest member of a package-level field may be the value the package
	// initializer materialises when the field is declared. It stands for "not
	// written yet", so it is not a definition once a real writer exists. The
	// initializer value has no source range; a const written by an assignment
	// keeps the range of that expression and stays a real definition.
	defaultMember := members[len(members)-1]
	readIsDefault = !utils.IsNil(defaultMember) && defaultMember.GetId() == raw.GetId() && isDeclarationDefaultMember(defaultMember)
	ownFunction := raw.GetFunc()
	newestPerFunction := make(map[int64]struct{}, 4)
	for _, member := range members {
		if utils.IsNil(member) {
			continue
		}
		if member.GetId() == raw.GetId() {
			continue
		}
		if isDeclarationDefaultMember(member) {
			continue
		}
		// A write inside the reading function either already sits in the read's
		// own chain or happens after the read. Neither is a definition of this
		// read, and following it makes the answer depend on the read's position.
		if memberFunction := member.GetFunc(); memberFunction != nil {
			if consumer := actx.nodeStack.PeekN(1); consumer != nil && consumer.IsTypeCast() && consumer.getValue().GetFunc() == memberFunction && consumer.GetId() < member.GetId() && i.ParentProgram != nil && i.ParentProgram.GetLanguage() == ssaconfig.GO {
				continue
			}

			if ownFunction != nil && memberFunction.GetId() == ownFunction.GetId() {
				continue
			}
			// Members are latest-first: for one writer function only its newest
			// write can reach the read. An earlier one is overwritten.
			if _, ok := newestPerFunction[memberFunction.GetId()]; ok {
				continue
			}
			newestPerFunction[memberFunction.GetId()] = struct{}{}
		}
		if traced := i.NewValue(member); traced != nil {
			writers = append(writers, traced.getTopDefs(actx, opt...)...)
		}
	}
	return writers, readIsDefault
}

// Keep an unresolved method on a symbolic receiver. An imported package
// already supplies the origin for an ordinary external call.
func (i *Value) unresolvedGoCallee(inst *ssa.Undefined, actx *AnalyzeContext) bool {
	if actx.HasUntilNode() || inst.Kind != ssa.UndefinedMemberInValid || inst.GetReference() != nil ||
		i.ParentProgram == nil || i.ParentProgram.GetLanguage() != ssaconfig.GO {
		return false
	}
	parent := actx.nodeStack.PeekN(1)
	if parent == nil {
		return false
	}
	call, ok := ssa.ToCall(parent.getValue())
	if !ok || call.Method != inst.GetId() {
		return false
	}
	obj := inst.GetObject()
	if utils.IsNil(obj) {
		return false
	}
	if obj.GetOpcode() != ssa.SSAOpcodeExternLib {
		return obj.GetOpcode() == ssa.SSAOpcodeParameterMember
	}
	// In a chained call the factory also identifies the receiver of the
	// next method. Preserve that boundary for paths through the receiver.
	consumer := actx.nodeStack.PeekN(2)
	if consumer == nil {
		return false
	}
	method := consumer.getValue()
	if next, ok := ssa.ToCall(method); ok {
		method, _ = next.GetValueById(next.Method)
	}
	return !utils.IsNil(method) && method.IsMember() && ssa.SameValue(method.GetObject(), call)
}

// A mutable Go field is represented by a package input, not by a write
// to the declaration's Make. With no invocation to bind that input, an
// open-ended query still needs the package's writers. Resolve the exact
// qualified slot through the variable index, which also survives reload.
func (i *Value) unboundPackageWriters(actx *AnalyzeContext, slot string, opt ...OperationOption) Values {
	if actx.HasUntilNode() || actx.getLastCauseCall(TopDefAnalysis) != nil || actx.activePackageField == slot {
		return nil
	}
	_, path, ok := strings.Cut(slot, "::")
	if !ok || !strings.Contains(path, ".") {
		return nil
	}
	raw := i.getValue()
	fn := raw.GetFunc()
	if fn == nil || fn.PackageInputs[slot] <= 0 || !actx.beginMemberWiden(i) {
		return nil
	}
	previous := actx.activePackageField
	actx.activePackageField = slot
	defer func() { actx.activePackageField = previous }()
	refs := ssa.MatchInstructionsByVariable(actx.getContext(), raw.GetProgram(), ssadb.ExactCompare, ssadb.NameMatch, slot)
	// Keep the latest version in each writing function. The variable
	// index has different iteration orders in memory and in SQLite.
	byFunc := make(map[int64]ssa.Value)
	for _, ref := range refs {
		v, ok := ssa.ToValue(ref)
		if !ok || v.GetId() == raw.GetId() {
			continue
		}
		if p, ok := ssa.ToParameter(v); ok && p.IsPackageInput() {
			continue
		}
		w := v.GetFunc()
		if w == nil || w.PackageInputs[slot] <= 0 || w.GetId() == fn.GetId() && raw.GetId() != fn.PackageInputs[slot] {
			continue
		}
		if prev := byFunc[w.GetId()]; prev == nil || prev.GetId() < v.GetId() {
			byFunc[w.GetId()] = v
		}
		if len(byFunc) > memberWriteFanoutLimit {
			actx.interrupted(DataflowFanoutLimit)
			return nil
		}
	}
	var out Values
	for _, id := range utils.GetSortedMapKeys(byFunc) {
		if v := i.NewValue(byFunc[id]); v != nil {
			out = append(out, v.getTopDefs(actx, opt...)...)
		}
	}
	return out
}

func (i *Value) getTopDefs(actx *AnalyzeContext, opt ...OperationOption) (result Values) {

	if i == nil {
		return nil
	}
	if actx == nil {
		actx = NewAnalyzeContext(opt...)
	}

	if actx.foundAllSymbols() {
		return nil
	}
	actx.depth--
	defer func() {
		actx.depth++
	}()
	for {
		if actx.tracedFormal(i) {
			return Values{i}
		}
		actx.traceNodeVisit()

		// if not shadow value return i self
		i = actx.CovertShadowValue(i)

		if !actx.structAllowValue(i) {
			return Values{}
		}

		var shouldExit bool
		var recoverStack func()
		shouldExit, recoverStack = actx.check(i)
		defer recoverStack()
		defer func() {
			actx.SavePath(result)
		}()

		if shouldExit {
			return Values{i}
		}
		var err error
		err = actx.hook(i)
		if err != nil {
			return Values{i}
		}

		if actx.isUntilNode(i) {
			return Values{i}
		}

		if call, ok := i.getValue().(*ssa.Call); ok && actx.HasUntilNode() {
			if inputs, found := actx.recursiveReadSet(i, call); found {
				var values Values
				for _, leaf := range inputs {
					if actx.foundAllSymbols() || actx.reachedDepthLimited {
						break
					}
					if _, returned := ssa.ToReturn(leaf.at); returned {
						values = append(values, i.NewValue(leaf.value).getTopDefs(actx, opt...)...)
					}
				}
				return values
			}
			if inputs, known := actx.selfReturnInputs(call); known {
				var values Values
				for _, arg := range inputs {
					if actx.foundAllSymbols() || actx.reachedDepthLimited {
						break
					}
					values = append(values, i.NewValue(arg).getTopDefs(actx, opt...)...)
				}
				return values
			}
		}
		if next, values, ok := actx.linearCall(i, opt...); ok {
			if next == nil {
				return values
			}
			i = next
			continue
		}
		if next := actx.scalarDefStep(i, opt...); next != nil {
			i = next
			continue
		}
		if provider, next := actx.callbackInput(i); next != nil {
			actx.pushNode(provider)
			defer actx.popNode()
			i = next
			continue
		}
		if actx.foundAllSymbols() || actx.reachedDepthLimited {
			return Values{i}
		}
		next := actx.linearPhiDef(i, opt...)
		if next == nil {
			if actx.walkScalarRegion(i, opt...) {
				return Values{i}
			}
			break
		}
		i = next
	}
	checkObject := func() Values {
		var ret Values
		obj, key, member := actx.getCurrentObject()
		if obj != nil && i.IsObject() && i.GetId() != obj.GetId() {
			members := i.GetMember(key)
			if len(members) == 0 && actx.HasUntilNode() && i.IsMake() && i.GetTypeKind() == ssa.PointerKind && key != nil && key.GetConst() != nil {
				if field, ok := stableProjection(i.getValue(), []ssa.Value{key.getValue()}, i.GetId()); ok {
					members = append(members, i.NewValue(field))
				}
			}
			if len(members) == 0 {
				if raw, ok := key.GetConstValue().(string); ok && strings.HasPrefix(raw, "$") {
					normalizedKey := i.NewValue(ssa.NewConst(strings.TrimPrefix(raw, "$")))
					members = i.GetMember(normalizedKey)
					// normalizedKey is a pure factory shell used only as a lookup
					// key; GetMember never retains it. Release it now that it is
					// unreachable.
					releaseValue(normalizedKey)
				}
			}
			for i, m := range members {
				if i == 0 {
					actx.popObject()
				}
				if m != nil && !ValueCompare(m, member) {
					ret = append(ret, m.getTopDefs(actx, opt...)...)
				}
			}
		}
		return ret
	}
	vals := checkObject()
	if vals != nil {
		return vals
	}
	getMemberCall := func(apiValue *Value, value ssa.Value, actx *AnalyzeContext) Values {
		if utils.IsNil(value) {
			return nil
		}
		if value.HasValues() {
			return i.visitedDefs(actx, opt...)
		}
		if actx._objectStack.Len() >= objectAnalyzeLevel && value.IsMember() {
			actx.interrupted(DataflowDepthLimit)
		}
		if actx._objectStack.Len() < objectAnalyzeLevel {
			if value.IsMember() {
				obj := i.NewValue(value.GetObject())
				key := i.NewValue(value.GetKey())
				if utils.IsNil(obj) || utils.IsNil(key) {
					return nil
				}
				if err := actx.pushObject(obj, key, i); err != nil {
					return i.visitedDefs(actx, opt...)
				}

				defer actx.finishMemberRead(actx.CurrentObjectStack())
				results := obj.getTopDefs(actx, opt...)
				isStaticPropertyCarrier := false
				if raw, ok := key.GetConstValue().(string); ok && strings.HasPrefix(raw, "$") {
					isStaticPropertyCarrier = true
				}
				if isStaticPropertyCarrier && len(results) > 1 {
					results = lo.Filter(results, func(item *Value, _ int) bool {
						return !ValueCompare(item, obj)
					})
				}
				if len(results) == 0 && !ValueCompare(i, actx.Self) {
					results = append(results, i)
				}
				return results
			}
		}
		return i.visitedDefs(actx, opt...)
	}
	// A member read adds the writers that live in other functions. A const is
	// handled in its own case below: it has no producer, so its writers replace
	// its value instead of being added to it.
	if _, isConst := ssa.ToConstInst(i.getValue()); !isConst {
		if extra, _ := crossFunctionMemberTopDefs(i, actx, opt...); len(extra) > 0 {
			defer func() {
				result = append(result, extra...)
			}()
		}
	}
	switch inst := i.getValue().(type) {
	case *ssa.Undefined:
		if inst.Kind == ssa.UndefinedValueReturn {
			return Values{}
		}
		if actx.HasUntilNode() && inst.IsMember() && i.ParentProgram != nil && i.ParentProgram.GetLanguage() == ssaconfig.JAVA {
			// An unresolved index can read from the result of a call. A query
			// that stops at the whole result does not need another field frame.
			if owner, ok := ssa.ToCall(inst.GetObject()); ok {
				if key, ok := ssa.ToConstInst(inst.GetKey()); ok && key.IsInteger() {
					obj := i.NewValue(owner)
					if actx.config.UntilNode(obj) {
						return obj.getTopDefs(actx, opt...)
					}
				}
			}
		}
		result := getMemberCall(i, inst, actx)
		if i.unresolvedGoCallee(inst, actx) {
			result = append(result, i)
		}
		// Multiple incoming paths can share one symbolic field read.
		// Keep that common boundary as well as the external object, but
		// still traverse the object on each path: filters may discard the
		// first path. A pending projection must never leak into a sibling.
		if !actx.HasUntilNode() && inst.Kind == ssa.UndefinedMemberValid && inst.IsMember() && len(result) > 0 {
			if _, external := ssa.ToUndefined(inst.GetObject()); external {
				if frame, ok := actx.getCurrentIntraProcess(); ok {
					key := resolvedInstKey{inst.GetProgram(), inst.GetId()}
					if frame.resolvedReads == nil {
						frame.resolvedReads = make(map[resolvedInstKey]struct{})
					}
					if _, seen := frame.resolvedReads[key]; seen {
						result = append(result, i)
					}
					frame.resolvedReads[key] = struct{}{}
				}
			}
		}
		if extra := i.memoryAliasTopDefs(actx, opt...); len(extra) > 0 {
			result = append(result, extra...)
		}
		return result
	case *ssa.ConstInst:
		// A struct zero value is a const member. A later write in another
		// function does not rewrite that const, so a package-level field read
		// compiled first would otherwise stop at "".
		later, readIsDefault := crossFunctionMemberTopDefs(i, actx, opt...)
		if !actx.HasUntilNode() && i.ParentProgram != nil && i.ParentProgram.GetLanguage() == ssaconfig.GO {
			if variable := inst.GetLastVariable(); variable != nil {
				later = append(later, i.unboundPackageWriters(actx, variable.GetName(), opt...)...)
			}
		}
		var result Values
		if len(later) == 0 {
			result = i.visitedDefs(actx, opt...)
		} else if readIsDefault {
			// The declaration-time value stands for "not written yet", so the real
			// writers replace it. A const that a function actually assigned is a
			// write of its own and stays in the set.
			result = later
		} else {
			result = append(i.visitedDefs(actx, opt...), later...)
		}
		if extra := i.memoryAliasTopDefs(actx, opt...); len(extra) > 0 {
			result = append(result, extra...)
		}
		return result
	case *ssa.Phi:
		if selected := actx.selectedPhiInput(inst); selected != nil {
			return i.NewValue(selected).getTopDefs(actx, opt...)
		}
		result := getMemberCall(i, inst, actx)
		literalInputs := actx.config.UntilNode != nil && phiHasLiteralInputs(inst)
		for _, cond := range inst.GetControlFlowConditions() {
			if utils.IsNil(cond) {
				continue
			}
			// A source search through literal alternatives follows their data
			// inputs. Unfiltered definition queries also expose control inputs.
			if literalInputs && (!ssa.IsConstInst(cond) || cond.IsMember()) {
				continue
			}
			ret := i.NewValue(cond).getTopDefs(actx, opt...)
			result = append(result, ret...)
		}
		return result
	case *ssa.Call:
		calleeId := inst.Method
		if calleeId <= 0 {
			return Values{i} // return self
		}
		calleeInst, ok := actx.getResolvedValue(inst, calleeId)
		if !ok {
			return Values{i} // return self
		}

		if inst.Binding[ssa.ProjectedReceiverBinding] > 0 && actx.HasUntilNode() && actx.CurrentObjectStack() == nil && i.IsObject() {
			var fields Values
			for _, pair := range sortedMemberPairs(ssa.GetLastWinsMemberPairs(inst)) {
				if pair.Member == nil || pair.Member.GetId() == inst.GetId() {
					continue
				}
				value := i.NewValue(pair.Member)
				if value == nil || callableMemberValue(value) {
					continue
				}
				fields = append(fields, value.getTopDefs(actx, opt...)...)
			}
			if len(fields) > 0 {
				return fields
			}
		}
		if id := inst.Binding[ssa.ModeledResultBinding]; id > 0 && id != inst.GetId() {
			if value, ok := actx.getResolvedValue(inst, id); ok && value != nil {
				if modeled := i.NewValue(value); modeled != nil {
					return modeled.getTopDefs(actx, opt...)
				}
			}
		}
		fun := actx.resolveCallable(inst, calleeInst)
		switch {
		case fun != nil && !fun.IsExtern():
			callee := i.NewValue(fun)
			callee.SetContextValue(ANALYZE_RUNTIME_CTX_TOPDEF_CALL_ENTRY, i)
			if objectContext := actx.CurrentObjectStack(); objectContext != nil && ValueCompare(objectContext.object, i) {
				callee.SetContextValue(ANALYZE_RUNTIME_CTX_TOPDEF_CALL_ENTRY_TRACE_INDEX, objectContext.key)
			} else if i.runtimeCtx != nil {
				if key, ok := i.GetContextValue(ANALYZE_RUNTIME_CTX_TOPDEF_CALL_ENTRY_TRACE_INDEX); ok {
					callee.SetContextValue(ANALYZE_RUNTIME_CTX_TOPDEF_CALL_ENTRY_TRACE_INDEX, key)
				}
			}
			return callee.getTopDefs(actx, opt...)
		default:
			callee := i.NewValue(calleeInst)
			nodes := Values{callee}
			for _, val := range inst.Args {
				val, ok := actx.getResolvedValue(inst, val)
				if ok && val != nil {
					arg := i.NewValue(val)
					if arg != nil {
						nodes = append(nodes, arg)
					}
				}
			}
			for _, value := range inst.Binding {
				value, ok := actx.getResolvedValue(inst, value)
				if ok && value != nil {
					arg := i.NewValue(value)
					if arg != nil {
						nodes = append(nodes, arg)
					}
				}
			}
			var results Values
			for _, subNode := range nodes {
				if subNode == nil {
					continue
				}
				vals := subNode.getTopDefs(actx, opt...)
				results = append(results, vals...)
			}
			return results
		}
	case *ssa.Function:
		var vals Values
		// handle return
		returnIndex, traceIndexedReturn := i.GetContextValue(ANALYZE_RUNTIME_CTX_TOPDEF_CALL_ENTRY_TRACE_INDEX)
		if traceIndexedReturn && returnIndex.GetConst() != nil {
			selected := i.indexedReturns(actx, inst, returnIndex)
			return lo.FlatMap(selected, func(item *Value, index int) []*Value {
				if item == nil {
					return nil
				}
				return item.getTopDefs(actx, opt...)
			})
		}

		handlerReturn := func(value *Value) {
			fun, ok := ssa.ToFunction(value.getValue())
			if !ok {
				return
			}
			for _, retId := range fun.Return {
				retInst, ok := actx.getResolvedValue(fun, retId)
				if !ok || actx.excludedByGuard(retInst) {
					continue
				}
				for _, subVal := range retInst.GetValues() {
					if utils.IsNil(subVal) {
						continue
					}
					if ret := value.NewValue(subVal).getTopDefs(actx, opt...); len(ret) > 0 {
						vals = append(vals, ret...)
					}
				}
			}
		}

		handlerReturn(i)
		if len(vals) == 0 {
			vals = append(vals, i)
		}
		callEntry, hasCall := i.GetContextValue(ANALYZE_RUNTIME_CTX_TOPDEF_CALL_ENTRY)
		if hasCall {
			if call, ok := ssa.ToCall(callEntry.getValue()); ok && call.IsNonVirtual {
				return vals
			}
		}
		implementations := virtualImplementations(inst)
		for _, child := range implementations {
			childValue := i.NewValue(child)
			if hasCall {
				// Dispatch selects another implementation of this invocation.
				// Its formal parameters still belong to the same call frame.
				func() {
					previous := actx.popNode()
					actx.pushNode(childValue)
					defer func() {
						actx.popNode()
						actx.pushNode(previous)
					}()
					handlerReturn(childValue)
				}()
			} else {
				handlerReturn(childValue)
			}
		}
		return vals
	case *ssa.ParameterMember:
		getParameter := func() Values {
			funVal := i.GetFunction()
			if funVal == nil {
				return Values{i}
			}

			fun, ok := ssa.ToFunction(funVal.getInstruction())
			if !ok || fun == nil {
				return Values{i}
			}

			var para ssa.Value
			if _, owner, _ := projectionPath(fun, inst); owner != nil {
				para = owner
			} else {
				para, ok = inst.GetFormalParam(fun)
			}
			if !ok || para == nil {
				return Values{i}
			}

			memberKey, ok := actx.getResolvedValue(inst, inst.MemberCallKey)
			if !ok {
				memberKey = nil
			}
			keyVal := i.NewValue(memberKey)
			if keyVal == nil {
				keyVal = i.NewValue(ssa.NewConst(""))
			}
			if actx.pushObject(i.NewValue(para), keyVal, i.NewValue(ssa.NewConst(""))) == nil {
				defer actx.finishMemberRead(actx.CurrentObjectStack())
			}
			return i.NewValue(para).getTopDefs(actx, opt...)
		}
		getActualValueByCall := func(called *Value) Values {
			if called == nil {
				return nil
			}
			calledInstance, ok := ssa.ToCall(called.getValue())
			if !ok {
				log.Warnf("BUG: Parameter getActualValueByCall called is not callInstruction %s", called.GetOpcode())
				return Values{}
			}

			// 获取实际传入的参数值
			// A missing projection on a forward or indirect call must
			// not turn a constant rest index into a read of the whole pack.
			pos, flat := calledInstance.FlatVariadicMember(inst)
			if flat && pos < 0 {
				return Values{i}
			}
			actualParam, ok := inst.GetActualCallParam(calledInstance)
			if flat && !ok {
				actualParam, ok = actx.getResolvedValue(calledInstance, calledInstance.Args[pos])
			}
			if !ok && actx.HasUntilNode() {
				actualParam, ok = actx.stableMemberActual(inst, calledInstance)
				if !ok {
					if raw, key := actx.lateReturnedField(inst, calledInstance); raw != nil {
						traced := i.NewValue(raw)
						if actx.pushObject(traced, i.NewValue(key), i) != nil {
							return nil
						}
						defer actx.popObject()
						if actx.needCrossProcess(i, traced) {
							return traced.getTopDefs(actx, opt...)
						}
					}
				}
			}
			if !ok || utils.IsNil(actualParam) {
				return Values{}
			}
			traced := i.NewValue(actualParam)
			if !actx.needCrossProcess(i, traced) {
				return Values{}
			}
			ret := traced.getTopDefs(actx, opt...)
			if len(ret) > 0 {
				return ret
			}
			if flat {
				return Values{traced}
			}
			return Values{}
		}

		// 拿上一个调用栈的call
		getLastCall := func() *Value {
			called := actx.getLastCauseCall(TopDefAnalysis)
			if called != nil {
				actx.setRollBack()
			}
			return called
		}

		called := getLastCall()
		result = append(result, getActualValueByCall(called)...)

		if actx.AllowIgnoreCallStack() && len(result) == 0 {
			if fun := i.GetFunction(); fun != nil {
				call2fun := fun.GetCalledBy()
				if called == nil {
					if inputs, ok := actx.recursiveMemberInputs(inst, call2fun); ok {
						for _, v := range inputs {
							if actx.foundAllSymbols() || actx.reachedDepthLimited {
								break
							}
							result = append(result, i.NewValue(v).getTopDefs(actx, opt...)...)
						}
						return result
					}
				}
				if len(call2fun) == 0 && called == nil && actx.HasUntilNode() {
					if owner, keys := capturedProjection(inst); owner != nil {
						if val, ok := stableProjection(owner, keys, inst.GetId()); ok {
							return i.NewValue(val).getTopDefs(actx, opt...)
						}
					}
				}
				actx.traceCalledByFanout(len(call2fun))
				for index, call := range call2fun {
					if index > dataflowValueLimit {
						actx.interrupted(DataflowFanoutLimit)
						log.Warnf("Function %s CalledBy too many: %d", fun.StringForDataflowWarn(), len(call2fun))
						break
					}
					val := getActualValueByCall(call)
					result = append(result, val...)
				}
			}
		}

		if len(result) == 0 {
			return getParameter()
		}
		return result
	case *ssa.Parameter:
		// A walk starting inside the callee has no return edge. In that
		// case retain the direct formal-to-actual edge alone. Adding a
		// caller here creates an unrelated path back into the function.
		getCalledByValue := func(called *Value, throughReturn bool) Values {
			if called == nil {
				return nil
			}
			calledInstance, ok := ssa.ToCall(called.getValue())
			if !ok {
				log.Debugf("BUG: Parameter getCalledByValue called is not callInstruction %s", called.GetOpcode())
				return Values{}
			}

			traceActual := func(actualParam ssa.Value, omittedDefault bool) Values {
				if utils.IsNil(actualParam) {
					// TODO(scan-log): arg/binding id not in resident cache or DB (split-compile unit boundary).
					return getMemberCall(i, i.getValue(), actx)
				}
				traced := i.NewValue(actualParam)
				// A declared default is local to the callee, so it does not cross a
				// function boundary. Explicit arguments still require the ordinary
				// caller-to-callee guard.
				if !omittedDefault && !actx.needCrossProcess(i, traced) {
					return Values{}
				}
				ret := traced.getTopDefs(actx, opt...)
				if len(ret) > 0 {
					if throughReturn && !inst.IsFreeValue && !inst.IsPackageInput() && !omittedDefault {
						// Direct calls already pass through the actual argument.
						if owner := inst.GetCachedFunc(); owner == nil || owner.GetId() != calledInstance.Method {
							actx.saveCapturedArgument(called, calledInstance, traced)
						}
					}
					return ret
				} else {
					return Values{traced}
				}
			}
			var actualParam ssa.Value
			omittedDefault := false
			if inst.IsFreeValue || inst.IsPackageInput() {
				// free value
				if binding, ok := calledInstance.Binding[inst.GetName()]; ok {
					// Prefer call-site scope (same as formal parameters): binding id refers to
					// the actual SSA value at the call, which may not resolve on inst alone.
					// TODO(scan-log): binding id may not reload after split-compile flush (GetValueById miss).
					actualParam, ok = actx.getResolvedValue(calledInstance, binding)
					if !ok {
						actualParam, ok = actx.getResolvedValue(inst, binding)
						if !ok {
							actualParam = nil
						}
					}
				}
				// Fallback to GetDefault when the binding is missing or the
				// binding id didn't resolve. This was previously an Errorf +
				// early return that silently dropped taint paths through
				// captured variables (e.g. "template" in tutor, "q" in sonic,
				// "a"/"rd" in GoBlog — thousands of occurrences across projects).
				// GetDefault is the compile-time captured value; using it
				// preserves the dataflow path even when the call-site binding
				// was not populated (known gap in HandleFreeValue / split-compile).
				if utils.IsNil(actualParam) {
					if tmp := inst.GetDefault(); tmp != nil {
						actualParam = tmp
					}
				}
				if utils.IsNil(actualParam) {
					log.Debugf("free value: %v is not found in binding and has no default", inst.GetName())
					return getMemberCall(i, i.getValue(), actx)
				}
			} else {
				// parameter
				// A shell call stores its positional vector in a call binding;
				// resolve the variadic formal to that vector, not a flat Args slot.
				if pack, ok := calledInstance.PackedVariadic(inst.FormalParameterIndex); ok {
					actualParam = pack
				} else if pos := inst.FormalParameterIndex; pos < 0 {
					actx.interrupted(DataflowFailure)
					return nil
				} else if pos+1 < len(calledInstance.Args) && inst.GetFunc().VariadicParameterIndex() == pos {
					// A read of the whole variadic formal consumes the
					// entire tail. Indexed reads have their own member
					// bindings and must not be widened here.
					var values Values
					for offset, id := range calledInstance.Args[pos:] {
						if offset >= dataflowValueLimit {
							actx.interrupted(DataflowFanoutLimit)
							break
						}
						arg, ok := actx.getResolvedValue(calledInstance, id)
						if !ok || utils.IsNil(arg) {
							actx.interrupted(DataflowFailure)
							continue
						}
						if throughReturn {
							actx.setRollBack()
						}
						values = append(values, traceActual(arg, false)...)
					}
					return values
				} else if inst.FormalParameterIndex >= len(calledInstance.Args) {
					// Optional parameters keep their declared default on the formal.
					// A call intentionally omits trailing optional arguments, so an
					// out-of-range formal is not necessarily a broken call vector.
					// Resolve the default in the callee program before falling back to
					// the unresolved parameter itself.
					if fallback := inst.GetDefault(); !utils.IsNil(fallback) {
						actualParam = fallback
						omittedDefault = true
					} else {
						log.Debugf("formal parameter index: %d is out of range", inst.FormalParameterIndex)
						return getMemberCall(i, i.getValue(), actx)
					}
				} else {
					argID := calledInstance.Args[inst.FormalParameterIndex]
					// Prefer resolving actual argument in the call-site scope first.
					actualParam, ok = actx.getResolvedValue(calledInstance, argID)
					if !ok {
						// Fallback to current instruction scope for compatibility.
						actualParam, ok = actx.getResolvedValue(inst, argID)
						if !ok {
							actualParam = nil
						}
					}
					// A frontend may need to materialize an omitted default into an
					// earlier call-vector slot so a later named argument stays aligned.
					// The exact declared-default instruction is still callee-local and
					// must not be rejected by the caller/callee crossing guard.
					if fallback := inst.GetDefault(); !utils.IsNil(actualParam) && !utils.IsNil(fallback) && actualParam.GetId() == fallback.GetId() {
						omittedDefault = true
					}
				}
			}
			return traceActual(actualParam, omittedDefault)
		}
		var vals Values
		// Retrieve the case value. And it is required that the value must be a Call.
		called := actx.getLastCauseCall(TopDefAnalysis)
		if called != nil {
			if t := actx.transfer; t.resumesAt(actx, called.GetId(), inst.GetId()) {
				t.exits = append(t.exits, i)
				return Values{i}
			}
			actx.setRollBack()
			calledByValue := getCalledByValue(called, true)
			vals = append(vals, calledByValue...)
		}
		// if not found in call stack, then find in called-by
		if actx.config.AllowIgnoreCallStack && len(vals) == 0 {
			if fun := i.GetFunction(); fun != nil {
				call2fun := fun.GetCalledBy()
				for index, call := range call2fun {
					if index > dataflowValueLimit {
						actx.interrupted(DataflowFanoutLimit)
						log.Warnf("Function %s CalledBy too many: %d", fun.StringForDataflowWarn(), len(call2fun))
						break
					}
					val := getCalledByValue(call, false)
					vals = append(vals, val...)
				}
			}
		}

		if len(vals) == 0 && inst.IsPackageInput() {
			vals = i.unboundPackageWriters(actx, inst.GetName(), opt...)
		}
		if len(vals) == 0 {
			if (i.IsFreeValue() || inst.IsPackageInput()) && inst.GetDefault() != nil {
				vals = append(vals, i.NewValue(inst.GetDefault()))
			} else {
				vals = append(vals, i)
			}
		}
		return vals
	case *ssa.SideEffect:
		callIns := inst.CallSite
		if callIns >= 0 {
			// A field materialized on a returned record depends on that
			// invocation. Subsequent copies may give the field several owners.
			if actx.HasUntilNode() && callIns > 0 {
				for _, pair := range ssa.GetObjectKeyPairs(inst) {
					if pair.Object.GetId() == callIns && pair.Object.GetOpcode() == ssa.SSAOpcodeCall && ssa.IsConstInst(pair.Key) {
						obj := i.NewValue(pair.Object)
						if actx.config.UntilNode(obj) {
							return obj.getTopDefs(actx, opt...)
						}
						break
					}
				}
			}
			v, ok := actx.getResolvedValue(inst, inst.Value)
			if !ok || utils.IsNil(v) {
				return getMemberCall(i, i.getValue(), actx)
			}
			if obj, key, _ := actx.getCurrentObject(); actx.HasUntilNode() && obj != nil && obj.GetId() == i.GetId() && v.GetOpcode() == ssa.SSAOpcodeMake {
				// A published record can carry the same nested pointer path as a
				// returned record. Project that path on the producing allocation.
				if inst.IsPackageWrite() && key != nil {
					if selected := i.projectedReturn(actx, v, key); selected != nil {
						return selected.getTopDefs(actx, opt...)
					}
				}
				if pair, ok := ssa.GetLatestObjectKeyPair(inst); ok && pair.Object.GetId() == callIns && pair.Object.GetOpcode() == ssa.SSAOpcodeCall && ssa.IsConstInst(pair.Key) {
					call := i.NewValue(pair.Object)
					if actx.pushObject(call, i.NewValue(pair.Key), i) == nil {
						defer actx.popObject()
						return call.getTopDefs(actx, opt...)
					}
				}
			}
			topDefValue := i.NewValue(v)
			return topDefValue.getTopDefs(actx, opt...)
		} else {
			log.Errorf("side effect: %v is not created from call instruction", i.String())
		}
	case *ssa.Make:
		var values Values
		values = append(values, i)

		if obj, key, read := actx.getCurrentObject(); obj != nil && obj.GetId() == i.GetId() && !isBlueprintValue(i) {
			if i.GetTypeKind() == ssa.MapTypeKind && storedMapInput(inst, key, read) {
				return Values{read}
			}
			if inputs, ok := i.indexedInputs(actx, key, read, opt...); ok {
				return append(values, inputs...)
			}
		}
		// Field-sensitive fast path.
		//
		// Reaching a Make with a pushed (object, key) context means some site
		// read `object.key` and the trace followed that field here. Resolving
		// that key directly is both more precise and dramatically cheaper than
		// enumerating every member: with the full walk each sibling field is
		// traced in turn, and each of those traces can re-enter this object.
		//
		// When the key resolves to nothing here, fall through to the original
		// enumeration so nothing that used to resolve is dropped.
		// Only a data object (an instance) can be resolved field-wise. A class
		// blueprint is a namespace: its members live under the class name and
		// under derived keys such as "AA-destructor", and rules rely on those
		// being reached, so blueprints keep the enumeration path.
		if obj, key, member := actx.getCurrentObject(); obj != nil && obj.GetId() == i.GetId() &&
			!isBlueprintValue(i) && !isCollectionLikeValue(i) {
			if matched := resolveKeyedMembers(i, key); len(matched) > 0 {
				var resolved Values
				for _, m := range matched {
					if utils.IsNil(m) {
						continue
					}
					if ValueCompare(m, member) {
						continue
					}
					if err := actx.pushObject(i, m.GetKey(), m); err != nil {
						continue
					}
					resolved = append(resolved, m.getTopDefs(actx, opt...)...)
					actx.popObject()
				}
				// If the keyed members resolve to no value, keep the original
				// whole-table walk. Some compound initializations (notably C
				// struct literals) expose positional members under a key that
				// cannot be resolved field-wise; returning only the Make
				// carrier here would drop the scalar field definitions.
				if len(resolved) > 0 {
					return append(values, resolved...)
				}
			}
		}

		members := ssa.GetLastWinsMemberPairs(inst)
		actx.traceObjectExpansion(len(members))
		for _, pair := range sortedMemberPairs(members) {
			key, member := pair.Key, pair.Member
			if utils.IsNil(key) || utils.IsNil(member) {
				continue
			}
			value := i.NewValue(member)
			keyVal := i.NewValue(key)
			if value == nil || keyVal == nil {
				continue
			}
			if err := actx.pushObject(i, keyVal, value); err != nil {
				//log.Errorf("push object failed: %v", err)
				// continue
			} else {
				var vs Values
				vs = value.getTopDefs(actx, opt...)
				values = append(values, vs...)
				actx.popObject()
			}
		}
		return values
	case *ssa.ExternLib:
		// ExternLib represents external library references, which don't support dataflow analysis
		// Return the current value itself
		return Values{i}
	case *ssa.BasicBlock:
		// BasicBlock is a control flow structure, not a value for dataflow analysis
		// Return the current value itself
		return Values{i}
	case *ssa.BinOp:
		// Binary operations: track the operands X and Y
		var results Values
		if x, ok := actx.getResolvedValue(inst, inst.X); ok && x != nil {
			if xVal := i.NewValue(x); xVal != nil {
				results = append(results, xVal.getTopDefs(actx, opt...)...)
			}
		}
		if y, ok := actx.getResolvedValue(inst, inst.Y); ok && y != nil {
			if yVal := i.NewValue(y); yVal != nil {
				results = append(results, yVal.getTopDefs(actx, opt...)...)
			}
		}
		if len(results) == 0 {
			return Values{i}
		}
		return results
	case *ssa.UnOp:
		if inst.Op == ssa.OpChan {
			if values, ok := i.channelDefinitions(inst, actx, opt...); ok {
				return values
			}
		}
		if x, ok := actx.getResolvedValue(inst, inst.X); ok && x != nil {
			if xVal := i.NewValue(x); xVal != nil {
				return xVal.getTopDefs(actx, opt...)
			}
		}
		return Values{i}
	case *ssa.TypeCast:
		var results Values
		if inner, ok := actx.getResolvedValue(inst, inst.Value); ok && inner != nil {
			if innerVal := i.NewValue(inner); innerVal != nil {
				results = append(results, innerVal.getTopDefs(actx, opt...)...)
			}
		}
		if extra := i.memoryAliasTopDefs(actx, opt...); len(extra) > 0 {
			results = append(results, extra...)
		}
		if len(results) == 0 {
			return Values{i}
		}
		return results
	case *ssa.Next:
		// Next operations: track the iterator
		if iter, ok := actx.getResolvedValue(inst, inst.Iter); ok && iter != nil {
			if iterVal := i.NewValue(iter); iterVal != nil {
				return iterVal.getTopDefs(actx, opt...)
			}
		}
		return Values{i}
	default:
		log.Debugf("BUG: %T is not supported in getTopDefs, using fallback", inst)
	}
	// Control instructions without a value have no member or alias definitions.
	if raw := i.getValue(); raw != nil {
		result = getMemberCall(i, raw, actx)
		return append(result, i.memoryAliasTopDefs(actx, opt...)...)
	}
	return Values{i}
}

// Visit virtual implementations in a stable order. Their SSA IDs
// and registration order depend on which source units compile first.
func virtualImplementations(fn *ssa.Function) []*ssa.Function {
	var implementations []*ssa.Function
	for _, child := range fn.GetPointer() {
		if function, ok := ssa.ToFunction(child); ok {
			implementations = append(implementations, function)
		}
	}
	slices.SortStableFunc(implementations, func(a, b *ssa.Function) int {
		return cmp.Compare(a.GetName(), b.GetName())
	})
	return implementations
}

// A closure that can run only during Go function exit cannot change
// earlier reads in its caller. The result at exit has an explicit edge
// to the deferred write. Keep masks for escaping or mixed-use closures.
// closureMaskUninvoked reports true when a closure's captured write mask
// belongs to a child closure that is provably never invoked and never escapes
// (for example, passed only to a known SSA function that ignores its parameter).
func closureMaskUninvoked(original *Value, write ssa.Value) bool {
	if original == nil || utils.IsNil(original.getValue()) || utils.IsNil(write) {
		return false
	}
	owner := original.getValue().GetFunc()
	fn := write.GetFunc()
	if owner == nil || fn == nil || fn.GetId() == owner.GetId() {
		return false
	}
	users := fn.GetUsers()
	if len(users) == 0 {
		// Unreferenced closures retain historical conservative mask behavior
		// (expected by TypeScript uninvoked-closure matrix tests). Only skip
		// masks when the closure is passed exclusively to known SSA callees
		// proved never to invoke or escape that argument.
		return false
	}
	for _, user := range users {
		call, ok := ssa.ToCall(user)
		if !ok || call == nil || call.Method == fn.GetId() {
			return false
		}
		calleeVal, ok := call.GetValueById(call.Method)
		if !ok || utils.IsNil(calleeVal) {
			return false
		}
		calleeFn, isFn := ssa.ToFunction(calleeVal)
		if !isFn || calleeFn == nil || len(calleeFn.Blocks) == 0 {
			return false
		}
		matchedArg := false
		for argIdx, argID := range call.Args {
			if argID == fn.GetId() {
				matchedArg = true
				if !ssa.IsParameterNeverCalledOrEscaped(calleeFn, argIdx) {
					return false
				}
			}
		}
		if !matchedArg {
			return false
		}
	}
	return true
}

func deferredMask(original *Value, write ssa.Value) bool {
	if original.ParentProgram == nil || original.ParentProgram.GetLanguage() != ssaconfig.GO {
		return false
	}
	owner := original.getValue().GetFunc()
	fn := write.GetFunc()
	if owner == nil || owner.DeferBlock <= 0 || fn == nil || fn.GetId() == owner.GetId() {
		return false
	}
	seen := false
	for _, user := range fn.GetUsers() {
		c, ok := ssa.ToCall(user)
		if !ok || c.Method != fn.GetId() || c.GetBlock() == nil || c.GetBlock().GetId() != owner.DeferBlock {
			return false
		}
		seen = true
	}
	return seen
}
