package csource

import (
	"fmt"

	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A scalar read followed by a same-width store copies a snapshot. Keep
// each pair separate: even adjacent copies can overlap one another.
// Return the store anchor consumed by this statement, or zero on fallback.
func (e *ssaEmitter) emitScalarMove(load *ssamachine.Effect, following []int64) int64 {
	if load.Bytes != nil || load.Result == nil || !isLoadMarker(load.Result) || load.Signed {
		return 0
	}
	if e.fn == nil || len(e.fn.Blocks) != 1 {
		return 0
	}
	switch load.Width {
	case 8, 16, 32, 64:
	default:
		return 0
	}
	id := load.Result.GetId()
	if len(e.live[id]) != 1 || e.aliasIDs[id] != 0 || e.inlineLoads[id] || e.deadLoads[id] || e.paramNames[id] != "" {
		return 0
	}
	next, store := e.nextScalarStore(following)
	if store == nil || store.Width != load.Width || store.Value == nil || !e.copiesScalar(store.Value, load) {
		return 0
	}
	if !e.scalarMoveAddress(load.Address) || !e.scalarMoveAddress(store.Address) {
		return 0
	}
	src, dst := e.expression(load.Address), e.expression(store.Address)
	outLen := func() int {
		if e.fn != nil {
			return e.out.Len()
		}
		return e.body.Len()
	}
	start := outLen()
	e.writeStatement(fmt.Sprintf("%smemmove(%s, %s, %d);", e.pad(), dst, src, load.Width/8))
	end := outLen()
	e.markSource(start, end, id)
	e.markSource(start, end, next)
	return next
}

// Only cross instructions that neither emit a statement nor cause
// effects. In particular, stop at calls and potentially trapping arithmetic.
func (e *ssaEmitter) nextScalarStore(following []int64) (int64, *ssamachine.Effect) {
	for _, next := range following {
		v, ok := e.fn.GetValueById(next)
		if !ok || v == nil {
			return 0, nil
		}
		switch v.(type) {
		case *ssa.ConstInst, *ssa.Undefined, *ssa.Parameter:
		default:
			if !inlineCandidate(v) || !e.inlineIDs[next] && len(e.live[next]) != 0 {
				return 0, nil
			}
		}
		effects := e.effects[next]
		if len(effects) == 0 {
			continue
		}
		if len(effects) != 1 || effects[0].Kind != ssamachine.Store || effects[0].Bytes != nil {
			return 0, nil
		}
		return next, effects[0]
	}
	return 0, nil
}

// A machine register may widen the load, then truncate it back to
// the stored width. No intermediate result may escape or lose a bit.
func (e *ssaEmitter) copiesScalar(v ssa.Value, load *ssamachine.Effect) bool {
	for depth := 0; depth < maxInlineExprDepth && v != nil; depth++ {
		if v == load.Result {
			return true
		}
		id := v.GetId()
		cast, ok := ssa.ToTypeCast(v)
		if !ok || !e.inlineIDs[id] || e.aliasIDs[id] != 0 || len(e.live[id]) != 1 {
			return false
		}
		t := e.cType(cast.GetType())
		if t == nil || t.Kind != TypeUInt || t.Bits < int64(load.Width) {
			return false
		}
		v, _ = e.fn.GetValueById(cast.Value)
	}
	return false
}

// Only use raw byte addresses. Preserve named objects and field accesses,
// and never put two calls or memory reads into unordered arguments.
func (e *ssaEmitter) scalarMoveAddress(v ssa.Value) bool {
	if v == nil {
		return false
	}
	t := e.exprCType(v)
	if t == nil || t.Kind != TypePointer || t.Elem == nil || t.Elem.Kind != TypeVoid && t.Elem.Kind != TypeChar {
		return false
	}
	info := e.analyze(v, 0)
	if info.failed || info.isAbsolute || info.local != nil || info.id != 0 || info.base == "frame" {
		return false
	}
	// Preserve scalar field copies at a fixed offset from an object.
	// The tail of a variable-length copy has a computed base instead.
	if info.disp != 0 && info.index == "" && (validIdentifier(info.base) || validIdentifier(info.raw)) {
		return false
	}
	if info.base != "" && !isVoidPointerCType(e.declNameTypes[info.base]) {
		return false
	}
	if info.baseType != nil && info.baseType.Kind == TypePointer && info.baseType.Elem != nil && info.baseType.Elem.Kind == TypeStruct {
		return false
	}
	budget := maxInlineNodes
	return e.scalarMoveOperand(v, &budget)
}

func (e *ssaEmitter) scalarMoveOperand(v ssa.Value, budget *int) bool {
	if v == nil || *budget <= 0 {
		return false
	}
	*budget--
	id := v.GetId()
	if e.inlineLoads[id] || e.paramNames[id] == "frame" || e.pointerAlias[id] != nil {
		return false
	}
	if e.aliasIDs[id] != 0 || e.readsComputedName(v) {
		return true
	}
	switch x := v.(type) {
	case *ssa.ConstInst, *ssa.Parameter, *ssa.Phi:
		return true
	case *ssa.Undefined:
		return e.loadResults[id] != nil
	case *ssa.Call:
		return !e.inlineIDs[id] && e.named[id]
	case *ssa.TypeCast:
		a, _ := e.fn.GetValueById(x.Value)
		return e.scalarMoveOperand(a, budget)
	case *ssa.BinOp:
		a, _ := e.fn.GetValueById(x.X)
		b, _ := e.fn.GetValueById(x.Y)
		return inlineCandidate(v) && e.scalarMoveOperand(a, budget) && e.scalarMoveOperand(b, budget)
	}
	return false
}
