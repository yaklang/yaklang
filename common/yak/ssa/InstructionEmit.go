package ssa

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/samber/lo"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa/memory"
	"github.com/yaklang/yaklang/common/yak/ssa/ssautil"
	"golang.org/x/exp/slices"
)

func fixupUseChain(node Instruction) {
	if u, ok := ToUser(node); ok {
		for _, v := range u.GetValues() {
			if v == nil {
				log.Warnf("BUG: value[%s: %s] def is nil", u, u.GetRange())
				continue
			}
			v.AddUser(u)
		}
	}
}

func DeleteInst(i Instruction) {
	_, ok := i.(*anInstruction)
	if ok {
		if inst, ok := i.GetInstructionById(i.GetId()); ok && inst != nil {
			i = inst
		}
	}

	b := i.GetBlock()
	if b == nil {
		log.Debugf("void block!! %s:%s", i, i.GetRange())
		return
	}
	defer b.markPersistenceDirty()
	if phi, ok := ToPhi(i); ok {
		b.Phis = lo.Filter(b.Phis, func(item int64, index int) bool {
			return item != phi.GetId()
		})
	} else {
		// b.Insts = utils.RemoveSliceItem(b.Insts, Instruction(i))
		b.Insts = lo.Filter(b.Insts, func(id int64, index int) bool {
			return id != i.GetId()
		})
	}
	if user, ok := ToUser(i); ok {
		for _, value := range user.GetValues() {
			if value != nil && !utils.IsNil(value) {
				value.RemoveUser(user)
			}
		}
	}
	i.GetProgram().DeleteInstruction(i)
}

// func EmitInst(i Instruction) {
// 	block := i.GetBlock()
// 	if block == nil {
// 		// println("void block!! %s")
// 		return
// 	}
// 	if index := slices.Index(block.Insts, i); index != -1 {
// 		return
// 	}
// 	if len(block.Insts) == 0 {
// 		b := block.Parent.builder
// 		current := b.CurrentBlock
// 		b.CurrentBlock = block
// 		b.emit(i)
// 		b.CurrentBlock = current
// 	} else {
// 		EmitBefore(block.LastInst(), i)
// 	}
// }

// func EmitBefore(before, inst Instruction) {
// 	block := before.GetBlock()
// 	insts := block.Insts
// 	if index := slices.Index(insts, before); index > -1 {
// 		// Extend the slice
// 		insts = append(insts, nil)
// 		// Move elements to create a new space
// 		copy(insts[index+1:], insts[index:])
// 		// Insert new element
// 		insts[index] = inst
// 		block.Insts = insts
// 		block.Parent.SetReg(inst)
// 	}
// }

//	func EmitAfter(after, inst Instruction) {
//		block := after.GetBlock()
//		insts := block.Insts
//		if index := slices.Index(insts, after); index > -1 {
//			// Extend the slice
//			insts = append(insts, nil)
//			// Move elements to create a new space
//			copy(insts[index+2:], insts[index+1:])
//			// Insert new element
//			insts[index+1] = inst
//			block.Insts = insts
//			block.Parent.SetReg(inst)
//		}
//	}

func (f *FunctionBuilder) SetCurrent(i Instruction, noChangeRanges ...bool) func() {
	if i.IsExtern() {
		return func() {}
	}
	noChangeRange := false
	if len(noChangeRanges) > 0 {
		noChangeRange = noChangeRanges[0]
	}

	currentBlock := f.CurrentBlock
	Range := f.CurrentRange
	fun := f.Function
	if i == nil || i.GetFunc() == nil {
		log.Errorf("BUG: instruction[%s] func is nil", i)
		return func() {}
	}
	builder := i.GetFunc().builder
	parentScope := f.parentScope

	f.CurrentBlock = i.GetBlock()
	f.Function = i.GetFunc()
	if builder != nil { // check nil skip replace scope
		f.parentScope = builder.parentScope
	}
	if !noChangeRange {
		f.CurrentRange = i.GetRange()
	}

	return func() {
		f.CurrentBlock = currentBlock
		f.Function = fun
		f.parentScope = parentScope
		if !noChangeRange {
			f.CurrentRange = Range
		}
	}
}

