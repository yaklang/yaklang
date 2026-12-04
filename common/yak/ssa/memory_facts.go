package ssa

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// HeapAllocVerbosePrefix marks pointer values created by heap allocation
// wrappers for human-readable IR inspection.
const HeapAllocVerbosePrefix = "__HeapAlloc__"

func instCoordinates(inst Instruction) (funcID, blockID, instOrder int64) {
	if utils.IsNil(inst) {
		return 0, 0, 0
	}
	if fn := inst.GetFunc(); fn != nil {
		funcID = fn.GetId()
	}
	if blk := inst.GetBlock(); blk != nil {
		blockID = blk.GetId()
		id := inst.GetId()
		n := len(blk.Insts)
		if n > 0 && blk.Insts[n-1] == id {
			instOrder = int64(n - 1)
			return funcID, blockID, instOrder
		}
		for idx := n - 1; idx >= 0; idx-- {
			if blk.Insts[idx] == id {
				instOrder = int64(idx)
				break
			}
		}
	}
	return funcID, blockID, instOrder
}

// EvalConstIntValue attempts a bounded compile-time evaluation of integer and
// sizeof expressions (e.g. `16`, `4 * sizeof(int)`, `1 << 10`).
func EvalConstIntValue(v Value) (int64, bool) {
	return evalConstIntDepth(v, 0)
}

func evalConstIntDepth(v Value, depth int) (int64, bool) {
	if utils.IsNil(v) || depth > 6 {
		return 0, false
	}
	if c, ok := ToConstInst(v); ok && c != nil {
		if raw := c.GetRawValue(); raw != nil {
			switch val := raw.(type) {
			case int64:
				return val, true
			case int:
				return int64(val), true
			case int32:
				return int64(val), true
			case uint64:
				return int64(val), true
			case uint32:
				return int64(val), true
			case float64:
				return int64(val), true
			}
		}
		text := strings.TrimSpace(c.String())
		if n, err := strconv.ParseInt(text, 0, 64); err == nil {
			return n, true
		}
		return 0, false
	}
	if call, ok := ToCall(v); ok && call != nil {
		if m, ok := call.GetValueById(call.Method); ok && m != nil {
			name := strings.ToLower(strings.TrimSpace(m.GetName()))
			if name == "sizeof" && len(call.Args) > 0 {
				if arg, ok := call.GetValueById(call.Args[0]); ok && arg != nil {
					if tv, ok := ToTypeValue(arg); ok && tv != nil {
						if w := ComputeTypeByteWidth(tv.GetType()); w > 0 {
							return w, true
						}
					}
					if w := ComputeTypeByteWidth(arg.GetType()); w > 0 {
						return w, true
					}
				}
			}
		}
		return 0, false
	}
	if tv, ok := ToTypeValue(v); ok && tv != nil {
		if w := ComputeTypeByteWidth(tv.GetType()); w > 0 {
			return w, true
		}
	}
	if un, ok := ToUnOp(v); ok && un != nil {
		sub, ok := un.GetValueById(un.X)
		if !ok || sub == nil {
			return 0, false
		}
		val, ok := evalConstIntDepth(sub, depth+1)
		if !ok {
			return 0, false
		}
		switch un.Op {
		case OpSub:
			return -val, true
		case OpPlus, OpValueCopy:
			return val, true
		}
		return 0, false
	}
	if bin, ok := ToBinOp(v); ok && bin != nil {
		xv, xok := bin.GetValueById(bin.X)
		yv, yok := bin.GetValueById(bin.Y)
		if !xok || !yok || xv == nil || yv == nil {
			return 0, false
		}
		lv, lok := evalConstIntDepth(xv, depth+1)
		rv, rok := evalConstIntDepth(yv, depth+1)
		if !lok || !rok {
			return 0, false
		}
		switch bin.Op {
		case OpAdd:
			return lv + rv, true
		case OpSub:
			return lv - rv, true
		case OpMul:
			return lv * rv, true
		case OpDiv:
			if rv != 0 {
				return lv / rv, true
			}
		case OpShl:
			if rv >= 0 && rv < 63 {
				return lv << uint(rv), true
			}
		case OpShr:
			if rv >= 0 && rv < 63 {
				return lv >> uint(rv), true
			}
		}
	}
	return 0, false
}

