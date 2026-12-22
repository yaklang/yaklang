package compiler

import (
	"context"
	"fmt"
	"maps"
	"sort"
	"strings"

	"github.com/yaklang/go-llvm"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssa2llvm/obfuscation"
	"github.com/yaklang/yaklang/common/yak/ssa2llvm/runtime/abi"
	"github.com/yaklang/yaklang/common/yak/ssa2llvm/types"
)

// Compiler holds the LLVM context and state for compiling a YakSSA program.
type Compiler struct {
	Ctx     context.Context
	LLVMCtx llvm.Context
	Mod     llvm.Module
	Builder llvm.Builder

	// sideEffectInProgress tracks the side effects currently being lowered so
	// a re-entrant read through the cross-function hook cannot loop.
	sideEffectInProgress map[int64]struct{}

	// dynamicMemberReadInFlight breaks cycles where a member's key resolves
	// back to the same member. Member-call propagation can leave a loop
	// variable paired with itself as the key; evaluating that key would
	// re-enter this same read forever.
	dynamicMemberReadInFlight map[int64]struct{}

	// Values maps YakSSA Value IDs to LLVM Values.
	// This is critical because YakSSA uses int64 IDs for all SSA values.
	Values map[int64]llvm.Value

	// Blocks maps YakSSA BasicBlock IDs to LLVM BasicBlocks. A split
	// (assert, checked div, drop-error) rebinds this to the continuation
	// that receives the rest of the block.
	Blocks map[int64]llvm.BasicBlock

	// blockEntries keeps the LLVM block created for each SSA block. Edges
	// from other blocks enter here, not the continuation Blocks may hold.
	blockEntries map[int64]llvm.BasicBlock

	// Funcs maps YakSSA Function IDs to LLVM function values.
	Funcs map[int64]llvm.Value

	// Program is the YakSSA program being compiled.
	Program *ssa.Program

	TypeConverter *types.TypeConverter

	// ExternBindings maps source-level function names to runtime symbols/signatures.
	ExternBindings map[string]ExternBinding

	// InstrTags carries obfuscator-owned instruction tags emitted during SSA
	// rewriting. The compiler uses them to recognize synthetic operations without
	// extending the SSA package schema.
	InstrTags map[int64]string

	// functionWrappers maps function name → obfuscation.FunctionWrapper info.
	// When set, CompileFunction emits a runtime wrapper instead of
	// compiling the SSA function body.
	functionWrappers map[string]*obfuscation.FunctionWrapper

	// runtimeSym maps canonical runtime symbol → link symbol (linkprep).
	runtimeSym map[string]string

	// yaklibDeps tracks module.method pairs that were actually lowered to
	// runtime yaklib dispatch. It drives pruned runtime source generation.
	yaklibDeps map[string]map[string]struct{}

	// runtimeDispatchDeps tracks dispatch-table entries that must be present in
	// optional pruned runtime files.
	runtimeDispatchDeps map[abi.FuncID]struct{}

	initialMemberValueIDs      map[int64]struct{}
	initializingMemberValueIDs map[int64]int
	initializingMemberDepth    int
	emittedMemberVariableSets  map[string]struct{}
	materializingCallableIDs   map[int64]int

	// extraCaptureCache memoizes free values a closure must carry for nested
	// functions that the closure body itself never names.
	extraCaptureCache     map[int64][]extraCapture
	extraCaptureComputing map[int64]bool

	// capturedFunctionIDs records functions that had free values before an
	// obfuscator merged other functions into them. The merged function's
	// FreeValues map is no longer a reliable signal for the entry wrapper.
	capturedFunctionIDs map[int64]struct{}

	function *functionCompileContext
}

type CompilerOption func(*Compiler)

func WithExternBindings(custom map[string]ExternBinding) CompilerOption {
	return func(c *Compiler) {
		if len(custom) == 0 {
			return
		}
		c.ExternBindings = mergeExternBindings(c.ExternBindings, custom)
	}
}

func WithInstructionTags(tags map[int64]string) CompilerOption {
	return func(c *Compiler) {
		if len(tags) == 0 {
			return
		}
		c.InstrTags = make(map[int64]string, len(tags))
		for id, tag := range tags {
			c.InstrTags[id] = tag
		}
	}
}

// WithFunctionWrappers sets the generic runtime-wrapper map. Functions listed
// here will have their bodies replaced with runtime invoke stubs.
func WithFunctionWrappers(wrappers map[string]*obfuscation.FunctionWrapper) CompilerOption {
	return func(c *Compiler) {
		if len(wrappers) == 0 {
			return
		}
		c.functionWrappers = wrappers
	}
}