func (b *BasicBlock) EmitInst(i Instruction) {
	if index := slices.Index(b.Insts, i.GetId()); index == -1 {
		b.GetFunc().builder.EmitToBlock(i, b)
	}
}

func (f *FunctionBuilder) EmitToBlock(i Instruction, block *BasicBlock) {
	if len(block.Insts) == 0 {
		f.emit(i)
	} else {
		f.EmitInstructionBefore(i, block.LastInst())
	}
}

func (b *FunctionBuilder) EmitFirst(i Instruction, blocks ...*BasicBlock) {
	block := b.CurrentBlock
	if len(blocks) > 0 {
		block = blocks[0]
	}
	if len(block.Insts) == 0 {
		b.emit(i)
	} else {
		if inst, ok := b.GetInstructionById(block.Insts[0]); ok && inst != nil {
			b.EmitInstructionBefore(i, inst)
		}
	}
}

func (f *FunctionBuilder) EmitInstructionBefore(i, before Instruction) {
	f.emitAroundInstruction(i, before, func(i Instruction) {
		insts := f.CurrentBlock.Insts
		if index := slices.Index(insts, before.GetId()); index > -1 {
			// Extend the slice
			insts = append(insts, 0)
			// Move elements to create a new space
			copy(insts[index+1:], insts[index:])
			// Insert new element
			insts[index] = i.GetId()
			f.CurrentBlock.Insts = insts
		}
	})
}

func (f *FunctionBuilder) EmitInstructionAfter(i, after Instruction) {
	f.emitAroundInstruction(i, after, func(i Instruction) {
		insts := f.CurrentBlock.Insts
		if index := slices.Index(insts, after.GetId()); index > -1 {
			// Extend the slice
			insts = append(insts, 0)
			// Move elements to create a new space
			copy(insts[index+2:], insts[index+1:])
			// Insert new element
			insts[index+1] = i.GetId()
			// block.Insts = insts
			f.CurrentBlock.Insts = insts
		}
	})
}

func (f *FunctionBuilder) emitAroundInstruction(i, other Instruction, insert func(Instruction)) {
	recoverBuilder := f.SetCurrent(other, true)
	defer recoverBuilder()
	defer f.CurrentBlock.markPersistenceDirty()

	f.emitEx(i, insert)
}

func (f *FunctionBuilder) emit(i Instruction) {
	if utils.IsNil(i) {
		log.Errorf("this block [%s] is finish, instruction[%s] can't insert!", f.CurrentBlock, i)
		return
	}
	f.emitEx(i, f.EmitOnly)
}

func (f *FunctionBuilder) SetInstructionPosition(i Instruction) {
	f.emitEx(i, func(i Instruction) {})
}

func (f *FunctionBuilder) EmitOnly(i Instruction) {
	defer f.CurrentBlock.markPersistenceDirty()
	f.CurrentBlock.Insts = append(f.CurrentBlock.Insts, i.GetId())
}

func (f *FunctionBuilder) emitEx(i Instruction, insert func(Instruction)) {
	defer f.CurrentBlock.markPersistenceDirty()
	defer f.Function.markPersistenceDirty()
	// i.SetScope(f.CurrentScope)
	if i.GetRange() == nil {
		i.SetRange(f.CurrentRange)
	}
	i.SetBlock(f.CurrentBlock)
	i.SetFunc(f.Function)
	f.GetProgram().SetVirtualRegister(i)
	insert(i)
	fixupUseChain(i) // this function should after set Program
	f.maybeFlushEmitted()
}

