package ssa

import (
	"github.com/samber/lo"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa/ssautil"
	"golang.org/x/exp/slices"
	"sort"
)

func normalizeReturnedMemberEffect(value Value) (Value, SideEffectKind) {
	if value == nil {
		return nil, NormalSideEffect
	}
	current := value
	for {
		se, ok := ToSideEffect(current)
		if !ok {
			break
		}
		next, ok := se.GetValueById(se.Value)
		if !ok || next == nil {
			break
		}
		current = next
	}
	if _, ok := ToParameter(current); ok {
		return current, PointerSideEffect
	}
	if _, ok := ToParameterMember(current); ok {
		return current, PointerSideEffect
	}
	return value, NormalSideEffect
}

func (r *Return) calcType() Type {
	handleType := func(v Value) Type {
		if v == nil {
			log.Errorf("Return[%s: %s] value is nil", r.String(), r.GetRange())
			return CreateNullType()
		}
		// For lazy-built functions (like TypeScript arrow functions),
		// we need to build them first to ensure their Type is set
		// before we try to get the return type
		if fun, ok := ToFunction(v); ok && fun.Type == nil {
			fun.buildOnLookup()
		}
		t := v.GetType()
		if objTyp, ok := ToObjectType(t); ok {
			t = ParseClassBluePrint(v, objTyp)
		}
		return t
	}

	switch len(r.Results) {
	case 0:
		return CreateNullType()
	case 1:
		value, ok := r.GetValueById(r.Results[0])
		if !ok || value == nil {
			return CreateNullType()
		}
		return handleType(value)
	default:
		newObjTyp := NewObjectType()
		for i, v := range r.Results {
			value, ok := r.GetValueById(v)
			if !ok || value == nil {
				continue
			}
			newObjTyp.AddField(NewConst(i), handleType(value))
		}
		newObjTyp.Finish()
		newObjTyp.Kind = TupleTypeKind
		newObjTyp.Len = len(r.Results)
		return newObjTyp
	}
}

func (b *FunctionBuilder) fixupParameterWithThis() {
	// has this value, in first parameter
	if b.MarkedThisObject == nil {
		return
	}
	if len(b.Params) <= 0 {
		return
	}
	// if this value is not object, and not user, should remove it.
	paraId := b.Params[0]
	para, ok := b.GetValueById(paraId)
	if !ok || para == nil || para.IsObject() || para.HasUsers() {
		return
	}

	// remove from param
	b.Params = utils.RemoveSliceItem(b.Params, paraId)
	// fix other field in function
	b.ParamLength--
	// fix other parameter index
	for i, p := range b.Params {
		p, ok := b.GetValueById(p)
		if !ok || p == nil {
			continue
		}
		param, ok := ToParameter(p)
		if !ok {
			log.Warnf("fixupParameterWithThis: parameter is not a Parameter, but is %s", p.GetName())
			continue
		}
		param.FormalParameterIndex = i
		param.markPersistenceDirty()
	}
	// fixup side effect,
	// if this side-effect is member call, the index just "--"
	for _, se := range b.SideEffects {
		if se.MemberCallKind == ParameterMemberCall {
			se.MemberCallObjectIndex--
		}
	}
}

