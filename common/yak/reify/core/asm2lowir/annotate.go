package asm2lowir

import (
	"encoding/binary"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// annotateSymbols names LowIR functions and call targets from the image symbol
// table. A call through a GOT slot is resolved by tracing the loaded constant
// address to its relocation symbol.
func annotateSymbols(a *core.Artifact, ir *core.LowIR) {
	if a == nil || a.Image == nil || ir == nil {
		return
	}
	hasSymbols := len(a.Image.Symbols) > 0
	hasRelocs := len(a.Image.Relocations) > 0
	hasIAT := len(a.Image.IATSlots) > 0
	hasOPD := a.Hints != nil && len(a.Hints.OpdDescriptors) > 0
	if !hasSymbols && !hasRelocs && !hasIAT && !hasOPD {
		return
	}
	var pltGOT *core.Section
	if hasSymbols && hasRelocs && a.Reader != nil && a.Format == core.FormatELF &&
		a.Target.Architecture == core.ArchAMD64 && a.Target.Bits == 64 {
		for i := range a.Image.Sections {
			section := &a.Image.Sections[i]
			if section.Name == ".plt.got" && section.Alloc {
				pltGOT = section
				break
			}
		}
	}
	var definitions map[core.ValueID]*core.Instruction
	for functionIndex := range ir.Functions {
		function := &ir.Functions[functionIndex]
		if function.Name == "" && hasSymbols {
			if symbol, ok := a.Image.SymbolAt(function.Address); ok && symbol.Kind == sym.SymbolFunction {
				function.Name = symbol.Name
			}
		}
		defsLoaded := false
		for blockIndex := range function.Blocks {
			block := &function.Blocks[blockIndex]
			for instructionIndex := range block.Instructions {
				instruction := &block.Instructions[instructionIndex]
				isCall := instruction.Kind == core.OpCall
				isExternalTailJump := instruction.Kind == core.OpJump && len(instruction.Targets) == 0
				if (!isCall && !isExternalTailJump) || len(instruction.Operands) == 0 {
					continue
				}
				if isCall && hasRelocs {
					if name := relocationCallName(a, instruction.Address); name != "" {
						instruction.Operands[0] = core.Operand{Kind: core.OperandSymbol, Name: name}
						continue
					}
				}
				if !hasSymbols && !hasIAT && !hasOPD {
					continue
				}
				callee := instruction.Operands[0]
				switch callee.Kind {
				case core.OperandConstant:
					targetAddr := literalValue(callee.Literal)
					if isExternalTailJump && function.Size > 0 && targetAddr >= function.Address && targetAddr < function.Address+function.Size {
						continue
					}
					if hasOPD {
						if code, ok := a.Hints.OpdDescriptors[targetAddr]; ok && code != 0 {
							targetAddr = code
							if isExternalTailJump && function.Size > 0 && targetAddr >= function.Address && targetAddr < function.Address+function.Size {
								continue
							}
							if hasSymbols || hasIAT {
								if name := functionSymbol(a, targetAddr); name != "" {
									instruction.Operands[0] = core.Operand{Kind: core.OperandSymbol, Name: name}
									continue
								}
							}
							bits := callee.Type.Bits
							if bits == 0 {
								bits = uint16(a.Target.Bits)
							}
							if bits == 0 {
								bits = 64
							}
							instruction.Operands[0] = core.Operand{
								Kind:    core.OperandConstant,
								Type:    callee.Type,
								Literal: core.EncodeLiteral(targetAddr, bits),
							}
							continue
						}
					}
					if !hasSymbols && !hasIAT {
						continue
					}
					name := functionSymbol(a, targetAddr)
					if name == "" && pltGOT != nil && callee.Type.Kind == core.TypePointer {
						name = knownGOTPrototype(a, pltGOT, targetAddr)
					}
					if name != "" {
						instruction.Operands[0] = core.Operand{Kind: core.OperandSymbol, Name: name}
					}
				case core.OperandValue:
					if !isCall && !(isExternalTailJump && a.Format == core.FormatPE) {
						continue
					}
					if !defsLoaded {
						definitions = populateValueDefinitions(definitions, function)
						defsLoaded = true
					}
					if name := callSymbolNameFromDefs(a, callee, definitions); name != "" {
						instruction.Operands[0] = core.Operand{Kind: core.OperandSymbol, Name: name}
					}
				}
			}
		}
	}
}

func populateValueDefinitions(definitions map[core.ValueID]*core.Instruction, function *core.Function) map[core.ValueID]*core.Instruction {
	if definitions == nil {
		definitions = make(map[core.ValueID]*core.Instruction, 64)
	} else {
		clear(definitions)
	}
	for blockIndex := range function.Blocks {
		block := &function.Blocks[blockIndex]
		for instIndex := range block.Instructions {
			instruction := &block.Instructions[instIndex]
			for _, result := range instruction.Results {
				definitions[result.ID] = instruction
			}
		}
	}
	return definitions
}

// relocationCallName returns the symbol a relocatable object's call relocation
// names. The relocation field lies at the instruction address on fixed-width
// targets, one byte into the instruction on x86 where it follows the opcode, and
// one instruction back on RISC-V, where a call is an auipc/jalr pair and the
// relocation sits on the auipc.
func relocationCallName(a *core.Artifact, address uint64) string {
	if a == nil || a.Image == nil {
		return ""
	}
	candidates := []uint64{address, address + 1}
	if a.Target.Architecture == core.ArchRISCV32 || a.Target.Architecture == core.ArchRISCV64 {
		candidates = append(candidates, address-4)
	}
	for _, candidate := range candidates {
		if relocation, ok := a.Image.RelocationAt(candidate); ok && relocation.Symbol != "" {
			return relocation.Symbol
		}
	}
	return ""
}

func callSymbolNameFromDefs(a *core.Artifact, operand core.Operand, definitions map[core.ValueID]*core.Instruction) string {
	switch operand.Kind {
	case core.OperandConstant:
		return functionSymbol(a, literalValue(operand.Literal))
	case core.OperandValue:
		id := operand.Value
		for depth := 0; depth < 8; depth++ {
			definition, ok := definitions[id]
			if !ok {
				return ""
			}
			switch definition.Kind {
			case core.OpCopy:
				if len(definition.Operands) == 0 {
					return ""
				}
				id = definition.Operands[0].Value
			case core.OpLoad:
				if len(definition.Operands) == 0 {
					return ""
				}
				address := definition.Operands[0]
				if address.Kind == core.OperandConstant {
					return functionSymbol(a, literalValue(address.Literal))
				}
				if address.Kind != core.OperandValue {
					return ""
				}
				if constant, ok := constantFromDefinitions(definitions, address.Value); ok {
					return functionSymbol(a, constant)
				}
				return ""
			default:
				return ""
			}
		}
	}
	return ""
}

func constantFromDefinitions(definitions map[core.ValueID]*core.Instruction, id core.ValueID) (uint64, bool) {
	for depth := 0; depth < 8; depth++ {
		definition, ok := definitions[id]
		if !ok {
			return 0, false
		}
		switch definition.Kind {
		case core.OpConstant:
			if len(definition.Operands) == 0 {
				return 0, false
			}
			return literalValue(definition.Operands[0].Literal), true
		case core.OpCopy:
			if len(definition.Operands) == 0 {
				return 0, false
			}
			id = definition.Operands[0].Value
		default:
			return 0, false
		}
	}
	return 0, false
}

func functionSymbol(a *core.Artifact, address uint64) string {
	// A PowerPC ELFv1 call reaches the function descriptor; the code address it
	// holds is what the symbol names.
	if a != nil && a.Hints != nil {
		if code, ok := a.Hints.OpdDescriptors[address]; ok {
			if name := symbolNameAt(a, code); name != "" {
				return name
			}
		}
	}
	// A local call on PowerPC ELFv2 targets the local entry point, which sits a
	// fixed distance past the symbol.
	if a != nil && a.Hints != nil && a.Hints.LocalEntryOffset > 0 && address > a.Hints.LocalEntryOffset {
		if name := symbolNameAt(a, address-a.Hints.LocalEntryOffset); name != "" {
			return name
		}
	}
	if name := symbolNameAt(a, address); name != "" {
		return name
	}
	if a != nil && a.Image != nil && len(a.Image.IATSlots) > 0 {
		if name := a.Image.IATSlots[address]; name != "" {
			return name
		}
		if name := iatThunkSymbol(a, address); name != "" {
			return name
		}
	}
	return ""
}

// iatThunkSymbol resolves stripped PE IAT jump thunks (`jmp qword ptr [rip+disp]`,
// `jmp dword ptr [abs32]`, or ARM64 `adrp x16; ldr x16, [x16, #off]; br x16`)
// directly to the imported API name recorded in Image.IATSlots.
func iatThunkSymbol(a *core.Artifact, address uint64) string {
	if a == nil || a.Image == nil || a.Reader == nil || len(a.Image.IATSlots) == 0 {
		return ""
	}
	section, ok := a.Image.SectionAt(address)
	if !ok || address < section.VirtualAddress {
		return ""
	}
	delta := address - section.VirtualAddress
	if delta >= section.FileSize {
		return ""
	}
	avail := section.FileSize - delta
	if avail > 16 {
		avail = 16
	}
	raw, err := a.Reader.Bytes(section.FileOffset+delta, avail)
	if err != nil || len(raw) < 6 {
		return ""
	}
	switch a.Target.Architecture {
	case core.ArchAMD64:
		// ff 25 <rel32> : jmp qword ptr [rip + rel32]
		if raw[0] == 0xff && raw[1] == 0x25 {
			disp := int32(binary.LittleEndian.Uint32(raw[2:6]))
			slot := uint64(int64(address+6) + int64(disp))
			if name := a.Image.IATSlots[slot]; name != "" {
				return name
			}
		}
		// 48 ff 25 <rel32> : REX.W jmp qword ptr [rip + rel32]
		if len(raw) >= 7 && raw[0] == 0x48 && raw[1] == 0xff && raw[2] == 0x25 {
			disp := int32(binary.LittleEndian.Uint32(raw[3:7]))
			slot := uint64(int64(address+7) + int64(disp))
			if name := a.Image.IATSlots[slot]; name != "" {
				return name
			}
		}
	case core.Arch386:
		// ff 25 <abs32> : jmp dword ptr [abs32]
		if raw[0] == 0xff && raw[1] == 0x25 {
			slot := uint64(binary.LittleEndian.Uint32(raw[2:6]))
			if name := a.Image.IATSlots[slot]; name != "" {
				return name
			}
		}
	case core.ArchARM64:
		// adrp x16/x17, #page; ldr x16/x17, [x16/x17, #imm12*8]; br x16/x17
		if len(raw) >= 12 {
			i0 := binary.LittleEndian.Uint32(raw[0:4])
			i1 := binary.LittleEndian.Uint32(raw[4:8])
			i2 := binary.LittleEndian.Uint32(raw[8:12])
			if (i0 & 0x9f000000) == 0x90000000 {
				rd := i0 & 0x1f
				if (i1&0xffc00000) == 0xf9400000 && ((i1>>5)&0x1f) == rd && (i1&0x1f) == rd &&
					i2 == (0xd61f0000|(rd<<5)) {
					immlo := (i0 >> 29) & 0x3
					immhi := (i0 >> 5) & 0x7ffff
					imm21 := int64((immhi << 2) | immlo)
					if (imm21 & (1 << 20)) != 0 {
						imm21 |= ^int64((1 << 21) - 1)
					}
					page := uint64(int64(address&^uint64(0xfff)) + imm21*4096)
					off := uint64(((i1 >> 10) & 0xfff) * 8)
					if name := a.Image.IATSlots[page+off]; name != "" {
						return name
					}
				}
			}
		}
	}
	return ""
}

// symbolNameAt returns the function name defined exactly at one address.
func symbolNameAt(a *core.Artifact, address uint64) string {
	if a == nil || a.Image == nil {
		return ""
	}
	// Several symbols share an address: a mapping symbol marks the start of a
	// run and the function name follows. Skip the marker and keep looking, so a
	// RISC-V call to puts is named puts and not sub_0x<address>.
	lookup := func(addr uint64) string {
		for _, symbol := range a.Image.SymbolsAt(addr) {
			if symbol.Name == "" || symbol.Kind == sym.SymbolObject {
				continue
			}
			// A mapping symbol marks where one encoding or data run starts: $a and $t
			// on ARM, $x and $d on RISC-V, sometimes with an ISA string appended.
			if strings.HasPrefix(symbol.Name, "$") {
				continue
			}
			return symbol.Name
		}
		return ""
	}
	if name := lookup(address); name != "" {
		return name
	}
	if a.Target.Architecture == core.ArchARM && address&1 == 0 {
		return lookup(address | 1)
	}
	return ""
}

func literalValue(literal []byte) uint64 {
	v, err := core.ReadLiteral(literal, 64)
	if err != nil {
		return 0
	}
	return v
}

// knownGOTPrototype resolves a direct call through an unnamed AMD64 .plt.got
// entry to a modeled libc function. Unlike .plt.sec these stubs have no
// relocation index. The RIP-relative jump names the relocated slot instead.
// Keep the original address when there is no signature to apply.
func knownGOTPrototype(a *core.Artifact, section *core.Section, address uint64) string {
	if address < section.VirtualAddress || (section.EntSize != 8 && section.EntSize != 16) {
		return ""
	}
	off := address - section.VirtualAddress
	if off >= section.FileSize || off%section.EntSize != 0 || section.EntSize > section.FileSize-off {
		return ""
	}
	r, err := a.ExecutableRegionAt(address, section.EntSize)
	if err != nil || r.Offset != section.FileOffset+off {
		return ""
	}
	b, err := a.Reader.Bytes(r.Offset, r.Size)
	if err != nil {
		return ""
	}
	// GNU ld emits a plain or BND-prefixed jmpq, optionally after ENDBR64.
	j := 0
	if string(b[:4]) == "\xf3\x0f\x1e\xfa" {
		j = 4
	}
	if b[j] == 0xf2 {
		j++
	}
	if j+6 > len(b) || b[j] != 0xff || b[j+1] != 0x25 {
		return ""
	}
	disp := int32(binary.LittleEndian.Uint32(b[j+2:]))
	slot := address + uint64(j+6) + uint64(disp)
	reloc, ok := a.Image.RelocationAt(slot)
	if !ok || reloc.Type != "R_X86_64_GLOB_DAT" || reloc.Symbol == "" {
		return ""
	}
	s, ok := a.Image.SymbolAt(slot)
	if !ok || s.Address != slot || !s.Imported || s.Source != sym.SourceRelocation ||
		s.Name != reloc.Symbol || s.Kind != sym.SymbolFunction || s.Library != "libc.so.6" {
		return ""
	}
	if _, known := sym.Lookup(s.Name); !known {
		return ""
	}
	return s.Name
}
