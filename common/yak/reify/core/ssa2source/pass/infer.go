package pass

import (
	"strings"

	"github.com/yaklang/yaklang/common/yak/reify/core/symbol"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type inferFuncCache struct {
	name    string
	ptrBits int
	vals    []ssa.Value
	valByID map[int64]ssa.Value
	rets    []*ssa.Return
	calls   []string
	active  bool
}

func detectInferPtrBits(function *ssa.Function, valByID map[int64]ssa.Value) int {
	has32 := false
	checkType := func(t ssa.Type) bool {
		if t == nil {
			return false
		}
		s := t.String()
		if strings.Contains(s, "64") {
			return true
		}
		if strings.Contains(s, "32") {
			has32 = true
		}
		return false
	}
	for _, id := range function.Params {
		if v, ok := function.GetValueById(id); ok && v != nil && checkType(v.GetType()) {
			return 64
		}
	}
	for _, v := range valByID {
		if v != nil && checkType(v.GetType()) {
			return 64
		}
	}
	for _, id := range function.Blocks {
		block, ok := function.GetBasicBlockByID(id)
		if !ok || block == nil {
			continue
		}
		for _, instID := range block.Insts {
			if inst, ok := function.GetInstructionById(instID); ok && inst != nil {
				if v, ok := ssa.ToValue(inst); ok && v != nil && checkType(v.GetType()) {
					return 64
				}
			}
		}
	}
	if has32 {
		return 32
	}
	return 64
}

func collectInferFunc(function *ssa.Function) inferFuncCache {
	// Skip duplicating every value into a map[int64]ssa.Value on very large
	// functions: instructionStore.Get is already an O(1) dense page lookup.
	var valByID map[int64]ssa.Value
	totalValues := len(function.Params)
	for _, blockID := range function.Blocks {
		if block, ok := function.GetBasicBlockByID(blockID); ok && block != nil {
			totalValues += len(block.Phis) + len(block.Insts)
		}
	}
	if len(function.Blocks) <= 512 {
		valByID = make(map[int64]ssa.Value, totalValues)
		for _, id := range function.Params {
			if v, ok := function.GetValueById(id); ok && v != nil {
				valByID[id] = v
			}
		}
	}
	cf := inferFuncCache{
		name:    function.GetName(),
		vals:    make([]ssa.Value, 0, totalValues),
		valByID: valByID,
		active:  true,
	}
	var seenCalls map[string]struct{}
	blocks := make([]*ssa.BasicBlock, 0, len(function.Blocks))
	count := 0
	for _, blockID := range function.Blocks {
		block, ok := function.GetBasicBlockByID(blockID)
		if !ok || block == nil {
			continue
		}
		count += len(block.Phis) + len(block.Insts)
		blocks = append(blocks, block)
	}
	cf.vals = make([]ssa.Value, 0, count)
	for _, block := range blocks {
		for _, id := range block.Phis {
			if instruction, ok := function.GetInstructionById(id); ok && instruction != nil {
				if value, ok := ssa.ToValue(instruction); ok && value != nil {
					cf.vals = append(cf.vals, value)
					if valByID != nil {
						valByID[id] = value
					}
				}
			}
		}
		for _, id := range block.Insts {
			if instruction, ok := function.GetInstructionById(id); ok && instruction != nil {
				if ret, ok := instruction.(*ssa.Return); ok && ret != nil {
					cf.rets = append(cf.rets, ret)
				}
				if value, ok := ssa.ToValue(instruction); ok && value != nil {
					if call, ok := value.(*ssa.Call); ok && call != nil {
						if callee := lookupInferValue(valByID, call, call.Method); callee != nil {
							if cname := callee.GetName(); cname != "" {
								if seenCalls == nil {
									seenCalls = make(map[string]struct{}, 8)
								}
								if _, seen := seenCalls[cname]; !seen {
									seenCalls[cname] = struct{}{}
									cf.calls = append(cf.calls, cname)
								}
							}
						}
					}
					cf.vals = append(cf.vals, value)
					if valByID != nil {
						valByID[id] = value
					}
				}
			}
		}
	}
	cf.ptrBits = detectInferPtrBits(function, valByID)
	return cf
}

func lookupInferValue(valByID map[int64]ssa.Value, inst ssa.Instruction, id int64) ssa.Value {
	if id <= 0 {
		return nil
	}
	if valByID != nil {
		if v, ok := valByID[id]; ok {
			return v
		}
	}
	if v, ok := inst.GetValueById(id); ok && v != nil {
		if valByID != nil {
			valByID[id] = v
		}
		return v
	}
	return nil
}

func cachedReturnsPointer(rets []*ssa.Return, valByID map[int64]ssa.Value) bool {
	for _, ret := range rets {
		for _, id := range ret.Results {
			if item := lookupInferValue(valByID, ret, id); item != nil && isPointerType(item.GetType()) {
				return true
			}
		}
	}
	return false
}

func markCachedReturnNulls(rets []*ssa.Return, valByID map[int64]ssa.Value, ptrBits int) bool {
	changed := false
	for _, ret := range rets {
		for _, id := range ret.Results {
			if item := lookupInferValue(valByID, ret, id); item != nil && setPointerWithBits(item, ptrBits) {
				changed = true
			}
		}
	}
	return changed
}

func runInferRounds(funcs []inferFuncCache, localPtrs map[string]bool, sharedReturnsPtr func(string) bool) int {
	if len(funcs) == 0 {
		return 0
	}
	callersOf := make(map[string][]int, len(funcs))
	for i := range funcs {
		for _, callee := range funcs[i].calls {
			callersOf[callee] = append(callersOf[callee], i)
		}
	}
	changed := 0
	var newlyPtr []string
	for round := 0; round < 12; round++ {
		roundChanged := false
		newlyPtr = newlyPtr[:0]
		for i := range funcs {
			cf := &funcs[i]
			if !cf.active {
				continue
			}
			fnChanged := false
			isPtr := localPtrs[cf.name] || (sharedReturnsPtr != nil && sharedReturnsPtr(cf.name))
			if !isPtr && cachedReturnsPointer(cf.rets, cf.valByID) {
				localPtrs[cf.name] = true
				isPtr = true
				newlyPtr = append(newlyPtr, cf.name)
				fnChanged = true
			}
			if isPtr && markCachedReturnNulls(cf.rets, cf.valByID, cf.ptrBits) {
				fnChanged = true
			}
			// Within inference a pointer stays a pointer. Retire only values whose
			// propagation is complete, keeping the order of the remaining work.
			pending := cf.vals[:0]
			for _, value := range cf.vals {
				updated, done := inferValueCachedWithBits(value, cf.valByID, localPtrs, sharedReturnsPtr, cf.ptrBits)
				if !done {
					pending = append(pending, value)
				}
				if updated {
					fnChanged = true
					changed++
				}
			}
			cf.vals = pending
			cf.active = fnChanged
			if fnChanged {
				roundChanged = true
			}
		}
		if !roundChanged {
			break
		}
		for _, callee := range newlyPtr {
			for _, callerIdx := range callersOf[callee] {
				funcs[callerIdx].active = true
			}
		}
	}
	return changed
}

// InferTypes propagates pointer types from known C signatures and from
// pointer arithmetic, phi nodes, and calls to functions whose return type is
// already known. It intentionally does not guess struct layouts.
func InferTypes(program *ssa.Program) int {
	if program == nil {
		return 0
	}
	var funcs []inferFuncCache
	program.Funcs.ForEach(func(_ string, function *ssa.Function) bool {
		if function != nil && !function.IsExtern() {
			funcs = append(funcs, collectInferFunc(function))
		}
		return true
	})
	returnPointer := make(map[string]bool, len(funcs))
	changed := runInferRounds(funcs, returnPointer, nil)
	InferTypeLattice(program)
	return changed
}

func inferValueWith(value ssa.Value, localPtrs map[string]bool, sharedReturnsPtr func(string) bool) bool {
	changed, _ := inferValueCachedWithBits(value, nil, localPtrs, sharedReturnsPtr, 64)
	return changed
}

func inferValueCached(value ssa.Value, valByID map[int64]ssa.Value, localPtrs map[string]bool, sharedReturnsPtr func(string) bool) bool {
	changed, _ := inferValueCachedWithBits(value, valByID, localPtrs, sharedReturnsPtr, 64)
	return changed
}

func inferValueCachedWithBits(value ssa.Value, valByID map[int64]ssa.Value, localPtrs map[string]bool, sharedReturnsPtr func(string) bool, ptrBits int) (changed, done bool) {
	switch typed := value.(type) {
	case *ssa.Call:
		if typed == nil {
			return false, false
		}
		name := ""
		if callee := lookupInferValue(valByID, typed, typed.Method); callee != nil {
			name = callee.GetName()
		}
		definition, known := symbol.Lookup(name)
		if known {
			if definition.Return.IsPointer() && setPointerWithBits(typed, ptrBits) {
				changed = true
			}
			limit := len(typed.Args)
			if len(definition.Params) < limit {
				limit = len(definition.Params)
			}
			for index := 0; index < limit; index++ {
				if !definition.Params[index].Type.IsPointer() {
					continue
				}
				if arg := lookupInferValue(valByID, typed, typed.Args[index]); arg != nil && setPointerWithBits(arg, ptrBits) {
					changed = true
				}
			}
		} else if name != "" && (localPtrs[name] || (sharedReturnsPtr != nil && sharedReturnsPtr(name))) && setPointerWithBits(typed, ptrBits) {
			changed = true
		}
	case *ssa.BinOp:
		if typed == nil {
			return false, false
		}
		if typed.Op == ssa.OpAdd || typed.Op == ssa.OpSub {
			vx := lookupInferValue(valByID, typed, typed.X)
			vy := lookupInferValue(valByID, typed, typed.Y)
			vxPtr := vx != nil && isPointerType(vx.GetType())
			vyPtr := vy != nil && isPointerType(vy.GetType())
			if vxPtr || vyPtr {
				if !isPointerType(typed.GetType()) && canBePointerTypeWithBits(typed.GetType(), ptrBits) {
					promote := (typed.Op == ssa.OpAdd && (vxPtr != vyPtr)) || (typed.Op == ssa.OpSub && vxPtr && !vyPtr)
					if promote && setPointerWithBits(typed, ptrBits) {
						changed = true
					}
				}
				return changed, !changed
			}
		}
	case *ssa.Phi:
		if typed == nil {
			return false, false
		}
		pointer := isPointerType(typed.GetType())
		if !pointer {
			for _, edgeID := range typed.Edge {
				if item := lookupInferValue(valByID, typed, edgeID); item != nil && isPointerType(item.GetType()) {
					pointer = true
					if setPointerWithBits(typed, ptrBits) {
						changed = true
					}
					break
				}
			}
			if !changed {
				return false, false
			}
		}
		_ = pointer
		done = true
		for _, edgeID := range typed.Edge {
			item := lookupInferValue(valByID, typed, edgeID)
			if item == nil {
				continue
			}
			if !isPointerType(item.GetType()) {
				// Some integer inputs must stay integers. Their guards
				// can change when other values gain pointer types.
				done = false
				if promotePhiInput(typed, item, ptrBits) {
					changed = true
				}
			}
		}
		return changed, done
	case *ssa.TypeCast:
		if typed == nil {
			return false, false
		}
		if isPointerType(typed.GetType()) {
			if inner, ok := typed.GetValueById(typed.Value); ok && inner != nil {
				if isPointerType(inner.GetType()) {
					return false, true
				}
				// Some SSA values reject a pointer assignment. Only retire
				// this cast after observing a pointer on both sides.
				return setPointerWithBits(inner, ptrBits), false
			}
		}
	}
	return changed, false
}

func valueHasScalarIntUser(value ssa.Value, ptrBits int) bool {
	if value == nil {
		return false
	}
	id := value.GetId()
	for _, user := range value.GetUsers() {
		if user == nil {
			continue
		}
		switch u := user.(type) {
		case *ssa.BinOp:
			switch u.Op {
			case ssa.OpOr, ssa.OpXor:
				if u.X == id || u.Y == id {
					if u.Op == ssa.OpOr && u.X == u.Y {
						continue
					}
					otherID := u.Y
					if u.Y == id {
						otherID = u.X
					}
					if other, ok := u.GetValueById(otherID); ok {
						if c, ok := ssa.ToConstInst(other); ok && isZeroConstant(c) {
							continue
						}
					}
					return true
				}
			case ssa.OpAnd, ssa.OpAndNot, ssa.OpShl, ssa.OpShr, ssa.OpMul, ssa.OpDiv, ssa.OpMod:
				if u.X == id || u.Y == id {
					return true
				}
			}
		case *ssa.TypeCast:
			if ptrBits == 64 && u.Value == id {
				if t := u.GetType(); t != nil {
					switch t.String() {
					case "i1", "bool", "i8", "u8", "i16", "u16", "i32", "u32":
						return true
					}
				}
			}
		}
	}
	return false
}

// valueByID resolves one operand of an instruction, or nil when it is gone.
func valueByID(instruction ssa.Instruction, id int64) ssa.Value {
	value, ok := instruction.GetValueById(id)
	if !ok {
		return nil
	}
	return value
}

func setPointerByID(instruction ssa.Instruction, id int64) bool {
	value := valueByID(instruction, id)
	if value == nil || isPointerType(value.GetType()) {
		return false
	}
	return setPointer(value)
}

func callName(call *ssa.Call) string {
	if call == nil {
		return ""
	}
	value, ok := call.GetValueById(call.Method)
	if !ok || value == nil {
		return ""
	}
	return value.GetName()
}

func isPointerValueByID(instruction ssa.Instruction, id int64) bool {
	value, ok := instruction.GetValueById(id)
	return ok && value != nil && isPointerType(value.GetType())
}

func setZeroPointerByID(_ ssa.Instruction, _ int64) bool {
	return false
}

func canBePointerType(typ ssa.Type) bool {
	return canBePointerTypeWithBits(typ, 64)
}

func canBePointerTypeWithBits(typ ssa.Type, ptrBits int) bool {
	if typ == nil {
		return true
	}
	switch typ.GetTypeKind() {
	case ssa.BooleanTypeKind:
		return false
	case ssa.NumberTypeKind:
		name := typ.String()
		if strings.HasPrefix(name, "f") || name == "v128" {
			return false
		}
		switch name {
		case "i1", "u1", "i8", "u8", "int8", "uint8", "byte",
			"i16", "u16", "int16", "uint16":
			return false
		case "i32", "u32", "int32", "uint32":
			if ptrBits >= 64 {
				return false
			}
		case "i64", "u64", "int64", "uint64":
			if ptrBits == 32 {
				return false
			}
		}
	}
	return true
}

func narrowIntegerWidth(typ ssa.Type) int {
	if typ != nil {
		switch typ.String() {
		case "i1":
			return 1
		case "i8", "int8", "uint8":
			return 8
		case "i16", "int16", "uint16":
			return 16
		case "i32", "int32", "uint32":
			return 32
		}
	}
	return 0
}

// A truncation computes the low bits. Replacing its target type with the
// parameter or pointer type changes all users, not just the call operand.
func isIntegerTruncation(value ssa.Value) bool {
	cast, ok := value.(*ssa.TypeCast)
	if !ok {
		return false
	}
	width := narrowIntegerWidth(cast.GetType())
	if width == 0 {
		return false
	}
	inner, ok := cast.GetValueById(cast.Value)
	if !ok || inner == nil {
		return true
	}
	// A register read may narrow the value immediately after widening it.
	// This round trip, e.g. i32 -> i64 -> i32, removes no input bits.
	if wide, ok := inner.(*ssa.TypeCast); ok && wide.GetType() != nil {
		switch wide.GetType().String() {
		case "i64", "int64", "uint64", "ptr64":
			inner, ok = wide.GetValueById(wide.Value)
			if !ok || inner == nil {
				return true
			}
		}
	}
	from := narrowIntegerWidth(inner.GetType())
	return from == 0 || from > width
}

// Keep explicit sign extension. For a register merge, also retain the
// zero-extended copy of its low bits: other incoming values can be addresses
// without making this offset an address.
func isRegisterExtension(value ssa.Value) bool {
	cast, ok := value.(*ssa.TypeCast)
	if !ok || cast.GetType() == nil {
		return false
	}
	inner, _ := cast.GetValueById(cast.Value)
	if inner == nil || narrowIntegerWidth(inner.GetType()) == 0 {
		return false
	}
	switch cast.GetType().String() {
	case "int64":
		return true
	case "i64", "uint64":
		if narrow, ok := inner.(*ssa.TypeCast); ok {
			src, _ := narrow.GetValueById(narrow.Value)
			_, merge := src.(*ssa.Phi)
			return merge && isIntegerTruncation(inner)
		}
	}
	return false
}

func preserveIntegerCast(value ssa.Value) bool {
	return isIntegerTruncation(value) || isRegisterExtension(value)
}

func setPhiPointerInput(phi *ssa.Phi, value ssa.Value, ptrBits int) bool {
	if value == nil || isPointerType(value.GetType()) {
		return false
	}
	return promotePhiInput(phi, value, ptrBits)
}

// promotePhiInput applies register-specific guards to a non-pointer input.
func promotePhiInput(phi *ssa.Phi, value ssa.Value, ptrBits int) bool {
	if !strings.HasPrefix(phi.GetName(), "reg:") {
		return setPointerWithBits(value, ptrBits)
	}
	switch v := value.(type) {
	case *ssa.Parameter:
		if typ := narrowRegisterInput(v); typ != nil {
			if v.GetType() != nil && v.GetType().String() == "any" {
				v.SetType(typ)
				return true
			}
			return false
		}
		if v.GetType() == nil || v.GetType().String() != "any" {
			if valueHasScalarIntUser(v, ptrBits) {
				return false
			}
		}
	case *ssa.TypeCast:
		// A zero-extended register can carry a byte or word until a
		// narrow store. Keep the extension and its input integer-typed.
		if registerZeroExtension(v) && narrowRegisterInput(v) != nil {
			return false
		}
		if setPointerWithBits(value, ptrBits) {
			return true
		}
		// Address use wins over the generic extension guard when the cast
		// result itself is a wide integer suitable for a pointer.
		if ptrBits == 64 && !preserveIntegerCast(value) && value.GetType() != nil && canBePointerTypeWithBits(value.GetType(), 64) {
			value.SetType(ssa.NewBasicType(ssa.NumberTypeKind, "ptr64"))
			return true
		}
		return false
	case *ssa.Phi:
		if unusedExtendedMerge(v, phi) || (mergedZeroExtensions(v) && narrowRegisterInput(v) != nil) {
			return false
		}
		return setPointerWithBits(value, ptrBits)
	}
	return setPointerWithBits(value, ptrBits)
}

// LowIR stores assign a memory variable. They do not create SSA users.
func storedRegisterValue(value ssa.Value) bool {
	if value.GetLastVariable() == nil {
		return false
	}
	for name := range value.GetAllVariables() {
		if strings.HasPrefix(name, "mem_") {
			return true
		}
	}
	return false
}

// The low bits of a constant offset depend only on the same low bits of
// its input. A store or any full-width consumer makes that proof invalid.
func lowRegisterMask(input ssa.Value, op *ssa.BinOp) (uint64, bool) {
	if op.X != input.GetId() || isPointerType(op.GetType()) {
		return 0, false
	}
	c, ok := valueByID(op, op.Y).(*ssa.ConstInst)
	if !ok || isPointerType(c.GetType()) {
		return 0, false
	}
	if op.Op == ssa.OpAnd {
		return constAddress(c)
	}
	if (op.Op != ssa.OpAdd && op.Op != ssa.OpSub) || storedRegisterValue(op) {
		return 0, false
	}
	width := 0
	for _, user := range op.GetUsers() {
		cast, ok := user.(*ssa.TypeCast)
		if !ok || narrowIntegerWidth(cast.GetType()) < 8 {
			return 0, false
		}
		width = max(width, narrowIntegerWidth(cast.GetType()))
	}
	return (uint64(1) << width) - 1, width > 0
}

// A later pointer can share a register with an earlier scalar.
// Follow register merges (including loop back edges) to rule out any use
// of the merged value. Only live, direct low-bit reads establish a width.
func narrowRegisterInput(input ssa.Value) ssa.Type {
	var typ ssa.Type
	var mask uint64
	seen := map[int64]bool{}
	queue := []ssa.Value{input}
	for len(queue) > 0 {
		v := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if seen[v.GetId()] {
			continue
		}
		seen[v.GetId()] = true
		if storedRegisterValue(v) {
			return nil
		}
		for _, user := range v.GetUsers() {
			if next, ok := user.(*ssa.Phi); ok && strings.HasPrefix(next.GetName(), "reg:") {
				queue = append(queue, next)
				continue
			}
			if op, ok := user.(*ssa.BinOp); ok && v == input {
				bits, ok := lowRegisterMask(input, op)
				if !ok {
					return nil
				}
				mask |= bits
				continue
			}
			cast, ok := user.(*ssa.TypeCast)
			if !ok || narrowIntegerWidth(cast.GetType()) < 8 {
				return nil
			}
			if !cast.HasUsers() && !storedRegisterValue(cast) {
				continue
			}
			if v != input {
				return nil
			}
			if narrowIntegerWidth(cast.GetType()) > narrowIntegerWidth(typ) {
				typ = cast.GetType()
			}
		}
	}
	// A mask alone cannot determine the input type.
	if mask>>narrowIntegerWidth(typ) != 0 {
		return nil
	}
	return typ
}

func setPointer(value ssa.Value) bool {
	return setPointerWithBits(value, 64)
}

func setPointerSelfWithBits(value ssa.Value, ptrBits int) bool {
	if value == nil {
		return false
	}
	if _, isConst := ssa.ToConstInst(value); isConst {
		return false
	}
	typeAllowed := canBePointerTypeWithBits(value.GetType(), ptrBits)
	if !typeAllowed && ptrBits >= 64 && !preserveIntegerCast(value) {
		if cast, ok := value.(*ssa.TypeCast); ok && cast != nil && narrowIntegerWidth(value.GetType()) == 32 {
			typeAllowed = true
		}
	}
	if isPointerType(value.GetType()) || !typeAllowed || preserveIntegerCast(value) {
		return false
	}
	// Do not overwrite a narrow integer zero/sign extension (e.g. movzx r8d, r8b)
	// with ptr64/ptr32: that erases the truncation/extension semantics of the cast.
	if cast, ok := ssa.ToTypeCast(value); ok && cast != nil {
		if inner, ok := cast.GetValueById(cast.Value); ok && inner != nil && !canBePointerTypeWithBits(inner.GetType(), ptrBits) {
			return false
		}
	}
	ptrName := "ptr64"
	if ptrBits == 32 {
		ptrName = "ptr32"
	}
	value.SetType(ssa.NewBasicType(ssa.NumberTypeKind, ptrName))
	return true
}

func setPointerWithBits(value ssa.Value, ptrBits int) bool {
	if !setPointerSelfWithBits(value, ptrBits) {
		return false
	}
	if phi, ok := ssa.ToPhi(value); ok && phi != nil {
		for _, item := range phi.GetValues() {
			setPhiPointerInput(phi, item, ptrBits)
		}
	}
	return true
}

func isPointerType(typ ssa.Type) bool {
	if typ == nil {
		return false
	}
	name := typ.String()
	switch name {
	case "ptr64":
		return true
	case "i64", "i32", "i16", "i8", "i1", "any", "int64", "uint64":
		return false
	}
	return strings.Contains(name, "ptr") || strings.Contains(name, "*")
}

func isZeroConstant(constant *ssa.ConstInst) bool {
	if constant == nil || constant.Const == nil {
		return false
	}
	switch value := constant.GetRawValue().(type) {
	case int:
		return value == 0
	case int64:
		return value == 0
	case uint64:
		return value == 0
	case uint32:
		return value == 0
	default:
		return false
	}
}

func registerZeroExtension(value ssa.Value) bool {
	cast, ok := value.(*ssa.TypeCast)
	if !ok || cast.GetType() == nil || cast.GetType().String() != "i64" {
		return false
	}
	src := valueByID(cast, cast.Value)
	return src != nil && narrowIntegerWidth(src.GetType()) > 0
}

// A later register merge can reuse a scalar join as one of its inputs.
// Check every incoming edge before treating that join like an extension.
func mergedZeroExtensions(phi *ssa.Phi) bool {
	if !strings.HasPrefix(phi.GetName(), "reg:") || len(phi.Edge) < 2 {
		return false
	}
	for _, id := range phi.Edge {
		if !registerZeroExtension(valueByID(phi, id)) {
			return false
		}
	}
	return true
}

// A dead register merge can combine a scalar exit value with an unrelated
// pointer. Only ignore this edge for an unstored merge with no other users
// and proven zero-extended inputs, including the preceding register join.
func unusedExtendedMerge(input, merge *ssa.Phi) bool {
	if merge.HasUsers() || storedRegisterValue(merge) || storedRegisterValue(input) ||
		input.GetName() != merge.GetName() || len(input.Edge) < 2 ||
		input.GetType() == nil || input.GetType().String() != "i64" {
		return false
	}
	users := input.GetUsers()
	if len(users) != 1 || users[0] != merge {
		return false
	}
	for _, id := range input.Edge {
		v := valueByID(input, id)
		if registerZeroExtension(v) {
			continue
		}
		p, ok := v.(*ssa.Phi)
		if !ok || p.GetName() != input.GetName() || p.GetType() == nil || p.GetType().String() != "i64" || !mergedZeroExtensions(p) {
			return false
		}
	}
	return true
}
