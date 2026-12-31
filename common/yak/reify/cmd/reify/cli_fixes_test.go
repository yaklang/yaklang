package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify"
	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/project"
)

func TestCLIHelpDescriptionNotRestrictedToAMD64AndARM64(t *testing.T) {
	code, out, errOut := runCLI("--help")
	if code != 0 || errOut != "" {
		t.Fatalf("help failed: code=%d stderr=%q", code, errOut)
	}
	if strings.Contains(out, "AMD64 and ARM64 have instruction decoders") {
		t.Fatalf("help text still contains outdated architecture restriction:\n%s", out)
	}
	if !strings.Contains(out, "reify loaders") || !strings.Contains(out, "reify parsers") {
		t.Fatalf("help text should direct users to `reify loaders` and `reify parsers`:\n%s", out)
	}
}

func TestWriteLiftTextSummaryOmitsBodyForSourceAndAll(t *testing.T) {
	fakeResult := func(mode reify.Mode) *reify.Result {
		return &reify.Result{
			Mode:         mode,
			Artifact:     &core.Artifact{Target: core.Target{Architecture: core.ArchARM}},
			Region:       core.Region{Address: 0x1000, Size: 0x40},
			Functions:    2,
			Blocks:       3,
			Instructions: 10,
			Values:       20,
			Assembly:     "0x1000: mov r0, #1\n",
			IR:           &core.LowIR{Functions: []core.Function{{Name: "foo", Address: 0x1000}}},
			SSAIR:        "func foo() { return 1 }\n",
			Source:       "int foo(void) {\n    return 42;\n}\n",
			Diagnostics:  []core.Diagnostic{{Code: "test-note", Message: "sample diagnostic"}},
			BoundaryStats: &core.BoundaryStats{
				Symbol: 2,
			},
		}
	}

	for _, mode := range []reify.Mode{reify.ModeSource, reify.ModeAll, reify.ModeSSAIR} {
		var summaryOut bytes.Buffer
		if err := writeLiftText(&summaryOut, fakeResult(mode), nil, true); err != nil {
			t.Fatalf("writeLiftText(%s, summary=true): %v", mode, err)
		}
		got := summaryOut.String()
		if !strings.Contains(got, "Scope: arm") || !strings.Contains(got, "Functions: 2") || !strings.Contains(got, "Diagnostics: 1") || !strings.Contains(got, "Note [test-note]: sample diagnostic") {
			t.Fatalf("summary(%s) missing header/counts/diagnostics:\n%s", mode, got)
		}
		for _, forbidden := range []string{"return 42", "===== 1asm =====", "===== 2lowir =====", "===== 3ssair =====", "===== 4source =====", "mov r0, #1", "func foo()"} {
			if strings.Contains(got, forbidden) {
				t.Fatalf("summary(%s) must omit body marker %q:\n%s", mode, forbidden, got)
			}
		}

		var fullOut bytes.Buffer
		if err := writeLiftText(&fullOut, fakeResult(mode), nil, false); err != nil {
			t.Fatalf("writeLiftText(%s, summary=false): %v", mode, err)
		}
		if mode == reify.ModeSource && !strings.Contains(fullOut.String(), "return 42") {
			t.Fatalf("full ModeSource output missing source body:\n%s", fullOut.String())
		}
		if mode == reify.ModeAll && !strings.Contains(fullOut.String(), "===== 4source =====") {
			t.Fatalf("full ModeAll output missing section markers:\n%s", fullOut.String())
		}
	}
}

func TestCLILiftSourceAndAllRespectSummaryFlag(t *testing.T) {
	bin := buildFormatFixture(t)

	for _, mode := range []string{"source", "all"} {
		code, fullOut, errOut := runCLI("lift", "--mode", mode, "--func", "main", bin)
		if code != 0 || errOut != "" {
			t.Fatalf("lift --mode %s failed: code=%d stderr=%q", mode, code, errOut)
		}
		code, summaryOut, errOut := runCLI("lift", "--mode", mode, "--func", "main", "--summary", bin)
		if code != 0 || errOut != "" {
			t.Fatalf("lift --mode %s --summary failed: code=%d stderr=%q", mode, code, errOut)
		}
		if !strings.Contains(summaryOut, "Scope:") || !strings.Contains(summaryOut, "Functions:") || !strings.Contains(summaryOut, "Diagnostics:") {
			t.Fatalf("lift --mode %s --summary missing summary headers:\n%s", mode, summaryOut)
		}
		if len(summaryOut) >= len(fullOut) {
			t.Fatalf("lift --mode %s --summary (%d B) should be shorter than full output (%d B)", mode, len(summaryOut), len(fullOut))
		}
		if strings.Contains(summaryOut, "===== 4source =====") || strings.Contains(summaryOut, "snprintf(") || strings.Contains(summaryOut, "printf(") {
			t.Fatalf("lift --mode %s --summary leaked lifted body:\n%s", mode, summaryOut)
		}
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	orig := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = w
	defer func() { os.Stdout = orig }()

	done := make(chan string, 1)
	go func() {
		var buf bytes.Buffer
		_, _ = io.Copy(&buf, r)
		done <- buf.String()
	}()
	fn()
	_ = w.Close()
	out := <-done
	_ = r.Close()
	return out
}

func TestProjectCLIGuidanceUsesReifyProjectSubcommand(t *testing.T) {
	path := buildFormatFixture(t)
	storeDir := t.TempDir()

	var importErr error
	importOut := captureStdout(t, func() {
		importErr = runImport([]string{"--store", storeDir, path})
	})
	if importErr != nil {
		t.Fatalf("runImport: %v", importErr)
	}
	if strings.Contains(importOut, "reify-project") {
		t.Fatalf("import output still mentions legacy `reify-project`:\n%s", importOut)
	}
	if !strings.Contains(importOut, "next: reify project functions ") {
		t.Fatalf("import output missing updated `reify project functions` hint:\n%s", importOut)
	}

	store, err := project.OpenStore(storeDir)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	handle, err := store.Import(context.Background(), path)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	defer handle.Close()

	job := &project.JobHandle{
		JobID:     "job-123",
		ProjectID: handle.ID(),
		TargetID:  project.TargetID(handle.ID()),
		UnitID:    "unit-1",
		State:     "running",
		Phase:     "lifting",
	}
	var jobErr error
	jobOut := captureStdout(t, func() {
		jobErr = printJobOrResult(context.Background(), handle, job, 0, false, 0)
	})
	if jobErr != nil {
		t.Fatalf("printJobOrResult: %v", jobErr)
	}
	if strings.Contains(jobOut, "reify-project") {
		t.Fatalf("job poll output still mentions legacy `reify-project`:\n%s", jobOut)
	}
	if !strings.Contains(jobOut, "poll:     reify project job status ") {
		t.Fatalf("job poll output missing updated `reify project job status` hint:\n%s", jobOut)
	}
}
