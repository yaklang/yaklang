package ssautil

import (
	"slices"

	"github.com/yaklang/yaklang/common/utils"
)

type LabelTarget[T versionedValue] interface {
	Break(from ScopedVersionedTableIF[T])
	Continue(from ScopedVersionedTableIF[T])
	FallThough(from ScopedVersionedTableIF[T])
}

// BuildSyntaxBlock builds a syntax block using the provided scope and buildBody function.
/*
if this scope finish this program

* BuildBody should return true

* this function will return true
*/
func BuildSyntaxBlock[T versionedValue](
	global ScopedVersionedTableIF[T],
	buildBody func(ScopedVersionedTableIF[T]) ScopedVersionedTableIF[T],
) ScopedVersionedTableIF[T] {
	/*
		scope
			sub // build body
				--- body
			end // cover by body
	*/

	body := global.CreateSubScope()
	bodyEnd := buildBody(body)

	end := global.CreateShadowScope()
	end.CoverBy(bodyEnd)
	return end
}

// IfStmt represents an if statement.
type IfStmt[T versionedValue] struct {
	global             ScopedVersionedTableIF[T]
	lastConditionScope ScopedVersionedTableIF[T]
	conditionScopes    []ScopedVersionedTableIF[T]
	BodyScopes         []ScopedVersionedTableIF[T]
	hasElse            bool
}

// NewIfStmt creates a new IfStmt with the given global scope.
/*
	IfStmt will handle if-stmt scope.
	API:
		* BuildItem(condition fun(scope), body func(scope)):
			build if item using the provided Condition and Body functions.
		* BuildElse(elseBody func(scope)):
			set the else function for the IfStmt.
		* BuildFinish(mergeHandler func(name string, t []T) T):
			build the IfStmt finish, using the provided mergeHandler function create Phi.
	IfStmt will build this scope when this method call
*/
func NewIfStmt[T versionedValue](global ScopedVersionedTableIF[T]) *IfStmt[T] {
	// condition := global.CreateSubScope()
	return &IfStmt[T]{
		global:             global,
		lastConditionScope: global,
		BodyScopes:         make([]ScopedVersionedTableIF[T], 0),
		hasElse:            false,
	}
}

// BuildItem build the if item using the provided Condition and Body functions.
func (i *IfStmt[T]) BuildItem(Condition func(ScopedVersionedTableIF[T]), Body func(ScopedVersionedTableIF[T]) ScopedVersionedTableIF[T]) {
	if i.hasElse {
		log.Errorf("cannot add item after else")
		return
	}

	// create new condition and body scope
	i.lastConditionScope = i.lastConditionScope.CreateSubScope()
	Condition(i.lastConditionScope)
	i.conditionScopes = append(i.conditionScopes, i.lastConditionScope)

	bodyScope := i.lastConditionScope.CreateSubScope()
	end := Body(bodyScope)
	if end != nil {
		i.BodyScopes = append(i.BodyScopes, end)
	}
}

// SetElse sets the else function for the IfStmt.
func (i *IfStmt[T]) BuildElse(elseBody func(ScopedVersionedTableIF[T]) ScopedVersionedTableIF[T]) {
	elseScope := i.lastConditionScope.CreateSubScope()
	end := elseBody(elseScope)
	if end != nil {
		i.BodyScopes = append(i.BodyScopes, end)
	}
	i.hasElse = true
}

// SetExhaustive marks a final condition that always takes its body.
func (i *IfStmt[T]) SetExhaustive() {
	i.hasElse = true
}

// SetConditionEndScope keeps effects from a condition that creates its own CFG.
func (i *IfStmt[T]) SetConditionEndScope(end ScopedVersionedTableIF[T]) {
	if end != nil {
		i.lastConditionScope = end
	}
}

// Build builds the IfStmt using the provided mergeHandler function.
func (i *IfStmt[T]) BuildFinish(
	mergeHandler MergeHandle[T],
) ScopedVersionedTableIF[T] {
	/*
		global
			condition1 // condition
				body1 // body
				condition2 // condition
					body2 // body
					...
					else // else // same level with last body
		end // end scope
		// [phi] from all body and else
	*/

	exits := make([]ScopedVersionedTableIF[T], 0, len(i.BodyScopes)+1)
	exits = append(exits, i.BodyScopes...)
	if !i.hasElse {
		exits = append(exits, i.lastConditionScope)
	}

	endScope := i.global.CreateShadowScope()
	if len(exits) > 0 {
		if ls, ok := endScope.(lexicalScope[T]); ok {
			ls.lexicalTable().mergeWithExtraDiscovery(false, true, mergeHandler, i.conditionScopes, exits...)
		} else {
			endScope.Merge(false, true, mergeHandler, exits...)
		}
	}

	return endScope
}

