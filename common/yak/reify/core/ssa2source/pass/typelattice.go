package pass

import (
	"strings"

	"github.com/yaklang/yaklang/common/yak/ssa"
)

// LatticeKind is one level of the unified bidirectional SSA type lattice.
// Bottom means no evidence yet, and Top means constraints conflicted or name
// a non-scalar type that this pass must preserve.
type LatticeKind uint8

const (
	LatticeBottom LatticeKind = iota
	LatticeBool
	LatticeInt
	LatticeFloat
	LatticePointer
	LatticeTop
)

// TypeLattice is one scalar type in the unified type lattice. Pointer bits are
// stored in Bits. Signed applies only to LatticeInt.
type TypeLattice struct {
	Kind   LatticeKind
	Bits   uint8
	Signed bool
}

func (t TypeLattice) IsConcrete() bool {
	return t.Kind != LatticeBottom && t.Kind != LatticeTop
}

// SSATypeName maps a concrete lattice value back to the SSA type spelling used
// by the C renderer. Ambiguous or bottom values return "".
func (t TypeLattice) SSATypeName() string {
	switch t.Kind {
	case LatticeBool:
		return "i1"
	case LatticeFloat:
		if t.Bits == 32 {
			return "f32"
		}
		return "f64"
	case LatticePointer:
		if t.Bits == 32 {
			return "ptr32"
		}
		return "ptr64"
	case LatticeInt:
		if t.Bits <= 1 {
			return "i1"
		}
		if t.Bits > 64 {
			t.Bits = 64
		}
		prefix := "i"
		if t.Signed {
			prefix = "int"
		}
		return prefix + itoaLattice(t.Bits)
	}
	return ""
}

func itoaLattice(bits uint8) string {
	switch bits {
	case 8:
		return "8"
	case 16:
		return "16"
	case 32:
		return "32"
	}
	return "64"
}

func typeLatticeOfSSAType(typ ssa.Type) TypeLattice {
	if typ == nil {
		return TypeLattice{}
	}
	name := strings.TrimSpace(typ.String())
	switch name {
	case "", "any", "undefined", "<nil>", "void", "future", "interface{}":
		return TypeLattice{}
	}
	if typ.GetTypeKind() == ssa.BooleanTypeKind || name == "i1" || name == "bool" {
		return TypeLattice{Kind: LatticeBool, Bits: 1}
	}
	if typ.GetTypeKind() == ssa.StringTypeKind {
		return TypeLattice{Kind: LatticeTop}
	}
	if name == "size_t" {
		return TypeLattice{Kind: LatticeInt, Bits: 64}
	}
	if strings.HasPrefix(name, "ptr") || strings.Contains(name, "*") {
		bits := uint8(64)
		if strings.Contains(name, "32") || strings.HasPrefix(name, "ptr32") {
			bits = 32
		}
		return TypeLattice{Kind: LatticePointer, Bits: bits}
	}
	if strings.HasPrefix(name, "f") {
		bits := 0
		for _, r := range name[1:] {
			if r >= '0' && r <= '9' {
				bits = bits*10 + int(r-'0')
			} else {
				bits = 0
				break
			}
		}
		if bits == 32 || bits == 64 {
			return TypeLattice{Kind: LatticeFloat, Bits: uint8(bits)}
		}
		return TypeLattice{Kind: LatticeFloat, Bits: 64}
	}
	signed := false
	lower := strings.ToLower(name)
	digits := ""
	switch {
	case strings.HasPrefix(lower, "uint"):
		digits = lower[len("uint"):]
	case strings.HasPrefix(lower, "int"):
		digits = lower[len("int"):]
		signed = true
	case strings.HasPrefix(lower, "u"):
		digits = lower[1:]
	case strings.HasPrefix(lower, "i"):
		digits = lower[1:]
	default:
		return TypeLattice{Kind: LatticeTop}
	}
	bits := 0
	for _, r := range digits {
		if r < '0' || r > '9' {
			return TypeLattice{Kind: LatticeTop}
		}
		bits = bits*10 + int(r-'0')
	}
	switch bits {
	case 1:
		return TypeLattice{Kind: LatticeBool, Bits: 1}
	case 8, 16, 32, 64:
		return TypeLattice{Kind: LatticeInt, Bits: uint8(bits), Signed: signed}
	default:
		return TypeLattice{Kind: LatticeTop}
	}
}