// WithRuntimeSymManifest sets per-build names for runtime symbols (linkprep).
func WithRuntimeSymManifest(m map[string]string) CompilerOption {
	return func(c *Compiler) {
		if len(m) == 0 {
			return
		}
		c.runtimeSym = maps.Clone(m)
	}
}

func (c *Compiler) runtimeSymName(canonical string) string {
	if c == nil || len(c.runtimeSym) == 0 {
		return canonical
	}
	if v, ok := c.runtimeSym[canonical]; ok && v != "" {
		return v
	}
	return canonical
}

// NewCompiler initializes a new Compiler instance.
func WithCapturedFunctionIDs(ids map[int64]struct{}) CompilerOption {
	return func(c *Compiler) {
		if len(ids) == 0 {
			return
		}
		c.capturedFunctionIDs = make(map[int64]struct{}, len(ids))
		for id := range ids {
			c.capturedFunctionIDs[id] = struct{}{}
		}
	}
}

func NewCompiler(ctx context.Context, prog *ssa.Program, opts ...CompilerOption) *Compiler {
	c := llvm.NewContext()
	comp := &Compiler{
		Ctx:                       ctx,
		LLVMCtx:                   c,
		Mod:                       c.NewModule(prog.Name),
		Builder:                   c.NewBuilder(),
		Values:                    make(map[int64]llvm.Value),
		Blocks:                    make(map[int64]llvm.BasicBlock),
		blockEntries:              make(map[int64]llvm.BasicBlock),
		Funcs:                     make(map[int64]llvm.Value),
		Program:                   prog,
		TypeConverter:             types.NewTypeConverter(c),
		ExternBindings:            cloneExternBindings(defaultExternBindings),
		yaklibDeps:                make(map[string]map[string]struct{}),
		runtimeDispatchDeps:       make(map[abi.FuncID]struct{}),
		initialMemberValueIDs:     make(map[int64]struct{}),
		emittedMemberVariableSets: make(map[string]struct{}),
		materializingCallableIDs:  make(map[int64]int),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(comp)
		}
	}
	return comp
}

func (c *Compiler) recordYaklibDependency(module, method string) {
	module = strings.TrimSpace(module)
	method = strings.TrimSpace(method)
	if c == nil || method == "" {
		return
	}
	if c.yaklibDeps == nil {
		c.yaklibDeps = make(map[string]map[string]struct{})
	}
	methods := c.yaklibDeps[module]
	if methods == nil {
		methods = make(map[string]struct{})
		c.yaklibDeps[module] = methods
	}
	methods[method] = struct{}{}
}

func (c *Compiler) recordRuntimeDispatchDependency(id abi.FuncID) {
	if c == nil || id == 0 {
		return
	}
	if c.runtimeDispatchDeps == nil {
		c.runtimeDispatchDeps = make(map[abi.FuncID]struct{})
	}
	c.runtimeDispatchDeps[id] = struct{}{}
}

func (c *Compiler) YaklibDependencies() map[string][]string {
	out := make(map[string][]string)
	if c == nil || len(c.yaklibDeps) == 0 {
		return out
	}
	for module, methods := range c.yaklibDeps {
		list := make([]string, 0, len(methods))
		for method := range methods {
			list = append(list, method)
		}
		sort.Strings(list)
		out[module] = list
	}
	return out
}

