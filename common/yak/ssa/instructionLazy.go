package ssa

import (
	"sync"
	"sync/atomic"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
)

// func init() {
// 	ssautil.RegisterLazyInstructionBuilder(func(id int64) (ssautil.SSAValue, error) {
// 		return NewLazyValue(id)
// 	})
// }

type LazyInstruction struct {
	// self
	Instruction Instruction
	Value
	User
	// cache
	id int64
	// variable caches restored Variables by name. Subprograms share one
	// ProgramCache, so the compile-unit pipeline can hand the same lazy
	// instruction to several goroutines; SafeMap owns the locking, and
	// GetOrLoad's double check restores each name exactly once.
	variable     *utils.SafeMapWithKey[string, *Variable]
	variableOnce sync.Once
	ir           *ssadb.IrCode
	programName  string
	cache        *ProgramCache
	prog         *Program
	// Cross-unit builders can mutate relations on the same lazy row.
	// Keep the exported flag for compatibility. Concurrent consumers read
	// through ShouldSave, after the instruction has been published.
	modifyMu sync.Mutex
	Modify   bool

	once         sync.Once
	materialized atomic.Bool
}

var (
	_ Instruction = (*LazyInstruction)(nil)
	_ Value       = (*LazyInstruction)(nil)
	_ User        = (*LazyInstruction)(nil)
)

func NewLazyValue(prog *Program, id int64) (Value, error) {
	inst, err := NewLazyEx(prog, id, ToValue)
	if err != nil {
		return nil, err
	}
	return inst, nil
}

func NewLazyEx[T Instruction](prog *Program, id int64, Cover func(Instruction) (T, bool)) (T, error) {
	var zero T
	lz, err := NewLazyInstruction(prog, id)
	if err != nil {
		return zero, err
	}

	inst, ok := Cover(lz)
	if !ok {
		return zero, utils.Errorf("BUG: lazyInstruction cover failed")
	}
	return inst, nil
}

func NewInstructionWithCover[T Instruction](prog *Program, id int64, Cover func(Instruction) (T, bool)) (T, error) {
	var zero T
	lz, err := NewLazyInstruction(prog, id)
	if err != nil {
		return zero, err
	}

	inst, ok := Cover(lz)
	if !ok {
		return zero, utils.Errorf("BUG: lazyInstruction cover failed")
	}
	return inst, nil
}

// // NewLazyInstruction : create a new lazy instruction, only create in cache
func NewLazyInstruction(prog *Program, id int64) (Instruction, error) {
	var ir *ssadb.IrCode
	if prog.DatabaseKind == ProgramCacheDBRead && prog.Cache != nil && prog.Cache.db != nil {
		ir = ssadb.ReadIrCodeWithNeighbors(prog.Cache.db, prog.GetProgramName(), id)
	} else {
		// A compile-time reload may race publication of adjacent rows.
		ir = ssadb.GetIrCodeByIdFast(prog.databaseDB(), prog.GetProgramName(), id)
	}
	if ir == nil {
		return nil, utils.Error("IrCode is nil")
	}
	// prog, ok := GetProgramFromPool(ir.ProgramName)
	// if !ok {
	// log.Errorf("program not found: %s", ir.ProgramName)
	// return nil, utils.Errorf("program not found: %s", ir.ProgramName)
	// }
	return instructionFromReadRow(ir, prog)
}

func instructionFromReadRow(ir *ssadb.IrCode, prog *Program) (Instruction, error) {
	if cache := prog.Cache; cache != nil && cache.instructions != nil && ir != nil {
		return cache.instructions.readRow(ir, prog)
	}
	return NewLazyInstructionFromIrCode(ir, prog)
}

func NewLazyInstructionFromIrCode(ir *ssadb.IrCode, prog *Program, ignoreCache ...bool) (Instruction, error) {
	if ir == nil {
		return nil, utils.Error("IrCode is nil")
	}
	if prog == nil {
		return nil, utils.Errorf("BUG: program is nil: %s", ir.ProgramName)
	}
	if ir == nil || ir.CodeID == 0 {
		log.Infof("ircode is nil or id is 0")
	}
	lz := &LazyInstruction{
		id:          ir.GetIdInt64(),
		ir:          ir,
		programName: ir.ProgramName,
		cache:       prog.Cache,
		prog:        prog,
	}
	return lz, nil
}