func typeIDOf(prog *Program, typ Type) int64 {
	if utils.IsNil(typ) {
		return 0
	}
	if prog != nil && prog.Application != nil && prog.Application.Cache != nil {
		prog.Application.Cache.rememberType(typ)
	} else if prog != nil && prog.Cache != nil {
		prog.Cache.rememberType(typ)
	}
	if id := typ.GetId(); id > 0 {
		return id
	}
	return 0
}

func targetObjectType(v Value) Type {
	if utils.IsNil(v) {
		return nil
	}
	typ := v.GetType()
	if typ == nil {
		return nil
	}
	if typ.GetTypeKind() == PointerKind {
		if obj, ok := ToObjectType(typ); ok && obj != nil && obj.FieldType != nil {
			return obj.FieldType
		}
		if payload, ok := v.GetStringMember("@value"); ok && !utils.IsNil(payload) && payload.GetType() != nil {
			return payload.GetType()
		}
	}
	return typ
}

// MarkHeapAlloc records v as a heap allocation in the relational memory store.
func MarkHeapAlloc(v Value) {
	MarkHeapAllocWithSize(v, nil, 0, false)
}

// MarkHeapAllocWithSize records a heap allocation along with its optional
// dynamic/constant byte capacity and element stride.
func MarkHeapAllocWithSize(v, sizeExpr Value, elemSize int64, zeroInit bool) {
	if utils.IsNil(v) || v.GetId() <= 0 {
		return
	}
	prog := v.GetProgram()
	if prog == nil {
		return
	}
	funcID, _, _ := instCoordinates(v)
	targetTyp := targetObjectType(v)
	constSize := int64(-1)
	if !utils.IsNil(sizeExpr) {
		if n, ok := EvalConstIntValue(sizeExpr); ok && n >= 0 {
			constSize = n
			if elemSize > 1 {
				// For count-based allocators where caller passed element stride.
				constSize = n * elemSize
			}
		}
	}
	if layout := ComputeTypeByteLayout(targetTyp); layout != nil {
		if constSize < 0 && layout.ByteSize > 0 {
			constSize = layout.ByteSize
		}
		if elemSize <= 0 && layout.ElemSize > 0 {
			elemSize = layout.ElemSize
		}
	}
	if constSize < 0 && targetTyp != nil && targetTyp.GetTypeKind() != SliceTypeKind && targetTyp.GetTypeKind() != AnyTypeKind {
		if w := ComputeTypeByteWidth(targetTyp); w > 0 {
			constSize = w
		}
	}
	var sizeValID int64
	if !utils.IsNil(sizeExpr) && sizeExpr.GetId() > 0 {
		sizeValID = sizeExpr.GetId()
	}
	var flags ssadb.MemObjectFlags
	if zeroInit || prog.Language == ssaconfig.GO || prog.Language == ssaconfig.JAVA {
		flags |= ssadb.MemObjFlagZeroInit
	}
	prog.MemFacts().RecordObject(ssadb.IrMemObject{
		ObjectID:    v.GetId(),
		FuncID:      funcID,
		Kind:        int64(ssadb.MemObjectHeap),
		ConstSize:   constSize,
		ElemSize:    elemSize,
		SizeValueID: sizeValID,
		TypeID:      typeIDOf(prog, targetTyp),
		Flags:       int64(flags),
	})
	if prog.Language != ssaconfig.JAVA {
		if vn := v.GetVerboseName(); vn == "" || !strings.HasPrefix(vn, HeapAllocVerbosePrefix) {
			v.SetVerboseName(HeapAllocVerbosePrefix + fmt.Sprintf("%d", v.GetId()))
		}
	}
}

