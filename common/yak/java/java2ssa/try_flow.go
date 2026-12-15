package java2ssa

import (
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	javaparser "github.com/yaklang/yaklang/common/yak/java/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/yak2ssa"
)

// javaLValueKind identifies a single-evaluation Java left-hand side target.
type javaLValueKind int

const (
	javaLValueNone javaLValueKind = iota
	javaLValueIdent
	javaLValueSlice
	javaLValueMember
)

// javaLValue evaluates its receiver and index/field once before any read,
// RHS evaluation, or write-back (JLS §15.14, §15.15, §15.26).
type javaLValue struct {
	kind  javaLValueKind
	ident javaparser.IIdentifierContext
	name  string
	obj   ssa.Value
	key   ssa.Value
}

func (y *singleFileBuilder) evalJavaIdentLValue(ident javaparser.IIdentifierContext) javaLValue {
	if ident == nil {
		return javaLValue{}
	}
	return javaLValue{
		kind:  javaLValueIdent,
		ident: ident,
		name:  ident.GetText(),
	}
}

func (y *singleFileBuilder) evalJavaMemberOrSliceLValue(
	expr javaparser.IExpressionContext,
	lsc javaparser.ILeftSliceCallContext,
	lmc javaparser.ILeftMemberCallContext,
) javaLValue {
	obj := y.VisitExpression(expr)
	if utils.IsNil(obj) {
		return javaLValue{}
	}
	if lsc != nil {
		if ctx, ok := lsc.(*javaparser.LeftSliceCallContext); ok && ctx != nil {
			recoverRange := y.SetRange(lsc)
			index := y.VisitExpression(ctx.Expression())
			recoverRange()
			return javaLValue{
				kind: javaLValueSlice,
				obj:  obj,
				key:  index,
			}
		}
	}
	if lmc != nil {
		if ctx, ok := lmc.(*javaparser.LeftMemberCallContext); ok && ctx != nil && ctx.Identifier() != nil {
			recoverRange := y.SetRange(lmc)
			key := y.EmitConstInstPlaceholder(ctx.Identifier().GetText())
			recoverRange()
			return javaLValue{
				kind: javaLValueMember,
				obj:  obj,
				key:  key,
			}
		}
	}
	return javaLValue{}
}

func (lv javaLValue) valid() bool {
	return lv.kind != javaLValueNone
}

func (lv javaLValue) read(y *singleFileBuilder) ssa.Value {
	switch lv.kind {
	case javaLValueIdent:
		if v := y.PeekValue(lv.name); v != nil {
			return v
		}
		_, v := y.VisitIdentifier(lv.ident)
		return v
	case javaLValueSlice:
		// Array read may throw NullPointerException / ArrayIndexOutOfBoundsException.
		y.recordJavaThrowSite()
		return y.ReadMemberCallValue(lv.obj, lv.key)
	case javaLValueMember:
		y.recordJavaThrowSite()
		return y.ReadMemberCallValue(lv.obj, lv.key)
	default:
		return nil
	}
}

func (y *singleFileBuilder) isMethodLocalShadowingField(name string) bool {
	if y == nil || y.CurrentBlock == nil {
		return false
	}
	// Resolving a write target must not record a read or create a loop
	// phi for the previous value (e.g. while ((n = read()) > 0)).
	binding := ssa.GetFristVariableFromScopeAndParent(y.CurrentBlock.ScopeTable, name)
	if binding == nil {
		return false
	}
	v := binding.GetValue()
	if utils.IsNil(v) || v.IsMember() || v.GetFunc() != y.Function {
		return false
	}
	if bp := y.MarkedThisClassBlueprint; bp != nil {
		if container := bp.Container(); !utils.IsNil(container) && container.GetFunc() == y.Function {
			return false
		}
	}
	return true
}