// LoopStmt represents a loop statement.
type LoopStmt[T versionedValue] struct {
	BreakOnly    bool                        // the condition cannot transfer to the exit
	MergeToEnd   []ScopedVersionedTableIF[T] // break, merge phi in exit
	MergeToLatch []ScopedVersionedTableIF[T] // continue, merge phi in latch

	ThirdBuilder func(ScopedVersionedTableIF[T]) // third

	global         ScopedVersionedTableIF[T]
	header         ScopedVersionedTableIF[T]
	conditionEntry ScopedVersionedTableIF[T]
	condition      ScopedVersionedTableIF[T]
	body           ScopedVersionedTableIF[T]
}

// NoneBuilder is a helper function that does nothing.
// func NoneBuilder[T comparable](ScopedVersionedTableIF[T])                                     {}
// func NoneBuilderReturnScope[T comparable](ScopedVersionedTableIF[T]) ScopedVersionedTableIF[T] {}

// NewLoopStmt creates a new LoopStmt with the given global scope.
func NewLoopStmt[T versionedValue](global ScopedVersionedTableIF[T], NewPhi func(string) T) *LoopStmt[T] {
	l := &LoopStmt[T]{
		global: global,
	}
	l.header = l.global.CreateShadowScope()
	l.condition = l.header.CreateShadowScope()
	l.conditionEntry = l.condition
	l.condition.SetSpin(NewPhi)
	l.body = l.condition.CreateShadowScope()
	l.ThirdBuilder = nil
	return l
}

// SetFirst sets the first function for the LoopStmt.
func (l *LoopStmt[T]) SetFirst(f func(ScopedVersionedTableIF[T])) {
	f(l.header)
}

// SetCondition sets the condition function for the LoopStmt.
func (l *LoopStmt[T]) SetCondition(f func(ScopedVersionedTableIF[T])) {
	f(l.condition)
}

// SetConditionEndScope carries writes made after a throwing call or a
// short-circuit branch into the body and false exit. The back edge still
// closes the pending phis at the entry to the condition.
func (l *LoopStmt[T]) SetConditionEndScope(end ScopedVersionedTableIF[T]) {
	if !utils.IsNil(end) && !end.Compare(l.condition) {
		l.condition = end
		l.body = end.CreateShadowScope()
	}
}

// SetThird sets the third function for the LoopStmt.
func (l *LoopStmt[T]) SetThird(f func(ScopedVersionedTableIF[T])) {
	l.ThirdBuilder = f
}

// SetBody sets the body function for the LoopStmt.
func (l *LoopStmt[T]) SetBody(f func(ScopedVersionedTableIF[T]) ScopedVersionedTableIF[T]) {
	l.body = f(l.body)
}

func (l *LoopStmt[T]) Continue(from ScopedVersionedTableIF[T]) {
	l.MergeToLatch = append(l.MergeToLatch, from)
}

func (l *LoopStmt[T]) Break(from ScopedVersionedTableIF[T]) {
	l.MergeToEnd = append(l.MergeToEnd, from)
}

func (l *LoopStmt[T]) FallThough(from ScopedVersionedTableIF[T]) {
	// do nothing
}

// Build builds the LoopStmt using the provided SpinHandler and merge handlers.
// When the body scope itself was recorded as an explicit break or continue exit,
// it does not fall through to the latch.
func (l *LoopStmt[T]) Build(
	SpinHandler SpinHandle[T],
	mergeLatch MergeHandle[T],
	mergeEnd MergeHandle[T],
) ScopedVersionedTableIF[T] {
	fellThrough := l.body != nil &&
		!slices.Contains(l.MergeToEnd, l.body) &&
		!slices.Contains(l.MergeToLatch, l.body)
	return l.BuildWithFallthrough(fellThrough, SpinHandler, mergeLatch, mergeEnd)
}

