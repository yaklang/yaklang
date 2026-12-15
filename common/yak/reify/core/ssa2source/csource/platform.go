package csource

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// platform is the part of the target ABI the C renderer depends on: the
// register file, the stack and frame register, the calling convention and the
// pointer width. LowIR carries these facts, so the renderer reads them instead
// of switching on an architecture name. The fallback table below only covers a
// hand-built LowIR that carries no facts.
type platform struct {
	arch           core.Architecture
	os             core.OperatingSystem
	abi            string
	bits           int
	pointerSize    int64
	naming         string
	registerWidth  uint16
	stackPointer   string
	framePointer   string
	returnAddress  string
	returnRegister string
	arguments      []string
	stackArguments bool
	calleeSaved    map[string]bool

	// fields is the register file, sorted by name. A register seen in the IR
	// must have a field or its access has nowhere to land.
	fields []registerField
	// widths records the widest view of each field, so a partial write on one
	// architecture does not narrow the variable on another.
	widths map[string]int

	fallbackOnce  sync.Once
	fallbackCache map[string][]*Local
}

// normalizeABILabel keeps only a calling-convention name. Target.ABI also
// carries the ELF OSABI (ELFOSABI_NONE), which says nothing about arguments.
func normalizeABILabel(abi string) string {
	switch strings.ToLower(strings.TrimSpace(abi)) {
	case "sysv", "systemv", "sysv64", "systemv64":
		return "sysv64"
	case "win64", "ms_abi", "msabi", "microsoft":
		return "win64"
	case "aapcs", "aapcs64", "aarch64":
		return "aapcs64"
	}
	return ""
}

// abiLabel names the calling convention in the generated comment. The loader's
// ABI string wins; otherwise the architecture and OS select the name every
// reverse engineer expects.
func (p *platform) abiLabel() string {
	if p.abi != "" {
		return p.abi
	}
	if p.os == core.OSWindows && p.arch == core.ArchAMD64 {
		return "win64"
	}
	switch p.arch {
	case core.ArchAMD64:
		return "sysv64"
	case core.ArchARM64:
		return "aarch64"
	case core.ArchARM:
		return "arm32"
	}
	if p.arch == "" {
		return "unknown"
	}
	return string(p.arch)
}

// registerField is one field of the emulated register file.
type registerField struct {
	name string
	bits int
}

