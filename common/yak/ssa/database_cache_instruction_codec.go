package ssa

import (
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/yaklib/codec"
)

func marshalInstruction(inst Instruction, irCode *ssadb.IrCode, reason utils.EvictionReason) bool {
	if utils.IsNil(inst) || utils.IsNil(irCode) {
		log.Errorf("BUG: marshalInstruction called with nil instruction")
		return false
	}
	if inst.GetId() == -1 {
		log.Errorf("[BUG]: instruction id is -1: %s", codec.AnyToString(inst))
		return false
	}

	if lz, isLazy := ToLazyInstruction(inst); isLazy {
		switch {
		case lz.ShouldSave():
			if !utils.IsNil(lz.Instruction) {
				inst = lz.Instruction
			}
		case reason != utils.EvictionReasonDeleted:
			// Compile-time eviction: unmodified lazy rows stay in DB.
			return false
		default:
			lz.check()
			if utils.IsNil(lz.Instruction) {
				return false
			}
			inst = lz.Instruction
		}
	}

	if a := inst.getAnInstruction(); a != nil {
		a.observed.Store(true)
	}
	err := Instruction2IrCode(inst, irCode)
	if err != nil {
		log.Errorf("FitIRCode error: %s", err)
		return false
	}

	if irCode.Opcode == 0 {
		log.Errorf("BUG: saveInstruction called with empty opcode: %v", inst.GetName())
	}
	return true
}

// Instruction2IrCode : marshal instruction to ir code, used in cache, to save to database
func Instruction2IrCode(inst Instruction, ir *ssadb.IrCode) error {
	if ir.CodeID != inst.GetId() {
		return utils.Errorf("marshal instruction id not match")
	}
	if inst.GetId() == -1 {
		log.Errorf("insts is -1")
	}

	instruction2IrCode(inst, ir)
	bindings, keepNames := value2IrCode(inst, ir)

	function2IrCode(inst, ir)
	basicBlock2IrCode(inst, ir)
	storeInstructionExtra(inst, ir, bindings, keepNames)
	return nil
}

// Only the top-level field map is scratch space. Field names are fixed by
// the instruction schema. Nested values and snapshots belong to the caller.
var instructionExtraPool = sync.Pool{New: func() any { return make(map[string]any) }}

func storeInstructionExtra(inst Instruction, ir *ssadb.IrCode, bindings []int64, keepNames bool) {
	extra := instructionExtraPool.Get().(map[string]any)
	fillExtraInformation(inst, extra)
	if len(bindings) > 0 {
		extra["member_bindings"] = bindings
	}
	// The legacy variable column is comma-separated. Preserve exact keys
	// when that encoding cannot keep their positions intact.
	if keepNames {
		extra["variable_names"] = []string(ir.Variable)
	}
	ir.SetExtraInfo(extra)
	// SetExtraInfo stores the JSON string synchronously. Release all
	// references to the instruction before the next writer can reuse it.
	clear(extra)
	instructionExtraPool.Put(extra)
}

// IrCodeToInstruction : unmarshal ir code to instruction, used in LazyInstruction
func (c *ProgramCache) IrCodeToInstruction(inst Instruction, ir *ssadb.IrCode, cache *ProgramCache) Instruction {
	instructionFromIrCode(inst, ir)
	c.valueFromIrCode(cache, inst, ir)
	basicBlockFromIrCode(inst, ir)

	// extern info
	unmarshalExtraInformation(cache, inst, ir)

	return inst
}

func fitRange(c *ssadb.IrCode, rangeIns *memedit.Range, inst Instruction) {
	if utils.IsNil(rangeIns) || utils.IsNil(rangeIns.GetEditor()) {
		// BasicBlock is a control flow structure and may not have a source code range
		// This is expected behavior, so use debug level instead of warn for BasicBlock
		if _, isBlock := ToBasicBlock(inst); isBlock {
			log.Debugf("(DEBUG MODE) Range not found for BasicBlock %s", c.Name)
		} else {
			log.Debugf("(BUG or in DEBUG MODE) Range not found for %s", c.Name)
		}
		return
	}
	editor := rangeIns.GetEditor()
	hash := editor.GetIrSourceHash()
	c.SourceCodeHash = hash
	if hash != "" && instructionCacheEventDebugEnabled() {
		log.Debugf("fitRange: instruction=%s, opcode=%s, hash=%s, program=%s, path=%s",
			c.Name, c.OpcodeName, hash, editor.GetProgramName(), editor.GetFolderPath()+editor.GetFilename())
	}
	startOff, endOff := memedit.ClampOffsetPair(editor, rangeIns.GetStartOffset(), rangeIns.GetEndOffset())
	c.SourceCodeStartOffset = int64(startOff)
	c.SourceCodeEndOffset = int64(endOff)
}