// BuildWithFallthrough builds a pre-tested LoopStmt using an explicit
// fellThrough indicator so terminated bodies (break/return) never pollute the
// latch or trigger ThirdBuilder when no continue reaches the latch.
func (l *LoopStmt[T]) BuildWithFallthrough(
	fellThrough bool,
	SpinHandler SpinHandle[T],
	mergeLatch MergeHandle[T],
	mergeEnd MergeHandle[T],
) ScopedVersionedTableIF[T] {

	/*
		global [i = 0]
			header [i] // first
				condition // condition [phi] from header and latch
					body [i] // body
						latch    // third [phi] from reachable continues and optional body fallthrough
			exit // exit loop [phi] from all breaks and condition false exit

		// in body
		* break to exit scope
		* continue to latch scope
	*/

	latchReachable := fellThrough || len(l.MergeToLatch) > 0
	if latchReachable {
		latch := l.condition.CreateShadowScope()
		switch {
		case fellThrough && len(l.MergeToLatch) == 0:
			latch.CoverBy(l.body)
		case fellThrough:
			sources := make([]ScopedVersionedTableIF[T], 0, len(l.MergeToLatch)+1)
			sources = append(sources, l.MergeToLatch...)
			sources = append(sources, l.body)
			latch.Merge(false, true, mergeLatch, sources...)
		default:
			latch.Merge(false, true, mergeLatch, l.MergeToLatch...)
		}
		// this `l.ThirdBuilder` only set in `l.SetThird`
		if l.ThirdBuilder != nil {
			l.ThirdBuilder(latch)
		}
		l.conditionEntry.Spin(l.header, latch, SpinHandler)
	} else {
		l.conditionEntry.Spin(l.header, l.header, SpinHandler)
	}

	// end
	end := l.global.CreateShadowScope()
	// Spin closes loop-carried bindings at the condition entry. A call in
	// the condition can split that scope, so apply the continuations in
	// evaluation order after the entry, including any later overwrites.
	l.header.CoverBy(l.conditionEntry)
	if !l.condition.Compare(l.conditionEntry) {
		var continuations []ScopedVersionedTableIF[T]
		walk := scopeWalk[T]{start: l.condition}
		for s := walk.start; s != nil && !s.Compare(l.conditionEntry) && !s.Compare(l.header); s = walk.parent(s) {
			continuations = append(continuations, s)
		}
		for i := len(continuations) - 1; i >= 0; i-- {
			l.header.CoverBy(continuations[i])
		}
	}
	end.CoverBy(l.header)

	end.Merge(
		!l.BreakOnly, true,
		mergeEnd,
		l.MergeToEnd...,
	)

	return end
}

// BuildPostTest builds a post-tested (do-while) LoopStmt where the body executes
// before the condition is evaluated at the latch:
//
//	header -> body [spin phi(header, latch)] -> latch [phi(body?, continues)] -> (true: body | false: exit)
//
// When fellThrough is true, the body's normal exit enters the latch alongside
// any explicit continue edges.
func (l *LoopStmt[T]) BuildPostTest(
	fellThrough bool,
	SpinHandler SpinHandle[T],
	mergeLatch MergeHandle[T],
	mergeEnd MergeHandle[T],
) ScopedVersionedTableIF[T] {
	latchReachable := fellThrough || len(l.MergeToLatch) > 0
	var latch ScopedVersionedTableIF[T]
	if latchReachable {
		latch = l.condition.CreateShadowScope()
		switch {
		case fellThrough && len(l.MergeToLatch) == 0:
			latch.CoverBy(l.body)
		case fellThrough:
			sources := make([]ScopedVersionedTableIF[T], 0, len(l.MergeToLatch)+1)
			sources = append(sources, l.MergeToLatch...)
			sources = append(sources, l.body)
			latch.Merge(false, true, mergeLatch, sources...)
		default:
			latch.Merge(false, true, mergeLatch, l.MergeToLatch...)
		}
		if l.ThirdBuilder != nil {
			l.ThirdBuilder(latch)
		}
		l.condition.Spin(l.header, latch, SpinHandler)
	} else {
		l.condition.Spin(l.header, l.header, SpinHandler)
	}

	end := l.global.CreateShadowScope()
	l.header.CoverBy(l.condition)
	end.CoverBy(l.header)
	if latchReachable {
		if len(l.MergeToEnd) > 0 {
			exits := make([]ScopedVersionedTableIF[T], 0, len(l.MergeToEnd)+1)
			exits = append(exits, l.MergeToEnd...)
			exits = append(exits, latch)
			end.Merge(false, true, mergeEnd, exits...)
		} else {
			l.header.CoverBy(latch)
			end.CoverBy(l.header)
		}
	} else if len(l.MergeToEnd) > 0 {
		end.Merge(false, true, mergeEnd, l.MergeToEnd...)
	}

	return end
}

