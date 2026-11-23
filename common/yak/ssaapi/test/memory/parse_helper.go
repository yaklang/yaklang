// Package memory holds the cross-language memory-analysis corpus.
//
// Each language directory keeps its samples under samples/ and asserts them
// with ssaapi + SyntaxFlow. A sample file is parsed on its own, so every case
// stays independent of the others.
package memtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

// LoadSample reads samples/<name> and fails the test when the file is missing.
// The path is relative on purpose: `go test` runs inside the language package.
func LoadSample(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join("samples", name)
	raw, err := os.ReadFile(path)
	require.NoErrorf(t, err, "read sample %s", path)
	require.NotEmpty(t, string(raw), "sample %s is empty", path)
	return string(raw)
}

// Parse parses one sample in memory and finishes the SSA program.
func Parse(t *testing.T, code string, language ssaconfig.Language) *ssaapi.Program {
	t.Helper()
	prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(language))
	require.NoErrorf(t, err, "parse %s sample", language)
	require.NotNil(t, prog)
	return prog
}

// Query parses one sample and runs one SyntaxFlow rule on it, in memory only.
func Query(t *testing.T, code, rule string, language ssaconfig.Language) *ssaapi.SyntaxFlowResult {
	t.Helper()
	prog := Parse(t, code, language)
	res, err := prog.SyntaxFlowWithError(rule)
	require.NoErrorf(t, err, "syntaxflow rule: %s", rule)
	require.NotNil(t, res, "no syntaxflow result for %s", language)
	return res
}

// ExpectHit asserts that the rule reports at least one value in $name.
func ExpectHit(t *testing.T, code, rule string, language ssaconfig.Language, name string) {
	t.Helper()
	res := Query(t, code, rule, language)
	require.Positivef(t, res.GetValues(name).Len(),
		"expected a hit for $%s\nrule: %s\nvalues: %s", name, rule, res.GetValues(name).String())
}

// ExpectClean asserts that the rule reports nothing in $name.
func ExpectClean(t *testing.T, code, rule string, language ssaconfig.Language, name string) {
	t.Helper()
	res := Query(t, code, rule, language)
	require.Zero(t, res.GetValues(name).Len(),
		"expected no hit for $%s\nrule: %s\nvalues: %s", name, rule, res.GetValues(name).String())
}

// CallFact records one call instruction.
type CallFact struct {
	Name string
	Args int
	Text string
}

// MemberFact records one member access with its owner and key.
type MemberFact struct {
	Object string
	Key    string
	Type   string
}

// MakeFact records one aggregate construction.
type MakeFact struct {
	Type string
	Len  int64
	Cap  int64
}

// Facts collects the SSA facts the corpus asserts on.
type Facts struct {
	Functions []string
	Calls     []CallFact
	Members   []MemberFact
	Makes     []MakeFact
	Consts    []string
	PhiEdges  []int
	Returns   int
}

// HasCall reports whether a call with this callee name exists.
func (f *Facts) HasCall(name string) bool { return f.CallCount(name) > 0 }

// CallCount returns the number of calls with this callee name.
func (f *Facts) CallCount(name string) int {
	count := 0
	for _, call := range f.Calls {
		if call.Name == name {
			count++
		}
	}
	return count
}

// HasCallText reports whether a call text contains this substring.
func (f *Facts) HasCallText(substring string) bool {
	for _, call := range f.Calls {
		if strings.Contains(call.Text, substring) {
			return true
		}
	}
	return false
}

// CallTextCount returns the number of calls whose text contains this substring.
func (f *Facts) CallTextCount(substring string) int {
	count := 0
	for _, call := range f.Calls {
		if strings.Contains(call.Text, substring) {
			count++
		}
	}
	return count
}

// HasMakeType reports whether an aggregate of this type exists.
func (f *Facts) HasMakeType(name string) bool {
	for _, makeFact := range f.Makes {
		if makeFact.Type == name {
			return true
		}
	}
	return false
}

