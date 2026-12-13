package x86

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"sync"

	"golang.org/x/arch/x86/x86asm"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

// errIncompleteInstruction marks a slice that ends inside an instruction. It is
// a boundary property, not a decode failure: the region was cut mid-instruction.
var errIncompleteInstruction = errors.New("instruction is cut by the end of the region")

// errInvalidEncoding marks bytes that cannot begin an instruction in this mode.
// Data tables and padding produce these patterns; a valid instruction the
// decoder does not know must keep its decode error.
var errInvalidEncoding = errors.New("not a valid instruction encoding in this mode")

type block struct {
	start        uint64
	instructions []instruction
}

type instruction struct {
	address uint64
	size    int
	inst    x86asm.Inst
	vector  *vectorEncoding
	endbr   string
	raw     []byte
}

type pcThunkInfo struct {
	target     uint64
	returnAddr uint64
}

type decodedProgram struct {
	decoded         []instruction
	byAddr          map[uint64]instruction
	leaders         map[uint64]bool
	forcedJumps     map[uint64]uint64
	decodeErrors    map[uint64]string
	decodeConflicts map[uint64]string
	jumpOverThunks  map[uint64]pcThunkInfo
	constRegJumps   map[uint64]uint64
	jumpTables      map[uint64]resolvedJumpTable
	regionBytes     []byte
	regionStart     uint64
	regionEnd       uint64
}

// Each parser request owns its scratch until both lifting and assembly
// rendering finish. No slices into these buffers may escape in the result.
type parseScratch struct {
	chunk    [4096]byte
	decoded  []instruction
	expanded []core.Instruction
	values   []core.ValueType
}

var parseBuffers = sync.Pool{New: func() any { return new(parseScratch) }}

// Keep bounded capacity per request. Shorter blocks can leave references
// beyond the final length of the expansion buffer, so clear its entire tail.
func (s *parseScratch) reset() {
	if cap(s.decoded) > 2048 {
		s.decoded = nil
	}
	if cap(s.expanded) > 512 {
		s.expanded = nil
	}
	if cap(s.values) > 8192 {
		s.values = nil
	}
	clear(s.decoded)
	clear(s.expanded[:cap(s.expanded)])
	clear(s.values)
	s.decoded = s.decoded[:0]
	s.expanded = s.expanded[:0]
	s.values = s.values[:0]
}

func (s *parseScratch) release() {
	s.reset()
	parseBuffers.Put(s)
}

func parse(ctx context.Context, profile Profile, request core.ParseRequest) (*core.ParseResult, error) {
	if request.Reader == nil || request.Reader.Size() == 0 {
		return nil, fmt.Errorf("%s: empty code region", profile.Name)
	}
	diagnostics := &diagnostics{profile: profile}
	scratch := parseBuffers.Get().(*parseScratch)
	defer scratch.release()
	prog, err := decodeReachable(ctx, profile, request, diagnostics, request.WithAssembly)
	if err != nil {
		return nil, err
	}
	if len(prog.decoded) == 0 {
		for _, item := range diagnostics.items {
			if item.Code == "data-in-code" {
				ir, err := liftFunctions(ctx, profile, request.Target, nil, nil, prog, request, diagnostics)
				if err != nil {
					return nil, err
				}
				return &core.ParseResult{
					IR:          ir,
					Diagnostics: diagnostics.finish(),
				}, nil
			}
		}
		message := fmt.Sprintf("%s: no instruction decoded at 0x%x", profile.Name, request.Address)
		if len(diagnostics.items) > 0 {
			message += ": " + diagnostics.items[0].Message
		}
		return nil, fmt.Errorf("%s", message)
	}
	functions, blockIDs, err := buildFunctions(ctx, profile, prog, request, diagnostics)
	if err != nil {
		return nil, err
	}
	ir, err := liftFunctionsWithScratch(ctx, scratch, profile, request.Target, functions, blockIDs, prog, request, diagnostics)
	if err != nil {
		return nil, err
	}
	result := &core.ParseResult{
		IR:          ir,
		Diagnostics: diagnostics.finish(),
	}
	if request.WithAssembly {
		result.Assembly = renderAssembly(profile, prog.decoded, request.Syntax)
	}
	return result, nil
}