// newPlatform reads the ABI facts from the LowIR and fills the gaps with a
// per-architecture fallback. It also collects every register an instruction
// names, because the register file is generated from the program rather than
// hard-coded for one architecture.
func newPlatform(artifact *core.Artifact, ir *core.LowIR) *platform {
	p := &platform{bits: 64, pointerSize: 8, naming: core.RegisterNamingPlain}
	if ir != nil {
		if ir.Target.Architecture != "" {
			p.arch = ir.Target.Architecture
		}
		if ir.Target.Bits != 0 {
			p.bits = ir.Target.Bits
		}
	}
	if artifact != nil {
		if artifact.Target.Architecture != "" {
			p.arch = artifact.Target.Architecture
		}
		if artifact.Target.Bits != 0 {
			p.bits = artifact.Target.Bits
		}
		p.os = artifact.Target.OS
		p.abi = normalizeABILabel(artifact.Target.ABI)
	}
	if p.arch == "" {
		p.arch = core.ArchAMD64
	}
	p.pointerSize = int64(p.bits / 8)
	if p.pointerSize == 0 {
		p.pointerSize = 8
	}

	facts := core.ArchFacts{}
	if ir != nil {
		facts = ir.Facts()
	}
	fallback := fallbackFacts(p.arch, p.bits)
	if facts.Frame.StackPointer == "" {
		facts.Frame.StackPointer = fallback.Frame.StackPointer
	}
	if facts.Frame.FramePointer == "" {
		facts.Frame.FramePointer = fallback.Frame.FramePointer
	}
	if facts.Frame.ReturnAddress == "" {
		facts.Frame.ReturnAddress = fallback.Frame.ReturnAddress
	}
	if facts.Frame.Flags == "" {
		facts.Frame.Flags = fallback.Frame.Flags
	}
	if len(facts.Frame.CalleeSaved) == 0 {
		facts.Frame.CalleeSaved = fallback.Frame.CalleeSaved
	}
	if facts.Registers.Naming == "" {
		facts.Registers.Naming = fallback.Registers.Naming
	}
	if facts.Registers.Width == 0 {
		facts.Registers.Width = fallback.Registers.Width
	}
	if facts.Registers.Flags == "" {
		facts.Registers.Flags = fallback.Registers.Flags
	}
	if facts.Registers.FlagsWidth == 0 {
		facts.Registers.FlagsWidth = fallback.Registers.FlagsWidth
	}
	if len(facts.Registers.Arguments) == 0 {
		facts.Registers.Arguments = fallback.Registers.Arguments
	}
	if facts.Registers.Return == "" {
		facts.Registers.Return = fallback.Registers.Return
	}
	if !facts.Registers.StackArguments {
		facts.Registers.StackArguments = fallback.Registers.StackArguments
	}
	p.naming = facts.Registers.Naming
	p.registerWidth = facts.Registers.Width
	p.stackPointer = p.mustCanonical(facts.Frame.StackPointer)
	p.framePointer = p.mustCanonical(facts.Frame.FramePointer)
	p.returnAddress = p.mustCanonical(facts.Frame.ReturnAddress)
	p.returnRegister = p.mustCanonical(facts.Registers.Return)
	p.stackArguments = facts.Registers.StackArguments
	for _, name := range facts.Registers.Arguments {
		if canonical := p.mustCanonical(name); canonical != "" {
			p.arguments = append(p.arguments, canonical)
		}
	}
	p.calleeSaved = make(map[string]bool, len(facts.Frame.CalleeSaved)+1)
	for _, name := range facts.Frame.CalleeSaved {
		if canonical := p.mustCanonical(name); canonical != "" {
			p.calleeSaved[canonical] = true
		}
	}
	if p.stackPointer != "" {
		p.calleeSaved[p.stackPointer] = true
	}
	p.widths = make(map[string]int)
	p.widest(facts.Frame.Flags, facts.Registers.FlagsWidth)
	p.widest(facts.Registers.Return, facts.Registers.Width)
	p.widest(facts.Frame.StackPointer, facts.Registers.Width)
	p.widest(facts.Frame.FramePointer, facts.Registers.Width)
	for _, name := range facts.Registers.Arguments {
		p.widest(name, facts.Registers.Width)
	}
	p.collect(ir)
	return p
}

func (p *platform) mustCanonical(name string) string {
	canonical, _, _ := p.canonical(name, 0)
	return canonical
}

func (p *platform) widest(name string, bits uint16) {
	canonical, width, _ := p.canonical(name, bits)
	if canonical == "" {
		return
	}
	if width <= 0 {
		width = int(p.registerWidth)
	}
	if width > p.widths[canonical] {
		p.widths[canonical] = width
	}
}

// collect finds every register the program names. The file is emitted from this
// list, so an architecture that the fallback table does not know still yields a
// compilable file as long as its register names reach the IR.
func (p *platform) collect(ir *core.LowIR) {
	if ir == nil {
		return
	}
	for _, function := range ir.Functions {
		for _, block := range function.Blocks {
			for _, instruction := range block.Instructions {
				for _, operand := range instruction.Operands {
					if operand.Kind == core.OperandRegister {
						p.widest(operand.Name, operand.Type.Bits)
					}
				}
			}
		}
	}
	p.fields = make([]registerField, 0, len(p.widths))
	for name, width := range p.widths {
		if width <= 0 {
			width = int(p.registerWidth)
		}
		if width == 0 {
			width = p.bits
		}
		p.fields = append(p.fields, registerField{name: name, bits: width})
	}
	sort.Slice(p.fields, func(i, j int) bool { return p.fields[i].name < p.fields[j].name })
}

