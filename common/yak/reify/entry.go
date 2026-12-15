package reify

import (
	"context"
	"encoding/binary"
	"fmt"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/asm2lowir"
	sym "github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/reify/loader"
)

// Entry confidence levels. Exact means a symbol named the start routine, the
// transfer to it was a direct call or jump, and main came from one unambiguous
// argument-register write. Heuristic means the chain was inferred from an address
// or an ambiguous register write. Partial means the chain stopped without both a
// start routine and main.
const (
	EntryConfidenceExact     = "exact"
	EntryConfidenceHeuristic = "heuristic"
	EntryConfidencePartial   = "partial"
	EntryConfidenceUnknown   = "unknown"
)

// EntryStubMaxHops bounds how many forwarding stubs entry resolution follows.
// A compiler forwards the entry call through one stub; a longer chain is a
// loop or not a start routine, and the report says where it stopped.
const EntryStubMaxHops = 4

// entryStubWindow is how far a forwarding stub is decoded when no boundary
// starts at its target.
const entryStubWindow = 0x100

// EntryTransfer is one call or jump that moves the entry chain forward.
type EntryTransfer struct {
	Address uint64 `json:"address"`
	// CallTarget is the operand address. For an indirect call it is the GOT
	// slot the instruction reads, not the function the loader writes there.
	CallTarget     uint64 `json:"call_target,omitempty"`
	CallTargetName string `json:"call_target_name,omitempty"`
	// Kind is "call" or "jump". A stub forwards with a jump.
	Kind        string `json:"kind,omitempty"`
	Instruction string `json:"instruction,omitempty"`
	Symbol      bool   `json:"symbol,omitempty"`
}

// EntryStub is one forwarding function the chain went through before reaching
// the start routine. Source and Confidence say why the address was treated as a
// function, so a reader can weigh the inference.
type EntryStub struct {
	Address    uint64                  `json:"address"`
	Name       string                  `json:"name,omitempty"`
	Source     core.BoundarySource     `json:"source,omitempty"`
	Confidence core.BoundaryConfidence `json:"confidence,omitempty"`
	Transfer   EntryTransfer           `json:"transfer"`
}

// EntryMain is the main function candidate. Register and SetAt record the
// argument-register write it came from, so the claim is checkable.
type EntryMain struct {
	Address    uint64                  `json:"address"`
	Name       string                  `json:"name,omitempty"`
	Symbol     bool                    `json:"symbol"`
	Source     core.BoundarySource     `json:"source,omitempty"`
	Confidence core.BoundaryConfidence `json:"confidence,omitempty"`
	Register   string                  `json:"register"`
	SetAt      uint64                  `json:"set_at,omitempty"`
}

// EntryChain is the recovered entry-to-main path. Evidence lists every step in
// prose, and Stubs/StartMainCall carry the same steps as structured data.
type EntryChain struct {
	Entry         uint64            `json:"entry"`
	Main          *EntryMain        `json:"main,omitempty"`
	StartMainCall *EntryTransfer    `json:"start_main_call,omitempty"`
	Stubs         []EntryStub       `json:"stubs,omitempty"`
	Confidence    string            `json:"confidence"`
	Evidence      []string          `json:"evidence,omitempty"`
	Diagnostics   []core.Diagnostic `json:"diagnostics,omitempty"`
}

// ResolveEntry recovers the process entry path to main.
func ResolveEntry(ctx context.Context, path string) (*EntryChain, error) {
	artifact, err := loader.Default.OpenFileAs(ctx, path, core.FormatUnknown)
	if err != nil {
		return nil, err
	}
	defer func() { _ = artifact.Close() }()
	return ResolveEntryInArtifact(ctx, artifact)
}