// Finish current function builder
func (b *FunctionBuilder) Finish() {
	if b.structCopies != nil {
		defer func() { b.structCopies = nil }()
	}
	if b.Function == nil || b.Function.GetName() != string(VirtualFunctionName) {
		defer b.placeholderConstants.Store(nil)
	}
	b.sealLabels()
	b.fixupParameterWithThis()

	for _, fun := range b.MarkedFunctions {
		for variable, fv := range fun.FreeValues {
			fv, ok := b.GetValueById(fv)
			if !ok || fv == nil {
				continue
			}
			name := variable.GetName()
			param, ok := ToParameter(fv)
			if ok {
				if param.GetDefault() != nil {
					continue
				}
			} else {
				log.Warnf("free value %s is not a parameter", name)
				continue
			}

			if b.PeekValue(name) == nil {
				fv.NewError(Error, SSATAG, ValueUndefined(name))
			}
		}
	}

	// set program offsetMap
	// skip const
	// skip no variable value
	// skip return
	for _, blockRaw := range b.Blocks {
		block, ok := b.GetInstructionById(blockRaw)
		if !ok {
			log.Warnf("function %s has a non-block instruction: %v", b.Function.GetName(), blockRaw)
			continue
		}

		basicBlock, ok := ToBasicBlock(block)
		if !ok {
			log.Warnf("function %s has a non-block instruction: %s", b.Function.GetName(), block.GetName())
			continue
		}

		for _, inst := range basicBlock.Insts {
			value, ok := b.GetValueById(inst)
			if !ok {
				continue
			}
			if _, ok := ToConstInst(value); ok {
				continue
			}
			if value.GetOpcode() == SSAOpcodeReturn {
				continue
			}

			if len(value.GetAllVariables()) == 0 {
				b.GetProgram().SetOffsetValue(value, value.GetRange())
			}
		}
	}

	// function finish
	b.Function.Finish()
}

// Equal primitive types can be backed by distinct allocations in memory
// and by one interned row after a spill. Never infer a union from that
// difference. Named objects and functions keep declaration identity.
func sameReturnType(a, b Type) bool {
	if a == b {
		return true
	}
	x, xok := a.(*BasicType)
	y, yok := b.(*BasicType)
	return xok && yok && x != nil && y != nil && x.description != nil && y.description != nil &&
		x.Kind == y.Kind && x.floatCast == y.floatCast && x.GetName() == y.GetName() &&
		slices.Equal(x.GetFullTypeNames(), y.GetFullTypeNames())
}

// calculate all return instruction in function, get return type
func handlerReturnType(rs []*Return, functionType *FunctionType) Type {
	var inferred Type
	for i, r := range rs {
		typ := r.calcType()
		if i == 0 {
			inferred = typ
		} else if !sameReturnType(inferred, typ) {
			inferred = CreateAnyType()
		}
		var opcode = []Opcode{SSAOpcodeParameter, SSAOpcodeFreeValue, SSAOpcodeParameterMember, SSAOpcodeSideEffect}
		for _, result := range r.Results {
			if result <= 0 {
				continue
			}
			result, ok := r.GetValueById(result)
			if !ok {
				continue
			}
			if !slices.Contains(opcode, result.GetOpcode()) {
				if utils.IsNil(result.GetType()) {
					log.Errorf("[BUG]: result type is null,check it: %v  name: %s", result.GetOpcode(), result.GetVerboseName())
					continue
				}
				if result.GetType().GetTypeKind() == ClassBluePrintTypeKind {
					for _, pair := range GetLastWinsMemberPairs(result) {
						key := pair.Key
						value := pair.Member
						variable := value.GetLastVariable()
						if variable == nil {
							continue
						}
						modify, kind := normalizeReturnedMemberEffect(value)
						if modify == nil {
							continue
						}
						functionType.SideEffects = append(functionType.SideEffects, &FunctionSideEffect{
							Name:        variable.GetName(),
							VerboseName: getMemberVerboseName(result, key),
							Variable:    variable,
							Modify:      modify.GetId(),
							Kind:        kind,
							parameterMemberInner: &parameterMemberInner{
								MemberCallKind: CallMemberCall,
								MemberCallKey:  key.GetId(),
							},
						})
					}
				}
			}
		}
	}

	if inferred == nil {
		return CreateNullType()
	}
	return inferred
}