func inverseJcc(a, b x86asm.Op) bool {
	switch a {
	case x86asm.JE:
		return b == x86asm.JNE
	case x86asm.JNE:
		return b == x86asm.JE
	case x86asm.JB:
		return b == x86asm.JAE
	case x86asm.JAE:
		return b == x86asm.JB
	case x86asm.JBE:
		return b == x86asm.JA
	case x86asm.JA:
		return b == x86asm.JBE
	case x86asm.JL:
		return b == x86asm.JGE
	case x86asm.JGE:
		return b == x86asm.JL
	case x86asm.JLE:
		return b == x86asm.JG
	case x86asm.JG:
		return b == x86asm.JLE
	case x86asm.JS:
		return b == x86asm.JNS
	case x86asm.JNS:
		return b == x86asm.JS
	case x86asm.JO:
		return b == x86asm.JNO
	case x86asm.JNO:
		return b == x86asm.JO
	case x86asm.JP:
		return b == x86asm.JNP
	case x86asm.JNP:
		return b == x86asm.JP
	}
	return false
}

func hasRelocInRange(relocations []core.Relocation, start, end uint64) bool {
	for _, rel := range relocations {
		if rel.Address >= start && rel.Address < end {
			return true
		}
	}
	return false
}

func isStackTopMem(profile Profile, arg x86asm.Arg) bool {
	mem, ok := arg.(x86asm.Mem)
	if !ok {
		return false
	}
	if mem.Index != 0 || mem.Disp != 0 || mem.Segment != 0 {
		return false
	}
	if profile.Mode == 64 {
		return mem.Base == x86asm.RSP
	}
	return mem.Base == x86asm.ESP
}

func isStackPopAdjust(profile Profile, ins instruction) bool {
	slot := int64(profile.stackSlot())
	spReg := x86asm.ESP
	if profile.Mode == 64 {
		spReg = x86asm.RSP
	}
	switch ins.inst.Op {
	case x86asm.ADD:
		if reg, ok := ins.inst.Args[0].(x86asm.Reg); ok && reg == spReg {
			if imm, ok := ins.inst.Args[1].(x86asm.Imm); ok && int64(imm) == slot {
				return true
			}
		}
	case x86asm.LEA:
		if reg, ok := ins.inst.Args[0].(x86asm.Reg); ok && reg == spReg {
			if mem, ok := ins.inst.Args[1].(x86asm.Mem); ok && mem.Base == spReg && mem.Index == 0 && mem.Disp == slot {
				return true
			}
		}
	}
	return false
}

// detectGetPCThunk checks whether target points at a classic get-PC thunk:
// `mov reg, [rsp/esp]; ret` or `pop reg; jmp reg` or `pop reg; push reg; ret`.
func detectGetPCThunk(profile Profile, target uint64, readMem func(uint64, int) ([]byte, bool), regionBytes []byte, regionStart uint64) (string, uint16, bool) {
	var buf []byte
	if len(regionBytes) > 0 && target >= regionStart && target < regionStart+uint64(len(regionBytes)) {
		off := target - regionStart
		avail := uint64(len(regionBytes)) - off
		if avail > 24 {
			avail = 24
		}
		buf = regionBytes[off : off+avail]
	} else if readMem != nil {
		if b, ok := readMem(target, 24); ok && len(b) > 0 {
			buf = b
		}
	}
	if len(buf) < 2 {
		return "", 0, false
	}
	pos := 0
	addr := target
	ins1, sz1, err := decodeInstruction(profile, buf[pos:], addr)
	if err != nil {
		return "", 0, false
	}
	if ins1.endbr != "" {
		pos += sz1
		addr += uint64(sz1)
		if pos >= len(buf) {
			return "", 0, false
		}
		ins1, sz1, err = decodeInstruction(profile, buf[pos:], addr)
		if err != nil {
			return "", 0, false
		}
	}
	pos += sz1
	addr += uint64(sz1)
	if pos >= len(buf) {
		return "", 0, false
	}
	ins2, sz2, err := decodeInstruction(profile, buf[pos:], addr)
	if err != nil {
		return "", 0, false
	}
	// Pattern A: mov reg, [rsp/esp]; ret
	if ins1.inst.Op == x86asm.MOV && ins2.inst.Op == x86asm.RET {
		if dst, ok := ins1.inst.Args[0].(x86asm.Reg); ok && isStackTopMem(profile, ins1.inst.Args[1]) {
			if name, bits, okReg := profile.register(dst); okReg && name != profile.StackPointer {
				return name, bits, true
			}
		}
	}
	// Pattern B: pop reg; jmp reg
	if ins1.inst.Op == x86asm.POP && ins2.inst.Op == x86asm.JMP {
		if dst, ok := ins1.inst.Args[0].(x86asm.Reg); ok {
			if jmpReg, ok2 := ins2.inst.Args[0].(x86asm.Reg); ok2 && jmpReg == dst {
				if name, bits, okReg := profile.register(dst); okReg && name != profile.StackPointer {
					return name, bits, true
				}
			}
		}
	}
	// Pattern C: pop reg; push reg; ret
	if ins1.inst.Op == x86asm.POP && ins2.inst.Op == x86asm.PUSH {
		if dst, ok := ins1.inst.Args[0].(x86asm.Reg); ok {
			if pushReg, ok2 := ins2.inst.Args[0].(x86asm.Reg); ok2 && pushReg == dst {
				pos += sz2
				addr += uint64(sz2)
				if pos < len(buf) {
					if ins3, _, err3 := decodeInstruction(profile, buf[pos:], addr); err3 == nil && ins3.inst.Op == x86asm.RET {
						if name, bits, okReg := profile.register(dst); okReg && name != profile.StackPointer {
							return name, bits, true
						}
					}
				}
			}
		}
	}
	return "", 0, false
}

