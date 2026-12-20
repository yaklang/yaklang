package x86

import (
	"golang.org/x/arch/x86/x86asm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

func x87RegName(idx int) string {
	if idx < 0 {
		idx = 0
	} else if idx > 7 {
		idx = 7
	}
	return "st" + string(rune('0'+idx))
}

func x87RegIndex(arg x86asm.Arg) (int, bool) {
	reg, ok := arg.(x86asm.Reg)
	if !ok || reg < x86asm.F0 || reg > x86asm.F7 {
		return 0, false
	}
	return int(reg - x86asm.F0), true
}

func (l *lifter) x87MemBits(ins instruction, fallback uint16) uint16 {
	if ins.inst.MemBytes == 2 || ins.inst.MemBytes == 4 || ins.inst.MemBytes == 8 {
		return uint16(ins.inst.MemBytes * 8)
	}
	return fallback
}

func (l *lifter) readX87(address uint64, idx int) core.ValueID {
	if idx+1 > l.x87Depth {
		if idx+1 <= 8 {
			l.x87Depth = idx + 1
		} else {
			l.x87Depth = 8
		}
	}
	return l.readFloatRegister(address, x87RegName(idx), 64)
}

func (l *lifter) writeX87(address uint64, idx int, value core.ValueID) {
	if idx+1 > l.x87Depth {
		if idx+1 <= 8 {
			l.x87Depth = idx + 1
		} else {
			l.x87Depth = 8
		}
	}
	l.writeFloatRegister(address, x87RegName(idx), 64, value)
}

func (l *lifter) x87Push(ins instruction, value core.ValueID) {
	limit := l.x87Depth
	if limit > 7 {
		limit = 7
	}
	for i := limit - 1; i >= 0; i-- {
		v := l.readFloatRegister(ins.address, x87RegName(i), 64)
		l.writeFloatRegister(ins.address, x87RegName(i+1), 64, v)
	}
	l.writeFloatRegister(ins.address, "st0", 64, value)
	if l.x87Depth < 8 {
		l.x87Depth++
	}
}

func (l *lifter) x87Pop(ins instruction) {
	if l.x87Depth <= 0 {
		return
	}
	limit := l.x87Depth - 1
	if limit > 7 {
		limit = 7
	}
	for i := 0; i < limit; i++ {
		v := l.readFloatRegister(ins.address, x87RegName(i+1), 64)
		l.writeFloatRegister(ins.address, x87RegName(i), 64, v)
	}
	l.x87Depth--
}

func (l *lifter) x87LoadFloat64(ins instruction, mem x86asm.Mem) core.ValueID {
	bits := l.x87MemBits(ins, 64)
	addr := l.address(ins, mem)
	loaded := l.newValue(core.TypeFloat, bits)
	l.emit(core.OpLoad, []core.Operand{l.value(addr)}, []core.Value{loaded}, nil, core.EffectReadMemory, ins.address)
	if bits == 64 {
		return loaded.ID
	}
	res := l.newValue(core.TypeFloat, 64)
	l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.cvt"), l.value(loaded.ID)}, []core.Value{res}, nil, core.EffectNone, ins.address)
	return res.ID
}

func (l *lifter) x87FloatConstInt(ins instruction, v int64) core.ValueID {
	src := l.constant(ins.address, uint64(v), 32)
	res := l.newValue(core.TypeFloat, 64)
	l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.cvt.from_si"), l.value(src)}, []core.Value{res}, nil, core.EffectNone, ins.address)
	return res.ID
}

func (l *lifter) x87BinOp(ins instruction, op core.Opcode, a, b core.ValueID) core.ValueID {
	res := l.newValue(core.TypeFloat, 64)
	l.emit(op, []core.Operand{l.value(a), l.value(b)}, []core.Value{res}, nil, core.EffectNone, ins.address)
	return res.ID
}

// liftX87 lowers common x87 FPU instructions to typed f64 register-stack
// operations using st0..st7. Returns false for unhandled FPU instructions so
// x87Operation keeps its opaque fallback.
func (l *lifter) liftX87(ins instruction) bool {
	op := ins.inst.Op
	a := args(ins)
	switch op {
	case x86asm.FLDZ:
		l.x87Push(ins, l.x87FloatConstInt(ins, 0))
		return true
	case x86asm.FLD1:
		l.x87Push(ins, l.x87FloatConstInt(ins, 1))
		return true
	case x86asm.FLD:
		var src x86asm.Arg
		if len(a) >= 2 {
			src = a[1]
		} else if len(a) == 1 {
			src = a[0]
		} else {
			return false
		}
		if mem, ok := src.(x86asm.Mem); ok {
			val := l.x87LoadFloat64(ins, mem)
			l.x87Push(ins, val)
			return true
		}
		if idx, ok := x87RegIndex(src); ok {
			val := l.readX87(ins.address, idx)
			l.x87Push(ins, val)
			return true
		}
		return false
	case x86asm.FILD:
		var mem x86asm.Mem
		var ok bool
		if len(a) >= 2 {
			mem, ok = a[1].(x86asm.Mem)
		} else if len(a) == 1 {
			mem, ok = a[0].(x86asm.Mem)
		}
		if !ok {
			return false
		}
		bits := l.x87MemBits(ins, 32)
		addr := l.address(ins, mem)
		loaded := l.newValue(core.TypeInteger, bits)
		l.emit(core.OpLoad, []core.Operand{l.value(addr)}, []core.Value{loaded}, nil, core.EffectReadMemory, ins.address)
		res := l.newValue(core.TypeFloat, 64)
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.cvt.from_si"), l.value(loaded.ID)}, []core.Value{res}, nil, core.EffectNone, ins.address)
		l.x87Push(ins, res.ID)
		return true
	case x86asm.FST, x86asm.FSTP:
		pop := op == x86asm.FSTP
		if len(a) == 0 {
			return false
		}
		v := l.readX87(ins.address, 0)
		if mem, ok := a[0].(x86asm.Mem); ok {
			bits := l.x87MemBits(ins, 64)
			out := v
			if bits == 32 {
				narrow := l.newValue(core.TypeFloat, 32)
				l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.cvt"), l.value(v)}, []core.Value{narrow}, nil, core.EffectNone, ins.address)
				out = narrow.ID
			}
			addr := l.address(ins, mem)
			l.emit(core.OpStore, []core.Operand{l.value(addr), l.value(out)}, nil, nil, core.EffectWriteMemory, ins.address)
			if pop {
				l.x87Pop(ins)
			}
			return true
		}
		if idx, ok := x87RegIndex(a[0]); ok {
			l.writeX87(ins.address, idx, v)
			if pop {
				l.x87Pop(ins)
			}
			return true
		}
		return false
	case x86asm.FIST, x86asm.FISTP, x86asm.FISTTP:
		pop := op == x86asm.FISTP || op == x86asm.FISTTP
		if len(a) == 0 {
			return false
		}
		mem, ok := a[0].(x86asm.Mem)
		if !ok {
			return false
		}
		bits := l.x87MemBits(ins, 32)
		v := l.readX87(ins.address, 0)
		res := l.newValue(core.TypeInteger, bits)
		l.emit(core.OpIntrinsic, []core.Operand{symbolOperand("fp.cvt.si"), l.value(v)}, []core.Value{res}, nil, core.EffectNone, ins.address)
		addr := l.address(ins, mem)
		l.emit(core.OpStore, []core.Operand{l.value(addr), l.value(res.ID)}, nil, nil, core.EffectWriteMemory, ins.address)
		if pop {
			l.x87Pop(ins)
		}
		return true
	case x86asm.FXCH:
		k := 1
		if len(a) >= 2 {
			if idx, ok := x87RegIndex(a[1]); ok {
				k = idx
			}
		} else if len(a) == 1 {
			if idx, ok := x87RegIndex(a[0]); ok && idx != 0 {
				k = idx
			}
		}
		v0 := l.readX87(ins.address, 0)
		vk := l.readX87(ins.address, k)
		l.writeX87(ins.address, 0, vk)
		l.writeX87(ins.address, k, v0)
		return true
	case x86asm.FCHS:
		v0 := l.readX87(ins.address, 0)
		zero := l.x87FloatConstInt(ins, 0)
		l.writeX87(ins.address, 0, l.x87BinOp(ins, core.OpSub, zero, v0))
		return true
	case x86asm.FADD, x86asm.FADDP,
		x86asm.FSUB, x86asm.FSUBP, x86asm.FSUBR, x86asm.FSUBRP,
		x86asm.FMUL, x86asm.FMULP,
		x86asm.FDIV, x86asm.FDIVP, x86asm.FDIVR, x86asm.FDIVRP:
		var arith core.Opcode
		var rev, pop bool
		switch op {
		case x86asm.FADD:
			arith = core.OpAdd
		case x86asm.FADDP:
			arith, pop = core.OpAdd, true
		case x86asm.FSUB:
			arith = core.OpSub
		case x86asm.FSUBP:
			arith, pop = core.OpSub, true
		case x86asm.FSUBR:
			arith, rev = core.OpSub, true
		case x86asm.FSUBRP:
			arith, rev, pop = core.OpSub, true, true
		case x86asm.FMUL:
			arith = core.OpMul
		case x86asm.FMULP:
			arith, pop = core.OpMul, true
		case x86asm.FDIV:
			arith = core.OpSDiv
		case x86asm.FDIVP:
			arith, pop = core.OpSDiv, true
		case x86asm.FDIVR:
			arith, rev = core.OpSDiv, true
		case x86asm.FDIVRP:
			arith, rev, pop = core.OpSDiv, true, true
		}
		if len(a) >= 2 {
			if mem, ok := a[1].(x86asm.Mem); ok {
				lhs := l.readX87(ins.address, 0)
				rhs := l.x87LoadFloat64(ins, mem)
				if rev {
					lhs, rhs = rhs, lhs
				}
				l.writeX87(ins.address, 0, l.x87BinOp(ins, arith, lhs, rhs))
				if pop {
					l.x87Pop(ins)
				}
				return true
			}
			dstIdx, okD := x87RegIndex(a[0])
			srcIdx, okS := x87RegIndex(a[1])
			if okD && okS {
				lhs := l.readX87(ins.address, dstIdx)
				rhs := l.readX87(ins.address, srcIdx)
				if rev {
					lhs, rhs = rhs, lhs
				}
				l.writeX87(ins.address, dstIdx, l.x87BinOp(ins, arith, lhs, rhs))
				if pop {
					l.x87Pop(ins)
				}
				return true
			}
		} else if len(a) == 1 {
			if mem, ok := a[0].(x86asm.Mem); ok {
				lhs := l.readX87(ins.address, 0)
				rhs := l.x87LoadFloat64(ins, mem)
				if rev {
					lhs, rhs = rhs, lhs
				}
				l.writeX87(ins.address, 0, l.x87BinOp(ins, arith, lhs, rhs))
				return true
			}
		} else if pop {
			lhs := l.readX87(ins.address, 1)
			rhs := l.readX87(ins.address, 0)
			if rev {
				lhs, rhs = rhs, lhs
			}
			l.writeX87(ins.address, 1, l.x87BinOp(ins, arith, lhs, rhs))
			l.x87Pop(ins)
			return true
		}
		return false
	case x86asm.FUCOMI, x86asm.FUCOMIP, x86asm.FCOMI, x86asm.FCOMIP:
		k := 1
		if len(a) >= 2 {
			if idx, ok := x87RegIndex(a[1]); ok {
				k = idx
			}
		}
		st0 := l.readX87(ins.address, 0)
		stk := l.readX87(ins.address, k)
		l.setFlags(ins, "fcmp", st0, stk)
		if op == x86asm.FUCOMIP || op == x86asm.FCOMIP {
			l.x87Pop(ins)
		}
		return true
	case x86asm.FCMOVB, x86asm.FCMOVE, x86asm.FCMOVBE, x86asm.FCMOVU,
		x86asm.FCMOVNB, x86asm.FCMOVNE, x86asm.FCMOVNBE, x86asm.FCMOVNU:
		var cc string
		switch op {
		case x86asm.FCMOVB:
			cc = "b"
		case x86asm.FCMOVE:
			cc = "e"
		case x86asm.FCMOVBE:
			cc = "be"
		case x86asm.FCMOVU:
			cc = "p"
		case x86asm.FCMOVNB:
			cc = "ae"
		case x86asm.FCMOVNE:
			cc = "ne"
		case x86asm.FCMOVNBE:
			cc = "nbe"
		case x86asm.FCMOVNU:
			cc = "np"
		}
		k := 1
		if len(a) >= 2 {
			if idx, ok := x87RegIndex(a[1]); ok {
				k = idx
			}
		}
		flags := l.readRegister(ins.address, l.profile.Flags, l.profile.Bits)
		cond := l.operation(ins, core.OpIntrinsic, []core.Operand{symbolOperand("cond." + cc), l.value(flags)}, 1, core.EffectReadRegister)
		src := l.readX87(ins.address, k)
		cur := l.readX87(ins.address, 0)
		res := l.newValue(core.TypeFloat, 64)
		l.emit(core.OpSelect, []core.Operand{l.value(cond), l.value(src), l.value(cur)}, []core.Value{res}, nil, core.EffectNone, ins.address)
		l.writeX87(ins.address, 0, res.ID)
		return true
	case x86asm.FNSTCW:
		if len(a) == 0 {
			return false
		}
		mem, ok := a[0].(x86asm.Mem)
		if !ok {
			return false
		}
		addr := l.address(ins, mem)
		val := l.constant(ins.address, 0x037f, 16)
		l.emit(core.OpStore, []core.Operand{l.value(addr), l.value(val)}, nil, nil, core.EffectWriteMemory, ins.address)
		return true
	case x86asm.FLDCW, x86asm.FNOP, x86asm.FWAIT:
		l.emit(core.OpNop, nil, nil, nil, core.EffectNone, ins.address)
		return true
	}
	return false
}
