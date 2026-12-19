package reify

import (
	"context"
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
	"github.com/yaklang/yaklang/common/yak/reify/core/structrecover"
	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
)

// maxCalleeFunctions bounds the one-level call expansion so a recursive or
// heavily connected program does not turn a focused struct scan into a whole-
// binary lift.
const maxCalleeFunctions = 64

// maxCalleeDepth bounds the recursive call expansion. Two or three levels
// cover the common factory and helper chains; deeper expansion adds parse cost
// and unrelated heap types without a focused benefit.
const maxCalleeDepth = 4

// maxClassFunctions bounds the class-scope expansion. A whole class usually
// has fewer methods; the cap keeps a pathological image bounded.
const maxClassFunctions = 512

// maxClassDepth bounds the base-class walk. A hierarchy deeper than this is not
// a common layout, and the bound keeps the expansion finite.
const maxClassDepth = 8

// expandClassScope appends every method of the focused function's C++ class and
// of its base classes. The mangled class scope is the evidence: each method's
// arg0 is a this value of that class or of a base subobject, so its body
// observes the class layout from a different angle than the focused method. A
// free function or a method of an unrelated class is not added.
func expandClassScope(ctx context.Context, artifact *core.Artifact, focus string, limit int, parsed *asm2lowir.Result) error {
	if parsed == nil || parsed.IR == nil || artifact == nil || artifact.Image == nil {
		return nil
	}
	class := symbol.ClassScope(focus)
	if class == "" {
		return nil
	}
	if limit <= 0 {
		limit = maxClassFunctions
	}
	// RTTI names the direct bases. A binary built with -fno-rtti records no
	// typeinfo; there the constructor calls are the fallback evidence.
	wanted := map[string]bool{class: true}
	hierarchy := make(map[string][]core.ClassBase)
	frontier := []string{class}
	for depth := 0; depth < maxClassDepth && len(frontier) > 0; depth++ {
		var next []string
		for _, current := range frontier {
			bases := structrecover.ClassBases(artifact, current)
			if len(bases) == 0 && !structrecover.HasTypeInfo(artifact, current) {
				for _, base := range ctorClassBases(ctx, artifact, current, parsed) {
					bases = append(bases, structrecover.ClassBase{Class: base.Class, Offset: base.Offset})
				}
			}
			for _, base := range bases {
				if base.Class == "" || base.Class == current {
					continue
				}
				hierarchy[current] = appendClassBase(hierarchy[current], core.ClassBase{Class: base.Class, Offset: base.Offset})
				if wanted[base.Class] {
					continue
				}
				wanted[base.Class] = true
				next = append(next, base.Class)
			}
		}
		frontier = next
	}
	parsed.IR.ClassBases = hierarchy
	seen := make(map[string]bool, len(parsed.IR.Functions))
	for _, function := range parsed.IR.Functions {
		seen[function.Name] = true
	}
	added := 0
	knownClasses := symbol.KnownClassScopes(artifact.Image.Symbols)
	for _, entry := range artifact.Image.Symbols {
		if err := ctx.Err(); err != nil {
			return err
		}
		if added >= limit {
			break
		}
		name := entry.Mangled
		if name == "" {
			name = entry.Name
		}
		if name == "" || entry.Address == 0 || seen[name] {
			continue
		}
		if entry.Kind != "" && entry.Kind != symbol.SymbolFunction {
			continue
		}
		if !wanted[symbol.ClassScope(name)] && !takesClassPointer(name, wanted, knownClasses) {
			continue
		}
		callee, err := asm2lowir.Parse(ctx, artifact, asm2lowir.WithFunction(name))
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			seen[name] = true
			continue
		}
		if callee == nil || callee.IR == nil {
			seen[name] = true
			continue
		}
		mergeLowIR(parsed.IR, callee.IR)
		seen[name] = true
		added++
	}
	return nil
}

// takesClassPointer reports whether a free function takes one class of the
// scope as an object pointer. Such a function observes the same object as a
// method this, so the class scope includes it even though it has no this. A
// method, constructor or destructor of another known class never qualifies:
// its arg0 is that class's this, not an object pointer the signature spells.
func takesClassPointer(name string, classes map[string]bool, knownClasses map[string]bool) bool {
	if scope := symbol.ClassScope(name); scope != "" {
		if symbol.IsCtorOrDtor(name) || symbol.IsConstOrRefQualifiedMethod(name) || knownClasses[scope] {
			return false
		}
	}
	for _, spelling := range symbol.PointerParameters(name, 8) {
		for class := range classes {
			if symbol.ClassSpelling(class) == spelling {
				return true
			}
		}
	}
	return false
}

// ctorClassBases discovers the subobjects a class's constructors build. The
// evidence is a constructor call with a this pointer derived from arg0; the
// mangled class of the callee names the subobject, and the constant offset
// names where it starts.
func ctorClassBases(ctx context.Context, artifact *core.Artifact, class string, parsed *asm2lowir.Result) []core.ClassBase {
	if artifact == nil || artifact.Image == nil || parsed == nil || parsed.IR == nil {
		return nil
	}
	bodies := make(map[string]*core.Function, len(parsed.IR.Functions))
	for index := range parsed.IR.Functions {
		bodies[parsed.IR.Functions[index].Name] = &parsed.IR.Functions[index]
	}
	var bases []core.ClassBase
	seen := make(map[string]bool)
	for _, entry := range artifact.Image.Symbols {
		name := entry.Mangled
		if name == "" {
			name = entry.Name
		}
		if name == "" || entry.Address == 0 || symbol.ClassScope(name) != class || !symbol.IsCtorOrDtor(name) {
			continue
		}
		function := bodies[name]
		if function == nil {
			if ctx.Err() != nil {
				return bases
			}
			parsedCtor, err := asm2lowir.Parse(ctx, artifact, asm2lowir.WithFunction(name))
			if err != nil || parsedCtor == nil || len(parsedCtor.IR.Functions) == 0 {
				if ctx.Err() != nil {
					return bases
				}
				continue
			}
			function = &parsedCtor.IR.Functions[0]
		}
		subobjects := ctorSubobjects(artifact, function)
		for _, base := range subobjects {
			key := base.Class + "/" + strconv.FormatInt(base.Offset, 10)
			if seen[key] {
				continue
			}
			seen[key] = true
			bases = append(bases, base)
		}
	}
	return bases
}

func appendClassBase(bases []core.ClassBase, base core.ClassBase) []core.ClassBase {
	for _, existing := range bases {
		if existing.Class == base.Class && existing.Offset == base.Offset {
			return bases
		}
	}
	return append(bases, base)
}

// expandCallers adds the functions that directly call the focus function. A
// caller's local object carries the class identity its constructor established,
// so a base subobject address taken at the call site becomes evidence.
func expandCallers(ctx context.Context, artifact *core.Artifact, focus string, parsed *asm2lowir.Result) error {
	if artifact == nil || artifact.Image == nil || artifact.Reader == nil || parsed == nil || parsed.IR == nil || focus == "" {
		return nil
	}
	var callers []string
	seen := make(map[string]bool)
	target := uint64(0)
	if entry, ok := artifact.Image.SymbolByName(focus); ok {
		target = entry.Address
	}
	for _, edge := range callerEdges(ctx, artifact, focus) {
		name := edge.CallerName
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		callers = append(callers, name)
	}
	// A virtual call is `call *disp(%reg)`: the displacement is the vtable
	// slot of the target. The vtable tables name the exact slot, so an
	// indirect call site with the same displacement is a caller even though no
	// E8 relative call exists. Only one level is expanded.
	for _, name := range virtualCallers(artifact, target) {
		if seen[name] {
			continue
		}
		seen[name] = true
		callers = append(callers, name)
	}
	for index, name := range callers {
		if err := ctx.Err(); err != nil {
			return err
		}
		if index >= 16 {
			break
		}
		caller, err := asm2lowir.Parse(ctx, artifact, asm2lowir.WithFunction(name))
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			continue
		}
		if caller == nil || caller.IR == nil {
			continue
		}
		mergeLowIR(parsed.IR, caller.IR)
	}
	return nil
}