// decodeReachable decodes reachable machine instructions via recursive descent
// from request.Address (plus any ExtraEntries and jump-table targets discovered
// iteratively). Conditional branches always register both taken and fallthrough
// successors without unsound adjacency-based forced jumps; overlapping
// instruction conflicts and undecodable/truncated bytes degrade only the
// affected path while preserving all other reachable paths.
func decodeReachable(ctx context.Context, profile Profile, request core.ParseRequest, diagnostics *diagnostics, keepRaw bool) (*decodedProgram, error) {
	if request.Reader == nil {
		return nil, fmt.Errorf("%s: parse request has no reader", profile.Name)
	}
	total := request.Reader.Size()
	start := request.Address
	end := start + uint64(total)

	var regionBytes []byte
	if total > 0 && total <= 64<<20 {
		buf := make([]byte, int(total))
		n, err := request.Reader.ReadAt(buf, 0)
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		regionBytes = buf[:n]
		end = start + uint64(n)
	}
	readSlice := func(addr uint64, maxLen int) []byte {
		if addr < start || addr >= end {
			return nil
		}
		off := int64(addr - start)
		avail := int64(end - addr)
		if avail > int64(maxLen) {
			avail = int64(maxLen)
		}
		if regionBytes != nil {
			return regionBytes[off : off+avail]
		}
		var tmp [24]byte
		if int(avail) > len(tmp) {
			avail = int64(len(tmp))
		}
		rn, err := request.Reader.ReadAt(tmp[:avail], off)
		if err != nil && !errors.Is(err, io.EOF) {
			return nil
		}
		out := make([]byte, rn)
		copy(out, tmp[:rn])
		return out
	}

	var decodeRelocIdx *relocIndex
	if len(request.Relocations) > 0 && useRelocIndex.Load() {
		decodeRelocIdx = newRelocIndex(request.Relocations, nil)
	}
	isJumpOverPCThunk := func(ins instruction) (uint64, bool) {
		if ins.inst.Op != x86asm.CALL {
			return 0, false
		}
		target, ok := directTarget(ins)
		next := ins.address + uint64(ins.size)
		if !ok || target < next || target >= end {
			return 0, false
		}
		if decodeRelocIdx != nil {
			if decodeRelocIdx.hasInRange(ins.address, next) {
				return 0, false
			}
		} else if len(request.Relocations) > 0 && hasRelocInRange(request.Relocations, ins.address, next) {
			return 0, false
		}
		code := readSlice(target, 24)
		if len(code) == 0 {
			return 0, false
		}
		tIns, tSz, err := decodeInstruction(profile, code, target)
		if err != nil {
			return 0, false
		}
		if tIns.inst.Op == x86asm.POP {
			if _, okReg := tIns.inst.Args[0].(x86asm.Reg); okReg {
				return target, true
			}
		}
		if tIns.inst.Op == x86asm.MOV && isStackTopMem(profile, tIns.inst.Args[1]) {
			if _, okReg := tIns.inst.Args[0].(x86asm.Reg); okReg && tSz < len(code) {
				if tIns2, _, err2 := decodeInstruction(profile, code[tSz:], target+uint64(tSz)); err2 == nil && isStackPopAdjust(profile, tIns2) {
					return target, true
				}
			}
		}
		return 0, false
	}

	capHint := int(total)/4 + 1
	if capHint > 65536 {
		capHint = 65536
	}
	const (
		x86FlagVisited uint8 = 1 << 0
		x86FlagQueued  uint8 = 1 << 1
		x86FlagLeader  uint8 = 1 << 2
	)
	useDense := total > 0 && total <= 16<<20
	var addrFlags []uint8
	var insSizeAt []uint8
	var leaderAddrs []uint64
	var byAddr map[uint64]instruction
	var leaders map[uint64]bool
	var visited map[uint64]bool
	var queued map[uint64]bool
	if useDense {
		addrFlags = make([]uint8, int(total))
		insSizeAt = make([]uint8, int(total))
		leaderAddrs = make([]uint64, 0, capHint/4+4)
	} else {
		byAddr = make(map[uint64]instruction, capHint)
		leaders = make(map[uint64]bool, capHint/4+4)
		visited = make(map[uint64]bool, capHint)
		queued = make(map[uint64]bool, capHint/4+4)
	}
	// forcedJumps is intentionally never populated by adjacency-based
	// complementary-Jcc heuristics; retained on decodedProgram for probe
	// compatibility.
	forcedJumps := make(map[uint64]uint64)
	decodeErrors := make(map[uint64]string)
	decodeConflicts := make(map[uint64]string)
	jumpOverThunks := make(map[uint64]pcThunkInfo)
	constRegJumps := make(map[uint64]uint64)

	isVisited := func(addr uint64) bool {
		if useDense {
			return addr >= start && addr < end && (addrFlags[addr-start]&x86FlagVisited) != 0
		}
		return visited[addr]
	}
	isQueued := func(addr uint64) bool {
		if useDense {
			return addr >= start && addr < end && (addrFlags[addr-start]&x86FlagQueued) != 0
		}
		return queued[addr]
	}
	markLeader := func(addr uint64) {
		if useDense {
			if addr >= start && addr < end {
				off := addr - start
				if addrFlags[off]&x86FlagLeader == 0 {
					addrFlags[off] |= x86FlagLeader
					leaderAddrs = append(leaderAddrs, addr)
				}
			}
			return
		}
		leaders[addr] = true
	}

	overlapsDecoded := func(cur uint64, size int) (uint64, bool) {
		if useDense {
			off := cur - start
			for back := uint64(1); back <= 15 && off >= back; back++ {
				if prevSz := insSizeAt[off-back]; prevSz > 0 && uint64(prevSz) > back {
					return cur - back, true
				}
			}
			for delta := uint64(1); delta < uint64(size) && off+delta < uint64(len(insSizeAt)); delta++ {
				if insSizeAt[off+delta] > 0 {
					return cur + delta, true
				}
			}
			return 0, false
		}
		for back := uint64(1); back <= 15 && cur >= start+back; back++ {
			prevAddr := cur - back
			if prev, ok := byAddr[prevAddr]; ok && prevAddr+uint64(prev.size) > cur {
				return prevAddr, true
			}
		}
		for off := uint64(1); off < uint64(size); off++ {
			if _, ok := byAddr[cur+off]; ok {
				return cur + off, true
			}
		}
		return 0, false
	}

	worklist := make([]uint64, 0, 64)
	enqueue := func(addr uint64, isLeader bool) {
		if addr < start || addr >= end {
			return
		}
		if isLeader {
			markLeader(addr)
		}
		if useDense {
			off := addr - start
			if addrFlags[off]&(x86FlagVisited|x86FlagQueued) == 0 {
				addrFlags[off] |= x86FlagQueued
				worklist = append(worklist, addr)
			}
			return
		}
		if !visited[addr] && !queued[addr] {
			queued[addr] = true
			worklist = append(worklist, addr)
		}
	}

	enqueue(request.Address, true)
	if len(request.ExtraEntries) > 0 {
		extras := append([]uint64(nil), request.ExtraEntries...)
		sort.Slice(extras, func(i, j int) bool { return extras[i] < extras[j] })
		for _, extra := range extras {
			enqueue(extra, true)
		}
	}

	var decodedAll []instruction
	if useDense {
		decodedAll = make([]instruction, 0, capHint)
	}
	var decoded []instruction
	var jumpTables map[uint64]resolvedJumpTable
	canDecodeAt := func(addr uint64) bool {
		code := readSlice(addr, 15)
		if len(code) == 0 {
			return false
		}
		_, _, err := decodeInstruction(profile, code, addr)
		return err == nil
	}

	steps := 0
	for round := 0; round < 16; round++ {
		for head := 0; head < len(worklist); head++ {
			pc := worklist[head]
			var recent []instruction
			for cur := pc; cur >= start && cur < end; {
				if steps&1023 == 0 && ctx != nil {
					if err := ctx.Err(); err != nil {
						return nil, err
					}
				}
				steps++
				if isVisited(cur) {
					break
				}
				code := readSlice(cur, 15)
				if len(code) == 0 {
					if cur == request.Address {
						diagnostics.add("decode-error", fmt.Sprintf("reader returned no bytes at 0x%x", cur))
					}
					break
				}
				ins, size, err := decodeInstruction(profile, code, cur)
				if errors.Is(err, errInvalidEncoding) {
					diagnostics.add("data-in-code", fmt.Sprintf("bytes at 0x%x are not a valid %s instruction; treated as data", cur, profile.Name))
					break
				}
				if errors.Is(err, errIncompleteInstruction) {
					// The region ends inside an instruction. The bytes belong to the
					// boundary's tail, not to a broken opcode, so the decode stops
					// here instead of reporting a disassembly error.
					break
				}
				if err != nil {
					decodeErrors[cur] = err.Error()
					diagnostics.add("decode-error", fmt.Sprintf("cannot decode instruction at 0x%x: %v", cur, err))
					break
				}
				if conflictAddr, overlaps := overlapsDecoded(cur, size); overlaps {
					decodeConflicts[cur] = fmt.Sprintf("overlaps-0x%x", conflictAddr)
					diagnostics.add("branch-target-misaligned", fmt.Sprintf("decoded instruction at 0x%x overlaps instruction at 0x%x", cur, conflictAddr))
					break
				}
				if keepRaw {
					ins.raw = append([]byte(nil), code[:size]...)
				}
				if useDense {
					off := cur - start
					addrFlags[off] |= x86FlagVisited
					insSizeAt[off] = uint8(size)
					decodedAll = append(decodedAll, ins)
				} else {
					visited[cur] = true
					byAddr[cur] = ins
				}
				next := cur + uint64(size)

				if ins.endbr != "" {
					cur = next
					continue
				}
				if isConditionalJump(ins.inst.Op) {
					if t, ok := directTarget(ins); ok {
						if t > cur && t < next {
							decodeConflicts[t] = fmt.Sprintf("mid-instruction-0x%x", cur)
						} else {
							enqueue(t, true)
						}
					}
					enqueue(next, true)
					break
				}
				if ins.inst.Op == x86asm.JMP {
					if t, ok := directTarget(ins); ok {
						if t > cur && t < next {
							decodeConflicts[t] = fmt.Sprintf("mid-instruction-0x%x", cur)
						} else {
							enqueue(t, true)
						}
					} else if t, ok := resolveConstRegJump(ins, recent, request.Relocations, start, end, canDecodeAt); ok {
						constRegJumps[ins.address] = t
						enqueue(t, true)
					}
					break
				}
				if ins.inst.Op == x86asm.CALL {
					if t, ok := isJumpOverPCThunk(ins); ok {
						jumpOverThunks[cur] = pcThunkInfo{target: t, returnAddr: next}
						enqueue(t, true)
						break
					}
					if t, ok := directTarget(ins); ok && request.NoReturnTargets[t] {
						break
					}
					cur = next
					continue
				}
				if isTerminator(ins) {
					break
				}
				recent = append(recent, ins)
				if len(recent) > 16 {
					recent = recent[len(recent)-16:]
				}
				cur = next
			}
		}
		worklist = worklist[:0]

		if useDense {
			decoded = make([]instruction, len(decodedAll))
			copy(decoded, decodedAll)
		} else {
			decoded = make([]instruction, 0, len(byAddr))
			for _, ins := range byAddr {
				decoded = append(decoded, ins)
			}
		}
		sort.Slice(decoded, func(i, j int) bool { return decoded[i].address < decoded[j].address })

		if request.RawIndirectJumps {
			break
		}
		jumpTables = resolveJumpTables(decoded, profile, request.ReadMemory, request.Relocations, request.LookupRelocations, start, end, canDecodeAt)
		added := 0
		for _, jt := range jumpTables {
			for _, t := range jt.targets {
				if t >= start && t < end && !isVisited(t) && !isQueued(t) {
					enqueue(t, true)
					added++
				} else if t >= start && t < end {
					markLeader(t)
				}
			}
			if jt.defaultTarget != 0 && jt.defaultTarget >= start && jt.defaultTarget < end {
				if !isVisited(jt.defaultTarget) && !isQueued(jt.defaultTarget) {
					enqueue(jt.defaultTarget, true)
					added++
				} else {
					markLeader(jt.defaultTarget)
				}
			}
		}
		if added == 0 {
			break
		}
	}

	if useDense {
		byAddr = make(map[uint64]instruction, len(decoded))
		for i := range decoded {
			byAddr[decoded[i].address] = decoded[i]
		}
		leaders = make(map[uint64]bool, len(leaderAddrs))
		for _, addr := range leaderAddrs {
			leaders[addr] = true
		}
	}

	return &decodedProgram{
		decoded:         decoded,
		byAddr:          byAddr,
		leaders:         leaders,
		forcedJumps:     forcedJumps,
		decodeErrors:    decodeErrors,
		decodeConflicts: decodeConflicts,
		jumpOverThunks:  jumpOverThunks,
		constRegJumps:   constRegJumps,
		jumpTables:      jumpTables,
		regionBytes:     regionBytes,
		regionStart:     start,
		regionEnd:       end,
	}, nil
}

