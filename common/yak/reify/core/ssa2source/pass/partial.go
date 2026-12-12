package pass

import "github.com/yaklang/yaklang/common/yak/ssa"

// SimplifyPartialWrites folds low-byte reads of a partial register write.
// Wider reads still need the old high bits and the new byte's mask.
func SimplifyPartialWrites(program *ssa.Program) int {
	if program == nil {
		return 0
	}
	replaced := 0
	program.Funcs.ForEach(func(_ string, function *ssa.Function) bool {
		replaced += simplifyPartialWrites(function)
		return true
	})
	return replaced
}

func simplifyPartialWrites(fn *ssa.Function) int {
	if fn == nil || fn.IsExtern() {
		return 0
	}
	replaced := 0
	for _, blockID := range fn.Blocks {
		block, ok := fn.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		for _, id := range block.Insts {
			instruction, _ := fn.GetInstructionById(id)
			or, ok := instruction.(*ssa.BinOp)
			if !ok || or == nil || or.Op != ssa.OpOr {
				continue
			}
			high, low := orBinOpValue(or, or.X), orBinOpValue(or, or.Y)
			if isMaskedOr(or, low, high) {
				high, low = low, high
			} else if !isMaskedOr(or, high, low) {
				continue
			}
			if foldByteMerge(or, high, low) {
				replaced++
			}
		}
	}
	return replaced
}

func foldByteMerge(or, high, low *ssa.BinOp) bool {
	old, _ := or.GetValueById(high.X)
	if highBytesZero(old) && len(or.GetUsers()) != 0 {
		ssa.ReplaceValue(or, low, func(ssa.Instruction) bool { return false })
		return true
	}

	// The same merge can feed a byte read and a full register read.
	// Redirect only the byte read, leaving the register binding intact.
	var reads []*ssa.TypeCast
	for _, user := range or.GetUsers() {
		cast, ok := user.(*ssa.TypeCast)
		if !ok || cast.Value != or.GetId() || cast.GetType() == nil {
			continue
		}
		switch cast.GetType().String() {
		case "i8", "int8", "uint8":
			reads = append(reads, cast)
		}
	}
	for _, cast := range reads {
		cast.ReplaceValue(or, low)
		or.RemoveUser(cast)
		low.AddUser(cast)
	}
	return len(reads) != 0
}

func highBytesZero(value ssa.Value) bool {
	if c, ok := ssa.ToConstInst(value); ok && c != nil {
		n, ok := constAddress(c)
		return ok && n <= 0xff
	}
	// A 32-bit register clear is commonly widened to an i64 zero.
	if cast, ok := ssa.ToTypeCast(value); ok && isIntegerSSAType(cast.GetType()) {
		inner, _ := cast.GetValueById(cast.Value)
		c, _ := ssa.ToConstInst(inner)
		return isZeroConstant(c)
	}
	return false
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
	constant, ok := ssa.ToConstInst(value)
	if !ok || constant == nil {
		return false
	}
	mask, ok := constAddress(constant)
	return ok && mask == 255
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
