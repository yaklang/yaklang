package lowir2ssa

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa/pass"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// ErrorClass distinguishes test-harness/tooling failures from compiler semantic
// divergences.
type ErrorClass string

const (
	ClassNone         ErrorClass = ""
	ClassToolError    ErrorClass = "TOOL_ERROR"
	ClassCompilerDiff ErrorClass = "COMPILER_DIFF"
)

// StageDivergence identifies the earliest pipeline boundary where observed
// production state disagrees with an independent semantic expectation.
type StageDivergence struct {
	Class    ErrorClass
	Stage    Stage
	PassName string
	Function string
	Address  uint64
	Slot     string
	Detail   string
}

func (d StageDivergence) String() string {
	loc := string(d.Stage)
	if d.PassName != "" {
		loc += ":" + d.PassName
	}
	return fmt.Sprintf("[%s] stage=%s fn=%s addr=0x%x slot=%s: %s", d.Class, loc, d.Function, d.Address, d.Slot, d.Detail)
}

type pipelineMode struct {
	Name   string
	Passes []string
}

func standardPipelineModes() []pipelineMode {
	optDisabled := make([]string, 0, len(pass.MachineNames()))
	for _, p := range pass.MachineNames() {
		if p == pass.PassFoldReturnTails || p == pass.PassFoldConstants {
			continue
		}
		optDisabled = append(optDisabled, p)
	}
	return []pipelineMode{
		{Name: "default-machine", Passes: pass.MachineNames()},
		{Name: "minimal", Passes: []string{pass.PassDropUnreachable, pass.PassSplitSelect, pass.PassReversePostorder}},
		{Name: "opt-disabled", Passes: optDisabled},
	}
}

type stagedRun struct {
	Mode      string
	Result    *Result
	Snapshots []StageSnapshot
	Err       error
	Class     ErrorClass
}

func runStagedLowIR(ctx context.Context, ir *core.LowIR, mode pipelineMode) stagedRun {
	// Deep-copy function slices so passes never mutate caller fixtures across modes.
	var copied core.LowIR
	if ir != nil {
		copied = *ir
		copied.Functions = make([]core.Function, len(ir.Functions))
		for i, fn := range ir.Functions {
			copied.Functions[i] = *cloneLowIRFunction(fn)
		}
	} else {
		return stagedRun{Mode: mode.Name, Err: fmt.Errorf("nil LowIR"), Class: ClassToolError}
	}
	var snaps []StageSnapshot
	opts := []Option{
		WithProgramCache(ssa.ProgramCacheMemory),
		WithMachineModel(),
		WithLowIRPasses(mode.Passes...),
		WithStageObserver(func(s StageSnapshot) {
			snaps = append(snaps, s)
		}),
	}
	res, err := Convert(ctx, &copied, opts...)
	class := ClassNone
	if err != nil {
		if ctx != nil && ctx.Err() != nil {
			class = ClassToolError
		} else if strings.Contains(err.Error(), "unknown LowIR pass") || strings.Contains(err.Error(), "nil LowIR") {
			class = ClassToolError
		} else {
			class = ClassCompilerDiff
		}
	}
	return stagedRun{Mode: mode.Name, Result: res, Snapshots: snaps, Err: err, Class: class}
}

func (r stagedRun) close() {
	if r.Result != nil && r.Result.Program != nil {
		if r.Result.Program.Cache != nil && !r.Result.Program.Cache.IsClosed() {
			r.Result.Program.Cache.CloseWithoutSave()
		}
		_ = r.Result.Program.Close()
	}
}

func (r stagedRun) snapshot(stage Stage, passName string) (StageSnapshot, bool) {
	for _, s := range r.Snapshots {
		if s.Stage == stage && (passName == "" || s.PassName == passName) {
			return s, true
		}
	}
	return StageSnapshot{}, false
}

func amd64LowIR(fn core.Function) *core.LowIR {
	return &core.LowIR{
		Target: core.Target{OS: "linux", Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian},
		Frame: core.FrameModel{
			StackPointer: "rsp",
			FramePointer: "rbp",
			Flags:        "rflags",
			StackGrowth:  -1,
		},
		Registers: core.RegisterModel{
			Naming:     core.RegisterNamingX86,
			Width:      64,
			Flags:      "rflags",
			FlagsWidth: 64,
			Arguments:  []string{"rdi", "rsi", "rdx", "rcx", "r8", "r9"},
			Return:     "rax",
		},
		Functions: []core.Function{fn},
	}
}

func dOpVal(id core.ValueID, bits uint16) core.Operand {
	return core.Operand{Kind: core.OperandValue, Type: core.ValueType{Kind: core.TypeInteger, Bits: bits}, Value: id}
}