// canonical maps one machine register name to the variable that stores it.
// x86 keeps one variable for the 8, 16, 32 and 64-bit views; AArch64 shares a
// variable between Wn and Xn; every other target treats a name as one register.
func (p *platform) canonical(name string, bits uint16) (string, int, bool) {
	name = strings.TrimPrefix(strings.TrimSpace(name), "%")
	if name == "" {
		return "", 0, false
	}
	switch p.naming {
	case core.RegisterNamingX86:
		return x86RegisterParts(name, bits)
	case core.RegisterNamingAArch64:
		return aarch64RegisterParts(name, bits)
	}
	width := int(bits)
	if width == 0 {
		width = int(p.registerWidth)
	}
	return name, width, false
}

// registerText names the field that stores a canonical register.
func (p *platform) registerText(canonical string) string {
	return "M." + canonical
}

// pointerType is the address type of the target.
func (p *platform) pointerType() *CType {
	if p.pointerSize == 4 {
		return cTypeVoidPtr4
	}
	if p.pointerSize == 8 {
		return cTypeVoidPtr8
	}
	return &CType{Kind: TypePointer, Elem: cTypeVoid, Size: p.pointerSize}
}

// x86RegisterParts maps an x86 register name, including a partial view, to its
// canonical variable. The bool reports the high byte registers ah, bh, ch, dh.
func x86RegisterParts(name string, bits uint16) (string, int, bool) {
	name = strings.ToLower(name)
	switch name {
	case "al":
		return "rax", 8, false
	case "ah":
		return "rax", 8, true
	case "ax":
		return "rax", 16, false
	case "eax":
		return "rax", 32, false
	case "bl":
		return "rbx", 8, false
	case "bh":
		return "rbx", 8, true
	case "bx":
		return "rbx", 16, false
	case "ebx":
		return "rbx", 32, false
	case "cl":
		return "rcx", 8, false
	case "ch":
		return "rcx", 8, true
	case "cx":
		return "rcx", 16, false
	case "ecx":
		return "rcx", 32, false
	case "dl":
		return "rdx", 8, false
	case "dh":
		return "rdx", 8, true
	case "dx":
		return "rdx", 16, false
	case "edx":
		return "rdx", 32, false
	case "sil":
		return "rsi", 8, false
	case "si":
		return "rsi", 16, false
	case "esi":
		return "rsi", 32, false
	case "dil":
		return "rdi", 8, false
	case "di":
		return "rdi", 16, false
	case "edi":
		return "rdi", 32, false
	case "bpl":
		return "rbp", 8, false
	case "bp":
		return "rbp", 16, false
	case "ebp":
		return "rbp", 32, false
	case "spl":
		return "rsp", 8, false
	case "sp":
		return "rsp", 16, false
	case "esp":
		return "rsp", 32, false
	case "rflags", "eflags", "flags":
		return "rflags", 64, false
	}
	if len(name) >= 2 && name[0] == 'r' {
		base := name
		suffix := 0
		if last := name[len(name)-1]; last == 'b' || last == 'w' || last == 'd' || last == 'l' {
			base = name[:len(name)-1]
			switch last {
			case 'b':
				suffix = 8
			case 'w':
				suffix = 16
			case 'd':
				suffix = 32
			}
		}
		if _, err := strconv.ParseUint(strings.TrimPrefix(base, "r"), 10, 8); err == nil {
			if suffix == 0 {
				suffix = 64
			}
			return base, suffix, false
		}
	}
	switch name {
	case "rax", "rbx", "rcx", "rdx", "rsi", "rdi", "rbp", "rsp",
		"r8", "r9", "r10", "r11", "r12", "r13", "r14", "r15":
		return name, 64, false
	}
	// An unknown x86 register keeps its own name instead of being folded into
	// the zero constant. This keeps vector and floating-point registers visible
	// in the register file rather than dropping their writes.
	width := int(bits)
	if width == 0 {
		if strings.HasPrefix(name, "xmm") {
			width = 128
		} else {
			width = 64
		}
	}
	return name, width, false
}