func (lv javaLValue) write(y *singleFileBuilder, val ssa.Value) {
	if utils.IsNil(val) || y.IsBlockFinish() {
		return
	}
	switch lv.kind {
	case javaLValueIdent:
		var variable *ssa.Variable
		if y.isMethodLocalShadowingField(lv.name) {
			// Bind the definition to the identifier, just as VisitIdentifier
			// does for fields, without including the RHS in its source span.
			restore := y.SetRange(lv.ident)
			variable = y.CreateVariable(lv.name)
			restore()
		} else {
			variable, _ = y.VisitIdentifier(lv.ident, true)
		}
		if variable != nil {
			y.AssignVariable(variable, val)
		}
	case javaLValueSlice:
		// Array store may throw NullPointerException / ArrayIndexOutOfBoundsException / ArrayStoreException.
		y.recordJavaThrowSite()
		variable := y.CreateMemberCallVariable(lv.obj, lv.key)
		if variable != nil {
			y.AssignVariable(variable, val)
		}
	case javaLValueMember:
		y.recordJavaThrowSite()
		variable := y.CreateMemberCallVariable(lv.obj, lv.key)
		if variable != nil {
			y.AssignVariable(variable, val)
		}
	}
}

func (y *singleFileBuilder) evalJavaIncDec(lv javaLValue, op ssa.BinaryOpcode, isPrefix bool, rawText string) ssa.Value {
	if !lv.valid() {
		return y.EmitUndefined(rawText)
	}
	oldVal := lv.read(y)
	if utils.IsNil(oldVal) {
		return y.EmitUndefined(rawText)
	}
	savedOld := y.detachPrimitiveConst(oldVal)
	newVal := y.EmitBinOp(op, savedOld, y.EmitConstInst(1))
	newVal = y.narrowJavaValue(newVal, oldVal.GetType())
	lv.write(y, newVal)
	if isPrefix {
		return y.detachPrimitiveConst(newVal)
	}
	return savedOld
}

func (y *singleFileBuilder) evalJavaCompoundAssign(lv javaLValue, bopText string, rhsExpr javaparser.IExpressionContext, rawText string) ssa.Value {
	if !lv.valid() {
		log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.AssignLeftSideEmpty())
		return y.EmitUndefined(rawText)
	}
	// JLS §15.26.2: save the pre-RHS value of the evaluated LHS before evaluating RHS.
	lhsOld := lv.read(y)
	savedOld := y.detachPrimitiveConst(lhsOld)
	rhsVal := y.VisitExpression(rhsExpr)
	if y.IsBlockFinish() {
		return y.EmitUndefined(rawText)
	}
	var opcode ssa.BinaryOpcode
	isShift := false
	switch bopText {
	case "+=":
		opcode = ssa.OpAdd
	case "-=":
		opcode = ssa.OpSub
	case "*=":
		opcode = ssa.OpMul
	case "/=":
		y.recordJavaThrowSite()
		opcode = ssa.OpDiv
	case "%=":
		y.recordJavaThrowSite()
		opcode = ssa.OpMod
	case "<<=":
		opcode = ssa.OpShl
		isShift = true
	case ">>=":
		opcode = ssa.OpShr
		isShift = true
	case ">>>=":
		opcode = ssa.OpUShr
		isShift = true
	case "&=":
		opcode = ssa.OpAnd
	case "|=":
		opcode = ssa.OpOr
	case "^=":
		opcode = ssa.OpXor
	default:
		log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.BinaryOperatorNotSupport(rawText))
		return y.EmitUndefined(rawText)
	}
	var result ssa.Value
	if isShift {
		result = y.emitJavaShift(opcode, savedOld, rhsVal)
	} else {
		result = y.EmitBinOp(opcode, savedOld, rhsVal)
	}
	if lhsOld != nil {
		result = y.narrowJavaValue(result, lhsOld.GetType())
	}
	lv.write(y, result)
	return y.detachPrimitiveConst(result)
}

// buildJavaShortCircuit lowers Java boolean && / || using javaConstantBool so
// mutable class/static fields are never pruned across methods.
func (y *singleFileBuilder) buildJavaShortCircuit(left, right func() ssa.Value, isAnd bool) ssa.Value {
	if y == nil || y.CurrentBlock == nil {
		return nil
	}
	leftValue := left()
	if y.IsBlockFinish() {
		return leftValue
	}
	if constant, known := y.javaConstantBool(leftValue); known {
		if isAnd {
			if !constant {
				return leftValue
			}
			return right()
		}
		if constant {
			return leftValue
		}
		return right()
	}
	baseName := ssa.OrExpressionVariable
	if isAnd {
		baseName = ssa.AndExpressionVariable
	}
	name := y.nextJavaStableTemp(baseName)
	y.AssignVariable(y.CreateLocalVariable(name), y.EmitConstInstNil())
	assign := func(v ssa.Value) {
		if utils.IsNil(v) {
			v = y.EmitConstInstNil()
		}
		y.AssignVariable(y.CreateVariable(name), v)
	}
	ifb := y.CreateIfBuilder()
	ifb.PruneConstantBranches = true
	ifb.ConstantCondition = y.javaConstantBool
	ifb.SetCondition(func() ssa.Value {
		if utils.IsNil(leftValue) {
			leftValue = y.EmitConstInst(true)
		}
		return leftValue
	}, func() {
		if isAnd {
			assign(right())
		} else {
			assign(y.EmitConstInst(true))
		}
	})
	ifb.SetElse(func() {
		if isAnd {
			assign(y.EmitConstInst(false))
		} else {
			assign(right())
		}
	})
	ifb.Build()
	return y.ReadValue(name)
}