func dOpReg(name string, bits uint16) core.Operand {
	return core.Operand{Kind: core.OperandRegister, Type: core.ValueType{Kind: core.TypeInteger, Bits: bits}, Name: name}
}

func dConst(id core.ValueID, val uint64, bits uint16, addr uint64) core.Instruction {
	size := int(bits / 8)
	if size == 0 {
		size = 1
	}
	lit := make([]byte, size)
	for i := range lit {
		lit[i] = byte(val >> (8 * i))
	}
	return core.Instruction{
		Kind:     core.OpConstant,
		Address:  addr,
		Operands: []core.Operand{{Kind: core.OperandConstant, Type: core.ValueType{Kind: core.TypeInteger, Bits: bits}, Literal: lit}},
		Results:  []core.Value{{ID: id, Type: core.ValueType{Kind: core.TypeInteger, Bits: bits}}},
	}
}

func dInst(kind core.Opcode, res core.ValueID, bits uint16, addr uint64, ops ...core.Operand) core.Instruction {
	ins := core.Instruction{Kind: kind, Address: addr, Operands: ops}
	if res != 0 {
		ins.Results = []core.Value{{ID: res, Type: core.ValueType{Kind: core.TypeInteger, Bits: bits}}}
	}
	return ins
}

func runKnownRedStrict() bool {
	return os.Getenv("REIFY_RUN_KNOWN_RED") == "1"
}

func checkBlockHasEdges(snaps []StageSnapshot, fnName string, blockID core.BlockID, wantSuccs []core.BlockID) *StageDivergence {
	for _, s := range snaps {
		if s.LowIR != nil {
			for _, b := range s.LowIR.Blocks {
				if b.ID != blockID || len(b.Instructions) == 0 {
					continue
				}
				last := b.Instructions[len(b.Instructions)-1]
				if !reflect.DeepEqual(last.Targets, wantSuccs) {
					return &StageDivergence{
						Class:    ClassCompilerDiff,
						Stage:    s.Stage,
						PassName: s.PassName,
						Function: fnName,
						Address:  last.Address,
						Slot:     fmt.Sprintf("block=b%d", blockID),
						Detail:   fmt.Sprintf("targets=%v want=%v (kind=%s)", last.Targets, wantSuccs, last.Kind),
					}
				}
			}
		}
		if s.Stage == StageAfterFinish {
			for _, b := range s.Blocks {
				if b.LowIRBlock != blockID {
					continue
				}
				if !reflect.DeepEqual(b.Succs, wantSuccs) {
					return &StageDivergence{
						Class:    ClassCompilerDiff,
						Stage:    s.Stage,
						Function: fnName,
						Address:  b.Address,
						Slot:     fmt.Sprintf("block=b%d", blockID),
						Detail:   fmt.Sprintf("SSA succs=%v want=%v", b.Succs, wantSuccs),
					}
				}
			}
		}
	}
	return nil
}

func checkPhiAlignment(snap StageSnapshot, blockID core.BlockID, wantConstsByPred map[core.BlockID]int64) *StageDivergence {
	if snap.SSAFunction == nil {
		return &StageDivergence{
			Class:    ClassToolError,
			Stage:    snap.Stage,
			Function: snap.FunctionName,
			Address:  snap.Address,
			Slot:     fmt.Sprintf("block=b%d", blockID),
			Detail:   "missing SSAFunction in snapshot",
		}
	}
	for _, b := range snap.Blocks {
		if b.LowIRBlock != blockID {
			continue
		}
		if len(b.Phis) == 0 {
			return &StageDivergence{
				Class:    ClassCompilerDiff,
				Stage:    snap.Stage,
				Function: snap.FunctionName,
				Address:  b.Address,
				Slot:     fmt.Sprintf("block=b%d", blockID),
				Detail:   "expected phi node at merge block, found none",
			}
		}
		phi := b.Phis[0]
		if len(phi.Edges) != len(b.Preds) {
			return &StageDivergence{
				Class:    ClassCompilerDiff,
				Stage:    snap.Stage,
				Function: snap.FunctionName,
				Address:  b.Address,
				Slot:     fmt.Sprintf("block=b%d/phi=%s", blockID, phi.Name),
				Detail:   fmt.Sprintf("phi edge count %d != pred count %d (preds=%v edges=%v)", len(phi.Edges), len(b.Preds), b.Preds, phi.Edges),
			}
		}
		for i, pred := range b.Preds {
			want, ok := wantConstsByPred[pred]
			if !ok {
				continue
			}
			val, ok := snap.SSAFunction.GetValueById(phi.Edges[i])
			if !ok || val == nil {
				return &StageDivergence{
					Class:    ClassCompilerDiff,
					Stage:    snap.Stage,
					Function: snap.FunctionName,
					Address:  b.Address,
					Slot:     fmt.Sprintf("block=b%d/pred=b%d", blockID, pred),
					Detail:   fmt.Sprintf("phi edge[%d]=%d unresolved", i, phi.Edges[i]),
				}
			}
			ci, ok := ssa.ToConstInst(val)
			if !ok || ci == nil || ci.Number() != want {
				return &StageDivergence{
					Class:    ClassCompilerDiff,
					Stage:    snap.Stage,
					Function: snap.FunctionName,
					Address:  b.Address,
					Slot:     fmt.Sprintf("block=b%d/pred=b%d", blockID, pred),
					Detail:   fmt.Sprintf("phi edge[%d] for pred b%d got %v want const %d", i, pred, val, want),
				}
			}
		}
		return nil
	}
	return &StageDivergence{
		Class:    ClassCompilerDiff,
		Stage:    snap.Stage,
		Function: snap.FunctionName,
		Address:  snap.Address,
		Slot:     fmt.Sprintf("block=b%d", blockID),
		Detail:   "merge block missing from SSA CFG",
	}
}

