package reify_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa/pass"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssamachine"
	"github.com/yaklang/yaklang/common/yak/reify/loader/arch/amd64"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

// observedProjection matches tools/compare.py's exact 93-key schema.
type observedProjection struct {
	Phi    map[string]any `json:"phi"`
	Lift   map[string]any `json:"lift"`
	Memory map[string]any `json:"memory"`
}

type vectorReport struct {
	Suite      string
	ID         string
	Stage      string
	Outcome    DiffOutcome
	Got        any
	Want       any
	Diagnostic string
}

// promotedGreenVectors lists vector IDs that are enforced as hard failures in
// default `go test` once their corresponding fix cards have landed.
// Additional IDs are added here as each downstream task completes.
var promotedGreenVectors = map[string]bool{
	// PHI-01..PHI-04: all 29/29 PHI vectors permanently enforced green.
	"phi/G01": true, "phi/G02": true, "phi/G03": true, "phi/G04": true, "phi/G05": true,
	"phi/G06": true, "phi/G07": true, "phi/G08": true, "phi/G09": true, "phi/G10": true,
	"phi/B01": true, "phi/B02": true, "phi/B03": true, "phi/B04": true, "phi/B05": true,
	"phi/B06": true, "phi/B07": true, "phi/B08": true, "phi/B09": true, "phi/B10": true,
	"phi/B11": true, "phi/B12": true,
	"phi/C01": true, "phi/C02": true, "phi/C03": true, "phi/C04": true,
	"phi/R01": true, "phi/R02": true, "phi/R03": true,
	// LIFT-01..LIFT-05: all 40/40 lift vectors permanently enforced green.
	"lift/L1-a": true, "lift/L1-b": true, "lift/L1-c": true, "lift/L1-d": true, "lift/L1-e": true, "lift/L1-f": true,
	"lift/L2-a": true, "lift/L2-b": true, "lift/L2-c": true, "lift/L2-d": true, "lift/L2-e": true, "lift/L2-f": true,
	"lift/L3-a": true, "lift/L3-b": true, "lift/L3-c": true, "lift/L3-d": true, "lift/L3-e": true, "lift/L3-f": true,
	"lift/L3-g": true, "lift/L3-h": true, "lift/L3-i": true, "lift/L3-j": true, "lift/L3-k": true, "lift/L3-l": true,
	"lift/L3-m": true, "lift/L3-n": true, "lift/L3-o": true, "lift/L3-p": true,
	"lift/L4-a": true, "lift/L4-b": true, "lift/L4-c": true, "lift/L4-d": true, "lift/L4-e": true,
	"lift/L5-a": true, "lift/L5-b": true, "lift/L5-c": true, "lift/L5-d": true, "lift/L5-e": true, "lift/L5-f": true, "lift/L5-g": true,
	// MEM-01..MEM-04: all 24/24 memory vectors permanently enforced green.
	"memory/A1": true, "memory/A2": true, "memory/A3": true, "memory/A4": true, "memory/A5": true, "memory/A6": true,
	"memory/B1": true, "memory/B2": true, "memory/B3": true, "memory/B4": true, "memory/B5": true, "memory/B6": true,
	"memory/C1": true, "memory/C2": true, "memory/C3": true, "memory/C4": true, "memory/C5": true, "memory/C6": true,
	"memory/D1": true, "memory/D2": true, "memory/D3": true, "memory/D4": true, "memory/D5": true, "memory/D6": true,
}

// TestDiffAll93Vectors runs REAL production Reify code across all 93 fixed
// vectors (29 phi + 40 lift + 24 memory), never copying `want`/`expected` into
// observed output. When REIFY_OBSERVED_OUT is set, writes UTF-8 JSON compatible
// with tools/compare.py. When REIFY_RUN_KNOWN_RED=1, enforces strict 93/93 match.
func TestDiffAll93Vectors(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()
	strictRed := os.Getenv("REIFY_RUN_KNOWN_RED") == "1"

	phiRows := loadPhiVectors(t)
	liftRows := loadLiftVectors(t)
	memRows := loadMemoryCases(t)

	obs := observedProjection{
		Phi:    make(map[string]any, len(phiRows)),
		Lift:   make(map[string]any, len(liftRows)),
		Memory: make(map[string]any, len(memRows)),
	}
	var reports []vectorReport

	// 1. PHI (29 vectors)
	for _, row := range phiRows {
		got, stage, diag := observePhiVector(ctx, tmpDir, row)
		obs.Phi[row.ID] = got
		want := oracleEvalPhi(row)
		outcome := OutcomeMatch
		if canonicalJSON(got) != canonicalJSON(want) {
			outcome = OutcomeDiff
		}
		reports = append(reports, vectorReport{
			Suite: "phi", ID: row.ID, Stage: stage, Outcome: outcome, Got: got, Want: want, Diagnostic: diag,
		})
	}

	// 2. LIFT (40 vectors)
	for _, row := range liftRows {
		id := row[0].(string)
		got, stage, diag := observeLiftVector(ctx, tmpDir, row)
		obs.Lift[id] = got
		want := oracleEvalLift(row)
		outcome := OutcomeMatch
		if canonicalJSON(got) != canonicalJSON(want) {
			outcome = OutcomeDiff
		}
		reports = append(reports, vectorReport{
			Suite: "lift", ID: id, Stage: stage, Outcome: outcome, Got: got, Want: want, Diagnostic: diag,
		})
	}

	// 3. MEMORY (24 vectors)
	for _, row := range memRows {
		got, stage, diag := observeMemoryVector(ctx, tmpDir, row)
		obs.Memory[row.ID] = got
		want := oracleEvalMemory(row)
		outcome := OutcomeMatch
		if canonicalJSON(got) != canonicalJSON(want) {
			outcome = OutcomeDiff
		}
		reports = append(reports, vectorReport{
			Suite: "memory", ID: row.ID, Stage: stage, Outcome: outcome, Got: got, Want: want, Diagnostic: diag,
		})
	}

	if len(obs.Phi) != 29 || len(obs.Lift) != 40 || len(obs.Memory) != 24 {
		t.Fatalf("incomplete projection counts: phi=%d lift=%d memory=%d", len(obs.Phi), len(obs.Lift), len(obs.Memory))
	}

	if outPath := os.Getenv("REIFY_OBSERVED_OUT"); outPath != "" {
		if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
			t.Fatalf("mkdir observed out: %v", err)
		}
		raw, err := json.MarshalIndent(obs, "", "  ")
		if err != nil {
			t.Fatalf("marshal observed.json: %v", err)
		}
		if err := os.WriteFile(outPath, append(raw, '\n'), 0o644); err != nil {
			t.Fatalf("write observed.json: %v", err)
		}
		t.Logf("wrote real 93-vector observed projection to %s", outPath)
	}

	if csvPath := os.Getenv("REIFY_RESULTS_CSV"); csvPath != "" {
		if err := os.MkdirAll(filepath.Dir(csvPath), 0o755); err != nil {
			t.Fatalf("mkdir results.csv: %v", err)
		}
		var sb strings.Builder
		sb.WriteString("suite,id,stage,outcome,got,want,diagnostic\n")
		for _, r := range reports {
			sb.WriteString(fmt.Sprintf("%s,%s,%s,%s,%q,%q,%q\n",
				r.Suite, r.ID, r.Stage, r.Outcome, canonicalJSON(r.Got), canonicalJSON(r.Want), r.Diagnostic))
		}
		if err := os.WriteFile(csvPath, []byte(sb.String()), 0o644); err != nil {
			t.Fatalf("write results.csv: %v", err)
		}
	}

	counts := map[string][2]int{}
	for _, r := range reports {
		c := counts[r.Suite]
		c[1]++
		if r.Outcome == OutcomeMatch {
			c[0]++
		} else {
			key := r.Suite + "/" + r.ID
			t.Logf("VECTOR_DIFF %s stage=%s got=%s want=%s diag=%s", key, r.Stage, canonicalJSON(r.Got), canonicalJSON(r.Want), r.Diagnostic)
			if strictRed || promotedGreenVectors[key] {
				t.Errorf("%s (%s): got=%s want=%s diag=%s", key, r.Stage, canonicalJSON(r.Got), canonicalJSON(r.Want), r.Diagnostic)
			}
		}
		counts[r.Suite] = c
	}
	t.Logf("93-VECTOR SUMMARY: phi=%d/%d lift=%d/%d memory=%d/%d total=%d/93",
		counts["phi"][0], counts["phi"][1],
		counts["lift"][0], counts["lift"][1],
		counts["memory"][0], counts["memory"][1],
		counts["phi"][0]+counts["lift"][0]+counts["memory"][0])
}

// ============================================================================
// LowIR builder helpers for real production conversion
// ============================================================================