func joinLattice(a, b TypeLattice) TypeLattice {
	if a.Kind == LatticeBottom {
		return b
	}
	if b.Kind == LatticeBottom {
		return a
	}
	if a.Kind == LatticeTop || b.Kind == LatticeTop {
		return TypeLattice{Kind: LatticeTop}
	}
	if a.Kind == b.Kind {
		switch a.Kind {
		case LatticeBool:
			return a
		case LatticeFloat:
			if a.Bits == b.Bits {
				return a
			}
			if a.Bits == 64 || b.Bits == 64 {
				return TypeLattice{Kind: LatticeFloat, Bits: 64}
			}
			return TypeLattice{Kind: LatticeTop}
		case LatticePointer:
			if a.Bits == b.Bits {
				return a
			}
			if a.Bits == 64 || b.Bits == 64 {
				return TypeLattice{Kind: LatticePointer, Bits: 64}
			}
			return TypeLattice{Kind: LatticePointer, Bits: 32}
		case LatticeInt:
			if a.Bits == b.Bits {
				if a.Signed == b.Signed {
					return a
				}
				return TypeLattice{Kind: LatticeTop}
			}
			wide, narrow := a, b
			if b.Bits > a.Bits {
				wide, narrow = b, a
			}
			if wide.Signed != narrow.Signed {
				return TypeLattice{Kind: LatticeTop}
			}
			return wide
		}
	}
	return TypeLattice{Kind: LatticeTop}
}

func latticeAt(values []TypeLattice, id int64) TypeLattice {
	if id <= 0 || id >= int64(len(values)) {
		return TypeLattice{}
	}
	return values[id]
}

func liveAt(live []bool, id int64) bool {
	return id > 0 && id < int64(len(live)) && live[id]
}

// SolveTypeLattice computes a bidirectional scalar type lattice over the SSA
// program without mutating it. Unspecified values start at Bottom and fixed
// SSA types are treated as ground facts. Casts, arithmetic, phis, returns and
// internal call boundaries propagate constraints to a fixed point.
func SolveTypeLattice(program *ssa.Program) map[int64]TypeLattice {
	result, present := solveTypeLattice(program)
	out := make(map[int64]TypeLattice)
	for id, ok := range present {
		if ok {
			out[int64(id)] = result[id]
		}
	}
	return out
}