func checkMachineLoadsAtBlock(snap StageSnapshot, blockID core.BlockID, minLoads int) *StageDivergence {
	if snap.Machine == nil || snap.SSAFunction == nil {
		return &StageDivergence{
			Class:    ClassToolError,
			Stage:    snap.Stage,
			Function: snap.FunctionName,
			Address:  snap.Address,
			Slot:     fmt.Sprintf("block=b%d", blockID),
			Detail:   "missing machine model",
		}
	}
	var ssaBlockID int64
	for ssaID, lid := range snap.BlockBySSA {
		if lid == blockID {
			ssaBlockID = ssaID
			break
		}
	}
	loads := 0
	for _, eff := range snap.Machine.Effects[snap.SSAFunction] {
		if eff.Kind == ssamachine.Load && eff.Block != nil && eff.Block.GetId() == ssaBlockID {
			if eff.Result != nil {
				if ci, isConst := ssa.ToConstInst(eff.Result); isConst && ci != nil {
					return &StageDivergence{
						Class:    ClassCompilerDiff,
						Stage:    snap.Stage,
						Function: snap.FunctionName,
						Address:  snap.BlockAddr[blockID],
						Slot:     fmt.Sprintf("block=b%d/load-result", blockID),
						Detail:   fmt.Sprintf("load in b%d forwarded stale constant %d instead of reloading memory", blockID, ci.Number()),
					}
				}
			}
			loads++
		}
	}
	if loads < minLoads {
		return &StageDivergence{
			Class:    ClassCompilerDiff,
			Stage:    snap.Stage,
			Function: snap.FunctionName,
			Address:  snap.BlockAddr[blockID],
			Slot:     fmt.Sprintf("block=b%d/loads", blockID),
			Detail:   fmt.Sprintf("machine load effects in b%d = %d, want >= %d (stale slot forwarding suspected)", blockID, loads, minLoads),
		}
	}
	return nil
}

