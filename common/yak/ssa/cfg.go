package ssa

import (
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa/ssautil"
)

const (
	// loop
	LoopHeader    = "loop.header"    // first
	LoopCondition = "loop.condition" // second // condition
	LoopBody      = "loop.body"      // body
	LoopExit      = "loop.exit"      // exit
	LoopLatch     = "loop.latch"     // third // latch

	// if
	IfCondition = "if.condition"
	IfDone      = "if.done"
	IfTrue      = "if.true"
	IfFalse     = "if.false"
	IfElif      = "if.elif"

	// try-catch
	TryStart   = "error.try"
	TryCatch   = "error.catch"
	TryFinally = "error.final"
	TryDone    = "error.done"

	// switch
	SwitchDone    = "switch.done"
	SwitchDefault = "switch.default"
	SwitchHandler = "switch.handler"
	SwitchBlock   = "switch.block"

	// Label jmp
	LabelBlock = "label.block"
	LabelDone  = "label.done"

	// for &&  || ?: expression
	AndExpressionVariable       = "and_expression"
	OrExpressionVariable        = "or_expression"
	TernaryExpressionVariable   = "ternary_expression"
	SpaceshipExpressionVariable = "spaceship_expression"
)

func (b *BasicBlock) IsBlock(name string) bool {
	return strings.HasPrefix(b.GetName(), name)
}

func (b *BasicBlock) GetBlockById(name string) *BasicBlock {
	for _, id := range b.Preds {
		prev, ok := b.GetValueById(id)
		if !ok || prev == nil {
			continue
		}
		if prev.IsBlock(name) {
			result, ok := ToBasicBlock(prev)
			if !ok {
				log.Warnf("prev(%d): %T is not a *BasicBlock.", prev.GetId(), prev)
				continue
			}
			return result
		}
	}
	return nil
}

// for syntaxBlock

func (b *FunctionBuilder) BuildSyntaxBlock(builder func()) {
	Enter := b.CurrentBlock
	Enter.restoreScopeIfMissing()
	scope := Enter.ScopeTable

	SubBlock := b.NewBasicBlock("")
	b.EmitJump(SubBlock)
	b.CurrentBlock = SubBlock

	endScope := ssautil.BuildSyntaxBlock[Value](ScopeIF(scope), func(svt ssautil.ScopedVersionedTableIF[Value]) ssautil.ScopedVersionedTableIF[Value] {
		b.CurrentBlock.SetScope(svt)
		builder()
		b.CurrentBlock.restoreScopeIfMissing()
		return b.CurrentBlock.ScopeTable
	})

	for _, se := range b.SideEffects {
		if variable := endScope.ReadVariable(se.Name); variable != nil {
			value := variable.GetValue()
			if sideEffect, ok := value.(*SideEffect); ok {
				sideEffect = b.SwitchFreevalueInSideEffect(se.Name, sideEffect, endScope.GetParent())
				variable.Assign(sideEffect)
			}
		}
	}

	if b.CurrentBlock.finish {
		return
	}

	EndBlock := b.NewBasicBlock("")
	EndBlock.SetScope(endScope)

	b.EmitJump(EndBlock)
	b.CurrentBlock = EndBlock
}

// for build loop

// A single reachable predecessor already supplies the original definition.
// Wrapping it in a phi would also hide members of tuple and object values.
func singleInputMerge(create ssautil.MergeHandle[Value]) ssautil.MergeHandle[Value] {
	return func(name string, values []Value) Value {
		if len(values) == 1 {
			return values[0]
		}
		return create(name, values)
	}
}

// enter:
//
//	       ...
//		    // for first expression in here
//	     jump loop.header
//
// loop.header: 		    <- enter, loop.latch
//
//	// for stmt cond in here
//	If [cond] true -> loop.body, false -> loop.exit
//
// loop.body:	    		<- loop.header
//
//	// for body block in here
//
// loop.latch:              <- loop.body      (target of continue)
//
//	// for third expr in here
//	jump loop.header
//
// loop.exit:	    		<- loop.header    (target of break)
//
//	jump rest
//
// rest:
//
//	...rest.code....
//
// LoopBuilder is a builder for loop statement
type LoopBuilder struct {
	// save data when create
	enter   *BasicBlock
	builder *FunctionBuilder

	condition            func() Value
	body                 func()
	firstExpr, thirdExpr func() []Value
	labelName            string
	postTest             bool
	breakOnly            bool
}

// SetPostTest switches the loop lowering to post-tested (do-while) CFG form:
// header jumps unconditionally to body, natural fallthrough and continue edges
// converge at latch, and latch evaluates condition to branch true -> body or
// false -> exit.
func (lb *LoopBuilder) SetPostTest(v bool) {
	lb.postTest = v
}

// CreateLoopBuilder Create LoopBuilder
func (b *FunctionBuilder) CreateLoopBuilder() *LoopBuilder {
	return &LoopBuilder{
		enter:     b.CurrentBlock,
		builder:   b,
		labelName: "",
	}
}

func (b *FunctionBuilder) CreateLoopBuilderWithLabelName(labelName string) *LoopBuilder {
	return &LoopBuilder{
		enter:     b.CurrentBlock,
		builder:   b,
		labelName: labelName,
	}
}

// SetUnconditional models a pre-tested loop with no condition exit.
// Preserve its loop instruction and back edge, but only explicit breaks
// can supply values to a statement following the loop.
func (lb *LoopBuilder) SetUnconditional() {
	lb.breakOnly = true
	lb.condition = nil
}

// SetFirst : Loop First Expression
func (lb *LoopBuilder) SetFirst(f func() []Value) {
	lb.firstExpr = f
}