// virtualCallers finds functions that call the target through a vtable slot.
// The target address is located in a _ZTV/_ZTC table, and a `call *disp(%reg)`
// with the same displacement is the virtual dispatch site. A slot collision
// with an unrelated vtable cannot be excluded without the object type, so the
// result is evidence, not proof: the caller is added as one level of context.
func virtualCallers(artifact *core.Artifact, target uint64) []string {
	if artifact == nil || artifact.Image == nil || artifact.Reader == nil || target == 0 {
		return nil
	}
	slots := make(map[int32]bool)
	source := artifact.Reader.Source()
	for _, entry := range artifact.Image.Symbols {
		name := entry.Mangled
		if name == "" {
			name = entry.Name
		}
		if !strings.HasPrefix(name, "_ZTV") && !strings.HasPrefix(name, "_ZTC") {
			continue
		}
		size := entry.Size
		if size == 0 || size > 1<<16 {
			continue
		}
		section, ok := artifact.Image.SectionAt(entry.Address)
		if !ok || entry.Address < section.VirtualAddress {
			continue
		}
		offset := entry.Address - section.VirtualAddress
		if offset >= section.FileSize {
			continue
		}
		if size > section.FileSize-offset {
			size = section.FileSize - offset
		}
		data := make([]byte, size)
		if _, err := source.ReadAt(data, int64(section.FileOffset+offset)); err != nil {
			continue
		}
		for offset := 0; offset+8 <= len(data); offset += 8 {
			word := binary.LittleEndian.Uint64(data[offset:])
			if word != target {
				// A position-independent image stores a relocation instead of
				// the final address; the loader writes the addend.
				relocation, ok := artifact.Image.RelocationAt(entry.Address + uint64(offset))
				if !ok || relocation.Value != target {
					continue
				}
			}
			// The address point is the first virtual function slot; the two
			// leading words are the offset-to-top and the typeinfo pointer.
			if offset >= 16 {
				slots[int32(offset-16)] = true
			}
		}
	}
	if len(slots) == 0 {
		return nil
	}
	// Only x86/amd64 uses FF /2 indirect call encoding; skip non-x86 targets
	// and scan executable sections in bounded 64 KiB chunks so debug sections
	// and huge images are never copied into heap memory.
	if artifact.Target.Architecture != core.ArchAMD64 && artifact.Target.Architecture != core.Arch386 {
		return nil
	}
	var execRegions []core.Region
	if artifact.Hints != nil && len(artifact.Hints.ExecSections) > 0 {
		execRegions = artifact.Hints.ExecSections
	} else {
		for _, section := range artifact.Image.Sections {
			sec := section
			if sec.FileSize == 0 || !sectionExecutable(artifact, &sec) {
				continue
			}
			execRegions = append(execRegions, core.Region{
				Address: section.VirtualAddress,
				Offset:  section.FileOffset,
				Size:    section.FileSize,
			})
		}
	}
	var callers []string
	seen := make(map[string]bool)
	const chunkSize = 64 << 10
	const overlap = 16
	buf := make([]byte, chunkSize+overlap)
	for _, region := range execRegions {
		if region.Size == 0 {
			continue
		}
		for pos := uint64(0); pos < region.Size; {
			readStart := pos
			prefixOverlap := uint64(0)
			if readStart >= overlap {
				readStart -= overlap
				prefixOverlap = overlap
			}
			avail := region.Size - readStart
			readLen := avail
			if readLen > uint64(len(buf)) {
				readLen = uint64(len(buf))
			}
			n, err := source.ReadAt(buf[:int(readLen)], int64(region.Offset+readStart))
			if n <= int(prefixOverlap) || (err != nil && n == 0) {
				break
			}
			data := buf[:n]
			scanEnd := n - 2
			if readStart+uint64(n) < region.Size && scanEnd > int(prefixOverlap)+chunkSize {
				scanEnd = int(prefixOverlap) + chunkSize
			}
			for index := int(prefixOverlap); index < scanEnd; index++ {
				if data[index] != 0xFF {
					continue
				}
				modrm := data[index+1]
				if (modrm>>3)&7 != 2 {
					continue
				}
				mod := modrm >> 6
				rm := modrm & 7
				if mod != 3 && rm == 4 {
					continue // SIB: stack or indexed base, not a vtable register.
				}
				var displacement int32
				switch mod {
				case 0:
					displacement = 0
				case 3:
					displacement = 0
				case 1:
					if index+3 > len(data) {
						continue
					}
					displacement = int32(int8(data[index+2]))
				case 2:
					if index+6 > len(data) {
						continue
					}
					displacement = int32(binary.LittleEndian.Uint32(data[index+2:]))
				default:
					continue
				}
				if !slots[displacement] {
					continue
				}
				if !loadsVTablePointer(data, index, rm) {
					continue
				}
				site := region.Address + readStart + uint64(index)
				symbol, ok := artifact.Image.SymbolAt(site)
				if !ok || symbol.Address == 0 {
					continue
				}
				name := symbol.Mangled
				if name == "" {
					name = symbol.Name
				}
				if name == "" || seen[name] {
					continue
				}
				seen[name] = true
				callers = append(callers, name)
			}
			nextPos := readStart + uint64(n)
			if nextPos >= region.Size {
				break
			}
			pos = readStart + prefixOverlap + chunkSize
		}
	}
	return callers
}

// loadsVTablePointer reports whether a `mov (%reg), %base` immediately
// precedes an indirect call. The load is the vtable pointer read; a call
// through a register loaded from an immediate or a direct address is not a
// virtual dispatch.
func loadsVTablePointer(data []byte, callIndex int, base byte) bool {
	for back := 2; back <= 24 && callIndex-back >= 1; back++ {
		index := callIndex - back
		rex := data[index]
		if rex < 0x48 || rex > 0x4F || data[index+1] != 0x8B {
			continue
		}
		modrm := data[index+2]
		if modrm>>6 != 0 {
			continue
		}
		if rm := modrm & 7; rm == 4 || rm == 5 {
			continue // SIB or RIP-relative: not an object vtable.
		}
		destination := ((modrm >> 3) & 7) | ((rex & 1) << 2)
		if byte(destination) == base {
			return true
		}
	}
	return false
}

// expandCallees appends the bodies of direct callees to a function-scoped
// LowIR. Struct recovery needs a callee body to see a parameter that points at
// the caller's frame aggregate.
func expandCallees(ctx context.Context, artifact *core.Artifact, parsed *asm2lowir.Result) error {
	if parsed == nil || parsed.IR == nil {
		return nil
	}
	seen := make(map[string]bool)
	depth := make(map[string]int)
	// Frame-addressed callees expose a caller aggregate through a parameter.
	// A pointer can also come back as a return value, so candidates are checked
	// after parsing; the LowIR call node does not carry the callee return type.
	frameTargets := make(map[string]bool)
	for _, name := range frameCallTargets(parsed.IR) {
		frameTargets[name] = true
	}
	// A global passed as a pointer argument exposes no frame address and no
	// absolute store inside the callee itself. The caller's constant argument is
	// the only sign that the callee writes the recovered object.
	globalTargets := make(map[string]bool)
	for _, name := range absoluteCallTargets(parsed.IR) {
		globalTargets[name] = true
	}
	// A reader contributes a trailing field, but expanding every reader of any
	// global pulls in unrelated callees. Track the address ranges some included
	// callee has written; a reader is only added when it observes one of them.
	var writtenRanges []addressRange
	writtenRanges = append(writtenRanges, storeRanges(artifact, parsed.IR)...)
	queue := callTargetNames(parsed.IR)
	owned := make(map[string][]bool)
	for target, positions := range ownedArgumentCalls(parsed.IR, nil) {
		owned[target] = markOwned(owned[target], positions)
	}
	retried := make(map[string]bool)
	parsedCallees := make(map[string]*asm2lowir.Result)
	included := 0
	for len(queue) > 0 && included < maxCalleeFunctions {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := queue[0]
		queue = queue[1:]
		if name == "" || seen[name] {
			continue
		}
		callee, ok := parsedCallees[name]
		if !ok {
			var err error
			callee, err = asm2lowir.Parse(ctx, artifact, asm2lowir.WithFunction(name))
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				seen[name] = true
				continue
			}
			if callee == nil || callee.IR == nil {
				seen[name] = true
				continue
			}
			parsedCallees[name] = callee
		}
		// A callee that stores through an argument register owns a view of the
		// caller's object, but only when the call hands it an object the caller
		// owns. A call that passes the caller's own parameter on is the
		// caller's view, not new evidence. A helper that only forwards its
		// parameter keeps the scan going when the setter sits one level
		// deeper.
		storesArgument := argumentUse(callee.IR)
		received := owned[name]
		if callee != nil && len(callee.IR.Functions) > 0 && callee.IR.Functions[0].Boundary == core.BoundaryPLT {
			seen[name] = true
			continue
		}
		include := frameTargets[name] || globalTargets[name] || returnsPointer(callee.IR) || writesGlobal(callee.IR) || (storesArgument && ownsAny(received))
		if !include && ownsAny(received) {
			include = forwardsToArgumentStore(ctx, artifact, callee.IR, received, parsedCallees)
		}
		if !include && readsRanges(callee.IR, writtenRanges) {
			include = true
		}
		if !include {
			if !retried[name] {
				retried[name] = true
				queue = append(queue, name)
			}
			continue
		}
		seen[name] = true
		included++
		level := depth[name]
		mergeLowIR(parsed.IR, callee.IR)
		for target, positions := range ownedArgumentCalls(callee.IR, received) {
			owned[target] = markOwned(owned[target], positions)
			if _, ok := depth[target]; !ok {
				depth[target] = level + 1
			}
		}
		writtenRanges = append(writtenRanges, storeRanges(artifact, callee.IR)...)
		for _, nested := range frameCallTargets(callee.IR) {
			frameTargets[nested] = true
		}
		for _, nested := range absoluteCallTargets(callee.IR) {
			globalTargets[nested] = true
		}
		// Follow the callee's direct calls too. A pointer may be returned
		// through more than one helper; maxCalleeFunctions still bounds the
		// expansion, so this stays a focused scan rather than a whole binary.
		if level < maxCalleeDepth {
			for _, nested := range callTargetNames(callee.IR) {
				if _, ok := depth[nested]; !ok {
					depth[nested] = level + 1
				}
				queue = append(queue, nested)
			}
		}
	}
	return nil
}

// returnsPointer reports whether a callee publishes a pointer through its
// return register or a return instruction. The check is local to the callee
// LowIR, so a focused scan does not need a full type or call-graph pass.
func returnsPointer(ir *core.LowIR) bool {
	if ir == nil {
		return false
	}
	returnRegister := strings.ToLower(ir.Registers.Return)
	for _, function := range ir.Functions {
		for _, block := range function.Blocks {
			for _, instruction := range block.Instructions {
				switch instruction.Kind {
				case core.OpWriteRegister:
					if len(instruction.Operands) < 2 || instruction.Operands[0].Kind != core.OperandRegister {
						continue
					}
					if strings.ToLower(instruction.Operands[0].Name) == returnRegister && instruction.Operands[1].Type.Kind == core.TypePointer {
						return true
					}
				case core.OpReturn:
					for _, operand := range instruction.Operands {
						if operand.Type.Kind == core.TypePointer {
							return true
						}
					}
				}
			}
		}
	}
	return false
}

// writesGlobal reports a store through an absolute address. A factory can
// publish a static global through an integer return value, so a pointer-typed
// return is not the only sign that the callee owns the recovered object. The
// address may travel through a register and a copy, as `mov $addr, %eax`
// followed by a store does.
func writesGlobal(ir *core.LowIR) bool {
	if ir == nil {
		return false
	}
	for _, function := range ir.Functions {
		if len(traceAbsoluteAddresses(function, core.OpStore)) > 0 {
			return true
		}
	}
	return false
}

// addressRange is the byte range of one global symbol.
type addressRange struct {
	start uint64
	end   uint64
}

// storeRanges resolves the absolute stores of a LowIR to symbol ranges. A
// stripped image has no size; the exact address is kept so a reader of the
// same slot still joins.
func storeRanges(artifact *core.Artifact, ir *core.LowIR) []addressRange {
	if ir == nil {
		return nil
	}
	var ranges []addressRange
	for _, function := range ir.Functions {
		for address := range traceAbsoluteAddresses(function, core.OpStore) {
			if artifact != nil && artifact.Image != nil {
				if entry, ok := artifact.Image.SymbolAt(address); ok && entry.Size > 0 {
					ranges = append(ranges, addressRange{start: entry.Address, end: entry.Address + entry.Size})
					continue
				}
			}
			ranges = append(ranges, addressRange{start: address, end: address + 1})
		}
	}
	return ranges
}

