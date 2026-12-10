package ts2ssa_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestLazyTemplatePreservesTypeAssertionFlow(t *testing.T) {
	source := "function summarize(error: unknown) {\n" +
		"  const statusCode = (error as any).statusCode;\n" +
		"  if (statusCode) return `LLM API returned status ${statusCode as number}`;\n" +
		"  return 'no status';\n" +
		"}\n" +
		"send(summarize({statusCode: statusSource()}));"
	prog, err := ssaapi.Parse(source, ssaapi.WithLanguage(ssaconfig.TS))
	require.NoError(t, err)
	result, err := prog.SyntaxFlowWithError("send(* #-> as $source)")
	require.NoError(t, err)
	require.Contains(t, result.GetValues("source").String(), "statusSource")
}

func TestLazyTemplateWithUnmodeledInterpolationKeepsSuffix(t *testing.T) {
	source := "function example(v: string | null) {\n" +
		"  return `prefix ${v!} template-suffix`;\n" +
		"}\n" +
		"send(example(null));"
	prog, err := ssaapi.Parse(source, ssaapi.WithLanguage(ssaconfig.TS))
	require.NoError(t, err)
	result, err := prog.SyntaxFlowWithError("send(* #-> as $source)")
	require.NoError(t, err)
	require.Contains(t, result.GetValues("source").String(), "template-suffix")
}