func (lz *LazyInstruction) IsLazy() bool { return true }

func (lz *LazyInstruction) IsFromDB() bool {
	return false
}

func (lz *LazyInstruction) SetIsFromDB(isFromDB bool) {
}

func (lz *LazyInstruction) Self() Instruction {
	lz.check()
	if lz.Value != nil {
		return lz.Value
	}
	return lz.Instruction
}

func (lz *LazyInstruction) IsBlock(name string) bool {
	lz.check()
	if utils.IsNil(lz.Value) {
		return false
	}
	return lz.Value.IsBlock(name)
}

// create real-instruction from lazy-instruction
func (lz *LazyInstruction) check() {
	lz.once.Do(func() {
		defer func() {
			if err := recover(); err != nil {
				log.Errorf("panic: %v", err)
				utils.PrintCurrentGoroutineRuntimeStack()
			}
		}()
		var inst Instruction
		if utils.IsNil(lz.Instruction) {
			inst = CreateInstruction(Opcode(lz.GetOpcode()))
			if inst == nil {
				log.Infof("unknown opcode: %d: %s", lz.GetOpcode(), lz.ir.OpcodeName)
				return
			}
			inst.SetProgram(lz.prog)
			lz.cache.IrCodeToInstruction(inst, lz.ir, lz.cache)
			bindInstructionPersistence(inst)
			if a := inst.getAnInstruction(); a != nil {
				a.observed.Store(true)
			}
			lz.Instruction = inst
		}
		if utils.IsNil(lz.Value) {
			if value, ok := ToValue(lz.Instruction); ok {
				lz.Value = value
			}
		}
		if utils.IsNil(lz.User) {
			if user, ok := ToUser(lz.Instruction); ok {
				lz.User = user
			}
		}
		lz.materialized.Store(true)
	})

}

func (lz *LazyInstruction) ShouldSave() bool {
	if lz == nil || !lz.materialized.Load() {
		return false
	}
	lz.modifyMu.Lock()
	defer lz.modifyMu.Unlock()
	return lz.Modify && !utils.IsNil(lz.Instruction)
}

// just use lazy instruction
func (lz *LazyInstruction) GetId() int64 { return lz.id }

// just use IrCode
func (lz *LazyInstruction) GetName() string {
	if lz.materialized.Load() && !utils.IsNil(lz.Instruction) {
		return lz.Instruction.GetName()
	}

	if utils.IsNil(lz.ir) {
		log.Errorf("BUG: lazyInstruction IrCode is nil")
		return ""
	}
	return lz.ir.Name
}

func (lz *LazyInstruction) GetVerboseName() string {
	if lz.materialized.Load() && !utils.IsNil(lz.Instruction) {
		return lz.Instruction.GetVerboseName()
	}
	if lz.cache != nil && lz.cache.instructions != nil {
		if owner, ok := lz.cache.instructions.changedAfterSnapshot.Load(lz.id); ok && owner != lz {
			return owner.GetVerboseName()
		}
	}
	if utils.IsNil(lz.ir) {
		log.Errorf("BUG: lazyInstruction IrCode is nil")
		return ""
	}
	return lz.ir.VerboseName
}

func (lz *LazyInstruction) GetShortVerboseName() string {
	if lz.materialized.Load() && !utils.IsNil(lz.Instruction) {
		return lz.Instruction.GetShortVerboseName()
	}

	if utils.IsNil(lz.ir) {
		log.Errorf("BUG: lazyInstruction IrCode is nil")
		return ""
	}
	return lz.ir.ShortVerboseName
}

func (lz *LazyInstruction) IsExtern() bool {
	if lz.materialized.Load() && !utils.IsNil(lz.Instruction) {
		return lz.Instruction.IsExtern()
	}
	if utils.IsNil(lz.ir) {
		log.Errorf("BUG: lazyInstruction IrCode is nil")
		return false
	}
	return lz.ir.IsExternal
}

