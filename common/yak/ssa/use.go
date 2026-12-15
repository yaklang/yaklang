package ssa

import (
	"fmt"

	"github.com/samber/lo"
	"github.com/yaklang/yaklang/common/utils"
)

// Helper functions
func filterNilValue(v Value) bool {
	return v != nil
}

func ReplaceAllValue(v Value, to Value) {
	ReplaceValue(v, to, func(i Instruction) bool { return false })
}

func replaceBlueprintFieldReference(fields *blueprintMemberMap, from Value, to Value) {
	if !utils.IsNil(from) {
		fields.replaceID(from.GetId(), to)
	}
}

func replaceProgramBlueprintReference(prog *Program, from Value, to Value) {
	if prog == nil || utils.IsNil(from) {
		return
	}
	fromID := from.GetId()
	replaceBlueprint := func(bp *Blueprint) {
		if bp == nil {
			return
		}
		bp.NormalMember.replaceID(fromID, to)
		bp.StaticMember.replaceID(fromID, to)
		bp.ConstValue.replaceID(fromID, to)
	}
	for _, name := range prog.Blueprint.Keys() {
		bp, _ := prog.Blueprint.Get(name)
		replaceBlueprint(bp)
	}
	replaceBlueprint(prog.GlobalVariablesBlueprint)
}

func replaceStoredMemberReference(variable *Variable, from Value, to Value) {
	if variable == nil || !variable.IsMemberCall() {
		return
	}
	obj, key := variable.GetMemberCall()
	if utils.IsNil(obj) || utils.IsNil(key) {
		return
	}

	// Retarget only writes which actually stored this value. The lexical
	// variable can outlive its original key, and a subsequent assignment to
	// the same slot must stay last.
	obj.getAnValue().rewriteMember(from.GetId(), to.GetId())
}

func ReplaceValue(v Value, to Value, skip func(Instruction) bool) {
	if utils.IsNil(v) || utils.IsNil(to) {
		return
	}
	var owner *Program
	defer func() {
		if r := recover(); r != nil {
			owner.RecordCompileDiagnostic("internal", "", fmt.Sprintf("replace value: %v", r))
			log.Errorf("=============================\n"+"replace value panic: %v", r)
		}
	}()
	owner = v.GetProgram()
	source := v.getAnValue()
	if source == nil || source == to.getAnValue() {
		return
	}

	if v.GetOpcode() == SSAOpcodePhi {
		if phi, ok := ToPhi(v); ok {
			phi.replaceLoopBindings(to)
		}
	}
	// Replay the immutable snapshot in binding order. A map iteration can
	// change the last alias on the replacement and the owner of later reads.
	for _, variable := range source.getVariablesMap().Values() {
		// TODO: handler variable replace value
		variable.Replace(v, to)
		replaceStoredMemberReference(variable, v, to)
		// variable = to
		to.AddVariable(variable)
		owner.SetInstructionWithName(variable.GetName(), to)
	}
	replaceProgramBlueprintReference(owner, v, to)

	deleteInst := make([]User, 0)
	invalidUsers := make([]User, 0) // 记录不再使用 v 的 users（如 Phi 节点）
	for _, user := range v.GetUsers() {
		if skip(user) {
			continue
		}

		keyUse := false
		if obj, ok := user.(Value); ok {
			keyUse = obj.getAnValue().rebindKey(v.GetId(), to.GetId())
		}
		// Check whether user still references v. Prefer inspecting raw ID slots
		// directly to avoid GetExs instruction resolution / lazy-load overhead
		// on known instruction types, falling back to GetValues() otherwise.
		if user.HasValues() {
			found, checked := userHasRawOperandID(user, v.GetId())
			if !checked {
				values := user.GetValues()
				for _, val := range values {
					if val.GetId() == v.GetId() {
						found = true
						break
					}
				}
			}
			if !found {
				// 指令不再使用 v，记录为无效 user
				if keyUse {
					to.AddUser(user)
				}
				invalidUsers = append(invalidUsers, user)
				continue
			}
		}

		user.ReplaceValue(v, to)

		to.AddUser(user)
		deleteInst = append(deleteInst, user)
	}
	// 移除不再使用 v 的无效 users 与已替换的 users
	totalRemove := len(invalidUsers) + len(deleteInst)
	if BatchRemoveUsersEnabled && totalRemove > 1 {
		removeIDs := make([]int64, 0, totalRemove)
		for _, invalidUser := range invalidUsers {
			log.Debugf("removing invalid user: value %s (id=%d) is no longer used by user %s (id=%d)", v.GetVerboseName(), v.GetId(), invalidUser.GetVerboseName(), invalidUser.GetId())
			removeIDs = append(removeIDs, invalidUser.GetId())
		}
		for _, user := range deleteInst {
			removeIDs = append(removeIDs, user.GetId())
		}
		source.RemoveUsersByID(removeIDs)
	} else {
		for _, invalidUser := range invalidUsers {
			log.Debugf("removing invalid user: value %s (id=%d) is no longer used by user %s (id=%d)", v.GetVerboseName(), v.GetId(), invalidUser.GetVerboseName(), invalidUser.GetId())
			v.RemoveUser(invalidUser)
		}
		for _, user := range deleteInst {
			v.RemoveUser(user)
		}
	}
	v.RefreshString()
	to.RefreshString()
}