// ---------- Java control-target & try/catch/finally routing (SSA-07C / 07D) ----------

type javaControlTargetKind int

const (
	javaTargetLoop javaControlTargetKind = iota
	javaTargetSwitch
	javaTargetLabel
)

type javaControlTarget struct {
	fn    *ssa.Function
	kind  javaControlTargetKind
	label string
}

func (y *singleFileBuilder) pushControlTarget(kind javaControlTargetKind, label string) {
	y.controlTargets = append(y.controlTargets, javaControlTarget{
		fn:    y.Function,
		kind:  kind,
		label: label,
	})
}

func (y *singleFileBuilder) popControlTarget() {
	if len(y.controlTargets) > 0 {
		y.controlTargets = y.controlTargets[:len(y.controlTargets)-1]
	}
}

// resolveControlTargetIndex returns the stack index in y.controlTargets for a
// break or continue inside the current function, or -1 if unresolved.
func (y *singleFileBuilder) resolveControlTargetIndex(isContinue bool, label string) int {
	for i := len(y.controlTargets) - 1; i >= 0; i-- {
		t := y.controlTargets[i]
		if t.fn != y.Function {
			break
		}
		if label != "" {
			if t.label == label {
				if isContinue && t.kind != javaTargetLoop {
					continue
				}
				return i
			}
			continue
		}
		if isContinue {
			if t.kind == javaTargetLoop {
				return i
			}
		} else {
			if t.kind == javaTargetLoop || t.kind == javaTargetSwitch {
				return i
			}
		}
	}
	return -1
}

type javaBranchAction struct {
	isContinue bool
	label      string
}

const (
	javaActionNormal = 0
	javaActionReturn = 1
	javaActionThrow  = 2
	javaActionBranch = 3 // 3 + index in frame.branchActions
)

type javaTryFrame struct {
	fn            *ssa.Function
	tryBuilder    *ssa.TryBuilder
	hasCatch      bool
	hasFinally    bool
	inCatch       bool
	inFinally     bool
	targetDepth   int
	actionVar     string
	retValVar     string
	throwValVar   string
	sawNormal     bool
	sawReturn     bool
	sawReturnVal  bool
	sawReturnVoid bool
	sawThrow      bool
	branchActions []javaBranchAction
}

func (f *javaTryFrame) branchActionCode(act javaBranchAction) int {
	for i, existing := range f.branchActions {
		if existing == act {
			return javaActionBranch + i
		}
	}
	idx := len(f.branchActions)
	f.branchActions = append(f.branchActions, act)
	return javaActionBranch + idx
}

func (y *singleFileBuilder) innermostFinallyFrame() *javaTryFrame {
	for i := len(y.tryStack) - 1; i >= 0; i-- {
		f := y.tryStack[i]
		if f.fn != y.Function {
			break
		}
		if f.hasFinally && !f.inFinally {
			return f
		}
	}
	return nil
}

func (y *singleFileBuilder) innermostCatchFrame() *javaTryFrame {
	for i := len(y.tryStack) - 1; i >= 0; i-- {
		f := y.tryStack[i]
		if f.fn != y.Function {
			break
		}
		if f.hasCatch && !f.inCatch && !f.inFinally {
			return f
		}
		// An enclosing try with finally but no catch still catches/routes
		// the exception through finally before outer catch handlers see it.
		if f.hasFinally && !f.inFinally {
			return nil
		}
	}
	return nil
}