func solveTypeLattice(program *ssa.Program) ([]TypeLattice, []bool) {
	if program == nil {
		return nil, nil
	}
	estimate := 0
	program.Funcs.ForEach(func(_ string, function *ssa.Function) bool {
		if function == nil || function.IsExtern() {
			return true
		}
		estimate += len(function.Params)
		for _, blockID := range function.Blocks {
			block, ok := function.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			estimate += len(block.Phis) + len(block.Insts)
		}
		return true
	})
	if estimate < 16 {
		estimate = 16
	}
	size := estimate + estimate/4 + 16
	result := make([]TypeLattice, size)
	present := make([]bool, size)
	fixed := make([]bool, size)
	grow := func(n int64) {
		if n <= int64(len(result)) {
			return
		}
		newSize := int64(len(result)) * 2
		if newSize < n {
			newSize = n
		}
		nextResult := make([]TypeLattice, newSize)
		copy(nextResult, result)
		result = nextResult
		nextPresent := make([]bool, newSize)
		copy(nextPresent, present)
		present = nextPresent
		nextFixed := make([]bool, newSize)
		copy(nextFixed, fixed)
		fixed = nextFixed
	}
	addValue := func(value ssa.Value) {
		if value == nil {
			return
		}
		id := value.GetId()
		if id <= 0 {
			return
		}
		if id >= int64(len(result)) {
			grow(id + 1)
		}
		if present[id] {
			return
		}
		present[id] = true
		initial := typeLatticeOfSSAType(value.GetType())
		if initial.Kind != LatticeBottom {
			fixed[id] = true
		}
		result[id] = initial
	}
	type functionInfo struct {
		params []int64
		ret    TypeLattice
	}
	funcs := make(map[string]*functionInfo)
	type returnRef struct {
		fn  *functionInfo
		ids []int64
	}
	var returns []returnRef
	program.Funcs.ForEach(func(name string, function *ssa.Function) bool {
		if function == nil || function.IsExtern() {
			return true
		}
		info := &functionInfo{}
		for _, id := range function.Params {
			if value, ok := function.GetValueById(id); ok && value != nil {
				addValue(value)
				info.params = append(info.params, id)
			}
		}
		funcs[function.GetName()] = info
		for _, blockID := range function.Blocks {
			block, ok := function.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, id := range block.Phis {
				if inst, ok := function.GetInstructionById(id); ok {
					if value, ok := ssa.ToValue(inst); ok {
						addValue(value)
					}
				}
			}
			for _, id := range block.Insts {
				inst, ok := function.GetInstructionById(id)
				if !ok || inst == nil {
					continue
				}
				if value, ok := ssa.ToValue(inst); ok {
					addValue(value)
				}
				switch item := inst.(type) {
				case *ssa.Phi:
					for _, edge := range item.Edge {
						if value, ok := function.GetValueById(edge); ok {
							addValue(value)
						}
					}
				case *ssa.BinOp:
					if value, ok := function.GetValueById(item.X); ok {
						addValue(value)
					}
					if value, ok := function.GetValueById(item.Y); ok {
						addValue(value)
					}
				case *ssa.UnOp:
					if value, ok := function.GetValueById(item.X); ok {
						addValue(value)
					}
				case *ssa.TypeCast:
					if value, ok := function.GetValueById(item.Value); ok {
						addValue(value)
					}
				case *ssa.Call:
					if value, ok := function.GetValueById(item.Method); ok {
						addValue(value)
					}
					for _, argID := range item.Args {
						if value, ok := function.GetValueById(argID); ok {
							addValue(value)
						}
					}
				case *ssa.Return:
					var ids []int64
					for _, resultID := range item.Results {
						if value, ok := function.GetValueById(resultID); ok {
							addValue(value)
						}
						ids = append(ids, resultID)
					}
					returns = append(returns, returnRef{fn: info, ids: ids})
				}
			}
		}
		return true
	})
	joinValue := func(id int64, typ TypeLattice) bool {
		if id == 0 || typ.Kind == LatticeBottom {
			return false
		}
		if typ.Kind == LatticePointer {
			// The C renderer has a dedicated pointer-view pass that keeps
			// offsets and aliases numeric. Synthesizing plain ptr64 SSA types
			// here would turn loop offsets into void * declarations and bypass
			// that pass. Pointer lattice values stay visible for explicit SSA
			// types, but never rewrite an unspecified value.
			return false
		}
		if !liveAt(present, id) {
			return false
		}
		if fixed[id] {
			// Explicit SSA types remain ground truth. Only verify through the
			// join for conflict reporting without overwriting them.
			return false
		}
		merged := joinLattice(result[id], typ)
		if merged == result[id] {
			return false
		}
		result[id] = merged
		return true
	}
	live := func(id int64) bool {
		return liveAt(present, id)
	}
	for round := 0; round < 16; round++ {
		changed := false
		program.Funcs.ForEach(func(name string, function *ssa.Function) bool {
			if function == nil || function.IsExtern() {
				return true
			}
			info := funcs[function.GetName()]
			for _, blockID := range function.Blocks {
				block, ok := function.GetBasicBlockByID(blockID)
				if !ok || block == nil {
					continue
				}
				for _, id := range block.Phis {
					inst, ok := function.GetInstructionById(id)
					phi, okPhi := ssa.ToPhi(inst)
					if !ok || !okPhi || phi == nil {
						continue
					}
					joined := latticeAt(result, phi.GetId())
					for _, edge := range phi.Edge {
						if live(edge) {
							joined = joinLattice(joined, latticeAt(result, edge))
						}
					}
					if joinValue(phi.GetId(), joined) {
						changed = true
					}
					if joined.Kind != LatticeBottom && joined.Kind != LatticeTop {
						for _, edge := range phi.Edge {
							if live(edge) && joinValue(edge, joined) {
								changed = true
							}
						}
					}
				}
				for _, id := range block.Insts {
					inst, ok := function.GetInstructionById(id)
					if !ok || inst == nil {
						continue
					}
					switch item := inst.(type) {
					case *ssa.BinOp:
						var opType TypeLattice
						switch item.Op {
						case ssa.OpEq, ssa.OpNotEq, ssa.OpLt, ssa.OpLtEq, ssa.OpGt, ssa.OpGtEq:
							opType = TypeLattice{Kind: LatticeBool, Bits: 1}
						case ssa.OpLogicAnd, ssa.OpLogicOr:
							opType = TypeLattice{Kind: LatticeBool, Bits: 1}
						case ssa.OpShl, ssa.OpShr, ssa.OpUShr:
							if live(item.X) {
								opType = latticeAt(result, item.X)
							}
						default:
							lx, ly := latticeAt(result, item.X), latticeAt(result, item.Y)
							if lx.Kind == LatticeBottom {
								opType = ly
							} else if ly.Kind == LatticeBottom {
								opType = lx
							} else if lx.Kind == LatticePointer && ly.Kind == LatticeInt {
								opType = lx
							} else if ly.Kind == LatticePointer && lx.Kind == LatticeInt {
								opType = ly
							} else {
								opType = joinLattice(lx, ly)
							}
						}
						if value, ok := ssa.ToValue(inst); ok && opType.Kind != LatticeTop {
							if joinValue(value.GetId(), opType) {
								changed = true
							}
						}
						if opType.Kind == LatticeInt || opType.Kind == LatticePointer {
							for _, operand := range []int64{item.X, item.Y} {
								if live(operand) && latticeAt(result, operand).Kind == LatticeBottom && joinValue(operand, opType) {
									changed = true
								}
							}
						}
					case *ssa.UnOp:
						var opType TypeLattice
						switch item.Op {
						case ssa.OpNot:
							opType = TypeLattice{Kind: LatticeBool, Bits: 1}
						default:
							opType = latticeAt(result, item.X)
						}
						if value, ok := ssa.ToValue(inst); ok && joinValue(value.GetId(), opType) {
							changed = true
						}
						if live(item.X) && latticeAt(result, item.X).Kind == LatticeBottom && opType.Kind != LatticeTop && joinValue(item.X, opType) {
							changed = true
						}
					case *ssa.TypeCast:
						target := typeLatticeOfSSAType(item.GetType())
						if value, ok := ssa.ToValue(inst); ok && joinValue(value.GetId(), target) {
							changed = true
						}
						if live(item.Value) && target.Kind != LatticeTop && target.Kind != LatticeBottom && joinValue(item.Value, target) {
							changed = true
						}
					case *ssa.Call:
						if callee, ok := function.GetValueById(item.Method); ok && callee != nil {
							if info := funcs[callee.GetName()]; info != nil {
								if value, ok := ssa.ToValue(inst); ok && joinValue(value.GetId(), info.ret) {
									changed = true
								}
								for index, argID := range item.Args {
									if index >= len(info.params) {
										break
									}
									paramID := info.params[index]
									if live(argID) && live(paramID) {
										if latticeAt(result, paramID).Kind == LatticeBottom && joinValue(paramID, latticeAt(result, argID)) {
											changed = true
										}
										if latticeAt(result, argID).Kind == LatticeBottom && joinValue(argID, latticeAt(result, paramID)) {
											changed = true
										}
									}
								}
							}
						}
					case *ssa.Return:
						if info != nil {
							for _, resultID := range item.Results {
								if live(resultID) {
									joined := joinLattice(info.ret, latticeAt(result, resultID))
									if joined != info.ret {
										info.ret = joined
										changed = true
									}
								}
							}
						}
					}
				}
			}
			_ = name
			return true
		})
		if !changed {
			break
		}
	}
	return result, present
}

