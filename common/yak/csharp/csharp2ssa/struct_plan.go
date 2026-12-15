package csharp2ssa

import (
	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/utils"
	p "github.com/yaklang/yaklang/common/yak/csharp/parser"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A parameterless value-type method can forward an arithmetic read
// or unconditional literal writes to embedded structs. Share each
// callee's immutable transfer across all of its receiver fields. The
// call instructions remain in the body. Only the concrete site needs
// to read or update storage. Other methods use ordinary SSA binding.
type structPlan struct {
	owner                 *ssa.Blueprint
	expr                  *structTerm
	writes                []*structTerm
	copyInput, returnCopy bool
}

type structTerm struct {
	field   string
	op      ssa.BinaryOpcode
	x, y    *structTerm
	method  *structPlan
	literal any
}

func (b *singleFileBuilder) structPlanFor(fn *ssa.Function) *structPlan {
	if b.constructors == nil || fn == nil {
		return nil
	}
	b.constructors.mu.RLock()
	defer b.constructors.mu.RUnlock()
	return b.constructors.structPlans[fn]
}

func unwrapStruct(t antlr.Tree) antlr.Tree {
	for t != nil && t.GetChildCount() == 1 {
		switch t.(type) {
		case *p.IdentifierContext, *p.LiteralContext:
			return t
		}
		t = t.GetChild(0)
	}
	return t
}

func structToken(t antlr.Tree, i int) string {
	if i >= t.GetChildCount() {
		return ""
	}
	a, ok := t.GetChild(i).(antlr.TerminalNode)
	if ok {
		return a.GetText()
	}
	return ""
}

func bareField(t antlr.Tree) string {
	t = unwrapStruct(t)
	if t == nil {
		return ""
	}
	if t.GetChildCount() == 3 && structToken(t, 1) == "." && t.GetChild(0).(antlr.ParseTree).GetText() == "this" {
		t = unwrapStruct(t.GetChild(2))
	}
	if id, ok := t.(*p.IdentifierContext); ok {
		return id.GetText()
	}
	return ""
}

// Properties and fields with initializers also have blueprint slots.
// Only an ordinary instance field can use this zero-initialized storage.
func (b *singleFileBuilder) plainStructMember(owner *ssa.Blueprint, name string) ssa.Value {
	r := b.constructors
	r.mu.RLock()
	plain := r.declared[owner].fields[name]
	r.mu.RUnlock()
	if !plain {
		return nil
	}
	return owner.GetNormalMember(name)
}

func structInvocation(t antlr.Tree) (string, string) {
	if _, ok := t.(*p.Primary_expressionContext); !ok || t.GetChildCount() != 3 || structToken(t, 1) != "(" || structToken(t, 2) != ")" {
		return "", ""
	}
	access := unwrapStruct(t.GetChild(0))
	if access.GetChildCount() != 3 || structToken(access, 1) != "." {
		return "", ""
	}
	return bareField(access.GetChild(0)), bareField(access.GetChild(2))
}

func (b *singleFileBuilder) nestedStructTerm(owner *ssa.Blueprint, t antlr.Tree, write bool) *structTerm {
	name, key := structInvocation(t)
	if name == "" || key == "" {
		return nil
	}
	field := b.plainStructMember(owner, name)
	if utils.IsNil(field) || !field.IsUndefined() {
		return nil
	}
	child, ok := ssa.ToBluePrintType(field.GetType())
	if !ok || child == owner || !b.sourceStruct(child) {
		return nil
	}
	sub := b.structMethodPlan(child, key)
	if sub == nil || write != (len(sub.writes) > 0) {
		return nil
	}
	return &structTerm{field: name, method: sub}
}

func (b *singleFileBuilder) structMethodPlan(child *ssa.Blueprint, key string) *structPlan {
	reg := b.constructors
	reg.mu.RLock()
	methods := reg.methods[csharpMethodKey{class: child, name: key}]
	var fn *ssa.Function
	if len(methods) == 1 && len(methods[0].parameters) == 0 && methods[0].hasBody {
		fn = methods[0].function
	}
	reg.mu.RUnlock()
	if fn == nil {
		return nil
	}
	// The containing method may precede its child declaration in
	// source or in the order used to drain lazy bodies.
	fn.Build()
	return b.structPlanFor(fn)
}

func (b *singleFileBuilder) readTerm(owner *ssa.Blueprint, tree antlr.Tree) *structTerm {
	t := unwrapStruct(tree)
	if t == nil {
		return nil
	}
	if name := bareField(t); name != "" {
		member := b.plainStructMember(owner, name)
		if utils.IsNil(member) || !member.IsUndefined() || member.GetType() == nil || member.GetType().GetTypeKind() != ssa.NumberTypeKind {
			return nil
		}
		return &structTerm{field: name}
	}
	if d, ok := t.(*p.Declaration_expressionContext); ok {
		a, bn := parenthesizedProduct(d)
		if a == "" || bn == "" {
			return nil
		}
		for _, id := range []string{a, bn} {
			member := b.plainStructMember(owner, id)
			if utils.IsNil(member) || !member.IsUndefined() || member.GetType() == nil || member.GetType().GetTypeKind() != ssa.NumberTypeKind {
				return nil
			}
		}
		return &structTerm{op: ssa.OpMul, x: &structTerm{field: a}, y: &structTerm{field: bn}}
	}
	if t.GetChildCount() != 3 {
		return nil
	}
	switch t.(type) {
	case *p.Parenthesized_expressionContext:
		return b.readTerm(owner, t.GetChild(1))
	case *p.Additive_expressionContext, *p.Multiplicative_expressionContext:
		var op ssa.BinaryOpcode
		switch structToken(t, 1) {
		case "+":
			op = ssa.OpAdd
		case "-":
			op = ssa.OpSub
		case "*":
			op = ssa.OpMul
		default:
			return nil
		}
		x := b.readTerm(owner, t.GetChild(0))
		y := b.readTerm(owner, t.GetChild(2))
		if x == nil || y == nil {
			return nil
		}
		return &structTerm{x: x, y: y, op: op}
	}
	return b.nestedStructTerm(owner, t, false)
}

func (b *singleFileBuilder) writeTerm(owner *ssa.Blueprint, tree antlr.Tree) *structTerm {
	t := unwrapStruct(tree)
	if _, ok := t.(*p.Expression_statementContext); !ok || t.GetChildCount() != 2 {
		return nil
	}
	t = unwrapStruct(t.GetChild(0))
	if _, ok := t.(*p.AssignmentContext); !ok {
		return b.nestedStructTerm(owner, t, true)
	}
	if t.GetChildCount() != 3 || t.GetChild(1).(antlr.ParseTree).GetText() != "=" {
		return nil
	}
	lit, ok := unwrapStruct(t.GetChild(2)).(*p.LiteralContext)
	name := bareField(t.GetChild(0))
	if !ok || name == "" || lit.Integer_Literal() == nil {
		return nil
	}
	member := b.plainStructMember(owner, name)
	if utils.IsNil(member) || !member.IsUndefined() || member.GetType() == nil || member.GetType().GetTypeKind() != ssa.NumberTypeKind {
		return nil
	}
	return &structTerm{field: name, literal: parseCSharpInteger(lit.GetText())}
}

func (b *singleFileBuilder) prepareStructPlan(fn *ssa.Function, owner *ssa.Blueprint, body p.IMethod_bodyContext) {
	plan := &structPlan{owner: owner}
	var statements []antlr.Tree
	if block := body.Block(); block != nil && block.Statement_list() != nil {
		for _, s := range block.Statement_list().AllStatement() {
			statements = append(statements, unwrapStruct(s))
		}
	} else if body.Expression() != nil {
		plan.expr = b.readTerm(owner, body.Expression())
	}
	var fields map[string]int
	for _, s := range statements {
		if _, ok := s.(*p.Return_statementContext); ok && len(statements) == 1 && s.GetChildCount() == 3 {
			plan.expr = b.readTerm(owner, s.GetChild(1))
		} else {
			w := b.writeTerm(owner, s)
			if w == nil {
				return
			}
			if fields == nil {
				fields = make(map[string]int)
			}
			if n, seen := fields[w.field]; seen {
				if w.method != nil {
					w.method = combineStructWrites(plan.writes[n].method, w.method, make(map[[2]*structPlan]*structPlan))
				}
				plan.writes[n] = w
			} else {
				fields[w.field] = len(plan.writes)
				plan.writes = append(plan.writes, w)
			}
		}
	}
	if plan.expr == nil && len(plan.writes) == 0 {
		return
	}

	b.saveStructPlan(fn, plan)
}

func (b *singleFileBuilder) saveStructPlan(fn *ssa.Function, plan *structPlan) {
	r := b.constructors
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.structPlans == nil {
		r.structPlans = make(map[*ssa.Function]*structPlan)
	}
	r.structPlans[fn] = plan
}

// A straight-line helper may apply several stores through a single
// struct parameter. A by-value argument changes only its own copy. A
// ref argument changes the caller, and a value return takes a snapshot.
func (b *singleFileBuilder) prepareStructParameterPlan(fn *ssa.Function, params p.IParameter_listContext, body p.IMethod_bodyContext) {
	if len(fn.Params) != 1 || b.constructors == nil {
		return
	}
	param, ok := fn.GetValueById(fn.Params[0])
	if !ok || utils.IsNil(param) {
		return
	}
	owner, ok := ssa.ToBluePrintType(param.GetType())
	if !ok || !b.sourceStruct(owner) {
		return
	}
	args := csharpParameterMetadata(params)
	if len(args) != 1 || args[0].modifier != "" && args[0].modifier != "ref" {
		return
	}
	arg := args[0]
	var writes *structPlan
	returns := false
	if body.Expression() != nil {
		b.structReturnPlan(fn, owner, arg.name, body.Expression())
		return
	}
	if body.Block() == nil || body.Block().Statement_list() == nil {
		return
	}
	list := body.Block().Statement_list().AllStatement()
	for i, stmt := range list {
		s := unwrapStruct(stmt)
		if _, ok := s.(*p.Return_statementContext); ok && len(list) == 1 && s.GetChildCount() == 3 {
			b.structReturnPlan(fn, owner, arg.name, s.GetChild(1))
			return
		}
		if _, ok := s.(*p.Return_statementContext); ok && i == len(list)-1 && s.GetChildCount() == 3 && bareField(s.GetChild(1)) == arg.name {
			returns = true
			break
		}
		if _, ok := s.(*p.Expression_statementContext); !ok || s.GetChildCount() != 2 {
			return
		}
		name, key := structInvocation(unwrapStruct(s.GetChild(0)))
		if name != arg.name || key == "" {
			return
		}
		next := b.structMethodPlan(owner, key)
		if next == nil || len(next.writes) == 0 {
			return
		}
		writes = combineStructWrites(writes, next, make(map[[2]*structPlan]*structPlan))
	}
	if writes == nil || (!returns && arg.modifier != "ref") {
		return
	}
	b.saveStructPlan(fn, &structPlan{owner: owner, writes: writes.writes, copyInput: arg.modifier != "ref", returnCopy: returns})
}

// An exact forwarder shares the read plan. Expanding the entire
// product of fields as formal inputs in each layer would consume the
// parameter budget before a concrete argument reaches the call.
func (b *singleFileBuilder) structReturnPlan(fn *ssa.Function, owner *ssa.Blueprint, name string, expr antlr.Tree) {
	t := unwrapStruct(expr)
	var callee *structPlan
	if recv, key := structInvocation(t); recv == name && key != "" {
		callee = b.structMethodPlan(owner, key)
	} else if _, ok := t.(*p.Primary_expressionContext); ok && t.GetChildCount() == 4 && structToken(t, 1) == "(" && structToken(t, 3) == ")" && bareField(t.GetChild(2)) == name {
		key := bareField(t.GetChild(0))
		r := b.constructors
		r.mu.RLock()
		methods := r.methods[csharpMethodKey{class: r.methodKeys[fn].class, name: key, static: true}]
		var next *ssa.Function
		if len(methods) == 1 && len(methods[0].parameters) == 1 && methods[0].hasBody {
			next = methods[0].function
		}
		r.mu.RUnlock()
		if next != nil && next != fn {
			next.Build()
			callee = b.structPlanFor(next)
		}
	}
	if callee != nil && callee.owner == owner && callee.expr != nil {
		b.saveStructPlan(fn, callee)
	}
}

func (b *singleFileBuilder) projectStructCall(c *ssa.Call) bool {
	if len(c.Args) != 1 || b.constructors == nil {
		return false
	}
	obj, ok := c.GetValueById(c.Args[0])
	if !ok || utils.IsNil(obj) {
		return false
	}
	if snapshot := b.returnedStruct(obj); snapshot != nil {
		obj = snapshot
	}
	owner, ok := ssa.ToBluePrintType(obj.GetType())
	if !ok || !b.sourceStruct(owner) {
		return false
	}
	callee, ok := c.GetValueById(c.Method)
	if !ok {
		return false
	}
	plan := b.structPlanFor(csharpResolvedFunction(callee))
	if plan == nil || plan.owner != owner {
		return false
	}
	if (obj.GetOpcode() == ssa.SSAOpcodeParameterMember || obj.IsParameter() && plan.expr != nil) && b.structPlanFor(c.GetFunc()) != nil {
		return true
	}
	if obj.GetOpcode() != ssa.SSAOpcodeMake && !(plan.expr != nil && (obj.IsParameter() || obj.GetOpcode() == ssa.SSAOpcodeParameterMember)) {
		return false
	}
	if plan.expr != nil {
		result := b.readStructTerm(obj, b.structWrites(obj), plan.expr, make(map[structSnapshot]ssa.Value))
		if utils.IsNil(result) {
			return false
		}
		c.BindInput(ssa.ModeledResultBinding, result)
	} else {
		if !canApplyStructWrites(obj, plan) {
			return false
		}
		if plan.copyInput {
			obj = b.copyStructSlots(obj, make(map[int64]ssa.Value))
			if obj.GetId() == c.Args[0] {
				return false
			}
		}
		b.writeStructTerms(obj, plan)
		if plan.returnCopy {
			if !plan.copyInput {
				obj = b.copyStructSlots(obj, make(map[int64]ssa.Value))
			}
			c.BindInput(ssa.ModeledResultBinding, obj)
			b.projectConstructorReceiverState(c, obj)
		} else {
			c.BindInput(ssa.WriteOnlyReceiverBinding, obj)
		}
	}
	return true
}

// Missing children of a fresh struct initially contain numeric zeroes.
// A setter can replace these defaults before the first explicit access.
// Store the ordered writes as a shared plan. Even very large products
// of unmaterialized fields cost one reference per explicit receiver.
func (b *singleFileBuilder) structWrites(v ssa.Value) *structPlan {
	if b.constructors == nil || utils.IsNil(v) {
		return nil
	}
	k := csharpDeclaredValueKey{program: v.GetProgram(), id: v.GetId()}
	b.constructors.mu.RLock()
	defer b.constructors.mu.RUnlock()
	return b.constructors.pendingStructWrites[k]
}

func (b *singleFileBuilder) storeStructWrites(v ssa.Value, plan *structPlan) {
	if plan == nil || utils.IsNil(v) {
		return
	}
	k := csharpDeclaredValueKey{program: v.GetProgram(), id: v.GetId()}
	reg := b.constructors
	reg.mu.Lock()
	defer reg.mu.Unlock()
	if reg.pendingStructWrites == nil {
		reg.pendingStructWrites = make(map[csharpDeclaredValueKey]*structPlan)
	}
	reg.pendingStructWrites[k] = plan
}

func (plan *structPlan) fieldWrite(name string) *structTerm {
	if plan != nil {
		for _, w := range plan.writes {
			if w.field == name {
				return w
			}
		}
	}
	return nil
}

// Overlay only the modified paths. A second partial setter keeps the
// untouched siblings. Memoization preserves sharing across child fields.
func combineStructWrites(before, after *structPlan, memo map[[2]*structPlan]*structPlan) *structPlan {
	if before == nil || before == after {
		return after
	}
	if after == nil {
		return before
	}
	pair := [2]*structPlan{before, after}
	if existing := memo[pair]; existing != nil {
		return existing
	}
	next := &structPlan{owner: after.owner}
	memo[pair] = next
	for _, prev := range before.writes {
		if after.fieldWrite(prev.field) == nil {
			next.writes = append(next.writes, prev)
		}
	}
	for _, w := range after.writes {
		if prev := before.fieldWrite(w.field); prev != nil && w.method != nil {
			w = &structTerm{field: w.field, method: combineStructWrites(prev.method, w.method, memo)}
		}
		next.writes = append(next.writes, w)
	}
	return next
}

type structSnapshot struct {
	object int64
	read   *structTerm
	writes *structPlan
}

// A fresh subtree is zero under numeric addition, subtraction and
// multiplication. Memoize non-empty subtrees by receiver, including
// repeated reads on the same materialized child.
func (b *singleFileBuilder) readStructTerm(obj ssa.Value, defaults *structPlan, t *structTerm, memo map[structSnapshot]ssa.Value) ssa.Value {
	if obj == nil && defaults == nil {
		return b.EmitConstInst(0)
	}
	key := structSnapshot{read: t, writes: defaults}
	if obj != nil {
		key.object = obj.GetId()
	}
	if v := memo[key]; v != nil {
		return v
	}
	if t.x != nil {
		x := b.readStructTerm(obj, defaults, t.x, memo)
		if utils.IsNil(x) {
			return nil
		}
		y := b.readStructTerm(obj, defaults, t.y, memo)
		if utils.IsNil(y) {
			return nil
		}
		v := b.binOp(t.op, x, y)
		memo[key] = v
		return v
	}
	if obj != nil && (obj.IsParameter() || obj.GetOpcode() == ssa.SSAOpcodeParameterMember) {
		field := b.ReadMemberCallValue(obj, b.EmitConstInst(t.field))
		if utils.IsNil(field) || t.method == nil {
			return field
		}
		if field.GetOpcode() != ssa.SSAOpcodeParameterMember && field.GetOpcode() != ssa.SSAOpcodeMake {
			return nil
		}
		return b.readStructTerm(field, b.structWrites(field), t.method.expr, memo)
	}
	if obj != nil {
		if member, ok := ssa.GetLatestMemberByKey(obj, ssa.NewConst(t.field)); ok && !utils.IsNil(member) {
			if t.method == nil {
				return member
			}
			if member.GetOpcode() != ssa.SSAOpcodeMake {
				return nil
			}
			return b.readStructTerm(member, b.structWrites(member), t.method.expr, memo)
		}
	}
	w := defaults.fieldWrite(t.field)
	if w == nil {
		return b.EmitConstInst(0)
	}
	if t.method == nil {
		return b.EmitConstInst(w.literal)
	}
	return b.readStructTerm(nil, w.method, t.method.expr, memo)
}

// Check the entire receiver before changing any field. A phi, pointer
// or unresolved factory result needs ordinary call-side effect binding.
func canApplyStructWrites(obj ssa.Value, plan *structPlan) bool {
	for _, w := range plan.writes {
		if w.method == nil {
			continue
		}
		v, ok := ssa.GetLatestMemberByKey(obj, ssa.NewConst(w.field))
		if !ok || utils.IsNil(v) {
			continue
		}
		if v.GetOpcode() != ssa.SSAOpcodeMake || !canApplyStructWrites(v, w.method) {
			return false
		}
	}
	return true
}
func (b *singleFileBuilder) writeStructTerms(obj ssa.Value, plan *structPlan) {
	var missing bool
	for _, w := range plan.writes {
		if w.method != nil {
			if next, ok := ssa.GetLatestMemberByKey(obj, ssa.NewConst(w.field)); ok && !utils.IsNil(next) && next.GetOpcode() == ssa.SSAOpcodeMake {
				b.writeStructTerms(next, w.method)
			} else {
				missing = true
			}
		} else {
			b.AssignVariable(b.CreateMemberCallVariable(obj, b.EmitConstInst(w.field)), b.EmitConstInst(w.literal))
		}
	}
	if missing {
		b.storeStructWrites(obj, combineStructWrites(b.structWrites(obj), plan, make(map[[2]*structPlan]*structPlan)))
	}
}
