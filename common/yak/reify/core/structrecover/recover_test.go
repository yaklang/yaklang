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

// fixture is one JSON case: the LowIR input, optional converted forms for
// context, and the layouts the evidence must produce.
type fixture struct {
	Name        string          `json:"name"`
	Language    string          `json:"language"`
	PointerSize int64           `json:"pointer_size"`
	Symbols     []fixtureSymbol `json:"symbols"`
	// ClassBases supplies the RTTI base-class evidence a fixture cannot read
	// from an image, keyed by the derived class scope.
	ClassBases map[string][]fixtureClassBase `json:"class_bases"`
	LowIR      []string                      `json:"lowir"`
	SSAIR      []string                      `json:"ssair"`
	Source     []string                      `json:"source"`
	Expect     fixtureExpect                 `json:"expected"`
}

// fixtureSymbol names one global object the way the image symbol table does.
// The CLI passes the same ranges through WithAddressBase, so a fixture without
// symbols exercises the stripped-image clustering path instead.
type fixtureSymbol struct {
	Address int64 `json:"address"`
	Size    int64 `json:"size"`
}

type fixtureClassBase struct {
	Class  string `json:"class"`
	Offset int64  `json:"offset"`
}

type fixtureExpect struct {
	Structs []fixtureStruct `json:"structs"`
	Stack   []fixtureStack  `json:"stack"`
}

type fixtureStruct struct {
	Size         int64          `json:"size"`
	Fields       []fixtureField `json:"fields"`
	Members      int            `json:"members"`
	Union        bool           `json:"union"`
	Recursive    bool           `json:"recursive"`
	UnionMembers []fixtureField `json:"union_members"`
	Flavor       string         `json:"flavor"`
}

type fixtureField struct {
	Offset          int64  `json:"offset"`
	Size            int64  `json:"size"`
	Kind            string `json:"kind"`
	Stride          int64  `json:"stride"`
	Count           int64  `json:"count"`
	CharPointer     bool   `json:"char_pointer"`
	Char            bool   `json:"char"`
	PointerDepth    int    `json:"pointer_depth"`
	FunctionPointer bool   `json:"function_pointer"`
	Unsigned        bool   `json:"unsigned"`
}

type fixtureStack struct {
	Offset    int64          `json:"offset"`
	Size      int64          `json:"size"`
	Aggregate bool           `json:"aggregate"`
	Fields    []fixtureField `json:"fields"`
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
			if len(testCase.LowIR) == 0 {
				t.Fatalf("%s: lowir is required", testCase.Name)
			}
			structs, stack := recoverFixture(t, testCase)
			assertLayouts(t, testCase, structs)
			assertStack(t, testCase, stack)
		})
	}
}

func recoverFixture(t *testing.T, testCase fixture) ([]*Struct, []*StackVar) {
	t.Helper()
	ir, err := lowirtext.Parse(joinLines(testCase.LowIR))
	if err != nil {
		t.Fatalf("parse lowir: %v", err)
	}
	converted, err := lowir2ssa.Convert(context.Background(), ir)
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	options := []Option{WithLanguage(testCase.Language)}
	pointerSize := testCase.PointerSize
	if pointerSize == 0 {
		pointerSize = int64(ir.Target.Bits) / 8
	}
	if pointerSize > 0 {
		options = append(options, WithPointerSize(pointerSize))
	}
	if len(testCase.Symbols) > 0 {
		options = append(options, WithAddressBase(fixtureAddressBase(testCase.Symbols)))
	}
	if len(testCase.ClassBases) > 0 {
		options = append(options, WithClassBases(func(class string) []ClassBase {
			entries := testCase.ClassBases[class]
			bases := make([]ClassBase, 0, len(entries))
			for _, entry := range entries {
				bases = append(bases, ClassBase{Class: entry.Class, Offset: entry.Offset})
			}
			return bases
		}))
	}
	result, err := RecoverDetailed(converted.Program, options...)
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	return result.Structs, result.Stack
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

// fixtureAddressBase maps an address to the symbol that contains it. The CLI
// builds the same resolver from image.SymbolAt for object symbols.
func fixtureAddressBase(symbols []fixtureSymbol) func(uint64) (uint64, uint64, bool) {
	return func(address uint64) (uint64, uint64, bool) {
		for _, entry := range symbols {
			if entry.Address <= 0 {
				continue
			}
			start := uint64(entry.Address)
			if address < start {
				continue
			}
			size := uint64(entry.Size)
			if size > 0 && address >= start+size {
				continue
			}
			return start, size, true
		}
		return 0, 0, false
	}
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
		if want.Size > 0 && got.Size != want.Size {
			t.Fatalf("%s: size %d, want %d: %s", testCase.Name, got.Size, want.Size, describe(structs))
		}
		if want.Members > 0 && len(got.Members) != want.Members {
			t.Fatalf("%s: %d members, want %d", testCase.Name, len(got.Members), want.Members)
		}
		if want.Union && !got.Union {
			t.Fatalf("%s: overlapping layout not marked as union: %s", testCase.Name, describe(structs))
		}
		if want.Recursive && !got.Recursive {
			t.Fatalf("%s: self-referential layout not marked recursive: %s", testCase.Name, describe(structs))
		}
		if len(want.UnionMembers) > 0 {
			if len(got.UnionMembers) != len(want.UnionMembers) {
				t.Fatalf("%s: %d union members, want %d: %s", testCase.Name, len(got.UnionMembers), len(want.UnionMembers), describe(structs))
			}
			for memberIndex, member := range want.UnionMembers {
				if got.UnionMembers[memberIndex].Offset != member.Offset || got.UnionMembers[memberIndex].Size != member.Size {
					t.Fatalf("%s: union member %d mismatch: %+v", testCase.Name, memberIndex, got.UnionMembers)
				}
			}
		}
		if want.Flavor != "" && got.Flavor != want.Flavor {
			t.Fatalf("%s: flavor %q, want %q", testCase.Name, got.Flavor, want.Flavor)
		}
	}
}

