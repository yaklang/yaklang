package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
)

// Permanent anchor for tiered-inlining (`-gcflags="<pkg>=-l"`) builds:
// disabling inlining must never change the file:line attribution of `log.*`
// calls or the frames captured by `utils.ErrorStack`. Executed twice by
// TestLogCallerStabilityUnderNoinline (default vs -l) and compared
// byte-for-byte.

var (
	ansiEscapeRE   = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
	callerPrefixRE = regexp.MustCompile(`\[([A-Za-z0-9_.\-]+):(\d+)\]\s+(.*)$`)
)

func logDirectInfo()   { log.Info("inlining-direct-info") }
func logDirectWarn()   { log.Warn("inlining-direct-warn") }
func logDirectErrorf() { log.Errorf("inlining-direct-errorf %d", 42) }

func logHelperInner() {
	log.Info("inlining-helper-info")
	log.Warn("inlining-helper-warn")
	log.Errorf("inlining-helper-errorf %d", 7)
}

func logHelperOuter() { logHelperInner() }

func stackHelperInner() string {
	return utils.ErrorStack(errors.New("inlining-stack-boom")).Error()
}

func stackHelperOuter() string { return stackHelperInner() }

func normalizeStackPaths(stack, pkgDir string) string {
	stack = strings.ReplaceAll(stack, pkgDir, "<PKG_DIR>")
	return strings.ReplaceAll(stack, "\r\n", "\n")
}

type callerObservation struct {
	Level string
	File  string
	Line  string
	Msg   string
}

func parseCallerObservations(t *testing.T, raw string) []callerObservation {
	t.Helper()
	var observations []callerObservation
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(ansiEscapeRE.ReplaceAllString(line, ""))
		if line == "" {
			continue
		}
		match := callerPrefixRE.FindStringSubmatch(line)
		if match == nil {
			t.Fatalf("log line has no [file:line] caller prefix: %q", line)
		}
		level := line
		if idx := strings.Index(line, "]"); idx > 0 {
			level = strings.TrimPrefix(line[:idx+1], "[")
			level = strings.TrimSuffix(level, "]")
		}
		observations = append(observations, callerObservation{
			Level: level,
			File:  match[1],
			Line:  match[2],
			Msg:   match[3],
		})
	}
	return observations
}

// TestLogCallerInliningStability is executed by TestLogCallerStabilityUnderNoinline
// as both the default and `-gcflags=<pkg>=-l` builds, printing deterministic
// observations so the two runs can be compared byte-for-byte.
func TestLogCallerInliningStability(t *testing.T) {
	previousLevel := log.GetLevel()
	buf := &bytes.Buffer{}
	log.DefaultLogger.SetOutput(buf)
	t.Cleanup(func() {
		log.DefaultLogger.SetOutput(io.Discard)
		log.SetLevel(previousLevel)
	})
	log.SetLevel(log.InfoLevel)

	logDirectInfo()
	logDirectWarn()
	logDirectErrorf()
	logHelperOuter()

	observations := parseCallerObservations(t, buf.String())
	wantMessages := []string{
		"inlining-direct-info",
		"inlining-direct-warn",
		"inlining-direct-errorf 42",
		"inlining-helper-info",
		"inlining-helper-warn",
		"inlining-helper-errorf 7",
	}
	if len(observations) != len(wantMessages) {
		t.Fatalf("captured %d log lines, want %d: %q", len(observations), len(wantMessages), buf.String())
	}
	for i, want := range wantMessages {
		observed := observations[i]
		if observed.Msg != want {
			t.Errorf("log line %d message = %q, want %q", i, observed.Msg, want)
		}
		if observed.File != "log_caller_test" {
			t.Errorf("log line %d caller file = %q, want log_caller_test", i, observed.File)
		}
		if observed.Line == "" || observed.Line == "0" {
			t.Errorf("log line %d caller line = %q, want a non-zero line", i, observed.Line)
		}
	}

	helperLines := map[string]struct{}{}
	for _, observed := range observations[3:] {
		helperLines[observed.Line] = struct{}{}
	}
	if len(helperLines) != 3 {
		t.Errorf("helper-wrapped log calls collapsed to %d caller line(s), want 3 distinct call sites", len(helperLines))
	}
	directLines := map[string]struct{}{}
	for _, observed := range observations[:3] {
		directLines[observed.Line] = struct{}{}
	}
	if len(directLines) != 3 {
		t.Errorf("direct log calls collapsed to %d caller line(s), want 3 distinct call sites", len(directLines))
	}

	_, testFile, _, _ := runtime.Caller(0)
	pkgDir := testFile
	if idx := strings.LastIndex(pkgDir, "/"); idx >= 0 {
		pkgDir = pkgDir[:idx]
	}
	stack := normalizeStackPaths(stackHelperOuter(), pkgDir)
	for _, want := range []string{
		"panic: inlining-stack-boom",
		"stack trace:",
		"stackHelperOuter",
		"<PKG_DIR>/log_caller_test.go:",
	} {
		if !strings.Contains(stack, want) {
			t.Errorf("ErrorStack output is missing %q:\n%s", want, stack)
		}
	}

	for _, observed := range observations {
		fmt.Printf("CALLER|%s|%s|%s|%s\n", observed.Level, observed.File, observed.Line, observed.Msg)
	}
	for _, line := range strings.Split(stack, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fmt.Printf("STACK|%s\n", line)
	}
}