func instruction2IrCode(inst Instruction, ir *ssadb.IrCode) {

	// --- Section 1 Start ---
	// start1 := time.Now()
	// name
	ir.ProgramName = inst.GetProgramName()
	ir.CodeID = inst.GetId()
	ir.Name = inst.GetName()
	ir.VerboseName = inst.GetVerboseName()
	ir.ShortVerboseName = inst.GetShortVerboseName()
	// ir.String = inst.String()
	// ir.ReadableName = LineDisASM(inst)
	// ir.ReadableNameShort = LineShortDisASM(inst)
	// opcode
	ir.Opcode = int64(inst.GetOpcode())
	ir.OpcodeName = SSAOpcode2Name[inst.GetOpcode()]
	// atomic.AddUint64(&Marshal1, uint64(time.Since(start1)))
	// --- Section 1 End ---

	// --- Section 2 Start ---
	// start2 := time.Now()
	var codeRange *memedit.Range
	if ret := inst.GetRange(); ret != nil {
		codeRange = ret
	} else if inner := inst.getAnInstruction(); inner != nil {
		if block := inner.block.Load(); block != nil && block.GetRange() != nil {
			codeRange = block.GetRange()
			log.Debugf("Fallback, the %v is not set range, use its resident basic_block instance' ", inst.GetName())
		}
	}

	if codeRange == nil {
		if inner := inst.getAnInstruction(); inner != nil {
			if fun := inner.GetCachedFunc(); fun != nil && fun.GetRange() != nil {
				// Do not write the instruction here. Two save workers marshal the
				// same value, and SetRange races with the other worker's GetRange.
				log.Debugf("Fallback, the %v is not set range, use its resident function instance' ", inst.GetName())
				codeRange = fun.GetRange()
			}
		}
	}

	if codeRange == nil {
		// switch ret := inst.(type) {
		// case *BasicBlock:
		// 	if len(ret.Insts) > 0 {
		// 		codeRange = ret.GetInstructionById(ret.Insts[0]).GetRange()
		// 	}
		// case *Function:
		// 	if len(ret.Blocks) > 0 {
		// 		codeRange = ret.GetBasicBlockByID(ret.Blocks[0]).GetRange()
		// 	}
		// }
	}

	if codeRange == nil {
		// TODO:解决没有codeRange的问题
		//log.Errorf("Range not found for %s", inst.GetName())
	}

	// inst.SetRange(codeRange)
	fitRange(ir, codeRange, inst)

	ir.CurrentFunction, ir.CurrentBlock = instructionLocationIDs(inst)

	ir.IsExternal = inst.IsExtern()
}

func instructionFromIrCode(inst Instruction, ir *ssadb.IrCode) {
	inst.SetId(ir.GetIdInt64())

	// name
	inst.SetName(ir.Name)
	inst.SetVerboseName(ir.VerboseName)

	// Set function/block ids without eagerly loading function/block objects.
	setInstructionLocationIDs(inst, ir.CurrentFunction, ir.CurrentBlock)

	// Special case: if this is a BasicBlock instruction, it is its own block
	if !ir.IsFunction && !ir.IsBlock {
		if block, ok := ToBasicBlock(inst); ok {
			inst.SetBlock(block)
		}
	}
	_, codeRange, err := getIRCodeRange(inst.GetProgram(), ir)
	if err != nil {
		log.Warnf("instructionFromIrCode: skip range for id=%d: %v", ir.GetIdInt64(), err)
	} else if codeRange != nil {
		inst.SetRange(codeRange)
	}

	inst.SetExtern(ir.IsExternal)
}

func setInstructionLocationIDs(inst Instruction, funcID, blockID int64) {
	inst.getAnInstruction().setLocationIDs(funcID, blockID)
}

func getIRCodeRange(prog *Program, ir *ssadb.IrCode) (*memedit.MemEditor, *memedit.Range, error) {
	if ir == nil {
		return nil, nil, utils.Error("ir is nil")
	}
	var editor *memedit.MemEditor
	if prog != nil {
		editor, _ = prog.GetEditorByHash(ir.SourceCodeHash)
	}
	if editor == nil {
		var err error
		editor, _, _, err = ir.GetStartAndEndPositionsInDB(prog.databaseDB())
		if err != nil {
			if errors.Is(err, ssadb.ErrSourceRangeAbsent) {
				return nil, nil, nil
			}
			return nil, nil, err
		}
	}
	if editor == nil {
		return nil, nil, nil
	}
	startOff, endOff := memedit.ClampOffsetPair(editor, int(ir.SourceCodeStartOffset), int(ir.SourceCodeEndOffset))
	return editor, memedit.NewRangeFromOffsets(editor, startOff, endOff), nil
}

