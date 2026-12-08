package ssa

import (
	"github.com/samber/lo"
	"github.com/yaklang/yaklang/common/utils"
	"golang.org/x/exp/slices"
)

func compareVariable(a, b *Variable) int {
	if a == b {
		return 0
	}
	if a == nil {
		return -1
	}
	if b == nil {
		return 1
	}
	if an, bn := a.GetName(), b.GetName(); an != bn {
		if an < bn {
			return -1
		}
		return 1
	}
	if a.GetId() < b.GetId() {
		return -1
	}
	if a.GetId() > b.GetId() {
		return 1
	}
	return 0
}

func sesFromVariables(m map[*Variable]*FunctionSideEffect, vars []*Variable) []*FunctionSideEffect {
	out := make([]*FunctionSideEffect, 0, len(vars))
	for _, v := range vars {
		if se := m[v]; se != nil {
			out = append(out, se)
		}
	}
	return out
}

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
	if b.Function == nil || b.Function.GetName() != string(VirtualFunctionName) {
		defer b.placeholderConstants.Store(nil)
	}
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

// calculate all return instruction in function, get return type
func handlerReturnType(rs []*Return, functionType *FunctionType) Type {
	tmp := make(map[Type]struct{}, len(rs))
	for _, r := range rs {
		typs := r.calcType()

		if _, ok := tmp[typs]; !ok {
			tmp[typs] = struct{}{}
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

	typs := lo.Keys(tmp)
	if len(typs) == 0 {
		return CreateNullType()
	} else if len(typs) == 1 {
		return typs[0]
	} else {
		// TODO: how handler this? multiple return with different type
		// should set Warn!!
		// and ?? Type ??
		return CreateAnyType()
	}
}

// Finish the function, set FunctionType, set EnterBlock/ExitBlock
func (f *Function) Finish() {
	if utils.IsNil(f) {
		return
	}
	defer f.markPersistenceDirty()
	if f.finished {
		return
	}
	defer func() {
		f.finished = true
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
	funType.ParameterMember = lo.FilterMap(f.ParameterMembers, func(i int64, _ int) (*ParameterMember, bool) {
		inst, ok := f.GetValueById(i)
		if !ok {
			return nil, false
		}
		return ToParameterMember(inst)
	})
	result := make(map[*Variable]*Parameter)
	freeVars := make([]*Variable, 0, len(f.FreeValues))
	for n := range f.FreeValues {
		freeVars = append(freeVars, n)
	}
	slices.SortFunc(freeVars, compareVariable)
	for _, n := range freeVars {
		p, ok := f.GetValueById(f.FreeValues[n])
		if !ok {
			continue
		}
		if param, ok := ToParameter(p); ok {
			result[n] = param
		} else {
			log.Warnf("free value %s is not a parameter", n.GetName())
		}
	}
	f.typeMu.Lock()
	funType.SetFreeValue(result)
	f.typeMu.Unlock()
	f.builder.SetReturnSideEffects()
	ses := funType.SideEffects
	tmpSideEffects := make(map[*Variable]*FunctionSideEffect)

	for _, seReturn := range f.SideEffectsReturn {
		keys := make([]*Variable, 0, len(seReturn))
		for v := range seReturn {
			keys = append(keys, v)
		}
		slices.SortFunc(keys, compareVariable)
		for _, v := range keys {
			tmpSideEffects[v] = seReturn[v]
		}
	}

	effectVars := make([]*Variable, 0, len(tmpSideEffects))
	for v := range tmpSideEffects {
		effectVars = append(effectVars, v)
	}
	slices.SortFunc(effectVars, compareVariable)
	for _, variable := range effectVars {
		tse := tmpSideEffects[variable]
		vs := []Value{}
		for _, ses := range f.SideEffectsReturn {
			if value, ok := ses[variable]; ok {
				modifyValue, ok := f.GetValueById(value.Modify)
				if ok {
					vs = append(vs, modifyValue)
				}
			}
		}
		if len(vs) > 1 {
			phi := f.builder.EmitPhi(variable.GetName(), vs)
			if phi != nil {
				tse.Modify = phi.GetId()
			}
		}
	}

	for _, se := range sesFromVariables(tmpSideEffects, effectVars) {
		modifyValue, ok := f.GetValueById(se.Modify)
		if ok && modifyValue.GetBlock() != nil {
			scope := modifyValue.GetBlock().ScopeTable
			if ret := GetFristLocalVariableFromScopeAndParent(scope, se.Name); ret != nil {
				if ret.GetLocal() {
					continue
				}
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
			memberKeys := make([]Value, 0, len(result.GetAllMember()))
			for key := range result.GetAllMember() {
				memberKeys = append(memberKeys, key)
			}
			slices.SortFunc(memberKeys, func(a, b Value) int {
				an, bn := getMemberVerboseName(result, a), getMemberVerboseName(result, b)
				if an != bn {
					if an < bn {
						return -1
					}
					return 1
				}
				return int(a.GetId() - b.GetId())
			})
			for _, key := range memberKeys {
				value := result.GetAllMember()[key]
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
	funType.SetSideEffect(ses)
	f.SetType(funType)
	// The maps key every return-site variable, and those variables keep the body
	// scope alive after the function returns. Collapse them to the scope-free
	// SideEffectReturnSites so backends that run after Finish still see where a
	// captured value has to be written back.
	f.SideEffectsReturn = nil
}
