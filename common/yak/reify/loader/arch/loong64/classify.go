package loong64

import (
	"strings"

	"golang.org/x/arch/loong64/loong64asm"
)

// LoongArch opcodes are a flat table with an explicit width and type suffix, so
// classification works on the mnemonic.

// isUnknownOpcode reports whether the decoder could not name the word.
func isUnknownOpcode(name string) bool {
	return strings.HasPrefix(name, "op(")
}

// isLoad reports whether the mnemonic reads memory.
func isLoad(name string) bool {
	switch name {
	case "ld.b", "ld.h", "ld.w", "ld.d", "ld.bu", "ld.hu", "ld.wu",
		"ldx.b", "ldx.h", "ldx.w", "ldx.d", "ldx.bu", "ldx.hu", "ldx.wu",
		"ldptr.w", "ldptr.d",
		"fld.s", "fld.d", "fldx.s", "fldx.d", "ll.w", "ll.d":
		return true
	}
	return false
}

// isStore reports whether the mnemonic writes memory.
func isStore(name string) bool {
	switch name {
	case "st.b", "st.h", "st.w", "st.d", "stx.b", "stx.h", "stx.w", "stx.d",
		"stptr.w", "stptr.d",
		"fst.s", "fst.d", "fstx.s", "fstx.d":
		return true
	}
	return false
}

// isBranch reports whether the mnemonic is a conditional branch.
func isBranch(name string) bool {
	switch trimmed(name) {
	case "beq", "bne", "blt", "bge", "bltu", "bgeu", "beqz", "bnez",
		"bltz", "bgez", "bgtz", "blez":
		return true
	}
	return false
}

// isJump reports whether the mnemonic transfers control unconditionally.
func isJump(name string) bool {
	switch trimmed(name) {
	case "b", "bl", "jirl", "jr", "ret", "bgt", "ble", "bgtu", "bleu":
		return true
	}
	return false
}

// isCall reports whether the mnemonic writes a return address.
func isCall(name string) bool {
	return trimmed(name) == "bl"
}

// isIndirectCall reports whether inst is a jirl with a non-zero link register
// (e.g. jirl r1, rj, 0), which performs an indirect function call rather than
// a return or tail jump.
func isIndirectCall(inst loong64asm.Inst) bool {
	if trimmed(nameOf(inst.Op)) != "jirl" {
		return false
	}
	operands := args(inst)
	if len(operands) == 0 {
		return false
	}
	rd, _, ok := argRegister(operands[0])
	return ok && !isZeroRegister(rd)
}

// isTerminator reports whether execution never falls through.
func isTerminator(name string) bool {
	switch trimmed(name) {
	case "jirl", "jr", "ret", "b", "bl", "break", "idle":
		return true
	}
	return false
}

// isTerminatorInst reports whether inst ends control flow without falling
// through. Indirect calls (jirl rd!=r0) and direct calls (bl) return to the
// following instruction and therefore are not terminators.
func isTerminatorInst(inst loong64asm.Inst) bool {
	name := trimmed(nameOf(inst.Op))
	if name == "jirl" {
		return !isIndirectCall(inst)
	}
	if name == "bl" {
		return false
	}
	return isTerminator(name)
}

// isSystemLike reports whether the mnemonic is a system operation.
func isSystemLike(name string) bool {
	switch trimmed(name) {
	case "break", "syscall", "idle", "dbar", "ibar", "preld", "cpucfg",
		"rdtime.d", "rdtimeh.w", "rdtimel.w":
		return true
	}
	return false
}

// isFloat reports whether the mnemonic belongs to the floating-point or vector
// unit. Both have a register file with no data-flow model, so they stay opaque.
func isFloat(name string) bool {
	base := trimmed(name)
	if strings.HasPrefix(base, "v") || strings.HasPrefix(base, "xv") {
		return true
	}
	// The float-condition branches and the FCC transfers belong to the
	// floating-point file as well.
	switch base {
	case "bceqz", "bcnez", "movcf2gr", "movgr2cf", "movfcsr2gr", "movgr2fcsr":
		return true
	}
	if strings.HasPrefix(base, "f") {
		return true
	}
	return false
}

// isAtomic reports whether the mnemonic is an atomic memory operation.
func isAtomic(name string) bool {
	return strings.HasPrefix(trimmed(name), "am")
}

// trimmed removes the memory-ordering suffix so classification does not have to
// enumerate every combination.
func trimmed(name string) string {
	for _, suffix := range []string{".db", ".ib"} {
		if len(name) > len(suffix) && name[len(name)-len(suffix):] == suffix {
			return name[:len(name)-len(suffix)]
		}
	}
	return name
}

// branchTarget returns the static target of a branch or jump. loong64asm's
// OffsetSimm already carries the sign-extended byte displacement.
func branchTarget(name string, operands []loong64asm.Arg, address uint64) (uint64, bool) {
	if !isBranch(name) && !isJump(name) {
		return 0, false
	}
	for _, arg := range operands {
		offset, ok := arg.(loong64asm.OffsetSimm)
		if !ok {
			continue
		}
		return address + uint64(int64(offset.Imm)), true
	}
	return 0, false
}
