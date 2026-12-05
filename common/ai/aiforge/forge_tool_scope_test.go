package aiforge

import (
	"io"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
)

func mustTestTool(t *testing.T, name string) *aitool.Tool {
	t.Helper()
	tool, err := aitool.New(name, aitool.WithSimpleCallback(func(params aitool.InvokeParams, stdout io.Writer, stderr io.Writer) (any, error) {
		return "ok", nil
	}))
	require.NoError(t, err)
	return tool
}

func TestSplitForgeTags(t *testing.T) {
	// 去空白、去空项、按大小写去重，但保留原始大小写（匹配由 HasTag 负责）。
	require.Equal(t,
		[]string{"事件调查溯源", "主机取证", "Senso-Role:Incident-Responder"},
		splitForgeTags(" 事件调查溯源 , 主机取证 ,, Senso-Role:Incident-Responder , senso-role:incident-responder "),
	)
	require.Empty(t, splitForgeTags(""))
	require.Empty(t, splitForgeTags(" , , "))
}

func TestForgeBlueprintHasTag(t *testing.T) {
	forge := NewForgeBlueprint("任意名称", WithTags(splitForgeTags("事件调查溯源,senso-role:incident-responder")...))

	require.True(t, forge.HasTag(ForgeRoleIncidentResponderTag))
	require.True(t, forge.HasTag("  SENSO-ROLE:INCIDENT-RESPONDER  "))
	require.True(t, forge.HasTag("事件调查溯源"))
	require.False(t, forge.HasTag("senso-role:unknown"))
	require.False(t, forge.HasTag(""))

	var nilForge *ForgeBlueprint
	require.False(t, nilForge.HasTag(ForgeRoleIncidentResponderTag))
}

func TestRequiresToolScope(t *testing.T) {
	tool := mustTestTool(t, "incident_collector")

	tagged := NewForgeBlueprint("主机取证分析",
		WithTags(ForgeRoleIncidentResponderTag), WithTools(tool))
	require.True(t, tagged.requiresToolScope())

	// 标签命中但没有声明工具：不能强制收窄，否则所有能力都被禁用。
	taggedNoTools := NewForgeBlueprint("主机取证分析", WithTags(ForgeRoleIncidentResponderTag))
	require.False(t, taggedNoTools.requiresToolScope())

	// 没有角色标签：保持原有行为，不收窄。
	untagged := NewForgeBlueprint("普通 forge", WithTools(tool))
	require.False(t, untagged.requiresToolScope())
}

func TestForgeBlueprintConfigCarriesRoleTag(t *testing.T) {
	// 回归保护：工具收口不能依赖 forge 名称，必须从配置的 tags 传到 blueprint。
	cfg := NewYakForgeBlueprintConfig("改名后的取证 forge", "init", "persistent")
	cfg.Tags = "事件调查溯源,主机取证,Senso-Role:Incident-Responder"
	cfg.Tools = "incident_collector"

	blueprint, err := cfg.Build()
	require.NoError(t, err)
	require.True(t, blueprint.HasTag(ForgeRoleIncidentResponderTag))
	require.True(t, blueprint.requiresToolScope())
	require.Len(t, blueprint.Tools, 1)
	require.Equal(t, "incident_collector", blueprint.Tools[0].Name)
}

func TestMissingForgeScopeToolsReportsTypos(t *testing.T) {
	missing := missingForgeScopeTools("incident_collector,no_such_tool_xyz")
	require.Equal(t, []string{"no_such_tool_xyz"}, missing,
		"misconfigured forge tool names must be reported instead of silently dropped")

	require.Empty(t, missingForgeScopeTools("incident_collector"))
	require.Empty(t, missingForgeScopeTools(""))
}

func TestGetForgeScopedToolsResolvesBuiltinGoTool(t *testing.T) {
	tools := getForgeScopedTools("incident_collector")
	require.Len(t, tools, 1)
	require.Equal(t, "incident_collector", tools[0].Name)
}

func TestBuildInForensicsForgeCarriesRoleTag(t *testing.T) {
	// 端到端：内置 forge 配置里的 senso-role 标签必须一路传到 blueprint，
	// 否则工具收口会静默失效（历史实现是硬编码 forge 名称）。
	InitEmbedFS()
	forge, err := getBuildInForgeFromFS("主机取证分析")
	require.NoError(t, err)

	blueprint, err := NewYakForgeBlueprintConfigFromSchemaForge(forge).Build()
	require.NoError(t, err)
	require.True(t, blueprint.HasTag(ForgeRoleIncidentResponderTag))
	require.True(t, blueprint.requiresToolScope())

	names := make([]string, 0, len(blueprint.Tools))
	for _, tool := range blueprint.Tools {
		names = append(names, tool.Name)
	}
	require.Contains(t, names, "incident_collector")
	require.NotContains(t, names, "do_http_request")
}