// SetCondition : Loop Condition
func (lb *LoopBuilder) SetCondition(f func() Value) {
	lb.breakOnly = false
	lb.condition = f
}

// SetThird : Loop Third Expression
func (lb *LoopBuilder) SetThird(f func() []Value) {
	lb.thirdExpr = f
}

// SetBody : Loop Body
func (lb *LoopBuilder) SetBody(f func()) {
	lb.body = f
}

func (lb *LoopBuilder) Finish() {
	if lb.postTest {
		lb.finishPostTest()
		return
	}

	SSABuild := lb.builder
	ExternBlock := SSABuild.CurrentBlock
	scope := ExternBlock.ScopeTable
	if utils.IsNil(scope) {
		// a CFG path can reach the current block before SetScope ran
		// (e.g. broken-AST recovery); reconstruct a placeholder scope
		// instead of panicking in NewLoopStmt on the nil scope
		ExternBlock.restoreScopeIfMissing()
		scope = ExternBlock.ScopeTable
	}
	if utils.IsNil(scope) {
		log.Errorf("build loop: current block %v has no ScopeTable, skip loop (%s)", ExternBlock.GetName(), SSABuild.builderDebugContext())
		return
	}
	header := SSABuild.NewBasicBlock(LoopHeader)
	condition := SSABuild.NewBasicBlockUnSealed(LoopCondition)
	body := SSABuild.NewBasicBlockNotAddBlocks(LoopBody)
	exit := SSABuild.NewBasicBlockNotAddBlocks(LoopExit)
	latchName := ""
	if lb.labelName != "" {
		latchName = fmt.Sprintf("%s-%s", LoopLatch, lb.labelName)
	} else {
		latchName = LoopLatch
	}
	latch := SSABuild.NewBasicBlockNotAddBlocks(latchName)

	LoopBuilder := ssautil.NewLoopStmt(ssautil.ScopedVersionedTableIF[Value](scope), func(name string) Value {
		phi := NewPhi(condition, name)
		condition.Phis = append(condition.Phis, phi.GetId())
		return phi
	})

	LoopBuilder.SetFirst(func(svt ssautil.ScopedVersionedTableIF[Value]) {
		SSABuild.EmitJump(header)
		SSABuild.CurrentBlock = header
		SSABuild.CurrentBlock.SetScope(svt)
		if lb.firstExpr != nil {
			lb.firstExpr()
		}
		SSABuild.EmitJump(condition)
	})

	// var loop *Loop
	LoopBuilder.SetCondition(func(svt ssautil.ScopedVersionedTableIF[Value]) {
		SSABuild.CurrentBlock = condition
		SSABuild.CurrentBlock.SetScope(svt)
		var conditionValue Value
		if lb.condition != nil {
			conditionValue = lb.condition()
		}
		if utils.IsNil(conditionValue) {
			conditionValue = SSABuild.EmitConstInst(true)
		}
		// SSABuild.EmitJump(body)
		SSABuild.EmitLoop(body, exit, conditionValue)
	})

	LoopBuilder.SetBody(func(svt ssautil.ScopedVersionedTableIF[Value]) ssautil.ScopedVersionedTableIF[Value] {
		SSABuild.CurrentBlock = body
		SSABuild.CurrentBlock.SetScope(svt)
		// TODO handle continue and break target

		addToBlocks(body)
		if lb.body != nil {
			SSABuild.PushTarget(LoopBuilder, exit, latch, nil)
			lb.body()
			SSABuild.PopTarget()
		}
		SSABuild.EmitJump(latch)
		return SSABuild.CurrentBlock.ScopeTable
	})
	LoopBuilder.SetThird(func(svt ssautil.ScopedVersionedTableIF[Value]) {
		SSABuild.CurrentBlock = latch
		SSABuild.CurrentBlock.SetScope(svt)
		if lb.thirdExpr != nil {
			lb.thirdExpr()
		}
		SSABuild.EmitJump(condition)
	})
	exitMerge := generatePhi(SSABuild, exit, lb.enter)
	if lb.breakOnly {
		LoopBuilder.BreakOnly = true
		exitMerge = singleInputMerge(exitMerge)
		if len(LoopBuilder.MergeToEnd) == 0 {
			exit.finish = true
		}
	}
	endScope := LoopBuilder.Build(SpinHandle, generatePhi(SSABuild, latch, lb.enter), exitMerge)

	exit.SetScope(endScope)
	SSABuild.CurrentBlock = exit

	addToBlocks(latch)
	addToBlocks(exit)
}