// MarkObjectFact records a non-heap memory object (stack, global, param, aggregate).
func MarkObjectFact(v Value, kind ssadb.MemObjectKind, constSize, elemSize int64, flags ssadb.MemObjectFlags) {
	if utils.IsNil(v) || v.GetId() <= 0 {
		return
	}
	prog := v.GetProgram()
	if prog == nil {
		return
	}
	funcID, _, _ := instCoordinates(v)
	typ := targetObjectType(v)
	if layout := ComputeTypeByteLayout(typ); layout != nil {
		if constSize <= 0 && layout.ByteSize > 0 {
			constSize = layout.ByteSize
		}
		if elemSize <= 0 && layout.ElemSize > 0 {
			elemSize = layout.ElemSize
		}
	}
	if constSize == 0 {
		constSize = -1
	}
	prog.MemFacts().RecordObject(ssadb.IrMemObject{
		ObjectID:  v.GetId(),
		FuncID:    funcID,
		Kind:      int64(kind),
		ConstSize: constSize,
		ElemSize:  elemSize,
		TypeID:    typeIDOf(prog, typ),
		Flags:     int64(flags),
	})
}

// MarkUninitValue marks a declaration placeholder (and any default struct
// field placeholders inside it) as explicitly uninitialized at declaration.
func MarkUninitValue(v Value) {
	markUninitDepth(v, 0)
}

func markUninitDepth(v Value, depth int) {
	if utils.IsNil(v) || v.GetId() <= 0 || depth > 4 {
		return
	}
	MarkObjectFact(v, ssadb.MemObjectStack, -1, 0, ssadb.MemObjFlagExplicitUninit)
	if _, isMake := ToMake(v); isMake {
		for _, pair := range GetLastWinsMemberPairs(v) {
			if utils.IsNil(pair.Key) || utils.IsNil(pair.Member) {
				continue
			}
			keyStr := GetKeyString(pair.Key)
			if strings.HasPrefix(keyStr, "@") {
				continue
			}
			markUninitDepth(pair.Member, depth+1)
		}
	}
}

// MarkPointerLike marks a value whose address expression carries pointer identity.
func MarkPointerLike(v Value) {
	if utils.IsNil(v) || v.GetId() <= 0 {
		return
	}
	if prog := v.GetProgram(); prog != nil {
		prog.MemFacts().AddObjectFlags(v.GetId(), ssadb.MemObjFlagPointerLike)
	}
}

// IsPointerLike reports whether v was marked pointer-like.
func IsPointerLike(prog *Program, valueID int64) bool {
	if prog == nil || valueID <= 0 {
		return false
	}
	obj, ok := prog.MemFacts().GetObject(valueID)
	return ok && obj != nil && (obj.Flags&int64(ssadb.MemObjFlagPointerLike)) != 0
}

// MarkFree records that call releases the given pointer arguments.
func MarkFree(call Value, args ...Value) {
	markLifecycleOp(call, ssadb.MemOpFree, args...)
}

// MarkMove records ownership transfer / move invalidation on args at site.
func MarkMove(site Value, args ...Value) {
	markLifecycleOp(site, ssadb.MemOpMove, args...)
}

// MarkRealloc records that call invalidates oldPtr as a realloc operation.
func MarkRealloc(call Value, oldPtr Value) {
	markLifecycleOp(call, ssadb.MemOpRealloc, oldPtr)
}