// maybeFlushEmitted writes the saver queues of a large function before they
// hold every offset row. Batch 105 of the yaklang self-scan reached 23GiB
// in use while one batch was still building; 4GiB of that was offset rows
// and their dedup keys waiting for the batch barrier.
func (f *FunctionBuilder) maybeFlushEmitted() {
	const emitFlushEvery = 8192
	if f == nil || f.flushingEmits {
		return
	}
	f.emitSinceFlush++
	if f.emitSinceFlush < emitFlushEvery {
		return
	}
	f.emitSinceFlush = 0
	f.flushingEmits = true
	defer func() { f.flushingEmits = false }()
	prog := f.GetProgram()
	if prog == nil || prog.Cache == nil || !prog.Cache.HaveDatabaseBackend() {
		return
	}
	prog.Cache.FlushInstructionSaver()
	if prog.Cache.indexes != nil && prog.Cache.indexes.offsetSaver != nil {
		_ = prog.Cache.indexes.offsetSaver.Flush()
	}
	prog.ReleaseSettledIndexes()
	releasePersistedOffsetValues(prog)
}

// EmitUndefined emit undefined value
// the current block is finished.
// NOTE: the object/membercall will create vars in finished blocks
func (f *FunctionBuilder) EmitUndefined(name string) *Undefined {
	u := NewUndefined(name)
	f.EmitFirst(u)
	return u
}

// EmitFieldAddr describes a field or element using its evaluated base and
// key. A nonconstant index remains a runtime operand and an unknown projection.
func (f *FunctionBuilder) EmitFieldAddr(base, key Value, typ Type) Value {
	addr := f.EmitBinOp(OpFieldAddr, base, key)
	if addr == nil {
		return nil
	}
	if typ != nil {
		addr.SetType(typ)
	}
	prog := f.GetProgram()
	field := fieldForValue(prog, base, key)
	_, known := ToConstInst(key)
	if !known {
		field.Name = ""
	}
	prog.Alias().Member(addr.GetId(), base.GetId(), field.Name, field.Offset, field.Size, known)
	return addr
}

// EmitLoad emits one ordered read. A reaching definition, when known, is
// a def-use edge, not an instruction to execute instead of the read.
func (f *FunctionBuilder) EmitLoad(address, reaching Value) *UnOp {
	if f.CurrentBlock.finish || utils.IsNil(address) {
		return nil
	}
	u := NewUnOp(OpLoad, address)
	if !utils.IsNil(reaching) {
		u.Reaching = reaching.GetId()
		u.SetType(reaching.GetType())
	}
	f.emit(u)
	recordMemoryAccess(f.GetProgram(), memory.AccessLoad, u.GetId(), address)
	if u.Reaching > 0 {
		f.GetProgram().Alias().Assign(u.GetId(), u.Reaching)
	}
	return u
}

// EmitStore records the write at the instruction site, not at the RHS.
func (f *FunctionBuilder) EmitStore(address, value Value) Value {
	site := f.EmitBinOp(OpStore, address, value)
	if site != nil {
		recordMemoryAccess(f.GetProgram(), memory.AccessStore, site.GetId(), address)
	}
	return site
}

func (f *FunctionBuilder) EmitUnOp(op UnaryOpcode, v Value) Value {
	if f.CurrentBlock.finish {
		return nil
	}
	u := NewUnOp(op, v)
	f.emit(u)
	if _, known := ReachingConstant(v); !known {
		return u
	}
	if c, ok := ToConstInst(HandlerUnOp(u)); ok {
		f.emit(c)
		return c
	}
	return u
}

func (f *FunctionBuilder) EmitBinOp(op BinaryOpcode, x, y Value) Value {
	return f.emitBinOp(op, x, y, nil)
}

// EmitBinOpWithConstantFold applies the frontend's arithmetic semantics to
// constant operands. A nil fold result leaves the operation in the IR.
func (f *FunctionBuilder) EmitBinOpWithConstantFold(op BinaryOpcode, x, y Value, fold func(*ConstInst, *ConstInst, BinaryOpcode) *ConstInst) Value {
	return f.emitBinOp(op, x, y, fold)
}