// recordJavaThrowSite snapshots the current lexical bindings into the
// innermost enclosing try block whose catch clauses can observe an exception
// thrown here.
func (y *singleFileBuilder) recordJavaThrowSite() {
	if y == nil || y.CurrentBlock == nil || y.IsBlockFinish() {
		return
	}
	for i := len(y.tryStack) - 1; i >= 0; i-- {
		f := y.tryStack[i]
		if f.fn != y.Function {
			break
		}
		if f.inCatch || f.inFinally {
			continue
		}
		if f.hasCatch && f.tryBuilder != nil {
			f.tryBuilder.RecordThrowSite()
		}
		break
	}
}

func (y *singleFileBuilder) routeJavaReturn(val ssa.Value, hasVal bool) {
	if y.IsBlockFinish() {
		return
	}
	if hasVal && !utils.IsNil(val) {
		if funcTyp := y.GetCurrentReturnType(); funcTyp != nil {
			val.SetType(funcTyp)
		}
	}
	if frame := y.innermostFinallyFrame(); frame != nil {
		frame.sawReturn = true
		if hasVal {
			frame.sawReturnVal = true
			if !utils.IsNil(val) {
				y.AssignVariable(y.CreateVariable(frame.retValVar), val)
			}
		} else {
			frame.sawReturnVoid = true
		}
		y.AssignVariable(y.CreateVariable(frame.actionVar), y.EmitConstInst(javaActionReturn))
		frame.tryBuilder.RouteToFinally()
		return
	}
	if hasVal {
		if utils.IsNil(val) {
			return
		}
		y.HookReturn(val)
		y.EmitReturn([]ssa.Value{val})
		return
	}
	y.EmitReturn(nil)
}

func (y *singleFileBuilder) routeJavaThrow(ex ssa.Value) {
	if y.IsBlockFinish() {
		return
	}
	if utils.IsNil(ex) {
		ex = y.EmitUndefined("throw")
	}
	// If the innermost active try has catch clauses (and we are in its try body),
	// snapshot mid-try state and terminate this normal path with EmitTerminatingPanic.
	if catchFrame := y.innermostCatchFrame(); catchFrame != nil {
		catchFrame.tryBuilder.RecordThrowSite()
		y.EmitTerminatingPanic(ex)
		return
	}
	// Otherwise, if an enclosing finally must run before this exception escapes
	// (including rethrows from inside catch!), route through that finally.
	if frame := y.innermostFinallyFrame(); frame != nil {
		frame.sawThrow = true
		y.AssignVariable(y.CreateVariable(frame.throwValVar), ex)
		y.AssignVariable(y.CreateVariable(frame.actionVar), y.EmitConstInst(javaActionThrow))
		frame.tryBuilder.RouteToFinally()
		return
	}
	y.EmitTerminatingPanic(ex)
}

func (y *singleFileBuilder) routeJavaBranch(isContinue bool, label string) {
	if y.IsBlockFinish() {
		return
	}
	targetIdx := y.resolveControlTargetIndex(isContinue, label)
	if frame := y.innermostFinallyFrame(); frame != nil && targetIdx >= 0 && targetIdx < frame.targetDepth {
		code := frame.branchActionCode(javaBranchAction{isContinue: isContinue, label: label})
		y.AssignVariable(y.CreateVariable(frame.actionVar), y.EmitConstInst(code))
		frame.tryBuilder.RouteToFinally()
		return
	}
	if isContinue {
		if label != "" {
			if !y.ContinueWithLabelName(label) && !y.Continue() {
				log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.UnexpectedContinueStmt())
			}
		} else if !y.Continue() {
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.UnexpectedContinueStmt())
		}
		return
	}
	if label != "" {
		if !y.BreakWithLabelName(label) && !y.Break() {
			log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.UnexpectedBreakStmt())
		}
	} else if !y.Break() {
		log.Errorf("javaast %s: %s", y.CurrentRange.String(), yak2ssa.UnexpectedBreakStmt())
	}
}

