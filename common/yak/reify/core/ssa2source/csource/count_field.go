package csource

import (
	"slices"

	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Register merges can make a saved allocation count look like an address.
// Refine a single-word field only when all accesses agree on the same cell
// and each update passes the count to a known size parameter.
func (e *ssaEmitter) planCountFields() {
	if e.model.HasDWARF || e.p.pointerSize != 8 || len(e.model.Structs) == 0 {
		return
	}
	type cell struct {
		base, load ssa.Value
		writes     []ssa.Value
		conflict   bool
	}
	cells := make(map[*StructDef]*cell)
	for _, def := range e.model.Structs {
		if def.Size == 8 && len(def.Fields) == 1 && def.Fields[0].Offset == 0 && def.Fields[0].Size == 8 && isVoidPointerCType(def.Fields[0].Type) {
			cells[def] = &cell{}
		}
	}
	if len(cells) == 0 {
		return
	}
	addresses := make(map[int64]bool)
	for fn, effects := range e.machine.Effects {
		for _, fx := range effects {
			base := fx.Address
			if base == nil {
				continue
			}
			addresses[base.GetId()] = true
			if cast, ok := base.(*ssa.TypeCast); ok {
				base, _ = fn.GetValueById(cast.Value)
			}
			if base == nil {
				continue
			}
			addresses[base.GetId()] = true
			ptr := e.model.Recovered[base.GetId()]
			if ptr == nil || ptr.Elem == nil || ptr.Elem.Kind != TypeStruct {
				continue
			}
			c := cells[e.model.Structs[ptr.Elem.Name]]
			if c == nil {
				continue
			}
			if c.base == nil {
				c.base = base
			}
			_, param := base.(*ssa.Parameter)
			if !param || base != c.base || fx.Width != 64 || fx.Bytes != nil {
				c.conflict = true
			} else if fx.Kind == ssamachine.Load {
				if c.load != nil || fx.Result == nil {
					c.conflict = true
				}
				c.load = fx.Result
			} else {
				c.writes = append(c.writes, fx.Value)
			}
		}
	}
	for def, c := range cells {
		if c.conflict || c.load == nil || len(c.writes) == 0 || !e.countUses(c.load, c.writes, addresses, false) {
			continue
		}
		for _, value := range c.writes {
			if !countUpdate(value, c.load.GetId()) || !e.countUses(value, c.writes, addresses, true) {
				c.conflict = true
				break
			}
		}
		if !c.conflict {
			def.Fields[0].Name = "field_0x0_count"
			def.Fields[0].Type = &CType{Kind: TypeUInt, Size: 8, Bits: 64, Alias: "size_t"}
		}
	}
}

func countUpdate(value ssa.Value, load int64) bool {
	switch v := value.(type) {
	case *ssa.BinOp:
		if v.Op != ssa.OpAdd || (v.X != load && v.Y != load) || !integerSum(v, false, false) {
			return false
		}
	case *ssa.Phi:
		if len(v.Edge) != 2 {
			return false
		}
		other := v.Edge[0]
		if other == load {
			other = v.Edge[1]
		} else if v.Edge[1] != load {
			return false
		}
		input, _ := v.GetValueById(other)
		op, ok := ssa.ToBinOp(input)
		return ok && op.Op == ssa.OpDiv
	default:
		return false
	}
	return true
}

// Check both SSA users and memory effects: dereferences may have no SSA user.
func (e *ssaEmitter) countUses(value ssa.Value, writes []ssa.Value, addresses map[int64]bool, requireSize bool) bool {
	if addresses[value.GetId()] {
		return false
	}
	found := false
	for _, user := range value.GetUsers() {
		switch u := user.(type) {
		case *ssa.Call:
			if !e.argumentKind(u, value.GetId(), symbol.Size) {
				return false
			}
			found = true
		case *ssa.Phi:
			if addresses[u.GetId()] || (!slices.Contains(writes, ssa.Value(u)) && hasNonPhiUse(u, map[int64]bool{}, 0)) {
				return false
			}
		case *ssa.BinOp:
			switch u.Op {
			case ssa.OpAnd, ssa.OpShr, ssa.OpEq, ssa.OpNotEq, ssa.OpLt, ssa.OpGtEq:
			case ssa.OpAdd:
				if !slices.Contains(writes, ssa.Value(u)) {
					return false
				}
			default:
				return false
			}
		case *ssa.If:
		default:
			return false
		}
	}
	return found || !requireSize
}