func (f *FunctionBuilder) emitBinOp(op BinaryOpcode, x, y Value, fold func(*ConstInst, *ConstInst, BinaryOpcode) *ConstInst) Value {
	if f.CurrentBlock.finish {
		return nil
	}
	if x == nil || y == nil {
		return nil
	}
	binOp := NewBinOp(op, x, y)
	f.emit(binOp)
	// A closure can store into this variable from inside a later call that
	// has no side-effect edge (an HTTP handler run by poc.Download). The
	// reaching value is still the const, but the compare is not.
	if valueCapturedByClosure(x) || valueCapturedByClosure(y) {
		return binOp
	}
	if fold != nil {
		left, leftKnown := ReachingConstant(x)
		right, rightKnown := ReachingConstant(y)
		if leftKnown && rightKnown {
			if c := fold(left, right, op); c != nil {
				c.Origin = binOp.GetId()
				f.emit(c)
				return c
			}
		}
		return binOp
	}
	if c, ok := ToConstInst(HandlerBinOp(binOp)); ok {
		f.emit(c)
		return c
	}
	return binOp
}

// markCapturedByClosure records that v is the current value of a variable a
// nested function captures. Const folding checks this bit instead of walking
// child functions.
func markCapturedByClosure(v Value) {
	if utils.IsNil(v) {
		return
	}
	av := v.getAnValue()
	if av == nil {
		return
	}
	av.capturedByClosure = true
}

// noteCapturedByClosure marks v and remembers name on the function that owns
// v. Later assignments of name in that function are marked too.
func noteCapturedByClosure(v Value, name string) {
	markCapturedByClosure(v)
	if name == "" || utils.IsNil(v) {
		return
	}
	fn := v.GetFunc()
	if fn == nil || fn.builder == nil || fn.builder.capturedNames == nil {
		return
	}
	fn.builder.capturedNames.Set(name, struct{}{})
}

func valueCapturedByClosure(v Value) bool {
	if utils.IsNil(v) {
		return false
	}
	av := v.getAnValue()
	return av != nil && av.capturedByClosure
}

func (f *FunctionBuilder) EmitIf() *If {
	if f.CurrentBlock.finish {
		return nil
	}
	ifSSA := NewIf()
	f.emit(ifSSA)
	f.CurrentBlock.finish = true
	return ifSSA
}

func (f *FunctionBuilder) EmitJump(to *BasicBlock) *Jump {
	if f.CurrentBlock.finish {
		return nil
	}
	j := NewJump(to)
	f.emit(j)
	f.CurrentBlock.AddSucc(to)
	f.CurrentBlock.finish = true
	return j
}

func (f *FunctionBuilder) EmitLoop(body, exit *BasicBlock, cond Value) *Loop {
	if f.CurrentBlock.finish {
		return nil
	}
	l := NewLoop(cond)
	f.emit(l)
	f.CurrentBlock.SetConditionInstID(l.GetId())
	f.CurrentBlock.SetConditionFromValue(cond, "loop")
	l.Body = body.GetId()
	l.Exit = exit.GetId()
	f.CurrentBlock.AddSucc(body)
	f.CurrentBlock.AddSucc(exit)
	f.CurrentBlock.finish = true
	return l
}

func (f *FunctionBuilder) EmitSwitch(cond Value, defaultb *BasicBlock, label []SwitchLabel) *Switch {
	if f.CurrentBlock.finish {
		return nil
	}
	sw := NewSwitch(cond, defaultb, label)
	f.emit(sw)
	f.CurrentBlock.SetConditionInstID(sw.GetId())
	f.CurrentBlock.SetConditionFromValue(cond, "switch")
	f.CurrentBlock.finish = true
	return sw
}

func (f *FunctionBuilder) EmitSideEffect(name string, call *Call, value Value) *SideEffect {
	if f.CurrentBlock.finish {
		return nil
	}
	s := NewSideEffect(name, call, value)
	f.emit(s)
	s.SetType(value.GetType())
	value.AddOccultation(s)
	return s
}

