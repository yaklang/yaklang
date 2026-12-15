package ssa

import (
	"slices"
	"strings"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/yak/ssa/ssautil"
)

// use in for/switch
type target struct {
	tail         *target // the stack
	LabelTarget  ssautil.LabelTarget[Value]
	_break       *BasicBlock
	_continue    *BasicBlock
	_fallthrough *BasicBlock
}

// target stack
func (b *FunctionBuilder) PushTarget(scope ssautil.LabelTarget[Value], _break, _continue, _fallthrough *BasicBlock) {
	b.target = &target{
		tail:         b.target,
		LabelTarget:  scope,
		_break:       _break,
		_continue:    _continue,
		_fallthrough: _fallthrough,
	}
}

func (b *FunctionBuilder) PopTarget() bool {
	b.target = b.target.tail
	if b.target == nil {
		// b.NewError(Error, SSATAG, "error target struct this position when build")
		return false
	} else {
		return true
	}
}

func (b *FunctionBuilder) Break() bool {
	for target := b.target; target != nil; target = target.tail {
		if target._break != nil {
			target.LabelTarget.Break(b.CurrentBlock.ScopeTable)
			b.EmitJump(target._break)
			return true
		}
	}
	return false
}

// BreakLoop jumps to the break target of the depth-th enclosing loop.
// Depth one is the innermost loop. Switch and label targets are skipped.
func (b *FunctionBuilder) BreakLoop(depth int) bool {
	return b.branchToTarget(depth, false, false)
}

// ContinueLoop jumps to the continue target of the depth-th enclosing loop.
// Shells need depth here because `break N`/`continue N` count loops only,
// while Break/Continue stop at the nearest target, which may be a switch.
func (b *FunctionBuilder) ContinueLoop(depth int) bool {
	return b.branchToTarget(depth, true, false)
}

// BreakLevel and ContinueLevel count both switches and loops. In a
// switch, continuing that level exits the switch. Shell branch depths use
// BreakLoop and ContinueLoop instead and skip non-loop targets.
func (b *FunctionBuilder) BreakLevel(depth int) bool    { return b.branchToTarget(depth, false, true) }
func (b *FunctionBuilder) ContinueLevel(depth int) bool { return b.branchToTarget(depth, true, true) }

func (b *FunctionBuilder) branchToTarget(depth int, continueLoop, includeSwitch bool) bool {
	if depth <= 0 {
		return false
	}
	for t := b.target; t != nil; t = t.tail {
		if t._break == nil {
			continue
		}
		if t._continue == nil {
			if _, isSwitch := t.LabelTarget.(*ssautil.SwitchStmt[Value]); !includeSwitch || !isSwitch {
				continue
			}
		}
		depth--
		if depth != 0 {
			continue
		}
		if continueLoop && t._continue != nil {
			t.LabelTarget.Continue(b.CurrentBlock.ScopeTable)
			b.EmitJump(t._continue)
		} else {
			t.LabelTarget.Break(b.CurrentBlock.ScopeTable)
			b.EmitJump(t._break)
		}
		return true
	}
	return false
}

func matchTargetLabelName(blockName, labelName string) bool {
	if labelName == "" {
		return false
	}
	return blockName == labelName || strings.HasSuffix(blockName, "-"+labelName)
}

func (b *FunctionBuilder) BreakWithLabelName(labelName string) bool {
	for target := b.target; target != nil; target = target.tail {
		if target._break != nil && matchTargetLabelName(target._break.name, labelName) {
			target.LabelTarget.Break(b.CurrentBlock.ScopeTable)
			b.EmitJump(target._break)
			return true
		}
	}
	return false
}

func (b *FunctionBuilder) Continue() bool {
	for target := b.target; target != nil; target = target.tail {
		if target._continue != nil {
			target.LabelTarget.Continue(b.CurrentBlock.ScopeTable)
			b.EmitJump(target._continue)
			return true
		}
	}
	return false
}

func (b *FunctionBuilder) ContinueWithLabelName(labelName string) bool {
	for target := b.target; target != nil; target = target.tail {
		if target._continue != nil && matchTargetLabelName(target._continue.name, labelName) {
			target.LabelTarget.Continue(b.CurrentBlock.ScopeTable)
			b.EmitJump(target._continue)
			return true
		}
	}
	return false
}

func (b *FunctionBuilder) Fallthrough() bool {
	for target := b.target; target != nil; target = target.tail {
		if target._fallthrough != nil {
			target.LabelTarget.FallThough(b.CurrentBlock.ScopeTable)
			b.EmitJump(target._fallthrough)
			return true
		}
	}
	return false
}

// Labels are scoped to a function. A frontend can reuse the same file
// visitor for several functions, including closures nested in a labeled body.
// Forward jumps must share the builder of their own target only.
type functionLabel struct {
	target  *BasicBlock
	builder *LabelBuilder
}

func (b *FunctionBuilder) GetLabelByName(name string) *LabelBuilder {
	label := b.labels[name]
	if label.builder == nil {
		label.builder = b.BuildLabel(name)
		b.putLabel(name, label)
	}
	return label.builder
}