func (lz *LazyInstruction) GetOpcode() Opcode {
	if utils.IsNil(lz.ir) {
		log.Errorf("BUG: lazyInstruction IrCode is nil")
		return SSAOpcodeUnKnow
	}
	return Opcode(lz.ir.Opcode)
}

// GetReturnResultIDs returns return result IDs without materializing the instruction.
// It is only valid for SSAOpcodeReturn.
func (lz *LazyInstruction) GetReturnResultIDs() []int64 {
	if lz == nil || lz.ir == nil {
		return nil
	}
	if Opcode(lz.ir.Opcode) != SSAOpcodeReturn {
		return nil
	}
	params := lz.ir.GetExtraInfo()
	return utils.MapGetInt64Slice(params, "return_results")
}

func (lz *LazyInstruction) RefreshString() {
	lz.check()
	if utils.IsNil(lz.Instruction) {
		log.Errorf("BUG: lazyInstruction IrCode is nil")
		return
	}
	lz.Instruction.RefreshString()
}

func (lz *LazyInstruction) String() string {
	lz.check()
	if utils.IsNil(lz.Instruction) {
		log.Errorf("BUG: lazyInstruction IrCode is nil")
		return ""
	}
	return lz.Instruction.String()
	// return "lz:" + lz.ir.String
}

func (lz *LazyInstruction) HasUsers() bool {
	if lz.materialized.Load() && !utils.IsNil(lz.Value) {
		return lz.Value.HasUsers()
	}
	if utils.IsNil(lz.ir) {
		log.Errorf("BUG: lazyInstruction IrCode is nil")
		return false
	}
	return len(lz.ir.Users) > 0
}

func (lz *LazyInstruction) AddUser(user User) {
	lz.check()
	if utils.IsNil(lz.Value) {
		return
	}
	lz.Value.AddUser(user)
	lz.markModify()
}

// A replacement may detach a user after the operand has been spilled.
// Calling the embedded Value directly would dereference an unloaded row.
func (lz *LazyInstruction) RemoveUser(user User) {
	lz.check()
	if utils.IsNil(lz.Value) || utils.IsNil(user) {
		return
	}
	lz.Value.RemoveUser(user)
	lz.markModify()
}

func (lz *LazyInstruction) markModify() {
	if lz == nil {
		return
	}
	lz.modifyMu.Lock()
	lz.Modify = true
	lz.modifyMu.Unlock()
	if lz.prog != nil && lz.prog.Cache != nil {
		if store := lz.prog.Cache.instructions; store != nil && !store.isRemoved(lz.id) {
			switch {
			case store.residentCache != nil:
				store.residentCache.Set(lz.id, store.lateOwner(lz.id, lz.Instruction))
			case store.writer != nil:
				// The caller can outlive a clean eviction. Re-register the wrapper
				// after mutation so the next drain writes its updated edges.
				store.writer.Set(lz)
			}
		}
	}
}

func (lz *LazyInstruction) HasValues() bool {
	if utils.IsNil(lz.ir) {
		log.Errorf("BUG: lazyInstruction IrCode is nil")
		return false
	}
	// return len(lz.ir.Defs) == 0
	return lz.ir.HasDefs
}

func (lz *LazyInstruction) IsMember() bool {
	if lz.materialized.Load() && !utils.IsNil(lz.Value) {
		return lz.Value.IsMember()
	}
	if utils.IsNil(lz.ir) {
		log.Errorf("BUG: lazyInstruction IrCode is nil")
		return false
	}
	return lz.ir.IsObjectMember
}

func (lz *LazyInstruction) IsObject() bool {
	if lz.materialized.Load() && !utils.IsNil(lz.Value) {
		return lz.Value.IsObject()
	}
	if utils.IsNil(lz.ir) {
		log.Errorf("BUG: lazyInstruction IrCode is nil")
		return false
	}
	return lz.ir.IsObject
}

func (lz *LazyInstruction) IsUndefined() bool {
	if utils.IsNil(lz.ir) {
		log.Errorf("BUG: lazyInstruction IrCode is nil")
		return false
	}
	return lz.ir.Opcode == int64(SSAOpcodeUndefined)
}