// readsRanges reports whether a LowIR loads from one of the tracked ranges.
func readsRanges(ir *core.LowIR, ranges []addressRange) bool {
	if ir == nil || len(ranges) == 0 {
		return false
	}
	for _, function := range ir.Functions {
		for address := range traceAbsoluteAddresses(function, core.OpLoad) {
			for _, candidate := range ranges {
				if address >= candidate.start && address < candidate.end {
					return true
				}
			}
		}
	}
	return false
}

// traceAbsoluteAddresses returns the absolute addresses one instruction kind
// accesses. A value is followed through constants, copies, width changes and
// register moves; small constants are not addresses.
func traceAbsoluteAddresses(function core.Function, kind core.Opcode) map[uint64]bool {
	known := make(map[core.ValueID]uint64)
	registers := make(map[string]uint64)
	found := make(map[uint64]bool)
	isAddress := func(value uint64) bool {
		return value >= 0x1000 && value <= 1<<40
	}
	valueOf := func(operand core.Operand) (uint64, bool) {
		switch operand.Kind {
		case core.OperandConstant:
			return uint64(literalInt64(operand.Literal)), true
		case core.OperandValue:
			value, ok := known[operand.Value]
			return value, ok
		}
		return 0, false
	}
	for _, block := range function.Blocks {
		for _, instruction := range block.Instructions {
			switch instruction.Kind {
			case core.OpConstant:
				if len(instruction.Operands) == 1 && len(instruction.Results) == 1 {
					known[instruction.Results[0].ID] = uint64(literalInt64(instruction.Operands[0].Literal))
				}
			case core.OpCopy, core.OpZeroExtend, core.OpSignExtend, core.OpTruncate:
				if len(instruction.Operands) == 1 && len(instruction.Results) == 1 {
					if value, ok := valueOf(instruction.Operands[0]); ok {
						known[instruction.Results[0].ID] = value
					}
				}
			case core.OpAdd, core.OpSub:
				if len(instruction.Operands) == 2 && len(instruction.Results) == 1 {
					left, leftOK := valueOf(instruction.Operands[0])
					right, rightOK := valueOf(instruction.Operands[1])
					if leftOK && rightOK {
						if instruction.Kind == core.OpAdd {
							known[instruction.Results[0].ID] = left + right
						} else {
							known[instruction.Results[0].ID] = left - right
						}
					} else if leftOK && instruction.Kind == core.OpAdd {
						known[instruction.Results[0].ID] = left + right
					}
				}
			case core.OpReadRegister:
				if len(instruction.Operands) == 1 && len(instruction.Results) == 1 {
					if value, ok := registers[canonicalRegister(instruction.Operands[0].Name)]; ok {
						known[instruction.Results[0].ID] = value
					}
				}
			case core.OpWriteRegister:
				if len(instruction.Operands) == 2 && instruction.Operands[0].Kind == core.OperandRegister {
					name := canonicalRegister(instruction.Operands[0].Name)
					if value, ok := valueOf(instruction.Operands[1]); ok {
						registers[name] = value
					} else {
						delete(registers, name)
					}
				}
			case kind:
				if len(instruction.Operands) == 0 {
					continue
				}
				if value, ok := valueOf(instruction.Operands[0]); ok && isAddress(value) {
					found[value] = true
				}
			}
		}
	}
	return found
}

const (
	maxBundleCalleeFunctions = 96
	maxBundleCalleeDepth     = 10
)

type bundleCallTarget struct {
	name string
	addr uint64
}

func inExecRegions(addr uint64, regions []core.Region) bool {
	for _, r := range regions {
		if addr >= r.Address && addr-r.Address < r.Size {
			return true
		}
	}
	return false
}

func directCallAndTailTargets(ir *core.LowIR, artifact *core.Artifact, fnStarts map[uint64]bool, execRegions []core.Region) []bundleCallTarget {
	if ir == nil {
		return nil
	}
	ptrBits := uint16(64)
	if ir.Target.Bits > 0 {
		ptrBits = uint16(ir.Target.Bits)
	}
	isAMD64PIE := artifact != nil && artifact.Format == core.FormatELF &&
		ir.Target.Architecture == core.ArchAMD64 && ptrBits == 64 &&
		artifact.Image != nil && strings.EqualFold(artifact.Image.ObjectType, "ET_DYN")

	var out []bundleCallTarget
	for _, fn := range ir.Functions {
		constIDs := make(map[core.ValueID]bool)
		for _, blk := range fn.Blocks {
			for _, inst := range blk.Instructions {
				if inst.Kind == core.OpConstant && len(inst.Results) > 0 {
					constIDs[inst.Results[0].ID] = true
				}
			}
		}
		hasStandaloneUse := make(map[core.ValueID]bool, len(constIDs))
		for _, blk := range fn.Blocks {
			for _, u := range blk.Instructions {
				switch u.Kind {
				case core.OpAdd, core.OpSub, core.OpMul, core.OpUDiv, core.OpSDiv,
					core.OpAnd, core.OpOr, core.OpXor,
					core.OpShl, core.OpLShr, core.OpAShr:
					// Only treat arithmetic operands as standalone constants for 2-instruction
					// RISC constant materialization (both operands defined by OpConstant).
					if (u.Kind == core.OpAdd || u.Kind == core.OpOr) && len(u.Operands) == 2 &&
						u.Operands[0].Kind == core.OperandValue && u.Operands[1].Kind == core.OperandValue &&
						constIDs[u.Operands[0].Value] && constIDs[u.Operands[1].Value] {
						hasStandaloneUse[u.Operands[0].Value] = true
						hasStandaloneUse[u.Operands[1].Value] = true
					}
				case core.OpIntrinsic:
					if len(u.Operands) > 0 && u.Operands[0].Kind == core.OperandSymbol &&
						(strings.HasPrefix(u.Operands[0].Name, "flags.") || strings.HasPrefix(u.Operands[0].Name, "cond.")) {
						continue
					}
					for _, uop := range u.Operands {
						if uop.Kind == core.OperandValue {
							hasStandaloneUse[uop.Value] = true
						}
					}
				case core.OpStore:
					if len(u.Operands) >= 2 && u.Operands[1].Kind == core.OperandValue {
						hasStandaloneUse[u.Operands[1].Value] = true
					}
				default:
					for _, uop := range u.Operands {
						if uop.Kind == core.OperandValue {
							hasStandaloneUse[uop.Value] = true
						}
					}
				}
			}
		}

		splitHalf, splitSums := riscImmediateSplits(fn, constIDs)
		for _, sum := range splitSums {
			if sum == 0 || !fnStarts[sum] {
				continue
			}
			if fn.Size > 0 && sum >= fn.Address && sum < fn.Address+fn.Size {
				continue
			}
			out = append(out, bundleCallTarget{addr: sum})
		}

		for _, blk := range fn.Blocks {
			for _, inst := range blk.Instructions {
				if len(inst.Operands) == 0 {
					continue
				}
				if inst.Kind == core.OpConstant && len(inst.Results) > 0 && splitHalf[inst.Results[0].ID] {
					// The high half of a lui/lis + addi pair is not an address.
					continue
				}
				switch inst.Kind {
				case core.OpCall:
					op := inst.Operands[0]
					if op.Kind == core.OperandSymbol && op.Name != "" {
						out = append(out, bundleCallTarget{name: op.Name})
					} else if op.Kind == core.OperandConstant && len(op.Literal) > 0 {
						if addr := bundleLiteralUint64(op.Literal); addr != 0 {
							out = append(out, bundleCallTarget{addr: addr})
						}
					}
				case core.OpJump:
					if len(inst.Targets) != 0 {
						continue
					}
					op := inst.Operands[0]
					if op.Kind == core.OperandSymbol && op.Name != "" {
						out = append(out, bundleCallTarget{name: op.Name})
					} else if op.Kind == core.OperandConstant && len(op.Literal) > 0 {
						addr := bundleLiteralUint64(op.Literal)
						if addr == 0 {
							continue
						}
						if fn.Size > 0 && addr >= fn.Address && addr < fn.Address+fn.Size {
							continue
						}
						out = append(out, bundleCallTarget{addr: addr})
					}
				case core.OpConstant, core.OpStore, core.OpWriteRegister:
					// Also bundle constant function-pointer arguments (e.g. bsearch/qsort
					// comparators or callbacks) whose address matches a known function start
					// or a pointer-sized code address outside the current function.
					if inst.Kind == core.OpConstant && len(inst.Results) > 0 && !hasStandaloneUse[inst.Results[0].ID] {
						continue
					}
					isPtrType := len(inst.Results) > 0 && inst.Results[0].Type.Kind == core.TypePointer
					resBits := uint16(0)
					if len(inst.Results) > 0 {
						resBits = inst.Results[0].Type.Bits
					}
					isPtrSized := isPtrType || resBits >= ptrBits
					for _, op := range inst.Operands {
						if op.Kind != core.OperandConstant || len(op.Literal) == 0 {
							continue
						}
						addr := bundleLiteralUint64(op.Literal)
						if addr == 0 {
							continue
						}
						if fn.Size > 0 && addr >= fn.Address && addr < fn.Address+fn.Size {
							continue
						}
						if !isPtrType && op.Type.Kind != core.TypePointer {
							if ptrBits == 64 && resBits > 0 && resBits < 64 && isAMD64PIE && addr < 0x100000 {
								continue
							}
							if isAMD64PIE && addr < 0x100000 {
								continue
							}
						}
						if fnStarts[addr] {
							out = append(out, bundleCallTarget{addr: addr})
							continue
						}
						if isPtrSized && inExecRegions(addr, execRegions) {
							if artifact != nil && artifact.Image != nil {
								if sec, ok := artifact.Image.SectionAt(addr); ok && isNonUserBundleSection(sec.Name) {
									continue
								}
							}
							out = append(out, bundleCallTarget{addr: addr})
						}
					}
				}
			}
		}
	}
	return out
}

func bundleLiteralUint64(literal []byte) uint64 {
	var buf [8]byte
	copy(buf[:], literal)
	return binary.LittleEndian.Uint64(buf[:])
}

