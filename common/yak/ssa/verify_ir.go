package ssa

import (
	"fmt"
	"slices"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
)

// IRViolation describes a structural or semantic graph invariant failure found
// by the read-only verifier without using GetExs compression.
type IRViolation struct {
	Function string
	Block    string
	InstID   int64
	Slot     string
	Kind     string
	Message  string
}

func (v IRViolation) String() string {
	return fmt.Sprintf("[%s] fn=%s block=%s inst=%d slot=%s: %s", v.Kind, v.Function, v.Block, v.InstID, v.Slot, v.Message)
}

// PhiProducerKind classifies how a YakSSA Phi node was constructed so callers
// can validate edge semantics without sorting away ordering bugs.
type PhiProducerKind string

const (
	PhiProducerCFG          PhiProducerKind = "cfg"
	PhiProducerSelect       PhiProducerKind = "select"
	PhiProducerLoop         PhiProducerKind = "loop"
	PhiProducerAnalysisSet  PhiProducerKind = "analysis-set"
	PhiProducerUnclassified PhiProducerKind = "unclassified"
)

// ClassifyPhiProducer determines the producer category of a Phi node.
func ClassifyPhiProducer(fn *Function, blk *BasicBlock, phi *Phi) PhiProducerKind {
	if phi == nil {
		return PhiProducerUnclassified
	}
	if phi.SelectBranch > 0 {
		return PhiProducerSelect
	}
	if len(phi.LoopCarriedEdges) > 0 || (blk != nil && strings.Contains(blk.GetName(), "loop")) {
		return PhiProducerLoop
	}
	if blk != nil && len(blk.Preds) > 0 && len(phi.Edge) == len(blk.Preds) {
		return PhiProducerCFG
	}
	if len(phi.Edge) > 0 {
		// Closure / member / side-effect merge PHIs carry a source set rather
		// than per-predecessor CFG slots.
		return PhiProducerAnalysisSet
	}
	return PhiProducerUnclassified
}

// InstTrace captures raw, unsorted slot and metadata state for round-trip
// verification across in-memory compile, DB flush/evict, and DB reload.
type InstTrace struct {
	ID               int64
	Opcode           string
	BlockID          int64
	RawSlots         []int64
	SelectBranch     int64
	LoopCarriedEdges []int64
	PhiKind          PhiProducerKind
	UserIDs          []int64
}

// FunctionTrace captures a deterministic structural snapshot of a function.
type FunctionTrace struct {
	Name        string
	Blocks      []int64
	Preds       map[int64][]int64
	Succs       map[int64][]int64
	Insts       map[int64]InstTrace
	SideEffects []SideEffectTrace
}

// SideEffectTrace records persisted FunctionSideEffect metadata.
type SideEffectTrace struct {
	Name        string
	VerboseName string
	Modify      int64
	Kind        SideEffectKind
	MayWrite    bool
}

