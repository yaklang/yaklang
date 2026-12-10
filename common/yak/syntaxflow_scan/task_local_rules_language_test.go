package syntaxflow_scan

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

const sourceOnlyRuleContent = `desc(language: "dockerfile", mode: "source")
${/^Dockerfile$/}.pattern_regex(/^USER\s+root\s*$/) as $hit
`

func TestTaskLocalRulesAcceptSourceOnlyLanguageMetadata(t *testing.T) {
	t.Run("source mode in content", func(t *testing.T) {
		rules, _, err := parseTaskLocalSyntaxFlowRulesWithMetadata(
			[]*ypb.SyntaxFlowRuleInput{{
				RuleName: "dockerfile-user-root",
				Content:  sourceOnlyRuleContent,
				Language: "dockerfile",
				Tags:     []string{"source"},
			}},
			map[string]ssaconfig.TaskLocalRuleMetadata{
				"dockerfile-user-root": {AssetID: "asset-1", Language: "dockerfile", Tag: "source"},
			},
		)
		require.NoError(t, err)
		require.Len(t, rules, 1)
		require.Equal(t, ssaconfig.Language("dockerfile"), rules[0].Language)
	})

	t.Run("source mode only in tag metadata", func(t *testing.T) {
		rules, _, err := parseTaskLocalSyntaxFlowRulesWithMetadata(
			[]*ypb.SyntaxFlowRuleInput{{
				RuleName: "dockerfile-user-root-tag",
				Content:  `desc(language: "dockerfile")` + "\n" + `${/^Dockerfile$/}.pattern_regex(/^USER\s+root\s*$/) as $hit` + "\n",
				Language: "dockerfile",
				Tags:     []string{"source"},
			}},
			map[string]ssaconfig.TaskLocalRuleMetadata{
				"dockerfile-user-root-tag": {AssetID: "asset-2", Language: "dockerfile", Tag: "source"},
			},
		)
		require.NoError(t, err)
		require.Len(t, rules, 1)
		require.Equal(t, ssaconfig.Language("dockerfile"), rules[0].Language)
	})

	t.Run("ssa mode still rejects source-only language", func(t *testing.T) {
		_, _, err := parseTaskLocalSyntaxFlowRulesWithMetadata(
			[]*ypb.SyntaxFlowRuleInput{{
				RuleName: "dockerfile-ssa",
				Content: `desc(language: "dockerfile", mode: "ssa")` + "\n" +
					`${/^Dockerfile$/}.pattern_regex(/^USER\s+root\s*$/) as $hit` + "\n",
				Language: "dockerfile",
			}},
			map[string]ssaconfig.TaskLocalRuleMetadata{
				"dockerfile-ssa": {AssetID: "asset-3", Language: "dockerfile"},
			},
		)
		require.ErrorContains(t, err, "unsupported language: dockerfile")
	})
}
