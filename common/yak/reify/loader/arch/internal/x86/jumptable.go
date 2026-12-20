package x86

import (
	"encoding/binary"
	"sort"

	"golang.org/x/arch/x86/x86asm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

const (
	maxJumpTableBound  = 65536
	maxJumpTableScan   = 65536
	maxJumpTableWindow = 32
)

// resolvedJumpTable describes an indirect switch jump whose target table was
// resolved from image memory so the lifter can materialize all case edges in
// the LowIR CFG.
type resolvedJumpTable struct {
	jmpAddr       uint64
	captureAddr   uint64
	loadAddr      uint64
	loadDst       x86asm.Reg
	indexReg      x86asm.Reg
	indexBits     uint16
	targets       []uint64
	defaultTarget uint64
}

func resolveJumpTables(decoded []instruction, profile Profile, readMem func(uint64, int) ([]byte, bool), relocs []core.Relocation, lookupRelocs func(uint64) []core.Relocation, regionStart, regionEnd uint64, canDecodeAt func(uint64) bool) map[uint64]resolvedJumpTable {
	if readMem == nil || len(decoded) == 0 {
		return nil
	}
	funcStart := regionStart
	funcEnd := regionEnd
	if funcEnd <= funcStart {
		funcStart = decoded[0].address
		funcEnd = decoded[len(decoded)-1].address + uint64(decoded[len(decoded)-1].size)
	}
	isCodeTarget := func(addr uint64) bool {
		if addr < funcStart || addr >= funcEnd {
			return false
		}
		if hasDecodedAddress(decoded, addr) {
			return true
		}
		if canDecodeAt != nil {
			return canDecodeAt(addr)
		}
		return false
	}

	var tables map[uint64]resolvedJumpTable
	for i := range decoded {
		ins := decoded[i]
		if ins.inst.Op != x86asm.JMP {
			continue
		}
		if _, direct := directTarget(ins); direct {
			continue
		}
		jt, ok := matchJumpTableAt(decoded, i, profile, readMem, relocs, lookupRelocs, isCodeTarget)
		if !ok {
			continue
		}
		if tables == nil {
			tables = make(map[uint64]resolvedJumpTable)
		}
		tables[ins.address] = jt
	}
	return tables
}

func matchJumpTableAt(decoded []instruction, jmpIdx int, profile Profile, readMem func(uint64, int) ([]byte, bool), relocs []core.Relocation, lookupRelocs func(uint64) []core.Relocation, isCodeTarget func(uint64) bool) (resolvedJumpTable, bool) {
	jmpIns := decoded[jmpIdx]
	jmpArgs := args(jmpIns)
	if len(jmpArgs) != 1 {
		return resolvedJumpTable{}, false
	}

	// Pattern 1: jmp [index*4 + tableAddr] (32-bit absolute) or jmp [index*8 + tableAddr] (64-bit absolute).
	if mem, ok := jmpArgs[0].(x86asm.Mem); ok {
		return matchDirectMemJumpTable(decoded, jmpIdx, jmpIns.address, mem, profile, readMem, relocs, lookupRelocs, isCodeTarget)
	}

	jmpReg, ok := jmpArgs[0].(x86asm.Reg)
	if !ok {
		return resolvedJumpTable{}, false
	}
	jmpCanon := canonicalX86Reg(jmpReg)
	if jmpCanon == "" {
		return resolvedJumpTable{}, false
	}

	// Pattern 2 (x64 PIC): lea base, [rip+disp]; movsxd/mov off, [base+idx*4]; add jmpReg, other; jmp jmpReg
	if jt, ok := matchPICJumpTable(decoded, jmpIdx, jmpCanon, profile, readMem, relocs, lookupRelocs, isCodeTarget); ok {
		return jt, true
	}

	// Pattern 3 (indirect load): mov jmpReg, [idx*4 + tableAddr] / [base + idx*8]; jmp jmpReg
	if jt, ok := matchIndirectLoadJumpTable(decoded, jmpIdx, jmpCanon, profile, readMem, relocs, lookupRelocs, isCodeTarget); ok {
		return jt, true
	}

	return resolvedJumpTable{}, false
}

func relocAtAddr(relocs []core.Relocation, lookupRelocs func(uint64) []core.Relocation, addr uint64) (core.Relocation, bool) {
	for i := len(relocs) - 1; i >= 0; i-- {
		r := relocs[i]
		if r.Address == addr && r.IsResolved() {
			return r, true
		}
	}
	if lookupRelocs != nil {
		found := lookupRelocs(addr)
		for i := len(found) - 1; i >= 0; i-- {
			r := found[i]
			if r.Address == addr && r.IsResolved() {
				return r, true
			}
		}
	}
	return core.Relocation{}, false
}

func leaRIPTarget(ins instruction, mem x86asm.Mem, relocs []core.Relocation) uint64 {
	nextPC := ins.address + uint64(ins.size)
	for i := len(relocs) - 1; i >= 0; i-- {
		r := relocs[i]
		if r.Address >= ins.address && r.Address < nextPC && r.IsResolved() && r.Value != 0 {
			switch r.Type {
			case "R_X86_64_PC32", "R_X86_64_PC64", "R_X86_64_PLT32", "R_386_PC32":
				return uint64(int64(r.Value) + int64(nextPC-r.Address))
			default:
				return r.Value
			}
		}
	}
	return uint64(int64(nextPC) + int64(int32(mem.Disp)))
}

func matchDirectMemJumpTable(decoded []instruction, jmpIdx int, captureAddr uint64, mem x86asm.Mem, profile Profile, readMem func(uint64, int) ([]byte, bool), relocs []core.Relocation, lookupRelocs func(uint64) []core.Relocation, isCodeTarget func(uint64) bool) (resolvedJumpTable, bool) {
	if mem.Index == 0 {
		return resolvedJumpTable{}, false
	}
	elemSize := int(mem.Scale)
	if (profile.Mode == 32 && elemSize != 4) || (profile.Mode == 64 && elemSize != 8 && elemSize != 4) {
		return resolvedJumpTable{}, false
	}
	var tableAddr uint64
	if mem.Base == 0 {
		if mem.Disp <= 0 {
			return resolvedJumpTable{}, false
		}
		tableAddr = uint64(mem.Disp)
	} else {
		// Position-independent computed-goto / switch table:
		// `lea base, [rip + disp]; ...; jmp qword ptr [base + idx*8 (+ disp2)]`.
		baseCanon := canonicalX86Reg(mem.Base)
		if baseCanon == "" {
			return resolvedJumpTable{}, false
		}
		limit := jmpIdx - 512
		if limit < 0 {
			limit = 0
		}
		for j := jmpIdx - 1; j >= limit; j-- {
			leaIns := decoded[j]
			if leaIns.inst.Op == x86asm.LEA {
				la := args(leaIns)
				if len(la) == 2 {
					ldst, ok1 := la[0].(x86asm.Reg)
					lmem, ok2 := la[1].(x86asm.Mem)
					if ok1 && ok2 && canonicalX86Reg(ldst) == baseCanon && lmem.Index == 0 {
						if lmem.Base == x86asm.RIP {
							tableAddr = uint64(int64(leaRIPTarget(leaIns, lmem, relocs)) + mem.Disp)
							break
						}
						if lmem.Base == 0 && lmem.Disp > 0 {
							tableAddr = uint64(lmem.Disp + mem.Disp)
							break
						}
					}
				}
			}
			if insClobbersReg(leaIns, baseCanon) {
				break
			}
		}
		if tableAddr == 0 {
			return resolvedJumpTable{}, false
		}
	}
	bound, defTarget := findSwitchBound(decoded, jmpIdx, isCodeTarget)
	targets := readAbsoluteTargetsReloc(tableAddr, elemSize, bound, relocs, lookupRelocs, readMem, isCodeTarget)
	if len(targets) < 2 {
		return resolvedJumpTable{}, false
	}
	idxBits := regBitWidth(profile, mem.Index)
	return resolvedJumpTable{
		jmpAddr:       decoded[jmpIdx].address,
		captureAddr:   captureAddr,
		indexReg:      mem.Index,
		indexBits:     idxBits,
		targets:       targets,
		defaultTarget: defTarget,
	}, true
}

func matchPICJumpTable(decoded []instruction, jmpIdx int, jmpCanon string, profile Profile, readMem func(uint64, int) ([]byte, bool), relocs []core.Relocation, lookupRelocs func(uint64) []core.Relocation, isCodeTarget func(uint64) bool) (resolvedJumpTable, bool) {
	if profile.Mode != 64 && profile.Mode != 32 {
		return resolvedJumpTable{}, false
	}
	// Step 1: find `add dst, src` or fused 32-bit PIC `add dst, [base + idx*4 (+ disp)]` writing jmpCanon.
	addIdx := -1
	loadIdx := -1
	var loadDst x86asm.Reg
	var regA, regB string
	var baseCanon string
	var relRegCanon string
	var indexReg x86asm.Reg
	var captureAddr uint64
	var loadScale int
	var loadDisp int64
	start := jmpIdx - 1
	limit := jmpIdx - 8
	if limit < 0 {
		limit = 0
	}
	for i := start; i >= limit; i-- {
		ins := decoded[i]
		if ins.inst.Op == x86asm.ADD {
			a := args(ins)
			if len(a) == 2 {
				r0, ok0 := a[0].(x86asm.Reg)
				if ok0 && canonicalX86Reg(r0) == jmpCanon {
					if r1, ok1 := a[1].(x86asm.Reg); ok1 {
						addIdx = i
						regA = canonicalX86Reg(r0)
						regB = canonicalX86Reg(r1)
						break
					}
					if mem, okM := a[1].(x86asm.Mem); okM && mem.Base != 0 && mem.Index != 0 && mem.Scale == 4 {
						baseC := canonicalX86Reg(mem.Base)
						if baseC != "" {
							addIdx = i
							loadIdx = i
							baseCanon = baseC
							relRegCanon = baseC
							indexReg = mem.Index
							loadScale = int(mem.Scale)
							loadDisp = mem.Disp
							break
						}
					}
				}
			}
		}
		if isControlBoundary(ins.inst.Op) {
			break
		}
	}
	if addIdx < 0 {
		return resolvedJumpTable{}, false
	}

	// Step 2: if ADD was reg-reg, find `movsxd`/`mov` loading 32-bit offset `[base + idx*4 (+ disp)]`
	// or GCC -O0 pre-scaled `[idxReg + baseReg*1]` where one operand came from `lea [orig*4]`/`shl 2`.
	if loadIdx < 0 {
		limit = addIdx - 8
		if limit < 0 {
			limit = 0
		}
		for i := addIdx - 1; i >= limit; i-- {
			ins := decoded[i]
			if ins.inst.Op == x86asm.MOVSXD || ins.inst.Op == x86asm.MOV {
				a := args(ins)
				if len(a) == 2 {
					dst, okD := a[0].(x86asm.Reg)
					mem, okM := a[1].(x86asm.Mem)
					if okD && okM && mem.Base != 0 && mem.Index != 0 && mem.Scale == 4 {
						dstC := canonicalX86Reg(dst)
						baseC := canonicalX86Reg(mem.Base)
						if (dstC == regA && baseC == regB) || (dstC == regB && baseC == regA) {
							loadIdx = i
							loadDst = dst
							baseCanon = baseC
							relRegCanon = baseC
							indexReg = mem.Index
							loadScale = int(mem.Scale)
							loadDisp = mem.Disp
							break
						}
					}
					// GCC -O0 pre-scaled form:
					//   lea rdx, [rax*4]; lea rax, [rip+tab]; mov eax, [rdx+rax*1]; cdqe; lea rdx, [rip+base]; add rax, rdx; jmp rax
					if okD && okM && profile.Mode == 64 && mem.Base != 0 && mem.Index != 0 && mem.Scale == 1 {
						dstC := canonicalX86Reg(dst)
						if dstC == regA || dstC == regB {
							otherReg := regB
							if dstC == regB {
								otherReg = regA
							}
							mBaseC := canonicalX86Reg(mem.Base)
							mIdxC := canonicalX86Reg(mem.Index)
							if scaledReg, tblBase, origIdx, capAddr, okPre := findPreScaled4(decoded, i, mBaseC, mIdxC); okPre {
								_ = scaledReg
								loadIdx = i
								loadDst = dst
								baseCanon = tblBase
								relRegCanon = otherReg
								indexReg = origIdx
								captureAddr = capAddr
								loadScale = 4
								loadDisp = mem.Disp
								break
							}
						}
					}
				}
			}
			if isControlBoundary(ins.inst.Op) {
				break
			}
		}
	}
	if loadIdx < 0 || loadScale != 4 {
		return resolvedJumpTable{}, false
	}

	// Step 3: find table base via `lea base, [rip + disp]`, absolute `lea`/`mov`,
	// or 32-bit PIC `call +5; pop base; add base, imm` / `call get_pc_thunk; add base, imm`
	// (including -O0 stack-spilled GOT base).
	findBase := func(startIdx int, targetCanon string, allowSpill bool) (uint64, int) {
		lim := startIdx - 128
		if lim < 0 {
			lim = 0
		}
		var addDelta int64
		var spillBase x86asm.Reg
		var spillDisp int64
		for i := startIdx - 1; i >= lim; i-- {
			ins := decoded[i]
			if spillBase != 0 {
				if ins.inst.Op == x86asm.MOV {
					a := args(ins)
					if len(a) == 2 {
						if dmem, okM := a[0].(x86asm.Mem); okM && dmem.Base == spillBase && dmem.Index == 0 && dmem.Disp == spillDisp {
							if sreg, okR := a[1].(x86asm.Reg); okR {
								targetCanon = canonicalX86Reg(sreg)
								spillBase = 0
								continue
							}
						}
					}
				}
				continue
			}
			if ins.inst.Op == x86asm.LEA {
				a := args(ins)
				if len(a) == 2 {
					dst, okD := a[0].(x86asm.Reg)
					mem, okM := a[1].(x86asm.Mem)
					if okD && okM && canonicalX86Reg(dst) == targetCanon {
						if mem.Base == x86asm.RIP && mem.Index == 0 {
							return uint64(int64(leaRIPTarget(ins, mem, relocs)) + addDelta), i
						}
						if mem.Base == 0 && mem.Index == 0 && mem.Disp > 0 {
							return uint64(mem.Disp + addDelta), i
						}
					}
				}
			}
			if allowSpill && profile.Mode == 32 && ins.inst.Op == x86asm.MOV {
				a := args(ins)
				if len(a) == 2 {
					dst, okD := a[0].(x86asm.Reg)
					smem, okM := a[1].(x86asm.Mem)
					if okD && okM && canonicalX86Reg(dst) == targetCanon && smem.Index == 0 &&
						(smem.Base == x86asm.EBP || smem.Base == x86asm.ESP) {
						spillBase = smem.Base
						spillDisp = smem.Disp
						continue
					}
				}
			}
			if profile.Mode == 32 && ins.inst.Op == x86asm.ADD {
				a := args(ins)
				if len(a) == 2 {
					if dst, okD := a[0].(x86asm.Reg); okD && canonicalX86Reg(dst) == targetCanon {
						if imm, okI := a[1].(x86asm.Imm); okI {
							addDelta += int64(imm)
							continue
						}
					}
				}
			}
			if profile.Mode == 32 && ins.inst.Op == x86asm.POP {
				a := args(ins)
				if len(a) == 1 {
					if dst, okD := a[0].(x86asm.Reg); okD && canonicalX86Reg(dst) == targetCanon && i > 0 {
						prev := decoded[i-1]
						if prev.inst.Op == x86asm.CALL {
							if tgt, ok := directTarget(prev); ok && tgt == ins.address {
								return uint64(int64(ins.address) + addDelta), i
							}
						}
					}
				}
			}
			if profile.Mode == 32 && ins.inst.Op == x86asm.CALL {
				if tgt, ok := directTarget(ins); ok {
					if thunkReg := getPCThunkTargetReg(tgt, readMem); thunkReg == targetCanon {
						nextPC := ins.address + uint64(ins.size)
						return uint64(int64(nextPC) + addDelta), i
					}
				}
			}
			if insClobbersReg(ins, targetCanon) {
				break
			}
		}
		return 0, -1
	}

	tableBase, leaIdx := findBase(loadIdx, baseCanon, true)
	if leaIdx < 0 || tableBase == 0 {
		return resolvedJumpTable{}, false
	}
	relBase := tableBase
	if relRegCanon != "" && relRegCanon != baseCanon {
		if rb, rbIdx := findBase(addIdx, relRegCanon, false); rbIdx >= 0 && rb != 0 {
			relBase = rb
		}
	}
	if profile.Mode == 32 {
		tableBase = uint64(uint32(tableBase))
		relBase = uint64(uint32(relBase))
	}
	tableAddr := uint64(int64(tableBase) + loadDisp)
	if profile.Mode == 32 {
		tableAddr = uint64(uint32(tableAddr))
	}

	bound, defTarget := findSwitchBound(decoded, loadIdx, isCodeTarget)
	targets := readRelative32TargetsReloc(tableAddr, relBase, bound, relocs, lookupRelocs, readMem, isCodeTarget)
	if len(targets) < 2 {
		return resolvedJumpTable{}, false
	}
	if captureAddr == 0 {
		captureAddr = decoded[loadIdx].address
	}
	var loadAddr uint64
	if loadIdx != addIdx {
		loadAddr = decoded[loadIdx].address
	}

	return resolvedJumpTable{
		jmpAddr:       decoded[jmpIdx].address,
		captureAddr:   captureAddr,
		loadAddr:      loadAddr,
		loadDst:       loadDst,
		indexReg:      indexReg,
		indexBits:     regBitWidth(profile, indexReg),
		targets:       targets,
		defaultTarget: defTarget,
	}, true
}

func findPreScaled4(decoded []instruction, loadIdx int, mBaseC, mIdxC string) (scaledReg string, tblBase string, origIdx x86asm.Reg, capAddr uint64, ok bool) {
	lim := loadIdx - 8
	if lim < 0 {
		lim = 0
	}
	for i := loadIdx - 1; i >= lim; i-- {
		ins := decoded[i]
		if isControlBoundary(ins.inst.Op) {
			break
		}
		a := args(ins)
		if len(a) != 2 {
			continue
		}
		dst, okD := a[0].(x86asm.Reg)
		if !okD {
			continue
		}
		dstC := canonicalX86Reg(dst)
		if dstC != mBaseC && dstC != mIdxC {
			continue
		}
		other := mIdxC
		if dstC == mIdxC {
			other = mBaseC
		}
		if ins.inst.Op == x86asm.LEA {
			if mem, okM := a[1].(x86asm.Mem); okM && mem.Base == 0 && mem.Disp == 0 && mem.Index != 0 && mem.Scale == 4 {
				return dstC, other, mem.Index, ins.address, true
			}
		}
		if ins.inst.Op == x86asm.SHL {
			if imm, okI := a[1].(x86asm.Imm); okI && imm == 2 {
				return dstC, other, dst, ins.address, true
			}
		}
	}
	return "", "", 0, 0, false
}

func matchIndirectLoadJumpTable(decoded []instruction, jmpIdx int, jmpCanon string, profile Profile, readMem func(uint64, int) ([]byte, bool), relocs []core.Relocation, lookupRelocs func(uint64) []core.Relocation, isCodeTarget func(uint64) bool) (resolvedJumpTable, bool) {
	limit := jmpIdx - 6
	if limit < 0 {
		limit = 0
	}
	for i := jmpIdx - 1; i >= limit; i-- {
		ins := decoded[i]
		if isControlBoundary(ins.inst.Op) {
			break
		}
		if ins.inst.Op != x86asm.MOV {
			continue
		}
		a := args(ins)
		if len(a) != 2 {
			continue
		}
		dst, okD := a[0].(x86asm.Reg)
		mem, okM := a[1].(x86asm.Mem)
		if !okD || !okM || canonicalX86Reg(dst) != jmpCanon {
			continue
		}
		if mem.Index == 0 {
			continue
		}
		if mem.Base == 0 && mem.Disp > 0 {
			elemSize := int(mem.Scale)
			if (profile.Mode == 32 && elemSize == 4) || (profile.Mode == 64 && elemSize == 8) {
				bound, defTarget := findSwitchBound(decoded, i, isCodeTarget)
				targets := readAbsoluteTargetsReloc(uint64(mem.Disp), elemSize, bound, relocs, lookupRelocs, readMem, isCodeTarget)
				if len(targets) >= 2 {
					return resolvedJumpTable{
						jmpAddr:       decoded[jmpIdx].address,
						captureAddr:   ins.address,
						loadAddr:      ins.address,
						loadDst:       dst,
						indexReg:      mem.Index,
						indexBits:     regBitWidth(profile, mem.Index),
						targets:       targets,
						defaultTarget: defTarget,
					}, true
				}
			}
		}
		if mem.Base != 0 && int(mem.Scale) == int(profile.Bits/8) {
			baseCanon := canonicalX86Reg(mem.Base)
			// Look for hoisted or nearby `lea base, [rip + disp]`.
			for j := i - 1; j >= 0 && j >= i-512; j-- {
				leaIns := decoded[j]
				if leaIns.inst.Op == x86asm.LEA {
					la := args(leaIns)
					if len(la) == 2 {
						ldst, ok1 := la[0].(x86asm.Reg)
						lmem, ok2 := la[1].(x86asm.Mem)
						if ok1 && ok2 && canonicalX86Reg(ldst) == baseCanon && lmem.Index == 0 && (lmem.Base == x86asm.RIP || (lmem.Base == 0 && lmem.Disp > 0)) {
							var tableAddr uint64
							if lmem.Base == x86asm.RIP {
								tableAddr = uint64(int64(leaRIPTarget(leaIns, lmem, relocs)) + int64(int32(mem.Disp)))
							} else {
								tableAddr = uint64(lmem.Disp + mem.Disp)
							}
							bound, defTarget := findSwitchBound(decoded, i, isCodeTarget)
							targets := readAbsoluteTargetsReloc(tableAddr, int(mem.Scale), bound, relocs, lookupRelocs, readMem, isCodeTarget)
							if len(targets) >= 2 {
								return resolvedJumpTable{
									jmpAddr:       decoded[jmpIdx].address,
									captureAddr:   ins.address,
									loadAddr:      ins.address,
									loadDst:       dst,
									indexReg:      mem.Index,
									indexBits:     regBitWidth(profile, mem.Index),
									targets:       targets,
									defaultTarget: defTarget,
								}, true
							}
							break
						}
					}
				}
				if insClobbersReg(leaIns, baseCanon) {
					break
				}
			}
		}
	}
	return resolvedJumpTable{}, false
}

// findSwitchBound looks backwards before fromIdx for a range guard such as
// `cmp reg, N; ja default` or `sub reg, N; jnbe default`.
func findSwitchBound(decoded []instruction, fromIdx int, isCodeTarget func(uint64) bool) (int, uint64) {
	limit := fromIdx - maxJumpTableWindow
	if limit < 0 {
		limit = 0
	}
	for i := fromIdx - 1; i >= limit; i-- {
		ins := decoded[i]
		op := ins.inst.Op
		isAbove := op == x86asm.JA || op == x86asm.JG || op == x86asm.JBE
		isAboveEq := op == x86asm.JAE || op == x86asm.JGE || op == x86asm.JB
		if !isAbove && !isAboveEq {
			continue
		}
		defTarget, ok := directTarget(ins)
		if !ok || !isCodeTarget(defTarget) {
			defTarget = 0
		}
		// Check the preceding 1..4 instructions for `cmp _, imm`/`sub _, imm`
		// or `mov reg, imm; cmp _, reg`.
		for k := i - 1; k >= 0 && k >= i-4; k-- {
			prev := decoded[k]
			if prev.inst.Op != x86asm.CMP && prev.inst.Op != x86asm.SUB {
				continue
			}
			a := args(prev)
			if len(a) != 2 {
				continue
			}
			var immVal int64
			var haveImm bool
			if imm, ok := a[1].(x86asm.Imm); ok {
				immVal, haveImm = int64(imm), true
			} else if reg, ok := a[1].(x86asm.Reg); ok {
				canon := canonicalX86Reg(reg)
				for m := k - 1; m >= 0 && m >= k-6; m-- {
					if decoded[m].inst.Op == x86asm.MOV {
						ma := args(decoded[m])
						if len(ma) == 2 {
							if md, okD := ma[0].(x86asm.Reg); okD && canonicalX86Reg(md) == canon {
								if mi, okI := ma[1].(x86asm.Imm); okI {
									immVal, haveImm = int64(mi), true
								}
								break
							}
						}
					}
				}
			}
			if !haveImm || immVal < 1 || immVal >= maxJumpTableBound {
				continue
			}
			count := int(immVal)
			if isAbove {
				count++
			}
			if count >= 2 && count <= maxJumpTableBound {
				return count, defTarget
			}
		}
	}
	return 0, 0
}

func readRelative32Targets(tableAddr uint64, bound int, readMem func(uint64, int) ([]byte, bool), isCodeTarget func(uint64) bool) []uint64 {
	return readRelative32TargetsWithBase(tableAddr, tableAddr, bound, readMem, isCodeTarget)
}

func readRelative32TargetsWithBase(tableAddr, relBase uint64, bound int, readMem func(uint64, int) ([]byte, bool), isCodeTarget func(uint64) bool) []uint64 {
	return readRelative32TargetsReloc(tableAddr, relBase, bound, nil, nil, readMem, isCodeTarget)
}

func readRelative32TargetsReloc(tableAddr, relBase uint64, bound int, relocs []core.Relocation, lookupRelocs func(uint64) []core.Relocation, readMem func(uint64, int) ([]byte, bool), isCodeTarget func(uint64) bool) []uint64 {
	limit := bound
	if limit <= 0 || limit > maxJumpTableBound {
		limit = maxJumpTableScan
	}
	readEntryTarget := func(idx int) (uint64, bool) {
		addr := tableAddr + uint64(idx*4)
		if rel, ok := relocAtAddr(relocs, lookupRelocs, addr); ok && rel.Value != 0 {
			tgt := rel.Value
			if rel.Type == "R_X86_64_PC32" || rel.Type == "R_X86_64_PC64" || rel.Type == "R_386_PC32" {
				tgt = uint64(int64(rel.Value) - int64(addr-relBase))
			}
			return tgt, true
		}
		entry, ok := readMem(addr, 4)
		if !ok {
			return 0, false
		}
		rel := int32(binary.LittleEndian.Uint32(entry))
		return uint64(int64(relBase) + int64(rel)), true
	}
	if len(relocs) == 0 && lookupRelocs == nil {
		raw, ok := readMem(tableAddr, limit*4)
		if ok {
			targets := make([]uint64, 0, limit)
			for idx := 0; idx < limit; idx++ {
				rel := int32(binary.LittleEndian.Uint32(raw[idx*4 : idx*4+4]))
				target := uint64(int64(relBase) + int64(rel))
				if !isCodeTarget(target) {
					if bound > 0 {
						return nil
					}
					break
				}
				targets = append(targets, target)
			}
			return targets
		}
	}
	var targets []uint64
	for idx := 0; idx < limit; idx++ {
		target, ok := readEntryTarget(idx)
		if !ok {
			break
		}
		if !isCodeTarget(target) {
			if bound > 0 {
				return nil
			}
			break
		}
		targets = append(targets, target)
	}
	if bound > 0 && len(targets) != bound {
		return nil
	}
	return targets
}

func readAbsoluteTargets(tableAddr uint64, elemSize int, bound int, readMem func(uint64, int) ([]byte, bool), isCodeTarget func(uint64) bool) []uint64 {
	return readAbsoluteTargetsReloc(tableAddr, elemSize, bound, nil, nil, readMem, isCodeTarget)
}

func readAbsoluteTargetsReloc(tableAddr uint64, elemSize int, bound int, relocs []core.Relocation, lookupRelocs func(uint64) []core.Relocation, readMem func(uint64, int) ([]byte, bool), isCodeTarget func(uint64) bool) []uint64 {
	if elemSize != 4 && elemSize != 8 {
		return nil
	}
	limit := bound
	if limit <= 0 || limit > maxJumpTableBound {
		limit = maxJumpTableScan
	}
	targets := make([]uint64, 0, limit)
	for idx := 0; idx < limit; idx++ {
		addr := tableAddr + uint64(idx*elemSize)
		var target uint64
		if rel, ok := relocAtAddr(relocs, lookupRelocs, addr); ok && rel.Value != 0 {
			target = rel.Value
		} else {
			entry, ok := readMem(addr, elemSize)
			if !ok {
				if bound > 0 {
					return nil
				}
				break
			}
			if elemSize == 4 {
				target = uint64(binary.LittleEndian.Uint32(entry))
			} else {
				target = binary.LittleEndian.Uint64(entry)
			}
		}
		if !isCodeTarget(target) {
			if bound > 0 {
				return nil
			}
			break
		}
		targets = append(targets, target)
	}
	return targets
}

func isControlBoundary(op x86asm.Op) bool {
	return op == x86asm.JMP || op == x86asm.RET || op == x86asm.CALL || isConditionalJump(op)
}

func canonicalX86Reg(reg x86asm.Reg) string {
	switch reg {
	case x86asm.AL, x86asm.AH, x86asm.AX, x86asm.EAX, x86asm.RAX:
		return "rax"
	case x86asm.CL, x86asm.CH, x86asm.CX, x86asm.ECX, x86asm.RCX:
		return "rcx"
	case x86asm.DL, x86asm.DH, x86asm.DX, x86asm.EDX, x86asm.RDX:
		return "rdx"
	case x86asm.BL, x86asm.BH, x86asm.BX, x86asm.EBX, x86asm.RBX:
		return "rbx"
	case x86asm.SPB, x86asm.SP, x86asm.ESP, x86asm.RSP:
		return "rsp"
	case x86asm.BPB, x86asm.BP, x86asm.EBP, x86asm.RBP:
		return "rbp"
	case x86asm.SIB, x86asm.SI, x86asm.ESI, x86asm.RSI:
		return "rsi"
	case x86asm.DIB, x86asm.DI, x86asm.EDI, x86asm.RDI:
		return "rdi"
	case x86asm.R8B, x86asm.R8W, x86asm.R8L, x86asm.R8:
		return "r8"
	case x86asm.R9B, x86asm.R9W, x86asm.R9L, x86asm.R9:
		return "r9"
	case x86asm.R10B, x86asm.R10W, x86asm.R10L, x86asm.R10:
		return "r10"
	case x86asm.R11B, x86asm.R11W, x86asm.R11L, x86asm.R11:
		return "r11"
	case x86asm.R12B, x86asm.R12W, x86asm.R12L, x86asm.R12:
		return "r12"
	case x86asm.R13B, x86asm.R13W, x86asm.R13L, x86asm.R13:
		return "r13"
	case x86asm.R14B, x86asm.R14W, x86asm.R14L, x86asm.R14:
		return "r14"
	case x86asm.R15B, x86asm.R15W, x86asm.R15L, x86asm.R15:
		return "r15"
	}
	return ""
}

func regBitWidth(profile Profile, reg x86asm.Reg) uint16 {
	if _, bits, ok := profile.register(reg); ok {
		return bits
	}
	return profile.Bits
}

// emitJumpTableDispatch emits a chain of LowIR equality branches dispatching
// keyVal to each resolved jump-table target block. To keep sparse tables
// compact (such as whitespace classifiers with 30+ identical entries), the most
// frequent target is used as the final else fallback.
func (l *lifter) emitJumpTableDispatch(ins instruction, jt resolvedJumpTable) bool {
	if len(jt.targets) < 2 {
		return false
	}
	// Resolve every target to a valid BlockID.
	targetBlocks := make([]core.BlockID, len(jt.targets))
	freq := make(map[core.BlockID]int, len(jt.targets))
	for i, addr := range jt.targets {
		bid, ok := l.blockIDs[addr]
		if !ok {
			return false
		}
		targetBlocks[i] = bid
		freq[bid]++
	}
	// Pick the most frequent target as the fallback (tie-break: highest index).
	var fallback core.BlockID
	bestCount := -1
	for i, bid := range targetBlocks {
		if freq[bid] > bestCount || (freq[bid] == bestCount && i == len(targetBlocks)-1) {
			bestCount = freq[bid]
			fallback = bid
		}
	}
	type caseArm struct {
		index  uint64
		target core.BlockID
	}
	arms := make([]caseArm, 0, len(targetBlocks))
	for i, bid := range targetBlocks {
		if bid != fallback {
			arms = append(arms, caseArm{index: uint64(i), target: bid})
		}
	}
	sort.Slice(arms, func(i, j int) bool { return arms[i].index < arms[j].index })
	if len(arms) == 0 {
		l.emit(core.OpJump, nil, nil, []core.BlockID{fallback}, core.EffectNone, ins.address)
		return true
	}

	keyVal := l.capturedKeys[ins.address]
	keyBits := jt.indexBits
	if keyBits == 0 {
		keyBits = l.profile.Bits
	}
	if keyVal == 0 {
		name, bits, ok := l.profile.register(jt.indexReg)
		if !ok {
			return false
		}
		keyBits = bits
		keyVal = l.readRegister(ins.address, name, bits)
	}

	// For large switch tables (>32 arms, e.g. 15,000-state flattened dispatchers),
	// emit a single LowIR OpSwitch instruction instead of 2N synthetic BST blocks
	// so LowIR, SSA, and C rendering stay O(N) in block count and emit a native C switch.
	if len(arms) > 32 {
		operands := make([]core.Operand, 1+len(arms))
		operands[0] = l.value(keyVal)
		targets := make([]core.BlockID, 1+len(arms))
		targets[0] = fallback
		caseType := core.ValueType{Kind: core.TypeInteger, Bits: keyBits}
		for i, arm := range arms {
			operands[1+i] = core.Operand{
				Kind:    core.OperandConstant,
				Type:    caseType,
				Literal: literal(arm.index, keyBits),
			}
			targets[1+i] = arm.target
		}
		l.emit(core.OpSwitch, operands, nil, targets, core.EffectNone, ins.address)
		return true
	}

	// Emit arm[0] in the current block; emit arm[1..] and the fallback in extra
	// dispatch blocks appended right after this block.
	for i, arm := range arms {
		caseConst := l.constant(ins.address, arm.index, keyBits)
		cmpVal := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand("flags.cmp"),
			l.value(keyVal),
			l.value(caseConst),
		}, l.profile.Bits, core.EffectNone)
		condVal := l.operation(ins, core.OpIntrinsic, []core.Operand{
			symbolOperand("cond.e"),
			l.value(cmpVal),
		}, 1, core.EffectNone)

		if i == len(arms)-1 {
			l.emit(core.OpBranch, []core.Operand{l.value(condVal)}, nil, []core.BlockID{arm.target, fallback}, core.EffectNone, ins.address)
			break
		}
		nextID := l.nextBlockID
		l.nextBlockID++
		l.emit(core.OpBranch, []core.Operand{l.value(condVal)}, nil, []core.BlockID{arm.target, nextID}, core.EffectNone, ins.address)
		// Flush previous extra block if we are already inside one.
		if i > 0 {
			l.extraBlocks[len(l.extraBlocks)-1].Instructions = l.instructions
		} else {
			l.pendingMain = l.instructions
		}
		l.instructions = make([]core.Instruction, 0, 4)
		l.extraBlocks = append(l.extraBlocks, core.Block{
			ID:      nextID,
			Address: ins.address,
		})
	}
	if len(l.extraBlocks) > 0 && l.pendingMain != nil {
		l.extraBlocks[len(l.extraBlocks)-1].Instructions = l.instructions
		l.instructions = l.pendingMain
		l.pendingMain = nil
	}
	return true
}

