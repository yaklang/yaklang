package csource

import (
	"context"
	"embed"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
)

//go:embed testdata/readable/readable_regressions.json
var readableRegressionFS embed.FS

type readableRegressionCase struct {
	Name      string   `json:"name"`
	Collector string   `json:"collector"`
	Rounds    int      `json:"rounds"`
	Input     string   `json:"input"`
	Want      []string `json:"want"`
	Forbidden []string `json:"forbidden"`
}

func readableRegressionCollectors() map[string]func(*ssaEmitter, string) []textEdit {
	return map[string]func(*ssaEmitter, string) []textEdit{
		"abi":         collectReadableABIHelperEdits,
		"scalar":      collectReadableScalarCastElideEdits,
		"pointer":     collectReadablePointerCastElideEdits,
		"void":        collectReadableVoidCastElideEdits,
		"deadvalue":   collectReadableDeadValueEdits,
		"bittest":     collectReadableBitTestEdits,
		"branch":      collectReadableBranchCleanupEdits,
		"deadcode":    collectReadableDeadCodeEdits,
		"native":      collectReadableNativeMacroEdits,
		"linewrap":    collectReadableFinalLineWrapEdits,
		"paren":       collectReadableParenCleanupEdits,
		"abiparen":    readableRegressionABIAndParenEdits,
		"floatbridge": collectReadableFloatPointerCastEdits,
		"gotowrap":    collectReadableGotoBlockWrapEdits,
		"gotonative":  collectReadableGotoDirectBreakEdits,
		"gotoflag":    collectReadableGotoLoopFlagEdits,
	}
}

func TestReadableRegressionJSONFixtures(t *testing.T) {
	raw, err := readableRegressionFS.ReadFile("testdata/readable/readable_regressions.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []readableRegressionCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	collectors := readableRegressionCollectors()
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			collector, ok := collectors[tc.Collector]
			if !ok {
				t.Fatalf("unknown collector %q", tc.Collector)
			}
			e := &ssaEmitter{
				p:         &platform{pointerSize: 8, bits: 64},
				readableC: true,
			}
			rounds := tc.Rounds
			if rounds <= 0 {
				rounds = 1
			}
			text := tc.Input
			for round := 0; round < rounds; round++ {
				next, _ := applySimplifyEdits(text, nil, collector(e, text))
				if next == text {
					break
				}
				text = next
			}
			for _, want := range tc.Want {
				if !strings.Contains(text, want) {
					t.Errorf("missing %q in:\n%s", want, text)
				}
			}
			for _, forbidden := range tc.Forbidden {
				if strings.Contains(text, forbidden) {
					t.Errorf("forbidden %q survived in:\n%s", forbidden, text)
				}
			}
		})
	}
}

func readableRegressionABIAndParenEdits(e *ssaEmitter, text string) []textEdit {
	cur := text
	for round := 0; round < 8; round++ {
		next, _ := applySimplifyEdits(cur, nil, collectReadableABIHelperEdits(e, cur))
		if next == cur {
			break
		}
		cur = next
	}
	for round := 0; round < 2; round++ {
		next, _ := applySimplifyEdits(cur, nil, collectReadableParenCleanupEdits(e, cur))
		if next == cur {
			break
		}
		cur = next
	}
	if cur == text {
		return nil
	}
	return []textEdit{{start: 0, end: len(text), text: cur}}
}

func TestReadableArm64ErrorTailPreservesStores(t *testing.T) {
	raw, err := os.ReadFile("testdata/readable-arm64-error-tail-preserves-stores.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture sourceFixture
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	ir, err := lowirtext.Parse(strings.Join(fixture.LowIR, "\n"))
	if err != nil {
		t.Fatalf("parse lowir: %v", err)
	}
	converted, err := lowir2ssa.Convert(context.Background(), ir, fixture.Convert.options()...)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	rendered, err := RenderSSAWithOptions(context.Background(), converted.Program, fixture.Artifact.artifact(), converted.Machine, RenderOptions{ReadableC: true})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	source := rendered.Text
	if strings.Contains(source, "reify_missing_arg_") {
		t.Errorf("recovered C has missing call arg marker:\n%s", source)
	}
	if regexp.MustCompile(`__reify_ptr\s*\(\s*__reify_ptr`).MatchString(source) {
		t.Errorf("recovered C has nested __reify_ptr:\n%s", source)
	}
	if strings.Contains(source, "(((p0)))") {
		t.Errorf("recovered C has stacked parentheses:\n%s", source)
	}
	if strings.Contains(source, "\\\n") {
		t.Errorf("recovered C has line-wrap backslash:\n%s", source)
	}
	v128StoreRE := regexp.MustCompile(`(?:frame_data\.v128\[[0-9]+\]|__reify_v128_t\s*\*\)[^;=\n]*)\s*=`)
	if got := len(v128StoreRE.FindAllString(source, -1)); got != 2 {
		t.Errorf("v128 frame stores = %d, want 2:\n%s", got, source)
	}
	if !regexp.MustCompile(`\(\*\(\(uint32_t \*\)0x20170ULL\)\)\s*=|\*\(uint32_t \*\)0x20170ULL\s*=`).MatchString(source) {
		t.Errorf("global increment store missing:\n%s", source)
	}
	if !regexp.MustCompile(`\(\*\(uint8_t \*\)p3\)\s*=|\*\(uint8_t \*\)p3\s*=`).MatchString(source) {
		t.Errorf("conditional byte store missing:\n%s", source)
	}
	callStart := strings.Index(source, "__vfprintf_chk(")
	if callStart < 0 {
		t.Fatalf("missing __vfprintf_chk call:\n%s", source)
	}
	callRest := source[callStart+len("__vfprintf_chk("):]
	depth, args, argStart := 1, 0, 0
	args = 1
	for i := 0; i < len(callRest) && depth > 0; i++ {
		switch callRest[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				argStart = i
			}
		case ',':
			if depth == 1 {
				args++
			}
		}
	}
	if depth != 0 || argStart == 0 || strings.TrimSpace(callRest[:argStart]) == "" {
		t.Fatalf("malformed __vfprintf_chk call:\n%s", source)
	}
	if args != 4 {
		t.Errorf("__vfprintf_chk arg count = %d, want 4:\n%s", args, source)
	}
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang is not installed")
	}
	path := filepath.Join(t.TempDir(), "recovered.c")
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	check := exec.Command(clang, "-std=c11", "-D_GNU_SOURCE", "-fsyntax-only",
		"-Wno-deprecated-non-prototype",
		"-Werror=implicit-function-declaration", "-Werror=implicit-int",
		"-Werror=int-conversion", "-Werror=incompatible-pointer-types", path)
	if output, err := check.CombinedOutput(); err != nil {
		t.Fatalf("strict clang rejects recovered C: %v\n%s\n%s", err, output, source)
	}
}