func decodeInstruction(profile Profile, code []byte, address uint64) (instruction, int, error) {
	if offset, ok := vectorPrefixOffset(profile.Mode, code); ok {
		decoded, err := decodeVector(profile.Mode, code[offset:], address)
		if err != nil {
			if errors.Is(err, errTruncatedVector) {
				return instruction{}, 0, errIncompleteInstruction
			}
			return instruction{}, 0, err
		}
		decoded.size += offset
		return decoded, decoded.size, nil
	}
	if len(code) >= 4 && code[0] == 0xf3 && code[1] == 0x0f && code[2] == 0x1e {
		switch code[3] {
		case 0xfa:
			return instruction{address: address, size: 4, endbr: "endbr64"}, 4, nil
		case 0xfb:
			return instruction{address: address, size: 4, endbr: "endbr32"}, 4, nil
		}
	}
	if profile.Mode == 32 && code[0] == 0x82 {
		if encoding := legacyGroup1Byte(profile, code, 1, 0); encoding != nil {
			return instruction{address: address, size: encoding.size, vector: encoding}, encoding.size, nil
		}
	}
	if encoding := legacyOpaque(profile, code); encoding != nil {
		return instruction{address: address, size: encoding.size, vector: encoding}, encoding.size, nil
	}
	if profile.Mode == 32 && len(code) >= 1 && code[0] == 0xd6 {
		return instruction{address: address, size: 1, vector: &vectorEncoding{size: 1, name: "salc", width: 8}}, 1, nil
	}
	if encoding := xopOpaque(profile, code); encoding != nil {
		return instruction{address: address, size: encoding.size, vector: encoding}, encoding.size, nil
	}
	inst, err := x86asm.Decode(code, profile.Mode)
	if err != nil {
		// Multi-byte NOP with REX prefix (e.g. 48 0f 1f 00).
		if profile.Mode == 64 && len(code) >= 4 && code[0] >= 0x40 && code[0] <= 0x4f && code[1] == 0x0f && code[2] == 0x1f {
			if inner, ierr := x86asm.Decode(code[1:], profile.Mode); ierr == nil && inner.Op == x86asm.NOP && inner.Len+1 <= len(code) {
				return instruction{address: address, size: inner.Len + 1, inst: inner}, inner.Len + 1, nil
			}
		}
		// Prefetch group 0f 0d (with optional REX in 64-bit mode).
		if pfLen, ok := decodePrefetch0F0D(profile.Mode, code); ok {
			return instruction{address: address, size: pfLen, endbr: "prefetch"}, pfLen, nil
		}
		// Undocumented TEST r/m, imm alias (0xf6 /1 and 0xf7 /1).
		if testInst, ok := decodeTestAlias(profile.Mode, code); ok {
			return instruction{address: address, size: testInst.Len, inst: testInst}, testInst.Len, nil
		}
		if invalidEncoding(profile, code) {
			return instruction{}, 0, errInvalidEncoding
		}
		return instruction{}, 0, err
	}
	if inst.Len <= 0 || inst.Len > len(code) {
		return instruction{}, 0, fmt.Errorf("invalid instruction length %d", inst.Len)
	}
	if inst.Op == 0 {
		// x86asm returns a zero Op with Len 1 instead of an error when the
		// buffer is shorter than the encoding. decodeReachable caps the buffer
		// at 15 bytes, so a shorter slice means the region ends here.
		if len(code) < 15 {
			return instruction{}, 0, errIncompleteInstruction
		}
		if invalidEncoding(profile, code) {
			return instruction{}, 0, errInvalidEncoding
		}
		return instruction{}, 0, fmt.Errorf("unknown opcode at byte 0x%02x", code[0])
	}
	return instruction{address: address, size: inst.Len, inst: inst}, inst.Len, nil
}

