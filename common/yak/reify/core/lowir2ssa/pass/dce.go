package pass

import (
	"strings"
	"sync/atomic"

	"github.com/yaklang/yaklang/common/yak/reify/core"
)

var useWorklistDCE atomic.Bool
var activeDCEStats atomic.Pointer[DCEStats]

func init() {
	useWorklistDCE.Store(true)
}

// SetUseWorklistDCE toggles PERF-04B worklist change-driven flag liveness and
// def-use deletion vs the legacy full-scan fixed point, returning the prior setting.
func SetUseWorklistDCE(enabled bool) bool {
	return useWorklistDCE.Swap(enabled)
}

// DCEStats records visit and deletion counters for PERF-04B verification.
type DCEStats struct {
	LivenessBlockVisits int
	DeleteQueuePops     int
	OperandDecrements   int
	Removed             int
}

func setDCEStatsHook(s *DCEStats) *DCEStats {
	return activeDCEStats.Swap(s)
}

// DropDeadFlags removes flags-register writes (and dead flags.* intrinsics that
// only feed them) when NO flag bit written by that instruction is live on any
// outgoing CFG path. On x86, liveness is tracked per flag bit (CF/PF/AF/ZF/SF/OF/DF)
// so partial writers like INC/DEC preserve live CF and dynamic-count shifts do
// not unconditionally kill earlier flags.
func DropDeadFlags(function *core.Function, facts core.ArchFacts) int {
	if function == nil || len(function.Blocks) == 0 {
		return 0
	}
	flagsName := strings.ToLower(strings.TrimSpace(facts.Registers.Flags))
	isX86 := facts.Registers.Naming == core.RegisterNamingX86
	if flagsName == "" && isX86 {
		flagsName = "rflags"
	}
	if flagsName == "" {
		return 0
	}
	isFlagsReg := func(name string) bool {
		t := asciiTrimSpace(name)
		if t == "" {
			return false
		}
		if asciiEqualFold(t, flagsName) {
			return true
		}
		if isX86 {
			return asciiEqualFold(t, "rflags") || asciiEqualFold(t, "eflags") || asciiEqualFold(t, "flags")
		}
		return false
	}

	nBlocks := len(function.Blocks)
	totalInsts := 0
	maxVal := core.ValueID(0)
	hasFlagsWrite := false
	for i := range function.Blocks {
		insts := function.Blocks[i].Instructions
		totalInsts += len(insts)
		for j := range insts {
			inst := &insts[j]
			if !hasFlagsWrite && writesFlags(inst, isFlagsReg) {
				hasFlagsWrite = true
			}
			for _, res := range inst.Results {
				if res.ID > maxVal {
					maxVal = res.ID
				}
			}
			for _, op := range inst.Operands {
				if op.Kind == core.OperandValue && op.Value > maxVal {
					maxVal = op.Value
				}
			}
		}
	}
	if !hasFlagsWrite {
		return 0
	}

	worklistMode := useWorklistDCE.Load()
	stats := activeDCEStats.Load()

	// Build ValueID -> defining instruction & position index once.
	type instPos struct {
		blk int32
		idx int32
	}
	var defInstDense []*core.Instruction
	var defLocDense []instPos
	var defInstMap map[core.ValueID]*core.Instruction
	var defLocMap map[core.ValueID]instPos
	if maxVal > 0 && maxVal < 2_000_000 {
		defInstDense = make([]*core.Instruction, int(maxVal)+1)
		defLocDense = make([]instPos, int(maxVal)+1)
	} else {
		defInstMap = make(map[core.ValueID]*core.Instruction, totalInsts)
		defLocMap = make(map[core.ValueID]instPos, totalInsts)
	}
	getDefInst := func(id core.ValueID) *core.Instruction {
		if defInstDense != nil {
			if id > 0 && int(id) < len(defInstDense) {
				return defInstDense[id]
			}
			return nil
		}
		return defInstMap[id]
	}
	getDefLoc := func(id core.ValueID) (instPos, bool) {
		if defLocDense != nil {
			if id > 0 && int(id) < len(defLocDense) {
				dp := defLocDense[id]
				if dp.blk > 0 {
					dp.blk--
					return dp, true
				}
			}
			return instPos{}, false
		}
		dp, ok := defLocMap[id]
		return dp, ok
	}
	for i := range function.Blocks {
		insts := function.Blocks[i].Instructions
		for j := range insts {
			for _, res := range insts[j].Results {
				if res.ID != 0 {
					if defInstDense != nil {
						defInstDense[res.ID] = &insts[j]
						defLocDense[res.ID] = instPos{blk: int32(i + 1), idx: int32(j)}
					} else {
						defInstMap[res.ID] = &insts[j]
						defLocMap[res.ID] = instPos{blk: int32(i), idx: int32(j)}
					}
				}
			}
		}
	}

	// Compute per-ValueID demanded flag bits for values read from the flags register.
	var flagDemand map[core.ValueID]core.FlagMask
	if worklistMode {
		flagDemand = computeFlagValueDemandWorklist(function, isFlagsReg, isX86)
	} else {
		flagDemand = computeFlagValueDemandLegacy(function, isFlagsReg, isX86)
	}

	blockIdx := make(map[core.BlockID]int, nBlocks)
	for i, b := range function.Blocks {
		blockIdx[b.ID] = i
	}

	type instFlagSummary struct {
		isWrite   bool
		canDrop   bool
		readMask  core.FlagMask
		writeMask core.FlagMask
		killMask  core.FlagMask
	}

	summarize := func(inst *core.Instruction) instFlagSummary {
		if writesFlags(inst, isFlagsReg) {
			s := instFlagSummary{
				isWrite:   true,
				canDrop:   true,
				writeMask: core.FlagAll,
				killMask:  core.FlagAll,
			}
			if !isX86 || len(inst.Operands) < 2 || inst.Operands[1].Kind != core.OperandValue {
				return s
			}
			def := getDefInst(inst.Operands[1].Value)
			if def == nil {
				return s
			}
			// Dynamic-count shifts emit OpSelect(c==0, oldFlags, flags.shl(...));
			// recognize this conditional-preserve shape so liveness does not kill
			// earlier flags and dead dynamic shifts can still be cleaned up.
			if def.Kind == core.OpSelect && len(def.Operands) >= 3 {
				for _, arm := range def.Operands[1:3] {
					if arm.Kind == core.OperandValue {
						if armDef := getDefInst(arm.Value); armDef != nil && armDef.Kind == core.OpIntrinsic &&
							len(armDef.Operands) > 0 && armDef.Operands[0].Kind == core.OperandSymbol &&
							strings.HasPrefix(armDef.Operands[0].Name, core.FlagsIntrinsicPrefix) {
							suffix := strings.TrimPrefix(armDef.Operands[0].Name, core.FlagsIntrinsicPrefix)
							eff := core.X86FlagsEffect(suffix)
							eff.MayPreserveAll = true
							s.readMask = eff.Read
							s.writeMask = eff.Written()
							s.killMask = core.FlagNone
							return s
						}
					}
				}
				s.killMask = core.FlagNone
				return s
			}
			if def.Kind != core.OpIntrinsic || len(def.Operands) == 0 || def.Operands[0].Kind != core.OperandSymbol {
				return s
			}
			sym := def.Operands[0].Name
			if !strings.HasPrefix(sym, core.FlagsIntrinsicPrefix) {
				return s
			}
			if def.Effects&(core.EffectReadMemory|core.EffectWriteMemory|core.EffectCall|core.EffectMayTrap|core.EffectVolatile|core.EffectAtomic|core.EffectUnknown) != 0 {
				s.canDrop = false
			}
			suffix := strings.TrimPrefix(sym, core.FlagsIntrinsicPrefix)
			eff := core.X86FlagsEffect(suffix)
			eff = refineDynamicShiftEffect(suffix, def, eff, getDefInst)
			s.readMask = eff.Read
			s.writeMask = eff.Written()
			s.killMask = eff.DefinitelyOverwritten()
			return s
		}

		// Explicit read of flags register -> demand comes from consumers of its result ValueID.
		if inst.Kind == core.OpReadRegister && len(inst.Operands) >= 1 &&
			inst.Operands[0].Kind == core.OperandRegister && isFlagsReg(inst.Operands[0].Name) {
			var mask core.FlagMask
			for _, res := range inst.Results {
				mask |= flagDemand[res.ID]
			}
			return instFlagSummary{readMask: mask}
		}

		// Direct register operand referencing flags (other than write destination).
		for idx, op := range inst.Operands {
			if idx == 0 && inst.Kind == core.OpWriteRegister {
				continue
			}
			if op.Kind == core.OperandRegister && isFlagsReg(op.Name) {
				return instFlagSummary{readMask: core.FlagAll}
			}
		}

		if inst.Kind == core.OpIntrinsic {
			name := ""
			if len(inst.Operands) > 0 && inst.Operands[0].Kind == core.OperandSymbol {
				name = inst.Operands[0].Name
			}
			if strings.HasPrefix(name, core.FlagsIntrinsicPrefix) {
				return instFlagSummary{}
			}
			if strings.HasPrefix(name, core.ConditionIntrinsicPrefix) {
				cc := strings.TrimPrefix(name, core.ConditionIntrinsicPrefix)
				return instFlagSummary{readMask: core.ConditionReadMask(cc)}
			}
			switch name {
			case "x86.flag.cf":
				return instFlagSummary{readMask: core.FlagCF}
			case "x86.flag.df":
				return instFlagSummary{readMask: core.FlagDF}
			case "x86.clc", "x86.stc":
				return instFlagSummary{killMask: core.FlagCF}
			case "x86.cmc":
				return instFlagSummary{readMask: core.FlagCF, killMask: core.FlagCF}
			case "x86.cld", "x86.std":
				return instFlagSummary{killMask: core.FlagDF}
			}
			if isX86StringIntrinsic(name) {
				return instFlagSummary{readMask: core.FlagDF}
			}
			if inst.Effects&(core.EffectReadRegister|core.EffectUnknown) != 0 {
				return instFlagSummary{readMask: core.FlagAll}
			}
		}
		return instFlagSummary{}
	}

	// Backward bit-accurate liveness across blocks:
	// transfer(b, out) = gen[b] | (out &^ kill[b]).
	gen := make([]core.FlagMask, nBlocks)
	kill := make([]core.FlagMask, nBlocks)
	succs := make([][]int, nBlocks)
	var preds [][]int
	if worklistMode {
		preds = make([][]int, nBlocks)
	}
	summaries := make([][]instFlagSummary, nBlocks)
	sumBuf := make([]instFlagSummary, totalInsts)
	off := 0
	for i := range function.Blocks {
		b := &function.Blocks[i]
		nInst := len(b.Instructions)
		summaries[i] = sumBuf[off : off+nInst]
		off += nInst
		for j := range b.Instructions {
			summaries[i][j] = summarize(&b.Instructions[j])
		}
		var g, k core.FlagMask
		for j := nInst - 1; j >= 0; j-- {
			s := summaries[i][j]
			g = s.readMask | (g &^ s.killMask)
			k |= s.killMask
		}
		gen[i] = g
		kill[i] = k
		if nInst > 0 {
			last := b.Instructions[nInst-1]
			for _, t := range last.Targets {
				if idx, ok := blockIdx[t]; ok {
					// Deduplicate successor edges (e.g. Branch(cond, b, b)).
					dup := false
					for _, prevS := range succs[i] {
						if prevS == idx {
							dup = true
							break
						}
					}
					if !dup {
						succs[i] = append(succs[i], idx)
						if worklistMode {
							preds[idx] = append(preds[idx], i)
						}
					}
				}
			}
		}
	}

	liveIn := make([]core.FlagMask, nBlocks)
	liveOut := make([]core.FlagMask, nBlocks)
	if worklistMode {
		// Deduplicated predecessor-driven worklist fixed point.
		// Initial queue seeds all blocks in reverse order so forward chains converge in 1 pass.
		queue := make([]int, 0, nBlocks)
		inQueue := make([]bool, nBlocks)
		for i := nBlocks - 1; i >= 0; i-- {
			queue = append(queue, i)
			inQueue[i] = true
		}
		head := 0
		for head < len(queue) {
			i := queue[head]
			head++
			inQueue[i] = false
			if stats != nil {
				stats.LivenessBlockVisits++
			}
			var out core.FlagMask
			for _, s := range succs[i] {
				out |= liveIn[s]
			}
			liveOut[i] = out
			in := gen[i] | (out &^ kill[i])
			if in != liveIn[i] {
				liveIn[i] = in
				for _, p := range preds[i] {
					if !inQueue[p] {
						inQueue[p] = true
						queue = append(queue, p)
					}
				}
			}
		}
	} else {
		for changed := true; changed; {
			changed = false
			for i := nBlocks - 1; i >= 0; i-- {
				if stats != nil {
					stats.LivenessBlockVisits++
				}
				var out core.FlagMask
				for _, s := range succs[i] {
					out |= liveIn[s]
				}
				in := gen[i] | (out &^ kill[i])
				if out != liveOut[i] || in != liveIn[i] {
					liveOut[i] = out
					liveIn[i] = in
					changed = true
				}
			}
		}
	}

	// Pass 1: mark dead flag-register writes and count surviving uses of ValueIDs.
	deadBuf := make([]bool, totalInsts)
	dead := make([][]bool, nBlocks)
	offset := 0
	uses := newValueUseCounter(maxVal, totalInsts)
	for i, b := range function.Blocks {
		nInst := len(b.Instructions)
		dead[i] = deadBuf[offset : offset+nInst]
		offset += nInst
		live := liveOut[i]
		for j := nInst - 1; j >= 0; j-- {
			s := summaries[i][j]
			if s.isWrite {
				if s.canDrop && (live&s.writeMask) == core.FlagNone {
					dead[i][j] = true
					continue
				}
				live = (live &^ s.killMask) | s.readMask
				continue
			}
			live = (live &^ s.killMask) | s.readMask
		}
		for j := range b.Instructions {
			if dead[i][j] {
				continue
			}
			for _, op := range b.Instructions[j].Operands {
				if op.Kind == core.OperandValue && op.Value > 0 && op.Value <= maxVal {
					uses.inc(op.Value)
				}
			}
		}
	}

	// Pass 2: remove pure flags.* intrinsics whose result ValueID now has 0 uses.
	if worklistMode {
		// Def-use count worklist: each pure def deleted at most once; each operand
		// occurrence decremented at most once (O(N + Uses) total).
		delQueue := make([]instPos, 0, 32)
		for i := range function.Blocks {
			insts := function.Blocks[i].Instructions
			for j := range insts {
				if !dead[i][j] && isDeadFlagIntrinsic(&insts[j], &uses, maxVal) {
					dead[i][j] = true
					delQueue = append(delQueue, instPos{blk: int32(i), idx: int32(j)})
				}
			}
		}
		for head := 0; head < len(delQueue); head++ {
			pos := delQueue[head]
			if stats != nil {
				stats.DeleteQueuePops++
			}
			inst := &function.Blocks[pos.blk].Instructions[pos.idx]
			for _, op := range inst.Operands {
				if op.Kind != core.OperandValue || op.Value <= 0 || op.Value > maxVal {
					continue
				}
				uses.dec(op.Value)
				if stats != nil {
					stats.OperandDecrements++
				}
				if uses.get(op.Value) == 0 {
					if dp, ok := getDefLoc(op.Value); ok && !dead[dp.blk][dp.idx] {
						defIns := &function.Blocks[dp.blk].Instructions[dp.idx]
						if isDeadFlagIntrinsic(defIns, &uses, maxVal) {
							dead[dp.blk][dp.idx] = true
							delQueue = append(delQueue, dp)
						}
					}
				}
			}
		}
	} else {
		for changed := true; changed; {
			changed = false
			for i := range function.Blocks {
				insts := function.Blocks[i].Instructions
				for j := range insts {
					inst := &insts[j]
					if stats != nil {
						stats.DeleteQueuePops++
					}
					if dead[i][j] || !isDeadFlagIntrinsic(inst, &uses, maxVal) {
						continue
					}
					dead[i][j] = true
					changed = true
					for _, op := range inst.Operands {
						if op.Kind == core.OperandValue && op.Value > 0 && op.Value <= maxVal {
							uses.dec(op.Value)
							if stats != nil {
								stats.OperandDecrements++
							}
						}
					}
				}
			}
		}
	}

	removed := 0
	for i := range function.Blocks {
		insts := function.Blocks[i].Instructions
		kept := insts[:0]
		for j, inst := range insts {
			if dead[i][j] {
				removed++
				continue
			}
			kept = append(kept, inst)
		}
		function.Blocks[i].Instructions = kept
	}
	if stats != nil {
		stats.Removed += removed
	}
	return removed
}

