package csource_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/ssa2source/csource"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

func amd64TestLowIR(fn core.Function) *core.LowIR {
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

func makeBranchSlotIR(name string, taken, fall core.BranchSlot) *core.LowIR {
	br := core.Instruction{
		Kind:     core.OpBranch,
		Address:  0x1004,
		Operands: []core.Operand{{Kind: core.OperandValue, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}, Value: 1}},
	}
	br.SetBranchSlots(taken, fall)
	blocks := []core.Block{
		{
			ID:      1,
			Address: 0x1000,
			Instructions: []core.Instruction{
				{
					Kind:     core.OpReadRegister,
					Address:  0x1000,
					Operands: []core.Operand{{Kind: core.OperandRegister, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}, Name: "rdi"}},
					Results:  []core.Value{{ID: 1, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}},
				},
				br,
			},
		},
	}
	if taken.Kind == core.BranchSlotLocal || fall.Kind == core.BranchSlotLocal {
		blocks = append(blocks, core.Block{
			ID:      2,
			Address: 0x1020,
			Instructions: []core.Instruction{
				{
					Kind:     core.OpConstant,
					Address:  0x1020,
					Operands: []core.Operand{{Kind: core.OperandConstant, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}, Literal: []byte{0x20, 0x10, 0, 0, 0, 0, 0, 0}}},
					Results:  []core.Value{{ID: 2, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}},
				},
				{
					Kind:     core.OpReturn,
					Address:  0x1024,
					Operands: []core.Operand{{Kind: core.OperandValue, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}, Value: 2}},
				},
			},
		})
	}
	return amd64TestLowIR(core.Function{Name: name, Address: 0x1000, Blocks: blocks})
}

func injectBranchHookAndRun(t *testing.T, renderedC, mainC string) string {
	t.Helper()
	cc := ""
	for _, cand := range []string{"clang", "gcc", "cc"} {
		if p, err := exec.LookPath(cand); err == nil {
			cc = p
			break
		}
	}
	if cc == "" {
		t.Skip("no host C compiler available")
	}
	hook := `#define REIFY_EXTERNAL_BRANCH_HOOK 1
#define REIFY_UNRESOLVED_BRANCH_HOOK 1
static void __reify_external_branch(uint64_t target) {
    printf("external:0x%llx\n", (unsigned long long)target);
    fflush(stdout);
    exit(0);
}
static void __reify_unresolved_branch(const char *reason) {
    printf("unresolved:%s\n", reason ? reason : "");
    fflush(stdout);
    exit(0);
}
`
	cText := renderedC
	if idx := strings.Index(cText, "#ifndef REIFY_EXTERNAL_BRANCH_HOOK"); idx >= 0 {
		cText = cText[:idx] + hook + "\n" + cText[idx:]
	} else {
		cText = hook + "\n" + cText
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "branch_test.c")
	bin := filepath.Join(dir, "branch_test")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if err := os.WriteFile(src, []byte(cText+"\n"+mainC+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(cc, "-O0", "-w", src, "-o", bin).CombinedOutput(); err != nil {
		t.Fatalf("compile failed: %v\n%s\n--- C ---\n%s", err, string(out), cText)
	}
	out, err := exec.Command(bin).CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, string(out))
	}
	return strings.TrimSpace(string(out))
}