func (lb *LoopBuilder) finishPostTest() {
	SSABuild := lb.builder
	ExternBlock := SSABuild.CurrentBlock
	scope := ExternBlock.ScopeTable
	if utils.IsNil(scope) {
		ExternBlock.restoreScopeIfMissing()
		scope = ExternBlock.ScopeTable
	}
	if utils.IsNil(scope) {
		log.Errorf("build post-test loop: current block %v has no ScopeTable, skip loop (%s)", ExternBlock.GetName(), SSABuild.builderDebugContext())
		return
	}
	header := SSABuild.NewBasicBlock(LoopHeader)
	body := SSABuild.NewBasicBlockNotAddUnSealed(LoopBody)
	exit := SSABuild.NewBasicBlockNotAddBlocks(LoopExit)
	latchName := LoopLatch
	if lb.labelName != "" {
		latchName = fmt.Sprintf("%s-%s", LoopLatch, lb.labelName)
	}
	latch := SSABuild.NewBasicBlockNotAddBlocks(latchName)

	loopStmt := ssautil.NewLoopStmt(ssautil.ScopedVersionedTableIF[Value](scope), func(name string) Value {
		phi := NewPhi(body, name)
		body.Phis = append(body.Phis, phi.GetId())
		return phi
	})

	loopStmt.SetFirst(func(svt ssautil.ScopedVersionedTableIF[Value]) {
		SSABuild.EmitJump(header)
		SSABuild.CurrentBlock = header
		SSABuild.CurrentBlock.SetScope(svt)
		if lb.firstExpr != nil {
			lb.firstExpr()
		}
		SSABuild.EmitJump(body)
	})

	fellThrough := false
	loopStmt.SetBody(func(svt ssautil.ScopedVersionedTableIF[Value]) ssautil.ScopedVersionedTableIF[Value] {
		SSABuild.CurrentBlock = body
		SSABuild.CurrentBlock.SetScope(svt)

		addToBlocks(body)
		if lb.body != nil {
			SSABuild.PushTarget(loopStmt, exit, latch, nil)
			lb.body()
			SSABuild.PopTarget()
		}
		if !SSABuild.IsBlockFinish() {
			fellThrough = true
			SSABuild.EmitJump(latch)
		}
		return SSABuild.CurrentBlock.ScopeTable
	})

	latchBuilt := false
	loopStmt.SetThird(func(svt ssautil.ScopedVersionedTableIF[Value]) {
		latchBuilt = true
		SSABuild.CurrentBlock = latch
		SSABuild.CurrentBlock.SetScope(svt)
		if lb.thirdExpr != nil {
			lb.thirdExpr()
		}
		var conditionValue Value
		if lb.condition != nil {
			conditionValue = lb.condition()
		}
		if utils.IsNil(conditionValue) {
			conditionValue = SSABuild.EmitConstInst(true)
		}
		SSABuild.EmitLoop(body, exit, conditionValue)
	})

	endScope := loopStmt.BuildPostTest(fellThrough, SpinHandle, generatePhi(SSABuild, latch, lb.enter), generatePhi(SSABuild, exit, lb.enter))

	exit.SetScope(endScope)
	SSABuild.CurrentBlock = exit

	if latchBuilt {
		addToBlocks(latch)
	}
	addToBlocks(exit)
}

// if builder

// IfBuilderItem is pair of condition and body, if condition is true, then run body
type IfBuilderItem struct {
	Condition func() Value
	Body      func()
}

// IfBuilder is a builder for if statement
// ssa control flow: if builder
type IfBuilder struct {
	builder *FunctionBuilder
	// enter block
	enter *BasicBlock

	// branch
	items []IfBuilderItem

	elseBody func()

	// PruneConstantBranches removes proven Boolean branches before lowering their bodies.
	PruneConstantBranches bool
	// ExcludeTerminatedBranches omits returned predecessors even without constant folding.
	ExcludeTerminatedBranches bool
	// ConstantCondition optionally narrows which conditions can be pruned.
	ConstantCondition func(Value) (bool, bool)
	// SelectConstantInput keeps both arms of an expression available for
	// structural queries, but merges only the reachable scope when a
	// single if/else has a known condition and both arms fall through.
	SelectConstantInput func(Value) (bool, bool)
}

// CreateIfBuilder Create IfBuilder
func (b *FunctionBuilder) CreateIfBuilder() *IfBuilder {
	return &IfBuilder{
		builder: b,
		enter:   b.CurrentBlock,
		items:   make([]IfBuilderItem, 0),
	}
}

// AppendItem append IfBuilderItem to IfBuilder
func (i *IfBuilder) AppendItem(cond func() Value, body func()) *IfBuilder {
	i.items = append(i.items, IfBuilderItem{
		Condition: cond,
		Body:      body,
	})
	return i
}

// SetCondition build if condition and body, short for append item
func (i *IfBuilder) SetCondition(cond func() Value, body func()) *IfBuilder {
	i.AppendItem(cond, body)
	return i
}

// SetElse build else  body
func (i *IfBuilder) SetElse(body func()) *IfBuilder {
	i.elseBody = body
	return i
}