func (b *FunctionBuilder) putLabel(name string, label functionLabel) {
	if b.labels == nil {
		b.labels = make(map[string]functionLabel)
	}
	b.labels[name] = label
}

func (b *FunctionBuilder) AddLabel(name string, block *BasicBlock) {
	label := b.labels[name]
	label.target = block
	b.putLabel(name, label)
}

func (b *FunctionBuilder) GetLabel(name string) *BasicBlock {
	return b.labels[name].target
}

func (b *FunctionBuilder) DeleteLabel(name string) {
	delete(b.labels, name)
}

// EmitGoto ends the source block now, even if the target appears later.
// Deferring the jump itself would emit it from a return or from the block
// immediately preceding the label, after overwriting values at the source.
func (b *FunctionBuilder) EmitGoto(name string, ctx antlr.ParserRuleContext) {
	if name == "" || b.IsBlockFinish() {
		return
	}
	if target := b.GetLabel(name); target != nil {
		t := b.GetLabelByName(name)
		if t.loop != nil {
			t.incoming = append(t.incoming, newLabelInput(b.CurrentBlock))
		}
		b.EmitJump(target)
		// A read following the last backedge must see the final field
		// bindings. A deferred join could replace it with the entry value.
		if t.loop != nil && b.jumps != nil && ctx != nil && ctx.GetStart() != nil && b.jumps.last[name] == ctx.GetStart().GetStart() {
			t.sealLabel()
		}
		return
	}
	t := b.GetLabelByName(name)
	if t.forward == nil {
		t.forward = b.NewBasicBlockNotAddUnSealed(name)
	}
	t.incoming = append(t.incoming, newLabelInput(b.CurrentBlock))
	b.EmitJump(t.forward)
}

// EnterLabel joins incoming jumps before lowering the labeled statement.
// There is no implicit predecessor after a terminator.
func (b *FunctionBuilder) EnterLabel(name string, ctx antlr.ParserRuleContext, inspect func(antlr.Tree) (string, bool)) *LabelBuilder {
	t := b.GetLabelByName(name)
	prev := b.CurrentBlock
	hasBackedge := b.needsLoop(name, ctx, inspect)
	if t.forward == nil && prev.finish && !hasBackedge {
		return nil
	}
	block := t.forward
	if block == nil {
		block = b.NewBasicBlockNotAddUnSealed(name)
	}
	addToBlocks(block)
	prev.restoreScopeIfMissing()
	scope := prev.ScopeTable.CreateSubScope()
	if hasBackedge {
		t.loop = scope.CreateSubScope()
		t.loop.SetSpin(func(name string) Value {
			phi := NewPhi(block, name)
			block.Phis = append(block.Phis, phi.GetId())
			return phi
		})
		block.SetScope(t.loop.CreateSubScope())
		b.jumps.open = append(b.jumps.open, t)
	} else {
		block.SetScope(scope)
	}
	fallthroughEdge := !prev.finish
	if fallthroughEdge {
		b.EmitJump(block)
	}
	b.CurrentBlock = block
	b.AddLabel(name, block)
	b.IsReturn = false
	if len(t.incoming) > 0 || hasBackedge {
		// Keep the ordinary predecessor first, as in structured joins. Each
		// operand and its corresponding predecessor must move together.
		if fallthroughEdge {
			t.incoming = append([]labelInput{newLabelInput(prev)}, t.incoming...)
			copy(block.Preds[1:], block.Preds[:len(block.Preds)-1])
			block.Preds[0] = prev.GetId()
		}
		// A backward jump is another predecessor of the same block.
		// Delay the entire merge so there is one operand per incoming edge.
		if len(t.incoming) > 0 {
			t.joinLabelInputs(block, prev, scope)
		}
		if !hasBackedge {
			t.incoming = nil
		}
		t.forward = nil
	}
	t.enter = block

	t.Build()
	return t
}

type labelInput struct {
	scope  ScopeIF
	before int
}

func newLabelInput(block *BasicBlock) labelInput {
	edge := labelInput{scope: block.ScopeTable}
	if s, ok := edge.scope.(interface{ VersionBoundary() int }); ok {
		edge.before = s.VersionBoundary()
	}
	return edge
}

func (e labelInput) binding(name string, decl ssautil.VersionedIF[Value]) Value {
	var latest ssautil.VersionedIF[Value]
	ssautil.FindVariableByName[Value](e.scope, name, false, func(v ssautil.VersionedIF[Value]) bool {
		if e.before != 0 && v.GetGlobalIndex() >= e.before {
			// A lazily materialized formal represents an entry value even
			// when the first field access is textually after this jump.
			value := v.GetValue()
			if value == nil || value.GetOpcode() != SSAOpcodeParameterMember || value.GetName() != name {
				return false
			}
		}
		if v.GetLocal() && decl != nil && v.GetGlobalIndex() != decl.GetGlobalIndex() {
			latest = nil
			return false
		}
		if latest == nil {
			latest = v
		}
		return v.GetLocal() || decl == nil
	})
	if latest == nil {
		return nil
	}
	return latest.GetValue()
}