// ResolveEntryInArtifact is ResolveEntry on an already-open image.
func ResolveEntryInArtifact(ctx context.Context, artifact *core.Artifact) (*EntryChain, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if artifact == nil || artifact.Image == nil {
		return nil, fmt.Errorf("entry: nil artifact")
	}
	if artifact.Image.Entry == nil || *artifact.Image.Entry == 0 {
		return &EntryChain{
			Confidence:  EntryConfidenceUnknown,
			Evidence:    []string{"the image does not record an entry address"},
			Diagnostics: []core.Diagnostic{{Code: "entry-missing", Message: "the image does not record an entry address"}},
		}, nil
	}
	entry := *artifact.Image.Entry
	if artifact.Target.Architecture == core.ArchARM {
		entry &^= 1
	}
	boundaries, _, err := asm2lowir.DiscoverContext(ctx, artifact, asm2lowir.WithAll())
	if err != nil {
		return nil, err
	}
	sort.Slice(boundaries, func(i, j int) bool { return boundaries[i].Address < boundaries[j].Address })
	chain := &EntryChain{Entry: entry}
	index := -1
	for i := range boundaries {
		boundary := boundaries[i]
		if boundary.Address == entry {
			index = i
			break
		}
		if boundary.Size > 0 && entry > boundary.Address && entry-boundary.Address < boundary.Size {
			index = i
		}
	}
	if index < 0 {
		chain.Confidence = EntryConfidencePartial
		chain.Evidence = append(chain.Evidence, fmt.Sprintf("entry 0x%x is not inside a recovered function", entry))
		chain.Diagnostics = append(chain.Diagnostics, core.Diagnostic{
			Code: "entry-not-a-function", Message: fmt.Sprintf("entry 0x%x is not inside a recovered function", entry),
		})
		return chain, nil
	}
	walker := &entryWalker{artifact: artifact, boundaries: boundaries, chain: chain}
	if err := walker.walk(ctx, index); err != nil {
		return nil, err
	}
	walker.finish()
	return chain, nil
}

// entryRegisterWrite is one write to the argument register that carries main.
type entryRegisterWrite struct {
	address uint64
	value   uint64
	ok      bool
	text    string
}

type entryTransfer struct {
	EntryTransfer
	target uint64
	name   string
}

type entryWalker struct {
	artifact   *core.Artifact
	boundaries []core.FunctionBoundary
	chain      *EntryChain
	register   string
	writes     []entryRegisterWrite
	argRegs    map[string]int
	stubArgs   map[string]bool
	// ambiguous counts writes that could not be resolved to one constant; the
	// main candidate then keeps the last resolved value and lowers confidence.
	ambiguous int
}

func (w *entryWalker) normalizeCodeAddr(address uint64) uint64 {
	if w.artifact != nil && w.artifact.Target.Architecture == core.ArchARM {
		return address &^ 1
	}
	return address
}

func (w *entryWalker) walk(ctx context.Context, index int) error {
	visited := make(map[int]bool)
	current := index
	var stub *EntryStub
	for hop := 0; ; hop++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if current < 0 || current >= len(w.boundaries) {
			w.stop("entry-transfer-unresolved", "the transfer target is outside the recovered functions")
			return nil
		}
		if visited[current] {
			w.stop("entry-stub-loop", fmt.Sprintf("the entry chain loops back to 0x%x", w.boundaries[current].Address))
			return nil
		}
		visited[current] = true
		boundary := w.boundaries[current]
		parsed, err := asm2lowir.ParseBatch(ctx, w.artifact, w.boundaries, current, current+1, core.FunctionID(hop+1))
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			w.stop("entry-parse-error", fmt.Sprintf("function at 0x%x could not be decoded: %v", boundary.Address, err))
			return nil
		}
		if parsed == nil || parsed.IR == nil || len(parsed.IR.Functions) == 0 {
			w.stop("entry-parse-empty", fmt.Sprintf("function at 0x%x returned no LowIR", boundary.Address))
			return nil
		}
		w.learnRegister(parsed.IR)
		transfer, ok := w.scanBody(parsed.IR, current)
		if !ok {
			w.stop("entry-no-transfer", fmt.Sprintf("function at 0x%x has no call or tail jump", boundary.Address))
			return nil
		}
		if stub != nil {
			// The parsed body belongs to the stub appended on the previous hop.
			stub.Transfer = transfer.EntryTransfer
		}
		if isStartMain(transfer.name) {
			w.chain.StartMainCall = &transfer.EntryTransfer
			w.appendEvidence(fmt.Sprintf("%s forwards to %s at 0x%x", entryFunctionLabel(w.chain.Entry, boundary), transfer.name, transfer.Address))
			return nil
		}
		// Stripped static libc (e.g. musl `_start -> _start_c -> __libc_start_main`)
		// has no symbol name on __libc_start_main. When a stub has populated arg0
		// with a distinct executable code address (user main) alongside other
		// start_main argument registers (argc/argv/_init/_fini), stop here so we
		// do not descend into __libc_start_main and clobber the main candidate.
		if transfer.name == "" && transfer.target != 0 && w.looksLikeStrippedStartMain(boundary.Address, transfer.target) {
			w.chain.StartMainCall = &transfer.EntryTransfer
			w.appendEvidence(fmt.Sprintf("%s forwards to stripped start routine 0x%x at 0x%x", entryFunctionLabel(w.chain.Entry, boundary), transfer.target, transfer.Address))
			return nil
		}
		if len(w.chain.Stubs) >= EntryStubMaxHops {
			w.stop("entry-stub-hop-limit", fmt.Sprintf("stub hop limit reached at 0x%x after %d hops", boundary.Address, EntryStubMaxHops))
			return nil
		}
		next := w.boundaryFor(transfer.target)
		if next < 0 {
			w.stop("entry-transfer-unresolved", fmt.Sprintf("the transfer at 0x%x targets 0x%x, which is not executable code", transfer.Address, transfer.target))
			return nil
		}
		nextBoundary := w.boundaries[next]
		w.chain.Stubs = append(w.chain.Stubs, EntryStub{
			Address: nextBoundary.Address, Name: nextBoundary.Name,
			Source: nextBoundary.Source, Confidence: nextBoundary.Confidence,
		})
		stub = &w.chain.Stubs[len(w.chain.Stubs)-1]
		w.appendEvidence(fmt.Sprintf("%s calls %s at 0x%x", entryFunctionLabel(w.chain.Entry, boundary), stubLabel(nextBoundary), transfer.Address))
		current = next
	}
}