// userHasRawOperandID checks known instruction operand ID slots without
// materializing Value objects through GetExs.
func userHasRawOperandID(u User, targetID int64) (found bool, checked bool) {
	switch ins := u.(type) {
	case *Phi:
		for _, id := range ins.Edge {
			if id == targetID {
				return true, true
			}
		}
		return false, true
	case *BinOp:
		return ins.X == targetID || ins.Y == targetID, true
	case *UnOp:
		return ins.X == targetID || ins.Message == targetID, true
	case *Return:
		for _, id := range ins.Results {
			if id == targetID {
				return true, true
			}
		}
		return false, true
	case *If:
		return ins.Cond == targetID, true
	case *Switch:
		if ins.Cond == targetID {
			return true, true
		}
		for _, lbl := range ins.Label {
			if lbl.Value == targetID {
				return true, true
			}
		}
		return false, true
	case *TypeCast:
		return ins.Value == targetID, true
	case *SideEffect:
		return ins.Value == targetID || ins.CallSite == targetID, true
	case *Assert:
		return ins.Cond == targetID || ins.MsgValue == targetID, true
	case *Panic:
		return ins.Info == targetID, true
	case *Next:
		return ins.Iter == targetID, true
	case *Make:
		return ins.Len == targetID || ins.Cap == targetID ||
			ins.low == targetID || ins.high == targetID ||
			ins.step == targetID || ins.parentI == targetID, true
	case *Loop:
		return ins.Init == targetID || ins.Cond == targetID ||
			ins.Step == targetID || ins.Key == targetID, true
	case *Call:
		if ins.Method == targetID {
			return true, true
		}
		for _, id := range ins.Args {
			if id == targetID {
				return true, true
			}
		}
		for _, id := range ins.Binding {
			if id == targetID {
				return true, true
			}
		}
		for _, id := range ins.ArgMember {
			if id == targetID {
				return true, true
			}
		}
		return false, true
	default:
		return false, false
	}
}

// ----------- Function
func (f *Function) HasValues() bool   { return false }
func (f *Function) GetValues() Values { return nil }

// ----------- BasicBlock
func (b *BasicBlock) HasValues() bool   { return false }
func (b *BasicBlock) GetValues() Values { return nil }

// A use list contains a user only once, even when several operands or
// incoming control-flow edges refer to the same value. Preserve the slots
// and their order when folding the old definition away.
func replaceOperandIDs(ids []int64, from, to int64) bool {
	found := false
	for i, id := range ids {
		if id == from {
			ids[i] = to
			found = true
		}
	}
	return found
}

func replaceOperandFields(from, to int64, fields ...*int64) bool {
	found := false
	for _, field := range fields {
		if *field == from {
			*field = to
			found = true
		}
	}
	return found
}

// ----------- Phi
func (p *Phi) HasValues() bool   { return true }
func (p *Phi) GetValues() Values { return p.GetValuesByIDs(p.Edge) }

func (p *Phi) ReplaceValue(v Value, to Value) {
	if !replaceOperandIDs(p.Edge, v.GetId(), to.GetId()) {
		log.Warnf("phi not use this value")
		return
	}
	p.markPersistenceDirty()
}