func (f *FunctionBuilder) EmitReturn(vs []Value) *Return {
	if f.CurrentBlock.finish {
		return nil
	}
	for _, value := range vs {
		markValueEscape(f.GetProgram(), value, memory.EscapeArg)
	}
	r := NewReturn(vs)
	f.emit(r)
	f.CurrentBlock.finish = true
	f.IsReturn = true
	f.Return = append(f.Return, r.GetId())

	f.builder.SetReturnSideEffects()

	return r
}

func (f *FunctionBuilder) EmitAssert(cond, msgValue Value, msg string) *Assert {
	if f.CurrentBlock.finish {
		return nil
	}
	a := NewAssert(cond, msgValue, msg)
	f.emit(a)
	return a
}

func (f *FunctionBuilder) emitMake(parentI Value, typ Type, low, high, max, Len, Cap Value) *Make {
	if f.CurrentBlock.finish {
		log.Errorf("BUG: current block is finish, can't emit make: function=%s range=%v", f.GetName(), f.CurrentRange)
		// return nil
	}
	i := NewMake(parentI, typ, low, high, max, Len, Cap)
	f.emit(i)
	saveTypeWithValue(i, typ)
	if prog := f.GetProgram(); prog != nil {
		typeName := ""
		if typ != nil {
			typeName = typ.String()
		}
		prog.Memory().NewObject(i.GetId(), memory.ObjectAggregate, 0, typeName)
		syncObjectLayout(prog, i)
		if parentI != nil && parentI.GetId() > 0 {
			prog.Alias().Member(i.GetId(), parentI.GetId(), "", 0, 0, false)
		}
	}
	return i
}

func (f *FunctionBuilder) EmitMakeBuildWithType(typ Type, Len, Cap Value) *Make {
	i := f.emitMake(nil, typ, nil, nil, nil, Len, Cap)
	return i
}

func (f *FunctionBuilder) EmitMakeWithoutType(Len, Cap Value) *Make {
	return f.emitMake(nil, CreateAnyType(), nil, nil, nil, Len, Cap)
}

func (f *FunctionBuilder) EmitEmptyContainer() *Make {
	return f.EmitMakeWithoutType(nil, nil)
}

func (f *FunctionBuilder) EmitMakeSlice(i Value, low, high, max Value) *Make {
	return f.emitMake(i, i.GetType(), low, high, max, nil, nil)
}

func (f *FunctionBuilder) EmitValueOnlyDeclare(name string) *Undefined {
	un := f.EmitUndefined(name)
	un.Kind = UndefinedValueValid
	return un
}

func (f *FunctionBuilder) EmitConstInstNil() *ConstInst {
	return f.EmitConstInst(nil)
}

func (f *FunctionBuilder) EmitConstPointer(o *Variable) Value {
	value := o.GetValue()
	if value == nil {
		value = f.ReadValue(o.GetName())
	}
	verboseName := value.GetVerboseName()
	defer value.SetVerboseName(verboseName)

	keys := []Value{f.EmitConstInstPlaceholder("@pointer"), f.EmitConstInstPlaceholder("@value")}
	values := []Value{f.EmitConstInstPlaceholder(fmt.Sprintf("%s#%d", o.GetName(), o.GetGlobalIndex())), value}

	obj := f.InterfaceAddFieldBuild(2, func(i int) Value {
		return keys[i]
	}, func(i int) Value {
		return values[i]
	})
	if !utils.IsNil(obj) {
		p := f.CreateMemberCallVariable(obj, f.EmitConstInstPlaceholder("@pointer"))
		p.SetKind(ssautil.PointerVariable)

		t := NewPointerType()
		t.SetName("Pointer")
		obj.SetType(t)
	}
	return obj
}

func (f *FunctionBuilder) GetAndCreateOriginPointer(obj Value) *Variable {
	o := f.CreateMemberCallVariable(obj, f.EmitConstInstPlaceholder("@pointer"))
	if o.GetValue() == nil {
		p := f.ReadMemberCallValue(obj, f.EmitConstInstPlaceholder("@pointer"))
		f.AssignVariable(o, p)
	}

	o.SetKind(ssautil.PointerVariable)

	return o
}