// Finish the function, set FunctionType, set EnterBlock/ExitBlock
func (f *Function) Finish() {
	if utils.IsNil(f) {
		return
	}
	defer f.markPersistenceDirty()
	if f.IsFinished() {
		return
	}
	defer func() {
		if len(f.FreeValues) != 0 && f.builder != nil && f.builder.parentBuilder != nil {
			if outer := f.builder.parentBuilder.Function; outer != nil && outer != f && !outer.IsFinished() {
				f.captureOwner = outer
			}
		}
		f.finished.Store(true)
		if program := f.GetProgram(); program != nil && program.Cache != nil {
			program.Cache.CoolDownFunctionInstructions(f)
		}
	}()
	if len(f.Blocks) > 0 {
		f.EnterBlock = f.Blocks[0]
		f.ExitBlock = f.Blocks[len(f.Blocks)-1]
	}

	if f.DeferBlock != 0 {
		block, ok := f.GetInstructionById(f.DeferBlock)
		if ok && block != nil {
			if basicBlock, ok := ToBasicBlock(block); ok {
				addToBlocks(basicBlock)
			}
		}
	}

	f.typeMu.Lock()
	if f.Type == nil {
		f.Type = NewFunctionType("", nil, nil, false)
	}
	funType := f.Type
	f.typeMu.Unlock()

	funType.Parameter = lo.Map(f.Params, func(id int64, _ int) Type {
		p, ok := f.GetValueById(id)
		if !ok {
			return CreateAnyType()
		}
		t := p.GetType()
		return t
	})
	// 优先使用显式设置的返回类型（如 TypeScript 的类型注解）
	// 否则从 return 语句中推导。推导不能持有 typeMu：它会读取别的
	// 函数的类型。算完再在锁里发布，调用方才能原子地看到 ReturnType。
	var computedReturn Type
	if f.currentReturnType != nil {
		computedReturn = f.currentReturnType
	} else {
		computedReturn = handlerReturnType(lo.FilterMap(f.Return, func(i int64, _ int) (*Return, bool) {
			inst, ok := f.GetValueById(i)
			if !ok {
				return nil, false
			}
			return ToReturn(inst)
		}), funType)
	}
	f.typeMu.Lock()
	funType.ReturnType = computedReturn
	f.typeMu.Unlock()
	funType.IsVariadic = f.hasEllipsis
	funType.This = f
	funType.ParameterLen = f.ParamLength
	funType.ParameterValue = lo.FilterMap(f.Params, func(i int64, _ int) (*Parameter, bool) {
		inst, ok := f.GetValueById(i)
		if !ok {
			return nil, false
		}
		return ToParameter(inst)
	})
	f.typeMu.RLock()
	ids := f.ParameterMembers
	f.typeMu.RUnlock()
	members := lo.FilterMap(ids, func(i int64, _ int) (*ParameterMember, bool) {
		inst, ok := f.GetValueById(i)
		if !ok {
			return nil, false
		}
		return ToParameterMember(inst)
	})
	f.typeMu.Lock()
	if len(ids) == len(f.ParameterMembers) {
		funType.ParameterMember = members
	}
	f.typeMu.Unlock()
	result := make(map[*Variable]*Parameter)
	for n, p := range f.FreeValues {
		p, ok := f.GetValueById(p)
		if !ok {
			continue
		}
		if param, ok := ToParameter(p); ok {
			result[n] = param
		} else {
			log.Warnf("free value %s is not a parameter", n)
		}
	}
	f.typeMu.Lock()
	funType.SetFreeValue(result)
	f.typeMu.Unlock()
	// Record an implicit fallthrough exit only when the current block can
	// actually fall through normally (or when no explicit return exits were
	// recorded at all). A finished block after an explicit return must not
	// fabricate an extra empty exit that would mark must-writes as may-writes.
	hasImplicitFallthrough := f.builder.CurrentBlock != nil && !f.builder.CurrentBlock.finish
	if hasImplicitFallthrough || len(f.sideEffectReturnExits) == 0 {
		f.builder.SetReturnSideEffects()
	}
	ses := funType.SideEffects
	tmpSideEffects := make(map[sideEffectLocKey]*FunctionSideEffect)

	for _, exitEffects := range f.sideEffectReturnExits {
		for loc, se := range exitEffects {
			if prev, exists := tmpSideEffects[loc]; exists && prev != nil && prev.storeOrder > 0 && (se.storeOrder == 0 || prev.storeOrder < se.storeOrder) {
				seCopy := *se
				seCopy.storeOrder = prev.storeOrder
				tmpSideEffects[loc] = &seCopy
			} else {
				tmpSideEffects[loc] = se
			}
		}
	}

	// Materializing a merged effect allocates a phi. Both the merges and
	// their call-site application must retain the same deterministic source order.
	effects := lo.Keys(tmpSideEffects)
	sort.Slice(effects, func(i, j int) bool {
		a, b := effects[i], effects[j]
		x, y := tmpSideEffects[a], tmpSideEffects[b]
		if x.storeOrder != y.storeOrder {
			return x.storeOrder < y.storeOrder
		}
		if x.Modify != y.Modify {
			return x.Modify < y.Modify
		}
		if x.Name != y.Name {
			return x.Name < y.Name
		}
		if x.VerboseName != y.VerboseName {
			return x.VerboseName < y.VerboseName
		}
		// Effects restored from a function type may have no lexical slot.
		if a.varPtr == nil || b.varPtr == nil {
			return a.varPtr == nil && b.varPtr != nil
		}
		return a.varPtr.GetGlobalIndex() < b.varPtr.GetGlobalIndex()
	})
	totalExits := len(f.sideEffectReturnExits)
	for _, loc := range effects {
		tse := tmpSideEffects[loc]
		vs := []Value{}
		wroteCount := 0
		anyMayWrite := tse.MayWrite
		for _, exitEffects := range f.sideEffectReturnExits {
			if value, ok := exitEffects[loc]; ok {
				wroteCount++
				if value.MayWrite {
					anyMayWrite = true
				}
				modifyValue, ok := f.GetValueById(value.Modify)
				if ok {
					dup := false
					for _, prev := range vs {
						if SameValue(prev, modifyValue) {
							dup = true
							break
						}
					}
					if !dup {
						vs = append(vs, modifyValue)
					}
				}
			}
		}
		// If any reachable normal exit did not write this location (for
		// example, an early return before the assignment), mark the summary
		// as a may-write so callers preserve the pre-call value alongside it.
		if wroteCount < totalExits || anyMayWrite {
			tse.MayWrite = true
		}
		if len(vs) > 1 {
			name := tse.Name
			if loc.varPtr != nil && (tse.parameterMemberInner == nil || tse.MemberCallKind == NoMemberCall) {
				name = loc.varPtr.GetName()
			}
			phi := f.builder.EmitPhi(name, vs)
			if phi != nil {
				tse.Modify = phi.GetId()
				tse.lexicalScopes = nil
			}
		}
	}

	for _, loc := range effects {
		se := tmpSideEffects[loc]
		modifyValue, ok := f.GetValueById(se.Modify)
		if ok && modifyValue.GetBlock() != nil {
			scope := modifyValue.GetBlock().ScopeTable
			// A store through a reference formal modifies caller storage
			// even when the formal itself is a lexical local.
			throughParameter := se.isPointee()
			if !throughParameter && GetFristLocalVariableFromScopeAndParent(scope, se.Name) != nil {
				continue
			}
			if se.parameterMemberInner != nil && se.MemberCallKind == NoMemberCall && len(se.lexicalScopes) == 0 {
				se.lexicalScopes = ssautil.ScopeNames[Value](scope)
			}
		}
		ses = append(ses, se)
	}

	seenReturnMembers := make(map[string]struct{})
	for _, se := range ses {
		if se == nil {
			continue
		}
		seenReturnMembers[se.VerboseName] = struct{}{}
	}
	for _, retID := range f.Return {
		retInst, ok := f.GetValueById(retID)
		if !ok || retInst == nil {
			continue
		}
		retVal, ok := ToReturn(retInst)
		if !ok || retVal == nil {
			continue
		}
		for _, resultID := range retVal.Results {
			result, ok := f.GetValueById(resultID)
			if !ok || result == nil || utils.IsNil(result.GetType()) {
				continue
			}
			if result.GetType().GetTypeKind() != ClassBluePrintTypeKind {
				continue
			}
			for _, pair := range GetLastWinsMemberPairs(result) {
				key, value := pair.Key, pair.Member
				if value == nil {
					continue
				}
				verbose := getMemberVerboseName(result, key)
				if _, exists := seenReturnMembers[verbose]; exists {
					continue
				}
				variable := value.GetLastVariable()
				if variable == nil {
					continue
				}
				modify, kind := normalizeReturnedMemberEffect(value)
				if modify == nil {
					continue
				}
				// 自反成员别名（成员当前值又解析回该成员本身，如 this.State =>
				// this.State）不携带任何调用方可用的写入信息，却会在调用点被当成
				// “构造过程写了这个成员”，覆盖构造函数里真实的嵌套成员写入
				// （C# nested receiver 回归），因此不再为它补记录。
				// 注意：形参别名（this.A = a 且 a 来自调用方）必须保留。
				if paramMember, ok := ToParameterMember(modify); ok {
					if name := paramMember.GetVerboseName(); name != "" && name == verbose {
						continue
					}
				}
				ses = append(ses, &FunctionSideEffect{
					Name:        variable.GetName(),
					VerboseName: verbose,
					Variable:    variable,
					Modify:      modify.GetId(),
					Kind:        kind,
					parameterMemberInner: &parameterMemberInner{
						MemberCallKind: CallMemberCall,
						MemberCallKey:  key.GetId(),
					},
				})
				seenReturnMembers[verbose] = struct{}{}
			}
		}
	}
	if len(ses) > 1 && f.builder.isBindLanguage() {
		ses = distinctMemberEffects(ses)
	}
	funType.SetSideEffect(ses)
	f.SetType(funType)
	// The maps key every return-site variable, and those variables keep the body
	// scope alive after the function returns. Collapse them to the scope-free
	// SideEffectReturnSites so backends that run after Finish still see where a
	// captured value has to be written back.
	f.SideEffectsReturn = nil
	f.sideEffectReturnExits = nil
	f.allCandidateSideEffects = nil
}