func (y *singleFileBuilder) emitJavaFinallyDispatch(frame *javaTryFrame) {
	if frame == nil || y.CurrentBlock == nil || y.IsBlockFinish() {
		return
	}
	type abruptAction struct {
		code int
		emit func()
	}
	var actions []abruptAction
	if frame.sawReturn {
		actions = append(actions, abruptAction{
			code: javaActionReturn,
			emit: func() {
				if frame.sawReturnVal {
					y.routeJavaReturn(y.ReadValue(frame.retValVar), true)
				} else {
					y.routeJavaReturn(nil, false)
				}
			},
		})
	}
	if frame.sawThrow {
		actions = append(actions, abruptAction{
			code: javaActionThrow,
			emit: func() {
				y.routeJavaThrow(y.ReadValue(frame.throwValVar))
			},
		})
	}
	for i, ba := range frame.branchActions {
		act := ba
		actions = append(actions, abruptAction{
			code: javaActionBranch + i,
			emit: func() {
				y.routeJavaBranch(act.isContinue, act.label)
			},
		})
	}
	if len(actions) == 0 {
		return
	}
	// Fast path: only a single abrupt exit kind reached finally and no normal fallthrough exists.
	if !frame.sawNormal && len(actions) == 1 {
		actions[0].emit()
		return
	}
	// Multi-way dispatch on frame.actionVar (O(1) branches per finally level; shared finally body).
	ifb := y.CreateIfBuilder()
	ifb.PruneConstantBranches = true
	ifb.ConstantCondition = y.javaConstantBool
	if !frame.sawNormal {
		for i := 0; i < len(actions)-1; i++ {
			act := actions[i]
			ifb.AppendItem(func() ssa.Value {
				return y.EmitBinOp(ssa.OpEq, y.ReadValue(frame.actionVar), y.EmitConstInst(act.code))
			}, act.emit)
		}
		last := actions[len(actions)-1]
		ifb.SetElse(last.emit)
	} else {
		for _, act := range actions {
			a := act
			ifb.AppendItem(func() ssa.Value {
				return y.EmitBinOp(ssa.OpEq, y.ReadValue(frame.actionVar), y.EmitConstInst(a.code))
			}, a.emit)
		}
	}
	ifb.Build()
}

type javaCatchSpec struct {
	paramName string
	setupType func(ssa.Value)
	buildBody func()
}

func (y *singleFileBuilder) buildJavaTry(
	buildBody func(),
	catches []javaCatchSpec,
	buildFinally func(),
) {
	// If an earlier return/throw terminated the current block, isolate this
	// unreachable try syntax onto its own disconnected entry block so executable
	// CFG has zero fallthrough into it while static syntax queries still see it.
	if y.IsBlockFinish() && y.CurrentBlock != nil {
		scope := y.CurrentBlock.ScopeTable
		unreachable := y.NewBasicBlock("try.unreachable-entry")
		if !utils.IsNil(scope) {
			unreachable.SetScope(scope.CreateSubScope())
		}
		y.CurrentBlock = unreachable
	}
	hasFinally := buildFinally != nil
	frame := &javaTryFrame{
		fn:          y.Function,
		hasCatch:    len(catches) > 0,
		hasFinally:  hasFinally,
		targetDepth: len(y.controlTargets),
	}
	if hasFinally {
		frame.actionVar = y.nextJavaStableTemp("__finally_action")
		frame.retValVar = y.nextJavaStableTemp("__finally_ret")
		frame.throwValVar = y.nextJavaStableTemp("__finally_throw")
		y.AssignVariable(y.CreateLocalVariable(frame.actionVar), y.EmitConstInst(javaActionNormal))
		y.AssignVariable(y.CreateLocalVariable(frame.retValVar), y.EmitConstInstNil())
		y.AssignVariable(y.CreateLocalVariable(frame.throwValVar), y.EmitConstInstNil())
	}

	tryBuilder := y.BuildTry()
	tryBuilder.SetStrictTryExits(true)
	frame.tryBuilder = tryBuilder

	y.tryStack = append(y.tryStack, frame)
	defer func() {
		y.tryStack = y.tryStack[:len(y.tryStack)-1]
	}()

	tryBuilder.BuildTryBlock(func() {
		buildBody()
		if !y.IsBlockFinish() {
			frame.sawNormal = true
		}
	})

	for _, c := range catches {
		spec := c
		tryBuilder.BuildErrorCatch(
			func() string { return spec.paramName },
			func() {
				prevCatch := frame.inCatch
				frame.inCatch = true
				defer func() { frame.inCatch = prevCatch }()
				if spec.buildBody != nil {
					spec.buildBody()
				}
				if !y.IsBlockFinish() {
					frame.sawNormal = true
				}
			},
			func(v ssa.Value) {
				if spec.setupType != nil {
					spec.setupType(v)
				} else {
					v.SetType(ssa.CreateErrorType())
				}
			},
		)
	}

	if hasFinally {
		tryBuilder.BuildFinally(func() {
			frame.inFinally = true
			buildFinally()
		})
		tryBuilder.SetFinallyDoneHook(func(finalTail *ssa.BasicBlock) {
			y.emitJavaFinallyDispatch(frame)
		})
	}

	tryBuilder.Finish()
}