func value2IrCode(inst Instruction, ir *ssadb.IrCode) (bindings []int64, keepNames bool) {
	defer func() {
		if msg := recover(); msg != nil {
			log.Errorf("value2IrCode panic: %s", msg)
			utils.PrintCurrentGoroutineRuntimeStack()
		}
	}()
	value, ok := ToValue(inst)
	if !ok {
		return
	}
	if utils.IsNil(value) {
		return
	}
	anValue := value.getAnValue()

	// BasicBlock doesn't have a meaningful type (GetType() always returns nil by design)
	// Skip type processing for BasicBlock to avoid false warnings
	if _, isBlock := ToBasicBlock(inst); isBlock {
		ir.TypeID = -1
	} else if typ := value.GetType(); utils.IsNil(typ) {
		log.Warnf("BUG: value2IrCode called (%s)[%v] with nil type", value.String(), value.GetOpcode().String())
		ir.TypeID = -1
	} else {
		/*
			如果 typ.GetId() > 0 证明这个type在数据库里保存过
			但数据库保存是异步，保存时fulltypename可能没有设置完毕
			因此在这里选择直接强制保存
		*/
		if typ.GetId() <= 0 {
			saveTypeWithValue(value, typ)
		}

		if typ.GetId() <= 0 {
			log.Errorf("[BUG] Failed to save type, ID still invalid: %d, type: %s, value: %s",
				typ.GetId(), typ.String(), value.String())
			ir.TypeID = -1
		} else {
			ir.TypeID = typ.GetId()
		}
		// log.Errorf("marshal instruction (%s)[%v] type id: %v", value.String(), value.GetOpcode().String(), ir.TypeID)
	}
	// ir.String = value.String()
	ir.HasDefs = hasValuesForIrCode(value, anValue)

	// user
	ir.Users = anValue.snapshotUserIDs()
	links := anValue.snapshotLinks()
	ir.Occulatation = links.occultation
	ir.Point = links.reference
	ir.Pointer = links.pointer

	// object
	memberPairs := anValue.snapshotMemberPairs()
	ir.IsObject = len(memberPairs) > 0
	if ir.IsObject {
		if len(memberPairs) > 0 {
			ir.ObjectMemberPairs = make(ssadb.Int64Map, 0, len(memberPairs))
			for _, pair := range memberPairs {
				if pair.key <= 0 || pair.member <= 0 {
					continue
				}
				ir.ObjectMemberPairs.Append(pair.key, pair.member)
			}
		}
	}

	// member
	ownerPairs := anValue.snapshotOwnerPairs()
	ir.IsObjectMember = len(ownerPairs) > 0
	if ir.IsObjectMember {
		if len(ownerPairs) > 0 {
			ir.ObjectOwnerPairs = make(ssadb.Int64Map, 0, len(ownerPairs))
			for _, pair := range ownerPairs {
				if pair.object <= 0 || pair.key <= 0 {
					continue
				}
				ir.ObjectOwnerPairs.Append(pair.object, pair.key)
			}
		}
	}
	variable := anValue.getVariablesMap()
	// Store positions into the ordered owner list, never extra graph IDs.
	// Removed or replaced relations must not be resurrected on reload.
	var byOwner map[ownerPairRecord]int
	if len(ownerPairs) >= relationIndexBuildThreshold && variable.Len() > 1 {
		byOwner = make(map[ownerPairRecord]int, len(ownerPairs))
		for index, pair := range ownerPairs {
			byOwner[pair] = index
		}
	}
	ir.Variable = make(ssadb.StringSlice, 0, variable.Len())
	variable.ForEach(func(i string, v *Variable) bool {
		if v == nil || utils.IsNil(v.GetValue()) {
			log.Debugf("skip variable %s with nil value when saving instruction id: %d", i, inst.GetId())
			return true
		}
		if len(ownerPairs) > 0 {
			pair := v.assignmentPair()
			if pair.object > 0 && pair.key > 0 {
				slot, ok := byOwner[pair]
				if byOwner == nil {
					slot = slices.Index(ownerPairs, pair)
					ok = slot >= 0
				}
				if ok {
					bindings = append(bindings, int64(len(ir.Variable)), int64(slot))
				}
			}
		}
		keepNames = keepNames || strings.Contains(i, ",") || i == ""
		ir.Variable = append(ir.Variable, i)
		return true
	})

	// mask
	anValue.getMaskMap().ForEach(func(i int64, v int64) bool {
		ir.MaskedCodes = append(ir.MaskedCodes, v)
		return true
	})

	if inst.GetOpcode() == SSAOpcodeConstInst {
		if constInst, ok := ToConstInst(inst); ok {
			ir.ConstType = string(constInst.ConstType)
			text := constInst.String()
			// A normal const's text lives once, in ir_const_pool_v1, and the
			// row keeps only the pool id. ProgramName was set above, so the
			// pool row lands under the name this row will carry. A batch that
			// later rewrites ProgramName re-interns under the new name.
			if constInst.ConstType == ConstTypeNormal {
				// Nil is pooled too: the kind tag is what tells restore to build
				// nil instead of the string "nil". An empty string is a real value
				// and takes the same path.
				ir.ConstID = ssadb.InternIrConst(ir.ProgramName, irConstKindOf(constInst.Const), text)
			}
			if len(text) <= ssadb.IrCodeInlineConstStringLimit {
				ir.String = text
			}
		}
	}
	return bindings, keepNames
}

