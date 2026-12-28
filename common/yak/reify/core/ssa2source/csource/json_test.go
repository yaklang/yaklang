package csource

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
)

var updateSourceFixtures = flag.Bool("update", false, "rewrite JSON fixture source expectations")

// sourceFixture is one LowIR to C rendering case. Expected source is the full
// output, so a fixture states the target C directly instead of asserting
// selected substrings.
type sourceFixture struct {
	Name     string           `json:"name"`
	Note     string           `json:"note"`
	LowIR    []string         `json:"lowir"`
	Artifact *fixtureArtifact `json:"artifact,omitempty"`
	Convert  *fixtureConvert  `json:"convert,omitempty"`
	Render   *fixtureRender   `json:"render,omitempty"`
	Expected fixtureExpected  `json:"expected"`
}

type fixtureArtifact struct {
	Format       string `json:"format,omitempty"`
	OS           string `json:"os,omitempty"`
	Architecture string `json:"architecture,omitempty"`
	Bits         int    `json:"bits,omitempty"`
	ByteOrder    string `json:"byte_order,omitempty"`
	ABI          string `json:"abi,omitempty"`
}

type fixtureConvert struct {
	LivenessPrune bool `json:"liveness_prune,omitempty"`
	SimplifyPhis  bool `json:"simplify_phis,omitempty"`
	NativeSelect  bool `json:"native_select,omitempty"`
}

type fixtureRender struct {
	EntryMain string `json:"entry_main,omitempty"`
}

type fixtureExpected struct {
	Source []string `json:"source"`
}

func (a *fixtureArtifact) artifact() *core.Artifact {
	if a == nil {
		return nil
	}
	return &core.Artifact{
		Format: core.Format(a.Format),
		Target: core.Target{
			OS:           core.OperatingSystem(a.OS),
			Architecture: core.Architecture(a.Architecture),
			Bits:         a.Bits,
			ByteOrder:    core.ByteOrder(a.ByteOrder),
			ABI:          a.ABI,
		},
	}
}

func (c *fixtureConvert) options() []lowir2ssa.Option {
	options := []lowir2ssa.Option{lowir2ssa.WithMachineModel()}
	if c == nil {
		return options
	}
	if c.LivenessPrune {
		options = append(options, lowir2ssa.WithLivenessPrune(true))
	}
	if c.SimplifyPhis {
		options = append(options, lowir2ssa.WithSimplifyPhis(true))
	}
	if c.NativeSelect {
		options = append(options, lowir2ssa.WithNativeSelect(true))
	}
	return options
}

func TestSourceFixtures(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no source fixtures")
	}
	for _, file := range files {
		file := file
		t.Run(strings.TrimSuffix(filepath.Base(file), ".json"), func(t *testing.T) {
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var testCase sourceFixture
			if err := json.Unmarshal(raw, &testCase); err != nil {
				t.Fatalf("%s: %v", file, err)
			}
			if testCase.Name == "" || len(testCase.LowIR) == 0 {
				t.Fatalf("%s: name and lowir are required", file)
			}
			ir, err := lowirtext.Parse(strings.Join(testCase.LowIR, "\n"))
			if err != nil {
				t.Fatalf("%s: parse lowir: %v", file, err)
			}
			converted, err := lowir2ssa.Convert(context.Background(), ir, testCase.Convert.options()...)
			if err != nil {
				t.Fatalf("%s: convert: %v", file, err)
			}
			options := RenderOptions{}
			if testCase.Render != nil {
				options.EntryMain = testCase.Render.EntryMain
			}
			rendered, err := RenderSSAWithOptions(context.Background(), converted.Program, testCase.Artifact.artifact(), converted.Machine, options)
			if err != nil {
				t.Fatalf("%s: render: %v", file, err)
			}
			got := normalizeSource(rendered.Text)
			if *updateSourceFixtures {
				testCase.Expected.Source = strings.Split(got, "\n")
				writeSourceFixture(t, file, testCase)
				return
			}
			want := normalizeSource(strings.Join(testCase.Expected.Source, "\n"))
			if got != want {
				t.Fatalf("%s (%s): rendered C differs:\n%s", file, testCase.Note, unifiedDiff(want, got))
			}
		})
	}
}

func writeSourceFixture(t *testing.T, path string, testCase sourceFixture) {
	t.Helper()
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(testCase); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buffer.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func normalizeSource(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(text, "\n")
	for index := range lines {
		lines[index] = strings.TrimRight(lines[index], " \t")
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}

func unifiedDiff(want, got string) string {
	wantLines := strings.Split(want, "\n")
	gotLines := strings.Split(got, "\n")
	lcs := make([][]int, len(wantLines)+1)
	for index := range lcs {
		lcs[index] = make([]int, len(gotLines)+1)
	}
	for i := len(wantLines) - 1; i >= 0; i-- {
		for j := len(gotLines) - 1; j >= 0; j-- {
			if wantLines[i] == gotLines[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else if lcs[i+1][j] > lcs[i][j+1] {
				lcs[i][j] = lcs[i+1][j]
			} else {
				lcs[i][j] = lcs[i][j+1]
			}
		}
	}
	var output strings.Builder
	fmt.Fprintf(&output, "--- want\n+++ got\n@@ -1,%d +1,%d @@\n", len(wantLines), len(gotLines))
	i, j := 0, 0
	for i < len(wantLines) || j < len(gotLines) {
		switch {
		case i < len(wantLines) && j < len(gotLines) && wantLines[i] == gotLines[j]:
			fmt.Fprintf(&output, " %s\n", wantLines[i])
			i++
			j++
		case j < len(gotLines) && (i == len(wantLines) || lcs[i][j+1] >= lcs[i+1][j]):
			fmt.Fprintf(&output, "+%s\n", gotLines[j])
			j++
		default:
			fmt.Fprintf(&output, "-%s\n", wantLines[i])
			i++
		}
	}
	return strings.TrimRight(output.String(), "\n")
}