func (y *singleFileBuilder) visitJavaTryStatement(ret *javaparser.TryStatementContext) {
	if ret == nil || ret.TRY() == nil {
		return
	}
	catches := y.collectJavaCatchSpecs(ret.AllCatchClause())
	var finallyFn func()
	if finallyBlock := ret.FinallyBlock(); finallyBlock != nil {
		finallyFn = func() {
			recoverRange := y.SetRange(finallyBlock)
			defer recoverRange()
			y.CurrentBlock.SetRange(y.CurrentRange)
			if fb, ok := finallyBlock.(*javaparser.FinallyBlockContext); ok && fb != nil {
				y.VisitBlock(fb.Block())
			}
		}
	}
	y.buildJavaTry(func() {
		recoverRange := y.SetRange(ret.Block())
		defer recoverRange()
		y.CurrentBlock.SetRange(y.CurrentRange)
		if block := ret.Block(); block != nil {
			y.VisitBlock(block)
		}
	}, catches, finallyFn)
}

func (y *singleFileBuilder) collectJavaCatchSpecs(clauses []javaparser.ICatchClauseContext) []javaCatchSpec {
	specs := make([]javaCatchSpec, 0, len(clauses))
	for _, raw := range clauses {
		catchClause, ok := raw.(*javaparser.CatchClauseContext)
		if !ok || catchClause == nil {
			continue
		}
		cc := catchClause
		specs = append(specs, javaCatchSpec{
			paramName: cc.Identifier().GetText(),
			setupType: func(v ssa.Value) {
				typ := y.VisitCatchType(cc.CatchType())
				v.SetType(typ)
				recoverRange := y.SetRange(cc.Identifier())
				defer recoverRange()
				v.SetRange(y.CurrentRange)
			},
			buildBody: func() {
				recoverRange := y.SetRange(cc)
				defer recoverRange()
				y.CurrentBlock.SetRange(y.CurrentRange)
				if block := cc.Block(); block != nil {
					y.VisitBlock(block)
				}
			},
		})
	}
	return specs
}

// visitJavaTryWithResources lowers JLS §14.20.3 try-with-resources:
//   - Outer try (if user catch or finally exists) wraps the resource block.
//   - Each resource initializes in declaration order outside its own cleanup try,
//     so an initialization failure only closes previously initialized resources.
//   - Each initialized resource closes in strict reverse order inside its finally,
//     guarded by a null check, emitting a real close() Call instruction.
//   - Any exception from close() is added as suppressed onto an active primary
//     exception (or becomes the primary exception if none was active).
func (y *singleFileBuilder) visitJavaTryWithResources(ret *javaparser.TryWithResourcesStatementContext) {
	if ret == nil || ret.TRY() == nil {
		return
	}
	var resources []javaparser.IResourceContext
	if spec := ret.ResourceSpecification(); spec != nil {
		if specCtx, ok := spec.(*javaparser.ResourceSpecificationContext); ok && specCtx != nil {
			if resList := specCtx.Resources(); resList != nil {
				if listCtx, ok := resList.(*javaparser.ResourcesContext); ok && listCtx != nil {
					resources = listCtx.AllResource()
				}
			}
		}
	}

	buildInnerResources := func() {
		y.buildJavaResourceChain(resources, 0, ret.Block())
	}

	catches := y.collectJavaCatchSpecs(ret.AllCatchClause())
	var finallyFn func()
	if finallyBlock := ret.FinallyBlock(); finallyBlock != nil {
		finallyFn = func() {
			recoverRange := y.SetRange(finallyBlock)
			defer recoverRange()
			y.CurrentBlock.SetRange(y.CurrentRange)
			if fb, ok := finallyBlock.(*javaparser.FinallyBlockContext); ok && fb != nil {
				y.VisitBlock(fb.Block())
			}
		}
	}

	if len(catches) > 0 || finallyFn != nil {
		y.buildJavaTry(buildInnerResources, catches, finallyFn)
		return
	}
	buildInnerResources()
}

