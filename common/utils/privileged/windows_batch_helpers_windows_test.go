//go:build windows

package privileged

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// runUACBatch writes the generated wrapper to a batch file and runs it the way
// the UAC helper does, returning the recorded exit code and captured stdout.
func runUACBatch(t *testing.T, cmd string) (string, string) {
	t.Helper()

	dir := t.TempDir()
	batFile := filepath.Join(dir, "uac.bat")
	stdoutFile := filepath.Join(dir, "stdout.txt")
	stderrFile := filepath.Join(dir, "stderr.txt")
	exitCodeFile := filepath.Join(dir, "exitcode.txt")

	lines := buildWindowsUACBatchLines(
		cmd,
		strconv.Quote(stdoutFile),
		strconv.Quote(stderrFile),
		exitCodeFile,
		true,
		false,
	)
	if err := os.WriteFile(batFile, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatalf("write batch file: %v", err)
	}

	if out, err := exec.Command("cmd.exe", "/c", batFile).CombinedOutput(); err != nil {
		t.Fatalf("run batch file: %v\n%s", err, out)
	}

	exitCodeRaw, err := os.ReadFile(exitCodeFile)
	if err != nil {
		t.Fatalf("read exit code file: %v", err)
	}
	stdoutRaw, err := os.ReadFile(stdoutFile)
	if err != nil {
		t.Fatalf("read stdout file: %v", err)
	}
	return strings.TrimSpace(string(exitCodeRaw)), string(stdoutRaw)
}

// An inlined "exit /b" returns from :sub before any command that follows the
// payload, so the exit code has to be written after the call returns.
func TestWindowsUACBatchPropagatesInlinedExitB(t *testing.T) {
	code, stdout := runUACBatch(t, "echo hello\r\nexit /b 7")
	if code != "7" {
		t.Fatalf("exit code = %q, want 7 (stdout: %q)", code, stdout)
	}
	if !strings.Contains(stdout, "hello") {
		t.Fatalf("expected redirected stdout to contain hello, got %q", stdout)
	}
}

func TestWindowsUACBatchPropagatesCommandExitCode(t *testing.T) {
	code, _ := runUACBatch(t, "cmd /c exit 3")
	if code != "3" {
		t.Fatalf("exit code = %q, want 3", code)
	}
}