// learnRegister takes the argument register that carries main from the parser's
// register model, so no architecture name is hard-coded here.
func (w *entryWalker) learnRegister(ir *core.LowIR) {
	if w.register != "" || len(ir.Registers.Arguments) == 0 {
		return
	}
	w.argRegs = make(map[string]int, len(ir.Registers.Arguments))
	for i, arg := range ir.Registers.Arguments {
		canon := strings.ToLower(strings.TrimSpace(arg))
		if alias, ok := ir.Registers.AliasOf(canon); ok {
			canon = strings.ToLower(strings.TrimSpace(alias.Name))
		}
		if canon != "" {
			w.argRegs[canon] = i
		}
	}
	argument := ir.Registers.Arguments[0]
	if alias, ok := ir.Registers.AliasOf(argument); ok {
		argument = alias.Name
	}
	w.register = strings.ToLower(strings.TrimSpace(argument))
}

func (w *entryWalker) looksLikeStrippedStartMain(curFuncAddr, targetAddr uint64) bool {
	if len(w.writes) == 0 || len(w.stubArgs) < 2 {
		return false
	}
	last := w.writes[len(w.writes)-1]
	if !last.ok || last.value == 0 {
		return false
	}
	cand := w.normalizeCodeAddr(last.value)
	if cand == 0 || cand == curFuncAddr || cand == w.chain.Entry || cand == targetAddr {
		return false
	}
	return entryExecutable(w.artifact, cand)
}

// entryBody is one parsed function flattened for the entry walk. A jump inside
// the decoded range carries block targets instead of an operand address, so the
// block table is part of the body.
type entryBody struct {
	instructions []*core.Instruction
	definitions  map[core.ValueID]*core.Instruction
	blocks       map[core.BlockID]uint64
}