func markLifecycleOp(site Value, kind ssadb.MemOpKind, args ...Value) {
	if utils.IsNil(site) || site.GetId() <= 0 {
		return
	}
	prog := site.GetProgram()
	if prog == nil {
		return
	}
	funcID, blockID, instOrder := instCoordinates(site)
	store := prog.MemFacts()
	ord := int64(0)
	for _, arg := range args {
		if utils.IsNil(arg) || arg.GetId() <= 0 {
			continue
		}
		store.RecordOp(ssadb.IrMemOp{
			SiteID:     site.GetId(),
			FuncID:     funcID,
			BlockID:    blockID,
			InstOrder:  instOrder,
			OpKind:     int64(kind),
			ArgOrdinal: ord,
			TargetID:   arg.GetId(),
			ByteWidth:  8,
		})
		ord++
	}
}

// markMemberDeref records a member access rooted at a formal parameter. It is
// a summary-only fact: OOB must not treat the base as the accessed element.
func markMemberDeref(site, object Value) {
	if utils.IsNil(site) || utils.IsNil(object) || site.GetId() <= 0 || object.GetId() <= 0 {
		return
	}
	if !parameterRootedValue(object) {
		return
	}
	prog := site.GetProgram()
	if prog == nil {
		prog = object.GetProgram()
	}
	if prog == nil {
		return
	}
	funcID, blockID, instOrder := instCoordinates(site)
	prog.MemFacts().RecordOp(ssadb.IrMemOp{
		SiteID:    site.GetId(),
		FuncID:    funcID,
		BlockID:   blockID,
		InstOrder: instOrder,
		OpKind:    int64(ssadb.MemOpDerefBase),
		TargetID:  object.GetId(),
		ByteWidth: ComputeTypeByteWidth(object.GetType()),
	})
}

func parameterRootedValue(v Value) bool {
	if utils.IsNil(v) {
		return false
	}
	seen := make(map[int64]struct{})
	for depth := 0; v != nil && depth < 6; depth++ {
		if _, ok := seen[v.GetId()]; ok {
			return false
		}
		seen[v.GetId()] = struct{}{}
		if p, ok := ToParameter(v); ok && p != nil && !p.IsFreeValue {
			return true
		}
		if !v.IsMember() {
			return false
		}
		v = v.GetObject()
	}
	return false
}

// MarkDeref records an explicit pointer dereference site.
func MarkDeref(site, ptr Value) {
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
	var flags ssadb.MemOpFlags
	width := ComputeTypeByteWidth(site.GetType())
	if bin, ok := ToBinOp(site); ok && bin != nil && bin.Op == OpStore {
		flags |= ssadb.MemOpFlagIsWrite
	}
	prog.MemFacts().RecordOp(ssadb.IrMemOp{
		SiteID:    site.GetId(),
		FuncID:    funcID,
		BlockID:   blockID,
		InstOrder: instOrder,
		OpKind:    int64(ssadb.MemOpDeref),
		TargetID:  ptr.GetId(),
		ByteWidth: width,
		Flags:     int64(flags),
	})
}

// RecordPtrOffset records pointer arithmetic `dst = base +/- delta * byteStride`.
func RecordPtrOffset(dst, base, deltaVal Value, constDeltaBytes, elemWidth int64, deltaKnown bool) {
	if utils.IsNil(dst) || utils.IsNil(base) || dst.GetId() <= 0 || base.GetId() <= 0 {
		return
	}
	prog := dst.GetProgram()
	if prog == nil {
		return
	}
	funcID, blockID, instOrder := instCoordinates(dst)
	var edgeFlags ssadb.AliasEdgeFlags
	var opFlags ssadb.MemOpFlags
	if deltaKnown {
		edgeFlags |= ssadb.AliasEdgeFlagOffsetKnown
		opFlags |= ssadb.MemOpFlagOffsetKnown
	}
	var auxID int64
	if !utils.IsNil(deltaVal) && deltaVal.GetId() > 0 {
		auxID = deltaVal.GetId()
	}
	if elemWidth <= 0 {
		elemWidth = 1
	}
	prog.MemFacts().RecordAliasEdge(ssadb.IrAliasEdge{
		FuncID:      funcID,
		DstID:       dst.GetId(),
		SrcID:       base.GetId(),
		EdgeKind:    int64(ssadb.AliasEdgePtrOffset),
		ConstOffset: constDeltaBytes,
		ByteWidth:   elemWidth,
		Flags:       int64(edgeFlags),
	})
	prog.MemFacts().RecordOp(ssadb.IrMemOp{
		SiteID:      dst.GetId(),
		FuncID:      funcID,
		BlockID:     blockID,
		InstOrder:   instOrder,
		OpKind:      int64(ssadb.MemOpPtrOffset),
		TargetID:    base.GetId(),
		AuxValueID:  auxID,
		ConstOffset: constDeltaBytes,
		ByteWidth:   elemWidth,
		Flags:       int64(opFlags),
	})
}

