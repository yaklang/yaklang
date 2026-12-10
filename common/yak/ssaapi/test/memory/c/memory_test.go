// Memory tests for C: lifetime rules, field places and the sample inventory.

package c

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	memorytest "github.com/yaklang/yaklang/common/yak/ssaapi/test/memory"
)

const (
	cUAFRule    = `*<uaf()> as $hit`
	cOOBRule    = `*<oob()> as $hit`
	cDoubleFree = `*<doubleFree()> as $hit`
	cUninitRule = `*<uninitializedRead()> as $hit`
)

// cRules are the C rules this package asserts over the sample corpus.
func cRules() []memorytest.RuleSpec {
	return []memorytest.RuleSpec{
		{Name: "uaf", Rule: cUAFRule, Pairs: []memorytest.SamplePair{
			{Error: "error-use-after-free.c", Normal: "normal-use-after-free.c"},
			{Error: "error-free-through-alias.c", Normal: "normal-alias-pointers.c"},
			{Error: "error-double-free.c", Normal: "normal-double-free.c"},
			{Error: "error-release-after-return.c", Normal: "normal-release-after-return.c"},
		}},
		{Name: "oob", Rule: cOOBRule, Pairs: []memorytest.SamplePair{
			{Error: "error-out-of-bounds-read.c", Normal: "normal-out-of-bounds-read.c"},
			{Error: "error-out-of-bounds-write.c", Normal: "normal-out-of-bounds-write.c"},
			{Error: "error-guarded-oob-reachable.c", Normal: "normal-guarded-oob-unreachable.c"},
			{Error: "error-symbolic-index-oob.c", Normal: "normal-symbolic-index.c"},
			{Error: "error-symbolic-param-index-oob.c", Normal: "normal-symbolic-param-index.c"},
			{Error: "error-cross-function-oob.c", Normal: "normal-cross-function-oob.c"},
		}},
		{Name: "doubleFree", Rule: cDoubleFree, Pairs: []memorytest.SamplePair{
			{Error: "error-double-free.c", Normal: "normal-double-free.c"},
		}},
		{Name: "uninitialized", Rule: cUninitRule, Pairs: []memorytest.SamplePair{
			{Error: "error-uninitialized-member.c", Normal: "normal-initialized-member.c"},
			{Error: "error-uninitialized-read.c", Normal: "normal-uninitialized-read.c"},
		}},
	}
}

func TestCMemoryRules(t *testing.T) {
	memorytest.RunRules(t, ssaconfig.C, cRules())
}

// TestCUninitializedRuleReportsOnlyUnreadField keeps the uninitialized rule at
// one hit: the written field x must not be reported, only the unread y.
func TestCUninitializedRuleReportsOnlyUnreadField(t *testing.T) {
	code := memorytest.LoadSample(t, "error-uninitialized-member.c")
	prog := memorytest.Parse(t, code, ssaconfig.C)
	res, err := prog.SyntaxFlowWithError(cUninitRule)
	require.NoError(t, err)
	require.Equal(t, 1, res.GetValues("hit").Len(),
		"only the unread field y must be reported, not the written x")
}

// TestCFieldPlaces checks that nested struct fields keep their names and their
// path in the resolved place, not just in the FieldAddr key.
func TestCFieldPlaces(t *testing.T) {
	p := memorytest.Parse(t, memorytest.LoadSample(t, "normal-struct-nested-union.c"), ssaconfig.C)

	names := map[string]bool{}
	paths := map[string]bool{}
	for _, edge := range p.Program.MemFacts().AllAliasEdges() {
		if edge == nil || ssadb.AliasEdgeKind(edge.EdgeKind) != ssadb.AliasEdgeFieldAddr {
			continue
		}
		for _, place := range p.Program.ResolvePlaces(edge.DstID) {
			if place.Key != "" {
				names[place.Key] = true
			}
			if len(place.Path) > 0 {
				paths[strings.Join(place.Path, ".")] = true
			}
		}
	}
	for _, key := range []string{"origin", "size", "x", "y"} {
		require.True(t, names[key], "nested field %s must be resolved: %v", key, names)
	}
	for _, path := range []string{"origin.x", "size.y"} {
		require.True(t, paths[path], "path must run from the root outwards: %v", paths)
	}
}

