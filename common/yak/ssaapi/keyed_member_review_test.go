package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestResolveKeyedMembersDoesNotIncludePrefixSiblings(t *testing.T) {
	prog, err := Parse(`obj = {"foo": "safe", "foo-other": "tainted", "foo-destructor": "data"}`)
	require.NoError(t, err)
	objects := prog.Ref("obj")
	require.Len(t, objects, 1)
	obj := objects[0]
	for _, pair := range obj.GetMembers() {
		if text, ok := constKeyText(pair[0]); ok && text == "foo" {
			matched := resolveKeyedMembers(obj, pair[0])
			require.Len(t, matched, 1, "a field name prefix is not a dataflow relationship")
			require.Equal(t, pair[1].GetId(), matched[0].GetId())
			return
		}
	}
	t.Fatal("foo member not found")
}

func TestJavaIndexedCallBoundaryWithFullObjectStack(t *testing.T) {
	prog, err := Parse(`import external.Input;
class Handler {
    void run(Input input) {
        String[] values = input.readValues();
        consume(values[0]);
    }
}`, WithLanguage(ssaconfig.JAVA), WithMemory(true))
	require.NoError(t, err)
	result, err := prog.SyntaxFlowWithError(`
readValues() as $source
consume(* as $argument)
`)
	require.NoError(t, err)
	sources := result.GetValues("source")
	require.Len(t, sources, 1)
	source := sources[0]
	var element *Value
	for _, arg := range result.GetValues("argument") {
		if owner := arg.GetObject(); owner != nil && owner.GetId() == source.GetId() {
			element = arg
			break
		}
	}
	require.NotNil(t, element)
	ctx := NewAnalyzeContext(WithUntilNode(func(value *Value) bool {
		return value.GetId() == source.GetId()
	}))
	ctx.Self, ctx.direct = element, TopDefAnalysis
	for range objectAnalyzeLevel {
		ctx._objectStack.Push(&objectItem{})
	}
	element.getTopDefs(ctx)
	require.Len(t, ctx.untilMatch, 1)
	require.Equal(t, source.GetId(), ctx.untilMatch[0].GetId())
}