// TestLift01CSourceBranchPolarityAndNoSilentReturnZero tests all non-local
// branch slot combinations through lowir2ssa -> csource -> compiled C execution
// with an injected external exit stub.
func TestLift01CSourceBranchPolarityAndNoSilentReturnZero(t *testing.T) {
	ctx := context.Background()

	cases := []struct {
		name      string
		taken     core.BranchSlot
		fall      core.BranchSlot
		diagCode  string
		wantCond1 string
		wantCond0 string
	}{
		{
			name:      "ExternalTaken_LocalFallthrough",
			taken:     core.ExternalBranchSlot(0x4040, ""),
			fall:      core.LocalBranchSlot(2),
			diagCode:  "csource-external-branch",
			wantCond1: "external:0x4040",
			wantCond0: "local:0x1020",
		},
		{
			name:      "Reversed_LocalTaken_ExternalFallthrough",
			taken:     core.LocalBranchSlot(2),
			fall:      core.ExternalBranchSlot(0x4040, ""),
			diagCode:  "csource-external-branch",
			wantCond1: "local:0x1020",
			wantCond0: "external:0x4040",
		},
		{
			name:      "DualExternal",
			taken:     core.ExternalBranchSlot(0x4040, ""),
			fall:      core.ExternalBranchSlot(0x5050, ""),
			diagCode:  "csource-external-branch",
			wantCond1: "external:0x4040",
			wantCond0: "external:0x5050",
		},
		{
			name:      "LocalTaken_UnresolvedFallthrough",
			taken:     core.LocalBranchSlot(2),
			fall:      core.UnresolvedBranchSlot("truncated-bytes", 0x1008),
			diagCode:  "csource-unresolved-branch",
			wantCond1: "local:0x1020",
			wantCond0: "unresolved:truncated-bytes@0x1008",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fnName := "br_" + strings.ToLower(tc.name)
			ir := makeBranchSlotIR(fnName, tc.taken, tc.fall)
			converted, err := lowir2ssa.Convert(ctx, ir, lowir2ssa.WithMachineModel())
			if err != nil {
				t.Fatalf("Convert failed: %v", err)
			}
			rendered, err := csource.RenderSSAWithOptions(ctx, converted.Program, nil, converted.Machine, csource.RenderOptions{})
			if err != nil {
				t.Fatalf("RenderSSAWithOptions failed: %v", err)
			}
			if !rendered.Partial {
				t.Fatalf("expected Partial=true for %s", tc.name)
			}
			hasDiag := false
			for _, d := range rendered.Diagnostics {
				if d.Code == tc.diagCode {
					hasDiag = true
				}
			}
			if !hasDiag {
				t.Fatalf("expected diagnostic %s, got %+v", tc.diagCode, rendered.Diagnostics)
			}

			isVoid := strings.Contains(rendered.Text, "static void reify_"+fnName+"(")
			for _, runCase := range []struct {
				arg  int
				want string
			}{{1, tc.wantCond1}, {0, tc.wantCond0}} {
				var mainC string
				if isVoid {
					mainC = fmt.Sprintf(`int main(void) {
    reify_%s(%dULL);
    printf("returned-void\n");
    return 0;
}`, fnName, runCase.arg)
				} else {
					mainC = fmt.Sprintf(`int main(void) {
    uint64_t r = (uint64_t)reify_%s(%dULL);
    printf("local:0x%%llx\n", (unsigned long long)r);
    return 0;
}`, fnName, runCase.arg)
				}
				got := injectBranchHookAndRun(t, rendered.Text, mainC)
				if got != runCase.want {
					t.Fatalf("cond=%d got %q, want %q\n--- C ---\n%s", runCase.arg, got, runCase.want, rendered.Text)
				}
			}
		})
	}
}

