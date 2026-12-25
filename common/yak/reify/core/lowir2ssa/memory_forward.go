package lowir2ssa

import (
	"math"
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type loadDecisionKind uint8

const (
	loadReload loadDecisionKind = iota
	loadForward
	loadUnsupported
)

type loadForwardProof struct {
	ReadBlock   core.BlockID
	ReadAddress uint64
	ReadDesc    addrDesc
	WriteKey    string
	WriteBytes  int64
	ReadOffset  int64
	ReadBytes   int64
	ByteOrder   core.ByteOrder
	Transform   string
}

type loadDecision struct {
	Kind   loadDecisionKind
	Value  ssa.Value
	Proof  loadForwardProof
	Reason string
}

// WithDisableMemoryForwarding disables all memory load forwarding shortcuts
// (slot cache, stack argument shortcut, static pointer table shortcut, and
// store-log folding) for differential testing against concrete byte semantics.
func WithDisableMemoryForwarding() Option {
	return func(options *Options) {
		options.DisableMemoryForwarding = true
	}
}

func (c *converter) hasOverlappingWrite(desc addrDesc, key string) bool {
	if c.memWritten[key] || c.memoryInvalidatedAt(key) {
		return true
	}
	if !desc.Known || desc.Bytes <= 0 {
		return len(c.memWritten) > 0
	}
	// Check if any tracked write in the dataflow or current block overlaps desc.
	if c.memDF != nil {
		if ix := c.memDF.EffectIndex; ix != nil {
			if ix.hasBulkOrBarrier {
				return true
			}
			if ix.hasCall && (desc.Space != addrSpaceFrame || c.frameAddressEscapes) {
				return true
			}
			if ix.overlapsStore(desc) {
				return true
			}
		} else {
			for _, effs := range c.memDF.BlockEffects {
				for _, eff := range effs {
					switch eff.Kind {
					case memEffStore, memEffVecStore:
						if addrIntervalsAlias(eff.Desc, desc) != aliasNo {
							return true
						}
					case memEffBulkWrite, memEffBarrier:
						return true
					case memEffCall:
						if desc.Space != addrSpaceFrame || c.frameAddressEscapes {
							return true
						}
					}
				}
			}
		}
	}
	return false
}

// findCoveringValidSlot searches currently valid slots for an exact key match
// or a provably covering wider interval on the same base object/version.
func (c *converter) findCoveringValidSlot(key string, readDesc addrDesc, readBytes int64) (string, ssa.Value, int64, int64, bool) {
	if c.memoryValidAt(key) {
		var iv slotInterval
		if c.indexedMemory {
			if e, ok := c.curMemSnap.lookup(key); ok && e.valid {
				iv = e.interval
			}
		} else {
			iv = c.memorySlotInterval[key]
		}
		exactMatch := false
		if iv.known || readDesc.Known {
			if iv.known && readDesc.Known &&
				iv.space == readDesc.Space &&
				iv.base == readDesc.ObjectID &&
				iv.baseVersion == readDesc.BaseVersion {
				if readDesc.Space == addrSpaceConstant {
					exactMatch = iv.ustart == readDesc.UOffset
				} else {
					exactMatch = iv.start == readDesc.Offset
				}
			}
		} else if !strings.Contains(key, "reg:") {
			exactMatch = true
		}
		if exactMatch {
			if val := c.memorySlotValue(key, c.memory[c.memoryNames[key]]); val != nil {
				sw := c.getMemorySlotWidth(key)
				if sw <= 0 {
					sw = ssa.ComputeTypeByteWidth(val.GetType())
				}
				return key, val, sw, 0, true
			}
		}
	}
	if !readDesc.Known || readBytes <= 0 {
		return "", nil, 0, 0, false
	}
	checkCandidate := func(candidateKey string, iv slotInterval) (string, ssa.Value, int64, int64, bool) {
		if !iv.known {
			return "", nil, 0, 0, false
		}
		writeDesc := iv.toAddrDesc()
		if writeDesc.Space != readDesc.Space || writeDesc.ObjectID != readDesc.ObjectID || writeDesc.BaseVersion != readDesc.BaseVersion {
			return "", nil, 0, 0, false
		}
		if writeDesc.Bytes <= 0 || readBytes > writeDesc.Bytes {
			return "", nil, 0, 0, false
		}
		var delta int64
		if readDesc.Space == addrSpaceConstant {
			if readDesc.UOffset < writeDesc.UOffset {
				return "", nil, 0, 0, false
			}
			uDelta := readDesc.UOffset - writeDesc.UOffset
			if uDelta > uint64(writeDesc.Bytes-readBytes) {
				return "", nil, 0, 0, false
			}
			delta = int64(uDelta)
		} else {
			if readDesc.Offset < writeDesc.Offset {
				return "", nil, 0, 0, false
			}
			d, okSub := subInt64Checked(readDesc.Offset, writeDesc.Offset)
			if !okSub || d < 0 || readBytes > writeDesc.Bytes-d {
				return "", nil, 0, 0, false
			}
			delta = d
		}
		val := c.memorySlotValue(candidateKey, c.memory[c.memoryNames[candidateKey]])
		if val == nil {
			return "", nil, 0, 0, false
		}
		return candidateKey, val, writeDesc.Bytes, delta, true
	}

	if c.indexedMemory {
		var idx *pPartitionIndex
		switch readDesc.Space {
		case addrSpaceFrame:
			idx = c.curMemSnap.frameIdx
		case addrSpaceConstant:
			idx = c.curMemSnap.constIdx
		default:
			return "", nil, 0, 0, false
		}
		if idx == nil {
			return "", nil, 0, 0, false
		}
		var foundKey string
		var foundVal ssa.Value
		var foundW, foundDelta int64
		var found bool
		idx.queryMayOverlap(readDesc, &c.memStats, func(it ivItem) {
			if found || it.slotKey == "" {
				return
			}
			e, ok := c.curMemSnap.lookup(it.slotKey)
			if !ok || !e.valid {
				return
			}
			if k, v, w, d, ok := checkCandidate(it.slotKey, e.interval); ok {
				foundKey, foundVal, foundW, foundDelta, found = k, v, w, d, true
			}
		})
		return foundKey, foundVal, foundW, foundDelta, found
	}

	var set map[string]struct{}
	switch readDesc.Space {
	case addrSpaceFrame:
		set = c.validFrame
	case addrSpaceConstant:
		set = c.validConst
	case addrSpacePointer:
		set = c.validOther
	default:
		return "", nil, 0, 0, false
	}
	for candidateKey := range set {
		if !c.memoryValidAt(candidateKey) {
			continue
		}
		iv, ok := c.memorySlotInterval[candidateKey]
		if !ok {
			continue
		}
		if k, v, w, d, ok := checkCandidate(candidateKey, iv); ok {
			return k, v, w, d, true
		}
	}
	return "", nil, 0, 0, false
}

// extractSubword extracts R bytes at byte offset d (0 <= d && R <= W-d) from
// an integer value of width W bytes respecting target endianness.
func (c *converter) extractSubword(val ssa.Value, storeBytes, readBytes, byteOffset int64, resType core.ValueType) (ssa.Value, string, bool) {
	if val == nil || storeBytes <= 0 || storeBytes > 8 || readBytes <= 0 || byteOffset < 0 || readBytes > storeBytes-byteOffset {
		return nil, "", false
	}
	if resType.Kind == core.TypeFloat || isFloatSSAType(val.GetType()) || isVec128SSAType(val.GetType()) {
		return nil, "", false
	}
	order := c.byteOrder
	if order != core.LittleEndian && order != core.BigEndian {
		return nil, "", false
	}
	var shiftBits int64
	transform := "subword-le"
	if order == core.BigEndian {
		shiftBits = 8 * (storeBytes - readBytes - byteOffset)
		transform = "subword-be"
	} else {
		shiftBits = 8 * byteOffset
	}
	readBits := uint16(readBytes * 8)
	mask := uint64(math.MaxUint64)
	if readBits < 64 {
		mask = (uint64(1) << readBits) - 1
	}
	if ci, ok := ssa.ToConstInst(val); ok && ci != nil {
		raw := uint64(ci.Number())
		extracted := (raw >> uint(shiftBits)) & mask
		cst := c.builder.EmitConstInst(int64(extracted))
		if cst == nil {
			return nil, "", false
		}
		if typ := c.typeFor(resType); typ != nil {
			cst.SetType(typ)
		}
		return cst, transform, true
	}
	cur := val
	if shiftBits > 0 {
		// Ensure logical (unsigned) right shift at exact store width.
		uStoreType := c.typeFor(integerType(uint16(storeBytes * 8)))
		cur = c.castType(cur, uStoreType)
		cur = c.typedBinOp(ssa.OpShr, cur, c.constantLiteral(uint64(shiftBits)), integerType(uint16(storeBytes*8)))
		if cur == nil {
			return nil, "", false
		}
	}
	dstType := c.typeFor(resType)
	if dstType == nil {
		return nil, "", false
	}
	cast := c.castType(cur, dstType)
	if cast == nil {
		return nil, "", false
	}
	return cast, transform, true
}

func (c *converter) hasOverlappingStackArgWrite(desc addrDesc, key string) bool {
	if c.memWritten[key] || c.memoryInvalidatedAt(key) {
		return true
	}
	if !desc.Known || desc.Bytes <= 0 {
		return false
	}
	if c.memDF != nil {
		if ix := c.memDF.EffectIndex; ix != nil {
			return ix.exactFrameStore(desc)
		}
		for _, effs := range c.memDF.BlockEffects {
			for _, eff := range effs {
				switch eff.Kind {
				case memEffStore, memEffVecStore:
					if eff.Desc.Space == addrSpaceFrame && eff.Desc.Known && eff.Desc.ObjectID == desc.ObjectID && eff.Desc.BaseVersion == desc.BaseVersion && addrIntervalsAlias(eff.Desc, desc) != aliasNo {
						return true
					}
				}
			}
		}
	}
	return false
}

// decideLoadForward centralizes every load-forwarding decision into a single
// proof-carrying verdict: Forward(value, proof), Reload(reason), or Unsupported.
func (c *converter) decideLoadForward(instruction core.Instruction, address core.Operand, key string, width int64) loadDecision {
	if c.disableMemoryForwarding {
		return loadDecision{Kind: loadReload, Reason: "forwarding-disabled"}
	}
	// Observable, volatile, trapping, or unknown-effect loads must always
	// execute as distinct real memory reads (never folded or deduplicated).
	if instruction.Effects&(core.EffectVolatile|core.EffectMayTrap|core.EffectUnknown) != 0 {
		return loadDecision{Kind: loadReload, Reason: "observable-or-volatile"}
	}
	var resType core.ValueType
	if len(instruction.Results) > 0 {
		resType = instruction.Results[0].Type
		if resType.Bits == 0 || resType.Bits%8 != 0 {
			return loadDecision{Kind: loadReload, Reason: "unknown-or-nonbyte-width"}
		}
	}
	readDesc := c.resolveAddrDesc(address, width)

	// 1. Entry stack argument shortcut: valid when the entry version of this
	// stack slot has not been explicitly overwritten or invalidated along the
	// current path. Do not let unrelated local-frame buffer writes or later
	// calls prevent recovering incoming caller stack arguments.
	if index, subOff, slotSize, ok := c.stackArgumentIndex(address, width); ok {
		if !c.hasOverlappingStackArgWrite(readDesc, key) {
			parameter := c.stackArgumentParam(index, resType)
			if parameter != nil {
				val := parameter
				shiftBytes := subOff
				if c.byteOrder == core.BigEndian {
					shiftBytes = slotSize - subOff - width
				}
				if width < slotSize && (shiftBytes > 0 || width < 4) {
					if shiftBytes > 0 {
						uSlot := integerType(uint16(slotSize * 8))
						uVal := c.normalizeUnsigned(val, uint16(slotSize*8))
						shifted := c.typedBinOp(ssa.OpShr, uVal, c.emitConstTyped(uint64(shiftBytes*8), c.typeFor(uSlot)), uSlot)
						if shifted != nil {
							val = shifted
						}
					}
					if resType.Bits > 0 && resType.Bits < uint16(slotSize*8) {
						if cast := c.builder.EmitTypeCast(val, c.typeFor(resType)); cast != nil {
							val = cast
						}
					}
				}
				return loadDecision{
					Kind:  loadForward,
					Value: val,
					Proof: loadForwardProof{
						ReadBlock:   c.current,
						ReadAddress: instruction.Address,
						ReadDesc:    readDesc,
						WriteKey:    key,
						ReadBytes:   width,
						ByteOrder:   c.byteOrder,
						Transform:   "stack-arg",
					},
				}
			}
		}
	}

	// 2. Static pointer table read: valid ONLY when no store/call may have
	// overwritten the addressed entry (D5).
	if c.pointerAt != nil && len(instruction.Results) == 1 {
		if addr, ok := c.constantAddress(address.Value); ok {
			isRO := c.readOnlyAt != nil && c.readOnlyAt(addr)
			if isRO || !c.hasOverlappingWrite(readDesc, key) {
				bits := resType.Bits
				if bits == 0 {
					bits = c.facts.Registers.Width
				}
				if value, ok := c.pointerAt(addr, bits); ok {
					var cst ssa.Value
					if resType.Kind == core.TypeFloat {
						var raw any
						if resType.Bits == 32 {
							raw = math.Float32frombits(uint32(value))
						} else {
							raw = math.Float64frombits(value)
						}
						cst = c.newConstant(raw, c.typeFor(resType))
					} else {
						if k := c.builder.EmitConstInst(int64(value)); k != nil {
							k.SetType(c.typeFor(resType))
							cst = k
						}
					}
					if cst != nil {
						return loadDecision{
							Kind:  loadForward,
							Value: cst,
							Proof: loadForwardProof{
								ReadBlock:   c.current,
								ReadAddress: instruction.Address,
								ReadDesc:    readDesc,
								WriteKey:    key,
								ReadBytes:   width,
								ByteOrder:   c.byteOrder,
								Transform:   "const-table",
							},
						}
					}
				}
			}
		}
	}

	// 3. Exact or covering valid slot forwarding (with endian-aware sub-word extraction).
	if writeKey, val, storedWidth, byteOffset, found := c.findCoveringValidSlot(key, readDesc, width); found && val != nil {
		if c.reusesLoadMarker(val) {
			return loadDecision{Kind: loadReload, Reason: "load-marker-forward"}
		}
		if width > 0 && storedWidth > 0 && width > storedWidth {
			return loadDecision{Kind: loadReload, Reason: "narrow-write-wide-read"}
		}
		if len(instruction.Results) > 0 {
			wantFloat := resType.Kind == core.TypeFloat
			haveFloat := isFloatSSAType(val.GetType())
			if wantFloat != haveFloat {
				// Cross-type bit reinterpret (e.g. int 0x80000000 -> float -0.0 or NaN) must reload.
				return loadDecision{Kind: loadReload, Reason: "cross-type-reinterpret"}
			}
		}
		if byteOffset == 0 && (width == 0 || storedWidth == 0 || width == storedWidth) {
			return loadDecision{
				Kind:  loadForward,
				Value: val,
				Proof: loadForwardProof{
					ReadBlock:   c.current,
					ReadAddress: instruction.Address,
					ReadDesc:    readDesc,
					WriteKey:    writeKey,
					WriteBytes:  storedWidth,
					ReadOffset:  0,
					ReadBytes:   width,
					ByteOrder:   c.byteOrder,
					Transform:   "exact",
				},
			}
		}
		if width > 0 && storedWidth > 0 && width < storedWidth && len(instruction.Results) > 0 {
			if extracted, xform, ok := c.extractSubword(val, storedWidth, width, byteOffset, resType); ok && extracted != nil {
				return loadDecision{
					Kind:  loadForward,
					Value: extracted,
					Proof: loadForwardProof{
						ReadBlock:   c.current,
						ReadAddress: instruction.Address,
						ReadDesc:    readDesc,
						WriteKey:    writeKey,
						WriteBytes:  storedWidth,
						ReadOffset:  byteOffset,
						ReadBytes:   width,
						ByteOrder:   c.byteOrder,
						Transform:   xform,
					},
				}
			}
			return loadDecision{Kind: loadReload, Reason: "subword-extract-unavailable"}
		}
	}

	// 4. Non-machine store-log fallback (only when not invalidated and exact width).
	if c.machine == nil && !c.memoryInvalidatedAt(key) && !c.hasOverlappingWrite(readDesc, key) {
		if value := c.memberValueForAddress(address, width); value != nil && !c.reusesLoadMarker(value) {
			return loadDecision{
				Kind:  loadForward,
				Value: value,
				Proof: loadForwardProof{
					ReadBlock:   c.current,
					ReadAddress: instruction.Address,
					ReadDesc:    readDesc,
					WriteKey:    key,
					ReadBytes:   width,
					ByteOrder:   c.byteOrder,
					Transform:   "member-log",
				},
			}
		}
	}

	return loadDecision{Kind: loadReload, Reason: "no-covering-known-version"}
}