func sameShape(got *Struct, want fixtureStruct) bool {
	if len(got.Fields) != len(want.Fields) {
		return false
	}
	sort.SliceStable(got.Fields, func(i, j int) bool { return got.Fields[i].Offset < got.Fields[j].Offset })
	for index, field := range want.Fields {
		recovered := got.Fields[index]
		if recovered.Offset != field.Offset || recovered.Size != field.Size {
			return false
		}
		if kind, ok := fixtureKinds[field.Kind]; ok && recovered.Kind != kind {
			return false
		}
		if field.Stride > 0 && recovered.Stride != field.Stride {
			return false
		}
		if field.Count > 0 && recovered.Count != field.Count {
			return false
		}
		if field.CharPointer && !recovered.CharPointer {
			return false
		}
		if field.Char && !recovered.Char {
			return false
		}
		if field.PointerDepth > 0 && recovered.PointerDepth != field.PointerDepth {
			return false
		}
		if field.FunctionPointer && !recovered.FunctionPointer {
			return false
		}
		if field.Unsigned != recovered.Unsigned {
			return false
		}
	}
	return true
}

func assertStack(t *testing.T, testCase fixture, stack []*StackVar) {
	t.Helper()
	if testCase.Expect.Stack == nil {
		return
	}
	if len(stack) != len(testCase.Expect.Stack) {
		t.Fatalf("%s: got %d stack vars, want %d", testCase.Name, len(stack), len(testCase.Expect.Stack))
	}
	for index, want := range testCase.Expect.Stack {
		got := stack[index]
		if got.Offset != want.Offset || got.Size != want.Size || got.Aggregate != want.Aggregate {
			t.Fatalf("%s: stack %d = offset %d size %d aggregate %v, want %d/%d/%v", testCase.Name, index, got.Offset, got.Size, got.Aggregate, want.Offset, want.Size, want.Aggregate)
		}
		if len(want.Fields) == 0 {
			continue
		}
		if len(got.Fields) != len(want.Fields) {
			t.Fatalf("%s: stack %d has %d fields, want %d", testCase.Name, index, len(got.Fields), len(want.Fields))
		}
		for fieldIndex, field := range want.Fields {
			if got.Fields[fieldIndex].Offset != field.Offset || got.Fields[fieldIndex].Size != field.Size {
				t.Fatalf("%s: stack field %d = %d/%d, want %d/%d", testCase.Name, fieldIndex, got.Fields[fieldIndex].Offset, got.Fields[fieldIndex].Size, field.Offset, field.Size)
			}
		}
	}
}

func describe(structs []*Struct) string {
	result := ""
	for index, candidate := range structs {
		result += fmt.Sprintf("\n  #%d size=%d members=%v union=%v", index, candidate.Size, candidate.Members, candidate.Union)
		for _, field := range candidate.Fields {
			if field.Unsigned {
				result += fmt.Sprintf(" [%d:%d:%s:u]", field.Offset, field.Size, field.Kind)
			} else {
				result += fmt.Sprintf(" [%d:%d:%s]", field.Offset, field.Size, field.Kind)
			}
		}
	}
	return result
}

// CE-6: start with Alpha::m, before any lookup has had a chance to see its
// constructor. The first and subsequent answers must both name Alpha.
func TestCE6FirstThisLookup(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "ce6-first-this-lookup.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f fixture
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	ir, err := lowirtext.Parse(joinLines(f.LowIR))
	if err != nil {
		t.Fatal(err)
	}
	converted, err := lowir2ssa.Convert(context.Background(), ir)
	if err != nil {
		t.Fatal(err)
	}
	method, ok := converted.Program.Funcs.Get("_ZN5Alpha1mEP4Beta")
	if !ok || len(method.Params) == 0 {
		t.Fatal("missing Alpha::m this parameter")
	}
	r := &recovery{program: converted.Program}
	view := &Struct{Members: []int64{method.Params[0]}}
	for i := 0; i < 2; i++ {
		if class, ok := r.thisClassOf(view); !ok || class != "_ZN5Alpha" {
			t.Fatalf("lookup %d: Alpha::m this = %q, want _ZN5Alpha", i+1, class)
		}
	}
}

func TestMethodClass(t *testing.T) {
	for _, testCase := range []struct{ name, want string }{
		{"_ZN4node11Environment6GetNowEv", "_ZN4node11Environment"},
		{"_ZN2v88internal4Heap11RecordStatsEPNS0_9HeapStatsEb", "_ZN2v88internal4Heap"},
		{"_ZNK4demo4Pair5valueEi", "_ZN4demo4Pair"},
		{"__ZN4node11Environment6GetNowEv", "__ZN4node11Environment"},
		{"_Z8V8_FatalPKcz", ""},
		{"main", ""},
		{"_ZN4node", ""},
	} {
		if got := methodClass(testCase.name); got != testCase.want {
			t.Fatalf("methodClass(%q) = %q, want %q", testCase.name, got, testCase.want)
		}
	}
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
	structs, _ := recoverFixture(t, testCase)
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
