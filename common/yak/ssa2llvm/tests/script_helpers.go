package tests

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// mustpassCompileTimeout bounds one ssa2llvm compile. A cold link takes tens of
// seconds; the point is to turn a hung compile into a subtest failure that
// names the script, not to police slow links.
const mustpassCompileTimeout = 5 * time.Minute

// RepoRoot walks up from the current working directory until it finds go.mod.
func RepoRoot(t *testing.T) string {
	t.Helper()

	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd failed: %v", err)
	}

	for i := 0; i < 15; i++ {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		next := filepath.Dir(dir)
		if next == dir {
			break
		}
		dir = next
	}

	t.Fatalf("failed to locate repo root (go.mod)")
	return ""
}

// ListYakScripts returns absolute paths of *.yak scripts under the given directory.
func ListYakScripts(t *testing.T, scriptDir string) []string {
	t.Helper()

	entries, err := os.ReadDir(scriptDir)
	if err != nil {
		t.Fatalf("failed to read script directory: %v", err)
	}

	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.ToLower(filepath.Ext(name)) != ".yak" {
			continue
		}
		out = append(out, filepath.Join(scriptDir, name))
	}
	sort.Strings(out)
	return out
}

// RunYakScriptFile compiles and runs a yak script with the provided env, returning stdout+stderr.
func RunYakScriptFile(t *testing.T, scriptPath string, env map[string]string) string {
	t.Helper()

	scriptAbs, err := filepath.Abs(scriptPath)
	if err != nil {
		t.Fatalf("filepath.Abs(%q) failed: %v", scriptPath, err)
	}
	code, err := os.ReadFile(scriptAbs)
	if err != nil {
		t.Fatalf("failed to read script %s: %v", scriptAbs, err)
	}

	repoRoot := RepoRoot(t)

	oldWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd failed: %v", err)
	}
	if err := os.Chdir(repoRoot); err != nil {
		t.Fatalf("os.Chdir(%q) failed: %v", repoRoot, err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(oldWD)
	})

	out := runBinaryWithEnv(t, string(code), "", env)
	if strings.TrimSpace(out) == "" {
		return out
	}
	return out
}

func formatEnvMap(env map[string]string) string {
	if len(env) == 0 {
		return ""
	}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(fmt.Sprintf("%s=%q", k, env[k]))
	}
	return b.String()
}

// RunYakScriptFileWithCLI compiles a yak script through the real shipping
// ssa2llvm CLI and runs the produced binary, returning its combined
// (stdout+stderr) output. env is passed to the compiled binary at run time.
// The CLI is exercised end-to-end (compile -> native executable -> run),
// matching how an end user would use ssa2llvm, instead of calling the
// compiler package API directly.
func RunYakScriptFileWithCLI(t *testing.T, scriptPath string, env map[string]string) string {
	t.Helper()

	scriptAbs, err := filepath.Abs(scriptPath)
	if err != nil {
		t.Fatalf("filepath.Abs(%q) failed: %v", scriptPath, err)
	}

	tmpDir := t.TempDir()
	name := strings.TrimSuffix(filepath.Base(scriptAbs), filepath.Ext(scriptAbs))
	bin := filepath.Join(tmpDir, name+".bin")

	// Real CLI compile/run must match ordinary user flows (usable runtime
	// archive + fresh rebuild), exactly like runSSA2LLVMCLI.
	res := runSSA2LLVMCLIInDirScratch(t, "compile", scriptAbs, "-o", bin, "-f", "", "-a")
	if res.ExitCode != 0 {
		t.Fatalf("ssa2llvm compile failed (exit %d):\n%s", res.ExitCode, res.Output)
	}

	// Run the compiled native binary under an empty environment (zero external
	// runtime dependency), passing env explicitly if the caller needs vars.
	run := runProcess(t, bin, env)
	if run.ExitCode != 0 {
		t.Fatalf("compiled binary %s failed (exit %d):\n%s", name, run.ExitCode, run.Output)
	}
	return run.Output
}

// RunYakScriptFileWithCLITimeout is like RunYakScriptFileWithCLI but runs the
// compiled binary with a deadline so a hung script fails the subtest instead
// of blocking the whole mustpass suite. The deadline starts when the binary
// starts. The compile gets its own, much larger budget: a cold link can take
// most of a minute, but a hung compile must still name the script instead of
// waiting for the package timeout.
func RunYakScriptFileWithCLITimeout(t *testing.T, timeout time.Duration, scriptPath string, env map[string]string) string {
	t.Helper()

	scriptAbs, err := filepath.Abs(scriptPath)
	if err != nil {
		t.Fatalf("filepath.Abs(%q) failed: %v", scriptPath, err)
	}

	tmpDir := t.TempDir()
	name := strings.TrimSuffix(filepath.Base(scriptAbs), filepath.Ext(scriptAbs))
	// Only execute the fixed artifact generated inside this private directory;
	// the source script's name never becomes part of the executable path.
	bin := filepath.Join(tmpDir, "script.bin")

	res := runSSA2LLVMCLIInDirScratchTimeout(t, mustpassCompileTimeout, "compile", scriptAbs, "-o", bin, "-f", "", "-a")
	if res.ExitCode != 0 {
		t.Fatalf("ssa2llvm compile failed (exit %d):\n%s", res.ExitCode, res.Output)
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin)
	cmd.Env = append([]string{}, os.Environ()...)
	for k, v := range env {
		cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%s", k, v))
	}
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("compiled binary %s timed out:\n%s", name, output)
	}
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			t.Fatalf("compiled binary %s failed (exit %d):\n%s", name, exitErr.ExitCode(), output)
		}
		t.Fatalf("compiled binary %s failed: %v\n%s", name, err, output)
	}
	return string(output)
}