// Build if statement
func (i *IfBuilder) Build() *IfBuilder {
	/*
		if-condition :
			condition
			if true -> if-true, false -> if-false
		if-true:
			body
			if-true -> if-done
		if-false:
			// else or else-if
			(else-body)
			(
				condition
				if true -> if-true2, false-> if-false2
			)
			if-false -> if-done
		if-done:
			// next code
	*/
	// just use ssautil scope cfg ScopeBuilder
	SSABuilder := i.builder
	i.enter.restoreScopeIfMissing()
	scope := i.enter.ScopeTable
	ScopeBuilder := ssautil.NewIfStmt(ssautil.ScopedVersionedTableIF[Value](scope))

	// if-done block
	DoneBlock := SSABuilder.NewBasicBlockNotAddBlocks(IfDone)
	// DoneBlock.ScopeTable = Scope

	// create if-condition block and jump to it
	conditionBlock := SSABuilder.NewBasicBlock(IfCondition)
	SSABuilder.EmitJump(conditionBlock)
	SSABuilder.CurrentBlock = conditionBlock

	IfStatementBlock := conditionBlock
	var selectBranch int64
	selected := -1
	createNewIfInst := func(condition Value, trueBlock, falseBlock *BasicBlock) {
		// create if-false block
		// falseBlock := SSABuilder.NewBasicBlock(IfFalse)
		SSABuilder.CurrentBlock = IfStatementBlock
		// when the condition expression failed to build (e.g. syntax error
		// recovery produced a broken AST), fall back to a nil constant so the
		// If instruction stays well-formed instead of dereferencing a nil Value.
		if utils.IsNil(condition) {
			condition = SSABuilder.EmitConstInstNil()
		}
		// create if-instruction in IfStatementBlock
		ifStmt := SSABuilder.EmitIf()
		if ifStmt == nil {
			// The current block is already finished (e.g. a previous statement
			// terminated it during broken-AST recovery), so the If instruction
			// cannot be emitted. Calling AddTrue/SetCondition on a nil *If
			// panics; skip the wiring and keep the builder walkable by moving
			// on to the false branch.
			SSABuilder.CurrentBlock.restoreScopeIfMissing()
			falseBlock.SetScope(SSABuilder.CurrentBlock.ScopeTable)
			SSABuilder.CurrentBlock = falseBlock
			IfStatementBlock = falseBlock
			return
		}
		ifStmt.AddTrue(trueBlock)
		ifStmt.SetCondition(condition)
		ifStmt.AddFalse(falseBlock)
		if len(i.items) == 1 {
			selectBranch = ifStmt.GetId()
		}

		// currentBlock and  IfStatementBlock is falseBlock
		SSABuilder.CurrentBlock = falseBlock
		IfStatementBlock = falseBlock
	}

	elseBody := i.elseBody
	for index, item := range i.items {
		var trueBlock *BasicBlock
		var condition Value
		var constant, known bool
		ScopeBuilder.BuildItem(
			// ifStmt := builder
			func(conditionScope ssautil.ScopedVersionedTableIF[Value]) {
				SSABuilder.CurrentBlock = IfStatementBlock
				SSABuilder.CurrentBlock.SetScope(conditionScope)
				condition = item.Condition()
				IfStatementBlock = SSABuilder.CurrentBlock
				if i.SelectConstantInput != nil && len(i.items) == 1 && !i.PruneConstantBranches {
					if truth, ok := i.SelectConstantInput(condition); ok {
						// An omitted else is an identity edge. Materialize it
						// only when a known selection needs both input scopes.
						if elseBody == nil {
							elseBody = func() {}
						}
						selected = 1
						if truth {
							selected = 0
						}
					}
				}
				if i.PruneConstantBranches {
					ScopeBuilder.SetConditionEndScope(IfStatementBlock.ScopeTable)
					check := i.ConstantCondition
					if check == nil {
						check = ConstantBoolean
					}
					constant, known = check(condition)
				}
			},
			func(bodyScope ssautil.ScopedVersionedTableIF[Value]) ssautil.ScopedVersionedTableIF[Value] {
				if known && !constant {
					return nil
				}
				trueBlock = SSABuilder.NewBasicBlock(IfTrue)
				SSABuilder.CurrentBlock = trueBlock
				SSABuilder.CurrentBlock.SetScope(bodyScope)
				item.Body()
				if (i.PruneConstantBranches || i.ExcludeTerminatedBranches) && SSABuilder.CurrentBlock.finish {
					return nil
				}
				if SSABuilder.IsReturn {
					// SSABuilder.IsReturn = false
					// return SSABuilder.HandlerReturnPhi(bodyScope)
					// return bodyScope
				} else if SSABuilder.CurrentBlock.finish && !SSABuilder.IsReturn {
					return nil
				}
				SSABuilder.EmitJump(DoneBlock)
				return SSABuilder.CurrentBlock.ScopeTable
			},
		)

		if known {
			SSABuilder.CurrentBlock = IfStatementBlock
			if constant {
				SSABuilder.EmitJump(trueBlock)
				ScopeBuilder.SetExhaustive()
				elseBody = nil
				break
			}
			if index == len(i.items)-1 && elseBody == nil {
				SSABuilder.EmitJump(DoneBlock)
			} else {
				falseBlock := SSABuilder.NewBasicBlock(IfFalse)
				SSABuilder.EmitJump(falseBlock)
				SSABuilder.CurrentBlock = falseBlock
				IfStatementBlock = falseBlock
			}
			continue
		}

		if index != len(i.items)-1 {
			falseBlock := SSABuilder.NewBasicBlock(IfFalse)
			createNewIfInst(condition, trueBlock, falseBlock)
		} else {
			// last one
			if elseBody != nil {
				// has else
				falseBlock := SSABuilder.NewBasicBlock(IfFalse)
				createNewIfInst(condition, trueBlock, falseBlock)
			} else {
				createNewIfInst(condition, trueBlock, DoneBlock)
			}
		}
	}
	// last one
	if elseBody != nil {
		ScopeBuilder.BuildElse(func(sub ssautil.ScopedVersionedTableIF[Value]) ssautil.ScopedVersionedTableIF[Value] {
			SSABuilder.CurrentBlock.SetScope(sub)
			elseBody()
			if SSABuilder.CurrentBlock.finish {
				return nil
			}
			return SSABuilder.CurrentBlock.ScopeTable
		})
		SSABuilder.EmitJump(DoneBlock)
	}

	if len(DoneBlock.Preds) != 0 {
		addToBlocks(DoneBlock)
		SSABuilder.CurrentBlock = DoneBlock
		merge := generatePhi(i.builder, DoneBlock, i.enter)
		// With one reachable predecessor there is no second value to
		// merge. A label inside an arm may already have joined several
		// predecessors, even through an intermediate block scope.
		if len(DoneBlock.Preds) == 1 && (i.ExcludeTerminatedBranches || i.PruneConstantBranches) {
			merge = singleInputMerge(merge)
		}
		if selected >= 0 && len(DoneBlock.Preds) == 2 && len(ScopeBuilder.BodyScopes) == 2 {
			ScopeBuilder.BodyScopes = ScopeBuilder.BodyScopes[selected : selected+1]
			merge = singleInputMerge(merge)
		} else if selectBranch > 0 && len(DoneBlock.Preds) == 2 {
			merge = orderedPhiMerge(merge, selectBranch, 2)
		}
		end := ScopeBuilder.BuildFinish(merge)
		DoneBlock.SetScope(end)
	}
	return i
}