// aarch64RegisterParts shares one variable between a W register and its X
// counterpart, and gives the SIMD and floating-point views their own fields.
func aarch64RegisterParts(name string, bits uint16) (string, int, bool) {
	name = strings.ToLower(name)
	switch name {
	case "wsp", "sp":
		return "sp", 64, false
	case "wzr", "xzr":
		return "xzr", 64, false
	case "fp":
		return "x29", 64, false
	case "lr":
		return "x30", 64, false
	}
	if len(name) >= 2 {
		digits := name[1:]
		if _, err := strconv.ParseUint(digits, 10, 8); err == nil {
			switch name[0] {
			case 'x':
				return "x" + digits, 64, false
			case 'w':
				return "x" + digits, 32, false
			case 'q':
				return name, 128, false
			case 'd':
				return name, 64, false
			case 's':
				return name, 32, false
			case 'h':
				return name, 16, false
			case 'b':
				return name, 8, false
			}
		}
	}
	width := int(bits)
	if width == 0 {
		width = 64
	}
	return name, width, false
}

// dwarfRegister maps a DWARF register number to the canonical register the
// parser writes into LowIR. A location expression records a target register
// number, and the number is not the name: s390x calls its stack register r15,
// mips writes sp for $29, and x86-64 orders its registers by a table that is not
// alphabetical.
func (p *platform) dwarfRegister(number uint64) string {
	switch p.arch {
	case core.Arch386:
		names := []string{"eax", "ecx", "edx", "ebx", "esp", "ebp", "esi", "edi"}
		if number < uint64(len(names)) {
			return p.mustCanonical(names[number])
		}
	case core.ArchAMD64:
		names := []string{"rax", "rdx", "rcx", "rbx", "rsi", "rdi", "rbp", "rsp",
			"r8", "r9", "r10", "r11", "r12", "r13", "r14", "r15", "rip"}
		if number < uint64(len(names)) {
			return names[number]
		}
	case core.ArchARM64:
		if number <= 30 {
			return fmt.Sprintf("x%d", number)
		}
		if number == 31 {
			return "sp"
		}
	case core.ArchARM:
		switch {
		case number <= 12:
			return fmt.Sprintf("r%d", number)
		case number == 13:
			return "sp"
		case number == 14:
			return "lr"
		case number == 15:
			return "pc"
		}
	case core.ArchMIPS, core.ArchMIPS64:
		names := []string{"zero", "at", "v0", "v1", "a0", "a1", "a2", "a3",
			"t0", "t1", "t2", "t3", "t4", "t5", "t6", "t7",
			"s0", "s1", "s2", "s3", "s4", "s5", "s6", "s7",
			"t8", "t9", "k0", "k1", "gp", "sp", "fp", "ra"}
		if number < uint64(len(names)) {
			return names[number]
		}
	case core.ArchRISCV32, core.ArchRISCV64:
		if number < 32 {
			return fmt.Sprintf("x%d", number)
		}
	case core.ArchPPC, core.ArchPPC64:
		if number < 32 {
			return fmt.Sprintf("r%d", number)
		}
	case core.ArchS390X, core.ArchLOONG64:
		if number < 32 {
			return fmt.Sprintf("r%d", number)
		}
	case core.Arch8086:
		names := []string{"ax", "cx", "dx", "bx", "sp", "bp", "si", "di"}
		if number < uint64(len(names)) {
			return p.mustCanonical(names[number])
		}
	}
	return fmt.Sprintf("r%d", number)
}