// TestDiffDriverEntrySelfLoop exercises the REAL lowir2ssa pipeline on an
// entry self-loop (red probe before PHI-01) and its preheader positive control.
func TestDiffDriverEntrySelfLoop(t *testing.T) {
	makeEntryLoop := func(withPreheader bool) *core.LowIR {
		b1 := core.Block{
			ID:      1,
			Address: 0x1000,
			Instructions: []core.Instruction{
				dInst(core.OpReadRegister, 1, 64, 0x1000, dOpReg("rdi", 64)),
				dConst(2, 1, 64, 0x1003),
				dInst(core.OpAdd, 3, 64, 0x1003, dOpVal(1, 64), dOpVal(2, 64)),
				dInst(core.OpWriteRegister, 0, 64, 0x1006, dOpReg("rdi", 64), dOpVal(3, 64)),
				dConst(4, 3, 64, 0x1009),
				dInst(core.OpULess, 5, 1, 0x100c, dOpVal(3, 64), dOpVal(4, 64)),
				{Kind: core.OpBranch, Address: 0x100f, Operands: []core.Operand{dOpVal(5, 1)}, Targets: []core.BlockID{1, 2}},
			},
		}
		b2 := core.Block{
			ID:      2,
			Address: 0x1012,
			Instructions: []core.Instruction{
				dInst(core.OpReadRegister, 6, 64, 0x1012, dOpReg("rdi", 64)),
				dInst(core.OpWriteRegister, 0, 64, 0x1014, dOpReg("rax", 64), dOpVal(6, 64)),
				dInst(core.OpReturn, 0, 64, 0x1016, dOpVal(6, 64)),
			},
		}
		blocks := []core.Block{b1, b2}
		name := "r_entry_no_preheader"
		if withPreheader {
			name = "r_entry_with_preheader"
			pre := core.Block{
				ID:      3,
				Address: 0x0ff0,
				Instructions: []core.Instruction{
					{Kind: core.OpJump, Address: 0x0ff0, Targets: []core.BlockID{1}},
				},
			}
			blocks = []core.Block{pre, b1, b2}
		}
		return amd64LowIR(core.Function{Name: name, Address: blocks[0].Address, Blocks: blocks})
	}

	// Positive control: explicit preheader MUST pass across all 3 pipeline modes.
	for _, mode := range standardPipelineModes() {
		run := runStagedLowIR(context.Background(), makeEntryLoop(true), mode)
		defer run.close()
		if run.Err != nil {
			t.Fatalf("positive control %s failed [%s]: %v", mode.Name, run.Class, run.Err)
		}
		snap, ok := run.snapshot(StageAfterFinish, "")
		if !ok {
			t.Fatalf("positive control %s missing StageAfterFinish", mode.Name)
		}
		var header BlockCFGSnapshot
		found := false
		for _, b := range snap.Blocks {
			if b.LowIRBlock == 1 {
				header = b
				found = true
				break
			}
		}
		if !found || len(header.Preds) != 2 {
			t.Fatalf("positive control %s: header b1 preds=%v want 2 preds", mode.Name, header.Preds)
		}
		if len(header.Phis) == 0 || len(header.Phis[0].Edges) != len(header.Preds) {
			t.Fatalf("positive control %s: header b1 phis=%+v want aligned 2-edge phi", mode.Name, header.Phis)
		}
	}

	// Red probe: entry self-loop without preheader (known bug until PHI-01/PHI-02).
	for _, mode := range standardPipelineModes() {
		run := runStagedLowIR(context.Background(), makeEntryLoop(false), mode)
		defer run.close()
		if run.Err != nil {
			t.Fatalf("red probe %s errored [%s]: %v", mode.Name, run.Class, run.Err)
		}
		snap, ok := run.snapshot(StageAfterBackfill, "")
		if !ok {
			t.Fatalf("red probe %s missing StageAfterBackfill", mode.Name)
		}
		var div *StageDivergence
		for _, b := range snap.Blocks {
			if b.LowIRBlock == 1 {
				if len(b.Preds) < 2 {
					div = &StageDivergence{
						Class:    ClassCompilerDiff,
						Stage:    StageAfterBackfill,
						Function: snap.FunctionName,
						Address:  b.Address,
						Slot:     "block=b1/entry-loop",
						Detail:   fmt.Sprintf("entry loop header has preds=%v (missing preheader), phis=%+v", b.Preds, b.Phis),
					}
				} else if len(b.Phis) == 0 || len(b.Phis[0].Edges) != len(b.Preds) {
					div = &StageDivergence{
						Class:    ClassCompilerDiff,
						Stage:    StageAfterBackfill,
						Function: snap.FunctionName,
						Address:  b.Address,
						Slot:     "block=b1/phi",
						Detail:   fmt.Sprintf("entry loop header preds=%v phis=%+v misaligned", b.Preds, b.Phis),
					}
				}
			}
		}
		if div != nil {
			t.Logf("RED_PROBE mode=%s %s", mode.Name, div)
			if runKnownRedStrict() {
				t.Errorf("mode=%s %s", mode.Name, div)
			}
		}
	}
}