// SnapshotFunctionTrace builds a raw ID snapshot of fn without sorting PHI
// edges or compressing zero IDs through GetExs.
func SnapshotFunctionTrace(fn *Function) FunctionTrace {
	tr := FunctionTrace{
		Preds: make(map[int64][]int64),
		Succs: make(map[int64][]int64),
		Insts: make(map[int64]InstTrace),
	}
	if fn == nil {
		return tr
	}
	fn.Build()
	tr.Name = fn.GetName()
	tr.Blocks = append([]int64(nil), fn.Blocks...)

	for _, se := range fn.SideEffects {
		if se == nil {
			continue
		}
		tr.SideEffects = append(tr.SideEffects, SideEffectTrace{
			Name:        se.Name,
			VerboseName: se.VerboseName,
			Modify:      se.Modify,
			Kind:        se.Kind,
			MayWrite:    se.MayWrite,
		})
	}

	for _, bid := range fn.Blocks {
		rawBlk, ok := fn.GetValueById(bid)
		if !ok || rawBlk == nil {
			continue
		}
		blk, ok := ToBasicBlock(rawBlk)
		if !ok || blk == nil {
			continue
		}
		tr.Preds[bid] = append([]int64(nil), blk.Preds...)
		tr.Succs[bid] = append([]int64(nil), blk.Succs...)

		seen := make(map[int64]struct{}, len(blk.Phis)+len(blk.Insts))
		recordInst := func(id int64) {
			if id <= 0 {
				return
			}
			if _, dup := seen[id]; dup {
				return
			}
			seen[id] = struct{}{}
			inst, ok := fn.GetInstructionById(id)
			if !ok || utils.IsNil(inst) {
				return
			}
			slots := rawOperandSlots(inst)
			ids := make([]int64, len(slots))
			for i, s := range slots {
				ids[i] = s.id
			}
			it := InstTrace{
				ID:       id,
				Opcode:   inst.GetOpcode().String(),
				BlockID:  bid,
				RawSlots: ids,
			}
			if val, ok := inst.(Value); ok {
				if av := val.getAnValue(); av != nil {
					it.UserIDs = append([]int64(nil), av.snapshotUserIDs()...)
				}
			}
			if phi, ok := inst.(*Phi); ok {
				it.SelectBranch = phi.SelectBranch
				it.LoopCarriedEdges = append([]int64(nil), phi.LoopCarriedEdges...)
				it.PhiKind = ClassifyPhiProducer(fn, blk, phi)
			}
			tr.Insts[id] = it
		}
		for _, pid := range blk.Phis {
			recordInst(pid)
		}
		for _, iid := range blk.Insts {
			recordInst(iid)
		}
	}
	return tr
}

type operandSlot struct {
	name      string
	id        int64
	required  bool
	wantBlock bool
	checkUser bool
}