func decodePrefetch0F0D(mode int, code []byte) (int, bool) {
	pos := 0
	if mode == 64 && pos < len(code) && code[pos] >= 0x40 && code[pos] <= 0x4f {
		pos++
	}
	if pos+3 > len(code) || code[pos] != 0x0f || code[pos+1] != 0x0d {
		return 0, false
	}
	pos += 2
	modrm := code[pos]
	pos++
	mod := modrm >> 6
	rm := modrm & 7
	if mod != 3 && rm == 4 {
		if pos >= len(code) {
			return 0, false
		}
		base := code[pos] & 7
		pos++
		if mod == 0 && base == 5 {
			pos += 4
		}
	}
	switch mod {
	case 0:
		if rm == 5 {
			pos += 4
		}
	case 1:
		pos++
	case 2:
		pos += 4
	}
	if pos > len(code) {
		return 0, false
	}
	return pos, true
}

func decodeTestAlias(mode int, code []byte) (x86asm.Inst, bool) {
	pos := 0
	for pos < len(code) {
		b := code[pos]
		if b == 0x66 || b == 0x67 || b == 0x26 || b == 0x2e || b == 0x36 || b == 0x3e || b == 0x64 || b == 0x65 || (mode == 64 && b >= 0x40 && b <= 0x4f) {
			pos++
			continue
		}
		break
	}
	if pos+2 > len(code) || (code[pos] != 0xf6 && code[pos] != 0xf7) {
		return x86asm.Inst{}, false
	}
	modrmIdx := pos + 1
	if ((code[modrmIdx] >> 3) & 7) != 1 {
		return x86asm.Inst{}, false
	}
	patched := make([]byte, len(code))
	copy(patched, code)
	patched[modrmIdx] &^= 0x08
	inst, err := x86asm.Decode(patched, mode)
	if err != nil || inst.Op != x86asm.TEST || inst.Len <= 0 || inst.Len > len(code) {
		return x86asm.Inst{}, false
	}
	return inst, true
}