// An ordered join is usable only while inputs still correspond
// one-to-one to the exits. Live-input filtering can discard a value.
func orderedPhiMerge(create ssautil.MergeHandle[Value], branch int64, count int) ssautil.MergeHandle[Value] {
	return func(name string, inputs []Value) Value {
		result := create(name, inputs)
		if len(inputs) == count {
			if phi, ok := ToPhi(result); ok && len(phi.Edge) == count {
				phi.SelectBranch = branch
				phi.markPersistenceDirty()
			}
		}
		return result
	}
}

type tryCatchItem struct {
	exceptionParameter         func() string
	exceptionParameterCallBack func(Value)
	catchBody                  func()
}

type TryBuilder struct {
	// b
	b *FunctionBuilder

	// block
	enter          *BasicBlock
	buildTry       func()
	buildCatchItem []tryCatchItem
	buildFinally   func()
}

func (b *FunctionBuilder) BuildTry() *TryBuilder {
	enter := b.CurrentBlock

	return &TryBuilder{
		enter: enter,
		b:     b,
	}
}

func (t *TryBuilder) BuildTryBlock(f func()) {
	t.buildTry = f
}

func defaultExceptionParameterType(v Value) {
	v.SetType(CreateErrorType())
}

func (t *TryBuilder) BuildErrorCatch(
	err func() string, catch func(),
	callBacks ...func(Value),
) {
	errType := defaultExceptionParameterType
	if len(callBacks) > 0 {
		errType = callBacks[0]
	}

	t.buildCatchItem = append(t.buildCatchItem, tryCatchItem{
		exceptionParameter:         err,
		exceptionParameterCallBack: errType,
		catchBody:                  catch,
	})
}

func (t *TryBuilder) BuildFinally(f func()) {
	t.buildFinally = f
}

func (t *TryBuilder) Finish() {
	builder := t.b
	enter := t.enter
	enter.restoreScopeIfMissing()
	scope := enter.ScopeTable

	tryBuilder := ssautil.NewTryStmt(ssautil.ScopedVersionedTableIF[Value](scope), generatePhi(builder, nil, t.enter))

	// An earlier return/raise may already terminate the source block. The
	// try body and its catches still need SSA for analysis, but cannot attach
	// an ErrorHandler to a finished block. Give that unreachable syntax an
	// isolated entry block instead of emitting a nil handler.
	entry := t.enter
	if entry.finish {
		entry = builder.NewBasicBlock("try.unreachable-entry")
		entry.SetScope(scope)
	}
	builder.CurrentBlock = entry
	tryBlock := builder.NewBasicBlock(TryStart)
	enterTryBlock := tryBlock
	errorHandler := builder.EmitErrorHandler(tryBlock)

	// build try
	tryBuilder.SetTryBody(func(svt ssautil.ScopedVersionedTableIF[Value]) ssautil.ScopedVersionedTableIF[Value] {
		tryBlock.SetScope(svt)
		builder.CurrentBlock = tryBlock
		t.buildTry()
		tryBlock = builder.CurrentBlock
		return tryBlock.ScopeTable
	})

	// build catch
	for _, item := range t.buildCatchItem {
		// catch block
		catchBody := builder.NewBasicBlock(TryCatch)

		// catch exception
		id := item.exceptionParameter()

		builder.CurrentBlock = enterTryBlock
		exception := builder.EmitUndefined(id)
		exception.Kind = UndefinedValueValid
		item.exceptionParameterCallBack(exception)

		// add instruction
		builder.EmitErrorCatch(errorHandler, catchBody, exception)

		// switch to catch bo dy
		builder.CurrentBlock = catchBody
		// add scope and callback
		tryBuilder.AddCache(func(svti ssautil.ScopedVersionedTableIF[Value]) ssautil.ScopedVersionedTableIF[Value] {
			builder.CurrentBlock.SetScope(svti)
			variable := builder.CreateLocalVariable(id)
			builder.AssignVariable(variable, exception)
			// error variable
			// catch body
			if item.catchBody != nil {
				item.catchBody()
			}
			catch := builder.CurrentBlock
			return catch.ScopeTable
		})
	}

	// // build finally
	var target *BasicBlock
	if t.buildFinally != nil {
		final := builder.NewBasicBlock(TryFinally)
		errorHandler.AddFinal(final)
		target = final

		final.SetScope(tryBuilder.CreateFinally())
		builder.CurrentBlock = final
		tryBuilder.SetFinal(func() ssautil.ScopedVersionedTableIF[Value] {
			t.buildFinally()
			final = builder.CurrentBlock
			return final.ScopeTable
		})
	}

	done := builder.NewBasicBlock(TryDone)
	builder.CurrentBlock = done
	end := tryBuilder.Build()
	done.SetScope(end)
	errorHandler.AddDone(done)
	if target == nil {
		target = done
	} else {
		builder.CurrentBlock = target
		builder.EmitJump(done)
	}

	builder.CurrentBlock = tryBlock
	builder.EmitJump(target)
	for _, catchId := range errorHandler.Catch {
		catch, ok := errorHandler.GetValueById(catchId)
		if !ok || catch == nil {
			continue
		}
		builder.CurrentBlock = catch.GetBlock()
		builder.EmitJump(target)
	}

	builder.CurrentBlock = done
}