// TestDiffDriverReverseExplicitPhi tests explicit OpPhi with matching labels
// (positive control) and reversed labels Targets=[3,2] vs Preds=[2,3] (red probe).
func TestDiffDriverReverseExplicitPhi(t *testing.T) {
	makeExplicitPhi := func(reverse bool) *core.LowIR {
		targets := []core.BlockID{2, 3}
		ops := []core.Operand{dOpVal(1, 64), dOpVal(2, 64)}
		name := "explicit_phi_aligned"
		if reverse {
			targets = []core.BlockID{3, 2}
			ops = []core.Operand{dOpVal(2, 64), dOpVal(1, 64)}
			name = "explicit_phi_reversed"
		}
		phi := core.Instruction{
			Kind:     core.OpPhi,
			Address:  0x1030,
			Operands: ops,
			Results:  []core.Value{{ID: 3, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}},
			Targets:  targets,
		}
		return amd64LowIR(core.Function{
			Name:    name,
			Address: 0x1000,
			Blocks: []core.Block{
				{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 50, 64, 0x1000, dOpReg("rdi", 64)),
					{Kind: core.OpBranch, Address: 0x1004, Operands: []core.Operand{dOpVal(50, 64)}, Targets: []core.BlockID{2, 3}},
				}},
				{ID: 2, Address: 0x1010, Instructions: []core.Instruction{
					dConst(1, 10, 64, 0x1010),
					{Kind: core.OpJump, Address: 0x1014, Targets: []core.BlockID{4}},
				}},
				{ID: 3, Address: 0x1020, Instructions: []core.Instruction{
					dConst(2, 20, 64, 0x1020),
					{Kind: core.OpJump, Address: 0x1024, Targets: []core.BlockID{4}},
				}},
				{ID: 4, Address: 0x1030, Instructions: []core.Instruction{
					phi,
					{Kind: core.OpCall, Address: 0x1032, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "helper"}}, Effects: core.EffectCall | core.EffectUnknown},
					dInst(core.OpWriteRegister, 0, 64, 0x1034, dOpReg("rax", 64), dOpVal(3, 64)),
					dInst(core.OpReturn, 0, 64, 0x1038, dOpVal(3, 64)),
				}},
			},
		})
	}
	want := map[core.BlockID]int64{2: 10, 3: 20}

	// Positive control: aligned explicit OpPhi MUST pass across all 3 modes.
	for _, mode := range standardPipelineModes() {
		run := runStagedLowIR(context.Background(), makeExplicitPhi(false), mode)
		defer run.close()
		if run.Err != nil {
			t.Fatalf("positive control %s failed: %v", mode.Name, run.Err)
		}
		snap, ok := run.snapshot(StageAfterFinish, "")
		if !ok {
			t.Fatalf("positive control %s missing StageAfterFinish", mode.Name)
		}
		if div := checkPhiAlignment(snap, 4, want); div != nil {
			t.Fatalf("positive control %s unexpected divergence: %s", mode.Name, div)
		}
	}

	// Red probe: reversed Targets=[3,2] vs Preds=[2,3] (known bug until PHI-02).
	for _, mode := range standardPipelineModes() {
		run := runStagedLowIR(context.Background(), makeExplicitPhi(true), mode)
		defer run.close()
		if run.Err != nil {
			t.Fatalf("red probe %s failed: %v", mode.Name, run.Err)
		}
		snap, ok := run.snapshot(StageAfterFinish, "")
		if !ok {
			t.Fatalf("red probe %s missing StageAfterFinish", mode.Name)
		}
		if div := checkPhiAlignment(snap, 4, want); div != nil {
			t.Logf("RED_PROBE mode=%s %s", mode.Name, div)
			if runKnownRedStrict() {
				t.Errorf("mode=%s %s", mode.Name, div)
			}
		}
	}
}

// TestDiffDriverConditionalPartialOverwrite tests conditional partial overwrite
// at sp-12 overlapping an 8-byte slot at sp-16 (red probe before MEM-01) alongside
// the non-overlapping sp-8 positive control.
func TestDiffDriverConditionalPartialOverwrite(t *testing.T) {
	makeOverlap := func(name string, storeOff uint64) *core.LowIR {
		return amd64LowIR(core.Function{
			Name:    name,
			Address: 0x2000,
			Blocks: []core.Block{
				{ID: 1, Address: 0x2000, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x2000, dOpReg("rsp", 64)),
					dConst(2, 16, 64, 0x2002),
					dInst(core.OpSub, 3, 64, 0x2004, dOpVal(1, 64), dOpVal(2, 64)),
					dConst(4, 0, 64, 0x2006),
					{Kind: core.OpStore, Address: 0x2008, Operands: []core.Operand{dOpVal(3, 64), dOpVal(4, 64)}, Effects: core.EffectWriteMemory},
					dInst(core.OpReadRegister, 50, 64, 0x200a, dOpReg("rdi", 64)),
					{Kind: core.OpBranch, Address: 0x200c, Operands: []core.Operand{dOpVal(50, 64)}, Targets: []core.BlockID{2, 3}},
				}},
				{ID: 2, Address: 0x2010, Instructions: []core.Instruction{
					dConst(5, storeOff, 64, 0x2010),
					dInst(core.OpSub, 6, 64, 0x2012, dOpVal(1, 64), dOpVal(5, 64)),
					dConst(7, 1, 32, 0x2014),
					{Kind: core.OpStore, Address: 0x2016, Operands: []core.Operand{dOpVal(6, 64), dOpVal(7, 32)}, Effects: core.EffectWriteMemory},
					{Kind: core.OpJump, Address: 0x2018, Targets: []core.BlockID{3}},
				}},
				{ID: 3, Address: 0x2020, Instructions: []core.Instruction{
					{Kind: core.OpLoad, Address: 0x2020, Operands: []core.Operand{dOpVal(3, 64)}, Results: []core.Value{{ID: 8, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadMemory},
					dInst(core.OpWriteRegister, 0, 64, 0x2024, dOpReg("rax", 64), dOpVal(8, 64)),
					dInst(core.OpReturn, 0, 64, 0x2028, dOpVal(8, 64)),
				}},
			},
		})
	}

	// Positive control: non-overlapping store at sp-8 (adjacent to [sp-16, sp-8)).
	for _, mode := range standardPipelineModes() {
		run := runStagedLowIR(context.Background(), makeOverlap("adjacent_sp_minus_8", 8), mode)
		defer run.close()
		if run.Err != nil {
			t.Fatalf("positive control %s failed: %v", mode.Name, run.Err)
		}
		if _, ok := run.snapshot(StageAfterFinish, ""); !ok {
			t.Fatalf("positive control %s missing StageAfterFinish", mode.Name)
		}
	}

	// Red probe: partial overwrite at sp-12 (high half of sp-16) MUST emit reload at join b3.
	for _, mode := range standardPipelineModes() {
		run := runStagedLowIR(context.Background(), makeOverlap("overlap_sp_minus_12", 12), mode)
		defer run.close()
		if run.Err != nil {
			t.Fatalf("red probe %s failed: %v", mode.Name, run.Err)
		}
		snap, ok := run.snapshot(StageAfterFinish, "")
		if !ok {
			t.Fatalf("red probe %s missing StageAfterFinish", mode.Name)
		}
		if div := checkMachineLoadsAtBlock(snap, 3, 1); div != nil {
			t.Logf("RED_PROBE mode=%s %s", mode.Name, div)
			if runKnownRedStrict() {
				t.Errorf("mode=%s %s", mode.Name, div)
			}
		}
	}
}

