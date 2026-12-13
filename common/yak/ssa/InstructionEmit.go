package ssa

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/samber/lo"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssa/ssautil"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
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
	if v, ok := i.(Value); ok {
		av := v.getAnValue()
		if av != nil {
			if ref := av.snapshotLinks().reference; ref > 0 {
				if target, ok := v.GetValueById(ref); ok {
					target.getAnValue().removePointer(v.GetId())
				}
			}
			unlinkMemberUses(v, av.snapshotMemberPairs())
			for _, p := range av.snapshotOwnerPairs() {
				if obj, ok := v.GetValueById(p.object); ok {
					obj.getAnValue().rewriteMember(v.GetId(), 0)
				}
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
	block := f.CurrentBlock
	// A deferred member replacement can materialize constants and nested
	// copies after the block has closed. Keep their emission order and
	// leave the terminator in the final position for CFG and return readers.
	if block.finish && len(block.Insts) > 0 {
		if last := block.LastInst(); last != nil {
			switch last.GetOpcode() {
			case SSAOpcodeReturn, SSAOpcodeJump, SSAOpcodeLoop, SSAOpcodeIf, SSAOpcodeSwitch, SSAOpcodePanic:
				block.Insts = slices.Insert(block.Insts, len(block.Insts)-1, i.GetId())
				return
			}
		}
	}
	block.Insts = append(block.Insts, i.GetId())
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
	if prog.Cache.memFacts != nil {
		_ = prog.Cache.memFacts.Flush()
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

// EmitReceive preserves the channel operand and, if known, the sending
// instruction. The send is a separate dependency, not a replacement channel.
func (f *FunctionBuilder) EmitReceive(channel, message Value) Value {
	if f.CurrentBlock.finish || utils.IsNil(channel) {
		return nil
	}
	u := NewUnOp(OpChan, channel)
	if !utils.IsNil(message) {
		u.Message = message.GetId()
	}
	if typ, ok := channel.GetType().(*ChanType); ok && typ.Elem != nil {
		u.SetType(typ.Elem)
	}
	f.emit(u)
	return u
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
	if (op == OpAdd || op == OpSub) && f.GetProgram() != nil {
		lang := f.GetProgram().Language
		if lang == ssaconfig.C || lang == ssaconfig.CPP {
			if xt := x.GetType(); xt != nil && (xt.GetTypeKind() == PointerKind || xt.GetTypeKind() == SliceTypeKind) {
				binOp.SetType(xt)
				stride, _ := resolveElementStride(x, nil)
				delta, known := EvalConstIntValue(y)
				if op == OpSub {
					delta = -delta
				}
				RecordPtrOffset(binOp, x, y, delta*stride, stride, known)
			}
		}
	}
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
	if av.capturedByClosure.Swap(true) {
		return
	}
	if store := av.captureStore(); store != nil {
		store.capturedIDs.Store(av.id, struct{}{})
	}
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
	if av == nil {
		return false
	}
	if av.capturedByClosure.Load() {
		return true
	}
	if av.observed.Load() {
		if store := av.captureStore(); store != nil {
			_, found := store.capturedIDs.Load(av.id)
			return found
		}
	}
	return false
}

func (av *anValue) captureStore() *instructionStore {
	if av.id <= 0 || av.prog == nil || av.prog.Cache == nil {
		return nil
	}
	if store := av.prog.Cache.instructions; store != nil && store.mode == ProgramCacheDBWrite {
		return store
	}
	return nil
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
	cond = liveOperand(cond)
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
	cond = liveOperand(cond)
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

// The lexical join is more recent than either branch assignment. Publish
// it on a fresh class instance before deriving the caller-visible effects.
func (f *FunctionBuilder) joinReturnedFields(obj Value) {
	if obj == nil || obj.GetOpcode() != SSAOpcodeMake || obj.GetFunc() != f.Function || obj.GetType() == nil || obj.GetType().GetTypeKind() != ClassBluePrintTypeKind {
		return
	}
	for _, pair := range GetLastWinsMemberPairs(obj) {
		if !IsConstInst(pair.Key) {
			continue
		}
		name, _ := CombineMemberCallVariableName(obj, pair.Key)
		if name == "" {
			continue
		}
		active := f.PeekValueInThisFunction(name)
		if phi, ok := ToPhi(active); ok && phi.GetFunc() == f.Function && phi.GetId() != pair.Member.GetId() {
			BindMemberRelation(obj, phi, pair.Key)
		}
	}
}

func (f *FunctionBuilder) EmitReturn(vs []Value) *Return {
	if f.CurrentBlock.finish {
		return nil
	}
	// The caller may still use the original list, including named results.
	copied := false
	for i, value := range vs {
		if f.structCopies != nil {
			if result := f.snapshotResult(value); result != value {
				if !copied {
					vs = append([]Value(nil), vs...)
					copied = true
				}
				vs[i], value = result, result
			}
			f.finishStructSnapshot(value)
		}
		f.joinReturnedFields(value)
		markValueEscape(f.GetProgram(), value, ssadb.MemObjFlagEscapedArg)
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
	i := NewMake(parentI, typ, low, high, max, Len, Cap)
	f.emit(i)
	saveTypeWithValue(i, typ)
	recordMakeObject(i, parentI, Len, typ)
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
	MarkUninitValue(un)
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
	// An address stays tied to a declaration across SSA versions. Some
	// frontends supply a fresh lvalue without an assigned value.
	target := o
	if !o.IsMemberCall() && !o.GetLocal() {
		scope := f.CurrentBlock.ScopeTable
		if local := GetFristLocalVariableFromScopeAndParent(scope, o.GetName()); local != nil {
			target = local
		} else if current := GetFristVariableFromScopeAndParent(scope, o.GetName()); current != nil {
			target = current
		}
	}
	values := []Value{f.EmitConstInstPlaceholder(fmt.Sprintf("%s#%d", o.GetName(), target.GetGlobalIndex())), value}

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
		if !utils.IsNil(value) {
			RecordAliasAssign(obj, value, ssadb.AliasEdgeAddrOf)
		}
	}
	return obj
}

func (f *FunctionBuilder) GetAndCreateOriginPointer(obj Value) *Variable {
	obj = f.pointerStorage(obj)
	o := f.CreateMemberCallVariable(obj, f.EmitConstInstPlaceholder("@pointer"))
	if o.GetValue() == nil {
		p := f.ReadMemberCallValue(obj, f.EmitConstInstPlaceholder("@pointer"))
		f.AssignVariable(o, p)
	}

	o.SetKind(ssautil.PointerVariable)

	return o
}

func (f *FunctionBuilder) GetOriginPointerName(obj Value) string {
	name, _ := f.originPointerTarget(f.pointerStorage(obj))
	return name
}

func (f *FunctionBuilder) originPointerTarget(obj Value) (string, int) {
	p := f.ReadMemberCallValue(obj, f.EmitConstInstPlaceholder("@pointer"))
	if utils.IsNil(p) {
		return "", 0
	}
	return SplitName(strings.TrimPrefix(p.String(), "&"))
}

func (f *FunctionBuilder) GetOriginValue(obj Value) Value {
	obj = f.pointerStorage(obj)
	originName, originGlobalId := f.originPointerTarget(obj)
	if v := pointerTargetVersion(f.CurrentBlock.ScopeTable, originName, originGlobalId); v != nil {
		if value := v.GetValue(); value != nil {
			return value
		}
	}
	return f.ReadMemberCallValue(obj, f.EmitConstInstPlaceholder("@value"))
}

// pointerTargetVersion follows stores back to the addressed declaration.
// Within a block, an ordinary reassignment can create a version with no
// capture edge. Remember the latest such store until we reach its declaration.
// Crossing a shadowing declaration discards that candidate. Explicit indirect
// writes already identify the target and may cross a shadowing declaration.
func pointerTargetVersion(scope ScopeIF, name string, id int) ssautil.VersionedIF[Value] {
	var latest, indirect ssautil.VersionedIF[Value]
	found := ssautil.FindVariableByName[Value](scope, name, false, func(v ssautil.VersionedIF[Value]) bool {
		if v.GetCross() {
			if indirect == nil && v.GetCaptured() != nil && v.GetCaptured().GetGlobalIndex() == id {
				indirect = v
				if latest == nil {
					latest = v
				}
			}
			return false
		}
		if v.GetGlobalIndex() == id {
			return true
		}
		if v.GetLocal() {
			latest = indirect
		} else if latest == nil {
			latest = v
		}
		return false
	})
	if found != nil && latest != nil {
		return latest
	}
	return found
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

// EmitFoldedConst retains the operands of an already emitted operation.
// Install Origin before emit so the use list and the persisted definition
// describe the same expression, as for folded binary operators.
func (f *FunctionBuilder) EmitFoldedConst(value any, operation Value) *ConstInst {
	c := NewConst(value)
	if !utils.IsNil(operation) {
		c.Origin = operation.GetId()
	}
	f.emit(c)
	return c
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

// EmitConstInstWithBasicType emits a fresh literal whose scalar type is
// already known to the frontend. A nil type requests normal inference.
func (f *FunctionBuilder) EmitConstInstWithBasicType(i any, typ *BasicType) *ConstInst {
	if typ == nil {
		return f.EmitConstInst(i)
	}
	ci := newConstInst(i, false)
	ci.SetTypeExact(typ)
	f.emit(ci)
	p := f.GetProgram()
	p.AddConstInstruction(ci)
	// SetVirtualRegister already registered the pending type locally.
	// A library also registers it with its owning application.
	if p.GetApplication() != p {
		saveTypeWithValue(ci, typ)
	}
	return ci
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
	return f.emitNext(iter, isIn, true, true)
}

// Avoid binding unused projections. A generated but deleted field can still
// escape through the lexical scope of a nested loop or closure.
func (f *FunctionBuilder) EmitNextKey(iter Value, isIn bool) (key, ok Value) {
	key, _, ok = f.emitNext(iter, isIn, true, false)
	return
}

func (f *FunctionBuilder) EmitNextField(iter Value, isIn bool) (field, ok Value) {
	_, field, ok = f.emitNext(iter, isIn, false, true)
	return
}

func (f *FunctionBuilder) emitNext(iter Value, isIn, wantKey, wantField bool) (key, field, ok Value) {
	if f.CurrentBlock.finish {
		return nil, nil, nil
	}
	n := f.EmitNextOnly(iter, isIn)
	if n == nil {
		return nil, nil, nil
	}
	// n iter-type: map[T]U   n-type {key: T, field: U, ok: bool}
	if wantKey {
		key = f.ReadMemberCallValue(n, f.EmitConstInstPlaceholder(NextKey.String()))
	}
	if wantField {
		field = f.ReadMemberCallValue(n, f.EmitConstInstPlaceholder(NextField.String()))
	}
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

// EmitTerminatingPanic ends the normal fallthrough path when the frontend
// knows there is no local handler. Try builders still need EmitPanic so
// they can connect the exceptional edges themselves.
func (f *FunctionBuilder) EmitTerminatingPanic(info Value) *Panic {
	inst := f.EmitPanic(info)
	if inst != nil {
		f.CurrentBlock.finish = true
	}
	return inst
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
	vs = livePhiInputs(vs)
	p := &Phi{
		Edge: vs.GetIds(),
	}
	p.initValue()
	p.SetName(name)
	f.emitEx(p, func(i Instruction) {
		f.CurrentBlock.Phis = append(f.CurrentBlock.Phis, p.GetId())
	})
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
	exitLocEffects := make(map[sideEffectLocKey]*FunctionSideEffect)
	scope := f.CurrentBlock.ScopeTable

	// Merge any newly recorded side effects into the function's candidate list
	// so dominating writes remain visible at subsequent return exits.
	if len(f.SideEffects) > 0 {
		seen := make(map[*FunctionSideEffect]struct{}, len(f.allCandidateSideEffects))
		for _, existing := range f.allCandidateSideEffects {
			seen[existing] = struct{}{}
		}
		for _, se := range f.SideEffects {
			if se == nil {
				continue
			}
			if _, ok := seen[se]; !ok {
				seen[se] = struct{}{}
				f.allCandidateSideEffects = append(f.allCandidateSideEffects, se)
			}
		}
	}

	candidates := f.allCandidateSideEffects
	if len(candidates) == 0 {
		candidates = f.SideEffects
	}

	blockCanReach := func(src, dst *BasicBlock) bool {
		if src == nil || dst == nil {
			return true
		}
		if src == dst || src.GetId() == dst.GetId() {
			return true
		}
		visited := map[int64]bool{dst.GetId(): true}
		queue := []*BasicBlock{dst}
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			for _, pid := range cur.Preds {
				if pid == 0 {
					continue
				}
				if pid == src.GetId() {
					return true
				}
				if !visited[pid] {
					visited[pid] = true
					if raw, ok := f.GetValueById(pid); ok {
						if pred, ok := ToBasicBlock(raw); ok && pred != nil {
							queue = append(queue, pred)
						}
					}
				}
			}
		}
		return false
	}

	scopeIsAncestor := func(anc, desc ScopeIF) bool {
		if utils.IsNil(anc) || utils.IsNil(desc) {
			return false
		}
		for cur := desc; !utils.IsNil(cur); cur = cur.GetParent() {
			if cur == anc {
				return true
			}
		}
		return false
	}

	for _, se := range candidates {
		if se == nil {
			continue
		}
		var value Value
		// A forwarded effect retains its original lexical write path.
		copied := *se
		ser := &copied

		var scopeVar ssautil.VersionedIF[Value]
		if !utils.IsNil(scope) {
			scopeVar = scope.ReadVariable(se.Name)
		}
		// When this side effect was recorded by a write inside THIS function,
		// skip it at exits that are not reachable from se.writtenBlock (e.g.
		// an early return in a sibling branch). Also accept lexical ancestor
		// scopes because IfBuilder may evaluate a branch body before linking
		// its CFG entry edge.
		if se.writtenBlock != nil && se.writtenBlock.GetFunc() == f.Function {
			if !blockCanReach(se.writtenBlock, f.CurrentBlock) && !scopeIsAncestor(se.writtenBlock.ScopeTable, scope) {
				continue
			}
		}

		if scopeVar != nil {
			if find, bind := scope.ReadVariableFromLinkSideEffect(se.Name); find != nil && bind == se.Variable {
				value = find.GetValue()
			} else {
				value = scopeVar.GetValue()
			}
			// Classify the instruction itself even if the scope reloaded its ID.
			if !utils.IsNil(value) && value.GetOpcode() != SSAOpcodeSideEffect && value.GetOpcode() != SSAOpcodeFreeValue {
				if ser.Modify != value.GetId() {
					ser.lexicalScopes = nil
				}
				ser.Modify = value.GetId()
			}
		}
		variable := se.Variable
		ser.storeOrder = len(f.SideEffectReturnSites) + 1
		if ser.isPointee() {
			// A later store replaces an earlier one to the same formal.
			// Different formals can alias at a call site, so retain source
			// order even if the assigned values were defined in reverse.
			if target := GetFristLocalVariableFromScopeAndParent(scope, se.Name); target != nil {
				variable = target
				if member, ok := ToParameterMember(target.GetValue()); ok {
					ser.parameterMemberInner = &parameterMemberInner{MemberCallKind: MoreParameterMember, MemberCallObjectIndex: member.FormalParameterIndex}
				} else if p, ok := ToFreeValue(target.GetValue()); ok {
					ser.parameterMemberInner = &parameterMemberInner{MemberCallKind: FreeValueMemberCall, MemberCallObjectName: p.GetName()}
				}
			}
			if seValue, ok := ToSideEffect(value); ok && seValue.Value > 0 {
				ser.Modify = seValue.Value
			}
			if phi, ok := ToPhi(value); ok && variable != nil && phi.GetName() == se.Name {
				if p, ok := ToParameter(variable.GetValue()); ok {
					phi.SetVerboseName(p.GetName())
				}
			}
		}
		if variable == nil && !utils.IsNil(value) {
			variable = value.GetLastVariable()
		}

		SideEffectsReturn[variable] = ser
		exitLocEffects[makeSideEffectLocKey(variable, ser)] = ser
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
	f.sideEffectReturnExits = append(f.sideEffectReturnExits, exitLocEffects)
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
				// Resolve captures before emitting the phi. emitEx builds reverse
				// uses and occultations from the complete set of operands.
				if bindVariableId == findVariableId {
					for i, e := range edge {
						p, ok := ToParameter(e)
						if !ok || !p.IsFreeValue {
							continue
						}
						bound := NewParam(name, true, f)
						bound.SetDefault(variable.GetValue())
						edge[i] = bound
					}
				}
				phit := f.EmitPhi(name, edge)
				se.Value = phit.GetId()
				if se.CallSite != seValue.GetId() {
					seValue.RemoveUser(se)
				}
				seValue.getAnValue().removeOccultation(se.GetId())
				phit.AddUser(se)
				phit.AddOccultation(se)
				se.markPersistenceDirty()
			}
		}

	}

	return se
}

func (f *FunctionBuilder) CopyValue(v Value) Value {
	ret := v
	// A unit boundary may replace the original value with a lazy row.
	// Classify its payload while keeping the original handle for aliases.
	var payload Instruction = v
	if row, ok := ToLazyInstruction(v); ok {
		switch row.GetOpcode() {
		case SSAOpcodeConstInst, SSAOpcodeMake, SSAOpcodePhi:
			payload = row.Self()
		}
	}
	switch v := payload.(type) {
	case *ConstInst:
		ret = f.EmitConstInst(v.value)
	case *Make:
		// Pointer, slice and map values copy their handle, not their payload.
		// Struct values keep an independent object so a later field write on
		// the copy does not mutate the source.
		if prog := f.GetProgram(); prog != nil && IsPointerLike(prog, v.GetId()) {
			return ret
		}
		if typ := v.GetType(); typ != nil {
			switch typ.GetTypeKind() {
			case PointerKind, SliceTypeKind, MapTypeKind, ChanTypeKind:
				return ret
			case BytesTypeKind, AliasTypeKind:
				if f.GetLanguage() == ssaconfig.GO {
					if IsGoSliceType(typ) {
						return ret
					}
					if base := UnderlyingObjectType(typ); base != nil && base.GetTypeKind() == MapTypeKind {
						return ret
					}
				}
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
		// Copying a struct preserves its declared method set. Rebuilding an
		// anonymous object from observed fields alone depends on which methods
		// a prior compilation unit happened to resolve before a spill.
		if typ := v.GetType(); typ != nil && typ.GetTypeKind() == StructTypeKind && !utils.IsNil(ret) {
			ret.getAnValue().SetTypeExact(typ)
		}
	case *Phi:
		edgeValues := make(Values, 0, len(v.Edge))
		for _, id := range v.Edge {
			if value, ok := f.GetValueById(id); ok && value != nil {
				edgeValues = append(edgeValues, value)
			}
		}
		phi := f.EmitPhi(v.GetName(), edgeValues)
		phi.CFGEntryBasicBlock = v.CFGEntryBasicBlock
		ret = phi
	}
	ret.SetVerboseName(v.GetVerboseName())
	return ret
}

func SplitName(originName string) (string, int) {
	originGlobalId := 0
	// A member's own name can contain hashes (#object.field#version).
	if i := strings.LastIndexByte(originName, '#'); i > 0 {
		if id, err := strconv.Atoi(originName[i+1:]); err == nil {
			originGlobalId = id
			originName = originName[:i]
		}
	}
	return originName, originGlobalId
}