type SwitchBuilder struct {
	// b
	b *FunctionBuilder

	// block
	enter          *BasicBlock
	buildCondition func() Value
	// TODO: should't use this `func() (int, []Value)`, should have `getCaseSize()int` and `getExpress(int)Value`, just like `buildBody`
	caseSize     int
	buildExpress func(int) []Value
	buildBody    func(int)

	buildDefault func()
	knownCase    *int
	// MatchLabels permits equality-based selection for source searches.
	// Preserve the original case bodies for structural queries.
	MatchLabels bool

	// AutoBreak is the language policy for case fallthrough. It decides both
	// the CFG edge out of a case body (done vs next case) and the scope merge
	// topology (switch-end merge vs chain into the next case). C and C++ keep
	// false because an arm falls through unless it breaks; Java-style
	// languages set true. It does not change how one arm's end scope is built.
	AutoBreak bool
}

func (b *FunctionBuilder) BuildSwitch() *SwitchBuilder {
	enter := b.CurrentBlock

	return &SwitchBuilder{
		b:     b,
		enter: enter,
	}
}

func (t *SwitchBuilder) BuildCondition(f func() Value) {
	t.buildCondition = f
}

func (sw *SwitchBuilder) BuildCaseSize(size int) {
	sw.caseSize = size
}

func (sw *SwitchBuilder) SetCase(f func(int) []Value) {
	sw.buildExpress = f
}

func (t *SwitchBuilder) BuildBody(f func(int)) {
	t.buildBody = f
}

func (t *SwitchBuilder) BuildDefault(f func()) {
	t.buildDefault = f
}

// SetKnownCase restricts direct entry to the selected arm. The default arm is
// indexed immediately after the explicit cases.
func (t *SwitchBuilder) SetKnownCase(index int) {
	t.knownCase = &index
}

func (t *SwitchBuilder) Finish() {
	builder := t.b
	enter := t.enter
	scope := enter.ScopeTable
	switchBuilder := ssautil.NewSwitchStmt(ssautil.ScopedVersionedTableIF[Value](scope), t.AutoBreak)
	var cond Value

	condb := builder.NewBasicBlockNotAddBlocks("switch-condition")
	done := builder.NewBasicBlockNotAddBlocks(SwitchDone)
	defaultb := builder.NewBasicBlockNotAddBlocks(SwitchDefault)
	builder.EmitJump(condb)

	sLabels := make([]SwitchLabel, 0, t.caseSize)
	handlers := make([]*BasicBlock, 0, t.caseSize)
	blocks := make([]*BasicBlock, 0, t.caseSize)
	for i := 0; i < t.caseSize; i++ {
		handler := builder.NewBasicBlockNotAddBlocks(SwitchHandler)
		block := builder.NewBasicBlockNotAddBlocks(SwitchBlock)
		handlers = append(handlers, handler)
		blocks = append(blocks, block)
	}

	NextBlock := func(i int) *BasicBlock {
		if t.AutoBreak {
			return done
		} else {
			if i == t.caseSize-1 {
				return defaultb
			} else {
				return handlers[i+1]
			}
		}
	}

	if t.buildCondition != nil {
		addToBlocks(condb)
		builder.CurrentBlock = condb

		switchBuilder.BuildCondition(
			func(svt ssautil.ScopedVersionedTableIF[Value]) ssautil.ScopedVersionedTableIF[Value] {
				builder.CurrentBlock.SetScope(svt)
				cond = t.buildCondition()
				return builder.CurrentBlock.ScopeTable
			})
	} else {
		addToBlocks(condb)
		builder.CurrentBlock = condb

		switchBuilder.BuildConditionWithoutExprsion()
	}

	if t.knownCase == nil {
		condb.AddSucc(defaultb)
	}
	for i := 0; i < t.caseSize; i++ {
		directEntry := t.knownCase == nil || *t.knownCase == i
		if !directEntry && len(handlers[i].Preds) == 0 {
			continue
		}

		var _fallthrough *BasicBlock
		if i == t.caseSize-1 {
			_fallthrough = defaultb
		} else {
			_fallthrough = handlers[i+1]
		}

		switchBuilder.BuildBody(func(svt ssautil.ScopedVersionedTableIF[Value]) (ssautil.ScopedVersionedTableIF[Value], ssautil.ScopedVersionedTableIF[Value]) {
			builder.CurrentBlock = handlers[i]
			addToBlocks(handlers[i])
			if t.knownCase == nil {
				condb.AddSucc(handlers[i])
			}

			builder.CurrentBlock.SetScope(svt)
			if t.knownCase == nil {
				for _, v := range t.buildExpress(i) {
					sLabels = append(sLabels, NewSwitchLabel(v, handlers[i]))
				}
			}
			builder.EmitJump(blocks[i])
			builder.CurrentBlock = blocks[i]
			addToBlocks(blocks[i])

			body := svt.CreateSubScope()
			builder.CurrentBlock.SetScope(body)
			builder.PushTarget(switchBuilder, done, nil, _fallthrough) // fallthrough just jump to next handler
			t.buildBody(i)
			builder.PopTarget()

			bodyEnd := svt.CreateShadowScope()
			bodyEnd.CoverBy(builder.CurrentBlock.ScopeTable)
			return bodyEnd, svt
		}, generatePhi(builder, handlers[i], condb), !directEntry)

		builder.EmitJump(NextBlock(i))

	}

	// can't fallthrough
	// build default block
	defaultEntry := t.knownCase == nil || *t.knownCase == t.caseSize
	if defaultEntry || len(defaultb.Preds) > 0 {
		builder.CurrentBlock = defaultb
		addToBlocks(defaultb)
		switchBuilder.BuildBody(func(svt ssautil.ScopedVersionedTableIF[Value]) (ssautil.ScopedVersionedTableIF[Value], ssautil.ScopedVersionedTableIF[Value]) {
			body := svt.CreateSubScope()
			builder.CurrentBlock.SetScope(body)
			if t.buildDefault != nil {
				builder.PushTarget(switchBuilder, done, nil, nil)
				t.buildDefault()
				builder.PopTarget()
			}
			bodyEnd := svt.CreateShadowScope()
			bodyEnd.CoverBy(builder.CurrentBlock.ScopeTable)
			return bodyEnd, svt
		}, generatePhi(builder, defaultb, condb), !defaultEntry)
		builder.EmitJump(done)
	}

	builder.CurrentBlock = condb
	var branch *Switch
	if t.knownCase == nil {
		branch = builder.EmitSwitch(cond, defaultb, sLabels)
	} else if *t.knownCase == t.caseSize {
		builder.EmitJump(defaultb)
	} else {
		builder.EmitJump(handlers[*t.knownCase])
	}

	if len(done.Preds) == 0 {
		done.finish = true
	} else {
		addToBlocks(done)
	}
	builder.CurrentBlock = done

	merge := generatePhi(builder, done, t.enter)
	// Do not associate inputs with labels if fallthrough, break or
	// early return changed the mapping of switch arms to join edges.
	if t.MatchLabels && t.AutoBreak && branch != nil && cond != nil &&
		len(done.Preds) == t.caseSize+1 && len(defaultb.Preds) == 1 {
		ordered := true
		for _, handler := range handlers {
			if len(handler.Preds) != 1 {
				ordered = false
				break
			}
		}
		if ordered {
			merge = orderedPhiMerge(merge, branch.GetId(), t.caseSize+1)
		}
	}
	end := switchBuilder.Build(merge)
	done.SetScope(end)
}