// insClobbersReg reports whether ins overwrites canonical register canon (or is
// a CALL when canon is caller-saved). Used while scanning backwards for a
// hoisted jump-table base `lea base, [rip+disp]` across loop/case boundaries.
func insClobbersReg(ins instruction, canon string) bool {
	if canon == "" {
		return false
	}
	op := ins.inst.Op
	switch op {
	case x86asm.CALL:
		switch canon {
		case "rbx", "rbp", "r12", "r13", "r14", "r15", "rsi", "rdi":
			return false
		default:
			return true
		}
	case x86asm.CMP, x86asm.TEST, x86asm.PUSH, x86asm.JMP, x86asm.RET,
		x86asm.JA, x86asm.JAE, x86asm.JB, x86asm.JBE, x86asm.JE, x86asm.JNE,
		x86asm.JG, x86asm.JGE, x86asm.JL, x86asm.JLE, x86asm.JS, x86asm.JNS,
		x86asm.JO, x86asm.JNO, x86asm.JP, x86asm.JNP, x86asm.NOP:
		return false
	}
	a := args(ins)
	if len(a) == 0 {
		return false
	}
	if dst, ok := a[0].(x86asm.Reg); ok && canonicalX86Reg(dst) == canon {
		return true
	}
	return false
}

func resolveConstRegJump(ins instruction, recent []instruction, relocs []core.Relocation, start, end uint64, canDecodeAt func(uint64) bool) (uint64, bool) {
	if ins.inst.Op != x86asm.JMP {
		return 0, false
	}
	ja := args(ins)
	if len(ja) != 1 {
		return 0, false
	}
	jmpReg, ok := ja[0].(x86asm.Reg)
	if !ok {
		return 0, false
	}
	canon := canonicalX86Reg(jmpReg)
	if canon == "" {
		return 0, false
	}
	for i := len(recent) - 1; i >= 0; i-- {
		prev := recent[i]
		if prev.inst.Op == x86asm.LEA {
			a := args(prev)
			if len(a) == 2 {
				dst, okD := a[0].(x86asm.Reg)
				mem, okM := a[1].(x86asm.Mem)
				if okD && okM && canonicalX86Reg(dst) == canon && mem.Index == 0 {
					var target uint64
					if mem.Base == x86asm.RIP {
						target = leaRIPTarget(prev, mem, relocs)
					} else if mem.Base == 0 && mem.Disp > 0 {
						target = uint64(mem.Disp)
					}
					if target >= start && target < end && (canDecodeAt == nil || canDecodeAt(target)) {
						return target, true
					}
					return 0, false
				}
			}
		}
		if prev.inst.Op == x86asm.MOV {
			a := args(prev)
			if len(a) == 2 {
				dst, okD := a[0].(x86asm.Reg)
				imm, okI := a[1].(x86asm.Imm)
				if okD && okI && canonicalX86Reg(dst) == canon {
					target := uint64(imm)
					if target >= start && target < end && (canDecodeAt == nil || canDecodeAt(target)) {
						return target, true
					}
					return 0, false
				}
			}
		}
		if insClobbersReg(prev, canon) {
			return 0, false
		}
	}
	return 0, false
}

