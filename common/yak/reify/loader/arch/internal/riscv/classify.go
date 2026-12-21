package riscv

import (
	"golang.org/x/arch/riscv64/riscv64asm"
)

// The RISC-V opcode space is organized by name prefix rather than by condition
// bits, so classification works on the mnemonic.

func isLoad(name string) bool {
	// The exclusive loads keep their width suffix after trimming.
	switch trimmed(name) {
	case "lb", "lh", "lw", "ld", "lbu", "lhu", "lwu", "flw", "fld", "lr", "lr.w", "lr.d",
		"c.lw", "c.ld", "c.lwsp", "c.ldsp", "c.flw", "c.fld", "c.flwsp", "c.fldsp":
		return true
	}
	return false
}

func isStore(name string) bool {
	switch trimmed(name) {
	case "sb", "sh", "sw", "sd", "fsw", "fsd", "sc", "sc.w", "sc.d",
		"c.sw", "c.sd", "c.swsp", "c.sdsp", "c.fsw", "c.fsd", "c.fswsp", "c.fsdsp":
		return true
	}
	return false
}

func isAtomic(name string) bool {
	base := trimmed(name)
	for _, prefix := range []string{"amoadd", "amoswap", "amoxor", "amoand", "amoor", "amomin", "amomax", "amominu", "amomaxu"} {
		if len(base) >= len(prefix) && base[:len(prefix)] == prefix {
			return true
		}
	}
	return false
}

// trimmed removes the memory-ordering suffix (aq, rl, aqrl) so classification
// does not have to enumerate every combination. The width suffix is kept: it
// decides the access width and whether an opcode is a load or a store.
func trimmed(name string) string {
	base := name
	for _, suffix := range []string{".aqrl", ".aq", ".rl"} {
		if len(base) > len(suffix) && base[len(base)-len(suffix):] == suffix {
			return base[:len(base)-len(suffix)]
		}
	}
	return base
}

func isBranch(name string) bool {
	switch trimmed(name) {
	case "beq", "bne", "blt", "bge", "bltu", "bgeu",
		"beqz", "bnez", "blez", "bgez", "bltz", "bgtz",
		"c.beqz", "c.bnez":
		return true
	}
	return false
}

func isJump(name string) bool {
	switch name {
	case "jal", "jalr", "j", "jr", "call", "ret", "tail", "c.jal", "c.jalr", "c.j", "c.jr":
		return true
	}
	return false
}

func isCall(op riscv64asm.Op) bool {
	name := opName(op)
	return name == "jal" || name == "jalr" || name == "call" || name == "c.jal" || name == "c.jalr"
}

// isCallInst distinguishes genuine calls (rd != x0, or c.jal/c.jalr/call) from
// intra-function jumps (jal x0, offset / c.j) and returns (jalr x0, 0(x1) / c.jr).
func isCallInst(inst riscv64asm.Inst) bool {
	name := opName(inst.Op)
	switch name {
	case "call", "c.jal", "c.jalr":
		return true
	case "jal", "jalr":
		if inst.Args[0] == nil {
			return false
		}
		rd, _, ok := registerName(argRegister(inst.Args[0]))
		return ok && rd != "" && rd != "x0"
	default:
		return false
	}
}

func isTerminator(op riscv64asm.Op) bool {
	name := opName(op)
	switch name {
	case "jal", "jalr", "j", "jr", "c.j", "c.jr", "ret", "tail", "ebreak", "mret", "sret", "uret", "c.ebreak":
		return true
	}
	if isBranch(name) {
		return true
	}
	return false
}

func isTerminatorInst(inst riscv64asm.Inst) bool {
	name := opName(inst.Op)
	switch name {
	case "j", "jr", "c.j", "c.jr", "ret", "tail", "ebreak", "mret", "sret", "uret", "c.ebreak":
		return true
	case "jal", "jalr":
		return !isCallInst(inst)
	}
	return isBranch(name)
}

func isSystemLike(name string) bool {
	switch name {
	case "ecall", "ebreak", "mret", "sret", "uret", "wfi", "fence", "fence.i", "fence.tso",
		"sfence.vma", "pause",
		"csrrw", "csrrs", "csrrc", "csrrwi", "csrrsi", "csrrci":
		return true
	}
	return false
}

func isFloat(name string) bool {
	if len(name) < 2 {
		return false
	}
	return name[0] == 'f'
}

// branchTarget returns the static target of a branch or jump. A zero offset is
// a valid target (a self-loop), so it is not skipped. Only a PC-relative control
// transfer consults the relocation table: an auipc carries a relocation for the
// data address it materializes, and that address is not a branch target.
func branchTarget(ins instruction) (uint64, bool) {
	name := trimmed(opName(ins.inst.Op))
	control := isBranch(name) || name == "jal" || name == "j" || name == "c.jal" || name == "c.j"
	if !control {
		return 0, false
	}
	if ins.hasTarget {
		return ins.target, true
	}
	for _, arg := range ins.inst.Args {
		if arg == nil {
			break
		}
		if value, ok := signedImmediate(arg); ok {
			return ins.address + uint64(value), true
		}
	}
	return 0, false
}
