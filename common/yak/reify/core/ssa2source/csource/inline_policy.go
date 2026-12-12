package csource

import (
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Bound the expression tree as well as its number of uses.
const (
	maxInlineNodes   = 32
	maxInlineNesting = 8
	maxInlineUses    = 3
)

func inlineCandidate(value ssa.Value) bool {
	switch v := value.(type) {
	case *ssa.TypeCast, *ssa.UnOp:
		return true
	case *ssa.BinOp:
		return v.Op != ssa.OpDiv && v.Op != ssa.OpMod
	}
	return false
}

// Decide once whether a definition is materialized. The same decisions drive
// RHS rendering and use-site rendering, including users outside SSA use lists.
func (e *ssaEmitter) planInlining() {
	e.inlineIDs = make(map[int64]bool)
	e.deadPhis = make(map[int64]bool)
	e.named = make(map[int64]bool)
	e.dominators = e.blockDominators()
	e.live = e.markLiveValues()
	for _, bid := range e.fn.Blocks {
		b := e.blocks[bid]
		if b == nil {
			continue
		}
		for _, id := range b.Phis {
			if len(e.live[id]) == 0 {
				e.deadPhis[id] = true
			} else {
				e.named[id] = true
			}
		}
		pos := make(map[int64]int, len(b.Insts))
		for i, id := range b.Insts {
			pos[id] = i
		}
		for i, id := range b.Insts {
			v, ok := e.fn.GetValueById(id)
			if !ok || v == nil {
				continue
			}
			uses := e.live[id]
			if len(uses) == 0 && !expressionTraps(v) {
				if _, call := v.(*ssa.Call); call {
					e.bareCalls[id] = true
				}
				continue
			}
			switch v.(type) {
			case *ssa.ConstInst, *ssa.Parameter, *ssa.Undefined:
				continue
			case *ssa.Call:
				// Exactly one store, immediately after this call, with no
				// intervening effect. Its address cannot also consume the result.
				if fx := e.effects[id]; len(uses) == 1 && len(fx) == 1 && fx[0].Kind == ssamachine.Store && fx[0].Value == v && fx[0].Address != v {
					e.inlineIDs[id] = true
					continue
				}
			}
			if inlineCandidate(v) && e.canInlineAtUses(v, i, pos, uses) {
				e.inlineIDs[id] = true
			} else {
				e.named[id] = true
			}
		}
	}
	for id := range e.valueNames {
		v, _ := e.fn.GetValueById(id)
		if _, param := v.(*ssa.Parameter); !param {
			continue
		}
		if _, bound := e.paramNames[id]; !bound && len(e.live[id]) != 0 {
			e.named[id] = true
			e.written[id] = e.valueName(id)
		}
	}
	e.planSimpleLoadInlining()
	for id := range e.loadResultIDs {
		if len(e.live[id]) == 0 {
			e.deadLoads[id] = true
			continue
		}
		e.named[id] = true
		e.written[id] = e.valueName(id)
	}
}

// planSimpleLoadInlining renders a short load at an adjacent if/return.
func (e *ssaEmitter) planSimpleLoadInlining() {
	for id, fx := range e.loadResults {
		if fx == nil || fx.Address == nil || fx.After == nil || len(e.live[id]) == 0 {
			continue
		}
		v, ok := e.fn.GetValueById(id)
		if !ok || v == nil {
			continue
		}
		users := v.GetUsers()
		if len(users) != 1 || users[0] == nil {
			continue
		}
		b := users[0].GetBlock()
		if b == nil {
			continue
		}
		for i, inst := range b.Insts {
			if inst != fx.After.GetId() || i+1 >= len(b.Insts) || b.Insts[i+1] != users[0].GetId() {
				continue
			}
			switch users[0].(type) {
			case *ssa.If, *ssa.Return:
			default:
				continue
			}
			info := e.analyze(fx.Address, 0)
			if info.failed {
				continue
			}
			text, ok := e.loadText(info, e.effectType(fx), fx)
			if !ok || len(text) > 48 || strings.Contains(text, "(void *)") {
				continue
			}
			e.inlineLoads[id] = true
			e.named[id] = false
		}
	}
}

func (e *ssaEmitter) blockDominates(from, to int64) bool {
	return from == to || e.dominators[to][from]
}

// A phi changes at an edge; expanding an expression in another block can
// therefore read a different value from the original definition.
func (e *ssaEmitter) phiFreeOperands(value ssa.Value, visited map[int64]bool) bool {
	if value == nil || visited[value.GetId()] {
		return true
	}
	visited[value.GetId()] = true
	for _, operand := range value.GetValues() {
		if operand == nil {
			continue
		}
		if _, isPhi := operand.(*ssa.Phi); isPhi {
			return false
		}
		if anchor := e.resolveAlias(operand.GetId()); anchor != operand.GetId() {
			if aliased, ok := e.fn.GetValueById(anchor); ok {
				if _, isPhi := aliased.(*ssa.Phi); isPhi {
					return false
				}
			}
		}
		if (numberedValue(operand) || inlineCandidate(operand)) && !e.phiFreeOperands(operand, visited) {
			return false
		}
	}
	return true
}

func (e *ssaEmitter) inlineShape(value ssa.Value, nesting int) (nodes, deepest int) {
	nodes, deepest = 1, nesting
	if nesting > maxInlineNesting {
		return
	}
	var children []int64
	switch v := value.(type) {
	case *ssa.TypeCast:
		children = []int64{v.Value}
	case *ssa.UnOp:
		children = []int64{v.X}
	case *ssa.BinOp:
		children = []int64{v.X, v.Y}
	}
	for _, id := range children {
		if !e.inlineIDs[id] {
			continue
		}
		child, ok := e.fn.GetValueById(id)
		if !ok || child == nil {
			continue
		}
		count, depth := e.inlineShape(child, nesting+1)
		nodes += count
		if depth > deepest {
			deepest = depth
		}
		if nodes > maxInlineNodes {
			break
		}
	}
	return
}

func (e *ssaEmitter) valueOrExprText(value ssa.Value) string {
	if value == nil {
		return ""
	}
	if alias, ok := e.aliasText(value); ok {
		return alias
	}
	if e.activeExpr[value.GetId()] > 0 {
		return ""
	}
	if e.named[value.GetId()] {
		return e.valueName(value.GetId())
	}
	return e.expressionAt(value, 0)
}