// Two branch-local versions of a parameter member can resolve to the same
// merged definition at return. The caller binds that write by parameter
// position, member key and definition, independently of the local variable.
// Keep lexical captures, pointer writes and distinct keys separate.
func distinctMemberEffects(effects []*FunctionSideEffect) []*FunctionSideEffect {
	same := func(a, b *FunctionSideEffect) bool {
		if a == nil || b == nil || a.parameterMemberInner == nil || b.parameterMemberInner == nil ||
			a.Kind != NormalSideEffect || b.Kind != a.Kind || a.Modify <= 0 || a.Modify != b.Modify ||
			a.Name != b.Name || a.VerboseName != b.VerboseName || a.forceCreate != b.forceCreate {
			return false
		}
		if a.MemberCallKind != ParameterMemberCall && a.MemberCallKind != MoreParameterMember {
			return false
		}
		return a.MemberCallKey > 0 && *a.parameterMemberInner == *b.parameterMemberInner
	}
	var out []*FunctionSideEffect
	for i := 1; i < len(effects); i++ {
		if same(effects[i-1], effects[i]) {
			if out == nil {
				out = append(make([]*FunctionSideEffect, 0, len(effects)-1), effects[:i]...)
			}
		} else if out != nil {
			out = append(out, effects[i])
		}
	}
	if out != nil {
		return out
	}
	return effects
}