func (p *Phi) GetControlFlowConditions() []Value {
	if p == nil {
		return nil
	}
	if p.CFGEntryBasicBlock <= 0 {
		return nil
	}

	inst, ok := p.GetInstructionById(p.CFGEntryBasicBlock)
	if !ok {
		log.Warnf("phi's cfg block enter is not a valid instruction")
		return nil
	}
	block, ok := ToBasicBlock(inst)
	if !ok {
		log.Warnf("phi's cfg block enter is not a valid *BasicBlock")
		return nil
	}
	relative, ok := block.IsCFGEnterBlock()
	if !ok {
		return nil
	}
	return lo.FilterMap(relative, func(ins Instruction, i int) (Value, bool) {
		switch ret := ins.(type) {
		case *If:
			val, ok := p.GetValueById(ret.Cond)
			return val, ok
		default:
			result, ok := ret.(Value)
			if ok {
				return result, true
			}
			return nil, false
		}
	})
}

// / ---- extern lib
func (e *ExternLib) HasValues() bool { return len(GetMemberPairs(e)) > 0 }
func (e *ExternLib) GetValues() Values {
	pairs := GetMemberPairs(e)
	ret := make(Values, 0, len(pairs))
	seen := make(map[int64]struct{}, len(pairs))
	for _, pair := range pairs {
		if !utils.IsNil(pair.Member) {
			if _, ok := seen[pair.Member.GetId()]; ok {
				continue
			}
			seen[pair.Member.GetId()] = struct{}{}
			ret = append(ret, pair.Member)
		}
	}
	return ret
}
func (e *ExternLib) ReplaceValue(v Value, to Value) {
	e.rewriteMember(v.GetId(), to.GetId())
}

// // ----------- param
func (p *Parameter) HasValues() bool   { return false }
func (p *Parameter) GetValues() Values { return nil }

func (p *ParameterMember) HasValues() bool   { return false }
func (p *ParameterMember) GetValues() Values { return nil }

// ----------- ConstInst
func (c *ConstInst) HasValues() bool {
	return c.Origin > 0
}

func (c *ConstInst) GetValues() Values {
	if c.Origin > 0 {
		val, ok := c.GetValueById(c.Origin)
		if ok {
			return val.GetValues()
		}
	}
	return nil
}

func (c *ConstInst) ReplaceValue(v Value, to Value) {
	defer c.markPersistenceDirty()
	if c.Origin > 0 {
		user, ok := c.GetUsersByID(c.Origin)
		if ok {
			user.ReplaceValue(v, to)
		}
	}
}

// ----------- undefined
func (u *Undefined) HasValues() bool   { return false }
func (u *Undefined) GetValues() Values { return nil }

// ----------- BinOp
func (b *BinOp) HasValues() bool   { return true }
func (b *BinOp) GetValues() Values { return b.GetValuesByIDs([]int64{b.X, b.Y}) }

func (b *BinOp) ReplaceValue(v Value, to Value) {
	if !replaceOperandFields(v.GetId(), to.GetId(), &b.X, &b.Y) {
		panic("BinOp not use this value")
	}
	b.markPersistenceDirty()
}

// ----------- UnOp
func (n *UnOp) HasValues() bool { return true }
func (n *UnOp) GetValues() Values {
	if n.Message > 0 {
		return n.GetValuesByIDs([]int64{n.X, n.Message})
	}
	return n.GetValuesByIDs([]int64{n.X})
}

func (u *UnOp) ReplaceValue(v Value, to Value) {
	defer u.markPersistenceDirty()
	if !replaceOperandFields(v.GetId(), to.GetId(), &u.X, &u.Message) {
		panic("UnOp not use this value")
	}
}

// ----------- Call
func (c *Call) HasValues() bool { return true }
func (c *Call) GetValues() Values {
	ret := make(Values, 0, len(c.Args)+len(c.ArgMember)+len(c.Binding)+1)
	if method, ok := c.GetValueById(c.Method); ok {
		ret = append(ret, method)
	}
	ret = append(ret, c.GetValuesByIDs(c.Args)...)
	ret = append(ret, c.GetValuesByIDs(c.ArgMember)...)
	for _, v := range c.Binding {
		if val, ok := c.GetValueById(v); ok {
			ret = append(ret, val)
		}
	}
	return ret
}

func (c *Call) ReplaceValue(v Value, to Value) {
	fromID := v.GetId()
	toID := to.GetId()
	defer c.markPersistenceDirty()
	if c.Method == fromID {
		c.Method = toID
		c.handlerObjectMethod()
		c.handleCalleeFunction()
		c.handlerReturnType()
	}
	for index, id := range c.Args {
		if id == fromID {
			c.Args[index] = toID
		}
	}
	for index, id := range c.ArgMember {
		if id == fromID {
			c.ArgMember[index] = toID
		}
	}
	for name, id := range c.Binding {
		if id == fromID {
			c.Binding[name] = toID
		}
	}
}