func vecLowIR(order core.ByteOrder, fn core.Function) *core.LowIR {
	if order == "" {
		order = core.LittleEndian
	}
	return &core.LowIR{
		Target: core.Target{OS: "linux", Architecture: core.ArchAMD64, Bits: 64, ByteOrder: order},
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

func vOpVal(id core.ValueID, bits uint16) core.Operand {
	return core.Operand{Kind: core.OperandValue, Type: core.ValueType{Kind: core.TypeInteger, Bits: bits}, Value: id}
}

func vOpPtr(id core.ValueID) core.Operand {
	return core.Operand{Kind: core.OperandValue, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}, Value: id}
}

func vOpReg(name string, bits uint16) core.Operand {
	return core.Operand{Kind: core.OperandRegister, Type: core.ValueType{Kind: core.TypeInteger, Bits: bits}, Name: name}
}

func vConst(id core.ValueID, val uint64, bits uint16, addr uint64) core.Instruction {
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

func vConstBytes(id core.ValueID, lit []byte, bits uint16, addr uint64) core.Instruction {
	return core.Instruction{
		Kind:     core.OpConstant,
		Address:  addr,
		Operands: []core.Operand{{Kind: core.OperandConstant, Type: core.ValueType{Kind: core.TypeInteger, Bits: bits}, Literal: append([]byte(nil), lit...)}},
		Results:  []core.Value{{ID: id, Type: core.ValueType{Kind: core.TypeInteger, Bits: bits}}},
	}
}

func vInst(kind core.Opcode, res core.ValueID, bits uint16, addr uint64, ops ...core.Operand) core.Instruction {
	ins := core.Instruction{Kind: kind, Address: addr, Operands: ops}
	if res != 0 {
		ins.Results = []core.Value{{ID: res, Type: core.ValueType{Kind: core.TypeInteger, Bits: bits}}}
	}
	return ins
}

// ============================================================================
// Part A: 29 PHI vector adapters (G01-G10, B01-B12, C01-C04, R01-R03)
// ============================================================================

func observePhiVector(ctx context.Context, tmpDir string, v phiVector) (any, string, string) {
	switch v.ID[0] {
	case 'G':
		return observePhiGraph(ctx, v)
	case 'B':
		return observePhiBind(ctx, v)
	case 'C':
		return observePhiParallelCopy(ctx, tmpDir, v)
	case 'R':
		return observePhiRecurrence(ctx, tmpDir, v)
	default:
		return "UNSUPPORTED", "tool", "unknown phi kind"
	}
}

func observePhiGraph(ctx context.Context, v phiVector) (any, string, string) {
	// Collect symbolic nodes in deterministic first-seen order starting with Entry.
	nameToID := map[string]core.BlockID{}
	idToName := map[core.BlockID]string{}
	usedNames := map[string]bool{}
	var nodeOrder []string
	addNode := func(n string) core.BlockID {
		if id, ok := nameToID[n]; ok {
			return id
		}
		id := core.BlockID(len(nodeOrder) + 1)
		nameToID[n] = id
		idToName[id] = n
		usedNames[n] = true
		nodeOrder = append(nodeOrder, n)
		return id
	}
	addNode(v.Entry)

	outEdges := map[string][]string{}
	firstEdgePredOrder := map[string][]string{}
	seenPredOrder := map[string]map[string]bool{}
	for _, eStr := range v.Edges {
		parts := strings.Fields(eStr)
		src, dst := parts[0], parts[1]
		addNode(src)
		addNode(dst)
		outEdges[src] = append(outEdges[src], dst)
		if seenPredOrder[dst] == nil {
			seenPredOrder[dst] = map[string]bool{}
		}
		if !seenPredOrder[dst][src] {
			seenPredOrder[dst][src] = true
			firstEdgePredOrder[dst] = append(firstEdgePredOrder[dst], src)
		}
	}

	nextVal := core.ValueID(1)
	newVal := func() core.ValueID {
		id := nextVal
		nextVal++
		return id
	}

	blocks := make([]core.Block, 0, len(nodeOrder))
	for i, name := range nodeOrder {
		bid := nameToID[name]
		addr := uint64(0x1000 + i*0x10)
		succs := outEdges[name]
		var insts []core.Instruction
		switch len(succs) {
		case 0:
			c := newVal()
			insts = append(insts, vConst(c, uint64(bid), 64, addr), vInst(core.OpReturn, 0, 64, addr+4, vOpVal(c, 64)))
		case 1:
			insts = append(insts, core.Instruction{Kind: core.OpJump, Address: addr, Targets: []core.BlockID{nameToID[succs[0]]}})
		case 2:
			cond := newVal()
			insts = append(insts,
				vInst(core.OpReadRegister, cond, 64, addr, vOpReg("rdi", 64)),
				core.Instruction{Kind: core.OpBranch, Address: addr + 4, Operands: []core.Operand{vOpVal(cond, 64)}, Targets: []core.BlockID{nameToID[succs[0]], nameToID[succs[1]]}},
			)
		default:
			key := newVal()
			insts = append(insts, vInst(core.OpReadRegister, key, 64, addr, vOpReg("rdi", 64)))
			// OpSwitch: Operands[0]=key, Operands[1..]=case consts; Targets[0]=default, Targets[1..]=case targets.
			ops := []core.Operand{vOpVal(key, 64)}
			targs := []core.BlockID{nameToID[succs[0]]}
			for ci := 1; ci < len(succs); ci++ {
				cv := newVal()
				insts = append(insts, vConst(cv, uint64(ci), 64, addr+uint64(ci)))
				ops = append(ops, vOpVal(cv, 64))
				targs = append(targs, nameToID[succs[ci]])
			}
			insts = append(insts, core.Instruction{Kind: core.OpSwitch, Address: addr + 8, Operands: ops, Targets: targs})
		}
		blocks = append(blocks, core.Block{ID: bid, Address: addr, Instructions: insts})
	}

	ir := vecLowIR(core.LittleEndian, core.Function{Name: "phi_" + v.ID, Address: 0x1000, Blocks: blocks})
	var finishSnap lowir2ssa.StageSnapshot
	res, err := lowir2ssa.Convert(ctx, ir,
		lowir2ssa.WithProgramCache(ssa.ProgramCacheMemory),
		lowir2ssa.WithLowIRPasses(pass.PassDropUnreachable, pass.PassReversePostorder),
		lowir2ssa.WithStageObserver(func(s lowir2ssa.StageSnapshot) {
			if s.Stage == lowir2ssa.StageAfterFinish {
				finishSnap = s
			}
		}),
	)
	if err != nil {
		return map[string]any{"error": err.Error()}, "ssa_finish", err.Error()
	}
	defer func() {
		if res.Program != nil {
			if res.Program.Cache != nil && !res.Program.Cache.IsClosed() {
				res.Program.Cache.CloseWithoutSave()
			}
			_ = res.Program.Close()
		}
	}()

	// Name any synthetic entry preheader block created by production (e.g. PHI-01).
	synthName := func() string {
		for i := 0; ; i++ {
			cand := "P"
			if i > 0 {
				cand = fmt.Sprintf("P%d", i)
			}
			if !usedNames[cand] {
				usedNames[cand] = true
				return cand
			}
		}
	}
	nameForBlock := func(id core.BlockID) string {
		if n, ok := idToName[id]; ok {
			return n
		}
		n := synthName()
		idToName[id] = n
		return n
	}

	if len(finishSnap.Blocks) == 0 {
		return map[string]any{"error": "empty SSA CFG"}, "ssa_finish", "empty SSA CFG"
	}
	entryName := nameForBlock(finishSnap.Blocks[0].LowIRBlock)

	// Real SSA edges and dominator-proven back-edges from production lowir2ssa.
	realPredsByName := map[string][]string{}
	var realEdges [][2]string
	seenEdge := map[[2]string]bool{}
	backSet := map[[2]string]bool{}
	var backList []string
	for _, b := range finishSnap.Blocks {
		bn := nameForBlock(b.LowIRBlock)
		var ps []string
		for _, pid := range b.Preds {
			pn := nameForBlock(pid)
			ps = append(ps, pn)
		}
		realPredsByName[bn] = ps
		for _, sid := range b.Succs {
			sn := nameForBlock(sid)
			edge := [2]string{bn, sn}
			if !seenEdge[edge] {
				seenEdge[edge] = true
				realEdges = append(realEdges, edge)
			}
			// Report dominator-proven back-edges computed by production lowir2ssa.
			if finishSnap.BackEdges[[2]core.BlockID{b.LowIRBlock, sid}] {
				if !backSet[edge] {
					backSet[edge] = true
					backList = append(backList, bn+" "+sn)
				}
			}
		}
	}
	sort.Strings(backList)
	if backList == nil {
		backList = []string{}
	}

	// Project sampled preds in first-edge-appearance order (per EVIDENCE.md),
	// keeping real duplicates/missing/extra preds intact without faking.
	wantMap := v.Want.(map[string]any)
	wantPreds := wantMap["preds"].(map[string]any)
	projPreds := map[string][]string{}
	for node := range wantPreds {
		actual := realPredsByName[node]
		// Count occurrences in actual preds.
		rem := map[string]int{}
		for _, p := range actual {
			rem[p]++
		}
		var ordered []string
		// Preheader (synthetic entry) always appears first if present in actual.
		if entryName != v.Entry && rem[entryName] > 0 {
			for rem[entryName] > 0 {
				ordered = append(ordered, entryName)
				rem[entryName]--
			}
		}
		for _, p := range firstEdgePredOrder[node] {
			for rem[p] > 0 {
				ordered = append(ordered, p)
				rem[p]--
			}
		}
		// Append any remaining actual preds in their real SSA order.
		for _, p := range actual {
			for rem[p] > 0 {
				ordered = append(ordered, p)
				rem[p]--
			}
		}
		if ordered == nil {
			ordered = []string{}
		}
		projPreds[node] = ordered
	}

	// Compute multi-entry SCCs on residual graph (realEdges minus production back edges).
	var rest [][2]string
	for _, e := range realEdges {
		if !backSet[e] {
			rest = append(rest, e)
		}
	}
	allReach := oracleReach(entryName, realEdges, "")
	paths := map[string]map[string]bool{}
	for a := range allReach {
		paths[a] = oracleReach(a, rest, "")
	}
	multiSet := map[string]bool{}
	for a := range paths {
		var comp []string
		compSet := map[string]bool{}
		for b := range paths[a] {
			if paths[b][a] {
				comp = append(comp, b)
				compSet[b] = true
			}
		}
		incoming := map[string]bool{}
		for _, e := range realEdges {
			if compSet[e[1]] && !compSet[e[0]] {
				incoming[e[1]] = true
			}
		}
		if len(incoming) > 1 {
			sort.Strings(comp)
			multiSet[strings.Join(comp, " ")] = true
		}
	}
	multi := make([]string, 0, len(multiSet))
	for m := range multiSet {
		multi = append(multi, m)
	}
	sort.Strings(multi)

	return map[string]any{
		"entry": entryName,
		"preds": projPreds,
		"back":  backList,
		"multi": multi,
	}, "ssa_finish", ""
}

func observePhiBind(ctx context.Context, v phiVector) (any, string, string) {
	// Map unique pred names to distinct BlockIDs; entry=1, merge=last.
	nameToID := map[string]core.BlockID{}
	var uniquePreds []string
	predCount := map[string]int{}
	for _, p := range v.Preds {
		predCount[p]++
		if _, ok := nameToID[p]; !ok {
			uniquePreds = append(uniquePreds, p)
			nameToID[p] = core.BlockID(len(uniquePreds) + 1)
		}
	}
	// Also allocate block IDs for any foreign pred mentioned in inputs (outside CFG).
	nextBlockID := core.BlockID(len(uniquePreds) + 2)
	mergeID := nextBlockID
	nextBlockID++
	for _, pair := range v.Inputs {
		if pair[0] != nil {
			p := pair[0].(string)
			if _, ok := nameToID[p]; !ok {
				nameToID[p] = nextBlockID
				nextBlockID++
			}
		}
	}

	nextVal := core.ValueID(1)
	newVal := func() core.ValueID {
		id := nextVal
		nextVal++
		return id
	}

	// Build entry block dispatching to uniquePreds in exact order.
	var blocks []core.Block
	entryKey := newVal()
	entryInsts := []core.Instruction{vInst(core.OpReadRegister, entryKey, 64, 0x1000, vOpReg("rdi", 64))}
	switch len(uniquePreds) {
	case 1:
		entryInsts = append(entryInsts, core.Instruction{Kind: core.OpJump, Address: 0x1004, Targets: []core.BlockID{nameToID[uniquePreds[0]]}})
	case 2:
		entryInsts = append(entryInsts, core.Instruction{Kind: core.OpBranch, Address: 0x1004, Operands: []core.Operand{vOpVal(entryKey, 64)}, Targets: []core.BlockID{nameToID[uniquePreds[0]], nameToID[uniquePreds[1]]}})
	default:
		ops := []core.Operand{vOpVal(entryKey, 64)}
		targs := []core.BlockID{nameToID[uniquePreds[0]]}
		for i := 1; i < len(uniquePreds); i++ {
			cv := newVal()
			entryInsts = append(entryInsts, vConst(cv, uint64(i), 64, 0x1004+uint64(i)))
			ops = append(ops, vOpVal(cv, 64))
			targs = append(targs, nameToID[uniquePreds[i]])
		}
		entryInsts = append(entryInsts, core.Instruction{Kind: core.OpSwitch, Address: 0x100c, Operands: ops, Targets: targs})
	}
	blocks = append(blocks, core.Block{ID: 1, Address: 0x1000, Instructions: entryInsts})

	// Build each predecessor block and define values referenced by inputs.
	var phiOps []core.Operand
	var phiTargets []core.BlockID
	valTagByConst := map[int64]any{}
	var symPhiVal core.ValueID
	predExtraInsts := map[core.BlockID][]core.Instruction{}
	var mergeLeading []core.Instruction
	for _, pair := range v.Inputs {
		var tid core.BlockID
		if pair[0] != nil {
			tid = nameToID[pair[0].(string)]
		}
		var op core.Operand
		if pair[1] == nil {
			// Unresolved value ID (never defined).
			op = vOpVal(99999, 64)
		} else if s, ok := pair[1].(string); ok {
			// Symbolic phi reference ("phiB"): define an explicit phi in merge/pred.
			if symPhiVal == 0 {
				symPhiVal = newVal()
				cSelf := newVal()
				predExtraInsts[nameToID[uniquePreds[0]]] = append(predExtraInsts[nameToID[uniquePreds[0]]], vConst(cSelf, 77777, 64, 0x1050))
				// Reference an explicit helper phi in block B (or merge).
				mergeLeading = append(mergeLeading, core.Instruction{
					Kind:     core.OpPhi,
					Address:  0x1100,
					Operands: []core.Operand{vOpVal(cSelf, 64), vOpVal(cSelf, 64)},
					Results:  []core.Value{{ID: symPhiVal, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}},
					Targets:  []core.BlockID{nameToID[uniquePreds[0]], nameToID[uniquePreds[len(uniquePreds)-1]]},
				})
				_ = s
			}
			op = vOpVal(symPhiVal, 64)
		} else {
			num := jsonInt64(pair[1])
			cid := newVal()
			hostBlock := tid
			if hostBlock == 0 || predCount[pair[0].(string)] == 0 {
				hostBlock = nameToID[uniquePreds[0]]
			}
			predExtraInsts[hostBlock] = append(predExtraInsts[hostBlock], vConst(cid, uint64(num), 64, 0x1020+uint64(cid)))
			valTagByConst[num] = int(num)
			op = vOpVal(cid, 64)
		}
		phiOps = append(phiOps, op)
		if pair[0] != nil {
			phiTargets = append(phiTargets, tid)
		}
	}

	for i, p := range uniquePreds {
		bid := nameToID[p]
		addr := uint64(0x1020 + i*0x20)
		insts := append([]core.Instruction(nil), predExtraInsts[bid]...)
		if predCount[p] > 1 {
			// Duplicate predecessor edge (e.g. B11: preds=["L","L"]): branch both arms to merge.
			cond := newVal()
			insts = append(insts,
				vInst(core.OpReadRegister, cond, 64, addr, vOpReg("rsi", 64)),
				core.Instruction{Kind: core.OpBranch, Address: addr + 4, Operands: []core.Operand{vOpVal(cond, 64)}, Targets: []core.BlockID{mergeID, mergeID}},
			)
		} else {
			insts = append(insts, core.Instruction{Kind: core.OpJump, Address: addr + 4, Targets: []core.BlockID{mergeID}})
		}
		blocks = append(blocks, core.Block{ID: bid, Address: addr, Instructions: insts})
	}

	resID := newVal()
	mergeInsts := append([]core.Instruction(nil), mergeLeading...)
	mergeInsts = append(mergeInsts,
		core.Instruction{
			Kind:     core.OpPhi,
			Address:  0x1110,
			Operands: phiOps,
			Results:  []core.Value{{ID: resID, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}},
			Targets:  phiTargets,
		},
		vInst(core.OpReturn, 0, 64, 0x1114, vOpVal(resID, 64)),
	)
	blocks = append(blocks, core.Block{ID: mergeID, Address: 0x1100, Instructions: mergeInsts})

	ir := vecLowIR(core.LittleEndian, core.Function{Name: "phi_" + v.ID, Address: 0x1000, Blocks: blocks})
	var finishSnap lowir2ssa.StageSnapshot
	res, err := lowir2ssa.Convert(ctx, ir,
		lowir2ssa.WithProgramCache(ssa.ProgramCacheMemory),
		lowir2ssa.WithLowIRPasses(pass.PassDropUnreachable, pass.PassReversePostorder),
		lowir2ssa.WithStageObserver(func(s lowir2ssa.StageSnapshot) {
			if s.Stage == lowir2ssa.StageAfterFinish {
				finishSnap = s
			}
		}),
	)
	if err != nil {
		return classifyPhiReject(err.Error()), "ssa_finish", err.Error()
	}
	defer func() {
		if res.Program != nil {
			if res.Program.Cache != nil && !res.Program.Cache.IsClosed() {
				res.Program.Cache.CloseWithoutSave()
			}
			_ = res.Program.Close()
		}
	}()

	for _, d := range res.Diagnostics {
		if rej := classifyPhiReject(d.Code + " " + d.Message); rej != "" {
			return rej, "ssa_finish", d.Code + ": " + d.Message
		}
	}

	// Inspect the actual emitted SSA Phi for resID at mergeID.
	targetPhiName := fmt.Sprintf("phi_%d", resID)
	for _, b := range finishSnap.Blocks {
		if b.LowIRBlock != mergeID {
			continue
		}
		for _, p := range b.Phis {
			if p.Name != targetPhiName {
				continue
			}
			decodeEdge := func(eid int64) any {
				val, ok := finishSnap.SSAFunction.GetValueById(eid)
				if !ok || val == nil {
					return nil
				}
				if ci, ok := ssa.ToConstInst(val); ok && ci != nil {
					return int(ci.Number())
				}
				if _, ok := ssa.ToPhi(val); ok {
					return "phiB"
				}
				if _, ok := ssa.ToUndefined(val); ok {
					return "UNDEFINED:" + val.GetName()
				}
				return val.GetName()
			}
			// Project by actual SSA predecessor identity (b.Preds[i] -> p.Edges[i])
			// onto the sample's declared v.Preds order, preserving any length or
			// binding mismatch verbatim.
			if len(p.Edges) == len(b.Preds) && len(b.Preds) == len(v.Preds) {
				byPred := make(map[core.BlockID]int64, len(b.Preds))
				for i, pid := range b.Preds {
					byPred[pid] = p.Edges[i]
				}
				out := make([]any, 0, len(v.Preds))
				allFound := true
				for _, pname := range v.Preds {
					eid, ok := byPred[nameToID[pname]]
					if !ok {
						allFound = false
						break
					}
					out = append(out, decodeEdge(eid))
				}
				if allFound {
					return out, "ssa_finish", ""
				}
			}
			out := make([]any, 0, len(p.Edges))
			for _, eid := range p.Edges {
				out = append(out, decodeEdge(eid))
			}
			return out, "ssa_finish", ""
		}
	}
	return "MISSING_PHI", "ssa_finish", "phi not emitted"
}

func classifyPhiReject(msg string) string {
	upper := strings.ToUpper(msg)
	for _, tag := range []string{"AMBIGUOUS", "UNLABELED", "FOREIGN", "DUPLICATE", "UNRESOLVED", "MISSING"} {
		if strings.Contains(upper, "PHI-"+tag) || strings.Contains(upper, "PHI_"+tag) || strings.Contains(upper, "PHI "+tag) {
			return tag
		}
	}
	return ""
}

func observePhiParallelCopy(ctx context.Context, tmpDir string, v phiVector) (any, string, string) {
	// Execute parallel phi copy on a real 1-iteration loop through lowir2ssa -> csource -> compiled C (-O0/-O2).
	keys := make([]string, 0, len(v.State))
	for k := range v.State {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	// Assign each state variable a distinct GPR: rbx, r12, r13, r14.
	regs := []string{"rbx", "r12", "r13", "r14"}

	nextVal := core.ValueID(1)
	nv := func() core.ValueID { id := nextVal; nextVal++; return id }

	// Block 1 (entry): initialize registers from v.State, rcx=0 (iter counter), jump to header b2.
	var b1Insts []core.Instruction
	for i, k := range keys {
		cv := nv()
		b1Insts = append(b1Insts,
			vConst(cv, uint64(v.State[k]), 64, 0x1000+uint64(i*4)),
			vInst(core.OpWriteRegister, 0, 64, 0x1002+uint64(i*4), vOpReg(regs[i], 64), vOpVal(cv, 64)),
		)
	}
	c0 := nv()
	b1Insts = append(b1Insts,
		vConst(c0, 0, 64, 0x1020),
		vInst(core.OpWriteRegister, 0, 64, 0x1022, vOpReg("rcx", 64), vOpVal(c0, 64)),
		core.Instruction{Kind: core.OpJump, Address: 0x1024, Targets: []core.BlockID{2}},
	)

	// Block 2 (header): read all regs (creating loop phis!), if iter==0 branch to b3 (perform parallel move), else b4 (store & return).
	var b2Insts []core.Instruction
	curVals := map[string]core.ValueID{}
	for i, k := range keys {
		rv := nv()
		curVals[k] = rv
		b2Insts = append(b2Insts, vInst(core.OpReadRegister, rv, 64, 0x1030+uint64(i*2), vOpReg(regs[i], 64)))
	}
	iterV := nv()
	zeroV := nv()
	condV := nv()
	b2Insts = append(b2Insts,
		vInst(core.OpReadRegister, iterV, 64, 0x1040, vOpReg("rcx", 64)),
		vConst(zeroV, 0, 64, 0x1042),
		vInst(core.OpEqual, condV, 1, 0x1044, vOpVal(iterV, 64), vOpVal(zeroV, 64)),
		core.Instruction{Kind: core.OpBranch, Address: 0x1046, Operands: []core.Operand{vOpVal(condV, 1)}, Targets: []core.BlockID{3, 4}},
	)

	// Block 3 (body): write new values to registers from snapshot curVals (simultaneous move!), set rcx=1, jump back to b2.
	var b3Insts []core.Instruction
	for i, k := range keys {
		srcName := k
		if mapped, ok := v.Move[k]; ok {
			srcName = mapped
		}
		b3Insts = append(b3Insts, vInst(core.OpWriteRegister, 0, 64, 0x1050+uint64(i*2), vOpReg(regs[i], 64), vOpVal(curVals[srcName], 64)))
	}
	oneV := nv()
	b3Insts = append(b3Insts,
		vConst(oneV, 1, 64, 0x1060),
		vInst(core.OpWriteRegister, 0, 64, 0x1062, vOpReg("rcx", 64), vOpVal(oneV, 64)),
		core.Instruction{Kind: core.OpJump, Address: 0x1064, Targets: []core.BlockID{2}},
	)

	// Block 4 (exit): pack final values (small ints 0..255) into rax: key[i] at byte i, return rax.
	var b4Insts []core.Instruction
	accV := nv()
	b4Insts = append(b4Insts, vConst(accV, 0, 64, 0x1070))
	for i, k := range keys {
		shiftC := nv()
		shV := nv()
		orV := nv()
		b4Insts = append(b4Insts,
			vConst(shiftC, uint64(i*8), 64, 0x1074+uint64(i*6)),
			vInst(core.OpShl, shV, 64, 0x1076+uint64(i*6), vOpVal(curVals[k], 64), vOpVal(shiftC, 64)),
			vInst(core.OpOr, orV, 64, 0x1078+uint64(i*6), vOpVal(accV, 64), vOpVal(shV, 64)),
		)
		accV = orV
	}
	b4Insts = append(b4Insts,
		vInst(core.OpWriteRegister, 0, 64, 0x1090, vOpReg("rax", 64), vOpVal(accV, 64)),
		vInst(core.OpReturn, 0, 64, 0x1094, vOpVal(accV, 64)),
	)

	fnName := "phi_" + strings.ToLower(v.ID)
	ir := vecLowIR(core.LittleEndian, core.Function{
		Name:    fnName,
		Address: 0x1000,
		Blocks: []core.Block{
			{ID: 1, Address: 0x1000, Instructions: b1Insts},
			{ID: 2, Address: 0x1030, Instructions: b2Insts},
			{ID: 3, Address: 0x1050, Instructions: b3Insts},
			{ID: 4, Address: 0x1070, Instructions: b4Insts},
		},
	})
	trace, err := runLowIRToCStaged(ctx, nil, ir, nil, pass.MachineNames())
	if err != nil {
		return map[string]any{"error": err.Error()}, trace.FirstStage, err.Error()
	}
	defer trace.Close()

	mainC := fmt.Sprintf(`int main(void) {
    __reify_test_install_handlers();
    uint64_t r = (uint64_t)reify_%s();
    printf("%%llx\n", (unsigned long long)r);
    return 0;
}`, fnName)
	ex0 := compileAndRunGeneratedC(ctx, tmpDir, fnName, trace.Rendered.Text, mainC, "-O0", 3*time.Second)
	ex2 := compileAndRunGeneratedC(ctx, tmpDir, fnName, trace.Rendered.Text, mainC, "-O2", 3*time.Second)
	if ex0.Outcome != OutcomeMatch || ex2.Outcome != OutcomeMatch || strings.TrimSpace(ex0.Stdout) != strings.TrimSpace(ex2.Stdout) {
		return map[string]any{"error": fmt.Sprintf("O0=%s(%q) O2=%s(%q)", ex0.Outcome, strings.TrimSpace(ex0.Stdout), ex2.Outcome, strings.TrimSpace(ex2.Stdout))}, "compiled_exec", ex0.Stderr
	}
	packed, _ := strconv.ParseUint(strings.TrimSpace(ex0.Stdout), 16, 64)
	out := map[string]int{}
	for i, k := range keys {
		out[k] = int((packed >> uint(i*8)) & 0xff)
	}
	return out, "compiled_exec", ""
}

func observePhiRecurrence(ctx context.Context, tmpDir string, v phiVector) (any, string, string) {
	fnName := "phi_" + strings.ToLower(v.ID)
	nextVal := core.ValueID(1)
	nv := func() core.ValueID { id := nextVal; nextVal++; return id }

	// R03 tests entry self-loop without preheader (initial passed in rdi, count in rsi, out_ptr in rdx).
	// R01/R02 test multi-latch loop with preheader (rdi=mask, rsi=count, rdx=out_ptr).
	var fn core.Function
	if v.ID == "R03" {
		// Entry block IS the loop header: writes current rdi&0xff to *rdx, rdi=(rdi+delta)&0xff, rdx+=8, rsi--, branch rsi!=0 -> b1 else b2.
		delta := uint64(v.Delta["H"] & 0xff)
		vAcc := nv()
		vCnt := nv()
		vPtr := nv()
		vMask := nv()
		vByte := nv()
		vDelta := nv()
		vSum := nv()
		vNextAcc := nv()
		vEight := nv()
		vNextPtr := nv()
		vOne := nv()
		vNextCnt := nv()
		vZero := nv()
		vDone := nv()
		b1 := core.Block{
			ID:      1,
			Address: 0x1000,
			Instructions: []core.Instruction{
				vInst(core.OpReadRegister, vAcc, 64, 0x1000, vOpReg("rdi", 64)),
				vInst(core.OpReadRegister, vCnt, 64, 0x1002, vOpReg("rsi", 64)),
				vInst(core.OpReadRegister, vPtr, 64, 0x1004, vOpReg("rdx", 64)),
				vConst(vMask, 0xff, 64, 0x1006),
				vInst(core.OpAnd, vByte, 64, 0x1008, vOpVal(vAcc, 64), vOpVal(vMask, 64)),
				{Kind: core.OpStore, Address: 0x100a, Operands: []core.Operand{vOpPtr(vPtr), vOpVal(vByte, 64)}, Effects: core.EffectWriteMemory},
				vConst(vZero, 0, 64, 0x100c),
				vInst(core.OpEqual, vDone, 1, 0x100e, vOpVal(vCnt, 64), vOpVal(vZero, 64)),
				vConst(vDelta, delta, 64, 0x1010),
				vInst(core.OpAdd, vSum, 64, 0x1012, vOpVal(vAcc, 64), vOpVal(vDelta, 64)),
				vInst(core.OpAnd, vNextAcc, 64, 0x1014, vOpVal(vSum, 64), vOpVal(vMask, 64)),
				vInst(core.OpWriteRegister, 0, 64, 0x1016, vOpReg("rdi", 64), vOpVal(vNextAcc, 64)),
				vConst(vOne, 1, 64, 0x1018),
				vInst(core.OpSub, vNextCnt, 64, 0x101a, vOpVal(vCnt, 64), vOpVal(vOne, 64)),
				vInst(core.OpWriteRegister, 0, 64, 0x101c, vOpReg("rsi", 64), vOpVal(vNextCnt, 64)),
				vConst(vEight, 8, 64, 0x101e),
				vInst(core.OpAdd, vNextPtr, 64, 0x1020, vOpVal(vPtr, 64), vOpVal(vEight, 64)),
				vInst(core.OpWriteRegister, 0, 64, 0x1022, vOpReg("rdx", 64), vOpVal(vNextPtr, 64)),
				{Kind: core.OpBranch, Address: 0x1024, Operands: []core.Operand{vOpVal(vDone, 1)}, Targets: []core.BlockID{2, 1}},
			},
		}
		b2 := core.Block{
			ID:      2,
			Address: 0x1030,
			Instructions: []core.Instruction{
				vInst(core.OpReturn, 0, 64, 0x1030, vOpVal(vByte, 64)),
			},
		}
		fn = core.Function{Name: fnName, Address: 0x1000, Blocks: []core.Block{b1, b2}}
	} else {
		// Preheader b1 -> header b2 -> dispatch b3 -> latch A (b4) / latch B (b5) -> b2, exit b6.
		// rdi = bitmask of latches (bit i = 1 -> A, 0 -> B), rsi = count, rdx = out_ptr.
		dA := uint64(int64(v.Delta["A"])) & 0xff
		dB := uint64(int64(v.Delta["B"])) & 0xff
		cInit := nv()
		b1 := core.Block{
			ID:      1,
			Address: 0x1000,
			Instructions: []core.Instruction{
				vConst(cInit, uint64(v.Initial&0xff), 64, 0x1000),
				vInst(core.OpWriteRegister, 0, 64, 0x1002, vOpReg("rax", 64), vOpVal(cInit, 64)),
				{Kind: core.OpJump, Address: 0x1004, Targets: []core.BlockID{2}},
			},
		}
		vAcc := nv()
		vPtr := nv()
		vCnt := nv()
		vZero := nv()
		vDone := nv()
		b2 := core.Block{
			ID:      2,
			Address: 0x1010,
			Instructions: []core.Instruction{
				vInst(core.OpReadRegister, vAcc, 64, 0x1010, vOpReg("rax", 64)),
				vInst(core.OpReadRegister, vPtr, 64, 0x1012, vOpReg("rdx", 64)),
				{Kind: core.OpStore, Address: 0x1014, Operands: []core.Operand{vOpPtr(vPtr), vOpVal(vAcc, 64)}, Effects: core.EffectWriteMemory},
				vInst(core.OpReadRegister, vCnt, 64, 0x1016, vOpReg("rsi", 64)),
				vConst(vZero, 0, 64, 0x1018),
				vInst(core.OpEqual, vDone, 1, 0x101a, vOpVal(vCnt, 64), vOpVal(vZero, 64)),
				{Kind: core.OpBranch, Address: 0x101c, Operands: []core.Operand{vOpVal(vDone, 1)}, Targets: []core.BlockID{6, 3}},
			},
		}
		vMaskIn := nv()
		vOne := nv()
		vBit := nv()
		vNextMask := nv()
		vNextCnt := nv()
		vEight := nv()
		vNextPtr := nv()
		vIsA := nv()
		b3 := core.Block{
			ID:      3,
			Address: 0x1020,
			Instructions: []core.Instruction{
				vInst(core.OpReadRegister, vMaskIn, 64, 0x1020, vOpReg("rdi", 64)),
				vConst(vOne, 1, 64, 0x1022),
				vInst(core.OpAnd, vBit, 64, 0x1024, vOpVal(vMaskIn, 64), vOpVal(vOne, 64)),
				vInst(core.OpLShr, vNextMask, 64, 0x1026, vOpVal(vMaskIn, 64), vOpVal(vOne, 64)),
				vInst(core.OpWriteRegister, 0, 64, 0x1028, vOpReg("rdi", 64), vOpVal(vNextMask, 64)),
				vInst(core.OpSub, vNextCnt, 64, 0x102a, vOpVal(vCnt, 64), vOpVal(vOne, 64)),
				vInst(core.OpWriteRegister, 0, 64, 0x102c, vOpReg("rsi", 64), vOpVal(vNextCnt, 64)),
				vConst(vEight, 8, 64, 0x102e),
				vInst(core.OpAdd, vNextPtr, 64, 0x1030, vOpVal(vPtr, 64), vOpVal(vEight, 64)),
				vInst(core.OpWriteRegister, 0, 64, 0x1032, vOpReg("rdx", 64), vOpVal(vNextPtr, 64)),
				vInst(core.OpEqual, vIsA, 1, 0x1034, vOpVal(vBit, 64), vOpVal(vOne, 64)),
				{Kind: core.OpBranch, Address: 0x1036, Operands: []core.Operand{vOpVal(vIsA, 1)}, Targets: []core.BlockID{4, 5}},
			},
		}
		vDA, vSumA, vMaskA, vOutA := nv(), nv(), nv(), nv()
		b4 := core.Block{
			ID:      4,
			Address: 0x1040,
			Instructions: []core.Instruction{
				vConst(vDA, dA, 64, 0x1040),
				vInst(core.OpAdd, vSumA, 64, 0x1042, vOpVal(vAcc, 64), vOpVal(vDA, 64)),
				vConst(vMaskA, 0xff, 64, 0x1044),
				vInst(core.OpAnd, vOutA, 64, 0x1046, vOpVal(vSumA, 64), vOpVal(vMaskA, 64)),
				vInst(core.OpWriteRegister, 0, 64, 0x1048, vOpReg("rax", 64), vOpVal(vOutA, 64)),
				{Kind: core.OpJump, Address: 0x104a, Targets: []core.BlockID{2}},
			},
		}
		vDB, vSumB, vMaskB, vOutB := nv(), nv(), nv(), nv()
		b5 := core.Block{
			ID:      5,
			Address: 0x1050,
			Instructions: []core.Instruction{
				vConst(vDB, dB, 64, 0x1050),
				vInst(core.OpAdd, vSumB, 64, 0x1052, vOpVal(vAcc, 64), vOpVal(vDB, 64)),
				vConst(vMaskB, 0xff, 64, 0x1054),
				vInst(core.OpAnd, vOutB, 64, 0x1056, vOpVal(vSumB, 64), vOpVal(vMaskB, 64)),
				vInst(core.OpWriteRegister, 0, 64, 0x1058, vOpReg("rax", 64), vOpVal(vOutB, 64)),
				{Kind: core.OpJump, Address: 0x105a, Targets: []core.BlockID{2}},
			},
		}
		b6 := core.Block{
			ID:      6,
			Address: 0x1060,
			Instructions: []core.Instruction{
				vInst(core.OpReturn, 0, 64, 0x1060, vOpVal(vAcc, 64)),
			},
		}
		fn = core.Function{Name: fnName, Address: 0x1000, Blocks: []core.Block{b1, b2, b3, b4, b5, b6}}
	}

	ir := vecLowIR(core.LittleEndian, fn)
	trace, err := runLowIRToCStaged(ctx, nil, ir, nil, pass.MachineNames())
	if err != nil {
		return []any{err.Error()}, trace.FirstStage, err.Error()
	}
	defer trace.Close()

	var arg0 uint64
	if v.ID == "R03" {
		arg0 = uint64(v.Initial & 0xff)
	} else {
		for i, l := range v.Latches {
			if l == "A" {
				arg0 |= uint64(1) << uint(i)
			}
		}
	}
	n := len(v.Latches)
	mainC := fmt.Sprintf(`int main(void) {
    __reify_test_install_handlers();
    uint64_t out[16] = {0};
    reify_%s(%dULL, %dULL, (uint64_t)(uintptr_t)out);
    for (int i = 0; i <= %d; i++) {
        if (i) putchar(' ');
        printf("%%llu", (unsigned long long)(out[i] & 0xffULL));
    }
    putchar('\n');
    return 0;
}`, fnName, arg0, n, n)
	ex0 := compileAndRunGeneratedC(ctx, tmpDir, fnName, trace.Rendered.Text, mainC, "-O0", 2*time.Second)
	ex2 := compileAndRunGeneratedC(ctx, tmpDir, fnName, trace.Rendered.Text, mainC, "-O2", 2*time.Second)
	if ex0.Outcome != OutcomeMatch || ex2.Outcome != OutcomeMatch || strings.TrimSpace(ex0.Stdout) != strings.TrimSpace(ex2.Stdout) {
		return []any{fmt.Sprintf("EXEC_ERR:O0=%s(%q),O2=%s(%q)", ex0.Outcome, strings.TrimSpace(ex0.Stdout), ex2.Outcome, strings.TrimSpace(ex2.Stdout))}, "compiled_exec", ex0.Stderr
	}
	fields := strings.Fields(strings.TrimSpace(ex0.Stdout))
	out := make([]int, 0, len(fields))
	for _, f := range fields {
		val, _ := strconv.Atoi(f)
		out = append(out, val)
	}
	return out, "compiled_exec", ""
}

// ============================================================================
// Part B: 40 LIFT vector adapters (L1..L5)
// ============================================================================

func observeLiftVector(ctx context.Context, tmpDir string, row []any) (any, string, string) {
	id := row[0].(string)
	op := row[1].(string)
	switch op {
	case "jcc":
		return observeLiftJcc(ctx, tmpDir, id, row[2].(string), int(jsonInt64(row[3])))
	case "outside":
		return observeLiftOutside(ctx, tmpDir, id, int(jsonInt64(row[2])))
	case "cmp":
		return observeLiftCmp(ctx, tmpDir, id, int(jsonInt64(row[2])), row[3].(string), row[4].(string))
	case "inc":
		return observeLiftInc(ctx, tmpDir, id, int(jsonInt64(row[2])), row[3].(string))
	case "write":
		return observeLiftWrite(ctx, tmpDir, id, row[2].(string), row[3].(string), row[4].(string))
	case "shl", "shr", "sar":
		return observeLiftShift(ctx, tmpDir, id, op, int(jsonInt64(row[2])), jsonUint64(row[3]), jsonUint64(row[4]))
	case "div", "idiv":
		return observeLiftDiv(ctx, tmpDir, id, op, int(jsonInt64(row[2])), row[3].(string), row[4].(string), row[5].(string))
	case "rep":
		faultAt := -1
		if row[6] != nil {
			faultAt = int(jsonInt64(row[6]))
		}
		return observeLiftRep(ctx, tmpDir, id, int(jsonInt64(row[2])), int(jsonInt64(row[3])), int(jsonInt64(row[4])), int(jsonInt64(row[5])), faultAt)
	case "literal":
		return observeLiftLiteral(ctx, row[2].(string), row[3].(string))
	case "data":
		return observeLiftData(row[2].(string), row[3].(string))
	case "pc32":
		var symPtr *int64
		if row[2] != nil {
			s := jsonInt64(row[2])
			symPtr = &s
		}
		return observeLiftPC32(ctx, id, symPtr, jsonInt64(row[3]), jsonInt64(row[4]), jsonInt64(row[5]))
	default:
		return "UNSUPPORTED", "tool", "unknown lift op " + op
	}
}

func observeLiftJcc(ctx context.Context, tmpDir, id, start string, zf int) (any, string, string) {
	// Real x86-64 machine code with adjacent complementary Jcc (JE .LT followed by JNE .LT)
	// where .LB is also entered directly via JMP .LB:
	//   00: 85 ff          test edi, edi
	//   02: 74 05          je   +5 -> 09 (.LA)
	//   04: 83 fe 01       cmp  esi, 1
	//   07: eb 05          jmp  +5 -> 0e (.LB)
	//   09: 83 fe 01       cmp  esi, 1
	//   0c: 74 08          je   +8 -> 16 (.LT)
	//   0e: 75 06          jne  +6 -> 16 (.LT)
	//   10: b8 01 00 00 00 mov  eax, 1
	//   15: c3             ret
	//   16: 31 c0          xor  eax, eax
	//   18: c3             ret
	code, _ := hex.DecodeString("85ff740583fe01eb0583fe0174087506b801000000c331c0c3")
	fnName := "lift_" + strings.ReplaceAll(strings.ToLower(id), "-", "_")
	trace, err := runRawAMD64Staged(ctx, fnName, code, 0x1000, nil, nil, pass.MachineNames())
	if err != nil {
		return "ERR:" + err.Error(), trace.FirstStage, err.Error()
	}
	defer trace.Close()

	startArg := 0
	if start == "B" {
		startArg = 1
	}
	protos := parseRenderedPrototypes(trace.Rendered.Text)
	p := protos["reify_"+fnName]
	call := fmt.Sprintf("reify_%s(%d, %d)", fnName, startArg, zf)
	if p.Arity == 1 {
		call = fmt.Sprintf("reify_%s(%d)", fnName, startArg)
	} else if p.Arity == 0 {
		call = fmt.Sprintf("reify_%s()", fnName)
	}
	mainC := fmt.Sprintf(`int main(void) {
    __reify_test_install_handlers();
    printf("%%lld\n", (long long)%s);
    return 0;
}`, call)
	ex0 := compileAndRunGeneratedC(ctx, tmpDir, fnName, trace.Rendered.Text, mainC, "-O0", 2*time.Second)
	ex2 := compileAndRunGeneratedC(ctx, tmpDir, fnName, trace.Rendered.Text, mainC, "-O2", 2*time.Second)
	if ex0.Outcome != OutcomeMatch || ex2.Outcome != OutcomeMatch || strings.TrimSpace(ex0.Stdout) != strings.TrimSpace(ex2.Stdout) {
		return fmt.Sprintf("EXEC_ERR:%s/%s", ex0.Outcome, ex2.Outcome), "compiled_exec", ex0.Stderr
	}
	if strings.TrimSpace(ex0.Stdout) == "1" {
		return "F", "compiled_exec", ""
	}
	return "T", "compiled_exec", ""
}

func observeLiftOutside(ctx context.Context, tmpDir, id string, cond int) (any, string, string) {
	// Real x86-64 machine code at base 0x1000:
	//   0x1000: 85 ff          test edi, edi
	//   0x1002..0x1019: 24 x 90 (nop)
	//   0x101a: 0f 85 20 30 00 00  jne 0x4040   (next = 0x1020, 0x1020 + 0x3020 = 0x4040)
	//   0x1020: b8 20 10 00 00     mov eax, 0x1020
	//   0x1025: c3                 ret
	var buf []byte
	buf = append(buf, 0x85, 0xff)
	for i := 0; i < 24; i++ {
		buf = append(buf, 0x90)
	}
	buf = append(buf, 0x0f, 0x85, 0x20, 0x30, 0x00, 0x00)
	buf = append(buf, 0xb8, 0x20, 0x10, 0x00, 0x00, 0xc3)

	fnName := "lift_" + strings.ReplaceAll(strings.ToLower(id), "-", "_")
	trace, err := runRawAMD64Staged(ctx, fnName, buf, 0x1000, nil, nil, pass.MachineNames())
	if err != nil {
		return "ERR:" + err.Error(), trace.FirstStage, err.Error()
	}
	defer trace.Close()

	// Provide external branch hook when generated C emits __reify_external_branch / __reify_unresolved_branch.
	cText := trace.Rendered.Text
	hookDef := ""
	if strings.Contains(cText, "__reify_external_branch") {
		hookDef += `#define REIFY_EXTERNAL_BRANCH_HOOK 1
static void __reify_external_branch(uint64_t target) {
    printf("external:0x%llx\n", (unsigned long long)target);
    fflush(stdout);
    _exit(0);
}
`
	}
	if strings.Contains(cText, "__reify_unresolved_branch") {
		hookDef += `#define REIFY_UNRESOLVED_BRANCH_HOOK 1
static void __reify_unresolved_branch(const char *reason) {
    printf("unresolved:%s\n", reason ? reason : "");
    fflush(stdout);
    _exit(0);
}
`
	}
	if hookDef != "" {
		if idx := strings.Index(cText, "#ifndef REIFY_EXTERNAL_BRANCH_HOOK"); idx >= 0 {
			cText = cText[:idx] + hookDef + "\n" + cText[idx:]
		} else if idx := strings.Index(cText, "/* ABI "); idx >= 0 {
			cText = cText[:idx] + hookDef + "\n" + cText[idx:]
		} else {
			cText = hookDef + "\n" + cText
		}
	}

	protos := parseRenderedPrototypes(cText)
	p := protos["reify_"+fnName]
	call := fmt.Sprintf("reify_%s(%d)", fnName, cond)
	if p.Arity == 0 {
		call = fmt.Sprintf("reify_%s()", fnName)
	}
	mainC := fmt.Sprintf(`int main(void) {
    __reify_test_install_handlers();
    uint64_t r = (uint64_t)%s;
    printf("local:0x%%llx\n", (unsigned long long)r);
    return 0;
}`, call)
	ex0 := compileAndRunGeneratedC(ctx, tmpDir, fnName, cText, mainC, "-O0", 2*time.Second)
	ex2 := compileAndRunGeneratedC(ctx, tmpDir, fnName, cText, mainC, "-O2", 2*time.Second)
	if ex0.Outcome != OutcomeMatch || ex2.Outcome != OutcomeMatch || strings.TrimSpace(ex0.Stdout) != strings.TrimSpace(ex2.Stdout) {
		return fmt.Sprintf("EXEC_ERR:%s/%s(%s)", ex0.Outcome, ex2.Outcome, ex0.Stderr), "compiled_exec", ex0.Stderr
	}
	return strings.TrimSpace(ex0.Stdout), "compiled_exec", ""
}

func observeLiftCmp(ctx context.Context, tmpDir, id string, bits int, aHex, bHex string) (any, string, string) {
	// Real x86-64:
	//   cmp edi, esi (39 f7) or cmp dil, sil (40 38 f7)
	//   setb al (0f 92 c0), sets cl (0f 98 c1), seto dl (0f 90 c2), setl r8b (41 0f 9c c0), sete r9b (41 0f 94 c1)
	//   pack into eax: ((al&1)<<4)|((cl&1)<<3)|((dl&1)<<2)|((r8b&1)<<1)|(r9b&1), ret
	var code []byte
	if bits == 8 {
		code = append(code, 0x40, 0x38, 0xf7) // cmp dil, sil
	} else {
		code = append(code, 0x39, 0xf7) // cmp edi, esi
	}
	// setb al; sets cl; seto dl; setl r8b; sete r9b
	// movzx eax, al; shl eax, 4
	// movzx ecx, cl; shl ecx, 3; or eax, ecx
	// movzx edx, dl; shl edx, 2; or eax, edx
	// movzx r8d, r8b; shl r8d, 1; or eax, r8d
	// movzx r9d, r9b; or eax, r9d; ret
	tail, _ := hex.DecodeString(
		"0f92c0" + "0f98c1" + "0f90c2" + "410f9cc0" + "410f94c1" +
			"0fb6c0" + "c1e004" +
			"0fb6c9" + "c1e103" + "09c8" +
			"0fb6d2" + "c1e202" + "09d0" +
			"450fb6c0" + "41d1e0" + "4409c0" +
			"450fb6c9" + "4409c8" + "c3",
	)
	code = append(code, tail...)
	fnName := "lift_" + strings.ReplaceAll(strings.ToLower(id), "-", "_")
	trace, err := runRawAMD64Staged(ctx, fnName, code, 0x1000, nil, nil, pass.MachineNames())
	if err != nil {
		return "ERR:" + err.Error(), trace.FirstStage, err.Error()
	}
	defer trace.Close()

	a, _ := strconv.ParseUint(aHex, 16, 64)
	b, _ := strconv.ParseUint(bHex, 16, 64)
	mainC := fmt.Sprintf(`int main(void) {
    __reify_test_install_handlers();
    uint64_t r = (uint64_t)reify_%s(%dULL, %dULL);
    printf("%%d%%d%%d%%d%%d\n", (int)((r>>4)&1), (int)((r>>3)&1), (int)((r>>2)&1), (int)((r>>1)&1), (int)(r&1));
    return 0;
}`, fnName, a, b)
	ex0 := compileAndRunGeneratedC(ctx, tmpDir, fnName, trace.Rendered.Text, mainC, "-O0", 2*time.Second)
	ex2 := compileAndRunGeneratedC(ctx, tmpDir, fnName, trace.Rendered.Text, mainC, "-O2", 2*time.Second)
	if ex0.Outcome != OutcomeMatch || ex2.Outcome != OutcomeMatch || strings.TrimSpace(ex0.Stdout) != strings.TrimSpace(ex2.Stdout) {
		return fmt.Sprintf("EXEC_ERR:%s/%s", ex0.Outcome, ex2.Outcome), "compiled_exec", ex0.Stderr
	}
	return strings.TrimSpace(ex0.Stdout), "compiled_exec", ""
}

func observeLiftInc(ctx context.Context, tmpDir, id string, oldCF int, xHex string) (any, string, string) {
	// Set CF via `cmp edi, 1` (edi=0 -> CF=1, edi=1 -> CF=0), then `inc sil` (40 fe c6),
	// then `setb al; sete cl; movzx eax, al; shl eax, 1; movzx ecx, cl; or eax, ecx; ret`.
	code, _ := hex.DecodeString("83ff01" + "40fec6" + "0f92c0" + "0f94c1" + "0fb6c0" + "d1e0" + "0fb6c9" + "09c8" + "c3")
	fnName := "lift_" + strings.ReplaceAll(strings.ToLower(id), "-", "_")
	trace, err := runRawAMD64Staged(ctx, fnName, code, 0x1000, nil, nil, pass.MachineNames())
	if err != nil {
		return "ERR:" + err.Error(), trace.FirstStage, err.Error()
	}
	defer trace.Close()

	ediArg := 1
	if oldCF != 0 {
		ediArg = 0
	}
	xVal, _ := strconv.ParseUint(xHex, 16, 64)
	mainC := fmt.Sprintf(`int main(void) {
    __reify_test_install_handlers();
    uint64_t r = (uint64_t)reify_%s(%dULL, %dULL);
    printf("%%d%%d\n", (int)((r>>1)&1), (int)(r&1));
    return 0;
}`, fnName, ediArg, xVal)
	ex0 := compileAndRunGeneratedC(ctx, tmpDir, fnName, trace.Rendered.Text, mainC, "-O0", 2*time.Second)
	ex2 := compileAndRunGeneratedC(ctx, tmpDir, fnName, trace.Rendered.Text, mainC, "-O2", 2*time.Second)
	if ex0.Outcome != OutcomeMatch || ex2.Outcome != OutcomeMatch || strings.TrimSpace(ex0.Stdout) != strings.TrimSpace(ex2.Stdout) {
		return fmt.Sprintf("EXEC_ERR:%s/%s", ex0.Outcome, ex2.Outcome), "compiled_exec", ex0.Stderr
	}
	return strings.TrimSpace(ex0.Stdout), "compiled_exec", ""
}

func observeLiftWrite(ctx context.Context, tmpDir, id, baseHex, reg, valHex string) (any, string, string) {
	// mov rax, rdi (48 89 f8); mov <ah|al|ax|eax>, <imm>; ret (c3)
	val, _ := strconv.ParseUint(valHex, 16, 64)
	code := []byte{0x48, 0x89, 0xf8}
	switch reg {
	case "ah":
		code = append(code, 0xb4, byte(val))
	case "al":
		code = append(code, 0xb0, byte(val))
	case "ax":
		code = append(code, 0x66, 0xb8, byte(val), byte(val>>8))
	case "eax":
		var tmp [4]byte
		binary.LittleEndian.PutUint32(tmp[:], uint32(val))
		code = append(code, 0xb8)
		code = append(code, tmp[:]...)
	}
	code = append(code, 0xc3)
	fnName := "lift_" + strings.ReplaceAll(strings.ToLower(id), "-", "_")
	trace, err := runRawAMD64Staged(ctx, fnName, code, 0x1000, nil, nil, pass.MachineNames())
	if err != nil {
		return "ERR:" + err.Error(), trace.FirstStage, err.Error()
	}
	defer trace.Close()

	base, _ := strconv.ParseUint(baseHex, 16, 64)
	protos := parseRenderedPrototypes(trace.Rendered.Text)
	call := fmt.Sprintf("reify_%s(0x%xULL)", fnName, base)
	if protos["reify_"+fnName].Arity == 0 {
		call = fmt.Sprintf("reify_%s()", fnName)
	}
	mainC := fmt.Sprintf(`int main(void) {
    __reify_test_install_handlers();
    printf("%%llx\n", (unsigned long long)%s);
    return 0;
}`, call)
	ex0 := compileAndRunGeneratedC(ctx, tmpDir, fnName, trace.Rendered.Text, mainC, "-O0", 2*time.Second)
	ex2 := compileAndRunGeneratedC(ctx, tmpDir, fnName, trace.Rendered.Text, mainC, "-O2", 2*time.Second)
	if ex0.Outcome != OutcomeMatch || ex2.Outcome != OutcomeMatch || strings.TrimSpace(ex0.Stdout) != strings.TrimSpace(ex2.Stdout) {
		return fmt.Sprintf("EXEC_ERR:%s/%s", ex0.Outcome, ex2.Outcome), "compiled_exec", ex0.Stderr
	}
	return strings.TrimSpace(ex0.Stdout), "compiled_exec", ""
}

func observeLiftShift(ctx context.Context, tmpDir, id, op string, bits int, x, count uint64) (any, string, string) {
	// Input: rdi = x, rsi = count, rdx = initCF (0 or 1).
	// Set CF via `cmp edx, 1` (edx=0 -> CF=1, edx=1 -> CF=0), mov rax, rdi, mov rcx, rsi,
	// perform <shl|shr|sar> <al|ax|eax|rax>, cl,
	// store flag `setb r8b; movzx r8d, r8b` into *r9 (4th/5th arg? use rcx = out_cf ptr? save count first!).
	// Easier: rdi = x, rsi = count, rdx = initCF_cmp (0=>CF=1, 1=>CF=0), rcx = uint64_t *outCF.
	//   mov r9, rcx          (49 89 c9)
	//   mov rcx, rsi         (48 89 f1)
	//   mov rax, rdi         (48 89 f8)
	//   cmp edx, 1           (83 fa 01)  ; sets CF = (edx < 1)
	//   <shift al/ax/eax/rax, cl>
	//   setb r8b             (41 0f 92 c0)
	//   movzx r8d, r8b       (45 0f b6 c0)
	//   mov [r9], r8         (4d 89 01)
	//   <zero-extend result to rax if bits < 32>
	//   ret                  (c3)
	code := []byte{0x49, 0x89, 0xc9, 0x48, 0x89, 0xf1, 0x48, 0x89, 0xf8, 0x83, 0xfa, 0x01}
	// ModRM for al/ax/eax/rax: shl=/4 (e0), shr=/5 (e8), sar=/7 (f8)
	var modrm byte
	switch op {
	case "shl":
		modrm = 0xe0
	case "shr":
		modrm = 0xe8
	case "sar":
		modrm = 0xf8
	}
	switch bits {
	case 8:
		code = append(code, 0xd2, modrm)
	case 16:
		code = append(code, 0x66, 0xd3, modrm)
	case 32:
		code = append(code, 0xd3, modrm)
	case 64:
		code = append(code, 0x48, 0xd3, modrm)
	}
	code = append(code, 0x41, 0x0f, 0x92, 0xc0, 0x45, 0x0f, 0xb6, 0xc0, 0x4d, 0x89, 0x01)
	switch bits {
	case 8:
		code = append(code, 0x0f, 0xb6, 0xc0) // movzx eax, al
	case 16:
		code = append(code, 0x0f, 0xb7, 0xc0) // movzx eax, ax
	}
	code = append(code, 0xc3)

	fnName := "lift_" + strings.ReplaceAll(strings.ToLower(id), "-", "_")
	trace, err := runRawAMD64Staged(ctx, fnName, code, 0x1000, nil, nil, pass.MachineNames())
	if err != nil {
		return []any{"ERR", err.Error()}, trace.FirstStage, err.Error()
	}
	defer trace.Close()

	mainC := fmt.Sprintf(`int main(void) {
    __reify_test_install_handlers();
    uint64_t cf0 = 99, cf1 = 99;
    uint64_t r0 = (uint64_t)reify_%s(%dULL, %dULL, 1ULL, (uint64_t)(uintptr_t)&cf0);
    uint64_t r1 = (uint64_t)reify_%s(%dULL, %dULL, 0ULL, (uint64_t)(uintptr_t)&cf1);
    printf("%%llu %%llu %%llu %%llu\n", (unsigned long long)r0, (unsigned long long)r1, (unsigned long long)cf0, (unsigned long long)cf1);
    return 0;
}`, fnName, x, count, fnName, x, count)
	ex0 := compileAndRunGeneratedC(ctx, tmpDir, fnName, trace.Rendered.Text, mainC, "-O0", 2*time.Second)
	ex2 := compileAndRunGeneratedC(ctx, tmpDir, fnName, trace.Rendered.Text, mainC, "-O2", 2*time.Second)
	if ex0.Outcome != OutcomeMatch || ex2.Outcome != OutcomeMatch || strings.TrimSpace(ex0.Stdout) != strings.TrimSpace(ex2.Stdout) {
		return []any{fmt.Sprintf("EXEC_ERR:%s/%s", ex0.Outcome, ex2.Outcome), "err"}, "compiled_exec", ex0.Stderr
	}
	parts := strings.Fields(strings.TrimSpace(ex0.Stdout))
	if len(parts) != 4 {
		return []any{"BAD_OUT", ex0.Stdout}, "compiled_exec", ""
	}
	resVal, _ := strconv.ParseUint(parts[0], 10, 64)
	if bits < 64 {
		resVal &= (uint64(1) << uint(bits)) - 1
	}
	policy := "update"
	if parts[2] != parts[3] {
		policy = "preserve"
	}
	return []any{resVal, policy}, "compiled_exec", ""
}

func observeLiftDiv(ctx context.Context, tmpDir, id, op string, bits int, hiHex, loHex, divHex string) (any, string, string) {
	// rdi = hi, rsi = lo, rdx = divisor, rcx = uint64_t *outRem.
	// Move divisor -> r8, outRem -> r9, set up dividend in AX (8-bit: (hi<<8)|lo) or RDX:RAX (64-bit),
	// execute real `div`/`idiv`, write remainder to *r9, return quotient in rax.
	var code []byte
	if bits == 8 {
		// mov r8, rdx (49 89 d0); mov r9, rcx (49 89 c9)
		// shl edi, 8 (c1 e7 08); and esi, 0xff (81 e6 ff 00 00 00); mov eax, edi (89 f8); or eax, esi (09 f0)
		// div r8b (41 f6 f0) / idiv r8b (41 f6 f8)
		// mov cl, ah (88 e1)
		// store rem (cl) & return quot (al), sign-extended for idiv, zero-extended for div.
		code, _ = hex.DecodeString("4989d0" + "4989c9" + "c1e708" + "81e6ff000000" + "89f8" + "09f0")
		if op == "div" {
			code = append(code, 0x41, 0xf6, 0xf0) // div r8b
			// movzx r10, ah (0f b6 d4 -> edx, then mov [r9], rdx); movzx eax, al; ret
			extra, _ := hex.DecodeString("0fb6d4" + "498911" + "0fb6c0" + "c3")
			code = append(code, extra...)
		} else {
			code = append(code, 0x41, 0xf6, 0xf8) // idiv r8b
			// movzx edx, ah (0f b6 d4); movsx rdx, dl (48 0f be d2); mov [r9], rdx; movsx rax, al (48 0f be c0); ret
			// (REX.W cannot directly encode `ah`, so extract `ah` into `edx` before sign-extending.)
			extra, _ := hex.DecodeString("0fb6d4" + "480fbed2" + "498911" + "480fbec0" + "c3")
			code = append(code, extra...)
		}
	} else {
		// 64-bit: rdi=hi, rsi=lo, rdx=div, rcx=outRem
		// mov r8, rdx (49 89 d0); mov r9, rcx (49 89 c9)
		// mov rdx, rdi (48 89 fa); mov rax, rsi (48 89 f0)
		// div r8 (49 f7 f0) / idiv r8 (49 f7 f8)
		// mov [r9], rdx (49 89 11); ret (c3)
		code, _ = hex.DecodeString("4989d0" + "4989c9" + "4889fa" + "4889f0")
		if op == "div" {
			code = append(code, 0x49, 0xf7, 0xf0)
		} else {
			code = append(code, 0x49, 0xf7, 0xf8)
		}
		code = append(code, 0x49, 0x89, 0x11, 0xc3)
	}
	fnName := "lift_" + strings.ReplaceAll(strings.ToLower(id), "-", "_")
	trace, err := runRawAMD64Staged(ctx, fnName, code, 0x1000, nil, nil, pass.MachineNames())
	if err != nil {
		return "ERR:" + err.Error(), trace.FirstStage, err.Error()
	}
	defer trace.Close()

	hi, _ := strconv.ParseUint(hiHex, 16, 64)
	lo, _ := strconv.ParseUint(loHex, 16, 64)
	dv, _ := strconv.ParseUint(divHex, 16, 64)
	fmtStr := `%llu %llu\n`
	cast := "unsigned long long"
	if op == "idiv" {
		fmtStr = `%lld %lld\n`
		cast = "long long"
	}
	mainC := fmt.Sprintf(`int main(void) {
    __reify_test_install_handlers();
    uint64_t rem = 0;
    uint64_t q = (uint64_t)reify_%s(0x%xULL, 0x%xULL, 0x%xULL, (uint64_t)(uintptr_t)&rem);
    printf("%s", (%s)q, (%s)rem);
    return 0;
}`, fnName, hi, lo, dv, fmtStr, cast, cast)
	ex0 := compileAndRunGeneratedC(ctx, tmpDir, fnName, trace.Rendered.Text, mainC, "-O0", 2*time.Second)
	ex2 := compileAndRunGeneratedC(ctx, tmpDir, fnName, trace.Rendered.Text, mainC, "-O2", 2*time.Second)
	if ex0.Outcome == OutcomeTrapDE && ex2.Outcome == OutcomeTrapDE {
		return "#DE", "compiled_exec", ""
	}
	if ex0.Outcome != OutcomeMatch || ex2.Outcome != OutcomeMatch || strings.TrimSpace(ex0.Stdout) != strings.TrimSpace(ex2.Stdout) {
		return fmt.Sprintf("EXEC_ERR:O0=%s(%q),O2=%s(%q)", ex0.Outcome, strings.TrimSpace(ex0.Stdout), ex2.Outcome, strings.TrimSpace(ex2.Stdout)), "compiled_exec", ex0.Stderr
	}
	parts := strings.Fields(strings.TrimSpace(ex0.Stdout))
	if len(parts) != 2 {
		return "BAD_OUT:" + ex0.Stdout, "compiled_exec", ""
	}
	if op == "idiv" {
		q, _ := strconv.ParseInt(parts[0], 10, 64)
		r, _ := strconv.ParseInt(parts[1], 10, 64)
		return []any{q, r}, "compiled_exec", ""
	}
	q, _ := strconv.ParseUint(parts[0], 10, 64)
	r, _ := strconv.ParseUint(parts[1], 10, 64)
	return []any{q, r}, "compiled_exec", ""
}

func observeLiftRep(ctx context.Context, tmpDir, id string, srcIdx, dstIdx, count, df, faultAt int) (any, string, string) {
	// Real x86-64:
	// rdi = dst, rsi = src, rdx = count, rcx = uint64_t *outState (writes [rsi, rdi, rcx])
	//   mov r8, rcx       (49 89 c8)
	//   mov rcx, rdx      (48 89 d1)
	//   cld (fc) / std (fd)
	//   rep movsb         (f3 a4)
	//   cld               (fc)
	//   mov [r8], rsi     (49 89 30)
	//   mov [r8+8], rdi   (49 89 78 08)
	//   mov [r8+16], rcx  (49 89 48 10)
	//   ret               (c3)
	dirByte := byte(0xfc) // cld
	if df != 0 {
		dirByte = 0xfd // std
	}
	code := []byte{
		0x49, 0x89, 0xc8,
		0x48, 0x89, 0xd1,
		dirByte,
		0xf3, 0xa4,
		0xfc,
		0x49, 0x89, 0x30,
		0x49, 0x89, 0x78, 0x08,
		0x49, 0x89, 0x48, 0x10,
		0xc3,
	}
	fnName := "lift_" + strings.ReplaceAll(strings.ToLower(id), "-", "_")
	trace, err := runRawAMD64Staged(ctx, fnName, code, 0x1000, nil, nil, pass.MachineNames())
	if err != nil {
		return []any{"ERR", err.Error()}, trace.FirstStage, err.Error()
	}
	defer trace.Close()

	// If faultAt >= 0 and count > faultAt, the generated C must step byte-by-byte
	// (not collapse to non-interruptible memcpy/memmove) and actually trigger a
	// hardware page fault at byte `dstIdx + faultAt` leaving prior bytes committed.
	if faultAt >= 0 && count > faultAt {
		fnBody := trace.Rendered.Text
		if idx := strings.LastIndex(fnBody, "reify_"+fnName+"("); idx >= 0 {
			fnBody = fnBody[idx:]
		}
		if strings.Contains(fnBody, "memcpy(") || strings.Contains(fnBody, "memmove(") ||
			(!strings.Contains(fnBody, "while") && !strings.Contains(fnBody, "for (") && !strings.Contains(fnBody, "goto L_")) {
			return []any{"UNMODELED_FAULT_STEPPING", srcIdx, dstIdx, count, "unmodeled"}, "csource", "rep movsb not lowered as step-interruptible loop"
		}
		faultOffset := dstIdx + faultAt
		mainC := fmt.Sprintf(`#include <setjmp.h>
static jmp_buf __reify_fault_env;
static volatile uintptr_t __reify_fault_addr = 0;
static volatile int __reify_fault_seen = 0;
#ifdef _WIN32
static LONG WINAPI __reify_rep_veh(EXCEPTION_POINTERS *ep) {
    if (ep->ExceptionRecord->ExceptionCode == EXCEPTION_ACCESS_VIOLATION) {
        __reify_fault_seen = 1;
        __reify_fault_addr = (uintptr_t)ep->ExceptionRecord->ExceptionInformation[1];
        longjmp(__reify_fault_env, 1);
    }
    return EXCEPTION_CONTINUE_SEARCH;
}
#else
#include <sys/mman.h>
static void __reify_rep_sigsegv(int sig, siginfo_t *si, void *uc) {
    (void)sig; (void)uc;
    __reify_fault_seen = 1;
    __reify_fault_addr = (uintptr_t)si->si_addr;
    siglongjmp(__reify_fault_env, 1);
}
#endif
int main(void) {
    size_t pg = 4096;
    uint8_t *region = NULL;
#ifdef _WIN32
    SYSTEM_INFO si;
    GetSystemInfo(&si);
    pg = (size_t)si.dwPageSize;
    region = (uint8_t *)VirtualAlloc(NULL, 2 * pg, MEM_COMMIT | MEM_RESERVE, PAGE_READWRITE);
    DWORD oldProt = 0;
    VirtualProtect(region + pg, pg, PAGE_NOACCESS, &oldProt);
    PVOID veh = AddVectoredExceptionHandler(1, __reify_rep_veh);
#else
    region = (uint8_t *)mmap(NULL, 2 * pg, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANON, -1, 0);
    mprotect(region + pg, pg, PROT_NONE);
    struct sigaction sa;
    memset(&sa, 0, sizeof(sa));
    sa.sa_sigaction = __reify_rep_sigsegv;
    sa.sa_flags = SA_SIGINFO;
    sigaction(SIGSEGV, &sa, NULL);
#endif
    const char init[9] = "!abcdef?";
    char *buf = (char *)(region + pg - %d);
    memcpy(buf, init, %d);
    uint64_t st[3] = {0, 0, 0};
    if (setjmp(__reify_fault_env) == 0) {
        reify_%s((uint64_t)(uintptr_t)(buf + %d), (uint64_t)(uintptr_t)(buf + %d), %dULL, (uint64_t)(uintptr_t)st);
    }
#ifdef _WIN32
    RemoveVectoredExceptionHandler(veh);
#endif
    if (!__reify_fault_seen || __reify_fault_addr != (uintptr_t)(region + pg)) {
        printf("NO_FAULT %%d %%llu\n", (int)__reify_fault_seen, (unsigned long long)(__reify_fault_addr - (uintptr_t)buf));
        return 0;
    }
    char merged[9];
    memcpy(merged, init, 9);
    memcpy(merged, buf, %d);
    /* Re-run exact prefix of faultAt steps on writable memory to verify architectural rsi/rdi/rcx at fault boundary. */
    char checkBuf[9] = "!abcdef?";
    uint64_t st2[3] = {0, 0, 0};
    reify_%s((uint64_t)(uintptr_t)(checkBuf + %d), (uint64_t)(uintptr_t)(checkBuf + %d), %dULL, (uint64_t)(uintptr_t)st2);
    long long s = (long long)((uintptr_t)st2[0] - (uintptr_t)checkBuf);
    long long d = (long long)((uintptr_t)st2[1] - (uintptr_t)checkBuf);
    unsigned long long rem = (unsigned long long)(%d - %d) + (unsigned long long)st2[2];
    if (memcmp(merged, checkBuf, 8) != 0) {
        printf("MISMATCH %%.8s %%.8s\n", merged, checkBuf);
        return 0;
    }
    printf("%%.8s %%lld %%lld %%llu fault\n", merged, s, d, rem);
    return 0;
}`, faultOffset, faultOffset, fnName, dstIdx, srcIdx, count, faultOffset, fnName, dstIdx, srcIdx, faultAt, count, faultAt)
		ex0 := compileAndRunGeneratedC(ctx, tmpDir, fnName, trace.Rendered.Text, mainC, "-O0", 2*time.Second)
		ex2 := compileAndRunGeneratedC(ctx, tmpDir, fnName, trace.Rendered.Text, mainC, "-O2", 2*time.Second)
		if ex0.Outcome != OutcomeMatch || ex2.Outcome != OutcomeMatch || strings.TrimSpace(ex0.Stdout) != strings.TrimSpace(ex2.Stdout) {
			return []any{fmt.Sprintf("EXEC_ERR:%s/%s", ex0.Outcome, ex2.Outcome), srcIdx, dstIdx, count, "err"}, "compiled_exec", ex0.Stderr
		}
		parts := strings.Fields(strings.TrimSpace(ex0.Stdout))
		if len(parts) != 5 {
			return []any{"BAD_OUT", ex0.Stdout}, "compiled_exec", ""
		}
		sOut, _ := strconv.Atoi(parts[1])
		dOut, _ := strconv.Atoi(parts[2])
		remOut, _ := strconv.Atoi(parts[3])
		return []any{parts[0], sOut, dOut, remOut, parts[4]}, "compiled_exec", ""
	}

	mainC := fmt.Sprintf(`int main(void) {
    __reify_test_install_handlers();
    char buf[9] = "!abcdef?";
    uint64_t st[3] = {0, 0, 0};
    reify_%s((uint64_t)(uintptr_t)(buf + %d), (uint64_t)(uintptr_t)(buf + %d), %dULL, (uint64_t)(uintptr_t)st);
    long long s = (long long)((uintptr_t)st[0] - (uintptr_t)buf);
    long long d = (long long)((uintptr_t)st[1] - (uintptr_t)buf);
    printf("%%.8s %%lld %%lld %%llu ok\n", buf, s, d, (unsigned long long)st[2]);
    return 0;
}`, fnName, dstIdx, srcIdx, count)
	ex0 := compileAndRunGeneratedC(ctx, tmpDir, fnName, trace.Rendered.Text, mainC, "-O0", 2*time.Second)
	ex2 := compileAndRunGeneratedC(ctx, tmpDir, fnName, trace.Rendered.Text, mainC, "-O2", 2*time.Second)
	if ex0.Outcome != OutcomeMatch || ex2.Outcome != OutcomeMatch || strings.TrimSpace(ex0.Stdout) != strings.TrimSpace(ex2.Stdout) {
		return []any{fmt.Sprintf("EXEC_ERR:%s/%s", ex0.Outcome, ex2.Outcome), srcIdx, dstIdx, count, "err"}, "compiled_exec", ex0.Stderr
	}
	parts := strings.Fields(strings.TrimSpace(ex0.Stdout))
	if len(parts) != 5 {
		return []any{"BAD_OUT", ex0.Stdout}, "compiled_exec", ""
	}
	sOut, _ := strconv.Atoi(parts[1])
	dOut, _ := strconv.Atoi(parts[2])
	remOut, _ := strconv.Atoi(parts[3])
	return []any{parts[0], sOut, dOut, remOut, parts[4]}, "compiled_exec", ""
}

func observeLiftLiteral(ctx context.Context, rawHex, targetEndian string) (any, string, string) {
	raw, _ := hex.DecodeString(rawHex)
	order := core.LittleEndian
	if targetEndian == "big" {
		order = core.BigEndian
	}
	ir := vecLowIR(order, core.Function{
		Name:    "lift_literal",
		Address: 0x1000,
		Blocks: []core.Block{{
			ID:      1,
			Address: 0x1000,
			Instructions: []core.Instruction{
				vConstBytes(1, raw, 64, 0x1000),
				vInst(core.OpReturn, 0, 64, 0x1004, vOpVal(1, 64)),
			},
		}},
	})
	var finishSnap lowir2ssa.StageSnapshot
	res, err := lowir2ssa.Convert(ctx, ir,
		lowir2ssa.WithProgramCache(ssa.ProgramCacheMemory),
		lowir2ssa.WithStageObserver(func(s lowir2ssa.StageSnapshot) {
			if s.Stage == lowir2ssa.StageAfterFinish {
				finishSnap = s
			}
		}),
	)
	if err != nil {
		return "ERR:" + err.Error(), "ssa_finish", err.Error()
	}
	defer func() {
		if res.Program != nil {
			if res.Program.Cache != nil && !res.Program.Cache.IsClosed() {
				res.Program.Cache.CloseWithoutSave()
			}
			_ = res.Program.Close()
		}
	}()
	if finishSnap.SSAFunction != nil {
		for _, bid := range finishSnap.SSAFunction.Blocks {
			blk, ok := finishSnap.SSAFunction.GetBasicBlockByID(bid)
			if !ok || blk == nil {
				continue
			}
			for _, iid := range blk.Insts {
				inst, ok := finishSnap.SSAFunction.GetInstructionById(iid)
				if !ok || inst == nil {
					continue
				}
				if ret, ok := ssa.ToReturn(inst); ok && ret != nil && len(ret.Results) > 0 {
					if v, ok := finishSnap.SSAFunction.GetValueById(ret.Results[0]); ok {
						if ci, ok := ssa.ToConstInst(v); ok && ci != nil {
							return uint64(ci.Number()), "ssa_finish", ""
						}
					}
				}
			}
		}
	}
	return "NO_CONST", "ssa_finish", "return const not found"
}

func observeLiftData(rawHex, targetEndian string) (any, string, string) {
	raw, _ := hex.DecodeString(rawHex)
	order := core.LittleEndian
	if targetEndian == "big" {
		order = core.BigEndian
	}
	reader, err := core.NewByteReader("data", bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return "ERR:" + err.Error(), "decode", err.Error()
	}
	art := &core.Artifact{
		Kind:   core.KindNative,
		Format: core.FormatELF,
		Target: core.Target{OS: "linux", Architecture: core.ArchAMD64, Bits: 64, ByteOrder: order},
		Image: &core.Image{
			Sections: []core.Section{{
				Name:           ".rodata",
				VirtualAddress: 0x2000,
				FileOffset:     0,
				FileSize:       uint64(len(raw)),
				MemorySize:     uint64(len(raw)),
				Alloc:          true,
			}},
		},
		Reader: reader,
	}
	// Read data value through production LowIR -> SSA using WithPointerReader (size is in bits, matching reify.go).
	ptrRead := func(addr uint64, size uint16) (uint64, bool) {
		width := uint64(size / 8)
		if width != 4 && width != 8 {
			return 0, false
		}
		reg, err := art.RegionAt(addr, width)
		if err != nil {
			return 0, false
		}
		b, err := art.Reader.Bytes(reg.Offset, width)
		if err != nil || uint64(len(b)) < width {
			return 0, false
		}
		if art.Target.ByteOrder == core.BigEndian {
			if width == 8 {
				return binary.BigEndian.Uint64(b), true
			}
			return uint64(binary.BigEndian.Uint32(b)), true
		}
		if width == 8 {
			return binary.LittleEndian.Uint64(b), true
		}
		return uint64(binary.LittleEndian.Uint32(b)), true
	}
	ir := vecLowIR(order, core.Function{
		Name:    "lift_data",
		Address: 0x1000,
		Blocks: []core.Block{{
			ID:      1,
			Address: 0x1000,
			Instructions: []core.Instruction{
				vConst(1, 0x2000, 64, 0x1000),
				{Kind: core.OpLoad, Address: 0x1004, Operands: []core.Operand{vOpPtr(1)}, Results: []core.Value{{ID: 2, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}, Effects: core.EffectReadMemory},
				vInst(core.OpReturn, 0, 64, 0x1008, vOpVal(2, 64)),
			},
		}},
	})
	var finishSnap lowir2ssa.StageSnapshot
	res, err := lowir2ssa.Convert(context.Background(), ir,
		lowir2ssa.WithProgramCache(ssa.ProgramCacheMemory),
		lowir2ssa.WithPointerReader(ptrRead),
		lowir2ssa.WithStageObserver(func(s lowir2ssa.StageSnapshot) {
			if s.Stage == lowir2ssa.StageAfterFinish {
				finishSnap = s
			}
		}),
	)
	if err != nil {
		return "ERR:" + err.Error(), "ssa_finish", err.Error()
	}
	defer func() {
		if res.Program != nil {
			if res.Program.Cache != nil && !res.Program.Cache.IsClosed() {
				res.Program.Cache.CloseWithoutSave()
			}
			_ = res.Program.Close()
		}
	}()
	if finishSnap.SSAFunction != nil {
		for _, bid := range finishSnap.SSAFunction.Blocks {
			blk, ok := finishSnap.SSAFunction.GetBasicBlockByID(bid)
			if !ok || blk == nil {
				continue
			}
			for _, iid := range blk.Insts {
				inst, ok := finishSnap.SSAFunction.GetInstructionById(iid)
				if !ok || inst == nil {
					continue
				}
				if ret, ok := ssa.ToReturn(inst); ok && ret != nil && len(ret.Results) > 0 {
					if v, ok := finishSnap.SSAFunction.GetValueById(ret.Results[0]); ok {
						if ci, ok := ssa.ToConstInst(v); ok && ci != nil {
							return uint64(ci.Number()), "ssa_finish", ""
						}
					}
				}
			}
		}
	}
	return "UNRESOLVED_DATA", "ssa_finish", "pointer load did not fold to constant"
}

func observeLiftPC32(ctx context.Context, id string, sym *int64, addend, p, end int64) (any, string, string) {
	// Construct a real x86-64 RIP-relative instruction whose 4-byte disp32 sits at `p`
	// and whose instruction ends at `end`:
	// - end - p == 4: `lea rax, [rip+0]` (48 8d 05 00 00 00 00, len=7, start=p-3, end=p+4)
	// - end - p == 5: `cmp byte ptr [rip+0], 0` (80 3d 00 00 00 00 00, len=7, start=p-2, end=p+5)
	var code []byte
	var start uint64
	if end-p == 5 {
		start = uint64(p - 2)
		code = []byte{0x80, 0x3d, 0x00, 0x00, 0x00, 0x00, 0x00, 0xc3}
	} else {
		start = uint64(p - 3)
		code = []byte{0x48, 0x8d, 0x05, 0x00, 0x00, 0x00, 0x00, 0xc3}
	}
	rel := core.Relocation{
		Address: uint64(p),
		Type:    "R_X86_64_PC32",
		Width:   4,
	}
	if sym != nil {
		rel.Symbol = "sym_" + id
		rel.Value = uint64(*sym + addend)
		rel.Addend = addend
		rel.HasAddend = true
		rel.HasValue = true
		rel.State = core.RelocStateResolved
	} else {
		rel.Symbol = "undef_" + id
		rel.Value = 0
		rel.State = core.RelocStateUnresolved
	}
	target := core.Target{OS: "linux", Architecture: core.ArchAMD64, Bits: 64, ByteOrder: core.LittleEndian}
	reader, _ := core.NewByteReader(id, bytes.NewReader(code), int64(len(code)))
	parsed, err := (amd64.Parser{}).Parse(ctx, core.ParseRequest{
		Target:           target,
		Address:          start,
		Reader:           reader,
		Relocations:      []core.Relocation{rel},
		RawIndirectJumps: true,
	})
	if err != nil {
		return "ERR:" + err.Error(), "decode", err.Error()
	}
	for _, d := range parsed.Diagnostics {
		lower := strings.ToLower(d.Code + " " + d.Message)
		if strings.Contains(lower, "overflow") {
			return "overflow", "initial_lowir", d.Message
		}
		if strings.Contains(lower, "unresolved") {
			return "unresolved", "initial_lowir", d.Message
		}
	}
	// Extract the pointer constant produced by x86 lifter's address() for [rip+0].
	if parsed.IR != nil && len(parsed.IR.Functions) > 0 {
		for _, b := range parsed.IR.Functions[0].Blocks {
			for _, ins := range b.Instructions {
				if ins.Kind == core.OpConstant && len(ins.Results) == 1 && ins.Results[0].Type.Kind == core.TypePointer && len(ins.Operands) == 1 {
					var val uint64
					for i := len(ins.Operands[0].Literal) - 1; i >= 0; i-- {
						val = (val << 8) | uint64(ins.Operands[0].Literal[i])
					}
					return int64(val), "initial_lowir", ""
				}
			}
		}
	}
	return "NO_PTR", "initial_lowir", "no pointer constant emitted"
}

// ============================================================================
// Part C: 24 MEMORY vector adapters (A1-A6, B1-B6, C1-C6, D1-D6)
// ============================================================================

func observeMemoryVector(ctx context.Context, tmpDir string, mc memoryCase) (any, string, string) {
	fnName := "mem_" + strings.ToLower(mc.ID)
	order := core.LittleEndian
	if mc.Endian == "big" {
		order = core.BigEndian
	}
	nextVal := core.ValueID(1)
	nv := func() core.ValueID { id := nextVal; nextVal++; return id }

	// Helper: build pointer expr A + signedOff where A = baseID (either rsp-32 or arg pointer).
	emitPtr := func(insts *[]core.Instruction, baseID core.ValueID, off int, addr uint64) core.ValueID {
		if off == 0 {
			return baseID
		}
		c := nv()
		res := nv()
		op := core.OpAdd
		mag := uint64(off)
		if off < 0 {
			op = core.OpSub
			mag = uint64(-off)
		}
		*insts = append(*insts,
			vConst(c, mag, 64, addr),
			core.Instruction{
				Kind:     op,
				Address:  addr + 1,
				Operands: []core.Operand{vOpPtr(baseID), vOpVal(c, 64)},
				Results:  []core.Value{{ID: res, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}},
			},
		)
		return res
	}

	// Helper: emit a concrete store of `hexVal` (width bytes) to `ptrID` respecting `mc.Endian`
	// on little-endian host execution so both LE and BE cases run accurately on host CPU.
	emitTypedStore := func(insts *[]core.Instruction, ptrID core.ValueID, width int, hexVal string, addr uint64) {
		valBig, _ := new(big.Int).SetString(hexVal, 16)
		if width <= 8 {
			bits := uint16(width * 8)
			u := valBig.Uint64()
			if mc.Endian == "big" {
				// Store big-endian byte layout into memory so byte-level reads at any offset see BE bytes.
				be := valBig.FillBytes(make([]byte, width))
				u = 0
				for i := width - 1; i >= 0; i-- {
					u = (u << 8) | uint64(be[i])
				}
			}
			cv := nv()
			*insts = append(*insts,
				vConst(cv, u, bits, addr),
				core.Instruction{Kind: core.OpStore, Address: addr + 1, Operands: []core.Operand{vOpPtr(ptrID), vOpVal(cv, bits)}, Effects: core.EffectWriteMemory},
			)
			return
		}
		// Width > 8 (e.g., 16-byte vector store C4): emit 16-byte store via 2x8-byte stores or 128-bit store.
		be := valBig.FillBytes(make([]byte, width))
		raw := make([]byte, width)
		if mc.Endian == "little" {
			for i := 0; i < width; i++ {
				raw[i] = be[width-1-i]
			}
		} else {
			copy(raw, be)
		}
		for pos := 0; pos < width; {
			chunk := 8
			if width-pos < 8 {
				chunk = width - pos
				if chunk >= 4 {
					chunk = 4
				} else if chunk >= 2 {
					chunk = 2
				} else {
					chunk = 1
				}
			}
			p := emitPtr(insts, ptrID, pos, addr+uint64(pos))
			cv := nv()
			var u uint64
			for i := chunk - 1; i >= 0; i-- {
				u = (u << 8) | uint64(raw[pos+i])
			}
			bits := uint16(chunk * 8)
			*insts = append(*insts,
				vConst(cv, u, bits, addr+uint64(pos)+1),
				core.Instruction{Kind: core.OpStore, Address: addr + uint64(pos) + 2, Operands: []core.Operand{vOpPtr(p), vOpVal(cv, bits)}, Effects: core.EffectWriteMemory},
			)
			pos += chunk
		}
	}

	// Build each memory case with the EXACT static CFG/alias shape from cases/memory/README.md!
	var blocks []core.Block
	var externHooks string
	var callExpr string
	numReads := len(mc.Expected.Reads)
	readWidth := int(jsonInt64(mc.Events[len(mc.Events)-1][2]))

	emitStackBase := func(insts *[]core.Instruction) core.ValueID {
		vSP := nv()
		cOff := nv()
		vA := nv()
		*insts = append(*insts,
			vInst(core.OpReadRegister, vSP, 64, 0x2000, vOpReg("rsp", 64)),
			vConst(cOff, 32, 64, 0x2002),
			core.Instruction{
				Kind:     core.OpSub,
				Address:  0x2004,
				Operands: []core.Operand{vOpVal(vSP, 64), vOpVal(cOff, 64)},
				Results:  []core.Value{{ID: vA, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}},
			},
		)
		return vA
	}

	switch mc.ID {
	case "A1", "A2", "A3", "A4", "A5", "A6":
		// Diamond CFG on A = rsp-32 (so negative offset A-2 in A5 stays in-frame!):
		// b1: W(0,8,"0"), branch on rdi -> b2 (write arm) / b3 (join)
		// b2: second W event (for A2, use A1's W(4,4,"1") in the untaken arm!), jump b3
		// b3: R(0,8) -> return
		var b1Insts, b2Insts, b3Insts []core.Instruction
		vA := emitStackBase(&b1Insts)
		emitTypedStore(&b1Insts, vA, 8, "0", 0x2010)
		vCond := nv()
		b1Insts = append(b1Insts,
			vInst(core.OpReadRegister, vCond, 64, 0x2020, vOpReg("rdi", 64)),
			core.Instruction{Kind: core.OpBranch, Address: 0x2024, Operands: []core.Operand{vOpVal(vCond, 64)}, Targets: []core.BlockID{2, 3}},
		)
		armOff, armWidth, armHex := 4, 4, "1"
		takeArm := 1
		if mc.ID == "A2" {
			takeArm = 0
		} else {
			armOff = int(jsonInt64(mc.Events[1][1]))
			armWidth = int(jsonInt64(mc.Events[1][2]))
			armHex = mc.Events[1][3].(string)
		}
		pArm := emitPtr(&b2Insts, vA, armOff, 0x2030)
		emitTypedStore(&b2Insts, pArm, armWidth, armHex, 0x2040)
		b2Insts = append(b2Insts, core.Instruction{Kind: core.OpJump, Address: 0x2050, Targets: []core.BlockID{3}})

		vLoad := nv()
		b3Insts = append(b3Insts,
			core.Instruction{Kind: core.OpLoad, Address: 0x2060, Operands: []core.Operand{vOpPtr(vA)}, Results: []core.Value{{ID: vLoad, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadMemory},
			vInst(core.OpReturn, 0, 64, 0x2064, vOpVal(vLoad, 64)),
		)
		blocks = []core.Block{
			{ID: 1, Address: 0x2000, Instructions: b1Insts},
			{ID: 2, Address: 0x2030, Instructions: b2Insts},
			{ID: 3, Address: 0x2060, Instructions: b3Insts},
		}
		callExpr = fmt.Sprintf("out[0] = (uint64_t)reify_%s(%dULL);", fnName, takeArm)

	case "B1":
		// Two arms both write 0 (8B) to A; join reads A.
		var b1, b2, b3, b4 []core.Instruction
		vA := emitStackBase(&b1)
		vCond := nv()
		b1 = append(b1,
			vInst(core.OpReadRegister, vCond, 64, 0x2010, vOpReg("rdi", 64)),
			core.Instruction{Kind: core.OpBranch, Address: 0x2014, Operands: []core.Operand{vOpVal(vCond, 64)}, Targets: []core.BlockID{2, 3}},
		)
		emitTypedStore(&b2, vA, 8, "0", 0x2020)
		b2 = append(b2, core.Instruction{Kind: core.OpJump, Address: 0x2028, Targets: []core.BlockID{4}})
		emitTypedStore(&b3, vA, 8, "0", 0x2030)
		b3 = append(b3, core.Instruction{Kind: core.OpJump, Address: 0x2038, Targets: []core.BlockID{4}})
		vLoad := nv()
		b4 = append(b4,
			core.Instruction{Kind: core.OpLoad, Address: 0x2040, Operands: []core.Operand{vOpPtr(vA)}, Results: []core.Value{{ID: vLoad, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadMemory},
			vInst(core.OpReturn, 0, 64, 0x2044, vOpVal(vLoad, 64)),
		)
		blocks = []core.Block{
			{ID: 1, Address: 0x2000, Instructions: b1},
			{ID: 2, Address: 0x2020, Instructions: b2},
			{ID: 3, Address: 0x2030, Instructions: b3},
			{ID: 4, Address: 0x2040, Instructions: b4},
		}
		callExpr = fmt.Sprintf("out[0] = (uint64_t)reify_%s(1ULL);", fnName)

	case "B2", "B3":
		// 0-or-more iteration loop: rdi=n, rsi=out_ptr.
		// b1: A=rsp-32; *A=0; jump b2
		// b2 (header): v=*(uint64*)A; *out=v; out+=8; if (n==0) goto b4 else b3
		// b3 (body): *(uint32*)(A+4)=1; n--; goto b2
		// b4: return v
		var b1, b2, b3, b4 []core.Instruction
		vA := emitStackBase(&b1)
		emitTypedStore(&b1, vA, 8, "0", 0x2010)
		b1 = append(b1, core.Instruction{Kind: core.OpJump, Address: 0x2018, Targets: []core.BlockID{2}})

		vLoad := nv()
		vOut := nv()
		vN := nv()
		vZero := nv()
		vDone := nv()
		b2 = append(b2,
			core.Instruction{Kind: core.OpLoad, Address: 0x2020, Operands: []core.Operand{vOpPtr(vA)}, Results: []core.Value{{ID: vLoad, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadMemory},
			vInst(core.OpReadRegister, vOut, 64, 0x2024, vOpReg("rsi", 64)),
			core.Instruction{Kind: core.OpStore, Address: 0x2026, Operands: []core.Operand{vOpPtr(vOut), vOpVal(vLoad, 64)}, Effects: core.EffectWriteMemory},
			vInst(core.OpReadRegister, vN, 64, 0x2028, vOpReg("rdi", 64)),
			vConst(vZero, 0, 64, 0x202a),
			vInst(core.OpEqual, vDone, 1, 0x202c, vOpVal(vN, 64), vOpVal(vZero, 64)),
			core.Instruction{Kind: core.OpBranch, Address: 0x202e, Operands: []core.Operand{vOpVal(vDone, 1)}, Targets: []core.BlockID{4, 3}},
		)
		pHi := emitPtr(&b3, vA, 4, 0x2030)
		emitTypedStore(&b3, pHi, 4, "1", 0x2036)
		vOne, vNNext, vEight, vOutNext := nv(), nv(), nv(), nv()
		b3 = append(b3,
			vConst(vOne, 1, 64, 0x2040),
			vInst(core.OpSub, vNNext, 64, 0x2042, vOpVal(vN, 64), vOpVal(vOne, 64)),
			vInst(core.OpWriteRegister, 0, 64, 0x2044, vOpReg("rdi", 64), vOpVal(vNNext, 64)),
			vConst(vEight, 8, 64, 0x2046),
			vInst(core.OpAdd, vOutNext, 64, 0x2048, vOpVal(vOut, 64), vOpVal(vEight, 64)),
			vInst(core.OpWriteRegister, 0, 64, 0x204a, vOpReg("rsi", 64), vOpVal(vOutNext, 64)),
			core.Instruction{Kind: core.OpJump, Address: 0x204c, Targets: []core.BlockID{2}},
		)
		b4 = append(b4, vInst(core.OpReturn, 0, 64, 0x2050, vOpVal(vLoad, 64)))
		blocks = []core.Block{
			{ID: 1, Address: 0x2000, Instructions: b1},
			{ID: 2, Address: 0x2020, Instructions: b2},
			{ID: 3, Address: 0x2030, Instructions: b3},
			{ID: 4, Address: 0x2050, Instructions: b4},
		}
		iters := 2
		if mc.ID == "B3" {
			iters = 0
		}
		callExpr = fmt.Sprintf("reify_%s(%dULL, (uint64_t)(uintptr_t)out);", fnName, iters)

	case "B4", "B5", "B6":
		// rdi = A ptr, rsi = dynamic alias ptr P.
		var b1 []core.Instruction
		vA := nv()
		vP := nv()
		b1 = append(b1,
			core.Instruction{Kind: core.OpReadRegister, Address: 0x2000, Operands: []core.Operand{vOpReg("rdi", 64)}, Results: []core.Value{{ID: vA, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}},
			core.Instruction{Kind: core.OpReadRegister, Address: 0x2002, Operands: []core.Operand{vOpReg("rsi", 64)}, Results: []core.Value{{ID: vP, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}},
		)
		emitTypedStore(&b1, vA, 8, "0", 0x2010)
		if mc.ID == "B6" {
			emitTypedStore(&b1, vP, 4, "1", 0x2020)
			emitTypedStore(&b1, vA, 8, "3", 0x2030)
		} else {
			emitTypedStore(&b1, vP, 8, "2", 0x2020)
		}
		vLoad := nv()
		b1 = append(b1,
			core.Instruction{Kind: core.OpLoad, Address: 0x2040, Operands: []core.Operand{vOpPtr(vA)}, Results: []core.Value{{ID: vLoad, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadMemory},
			vInst(core.OpReturn, 0, 64, 0x2044, vOpVal(vLoad, 64)),
		)
		blocks = []core.Block{{ID: 1, Address: 0x2000, Instructions: b1}}
		pOff := 0
		if mc.ID == "B5" {
			pOff = 8
		}
		callExpr = fmt.Sprintf("uint64_t buf[4] = {0}; out[0] = (uint64_t)reify_%s((void *)&buf[1], (void *)((uint8_t*)&buf[1] + %d));", fnName, pOff)

	case "C1":
		// A=rsp-32; *A=0; call ext_write_u32(A+4); read *A.
		var b1 []core.Instruction
		vA := emitStackBase(&b1)
		emitTypedStore(&b1, vA, 8, "0", 0x2010)
		p4 := emitPtr(&b1, vA, 4, 0x2020)
		b1 = append(b1,
			vInst(core.OpWriteRegister, 0, 64, 0x2024, vOpReg("rdi", 64), vOpPtr(p4)),
			core.Instruction{Kind: core.OpCall, Address: 0x2028, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "ext_write_u32"}}, Effects: core.EffectCall | core.EffectUnknown},
		)
		vLoad := nv()
		b1 = append(b1,
			core.Instruction{Kind: core.OpLoad, Address: 0x2030, Operands: []core.Operand{vOpPtr(vA)}, Results: []core.Value{{ID: vLoad, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadMemory},
			vInst(core.OpReturn, 0, 64, 0x2034, vOpVal(vLoad, 64)),
		)
		blocks = []core.Block{{ID: 1, Address: 0x2000, Instructions: b1}}
		externHooks = `uint64_t ext_write_u32(void *p) { *(uint32_t*)p = 1U; return 0; }`
		callExpr = fmt.Sprintf("out[0] = (uint64_t)reify_%s();", fnName)

	case "C2":
		// Publish &A into *rdi (global slot), write 0 to A, call no-arg ext_write_pub(), read A.
		var b1 []core.Instruction
		vA := emitStackBase(&b1)
		vPubSlot := nv()
		b1 = append(b1,
			core.Instruction{Kind: core.OpReadRegister, Address: 0x2008, Operands: []core.Operand{vOpReg("rdi", 64)}, Results: []core.Value{{ID: vPubSlot, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}},
			core.Instruction{Kind: core.OpStore, Address: 0x200a, Operands: []core.Operand{vOpPtr(vPubSlot), vOpPtr(vA)}, Effects: core.EffectWriteMemory},
		)
		emitTypedStore(&b1, vA, 8, "0", 0x2010)
		b1 = append(b1,
			core.Instruction{Kind: core.OpCall, Address: 0x2020, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "ext_write_pub"}}, Effects: core.EffectCall | core.EffectUnknown},
		)
		vLoad := nv()
		b1 = append(b1,
			core.Instruction{Kind: core.OpLoad, Address: 0x2030, Operands: []core.Operand{vOpPtr(vA)}, Results: []core.Value{{ID: vLoad, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadMemory},
			vInst(core.OpReturn, 0, 64, 0x2034, vOpVal(vLoad, 64)),
		)
		blocks = []core.Block{{ID: 1, Address: 0x2000, Instructions: b1}}
		externHooks = `static uint64_t *__g_pub_slot = 0; uint64_t ext_write_pub(void) { if (__g_pub_slot) *__g_pub_slot = 4ULL; return 0; }`
		callExpr = fmt.Sprintf("out[0] = (uint64_t)reify_%s((void *)&__g_pub_slot);", fnName)

	case "C3", "C6":
		var b1 []core.Instruction
		vA := emitStackBase(&b1)
		emitTypedStore(&b1, vA, 8, "0", 0x2010)
		callee := "ext_nop"
		if mc.ID == "C6" {
			callee = "ext_barrier"
		}
		b1 = append(b1,
			core.Instruction{Kind: core.OpCall, Address: 0x2020, Operands: []core.Operand{{Kind: core.OperandSymbol, Name: callee}}, Effects: core.EffectCall | core.EffectUnknown},
		)
		vLoad := nv()
		b1 = append(b1,
			core.Instruction{Kind: core.OpLoad, Address: 0x2030, Operands: []core.Operand{vOpPtr(vA)}, Results: []core.Value{{ID: vLoad, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadMemory},
			vInst(core.OpReturn, 0, 64, 0x2034, vOpVal(vLoad, 64)),
		)
		blocks = []core.Block{{ID: 1, Address: 0x2000, Instructions: b1}}
		externHooks = fmt.Sprintf(`uint64_t %s(void) { return 0; }`, callee)
		callExpr = fmt.Sprintf("out[0] = (uint64_t)reify_%s();", fnName)

	case "C4", "C5":
		var b1 []core.Instruction
		vA := emitStackBase(&b1)
		emitTypedStore(&b1, vA, 8, "0", 0x2010)
		sOff := int(jsonInt64(mc.Events[1][1]))
		sWidth := int(jsonInt64(mc.Events[1][2]))
		sHex := mc.Events[1][3].(string)
		pS := emitPtr(&b1, vA, sOff, 0x2020)
		emitTypedStore(&b1, pS, sWidth, sHex, 0x2030)
		vLoad := nv()
		b1 = append(b1,
			core.Instruction{Kind: core.OpLoad, Address: 0x2060, Operands: []core.Operand{vOpPtr(vA)}, Results: []core.Value{{ID: vLoad, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadMemory},
			vInst(core.OpReturn, 0, 64, 0x2064, vOpVal(vLoad, 64)),
		)
		blocks = []core.Block{{ID: 1, Address: 0x2000, Instructions: b1}}
		callExpr = fmt.Sprintf("out[0] = (uint64_t)reify_%s();", fnName)

	case "D1", "D2", "D3":
		var b1 []core.Instruction
		vA := emitStackBase(&b1)
		// Feed the native target-endian integer 0x11223344 directly so lowir2ssa's
		// endian-aware subword extraction (LE shift 8*d vs BE shift 8*(W-R-d)) is exercised!
		cv := nv()
		b1 = append(b1,
			vConst(cv, 0x11223344, 32, 0x2010),
			core.Instruction{Kind: core.OpStore, Address: 0x2011, Operands: []core.Operand{vOpPtr(vA), vOpVal(cv, 32)}, Effects: core.EffectWriteMemory},
		)
		rOff := int(jsonInt64(mc.Events[1][1]))
		pR := emitPtr(&b1, vA, rOff, 0x2020)
		vLoad := nv()
		b1 = append(b1,
			core.Instruction{Kind: core.OpLoad, Address: 0x2030, Operands: []core.Operand{vOpPtr(pR)}, Results: []core.Value{{ID: vLoad, Type: core.ValueType{Kind: core.TypeInteger, Bits: 16}}}, Effects: core.EffectReadMemory},
			vInst(core.OpReturn, 0, 16, 0x2034, vOpVal(vLoad, 16)),
		)
		blocks = []core.Block{{ID: 1, Address: 0x2000, Instructions: b1}}
		callExpr = fmt.Sprintf("out[0] = (uint64_t)reify_%s();", fnName)

	case "D4":
		// Two volatile/observable reads into out[0], out[1].
		var b1 []core.Instruction
		vA := emitStackBase(&b1)
		emitTypedStore(&b1, vA, 8, "0", 0x2010)
		vOut := nv()
		vL1, vL2 := nv(), nv()
		b1 = append(b1,
			core.Instruction{Kind: core.OpReadRegister, Address: 0x2018, Operands: []core.Operand{vOpReg("rdi", 64)}, Results: []core.Value{{ID: vOut, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}},
			core.Instruction{Kind: core.OpLoad, Address: 0x2020, Operands: []core.Operand{vOpPtr(vA)}, Results: []core.Value{{ID: vL1, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadMemory | core.EffectVolatile},
			core.Instruction{Kind: core.OpStore, Address: 0x2024, Operands: []core.Operand{vOpPtr(vOut), vOpVal(vL1, 64)}, Effects: core.EffectWriteMemory},
			core.Instruction{Kind: core.OpLoad, Address: 0x2028, Operands: []core.Operand{vOpPtr(vA)}, Results: []core.Value{{ID: vL2, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadMemory | core.EffectVolatile},
		)
		pOut1 := emitPtr(&b1, vOut, 8, 0x202c)
		b1 = append(b1,
			core.Instruction{Kind: core.OpStore, Address: 0x2030, Operands: []core.Operand{vOpPtr(pOut1), vOpVal(vL2, 64)}, Effects: core.EffectWriteMemory},
			vInst(core.OpReturn, 0, 64, 0x2034, vOpVal(vL2, 64)),
		)
		blocks = []core.Block{{ID: 1, Address: 0x2000, Instructions: b1}}
		callExpr = fmt.Sprintf("reify_%s((void *)out);", fnName)

	case "D5":
		var b1 []core.Instruction
		vA := nv()
		b1 = append(b1, core.Instruction{Kind: core.OpReadRegister, Address: 0x2000, Operands: []core.Operand{vOpReg("rdi", 64)}, Results: []core.Value{{ID: vA, Type: core.ValueType{Kind: core.TypePointer, Bits: 64}}}})
		emitTypedStore(&b1, vA, 8, "7", 0x2010)
		vLoad := nv()
		b1 = append(b1,
			core.Instruction{Kind: core.OpLoad, Address: 0x2020, Operands: []core.Operand{vOpPtr(vA)}, Results: []core.Value{{ID: vLoad, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}, Effects: core.EffectReadMemory},
			vInst(core.OpReturn, 0, 64, 0x2024, vOpVal(vLoad, 64)),
		)
		blocks = []core.Block{{ID: 1, Address: 0x2000, Instructions: b1}}
		callExpr = fmt.Sprintf("uint64_t slot = 0; out[0] = (uint64_t)reify_%s((void *)&slot);", fnName)

	case "D6":
		// Write i32 0x80000000 to A, load f32 from A, return raw bits via fp.to_bits.
		var b1 []core.Instruction
		vA := emitStackBase(&b1)
		emitTypedStore(&b1, vA, 4, "80000000", 0x2010)
		vFLoad := nv()
		vBits := nv()
		b1 = append(b1,
			core.Instruction{Kind: core.OpLoad, Address: 0x2020, Operands: []core.Operand{vOpPtr(vA)}, Results: []core.Value{{ID: vFLoad, Type: core.ValueType{Kind: core.TypeFloat, Bits: 32}}}, Effects: core.EffectReadMemory},
			core.Instruction{
				Kind:     core.OpIntrinsic,
				Address:  0x2024,
				Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "fp.to_bits"}, {Kind: core.OperandValue, Type: core.ValueType{Kind: core.TypeFloat, Bits: 32}, Value: vFLoad}},
				Results:  []core.Value{{ID: vBits, Type: core.ValueType{Kind: core.TypeInteger, Bits: 32}}},
			},
			vInst(core.OpReturn, 0, 32, 0x2028, vOpVal(vBits, 32)),
		)
		blocks = []core.Block{{ID: 1, Address: 0x2000, Instructions: b1}}
		callExpr = fmt.Sprintf("out[0] = (uint64_t)reify_%s();", fnName)
	}

	ir := vecLowIR(order, core.Function{Name: fnName, Address: 0x2000, Blocks: blocks})
	trace, err := runLowIRToCStaged(ctx, nil, ir, nil, pass.MachineNames())
	if err != nil {
		return []string{"ERR:" + err.Error()}, trace.FirstStage, err.Error()
	}
	defer trace.Close()

	// Static backend_rule check for observable volatile loads (D4): must preserve >= 2 Load effects!
	if mc.BackendRule == "observable" {
		if snap, ok := trace.Snapshot(lowir2ssa.StageAfterFinish, ""); ok && snap.Machine != nil {
			loads := 0
			for _, eff := range snap.Machine.Effects[snap.SSAFunction] {
				if eff.Kind == ssamachine.Load {
					if eff.Result != nil {
						if ci, isConst := ssa.ToConstInst(eff.Result); isConst && ci != nil {
							continue
						}
					}
					loads++
				}
			}
			if loads < numReads {
				return []string{fmt.Sprintf("DROPPED_OBSERVABLE_LOADS:%d<%d", loads, numReads)}, "machine", "volatile load folded away"
			}
		}
	}

	cText := trace.Rendered.Text
	if externHooks != "" {
		// Replace any conflicting forward decl of our hook symbol (with or without extern).
		for _, sym := range []string{"ext_write_u32", "ext_write_pub", "ext_nop", "ext_barrier"} {
			if strings.Contains(externHooks, sym) {
				lines := strings.Split(cText, "\n")
				kept := lines[:0]
				for _, ln := range lines {
					tr := strings.TrimSpace(ln)
					if !strings.HasPrefix(ln, " ") && !strings.HasPrefix(ln, "\t") &&
						strings.HasSuffix(tr, ");") && strings.Contains(tr, sym+"(") && !strings.Contains(tr, " = ") {
						continue
					}
					kept = append(kept, ln)
				}
				cText = strings.Join(kept, "\n")
			}
		}
		if idx := strings.Index(cText, "/* ABI "); idx >= 0 {
			cText = cText[:idx] + externHooks + "\n" + cText[idx:]
		} else {
			cText = externHooks + "\n" + cText
		}
	}

	// Adapt arity for C1/C2/C3/C6/A*/D* if rendered prototype differs.
	protos := parseRenderedPrototypes(cText)
	if p, ok := protos["reify_"+fnName]; ok && p.Arity == 0 && strings.Contains(callExpr, "reify_"+fnName+"(") && !strings.Contains(callExpr, "reify_"+fnName+"()") {
		callExpr = fmt.Sprintf("out[0] = (uint64_t)reify_%s();", fnName)
	}

	mainC := fmt.Sprintf(`int main(void) {
    __reify_test_install_handlers();
    uint64_t out[8] = {0};
    %s
    for (int i = 0; i < %d; i++) {
        if (i) putchar(' ');
        printf("%%016llx", (unsigned long long)out[i]);
    }
    putchar('\n');
    return 0;
}`, callExpr, numReads)

	ex0 := compileAndRunGeneratedC(ctx, tmpDir, fnName, cText, mainC, "-O0", 2*time.Second)
	ex2 := compileAndRunGeneratedC(ctx, tmpDir, fnName, cText, mainC, "-O2", 2*time.Second)
	if ex0.Outcome != OutcomeMatch || ex2.Outcome != OutcomeMatch || strings.TrimSpace(ex0.Stdout) != strings.TrimSpace(ex2.Stdout) {
		return []string{fmt.Sprintf("EXEC_ERR:O0=%s,O2=%s", ex0.Outcome, ex2.Outcome)}, "compiled_exec", ex0.Stderr
	}

	parts := strings.Fields(strings.TrimSpace(ex0.Stdout))
	reads := make([]string, 0, len(parts))
	for _, h := range parts {
		u, _ := strconv.ParseUint(h, 16, 64)
		// Format according to read width and case endianness.
		if mc.Endian == "big" && mc.ID != "D2" && mc.ID != "D3" {
			// On LE host, raw bytes loaded as LE uint need byte-swap back to BE numeric value.
			var leBytes [8]byte
			binary.LittleEndian.PutUint64(leBytes[:], u)
			reads = append(reads, hex.EncodeToString(leBytes[:readWidth]))
		} else {
			mask := uint64(0xffffffffffffffff)
			if readWidth < 8 {
				mask = (uint64(1) << uint(readWidth*8)) - 1
			}
			reads = append(reads, fmt.Sprintf("%0*x", readWidth*2, u&mask))
		}
	}
	return reads, "compiled_exec", ""
}