// TestDiffDriverOneKnownBranch pinpoints the DropUnreachable stage collapsing
// a conditional branch with one external target into an unconditional jump.
func TestDiffDriverOneKnownBranch(t *testing.T) {
	ir := amd64LowIR(core.Function{
		Name:    "outside_taken_branch",
		Address: 0x1000,
		Blocks: []core.Block{
			{ID: 1, Address: 0x1000, Instructions: []core.Instruction{
				dInst(core.OpReadRegister, 50, 64, 0x1000, dOpReg("rdi", 64)),
				{
					Kind:    core.OpBranch,
					Address: 0x1004,
					Operands: []core.Operand{
						dOpVal(50, 64),
						{Kind: core.OperandConstant, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}, Literal: []byte{0x40, 0x40, 0, 0, 0, 0, 0, 0}},
					},
					Targets: []core.BlockID{2},
					Effects: core.EffectUnknown,
				},
			}},
			{ID: 2, Address: 0x1020, Instructions: []core.Instruction{
				dConst(1, 0x1020, 64, 0x1020),
				dInst(core.OpReturn, 0, 64, 0x1024, dOpVal(1, 64)),
			}},
		},
	})

	for _, mode := range standardPipelineModes() {
		run := runStagedLowIR(context.Background(), ir, mode)
		defer run.close()
		if run.Err != nil {
			t.Fatalf("mode %s failed: %v", mode.Name, run.Err)
		}
		var div *StageDivergence
		for _, snap := range run.Snapshots {
			if snap.LowIR == nil {
				continue
			}
			for _, b := range snap.LowIR.Blocks {
				if b.ID != 1 || len(b.Instructions) == 0 {
					continue
				}
				last := b.Instructions[len(b.Instructions)-1]
				if last.Kind != core.OpBranch {
					div = &StageDivergence{
						Class:    ClassCompilerDiff,
						Stage:    snap.Stage,
						PassName: snap.PassName,
						Function: snap.FunctionName,
						Address:  last.Address,
						Slot:     "block=b1/taken=external:0x4040",
						Detail:   fmt.Sprintf("OpBranch collapsed to %s targets=%v operands=%d", last.Kind, last.Targets, len(last.Operands)),
					}
					break
				}
			}
			if div != nil {
				break
			}
		}
		if div != nil {
			t.Logf("RED_PROBE mode=%s %s", mode.Name, div)
			if runKnownRedStrict() {
				t.Errorf("mode=%s %s", mode.Name, div)
			}
		}
	}
}