// invalidEncoding reports byte patterns that are architecturally invalid in the
// active mode instead of merely unsupported. A data table commonly contains
// these, and a valid instruction stream cannot.
func invalidEncoding(profile Profile, code []byte) bool {
	if len(code) == 0 {
		return false
	}
	switch profile.Mode {
	case 64:
		switch code[0] {
		case 0x06, 0x07, 0x0e, 0x16, 0x17, 0x1e, 0x1f, 0x27, 0x2f, 0x37, 0x3f,
			0x60, 0x61, 0x82, 0x9a, 0xce, 0xd4, 0xd5, 0xd6, 0xea:
			return true
		}
		if (code[0] == 0xfe || code[0] == 0xff) && len(code) >= 2 && code[1]>>3&0x07 == 7 {
			return true
		}
	}
	if (code[0] == 0x8c || code[0] == 0x8e) && len(code) >= 2 && code[1]>>3&0x07 == 7 {
		// MOV to/from a segment register has no register 7.
		return true
	}
	if (code[0] == 0xc6 || code[0] == 0xc7) && len(code) >= 2 {
		// The MOV group has only /0; /7 is XABORT and XBEGIN, and /1../6
		// are architecturally invalid.
		if reg := code[1] >> 3 & 0x07; reg >= 1 && reg <= 6 {
			return true
		}
	}
	return false
}