type TryStmt[T versionedValue] struct {
	global        ScopedVersionedTableIF[T]
	tryBody       ScopedVersionedTableIF[T]
	throwScopes   []ScopedVersionedTableIF[T]
	tryReachable  bool
	strictExits   bool
	mergeBody     []ScopedVersionedTableIF[T]
	finallyScopes []ScopedVersionedTableIF[T]
	hasCustomFin  bool
	finalBody     ScopedVersionedTableIF[T]
	ErrorName     string
	mergeHandler  MergeHandle[T]
	catchMerge    MergeHandle[T]
}

func NewTryStmt[T versionedValue](
	global ScopedVersionedTableIF[T],
	mergeHandler MergeHandle[T],
) *TryStmt[T] {
	return &TryStmt[T]{
		global:       global,
		tryReachable: true,
		mergeHandler: mergeHandler,
	}
}

func (t *TryStmt[T]) SetStrictExits(strict bool) {
	t.strictExits = strict
}

func (t *TryStmt[T]) SetCatchMerge(merge MergeHandle[T]) {
	t.catchMerge = merge
}

func (t *TryStmt[T]) AddThrowScope(scope ScopedVersionedTableIF[T]) {
	if utils.IsNil(scope) {
		return
	}
	t.throwScopes = append(t.throwScopes, scope)
}

func (t *TryStmt[T]) SetTryReachable(reachable bool) {
	t.tryReachable = reachable
	if t.strictExits && !reachable && len(t.mergeBody) == 1 && t.mergeBody[0] == t.tryBody {
		t.mergeBody = nil
	}
}

func (t *TryStmt[T]) SetFinallyScopes(scopes []ScopedVersionedTableIF[T]) {
	t.finallyScopes = append([]ScopedVersionedTableIF[T](nil), scopes...)
	t.hasCustomFin = true
}

func (t *TryStmt[T]) SetTryBody(body func(ScopedVersionedTableIF[T]) ScopedVersionedTableIF[T]) {
	tryBody := t.global.CreateSubScope()
	ret := body(tryBody)
	t.tryBody = ret
	if !t.strictExits || t.tryReachable {
		t.mergeBody = append(t.mergeBody, ret)
	}
}

func (t *TryStmt[T]) SetError(name string) {
	t.ErrorName = name
}

func (t *TryStmt[T]) AddCache(build func(ScopedVersionedTableIF[T]) ScopedVersionedTableIF[T]) {
	t.AddCacheEx(build, nil)
}

func (t *TryStmt[T]) AddCacheEx(build func(ScopedVersionedTableIF[T]) ScopedVersionedTableIF[T], isReachable func() bool) {
	catchBody := t.global.CreateSubScope()
	catchHandler := t.mergeHandler
	if t.catchMerge != nil {
		catchHandler = t.catchMerge
	}
	var catchSources []ScopedVersionedTableIF[T]
	if len(t.throwScopes) > 0 {
		catchSources = append(catchSources, t.throwScopes...)
		if !t.strictExits && !utils.IsNil(t.tryBody) {
			catchSources = append(catchSources, t.tryBody)
		}
	} else if !utils.IsNil(t.tryBody) {
		catchSources = append(catchSources, t.tryBody)
	}
	if len(catchSources) > 0 {
		catchBody.Merge(
			true, true,
			catchHandler,
			catchSources...,
		)
	}
	catchBody.CreateVariable(t.ErrorName, true)
	catchEndBody := build(catchBody)
	if !t.strictExits || isReachable == nil || isReachable() {
		t.mergeBody = append(t.mergeBody, catchEndBody)
	}
}

func (t *TryStmt[T]) CreateFinally() ScopedVersionedTableIF[T] {
	t.finalBody = t.global.CreateSubScope()
	return t.finalBody
}