// scanBody walks one function in address order, records writes of the main
// argument register, and returns the first transfer that leaves the function.
// An indirect transfer with no resolvable target is skipped: a runtime setup
// call is not the start routine, and the entry stub still ends with it.
func (w *entryWalker) scanBody(ir *core.LowIR, current int) (entryTransfer, bool) {
	body := &entryBody{definitions: make(map[core.ValueID]*core.Instruction), blocks: make(map[core.BlockID]uint64)}
	for functionIndex := range ir.Functions {
		function := &ir.Functions[functionIndex]
		for blockIndex := range function.Blocks {
			block := &function.Blocks[blockIndex]
			body.blocks[block.ID] = block.Address
			for instructionIndex := range block.Instructions {
				instruction := &block.Instructions[instructionIndex]
				for _, result := range instruction.Results {
					body.definitions[result.ID] = instruction
				}
				body.instructions = append(body.instructions, instruction)
			}
		}
	}
	sort.SliceStable(body.instructions, func(i, j int) bool { return body.instructions[i].Address < body.instructions[j].Address })
	regConst := make(map[string]uint64, 16)
	w.stubArgs = make(map[string]bool, 8)
	for _, instruction := range body.instructions {
		if instruction.Kind == core.OpWriteRegister {
			w.recordWrite(ir, instruction, body.definitions, regConst)
			continue
		}
		if instruction.Kind != core.OpCall && instruction.Kind != core.OpJump {
			continue
		}
		// A zero-width instruction is a block marker the lifter adds, not a
		// machine instruction the program can transfer through.
		if instruction.Size == 0 {
			continue
		}
		transfer, ok := w.resolveTransfer(ir, instruction, body, regConst)
		if !ok {
			continue
		}
		if w.internalTransfer(current, transfer) {
			continue
		}
		return transfer, true
	}
	return entryTransfer{}, false
}

func (w *entryWalker) recordWrite(ir *core.LowIR, instruction *core.Instruction, definitions map[core.ValueID]*core.Instruction, regConst map[string]uint64) {
	if len(instruction.Operands) < 2 || instruction.Operands[0].Kind != core.OperandRegister {
		return
	}
	canonical := strings.ToLower(strings.TrimSpace(instruction.Operands[0].Name))
	if alias, ok := ir.Registers.AliasOf(canonical); ok {
		canonical = strings.ToLower(strings.TrimSpace(alias.Name))
	}
	if canonical == "" {
		return
	}
	value, ok := w.constantOperand(ir, instruction.Operands[1], definitions, regConst, 0)
	if ok {
		regConst[canonical] = value
	} else {
		delete(regConst, canonical)
	}
	if _, isArg := w.argRegs[canonical]; isArg {
		w.stubArgs[canonical] = true
	}
	if canonical != w.register {
		return
	}
	write := entryRegisterWrite{address: instruction.Address, value: value, ok: ok}
	if ok {
		write.text = disassembleInstructionText(context.Background(), w.artifact, core.LocationOf(*instruction))
	} else {
		w.ambiguous++
	}
	w.writes = append(w.writes, write)
}

// resolveTransfer gives one call or jump an address and a name. A symbol operand
// carries a name but not an address, so the name is resolved to the symbol a
// loader recorded.
func (w *entryWalker) resolveTransfer(ir *core.LowIR, instruction *core.Instruction, body *entryBody, regConst map[string]uint64) (entryTransfer, bool) {
	transfer := entryTransfer{EntryTransfer: EntryTransfer{
		Address: instruction.Address,
		Kind:    map[core.Opcode]string{core.OpCall: "call", core.OpJump: "jump"}[instruction.Kind],
	}}
	transfer.Instruction = disassembleInstructionText(context.Background(), w.artifact, core.LocationOf(*instruction))
	if len(instruction.Operands) == 0 {
		// A jump to a block inside the decoded range carries its destination as
		// a block target. A switch with several targets is not a forwarding stub.
		if len(instruction.Targets) != 1 {
			return entryTransfer{}, false
		}
		address, ok := body.blocks[instruction.Targets[0]]
		if !ok {
			return entryTransfer{}, false
		}
		return w.namedTransfer(transfer, w.normalizeCodeAddr(address)), true
	}
	operand := instruction.Operands[0]
	if operand.Kind == core.OperandSymbol && operand.Name != "" {
		transfer.name = operand.Name
		transfer.Symbol = true
		transfer.CallTargetName = operand.Name
		transfer.CallTarget = w.normalizeCodeAddr(entrySymbolAddress(w.artifact, operand.Name))
		transfer.target = transfer.CallTarget
		return transfer, transfer.target != 0 || isStartMain(operand.Name)
	}
	address, ok := w.constantOperand(ir, operand, body.definitions, regConst, 0)
	if !ok {
		return entryTransfer{}, false
	}
	return w.namedTransfer(transfer, w.normalizeCodeAddr(address)), true
}

// namedTransfer fills the target name from the symbol a loader recorded at the
// address. The name is what decides whether the chain reached the start routine.
func (w *entryWalker) namedTransfer(transfer entryTransfer, address uint64) entryTransfer {
	transfer.target = address
	transfer.CallTarget = address
	transfer.name = entrySymbolName(w.artifact, address)
	transfer.CallTargetName = transfer.name
	transfer.Symbol = transfer.name != ""
	return transfer
}