func computeFlagValueDemandWorklist(function *core.Function, isFlagsReg func(string) bool, isX86 bool) map[core.ValueID]core.FlagMask {
	// Single-pass extraction of flag-read roots and copy/phi/select propagation edges.
	isFlagVal := make(map[core.ValueID]bool)
	var taintQueue []core.ValueID
	fwdEdges := make(map[core.ValueID][]core.ValueID)
	for _, b := range function.Blocks {
		for _, inst := range b.Instructions {
			if inst.Kind == core.OpReadRegister && len(inst.Operands) >= 1 &&
				inst.Operands[0].Kind == core.OperandRegister && isFlagsReg(inst.Operands[0].Name) {
				for _, res := range inst.Results {
					if res.ID != 0 && !isFlagVal[res.ID] {
						isFlagVal[res.ID] = true
						taintQueue = append(taintQueue, res.ID)
					}
				}
				continue
			}
			if (inst.Kind == core.OpCopy || inst.Kind == core.OpPhi || inst.Kind == core.OpSelect) && len(inst.Results) > 0 {
				dst := inst.Results[0].ID
				if dst == 0 {
					continue
				}
				startOp := 0
				if inst.Kind == core.OpSelect {
					startOp = 1
				}
				for _, op := range inst.Operands[startOp:] {
					if op.Kind == core.OperandValue && op.Value != 0 {
						fwdEdges[op.Value] = append(fwdEdges[op.Value], dst)
					}
				}
			}
		}
	}
	if len(isFlagVal) == 0 {
		return nil
	}

	// BFS taint propagation through OpCopy/OpPhi/OpSelect in O(V+E).
	for head := 0; head < len(taintQueue); head++ {
		u := taintQueue[head]
		for _, v := range fwdEdges[u] {
			if !isFlagVal[v] {
				isFlagVal[v] = true
				taintQueue = append(taintQueue, v)
			}
		}
	}

	demand := make(map[core.ValueID]core.FlagMask, len(isFlagVal))
	backEdges := make(map[core.ValueID][]core.ValueID, len(isFlagVal))
	for _, b := range function.Blocks {
		for _, inst := range b.Instructions {
			if (inst.Kind == core.OpCopy || inst.Kind == core.OpPhi || inst.Kind == core.OpSelect) && len(inst.Results) > 0 {
				dst := inst.Results[0].ID
				if isFlagVal[dst] {
					startOp := 0
					if inst.Kind == core.OpSelect {
						startOp = 1
					}
					for _, op := range inst.Operands[startOp:] {
						if op.Kind == core.OperandValue && isFlagVal[op.Value] {
							backEdges[dst] = append(backEdges[dst], op.Value)
						}
					}
					continue
				}
			}
			for _, op := range inst.Operands {
				if op.Kind != core.OperandValue || !isFlagVal[op.Value] {
					continue
				}
				if !isX86 {
					demand[op.Value] |= core.FlagAll
					continue
				}
				if inst.Kind == core.OpIntrinsic && len(inst.Operands) > 0 && inst.Operands[0].Kind == core.OperandSymbol {
					sym := inst.Operands[0].Name
					if strings.HasPrefix(sym, core.ConditionIntrinsicPrefix) {
						cc := strings.TrimPrefix(sym, core.ConditionIntrinsicPrefix)
						demand[op.Value] |= core.ConditionReadMask(cc)
						continue
					}
					if sym == "x86.flag.cf" {
						demand[op.Value] |= core.FlagCF
						continue
					}
					if sym == "x86.flag.df" {
						demand[op.Value] |= core.FlagDF
						continue
					}
				}
				demand[op.Value] |= core.FlagAll
			}
		}
	}

	// Deduplicated backward worklist demand propagation in O(V+E).
	var demQueue []core.ValueID
	inDemQ := make(map[core.ValueID]bool, len(demand))
	for id, mask := range demand {
		if mask != core.FlagNone && len(backEdges[id]) > 0 {
			demQueue = append(demQueue, id)
			inDemQ[id] = true
		}
	}
	for head := 0; head < len(demQueue); head++ {
		to := demQueue[head]
		inDemQ[to] = false
		toMask := demand[to]
		for _, from := range backEdges[to] {
			next := demand[from] | toMask
			if next != demand[from] {
				demand[from] = next
				if !inDemQ[from] && len(backEdges[from]) > 0 {
					inDemQ[from] = true
					demQueue = append(demQueue, from)
				}
			}
		}
	}
	return demand
}