func (t *LabelBuilder) joinLabelInputs(target, prev *BasicBlock, scope ScopeIF) {
	var visible map[string]struct{}
	if local, ok := prev.ScopeTable.(*ScopeInstance); ok {
		visible = local.AllBindingNames()
	} else {
		visible = prev.ScopeTable.GetAllVariableNames()
	}
	names := make([]string, 0, len(visible))
	for name := range visible {
		names = append(names, name)
	}
	slices.Sort(names)
	merge := generatePhi(t.b, target, t.enter)
	for _, name := range names {
		decl := ssautil.FindVariableByName[Value](prev.ScopeTable, name, false, func(v ssautil.VersionedIF[Value]) bool { return v.GetLocal() })
		before := ssautil.FindVariableByName[Value](prev.ScopeTable, name, false, func(v ssautil.VersionedIF[Value]) bool { return true })
		if before == nil {
			continue
		}
		values := make(Values, 0, len(t.incoming))
		same := true
		for _, in := range t.incoming {
			value := in.binding(name, decl)
			if value == nil {
				break
			}
			if len(values) > 0 && value.GetId() != values[0].GetId() {
				same = false
			}
			values = append(values, value)
		}
		if len(values) != len(t.incoming) {
			continue
		}
		result := values[0]
		if same {
			if other := before.GetValue(); other != nil && other.GetId() == result.GetId() {
				continue
			}
		}
		if t.loop != nil {
			// The first use can be after the last backedge. Materialize a
			// loop input now for any value changed by a forward predecessor.
			t.loop.ReadVariable(name)
			continue
		}
		if !same {
			result = merge(name, values)
		}
		if result == nil {
			continue
		}
		next := scope.CreateVariable(name, false)
		next.SetKind(before.GetKind())
		scope.AssignVariable(next, result)
	}
}

// TrackLabelBody keeps the outer statement tree only while walking a
// function body. Compact ASTs omit parent links, and the rest of the tree
// may be released immediately after lowering.
func (b *FunctionBuilder) TrackLabelBody(body antlr.Tree) func() {
	if b.jumps != nil {
		return func() {}
	}
	state := &jumpIndex{body: body}
	b.jumps = state
	return func() {
		state.body = nil
		if len(state.open) == 0 {
			b.jumps = nil
		}
	}
}

type jumpIndex struct {
	body antlr.Tree
	last map[string]int
	open []*LabelBuilder
}

func (b *FunctionBuilder) needsLoop(name string, ctx antlr.ParserRuleContext, inspect func(antlr.Tree) (string, bool)) bool {
	if ctx == nil || ctx.GetStart() == nil || b.jumps == nil {
		return false
	}
	// Visit a function once, on its first label, skipping closures
	// that may declare their own label with the same name.
	if b.jumps.last == nil {
		b.jumps.last = make(map[string]int)
		root := b.jumps.body
		if root == nil {
			return false
		}
		pending := append([]antlr.Tree(nil), root.GetChildren()...)
		for len(pending) > 0 {
			n := pending[len(pending)-1]
			pending = pending[:len(pending)-1]
			node, ok := n.(antlr.ParserRuleContext)
			if !ok {
				continue
			}
			label, skip := inspect(n)
			if skip {
				continue
			}
			if label != "" && node.GetStart() != nil {
				b.jumps.last[label] = max(b.jumps.last[label], node.GetStart().GetStart())
			}
			pending = append(pending, n.GetChildren()...)
		}
	}
	return b.jumps.last[name] > ctx.GetStart().GetStart()
}

func (b *FunctionBuilder) sealLabels() {
	if b.jumps == nil {
		return
	}
	for i := len(b.jumps.open) - 1; i >= 0; i-- {
		b.jumps.open[i].sealLabel()
	}
	b.jumps = nil
}
func (t *LabelBuilder) sealLabel() {
	if t.loop == nil {
		return
	}
	head := t.loop.GetParent()
	t.loop.Spin(head, head, func(name string, placeholder, origin, _ Value) map[string]Value {
		decl := ssautil.FindVariableByName[Value](head, name, false, func(v ssautil.VersionedIF[Value]) bool { return v.GetLocal() })
		values := make(Values, 0, len(t.incoming))
		var first Value
		changed := false
		for _, edge := range t.incoming {
			v := edge.binding(name, decl)
			if v == nil {
				v = origin
			}
			if v.GetId() != placeholder.GetId() {
				if first == nil {
					first = v
				}
				changed = changed || first.GetId() != v.GetId()
			}
			values = append(values, v)
		}
		if !changed {
			if first == nil {
				first = origin
			}
			return SpinHandle(name, placeholder, first, first)
		}
		phi, ok := ToPhi(placeholder)
		if !ok {
			return nil
		}
		for _, v := range values {
			phi.appendLoopInput(v)
		}
		phi.SetType(phiInputType(values))
		return map[string]Value{name: phi}
	})
	t.incoming = nil
	t.loop = nil
}
