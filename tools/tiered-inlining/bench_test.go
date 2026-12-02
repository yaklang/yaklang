package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBenchmarkBuildArguments(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("the benchmark is a Bash script")
	}
	script, err := filepath.Abs("bench.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name        string
		flagsStatus string
		exit        int
	}{{"default profile", "0", 41}, {"flag generator failed", "23", 23}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			record := filepath.Join(dir, "build-output")
			fakeGo := `#!/bin/sh
case "$1" in
run) exit "$FLAGS_STATUS" ;;
build)
  while [ "$#" -gt 0 ]; do
    if [ "$1" = "-o" ]; then printf '%s' "$2" > "$BUILD_RECORD"; exit 41; fi
    shift
  done ;;
esac
exit 42
`
			if err := os.WriteFile(filepath.Join(dir, "go"), []byte(fakeGo), 0755); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(bash, script, "results")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"), "BUILD_RECORD="+record, "FLAGS_STATUS="+tc.flagsStatus)
			out, err := cmd.CombinedOutput()
			var status *exec.ExitError
			if !errors.As(err, &status) || status.ExitCode() != tc.exit {
				t.Fatalf("benchmark: %v, output %s", err, out)
			}
			got, err := os.ReadFile(record)
			if tc.flagsStatus != "0" {
				if !os.IsNotExist(err) {
					t.Fatalf("unexpected build after generator failure: %s, %v", got, err)
				}
				return
			}
			// TempDir can be reached through a symlink on macOS.
			results, pathErr := filepath.EvalSymlinks(filepath.Join(dir, "results"))
			if pathErr != nil {
				t.Fatal(pathErr)
			}
			want := filepath.Join(results, "yak_full_default")
			if err != nil || filepath.Clean(strings.TrimSpace(string(got))) != want {
				t.Fatalf("build output = %q, %v; want %q", got, err, want)
			}
		})
	}
}
