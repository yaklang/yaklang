package csource

import (
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Recover the descriptor's int ABI on both sides of an open/close pair.
// Keep the trailing mode argument of variadic open.
func (e *ssaEmitter) declareDescriptorCalls(used map[string]bool) {
	if e.model.HasDWARF || e.artifact == nil || e.artifact.Format != core.FormatELF || e.p.os != core.OSLinux ||
		!used["open"] || !used["close"] || e.selected["open"] || e.selected["close"] ||
		e.modelExtern("open") != nil || e.modelExtern("close") != nil {
		return
	}
	word := signedType(4)
	e.declareExtern("open", "int open(const char *, int, ...);", word, e.bytePointerType(), word)
	e.typedExterns["open"].Variadic = true
	e.declareExtern("close", "int close(int);", word, word)
	if used["__errno_location"] && !e.selected["__errno_location"] && e.modelExtern("__errno_location") == nil {
		e.declareExtern("__errno_location", "int *__errno_location(void);", &CType{Kind: TypePointer, Size: e.p.pointerSize, Elem: word})
	}
}

// Keep a full-width carrier for shared names. Changing one writer would
// otherwise change the interpretation of every other writer of that name.
func (e *ssaEmitter) descriptorResults() {
	e.savedInts = nil
	if e.typedExterns["open"] == nil {
		return
	}
	owners := make(map[string]int)
	for id, named := range e.named {
		if named && e.aliasIDs[id] == 0 {
			owners[e.valueName(id)]++
		}
	}
	for id, named := range e.named {
		if !named || e.aliasIDs[id] != 0 || e.inlineIDs[id] {
			continue
		}
		name := e.valueName(id)
		if owners[name] != 1 || e.isParamName(name) {
			continue
		}
		value, _ := e.fn.GetValueById(id)
		call, ok := ssa.ToCall(value)
		if !ok {
			continue
		}
		f, _ := call.GetValueById(call.Method)
		if _, ok := f.(*ssa.Function); !ok || e.model.Recovered[id] != nil {
			continue
		}
		switch f.GetName() {
		case "open":
			if e.onlyLowBitsRead(id, 32) && e.descriptorUses(id, 0) {
				e.declNameTypes[name] = unsignedType(4)
			}
		case "__errno_location":
			if proto := e.typedExterns[f.GetName()]; proto != nil {
				e.declNameTypes[name] = proto.Return
				e.savedIntPairs(id, owners)
			}
		}
	}
}

// Narrow only values consumed as arguments, comparisons or returns. A shift
// or addition after widening must still run on the full register.
func (e *ssaEmitter) descriptorUses(id int64, depth int) bool {
	if depth > 8 {
		return false
	}
	for _, use := range e.live[id] {
		if use.effect || use.edge {
			return false
		}
		user, _ := e.fn.GetInstructionById(use.at)
		switch u := user.(type) {
		case *ssa.TypeCast:
			if !integerCType(e.cType(u.GetType())) || !e.descriptorUses(use.at, depth+1) {
				return false
			}
		case *ssa.Call:
			if u.Method == id {
				return false
			}
		case *ssa.Return:
		case *ssa.BinOp:
			if !integerComparison(u) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// A saved errno may be signed. Only adopt the prototype's int type when
// the load flows unchanged to a single store through the very same pointer.
// No other consumer may observe a different extension to register width.
func (e *ssaEmitter) savedIntPairs(id int64, owners map[string]int) {
	sameAddress := func(v ssa.Value) bool {
		if v == nil {
			return false
		}
		if cast, ok := ssa.ToTypeCast(v); ok && pointerCType(e.cType(cast.GetType())) && e.aliasIDs[v.GetId()] == 0 {
			return cast.Value == id
		}
		return v.GetId() == id
	}
	for _, fx := range e.machine.Effects[e.fn] {
		if fx.Kind != ssamachine.Store || fx.Bytes != nil || fx.Width != 32 || fx.Value == nil || !sameAddress(fx.Address) {
			continue
		}
		v := fx.Value
		for depth := 0; depth < maxInlineExprDepth && len(e.live[v.GetId()]) == 1; depth++ {
			cast, ok := ssa.ToTypeCast(v)
			if !ok || e.readsComputedName(v) || e.aliasIDs[v.GetId()] != 0 {
				break
			}
			typ := e.cType(v.GetType())
			if !integerCType(typ) || typ.Bits < 32 {
				break
			}
			next, ok := e.fn.GetValueById(cast.Value)
			if !ok || next == nil {
				break
			}
			v = next
		}
		loadID := v.GetId()
		load := e.loadResults[loadID]
		if load == nil || load.Width != 32 || load.Bytes != nil || !sameAddress(load.Address) ||
			len(e.live[loadID]) != 1 || !e.named[loadID] || e.aliasIDs[loadID] != 0 || e.inlineLoads[loadID] {
			continue
		}
		name := e.valueName(loadID)
		if owners[name] != 1 || e.isParamName(name) || !integerCType(e.declNameTypes[name]) {
			continue
		}
		e.declNameTypes[name] = signedType(4)
		if e.savedInts == nil {
			e.savedInts = make(map[int64]string)
		}
		e.savedInts[loadID] = name
		e.savedInts[fx.Value.GetId()] = name
	}
}

func (e *ssaEmitter) savedInt(effect *ssamachine.Effect) string {
	if len(e.savedInts) == 0 || effect.Width != 32 {
		return ""
	}
	operand := effect.Value
	if effect.Kind == ssamachine.Load {
		operand = effect.Result
	}
	if operand == nil {
		return ""
	}
	return e.savedInts[operand.GetId()]
}