func (f *FunctionBuilder) GetOriginPointerName(obj Value) string {
	p := f.ReadMemberCallValue(obj, f.EmitConstInstPlaceholder("@pointer"))

	n := strings.TrimPrefix(p.String(), "&")
	originName, _ := SplitName(n)
	return originName
}

func (f *FunctionBuilder) GetOriginValue(obj Value) Value {
	p := f.ReadMemberCallValue(obj, f.EmitConstInstPlaceholder("@pointer"))

	n := strings.TrimPrefix(p.String(), "&")
	originName, originGlobalId := SplitName(n)

	scope := f.CurrentBlock.ScopeTable
	if variable := GetFristLocalVariableFromScope(scope, originName); variable != nil {
		if variable.GetGlobalIndex() != originGlobalId {
			objectValue := f.ReadMemberCallValue(obj, f.EmitConstInstPlaceholder("@value"))
			return objectValue
		}
	}

	if variable := GetFristVariableFromScopeAndParent(scope, originName); variable != nil {
		if variable.GetCaptured().GetGlobalIndex() != originGlobalId {
			objectValue := f.ReadMemberCallValue(obj, f.EmitConstInstPlaceholder("@value"))
			return objectValue
		}
		if originValue := variable.GetValue(); originValue != nil {
			return originValue
		}
	}

	return f.ReadMemberCallValue(obj, f.EmitConstInstPlaceholder("@value"))
}

func (f *FunctionBuilder) EmitConstInstWithUnary(i any, un int) *ConstInst {
	ci := f.EmitConstInst(i)
	ci.Unary = un
	ci.markPersistenceDirty()
	return ci
}

func (f *FunctionBuilder) EmitConstInstPlaceholder(i any) *ConstInst {
	ret := f.emitConstInst(i, true)
	// ret.SetType(CreateStringType())
	return ret
}

func (f *FunctionBuilder) EmitConstInst(i any) *ConstInst {
	return f.emitConstInst(i, false)
}

func (f *FunctionBuilder) emitConstInst(i any, isPlaceholder bool) *ConstInst {
	if isPlaceholder {
		return f.emitSharedPlaceholder(i)
	}
	return f.emitFreshConst(i, false)
}

func (f *FunctionBuilder) emitFreshConst(i any, isPlaceholder bool) *ConstInst {
	ci := NewConst(i, isPlaceholder)
	f.emit(ci)
	if ci.IsNormalConst() {
		f.GetProgram().AddConstInstruction(ci)
	}
	saveTypeWithValue(ci, ci.GetType())
	return ci
}

func (f *FunctionBuilder) EmitTypeCast(v Value, typ Type) *TypeCast {
	if f.CurrentBlock.finish || v == nil {
		return nil
	}
	t := NewTypeCast(typ, v)
	if t == nil {
		return nil
	}
	f.emit(t)
	return t
}

func (f *FunctionBuilder) EmitTypeValue(typ Type) *TypeValue {
	if f.CurrentBlock.finish {
		return nil
	}
	t := NewTypeValue(typ)
	f.emit(t)
	return t
}

func (f *FunctionBuilder) EmitNextOnly(iter Value, isIn bool) *Next {
	if f.CurrentBlock.finish {
		return nil
	}
	n := NewNext(iter, isIn)
	if n == nil {
		return nil
	}
	f.emit(n)
	return n
}

func (f *FunctionBuilder) EmitNext(iter Value, isIn bool) (key, field, ok Value) {
	if f.CurrentBlock.finish {
		return nil, nil, nil
	}
	n := f.EmitNextOnly(iter, isIn)
	if n == nil {
		return nil, nil, nil
	}
	// n iter-type: map[T]U   n-type {key: T, field: U, ok: bool}
	key = f.ReadMemberCallValue(n, f.EmitConstInstPlaceholder(NextKey.String()))
	field = f.ReadMemberCallValue(n, f.EmitConstInstPlaceholder(NextField.String()))
	ok = f.ReadMemberCallValue(n, f.EmitConstInstPlaceholder(NextOk.String()))
	return
}