func computeFlagValueDemandLegacy(function *core.Function, isFlagsReg func(string) bool, isX86 bool) map[core.ValueID]core.FlagMask {
	isFlagVal := make(map[core.ValueID]bool)
	for _, b := range function.Blocks {
		for _, inst := range b.Instructions {
			if inst.Kind == core.OpReadRegister && len(inst.Operands) >= 1 &&
				inst.Operands[0].Kind == core.OperandRegister && isFlagsReg(inst.Operands[0].Name) {
				for _, res := range inst.Results {
					if res.ID != 0 {
						isFlagVal[res.ID] = true
					}
				}
			}
		}
	}
	if len(isFlagVal) == 0 {
		return nil
	}
	type edgeDep struct{ from, to core.ValueID }
	var deps []edgeDep
	for changed := true; changed; {
		changed = false
		for _, b := range function.Blocks {
			for _, inst := range b.Instructions {
				if (inst.Kind != core.OpCopy && inst.Kind != core.OpPhi && inst.Kind != core.OpSelect) || len(inst.Results) == 0 {
					continue
				}
				dst := inst.Results[0].ID
				if dst == 0 {
					continue
				}
				startOp := 0
				if inst.Kind == core.OpSelect {
					startOp = 1
				}
				for _, op := range inst.Operands[startOp:] {
					if op.Kind == core.OperandValue && isFlagVal[op.Value] {
						if !isFlagVal[dst] {
							isFlagVal[dst] = true
							changed = true
						}
					}
				}
			}
		}
	}

	demand := make(map[core.ValueID]core.FlagMask, len(isFlagVal))
	for _, b := range function.Blocks {
		for _, inst := range b.Instructions {
			if (inst.Kind == core.OpCopy || inst.Kind == core.OpPhi || inst.Kind == core.OpSelect) && len(inst.Results) > 0 {
				dst := inst.Results[0].ID
				if isFlagVal[dst] {
					startOp := 0
					if inst.Kind == core.OpSelect {
						startOp = 1
					}
					for _, op := range inst.Operands[startOp:] {
						if op.Kind == core.OperandValue && isFlagVal[op.Value] {
							deps = append(deps, edgeDep{from: op.Value, to: dst})
						}
					}
					continue
				}
			}
			for _, op := range inst.Operands {
				if op.Kind != core.OperandValue || !isFlagVal[op.Value] {
					continue
				}
				if !isX86 {
					demand[op.Value] |= core.FlagAll
					continue
				}
				if inst.Kind == core.OpIntrinsic && len(inst.Operands) > 0 && inst.Operands[0].Kind == core.OperandSymbol {
					sym := inst.Operands[0].Name
					if strings.HasPrefix(sym, core.ConditionIntrinsicPrefix) {
						cc := strings.TrimPrefix(sym, core.ConditionIntrinsicPrefix)
						demand[op.Value] |= core.ConditionReadMask(cc)
						continue
					}
					if sym == "x86.flag.cf" {
						demand[op.Value] |= core.FlagCF
						continue
					}
					if sym == "x86.flag.df" {
						demand[op.Value] |= core.FlagDF
						continue
					}
				}
				demand[op.Value] |= core.FlagAll
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for _, d := range deps {
			next := demand[d.from] | demand[d.to]
			if next != demand[d.from] {
				demand[d.from] = next
				changed = true
			}
		}
	}
	return demand
}

func refineDynamicShiftEffect(suffix string, def *core.Instruction, eff core.FlagEffect, getDefInst func(core.ValueID) *core.Instruction) core.FlagEffect {
	switch suffix {
	case "shl", "shr", "sar", "shld", "shrd", "rol", "ror", "rcl", "rcr":
	default:
		return eff
	}
	if len(def.Operands) < 3 || def.Operands[2].Kind != core.OperandValue {
		return eff
	}
	cDef := getDefInst(def.Operands[2].Value)
	if cDef == nil || cDef.Kind != core.OpConstant || len(cDef.Operands) == 0 || cDef.Operands[0].Kind != core.OperandConstant {
		return eff
	}
	rawCount, err := core.ReadLiteral(cDef.Operands[0].Literal, cDef.Operands[0].Type.Bits)
	if err != nil {
		return eff
	}
	mask := uint64(31)
	if def.Operands[1].Type.Bits == 64 {
		mask = 63
	}
	c := rawCount & mask
	if c == 0 {
		return core.FlagEffect{Preserved: core.FlagAll}
	}
	eff.MayPreserveAll = false
	return eff
}

func isX86StringIntrinsic(name string) bool {
	return strings.HasPrefix(name, "x86.movs") ||
		strings.HasPrefix(name, "x86.stos") ||
		strings.HasPrefix(name, "x86.lods") ||
		strings.HasPrefix(name, "x86.cmps") ||
		strings.HasPrefix(name, "x86.scas")
}

func asciiTrimSpace(s string) string {
	start, end := 0, len(s)
	for start < end && (s[start] == ' ' || s[start] == '\t' || s[start] == '\n' || s[start] == '\r') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t' || s[end-1] == '\n' || s[end-1] == '\r') {
		end--
	}
	return s[start:end]
}

func asciiEqualFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		ca, cb := a[i], b[i]
		if ca == cb {
			continue
		}
		if ca >= 'A' && ca <= 'Z' {
			ca += 'a' - 'A'
		}
		if cb >= 'A' && cb <= 'Z' {
			cb += 'a' - 'A'
		}
		if ca != cb {
			return false
		}
	}
	return true
}