// constantOperand resolves an operand to one constant through the definitions
// and tracked register state of the current stub, including PC-relative
// ADRP+ADD/LDR (GOT/literal pool), LUI+ADDI, AUIPC+JALR, and MOVW+MOVT pairs.
func (w *entryWalker) constantOperand(ir *core.LowIR, operand core.Operand, definitions map[core.ValueID]*core.Instruction, regConst map[string]uint64, depth int) (uint64, bool) {
	if depth > 12 {
		return 0, false
	}
	switch operand.Kind {
	case core.OperandConstant:
		return w.decodeLiteral(operand.Literal), true
	case core.OperandValue:
		definition, ok := definitions[operand.Value]
		if !ok {
			return 0, false
		}
		switch definition.Kind {
		case core.OpConstant:
			if len(definition.Operands) == 0 {
				return 0, false
			}
			return w.constantOperand(ir, definition.Operands[0], definitions, regConst, depth+1)
		case core.OpCopy, core.OpZeroExtend, core.OpSignExtend, core.OpTruncate:
			if len(definition.Operands) == 0 {
				return 0, false
			}
			return w.constantOperand(ir, definition.Operands[0], definitions, regConst, depth+1)
		case core.OpReadRegister:
			if len(definition.Operands) == 0 || definition.Operands[0].Kind != core.OperandRegister {
				return 0, false
			}
			name := strings.ToLower(strings.TrimSpace(definition.Operands[0].Name))
			if ir != nil {
				if alias, ok := ir.Registers.AliasOf(name); ok {
					name = strings.ToLower(strings.TrimSpace(alias.Name))
				}
			}
			switch name {
			case "zero", "xzr", "wzr", "x0":
				if w.artifact != nil && w.artifact.Target.Architecture == core.ArchRISCV64 || (w.artifact != nil && w.artifact.Target.Architecture == core.ArchRISCV32) {
					if name == "x0" || name == "zero" {
						return 0, true
					}
				} else if name == "zero" || name == "xzr" || name == "wzr" {
					return 0, true
				}
			}
			if v, exists := regConst[name]; exists {
				return v, true
			}
			return 0, false
		case core.OpAdd, core.OpSub, core.OpOr, core.OpAnd, core.OpShl:
			if len(definition.Operands) < 2 {
				return 0, false
			}
			a, okA := w.constantOperand(ir, definition.Operands[0], definitions, regConst, depth+1)
			b, okB := w.constantOperand(ir, definition.Operands[1], definitions, regConst, depth+1)
			if !okA || !okB {
				return 0, false
			}
			switch definition.Kind {
			case core.OpAdd:
				return a + b, true
			case core.OpSub:
				return a - b, true
			case core.OpOr:
				return a | b, true
			case core.OpAnd:
				return a & b, true
			case core.OpShl:
				return a << (b & 63), true
			}
		case core.OpLoad:
			if len(definition.Operands) == 0 {
				return 0, false
			}
			addr, okAddr := w.constantOperand(ir, definition.Operands[0], definitions, regConst, depth+1)
			if !okAddr || addr == 0 {
				return 0, false
			}
			return w.resolvePointerAt(addr)
		}
	}
	return 0, false
}

func (w *entryWalker) resolvePointerAt(address uint64) (uint64, bool) {
	if w.artifact == nil || w.artifact.Image == nil {
		return 0, false
	}
	for _, rel := range w.artifact.Image.RelocationsInRange(address, address+1) {
		if rel.Address == address && rel.Value != 0 {
			return rel.Value, true
		}
	}
	ptrSize := uint64(w.artifact.Target.Bits / 8)
	if ptrSize != 4 && ptrSize != 8 {
		ptrSize = 8
	}
	region, err := w.artifact.RegionAt(address, ptrSize)
	if err != nil {
		return 0, false
	}
	raw, err := w.artifact.Reader.Bytes(region.Offset, ptrSize)
	if err != nil || uint64(len(raw)) < ptrSize {
		return 0, false
	}
	var val uint64
	if w.artifact.Target.ByteOrder == core.BigEndian {
		if ptrSize == 4 {
			val = uint64(binary.BigEndian.Uint32(raw))
		} else {
			val = binary.BigEndian.Uint64(raw)
		}
	} else {
		if ptrSize == 4 {
			val = uint64(binary.LittleEndian.Uint32(raw))
		} else {
			val = binary.LittleEndian.Uint64(raw)
		}
	}
	if val == 0 {
		return 0, false
	}
	return val, true
}

