package lowir2ssa

import (
	"context"
	"fmt"
	"math"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

type cfgEdgeKind uint8

const (
	cfgEdgeJump cfgEdgeKind = iota
	cfgEdgeBranchTaken
	cfgEdgeBranchFallthrough
	cfgEdgeSwitchDefault
	cfgEdgeSwitchCase
)

type cfgTransfer struct {
	From     core.BlockID
	To       core.BlockID
	Slot     int
	Kind     cfgEdgeKind
	SlotInfo core.BranchSlot
}

// functionCFG is the canonical, immutable per-function CFG snapshot built once
// before SSA block creation. It preserves Original untouched while exposing a
// private normalized View (with a unique synthetic preheader P whenever the
// real entry block has any reachable internal incoming edge).
type functionCFG struct {
	Original       core.Function
	View           core.Function
	Entry          core.BlockID
	RealEntry      core.BlockID
	SyntheticEntry bool
	Blocks         []core.BlockID
	Reachable      map[core.BlockID]bool
	Transfers      []cfgTransfer
	Succs          map[core.BlockID][]core.BlockID
	Preds          map[core.BlockID][]core.BlockID
	ParallelEdges  map[[2]core.BlockID]int
	ScanCount      int
	ExtraBlocks    int
	Diagnostics    []core.Diagnostic
}

func allocFreshBlockID(used map[core.BlockID]int) core.BlockID {
	var maxID core.BlockID
	for id := range used {
		if id > maxID {
			maxID = id
		}
	}
	if maxID < math.MaxUint64 {
		cand := maxID + 1
		if cand != 0 {
			if _, exists := used[cand]; !exists {
				return cand
			}
		}
	}
	for cand := core.BlockID(1); cand != 0; cand++ {
		if _, exists := used[cand]; !exists {
			return cand
		}
	}
	return 0
}

func extractBlockTransfers(block core.Block, known map[core.BlockID]int) []cfgTransfer {
	for _, inst := range block.Instructions {
		switch inst.Kind {
		case core.OpJump:
			if len(inst.Targets) == 1 {
				if _, ok := known[inst.Targets[0]]; ok {
					return []cfgTransfer{{
						From:     block.ID,
						To:       inst.Targets[0],
						Slot:     0,
						Kind:     cfgEdgeJump,
						SlotInfo: core.LocalBranchSlot(inst.Targets[0]),
					}}
				}
			}
			var addr uint64
			if len(inst.Operands) > 0 && len(inst.Operands[0].Literal) > 0 {
				addr = core.DecodeLiteralUint64(inst.Operands[0].Literal)
			}
			return []cfgTransfer{{
				From:     block.ID,
				To:       0,
				Slot:     0,
				Kind:     cfgEdgeJump,
				SlotInfo: core.ExternalBranchSlot(addr, ""),
			}}
		case core.OpBranch:
			slots := inst.ResolveBranchSlots()
			out := make([]cfgTransfer, 0, 2)
			kinds := [2]cfgEdgeKind{cfgEdgeBranchTaken, cfgEdgeBranchFallthrough}
			for i := 0; i < 2; i++ {
				slot := slots[i]
				var to core.BlockID
				if slot.Kind == core.BranchSlotLocal {
					if _, ok := known[slot.Block]; ok {
						to = slot.Block
					}
				}
				out = append(out, cfgTransfer{
					From:     block.ID,
					To:       to,
					Slot:     i,
					Kind:     kinds[i],
					SlotInfo: slot,
				})
			}
			return out
		case core.OpSwitch:
			out := make([]cfgTransfer, 0, len(inst.Targets))
			for i, tid := range inst.Targets {
				kind := cfgEdgeSwitchCase
				if i == 0 {
					kind = cfgEdgeSwitchDefault
				}
				var to core.BlockID
				var slot core.BranchSlot
				if _, ok := known[tid]; ok {
					to = tid
					slot = core.LocalBranchSlot(tid)
				} else {
					slot = core.UnresolvedBranchSlot("missing-switch-target", 0)
				}
				out = append(out, cfgTransfer{
					From:     block.ID,
					To:       to,
					Slot:     i,
					Kind:     kind,
					SlotInfo: slot,
				})
			}
			return out
		case core.OpReturn, core.OpTrap:
			return nil
		}
	}
	return nil
}

// buildFunctionCFG constructs the canonical private CFG view for function
// without mutating function or any of its slices.
func buildFunctionCFG(ctx context.Context, function core.Function) *functionCFG {
	g := &functionCFG{
		Original:      function,
		Reachable:     make(map[core.BlockID]bool, len(function.Blocks)+1),
		Succs:         make(map[core.BlockID][]core.BlockID, len(function.Blocks)+1),
		Preds:         make(map[core.BlockID][]core.BlockID, len(function.Blocks)+1),
		ParallelEdges: make(map[[2]core.BlockID]int, len(function.Blocks)*2),
	}
	if len(function.Blocks) == 0 {
		g.View = function
		return g
	}

	origIndex := make(map[core.BlockID]int, len(function.Blocks))
	for i, b := range function.Blocks {
		origIndex[b.ID] = i
	}
	g.ScanCount++

	realEntry := function.Blocks[0].ID
	g.RealEntry = realEntry

	// Step 1: linear reachability scan from realEntry over internal transfers.
	g.Reachable[realEntry] = true
	queue := []core.BlockID{realEntry}
	hasIncomingToEntry := false
	for head := 0; head < len(queue); head++ {
		if head&255 == 0 && ctx != nil && ctx.Err() != nil {
			break
		}
		bid := queue[head]
		b := function.Blocks[origIndex[bid]]
		for _, tr := range extractBlockTransfers(b, origIndex) {
			if tr.To == 0 {
				continue
			}
			if tr.To == realEntry {
				hasIncomingToEntry = true
			}
			if !g.Reachable[tr.To] {
				g.Reachable[tr.To] = true
				queue = append(queue, tr.To)
			}
		}
	}
	g.ScanCount++

	// Step 2: build private normalized view (never mutating Original.Blocks).
	viewBlocks := make([]core.Block, 0, len(g.Reachable)+1)
	if hasIncomingToEntry {
		preID := allocFreshBlockID(origIndex)
		if preID != 0 {
			g.Entry = preID
			g.SyntheticEntry = true
			g.ExtraBlocks = 1
			g.Reachable[preID] = true
			viewBlocks = append(viewBlocks, core.Block{
				ID:      preID,
				Address: function.Blocks[0].Address,
				Instructions: []core.Instruction{{
					Kind:    core.OpJump,
					Targets: []core.BlockID{realEntry},
					Address: function.Blocks[0].Address,
				}},
			})
		} else {
			g.Entry = realEntry
			g.Diagnostics = append(g.Diagnostics, core.Diagnostic{
				Code:    "lowir2ssa-entry-id-exhausted",
				Message: fmt.Sprintf("could not allocate synthetic preheader ID for entry b%d", realEntry),
			})
		}
	} else {
		g.Entry = realEntry
	}

	hasUnreachable := len(g.Reachable) < len(function.Blocks)+g.ExtraBlocks
	for _, b := range function.Blocks {
		if !g.Reachable[b.ID] {
			continue
		}
		if hasUnreachable {
			b = pruneUnreachablePhiInputs(b, origIndex, g.Reachable)
		}
		viewBlocks = append(viewBlocks, b)
	}

	g.View = function
	g.View.Blocks = viewBlocks

	// Step 3: freeze topology and expected predecessor identities on View.
	viewIndex := make(map[core.BlockID]int, len(viewBlocks))
	g.Blocks = make([]core.BlockID, len(viewBlocks))
	for i, b := range viewBlocks {
		viewIndex[b.ID] = i
		g.Blocks[i] = b.ID
	}
	for _, b := range viewBlocks {
		transfers := extractBlockTransfers(b, viewIndex)
		g.Transfers = append(g.Transfers, transfers...)
		for _, tr := range transfers {
			if tr.To == 0 {
				continue
			}
			pair := [2]core.BlockID{b.ID, tr.To}
			g.ParallelEdges[pair]++
			if g.ParallelEdges[pair] == 1 {
				g.Succs[b.ID] = append(g.Succs[b.ID], tr.To)
				g.Preds[tr.To] = append(g.Preds[tr.To], b.ID)
			}
		}
	}
	g.ScanCount++
	return g
}

// pruneUnreachablePhiInputs copies block instructions on demand and removes
// labeled OpPhi entries whose predecessor block existed in the function but is
// unreachable. Foreign block IDs not present in the function are preserved so
// PHI validation reports them explicitly.
func pruneUnreachablePhiInputs(block core.Block, origIndex map[core.BlockID]int, reachable map[core.BlockID]bool) core.Block {
	var copied []core.Instruction
	for i, inst := range block.Instructions {
		if inst.Kind != core.OpPhi || len(inst.Targets) == 0 || len(inst.Targets) != len(inst.Operands) {
			continue
		}
		needPrune := false
		for _, pred := range inst.Targets {
			if _, inFunc := origIndex[pred]; inFunc && !reachable[pred] {
				needPrune = true
				break
			}
		}
		if !needPrune {
			continue
		}
		if copied == nil {
			copied = append([]core.Instruction(nil), block.Instructions...)
		}
		newTargets := make([]core.BlockID, 0, len(inst.Targets))
		newOps := make([]core.Operand, 0, len(inst.Operands))
		for k, pred := range inst.Targets {
			if _, inFunc := origIndex[pred]; inFunc && !reachable[pred] {
				continue
			}
			newTargets = append(newTargets, pred)
			newOps = append(newOps, inst.Operands[k])
		}
		copied[i].Targets = newTargets
		copied[i].Operands = newOps
	}
	if copied != nil {
		block.Instructions = copied
	}
	return block
}

// verifyActualPreds verifies that emitted SSA blocks have unique, reciprocal
// internal predecessors matching the frozen canonical CFG snapshot.
func (g *functionCFG) verifyActualPreds(blocks map[core.BlockID]*ssa.BasicBlock, lowirBySSA map[int64]core.BlockID) error {
	if g == nil {
		return nil
	}
	for _, bid := range g.Blocks {
		sb := blocks[bid]
		if sb == nil {
			return fmt.Errorf("missing SSA block for b%d", bid)
		}
		seen := make(map[core.BlockID]bool, len(sb.Preds))
		for _, sp := range sb.Preds {
			predID := lowirBySSA[sp]
			if predID == 0 {
				return fmt.Errorf("block b%d has unmapped SSA predecessor %d", bid, sp)
			}
			if seen[predID] {
				return fmt.Errorf("block b%d has duplicate SSA predecessor b%d", bid, predID)
			}
			seen[predID] = true
		}
		expected := g.Preds[bid]
		if len(seen) != len(expected) {
			return fmt.Errorf("block b%d pred count mismatch: got %d, expected %d", bid, len(seen), len(expected))
		}
		for _, ep := range expected {
			if !seen[ep] {
				return fmt.Errorf("block b%d missing expected predecessor b%d", bid, ep)
			}
		}
	}
	return nil
}