func (f *FunctionBuilder) EmitErrorHandler(try *BasicBlock) *ErrorHandler {
	if f.CurrentBlock.finish {
		return nil
	}
	e := NewErrorHandler(try)
	block := f.CurrentBlock
	block.AddSucc(try)
	f.emit(e)
	block.Handler = e.GetId()
	return e
}

func (f *FunctionBuilder) EmitErrorCatch(try *ErrorHandler, catchBody *BasicBlock, exception Value) *ErrorCatch {
	e := NewErrorCatch(try, catchBody, exception)
	f.EmitFirst(e)
	try.Catch = append(try.Catch, e.GetId())
	catchBody.Handler = try.GetId()
	return e
}

func (f *FunctionBuilder) EmitPanic(info Value) *Panic {
	if f.CurrentBlock.finish {
		return nil
	}
	p := &Panic{
		Info: info.GetId(),
	}
	p.initValue()
	f.emit(p)
	return p
}

func (f *FunctionBuilder) EmitRecover() *Recover {
	if f.CurrentBlock.finish {
		return nil
	}
	r := &Recover{}
	r.initValue()
	r.SetType(CreateAnyType())
	f.emit(r)
	return r
}

func (f *FunctionBuilder) EmitPhi(name string, vs Values) *Phi {
	p := &Phi{
		Edge: vs.GetIds(),
	}
	p.initValue()
	p.SetName(name)
	f.emitEx(p, func(i Instruction) {
		f.CurrentBlock.Phis = append(f.CurrentBlock.Phis, p.GetId())
	})
	if prog := f.GetProgram(); prog != nil {
		prog.Alias().Phi(p.GetId(), p.Edge)
	}
	for _, v := range vs {
		// if _, ok := ToFunction(v); ok {
		// 	continue
		// }
		// Point(p, v)
		v.AddOccultation(p)
	}
	return p
}

func (f *FunctionBuilder) SetReturnSideEffects() {
	defer f.Function.markPersistenceDirty()
	SideEffectsReturn := make(map[*Variable]*FunctionSideEffect)
	var value Value
	scope := f.CurrentBlock.ScopeTable

	for _, se := range f.SideEffects {
		ser := &FunctionSideEffect{
			Name:                 se.Name,
			VerboseName:          se.VerboseName,
			Modify:               se.Modify,
			forceCreate:          se.forceCreate,
			Variable:             se.Variable,
			Kind:                 se.Kind,
			parameterMemberInner: se.parameterMemberInner,
		}

		if variable := scope.ReadVariable(se.Name); variable != nil {
			if find, bind := scope.ReadVariableFromLinkSideEffect(se.Name); find != nil && bind == se.Variable {
				value = find.GetValue()
			} else {
				value = variable.GetValue()
			}
			if _, ok := value.(*SideEffect); ok {
			} else if p, ok := value.(*Parameter); ok && p.IsFreeValue {
			} else {
				ser.Modify = value.GetId()
			}
		}
		variable := se.Variable
		if variable == nil {
			variable = value.GetLastVariable()
		}

		SideEffectsReturn[variable] = ser
		variableName := ""
		if variable != nil {
			variableName = variable.GetName()
		}
		f.SideEffectReturnSites = append(f.SideEffectReturnSites, FunctionSideEffectSite{
			Name:         ser.Name,
			VerboseName:  ser.VerboseName,
			Modify:       ser.Modify,
			Kind:         ser.Kind,
			VariableName: variableName,
		})
	}
	f.SideEffects = nil
	f.SideEffectsReturn = append(f.SideEffectsReturn, SideEffectsReturn)
}

