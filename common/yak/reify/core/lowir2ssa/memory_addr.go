package lowir2ssa

import (
	"container/heap"
	"fmt"
	"math"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

type addrSpace uint8

const (
	addrSpaceUnknown addrSpace = iota
	addrSpaceFrame
	addrSpaceConstant
	addrSpacePointer
)

type aliasResult uint8

const (
	aliasNo aliasResult = iota
	aliasMust
	aliasPartial
	aliasMay
)

// addrDesc is the canonical address and byte-range descriptor shared by static
// memory analysis and SSA emission. Bytes <= 0 always denotes unknown width
// (never guessed).
type addrDesc struct {
	Space       addrSpace
	ObjectID    string
	BaseVersion int64
	Offset      int64
	UOffset     uint64
	Bytes       int64
	PtrBits     uint16
	Known       bool
	RawKey      string
}

func addInt64Checked(a, b int64) (int64, bool) {
	if b > 0 && a > math.MaxInt64-b {
		return 0, false
	}
	if b < 0 && a < math.MinInt64-b {
		return 0, false
	}
	return a + b, true
}

func subInt64Checked(a, b int64) (int64, bool) {
	if b == math.MinInt64 {
		if a >= 0 {
			return 0, false
		}
		return a - b, true
	}
	return addInt64Checked(a, -b)
}

func ptrSpaceMax(bits uint16) uint64 {
	if bits == 32 {
		return math.MaxUint32
	}
	if bits == 16 {
		return math.MaxUint16
	}
	return math.MaxUint64
}

// addrIntervalsAlias compares two address descriptors without integer overflow
// or width guessing. Unknown width, wraparound, or unproven bases always
// degrade conservatively to aliasMay.
func addrIntervalsAlias(a, b addrDesc) aliasResult {
	// Cross-space independence: a stack frame object and an absolute constant
	// global/static address occupy disjoint memory regions.
	if a.Known && b.Known &&
		((a.Space == addrSpaceFrame && b.Space == addrSpaceConstant) ||
			(a.Space == addrSpaceConstant && b.Space == addrSpaceFrame)) {
		return aliasNo
	}
	if !a.Known || !b.Known || a.Bytes <= 0 || b.Bytes <= 0 {
		return aliasMay
	}
	if a.Space == addrSpaceUnknown || b.Space == addrSpaceUnknown || a.Space != b.Space {
		return aliasMay
	}
	if a.ObjectID == "" || a.ObjectID != b.ObjectID || a.BaseVersion != b.BaseVersion {
		return aliasMay
	}

	if a.Space == addrSpaceConstant {
		bits := a.PtrBits
		if b.PtrBits != 0 && (bits == 0 || b.PtrBits < bits) {
			bits = b.PtrBits
		}
		maxAddr := ptrSpaceMax(bits)
		aSpan := uint64(a.Bytes - 1)
		bSpan := uint64(b.Bytes - 1)
		if a.UOffset > maxAddr || b.UOffset > maxAddr || aSpan > maxAddr-a.UOffset || bSpan > maxAddr-b.UOffset {
			// Address wraps or exceeds target pointer address space.
			return aliasMay
		}
		aLast := a.UOffset + aSpan
		bLast := b.UOffset + bSpan
		if aLast < b.UOffset || bLast < a.UOffset {
			return aliasNo
		}
		if a.UOffset == b.UOffset && a.Bytes == b.Bytes {
			return aliasMust
		}
		return aliasPartial
	}

	// Signed offset space (addrSpaceFrame / addrSpacePointer).
	aSpan := a.Bytes - 1
	bSpan := b.Bytes - 1
	if (a.Offset > 0 && aSpan > math.MaxInt64-a.Offset) || (b.Offset > 0 && bSpan > math.MaxInt64-b.Offset) {
		return aliasMay
	}
	aLast := a.Offset + aSpan
	bLast := b.Offset + bSpan
	if aLast < b.Offset || bLast < a.Offset {
		return aliasNo
	}
	if a.Offset == b.Offset && a.Bytes == b.Bytes {
		return aliasMust
	}
	return aliasPartial
}

func (d addrDesc) toSlotInterval() slotInterval {
	if !d.Known {
		return slotInterval{}
	}
	return slotInterval{
		space:       d.Space,
		base:        d.ObjectID,
		baseVersion: d.BaseVersion,
		start:       d.Offset,
		ustart:      d.UOffset,
		width:       d.Bytes,
		ptrBits:     d.PtrBits,
		known:       true,
	}
}

func (s slotInterval) toAddrDesc() addrDesc {
	if !s.known {
		return addrDesc{}
	}
	sp := s.space
	if sp == addrSpaceUnknown {
		switch s.base {
		case "const":
			sp = addrSpaceConstant
		case "":
			sp = addrSpaceUnknown
		default:
			sp = addrSpaceFrame
		}
	}
	uoff := s.ustart
	if sp == addrSpaceConstant && uoff == 0 && s.start != 0 {
		uoff = uint64(s.start)
	}
	return addrDesc{
		Space:       sp,
		ObjectID:    s.base,
		BaseVersion: s.baseVersion,
		Offset:      s.start,
		UOffset:     uoff,
		Bytes:       s.width,
		PtrBits:     s.ptrBits,
		Known:       s.known,
	}
}

func (c *converter) targetPtrBits() uint16 {
	if c.pointer > 0 {
		return uint16(c.pointer * 8)
	}
	if c.facts.Registers.Width > 0 {
		return c.facts.Registers.Width
	}
	return 64
}

// resolveAddrDesc produces a canonical address descriptor for operand with the
// given byte width (<= 0 means unknown width).
func (c *converter) resolveAddrDesc(operand core.Operand, width int64) addrDesc {
	rawKey := c.addressMemoryKey(operand)
	ptrBits := c.targetPtrBits()

	if operand.Kind == core.OperandConstant {
		addr := literalUint64(operand.Literal)
		return addrDesc{
			Space:    addrSpaceConstant,
			ObjectID: "const",
			Offset:   int64(addr),
			UOffset:  addr,
			Bytes:    width,
			PtrBits:  ptrBits,
			Known:    true,
			RawKey:   rawKey,
		}
	}
	if operand.Kind != core.OperandValue {
		return addrDesc{RawKey: rawKey, Bytes: width, PtrBits: ptrBits}
	}

	// 1. Constant absolute address via LowIR def chain or converted SSA value.
	if addr, ok := c.staticConstUint64(operand.Value, 0); ok {
		return addrDesc{
			Space:    addrSpaceConstant,
			ObjectID: "const",
			Offset:   int64(addr),
			UOffset:  addr,
			Bytes:    width,
			PtrBits:  ptrBits,
			Known:    true,
			RawKey:   rawKey,
		}
	}

	// 2. Proven entry_sp-relative frame offset via SSA definition chain.
	if val := c.val(operand.Value); val != nil {
		if off, ok := c.frameOffsetValue(val, 0); ok {
			return addrDesc{
				Space:    addrSpaceFrame,
				ObjectID: "entry_sp",
				Offset:   off,
				Bytes:    width,
				PtrBits:  ptrBits,
				Known:    true,
				RawKey:   rawKey,
			}
		}
	}

	// 3. Exact static SP/FP delta tracking from function entry (handles prologues
	// like push ebp; mov ebp, esp; sub esp, N without conflating distinct dynamic SP
	// values across divergent branches).
	if off, ok := c.staticFrameValOff[operand.Value]; ok {
		return addrDesc{
			Space:       addrSpaceFrame,
			ObjectID:    "entry_sp",
			BaseVersion: 0,
			Offset:      off,
			Bytes:       width,
			PtrBits:     ptrBits,
			Known:       true,
			RawKey:      rawKey,
		}
	}

	// 4. Static LowIR frame offset chain (only when SP/FP was not redefined to
	// an unknown value; preserves distinct base identity between rsp and rbp
	// unless proven equal via entry_sp above).
	if base, baseValID, off, ok := c.resolveStaticFrameOffsetVersioned(operand.Value, 0, make(map[core.ValueID]bool)); ok {
		obj := "reg:" + base
		if base == c.registerView(c.facts.Frame.StackPointer, 0).canonical && !c.spRedefined {
			obj = "entry_sp"
			baseValID = 0
		}
		return addrDesc{
			Space:       addrSpaceFrame,
			ObjectID:    obj,
			BaseVersion: baseValID,
			Offset:      off,
			Bytes:       width,
			PtrBits:     ptrBits,
			Known:       true,
			RawKey:      rawKey,
		}
	}

	// 4. General pointer base + signed constant offset (same SSA base value).
	if baseID, off, ok := c.resolvePointerBaseOffset(operand.Value, 0, make(map[core.ValueID]bool)); ok {
		return addrDesc{
			Space:       addrSpacePointer,
			ObjectID:    fmt.Sprintf("val:%d", baseID),
			BaseVersion: baseID,
			Offset:      off,
			Bytes:       width,
			PtrBits:     ptrBits,
			Known:       true,
			RawKey:      rawKey,
		}
	}

	return addrDesc{RawKey: rawKey, Bytes: width, PtrBits: ptrBits}
}

// resolveStaticFrameOffsetVersioned resolves a constant signed offset from a
// stack/frame register read with overflow checks and tracks the base read's
// ValueID so two reads across an SP redefinition never falsely equate.
func (c *converter) resolveStaticFrameOffsetVersioned(id core.ValueID, depth int, visiting map[core.ValueID]bool) (string, int64, int64, bool) {
	if depth > 16 || visiting[id] {
		return "", 0, 0, false
	}
	def, ok := c.defOf(id)
	if !ok {
		return "", 0, 0, false
	}
	visiting[id] = true

	switch def.Kind {
	case core.OpReadRegister:
		if len(def.Operands) > 0 {
			canon := c.registerView(def.Operands[0].Name, def.Operands[0].Type.Bits).canonical
			if canon != "" {
				spCanon := c.registerView(c.facts.Frame.StackPointer, 0).canonical
				fpCanon := ""
				if fp := c.facts.Frame.FramePointer; fp != "" {
					fpCanon = c.registerView(fp, 0).canonical
				}
				if canon == spCanon || (fpCanon != "" && canon == fpCanon) {
					bv := int64(id)
					if v := c.val(id); v != nil {
						bv = v.GetId()
					}
					return canon, bv, 0, true
				}
			}
		}
	case core.OpCopy:
		if len(def.Operands) > 0 && def.Operands[0].Kind == core.OperandValue {
			return c.resolveStaticFrameOffsetVersioned(def.Operands[0].Value, depth+1, visiting)
		}
	case core.OpOr, core.OpXor:
		if len(def.Operands) >= 2 {
			a, b := def.Operands[0], def.Operands[1]
			if def.Kind == core.OpOr && a.Kind == core.OperandValue && b.Kind == core.OperandValue && a.Value == b.Value {
				return c.resolveStaticFrameOffsetVersioned(a.Value, depth+1, visiting)
			}
			if imm, okImm := c.constOperandSigned(b); okImm && imm == 0 && a.Kind == core.OperandValue {
				return c.resolveStaticFrameOffsetVersioned(a.Value, depth+1, visiting)
			}
			if imm, okImm := c.constOperandSigned(a); okImm && imm == 0 && b.Kind == core.OperandValue {
				return c.resolveStaticFrameOffsetVersioned(b.Value, depth+1, visiting)
			}
		}
	case core.OpAdd:
		if len(def.Operands) >= 2 {
			if imm, okImm := c.constOperandSigned(def.Operands[1]); okImm && def.Operands[0].Kind == core.OperandValue {
				if base, bv, off, ok := c.resolveStaticFrameOffsetVersioned(def.Operands[0].Value, depth+1, visiting); ok {
					if sum, okAdd := addInt64Checked(off, imm); okAdd {
						return base, bv, sum, true
					}
				}
			}
			if imm, okImm := c.constOperandSigned(def.Operands[0]); okImm && def.Operands[1].Kind == core.OperandValue {
				if base, bv, off, ok := c.resolveStaticFrameOffsetVersioned(def.Operands[1].Value, depth+1, visiting); ok {
					if sum, okAdd := addInt64Checked(off, imm); okAdd {
						return base, bv, sum, true
					}
				}
			}
		}
	case core.OpSub:
		if len(def.Operands) >= 2 && def.Operands[0].Kind == core.OperandValue {
			if imm, okImm := c.constOperandSigned(def.Operands[1]); okImm {
				if base, bv, off, ok := c.resolveStaticFrameOffsetVersioned(def.Operands[0].Value, depth+1, visiting); ok {
					if diff, okSub := subInt64Checked(off, imm); okSub {
						return base, bv, diff, true
					}
				}
			}
		}
	}
	return "", 0, 0, false
}

func (c *converter) resolvePointerBaseOffset(id core.ValueID, depth int, visiting map[core.ValueID]bool) (int64, int64, bool) {
	if depth > 16 || visiting[id] {
		return 0, 0, false
	}
	def, ok := c.defOf(id)
	if !ok {
		if v := c.val(id); v != nil {
			return v.GetId(), 0, true
		}
		return int64(id), 0, true
	}
	visiting[id] = true

	switch def.Kind {
	case core.OpCopy:
		if len(def.Operands) > 0 && def.Operands[0].Kind == core.OperandValue {
			return c.resolvePointerBaseOffset(def.Operands[0].Value, depth+1, visiting)
		}
	case core.OpAdd:
		if len(def.Operands) >= 2 {
			if imm, okImm := c.constOperandSigned(def.Operands[1]); okImm && def.Operands[0].Kind == core.OperandValue {
				if base, off, okBase := c.resolvePointerBaseOffset(def.Operands[0].Value, depth+1, visiting); okBase {
					if sum, okAdd := addInt64Checked(off, imm); okAdd {
						return base, sum, true
					}
				}
			}
			if imm, okImm := c.constOperandSigned(def.Operands[0]); okImm && def.Operands[1].Kind == core.OperandValue {
				if base, off, okBase := c.resolvePointerBaseOffset(def.Operands[1].Value, depth+1, visiting); okBase {
					if sum, okAdd := addInt64Checked(off, imm); okAdd {
						return base, sum, true
					}
				}
			}
		}
		return 0, 0, false
	case core.OpSub:
		if len(def.Operands) >= 2 && def.Operands[0].Kind == core.OperandValue {
			if imm, okImm := c.constOperandSigned(def.Operands[1]); okImm {
				if base, off, okBase := c.resolvePointerBaseOffset(def.Operands[0].Value, depth+1, visiting); okBase {
					if diff, okSub := subInt64Checked(off, imm); okSub {
						return base, diff, true
					}
				}
			}
		}
		return 0, 0, false
	case core.OpTruncate, core.OpZeroExtend, core.OpSignExtend:
		// Truncation/casts on pointers can lose upper bits; treat as opaque.
		return 0, 0, false
	}
	if v := c.val(id); v != nil {
		return v.GetId(), 0, true
	}
	return int64(id), 0, true
}

func (c *converter) staticConstUint64(id core.ValueID, depth int) (uint64, bool) {
	if depth > 16 || id == 0 {
		return 0, false
	}
	if def, ok := c.defOf(id); ok && def != nil {
		switch def.Kind {
		case core.OpConstant:
			if len(def.Operands) > 0 && len(def.Operands[0].Literal) > 0 {
				return literalUint64(def.Operands[0].Literal), true
			}
		case core.OpCopy:
			if len(def.Operands) > 0 && def.Operands[0].Kind == core.OperandValue {
				return c.staticConstUint64(def.Operands[0].Value, depth+1)
			}
		}
	}
	return c.constantAddress(id)
}

func (c *converter) staticConstSigned(id core.ValueID, depth int) (int64, bool) {
	if depth > 16 || id == 0 {
		return 0, false
	}
	if def, ok := c.defOf(id); ok && def != nil {
		switch def.Kind {
		case core.OpConstant:
			if len(def.Operands) > 0 && len(def.Operands[0].Literal) > 0 {
				bits := def.Operands[0].Type.Bits
				if bits == 0 && len(def.Results) > 0 {
					bits = def.Results[0].Type.Bits
				}
				return signExtendLiteral(def.Operands[0].Literal, bits), true
			}
		case core.OpCopy:
			if len(def.Operands) > 0 && def.Operands[0].Kind == core.OperandValue {
				return c.staticConstSigned(def.Operands[0].Value, depth+1)
			}
		}
	}
	if imm, ok := c.constantAddress(id); ok {
		return int64(imm), true
	}
	return 0, false
}

func (c *converter) constOperandSigned(op core.Operand) (int64, bool) {
	switch op.Kind {
	case core.OperandConstant:
		if len(op.Literal) == 0 {
			return 0, false
		}
		return signExtendLiteral(op.Literal, op.Type.Bits), true
	case core.OperandValue:
		return c.staticConstSigned(op.Value, 0)
	}
	return 0, false
}

func signExtendLiteral(lit []byte, bits uint16) int64 {
	raw := literalUint64(lit)
	b := bits
	if b == 0 {
		b = uint16(len(lit) * 8)
	}
	if b == 0 || b >= 64 {
		return int64(raw)
	}
	shift := 64 - b
	return int64(raw<<shift) >> shift
}

func (c *converter) detectStackPointerRedefined(function core.Function) bool {
	spCanon := ""
	if sp := c.facts.Frame.StackPointer; sp != "" {
		spCanon = c.registerView(sp, 0).canonical
	}
	if spCanon == "" {
		return false
	}
	for _, b := range function.Blocks {
		for _, inst := range b.Instructions {
			if inst.Kind == core.OpWriteRegister && len(inst.Operands) >= 1 {
				if c.registerView(inst.Operands[0].Name, inst.Operands[0].Type.Bits).canonical == spCanon {
					return true
				}
			}
		}
	}
	return false
}

// computeStaticFrameOffsets performs a conservative monotone fixed-point pass
// over SP/FP constant deltas relative to entry_sp. Any join with differing
// deltas or non-constant write degrades to Top (unknown), while straight-line
// prologues (push ebp; mov ebp, esp; sub esp, N) resolve exact entry_sp offsets.
func (c *converter) computeStaticFrameOffsets(function core.Function) {
	c.staticFrameValOff = resetMap(c.staticFrameValOff)
	spCanon := ""
	if sp := c.facts.Frame.StackPointer; sp != "" {
		spCanon = c.registerView(sp, 0).canonical
	}
	if spCanon == "" || len(function.Blocks) == 0 {
		return
	}
	fpCanon := ""
	if fp := c.facts.Frame.FramePointer; fp != "" {
		fpCanon = c.registerView(fp, 0).canonical
	}
	type deltaLat struct {
		state uint8 // 0=bottom(unreached), 1=known, 2=top(unknown)
		off   int64
	}
	meet := func(a, b deltaLat) deltaLat {
		if a.state == 0 {
			return b
		}
		if b.state == 0 {
			return a
		}
		if a.state == 1 && b.state == 1 && a.off == b.off {
			return a
		}
		return deltaLat{state: 2}
	}
	type frameRegState struct {
		sp deltaLat
		fp deltaLat
	}
	inState := make(map[core.BlockID]frameRegState, len(function.Blocks))
	outState := make(map[core.BlockID]frameRegState, len(function.Blocks))
	entryID := function.Blocks[0].ID
	if c.cfg != nil && c.cfg.Entry != 0 {
		entryID = c.cfg.Entry
	}
	inState[entryID] = frameRegState{
		sp: deltaLat{state: 1, off: 0},
		fp: deltaLat{state: 2},
	}

	valOff := make(map[core.ValueID]deltaLat, 64)
	resolveVal := func(id core.ValueID) (int64, bool) {
		if d, ok := valOff[id]; ok && d.state == 1 {
			return d.off, true
		}
		return 0, false
	}

	// RPO-priority worklist fixed point: only recompute blocks whose
	// predecessor state changed, instead of rescanning every block per round.
	succs := make(map[core.BlockID][]core.BlockID, len(function.Blocks))
	for _, blk := range function.Blocks {
		for _, pred := range c.predsOf[blk.ID] {
			succs[pred] = append(succs[pred], blk.ID)
		}
	}
	rank := make(map[core.BlockID]int, len(function.Blocks))
	for i, id := range reversePostorder(entryID, succs) {
		rank[id] = i
	}
	for i, blk := range function.Blocks {
		if _, ok := rank[blk.ID]; !ok {
			rank[blk.ID] = len(rank) + i
		}
	}
	work := &rpoBlockQueue{rank: rank}
	heap.Init(work)
	heap.Push(work, entryID)
	inQueue := map[core.BlockID]bool{entryID: true}
	maxPops := (len(function.Blocks)*4 + 16) * (len(function.Blocks) + 1)
	pops := 0
	blocksByID := make(map[core.BlockID]core.Block, len(function.Blocks))
	for _, blk := range function.Blocks {
		blocksByID[blk.ID] = blk
	}
	for work.Len() > 0 && pops < maxPops {
		bid := heap.Pop(work).(core.BlockID)
		inQueue[bid] = false
		pops++
		blk, ok := blocksByID[bid]
		if !ok {
			continue
		}
		var cur frameRegState
		if bid == entryID {
			cur = inState[entryID]
		} else {
			for _, p := range c.predsOf[blk.ID] {
				if ps, ok := outState[p]; ok {
					cur.sp = meet(cur.sp, ps.sp)
					cur.fp = meet(cur.fp, ps.fp)
				}
			}
			if cur.sp.state == 0 && cur.fp.state == 0 {
				continue
			}
		}
		for _, inst := range blk.Instructions {
			switch inst.Kind {
			case core.OpReadRegister:
				if len(inst.Operands) > 0 && len(inst.Results) > 0 {
					canon := c.registerView(inst.Operands[0].Name, inst.Operands[0].Type.Bits).canonical
					if canon == spCanon {
						valOff[inst.Results[0].ID] = cur.sp
					} else if fpCanon != "" && canon == fpCanon {
						valOff[inst.Results[0].ID] = cur.fp
					}
				}
			case core.OpCopy:
				if len(inst.Operands) > 0 && len(inst.Results) > 0 && inst.Operands[0].Kind == core.OperandValue {
					if d, ok := valOff[inst.Operands[0].Value]; ok {
						valOff[inst.Results[0].ID] = d
					}
				}
			case core.OpOr, core.OpXor:
				if len(inst.Operands) >= 2 && len(inst.Results) > 0 {
					a, b := inst.Operands[0], inst.Operands[1]
					if inst.Kind == core.OpOr && a.Kind == core.OperandValue && b.Kind == core.OperandValue && a.Value == b.Value {
						if base, okBase := resolveVal(a.Value); okBase {
							valOff[inst.Results[0].ID] = deltaLat{state: 1, off: base}
							break
						}
					}
					if a.Kind == core.OperandValue {
						if base, okBase := resolveVal(a.Value); okBase {
							if imm, okImm := c.constOperandSigned(b); okImm && imm == 0 {
								valOff[inst.Results[0].ID] = deltaLat{state: 1, off: base}
							}
						}
					}
					if b.Kind == core.OperandValue {
						if base, okBase := resolveVal(b.Value); okBase {
							if imm, okImm := c.constOperandSigned(a); okImm && imm == 0 {
								valOff[inst.Results[0].ID] = deltaLat{state: 1, off: base}
							}
						}
					}
				}
			case core.OpAdd:
				if len(inst.Operands) >= 2 && len(inst.Results) > 0 {
					a, b := inst.Operands[0], inst.Operands[1]
					if a.Kind == core.OperandValue {
						if base, okBase := resolveVal(a.Value); okBase {
							if imm, okImm := c.constOperandSigned(b); okImm {
								if sum, okSum := addInt64Checked(base, imm); okSum {
									valOff[inst.Results[0].ID] = deltaLat{state: 1, off: sum}
								}
							}
						}
					}
					if b.Kind == core.OperandValue {
						if base, okBase := resolveVal(b.Value); okBase {
							if imm, okImm := c.constOperandSigned(a); okImm {
								if sum, okSum := addInt64Checked(base, imm); okSum {
									valOff[inst.Results[0].ID] = deltaLat{state: 1, off: sum}
								}
							}
						}
					}
				}
			case core.OpSub:
				if len(inst.Operands) >= 2 && len(inst.Results) > 0 {
					a, b := inst.Operands[0], inst.Operands[1]
					if a.Kind == core.OperandValue {
						if base, okBase := resolveVal(a.Value); okBase {
							if imm, okImm := c.constOperandSigned(b); okImm {
								if diff, okDiff := subInt64Checked(base, imm); okDiff {
									valOff[inst.Results[0].ID] = deltaLat{state: 1, off: diff}
								}
							}
						}
					}
				}
			case core.OpWriteRegister:
				if len(inst.Operands) >= 2 {
					canon := c.registerView(inst.Operands[0].Name, inst.Operands[0].Type.Bits).canonical
					if canon == spCanon || (fpCanon != "" && canon == fpCanon) {
						next := deltaLat{state: 2}
						if inst.Operands[1].Kind == core.OperandValue {
							if d, ok := valOff[inst.Operands[1].Value]; ok && d.state == 1 {
								next = d
							}
						}
						if canon == spCanon {
							cur.sp = next
						} else {
							cur.fp = next
						}
					}
				}
			}
		}
		prev, existed := outState[blk.ID]
		if !existed || prev != cur {
			outState[blk.ID] = cur
			for _, next := range succs[blk.ID] {
				if !inQueue[next] {
					inQueue[next] = true
					heap.Push(work, next)
				}
			}
		}
	}

	for id, d := range valOff {
		if d.state == 1 {
			c.staticFrameValOff[id] = d.off
		}
	}
	if c.staticSPInOff == nil {
		c.staticSPInOff = make(map[core.BlockID]int64, len(inState))
	}
	for bid, st := range inState {
		if st.sp.state == 1 {
			c.staticSPInOff[bid] = st.sp.off
		}
	}
}