// RecordAliasAssign records a direct supplementary pointer/reference link dst <- src.
func RecordAliasAssign(dst, src Value, kind ssadb.AliasEdgeKind) {
	if utils.IsNil(dst) || utils.IsNil(src) || dst.GetId() <= 0 || src.GetId() <= 0 || dst.GetId() == src.GetId() {
		return
	}
	prog := dst.GetProgram()
	if prog == nil {
		prog = src.GetProgram()
	}
	if prog == nil {
		return
	}
	funcID, _, _ := instCoordinates(dst)
	prog.MemFacts().RecordAliasEdge(ssadb.IrAliasEdge{
		FuncID:   funcID,
		DstID:    dst.GetId(),
		SrcID:    src.GetId(),
		EdgeKind: int64(kind),
		Flags:    int64(ssadb.AliasEdgeFlagOffsetKnown),
	})
}

func recordMakeObject(m *Make, parentI, lenVal Value, typ Type) {
	if m == nil || m.GetId() <= 0 {
		return
	}
	prog := m.GetProgram()
	if prog == nil {
		return
	}
	funcID, _, _ := instCoordinates(m)
	constSize := int64(-1)
	elemSize := int64(0)
	if layout := ComputeTypeByteLayout(typ); layout != nil {
		if layout.ElemSize > 0 {
			elemSize = layout.ElemSize
		}
		if layout.ByteSize > 0 {
			constSize = layout.ByteSize
		}
	}
	if elemSize <= 0 && typ != nil && typ.GetTypeKind() == SliceTypeKind {
		if obj, ok := ToObjectType(typ); ok && obj != nil && obj.FieldType != nil {
			elemSize = ComputeTypeByteWidth(obj.FieldType)
		}
		if elemSize <= 0 {
			elemSize = 8
		}
	}
	var sizeValID int64
	if !utils.IsNil(lenVal) && lenVal.GetId() > 0 {
		sizeValID = lenVal.GetId()
		if n, ok := EvalConstIntValue(lenVal); ok && n >= 0 {
			stride := elemSize
			if stride <= 0 {
				stride = 1
			}
			constSize = n * stride
		}
	}
	var flags ssadb.MemObjectFlags
	if prog.Language == ssaconfig.GO || prog.Language == ssaconfig.JAVA {
		flags |= ssadb.MemObjFlagZeroInit
	}
	prog.MemFacts().RecordObject(ssadb.IrMemObject{
		ObjectID:    m.GetId(),
		FuncID:      funcID,
		Kind:        int64(ssadb.MemObjectAggregate),
		ConstSize:   constSize,
		ElemSize:    elemSize,
		SizeValueID: sizeValID,
		TypeID:      typeIDOf(prog, typ),
		Flags:       int64(flags),
	})
	if !utils.IsNil(parentI) && parentI.GetId() > 0 {
		lowOffset := int64(0)
		known := true
		if low := m.GetLow(); low > 0 {
			if lv, ok := m.GetValueById(low); ok && lv != nil {
				if n, ok := EvalConstIntValue(lv); ok {
					stride := elemSize
					if stride <= 0 {
						stride = 1
					}
					lowOffset = n * stride
				} else {
					known = false
				}
			}
		}
		var edgeFlags ssadb.AliasEdgeFlags
		if known {
			edgeFlags |= ssadb.AliasEdgeFlagOffsetKnown
		}
		prog.MemFacts().RecordAliasEdge(ssadb.IrAliasEdge{
			FuncID:      funcID,
			DstID:       m.GetId(),
			SrcID:       parentI.GetId(),
			EdgeKind:    int64(ssadb.AliasEdgePtrOffset),
			ConstOffset: lowOffset,
			ByteWidth:   elemSize,
			Flags:       int64(edgeFlags),
		})
	}
}