func (y *singleFileBuilder) buildJavaResourceChain(resources []javaparser.IResourceContext, index int, body javaparser.IBlockContext) {
	if index >= len(resources) {
		if body != nil {
			recoverRange := y.SetRange(body)
			defer recoverRange()
			y.VisitBlock(body)
		}
		return
	}
	// Initialize resource[index] outside its own cleanup try so init failure
	// only closes resources [0 .. index-1].
	resVal := y.VisitResource(resources[index])
	if y.IsBlockFinish() {
		return
	}
	if utils.IsNil(resVal) || isJavaNull(resVal) {
		// Statically null resource requires no close call (JLS §14.20.3).
		y.buildJavaResourceChain(resources, index+1, body)
		return
	}

	primaryVar := y.nextJavaStableTemp("__twr_primary")
	y.AssignVariable(y.CreateLocalVariable(primaryVar), y.EmitConstInstNil())
	catchParam := y.nextJavaStableTemp("__twr_ex")

	catches := []javaCatchSpec{
		{
			paramName: catchParam,
			setupType: func(v ssa.Value) {
				v.SetType(ssa.CreateErrorType())
			},
			buildBody: func() {
				ex := y.ReadValue(catchParam)
				y.AssignVariable(y.CreateVariable(primaryVar), ex)
				y.routeJavaThrow(ex)
			},
		},
	}

	y.buildJavaTry(
		func() {
			y.buildJavaResourceChain(resources, index+1, body)
		},
		catches,
		func() {
			y.emitGuardedJavaResourceClose(resVal, primaryVar)
		},
	)
}

func (y *singleFileBuilder) emitGuardedJavaResourceClose(resVal ssa.Value, primaryVar string) {
	if utils.IsNil(resVal) || isJavaNull(resVal) {
		return
	}
	emitCloseWithSuppression := func() {
		supParam := y.nextJavaStableTemp("__twr_sup")
		y.buildJavaTry(
			func() {
				y.emitJavaResourceCloseCall(resVal)
			},
			[]javaCatchSpec{
				{
					paramName: supParam,
					setupType: func(v ssa.Value) {
						v.SetType(ssa.CreateErrorType())
					},
					buildBody: func() {
						supEx := y.ReadValue(supParam)
						primaryVal := y.ReadValue(primaryVar)
						ifb := y.CreateIfBuilder()
						ifb.PruneConstantBranches = true
						ifb.ConstantCondition = y.javaConstantBool
						ifb.AppendItem(func() ssa.Value {
							return y.EmitBinOp(ssa.OpNotEq, primaryVal, y.EmitConstInstNil())
						}, func() {
							key := y.EmitConstInstPlaceholder("addSuppressed")
							addSup := y.ReadMemberCallMethod(primaryVal, key)
							y.EmitCall(y.NewCall(addSup, []ssa.Value{supEx}))
						})
						ifb.SetElse(func() {
							y.routeJavaThrow(supEx)
						})
						ifb.Build()
					},
				},
			},
			nil,
		)
	}

	if y.javaNonNull(resVal) {
		emitCloseWithSuppression()
		return
	}
	ifb := y.CreateIfBuilder()
	ifb.PruneConstantBranches = true
	ifb.ConstantCondition = y.javaConstantBool
	ifb.AppendItem(func() ssa.Value {
		return y.EmitBinOp(ssa.OpNotEq, resVal, y.EmitConstInstNil())
	}, emitCloseWithSuppression)
	ifb.Build()
}

func (y *singleFileBuilder) emitJavaResourceCloseCall(resVal ssa.Value) {
	if utils.IsNil(resVal) {
		return
	}
	y.recordJavaThrowSite()
	key := y.EmitConstInstPlaceholder("close")
	var resolvedMethod *ssa.Function
	if class := y.extractJavaBlueprintFromValue(resVal); class != nil {
		resolvedMethod = y.resolveJavaMethodOverload(class, "close", nil, class.Container() == resVal)
	}
	methodCall := y.readJavaMethod(resVal, key, resolvedMethod)
	if utils.IsNil(methodCall) {
		methodCall = y.ReadMemberCallMethod(resVal, key)
	}
	if !utils.IsNil(methodCall) {
		site := y.NewCall(methodCall, nil)
		c := y.EmitCall(site)
		if c != nil && methodCall.GetType() != nil {
			c.SetType(y.MergeFullTypeNameForType(methodCall.GetType().GetFullTypeNames(), c.GetType()))
		}
		y.HookMemberCallMethod(resVal, key)
	}
}