func rawOperandSlots(inst Instruction) []operandSlot {
	switch ins := inst.(type) {
	case *BinOp:
		return []operandSlot{
			{name: "X", id: ins.X, required: true, checkUser: true},
			{name: "Y", id: ins.Y, required: true, checkUser: true},
		}
	case *UnOp:
		return []operandSlot{
			{name: "X", id: ins.X, required: true, checkUser: true},
			{name: "Message", id: ins.Message, required: false},
		}
	case *If:
		return []operandSlot{
			{name: "Cond", id: ins.Cond, required: true, checkUser: true},
			{name: "True", id: ins.True, required: true, wantBlock: true},
			{name: "False", id: ins.False, required: true, wantBlock: true},
		}
	case *Jump:
		return []operandSlot{
			{name: "To", id: ins.To, required: true, wantBlock: true},
		}
	case *Switch:
		slots := make([]operandSlot, 0, 1+len(ins.Label)*2)
		slots = append(slots,
			operandSlot{name: "Cond", id: ins.Cond, required: true, checkUser: true},
		)
		for i, lbl := range ins.Label {
			slots = append(slots,
				operandSlot{name: fmt.Sprintf("Label[%d].Value", i), id: lbl.Value, required: false},
				operandSlot{name: fmt.Sprintf("Label[%d].Dest", i), id: lbl.Dest, required: true, wantBlock: true},
			)
		}
		return slots
	case *Phi:
		slots := make([]operandSlot, 0, len(ins.Edge)+1)
		for i, eid := range ins.Edge {
			slots = append(slots, operandSlot{
				name:      fmt.Sprintf("Edge[%d]", i),
				id:        eid,
				required:  true,
				checkUser: true,
			})
		}
		if ins.SelectBranch > 0 {
			slots = append(slots, operandSlot{name: "SelectBranch", id: ins.SelectBranch, required: true})
		}
		return slots
	case *Call:
		slots := make([]operandSlot, 0, 1+len(ins.Args))
		slots = append(slots, operandSlot{name: "Method", id: ins.Method, required: true, checkUser: true})
		for i, aid := range ins.Args {
			slots = append(slots, operandSlot{name: fmt.Sprintf("Args[%d]", i), id: aid, required: true, checkUser: true})
		}
		return slots
	case *Return:
		slots := make([]operandSlot, 0, len(ins.Results))
		for i, rid := range ins.Results {
			slots = append(slots, operandSlot{name: fmt.Sprintf("Results[%d]", i), id: rid, required: true, checkUser: true})
		}
		return slots
	case *SideEffect:
		return []operandSlot{
			{name: "CallSite", id: ins.CallSite, required: true},
			{name: "Value", id: ins.Value, required: true, checkUser: true},
		}
	case *TypeCast:
		return []operandSlot{
			{name: "Value", id: ins.Value, required: true, checkUser: true},
		}
	case *Assert:
		return []operandSlot{
			{name: "Cond", id: ins.Cond, required: true, checkUser: true},
			{name: "MsgValue", id: ins.MsgValue, required: false},
		}
	case *Panic:
		return []operandSlot{
			{name: "Info", id: ins.Info, required: false},
		}
	case *Loop:
		return []operandSlot{
			{name: "Body", id: ins.Body, required: true, wantBlock: true},
			{name: "Exit", id: ins.Exit, required: false, wantBlock: true},
			{name: "Init", id: ins.Init, required: false},
			{name: "Cond", id: ins.Cond, required: false},
			{name: "Step", id: ins.Step, required: false},
			{name: "Key", id: ins.Key, required: false},
		}
	case *Next:
		return []operandSlot{
			{name: "Iter", id: ins.Iter, required: false},
		}
	case *Make:
		return []operandSlot{
			{name: "Len", id: ins.Len, required: false},
			{name: "Cap", id: ins.Cap, required: false},
			{name: "low", id: ins.low, required: false},
			{name: "high", id: ins.high, required: false},
			{name: "step", id: ins.step, required: false},
			{name: "parentI", id: ins.parentI, required: false},
		}
	case *ErrorHandler:
		slots := []operandSlot{
			{name: "Try", id: ins.Try, required: false, wantBlock: true},
			{name: "Final", id: ins.Final, required: false, wantBlock: true},
			{name: "Done", id: ins.Done, required: false, wantBlock: true},
		}
		for i, cid := range ins.Catch {
			slots = append(slots, operandSlot{name: fmt.Sprintf("Catch[%d]", i), id: cid, required: true})
		}
		return slots
	case *ErrorCatch:
		return []operandSlot{
			{name: "Exception", id: ins.Exception, required: false},
			{name: "CatchBody", id: ins.CatchBody, required: false, wantBlock: true},
		}
	default:
		return nil
	}
}

