package ssa

import (
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

func nextMemoryOpOrdinal(store *MemFactStore, siteID int64, kind ssadb.MemOpKind) int64 {
	if store == nil || siteID <= 0 {
		return 0
	}
	var ordinal int64
	for _, op := range store.OpsBySite(siteID) {
		if op != nil && ssadb.MemOpKind(op.OpKind) == kind {
			ordinal++
		}
	}
	return ordinal
}

// RecordMemoryRead records a load from address at site. The site value is the
// SSA value that stands for the loaded contents; no OpLoad instruction is
// emitted. frameSpill marks an uninitialized stack-frame read.
func RecordMemoryRead(site, address Value, typ Type, frameSpill bool, anchors ...Value) {
	if utils.IsNil(site) || utils.IsNil(address) || site.GetId() <= 0 || address.GetId() <= 0 {
		return
	}
	prog := site.GetProgram()
	if prog == nil {
		prog = address.GetProgram()
	}
	if prog == nil {
		return
	}
	coord := site
	if len(anchors) > 0 && !utils.IsNil(anchors[0]) {
		coord = anchors[0]
	}
	funcID, blockID, instOrder := instCoordinates(coord)
	width := ComputeTypeByteWidth(typ)
	if width <= 0 {
		width = ComputeTypeByteWidth(address.GetType())
	}
	var flags ssadb.MemOpFlags
	if frameSpill {
		flags |= ssadb.MemOpFlagFrameSpill
	}
	store := prog.MemFacts()
	store.RecordOp(ssadb.IrMemOp{
		SiteID:     site.GetId(),
		FuncID:     funcID,
		BlockID:    blockID,
		InstOrder:  instOrder,
		OpKind:     int64(ssadb.MemOpLoad),
		ArgOrdinal: nextMemoryOpOrdinal(store, site.GetId(), ssadb.MemOpLoad),
		TargetID:   address.GetId(),
		ByteWidth:  width,
		TypeID:     typeIDOf(prog, typ),
		Flags:      int64(flags),
	})
	store.RecordAliasEdge(ssadb.IrAliasEdge{
		FuncID:    funcID,
		DstID:     site.GetId(),
		SrcID:     address.GetId(),
		EdgeKind:  int64(ssadb.AliasEdgeReference),
		ByteWidth: width,
	})
}

// RecordMemoryWrite records a store of value to address at site. No OpStore
// instruction is emitted.
func RecordMemoryWrite(site, address, value Value, typ Type, anchors ...Value) {
	if utils.IsNil(site) || utils.IsNil(address) || site.GetId() <= 0 || address.GetId() <= 0 {
		return
	}
	prog := site.GetProgram()
	if prog == nil {
		prog = address.GetProgram()
	}
	if prog == nil {
		return
	}
	coord := site
	if len(anchors) > 0 && !utils.IsNil(anchors[0]) {
		coord = anchors[0]
	}
	funcID, blockID, instOrder := instCoordinates(coord)
	var valID, width int64
	if !utils.IsNil(value) {
		valID = value.GetId()
		width = ComputeTypeByteWidth(value.GetType())
	}
	if width <= 0 {
		width = ComputeTypeByteWidth(typ)
	}
	if width <= 0 {
		width = ComputeTypeByteWidth(address.GetType())
	}
	store := prog.MemFacts()
	store.RecordOp(ssadb.IrMemOp{
		SiteID:     site.GetId(),
		FuncID:     funcID,
		BlockID:    blockID,
		InstOrder:  instOrder,
		OpKind:     int64(ssadb.MemOpStore),
		ArgOrdinal: nextMemoryOpOrdinal(store, site.GetId(), ssadb.MemOpStore),
		TargetID:   address.GetId(),
		AuxValueID: valID,
		ByteWidth:  width,
		TypeID:     typeIDOf(prog, typ),
		Flags:      int64(ssadb.MemOpFlagIsWrite),
	})
	if valID > 0 {
		store.RecordAliasEdge(ssadb.IrAliasEdge{
			FuncID:    funcID,
			DstID:     address.GetId(),
			SrcID:     valID,
			EdgeKind:  int64(ssadb.AliasEdgeIndirectStore),
			ByteWidth: width,
		})
	}
}

// RecordFieldProjection records a named field/union projection without an
// OpFieldAddr instruction. The projection dereferences base for summary
// purposes, then adds the precise field edge used by ResolvePlaces.
func RecordFieldProjection(site, base, key Value, elemTyp Type) {
	if utils.IsNil(site) || utils.IsNil(base) || site.GetId() <= 0 || base.GetId() <= 0 {
		return
	}
	prog := site.GetProgram()
	if prog == nil {
		prog = base.GetProgram()
	}
	if prog == nil {
		return
	}
	funcID, blockID, instOrder := instCoordinates(site)
	store := prog.MemFacts()
	store.RecordOp(ssadb.IrMemOp{
		SiteID:    site.GetId(),
		FuncID:    funcID,
		BlockID:   blockID,
		InstOrder: instOrder,
		OpKind:    int64(ssadb.MemOpDerefBase),
		TargetID:  base.GetId(),
		ByteWidth: ComputeTypeByteWidth(base.GetType()),
	})

	targetTyp := targetObjectType(base)
	layout := ComputeTypeByteLayout(targetTyp)
	keyName := ""
	if !utils.IsNil(key) {
		if c, ok := ToConstInst(key); ok && c != nil {
			keyName = GetKeyString(key)
			if keyName == "" {
				keyName = c.String()
			}
		}
	}
	if layout != nil && keyName != "" {
		if f, ok := layout.LookupField(keyName); ok {
			store.RecordAliasEdge(ssadb.IrAliasEdge{
				FuncID:      funcID,
				DstID:       site.GetId(),
				SrcID:       base.GetId(),
				EdgeKind:    int64(ssadb.AliasEdgeFieldAddr),
				FieldKey:    f.Name,
				ConstOffset: f.Offset,
				ByteWidth:   f.Size,
				Flags:       int64(ssadb.AliasEdgeFlagOffsetKnown),
			})
			return
		}
	}

	stride, isIndexed := resolveElementStride(base, elemTyp)
	idxVal, idxConstOK := EvalConstIntValue(key)
	if idxConstOK || isIndexed || keyName == "" {
		var edgeFlags ssadb.AliasEdgeFlags
		opFlags := ssadb.MemOpFlagIndexScaled
		constOffset := int64(0)
		if idxConstOK {
			constOffset = idxVal * stride
			edgeFlags |= ssadb.AliasEdgeFlagOffsetKnown
			opFlags |= ssadb.MemOpFlagOffsetKnown
		}
		var auxID int64
		if !utils.IsNil(key) && key.GetId() > 0 {
			auxID = key.GetId()
		}
		store.RecordAliasEdge(ssadb.IrAliasEdge{
			FuncID:      funcID,
			DstID:       site.GetId(),
			SrcID:       base.GetId(),
			EdgeKind:    int64(ssadb.AliasEdgeFieldAddr),
			FieldKey:    keyName,
			ConstOffset: constOffset,
			ByteWidth:   stride,
			Flags:       int64(edgeFlags),
		})
		store.RecordOp(ssadb.IrMemOp{
			SiteID:      site.GetId(),
			FuncID:      funcID,
			BlockID:     blockID,
			InstOrder:   instOrder,
			OpKind:      int64(ssadb.MemOpIndexAddr),
			TargetID:    base.GetId(),
			AuxValueID:  auxID,
			ConstOffset: constOffset,
			ByteWidth:   stride,
			TypeID:      typeIDOf(prog, elemTyp),
			Flags:       int64(opFlags),
		})
		return
	}

	width := ComputeTypeByteWidth(elemTyp)
	store.RecordAliasEdge(ssadb.IrAliasEdge{
		FuncID:    funcID,
		DstID:     site.GetId(),
		SrcID:     base.GetId(),
		EdgeKind:  int64(ssadb.AliasEdgeFieldAddr),
		FieldKey:  keyName,
		ByteWidth: width,
	})
}

// RecordIndexAccess records an array/slice element access without an
// OpFieldAddr instruction. It is the shared C/Go/Java/Rust entry point for OOB.
func RecordIndexAccess(site, base, key Value, elemTyp Type, isWrite bool) {
	if utils.IsNil(site) || utils.IsNil(base) || utils.IsNil(key) || site.GetId() <= 0 || base.GetId() <= 0 {
		return
	}
	prog := site.GetProgram()
	if prog == nil {
		prog = base.GetProgram()
	}
	if prog == nil {
		return
	}
	stride, _ := resolveElementStride(base, elemTyp)
	funcID, blockID, instOrder := instCoordinates(site)
	flags := ssadb.MemOpFlagIndexScaled
	if isWrite {
		flags |= ssadb.MemOpFlagIsWrite
	}
	constOffset := int64(0)
	if idxVal, ok := EvalConstIntValue(key); ok {
		constOffset = idxVal * stride
		flags |= ssadb.MemOpFlagOffsetKnown
	}
	prog.MemFacts().RecordOp(ssadb.IrMemOp{
		SiteID:      site.GetId(),
		FuncID:      funcID,
		BlockID:     blockID,
		InstOrder:   instOrder,
		OpKind:      int64(ssadb.MemOpIndexAddr),
		TargetID:    base.GetId(),
		AuxValueID:  key.GetId(),
		ConstOffset: constOffset,
		ByteWidth:   stride,
		TypeID:      typeIDOf(prog, elemTyp),
		Flags:       int64(flags),
	})
}

// MarkDerefWrite records a write through an explicit pointer dereference.
func MarkDerefWrite(site, ptr, value Value) {
	if utils.IsNil(site) || utils.IsNil(ptr) || site.GetId() <= 0 || ptr.GetId() <= 0 {
		return
	}
	prog := site.GetProgram()
	if prog == nil {
		prog = ptr.GetProgram()
	}
	if prog == nil {
		return
	}
	funcID, blockID, instOrder := instCoordinates(site)
	var valID, width int64
	if !utils.IsNil(value) {
		valID = value.GetId()
		width = ComputeTypeByteWidth(value.GetType())
	}
	if width <= 0 {
		width = ComputeTypeByteWidth(site.GetType())
	}
	store := prog.MemFacts()
	store.RecordOp(ssadb.IrMemOp{
		SiteID:     site.GetId(),
		FuncID:     funcID,
		BlockID:    blockID,
		InstOrder:  instOrder,
		OpKind:     int64(ssadb.MemOpDeref),
		TargetID:   ptr.GetId(),
		AuxValueID: valID,
		ByteWidth:  width,
		TypeID:     typeIDOf(prog, site.GetType()),
		Flags:      int64(ssadb.MemOpFlagIsWrite),
	})
	if valID > 0 {
		store.RecordAliasEdge(ssadb.IrAliasEdge{
			FuncID:    funcID,
			DstID:     ptr.GetId(),
			SrcID:     valID,
			EdgeKind:  int64(ssadb.AliasEdgeIndirectStore),
			ByteWidth: width,
		})
	}
}