func (t *TryStmt[T]) SetFinal(build func() ScopedVersionedTableIF[T]) {
	sources := t.mergeBody
	if t.hasCustomFin {
		sources = t.finallyScopes
	}
	if len(sources) > 0 {
		t.finalBody.Merge(
			false, true, t.mergeHandler,
			sources...,
		)
	}
	ret := build()
	t.finalBody = ret
}

func (t *TryStmt[T]) Build() ScopedVersionedTableIF[T] {
	/*
		global
			try
				body
			catch
				...
			finally // option
				...
		end
	*/
	end := t.global.CreateSubScope()
	if t.finalBody != nil {
		end.CoverBy(t.finalBody)
	} else if len(t.mergeBody) > 0 {
		end.Merge(
			false, true, t.mergeHandler,
			t.mergeBody...,
		)
	}
	return end
}

type SwitchStmt[T versionedValue] struct {
	global           ScopedVersionedTableIF[T]
	condition        ScopedVersionedTableIF[T]
	mergeToSwitchEnd []ScopedVersionedTableIF[T]
	mergeToNextBody  ScopedVersionedTableIF[T]
	AutoBreak        bool
}

func NewSwitchStmt[T versionedValue](global ScopedVersionedTableIF[T], AutoBreak bool) *SwitchStmt[T] {
	return &SwitchStmt[T]{
		global:    global,
		AutoBreak: AutoBreak,
	}
}

func (s *SwitchStmt[T]) Break(from ScopedVersionedTableIF[T]) {
	// do nothing
	s.mergeToSwitchEnd = append(s.mergeToSwitchEnd, from)
}

func (s *SwitchStmt[T]) Continue(from ScopedVersionedTableIF[T]) {
	// do nothing
}

func (s *SwitchStmt[T]) FallThough(from ScopedVersionedTableIF[T]) {
	// do nothing
	s.mergeToNextBody = from
}

func (s *SwitchStmt[T]) BuildBody(
	body func(ScopedVersionedTableIF[T]) (ScopedVersionedTableIF[T], ScopedVersionedTableIF[T]),
	merge func(string, []T) T,
	fallthroughOnly ...bool,
) {
	sub := s.condition.CreateSubScope()
	if s.mergeToNextBody != nil {
		if len(fallthroughOnly) > 0 && fallthroughOnly[0] {
			sub.CoverBy(s.mergeToNextBody)
		} else {
			sub.Merge(true, false, merge, s.mergeToNextBody)
		}
		s.mergeToNextBody = nil
	}
	retBody, retSvt := body(sub)
	// Materialize the case end as a CoverBy shadow. The shadow keeps the
	// variables visible from the condition scope, so both the fallthrough
	// chain and the switch join can read this arm's assignments. Merging the
	// live body scope instead loses the arm when it falls out of the switch
	// without a break.
	endSvt := s.condition.CreateSubScope()
	endSvt.CoverBy(retSvt)
	endBody := endSvt.CreateShadowScope()
	endBody.CoverBy(retBody)

	if s.AutoBreak { // if this switch fall through, then merge to next body
		// if switch default break to switch end
		if s.mergeToNextBody == nil {
			// if not write FallThough, then merge to switch end
			s.mergeToSwitchEnd = append(s.mergeToSwitchEnd, endBody)
		}
	} else {
		length := len(s.mergeToSwitchEnd)
		if length == 0 || s.mergeToSwitchEnd[length-1].GetParent() != retSvt {
			s.mergeToNextBody = endBody
		}
	}
}

func (s *SwitchStmt[T]) BuildCondition(
	body func(ScopedVersionedTableIF[T]) ScopedVersionedTableIF[T],
) ScopedVersionedTableIF[T] {
	sub := s.global.CreateShadowScope()
	s.condition = sub
	return body(sub)
}

func (s *SwitchStmt[T]) BuildConditionWithoutExprsion() {
	sub := s.global.CreateShadowScope()
	s.condition = sub
}