func isNonUserBundleSection(name string) bool {
	switch name {
	case ".eh_frame", ".eh_frame_hdr", ".gcc_except_table",
		".dynsym", ".dynstr", ".symtab", ".strtab", ".shstrtab",
		".gnu.hash", ".hash", ".gnu.version", ".gnu.version_r", ".gnu.version_d",
		".note.gnu.build-id", ".note.gnu.property", ".note.ABI-tag",
		".interp", ".dynamic", ".comment", ".pdata", ".xdata",
		".init_array", ".fini_array", ".preinit_array", ".ctors", ".dtors",
		".got", ".got.plt", ".plt", ".plt.got", ".plt.sec", ".init", ".fini":
		return true
	}
	return strings.HasPrefix(name, ".rela.") ||
		strings.HasPrefix(name, ".rel.") ||
		strings.HasPrefix(name, ".gnu.") ||
		strings.HasPrefix(name, ".debug_")
}

// dataTableCodeTargets scans read-only/data tables referenced by constant
// addresses in ir for pointer-aligned function pointers pointing into
// execRegions (e.g. callback dispatch tables in .rdata/.data). Including these
// functions in the bundle lets __reify_relocate_data rewrite the table entries
// to valid C function pointers.
func dataTableCodeTargets(ir *core.LowIR, artifact *core.Artifact, fnStarts map[uint64]bool, execRegions []core.Region) []bundleCallTarget {
	if ir == nil || artifact == nil || artifact.Image == nil || len(execRegions) == 0 {
		return nil
	}
	ptrSize := uint64(artifact.Target.Bits / 8)
	if ptrSize != 4 && ptrSize != 8 {
		ptrSize = 8
	}
	var order binary.ByteOrder = binary.LittleEndian
	if artifact.Target.ByteOrder == core.BigEndian {
		order = binary.BigEndian
	}
	readPtr := func(addr uint64) (uint64, bool) {
		region, err := artifact.RegionAt(addr, ptrSize)
		if err != nil {
			return 0, false
		}
		raw, err := artifact.Reader.Bytes(region.Offset, ptrSize)
		if err != nil || uint64(len(raw)) < ptrSize {
			return 0, false
		}
		if ptrSize == 8 {
			return order.Uint64(raw), true
		}
		return uint64(order.Uint32(raw)), true
	}
	var dataRefs []uint64
	seenRef := make(map[uint64]bool)
	ptrBits := uint16(artifact.Target.Bits)
	isExec := strings.EqualFold(artifact.Image.ObjectType, "ET_EXEC")
	addDataRef := func(addr uint64) {
		if addr == 0 || seenRef[addr] || inExecRegions(addr, execRegions) {
			return
		}
		sec, secOK := artifact.Image.SectionAt(addr)
		if !secOK || sec.VirtualAddress == 0 || isNonUserBundleSection(sec.Name) {
			return
		}
		if _, err := artifact.RegionAt(addr, ptrSize); err != nil {
			return
		}
		seenRef[addr] = true
		dataRefs = append(dataRefs, addr)
	}
	for _, fn := range ir.Functions {
		for _, blk := range fn.Blocks {
			valConst := make(map[core.ValueID]uint64)
			regConst := make(map[string]uint64)
			resolveOp := func(op core.Operand) (uint64, bool) {
				switch op.Kind {
				case core.OperandConstant:
					if len(op.Literal) == 0 {
						return 0, false
					}
					return bundleLiteralUint64(op.Literal), true
				case core.OperandValue:
					v, ok := valConst[op.Value]
					return v, ok
				}
				return 0, false
			}
			for _, inst := range blk.Instructions {
				for _, op := range inst.Operands {
					if op.Kind != core.OperandConstant || len(op.Literal) == 0 {
						continue
					}
					addr := bundleLiteralUint64(op.Literal)
					if addr == 0 || seenRef[addr] || inExecRegions(addr, execRegions) {
						continue
					}
					if op.Type.Kind == core.TypeInteger {
						if op.Type.Bits > 0 && op.Type.Bits < 32 {
							continue
						}
						if ptrBits == 64 && !isExec && (op.Type.Bits < 64 || addr < 0x100000) {
							continue
						}
					}
					addDataRef(addr)
				}
				// Fold intra-block PC-relative pointer pairs (RISC-V AUIPC+ADDI,
				// ARM64 ADRP+ADD/LDR, ARM MOVW+MOVT, LoongArch PCADDU12I+ADDI, etc.)
				// so static structs in .data (e.g. musl FILE/stdout, vtables, callback
				// tables) are discovered even when constructed in two instructions.
				switch inst.Kind {
				case core.OpConstant:
					if len(inst.Results) > 0 && len(inst.Operands) > 0 {
						if v, ok := resolveOp(inst.Operands[0]); ok {
							valConst[inst.Results[0].ID] = v
						}
					}
				case core.OpCopy, core.OpZeroExtend, core.OpSignExtend, core.OpTruncate:
					if len(inst.Results) > 0 && len(inst.Operands) > 0 {
						if v, ok := resolveOp(inst.Operands[0]); ok {
							valConst[inst.Results[0].ID] = v
						}
					}
				case core.OpWriteRegister:
					if len(inst.Operands) >= 2 && inst.Operands[0].Kind == core.OperandRegister {
						if v, ok := resolveOp(inst.Operands[1]); ok {
							regConst[inst.Operands[0].Name] = v
						} else {
							delete(regConst, inst.Operands[0].Name)
						}
					}
				case core.OpReadRegister:
					if len(inst.Results) > 0 && len(inst.Operands) > 0 && inst.Operands[0].Kind == core.OperandRegister {
						if v, ok := regConst[inst.Operands[0].Name]; ok {
							valConst[inst.Results[0].ID] = v
						}
					}
				case core.OpAdd, core.OpSub, core.OpOr:
					if len(inst.Results) > 0 && len(inst.Operands) >= 2 {
						v0, ok0 := resolveOp(inst.Operands[0])
						v1, ok1 := resolveOp(inst.Operands[1])
						if ok0 && ok1 {
							var res uint64
							switch inst.Kind {
							case core.OpAdd:
								res = v0 + v1
							case core.OpSub:
								res = v0 - v1
							case core.OpOr:
								res = v0 | v1
							}
							valConst[inst.Results[0].ID] = res
							addDataRef(res)
						}
					}
				case core.OpLoad:
					if len(inst.Operands) > 0 {
						if slotAddr, ok := resolveOp(inst.Operands[0]); ok {
							addDataRef(slotAddr)
							if len(inst.Results) > 0 {
								if ptrVal, ok := readPtr(slotAddr); ok && ptrVal != 0 {
									valConst[inst.Results[0].ID] = ptrVal
									addDataRef(ptrVal)
								}
							}
						}
					}
				case core.OpCall:
					clear(regConst)
				}
			}
		}
	}
	if len(dataRefs) == 0 {
		return nil
	}
	discoveredFnStarts := artifact.Hints != nil && len(artifact.Hints.FunctionStarts) > 0
	ensureFnStarts := func() {
		if discoveredFnStarts {
			return
		}
		discoveredFnStarts = true
		if discoverer, ok := artifact.Parser.(core.BoundaryDiscoverer); ok && artifact.Reader != nil {
			var bHints core.BoundaryHints
			if artifact.Hints != nil {
				bHints = *artifact.Hints
			}
			if len(bHints.ExecSections) == 0 {
				bHints.ExecSections = execRegions
			}
			if bHints.ByteOrder == "" {
				bHints.ByteOrder = artifact.Target.ByteOrder
			}
			if bRes, err := discoverer.DiscoverBoundaries(artifact.Reader, bHints, artifact.Image); err == nil {
				for _, b := range bRes.Functions {
					if b.Address != 0 {
						fnStarts[b.Address] = true
					}
				}
			}
		}
	}
	var out []bundleCallTarget
	seenTarget := make(map[uint64]bool)
	const maxTableBytes = uint64(256)
	for idx := 0; idx < len(dataRefs); idx++ {
		base := dataRefs[idx]
		sec, secOK := artifact.Image.SectionAt(base)
		if !secOK || sec.VirtualAddress == 0 || isNonUserBundleSection(sec.Name) {
			continue
		}
		limit := maxTableBytes
		if secEnd := sec.VirtualAddress + sec.MemorySize; secEnd > base && secEnd-base < limit {
			limit = secEnd - base
		}
		if limit < ptrSize {
			continue
		}
		// First check explicit loader relocations (PE .reloc, ELF .rela.*).
		foundReloc := false
		for _, r := range artifact.Image.RelocationsInRange(base, base+limit) {
			if (r.Address-base)%ptrSize != 0 {
				continue
			}
			target := r.Value
			if target == 0 {
				if v, ok := readPtr(r.Address); ok {
					target = v
				}
			}
			if target == 0 {
				continue
			}
			foundReloc = true
			if artifact.Target.Architecture == core.ArchARM {
				target &^= 1
			}
			if !inExecRegions(target, execRegions) {
				if !seenRef[target] && len(dataRefs) < 64 {
					if sec2, ok2 := artifact.Image.SectionAt(target); ok2 && sec2.VirtualAddress != 0 && !isNonUserBundleSection(sec2.Name) {
						seenRef[target] = true
						dataRefs = append(dataRefs, target)
					}
				}
				continue
			}
			if !seenTarget[target] {
				seenTarget[target] = true
				out = append(out, bundleCallTarget{addr: target})
			}
		}
		if foundReloc {
			continue
		}
		// Fallback for non-PIE/static binaries without data relocations: scan
		// pointer-aligned slots within base..base+limit whose targets are known
		// function starts in executable sections (do not break on non-pointer fields
		// such as musl FILE flags at offset 0).
		ensureFnStarts()
		for off := uint64(0); off+ptrSize <= limit; off += ptrSize {
			v, ok := readPtr(base + off)
			if !ok {
				break
			}
			if v == 0 {
				continue
			}
			codeV := v
			if artifact.Target.Architecture == core.ArchARM {
				codeV &^= 1
			}
			if !inExecRegions(codeV, execRegions) {
				if !seenRef[v] && len(dataRefs) < 64 {
					if sec2, ok2 := artifact.Image.SectionAt(v); ok2 && sec2.VirtualAddress != 0 && !isNonUserBundleSection(sec2.Name) {
						seenRef[v] = true
						dataRefs = append(dataRefs, v)
					}
				}
				continue
			}
			if !fnStarts[codeV] {
				continue
			}
			if !seenTarget[codeV] {
				seenTarget[codeV] = true
				out = append(out, bundleCallTarget{addr: codeV})
			}
		}
	}
	return out
}