type GotoBuilder struct {
	b       *FunctionBuilder
	name    string
	enter   *BasicBlock
	label   *BasicBlock
	isBreak bool
}

func (b *FunctionBuilder) BuildGoto(name string) *GotoBuilder {
	enter := b.CurrentBlock

	return &GotoBuilder{
		b:       b,
		name:    name,
		enter:   enter,
		isBreak: false,
	}
}

func (t *GotoBuilder) SetLabel(label *BasicBlock) {
	t.label = label
}

func (t *GotoBuilder) SetBreak(isBreak bool) {
	t.isBreak = isBreak
}

func (t *GotoBuilder) Finish() func() {
	var _goto *BasicBlock
	var _break *BasicBlock

	builder := t.b
	enter := t.enter.ScopeTable

	if t.isBreak {
		target := builder.target
		/*
			label1:
			for i:=0; i<10; i++ {
				label2:
				for y:=0; y<10; y++ {
					break label1
				}
			}

			LoopStmt ->
				LabelStmt ->
					LoopStmt ->
						LabelStmt ->
		*/
		find := false
		for ; target.tail != nil; target = target.tail {
			if l, ok := target.tail.LabelTarget.(*ssautil.LabelStmt[Value]); ok {
				if l.GetName() == t.name {
					find = true
					break
				}
			}
		}
		if !find {
			target = builder.target
		}
		_break = target._break
		builder.EmitJump(_break)
		return func() { /* 在某些情况下，_break.ScopeTable可能要等loop循环执行完毕后才加载，这里暂时返回一个回调函数 */
			gotoBuilder := ssautil.NewGotoStmt(ssautil.ScopedVersionedTableIF[Value](enter), ssautil.ScopedVersionedTableIF[Value](_break.ScopeTable))
			builder.CurrentBlock.SetScope(gotoBuilder.Build(generatePhi(builder, _break, t.enter)))
		}

	} else {
		_goto = t.label
		builder.EmitJump(_goto)

		return func() {
			gotoBuilder := ssautil.NewGotoStmt(ssautil.ScopedVersionedTableIF[Value](enter), ssautil.ScopedVersionedTableIF[Value](_goto.ScopeTable))
			builder.CurrentBlock.SetScope(gotoBuilder.Build(generatePhi(builder, _goto, t.enter)))
		}
	}
}

type LabelBlockBuilder struct {
	builder          *FunctionBuilder
	enter            *BasicBlock
	labelName        string
	mergeFallthrough bool

	labelBlock func()
}

func (b *FunctionBuilder) CreateLabelBlockBuilder(labelName string) *LabelBlockBuilder {
	return &LabelBlockBuilder{
		builder:   b,
		enter:     b.CurrentBlock,
		labelName: labelName,
	}
}

// SetMergeFallthrough controls whether a normal fallthrough out of the labeled
// statement is merged alongside explicit `break <label>` exits at the label
// join block.
func (t *LabelBlockBuilder) SetMergeFallthrough(v bool) {
	t.mergeFallthrough = v
}

// SetLabelBlock : Label block (LabelBlockBuilder should always have a label block)
func (t *LabelBlockBuilder) SetLabelBlock(f func()) {
	t.labelBlock = f
}