// irCodeConstText returns the rendered text and type tag a normal const has to
// intern into the pool. ok is false for every other instruction, including a
// placeholder const, whose text is a member-call key that is never searched.
func irCodeConstText(inst Instruction) (kind ssadb.IrConstKind, text string, ok bool) {
	if utils.IsNil(inst) || inst.GetOpcode() != SSAOpcodeConstInst {
		return 0, "", false
	}
	constInst, ok := ToConstInst(inst)
	if !ok || constInst.ConstType != ConstTypeNormal {
		return 0, "", false
	}
	return irConstKindOf(constInst.Const), constInst.String(), true
}

// irConstKindOf is the pool's type tag for a const value. The pool keeps the
// rendered text only, and restore needs to know what to parse it back into.
func irConstKindOf(c *Const) ssadb.IrConstKind {
	if c == nil {
		return ssadb.IrConstKindNil
	}
	switch c.value.(type) {
	case nil:
		return ssadb.IrConstKindNil
	case bool:
		return ssadb.IrConstKindBool
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return ssadb.IrConstKindInt64
	case float32, float64:
		return ssadb.IrConstKindFloat
	default:
		return ssadb.IrConstKindString
	}
}

func hasValuesForIrCode(value Value, anValue *anValue) bool {
	if utils.IsNil(value) {
		return false
	}
	if _, ok := ToExternLib(value); ok {
		return anValue != nil && anValue.IsObject()
	}
	return value.HasValues()
}

func relationInstructionIDs(ir *ssadb.IrCode) []int64 {
	if ir == nil {
		return nil
	}
	ids := make([]int64, 0, 8)
	appendID := func(id int64) {
		if id > 0 {
			ids = append(ids, id)
		}
	}
	ir.ObjectMemberPairs.ForEach(func(key, member int64) {
		appendID(key)
		appendID(member)
	})
	ir.ObjectMembers.ForEach(func(key, member int64) {
		appendID(key)
		appendID(member)
	})
	ir.ObjectOwnerPairs.ForEach(func(object, key int64) {
		appendID(object)
		appendID(key)
	})
	appendID(ir.ObjectParent)
	appendID(ir.ObjectKey)
	return ids
}

func (c *ProgramCache) valueFromIrCode(cache *ProgramCache, inst Instruction, ir *ssadb.IrCode) {
	value, ok := ToValue(inst)
	if !ok {
		return
	}

	anValue := value.getAnValue()

	//  user
	anValue.userList = ir.Users
	// The loaded list replaces any in-memory state; drop the mirror index so the
	// next AddUser rebuilds it from this authoritative slice.
	anValue.userSet = nil

	anValue.links = nil
	if ir.Point != 0 || len(ir.Pointer) != 0 || len(ir.Occulatation) != 0 {
		anValue.links = &valueLinks{
			reference: ir.Point, pointer: ir.Pointer, occultation: ir.Occulatation,
		}
	}

	// object
	if len(ir.ObjectMemberPairs) > 0 {
		ir.ObjectMemberPairs.ForEach(func(key, value int64) {
			anValue.appendMemberPairIDs(key, value)
		})
	} else {
		ir.ObjectMembers.ForEach(func(key, value int64) {
			anValue.appendMemberPairIDs(key, value)
		})
	}

	// object member
	if len(ir.ObjectOwnerPairs) > 0 {
		ir.ObjectOwnerPairs.ForEach(func(object, key int64) {
			anValue.appendOwnerPairIDs(object, key)
		})
	} else if ir.ObjectParent > 0 && ir.ObjectKey > 0 {
		anValue.appendOwnerPairIDs(ir.ObjectParent, ir.ObjectKey)
	}
	// mask
	for _, m := range ir.MaskedCodes {
		anValue.attachMask(m)
	}

	// type
	value.SetIsFromDB(true)
	value.SetType(GetTypeFromDB(cache, ir.TypeID))
}

