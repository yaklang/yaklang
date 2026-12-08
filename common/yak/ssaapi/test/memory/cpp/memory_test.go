// Memory tests for C++: lifetime rules and the sample inventory.

package cpp

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	memorytest "github.com/yaklang/yaklang/common/yak/ssaapi/test/memory"
)

const (
	cppUAFRule        = `*<uaf()> as $hit`
	cppDoubleFreeRule = `*<doubleFree()> as $hit`
	cppLeakRule       = `*<memLeak()> as $hit`
)

func TestCppMemoryRules(t *testing.T) {
	memorytest.RunRules(t, ssaconfig.CPP, []memorytest.RuleSpec{
		{Name: "uaf", Rule: cppUAFRule, Pairs: []memorytest.SamplePair{
			{Error: "error-use-after-free.cpp", Normal: "normal-new-delete.cpp"},
			{Error: "error-double-delete.cpp", Normal: "normal-new-delete.cpp"},
		}},
		{Name: "doubleFree", Rule: cppDoubleFreeRule, Pairs: []memorytest.SamplePair{
			{Error: "error-double-delete.cpp", Normal: "normal-new-delete.cpp"},
		}},
		{Name: "leak", Rule: cppLeakRule, Pairs: []memorytest.SamplePair{
			{Error: "error-new-delete-leak.cpp"},
		}},
	})
}

// TestCppNormalSamplesStayClean runs the UAF rule over every normal sample, so
// new C++ constructs cannot slip into the corpus without being checked.
func TestCppNormalSamplesStayClean(t *testing.T) {
	for _, name := range []string{
		"normal-nested-union.cpp",
		"normal-new-delete.cpp",
		"normal-raii-unique-ptr.cpp",
		"normal-vector-index.cpp",
	} {
		name := name
		t.Run(name, func(t *testing.T) {
			memorytest.ExpectClean(t, memorytest.LoadSample(t, name), cppUAFRule, ssaconfig.CPP)
		})
	}
}

func TestCppSampleCoverage(t *testing.T) {
	memorytest.RequireSampleCoverage(t, []memorytest.SampleUse{
		{Name: "error-use-after-free.cpp", Why: "uaf rule"},
		{Name: "error-double-delete.cpp", Why: "uaf and doubleFree rules"},
		{Name: "error-new-delete-leak.cpp", Why: "leak rule"},
		{Name: "normal-new-delete.cpp", Why: "uaf and doubleFree rules must stay clean"},
		{Name: "normal-nested-union.cpp", Why: "uaf rule must stay clean"},
		{Name: "normal-raii-unique-ptr.cpp", Why: "uaf rule must stay clean"},
		{Name: "normal-vector-index.cpp", Why: "uaf rule must stay clean"},
	})
}