// InferTypeLattice fills SSA values whose type is unspecified (`any` or nil)
// with concrete scalar types derived by SolveTypeLattice. Explicit SSA types
// are never overwritten.
func InferTypeLattice(program *ssa.Program) int {
	if program == nil {
		return 0
	}
	lattice, _ := solveTypeLattice(program)
	changed := 0
	program.Funcs.ForEach(func(_ string, function *ssa.Function) bool {
		if function == nil || function.IsExtern() {
			return true
		}
		apply := func(value ssa.Value) {
			if value == nil {
				return
			}
			if existing := typeLatticeOfSSAType(value.GetType()); existing.Kind != LatticeBottom {
				return
			}
			typ := latticeAt(lattice, value.GetId())
			name := typ.SSATypeName()
			if name == "" {
				return
			}
			value.SetType(ssa.NewBasicType(ssa.NumberTypeKind, name))
			changed++
		}
		for _, id := range function.Params {
			if value, ok := function.GetValueById(id); ok {
				apply(value)
			}
		}
		for _, blockID := range function.Blocks {
			block, ok := function.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, id := range block.Phis {
				if inst, ok := function.GetInstructionById(id); ok {
					if value, ok := ssa.ToValue(inst); ok {
						apply(value)
					}
				}
			}
			for _, id := range block.Insts {
				if inst, ok := function.GetInstructionById(id); ok {
					if value, ok := ssa.ToValue(inst); ok {
						apply(value)
					}
				}
			}
		}
		return true
	})
	return changed
}