// fallbackFacts is the ABI table used when a LowIR carries no architecture
// facts. A parsed program always carries them; this keeps a hand-built LowIR
// renderable.
func fallbackFacts(arch core.Architecture, bits int) core.ArchFacts {
	width := uint16(bits)
	if width == 0 {
		width = 64
	}
	frame := func(sp, fp, ra string, callee []string) core.FrameModel {
		return core.FrameModel{StackPointer: sp, FramePointer: fp, ReturnAddress: ra,
			CalleeSaved: callee, StackGrowth: -1}
	}
	registers := func(naming string, args []string, ret string) core.RegisterModel {
		return core.RegisterModel{Naming: naming, Width: width, Arguments: args, Return: ret}
	}
	switch arch {
	case core.Arch386:
		facts := core.ArchFacts{
			Frame:     frame("esp", "ebp", "", []string{"ebx", "esi", "edi", "ebp"}),
			Registers: registers(core.RegisterNamingX86, nil, "eax"),
		}
		facts.Registers.Flags = "eflags"
		facts.Registers.FlagsWidth = 64
		facts.Registers.StackArguments = true
		return facts
	case core.ArchARM64:
		return core.ArchFacts{
			Frame: frame("sp", "x29", "x30", []string{"x19", "x20", "x21", "x22", "x23", "x24", "x25", "x26", "x27", "x28", "x29"}),
			Registers: func() core.RegisterModel {
				model := registers(core.RegisterNamingAArch64, []string{"x0", "x1", "x2", "x3", "x4", "x5", "x6", "x7"}, "x0")
				model.Flags = "nzcv"
				model.FlagsWidth = 64
				return model
			}(),
		}
	case core.ArchARM:
		return core.ArchFacts{
			Frame:     frame("sp", "r11", "lr", []string{"r4", "r5", "r6", "r7", "r8", "r9", "r10", "r11"}),
			Registers: registers(core.RegisterNamingPlain, []string{"r0", "r1", "r2", "r3"}, "r0"),
		}
	case core.ArchRISCV32, core.ArchRISCV64:
		return core.ArchFacts{
			Frame:     frame("x2", "x8", "x1", []string{"x9", "x18", "x19", "x20", "x21", "x22", "x23", "x24", "x25", "x26", "x27"}),
			Registers: registers(core.RegisterNamingPlain, []string{"x10", "x11", "x12", "x13", "x14", "x15", "x16", "x17"}, "x10"),
		}
	case core.ArchMIPS, core.ArchMIPS64:
		facts := core.ArchFacts{
			Frame:     frame("sp", "fp", "ra", []string{"s0", "s1", "s2", "s3", "s4", "s5", "s6", "s7", "fp", "ra"}),
			Registers: registers(core.RegisterNamingPlain, []string{"a0", "a1", "a2", "a3"}, "v0"),
		}
		facts.Registers.EntryAddress = "t9"
		facts.Registers.GlobalPointer = "gp"
		return facts
	case core.ArchPPC, core.ArchPPC64:
		return core.ArchFacts{
			Frame:     frame("r1", "r31", "lr", []string{"r14", "r15", "r16", "r17", "r18", "r19", "r20", "r21", "r22", "r23", "r24", "r25", "r26", "r27", "r28", "r29", "r30", "r31"}),
			Registers: registers(core.RegisterNamingPlain, []string{"r3", "r4", "r5", "r6", "r7", "r8", "r9", "r10"}, "r3"),
		}
	case core.ArchS390X:
		facts := core.ArchFacts{
			Frame:     frame("r15", "r11", "r14", []string{"r6", "r7", "r8", "r9", "r10", "r11", "r12", "r13", "r14"}),
			Registers: registers(core.RegisterNamingPlain, []string{"r2", "r3", "r4", "r5", "r6"}, "r2"),
		}
		facts.Registers.Flags = "cc"
		facts.Registers.FlagsWidth = 2
		return facts
	case core.ArchLOONG64:
		return core.ArchFacts{
			Frame:     frame("r3", "r22", "r1", []string{"r23", "r24", "r25", "r26", "r27", "r28", "r29", "r30", "r31"}),
			Registers: registers(core.RegisterNamingPlain, []string{"r4", "r5", "r6", "r7", "r8", "r9", "r10", "r11"}, "r4"),
		}
	case core.Arch8086:
		facts := core.ArchFacts{
			Frame:     frame("sp", "bp", "", []string{"bx", "si", "di", "bp"}),
			Registers: registers(core.RegisterNamingX86, nil, "ax"),
		}
		facts.Registers.Flags = "flags"
		facts.Registers.StackArguments = true
		return facts
	case core.ArchXtensa:
		return core.ArchFacts{
			Frame:     frame("a1", "", "a0", []string{"a12", "a13", "a14", "a15"}),
			Registers: registers(core.RegisterNamingPlain, []string{"a2", "a3", "a4", "a5", "a6", "a7"}, "a2"),
		}
	case core.ArchTriCore:
		return core.ArchFacts{
			Frame:     frame("a10", "", "a11", []string{"d8", "d9", "d10", "d11", "d12", "d13", "d14", "d15", "a12", "a13", "a14", "a15"}),
			Registers: registers(core.RegisterNamingPlain, []string{"d4", "d5", "d6", "d7", "a4", "a5", "a6", "a7"}, "d2"),
		}
	case core.ArchSW64:
		return core.ArchFacts{
			Frame:     frame("r30", "r15", "r26", []string{"r9", "r10", "r11", "r12", "r13", "r14", "r15"}),
			Registers: registers(core.RegisterNamingPlain, []string{"r16", "r17", "r18", "r19", "r20", "r21"}, "r0"),
		}
	case core.ArchCSKY:
		return core.ArchFacts{
			Frame:     frame("r14", "", "r15", []string{"r4", "r5", "r6", "r7", "r8", "r9", "r10", "r11"}),
			Registers: registers(core.RegisterNamingPlain, []string{"r0", "r1", "r2", "r3"}, "r0"),
		}
	case core.ArchV850:
		return core.ArchFacts{
			Frame:     frame("r3", "r29", "r31", []string{"r20", "r21", "r22", "r23", "r24", "r25", "r26", "r27", "r28", "r29"}),
			Registers: registers(core.RegisterNamingPlain, []string{"r6", "r7", "r8", "r9"}, "r10"),
		}
	case core.ArchARC:
		return core.ArchFacts{
			Frame:     frame("r28", "r27", "r31", []string{"r13", "r14", "r15", "r16", "r17", "r18", "r19", "r20", "r21", "r22", "r23", "r24", "r25"}),
			Registers: registers(core.RegisterNamingPlain, []string{"r0", "r1", "r2", "r3", "r4", "r5", "r6", "r7"}, "r0"),
		}
	case core.ArchHexagon:
		return core.ArchFacts{
			Frame:     frame("r29", "r30", "r31", []string{"r16", "r17", "r18", "r19", "r20", "r21", "r22", "r23", "r24", "r25", "r26", "r27"}),
			Registers: registers(core.RegisterNamingPlain, []string{"r0", "r1", "r2", "r3", "r4", "r5"}, "r0"),
		}
	case core.ArchTMS320C6x:
		return core.ArchFacts{
			Frame:     frame("B15", "A15", "B3", []string{"A10", "A11", "A12", "A13", "A14", "A15", "B10", "B11", "B12", "B13", "B14"}),
			Registers: registers(core.RegisterNamingPlain, []string{"A4", "B4", "A6", "B6", "A8", "B8"}, "A4"),
		}
	default:
		return core.ArchFacts{
			Frame:     frame("rsp", "rbp", "", []string{"rbp", "rbx", "r12", "r13", "r14", "r15"}),
			Registers: registers(core.RegisterNamingX86, []string{"rdi", "rsi", "rdx", "rcx", "r8", "r9"}, "rax"),
		}
	}
}