// TestCFieldOffsets checks that a field after the first one resolves at one
// non-zero offset instead of collapsing onto the object base.
func TestCFieldOffsets(t *testing.T) {
	p := memorytest.Parse(t, memorytest.LoadSample(t, "normal-struct-fields.c"), ssaconfig.C)

	found := false
	starts := map[int64]bool{}
	for _, edge := range p.Program.MemFacts().AllAliasEdges() {
		if edge == nil || ssadb.AliasEdgeKind(edge.EdgeKind) != ssadb.AliasEdgeFieldAddr || edge.FieldKey != "y" {
			continue
		}
		for _, place := range p.Program.ResolvePlaces(edge.DstID) {
			if len(place.Path) == 0 || place.Path[len(place.Path)-1] != "y" {
				continue
			}
			require.NotEqualValues(t, 0, place.Start,
				"field y must not resolve at offset 0: %+v", place)
			starts[place.Start] = true
			found = true
		}
	}
	require.True(t, found, "field y must resolve")
	require.Len(t, starts, 1, "field y must resolve at one offset, got %v", starts)
}

// TestCSampleCoverage keeps the inventory honest: every sample is either
// decided by one of the rules above or listed with a documented gap.
func TestCSampleCoverage(t *testing.T) {
	memorytest.RequireSampleCoverage(t, []memorytest.SampleUse{
		{Name: "error-use-after-free.c", Why: "uaf rule"},
		{Name: "error-free-through-alias.c", Why: "uaf rule"},
		{Name: "error-double-free.c", Why: "uaf rule plus doubleFree"},
		{Name: "error-release-after-return.c", Why: "uaf rule"},
		{Name: "error-out-of-bounds-read.c", Why: "oob rule"},
		{Name: "error-out-of-bounds-write.c", Why: "oob rule"},
		{Name: "error-guarded-oob-reachable.c", Why: "oob rule"},
		{Name: "error-symbolic-index-oob.c", Why: "oob rule"},
		{Name: "error-symbolic-param-index-oob.c", Why: "oob rule"},
		{Name: "error-cross-function-oob.c", Why: "oob rule"},
		{Name: "error-uninitialized-member.c", Why: "uninitialized rule"},
		{Name: "error-uninitialized-read.c", Why: "uninitialized rule"},
		{Name: "error-memory-leak.c", Why: "gap: leak reports a stored value as the leak use, so the rule is not asserted"},
		{Name: "error-refcount.c", Why: "gap: reference counting is not modeled"},

		{Name: "normal-use-after-free.c", Why: "uaf rule must stay clean"},
		{Name: "normal-alias-pointers.c", Why: "uaf rule must stay clean"},
		{Name: "normal-double-free.c", Why: "uaf rule must stay clean"},
		{Name: "normal-release-after-return.c", Why: "uaf rule must stay clean"},
		{Name: "normal-out-of-bounds-read.c", Why: "oob rule must stay clean"},
		{Name: "normal-out-of-bounds-write.c", Why: "oob rule must stay clean"},
		{Name: "normal-guarded-oob-unreachable.c", Why: "oob rule must stay clean"},
		{Name: "normal-symbolic-index.c", Why: "oob rule must stay clean"},
		{Name: "normal-symbolic-param-index.c", Why: "oob rule must stay clean"},
		{Name: "normal-cross-function-oob.c", Why: "oob rule must stay clean"},
		{Name: "normal-initialized-member.c", Why: "uninitialized rule must stay clean"},
		{Name: "normal-uninitialized-read.c", Why: "uninitialized rule must stay clean"},
		{Name: "normal-struct-fields.c", Why: "field offset test"},
		{Name: "normal-struct-nested-union.c", Why: "field place test"},

		{Name: "normal-struct-pointer.c", Why: "sample only: struct pointer aliasing"},
		{Name: "normal-stack-array.c", Why: "sample only: stack array layout"},
		{Name: "normal-buffer-strings.c", Why: "sample only: buffer and string copies"},
		{Name: "normal-pointer-arith.c", Why: "sample only: pointer arithmetic"},
		{Name: "normal-refcount.c", Why: "gap: reference counting is not modeled"},
		{Name: "normal-memory-leak.c", Why: "gap: leak rule is not asserted for C"},
		{Name: "normal-malloc-free.c", Why: "sample only: malloc/free field access"},
		{Name: "normal-two-allocations.c", Why: "sample only: two allocations in one frame"},
	})
}