// ------------ SideEffect
func (s *SideEffect) HasValues() bool   { return true }
func (s *SideEffect) GetValues() Values { return s.GetValuesByIDs([]int64{s.CallSite, s.Value}) }
func (s *SideEffect) ReplaceValue(v Value, to Value) {
	if !replaceOperandFields(v.GetId(), to.GetId(), &s.CallSite, &s.Value) {
		panic("SideEffect not use this value")
	}
	s.markPersistenceDirty()
}

// ----------- Return
func (r *Return) HasValues() bool   { return true }
func (r *Return) GetValues() Values { return r.GetValuesByIDs(r.Results) }
func (r *Return) ReplaceValue(v Value, to Value) {
	if !replaceOperandIDs(r.Results, v.GetId(), to.GetId()) {
		panic("return not use this value")
	}
	r.markPersistenceDirty()
}
func (r *Return) HasUsers() bool  { return false }
func (r *Return) GetUsers() Users { return nil }

// // ----------- Make
func (i *Make) HasValues() bool { return true }
func (i *Make) GetValues() Values {
	ids := []int64{i.Cap, i.Len, i.high, i.low, i.step, i.parentI}
	return i.GetValuesByIDs(ids)
}
func (i *Make) ReplaceValue(v, to Value) {
	if !replaceOperandFields(v.GetId(), to.GetId(), &i.Cap, &i.Len, &i.high, &i.low, &i.step, &i.parentI) {
		log.Errorf("make does not use value %v", v)
		return
	}
	i.markPersistenceDirty()
}

// // ----------- Next
func (n *Next) HasValues() bool   { return true }
func (n *Next) GetValues() Values { return n.GetValuesByIDs([]int64{n.Iter}) }
func (n *Next) ReplaceValue(v, to Value) {
	defer n.markPersistenceDirty()
	if n.Iter == v.GetId() {
		n.Iter = to.GetId()
	} else {
		panic("next instruction not use this value")
	}
}

// ----------- Assert
func (a *Assert) HasValues() bool { return true }
func (a *Assert) GetValues() Values {
	ret := a.GetValuesByIDs([]int64{a.Cond, a.MsgValue})
	return ret
}

func (a *Assert) ReplaceValue(v, to Value) {
	if !replaceOperandFields(v.GetId(), to.GetId(), &a.Cond, &a.MsgValue) {
		panic("assert not use this value")
	}
	a.markPersistenceDirty()
}
func (r *Assert) HasUsers() bool  { return false }
func (r *Assert) GetUsers() Users { return nil }

// // ----------- Typecast
func (t *TypeCast) HasValues() bool   { return true }
func (t *TypeCast) GetValues() Values { return t.GetValuesByIDs([]int64{t.Value}) }
func (t *TypeCast) ReplaceValue(v, to Value) {
	defer t.markPersistenceDirty()
	if t.Value == v.GetId() {
		t.Value = to.GetId()
	} else {
		panic("type cast not use this value")
	}
}

// ------------ type value
func (t *TypeValue) HasValues() bool   { return false }
func (t *TypeValue) GetValues() Values { return nil }

// ------------- PANIC
func (p *Panic) HasValues() bool   { return true }
func (p *Panic) GetValues() Values { return p.GetValuesByIDs([]int64{p.Info}) }
func (p *Panic) ReplaceValue(v, to Value) {
	defer p.markPersistenceDirty()
	if p.Info == v.GetId() {
		p.Info = to.GetId()
	} else {
		panic("panic instruction not use this value")
	}
}

// ---------- RECOVER
func (r *Recover) HasValues() bool   { return false }
func (r *Recover) GetValues() Values { return nil }

// ----------- IF
func (i *If) HasValues() bool { return true }
func (i *If) GetValues() Values {
	// return lo.Filter([]Value{i.Cond}, filterNilValue)
	if i.Cond == 0 {
		return []Value{}
	}
	return i.GetValuesByIDs([]int64{i.Cond})
}
func (i *If) ReplaceValue(v Value, to Value) {
	from, dest := v.GetId(), to.GetId()
	if i.Cond != from {
		panic("if not use this value")
	}
	i.Cond = dest
	i.GetBlock().replaceConditionOperand(i.GetId(), from, dest)
	i.markPersistenceDirty()
}
func (r *If) HasUsers() bool  { return false }
func (r *If) GetUsers() Users { return nil }

