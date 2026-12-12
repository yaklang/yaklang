package csource

import (
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// evalConstInt evaluates provably constant integer SSA expressions (constants,
// same/wider integer casts, constant arithmetic, and algebraic zero/all-ones
// identities such as x^x, x-x, x&0, x*0, and (x*(x+1))&1).
func (e *ssaEmitter) evalConstInt(value ssa.Value, depth int) (int64, bool) {
	if value == nil || depth > 12 {
		return 0, false
	}
	id := value.GetId()
	if e.constIntCache != nil {
		if entry, ok := e.constIntCache[id]; ok {
			if entry.ok || entry.missDepth <= depth {
				return entry.val, entry.ok
			}
		}
	}
	if e.constIntActive != nil && e.constIntActive[id] {
		return 0, false
	}
	if e.constIntActive == nil {
		e.constIntActive = make(map[int64]bool, 32)
	}
	if e.constIntCache == nil {
		e.constIntCache = make(map[int64]constIntCacheEntry, 64)
	}
	e.constIntActive[id] = true
	resVal, resOK := e.evalConstIntUncached(value, depth)
	delete(e.constIntActive, id)
	if resOK {
		e.constIntCache[id] = constIntCacheEntry{val: resVal, ok: true}
	} else if prev, exists := e.constIntCache[id]; !exists || depth < prev.missDepth {
		e.constIntCache[id] = constIntCacheEntry{ok: false, missDepth: depth}
	}
	return resVal, resOK
}

func (e *ssaEmitter) evalConstIntUncached(value ssa.Value, depth int) (int64, bool) {
	if constant, ok := ssa.ToConstInst(value); ok {
		return constInt(constant)
	}
	if cast, ok := ssa.ToTypeCast(value); ok && cast != nil {
		inner, ok := e.getValue(cast.Value)
		if !ok || inner == nil {
			return 0, false
		}
		v, ok := e.evalConstInt(inner, depth+1)
		if !ok {
			return 0, false
		}
		typ := e.cType(value.GetType())
		return truncateForCType(v, typ), true
	}
	if unop, ok := ssa.ToUnOp(value); ok && unop != nil {
		inner, ok := e.getValue(unop.X)
		if !ok || inner == nil {
			return 0, false
		}
		v, ok := e.evalConstInt(inner, depth+1)
		if !ok {
			return 0, false
		}
		switch unop.Op {
		case ssa.OpNot:
			if v == 0 {
				return 1, true
			}
			return 0, true
		case ssa.OpSub:
			return -v, true
		}
		return 0, false
	}
	if binop, ok := ssa.ToBinOp(value); ok && binop != nil {
		left, _ := e.getValue(binop.X)
		right, _ := e.getValue(binop.Y)
		if left == nil || right == nil {
			return 0, false
		}
		// Algebraic identities independent of operand runtime value.
		if binop.X == binop.Y && !e.isFloatSSAValue(left) {
			switch binop.Op {
			case ssa.OpXor, ssa.OpSub:
				return 0, true
			case ssa.OpEq, ssa.OpLtEq, ssa.OpGtEq:
				return 1, true
			case ssa.OpNotEq, ssa.OpLt, ssa.OpGt:
				return 0, true
			}
		}
		lv, lok := e.evalConstInt(left, depth+1)
		rv, rok := e.evalConstInt(right, depth+1)
		if lok && rok {
			return evalConstBinOp(binop.Op, lv, rv, e.cType(left.GetType()), e.cType(value.GetType()))
		}
		// Single-sided absorbing identities: x & 0 == 0, x * 0 == 0.
		if (binop.Op == ssa.OpAnd || binop.Op == ssa.OpMul) && ((lok && lv == 0) || (rok && rv == 0)) {
			return 0, true
		}
		// Opaque even-product predicate: (x * (x + 1)) & 1 == 0 or (x * (x - 1)) & 1 == 0.
		if binop.Op == ssa.OpAnd {
			if rok && rv == 1 && e.isProvablyEven(left, depth+1) {
				return 0, true
			}
			if lok && lv == 1 && e.isProvablyEven(right, depth+1) {
				return 0, true
			}
			if e.areBitwiseComplements(left, right, depth+1) {
				return 0, true
			}
		}
		if binop.Op == ssa.OpOr && e.areBitwiseComplements(left, right, depth+1) {
			return -1, true
		}
		if binop.Op == ssa.OpXor && e.areBitwiseComplements(left, right, depth+1) {
			return -1, true
		}
		// Non-zero guaranteed OR: (x | nonZero) != 0 -> 1, (x | nonZero) == 0 -> 0.
		if binop.Op == ssa.OpEq || binop.Op == ssa.OpNotEq {
			if rok && rv == 0 && e.isProvablyNonZero(left, depth+1) {
				if binop.Op == ssa.OpNotEq {
					return 1, true
				}
				return 0, true
			}
			if lok && lv == 0 && e.isProvablyNonZero(right, depth+1) {
				if binop.Op == ssa.OpNotEq {
					return 1, true
				}
				return 0, true
			}
		}
	}
	return 0, false
}

func (e *ssaEmitter) evalConstBool(value ssa.Value, depth int) (bool, bool) {
	v, ok := e.evalConstInt(value, depth)
	if !ok {
		return false, false
	}
	return v != 0, true
}

func (e *ssaEmitter) isFloatSSAValue(v ssa.Value) bool {
	if v == nil || v.GetType() == nil {
		return false
	}
	s := v.GetType().String()
	return s == "f32" || s == "f64" || s == "float" || s == "double"
}

func (e *ssaEmitter) unwrapCastValue(v ssa.Value) ssa.Value {
	for depth := 0; depth < 4 && v != nil; depth++ {
		cast, ok := ssa.ToTypeCast(v)
		if !ok || cast == nil {
			break
		}
		inner, ok := e.getValue(cast.Value)
		if !ok || inner == nil {
			break
		}
		v = inner
	}
	return v
}

func (e *ssaEmitter) areBitwiseComplements(a, b ssa.Value, depth int) bool {
	if a == nil || b == nil || depth > 12 {
		return false
	}
	if bo, ok := ssa.ToBinOp(a); ok && bo.Op == ssa.OpXor && bo.X == b.GetId() {
		if k, okK := e.evalConstInt(e.mustGetValue(bo.Y), depth+1); okK && k == -1 {
			return true
		}
	}
	if bo, ok := ssa.ToBinOp(b); ok && bo.Op == ssa.OpXor && bo.X == a.GetId() {
		if k, okK := e.evalConstInt(e.mustGetValue(bo.Y), depth+1); okK && k == -1 {
			return true
		}
	}
	return false
}

func (e *ssaEmitter) mustGetValue(id int64) ssa.Value {
	v, _ := e.getValue(id)
	return v
}

func (e *ssaEmitter) isProvablyEven(v ssa.Value, depth int) bool {
	if v == nil || depth > 8 {
		return false
	}
	v = e.unwrapCastValue(v)
	bo, ok := ssa.ToBinOp(v)
	if !ok || bo == nil {
		return false
	}
	left, _ := e.getValue(bo.X)
	right, _ := e.getValue(bo.Y)
	switch bo.Op {
	case ssa.OpShl:
		if k, okK := e.evalConstInt(right, depth+1); okK && k >= 1 {
			return true
		}
	case ssa.OpMul:
		if k, okK := e.evalConstInt(left, depth+1); okK && (k&1) == 0 {
			return true
		}
		if k, okK := e.evalConstInt(right, depth+1); okK && (k&1) == 0 {
			return true
		}
		// Consecutive integers: x * (x + 1) or x * (x - 1).
		if e.isOffsetByOne(left, right, depth+1) || e.isOffsetByOne(right, left, depth+1) {
			return true
		}
	}
	return false
}

func (e *ssaEmitter) isOffsetByOne(base, shifted ssa.Value, depth int) bool {
	if base == nil || shifted == nil || depth > 12 {
		return false
	}
	base = e.unwrapCastValue(base)
	shifted = e.unwrapCastValue(shifted)
	bo, ok := ssa.ToBinOp(shifted)
	if !ok || bo == nil {
		return false
	}
	if bo.Op != ssa.OpAdd && bo.Op != ssa.OpSub {
		return false
	}
	x, _ := e.getValue(bo.X)
	y, _ := e.getValue(bo.Y)
	if x == nil || y == nil {
		return false
	}
	if e.unwrapCastValue(x).GetId() == base.GetId() {
		if k, okK := e.evalConstInt(y, depth+1); okK && (k == 1 || k == -1) {
			return true
		}
	}
	if bo.Op == ssa.OpAdd && e.unwrapCastValue(y).GetId() == base.GetId() {
		if k, okK := e.evalConstInt(x, depth+1); okK && (k == 1 || k == -1) {
			return true
		}
	}
	return false
}

func (e *ssaEmitter) isProvablyNonZero(v ssa.Value, depth int) bool {
	if v == nil || depth > 6 {
		return false
	}
	v = e.unwrapCastValue(v)
	bo, ok := ssa.ToBinOp(v)
	if !ok || bo == nil || bo.Op != ssa.OpOr {
		return false
	}
	if k, okK := e.evalConstInt(e.mustGetValue(bo.X), depth+1); okK && k != 0 {
		return true
	}
	if k, okK := e.evalConstInt(e.mustGetValue(bo.Y), depth+1); okK && k != 0 {
		return true
	}
	return false
}

func truncateForCType(v int64, typ *CType) int64 {
	if typ == nil || typ.Bits == 0 || typ.Bits >= 64 {
		return v
	}
	switch typ.Bits {
	case 1:
		if v != 0 {
			return 1
		}
		return 0
	case 8:
		if typ.Signed {
			return int64(int8(v))
		}
		return int64(uint8(v))
	case 16:
		if typ.Signed {
			return int64(int16(v))
		}
		return int64(uint16(v))
	case 32:
		if typ.Signed {
			return int64(int32(v))
		}
		return int64(uint32(v))
	}
	return v
}

func evalConstBinOp(op ssa.BinaryOpcode, a, b int64, cmpType, resType *CType) (int64, bool) {
	signed := cmpType != nil && cmpType.Signed
	ua, ub := uint64(a), uint64(b)
	var out int64
	switch op {
	case ssa.OpAdd:
		out = a + b
	case ssa.OpSub:
		out = a - b
	case ssa.OpMul:
		out = a * b
	case ssa.OpAnd:
		out = a & b
	case ssa.OpOr:
		out = a | b
	case ssa.OpXor:
		out = a ^ b
	case ssa.OpShl:
		out = int64(ua << (ub & 63))
	case ssa.OpShr:
		if signed {
			out = a >> (ub & 63)
		} else {
			out = int64(ua >> (ub & 63))
		}
	case ssa.OpEq:
		if ua == ub {
			return 1, true
		}
		return 0, true
	case ssa.OpNotEq:
		if ua != ub {
			return 1, true
		}
		return 0, true
	case ssa.OpLt:
		if (signed && a < b) || (!signed && ua < ub) {
			return 1, true
		}
		return 0, true
	case ssa.OpLtEq:
		if (signed && a <= b) || (!signed && ua <= ub) {
			return 1, true
		}
		return 0, true
	case ssa.OpGt:
		if (signed && a > b) || (!signed && ua > ub) {
			return 1, true
		}
		return 0, true
	case ssa.OpGtEq:
		if (signed && a >= b) || (!signed && ua >= ub) {
			return 1, true
		}
		return 0, true
	default:
		return 0, false
	}
	return truncateForCType(out, resType), true
}

// computeReachableBlocks computes the set of basic blocks reachable from entry
// after folding provably constant branches (`if (const)` and `T == F`).
func (e *ssaEmitter) computeReachableBlocks(fn *ssa.Function) map[int64]bool {
	if fn == nil || len(fn.Blocks) == 0 {
		return nil
	}
	reachable := make(map[int64]bool, len(fn.Blocks))
	queue := make([]int64, 0, len(fn.Blocks))
	enqueue := func(bid int64) {
		if bid != 0 && !reachable[bid] {
			reachable[bid] = true
			queue = append(queue, bid)
		}
	}
	enqueue(fn.Blocks[0])
	for head := 0; head < len(queue); head++ {
		blk, ok := e.getBlock(queue[head])
		if !ok || blk == nil {
			continue
		}
		for _, id := range blk.Insts {
			inst, ok := e.getInst(id)
			if !ok || inst == nil {
				continue
			}
			switch t := inst.(type) {
			case *ssa.Jump:
				enqueue(t.To)
			case *ssa.If:
				if t.True == t.False {
					enqueue(t.True)
				} else if cond, okC := e.getValue(t.Cond); okC && cond != nil {
					if b, okB := e.evalConstBool(cond, 0); okB {
						if b {
							enqueue(t.True)
						} else {
							enqueue(t.False)
						}
					} else {
						enqueue(t.True)
						enqueue(t.False)
					}
				} else {
					enqueue(t.True)
					enqueue(t.False)
				}
			case *ssa.Switch:
				if t.DefaultBlock != nil {
					enqueue(t.DefaultBlock.GetId())
				}
				for _, lbl := range t.Label {
					enqueue(lbl.Dest)
				}
			}
		}
	}
	return reachable
}

// storeCoalescePlan maps individual Effect pointers inside a basic block to
// either a coalesced memset/memcpy emission (on the final store of a provably
// safe contiguous stack-store run) or skip (for earlier stores folded into it).
type storeCoalescePlan struct {
	skip map[*ssamachine.Effect]bool
	emit map[*ssamachine.Effect]string
}

type pendingStackStore struct {
	eff   *ssamachine.Effect
	off   int64
	width int
	val   uint64
}

func (e *ssaEmitter) buildBlockStoreCoalescePlan(block *ssa.BasicBlock) *storeCoalescePlan {
	if block == nil || e.frameSize == 0 {
		return nil
	}
	var order binary.ByteOrder = binary.LittleEndian
	if e.artifact != nil && e.artifact.Target.ByteOrder == core.BigEndian {
		order = binary.BigEndian
	}
	var plan *storeCoalescePlan
	ensurePlan := func() *storeCoalescePlan {
		if plan == nil {
			plan = &storeCoalescePlan{
				skip: make(map[*ssamachine.Effect]bool),
				emit: make(map[*ssamachine.Effect]string),
			}
		}
		return plan
	}

	var run []pendingStackStore
	flushRun := func() {
		defer func() { run = run[:0] }()
		if len(run) < 2 {
			return
		}
		minOff := run[0].off
		maxOff := run[0].off + int64(run[0].width)
		for _, st := range run[1:] {
			if st.off < minOff {
				minOff = st.off
			}
			if end := st.off + int64(st.width); end > maxOff {
				maxOff = end
			}
		}
		span := int(maxOff - minOff)
		if span <= 0 || span > 4096 {
			return
		}
		// Require meaningful coalescing benefit: >= 8 bytes or >= 4 narrow writes.
		if span < 8 && len(run) < 4 {
			return
		}
		// Ensure target range fits cleanly inside the function's allocated frame
		// and never overlaps any named C local variable (which lives outside
		// __reify_frame_N as its own C declaration).
		if minOff < -int64(e.frameSize) || maxOff > int64(e.frameAbove) {
			return
		}
		for _, local := range e.locals {
			size := local.Local.Size
			if size <= 0 {
				size = local.Local.Type.SizeBytes()
			}
			if size <= 0 {
				size = 8
			}
			if minOff < local.Offset+size && maxOff > local.Offset {
				return
			}
			if local.HasAlt && minOff < local.AltOffset+size && maxOff > local.AltOffset {
				return
			}
		}
		buf := make([]byte, span)
		written := make([]bool, span)
		// Replay in exact program order so overlapping stores keep last-write semantics.
		for _, st := range run {
			base := int(st.off - minOff)
			var tmp [8]byte
			switch st.width {
			case 1:
				tmp[0] = byte(st.val)
			case 2:
				order.PutUint16(tmp[:2], uint16(st.val))
			case 4:
				order.PutUint32(tmp[:4], uint32(st.val))
			case 8:
				order.PutUint64(tmp[:8], st.val)
			default:
				return
			}
			for k := 0; k < st.width; k++ {
				buf[base+k] = tmp[k]
				written[base+k] = true
			}
		}
		// Prove zero unwritten gaps so we never touch an unrelated stack byte.
		for _, w := range written {
			if !w {
				return
			}
		}
		allSame := true
		firstByte := buf[0]
		for _, b := range buf[1:] {
			if b != firstByte {
				allSame = false
				break
			}
		}
		addrExpr := formatFrameOffsetExpr(minOff)
		var stmt string
		if allSame {
			stmt = fmt.Sprintf("    memset(%s, 0x%02x, %d);\n", addrExpr, firstByte, span)
		} else {
			// Split a long leading zero run (>= 8 bytes) into memset + memcpy for readability.
			leadZeros := 0
			for leadZeros < len(buf) && buf[leadZeros] == 0 {
				leadZeros++
			}
			if leadZeros >= 8 && leadZeros < len(buf) {
				rem := buf[leadZeros:]
				stmt = fmt.Sprintf("    memset(%s, 0x00, %d);\n    memcpy(%s, %s, %d);\n",
					addrExpr, leadZeros, formatFrameOffsetExpr(minOff+int64(leadZeros)), formatCByteString(rem), len(rem))
			} else {
				stmt = fmt.Sprintf("    memcpy(%s, %s, %d);\n", addrExpr, formatCByteString(buf), span)
			}
		}
		p := ensurePlan()
		for i := 0; i < len(run)-1; i++ {
			p.skip[run[i].eff] = true
		}
		p.emit[run[len(run)-1].eff] = stmt
	}

	analyzedAny := false
	visitEffect := func(eff *ssamachine.Effect) {
		if eff == nil || eff.Address == nil {
			return
		}
		if eff.Kind != ssamachine.Store {
			// Any memory load acts as an alias/order barrier.
			flushRun()
			return
		}
		widthBytes := int(eff.Width / 8)
		if widthBytes != 1 && widthBytes != 2 && widthBytes != 4 && widthBytes != 8 {
			flushRun()
			return
		}
		val, okConst := e.evalConstInt(eff.Value, 0)
		if !okConst {
			// Check whether this is the skipped saved-FP slot only when we already
			// have an active run so non-constant stores don't populate analyzeCache.
			if len(run) > 0 && e.frame.FPSet && e.savedFrameSlot && eff.Width == uint16(e.p.pointerSize*8) {
				analyzedAny = true
				info := e.analyze(eff.Address, 0)
				if !info.failed && info.base == "frame" && info.disp == -e.p.pointerSize && info.disp == e.frame.FP {
					return
				}
			}
			flushRun()
			return
		}
		analyzedAny = true
		info := e.analyze(eff.Address, 0)
		if info.failed {
			flushRun()
			return
		}
		// Ignore the saved-FP slot skipped by e.effect().
		if info.base == "frame" && e.frame.FPSet && e.savedFrameSlot && info.disp == -e.p.pointerSize && info.disp == e.frame.FP && eff.Width == uint16(e.p.pointerSize*8) {
			return
		}
		if info.base != "frame" || info.index != "" {
			flushRun()
			return
		}
		// Never coalesce stores targeting a named/recovered stack local:
		// named locals are emitted as separate C variables rather than slots
		// inside __reify_frame_N.
		if info.local != nil {
			flushRun()
			return
		}
		// Never bake link-time image addresses (string literals, rodata/data
		// pointers, or function addresses) as raw bytes inside memcpy.
		if vt := e.valueType(eff.Value.GetId()); vt != nil && vt.Kind == TypePointer {
			flushRun()
			return
		}
		if widthBytes == int(e.p.pointerSize) && val != 0 {
			addr := uint64(val)
			if e.p.bits == 32 {
				addr = uint64(uint32(addr))
			}
			if e.funcByAddr[addr] != "" {
				flushRun()
				return
			}
			if e.artifact != nil && e.artifact.Image != nil {
				if _, okSec := e.artifact.Image.SectionAt(addr); okSec {
					flushRun()
					return
				}
			}
		}
		run = append(run, pendingStackStore{
			eff:   eff,
			off:   info.disp,
			width: widthBytes,
			val:   uint64(val),
		})
	}

	if !e.startEmitted {
		for _, eff := range e.startEffect {
			visitEffect(eff)
		}
	}
	for _, eff := range e.blockStartEffects[block.GetId()] {
		visitEffect(eff)
	}
	for _, eff := range e.effects[block.GetId()] {
		visitEffect(eff)
	}
	for _, id := range block.Insts {
		inst, ok := e.getInst(id)
		if !ok || inst == nil {
			continue
		}
		switch inst.(type) {
		case *ssa.Call, *ssa.If, *ssa.Jump, *ssa.Switch, *ssa.Return:
			flushRun()
		}
		for _, eff := range e.effects[id] {
			visitEffect(eff)
		}
	}
	flushRun()
	// Pre-emission e.analyze calls can populate analyzeCache before emitValue
	// inlines single-use TypeCasts into e.valueNames; reset so block emission
	// never reads stale unemitted temporary names.
	if analyzedAny {
		e.clearAnalyzeCache()
	}
	return plan
}

func formatFrameOffsetExpr(off int64) string {
	switch {
	case off == 0:
		return "frame"
	case off > 0:
		return fmt.Sprintf("frame + 0x%x", off)
	default:
		return fmt.Sprintf("frame - 0x%x", -off)
	}
}

func isHexDigitByte(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func formatCByteString(data []byte) string {
	var b strings.Builder
	b.Grow(len(data)*2 + 4)
	b.WriteByte('"')
	for i, c := range data {
		switch {
		case c == '\\':
			b.WriteString(`\\`)
		case c == '"':
			b.WriteString(`\"`)
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\r':
			b.WriteString(`\r`)
		case c == '\t':
			b.WriteString(`\t`)
		case c >= 0x20 && c <= 0x7e:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, `\x%02x`, c)
			// Prevent greedy C hex escape parsing when next byte is a hex digit.
			if i+1 < len(data) && isHexDigitByte(data[i+1]) {
				b.WriteString(`""`)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}
