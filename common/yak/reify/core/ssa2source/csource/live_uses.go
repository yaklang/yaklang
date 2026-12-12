package csource

import (
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// A use is at an instruction, just after it (a memory effect), or on the
// outgoing edge of its predecessor (parallel phi copies). Keep occurrences,
// not unique users: x+x is two evaluations if x is inlined.
type liveUse struct {
	block, at    int64
	effect, edge bool
}

type liveUses map[int64][]liveUse

// Walk only operands that the C consumer actually evaluates. In particular,
// reaching a live call result must not traverse the untrimmed SSA args again.
func (e *ssaEmitter) markLiveValues() liveUses {
	reads := make(liveUses)
	var queue []int64
	use := func(id int64, at liveUse) {
		if id <= 0 {
			return
		}
		if len(reads[id]) == 0 {
			queue = append(queue, id)
		}
		reads[id] = append(reads[id], at)
	}
	site := func(effect *ssamachine.Effect) liveUse {
		u := liveUse{effect: true}
		if effect.Block != nil {
			u.block = effect.Block.GetId()
		}
		if effect.After != nil {
			u.at = effect.After.GetId()
		}
		return u
	}
	void := e.signatureReturnVoid()
	for _, block := range e.blocks {
		for _, id := range block.Insts {
			inst, _ := e.fn.GetInstructionById(id)
			u := liveUse{block: block.GetId(), at: id}
			switch v := inst.(type) {
			case *ssa.Return:
				if !void && len(v.Results) > 0 {
					use(v.Results[0], u)
				}
			case *ssa.If:
				use(v.Cond, u)
			case *ssa.Switch:
				use(v.Cond, u)
			case *ssa.Call:
				use(v.Method, u)
				for _, arg := range e.renderedArgs(v) {
					use(arg, u)
				}
			case *ssa.Panic:
				use(v.Info, u)
			case *ssa.BinOp:
				if expressionTraps(v) {
					use(v.X, u)
					use(v.Y, u)
				}
			}
		}
	}
	for _, fx := range e.machine.Effects[e.fn] {
		if fx.Kind == ssamachine.Store || fx.Bytes != nil {
			u := site(&fx)
			if fx.Address != nil {
				use(fx.Address.GetId(), u)
			}
			if fx.Value != nil {
				use(fx.Value.GetId(), u)
			}
		}
	}
	for i := 0; i < len(queue); i++ {
		id := queue[i]
		if fx := e.loadResults[id]; fx != nil && fx.Address != nil {
			use(fx.Address.GetId(), site(fx))
			continue
		}
		v, ok := e.fn.GetValueById(id)
		if !ok || v == nil {
			continue
		}
		u := liveUse{at: id}
		if b := v.GetBlock(); b != nil {
			u.block = b.GetId()
		}
		switch t := v.(type) {
		case *ssa.Call, *ssa.Function, *ssa.Undefined, *ssa.Parameter:
			continue
		case *ssa.ConstInst:
			if s, ok := t.GetRawValue().(string); ok && strings.HasPrefix(s, "load:") {
				if fx := e.loadResultByMarker(id); fx != nil && fx.Result != nil {
					use(fx.Result.GetId(), u)
				}
			}
			continue
		case *ssa.Phi:
			b := t.GetBlock()
			for k, incoming := range t.Edge {
				if incoming == id {
					continue
				}
				edge := liveUse{edge: true, at: id}
				if b != nil && k < len(b.Preds) {
					edge.block = b.Preds[k]
				}
				use(incoming, edge)
			}
			continue
		case *ssa.BinOp:
			if expressionTraps(t) {
				continue
			} // operands already rooted
			if t.X == t.Y {
				switch t.Op {
				case ssa.OpXor, ssa.OpSub, ssa.OpAndNot:
					continue
				case ssa.OpAnd, ssa.OpOr:
					use(t.X, u)
					continue
				}
			}
		}
		for _, op := range v.GetValues() {
			if op != nil {
				use(op.GetId(), u)
			}
		}
	}
	return reads
}

// Predicates and stores are consumers too, even when they aren't SSA Values.
func (e *ssaEmitter) canInlineAtUses(v ssa.Value, index int, pos map[int64]int, reads []liveUse) bool {
	if len(reads) == 0 || len(reads) > maxInlineUses || v.GetBlock() == nil {
		return false
	}
	def := v.GetBlock().GetId()
	cross := false
	for _, u := range reads {
		if u.edge {
			cross = true
		}
		if u.block != def {
			if !e.blockDominates(def, u.block) {
				return false
			}
			cross = true
		} else if !u.edge {
			i, found := pos[u.at]
			if !found || i < index || i == index && !u.effect {
				return false
			}
		}
	}
	if cross && !e.phiFreeOperands(v, map[int64]bool{}) {
		return false
	}
	nodes, nesting := e.inlineShape(v, 1)
	return nodes <= maxInlineNodes && nesting <= maxInlineNesting
}