func (t *LabelBlockBuilder) Finish() {
	builder := t.builder
	enterBlock := t.enter
	scope := enterBlock.ScopeTable
	if utils.IsNil(scope) {
		enterBlock.restoreScopeIfMissing()
		scope = enterBlock.ScopeTable
	}
	if utils.IsNil(scope) {
		log.Errorf("build label block: current block %v has no ScopeTable, skip label (%s)", enterBlock.GetName(), builder.builderDebugContext())
		return
	}
	labeledBlock := builder.NewBasicBlockNotAddBlocks(fmt.Sprintf("%s-%s", LabelBlock, t.labelName))
	done := builder.NewBasicBlockNotAddBlocks(fmt.Sprintf("%s-%s", LabelDone, t.labelName))

	labelBlockBuilder := ssautil.NewLabelBlockStmt(ssautil.ScopedVersionedTableIF[Value](scope), t.labelName)

	labelBlockBuilder.SetLabelBlock(func(svt ssautil.ScopedVersionedTableIF[Value]) ssautil.ScopedVersionedTableIF[Value] {
		builder.EmitJump(labeledBlock)
		builder.CurrentBlock = labeledBlock
		builder.CurrentBlock.SetScope(svt)

		addToBlocks(labeledBlock)
		builder.AddLabel(t.labelName, done)
		if t.labelBlock != nil {
			builder.PushTarget(labelBlockBuilder, done, nil, nil)
			t.labelBlock()
			builder.PopTarget()
		}
		builder.DeleteLabel(t.labelName)
		if t.mergeFallthrough && !builder.IsBlockFinish() && len(labelBlockBuilder.MergeToEnd) > 0 {
			labelBlockBuilder.Break(builder.CurrentBlock.ScopeTable)
		}
		return builder.CurrentBlock.ScopeTable
	})

	merge := generatePhi(builder, done, enterBlock)
	if t.mergeFallthrough {
		merge = singleInputMerge(merge)
	}
	doneScope := labelBlockBuilder.Build(merge)

	done.SetScope(doneScope)
	builder.EmitJump(done)
	if t.mergeFallthrough && len(done.Preds) == 0 {
		// An outer jump (or return) may have consumed every exit.
		done.finish = true
	}
	builder.CurrentBlock = done

	addToBlocks(done)

}

// LabelBuilder is a builder for label statement
type LabelBuilder struct {
	forward  *BasicBlock
	incoming []labelInput
	loop     ScopeIF
	b        *FunctionBuilder

	enter        *BasicBlock
	name         string
	gotoHandlers []func(*BasicBlock)
	/* 当某个goto语句遇到一个未解析的label时，可以将goto的finish作为回调函数记录在这里 */
	gotoFinish []func()
}

func (b *FunctionBuilder) BuildLabel(name string) *LabelBuilder {
	enter := b.CurrentBlock

	return &LabelBuilder{
		b:            b,
		enter:        enter,
		name:         name,
		gotoHandlers: []func(*BasicBlock){},
	}
}

func (t *LabelBuilder) SetGotoHandler(f func(*BasicBlock)) {
	t.gotoHandlers = append(t.gotoHandlers, f)
}

func (t *LabelBuilder) GetGotoHandlers() []func(*BasicBlock) {
	return t.gotoHandlers
}

func (t *LabelBuilder) SetGotoFinish(f func()) {
	t.gotoFinish = append(t.gotoFinish, f)
}

func (t *LabelBuilder) GetBlock() *BasicBlock {
	builder := t.b
	block := builder.NewBasicBlockUnSealed(t.name)
	block.SetScope(builder.CurrentBlock.ScopeTable.CreateSubScope())
	return block
}

func (t *LabelBuilder) Build() {
	builder := t.b
	enter := t.enter.ScopeTable
	labelBuilder := ssautil.NewLabelStmt(ssautil.ScopedVersionedTableIF[Value](enter))
	labelBuilder.SetName(t.name)

	target := builder.target
	_break := target._break
	_continue := t.enter

	builder.PushTarget(labelBuilder, _break, _continue, nil)
}

// ResolvePendingGotos joins jumps that have already reached the label.
// A frontend that visits the labeled statement as a child can do this
// before reading its operands. Later breaks are still joined by Finish.
func (t *LabelBuilder) ResolvePendingGotos() {
	pending := t.gotoFinish
	t.gotoFinish = nil
	for _, f := range pending {
		f()
	}
}

func (t *LabelBuilder) Finish() {
	t.ResolvePendingGotos()
	t.b.PopTarget()
}

/*
	if(cc){
		a =1
		return
	}

undefind
*/
// func (b *FunctionBuilder) HandlerReturnPhi(s ssautil.ScopedVersionedTableIF[Value]) ssautil.ScopedVersionedTableIF[Value] {
// 	parent := s.GetParent()
// 	end := parent.CreateSubScope()
// 	// 更新CurrentBlock.ScopeTable为空scope,避免影响后续PeekValue
// 	b.CurrentBlock.ScopeTable = end

// 	names := parent.GetAllVariableNames()
// 	for name, _ := range names {
// 		value := b.PeekValue(name)
// 		if value == nil {
// 			continue
// 		}

// 		if und, ok := ToUndefined(value); ok { // 忽略外部库的function
// 			if und.Kind == UndefinedValueInValid {
// 				continue
// 			}
// 		}

// 		if _, ok := ToFunction(value); ok { // 忽略function
// 			continue
// 		}
// 		if _, ok := ToExternLib(value); ok { // 忽略import value
// 			continue
// 		}
// 		if value.GetType().GetTypeKind() == ErrorTypeKind {
// 			continue
// 		}

// 		leftv := b.CreateVariable(name)
// 		und := b.EmitUndefined(name)
// 		und.Kind = UndefinedValueReturn
// 		und.SetType(value.GetType())
// 		b.AssignVariable(leftv, und)
// 	}

// 	return end
// }
