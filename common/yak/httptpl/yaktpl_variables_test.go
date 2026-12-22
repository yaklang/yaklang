package httptpl

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/yaklang/yaklang/common/yak/yaklib/codec"
)

// TestYakVariables_ToMap check circular reference
func TestYakVariables_ToMap(t *testing.T) {
	vars := NewVars()
	vars.SetAsNucleiTags("test", "{{test}}")
	vars.SetAsNucleiTags("a", "{{b}}")
	vars.SetAsNucleiTags("b", "{{a}}")
	res := vars.ToMap() // toMap occurs error
	assert.Equal(t, "{{test}}", res["test"])
	assert.Equal(t, res["a"], res["b"]) // var a and b value should be "{{a}}" or "{{b}}"
}

func TestYakVariables_ExtractorDependencyCacheInvalidation(t *testing.T) {
	vars := NewVars()
	// payload1 depends on an extractor variable that is not defined yet.
	vars.AutoSet("payload1", "@fuzztag{{params(data_0)}}")
	vars.AutoSet("payload2", "@fuzztag{{params(payload1)}}")

	// Populate expression cache while data_0 is still missing.
	_ = vars.ToMap()

	// Extractor writes data_0 after the first response. Both direct and
	// transitive dependents must be recomputed, regardless of insertion order.
	vars.Set("data_0", "extracted-token")
	res := vars.ToMap()
	assert.Equal(t, []string{"extracted-token"}, res["payload1"])
	assert.Contains(t, codec.AnyToString(res["payload2"]), "extracted-token")
}

func TestYakVariables_DependentDefinedAfterConsumer(t *testing.T) {
	vars := NewVars()
	vars.AutoSet("payload1", "@fuzztag{{params(data_0)}}")
	vars.Set("data_0", "same-call-token")

	res := vars.ToMap()
	assert.Equal(t, []string{"same-call-token"}, res["payload1"])
}