// TestLift01CSourceDirectNilEdgeNeverReturnsZero verifies csource.edge(from, nil)
// emits __reify_unresolved_branch instead of fabricating `return 0;`.
func TestLift01CSourceDirectNilEdgeNeverReturnsZero(t *testing.T) {
	ctx := context.Background()
	ir := makeBranchSlotIR("nil_edge_fn", core.LocalBranchSlot(2), core.LocalBranchSlot(2))
	// Build a normal 2-arm SSA function first, then deliberately clear False=0 on its ssa.If.
	ir.Functions[0].Blocks = append(ir.Functions[0].Blocks, core.Block{
		ID:      3,
		Address: 0x1030,
		Instructions: []core.Instruction{
			{Kind: core.OpConstant, Address: 0x1030, Operands: []core.Operand{{Kind: core.OperandConstant, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}, Literal: []byte{7, 0, 0, 0, 0, 0, 0, 0}}}, Results: []core.Value{{ID: 3, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}}},
			{Kind: core.OpReturn, Address: 0x1034, Operands: []core.Operand{{Kind: core.OperandValue, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}, Value: 3}}},
		},
	})
	ir.Functions[0].Blocks[0].Instructions[1].SetBranchSlots(core.LocalBranchSlot(2), core.LocalBranchSlot(3))
	converted, err := lowir2ssa.Convert(ctx, ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatal(err)
	}
	cleared := false
	converted.Program.Funcs.ForEach(func(_ string, fn *ssa.Function) bool {
		if fn == nil || fn.IsExtern() {
			return true
		}
		for _, bid := range fn.Blocks {
			blk, ok := fn.GetBasicBlockByID(bid)
			if !ok || blk == nil {
				continue
			}
			for _, iid := range blk.Insts {
				inst, ok := fn.GetInstructionById(iid)
				if !ok {
					continue
				}
				if ifInst, ok := inst.(*ssa.If); ok {
					ifInst.False = 0
					cleared = true
				}
			}
		}
		return true
	})
	if !cleared {
		t.Fatal("failed to locate ssa.If to test nil edge")
	}
	rendered, err := csource.RenderSSAWithOptions(ctx, converted.Program, nil, converted.Machine, csource.RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rendered.Text, "__reify_unresolved_branch(") {
		t.Fatalf("missing __reify_unresolved_branch on nil edge:\n%s", rendered.Text)
	}
	if strings.Contains(rendered.Text, "} else {\n        return 0;") {
		t.Fatalf("nil edge fabricated `return 0;`:\n%s", rendered.Text)
	}
	if !rendered.Partial {
		t.Fatal("expected Partial=true for nil-edge branch")
	}
}

// TestLift01SameSuccessorPreservesConditionSideEffects verifies a branch whose
// taken and fallthrough slots target the same local block still executes the
// side-effecting call that produced the branch condition.
func TestLift01SameSuccessorPreservesConditionSideEffects(t *testing.T) {
	ctx := context.Background()
	br := core.Instruction{
		Kind:     core.OpBranch,
		Address:  0x1008,
		Operands: []core.Operand{{Kind: core.OperandValue, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}, Value: 1}},
	}
	br.SetBranchSlots(core.LocalBranchSlot(2), core.LocalBranchSlot(2))
	ir := amd64TestLowIR(core.Function{
		Name:    "same_succ_effect",
		Address: 0x1000,
		Blocks: []core.Block{
			{
				ID:      1,
				Address: 0x1000,
				Instructions: []core.Instruction{
					{
						Kind:     core.OpCall,
						Address:  0x1000,
						Operands: []core.Operand{{Kind: core.OperandSymbol, Name: "cond_side_effect"}},
						Results:  []core.Value{{ID: 1, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}},
						Effects:  core.EffectCall | core.EffectUnknown,
					},
					br,
				},
			},
			{
				ID:      2,
				Address: 0x1010,
				Instructions: []core.Instruction{
					{
						Kind:     core.OpConstant,
						Address:  0x1010,
						Operands: []core.Operand{{Kind: core.OperandConstant, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}, Literal: []byte{42, 0, 0, 0, 0, 0, 0, 0}}},
						Results:  []core.Value{{ID: 2, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}}},
					},
					{
						Kind:     core.OpReturn,
						Address:  0x1014,
						Operands: []core.Operand{{Kind: core.OperandValue, Type: core.ValueType{Kind: core.TypeInteger, Bits: 64}, Value: 2}},
					},
				},
			},
		},
	})
	converted, err := lowir2ssa.Convert(ctx, ir, lowir2ssa.WithMachineModel())
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := csource.RenderSSAWithOptions(ctx, converted.Program, nil, converted.Machine, csource.RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rendered.Text, "cond_side_effect(") {
		t.Fatalf("same-successor branch dropped condition side-effect call:\n%s", rendered.Text)
	}
}
