package lowir2ssa

import (
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// Stage identifies an observable boundary inside the LowIR -> SSA pipeline.
// It is used by staged differential tests to pinpoint the first diverging stage.
type Stage string

const (
	StageInitialLowIR   Stage = "initial_lowir"
	StageAfterPass      Stage = "after_pass"
	StageBeforeBackfill Stage = "before_backfill"
	StageAfterBackfill  Stage = "after_backfill"
	StageAfterFinish    Stage = "after_finish"
)

// PhiSnapshot captures one SSA Phi node's predecessor/edge alignment at a stage
// boundary without depending on global SSA text formatting.
type PhiSnapshot struct {
	Name    string
	BlockID core.BlockID
	Address uint64
	Preds   []core.BlockID
	Edges   []int64
}

// BlockCFGSnapshot captures one SSA basic block's CFG edges keyed by LowIR
// block identity and machine address.
type BlockCFGSnapshot struct {
	SSABlockID int64
	LowIRBlock core.BlockID
	Address    uint64
	Preds      []core.BlockID
	Succs      []core.BlockID
	Phis       []PhiSnapshot
}

// StageSnapshot records a pipeline boundary for differential inspection.
type StageSnapshot struct {
	Stage        Stage
	PassName     string
	FunctionName string
	Address      uint64
	LowIR        *core.Function
	SSAFunction  *ssa.Function
	Machine      *ssamachine.Machine
	Blocks       []BlockCFGSnapshot
	BlockOrder   []core.BlockID
	BlockBySSA   map[int64]core.BlockID
	BlockAddr    map[core.BlockID]uint64
	LoopHeaders  map[core.BlockID]bool
	BackEdges    map[[2]core.BlockID]bool
	Diagnostics  []core.Diagnostic
}

// StageObserver receives snapshots at each LowIR -> SSA stage boundary when
// configured via WithStageObserver. Production callers leave it nil.
type StageObserver func(StageSnapshot)

// WithStageObserver installs a test-only stage observer callback. When unset,
// the conversion fast path performs no snapshot allocations.
func WithStageObserver(observer StageObserver) Option {
	return func(options *Options) {
		options.StageObserver = observer
	}
}

func cloneLowIRFunction(fn core.Function) *core.Function {
	cp := fn
	cp.Blocks = make([]core.Block, len(fn.Blocks))
	for i, b := range fn.Blocks {
		nb := b
		nb.Instructions = make([]core.Instruction, len(b.Instructions))
		for j, ins := range b.Instructions {
			ni := ins
			if len(ins.Operands) > 0 {
				ni.Operands = make([]core.Operand, len(ins.Operands))
				for k, op := range ins.Operands {
					if len(op.Literal) > 0 {
						op.Literal = append([]byte(nil), op.Literal...)
					}
					ni.Operands[k] = op
				}
			}
			if len(ins.Results) > 0 {
				ni.Results = append([]core.Value(nil), ins.Results...)
			}
			if len(ins.Targets) > 0 {
				ni.Targets = append([]core.BlockID(nil), ins.Targets...)
			}
			if len(ins.BranchSlots) > 0 {
				ni.BranchSlots = append([]core.BranchSlot(nil), ins.BranchSlots...)
			}
			if len(ins.Bytes) > 0 {
				ni.Bytes = append([]byte(nil), ins.Bytes...)
			}
			nb.Instructions[j] = ni
		}
		cp.Blocks[i] = nb
	}
	return &cp
}

func (c *converter) emitStageSnapshot(stage Stage, passName string, fn core.Function) {
	if c.stageObserver == nil {
		return
	}
	snap := StageSnapshot{
		Stage:        stage,
		PassName:     passName,
		FunctionName: functionName(fn),
		Address:      fn.Address,
		Diagnostics:  append([]core.Diagnostic(nil), c.diagnostics...),
	}
	if stage == StageInitialLowIR || stage == StageAfterPass {
		snap.LowIR = cloneLowIRFunction(fn)
		c.stageObserver(snap)
		return
	}
	snap.SSAFunction = c.function
	snap.Machine = c.machine
	snap.BlockOrder = append([]core.BlockID(nil), c.blockOrder...)
	snap.BlockBySSA = make(map[int64]core.BlockID, len(c.lowirBySSA))
	for k, v := range c.lowirBySSA {
		snap.BlockBySSA[k] = v
	}
	snap.BlockAddr = make(map[core.BlockID]uint64, len(fn.Blocks))
	for _, b := range fn.Blocks {
		snap.BlockAddr[b.ID] = b.Address
	}
	snap.LoopHeaders = make(map[core.BlockID]bool, len(c.loopHeaders))
	for k, v := range c.loopHeaders {
		if v {
			snap.LoopHeaders[k] = true
		}
	}
	if c.loops != nil && len(c.loops.BackEdges) > 0 {
		snap.BackEdges = make(map[[2]core.BlockID]bool, len(c.loops.BackEdges))
		for k, v := range c.loops.BackEdges {
			if v {
				snap.BackEdges[k] = true
			}
		}
	}
	if c.function != nil {
		snap.Blocks = make([]BlockCFGSnapshot, 0, len(c.function.Blocks))
		for _, ssaBid := range c.function.Blocks {
			blk, ok := c.function.GetBasicBlockByID(ssaBid)
			if !ok || blk == nil {
				continue
			}
			lid := c.lowirBySSA[ssaBid]
			bSnap := BlockCFGSnapshot{
				SSABlockID: ssaBid,
				LowIRBlock: lid,
				Address:    snap.BlockAddr[lid],
				Preds:      make([]core.BlockID, 0, len(blk.Preds)),
				Succs:      make([]core.BlockID, 0, len(blk.Succs)),
			}
			for _, pid := range blk.Preds {
				bSnap.Preds = append(bSnap.Preds, c.lowirBySSA[pid])
			}
			for _, sid := range blk.Succs {
				bSnap.Succs = append(bSnap.Succs, c.lowirBySSA[sid])
			}
			for _, phiID := range blk.Phis {
				inst, ok := c.function.GetInstructionById(phiID)
				if !ok || inst == nil {
					continue
				}
				phi, ok := ssa.ToPhi(inst)
				if !ok || phi == nil {
					continue
				}
				bSnap.Phis = append(bSnap.Phis, PhiSnapshot{
					Name:    phi.GetName(),
					BlockID: lid,
					Address: snap.BlockAddr[lid],
					Preds:   append([]core.BlockID(nil), bSnap.Preds...),
					Edges:   append([]int64(nil), phi.Edge...),
				})
			}
			snap.Blocks = append(snap.Blocks, bSnap)
		}
	}
	c.stageObserver(snap)
}
