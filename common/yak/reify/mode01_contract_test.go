package reify_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yaklang/yaklang/common/yak/reify"
	lowirpass "github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa/pass"
)

const mode01SamplesASM = `
.text
.intel_syntax noprefix

/* 1. Stack arg + local slot at same offset relative to different bases (rbp/rsp) */
.globl m_stack_bases
.type m_stack_bases, @function
m_stack_bases:
    push rbp
    mov rbp, rsp
    sub rsp, 32
    mov DWORD PTR [rbp - 8], edi
    mov DWORD PTR [rsp + 8], esi
    mov eax, DWORD PTR [rbp - 8]
    add eax, DWORD PTR [rsp + 8]
    leave
    ret
.size m_stack_bases, .-m_stack_bases

/* 2. Conditional partial overwrite of A+4 */
.globl m_cond_overwrite
.type m_cond_overwrite, @function
m_cond_overwrite:
    movabs rax, 0x1122334455667788
    mov QWORD PTR [rdi], rax
    test esi, esi
    je .L_cond_done
    mov DWORD PTR [rdi + 4], 0xdeadbeef
.L_cond_done:
    mov rax, QWORD PTR [rdi]
    ret
.size m_cond_overwrite, .-m_cond_overwrite

/* 3. CMP followed by INC (INC preserves CF while updating ZF) */
.globl m_cmp_inc
.type m_cmp_inc, @function
m_cmp_inc:
    cmp edi, 1
    inc sil
    setb al
    sete cl
    movzx eax, al
    shl eax, 1
    movzx ecx, cl
    or eax, ecx
    ret
.size m_cmp_inc, .-m_cmp_inc

/* 4. Shared Jcc (f_jcc) */
.globl m_shared_jcc
.type m_shared_jcc, @function
m_shared_jcc:
    test edi, edi
    je .L_sj_other
    test esi, esi
    je .L_sj_one
    jmp .L_sj_zero
.L_sj_other:
    test esi, esi
    je .L_sj_zero
.L_sj_one:
    mov eax, 1
    ret
.L_sj_zero:
    xor eax, eax
    ret
.size m_shared_jcc, .-m_shared_jcc

/* 5. Entry self-loop back-edge */
.globl m_entry_loop
.type m_entry_loop, @function
m_entry_loop:
    sub edi, 1
    jne m_entry_loop
    mov eax, 42
    ret
.size m_entry_loop, .-m_entry_loop

/* 6. Partial/external exit branch (jump +0x1000 beyond .text region) */
.globl m_ext_branch
.type m_ext_branch, @function
m_ext_branch:
    .byte 0x85, 0xff                   /* test edi, edi */
    .byte 0x0f, 0x85, 0x00, 0x10, 0x00, 0x00 /* jne +0x1000 (out of region) */
    .byte 0xb8, 0x07, 0x00, 0x00, 0x00 /* mov eax, 7 */
    .byte 0xc3                         /* ret */
.size m_ext_branch, .-m_ext_branch
`

