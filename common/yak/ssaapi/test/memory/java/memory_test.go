// Memory tests for Java: uninitialized reads, bounds and the sample inventory.

package java

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	memorytest "github.com/yaklang/yaklang/common/yak/ssaapi/test/memory"
)

const (
	javaUninitRule = `*<uninitializedRead()> as $hit`
	javaOOBRule    = `*<oob()> as $hit`
)

func TestJavaMemoryRules(t *testing.T) {
	memorytest.RunRules(t, ssaconfig.JAVA, []memorytest.RuleSpec{
		{Name: "uninitialized", Rule: javaUninitRule, Pairs: []memorytest.SamplePair{
			{Error: "error-uninitialized-read.java", Normal: "normal-uninitialized-read.java"},
		}},
		{Name: "oob", Rule: javaOOBRule, Pairs: []memorytest.SamplePair{
			{Error: "error-out-of-bounds-read.java", Normal: "normal-out-of-bounds-read.java"},
		}},
	})
}

func TestJavaNormalSamplesStayClean(t *testing.T) {
	for _, name := range []string{
		"normal-alias.java",
		"normal-array-bounds.java",
		"normal-heap-object.java",
		"normal-nested-fields.java",
		"normal-phi.java",
		"normal-refcount.java",
		"normal-resource-leak.java",
		"normal-try-with-resources.java",
		"normal-uninitialized-read.java",
	} {
		name := name
		t.Run(name, func(t *testing.T) {
			memorytest.ExpectClean(t, memorytest.LoadSample(t, name), javaOOBRule, ssaconfig.JAVA)
		})
	}
}

func TestJavaSampleCoverage(t *testing.T) {
	memorytest.RequireSampleCoverage(t, []memorytest.SampleUse{
		{Name: "error-uninitialized-read.java", Why: "uninitialized rule"},
		{Name: "error-out-of-bounds-read.java", Why: "oob rule"},
		{Name: "error-resource-leak.java", Why: "gap: heap allocations are listed, no leak or resource rule"},
		{Name: "error-refcount.java", Why: "gap: reference counting is not modeled"},
		{Name: "normal-uninitialized-read.java", Why: "uninitialized and oob rules must stay clean"},
		{Name: "normal-out-of-bounds-read.java", Why: "oob rule must stay clean"},
		{Name: "normal-alias.java", Why: "oob rule must stay clean"},
		{Name: "normal-array-bounds.java", Why: "oob rule must stay clean"},
		{Name: "normal-heap-object.java", Why: "oob rule must stay clean"},
		{Name: "normal-nested-fields.java", Why: "oob rule must stay clean"},
		{Name: "normal-phi.java", Why: "oob rule must stay clean"},
		{Name: "normal-refcount.java", Why: "oob rule must stay clean"},
		{Name: "normal-resource-leak.java", Why: "oob rule must stay clean"},
		{Name: "normal-try-with-resources.java", Why: "oob rule must stay clean"},
	})
}
