package structrecover

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/yaklang/yaklang/common/yak/reify/core/lowir2ssa"
	"github.com/yaklang/yaklang/common/yak/reify/core/lowirtext"
)

// fixture is one JSON case: the LowIR input, the converted forms for context,
// and the aggregate layout the evidence must produce.
type fixture struct {
	Name   string   `json:"name"`
	LowIR  []string `json:"lowir"`
	SSAIR  []string `json:"ssair"`
	Source []string `json:"source"`
	Expect struct {
		Structs []struct {
			Fields []struct {
				Offset int64  `json:"offset"`
				Size   int64  `json:"size"`
				Kind   string `json:"kind"`
				Stride int64  `json:"stride"`
				Count  int64  `json:"count"`
			} `json:"fields"`
			Members int  `json:"members"`
			Union   bool `json:"union"`
		} `json:"structs"`
	} `json:"expected"`
}

var fixtureKinds = map[string]Kind{
	"int": KindInt, "uint": KindUInt, "pointer": KindPointer,
	"array": KindArray, "float": KindFloat, "unknown": KindUnknown,
}

func TestRecoverFixtures(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no fixtures")
	}
	for _, file := range files {
		file := file
		t.Run(filepath.Base(file), func(t *testing.T) {
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var testCase fixture
			if err := json.Unmarshal(raw, &testCase); err != nil {
				t.Fatal(err)
			}
			if len(testCase.LowIR) == 0 || len(testCase.SSAIR) == 0 || len(testCase.Source) == 0 {
				t.Fatalf("%s: lowir, ssair and source are required", testCase.Name)
			}
			structs := recoverFixture(t, testCase.LowIR)
			assertLayouts(t, testCase, structs)
		})
	}
}

func recoverFixture(t *testing.T, lowIR []string) []*Struct {
	t.Helper()
	ir, err := lowirtext.Parse(joinLines(lowIR))
	if err != nil {
		t.Fatalf("parse lowir: %v", err)
	}
	converted, err := lowir2ssa.Convert(context.Background(), ir)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	structs, err := Recover(converted.Program)
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	return structs
}

func joinLines(lines []string) string {
	result := ""
	for index, line := range lines {
		if index > 0 {
			result += "\n"
		}
		result += line
	}
	return result
}

func assertLayouts(t *testing.T, testCase fixture, structs []*Struct) {
	t.Helper()
	if len(structs) != len(testCase.Expect.Structs) {
		t.Fatalf("%s: got %d structures, want %d: %s", testCase.Name, len(structs), len(testCase.Expect.Structs), describe(structs))
	}
	used := make([]bool, len(structs))
	for _, want := range testCase.Expect.Structs {
		index := -1
		for candidate, got := range structs {
			if used[candidate] || !sameShape(got, want) {
				continue
			}
			index = candidate
			break
		}
		if index < 0 {
			t.Fatalf("%s: no structure matches %v: %s", testCase.Name, want, describe(structs))
		}
		used[index] = true
		got := structs[index]
		if want.Members > 0 && len(got.Members) != want.Members {
			t.Fatalf("%s: %d members, want %d", testCase.Name, len(got.Members), want.Members)
		}
		if want.Union && !got.Union {
			t.Fatalf("%s: overlapping layout not marked as union: %s", testCase.Name, describe(structs))
		}
	}
}

func sameShape(got *Struct, want struct {
	Fields []struct {
		Offset int64  `json:"offset"`
		Size   int64  `json:"size"`
		Kind   string `json:"kind"`
		Stride int64  `json:"stride"`
		Count  int64  `json:"count"`
	} `json:"fields"`
	Members int  `json:"members"`
	Union   bool `json:"union"`
}) bool {
	if len(got.Fields) != len(want.Fields) {
		return false
	}
	for index, field := range want.Fields {
		recovered := got.Fields[index]
		if recovered.Offset != field.Offset || recovered.Kind != fixtureKinds[field.Kind] {
			return false
		}
		if field.Kind != "array" && recovered.Size != field.Size {
			return false
		}
		if field.Size > 0 && recovered.Size != field.Size {
			return false
		}
		if field.Stride > 0 && recovered.Stride != field.Stride {
			return false
		}
		if field.Count > 0 && recovered.Count != field.Count {
			return false
		}
	}
	return true
}

func describe(structs []*Struct) string {
	result := ""
	for index, candidate := range structs {
		result += fmt.Sprintf("\n  #%d size=%d members=%v union=%v", index, candidate.Size, candidate.Members, candidate.Union)
		for _, field := range candidate.Fields {
			result += fmt.Sprintf(" [%d:%d:%s]", field.Offset, field.Size, field.Kind)
		}
	}
	return result
}

func TestRecoverPointerTargets(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "pointer-chain.json"))
	if err != nil {
		t.Fatal(err)
	}
	var testCase fixture
	if err := json.Unmarshal(raw, &testCase); err != nil {
		t.Fatal(err)
	}
	structs := recoverFixture(t, testCase.LowIR)
	if len(structs) != 1 {
		t.Fatalf("got %d structures: %s", len(structs), describe(structs))
	}
	candidate := structs[0]
	if !candidate.Recursive {
		t.Fatalf("self-referential layout not marked recursive: %s", describe(structs))
	}
	found := false
	for _, field := range candidate.Fields {
		if field.Kind == KindPointer && field.PointerTo != 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("pointer field has no target: %s", describe(structs))
	}
	sort.SliceStable(candidate.Fields, func(i, j int) bool { return candidate.Fields[i].Offset < candidate.Fields[j].Offset })
}