func (w *entryWalker) decodeLiteral(literal []byte) uint64 {
	if len(literal) > 8 {
		literal = literal[:8]
	}
	var buffer [8]byte
	copy(buffer[:], literal)
	if w.artifact.Target.ByteOrder == core.BigEndian {
		return binary.BigEndian.Uint64(buffer[:])
	}
	return binary.LittleEndian.Uint64(buffer[:])
}

// internalTransfer reports whether a transfer stays inside the function it
// belongs to. A forward branch is a tail jump: a coarse boundary can extend past
// the next forwarding stub, and the stub start is still a real function. A
// backward branch is a loop and never moves the entry chain toward main.
func (w *entryWalker) internalTransfer(current int, transfer entryTransfer) bool {
	if transfer.target == 0 || transfer.target > transfer.Address {
		return false
	}
	return w.insideBoundary(current, transfer.target)
}

// insideBoundary reports whether a transfer target is inside the function that
// contains the transfer.
func (w *entryWalker) insideBoundary(current int, address uint64) bool {
	if current < 0 || current >= len(w.boundaries) {
		return false
	}
	boundary := w.boundaries[current]
	if boundary.Size == 0 || address < boundary.Address {
		return false
	}
	return address-boundary.Address < boundary.Size
}

// boundaryFor finds the function at an address, or decodes a bounded window from
// the address when no boundary starts there.
func (w *entryWalker) boundaryFor(address uint64) int {
	for index := range w.boundaries {
		if w.boundaries[index].Address == address {
			return index
		}
	}
	section, ok := w.artifact.Image.SectionAt(address)
	if !ok {
		return -1
	}
	end := section.VirtualAddress + section.FileSize
	if address >= end {
		return -1
	}
	size := end - address
	if size > entryStubWindow {
		size = entryStubWindow
	}
	w.boundaries = append(w.boundaries, core.FunctionBoundary{
		Address: address, Size: size, Source: core.BoundaryCall, Confidence: core.BoundaryHint,
	})
	return len(w.boundaries) - 1
}

// finish turns the recorded register writes into the main candidate and the
// overall confidence.
func (w *entryWalker) finish() {
	main := w.mainCandidate()
	if main != nil {
		w.chain.Main = main
	}
	switch {
	case w.chain.StartMainCall == nil:
		w.chain.Confidence = EntryConfidencePartial
		w.appendEvidence("no call or tail jump to __libc_start_main was found")
		if len(w.chain.Diagnostics) == 0 {
			w.chain.Diagnostics = append(w.chain.Diagnostics, core.Diagnostic{
				Code: "entry-no-start-main", Message: "no call or tail jump to __libc_start_main was found",
			})
		}
	case main == nil:
		w.chain.Confidence = EntryConfidencePartial
		w.stop("entry-main-unresolved", fmt.Sprintf("the %s argument register did not resolve to one function address", w.register))
	case !w.chain.StartMainCall.Symbol || w.ambiguous > 0 || len(w.writes) > 1:
		w.chain.Confidence = EntryConfidenceHeuristic
	default:
		w.chain.Confidence = EntryConfidenceExact
	}
}

func (w *entryWalker) mainCandidate() *EntryMain {
	if w.register == "" || len(w.writes) == 0 {
		return nil
	}
	// Use strictly the final write to the argument register before the transfer.
	// If a later instruction (such as an unresolved LDR after ADRP) overwrote
	// the register without resolving to a constant, never fall back to the
	// stale earlier page address.
	last := w.writes[len(w.writes)-1]
	if !last.ok || last.value == 0 {
		return nil
	}
	addr := w.normalizeCodeAddr(last.value)
	if !entryExecutable(w.artifact, addr) && !entryKnownFunctionSymbol(w.artifact, addr) {
		return nil
	}
	main := &EntryMain{Address: addr, Register: w.register, SetAt: last.address}
	if name := entrySymbolName(w.artifact, addr); name != "" {
		main.Name = name
		main.Symbol = name == "main"
	} else {
		main.Name = fmt.Sprintf("sub_0x%x", addr)
	}
	if index := w.exactBoundary(addr); index >= 0 {
		main.Source = w.boundaries[index].Source
		main.Confidence = w.boundaries[index].Confidence
	} else {
		main.Source, main.Confidence = core.BoundaryScan, core.BoundaryHint
	}
	w.appendEvidence(fmt.Sprintf("entry writes %s with 0x%x at 0x%x", w.register, addr, last.address))
	return main
}