func (lz *LazyInstruction) IsParameter() bool {
	if utils.IsNil(lz.ir) {
		log.Errorf("BUG: lazyInstruction IrCode is nil")
		return false
	}
	return lz.ir.Opcode == int64(SSAOpcodeParameter) || lz.ir.Opcode == int64(SSAOpcodeFreeValue)
}

func (lz *LazyInstruction) IsSideEffect() bool {
	if utils.IsNil(lz.ir) {
		log.Errorf("BUG: lazyInstruction IrCode is nil")
		return false
	}
	return lz.ir.Opcode == int64(SSAOpcodeSideEffect)
}

func (lz *LazyInstruction) IsPhi() bool {
	if utils.IsNil(lz.ir) {
		log.Errorf("BUG: lazyInstruction IrCode is nil")
		return false
	}
	return lz.ir.Opcode == int64(SSAOpcodePhi)
}

func (lz *LazyInstruction) GetProgramName() string {
	if utils.IsNil(lz.ir) {
		log.Errorf("BUG: lazyInstruction IrCode is nil")
		return ""
	}
	return lz.ir.ProgramName
}

func (lz *LazyInstruction) GetFunc() *Function {
	lz.check()
	if utils.IsNil(lz.Instruction) {
		return nil
	}
	return lz.Instruction.GetFunc()
}

// GetCachedFunc returns the cached function pointer without accessing the instruction cache.
// Used by shouldDelayInstructionEviction to avoid deadlock (cache mutex reentrance).
func (lz *LazyInstruction) GetCachedFunc() *Function {
	if !lz.materialized.Load() {
		return nil
	}
	type funGetter interface {
		GetCachedFunc() *Function
	}
	if fg, ok := lz.Instruction.(funGetter); ok {
		return fg.GetCachedFunc()
	}
	return nil
}

func (lz *LazyInstruction) SetFunc(f *Function) {
	if lz.ir != nil {
		if f != nil {
			lz.ir.CurrentFunction = f.GetId()
		} else {
			lz.ir.CurrentFunction = 0
		}
	}
	if !utils.IsNil(lz.Instruction) {
		lz.Instruction.SetFunc(f)
		lz.markModify()
		return
	}
}

func (lz *LazyInstruction) GetBlock() *BasicBlock {
	lz.check()
	if utils.IsNil(lz.Instruction) {
		return nil
	}
	return lz.Instruction.GetBlock()
}

func (lz *LazyInstruction) SetBlock(b *BasicBlock) {
	if lz.ir != nil {
		if b != nil {
			lz.ir.CurrentBlock = b.GetId()
		} else {
			lz.ir.CurrentBlock = 0
		}
	}
	if !utils.IsNil(lz.Instruction) {
		lz.Instruction.SetBlock(b)
		lz.markModify()
		return
	}
}

func (lz *LazyInstruction) GetProgram() *Program {
	lz.check()
	if utils.IsNil(lz.Instruction) {
		return nil
	}
	return lz.Instruction.GetProgram()
}

func (lz *LazyInstruction) SetProgram(p *Program) {
	lz.check()
	if utils.IsNil(lz.Instruction) {
		return
	}
	lz.Instruction.SetProgram(p)
	lz.markModify()
}

func (lz *LazyInstruction) SetName(name string) {
	lz.check()
	if utils.IsNil(lz.Instruction) {
		return
	}
	lz.Instruction.SetName(name)
	lz.markModify()
}

func (lz *LazyInstruction) SetVerboseName(name string) {
	lz.check()
	if utils.IsNil(lz.Instruction) {
		return
	}
	lz.Instruction.SetVerboseName(name)
	lz.markModify()
}

func (lz *LazyInstruction) SetIsAnnotation(b bool) {
	lz.check()
	if utils.IsNil(lz.Instruction) {
		return
	}
	lz.Instruction.SetIsAnnotation(b)
	lz.markModify()
}

func (lz *LazyInstruction) IsAnnotation() bool {
	lz.check()
	if utils.IsNil(lz.Instruction) {
		return false
	}
	return lz.Instruction.IsAnnotation()
}

func (lz *LazyInstruction) SetId(id int64) {
	lz.check()
	if utils.IsNil(lz.Instruction) {
		return
	}
	lz.Instruction.SetId(id)
}