func resolveElementStride(base Value, elemTyp Type) (stride int64, isIndexedContainer bool) {
	if !utils.IsNil(elemTyp) && elemTyp.GetTypeKind() != AnyTypeKind {
		stride = ComputeTypeByteWidth(elemTyp)
	}
	if !utils.IsNil(base) && base.GetType() != nil {
		bt := base.GetType()
		switch bt.GetTypeKind() {
		case SliceTypeKind, BytesTypeKind:
			isIndexedContainer = true
			if stride <= 0 {
				if obj, ok := ToObjectType(bt); ok && obj != nil && obj.FieldType != nil {
					stride = ComputeTypeByteWidth(obj.FieldType)
				}
			}
		case PointerKind:
			isIndexedContainer = true
			if stride <= 0 {
				target := targetObjectType(base)
				if target != nil && target.GetTypeKind() == SliceTypeKind {
					if obj, ok := ToObjectType(target); ok && obj != nil && obj.FieldType != nil {
						stride = ComputeTypeByteWidth(obj.FieldType)
					}
				} else if target != nil && target.GetTypeKind() != PointerKind {
					stride = ComputeTypeByteWidth(target)
				}
			}
		}
	}
	if stride <= 0 {
		stride = 1
	}
	return stride, isIndexedContainer
}