func (w *entryWalker) exactBoundary(address uint64) int {
	for index := range w.boundaries {
		if w.boundaries[index].Address == address {
			return index
		}
	}
	return -1
}

func (w *entryWalker) stop(code, message string) {
	w.chain.Diagnostics = append(w.chain.Diagnostics, core.Diagnostic{Code: code, Message: message})
	w.chain.Evidence = append(w.chain.Evidence, message)
}

func (w *entryWalker) appendEvidence(line string) {
	if line != "" {
		w.chain.Evidence = append(w.chain.Evidence, line)
	}
}

// isStartMain matches the glibc start routine through the decoration a symbol
// table may carry (__libc_start_main@GLIBC_2.34, __libc_start_main@plt).
func isStartMain(name string) bool {
	if name == "" {
		return false
	}
	if index := strings.IndexAny(name, "@"); index >= 0 {
		name = name[:index]
	}
	return name == "__libc_start_main"
}

func entryFunctionLabel(entry uint64, boundary core.FunctionBoundary) string {
	if boundary.Address == entry {
		return fmt.Sprintf("entry 0x%x", entry)
	}
	return fmt.Sprintf("stub %s", stubLabel(boundary))
}

func stubLabel(boundary core.FunctionBoundary) string {
	name := boundary.Name
	if name == "" {
		name = fmt.Sprintf("sub_0x%x", boundary.Address)
	}
	return fmt.Sprintf("%s (0x%x)", name, boundary.Address)
}

// entrySymbolName returns the function symbol a loader recorded at one address.
// A mapping or object symbol does not name a function.
func entrySymbolName(artifact *core.Artifact, address uint64) string {
	if artifact == nil || artifact.Image == nil || address == 0 {
		return ""
	}
	name := ""
	for _, symbol := range artifact.Image.SymbolsAt(address) {
		if symbol.Name == "" || symbol.Kind == sym.SymbolObject || strings.HasPrefix(symbol.Name, "$") {
			continue
		}
		if isStartMain(symbol.Name) {
			return symbol.Name
		}
		if symbol.Name == "main" {
			return symbol.Name
		}
		if name == "" {
			name = symbol.Name
		}
	}
	return name
}

// entrySymbolAddress resolves a symbol name to the address a call reaches. One
// name has several symbols (an unresolved import at 0, a GOT slot, a PLT stub),
// so executable code wins, then the highest allocated address.
func entrySymbolAddress(artifact *core.Artifact, name string) uint64 {
	if artifact == nil || artifact.Image == nil || name == "" {
		return 0
	}
	var fallback uint64
	for _, symbol := range artifact.Image.Symbols {
		if symbol.Name != name || symbol.Address == 0 {
			continue
		}
		if entryExecutable(artifact, symbol.Address) {
			return symbol.Address
		}
		if symbol.Address > fallback {
			fallback = symbol.Address
		}
	}
	return fallback
}

func entryExecutable(artifact *core.Artifact, address uint64) bool {
	if artifact == nil || artifact.Hints == nil {
		return false
	}
	for _, region := range artifact.Hints.ExecSections {
		if address >= region.Address && address-region.Address < region.Size {
			return true
		}
	}
	return false
}

func entryKnownFunctionSymbol(artifact *core.Artifact, address uint64) bool {
	if artifact == nil || artifact.Image == nil || address == 0 {
		return false
	}
	// Reject addresses mapped inside non-executable data/GOT sections.
	if _, err := artifact.RegionAt(address, 1); err == nil && !entryExecutable(artifact, address) {
		return false
	}
	for _, symbol := range artifact.Image.SymbolsAt(address) {
		if symbol.Kind == sym.SymbolFunction && !symbol.Imported {
			return true
		}
	}
	return false
}