func isImportJumpThunk(fn core.Function) bool {
	if fn.Boundary == core.BoundaryPLT {
		return true
	}
	if fn.MachineInstructions <= 1 && len(fn.Blocks) == 1 {
		blk := fn.Blocks[0]
		if len(blk.Instructions) > 0 {
			last := blk.Instructions[len(blk.Instructions)-1]
			if last.Kind == core.OpJump && len(last.Targets) == 0 && len(last.Operands) > 0 && last.Operands[0].Kind == core.OperandValue {
				return true
			}
		}
	}
	return false
}

// expandBundleCallees transitively appends all direct internal callees and
// tail-call targets to parsed.IR so single-function pseudo-C output is
// self-contained and linkable without external stubs for internal helpers.
func isStaticCRTRuntimeName(name string) bool {
	if name == "" {
		return false
	}
	base := strings.TrimPrefix(name, "_")
	switch name {
	case "_start", "_start_c", "__start", "start",
		"__libc_start_main", "__libc_start_init", "__init_libc",
		"__libc_csu_init", "__libc_csu_fini",
		"__do_global_dtors_aux", "__do_global_ctors_aux", "frame_dummy",
		"register_tm_clones", "deregister_tm_clones",
		"_init", "_fini", "__cxa_atexit", "__cxa_finalize", "atexit",
		"__stack_chk_fail", "__stack_chk_fail_local",
		"___chkstk_ms", "__chkstk_ms", "__chkstk", "_chkstk",
		"__main", "__tmainCRTStartup", "mainCRTStartup", "WinMainCRTStartup",
		"__gcc_register_frame", "__gcc_deregister_frame",
		"_pei386_runtime_relocator", "__do_pseudo_reloc",
		"_gnu_exception_handler", "_matherr", "pre_c_init", "pre_cpp_init",
		"__report_gsfailure", "__security_init_cookie", "__security_check_cookie",
		"__mingw_CRTStartup", "__mingw_invalidParameterHandler",
		"__dyn_tls_init", "__dyn_tls_init_callback", "__tlregdtor":
		return true
	}
	if strings.HasPrefix(name, "_dl_") ||
		strings.HasPrefix(name, "__dls") ||
		strings.HasPrefix(name, "__mingw_") ||
		strings.HasPrefix(name, "__crt_") ||
		strings.HasPrefix(name, "__scrt_") ||
		strings.HasPrefix(base, "mingw_") {
		return true
	}
	return false
}

