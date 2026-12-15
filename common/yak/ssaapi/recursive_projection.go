package ssaapi

import (
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// Tail calls can describe an unbounded formal path such as p.next.next.
// Walk the concrete argument instead. Top definitions and bottom uses
// consume the same call-time field reads, including intermediate users.
type projectedInput struct {
	value  ssa.Value
	at     ssa.Value // terminal return or consumer call
	member *ssa.ParameterMember
}

type readAction struct {
	keys   []ssa.Value // leaf first
	at     ssa.Value
	member *ssa.ParameterMember
}

type readState struct {
	function int64
	slot     int
}

type tailRead struct {
	fn       *ssa.Function
	slot     int
	fields   []readAction
	recur    *ssa.Return
	advance  *ssa.Call
	next     *ssa.Function
	nextSlot int
	path     []ssa.Value
}

// The shortcut applies to concrete symbol reachability. A caller asking
// for custom hooks, tracing, or alias semantics needs the ordinary walk.
func (a *AnalyzeContext) canProjectReads(call *ssa.Call) bool {
	c := a.config
	if c == nil || len(c.symbolTargets) == 0 || len(c.symbolTargets) > dataflowValueLimit ||
		c.programOverLay != nil || c.explicitDepth || len(c.HookEveryNode) != 0 || c.memoryAlias ||
		c.structBound != nil || a.transfer != nil || a.direct == TopDefAnalysis && a.CurrentObjectStack() != nil {
		return false
	}
	return call != nil && !call.Async && !call.IsEllipsis && !call.IsObject() && !call.IsMember() && len(call.Args) > 0 && len(call.Args) <= dataflowValueLimit
}

type readEntry struct {
	at      *ssa.Call
	root    *ssa.Function
	obj     ssa.Value
	slot    int
	capture int64
	numbers map[int64]int64
}

func (a *AnalyzeContext) readEntry(call *ssa.Call) *readEntry {
	if !a.canProjectReads(call) {
		return nil
	}
	root := a.projectionCallee(call)
	if root == nil || len(call.Args) != len(root.Params) || len(root.ParameterMembers) == 0 || len(root.Return) == 0 || ssa.SameValue(root, call.GetFunc()) {
		return nil
	}
	e := &readEntry{at: call, root: root, slot: -1, numbers: make(map[int64]int64)}
	for i, id := range call.Args {
		v, ok := a.getResolvedValue(call, id)
		if !ok || v == nil || v.Masked() {
			return nil
		}
		if _, made := ssa.ToMake(v); made {
			if e.obj != nil || v.GetId() >= call.GetId() {
				return nil
			}
			e.obj, e.slot = v, i
		} else if n, ok := readInteger(v, e.numbers); ok {
			e.numbers[root.Params[i]] = n
		} else if p, ok := ssa.ToParameter(v); !ok || p.IsFreeValue || p.GetDefault() != nil {
			return nil
		}
	}
	if e.obj != nil {
		return e
	}
	// A bound method may forward the receiver from its lexical binding.
	if len(root.FreeValues) != 1 {
		return nil
	}
	for _, id := range root.FreeValues {
		raw, _ := a.getResolvedValue(root, id)
		p, ok := ssa.ToParameter(raw)
		if !ok || !p.IsFreeValue || p.Masked() {
			return nil
		}
		actual := call.Binding[p.GetName()]
		if actual <= 0 || actual >= call.GetId() {
			return nil
		}
		v, ok := a.getResolvedValue(call, actual)
		if !ok || v == nil || v.Masked() {
			return nil
		}
		if _, made := ssa.ToMake(v); !made {
			return nil
		}
		e.obj, e.capture = v, p.GetId()
	}
	return e
}

type readPlanner struct {
	a     *AnalyzeContext
	site  *Value
	entry *readEntry
}

func (p *readPlanner) account() bool {
	if p.a.getContext().Err() != nil {
		p.a.interrupted(DataflowCancelled)
		p.a.reachedDepthLimited = true
		return false
	}
	p.a.enterRecursive()
	if p.a.IsRecursiveLimit() {
		p.a.interrupted(DataflowVisitLimit)
		p.a.reachedDepthLimited = true
		return false
	}
	if p.a.config.workBudget != nil && p.a.config.workBudget.EnterWork() {
		p.a.interrupted(DataflowWorkLimit)
		p.a.reachedDepthLimited = true
		return false
	}
	return true
}

func (a *AnalyzeContext) recursiveReadSet(site *Value, call *ssa.Call) ([]projectedInput, bool) {
	entry := a.readEntry(call)
	if entry == nil {
		return nil, false
	}
	planner := &readPlanner{a: a, site: site, entry: entry}
	plans := planner.plan()
	if len(plans) == 0 {
		return nil, a.reachedDepthLimited
	}
	values, solved := planner.walk(plans)
	if !solved && !a.reachedDepthLimited {
		// The recursive edge was established but a projection was ambiguous.
		// Keep any evidence the general search finds and report its limits.
		a.interrupted(DataflowUnresolvedProjection)
	}
	return values, solved || a.reachedDepthLimited
}

func (p *readPlanner) plan() map[readState]*tailRead {
	plans := make(map[readState]*tailRead)
	for fn, slot := p.entry.root, p.entry.slot; ; {
		state := readState{fn.GetId(), slot}
		if plans[state] != nil {
			break
		}
		if len(plans) >= dataflowValueLimit || fn.IsExtern() || len(fn.SideEffects) != 0 ||
			fn.VariadicParameterIndex() >= 0 || len(fn.Return) == 0 || len(fn.Return) > dataflowValueLimit ||
			len(fn.Params) <= slot || len(fn.Params) > dataflowValueLimit || !p.account() {
			return nil
		}
		r := &tailRead{fn: fn, slot: slot}
		for _, id := range fn.Return {
			if !p.readReturn(r, id) {
				return nil
			}
		}
		if r.next == nil {
			return nil
		}
		plans[state] = r
		fn, slot = r.next, r.nextSlot
	}
	// Only inspect the bodies after confirming a recursive chain.
	state := readState{p.entry.root.GetId(), p.entry.slot}
	for i := 0; i < len(plans); i++ {
		r := plans[state]
		if len(virtualImplementations(r.fn)) > 0 || !p.consumers(r) {
			return nil
		}
		if !r.resolveDeferred() {
			p.a.interrupted(DataflowUnresolvedProjection)
			return nil
		}
		state = readState{r.next.GetId(), r.nextSlot}
	}
	return plans
}

func (p *readPlanner) readReturn(r *tailRead, id int64) bool {
	a := p.a
	raw, ok := a.getResolvedValue(r.fn, id)
	if !ok || raw == nil || a.excludedByGuard(raw) || !p.account() {
		return false
	}
	ret, ok := ssa.ToReturn(raw)
	if !ok || len(ret.Results) != 1 {
		return false
	}
	value, ok := a.getResolvedValue(r.fn, ret.Results[0])
	if !ok || value == nil || value.Masked() {
		return false
	}
	if unary, ok := ssa.ToUnOp(value); ok {
		if unary.Message > 0 {
			return false
		}
		x, ok := a.getResolvedValue(unary, unary.X)
		if !ok || x == nil || x.GetOpcode() != ssa.SSAOpcodeParameterMember {
			return false
		}
		value = x
	}
	if op, ok := ssa.ToBinOp(value); ok {
		x, xok := a.getResolvedValue(op, op.X)
		y, yok := a.getResolvedValue(op, op.Y)
		if !xok || !yok || x == nil || y == nil {
			return false
		}
		if ssa.IsConstInst(x) {
			x, y = y, x
		}
		if _, ok := ssa.ToParameterMember(x); !ok || !a.unmatchedLiteral(p.site.NewValue(y)) {
			return false
		}
		value = x
	}
	switch v := value.Self().(type) {
	case *ssa.ConstInst:
		return v.Origin == 0 && !v.IsMember()
	case *ssa.ParameterMember:
		return r.addField(v, ret)
	case *ssa.Call:
		if r.advance != nil || v.Async || v.IsEllipsis || v.IsMember() || v.IsObject() {
			return false
		}
		r.advance, r.recur = v, ret
		return p.continuation(r)
	}
	return false
}

func (r *tailRead) addField(pm *ssa.ParameterMember, at ssa.Value) bool {
	slot, keys := memberPath(r.fn, pm)
	if slot < 0 || slot != r.slot || len(keys) == 0 || len(keys) > dataflowValueLimit || len(r.fields) >= dataflowValueLimit {
		return false
	}
	r.fields = append(r.fields, readAction{keys, at, pm})
	return true
}

func (p *readPlanner) continuation(r *tailRead) bool {
	call := r.advance
	next := p.a.projectionCallee(call)
	if next == nil || len(next.Params) != len(call.Args) || len(call.Args) > dataflowValueLimit {
		return false
	}
	for n, id := range call.Args {
		v, ok := p.a.getResolvedValue(call, id)
		if !ok || v == nil || v.Masked() {
			return false
		}
		if member, ok := ssa.ToParameterMember(v); ok {
			slot, keys := memberPath(r.fn, member)
			if slot != r.slot || slot < 0 || len(keys) == 0 || len(keys) > dataflowValueLimit || r.next != nil {
				return false
			}
			r.next, r.nextSlot, r.path = next, n, keys
		} else if arg, ok := ssa.ToParameter(v); ok && (r.slot >= 0 && arg.GetId() == r.fn.Params[r.slot] || r.slot < 0 && arg.GetId() == p.entry.capture && ssa.SameValue(r.fn, p.entry.root)) {
			if r.next != nil {
				return false
			}
			r.next, r.nextSlot = next, n
		} else if v.IsObject() || v.IsMember() {
			return false
		}
	}
	return r.next != nil
}

// A symbolic call stores a position, never a synthesized chain of
// definitions. Recover the selector from the actual passed at this step.
func (r *tailRead) resolveDeferred() bool {
	if !r.advance.HasDeferredMembers() {
		return true
	}
	if !ssa.SameValue(r.fn, r.next) || r.nextSlot != r.slot || r.slot < 0 {
		return false
	}
	for i, field := range r.fields {
		index := field.member.FormalParameterIndex
		if !r.advance.IsDeferredMember(index) {
			continue
		}
		actual, path, ok := r.advance.DeferredMemberRead(index)
		if !ok || actual == nil || len(path) == 0 {
			return false
		}
		if actual.GetId() != r.advance.Args[r.slot] {
			// A materialized prefix may already select a child of the actual.
			pm, ok := ssa.ToParameterMember(actual)
			if !ok {
				return false
			}
			slot, full := memberPath(r.fn, pm)
			if slot != r.slot || len(full) < len(r.path) {
				return false
			}
			prefix := len(full) - len(r.path)
			if !sameReadPath(full[prefix:], r.path) {
				return false
			}
			path = append(path, full[:prefix]...)
		}
		if !sameReadPath(path, field.keys) {
			return false
		}
		r.fields[i].keys = path
	}
	return true
}

func sameReadPath(x, y []ssa.Value) bool {
	if len(x) != len(y) {
		return false
	}
	for i, key := range x {
		if !ssa.IsConstInst(key) || !ssa.IsConstInst(y[i]) || ssa.GetKeyString(key) != ssa.GetKeyString(y[i]) {
			return false
		}
	}
	return true
}

// A field may feed an independent consumer before recursion. If another
// call can change the receiver or feed the result, use normal traversal.
func (p *readPlanner) consumers(r *tailRead) bool {
	if len(r.fn.Blocks) > dataflowValueLimit {
		return false
	}
	visited := make(map[int64]bool)
	for _, bid := range r.fn.Blocks {
		raw, ok := r.fn.GetInstructionById(bid)
		if !ok {
			return false
		}
		block, ok := ssa.ToBasicBlock(raw)
		if !ok || len(block.Insts) > dataflowValueLimit {
			return false
		}
		for _, id := range block.Insts {
			if !p.account() {
				return false
			}
			if id == r.advance.GetId() {
				continue
			}
			ins, ok := r.fn.GetInstructionById(id)
			if !ok {
				return false
			}
			user, ok := ssa.ToCall(ins)
			if !ok {
				continue
			}
			if len(user.Args) != 1 || user.HasUsers() || user.IsEllipsis || user.Async || len(user.Binding) != 0 || len(user.ArgMember) != 0 {
				return false
			}
			value, _ := p.a.getResolvedValue(user, user.Args[0])
			pm, ok := ssa.ToParameterMember(value)
			if !ok || !r.addField(pm, user) {
				return false
			}
			if p.a.direct == BottomUseAnalysis {
				visited[user.GetId()] = true
			}
		}
	}
	for id := range p.a.config.symbolTargets {
		if id.ID == r.fn.GetId() {
			return false
		}
		if v, ok := r.fn.GetInstructionById(id.ID); ok && v != nil && ssa.SameValue(v.GetFunc(), r.fn) && !visited[id.ID] {
			return false
		}
	}
	return true
}

func (a *AnalyzeContext) projectionCallee(call *ssa.Call) *ssa.Function {
	raw, ok := a.getResolvedValue(call, call.Method)
	if !ok || raw == nil || raw.Masked() {
		return nil
	}
	if p, ok := ssa.ToParameter(raw); ok && p.IsFreeValue {
		if id := call.Binding[p.GetName()]; id > 0 && id != p.GetId() {
			if next, ok := a.getResolvedValue(call, id); ok && next != nil {
				return a.lexicalFunction(next)
			}
			return nil
		}
	}
	if fn := a.lexicalFunction(raw); fn != nil {
		return fn
	}
	if ref, ok := ssa.ToFunction(raw.GetReference()); ok {
		return ref
	}
	if call.GetProgram() != nil && call.GetProgram().Language == ssaconfig.GO && len(call.Args) > 0 && raw.IsMember() {
		if t, ok := ssa.ToFunctionType(raw.GetType()); ok && t.HasReceiver() {
			return t.This
		}
	}
	return nil
}

// Some frontends resolve a recursive reference after binding its arguments,
// so the call may have no deferred positions even though it reads fields.
func (a *AnalyzeContext) recursiveFieldCall(call *ssa.Call) bool {
	if len(call.Args) == 0 {
		return false
	}
	fn := call.GetFunc()
	if fn == nil || len(fn.ParameterMembers) == 0 || call.Method != fn.GetId() && !ssa.SameValue(a.projectionCallee(call), fn) {
		return false
	}
	// Positional arguments are modeled as flat reads of a rest parameter.
	// Repacking this vector on each call cannot grow a field path. Nested
	// selectors and unresolved rest arguments still need an interruption.
	slot := fn.VariadicParameterIndex()
	if len(fn.ParameterMembers) > dataflowValueLimit {
		return true
	}
	if slot < 0 {
		return !a.onlyLiteralExits(fn, call)
	}
	_, packed := call.PackedVariadic(slot)
	for _, id := range fn.ParameterMembers {
		raw, _ := a.getResolvedValue(fn, id)
		member, ok := ssa.ToParameterMember(raw)
		if !ok || member.MemberCallKind != ssa.ParameterMemberCall || member.MemberCallObjectIndex != slot {
			return true
		}
		if !packed {
			if _, ok := call.FlatVariadicMember(member); !ok {
				return true
			}
		}
	}
	return false
}

// A recursive call may only use a selector to advance a cursor. After
// an unconditional overwrite, all other exits can be constant. In this
// case no unresolved field reaches a result or a separate field user.
// This proof only controls the diagnostic. The general walk still runs.
func (a *AnalyzeContext) onlyLiteralExits(fn *ssa.Function, call *ssa.Call) bool {
	if a.config == nil || len(a.config.symbolTargets) == 0 || len(fn.Return) < 2 || len(fn.Return) > dataflowValueLimit {
		return false
	}
	base, recursive := false, false
	for _, id := range fn.Return {
		raw, _ := a.getResolvedValue(fn, id)
		ret, ok := ssa.ToReturn(raw)
		if !ok || len(ret.Results) != 1 {
			return false
		}
		if ret.Results[0] == call.GetId() {
			recursive = true
			continue
		}
		value, _ := a.getResolvedValue(fn, ret.Results[0])
		if !literalFieldStore(value) {
			return false
		}
		base = true
	}
	if !base || !recursive {
		return false
	}
	for _, id := range fn.ParameterMembers {
		v, _ := a.getResolvedValue(fn, id)
		member, ok := ssa.ToParameterMember(v)
		if !ok || member.Masked() {
			return false
		}
		users, complete := member.UsersWithinLimit(1)
		if !complete {
			return false
		}
		for _, u := range users {
			if u == nil || u.GetId() != call.GetId() {
				return false
			}
		}
	}
	return true
}
