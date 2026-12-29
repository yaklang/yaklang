package csource

import (
	"fmt"

	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// planSSAViews replaces the old body-scanned view planner. Every decision is
// made from SSA uses and machine effects before the single body render.
func (e *ssaEmitter) planSSAViews() {
	if e.fn == nil || e.p == nil || e.p.pointerSize != 8 || e.model == nil {
		return
	}
	for id := range e.loadResultIDs {
		e.planNarrowIntegerRead(id)
	}
	e.collectElementUsesSSA()
	written := e.plannedWrites()
	counts := e.ssaNameUseCounts(written)
	shared := e.sharedValueNamesFor(written)
	for id, name := range written {
		count := counts[name]
		if count == nil || shared[name] {
			if shared[name] && count != nil && count.integer >= 1 &&
				count.all == count.integer+count.writes+count.edges {
				if _, temporary := parseValueName(name); temporary && pointerCType(e.valueType(id)) {
					e.integerNames[name] = true
				}
			}
			continue
		}
		if count.integer < 2 || count.integer <= count.writes {
			continue
		}
		if count.integer <= count.all-count.edges-count.integer-count.writes {
			continue
		}
		if typ := e.valueType(id); typ == nil || !pointerCType(typ) {
			continue
		}
		e.integerViews[id] = true
	}
	for id, name := range written {
		count := counts[name]
		if count == nil || shared[name] || count.integerTarget == nil || count.integerMixed {
			continue
		}
		if count.integerTyped == 0 || count.integerTyped != count.integer {
			continue
		}
		if count.all != count.writes+count.integer || count.integer <= count.writes {
			continue
		}
		typ := e.valueType(id)
		if typ == nil || !integerCType(typ) || typ.Bits <= 0 {
			continue
		}
		target := count.integerTarget
		if !integerCType(target) || target.Bits <= 0 || target.Bits > typ.Bits {
			continue
		}
		if CTypeName(target) == CTypeName(typ) {
			continue
		}
		e.integerViewTypes[id] = target
	}
	e.planFrameArgumentsSSA(counts, shared, written)
	e.planAbsoluteViewsSSA()
	e.planDerefPointeesSSA(written, counts, shared)
	e.planPointerViewsSSA(written, counts, shared)
	e.planAbsoluteNamesSSA()
	clear(e.elementUses)
	e.resetAddrCache()
}

func (e *ssaEmitter) plannedWrites() map[int64]string {
	written := make(map[int64]string)
	add := func(id int64) {
		if id == 0 || e.aliasIDs[id] != 0 {
			return
		}
		if name := e.valueName(id); name != "" && name != "0" && name != "frame" {
			written[id] = name
		}
	}
	for _, blockID := range e.fn.Blocks {
		block, ok := e.getBlock(blockID)
		if !ok {
			continue
		}
		for _, phiID := range block.Phis {
			if e.deadPhis[phiID] || e.aliasIDs[phiID] != 0 {
				continue
			}
			add(phiID)
		}
		for _, id := range block.Insts {
			if !e.named[id] || e.inlineIDs[id] || e.bareCalls[id] || e.loadResultIDs[id] || len(e.live[id]) == 0 {
				continue
			}
			value, ok := e.getValue(id)
			if !ok || value == nil {
				continue
			}
			switch value.(type) {
			case *ssa.ConstInst, *ssa.Phi, *ssa.Parameter, *ssa.Undefined:
				continue
			}
			add(id)
		}
	}
	for _, list := range e.effects {
		for i := range list {
			fx := list[i]
			if fx.Kind != ssamachine.Load || fx.Result == nil {
				continue
			}
			id := fx.Result.GetId()
			if e.deadLoads[id] || e.inlineLoads[id] || e.aliasIDs[id] != 0 {
				continue
			}
			if _, isParam := e.paramNames[id]; isParam {
				continue
			}
			add(id)
		}
	}
	for id := range e.loadResultIDs {
		if !e.deadLoads[id] && !e.inlineLoads[id] && e.aliasIDs[id] == 0 {
			if _, isParam := e.paramNames[id]; !isParam {
				add(id)
			}
		}
	}
	return written
}

func (e *ssaEmitter) sharedValueNamesFor(written map[int64]string) map[string]bool {
	writes := make(map[string]int, len(written))
	for id, name := range written {
		if len(e.live[id]) != 0 {
			writes[name]++
		}
	}
	shared := make(map[string]bool)
	for name, count := range writes {
		if count > 1 {
			shared[name] = true
		}
	}
	return shared
}

func (e *ssaEmitter) ssaNameUseCounts(written map[int64]string) map[string]*valueNameUse {
	counts := make(map[string]*valueNameUse)
	get := func(name string) *valueNameUse {
		c := counts[name]
		if c == nil {
			c = &valueNameUse{}
			counts[name] = c
		}
		return c
	}
	for _, name := range written {
		c := get(name)
		c.all++
		c.writes++
	}
	seen := make(map[int64]bool)
	visit := func(id int64) {
		if id == 0 || seen[id] {
			return
		}
		seen[id] = true
		canonical := id
		for depth := 0; depth < 32; depth++ {
			if next := e.aliasIDs[canonical]; next != 0 && next != canonical {
				canonical = next
				continue
			}
			break
		}
		name := e.valueName(canonical)
		if name == "" || name == "0" || name == "frame" {
			return
		}
		for _, use := range e.live[id] {
			if use.at != 0 && e.aliasIDs[use.at] != 0 {
				continue
			}
			c := get(name)
			c.all++
			if use.effect || use.edge {
				if use.edge {
					c.edges++
				}
				continue
			}
			user := e.instructionValue(use.at)
			switch u := user.(type) {
			case *ssa.TypeCast:
				typ := e.cType(u.GetType())
				switch {
				case integerCType(typ):
					c.integer++
					c.integerTyped++
					if c.integerTarget == nil {
						c.integerTarget = typ
					} else if CTypeName(c.integerTarget) != CTypeName(typ) {
						c.integerMixed = true
					}
				case pointerCType(typ):
					c.pointer++
				}
			case *ssa.BinOp:
				if u.Op == ssa.OpEq || u.Op == ssa.OpNotEq {
					c.compared = true
				}
				if u.Op == ssa.OpAdd || u.Op == ssa.OpSub {
					if value := e.instructionValue(id); value != nil && pointerCType(e.cType(value.GetType())) {
						c.integer++
					}
				}
			}
		}
	}
	// Calls can convert a pointer-valued argument to an integer parameter or
	// an integer argument to a pointer parameter without a separate SSA cast.
	for _, blockID := range e.fn.Blocks {
		block, ok := e.getBlock(blockID)
		if !ok {
			continue
		}
		for _, id := range block.Insts {
			value := e.instructionValue(id)
			call, ok := value.(*ssa.Call)
			if !ok || call == nil {
				continue
			}
			callee, ok := e.getValue(call.Method)
			if !ok || callee == nil {
				continue
			}
			fn, direct := callee.(*ssa.Function)
			if !direct {
				continue
			}
			params, known, variadic, _, _ := e.directCallSignature(fn)
			if !known || len(params) == 0 {
				continue
			}
			args := e.renderedArgs(call)
			for i, argID := range args {
				if !variadic && i >= len(params) {
					break
				}
				var pt *CType
				if i < len(params) {
					pt = params[i].Type
				}
				argVal, ok := e.getValue(argID)
				if !ok || argVal == nil || pt == nil {
					continue
				}
				canonical := argID
				for depth := 0; depth < 32; depth++ {
					if next := e.aliasIDs[canonical]; next != 0 && next != canonical {
						canonical = next
						continue
					}
					break
				}
				name := e.valueName(canonical)
				if name == "" || name == "0" || name == "frame" {
					continue
				}
				fromPointer := pointerCType(e.exprCType(argVal)) || e.isPointerOperand(argVal)
				c := get(name)
				if integerCType(pt) && fromPointer {
					c.integer++
				} else if pointerCType(pt) && !fromPointer {
					c.pointer++
				}
			}
		}
	}
	for id := range e.named {
		visit(id)
	}
	for id := range e.valueNames {
		visit(id)
	}
	for id := range e.live {
		visit(id)
	}
	return counts
}

// collectElementUsesSSA records memory accesses by base spelling before
// rendering, matching the bookkeeping memoryLvalue performs during emission.
func (e *ssaEmitter) collectElementUsesSSA() {
	e.elementUses = make(map[string]elementUse)
	record := func(info addressInfo, access *CType) {
		if access == nil || info.failed || info.isAbsolute || info.local != nil || access.Kind == TypeBool {
			return
		}
		if !integerCType(access) && !e.pointerArrayAccess(info, access) {
			return
		}
		base := info.base
		if base == "" {
			base = info.raw
		}
		if _, ok := parseValueName(base); !ok {
			return
		}
		use := e.elementUses[base]
		typ := CTypeName(access)
		width := access.SizeBytes()
		aligned := width > 0 && info.disp%width == 0
		if aligned && !(info.index != "" && info.stride != width) {
			if use.anyPointee == "" || use.anyPointee == typ {
				use.anyPointee = typ
			} else {
				use.anyPointee = "!conflict"
			}
		}
		if !aligned || info.index != "" && info.stride != width || use.count > 0 && use.pointee != typ {
			typ = ""
		}
		use.pointee = typ
		use.count++
		e.elementUses[base] = use
	}
	for _, list := range e.effects {
		for i := range list {
			fx := list[i]
			if fx.Address == nil || fx.Bytes != nil {
				continue
			}
			if fx.Kind == ssamachine.Load {
				if fx.Result == nil || e.deadLoads[fx.Result.GetId()] {
					continue
				}
				if _, isParam := e.paramNames[fx.Result.GetId()]; isParam {
					continue
				}
			}
			info := e.analyze(fx.Address, 0)
			if info.failed || info.base == "frame" && e.frame.FPSet && e.savedFrameSlot && info.disp == -e.p.pointerSize && info.disp == e.frame.FP && fx.Width == uint16(e.p.pointerSize*8) {
				continue
			}
			access := e.effectType(fx)
			if fx.Kind == ssamachine.Load && info.local == nil && access != nil {
				if declared := e.valueType(fx.Result.GetId()); declared != nil && pointerCType(declared) &&
					integerCType(access) && access.Bits == e.p.pointerSize*8 && fx.Width == uint16(e.p.pointerSize*8) {
					access = declared
				}
			}
			record(info, access)
		}
	}
}

func (e *ssaEmitter) planDerefPointeesSSA(written map[int64]string, counts map[string]*valueNameUse, shared map[string]bool) {
	e.derefPointees = make(map[string]string)
	e.derefViews = make(map[int64]string)
	for id, name := range written {
		if shared[name] {
			continue
		}
		use := e.elementUses[name]
		if e.phiValues[id] && (use.pointee == "uint8_t" || use.anyPointee == "uint8_t" || use.anyPointee == "!conflict") && e.planLinkCursor(id, shared) {
			e.derefPointees[name] = "void *"
			continue
		}
		if e.phiValues[id] && use.anyPointee != "" && use.anyPointee != "!conflict" && use.count >= 1 {
			e.planByteCursor(id, shared, use.anyPointee)
			continue
		}
		if !e.loadResultIDs[id] {
			continue
		}
		count := counts[name]
		if use.pointee == "" || count == nil || count.compared || count.all-count.writes != use.count {
			continue
		}
		decl := e.declNameTypes[name]
		if decl != nil && decl.Kind == TypePointer && decl.Elem != nil && decl.Elem.Kind != TypeVoid {
			continue
		}
		if fx := e.loadResults[id]; fx != nil && fx.Address != nil {
			info := e.analyze(fx.Address, 0)
			if t := e.lvalueType(info, nil); t != nil && t.Kind == TypePointer && t.Elem != nil && t.Elem.Kind != TypeVoid {
				continue
			}
		}
		e.derefPointees[name] = use.pointee
	}
	for id, name := range e.valueNames {
		if pointee, ok := e.derefPointees[name]; ok {
			if pointee == "void *" && e.loadResultIDs[id] && e.elementUses[name].count == 0 {
				continue
			}
			e.derefViews[id] = pointee
		}
	}
	for id, name := range written {
		if _, ok := e.derefViews[id]; ok {
			continue
		}
		if pointee, ok := e.derefPointees[name]; ok {
			if pointee == "void *" && e.loadResultIDs[id] && e.elementUses[name].count == 0 {
				continue
			}
			e.derefViews[id] = pointee
		}
	}
}

func (e *ssaEmitter) planPointerViewsSSA(written map[int64]string, counts map[string]*valueNameUse, shared map[string]bool) {
	for id, name := range written {
		if shared[name] {
			continue
		}
		if _, dereferenced := e.derefPointees[name]; dereferenced {
			continue
		}
		count := counts[name]
		if count == nil || count.pointer < 1 || count.pointer <= count.all-count.pointer-count.writes {
			continue
		}
		if typ := e.valueType(id); typ == nil || !integerCType(typ) {
			continue
		}
		e.pointerViews[id] = true
	}
}

func (e *ssaEmitter) planAbsoluteViewsSSA() {
	if e.data == nil || !e.data.codeOnly || e.absoluteUses == nil {
		return
	}
	for _, list := range e.effects {
		for i := range list {
			fx := list[i]
			if fx.Address == nil || fx.Bytes != nil {
				continue
			}
			info := e.analyze(fx.Address, 0)
			if info.failed || !info.isAbsolute {
				continue
			}
			absAddr := info.absolute + uint64(info.disp)
			if e.p.bits == 32 {
				absAddr = uint64(uint32(absAddr))
			}
			if blob, offset, ok := e.data.ensure(absAddr); ok && offset < blob.size {
				typ := e.effectType(fx)
				if fx.Kind == ssamachine.Load && info.local == nil {
					if declared := e.valueType(fx.Result.GetId()); declared != nil && pointerCType(declared) &&
						integerCType(typ) && typ.Bits == e.p.pointerSize*8 && fx.Width == uint16(e.p.pointerSize*8) {
						typ = declared
					}
				}
				e.absoluteElement(absAddr, blob.size-offset, typ)
			}
		}
	}
}

func (e *ssaEmitter) planAbsoluteNamesSSA() {
	if len(e.absoluteUses) == 0 {
		return
	}
	used := make(map[string]bool)
	for _, p := range e.params {
		if p != nil && p.Name != "" {
			used[p.Name] = true
		}
	}
	for _, local := range e.locals {
		if local.Name != "" {
			used[local.Name] = true
		}
		if local.Local.Name != "" {
			used[local.Local.Name] = true
		}
	}
	for id := range e.named {
		if name := e.valueName(id); name != "" {
			used[name] = true
		}
	}
	for _, name := range e.valueNames {
		if name != "" {
			used[name] = true
		}
	}
	e.selectAbsoluteViews(used)
}

func (e *ssaEmitter) selectAbsoluteViews(used map[string]bool) {
	var selected map[uint64]absoluteAccess
	for a, n := range e.absoluteUses {
		if n < 3 {
			continue
		}
		if used == nil {
			used = map[string]bool{}
		}
		if selected == nil {
			selected = make(map[uint64]absoluteAccess)
		}
		if b, ok := selected[a.addr]; ok {
			if n < e.absoluteUses[b] || n == e.absoluteUses[b] && b.typ < a.typ {
				continue
			}
			delete(e.absoluteNames, b)
		}
		name := fmt.Sprintf("p_%x", a.addr)
		if used[name] || e.names[name] != 0 || e.isParamName(name) {
			continue
		}
		if e.absoluteNames == nil {
			e.absoluteNames = make(map[absoluteAccess]string)
		}
		selected[a.addr] = a
		e.absoluteNames[a] = name
	}
	e.absoluteUses = nil
}

// planFrameArgumentsSSA is the pre-render form of planFrameArguments. The
// frame word access check and the escape check use SSA effects and uses; no
// rendered body text is consulted.
func (e *ssaEmitter) planFrameArgumentsSSA(counts map[string]*valueNameUse, shared map[string]bool, written map[int64]string) {
	if e.savedArgs != nil || e.model == nil || e.model.HasDWARF || e.p == nil || e.p.pointerSize != 8 ||
		e.fn == nil || e.fn.EnterBlock == 0 || len(e.startEffect) != 0 || !e.frameUsed || e.frameStorage == "" {
		return
	}
	entry := e.blocks[e.fn.EnterBlock]
	if entry == nil || len(entry.Preds) > 0 {
		return
	}
	if e.frame.FPSet && e.frame.FP != 0 {
		return
	}
	// First pass: require every frame access in the function to be an aligned
	// unsigned 64-bit word and confirm there is a candidate entry store.
	sawCandidate := false
	for _, list := range e.effects {
		for i := range list {
			fx := list[i]
			if fx.Address == nil {
				continue
			}
			if fx.Bytes != nil {
				return
			}
			info := e.analyze(fx.Address, 0)
			if info.failed {
				return
			}
			if fx.Kind == ssamachine.Load && info.base == "frame" && e.frame.FPSet && e.savedFrameSlot &&
				info.disp == -e.p.pointerSize && info.disp == e.frame.FP && fx.Width == uint16(e.p.pointerSize*8) {
				continue
			}
			if info.base != "frame" {
				continue
			}
			if info.local != nil || info.isAbsolute || info.index != "" || fx.Width != 64 || fx.Signed {
				return
			}
			typ := e.effectType(fx)
			if fx.Kind == ssamachine.Load && fx.Result != nil && info.local == nil {
				if declared := e.valueType(fx.Result.GetId()); declared != nil && pointerCType(declared) &&
					integerCType(typ) && typ.Bits == e.p.pointerSize*8 && fx.Width == uint16(e.p.pointerSize*8) {
					typ = declared
				}
			}
			if typ == nil || typ.Kind != TypeUInt || typ.Bits != 64 || typ.Alias != "" || CTypeName(typ) != "uint64_t" {
				return
			}
			offset := e.frameSize + info.disp
			if e.frameSize <= 0 || offset < 0 || info.disp > -8 || offset%8 != 0 {
				return
			}
			e.frameAccesses[3] = true // u64 view
			if fx.Kind == ssamachine.Store && fx.Block != nil && fx.Block.GetId() == e.fn.EnterBlock &&
				fx.Value != nil && fx.After != nil {
				if id := fx.Value.GetId(); e.paramNames[id] != "" {
					sawCandidate = true
				}
			}
		}
	}
	if !sawCandidate {
		return
	}
	if e.frameAddressEscapes() {
		return
	}
	type home struct {
		store    *ssamachine.Effect
		loads    []int64
		conflict bool
	}
	homes := make(map[int64]*home)
	for _, list := range e.effects {
		for i := range list {
			fx := list[i]
			if fx.Kind == ssamachine.Load && fx.Result != nil {
				if id := fx.Result.GetId(); e.loadResultIDs[id] && e.loadResults[id] != fx {
					return
				}
			}
			if fx.Address == nil {
				continue
			}
			info := e.analyze(fx.Address, 0)
			if info.failed {
				return
			}
			if info.base != "frame" {
				continue
			}
			if info.index != "" || fx.Bytes != nil || fx.Signed || fx.Width != 64 || info.disp%8 != 0 {
				return
			}
			if info.local != nil || info.disp >= 0 || info.disp < -e.frameSize {
				continue
			}
			h := homes[info.disp]
			if h == nil {
				h = &home{}
				homes[info.disp] = h
			}
			if fx.Kind == ssamachine.Store {
				if fx.Value == nil || fx.After == nil || fx.Block == nil || fx.Block.GetId() != e.fn.EnterBlock || h.store != nil {
					h.conflict = true
					continue
				}
				h.store = fx
				continue
			}
			if fx.Result == nil || fx.Block == nil || fx.Block.GetId() == e.fn.EnterBlock {
				h.conflict = true
				continue
			}
			h.loads = append(h.loads, fx.Result.GetId())
		}
	}
	e.savedArgs = make(map[*ssamachine.Effect]bool)
	for _, h := range homes {
		if h.conflict || h.store == nil || len(h.loads) == 0 {
			continue
		}
		id := h.store.Value.GetId()
		name := e.paramNames[id]
		if e.aliasIDs[id] != 0 || name == "" || !sameCType(e.declNameTypes[name], unsignedType(8)) {
			continue
		}
		conflict := false
		for other, dst := range written {
			if dst == name && other != id {
				conflict = true
				break
			}
		}
		for _, list := range e.effects {
			for i := range list {
				fx := list[i]
				if fx.Address == nil {
					continue
				}
				if info := e.analyze(fx.Address, 0); info.base == name {
					conflict = true
				}
			}
		}
		if conflict {
			continue
		}
		for _, load := range h.loads {
			if load == id {
				continue
			}
			dst := e.valueName(load)
			if fx := e.loadResults[load]; fx == nil || fx.After == nil || e.deadLoads[load] || e.aliasIDs[load] != 0 ||
				e.isParamName(dst) || shared[dst] || !e.savedCallUse(load) || !sameCType(e.declNameTypes[dst], unsignedType(8)) {
				h.conflict = true
				break
			}
		}
		if h.conflict {
			continue
		}
		if e.savedOrigins == nil {
			e.savedOrigins = make(map[int64][2]int64)
		}
		for _, load := range h.loads {
			if load != id {
				e.savedArgs[h.store] = true
				e.savedOrigins[load] = [2]int64{h.store.After.GetId(), e.loadResults[load].After.GetId()}
				e.deadLoads[load] = true
				delete(e.inlineLoads, load)
				e.aliasIDs[load] = id
			}
		}
	}
	_ = counts
}

// frameAddressEscapes reports any use of a frame address other than as the
// address of an aligned frame effect or an intermediate address computation.
func (e *ssaEmitter) frameAddressEscapes() bool {
	var frameIDs map[int64]bool
	for _, blockID := range e.fn.Blocks {
		block, ok := e.getBlock(blockID)
		if !ok {
			continue
		}
		for _, id := range block.Insts {
			value, ok := e.getValue(id)
			if !ok || value == nil {
				continue
			}
			switch value.(type) {
			case *ssa.ConstInst, *ssa.Phi, *ssa.Parameter, *ssa.Undefined:
				continue
			}
			if e.analyze(value, 0).base == "frame" {
				if frameIDs == nil {
					frameIDs = make(map[int64]bool)
				}
				frameIDs[id] = true
			}
		}
	}
	if len(frameIDs) == 0 {
		return false
	}
	for _, list := range e.effects {
		for i := range list {
			fx := list[i]
			if fx.Value != nil && frameIDs[fx.Value.GetId()] {
				return true
			}
		}
	}
	for id := range frameIDs {
		for _, use := range e.live[id] {
			if use.effect {
				found := false
				for _, list := range e.effects {
					for i := range list {
						fx := list[i]
						if fx.Block == nil || fx.After == nil {
							continue
						}
						if fx.Block.GetId() != use.block || fx.After.GetId() != use.at {
							continue
						}
						found = true
						if fx.Value != nil && fx.Value.GetId() == id {
							return true
						}
						if fx.Address == nil || fx.Address.GetId() != id {
							return true
						}
					}
				}
				if !found {
					return true
				}
				continue
			}
			if use.edge {
				return true
			}
			value := e.instructionValue(use.at)
			if value == nil {
				return true
			}
			switch value.(type) {
			case *ssa.BinOp, *ssa.TypeCast, *ssa.UnOp:
				if e.analyze(value, 0).base == "frame" {
					continue
				}
			}
			return true
		}
	}
	return false
}