type function struct {
	start  uint64
	blocks []block
}

func hasDecodedAddress(decoded []instruction, target uint64) bool {
	idx := sort.Search(len(decoded), func(i int) bool { return decoded[i].address >= target })
	return idx < len(decoded) && decoded[idx].address == target
}

func buildFunctions(ctx context.Context, profile Profile, prog *decodedProgram, request core.ParseRequest, diagnostics *diagnostics) ([]function, map[uint64]core.BlockID, error) {
	if prog == nil || len(prog.decoded) == 0 {
		return nil, nil, nil
	}
	start := prog.regionStart
	end := start + uint64(request.Reader.Size())
	if len(prog.regionBytes) > 0 {
		end = start + uint64(len(prog.regionBytes))
	}
	starts := make(map[uint64]bool, len(prog.leaders)+4)
	for addr := range prog.leaders {
		if _, ok := prog.byAddr[addr]; ok {
			starts[addr] = true
		}
	}
	starts[request.Address] = true

	// Report an informational diagnostic when a branch target overlaps an
	// instruction boundary (either another reachable instruction or an
	// unreachable prefix immediately following a jump), while keeping the
	// reachable target decoded and lifted.
	hasLinearOverlap := func(target uint64, source uint64) bool {
		idx := sort.Search(len(prog.decoded), func(i int) bool { return prog.decoded[i].address >= target })
		for i := idx - 1; i >= 0; i-- {
			other := prog.decoded[i]
			if target-other.address >= 32 {
				break
			}
			if other.address < target && target < other.address+uint64(other.size) {
				return true
			}
		}
		if srcIns, ok := prog.byAddr[source]; ok {
			srcNext := srcIns.address + uint64(srcIns.size)
			if target > srcNext && target-srcNext < 15 && len(prog.regionBytes) > 0 && srcNext >= start && srcNext < end {
				off := srcNext - start
				avail := uint64(len(prog.regionBytes)) - off
				if avail > 15 {
					avail = 15
				}
				if pIns, pSz, err := decodeInstruction(profile, prog.regionBytes[off:off+avail], srcNext); err == nil && pIns.inst.Op != x86asm.NOP && srcNext+uint64(pSz) > target {
					return true
				}
			}
		}
		return false
	}

	checkTarget := func(target uint64, source uint64) {
		if srcIns, ok := prog.byAddr[source]; ok && target > source && target < source+uint64(srcIns.size) {
			diagnostics.add("branch-target-misaligned", fmt.Sprintf("control transfer at 0x%x targets 0x%x inside an instruction", source, target))
			return
		}
		if _, ok := prog.byAddr[target]; ok {
			starts[target] = true
			if hasLinearOverlap(target, source) {
				diagnostics.add("branch-target-misaligned", fmt.Sprintf("control transfer at 0x%x targets 0x%x inside an instruction", source, target))
			}
			return
		}
		if prog.decodeConflicts[target] != "" || prog.decodeErrors[target] != "" {
			return
		}
		if target < start || target >= end {
			diagnostics.add("branch-target-outside-region", fmt.Sprintf("control transfer at 0x%x targets 0x%x outside the decoded region", source, target))
			return
		}
		diagnostics.add("branch-target-misaligned", fmt.Sprintf("control transfer at 0x%x targets 0x%x inside an instruction", source, target))
	}

	for index, ins := range prog.decoded {
		if index&1023 == 0 && ctx != nil {
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
		}
		if ins.endbr != "" {
			continue
		}
		if isConditionalJump(ins.inst.Op) {
			if target, ok := directTarget(ins); ok {
				checkTarget(target, ins.address)
			}
			continue
		}
		if ins.inst.Op == x86asm.JMP {
			if target, ok := directTarget(ins); ok {
				checkTarget(target, ins.address)
			} else if target, ok := prog.constRegJumps[ins.address]; ok {
				checkTarget(target, ins.address)
			} else if jt, ok := prog.jumpTables[ins.address]; ok {
				for _, target := range jt.targets {
					checkTarget(target, ins.address)
				}
				if jt.defaultTarget != 0 {
					checkTarget(jt.defaultTarget, ins.address)
				}
			}
		}
	}

	leaderAddrs := make([]uint64, 0, len(starts))
	for addr := range starts {
		if _, ok := prog.byAddr[addr]; ok {
			leaderAddrs = append(leaderAddrs, addr)
		}
	}
	sort.Slice(leaderAddrs, func(i, j int) bool {
		if leaderAddrs[i] == request.Address {
			return true
		}
		if leaderAddrs[j] == request.Address {
			return false
		}
		return leaderAddrs[i] < leaderAddrs[j]
	})

	blocks := make([]block, 0, len(leaderAddrs))
	for _, bStart := range leaderAddrs {
		var insts []instruction
		seenInBlock := make(map[uint64]bool, 8)
		for cur := bStart; ; {
			if seenInBlock[cur] {
				break
			}
			ins, ok := prog.byAddr[cur]
			if !ok {
				break
			}
			seenInBlock[cur] = true
			insts = append(insts, ins)
			next := cur + uint64(ins.size)
			if ins.endbr != "" {
				if starts[next] {
					break
				}
				cur = next
				continue
			}
			if _, isPCThunk := prog.jumpOverThunks[cur]; isPCThunk {
				break
			}
			if isConditionalJump(ins.inst.Op) || ins.inst.Op == x86asm.JMP || isTerminator(ins) {
				break
			}
			if ins.inst.Op == x86asm.CALL {
				if t, okT := directTarget(ins); okT && request.NoReturnTargets[t] {
					break
				}
			}
			if starts[next] {
				break
			}
			cur = next
		}
		if len(insts) > 0 {
			blocks = append(blocks, block{start: bStart, instructions: insts})
		}
	}

	blockIDs := make(map[uint64]core.BlockID, len(blocks))
	for index := range blocks {
		blockIDs[blocks[index].start] = core.BlockID(index + 1)
	}
	return []function{{start: blocks[0].start, blocks: blocks}}, blockIDs, nil
}