func (s *SwitchStmt[T]) Build(merge func(string, []T) T) ScopedVersionedTableIF[T] {
	endc := s.condition.CreateShadowScope()
	if s.AutoBreak {
		// if switch default break to switch end
		// just merge
		endc.Merge(
			false, true,
			merge,
			s.mergeToSwitchEnd...,
		)
	} else {
		DefaultBody := s.mergeToNextBody
		if DefaultBody != nil {
			s.mergeToSwitchEnd = append(s.mergeToSwitchEnd, DefaultBody)
		}
		switch len(s.mergeToSwitchEnd) {
		case 0:
		case 1:
			// has default, no break, just cover by default
			endc.CoverBy(s.mergeToSwitchEnd[0])
		default:
			endc.Merge(false, true, merge, s.mergeToSwitchEnd...)
		}
	}

	// BuildSyntaxBlock(global ScopedVersionedTableIF[T], buildBody func(ScopedVersionedTableIF[T]) ScopedVersionedTableIF[T])
	end := s.global.CreateShadowScope()
	end.CoverBy(endc)
	return end
}

type GotoStmt[T versionedValue] struct {
	enter ScopedVersionedTableIF[T]
	_goto ScopedVersionedTableIF[T]
}

func NewGotoStmt[T versionedValue](enter ScopedVersionedTableIF[T], _goto ScopedVersionedTableIF[T]) *GotoStmt[T] {
	return &GotoStmt[T]{
		enter: enter,
		_goto: _goto,
	}
}

func (s *GotoStmt[T]) Build(merge func(string, []T) T) ScopedVersionedTableIF[T] {
	parent := s._goto.GetParent()
	end := parent.CreateShadowScope()
	end.Merge(
		false, true,
		merge,
		s._goto,
		s.enter,
	)
	s._goto.CoverBy(end)
	return s._goto
}

func (s *GotoStmt[T]) Break(from ScopedVersionedTableIF[T]) {
	// do nothing
}

func (s *GotoStmt[T]) Continue(from ScopedVersionedTableIF[T]) {
	// do nothing
}

func (s *GotoStmt[T]) FallThough(from ScopedVersionedTableIF[T]) {
	// do nothing
}

type LabelBlockStmt[T versionedValue] struct {
	enter        ScopedVersionedTableIF[T]
	name         string
	labeledBlock ScopedVersionedTableIF[T]

	MergeToEnd []ScopedVersionedTableIF[T]
}

func NewLabelBlockStmt[T versionedValue](enter ScopedVersionedTableIF[T], name string) *LabelBlockStmt[T] {
	l := &LabelBlockStmt[T]{
		enter: enter,
		name:  name,
	}
	l.labeledBlock = l.enter.CreateSubScope()
	return l
}

// SetLabelBlock sets the block content for the LabelBlockStmt.
func (l *LabelBlockStmt[T]) SetLabelBlock(f func(ScopedVersionedTableIF[T]) ScopedVersionedTableIF[T]) {
	l.labeledBlock = f(l.labeledBlock)
}

func (l *LabelBlockStmt[T]) Build(mergeEnd MergeHandle[T]) ScopedVersionedTableIF[T] {
	end := l.enter.CreateShadowScope()

	if len(l.MergeToEnd) > 0 {
		end.Merge(
			false, true,
			mergeEnd,
			l.MergeToEnd...,
		)
	} else {
		end.CoverBy(l.labeledBlock)
	}

	return end
}

func (l *LabelBlockStmt[T]) Break(from ScopedVersionedTableIF[T]) {
	l.MergeToEnd = append(l.MergeToEnd, from)
}

func (l *LabelBlockStmt[T]) Continue(from ScopedVersionedTableIF[T]) {
}

func (l *LabelBlockStmt[T]) FallThough(from ScopedVersionedTableIF[T]) {
}

type LabelStmt[T versionedValue] struct {
	enter ScopedVersionedTableIF[T]
	name  string
}

func NewLabelStmt[T versionedValue](enter ScopedVersionedTableIF[T]) *LabelStmt[T] {
	return &LabelStmt[T]{
		enter: enter,
	}
}

func (s *LabelStmt[T]) SetName(name string) {
	s.name = name
}

func (s *LabelStmt[T]) GetName() string {
	return s.name
}

func (s *LabelStmt[T]) Build() ScopedVersionedTableIF[T] {
	return s.enter
}

func (s *LabelStmt[T]) Break(from ScopedVersionedTableIF[T]) {
	// do nothing
}

func (s *LabelStmt[T]) Continue(from ScopedVersionedTableIF[T]) {
	// do nothing
}

func (s *LabelStmt[T]) FallThough(from ScopedVersionedTableIF[T]) {
	// do nothing
}
