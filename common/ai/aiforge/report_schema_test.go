package aiforge

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const testReportSchemaPrompt = `Write a report.

<!-- yaklang-report-schema:v1
{"version":1,"heading_level":2,"required_headings":["一、概览","二、明细"],"required_tables":[{"under_heading":"二、明细","columns":["名称","等级"]}],"forbid_extra_sections":true}
-->`

const validTestReport = `## 一、概览
说明

## 二、明细
| 名称 | 等级 |
| --- | --- |
| 服务 | 高 |
### 二级细节
额外的更深层小标题允许存在。
`

func TestParseReportSchemaPromptAndValidate(t *testing.T) {
	prompt, validator, err := parseReportSchemaPrompt(testReportSchemaPrompt)
	require.NoError(t, err)
	require.Equal(t, "Write a report.", prompt)
	require.NotNil(t, validator)
	require.NoError(t, validator(validTestReport))

	require.ErrorContains(t, validator("## 二、明细\n| 名称 | 等级 |\n| --- | --- |\n## 一、概览"), "顺序错误")
	require.ErrorContains(t, validator(strings.Replace(validTestReport, "| --- | --- |", "", 1)), "分隔行")
	require.ErrorContains(t, validator(validTestReport+"\n## 附录\n内容\n"), "未定义章节")
	require.ErrorContains(t, validator(strings.Replace(validTestReport, "## 一、概览", "# 一、概览", 1)), "必须使用 2 级")
}

func TestReportSchemaAllowsSingleDocTitleAndIgnoresCodeFences(t *testing.T) {
	_, validator, err := parseReportSchemaPrompt(testReportSchemaPrompt)
	require.NoError(t, err)

	withTitleAndFence := "# 威胁研判报告\n\n" +
		"## 一、概览\n```bash\n# shell comment should not be treated as heading\n## also inside fence\n```\n\n" +
		"## 二、明细\n| 名称 | 等级 |\n| --- | --- |\n| 服务 | 高 |\n"
	require.NoError(t, validator(withTitleAndFence))

	// A second H1 or an H1 after sections must still be rejected.
	require.ErrorContains(t, validator(withTitleAndFence+"\n# 附录\n内容\n"), "未定义章节")
	require.ErrorContains(t, validator("# 标题一\n# 标题二\n"+validTestReport), "未定义章节")
}

func TestReportSchemaAggregatesMultipleErrors(t *testing.T) {
	_, validator, err := parseReportSchemaPrompt(testReportSchemaPrompt)
	require.NoError(t, err)

	broken := "## 一、概览\n说明\n\n## 二、明细\n无表格\n\n## 附录\n额外章节\n"
	validationErr := validator(broken)
	require.Error(t, validationErr)
	require.ErrorContains(t, validationErr, "未定义章节")
	require.ErrorContains(t, validationErr, "缺少指定表头")
}

func TestParseReportSchemaPromptRejectsInvalidDefinition(t *testing.T) {
	_, _, err := parseReportSchemaPrompt(strings.Replace(testReportSchemaPrompt, `"version":1`, `"version":2`, 1))
	require.ErrorContains(t, err, "unsupported report schema version")

	_, _, err = parseReportSchemaPrompt(strings.Replace(testReportSchemaPrompt, `"columns":["名称","等级"]`, `"columns":["名称","等级"],"unknown":true`, 1))
	require.ErrorContains(t, err, "unknown field")

	_, validator, err := parseReportSchemaPrompt("plain prompt without a schema")
	require.NoError(t, err)
	require.Nil(t, validator)
}

func TestBuiltinTDAReportSchema(t *testing.T) {
	config, err := buildInForgeFS.ReadFile("buildinforge/TDA威胁研判/forge_cfg.json")
	require.NoError(t, err)
	var forgeConfig struct {
		ResultPrompt string `json:"result_prompt"`
	}
	require.NoError(t, json.Unmarshal(config, &forgeConfig))

	cleanPrompt, validator, err := parseReportSchemaPrompt(forgeConfig.ResultPrompt)
	require.NoError(t, err)
	require.NotContains(t, cleanPrompt, reportSchemaMarker)
	require.NotNil(t, validator)

	headings := []string{"一、任务概述", "二、告警总览", "三、事件级研判", "四、攻击者研判", "五、重点告警逐条研判表", "六、资产风险关联", "七、总报告", "八、攻击时间线"}
	var report strings.Builder
	for _, heading := range headings {
		report.WriteString("## " + heading + "\n说明。\n\n")
		if heading == "五、重点告警逐条研判表" {
			report.WriteString("| 攻击者IP | 受害资产 | 威胁名称 | 等级 | ATT&CK映射 | 发生时间 | 研判结论 | 证据要点 | 处置建议 |\n")
			report.WriteString("| --- | --- | --- | --- | --- | --- | --- | --- | --- |\n\n")
		}
	}
	require.NoError(t, validator(report.String()))
}