func expandBundleCallees(ctx context.Context, artifact *core.Artifact, parsed *asm2lowir.Result) error {
	if parsed == nil || parsed.IR == nil || artifact == nil || artifact.Image == nil {
		return nil
	}
	seenName := make(map[string]bool)
	seenAddr := make(map[uint64]bool)
	for _, fn := range parsed.IR.Functions {
		if fn.Name != "" {
			seenName[fn.Name] = true
		}
		if fn.Address != 0 {
			seenAddr[fn.Address] = true
			seenName[fmt.Sprintf("sub_0x%x", fn.Address)] = true
		}
	}
	fnStarts := make(map[uint64]bool)
	for _, b := range parsed.Boundaries {
		if b.Address != 0 {
			fnStarts[b.Address] = true
		}
	}
	var execRegions []core.Region
	if artifact.Hints != nil {
		execRegions = append(execRegions, artifact.Hints.ExecSections...)
		for _, addr := range artifact.Hints.FunctionStarts {
			if addr != 0 {
				fnStarts[addr] = true
			}
		}
	}
	if len(execRegions) == 0 && artifact.Image != nil {
		for _, sec := range artifact.Image.Sections {
			if sec.FileSize == 0 || sec.VirtualAddress == 0 {
				continue
			}
			if _, err := artifact.ExecutableRegionAt(sec.VirtualAddress, 1); err == nil {
				execRegions = append(execRegions, core.Region{
					Address: sec.VirtualAddress,
					Offset:  sec.FileOffset,
					Size:    sec.FileSize,
				})
			}
		}
	}
	for _, sym := range artifact.Image.Symbols {
		if !sym.Imported && sym.Address != 0 && (sym.Kind == "" || sym.Kind == symbol.SymbolFunction) {
			fnStarts[sym.Address] = true
		}
	}
	type queueItem struct {
		target bundleCallTarget
		depth  int
	}
	var queue []queueItem
	for _, t := range directCallAndTailTargets(parsed.IR, artifact, fnStarts, execRegions) {
		queue = append(queue, queueItem{target: t, depth: 1})
	}
	for _, t := range dataTableCodeTargets(parsed.IR, artifact, fnStarts, execRegions) {
		queue = append(queue, queueItem{target: t, depth: 1})
	}
	var (
		allBoundaries   []core.FunctionBoundary
		byBoundaryAddr  map[uint64]int
		byBoundaryName  map[string]int
		boundariesReady bool
	)
	if len(queue) > 0 {
		if bounds, _, discErr := asm2lowir.DiscoverContext(ctx, artifact, asm2lowir.WithAll()); discErr == nil && len(bounds) > 0 {
			allBoundaries = bounds
			byBoundaryAddr = make(map[uint64]int, len(bounds))
			byBoundaryName = make(map[string]int, len(bounds))
			for i, b := range bounds {
				if b.Address != 0 {
					if _, exists := byBoundaryAddr[b.Address]; !exists {
						byBoundaryAddr[b.Address] = i
					}
					fnStarts[b.Address] = true
				}
				if b.Name != "" {
					if _, exists := byBoundaryName[b.Name]; !exists {
						byBoundaryName[b.Name] = i
					}
				}
			}
			boundariesReady = true
		}
	}
	included := 0
	for len(queue) > 0 && included < maxBundleCalleeFunctions {
		item := queue[0]
		queue = queue[1:]
		if item.depth > maxBundleCalleeDepth {
			continue
		}
		name := item.target.name
		addr := item.target.addr
		if addr != 0 {
			if artifact.Target.Architecture == core.ArchARM {
				addr &^= 1
			}
			if seenAddr[addr] {
				continue
			}
			if sym, ok := artifact.Image.SymbolAt(addr); ok && sym.Address == addr {
				if sym.Imported {
					seenAddr[addr] = true
					continue
				}
				if sym.Name != "" && !strings.HasPrefix(sym.Name, "$") {
					name = sym.Name
				}
			}
			if name == "" {
				name = fmt.Sprintf("sub_0x%x", addr)
			}
		}
		if name == "" || seenName[name] || isStaticCRTRuntimeName(name) {
			continue
		}
		if sym, ok := artifact.Image.SymbolByName(name); ok {
			if sym.Imported || sym.Address == 0 {
				seenName[name] = true
				continue
			}
			if addr == 0 {
				addr = sym.Address
			}
		}
		if addr != 0 && seenAddr[addr] {
			seenName[name] = true
			continue
		}
		seenName[name] = true
		if addr != 0 {
			seenAddr[addr] = true
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		var (
			callee *asm2lowir.Result
			err    error
		)
		if boundariesReady {
			bIdx := -1
			if addr != 0 {
				if idx, ok := byBoundaryAddr[addr]; ok {
					bIdx = idx
				}
			}
			if bIdx < 0 && name != "" {
				if idx, ok := byBoundaryName[name]; ok {
					bIdx = idx
				}
			}
			if bIdx >= 0 {
				callee, err = asm2lowir.ParseBatch(ctx, artifact, allBoundaries, bIdx, bIdx+1, 1, asm2lowir.WithSkipInstructionBytes())
			}
		}
		if callee == nil && err == nil {
			callee, err = asm2lowir.Parse(ctx, artifact, asm2lowir.WithFunction(name), asm2lowir.WithSkipInstructionBytes())
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			continue
		}
		if callee == nil || callee.IR == nil || len(callee.IR.Functions) == 0 {
			continue
		}
		fn := callee.IR.Functions[0]
		if isImportJumpThunk(fn) || isStaticCRTRuntimeName(fn.Name) {
			continue
		}
		if fn.Address != 0 {
			seenAddr[fn.Address] = true
			seenName[fmt.Sprintf("sub_0x%x", fn.Address)] = true
		}
		if fn.Name != "" {
			seenName[fn.Name] = true
		}
		mergeLowIR(parsed.IR, callee.IR)
		included++
		if item.depth < maxBundleCalleeDepth {
			for _, nested := range directCallAndTailTargets(callee.IR, artifact, fnStarts, execRegions) {
				queue = append(queue, queueItem{target: nested, depth: item.depth + 1})
			}
			for _, nested := range dataTableCodeTargets(callee.IR, artifact, fnStarts, execRegions) {
				queue = append(queue, queueItem{target: nested, depth: item.depth + 1})
			}
		}
	}
	return nil
}

func callTargetNames(ir *core.LowIR) []string {
	var names []string
	for _, function := range ir.Functions {
		for _, block := range function.Blocks {
			for _, instruction := range block.Instructions {
				if instruction.Kind != core.OpCall || len(instruction.Operands) == 0 {
					continue
				}
				// Only the first operand is the callee. A constant argument
				// must never become a synthetic function target.
				operand := instruction.Operands[0]
				if operand.Kind == core.OperandSymbol && operand.Name != "" {
					names = append(names, operand.Name)
				}
			}
		}
	}
	return names
}

// mergeLowIR renumbers the appended function, block and value IDs so the
// resulting program has one global ID space.
func mergeLowIR(dst, src *core.LowIR) {
	if dst == nil || src == nil {
		return
	}
	functionBase := uint64(dst.MaxFunctionID)
	blockBase := uint64(dst.MaxBlockID)
	valueBase := uint64(dst.MaxValueID)
	if functionBase == 0 && blockBase == 0 && valueBase == 0 && len(dst.Functions) > 0 {
		for _, function := range dst.Functions {
			if uint64(function.ID) > functionBase {
				functionBase = uint64(function.ID)
			}
			for _, block := range function.Blocks {
				if uint64(block.ID) > blockBase {
					blockBase = uint64(block.ID)
				}
				for _, instruction := range block.Instructions {
					for _, result := range instruction.Results {
						if uint64(result.ID) > valueBase {
							valueBase = uint64(result.ID)
						}
					}
					for _, operand := range instruction.Operands {
						if operand.Kind == core.OperandValue && uint64(operand.Value) > valueBase {
							valueBase = uint64(operand.Value)
						}
					}
				}
			}
		}
	}
	newFuncMax := functionBase
	newBlockMax := blockBase
	newValueMax := valueBase
	for index := range src.Functions {
		function := src.Functions[index]
		function.ID += core.FunctionID(functionBase)
		if uint64(function.ID) > newFuncMax {
			newFuncMax = uint64(function.ID)
		}
		if len(function.Blocks) > 0 {
			blocksCopy := make([]core.Block, len(function.Blocks))
			for blockIndex := range function.Blocks {
				block := function.Blocks[blockIndex]
				block.ID += core.BlockID(blockBase)
				if uint64(block.ID) > newBlockMax {
					newBlockMax = uint64(block.ID)
				}
				if len(block.Instructions) > 0 {
					instsCopy := make([]core.Instruction, len(block.Instructions))
					for instructionIndex := range block.Instructions {
						instruction := block.Instructions[instructionIndex]
						if len(instruction.Targets) > 0 {
							targets := make([]core.BlockID, len(instruction.Targets))
							for targetIndex, tid := range instruction.Targets {
								targets[targetIndex] = tid + core.BlockID(blockBase)
							}
							instruction.Targets = targets
						}
						if len(instruction.BranchSlots) > 0 {
							slots := make([]core.BranchSlot, len(instruction.BranchSlots))
							for slotIndex, slot := range instruction.BranchSlots {
								if slot.Kind == core.BranchSlotLocal && slot.Block != 0 {
									slot.Block += core.BlockID(blockBase)
								}
								slots[slotIndex] = slot
							}
							instruction.BranchSlots = slots
						}
						if len(instruction.Operands) > 0 {
							operands := make([]core.Operand, len(instruction.Operands))
							for operandIndex, op := range instruction.Operands {
								if op.Kind == core.OperandValue {
									op.Value += core.ValueID(valueBase)
									if uint64(op.Value) > newValueMax {
										newValueMax = uint64(op.Value)
									}
								}
								operands[operandIndex] = op
							}
							instruction.Operands = operands
						}
						if len(instruction.Results) > 0 {
							results := make([]core.Value, len(instruction.Results))
							for resultIndex, res := range instruction.Results {
								res.ID += core.ValueID(valueBase)
								if uint64(res.ID) > newValueMax {
									newValueMax = uint64(res.ID)
								}
								results[resultIndex] = res
							}
							instruction.Results = results
						}
						instsCopy[instructionIndex] = instruction
					}
					block.Instructions = instsCopy
				}
				blocksCopy[blockIndex] = block
			}
			function.Blocks = blocksCopy
		}
		dst.Functions = append(dst.Functions, function)
	}
	dst.MaxFunctionID = core.FunctionID(newFuncMax)
	dst.MaxBlockID = core.BlockID(newBlockMax)
	dst.MaxValueID = core.ValueID(newValueMax)
}

// frameCallTargets lists callees that receive a frame-derived argument. The
// callee can then expose the caller's stack aggregate through its parameter;
// heap-only callees add unrelated types and are left out of a focused scan.
// canonicalRegister folds the width aliases of one x86 register into a single
// name. A value written to %eax is read back from %rax; without this step the
// absolute address is lost at the width change.
func canonicalRegister(name string) string {
	name = strings.ToLower(strings.TrimPrefix(name, "%"))
	switch name {
	case "eax", "ax", "al", "ah":
		return "rax"
	case "ebx", "bx", "bl", "bh":
		return "rbx"
	case "ecx", "cx", "cl", "ch":
		return "rcx"
	case "edx", "dx", "dl", "dh":
		return "rdx"
	case "esi", "si", "sil":
		return "rsi"
	case "edi", "di", "dil":
		return "rdi"
	case "ebp", "bp", "bpl":
		return "rbp"
	case "esp", "sp", "spl":
		return "rsp"
	}
	if len(name) >= 3 && name[0] == 'r' && name[1] >= '0' && name[1] <= '9' {
		switch name[len(name)-1] {
		case 'd', 'w', 'b':
			return name[:len(name)-1]
		}
	}
	return name
}

// absoluteCallTargets returns the direct callees that receive an absolute
// address in an argument register. A caller passes `g_one` to a setter this
// way; the callee writes through the parameter, so it has no absolute store of
// its own.
func absoluteCallTargets(ir *core.LowIR) []string {
	if ir == nil {
		return nil
	}
	argumentRegisters := ir.Registers.Arguments
	if len(argumentRegisters) == 0 {
		argumentRegisters = []string{"rdi", "rsi", "rdx", "rcx", "r8", "r9", "x0", "x1", "x2", "x3", "x4", "x5", "x6", "x7"}
	}
	var names []string
	for _, function := range ir.Functions {
		known := make(map[core.ValueID]uint64)
		registers := make(map[string]uint64)
		valueOf := func(operand core.Operand) (uint64, bool) {
			switch operand.Kind {
			case core.OperandConstant:
				return uint64(literalInt64(operand.Literal)), true
			case core.OperandValue:
				value, ok := known[operand.Value]
				return value, ok
			}
			return 0, false
		}
		for _, block := range function.Blocks {
			for _, instruction := range block.Instructions {
				switch instruction.Kind {
				case core.OpConstant:
					if len(instruction.Operands) == 1 && len(instruction.Results) == 1 {
						known[instruction.Results[0].ID] = uint64(literalInt64(instruction.Operands[0].Literal))
					}
				case core.OpCopy, core.OpZeroExtend, core.OpSignExtend, core.OpTruncate:
					if len(instruction.Operands) == 1 && len(instruction.Results) == 1 {
						if value, ok := valueOf(instruction.Operands[0]); ok {
							known[instruction.Results[0].ID] = value
						}
					}
				case core.OpReadRegister:
					if len(instruction.Operands) == 1 && len(instruction.Results) == 1 {
						if value, ok := registers[canonicalRegister(instruction.Operands[0].Name)]; ok {
							known[instruction.Results[0].ID] = value
						}
					}
				case core.OpWriteRegister:
					if len(instruction.Operands) == 2 && instruction.Operands[0].Kind == core.OperandRegister {
						name := canonicalRegister(instruction.Operands[0].Name)
						if value, ok := valueOf(instruction.Operands[1]); ok {
							registers[name] = value
						} else {
							delete(registers, name)
						}
					}
				case core.OpCall:
					frameArgument := false
					for _, register := range argumentRegisters {
						if value, ok := registers[canonicalRegister(register)]; ok && value >= 0x1000 && value <= 1<<40 {
							frameArgument = true
							break
						}
					}
					if !frameArgument {
						continue
					}
					for _, operand := range instruction.Operands {
						if operand.Kind == core.OperandSymbol && operand.Name != "" {
							names = append(names, operand.Name)
						}
					}
				}
			}
		}
	}
	return names
}

// defaultArgumentRegisters is the fallback list a target with no register
// model uses. Every architecture the lifter knows names its own list, so this
// only keeps a partially built LowIR analyzable.
var defaultArgumentRegisters = []string{"rdi", "rsi", "rdx", "rcx", "r8", "r9", "x0", "x1", "x2", "x3", "x4", "x5", "x6", "x7"}

func argumentRegisterNames(ir *core.LowIR) []string {
	if ir == nil || len(ir.Registers.Arguments) == 0 {
		return defaultArgumentRegisters
	}
	return ir.Registers.Arguments
}

// argumentUse reports whether a callee body writes memory through one of the
// argument registers it received. Such a body owns a view of the caller's
// object even when the caller passes a heap pointer rather than a frame
// address. The analysis is local to the body, so it cannot tell whether the
// caller actually holds an aggregate; the recovery stage decides that.
func argumentUse(ir *core.LowIR) bool {
	if ir == nil {
		return false
	}
	registers := argumentRegisterNames(ir)
	for _, function := range ir.Functions {
		if storesThroughArgument(function, registers) {
			return true
		}
	}
	return false
}

// ownsAny reports whether a function received an owned object at any argument
// position.
func ownsAny(received []bool) bool {
	for _, owned := range received {
		if owned {
			return true
		}
	}
	return false
}

// markOwned records the argument positions a function receives owned objects
// at. The slice grows as later positions appear.
func markOwned(received []bool, positions []int) []bool {
	for _, position := range positions {
		if position < 0 {
			continue
		}
		for len(received) <= position {
			received = append(received, false)
		}
		received[position] = true
	}
	return received
}

// ownedArgumentCalls lists the callees this body passes an object it owns, by
// argument position. An owned value is a frame address, a global address, a
// value loaded from memory, an allocation result, or a parameter position the
// caller filled with such an object. A value that only comes from the body's
// own parameter is not owned there: the callee then observes the caller's view
// rather than a new object.
func ownedArgumentCalls(ir *core.LowIR, received []bool) map[string][]int {
	result := make(map[string][]int)
	if ir == nil {
		return result
	}
	registers := argumentRegisterNames(ir)
	for _, function := range ir.Functions {
		owned := argumentProvenance(function, registers, received)
		registerValues := make(map[string]core.ValueID)
		for _, block := range function.Blocks {
			for _, instruction := range block.Instructions {
				switch instruction.Kind {
				case core.OpWriteRegister:
					if len(instruction.Operands) < 2 || instruction.Operands[0].Kind != core.OperandRegister || instruction.Operands[1].Kind != core.OperandValue {
						continue
					}
					registerValues[canonicalRegister(instruction.Operands[0].Name)] = instruction.Operands[1].Value
				case core.OpCall:
					for position, name := range registers {
						value, ok := registerValues[canonicalRegister(name)]
						if !ok || !owned(value) {
							continue
						}
						for _, operand := range instruction.Operands {
							if operand.Kind != core.OperandSymbol || operand.Name == "" {
								continue
							}
							result[operand.Name] = appendUniquePosition(result[operand.Name], position)
						}
					}
				}
			}
		}
	}
	return result
}

func appendUniquePosition(positions []int, position int) []int {
	for _, existing := range positions {
		if existing == position {
			return positions
		}
	}
	return append(positions, position)
}

// argumentProvenance builds the predicate that says whether a value is an
// object the body owns.
func argumentProvenance(function core.Function, registers []string, received []bool) func(core.ValueID) bool {
	frame := frameDerivedValues(function)
	memory := memoryDerivedValues(function)
	constants := constantAddressValues(function)
	byPosition := make([]map[core.ValueID]bool, len(registers))
	for position, name := range registers {
		derived, _ := scanRegisterDerivation(function, []string{name}, false, nil)
		byPosition[position] = derived
	}
	return func(id core.ValueID) bool {
		if frame[id] || memory[id] || constants[id] {
			return true
		}
		for position, derived := range byPosition {
			if derived[id] && position < len(received) && received[position] {
				return true
			}
		}
		return false
	}
}

// memoryDerivedValues marks values that came out of memory or an allocation,
// including through copies, additions and width changes.
func memoryDerivedValues(function core.Function) map[core.ValueID]bool {
	derived := make(map[core.ValueID]bool)
	for _, block := range function.Blocks {
		for _, instruction := range block.Instructions {
			switch instruction.Kind {
			case core.OpLoad, core.OpCall:
				for _, result := range instruction.Results {
					derived[result.ID] = true
				}
			case core.OpAdd, core.OpSub, core.OpCopy, core.OpZeroExtend, core.OpSignExtend, core.OpTruncate:
				for _, operand := range instruction.Operands {
					if operand.Kind != core.OperandValue || !derived[operand.Value] {
						continue
					}
					for _, result := range instruction.Results {
						derived[result.ID] = true
					}
					break
				}
			}
		}
	}
	return derived
}

// constantAddressValues marks constants that name an absolute address. A small
// literal is a value, not an object.
func constantAddressValues(function core.Function) map[core.ValueID]bool {
	constants := make(map[core.ValueID]bool)
	for _, block := range function.Blocks {
		for _, instruction := range block.Instructions {
			if instruction.Kind != core.OpConstant || len(instruction.Operands) != 1 || len(instruction.Results) != 1 {
				continue
			}
			if value := uint64(literalInt64(instruction.Operands[0].Literal)); value >= 0x1000 && value <= 1<<40 {
				constants[instruction.Results[0].ID] = true
			}
		}
	}
	return constants
}

// forwardCall names one callee a body hands a derived value to, and the
// argument position it hands it in. Position is the index in the target's
// argument register list.
type forwardCall struct {
	target   string
	position int
}

// forwardCalls lists the calls a body makes with a value that came from one of
// its own argument registers.
func forwardCalls(ir *core.LowIR) []forwardCall {
	if ir == nil {
		return nil
	}
	registers := argumentRegisterNames(ir)
	var calls []forwardCall
	for _, function := range ir.Functions {
		scanRegisterDerivation(function, registers, false, func(instruction core.Instruction, holds map[string]bool) {
			var forwarded []int
			for position, name := range registers {
				if holds[canonicalRegister(name)] {
					forwarded = append(forwarded, position)
				}
			}
			if len(forwarded) == 0 {
				return
			}
			for _, operand := range instruction.Operands {
				if operand.Kind != core.OperandSymbol || operand.Name == "" {
					continue
				}
				for _, position := range forwarded {
					calls = append(calls, forwardCall{target: operand.Name, position: position})
				}
			}
		})
	}
	return calls
}

// forwardsToArgumentStore reports whether the body hands one of its parameters
// to a callee that stores through the same argument position. Only then does
// the forwarding body carry caller object evidence that would otherwise be
// lost. parsed caches the speculative parses so the expansion queue reuses them.
func forwardsToArgumentStore(ctx context.Context, artifact *core.Artifact, ir *core.LowIR, received []bool, parsed map[string]*asm2lowir.Result) bool {
	for _, call := range forwardCalls(ir) {
		if ctx.Err() != nil {
			return false
		}
		if call.position >= len(received) || !received[call.position] {
			continue
		}
		callee := parsed[call.target]
		if callee == nil {
			next, err := asm2lowir.Parse(ctx, artifact, asm2lowir.WithFunction(call.target))
			if err != nil || next == nil || next.IR == nil {
				if ctx.Err() != nil {
					return false
				}
				continue
			}
			parsed[call.target] = next
			callee = next
		}
		if callee.IR == nil {
			continue
		}
		positions := argumentRegisterNames(callee.IR)
		if call.position >= len(positions) {
			continue
		}
		for _, function := range callee.IR.Functions {
			if storesThroughArgumentAt(function, positions[call.position]) {
				return true
			}
		}
	}
	return false
}

func frameCallTargets(ir *core.LowIR) []string {
	argumentRegisters := argumentRegisterNames(ir)
	var names []string
	for _, function := range ir.Functions {
		derived := frameDerivedValues(function)
		registerValues := make(map[string]core.ValueID)
		for _, block := range function.Blocks {
			for _, instruction := range block.Instructions {
				switch instruction.Kind {
				case core.OpWriteRegister:
					if len(instruction.Operands) >= 2 && instruction.Operands[0].Kind == core.OperandRegister && instruction.Operands[1].Kind == core.OperandValue {
						registerValues[canonicalRegister(instruction.Operands[0].Name)] = instruction.Operands[1].Value
					}
				case core.OpCall:
					frameArgument := false
					for _, register := range argumentRegisters {
						if value, ok := registerValues[canonicalRegister(register)]; ok && derived[value] {
							frameArgument = true
							break
						}
					}
					if !frameArgument {
						continue
					}
					for _, operand := range instruction.Operands {
						if operand.Kind == core.OperandSymbol && operand.Name != "" {
							names = append(names, operand.Name)
						}
					}
				}
			}
		}
	}
	return names
}

// frameRegisterNames lists the registers that hold a frame address in the
// architectures the lifter supports: the stack pointer, the frame pointer and
// the link registers that save a call frame. The names are the ones parsers
// write into LowIR operands.
var frameRegisterNames = []string{"sp", "esp", "rsp", "bp", "ebp", "rbp", "fp", "s8", "x29", "r11", "r15", "x2", "x8", "r1", "r3", "r22"}

func isFrameRegister(name string) bool {
	for _, candidate := range frameRegisterNames {
		if candidate == name {
			return true
		}
	}
	return false
}

func frameDerivedValues(function core.Function) map[core.ValueID]bool {
	derived, _ := scanRegisterDerivation(function, frameRegisterNames, true, nil)
	return derived
}

// scanRegisterDerivation follows values that come from one register set. A
// value stays derived through copies, width changes, addition and a spill into
// a frame slot. storesThrough reports a memory write whose address is derived,
// and passesThrough reports a call that hands a derived value to another
// function. When frameBase is set the frame registers themselves are the base
// address of the body's own frame; otherwise they are ordinary registers.
func scanRegisterDerivation(function core.Function, sources []string, frameBase bool, onCall func(core.Instruction, map[string]bool)) (map[core.ValueID]bool, bool) {
	derived := make(map[core.ValueID]bool)
	registerDerived := make(map[string]bool)
	// slotOf names the frame offset an address value denotes. A spill writes a
	// frame pointer to a slot; a later load from the same slot recovers it.
	slotOf := make(map[core.ValueID]int64)
	constOf := make(map[core.ValueID]int64)
	derivedSlots := make(map[int64]bool)
	source := make(map[string]bool, len(sources))
	for _, name := range sources {
		source[canonicalRegister(name)] = true
	}
	storesThrough := false
	setSlot := func(instruction core.Instruction, slot int64) {
		for _, result := range instruction.Results {
			slotOf[result.ID] = slot
		}
	}
	for _, block := range function.Blocks {
		for _, instruction := range block.Instructions {
			switch instruction.Kind {
			case core.OpConstant:
				if len(instruction.Operands) == 1 && len(instruction.Results) == 1 {
					constOf[instruction.Results[0].ID] = literalInt64(instruction.Operands[0].Literal)
				}
			case core.OpReadRegister:
				if len(instruction.Operands) == 0 {
					continue
				}
				name := canonicalRegister(instruction.Operands[0].Name)
				derivedRegister := source[name]
				if registerDerived[name] {
					derivedRegister = true
				}
				if derivedRegister {
					for _, result := range instruction.Results {
						derived[result.ID] = true
					}
				}
				// The frame base stays a slot anchor even when only the
				// argument registers are the sources: a callee spills its
				// argument there and reloads it before the store.
				if isFrameRegister(name) && (frameBase || !derivedRegister) {
					setSlot(instruction, 0)
				}
			case core.OpWriteRegister:
				if len(instruction.Operands) < 2 || instruction.Operands[0].Kind != core.OperandRegister || instruction.Operands[1].Kind != core.OperandValue {
					continue
				}
				name := canonicalRegister(instruction.Operands[0].Name)
				registerDerived[name] = derived[instruction.Operands[1].Value]
			case core.OpAdd, core.OpSub, core.OpCopy, core.OpZeroExtend, core.OpSignExtend, core.OpTruncate:
				hasDerived := false
				for _, operand := range instruction.Operands {
					if operand.Kind == core.OperandValue && derived[operand.Value] {
						hasDerived = true
						break
					}
				}
				if hasDerived {
					for _, result := range instruction.Results {
						derived[result.ID] = true
					}
				}
				if len(instruction.Operands) == 1 && len(instruction.Results) == 1 {
					value := instruction.Operands[0].Value
					if slot, ok := slotOf[value]; ok {
						setSlot(instruction, slot)
					}
					if constant, ok := constOf[value]; ok {
						constOf[instruction.Results[0].ID] = constant
					}
				}
				if (instruction.Kind == core.OpAdd || instruction.Kind == core.OpSub) && len(instruction.Operands) == 2 {
					left, right := instruction.Operands[0].Value, instruction.Operands[1].Value
					if slot, ok := slotOf[left]; ok {
						if constant, ok := constOf[right]; ok {
							if instruction.Kind == core.OpSub {
								constant = -constant
							}
							setSlot(instruction, slot+constant)
						}
					} else if instruction.Kind == core.OpAdd {
						if slot, ok := slotOf[right]; ok {
							if constant, ok := constOf[left]; ok {
								setSlot(instruction, slot+constant)
							}
						}
					}
				}
			case core.OpStore:
				if len(instruction.Operands) >= 2 && derived[instruction.Operands[1].Value] {
					if slot, ok := slotOf[instruction.Operands[0].Value]; ok {
						derivedSlots[slot] = true
					}
				}
				if len(instruction.Operands) >= 1 && instruction.Operands[0].Kind == core.OperandValue && derived[instruction.Operands[0].Value] {
					storesThrough = true
				}
			case core.OpCall:
				if onCall != nil {
					onCall(instruction, registerDerived)
				}
			case core.OpLoad:
				if len(instruction.Operands) == 0 {
					continue
				}
				if slot, ok := slotOf[instruction.Operands[0].Value]; ok && derivedSlots[slot] {
					for _, result := range instruction.Results {
						derived[result.ID] = true
					}
				}
			}
		}
	}
	return derived, storesThrough
}

// storesThroughArgument reports a store whose address comes from any of the
// listed registers.
func storesThroughArgument(function core.Function, registers []string) bool {
	return scanStoresThrough(function, registers, true)
}

// storesThroughArgumentAt reports a store whose address comes from one
// argument register position.
func storesThroughArgumentAt(function core.Function, register string) bool {
	return scanStoresThrough(function, []string{register}, false)
}

// scanStoresThrough runs the register derivation scan and reports its store
// result. anySet keeps every source register; otherwise only one is followed.
func scanStoresThrough(function core.Function, registers []string, anySet bool) bool {
	sources := registers
	if !anySet {
		sources = registers[:1]
	}
	_, stores := scanRegisterDerivation(function, sources, false, nil)
	return stores
}

// literalInt64 reads a constant literal. The parser stores it as up to eight
// little-endian bytes, the same encoding the converter uses.
func literalInt64(literal []byte) int64 {
	var buffer [8]byte
	copy(buffer[:], literal)
	return int64(binary.LittleEndian.Uint64(buffer[:]))
}

// collectCallers lists direct call sites without decoding the caller bodies.
// A focused lift must stay one function; a caller is metadata, not a second
// parse. The call sites come from the decoder, not from a raw byte scan: an
// address-size prefixed call (67 e8) is still a call.
func collectCallers(ctx context.Context, artifact *core.Artifact, focus string) []RelatedFunction {
	var result []RelatedFunction
	seen := make(map[string]bool)
	for _, edge := range callerEdges(ctx, artifact, focus) {
		name := edge.CallerName
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		result = append(result, RelatedFunction{Address: edge.Caller, Name: name, Relation: "caller"})
	}
	return result
}

// callerEdges returns the decoded call sites that target focus. A parser that
// cannot scan references yields no edges; the caller treats callers as
// metadata, so a missing scan is not a lift failure.
func callerEdges(ctx context.Context, artifact *core.Artifact, focus string) []CallEdge {
	edges, err := CallGraph(ctx, artifact, CallGraphOptions{Focus: focus, Depth: 1, Reverse: true})
	if err != nil {
		return nil
	}
	return edges
}

// collectCallees lists the direct callees already named by the parsed body.
func collectCallees(artifact *core.Artifact, parsed *asm2lowir.Result) []RelatedFunction {
	if artifact == nil || parsed == nil || parsed.IR == nil {
		return nil
	}
	var result []RelatedFunction
	seen := make(map[string]bool)
	for _, name := range callTargetNames(parsed.IR) {
		if name == "" || seen[name] {
			continue
		}
		item, ok := relatedByName(artifact, name, "callee")
		if !ok {
			continue
		}
		seen[name] = true
		result = append(result, item)
	}
	return result
}

// collectClassScope lists class methods and related free functions without
// parsing them. RTTI supplies the base walk; a class without RTTI contributes
// only its own symbols.
func collectClassScope(artifact *core.Artifact, focus string, limit int, parsed *asm2lowir.Result) []RelatedFunction {
	if artifact == nil || artifact.Image == nil {
		return nil
	}
	class := symbol.ClassScope(focus)
	if class == "" {
		return nil
	}
	if limit <= 0 {
		limit = maxClassFunctions
	}
	wanted := map[string]bool{class: true}
	hierarchy := make(map[string][]core.ClassBase)
	frontier := []string{class}
	for depth := 0; depth < maxClassDepth && len(frontier) > 0; depth++ {
		var next []string
		for _, current := range frontier {
			for _, base := range structrecover.ClassBases(artifact, current) {
				if base.Class == "" || base.Class == current {
					continue
				}
				hierarchy[current] = appendClassBase(hierarchy[current], core.ClassBase{Class: base.Class, Offset: base.Offset})
				if wanted[base.Class] {
					continue
				}
				wanted[base.Class] = true
				next = append(next, base.Class)
			}
		}
		frontier = next
	}
	if parsed != nil && parsed.IR != nil {
		parsed.IR.ClassBases = hierarchy
	}
	knownClasses := symbol.KnownClassScopes(artifact.Image.Symbols)
	var result []RelatedFunction
	added := 0
	for _, entry := range artifact.Image.Symbols {
		if added >= limit {
			break
		}
		name := entry.Mangled
		if name == "" {
			name = entry.Name
		}
		if name == "" || entry.Address == 0 {
			continue
		}
		if entry.Kind != "" && entry.Kind != symbol.SymbolFunction {
			continue
		}
		if !wanted[symbol.ClassScope(name)] && !takesClassPointer(name, wanted, knownClasses) {
			continue
		}
		result = append(result, RelatedFunction{Address: entry.Address, Name: name, Relation: "class_method"})
		added++
	}
	return result
}

func relatedAtSite(artifact *core.Artifact, address uint64, relation string) (RelatedFunction, bool) {
	symbol, ok := artifact.Image.SymbolAt(address)
	if !ok || symbol.Address == 0 {
		return RelatedFunction{}, false
	}
	name := symbol.Mangled
	if name == "" {
		name = symbol.Name
	}
	if name == "" {
		name = fmt.Sprintf("sub_0x%x", symbol.Address)
	}
	return RelatedFunction{Address: symbol.Address, Name: name, Relation: relation}, true
}

func relatedByName(artifact *core.Artifact, name, relation string) (RelatedFunction, bool) {
	if artifact == nil || artifact.Image == nil {
		return RelatedFunction{}, false
	}
	entry, ok := artifact.Image.SymbolByName(name)
	if ok && entry.Address != 0 {
		return RelatedFunction{Address: entry.Address, Name: name, Relation: relation}, true
	}
	for _, candidate := range artifact.Image.Symbols {
		if candidate.Address == 0 {
			continue
		}
		if candidate.Name == name || candidate.Mangled == name {
			return RelatedFunction{Address: candidate.Address, Name: name, Relation: relation}, true
		}
	}
	return RelatedFunction{Name: name, Relation: relation}, true
}

// riscImmediateSplits finds constants that are only one half of a split
// immediate: RISC-V lui+addi, MIPS lui+addiu and PowerPC lis+addi write the
// high part to a register and add the low part on the next read. The half is
// never an address, even when it collides with a function start in a small
// static image; the combined value is returned instead.
func riscImmediateSplits(fn core.Function, constIDs map[core.ValueID]bool) (map[core.ValueID]bool, []uint64) {
	constValue := make(map[core.ValueID]uint64, len(constIDs))
	for _, blk := range fn.Blocks {
		for _, inst := range blk.Instructions {
			if inst.Kind == core.OpConstant && len(inst.Results) > 0 && len(inst.Operands) > 0 &&
				inst.Operands[0].Kind == core.OperandConstant {
				constValue[inst.Results[0].ID] = bundleSignedLiteral(inst.Operands[0])
			}
		}
	}
	half := make(map[core.ValueID]bool)
	var sums []uint64
	regConst := make(map[string]core.ValueID)
	readConst := make(map[core.ValueID]core.ValueID)
	derived := make(map[core.ValueID]uint64)
	immediate := func(op core.Operand) (uint64, bool) {
		switch op.Kind {
		case core.OperandConstant:
			return bundleSignedLiteral(op), true
		case core.OperandValue:
			if constIDs[op.Value] {
				v, ok := constValue[op.Value]
				return v, ok
			}
			if v, ok := derived[op.Value]; ok {
				return v, true
			}
		}
		return 0, false
	}
	for _, blk := range fn.Blocks {
		clear(regConst)
		for _, inst := range blk.Instructions {
			switch inst.Kind {
			case core.OpWriteRegister:
				if len(inst.Operands) < 2 || inst.Operands[0].Kind != core.OperandRegister {
					continue
				}
				name := inst.Operands[0].Name
				if src := inst.Operands[1]; src.Kind == core.OperandValue && constIDs[src.Value] {
					regConst[name] = src.Value
				} else {
					delete(regConst, name)
				}
			case core.OpReadRegister:
				if len(inst.Operands) > 0 && len(inst.Results) > 0 && inst.Operands[0].Kind == core.OperandRegister {
					if id, ok := regConst[inst.Operands[0].Name]; ok {
						readConst[inst.Results[0].ID] = id
					}
				}
			case core.OpTruncate, core.OpSignExtend, core.OpZeroExtend, core.OpCopy:
				// addiw/addiu read the high half through a 32-bit view.
				if len(inst.Operands) > 0 && len(inst.Results) > 0 && inst.Operands[0].Kind == core.OperandValue {
					if id, ok := readConst[inst.Operands[0].Value]; ok {
						readConst[inst.Results[0].ID] = id
					}
					if v, ok := immediate(inst.Operands[0]); ok {
						derived[inst.Results[0].ID] = v
					}
				}
			case core.OpAdd, core.OpSub, core.OpOr:
				if len(inst.Operands) != 2 {
					continue
				}
				for k := 0; k < 2; k++ {
					a, b := inst.Operands[k], inst.Operands[1-k]
					if a.Kind != core.OperandValue {
						continue
					}
					id, ok := readConst[a.Value]
					if !ok {
						continue
					}
					low, ok := immediate(b)
					if !ok {
						continue
					}
					high := constValue[id]
					half[id] = true
					switch inst.Kind {
					case core.OpAdd:
						sums = append(sums, high+low)
					case core.OpSub:
						if k == 0 {
							sums = append(sums, high-low)
						}
					default:
						sums = append(sums, high|low)
					}
					break
				}
			case core.OpCall:
				clear(regConst)
			}
		}
	}
	return half, sums
}

// bundleSignedLiteral reads a constant operand and sign-extends it from its
// encoded width, so a 32-bit -1367 adds correctly to a 64-bit high half.
func bundleSignedLiteral(op core.Operand) uint64 {
	value := bundleLiteralUint64(op.Literal)
	if n := len(op.Literal); n > 0 && n < 8 && op.Literal[n-1]&0x80 != 0 {
		value |= ^uint64(0) << (8 * uint(n))
	}
	return value
}