func recordFieldAddrFact(addr, base, key Value, elemTyp Type) {
	if utils.IsNil(addr) || utils.IsNil(base) || addr.GetId() <= 0 || base.GetId() <= 0 {
		return
	}
	prog := addr.GetProgram()
	if prog == nil {
		return
	}
	funcID, blockID, instOrder := instCoordinates(addr)
	// A field projection dereferences its base pointer. Keep this in a
	// summary-only kind so OOB does not treat the base as the accessed element.
	prog.MemFacts().RecordOp(ssadb.IrMemOp{
		SiteID:    addr.GetId(),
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

	// 1. Named struct/union field projection.
	if layout != nil && keyName != "" {
		if f, ok := layout.LookupField(keyName); ok {
			prog.MemFacts().RecordAliasEdge(ssadb.IrAliasEdge{
				FuncID:      funcID,
				DstID:       addr.GetId(),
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

	// 2. Array / pointer element index projection.
	stride, isIndexed := resolveElementStride(base, elemTyp)
	idxVal, idxConstOK := EvalConstIntValue(key)
	if idxConstOK || isIndexed || keyName == "" {
		var edgeFlags ssadb.AliasEdgeFlags
		var opFlags ssadb.MemOpFlags = ssadb.MemOpFlagIndexScaled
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
		prog.MemFacts().RecordAliasEdge(ssadb.IrAliasEdge{
			FuncID:      funcID,
			DstID:       addr.GetId(),
			SrcID:       base.GetId(),
			EdgeKind:    int64(ssadb.AliasEdgeFieldAddr),
			FieldKey:    keyName,
			ConstOffset: constOffset,
			ByteWidth:   stride,
			Flags:       int64(edgeFlags),
		})
		prog.MemFacts().RecordOp(ssadb.IrMemOp{
			SiteID:      addr.GetId(),
			FuncID:      funcID,
			BlockID:     blockID,
			InstOrder:   instOrder,
			OpKind:      int64(ssadb.MemOpIndexAddr),
			TargetID:    base.GetId(),
			AuxValueID:  auxID,
			ConstOffset: constOffset,
			ByteWidth:   stride,
			Flags:       int64(opFlags),
		})
		return
	}

	// 3. Fallback unknown-offset field projection.
	width := ComputeTypeByteWidth(elemTyp)
	prog.MemFacts().RecordAliasEdge(ssadb.IrAliasEdge{
		FuncID:    funcID,
		DstID:     addr.GetId(),
		SrcID:     base.GetId(),
		EdgeKind:  int64(ssadb.AliasEdgeFieldAddr),
		FieldKey:  keyName,
		ByteWidth: width,
	})
}

func recordLoadFact(load *UnOp, address Value) {
	if load == nil || utils.IsNil(address) || load.GetId() <= 0 || address.GetId() <= 0 {
		return
	}
	prog := load.GetProgram()
	if prog == nil {
		return
	}
	funcID, blockID, instOrder := instCoordinates(load)
	width := ComputeTypeByteWidth(load.GetType())
	if width <= 0 {
		width = ComputeTypeByteWidth(address.GetType())
	}
	prog.MemFacts().RecordOp(ssadb.IrMemOp{
		SiteID:    load.GetId(),
		FuncID:    funcID,
		BlockID:   blockID,
		InstOrder: instOrder,
		OpKind:    int64(ssadb.MemOpLoad),
		TargetID:  address.GetId(),
		ByteWidth: width,
	})
}

func recordStoreFact(store, address, value Value) {
	if utils.IsNil(store) || utils.IsNil(address) || store.GetId() <= 0 || address.GetId() <= 0 {
		return
	}
	prog := store.GetProgram()
	if prog == nil {
		return
	}
	funcID, blockID, instOrder := instCoordinates(store)
	var valID int64
	var width int64
	if !utils.IsNil(value) {
		valID = value.GetId()
		width = ComputeTypeByteWidth(value.GetType())
	}
	if width <= 0 {
		width = ComputeTypeByteWidth(address.GetType())
	}
	prog.MemFacts().RecordOp(ssadb.IrMemOp{
		SiteID:     store.GetId(),
		FuncID:     funcID,
		BlockID:    blockID,
		InstOrder:  instOrder,
		OpKind:     int64(ssadb.MemOpStore),
		TargetID:   address.GetId(),
		AuxValueID: valID,
		ByteWidth:  width,
		Flags:      int64(ssadb.MemOpFlagIsWrite),
	})
	if valID > 0 {
		prog.MemFacts().RecordAliasEdge(ssadb.IrAliasEdge{
			FuncID:    funcID,
			DstID:     address.GetId(),
			SrcID:     valID,
			EdgeKind:  int64(ssadb.AliasEdgeIndirectStore),
			ByteWidth: width,
		})
	}
}

// recordIndexedMemberAccess records an IrMemOp(MemOpIndexAddr) ONLY when an
// array/slice element is indexed via MemberCall (Go, Java, C++, Rust). Plain
// named struct/object fields are already handled natively by SSA + Member-SSA.
func recordIndexedMemberAccess(object, key, site Value, isWrite bool) {
	if utils.IsNil(object) || utils.IsNil(key) || utils.IsNil(site) || object.GetId() <= 0 || site.GetId() <= 0 {
		return
	}
	prog := site.GetProgram()
	if prog == nil {
		prog = object.GetProgram()
	}
	if prog == nil || prog.Language == ssaconfig.C {
		// C emits explicit OpFieldAddr instructions via EmitFieldAddr.
		return
	}
	objTyp := object.GetType()
	isSlice := objTyp != nil && (objTyp.GetTypeKind() == SliceTypeKind || objTyp.GetTypeKind() == BytesTypeKind)
	idxVal, idxConstOK := EvalConstIntValue(key)
	if !isSlice {
		return
	}
	if c, isConst := ToConstInst(key); isConst && c != nil && !idxConstOK {
		// Property access like slice.length in Java/JS, not an element index.
		return
	}
	// Skip compiler-synthesized literal construction where the element shares
	// or precedes the slice literal's own range on initial fill.
	if isWrite {
		if m, isMake := ToMake(object); isMake && m != nil {
			// InterfaceAddFieldBuild populates 0..len-1 sequentially while building
			// the literal; those writes are always in-bounds initialization.
			if idxConstOK && idxVal >= 0 {
				if memObj, ok := prog.MemFacts().GetObject(object.GetId()); ok && memObj != nil && memObj.ConstSize < 0 {
					return
				}
			}
		}
	}
	stride, _ := resolveElementStride(object, site.GetType())
	funcID, blockID, instOrder := instCoordinates(site)
	var flags ssadb.MemOpFlags = ssadb.MemOpFlagIndexScaled
	if isWrite {
		flags |= ssadb.MemOpFlagIsWrite
	}
	constOffset := int64(0)
	if idxConstOK {
		constOffset = idxVal * stride
		flags |= ssadb.MemOpFlagOffsetKnown
	}
	prog.MemFacts().RecordOp(ssadb.IrMemOp{
		SiteID:      site.GetId(),
		FuncID:      funcID,
		BlockID:     blockID,
		InstOrder:   instOrder,
		OpKind:      int64(ssadb.MemOpIndexAddr),
		TargetID:    object.GetId(),
		AuxValueID:  key.GetId(),
		ConstOffset: constOffset,
		ByteWidth:   stride,
		Flags:       int64(flags),
	})
}

func recordMemberStore(object, key, value Value) {
	recordIndexedMemberAccess(object, key, value, true)
}

func recordMemberRead(object, key, value Value) {
	if !utils.IsNil(value) && value.GetType() != nil && value.GetType().GetTypeKind() == FunctionTypeKind {
		return
	}
	recordIndexedMemberAccess(object, key, value, false)
}

func markValueEscape(prog *Program, value Value, flag ssadb.MemObjectFlags) {
	if prog == nil || utils.IsNil(value) || value.GetId() <= 0 {
		return
	}
	if _, ok := prog.MemFacts().GetObject(value.GetId()); ok {
		prog.MemFacts().AddObjectFlags(value.GetId(), flag)
	}
}

// MarkAggregateCapacity records the element count and stride of an aggregate
// whose type is assigned after construction (Go make, Java new arrays).
func MarkAggregateCapacity(v Value, count int64, sizeExpr Value) {
	if utils.IsNil(v) || v.GetId() <= 0 {
		return
	}
	prog := v.GetProgram()
	if prog == nil {
		return
	}
	funcID, _, _ := instCoordinates(v)
	typ := targetObjectType(v)
	elemSize := int64(0)
	if layout := ComputeTypeByteLayout(typ); layout != nil {
		elemSize = layout.ElemSize
	}
	if elemSize <= 0 && typ != nil && typ.GetTypeKind() == SliceTypeKind {
		if obj, ok := ToObjectType(typ); ok && obj != nil && obj.FieldType != nil {
			elemSize = ComputeTypeByteWidth(obj.FieldType)
		}
	}
	if elemSize <= 0 {
		elemSize = ComputeTypeByteWidth(typ)
	}
	if elemSize <= 0 {
		elemSize = 1
	}
	constSize := int64(-1)
	if count >= 0 {
		constSize = count * elemSize
	}
	var sizeValID int64
	if !utils.IsNil(sizeExpr) && sizeExpr.GetId() > 0 {
		sizeValID = sizeExpr.GetId()
	}
	prog.MemFacts().RecordObject(ssadb.IrMemObject{
		ObjectID:    v.GetId(),
		FuncID:      funcID,
		Kind:        int64(ssadb.MemObjectAggregate),
		ConstSize:   constSize,
		ElemSize:    elemSize,
		SizeValueID: sizeValID,
		TypeID:      typeIDOf(prog, typ),
	})
}