func (f *FunctionBuilder) SwitchFreevalueInSideEffect(name string, se *SideEffect, scopeif ...ScopeIF) *SideEffect {
	var bindVariableId, findVariableId int64
	var bindVariable func(*SideEffect)
	var findVariable func()
	var scope ScopeIF
	if len(scopeif) == 0 {
		scope = f.CurrentBlock.ScopeTable
	} else {
		scope = scopeif[0]
	}

	if variable := ReadVariableFromScopeAndParent(scope, name); variable != nil {
		bindVariable = func(se *SideEffect) {
			if se.CallSite > 0 {
				callSide, ok := f.GetValueById(se.CallSite)
				if !ok || callSide == nil {
					return
				}
				callInst, ok := ToCall(callSide)
				if !ok || callInst == nil || callInst.Binding == nil {
					return
				}
				if bindId, ok := callInst.Binding[name]; ok {
					bind, ok := f.GetValueById(bindId)
					if !ok || bind == nil {
						return
					}
					lastVariable := bind.GetLastVariable()
					if lastVariable == nil {
						return
					}
					captured := lastVariable.GetCaptured()
					if captured == nil {
						return
					}
					bindVariableId = captured.GetId()
				}
			}
		}
		findVariable = func() {
			if capture := variable.GetCaptured(); capture != nil {
				findVariableId = capture.GetId()
				_ = findVariableId
			}
		}

		bindVariable(se)
		findVariable()

		edge := []Value{}
		if seValue, ok := f.GetValueById(se.Value); ok && seValue != nil {
			if phi, ok := ToPhi(seValue); ok {
				for _, e := range phi.GetValues() {
					if se, ok := e.(*SideEffect); ok {
						bindVariable(se)
					}
				}
				edge = append(edge, phi.GetValues()...)
				phit := f.EmitPhi(name, edge)

				for i, e := range phit.GetValues() {
					if p, ok := ToParameter(e); ok && p.IsFreeValue {
						newParam := NewParam(name, true, f)
						if bindVariableId == findVariableId {
							value := variable.GetValue()
							newParam.defaultValue = value.GetId()
							phit.Edge[i] = newParam.GetId()
						}
					}
				}
				se.Value = phit.GetId()
			}
		}

	}

	return se
}

func (f *FunctionBuilder) CopyValue(v Value) Value {
	ret := v
	switch v := v.(type) {
	case *ConstInst:
		ret = f.EmitConstInst(v.value)
	case *Make:
		// Pointer, slice and map values copy their handle, not their payload.
		// Struct values keep an independent object so a later field write on
		// the copy does not mutate the source.
		if prog := f.GetProgram(); prog != nil && prog.Alias().IsPointerLike(v.GetId()) {
			return v
		}
		if typ := v.GetType(); typ != nil {
			switch typ.GetTypeKind() {
			case PointerKind, SliceTypeKind, MapTypeKind:
				return v
			}
		}
		var keys []Value
		var members []Value
		for _, pair := range GetLastWinsMemberPairs(v) {
			keys = append(keys, pair.Key)
			members = append(members, pair.Member)
		}
		ret = f.InterfaceAddFieldBuild(len(keys),
			func(i int) Value {
				return keys[i]
			},
			func(i int) Value {
				return members[i]
			})
	case *Phi:
		edgeValues := make(Values, 0, len(v.Edge))
		for _, id := range v.Edge {
			if value, ok := f.GetValueById(id); ok && value != nil {
				edgeValues = append(edgeValues, value)
			}
		}
		phi := f.EmitPhi(v.name, edgeValues)
		phi.CFGEntryBasicBlock = v.CFGEntryBasicBlock
		ret = phi
	}
	ret.SetVerboseName(v.GetVerboseName())
	if ret != nil && v != nil && ret.GetId() > 0 && ret.GetId() != v.GetId() {
		if prog := ret.GetProgram(); prog != nil {
			prog.Alias().Assign(ret.GetId(), v.GetId())
		}
	}
	return ret
}

func SplitName(originName string) (string, int) {
	originGlobalId := 0
	if i := strings.Index(originName, "#"); i > 0 {
		originGlobalId, _ = strconv.Atoi(originName[i+1:])
		originName = originName[:i]
	}
	return originName, originGlobalId
}
