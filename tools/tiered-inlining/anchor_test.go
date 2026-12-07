package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"
)

const (
	sarifImportPath   = "github.com/yaklang/yaklang/common/sarif"
	openapiImportPath = "github.com/yaklang/yaklang/common/openapi"
	yakvmImportPath   = "github.com/yaklang/yaklang/common/yak/antlr4yak/yakvm"
)

// tierBSampleImportPath is a cold package that IS included in tierB. It is used
// to prove at the compiler level that `-l` really suppresses inlining for a
// tierB target.
const tierBSampleImportPath = openapiImportPath

// moduleRoot returns the repository root by walking up from this test file.
func moduleRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	dir := filepath.Dir(file)
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("could not locate go.mod above %s", file)
		}
		dir = parent
	}
}

// runGo executes `go <args...>` in dir and returns combined output.
func runGo(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func countInliningCalls(output string) int {
	return strings.Count(output, "inlining call to")
}

// TestCompilerInliningSuppressionAndHotPathPreservation proves at the compiler
// level that:
//  1. `-l` actually suppresses inlining for a target package; and
//  2. the full tierB flag set keeps inlining enabled on the YakVM hot path.
func TestCompilerInliningSuppressionAndHotPathPreservation(t *testing.T) {
	root := moduleRoot(t)

	defaultOut, err := runGo(t, root, "build", "-gcflags="+tierBSampleImportPath+"=-m", "./common/openapi")
	if err != nil {
		t.Fatalf("default go build -m failed: %v\n%s", err, defaultOut)
	}
	defaultInlining := countInliningCalls(defaultOut)
	if defaultInlining == 0 {
		t.Fatalf("expected `inlining call to` > 0 under default inlining for %s, got 0", tierBSampleImportPath)
	}

	noinlineOut, err := runGo(t, root, "build", "-gcflags="+tierBSampleImportPath+"=-l -m", "./common/openapi")
	if err != nil {
		t.Fatalf("noinline go build -m failed: %v\n%s", err, noinlineOut)
	}
	if got := countInliningCalls(noinlineOut); got != 0 {
		t.Fatalf("expected `inlining call to` == 0 under -l for %s, got %d", tierBSampleImportPath, got)
	}

	tierBFlags, err := GCFlags("tierB")
	if err != nil {
		t.Fatal(err)
	}
	if len(tierBFlags) == 0 {
		t.Fatal("tierB produced no gcflags")
	}
	covered := false
	for _, f := range tierBFlags {
		pattern := strings.TrimSuffix(strings.TrimPrefix(f, "-gcflags="), "=-l")
		if PatternCovers(pattern, tierBSampleImportPath) {
			covered = true
			break
		}
	}
	if !covered {
		t.Fatalf("tierB sample package %s is not covered by any tierB pattern", tierBSampleImportPath)
	}
	args := append([]string{"build"}, tierBFlags...)
	args = append(args, "-gcflags="+yakvmImportPath+"=-m", "./common/yak/antlr4yak/yakvm")
	hotOut, err := runGo(t, root, args...)
	if err != nil {
		t.Fatalf("yakvm build under tierB failed: %v\n%s", err, hotOut)
	}
	if got := countInliningCalls(hotOut); got == 0 {
		t.Fatalf("tierB disabled inlining on hot path %s (`inlining call to` == 0)", yakvmImportPath)
	}
	t.Logf("default openapi inlining calls=%d, -l=%d, yakvm under tierB=%d", defaultInlining, 0, countInliningCalls(hotOut))
}

func TestCheckProfilesLogic(t *testing.T) {
	linked := map[string]struct{}{
		"github.com/yaklang/yaklang/common/a": {},
		"github.com/yaklang/yaklang/common/b": {},
		"github.com/yaklang/yaklang/common/c": {},
	}

	allMatched := []ProfileCheck{
		{Pattern: "pattern-a", Matches: []string{"github.com/yaklang/yaklang/common/b", "github.com/yaklang/yaklang/common/a"}, Linked: IntersectLinked([]string{"github.com/yaklang/yaklang/common/b", "github.com/yaklang/yaklang/common/a"}, linked)},
		{Pattern: "pattern-c", Matches: []string{"github.com/yaklang/yaklang/common/c"}, Linked: IntersectLinked([]string{"github.com/yaklang/yaklang/common/c"}, linked)},
	}
	for _, check := range allMatched {
		if check.Inert() {
			t.Fatalf("expected %q to be live, linked=%v", check.Pattern, check.Linked)
		}
	}
	ok, inert := EvaluateChecks(allMatched)
	if !ok || len(inert) != 0 {
		t.Fatalf("expected all-matched checks to pass, got ok=%v inert=%v", ok, inert)
	}
	// Intersection must be sorted and deduplicated.
	if got := strings.Join(allMatched[0].Linked, ","); got != "github.com/yaklang/yaklang/common/a,github.com/yaklang/yaklang/common/b" {
		t.Fatalf("IntersectLinked must be sorted: %q", got)
	}

	zeroMatched := []ProfileCheck{
		{Pattern: "live", Matches: []string{"github.com/yaklang/yaklang/common/a"}, Linked: IntersectLinked([]string{"github.com/yaklang/yaklang/common/a"}, linked)},
		{Pattern: "dead-pattern", Matches: []string{"github.com/yaklang/yaklang/common/not-linked"}, Linked: IntersectLinked([]string{"github.com/yaklang/yaklang/common/not-linked"}, linked)},
		{Pattern: "unresolvable-pattern"},
	}
	ok, inert = EvaluateChecks(zeroMatched)
	if ok {
		t.Fatal("expected zero-matched checks to fail the gate")
	}
	wantInert := []string{"dead-pattern", "unresolvable-pattern"}
	sort.Strings(wantInert)
	if strings.Join(inert, ",") != strings.Join(wantInert, ",") {
		t.Fatalf("inert patterns = %v, want %v", inert, wantInert)
	}
}

var (
	testAnsiRE      = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
	testDurationRE  = regexp.MustCompile(`\([0-9.]+s\)`)
	testOKLineRE    = regexp.MustCompile(`(?m)^ok\s+\S+.*$`)
	testTimestampRE = regexp.MustCompile(`\d{4}[-/]\d{2}[-/]\d{2} \d{2}:\d{2}:\d{2}`)
)

// normalizeGoTestOutput removes wall-clock noise so two `go test -v` runs can
// be compared byte-for-byte.
func normalizeGoTestOutput(out string) string {
	out = strings.ReplaceAll(out, "\r\n", "\n")
	out = testAnsiRE.ReplaceAllString(out, "")
	out = testDurationRE.ReplaceAllString(out, "(<DUR>)")
	out = testOKLineRE.ReplaceAllString(out, "ok <PKG>")
	out = testTimestampRE.ReplaceAllString(out, "<TS>")
	return out
}

func firstDifferingLine(a, b string) string {
	aLines := strings.Split(a, "\n")
	bLines := strings.Split(b, "\n")
	for i := 0; i < len(aLines) || i < len(bLines); i++ {
		var al, bl string
		if i < len(aLines) {
			al = aLines[i]
		}
		if i < len(bLines) {
			bl = bLines[i]
		}
		if al != bl {
			return fmt.Sprintf("line %d:\n  default:   %q\n  noinline:  %q", i+1, al, bl)
		}
	}
	return "(no differing line)"
}

// TestLogCallerStabilityUnderNoinline runs the permanent common/sarif anchor
// under default inlining and under `-gcflags=<sarif>=-l`, and requires the
// normalized observable output to be byte-identical.
func TestLogCallerStabilityUnderNoinline(t *testing.T) {
	root := moduleRoot(t)
	run := func(extra ...string) string {
		args := []string{"test"}
		args = append(args, extra...)
		args = append(args, "-count=1", "-v", "-run", "^TestLogCallerInliningStability$", "./common/sarif")
		out, err := runGo(t, root, args...)
		if err != nil {
			t.Fatalf("go test %v failed: %v\n%s", args, err, out)
		}
		normalized := normalizeGoTestOutput(out)
		if !strings.Contains(normalized, "CALLER|INFO|log_caller_inlining_test|") ||
			!strings.Contains(normalized, "CALLER|WARN|log_caller_inlining_test|") ||
			!strings.Contains(normalized, "CALLER|ERRO|log_caller_inlining_test|") ||
			!strings.Contains(normalized, "STACK|panic: inlining-stack-boom") {
			t.Fatalf("sarif log anchor did not emit expected observations:\n%s", normalized)
		}
		return normalized
	}

	baseline := run()
	candidate := run("-gcflags=" + sarifImportPath + "=-l")
	if baseline != candidate {
		t.Fatalf("log/stack caller attribution changed under -l\n%s", firstDifferingLine(baseline, candidate))
	}
}

// TestInliningProfileBuildStampAndGcflagsTruncationCaveat documents the
// `go version -m` caveat: only the LAST repeated -gcflags value is recorded in
// build info. Because of that, a binary cannot discover its tiered-inlining
// profile from `go version -m`; it must self-report via an -X build stamp.
func TestInliningProfileBuildStampAndGcflagsTruncationCaveat(t *testing.T) {
	root := moduleRoot(t)

	// 1. The real yak entrypoint must carry the stamp and print it.
	yakCmd, err := os.ReadFile(filepath.Join(root, "common", "yak", "cmd", "yak.go"))
	if err != nil {
		t.Fatal(err)
	}
	source := string(yakCmd)
	for _, want := range []string{
		`inliningProfile = "default"`,
		`"InliningProfile": inliningProfile`,
		"-ldflags",
	} {
		if !strings.Contains(source, want) {
			t.Errorf("common/yak/cmd/yak.go is missing %q; `yak version` cannot self-report its inlining profile", want)
		}
	}

	// 2. The -X mechanism works for a main-package string variable.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/inliningstamp\n\ngo 1.22\n"), 0644); err != nil {
		t.Fatal(err)
	}
	mainSrc := `package main

import "fmt"

var InliningProfile = "default"

func main() { fmt.Println("PROFILE=" + InliningProfile) }
`
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(mainSrc), 0644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "stamp")
	if out, err := runGoIn(t, dir, "build", "-o", bin, "-ldflags", "-X main.InliningProfile=tierB", "."); err != nil {
		t.Fatalf("stamped build failed: %v\n%s", err, out)
	}
	out, err := exec.Command(bin).CombinedOutput()
	if err != nil {
		t.Fatalf("stamped binary failed: %v\n%s", err, out)
	}
	if got := strings.TrimSpace(string(out)); got != "PROFILE=tierB" {
		t.Fatalf("build stamp = %q, want PROFILE=tierB", got)
	}

	// 3. `go version -m` keeps only one -gcflags entry (the last one).
	multi := filepath.Join(dir, "multi")
	if out, err := runGoIn(t, dir, "build",
		"-o", multi,
		"-gcflags=net/http=-l",
		"-gcflags=encoding/json=-l",
		"-gcflags=example.com/inliningstamp=-l",
		"."); err != nil {
		t.Fatalf("multi-gcflags build failed: %v\n%s", err, out)
	}
	versionOut, err := runGoIn(t, dir, "version", "-m", multi)
	if err != nil {
		t.Fatalf("go version -m failed: %v\n%s", err, versionOut)
	}
	gcflagLines := 0
	for _, line := range strings.Split(versionOut, "\n") {
		if strings.Contains(line, "-gcflags=") {
			gcflagLines++
		}
	}
	if gcflagLines != 1 {
		t.Fatalf("go version -m recorded %d -gcflags entries, expected the documented 1-entry truncation caveat:\n%s", gcflagLines, versionOut)
	}
	if !strings.Contains(versionOut, "-gcflags=example.com/inliningstamp=-l") {
		t.Fatalf("go version -m did not keep the LAST -gcflags entry:\n%s", versionOut)
	}
	if strings.Contains(versionOut, "-gcflags=net/http=-l") {
		t.Fatalf("go version -m unexpectedly kept earlier -gcflags entries:\n%s", versionOut)
	}
}

func runGoIn(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}