// TestModeContract verifies MODE-01's explicit ExecutionPlan contracts across
// Lift Source, Lift All (+/- SkipText), Lift SSAIR, native-style
// DiscardIR+SkipText, SkipSourceMap, LiftStream (single/multi-batch, Workers 1/4,
// Fast true/false), conflict diagnostics, and compiled C execution on all 6 samples.
func TestModeContract(t *testing.T) {
	ctx := context.Background()
	cc, err := findHostCC()
	if err != nil {
		t.Skipf("host compiler unavailable: %v", err)
	}
	tmpDir := t.TempDir()
	asmPath := filepath.Join(tmpDir, "mode01_samples.S")
	objPath := filepath.Join(tmpDir, "mode01_samples.o")
	if err := os.WriteFile(asmPath, []byte(mode01SamplesASM), 0o644); err != nil {
		t.Fatalf("write asm: %v", err)
	}
	cmd := exec.Command(cc, "--target=x86_64-unknown-linux-gnu", "-c", asmPath, "-o", objPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("assemble ELF64: %v\n%s", err, string(out))
	}

	// 1. Static plan invariants: SkipText & DiscardIR NEVER alter TransformPlan;
	// Machine C preserves stack frame by default; Lift ignores Fast/Workers;
	// explicit remove-stackframe under Machine C emits mode-plan-conflict diag.
	pSource := reify.PlanLift(reify.WithMode(reify.ModeSource))
	pSourceNative := reify.PlanLift(reify.WithMode(reify.ModeSource), reify.WithSkipText(), reify.WithDiscardIR())
	pAll := reify.PlanLift(reify.WithMode(reify.ModeAll))
	pAllSkipText := reify.PlanLift(reify.WithMode(reify.ModeAll), reify.WithSkipText())
	pAllFastWorkers := reify.PlanLift(reify.WithMode(reify.ModeAll), reify.WithFast(), reify.WithWorkers(4))
	pSSAIR := reify.PlanLift(reify.WithMode(reify.ModeSSAIR))
	pSSAIRSkipText := reify.PlanLift(reify.WithMode(reify.ModeSSAIR), reify.WithSkipText())
	pConflict := reify.PlanLift(reify.WithMode(reify.ModeSource), reify.WithLowIRPasses(lowirpass.DefaultNames()...))

	if !pSource.Transform.MachineModel || !pSource.Transform.PreserveFrame {
		t.Fatalf("ModeSource must enable MachineModel and PreserveFrame: %+v", pSource.Transform)
	}
	if slices.Contains(pSource.Transform.LowIRPasses, lowirpass.PassRemoveStackFrame) {
		t.Fatalf("ModeSource default passes must not contain remove-stackframe: %v", pSource.Transform.LowIRPasses)
	}
	if !pSource.EqualTransform(pSourceNative) {
		t.Fatalf("SkipText/DiscardIR changed ModeSource TransformPlan:\nbase=%+v\nnative=%+v", pSource.Transform, pSourceNative.Transform)
	}
	if !pAll.EqualTransform(pAllSkipText) {
		t.Fatalf("SkipText changed ModeAll TransformPlan:\nbase=%+v\nskip=%+v", pAll.Transform, pAllSkipText.Transform)
	}
	if !pAll.EqualTransform(pSource) {
		t.Fatalf("ModeAll and ModeSource must share identical Machine C TransformPlan:\nall=%+v\nsource=%+v", pAll.Transform, pSource.Transform)
	}
	if !pAll.EqualTransform(pAllFastWorkers) || pAllFastWorkers.Transform.FastEffective || pAllFastWorkers.Transform.WorkersEffective {
		t.Fatalf("non-streaming Lift must record FastEffective=false, WorkersEffective=false: %+v", pAllFastWorkers.Transform)
	}
	if !pSSAIR.EqualTransform(pSSAIRSkipText) || pSSAIR.Transform.MachineModel {
		t.Fatalf("ModeSSAIR contract broken: base=%+v skip=%+v", pSSAIR.Transform, pSSAIRSkipText.Transform)
	}
	if len(pConflict.Diagnostics) == 0 || pConflict.Diagnostics[0].Code != "mode-plan-conflict" {
		t.Fatalf("expected mode-plan-conflict diagnostic for explicit remove-stackframe under Machine C, got %+v", pConflict.Diagnostics)
	}
	if !slices.Contains(pConflict.Transform.LowIRPasses, lowirpass.PassRemoveStackFrame) {
		t.Fatalf("conflict must preserve caller's explicit LowIR pass list: %v", pConflict.Transform.LowIRPasses)
	}

	// 2. Behavioral verification across all 6 samples under ModeSource,
	// ModeSource+SkipText+DiscardIR (native.go path), ModeSource+SkipSourceMap,
	// ModeAll, ModeAll+SkipText, and ModeSSAIR.
	type sampleSpec struct {
		name      string
		mainC     string
		wantOut   string
		allowTrap bool
	}
	samples := []sampleSpec{
		{
			name: "m_stack_bases",
			mainC: `int main(void) {
    __reify_test_install_handlers();
    printf("%lld\n", (long long)(int32_t)reify_m_stack_bases(19, 23));
    return 0;
}`,
			wantOut: "42",
		},
		{
			name: "m_cond_overwrite",
			mainC: `int main(void) {
    __reify_test_install_handlers();
    uint64_t buf0 = 0, buf1 = 0;
    uint64_t r0 = (uint64_t)reify_m_cond_overwrite((void *)&buf0, 0);
    uint64_t r1 = (uint64_t)reify_m_cond_overwrite((void *)&buf1, 1);
    printf("%llx %llx\n", (unsigned long long)r0, (unsigned long long)r1);
    return 0;
}`,
			wantOut: "1122334455667788 deadbeef55667788",
		},
		{
			name: "m_cmp_inc",
			mainC: `int main(void) {
    __reify_test_install_handlers();
    uint64_t r = (uint64_t)reify_m_cmp_inc(0, 0xff);
    printf("%d%d\n", (int)((r>>1)&1), (int)(r&1));
    return 0;
}`,
			wantOut: "11",
		},
		{
			name: "m_shared_jcc",
			mainC: `int main(void) {
    __reify_test_install_handlers();
    printf("%lld %lld %lld %lld\n",
        (long long)reify_m_shared_jcc(1, 0),
        (long long)reify_m_shared_jcc(0, 0),
        (long long)reify_m_shared_jcc(0, 1),
        (long long)reify_m_shared_jcc(1, 1));
    return 0;
}`,
			wantOut: "1 0 1 0",
		},
		{
			name: "m_entry_loop",
			mainC: `int main(void) {
    __reify_test_install_handlers();
    printf("%lld\n", (long long)(int32_t)reify_m_entry_loop(5));
    return 0;
}`,
			wantOut: "42",
		},
		{
			name: "m_ext_branch",
			mainC: `int main(void) {
    __reify_test_install_handlers();
    printf("%lld\n", (long long)(int32_t)reify_m_ext_branch(0));
    return 0;
}`,
			wantOut:   "7",
			allowTrap: true,
		},
	}

	variants := []struct {
		tag  string
		opts []reify.Option
	}{
		{"source", []reify.Option{reify.WithMode(reify.ModeSource)}},
		{"source_native", []reify.Option{reify.WithMode(reify.ModeSource), reify.WithSkipText(), reify.WithDiscardIR()}},
		{"source_nosrcmap", []reify.Option{reify.WithMode(reify.ModeSource), reify.WithSkipSourceMap()}},
		{"all", []reify.Option{reify.WithMode(reify.ModeAll)}},
		{"all_skiptext", []reify.Option{reify.WithMode(reify.ModeAll), reify.WithSkipText()}},
	}

	for _, sp := range samples {
		t.Run("Sample_"+sp.name, func(t *testing.T) {
			var baselineSource string
			for _, v := range variants {
				opts := append([]reify.Option{reify.WithFunction(sp.name)}, v.opts...)
				res, err := reify.Lift(ctx, objPath, opts...)
				if err != nil {
					t.Fatalf("%s/%s Lift failed: %v", sp.name, v.tag, err)
				}
				if res.Plan == nil {
					res.Close()
					t.Fatalf("%s/%s missing ExecutionPlan", sp.name, v.tag)
				}
				if v.tag == "source_native" && res.IR != nil {
					res.Close()
					t.Fatalf("%s/%s DiscardIR must clear Result.IR", sp.name, v.tag)
				}
				if v.tag == "all_skiptext" && res.SSAIR != "" {
					res.Close()
					t.Fatalf("%s/%s SkipText must suppress SSAIR text", sp.name, v.tag)
				}
				if v.tag == "all" && res.SSAIR == "" {
					res.Close()
					t.Fatalf("%s/%s ModeAll without SkipText must emit SSAIR text", sp.name, v.tag)
				}
				if sp.allowTrap {
					// External exit branch must NOT silently emit a fabricated return;
					// it must emit an explicit external/unresolved branch exit or diagnostic.
					hasGuard := strings.Contains(res.Source, "__reify_external_branch") ||
						strings.Contains(res.Source, "__reify_unresolved_branch") ||
						strings.Contains(res.Source, "external_exit_target")
					if !hasGuard {
						src := res.Source
						res.Close()
						t.Fatalf("%s/%s external branch had no explicit target/exit guard:\n%s", sp.name, v.tag, src)
					}
				}
				if baselineSource == "" {
					baselineSource = res.Source
				} else if v.tag == "source_native" || v.tag == "all" || v.tag == "all_skiptext" {
					if res.Source != baselineSource {
						src := res.Source
						res.Close()
						t.Fatalf("%s/%s C source diverged from baseline ModeSource!\n--- base ---\n%s\n--- %s ---\n%s", sp.name, v.tag, baselineSource, v.tag, src)
					}
				}
				// Compile and run Machine C at -O0 and -O2 on baseline & all_skiptext.
				if v.tag == "source" || v.tag == "all_skiptext" {
					ex0 := compileAndRunGeneratedC(ctx, tmpDir, sp.name+"_"+v.tag, res.Source, sp.mainC, "-O0", 2*time.Second)
					ex2 := compileAndRunGeneratedC(ctx, tmpDir, sp.name+"_"+v.tag, res.Source, sp.mainC, "-O2", 2*time.Second)
					if ex0.Outcome != OutcomeMatch || ex2.Outcome != OutcomeMatch {
						src := res.Source
						res.Close()
						t.Fatalf("%s/%s exec failed: O0=%s(%s) O2=%s(%s)\n%s", sp.name, v.tag, ex0.Outcome, ex0.Stderr, ex2.Outcome, ex2.Stderr, src)
					}
					got0 := strings.TrimSpace(ex0.Stdout)
					got2 := strings.TrimSpace(ex2.Stdout)
					if got0 != sp.wantOut || got2 != sp.wantOut {
						res.Close()
						t.Fatalf("%s/%s output mismatch: O0=%q O2=%q want=%q", sp.name, v.tag, got0, got2, sp.wantOut)
					}
				}
				res.Close()
			}

			// Verify ModeSSAIR with and without SkipText produce identical Program names.
			s1, err := reify.Lift(ctx, objPath, reify.WithMode(reify.ModeSSAIR), reify.WithFunction(sp.name))
			if err != nil {
				t.Fatalf("%s ssair failed: %v", sp.name, err)
			}
			defer s1.Close()
			s2, err := reify.Lift(ctx, objPath, reify.WithMode(reify.ModeSSAIR), reify.WithFunction(sp.name), reify.WithSkipText())
			if err != nil {
				t.Fatalf("%s ssair+skiptext failed: %v", sp.name, err)
			}
			defer s2.Close()
			if s1.SSAIR == "" || s2.SSAIR != "" {
				t.Fatalf("%s ModeSSAIR SkipText mismatch: len1=%d len2=%d", sp.name, len(s1.SSAIR), len(s2.SSAIR))
			}
			if !s1.Plan.EqualTransform(*s2.Plan) {
				t.Fatalf("%s ModeSSAIR SkipText changed TransformPlan", sp.name)
			}
		})
	}

	// 3. LiftStream contracts: single-batch, multi-batch (BatchSize=2),
	// Workers 1 vs 4 (identical output), and Fast true vs false plan policy.
	t.Run("StreamModesAndWorkers", func(t *testing.T) {
		runStream := func(mode reify.Mode, batchSize, workers int, fast bool) (string, *reify.StreamResult) {
			var buf bytes.Buffer
			opts := []reify.Option{
				reify.WithMode(mode),
				reify.WithBatchSize(batchSize),
				reify.WithWorkers(workers),
			}
			if fast {
				opts = append(opts, reify.WithFast())
			}
			sr, err := reify.LiftStream(ctx, objPath, &buf, opts...)
			if err != nil {
				t.Fatalf("LiftStream(mode=%s batch=%d workers=%d fast=%v) failed: %v", mode, batchSize, workers, fast, err)
			}
			if sr.Plan == nil {
				t.Fatalf("LiftStream returned nil ExecutionPlan")
			}
			return buf.String(), sr
		}

		// Single-batch vs multi-batch, Workers 1 vs 4 must be deterministic.
		outS1, srS1 := runStream(reify.ModeSource, 64, 1, false)
		outM1, srM1 := runStream(reify.ModeSource, 2, 1, false)
		outM4, srM4 := runStream(reify.ModeSource, 2, 4, false)
		outMF, srMF := runStream(reify.ModeSource, 2, 2, true)

		if srS1.Plan.Transform.SummaryPolicy != "none" || srS1.Plan.Output.Renderer != "stream-pseudocode" {
			t.Fatalf("unexpected single-batch stream plan: %+v", srS1.Plan)
		}
		if srM1.Plan.Transform.SummaryPolicy != "two-pass" || !srM1.Plan.Transform.FastEffective {
			t.Fatalf("unexpected multi-batch non-fast stream plan: %+v", srM1.Plan)
		}
		if srMF.Plan.Transform.SummaryPolicy != "fast-single" || !srMF.Plan.Transform.FastEffective {
			t.Fatalf("unexpected multi-batch fast stream plan: %+v", srMF.Plan)
		}
		if outM1 != outM4 {
			t.Fatalf("LiftStream Workers 1 vs 4 produced non-deterministic output")
		}
		if srM1.Functions != srM4.Functions || srM1.Functions == 0 {
			t.Fatalf("LiftStream function count mismatch: single=%d w1=%d w4=%d", srS1.Functions, srM1.Functions, srM4.Functions)
		}
		for _, fnName := range []string{"m_stack_bases", "m_cond_overwrite", "m_cmp_inc", "m_shared_jcc", "m_entry_loop"} {
			if !strings.Contains(outS1, fnName) || !strings.Contains(outM1, fnName) || !strings.Contains(outMF, fnName) {
				t.Fatalf("LiftStream output missing function %s", fnName)
			}
		}

		// Stream SSAIR mode determinism (Workers 1 vs 4).
		ssaW1, srSS1 := runStream(reify.ModeSSAIR, 2, 1, false)
		ssaW4, _ := runStream(reify.ModeSSAIR, 2, 4, false)
		if srSS1.Plan.Output.Renderer != "stream-ssair" {
			t.Fatalf("unexpected stream SSAIR renderer: %+v", srSS1.Plan)
		}
		if ssaW1 != ssaW4 {
			t.Fatalf("LiftStream ModeSSAIR Workers 1 vs 4 non-deterministic")
		}
	})
}