// isX86RegLiveAtTargets conservatively reports whether canon may be read before
// being overwritten along any path starting at targets or defaultTarget.
func isX86RegLiveAtTargets(blocks []block, reg x86asm.Reg, targets []uint64, defaultTarget uint64) bool {
	canon := canonicalX86Reg(reg)
	if canon == "" {
		return true
	}
	byStart := make(map[uint64]block, len(blocks))
	for _, b := range blocks {
		byStart[b.start] = b
	}
	seen := make(map[uint64]bool, len(targets)+4)
	var work []uint64
	push := func(addr uint64) {
		if addr != 0 && !seen[addr] {
			seen[addr] = true
			work = append(work, addr)
		}
	}
	for _, t := range targets {
		push(t)
	}
	push(defaultTarget)
	for len(work) > 0 {
		addr := work[0]
		work = work[1:]
		b, ok := byStart[addr]
		if !ok {
			continue
		}
		killed := false
		for _, ins := range b.instructions {
			if ins.inst.Op == x86asm.RET && canon == "rax" {
				return true
			}
			a := args(ins)
			// Check reads before checking overwrite (except pure MOV dst, src where dst is overwritten).
			for idx, arg := range a {
				if idx == 0 && (ins.inst.Op == x86asm.MOV || ins.inst.Op == x86asm.MOVSX || ins.inst.Op == x86asm.MOVZX || ins.inst.Op == x86asm.MOVSXD || ins.inst.Op == x86asm.LEA) {
					if _, isReg := arg.(x86asm.Reg); isReg {
						continue
					}
				}
				switch v := arg.(type) {
				case x86asm.Reg:
					if canonicalX86Reg(v) == canon {
						return true
					}
				case x86asm.Mem:
					if (v.Base != 0 && canonicalX86Reg(v.Base) == canon) || (v.Index != 0 && canonicalX86Reg(v.Index) == canon) {
						return true
					}
				}
			}
			if insClobbersReg(ins, canon) {
				killed = true
				break
			}
		}
		if !killed && len(b.instructions) > 0 {
			last := b.instructions[len(b.instructions)-1]
			if isConditionalJump(last.inst.Op) {
				if t, ok := directTarget(last); ok {
					push(t)
				}
				push(last.address + uint64(last.size))
			} else if last.inst.Op == x86asm.JMP {
				if t, ok := directTarget(last); ok {
					push(t)
				}
			} else if !isTerminator(last) {
				push(last.address + uint64(last.size))
			}
		}
	}
	return false
}

// getPCThunkTargetReg recognizes standard 32-bit x86 PIC get-PC thunks
// (`mov reg32, [esp]; ret`, encoded as 8b (04|reg<<3) 24 c3) and returns the
// canonical register name that receives the return PC.
func getPCThunkTargetReg(addr uint64, readMem func(uint64, int) ([]byte, bool)) string {
	if readMem == nil || addr == 0 {
		return ""
	}
	raw, ok := readMem(addr, 4)
	if !ok || len(raw) < 4 {
		return ""
	}
	if raw[0] != 0x8b || raw[2] != 0x24 || raw[3] != 0xc3 || (raw[1]&0xc7) != 0x04 {
		return ""
	}
	switch (raw[1] >> 3) & 7 {
	case 0:
		return "rax"
	case 1:
		return "rcx"
	case 2:
		return "rdx"
	case 3:
		return "rbx"
	case 5:
		return "rbp"
	case 6:
		return "rsi"
	case 7:
		return "rdi"
	default:
		return ""
	}
}