// VerifyFunction performs read-only structural and semantic invariant checks on
// a single YakSSA function using raw instruction IDs (bypassing GetExs filtering).
func VerifyFunction(fn *Function) []IRViolation {
	if fn == nil {
		return nil
	}
	fn.Build()
	var violations []IRViolation
	add := func(block string, instID int64, slot, kind, msg string) {
		violations = append(violations, IRViolation{
			Function: fn.GetName(),
			Block:    block,
			InstID:   instID,
			Slot:     slot,
			Kind:     kind,
			Message:  msg,
		})
	}

	blockMap := make(map[int64]*BasicBlock, len(fn.Blocks))
	for _, bid := range fn.Blocks {
		if bid <= 0 {
			add("", bid, "Blocks", "zero-block-id", "function contains zero/negative block ID")
			continue
		}
		raw, ok := fn.GetValueById(bid)
		if !ok || raw == nil {
			add("", bid, "Blocks", "missing-block", fmt.Sprintf("block id %d not found", bid))
			continue
		}
		blk, ok := ToBasicBlock(raw)
		if !ok || blk == nil {
			add("", bid, "Blocks", "non-block", fmt.Sprintf("block id %d resolved to %T", bid, raw))
			continue
		}
		blockMap[bid] = blk
	}

	// 1. CFG Preds/Succs reciprocity check.
	for _, bid := range fn.Blocks {
		blk := blockMap[bid]
		if blk == nil {
			continue
		}
		for i, sid := range blk.Succs {
			if sid <= 0 {
				add(blk.GetName(), bid, fmt.Sprintf("Succs[%d]", i), "zero-succ", "zero successor ID")
				continue
			}
			succ, ok := blockMap[sid]
			if !ok {
				if raw, ok2 := fn.GetValueById(sid); ok2 {
					succ, _ = ToBasicBlock(raw)
				}
			}
			if succ == nil {
				add(blk.GetName(), bid, fmt.Sprintf("Succs[%d]", i), "dangling-succ", fmt.Sprintf("succ %d not found", sid))
				continue
			}
			if !slices.Contains(succ.Preds, bid) {
				add(blk.GetName(), bid, fmt.Sprintf("Succs[%d]", i), "cfg-asymmetry",
					fmt.Sprintf("block %d lists succ %d without reciprocal pred", bid, sid))
			}
		}
		for i, pid := range blk.Preds {
			if pid <= 0 {
				add(blk.GetName(), bid, fmt.Sprintf("Preds[%d]", i), "zero-pred", "zero predecessor ID")
				continue
			}
			pred, ok := blockMap[pid]
			if !ok {
				if raw, ok2 := fn.GetValueById(pid); ok2 {
					pred, _ = ToBasicBlock(raw)
				}
			}
			if pred == nil {
				add(blk.GetName(), bid, fmt.Sprintf("Preds[%d]", i), "dangling-pred", fmt.Sprintf("pred %d not found", pid))
				continue
			}
			if !slices.Contains(pred.Succs, bid) {
				add(blk.GetName(), bid, fmt.Sprintf("Preds[%d]", i), "cfg-asymmetry",
					fmt.Sprintf("block %d lists pred %d without reciprocal succ", bid, pid))
			}
		}
	}

	// 2. Per-block instruction slot, same-block def-before-use, PHI metadata,
	//    and reverse user consistency checks.
	for _, bid := range fn.Blocks {
		blk := blockMap[bid]
		if blk == nil {
			continue
		}
		posInBlock := make(map[int64]int, len(blk.Phis)+len(blk.Insts))
		ordered := make([]int64, 0, len(blk.Phis)+len(blk.Insts))
		for _, pid := range blk.Phis {
			if _, exists := posInBlock[pid]; !exists {
				posInBlock[pid] = len(ordered)
				ordered = append(ordered, pid)
			}
		}
		for _, iid := range blk.Insts {
			if _, exists := posInBlock[iid]; !exists {
				posInBlock[iid] = len(ordered)
				ordered = append(ordered, iid)
			}
		}

		for curPos, iid := range ordered {
			if iid <= 0 {
				add(blk.GetName(), iid, "Insts", "zero-inst-id", "block contains zero/negative instruction ID")
				continue
			}
			inst, ok := fn.GetInstructionById(iid)
			if !ok || utils.IsNil(inst) {
				add(blk.GetName(), iid, "Insts", "missing-inst", fmt.Sprintf("instruction %d not found", iid))
				continue
			}

			// Validate raw operand slots directly (no GetExs filtering).
			slots := rawOperandSlots(inst)
			for _, slot := range slots {
				if slot.id <= 0 {
					if slot.required {
						add(blk.GetName(), iid, slot.name, "zero-operand", "required operand ID is zero")
					}
					continue
				}
				target, ok := fn.GetInstructionById(slot.id)
				if !ok || utils.IsNil(target) {
					add(blk.GetName(), iid, slot.name, "dangling-operand", fmt.Sprintf("operand id %d unresolved", slot.id))
					continue
				}
				if slot.wantBlock {
					if _, ok := ToBasicBlock(target); !ok {
						add(blk.GetName(), iid, slot.name, "wrong-target-kind",
							fmt.Sprintf("expected BasicBlock for %s, got %T", slot.name, target))
					}
					continue
				}
				// Same-block def-before-use for non-PHI instructions.
				if _, isPhi := inst.(*Phi); !isPhi {
					if _, targetIsPhi := target.(*Phi); !targetIsPhi {
						if defPos, sameBlock := posInBlock[slot.id]; sameBlock && defPos > curPos {
							add(blk.GetName(), iid, slot.name, "use-before-def",
								fmt.Sprintf("same-block operand %d defined at pos %d after use at pos %d", slot.id, defPos, curPos))
						}
					}
				}
				// Reverse user-chain verification for value operands.
				if slot.checkUser {
					if _, isUser := inst.(User); isUser {
						if val, isVal := target.(Value); isVal && !utils.IsNil(val) && val.GetId() != iid {
							if !HasUserID(val, iid) {
								add(blk.GetName(), iid, slot.name, "missing-reverse-user",
									fmt.Sprintf("operand %d (%s) missing reverse user %d (%s)",
										slot.id, val.GetOpcode(), iid, inst.GetOpcode()))
							}
						}
					}
				}
			}

			// PHI-specific invariants (SelectBranch, LoopCarriedEdges, producer classification).
			if phi, ok := inst.(*Phi); ok {
				kind := ClassifyPhiProducer(fn, blk, phi)
				if kind == PhiProducerUnclassified {
					add(blk.GetName(), iid, "Phi", "unclassified-phi", "phi has no edges and cannot be classified")
				}
				if phi.SelectBranch > 0 {
					br, ok := fn.GetInstructionById(phi.SelectBranch)
					if !ok || utils.IsNil(br) {
						add(blk.GetName(), iid, "SelectBranch", "dangling-select-branch",
							fmt.Sprintf("SelectBranch %d unresolved", phi.SelectBranch))
					} else {
						switch br.(type) {
						case *If, *Switch:
						default:
							add(blk.GetName(), iid, "SelectBranch", "invalid-select-branch",
								fmt.Sprintf("SelectBranch %d has unexpected type %T", phi.SelectBranch, br))
						}
					}
				}
				seenLC := make(map[int64]bool, len(phi.LoopCarriedEdges))
				for i, idx := range phi.LoopCarriedEdges {
					if idx < 0 || int(idx) >= len(phi.Edge) {
						add(blk.GetName(), iid, fmt.Sprintf("LoopCarriedEdges[%d]", i), "loop-carried-oob",
							fmt.Sprintf("index %d out of range [0,%d)", idx, len(phi.Edge)))
					}
					if seenLC[idx] {
						add(blk.GetName(), iid, fmt.Sprintf("LoopCarriedEdges[%d]", i), "loop-carried-dup",
							fmt.Sprintf("duplicate loop-carried edge index %d", idx))
					}
					seenLC[idx] = true
				}
			}
		}
	}
	return violations
}