func (c *Compiler) RuntimeDispatchDependencies() []abi.FuncID {
	if c == nil || len(c.runtimeDispatchDeps) == 0 {
		return nil
	}
	out := make([]abi.FuncID, 0, len(c.runtimeDispatchDeps))
	for id := range c.runtimeDispatchDeps {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Dispose releases LLVM resources.
func (c *Compiler) Dispose() {
	c.Builder.Dispose()
	c.Mod.Dispose()
	c.LLVMCtx.Dispose()
}

// Compile (placeholder for future phases)
// currently just returns the module string for verification
// Compile iterates over all functions in the SSA program and compiles them to LLVM IR.
func (c *Compiler) Compile() error {
	var err error
	// Iterate over all functions in the program
	c.Program.EachFunction(func(fn *ssa.Function) {
		if err != nil {
			return
		}
		// Skip declaring external functions again if they serve as intrinsics
		// defined elsewhere, or handle them appropriately.
		// For now, assume all functions in SSA need compilation or declaration.

		// Compile the function
		if checkErr := c.CompileFunction(fn); checkErr != nil {
			err = fmt.Errorf("failed to compile function %s: %w", fn.GetName(), checkErr)
		}
	})
	return err
}

// catchTarget returns the finally/done target for a catch body block.
func (c *Compiler) catchTarget(blockID int64) (int64, bool) {
	if c == nil || c.function == nil || c.function.catchTargetByBlock == nil || blockID <= 0 {
		return 0, false
	}
	targetID, ok := c.function.catchTargetByBlock[blockID]
	return targetID, ok && targetID > 0
}

// CompileFunction compiles a single YakSSA function to LLVM IR.
func (c *Compiler) CompileFunction(fn *ssa.Function) error {
	// Check if this function is owned by an obfuscation runtime wrapper.
	if w, ok := c.functionWrappers[fn.GetName()]; ok && w != nil {
		return c.compileWrappedFunction(fn, w)
	}

	c.function = newFunctionCompileContext(fn)
	c.Values = make(map[int64]llvm.Value)
	c.Blocks = make(map[int64]llvm.BasicBlock)
	defer func() {
		c.function = nil
	}()
	// 1. Get or declare LLVM function with a stable unique symbol name.
	llvmFn, _ := c.getOrDeclareLLVMFunction(fn)
	c.function.llvmFn = llvmFn
	if err := c.prepareErrorHandling(fn); err != nil {
		return err
	}
	c.function.switchHandlers = collectSwitchHandlers(fn)

	// 2. Register the InvokeContext parameter.
	if llvmFn.ParamsCount() < 1 {
		return fmt.Errorf("missing invoke context parameter for function %s", fn.GetName())
	}
	ctxParam := llvmFn.Param(0)
	ctxParam.SetName(fmt.Sprintf("ctx_%d", fn.GetId()))
	c.function.invokeCtx = ctxParam

	// 3. Pre-create all BasicBlocks
	// LLVM IR requires jump targets to exist, so we create them first.
	for _, blockID := range collectFunctionBlockIDs(fn) {
		if _, ok := c.Blocks[blockID]; ok {
			continue
		}
		bb := c.LLVMCtx.AddBasicBlock(llvmFn, fmt.Sprintf("bb_%d", blockID))
		c.Blocks[blockID] = bb
		c.blockEntries[blockID] = bb
	}
	// Add the unified return block last so the real entry block remains first.
	if fn.DeferBlock > 0 {
		c.function.returnBlock = c.LLVMCtx.AddBasicBlock(llvmFn, fmt.Sprintf("yak_ret_%d", fn.GetId()))
	}
	if entryBB, ok := c.Blocks[fn.EnterBlock]; ok && !entryBB.IsNil() {
		c.function.entryBlock = entryBB
	}

	// 3b. Pre-create all Phi nodes before compiling any block instructions.
	// Other blocks may reference phis before their defining block is visited.
	for _, blockID := range collectFunctionBlockIDs(fn) {
		val, ok := fn.GetValueById(blockID)
		if !ok {
			continue
		}
		blockObj, ok := val.(*ssa.BasicBlock)
		if !ok || blockObj == nil {
			continue
		}
		bb, ok := c.Blocks[blockID]
		if !ok {
			continue
		}
		c.Builder.SetInsertPointAtEnd(bb)
		for _, phiID := range blockObj.Phis {
			phiVal, ok := fn.GetValueById(phiID)
			if !ok {
				continue
			}
			if inst, ok := phiVal.(ssa.Instruction); ok && inst.IsLazy() {
				if self := inst.Self(); self != nil {
					if materialized, ok := self.(ssa.Value); ok && materialized != nil {
						phiVal = materialized
					}
				}
			}
			if phi, ok := phiVal.(*ssa.Phi); ok {
				if err := c.compilePhi(phi); err != nil {
					return err
				}
			}
		}
	}

	if err := c.prepareDeferGuards(fn); err != nil {
		return err
	}
	if err := c.prepareEntryCaptureCells(fn); err != nil {
		return err
	}
	c.buildFoldedMemberWrites(fn)

	// 4. Compile Instructions in each Block
	for _, blockID := range orderBlocksForCompile(fn) {
		bb, ok := c.Blocks[blockID]
		if !ok {
			return fmt.Errorf("block %d not found", blockID)
		}
		c.Builder.SetInsertPointAtEnd(bb)
		if c.function != nil {
			c.function.activeBlockID = blockID
		}

		// Get Block object from function
		val, ok := fn.GetValueById(blockID)
		if !ok {
			return fmt.Errorf("block value %d not found in function", blockID)
		}

		blockObj, ok := val.(*ssa.BasicBlock)
		if !ok {
			return fmt.Errorf("value %d is not a BasicBlock", blockID)
		}

		// First, phi nodes were pre-created in a function-wide pass.
		if blockID == fn.EnterBlock {
			if err := c.bindParamsFromContext(fn); err != nil {
				return err
			}
		}
		if c.function != nil {
			c.armDeferGuards(c.function.deferArmAtStart[blockID])
		}
		// Catch variables keep the panic value from entry. recover() clears the
		// live word, and a later read of the catch variable must still see it.
		if err := c.snapshotCatchExceptions(blockID); err != nil {
			return err
		}

		catchTargetID, isCatchBody := c.catchTarget(blockID)

		// Then compile regular instructions
		hasTerminator := false
		for _, instID := range blockObj.Insts {
			instVal, ok := fn.GetInstructionById(instID)
			if !ok || instVal == nil {
				continue
			}
			if _, isSideEffect := instVal.(*ssa.SideEffect); !isSideEffect && instVal.IsLazy() {
				instVal = instVal.Self()
			}
			if instVal == nil {
				continue
			}
			inst := instVal
			if c.instructionRunsInDeferBlock(fn, blockID, inst) {
				if c.function != nil {
					c.armDeferGuards(c.function.deferArmAfter[instID])
				}
				continue
			}
			isTerminator := false
			switch inst.(type) {
			case *ssa.Return, *ssa.Jump, *ssa.If, *ssa.Loop, *ssa.Switch, *ssa.Panic:
				isTerminator = true
			}

			if isTerminator {
				if isCatchBody {
					// A catch handler consumes the panic when it exits normally.
					// #5720 emits an explicit terminator (jump to finally/done)
					// instead of leaving the catch block unterminated, so the
					// old fallback clear below no longer runs. Keep re-panics
					// set so they still propagate.
					if _, rethrow := inst.(*ssa.Panic); !rethrow {
						if err := c.clearContextPanic(); err != nil {
							return err
						}
					}
				}
				if err := c.emitFoldedMemberWritesForBlock(fn, blockID, inst); err != nil {
					return err
				}
			}
			if err := c.compileInstWithDeferGuard(fn, inst); err != nil {
				return err
			}
			if c.function != nil {
				c.armDeferGuards(c.function.deferArmAfter[instID])
			}
			if isTerminator {
				hasTerminator = true
				break
			}
			// A non-terminator instruction may still terminate its block
			// (e.g. die/fail lowered to a context-panic branch). Stop so
			// trailing dead instructions (the next Jump) are not emitted
			// after the terminator.
			if bb, ok := c.Blocks[blockID]; ok && !bb.IsNil() && c.blockHasTerminator(bb) {
				hasTerminator = true
				break
			}
		}

		// Add terminator based on block structure if not already present
		if !hasTerminator {
			var writeCtx ssa.Instruction
			for i := len(blockObj.Insts) - 1; i >= 0; i-- {
				if v, ok := fn.GetInstructionById(blockObj.Insts[i]); ok && v != nil {
					writeCtx = v
					break
				}
			}
			if writeCtx != nil {
				if err := c.emitFoldedMemberWritesForBlock(fn, blockID, writeCtx); err != nil {
					return err
				}
			}
			// Defer block always falls through to the unified return.
			if fn.DeferBlock > 0 && blockID == fn.DeferBlock && !c.function.returnBlock.IsNil() {
				c.Builder.CreateBr(c.function.returnBlock)
				hasTerminator = true
			}
		}
		if !hasTerminator && isCatchBody {
			targetBB, ok := c.ssaBlockEntry(catchTargetID)
			if !ok {
				return fmt.Errorf("catch target block %d not found", catchTargetID)
			}
			if err := c.clearContextPanic(); err != nil {
				return err
			}
			c.Builder.CreateBr(targetBB)
			hasTerminator = true
		}
		if !hasTerminator {
			if len(blockObj.Succs) == 2 {
				var condID int64 = -1
				for i := len(blockObj.Insts) - 1; i >= 0; i-- {
					instVal, ok := fn.GetValueById(blockObj.Insts[i])
					if !ok {
						continue
					}
					if binOp, ok := instVal.(*ssa.BinOp); ok {
						if binOp.Op == ssa.OpGt || binOp.Op == ssa.OpLt ||
							binOp.Op == ssa.OpGtEq || binOp.Op == ssa.OpLtEq ||
							binOp.Op == ssa.OpEq || binOp.Op == ssa.OpNotEq {
							condID = blockObj.Insts[i]
							break
						}
					}
				}

				if condID != -1 {
					var contextInst ssa.Instruction
					if condInst, ok := fn.GetInstructionById(condID); ok {
						contextInst = condInst
					}
					condVal, err := c.getValue(contextInst, condID)
					if err != nil {
						return err
					}
					condVal = c.coerceToI1(condVal, "if_cond")
					trueBlock, _ := c.ssaBlockEntry(blockObj.Succs[0])
					falseBlock, _ := c.ssaBlockEntry(blockObj.Succs[1])
					c.Builder.CreateCondBr(condVal, trueBlock, falseBlock)
					hasTerminator = true
				}
			} else if len(blockObj.Succs) == 1 {
				targetBlock, _ := c.ssaBlockEntry(blockObj.Succs[0])
				c.Builder.CreateBr(targetBlock)
				hasTerminator = true
			}

			if !hasTerminator {
				if err := c.emitImplicitFunctionExit(fn); err != nil {
					return err
				}
			}
		}
		if err := c.ensureBasicBlockTerminator(bb, fn); err != nil {
			return err
		}
		if c.function != nil {
			c.function.compiledBlocks[blockID] = struct{}{}
			c.function.activeBlockID = 0
		}
	}

	// 6. Resolve Phis (Pass 2)
	for _, blockID := range collectFunctionBlockIDs(fn) {
		val, ok := fn.GetValueById(blockID)
		if !ok {
			return fmt.Errorf("pass 2: block value %d not found", blockID)
		}
		blockObj, ok := val.(*ssa.BasicBlock)
		if !ok {
			return fmt.Errorf("pass 2: value %d is not a BasicBlock", blockID)
		}

		for _, phiID := range blockObj.Phis {
			phiVal, ok := fn.GetValueById(phiID)
			if !ok {
				continue
			}
			if phi, ok := phiVal.(*ssa.Phi); ok {
				if err := c.resolvePhi(phi); err != nil {
					return err
				}
			}
		}
	}

	if err := c.ensureAllBlockTerminators(fn); err != nil {
		return err
	}

	if fn.DeferBlock > 0 && !c.function.returnBlock.IsNil() {
		c.Builder.SetInsertPointAtEnd(c.function.returnBlock)
		c.Builder.CreateRetVoid()
	}

	return nil
}

// compileWrappedFunction emits a minimal LLVM stub that delegates to an
// obfuscator-owned runtime entrypoint. The original function body is not
// compiled.
func (c *Compiler) compileWrappedFunction(fn *ssa.Function, w *obfuscation.FunctionWrapper) error {
	llvmFn, _ := c.getOrDeclareLLVMFunction(fn)
	entry := c.LLVMCtx.AddBasicBlock(llvmFn, "entry")
	c.Builder.SetInsertPointAtEnd(entry)

	if llvmFn.ParamsCount() < 1 {
		return fmt.Errorf("compileWrappedFunction: missing invoke context parameter for function %s", fn.GetName())
	}
	ctxParam := llvmFn.Param(0)
	ctxParam.SetName(fmt.Sprintf("ctx_%d", fn.GetId()))

	i8Ptr := llvm.PointerType(c.LLVMCtx.Int8Type(), 0)
	argTypes := make([]llvm.Type, 0, 1+len(w.Payload))
	argTypes = append(argTypes, i8Ptr)
	for range w.Payload {
		argTypes = append(argTypes, i8Ptr)
	}
	fnType := llvm.FunctionType(c.LLVMCtx.VoidType(), argTypes, false)
	runtimeFn := c.Mod.NamedFunction(w.RuntimeSymbol)
	if runtimeFn.IsNil() {
		runtimeFn = llvm.AddFunction(c.Mod, w.RuntimeSymbol, fnType)
	}

	callArgs := make([]llvm.Value, 0, 1+len(w.Payload))
	callArgs = append(callArgs, ctxParam)
	for idx, payload := range w.Payload {
		symbolName := fmt.Sprintf("yak_%s_payload_%s_%d", w.Owner, w.FuncName, idx)
		callArgs = append(callArgs, c.Builder.CreateGlobalStringPtr(payload, symbolName))
	}
	c.Builder.CreateCall(fnType, runtimeFn, callArgs, "")
	c.Builder.CreateRetVoid()
	return nil
}