func (lz *LazyInstruction) GetSourceFileHash() string {
	if lz == nil || lz.ir == nil {
		return ""
	}
	return lz.ir.SourceCodeHash
}

// GetSourceFilePath resolves the source path from the lazy IR metadata without
// materializing the instruction and its referenced values.
func (lz *LazyInstruction) GetSourceFilePath() (string, bool) {
	hash := lz.GetSourceFileHash()
	if hash == "" || lz.prog == nil {
		return "", false
	}
	editor, ok := lz.prog.GetEditorByHash(hash)
	if !ok || editor == nil {
		return "", false
	}
	if path := editor.GetFilePath(); path != "" {
		return path, true
	}
	return editor.GetUrl(), true
}

func (lz *LazyInstruction) GetRange() *memedit.Range {
	lz.check()
	return lz.getRange(lz.Self())
}
func (lz *LazyInstruction) getRange(inst Instruction) *memedit.Range {
	if utils.IsNil(inst) {
		return nil
	}
	if inst.GetRange() == nil {
		_, codeRange, err := getIRCodeRange(lz.prog, lz.ir)
		if err != nil {
			switch ret := inst.(type) {
			case *BasicBlock:
				// check if block has no instruction
				var startRng *memedit.Range
				if len(ret.Insts) > 0 {
					for _, startId := range ret.Insts {
						startInst, ok := lz.prog.GetInstructionById(startId)
						if !ok || startInst == nil {
							continue
						}
						if rng := startInst.GetRange(); rng != nil {
							startRng = rng
							break
						}
					}
				} else {
					for _, startId := range ret.Preds {
						startInst, ok := lz.prog.GetInstructionById(startId)
						if !ok || startInst == nil {
							continue
						}
						if rng := startInst.GetRange(); rng != nil {
							startRng = rng
							break
						}
					}
				}

				var endRng *memedit.Range
				if len(ret.Insts) > 0 {
					// Iterate from the last instruction to find the end range
					for i := len(ret.Insts) - 1; i >= 0; i-- {
						endInstId := ret.Insts[i]
						endInst, ok := lz.prog.GetInstructionById(endInstId)
						if !ok || endInst == nil {
							continue
						}
						if rng := endInst.GetRange(); rng != nil {
							endRng = rng
							break
						}
					}
				} else {
					for _, endId := range ret.Succs {
						endInst, ok := lz.prog.GetInstructionById(endId)
						if !ok || endInst == nil {
							continue
						}
						if rng := endInst.GetRange(); rng != nil {
							endRng = rng
							break
						}
					}
				}
				if startRng != nil && endRng != nil {
					log.Infof("use pred start range and succ end range for %v(%T)", inst.GetId(), inst)
					fallbackRange := memedit.NewRange(startRng.GetStart(), endRng.GetEnd())
					fallbackRange.SetEditor(startRng.GetEditor())
					inst.SetRange(fallbackRange)
					return fallbackRange
				}

				if startRng != nil {
					log.Infof("just use pred start range for %v(%T)", inst.GetId(), inst)
					inst.SetRange(startRng)
					return startRng
				}

				if endRng != nil {
					log.Infof("just use succ end range for %v(%T)", inst.GetId(), inst)
					inst.SetRange(endRng)
					return endRng
				}
			}
			log.Warnf("LazyInstruction(%T).GetRange failed: %v", inst, err)
			return nil
		}
		if codeRange != nil {
			inst.SetRange(codeRange)
		}
	}
	return inst.GetRange()
}

func (lz *LazyInstruction) SetRange(r *memedit.Range) {
	lz.check()
	if utils.IsNil(lz.Instruction) {
		return
	}
	lz.Instruction.SetRange(r)
	lz.markModify()
}

func (lz *LazyInstruction) GetSourceCode() string {
	lz.check()
	if utils.IsNil(lz.Instruction) {
		return ""
	}
	r := lz.Instruction.GetRange()
	if r == nil {
		lz.Instruction.SetRange(lz.GetRange())
	}
	return lz.Instruction.GetSourceCode()
}

func (lz *LazyInstruction) GetSourceCodeContext(n int) string {
	lz.check()
	if utils.IsNil(lz.Instruction) {
		return ""
	}
	r := lz.Instruction.GetRange()
	if r == nil {
		lz.Instruction.SetRange(lz.GetRange())
	}
	return lz.Instruction.GetSourceCodeContext(n)
}