// EachProgramFunction visits every non-extern Function belonging to prog or
// its UpStream sub-programs, working identically for in-memory and DB-reloaded
// programs without duplicating visited function IDs or holding prog.Funcs locks
// across visit callbacks (which may invoke fn.Build()).
func EachProgramFunction(prog *Program, visit func(*Function)) {
	if prog == nil || visit == nil {
		return
	}
	seenProg := make(map[*Program]bool)
	seenFunc := make(map[int64]bool)
	var collected []*Function
	var walkProg func(p *Program)
	walkProg = func(p *Program) {
		if p == nil || seenProg[p] {
			return
		}
		seenProg[p] = true
		p.EachFunction(func(fn *Function) {
			if fn == nil || fn.IsExtern() || seenFunc[fn.GetId()] {
				return
			}
			seenFunc[fn.GetId()] = true
			collected = append(collected, fn)
		})
		if p.UpStream != nil {
			for _, sub := range p.UpStream.Values() {
				walkProg(sub)
			}
		}
	}
	walkProg(prog)
	for _, fn := range collected {
		visit(fn)
	}
}

// VerifyProgram verifies every reachable function (including nested child
// closures and UpStream sub-programs) in prog.
func VerifyProgram(prog *Program) []IRViolation {
	if prog == nil {
		return nil
	}
	var all []IRViolation
	EachProgramFunction(prog, func(fn *Function) {
		all = append(all, VerifyFunction(fn)...)
	})
	return all
}