// TestDiffDriverNegativeControls injects the four required fault classes
// (missing edge, wrong PHI, stale slot read, dropped side effect) plus a tool
// error, and verifies the staged harness catches every single one and reports
// the earliest diverging stage with structured context.
func TestDiffDriverNegativeControls(t *testing.T) {
	// Baseline passing diamond fixture.
	baseDiamond := func() *core.LowIR {
		return amd64LowIR(core.Function{
			Name:    "neg_ctrl_diamond",
			Address: 0x3000,
			Blocks: []core.Block{
				{ID: 1, Address: 0x3000, Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 50, 64, 0x3000, dOpReg("rdi", 64)),
					{Kind: core.OpBranch, Address: 0x3004, Operands: []core.Operand{dOpVal(50, 64)}, Targets: []core.BlockID{2, 3}},
				}},
				{ID: 2, Address: 0x3010, Instructions: []core.Instruction{
					dConst(1, 10, 64, 0x3010),
					{Kind: core.OpJump, Address: 0x3014, Targets: []core.BlockID{4}},
				}},
				{ID: 3, Address: 0x3020, Instructions: []core.Instruction{
					dConst(2, 20, 64, 0x3020),
					{Kind: core.OpJump, Address: 0x3024, Targets: []core.BlockID{4}},
				}},
				{ID: 4, Address: 0x3030, Instructions: []core.Instruction{
					{
						Kind:     core.OpPhi,
						Address:  0x3030,
						Operands: []core.Operand{dOpVal(1, 64), dOpVal(2, 64)},
						Results:  []core.Value{{ID: 3, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}},
						Targets:  []core.BlockID{2, 3},
					},
					dInst(core.OpReturn, 0, 64, 0x3034, dOpVal(3, 64)),
				}},
			},
		})
	}
	mode := standardPipelineModes()[1] // minimal

	// Sanity: unmutated baseline must pass cleanly.
	{
		run := runStagedLowIR(context.Background(), baseDiamond(), mode)
		defer run.close()
		if run.Err != nil {
			t.Fatalf("unmutated baseline failed: %v", run.Err)
		}
		if div := checkBlockHasEdges(run.Snapshots, "neg_ctrl_diamond", 1, []core.BlockID{2, 3}); div != nil {
			t.Fatalf("unmutated baseline edge diff: %s", div)
		}
		snap, _ := run.snapshot(StageAfterFinish, "")
		if div := checkPhiAlignment(snap, 4, map[core.BlockID]int64{2: 10, 3: 20}); div != nil {
			t.Fatalf("unmutated baseline phi diff: %s", div)
		}
	}

	t.Run("InjectMissingEdge", func(t *testing.T) {
		mut := baseDiamond()
		// Fault injection: drop the false branch target (b3).
		mut.Functions[0].Blocks[0].Instructions[1].Targets = []core.BlockID{2}
		run := runStagedLowIR(context.Background(), mut, mode)
		defer run.close()
		div := checkBlockHasEdges(run.Snapshots, "neg_ctrl_diamond", 1, []core.BlockID{2, 3})
		if div == nil || div.Class != ClassCompilerDiff || div.Stage != StageInitialLowIR {
			t.Fatalf("expected missing-edge detection at initial_lowir, got %v", div)
		}
		t.Logf("caught injected missing edge: %s", div)
	})

	t.Run("InjectWrongPhi", func(t *testing.T) {
		mut := baseDiamond()
		// Fault injection: swap OpPhi operands so pred b2 receives 20 instead of 10.
		phi := &mut.Functions[0].Blocks[3].Instructions[0]
		phi.Operands[0], phi.Operands[1] = phi.Operands[1], phi.Operands[0]
		run := runStagedLowIR(context.Background(), mut, mode)
		defer run.close()
		snap, _ := run.snapshot(StageAfterFinish, "")
		div := checkPhiAlignment(snap, 4, map[core.BlockID]int64{2: 10, 3: 20})
		if div == nil || div.Class != ClassCompilerDiff || div.Stage != StageAfterFinish {
			t.Fatalf("expected wrong-phi detection at after_finish, got %v", div)
		}
		t.Logf("caught injected wrong phi: %s", div)
	})

	t.Run("InjectStaleSlotRead", func(t *testing.T) {
		// Unmutated baseline: unknown pointer store forces a real reload at load.
		makeDynamicLoad := func(mutateToStaleConst bool) *core.LowIR {
			b1 := core.Block{
				ID:      1,
				Address: 0x4000,
				Instructions: []core.Instruction{
					dInst(core.OpReadRegister, 1, 64, 0x4000, dOpReg("rsp", 64)),
					dConst(2, 16, 64, 0x4002),
					dInst(core.OpSub, 3, 64, 0x4004, dOpVal(1, 64), dOpVal(2, 64)),
					dConst(4, 0, 64, 0x4006),
					{Kind: core.OpStore, Address: 0x4008, Operands: []core.Operand{dOpVal(3, 64), dOpVal(4, 64)}, Effects: core.EffectWriteMemory},
					dInst(core.OpReadRegister, 5, 64, 0x400a, dOpReg("rdi", 64)),
					dConst(6, 2, 64, 0x400c),
					{Kind: core.OpStore, Address: 0x400e, Operands: []core.Operand{dOpVal(5, 64), dOpVal(6, 64)}, Effects: core.EffectWriteMemory},
					{Kind: core.OpLoad, Address: 0x4010, Operands: []core.Operand{dOpVal(3, 64)}, Results: []core.Value{{ID: 7, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadMemory},
					dInst(core.OpReturn, 0, 64, 0x4014, dOpVal(7, 64)),
				},
			}
			if mutateToStaleConst {
				// Fault injection: replace reload with stale constant 0.
				b1.Instructions[8] = dConst(7, 0, 64, 0x4010)
			}
			return amd64LowIR(core.Function{Name: "neg_ctrl_stale_read", Address: 0x4000, Blocks: []core.Block{b1}})
		}
		okRun := runStagedLowIR(context.Background(), makeDynamicLoad(false), mode)
		defer okRun.close()
		okSnap, _ := okRun.snapshot(StageAfterFinish, "")
		if div := checkMachineLoadsAtBlock(okSnap, 1, 1); div != nil {
			t.Fatalf("unmutated dynamic load baseline failed: %s", div)
		}

		badRun := runStagedLowIR(context.Background(), makeDynamicLoad(true), mode)
		defer badRun.close()
		badSnap, _ := badRun.snapshot(StageAfterFinish, "")
		div := checkMachineLoadsAtBlock(badSnap, 1, 1)
		if div == nil || div.Class != ClassCompilerDiff || div.Stage != StageAfterFinish {
			t.Fatalf("expected stale-slot-read detection at after_finish, got %v", div)
		}
		t.Logf("caught injected stale slot read: %s", div)
	})

	t.Run("InjectDroppedSideEffect", func(t *testing.T) {
		makeSideEffects := func(dropSecondStore bool) *core.LowIR {
			insts := []core.Instruction{
				dInst(core.OpReadRegister, 1, 64, 0x5000, dOpReg("rdi", 64)),
				dConst(2, 0x11, 64, 0x5002),
				{Kind: core.OpStore, Address: 0x5004, Operands: []core.Operand{dOpVal(1, 64), dOpVal(2, 64)}, Effects: core.EffectWriteMemory | core.EffectVolatile},
				dConst(3, 0x22, 64, 0x5008),
				{Kind: core.OpStore, Address: 0x500a, Operands: []core.Operand{dOpVal(1, 64), dOpVal(3, 64)}, Effects: core.EffectWriteMemory | core.EffectVolatile},
				dInst(core.OpReturn, 0, 64, 0x5010, dOpVal(3, 64)),
			}
			if dropSecondStore {
				// Fault injection: drop second observable store.
				insts = append(insts[:4], insts[5:]...)
			}
			return amd64LowIR(core.Function{
				Name:    "neg_ctrl_side_effect",
				Address: 0x5000,
				Blocks:  []core.Block{{ID: 1, Address: 0x5000, Instructions: insts}},
			})
		}
		countStores := func(snap StageSnapshot) int {
			n := 0
			for _, eff := range snap.Machine.Effects[snap.SSAFunction] {
				if eff.Kind == ssamachine.Store {
					n++
				}
			}
			return n
		}
		okRun := runStagedLowIR(context.Background(), makeSideEffects(false), mode)
		defer okRun.close()
		okSnap, _ := okRun.snapshot(StageAfterFinish, "")
		if got := countStores(okSnap); got != 2 {
			t.Fatalf("unmutated side-effect baseline stores=%d want 2", got)
		}

		badRun := runStagedLowIR(context.Background(), makeSideEffects(true), mode)
		defer badRun.close()
		badSnap, _ := badRun.snapshot(StageAfterFinish, "")
		if got := countStores(badSnap); got == 2 {
			t.Fatalf("dropped side-effect mutation was not detected (stores=%d)", got)
		}
		div := StageDivergence{
			Class:    ClassCompilerDiff,
			Stage:    StageAfterFinish,
			Function: badSnap.FunctionName,
			Address:  0x500a,
			Slot:     "machine.stores",
			Detail:   fmt.Sprintf("observable store effects=%d want 2", countStores(badSnap)),
		}
		t.Logf("caught injected dropped side effect: %s", div)
	})

	t.Run("SeparateToolErrorFromCompilerDiff", func(t *testing.T) {
		badMode := pipelineMode{Name: "bogus-pass", Passes: []string{"nonexistent-pass-xyz"}}
		run := runStagedLowIR(context.Background(), baseDiamond(), badMode)
		defer run.close()
		if run.Err == nil || run.Class != ClassToolError {
			t.Fatalf("expected TOOL_ERROR for invalid pass name, got class=%q err=%v", run.Class, run.Err)
		}
		nilRun := runStagedLowIR(context.Background(), nil, mode)
		if nilRun.Err == nil || nilRun.Class != ClassToolError {
			t.Fatalf("expected TOOL_ERROR for nil LowIR, got class=%q err=%v", nilRun.Class, nilRun.Err)
		}
		t.Logf("tool error cleanly separated from compiler diff: class=%s err=%v", run.Class, run.Err)
	})
}