func (lz *LazyInstruction) SetExtern(extern bool) {
	lz.check()
	if utils.IsNil(lz.Instruction) {
		return
	}
	lz.Instruction.SetExtern(extern)
	lz.markModify()
}

func (lz *LazyInstruction) SelfDelete() {
	lz.check()
	if utils.IsNil(lz.Instruction) {
		return
	}
	lz.Instruction.SelfDelete()
}

func (lz *LazyInstruction) IsCFGEnterBlock() ([]Instruction, bool) {
	lz.check()
	if utils.IsNil(lz.Instruction) {
		return nil, false
	}
	return lz.Instruction.IsCFGEnterBlock()
}

func (lz *LazyInstruction) AddMask(v Value) {
	lz.check()
	if utils.IsNil(lz.Value) {
		return
	}
	lz.Value.AddMask(v)
	lz.markModify()
}

func (lz *LazyInstruction) AddMember(v1 Value, v2 Value) {
	lz.check()
	if utils.IsNil(lz.Value) {
		return
	}
	lz.Value.AddMember(v1, v2)
	lz.markModify()
}

func (lz *LazyInstruction) AddVariable(v *Variable) {
	lz.check()
	if utils.IsNil(lz.Value) {
		return
	}
	lz.Value.AddVariable(v)
	lz.markModify()
}

func (lz *LazyInstruction) DeleteMember(v Value) {
	lz.check()
	if utils.IsNil(lz.Value) {
		return
	}
	lz.Value.DeleteMember(v)
	lz.markModify()
}

func (lz *LazyInstruction) GetAllVariables() map[string]*Variable {
	lz.check()
	if utils.IsNil(lz.Value) {
		return nil
	}
	return lz.Value.GetAllVariables()
}

func (lz *LazyInstruction) GetLastVariable() *Variable {
	lz.check()
	if utils.IsNil(lz.Value) {
		return nil
	}
	return lz.Value.GetLastVariable()
}

func (lz *LazyInstruction) GetMask() []Value {
	lz.check()
	if utils.IsNil(lz.Value) {
		return nil
	}
	return lz.Value.GetMask()
}

func (lz *LazyInstruction) GetMemberPairs() []MemberPair {
	lz.check()
	if utils.IsNil(lz.Value) {
		return nil
	}
	return lz.Value.GetMemberPairs()
}

func (lz *LazyInstruction) GetMembersByExactKey(v Value) []Value {
	lz.check()
	if utils.IsNil(lz.Value) {
		return nil
	}
	return lz.Value.GetMembersByExactKey(v)
}

func (lz *LazyInstruction) GetMembersByKeyString(name string) []Value {
	lz.check()
	if utils.IsNil(lz.Value) {
		return nil
	}
	return lz.Value.GetMembersByKeyString(name)
}

func (lz *LazyInstruction) AddObjectKeyPair(obj, key Value) {
	lz.check()
	if utils.IsNil(lz.Value) {
		return
	}
	lz.Value.AddObjectKeyPair(obj, key)
	lz.markModify()
}

func (lz *LazyInstruction) GetObjectKeyPairs() []ObjectKeyPair {
	lz.check()
	if utils.IsNil(lz.Value) {
		return nil
	}
	return lz.Value.GetObjectKeyPairs()
}

func (lz *LazyInstruction) GetObject() Value {
	lz.check()
	if utils.IsNil(lz.Value) {
		return nil
	}
	return lz.Value.GetObject()
}

func (lz *LazyInstruction) GetKey() Value {
	lz.check()
	if utils.IsNil(lz.Value) {
		return nil
	}
	return lz.Value.GetKey()
}

func (lz *LazyInstruction) GetAllMember() map[Value]Value {
	lz.check()
	if utils.IsNil(lz.Value) {
		return nil
	}
	return lz.Value.GetAllMember()
}

func (lz *LazyInstruction) GetStringMember(key string) (Value, bool) {
	lz.check()
	if utils.IsNil(lz.Value) {
		return nil, false
	}
	return lz.Value.GetStringMember(key)
}