func writesFlags(inst *core.Instruction, isFlagsReg func(string) bool) bool {
	if inst.Kind != core.OpWriteRegister || len(inst.Operands) < 1 {
		return false
	}
	op := inst.Operands[0]
	return op.Kind == core.OperandRegister && isFlagsReg(op.Name)
}

type valueUseCounter struct {
	dense  []int32
	sparse map[core.ValueID]int32
}

func newValueUseCounter(maxVal core.ValueID, totalInsts int) valueUseCounter {
	limit := core.ValueID(totalInsts*8 + 1024)
	if maxVal <= limit && maxVal < (1<<20) {
		return valueUseCounter{dense: make([]int32, int(maxVal)+1)}
	}
	hint := totalInsts + 16
	if hint > 4096 {
		hint = 4096
	}
	return valueUseCounter{sparse: make(map[core.ValueID]int32, hint)}
}

func (c *valueUseCounter) inc(id core.ValueID) {
	if c.dense != nil {
		c.dense[id]++
		return
	}
	c.sparse[id]++
}

func (c *valueUseCounter) dec(id core.ValueID) {
	if c.dense != nil {
		c.dense[id]--
		return
	}
	c.sparse[id]--
}

func (c *valueUseCounter) get(id core.ValueID) int32 {
	if c.dense != nil {
		return c.dense[id]
	}
	return c.sparse[id]
}

func isDeadFlagIntrinsic(inst *core.Instruction, uses *valueUseCounter, maxVal core.ValueID) bool {
	if inst.Kind != core.OpIntrinsic || len(inst.Results) != 1 {
		return false
	}
	if inst.Effects&(core.EffectReadMemory|core.EffectWriteMemory|core.EffectCall|core.EffectMayTrap|core.EffectVolatile|core.EffectAtomic|core.EffectUnknown) != 0 {
		return false
	}
	if len(inst.Operands) == 0 || inst.Operands[0].Kind != core.OperandSymbol {
		return false
	}
	if !strings.HasPrefix(inst.Operands[0].Name, core.FlagsIntrinsicPrefix) {
		return false
	}
	id := inst.Results[0].ID
	if id <= 0 || id > maxVal {
		return true
	}
	return uses.get(id) <= 0
}
