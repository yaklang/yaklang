package csource

import (
	"embed"
	"encoding/json"
	"strings"
	"testing"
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
		"floatbridge": collectReadableFloatPointerCastEdits,
		"gotowrap":    collectReadableGotoBlockWrapEdits,
		"gotonative":  collectReadableGotoDirectBreakEdits,
		"gotoflag":    collectReadableGotoLoopFlagEdits,
		"pack":        collectReadablePackLinesEdits,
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