func (lz *LazyInstruction) GetType() Type {
	lz.check()
	if utils.IsNil(lz.Value) {
		return nil
	}
	return lz.Value.GetType()
}

func (lz *LazyInstruction) GetUsers() Users {
	lz.check()
	if utils.IsNil(lz.Value) {
		return Users{}
	}
	return lz.Value.GetUsers()
}

func (lz *LazyInstruction) GetValues() Values {
	lz.check()
	// Return, branch and assertion instructions are users even though
	// they do not produce an SSA result.
	if utils.IsNil(lz.User) {
		return nil
	}
	return lz.User.GetValues()
}

func (lz *LazyInstruction) GetVariable(n string) *Variable {
	lz.check()
	if utils.IsNil(lz.Value) {
		return nil
	}
	lz.variableOnce.Do(func() {
		lz.variable = utils.NewSafeMapWithKey[string, *Variable]()
	})
	v, _ := lz.variable.GetOrLoad(n, func() (*Variable, error) {
		if existing, ok := lz.Value.getAnValue().getVariablesMap().Get(n); ok {
			return existing, nil
		}
		v := newDatabaseVariable(lz.prog.Cache, lz.id, n, lz.programName)
		v.Assign(lz)
		RestoreVariableFinish(v)
		return v, nil
	})
	return v
}

func (lz *LazyInstruction) Masked() bool {
	lz.check()
	if utils.IsNil(lz.Value) {
		return false
	}
	return lz.Value.Masked()
}

func (lz *LazyInstruction) NewError(e ErrorKind, t ErrorTag, msg string) {
	lz.check()
	if utils.IsNil(lz.Value) {
		return
	}
	lz.Value.NewError(e, t, msg)
}

func (lz *LazyInstruction) SetType(t Type) {
	lz.check()
	if utils.IsNil(lz.Value) {
		return
	}
	lz.Value.SetType(t)
	lz.markModify()
}

func (lz *LazyInstruction) ReplaceValue(v1, v2 Value) {
	lz.check()
	if lz.User == nil {
		return
	}
	lz.User.ReplaceValue(v1, v2)
	// Publish the new operands before removing a resolved placeholder.
	lz.markModify()
}

func (lz *LazyInstruction) GetPointer() Values {
	lz.check()
	if utils.IsNil(lz.Value) {
		return nil
	}
	return lz.Value.GetPointer()
}

func (lz *LazyInstruction) AddPointer(v Value) {
	lz.check()
	if utils.IsNil(lz.Value) {
		return
	}
	lz.Value.AddPointer(v)
	lz.markModify()
}
func (lz *LazyInstruction) GetReference() Value {
	lz.check()
	if utils.IsNil(lz.Value) {
		return nil
	}
	return lz.Value.GetReference()
}

func (lz *LazyInstruction) SetReference(v Value) {
	lz.check()
	if utils.IsNil(lz.Value) {
		return
	}
	lz.Value.SetReference(v)
	lz.markModify()
}

func (lz *LazyInstruction) AddOccultation(p Value) {
	lz.check()
	if utils.IsNil(lz.Value) || utils.IsNil(p) {
		return
	}
	lz.Value.AddOccultation(p)
	lz.markModify()
}

func (lz *LazyInstruction) GetOccultation() []Value {
	lz.check()
	if utils.IsNil(lz.Value) {
		return nil
	}
	return lz.Value.GetOccultation()
}

func (lz *LazyInstruction) FlatOccultation() []Value {
	lz.check()
	if utils.IsNil(lz.Value) {
		return nil
	}
	return lz.Value.FlatOccultation()
}

func (lz *LazyInstruction) LazySaveType() {
	lz.check()
	if !utils.IsNil(lz.Value) {
		lz.Value.LazySaveType()
	}
}

func (lz *LazyInstruction) getAnInstruction() *anInstruction {
	lz.check()
	if utils.IsNil(lz.Instruction) {
		return nil
	}
	return lz.Instruction.getAnInstruction()
}

func (lz *LazyInstruction) getAnValue() *anValue {
	lz.check()
	if utils.IsNil(lz.Value) {
		return nil
	}
	return lz.Value.getAnValue()
}