func function2IrCode(inst Instruction, ir *ssadb.IrCode) {
	f, ok := ToFunction(inst)
	if !ok {
		return
	}

	ir.Opcode = int64(f.GetOpcode())
	ir.IsFunction = true
	ir.IsVariadic = f.hasEllipsis

	for _, formArg := range f.Params {
		if formArg <= 0 {
			continue
		}
		ir.FormalArgs = append(ir.FormalArgs, formArg)
	}

	for _, fv := range f.FreeValues {
		if fv <= 0 {
			continue
		}
		ir.FreeValues = append(ir.FreeValues, fv)
	}

	for _, returnIns := range f.Return {
		if returnIns <= 0 {
			continue
		}
		ir.ReturnCodes = append(ir.ReturnCodes, returnIns)
	}
	for _, sideEffect := range f.SideEffects {
		if sideEffect == nil {
			continue
		}
	}

	for _, blockID := range f.Blocks {
		if blockID <= 0 {
			continue
		}
		ir.CodeBlocks = append(ir.CodeBlocks, blockID)
	}

	if f.EnterBlock > 0 {
		ir.EnterBlock = f.EnterBlock
	}
	if f.ExitBlock > 0 {
		ir.ExitBlock = f.ExitBlock
	}
	if f.DeferBlock > 0 {
		ir.DeferBlock = f.DeferBlock
	}

	for _, subFunc := range f.ChildFuncs {
		ir.ChildrenFunction = append(ir.ChildrenFunction, subFunc)
	}
}

func basicBlock2IrCode(inst Instruction, ir *ssadb.IrCode) {
	block, ok := ToBasicBlock(inst)
	if !ok {
		return
	}

	ir.IsBlock = true
	ir.PredBlock = make([]int64, 0, len(block.Preds))
	for _, pred := range block.Preds {
		ir.PredBlock = append(ir.PredBlock, pred)
	}

	ir.SuccBlock = make([]int64, 0, len(block.Succs))
	for _, succ := range block.Succs {
		ir.SuccBlock = append(ir.SuccBlock, succ)
	}

	ir.Phis = make([]int64, 0, len(block.Phis))
	for _, phi := range block.Phis {
		ir.Phis = append(ir.Phis, phi)
	}
}

func basicBlockFromIrCode(inst Instruction, ir *ssadb.IrCode) {
	block, ok := ToBasicBlock(inst)
	if !ok || block == nil || !utils.IsNil(block.ScopeTable) {
		return
	}
	block.restoreScopeIfMissing()
}

func restoreStoredVariables(cache *ProgramCache, value Value, ir *ssadb.IrCode, extra map[string]any) {
	progName := ""
	if cache != nil && cache.program != nil {
		progName = applicationProgramName(cache.program)
	}
	names := []string(ir.Variable)
	if _, ok := extra["variable_names"]; ok {
		names = utils.MapGetStringSlice(extra, "variable_names")
	}
	var owners []ownerPairRecord
	var bindings []int64
	if _, ok := extra["member_bindings"]; ok {
		bindings = utils.MapGetInt64Slice(extra, "member_bindings")
		owners = value.getAnValue().snapshotOwnerPairs()
	}
	for index, name := range names {
		variable := newDatabaseVariable(cache, ir.CodeID, name, progName)
		// skipPersistOffsets is true during Assign (suppresses persistAllOffsets
		// re-persistence). RestoreVariableFinish clears it AFTER Assign so
		// subsequent AddRange/Assign calls persist offsets normally.
		if err := variable.Assign(value); err != nil {
			log.Debugf("restore variable %s for instruction %d failed: %v", name, ir.GetIdInt64(), err)
		}
		RestoreVariableFinish(variable)
		for len(bindings) >= 2 && bindings[0] <= int64(index) {
			slot := bindings[1]
			if bindings[0] == int64(index) && slot >= 0 && slot < int64(len(owners)) {
				variable.dbOffsets.assignment = &owners[slot]
			}
			bindings = bindings[2:]
		}
	}
}
