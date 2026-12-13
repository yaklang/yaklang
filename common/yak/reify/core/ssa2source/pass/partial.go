package pass

import "github.com/yaklang/yaklang/common/yak/ssa"

// SimplifyPartialWrites removes the `old & ~0xff | low & 0xff` merge that is
// produced by a byte register write followed by a zero-extension. The low-byte
// value is the actual result of that sequence.
func SimplifyPartialWrites(program *ssa.Program) int {
	if program == nil {
		return 0
	}
	replaced := 0
	program.Funcs.ForEach(func(_ string, function *ssa.Function) bool {
		if function == nil || function.IsExtern() {
			return true
		}
		for _, blockID := range function.Blocks {
			block, ok := function.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, instructionID := range block.Insts {
				instruction, ok := function.GetInstructionById(instructionID)
				if !ok || instruction == nil {
					continue
				}
				or, ok := instruction.(*ssa.BinOp)
				if !ok || or == nil || or.Op != ssa.OpOr {
					continue
				}
				left, right := orBinOpValue(or, or.X), orBinOpValue(or, or.Y)
				if left == nil || right == nil {
					continue
				}
				var high, low *ssa.BinOp
				if isMaskedOr(or, left, right) {
					high, low = left, right
				} else if isMaskedOr(or, right, left) {
					high, low = right, left
				}
				if high == nil || low == nil || low.X == 0 {
					continue
				}
				// Only drop the `old & ~0xff` high part when it is provably zero
				// (e.g. a small constant with no bits above byte 0) or every user
				// of `or` truncates/masks the result to <= 8 bits.
				if !highBitsKnownZero(or, high.X) && !allUsersTruncateToByte(or) {
					continue
				}
				// Replace with `low` (`src & 0xff`), not unmasked `low.X`, unless
				// `low.X` is already provably 8-bit wide.
				var replacement ssa.Value = low
				if src, ok := or.GetValueById(low.X); ok && src != nil && isByteWideValue(src) {
					replacement = src
				}
				ssa.ReplaceValue(or, replacement, func(instruction ssa.Instruction) bool {
					return instruction == or
				})
				replaced++
			}
		}
		return true
	})
	return replaced
}

func orBinOpValue(instruction ssa.Instruction, id int64) *ssa.BinOp {
	value, ok := instruction.GetValueById(id)
	if !ok || value == nil {
		return nil
	}
	bin, _ := value.(*ssa.BinOp)
	return bin
}

func isMaskedOr(instruction ssa.Instruction, high, low *ssa.BinOp) bool {
	return high != nil && low != nil &&
		high.Op == ssa.OpAndNot && low.Op == ssa.OpAnd &&
		isMask255(instruction, high.Y) && isMask255(instruction, low.Y)
}

func isMask255(instruction ssa.Instruction, id int64) bool {
	value, ok := instruction.GetValueById(id)
	if !ok || value == nil {
		return false
	}
	if cast, ok := ssa.ToTypeCast(value); ok && cast != nil {
		value, ok = cast.GetValueById(cast.Value)
		if !ok || value == nil {
			return false
		}
	}
	constant, ok := ssa.ToConstInst(value)
	if !ok || constant == nil {
		return false
	}
	switch raw := constant.GetRawValue().(type) {
	case int:
		return raw == 255
	case int64:
		return raw == 255
	case uint64:
		return raw == 255
	case uint32:
		return raw == 255
	default:
		return false
	}
}

func isByteWideType(typ ssa.Type) bool {
	if typ == nil {
		return false
	}
	switch typ.String() {
	case "i8", "u8", "s8", "i1", "bool":
		return true
	}
	return false
}

func isByteWideValue(v ssa.Value) bool {
	if v == nil {
		return false
	}
	return isByteWideType(v.GetType())
}

func highBitsKnownZero(instruction ssa.Instruction, id int64) bool {
	value, ok := instruction.GetValueById(id)
	if !ok || value == nil {
		return false
	}
	if isByteWideValue(value) {
		return true
	}
	if bin, ok := value.(*ssa.BinOp); ok && bin != nil && bin.Op == ssa.OpAnd && isMask255(bin, bin.Y) {
		return true
	}
	if cast, ok := ssa.ToTypeCast(value); ok && cast != nil {
		if isByteWideType(cast.GetType()) {
			return true
		}
		if inner, ok := cast.GetValueById(cast.Value); ok && inner != nil {
			value = inner
		}
	}
	constant, ok := ssa.ToConstInst(value)
	if !ok || constant == nil {
		return false
	}
	switch raw := constant.GetRawValue().(type) {
	case int:
		return uint64(raw)&^uint64(0xff) == 0
	case int8:
		return raw >= 0
	case int16:
		return uint64(raw)&^uint64(0xff) == 0
	case int32:
		return uint64(raw)&^uint64(0xff) == 0
	case int64:
		return uint64(raw)&^uint64(0xff) == 0
	case uint:
		return uint64(raw)&^uint64(0xff) == 0
	case uint8:
		return true
	case uint16:
		return raw&^uint16(0xff) == 0
	case uint32:
		return raw&^uint32(0xff) == 0
	case uint64:
		return raw&^uint64(0xff) == 0
	default:
		return false
	}
}

func allUsersTruncateToByte(or *ssa.BinOp) bool {
	users := or.GetUsers()
	if len(users) == 0 {
		return false
	}
	for _, user := range users {
		if user == nil {
			continue
		}
		if cast, ok := ssa.ToTypeCast(user); ok && cast != nil && isByteWideType(cast.GetType()) {
			continue
		}
		if bin, ok := user.(*ssa.BinOp); ok && bin != nil && bin.Op == ssa.OpAnd {
			if (bin.X == or.GetId() && isMask255(bin, bin.Y)) || (bin.Y == or.GetId() && isMask255(bin, bin.X)) {
				continue
			}
		}
		return false
	}
	return true
}