// ----------- Loop
func (l *Loop) HasValues() bool { return true }
func (l *Loop) GetValues() Values {
	return l.GetValuesByIDs([]int64{l.Cond, l.Init, l.Step, l.Key})
}
func (l *Loop) ReplaceValue(v Value, to Value) {
	from, dest := v.GetId(), to.GetId()
	cond := l.Cond == from
	if !replaceOperandFields(from, dest, &l.Cond, &l.Init, &l.Step, &l.Key) {
		panic("loop not use this value")
	}
	if cond {
		l.GetBlock().replaceConditionOperand(l.GetId(), from, dest)
	}
	l.markPersistenceDirty()
}
func (r *Loop) HasUsers() bool  { return false }
func (r *Loop) GetUsers() Users { return nil }

// ----------- Jump
func (l *Jump) HasValues() bool { return true }
func (l *Jump) GetValues() Values {
	if l.To == 0 {
		return nil
	}
	if val, ok := l.GetValueById(l.To); ok {
		return []Value{val}
	}
	return nil
}
func (l *Jump) ReplaceValue(v Value, to Value) {
	defer l.markPersistenceDirty()
	if l.To == v.GetId() {
		l.To = to.GetId()
	} else {
		panic("jump not use this value")
	}
}
func (r *Jump) HasUsers() bool  { return false }
func (r *Jump) GetUsers() Users { return nil }

// ----------- Switch
func (sw *Switch) HasValues() bool { return true }
func (sw *Switch) GetValues() Values {
	ret := make(Values, 0, len(sw.Label)+1)
	lo.ForEach(sw.Label,
		func(label SwitchLabel, _ int) {
			if v := label.Value; v != 0 {
				if val, ok := sw.GetValueById(v); ok {
					ret = append(ret, val)
				}
			}
		},
	)
	if sw.Cond != 0 {
		if val, ok := sw.GetValueById(sw.Cond); ok {
			ret = append(ret, val)
		}
	}
	return ret
}
func (sw *Switch) ReplaceValue(v Value, to Value) {
	from, dest := v.GetId(), to.GetId()
	if sw.Cond == from {
		sw.Cond = dest
		sw.GetBlock().replaceConditionOperand(sw.GetId(), from, dest)
	}
	for i := range sw.Label {
		if sw.Label[i].Value == from {
			sw.Label[i].Value = dest
		}
	}
	sw.markPersistenceDirty()
}

func (r *Switch) HasUsers() bool  { return false }
func (r *Switch) GetUsers() Users { return nil }

// ----------- ErrorHandler
func (e *ErrorHandler) HasValues() bool { return true }
func (e *ErrorHandler) GetValues() Values {
	var vs Values
	for _, c := range e.Catch {
		if c != 0 {
			if val, ok := e.GetValueById(c); ok {
				vs = append(vs, val)
			}
		}
	}
	if e.Final != 0 {
		if val, ok := e.GetValueById(e.Final); ok {
			vs = append(vs, val)
		}
	}
	if e.Done != 0 {
		if val, ok := e.GetValueById(e.Done); ok {
			vs = append(vs, val)
		}
	}
	if e.Try != 0 {
		if val, ok := e.GetValueById(e.Try); ok {
			vs = append(vs, val)
		}
	}
	return vs
}
func (e *ErrorHandler) ReplaceValue(v Value, to Value) {
	found := replaceOperandIDs(e.Catch, v.GetId(), to.GetId())
	if !replaceOperandFields(v.GetId(), to.GetId(), &e.Try, &e.Final, &e.Done) && !found {
		panic("error handler not use this value")
	}
	e.markPersistenceDirty()
}
func (e *ErrorHandler) HasUsers() bool  { return false }
func (e *ErrorHandler) GetUsers() Users { return nil }

func (e *ErrorCatch) HasValues() bool { return true }
func (e *ErrorCatch) GetValues() Values {
	var vs Values
	if e.CatchBody != 0 {
		if val, ok := e.GetValueById(e.CatchBody); ok {
			vs = append(vs, val)
		}
	}
	if e.Exception != 0 {
		if val, ok := e.GetValueById(e.Exception); ok {
			vs = append(vs, val)
		}
	}
	return vs
}
func (e *ErrorCatch) ReplaceValue(v Value, to Value) {
	if !replaceOperandFields(v.GetId(), to.GetId(), &e.CatchBody, &e.Exception) {
		panic("error catch not use this value")
	}
	e.markPersistenceDirty()
}
func (e *ErrorCatch) HasUsers() bool  { return false }
func (e *ErrorCatch) GetUsers() Users { return nil }