// MakeCount returns the number of aggregates of this type.
func (f *Facts) MakeCount(name string) int {
	count := 0
	for _, makeFact := range f.Makes {
		if makeFact.Type == name {
			count++
		}
	}
	return count
}

// HasConst reports whether a constant with this text exists.
func (f *Facts) HasConst(text string) bool {
	for _, constant := range f.Consts {
		if constant == text {
			return true
		}
	}
	return false
}

// HasMember reports whether an owner/key member access exists.
func (f *Facts) HasMember(key string) bool {
	for _, member := range f.Members {
		if member.Key == key {
			return true
		}
	}
	return false
}

// MemberKeys returns every member key once, in first-seen order.
func (f *Facts) MemberKeys() []string {
	seen := make(map[string]bool)
	var keys []string
	for _, member := range f.Members {
		if member.Key == "" || seen[member.Key] {
			continue
		}
		seen[member.Key] = true
		keys = append(keys, member.Key)
	}
	return keys
}

// PhiCount returns the number of phi instructions.
func (f *Facts) PhiCount() int { return len(f.PhiEdges) }

// WalkFunctions visits the application program and every upstream library.
func WalkFunctions(prog *ssaapi.Program, visit func(name string, fn *ssa.Function)) {
	if prog == nil || prog.Program == nil {
		return
	}
	seen := make(map[*ssa.Program]bool)
	var walk func(current *ssa.Program)
	walk = func(current *ssa.Program) {
		if current == nil || seen[current] {
			return
		}
		seen[current] = true
		current.Funcs.ForEach(func(name string, fn *ssa.Function) bool {
			if fn != nil {
				visit(name, fn)
			}
			return true
		})
		current.UpStream.ForEach(func(_ string, sub *ssa.Program) bool {
			walk(sub)
			return true
		})
	}
	walk(prog.Program.GetApplication())
}

// CollectFacts walks all reachable functions and records call, member,
// aggregate, constant, phi and return facts.
func CollectFacts(prog *ssaapi.Program) *Facts {
	facts := &Facts{}
	WalkFunctions(prog, func(name string, fn *ssa.Function) {
		if fn.IsExtern() {
			return
		}
		facts.Functions = append(facts.Functions, name)
		for _, blockID := range fn.Blocks {
			block, ok := fn.GetBasicBlockByID(blockID)
			if !ok || block == nil {
				continue
			}
			for _, instructionID := range block.Insts {
				instruction, ok := block.GetInstructionById(instructionID)
				if !ok || instruction == nil {
					continue
				}
				switch value := instruction.(type) {
				case *ssa.Call:
					facts.Calls = append(facts.Calls, CallFact{
						Name: calleeName(value),
						Args: len(value.Args),
						Text: value.String(),
					})
				case *ssa.Phi:
					facts.PhiEdges = append(facts.PhiEdges, len(value.Edge))
				case *ssa.ParameterMember:
					object, key := ssa.GetLatestObject(value), ssa.GetLatestKey(value)
					member := MemberFact{}
					if object != nil {
						member.Object = object.String()
					}
					if key != nil {
						member.Key = key.String()
					}
					if typ := value.GetType(); typ != nil {
						member.Type = typ.String()
					}
					facts.Members = append(facts.Members, member)
				case *ssa.Make:
					makeFact := MakeFact{Len: value.Len, Cap: value.Cap}
					if typ := value.GetType(); typ != nil {
						makeFact.Type = typ.String()
					}
					facts.Makes = append(facts.Makes, makeFact)
				case *ssa.ConstInst:
					facts.Consts = append(facts.Consts, value.String())
				case *ssa.Return:
					facts.Returns++
				}
			}
		}
	})
	return facts
}

func calleeName(call *ssa.Call) string {
	for _, value := range call.GetValues() {
		if fn, ok := ssa.ToFunction(value); ok && fn != nil {
			return fn.GetName()
		}
	}
	return ""
}
