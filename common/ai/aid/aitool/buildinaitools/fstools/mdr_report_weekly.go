package fstools

import (
	"encoding/json"
	"fmt"
	"html"
	"io"
	"math"
	"strings"

	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
)

// MDRWeeklyReportData defines the structured JSON input for deterministic
// AsiaInfo MDR Weekly HTML report rendering, 1:1 aligned with the customer Word template.
type MDRWeeklyReportData struct {
	CustomerName    string `json:"customer_name"`
	ReportPeriod    string `json:"report_period"`
	OperatorName    string `json:"operator_name"`
	OverallStatus   string `json:"overall_status"` // 良好 | 需关注 | 高风险
	CoverageSummary string `json:"coverage_summary,omitempty"`

	// 一、安全运营总结
	TotalAlerts        int    `json:"total_alerts"`
	CriticalAlerts     int    `json:"critical_alerts"`
	HighAlerts         int    `json:"high_alerts"`
	MediumAlerts       int    `json:"medium_alerts"`
	LowAlerts          int    `json:"low_alerts"`
	TrendDirection     string `json:"trend_direction"` // 上升趋势 | 向下趋势 | 平稳趋势
	ExternalAlertCount int    `json:"external_alert_count"`
	ExternalMainType   string `json:"external_main_type"`
	InternalAlertCount int    `json:"internal_alert_count"`
	InternalMainType   string `json:"internal_main_type"`
	InternalSummaryTip string `json:"internal_summary_tip,omitempty"`
	EventClosedCount   int    `json:"event_closed_count"`
	EventActiveTotal   int    `json:"event_active_total"`
	NextPlanSummary    string `json:"next_plan_summary,omitempty"`

	// 2.1.1 总体告警趋势
	DailyTrend []MDRWeeklyTrendPoint `json:"daily_trend"`

	// 2.1.2 外部攻击告警
	ExternalImpactNote string                 `json:"external_impact_note,omitempty"`
	ExternalAlertTypes []MDRAlertTypeStat     `json:"external_alert_types"`
	ExternalAttackerIP []MDRWeeklyAttackerRow `json:"external_attacker_top5"`
	ExternalTargetIP   []MDRWeeklyTargetRow   `json:"external_target_top5"`

	// 2.1.3 内部风险告警
	InternalAlertTypes []MDRAlertTypeStat      `json:"internal_alert_types"`
	InternalRiskAssets []MDRWeeklyRiskAssetRow `json:"internal_risk_assets_top5"`

	// 2.2 事件管理
	EventSummaryRows []MDRWeeklyEventOverviewRow `json:"event_summary_rows,omitempty"`
	Events           []MDREventTicket            `json:"events"`

	// 2.3 策略优化 (按需)
	PolicyOptimizations []MDRWeeklyPolicyRow `json:"policy_optimizations,omitempty"`
	PolicySummaryNote   string               `json:"policy_summary_note,omitempty"`

	// 2.4 威胁情报预警 (按需)
	ThreatIntelWarnings []MDRWeeklyIntelWarningRow `json:"threat_intel_warnings,omitempty"`
	IntelSummaryNote    string                     `json:"intel_summary_note,omitempty"`

	// 三、下一步安全运营计划
	NextPlanIntro string            `json:"next_plan_intro,omitempty"`
	NextPlanItems []string          `json:"next_plan_items,omitempty"`
	Glossary      []MDRGlossaryItem `json:"glossary,omitempty"`
}

type MDRWeeklyTrendPoint struct {
	Date  string `json:"date"`
	Count int    `json:"count"`
}

type MDRWeeklyAttackerRow struct {
	IP       string `json:"ip"`
	Location string `json:"location"`
	MainType string `json:"main_type"`
	Count    int    `json:"count"`
	Ratio    string `json:"ratio"`
}

type MDRWeeklyTargetRow struct {
	IP        string `json:"ip"`
	AssetName string `json:"asset_name"`
	MainType  string `json:"main_type"`
	Count     int    `json:"count"`
	Ratio     string `json:"ratio"`
}

type MDRWeeklyRiskAssetRow struct {
	IP        string `json:"ip"`
	AssetName string `json:"asset_name"`
	MainType  string `json:"main_type"`
	Count     int    `json:"count"`
	Ratio     string `json:"ratio"`
}

type MDRWeeklyEventOverviewRow struct {
	Date      string `json:"date"`
	EventName string `json:"event_name"`
	Asset     string `json:"asset"`
	Level     string `json:"level"`
	Status    string `json:"status"`
}

type MDRWeeklyPolicyRow struct {
	Date      string `json:"date"`
	Reason    string `json:"reason"`
	Category  string `json:"category"`
	Component string `json:"component"`
	Status    string `json:"status"`
}

type MDRWeeklyIntelWarningRow struct {
	Date      string `json:"date"`
	Title     string `json:"title"`
	Scope     string `json:"scope"`
	RiskLevel string `json:"risk_level"`
	Detail    string `json:"detail"`
}

func registerMDRWeeklyReportTool(factory *aitool.ToolFactory, fsys filesys_interface.FileSystem) error {
	return factory.RegisterTool(
		"render_mdr_weekly_report",
		aitool.WithDescription("Render a complete, self-contained AsiaInfo MDR Weekly HTML report directly from structured JSON data, and also return a ready-to-send standard Feishu Markdown notification (feishu_markdown). Matches the exact AsiaInfo Weekly Word template: cover, two-part summary card with red counts, severity donut chart, daily trend line chart, external/internal vertical bar charts, royal-blue TOP5 tables, 3-bar event tickets, policy optimizations, threat intel warnings, numbered next-step plan, and glossary."),
		aitool.WithVerboseName("Render MDR Weekly Report"),
		aitool.WithVerboseNameZh("生成亚信MDR安全运营周报"),
		aitool.WithStringParam("file",
			aitool.WithParam_Required(true),
			aitool.WithParam_Description("Output .html file path"),
		),
		aitool.WithStringParam("data-json",
			aitool.WithParam_Required(true),
			aitool.WithParam_Description(`Strict JSON matching MDRWeeklyReportData (unknown fields are rejected). Schema: {"customer_name":"","report_period":"","operator_name":"","overall_status":"良好|需关注|高风险","coverage_summary":"","total_alerts":0,"critical_alerts":0,"high_alerts":0,"medium_alerts":0,"low_alerts":0,"trend_direction":"上升趋势","external_alert_count":0,"external_main_type":"","internal_alert_count":0,"internal_main_type":"","internal_summary_tip":"","event_closed_count":0,"event_active_total":0,"next_plan_summary":"","daily_trend":[{"date":"2026/11/24","count":100}],"external_impact_note":"","external_alert_types":[{"name":"","count":10}],"external_attacker_top5":[{"ip":"","location":"","main_type":"","count":10,"ratio":"10.0%"}],"external_target_top5":[{"ip":"","asset_name":"","main_type":"","count":10,"ratio":"10.0%"}],"internal_alert_types":[{"name":"","count":10}],"internal_risk_assets_top5":[{"ip":"","asset_name":"","main_type":"","count":10,"ratio":"10.0%"}],"event_summary_rows":[{"date":"","event_name":"","asset":"","level":"","status":""}],"events":[{"title":"","event_name":"","event_level":"","source_ip":"","dest_ip":"","alert_time":"","analysis":"","suggestions":[""],"disposal_status":"","pending_actions":[{"device":"","target":"","action":"","evidence":"","impact":"","status":""}],"alerts":[{"log_name":"","log_type":"","alert_time":"","source_ip":"","source_port":"","dest_ip":"","dest_port":"","direction":"","engine":"","status":"","risk_level":"","snow_id":"","merge_count":"","end_time":"","asset_name":"","asset_type":"","org_name":"","device_id":"","kill_chain":"","attck_list":"","threat_name":"","protocol":"","security_zone":"","ioc_type":"","ioc_value":"","ioc_family":"","ioc_confidence":"","ioc_rule_id":""}]}],"policy_optimizations":[{"date":"","reason":"","category":"","component":"","status":""}],"policy_summary_note":"","threat_intel_warnings":[{"date":"","title":"","scope":"","risk_level":"","detail":""}],"intel_summary_note":"","next_plan_intro":"","next_plan_items":[""],"glossary":[{"term":"","definition":""}]}`),
		),
		aitool.WithSimpleCallback(func(params aitool.InvokeParams, stdout io.Writer, stderr io.Writer) (any, error) {
			path := strings.TrimSpace(params.GetString("file"))
			if path == "" {
				return nil, fmt.Errorf("output HTML file path is required")
			}
			ext := strings.ToLower(fsys.Ext(path))
			if ext != ".html" && ext != ".htm" {
				return nil, fmt.Errorf("output file must have .html or .htm extension")
			}
			rawJSON := strings.TrimSpace(params.GetString("data-json"))
			if rawJSON == "" {
				return nil, fmt.Errorf("data-json is required")
			}
			data, err := parseMDRWeeklyReportJSON(rawJSON)
			if err != nil {
				return nil, err
			}
			doc := renderMDRWeeklyReportHTML(data)
			if err := fsys.WriteFile(path, []byte(doc), 0644); err != nil {
				return nil, fmt.Errorf("write MDR weekly report %q: %w", path, err)
			}
			feishuMD := renderMDRWeeklyFeishuMarkdown(data)
			stdout.Write([]byte(fmt.Sprintf("AsiaInfo MDR Weekly HTML report rendered to %s (%d events). Use the returned feishu_markdown verbatim as send_im_message content when pushing to Feishu.\n", path, len(data.Events))))
			return map[string]any{
				"file":            path,
				"report_type":     "周报",
				"cover":           "applied",
				"events":          len(data.Events),
				"feishu_markdown": feishuMD,
			}, nil
		}),
	)
}

func parseMDRWeeklyReportJSON(rawJSON string) (*MDRWeeklyReportData, error) {
	dec := json.NewDecoder(strings.NewReader(rawJSON))
	dec.DisallowUnknownFields()
	var data MDRWeeklyReportData
	if err := dec.Decode(&data); err != nil {
		return nil, fmt.Errorf("parse weekly data-json (must use exact MDRWeeklyReportData schema keys): %w", err)
	}
	for i, ev := range data.Events {
		if strings.TrimSpace(ev.EventName) == "" {
			return nil, fmt.Errorf("weekly data-json validation failed: events[%d].event_name is required", i)
		}
		for j, a := range ev.Alerts {
			if strings.TrimSpace(a.LogName) == "" {
				return nil, fmt.Errorf("weekly data-json validation failed: events[%d].alerts[%d].log_name is required (do not use 'alert_name')", i, j)
			}
		}
	}
	return &data, nil
}

func renderMDRWeeklyReportHTML(data *MDRWeeklyReportData) string {
	var b strings.Builder
	period := strings.TrimSpace(data.ReportPeriod)
	if period == "" {
		period = "本统计周期"
	}

	b.WriteString("<!DOCTYPE html>\n<html lang=\"zh-CN\">\n<head>\n")
	b.WriteString("  <meta charset=\"UTF-8\">\n")
	b.WriteString("  <meta name=\"viewport\" content=\"width=device-width, initial-scale=1.0\">\n")
	b.WriteString("  <title>MDR 安全运营周报</title>\n")
	b.WriteString(mdrCoverStyleBlock())
	b.WriteString("\n</head>\n<body>\n")
	b.WriteString(mdrCoverHTML("MDR 安全运营周报", "报告日期", data.CustomerName, data.ReportPeriod, data.OperatorName))
	b.WriteString("\n<main class=\"ai-senso-mdr-body\">\n")

	// 一、安全运营总结 (two-part customer card)
	b.WriteString("  <h1 class=\"ai-senso-mdr-h1\">一、安全运营总结</h1>\n")
	b.WriteString("  <section class=\"ai-senso-mdr-weekly-card\" aria-label=\"安全运营总结\">\n")
	b.WriteString("    <div class=\"ai-senso-mdr-weekly-card-top\">\n")
	statusText, statusClass := mdrStatusBadge(data.OverallStatus)
	fmt.Fprintf(&b, "      <p class=\"ai-senso-mdr-weekly-lead\">本周期监测范围内，整体安全状况<span class=\"%s\">%s</span>。</p>\n", statusClass, html.EscapeString(statusText))

	// ● 威胁管理
	trendDir := strings.TrimRight(strings.TrimSpace(data.TrendDirection), "。.")
	if trendDir == "" {
		trendDir = "平稳趋势"
	}
	extMain := strings.TrimRight(strings.TrimSpace(data.ExternalMainType), "。.")
	if extMain == "" {
		extMain = "常规扫描探测"
	}
	intMain := strings.TrimRight(strings.TrimSpace(data.InternalMainType), "。.")
	if intMain == "" {
		intMain = "异常行为与恶意活动"
	}
	intTip := strings.TrimRight(strings.TrimSpace(data.InternalSummaryTip), "。.")
	if intTip == "" {
		intTip = "需持续排查处置"
	}
	b.WriteString("      <div class=\"ai-senso-mdr-weekly-item\">\n")
	b.WriteString("        <div class=\"ai-senso-mdr-weekly-bullet\">威胁管理</div>\n")
	fmt.Fprintf(&b, "        <p class=\"ai-senso-mdr-weekly-line\">本周期监测分析新增安全告警<span class=\"ai-senso-mdr-num-red\">%d</span>条，整体安全告警呈<strong>%s</strong>。</p>\n", data.TotalAlerts, html.EscapeString(trendDir))
	if data.ExternalAlertCount <= 0 {
		b.WriteString("        <p class=\"ai-senso-mdr-weekly-line\">1）本周期未监测到外部攻击告警（<span class=\"ai-senso-mdr-num-red\">0</span>次）。</p>\n")
	} else {
		fmt.Fprintf(&b, "        <p class=\"ai-senso-mdr-weekly-line\">1）本周期监测到外部攻击告警<span class=\"ai-senso-mdr-num-red\">%d</span>次，外部攻击类型主要为%s。</p>\n", data.ExternalAlertCount, html.EscapeString(extMain))
	}
	if data.InternalAlertCount <= 0 {
		b.WriteString("        <p class=\"ai-senso-mdr-weekly-line\">2）本周期未监测到内部威胁告警（<span class=\"ai-senso-mdr-num-red\">0</span>条）。</p>\n")
	} else {
		fmt.Fprintf(&b, "        <p class=\"ai-senso-mdr-weekly-line\">2）本周期监测到内部威胁告警<span class=\"ai-senso-mdr-num-red\">%d</span>条，内部攻击类型主要为%s，%s。</p>\n", data.InternalAlertCount, html.EscapeString(intMain), html.EscapeString(intTip))
	}
	b.WriteString("      </div>\n")

	// ● 事件管理
	eventTotal := len(data.Events)
	if len(data.EventSummaryRows) > eventTotal {
		eventTotal = len(data.EventSummaryRows)
	}
	activeTotal := data.EventActiveTotal
	if activeTotal == 0 && eventTotal > data.EventClosedCount {
		activeTotal = eventTotal - data.EventClosedCount
	}
	b.WriteString("      <div class=\"ai-senso-mdr-weekly-item\">\n")
	b.WriteString("        <div class=\"ai-senso-mdr-weekly-bullet\">事件管理</div>\n")
	fmt.Fprintf(&b, "        <p class=\"ai-senso-mdr-weekly-line\">本周期共发现安全事件<span class=\"ai-senso-mdr-num-red\">%d</span>起，已闭环中 %d 起。本周期及历史处置中安全事件 %d 起。</p>\n", eventTotal, data.EventClosedCount, activeTotal)
	b.WriteString("      </div>\n")

	// ● 策略优化
	b.WriteString("      <div class=\"ai-senso-mdr-weekly-item\">\n")
	b.WriteString("        <div class=\"ai-senso-mdr-weekly-bullet\">策略优化</div>\n")
	fmt.Fprintf(&b, "        <p class=\"ai-senso-mdr-weekly-line indent\">本周期新增<span class=\"ai-senso-mdr-num-red\">%d</span>起策略优化项，运营中心将会持续开展策略优化工作。</p>\n", len(data.PolicyOptimizations))
	b.WriteString("      </div>\n")

	// ● 威胁情报预警
	b.WriteString("      <div class=\"ai-senso-mdr-weekly-item\">\n")
	b.WriteString("        <div class=\"ai-senso-mdr-weekly-bullet\">威胁情报预警</div>\n")
	fmt.Fprintf(&b, "        <p class=\"ai-senso-mdr-weekly-line indent\">本周期新增<span class=\"ai-senso-mdr-num-red\">%d</span>起漏洞预警通告，运营中心将会持续开展漏洞预警监测同步工作。</p>\n", len(data.ThreatIntelWarnings))
	b.WriteString("      </div>\n")
	b.WriteString("    </div>\n")

	// Lower card: ● 下一步安全运营计划
	nextSummary := strings.TrimSpace(data.NextPlanSummary)
	if nextSummary == "" {
		nextSummary = "持续开展实时安全监测与预警，跟进闭环处置中安全工单。"
	}
	b.WriteString("    <div class=\"ai-senso-mdr-weekly-card-bottom\">\n")
	b.WriteString("      <div class=\"ai-senso-mdr-weekly-bullet\">下一步安全运营计划</div>\n")
	fmt.Fprintf(&b, "      <p class=\"ai-senso-mdr-weekly-line\">%s</p>\n", html.EscapeString(nextSummary))
	b.WriteString("    </div>\n")
	b.WriteString("  </section>\n\n")

	// 二、安全运营详情
	b.WriteString("  <h1 class=\"ai-senso-mdr-h1\">二、安全运营详情</h1>\n")
	b.WriteString("  <h2 class=\"ai-senso-mdr-h2\">2.1 威胁管理</h2>\n")

	// 2.1.1 总体告警趋势
	b.WriteString("  <h3 class=\"ai-senso-mdr-h3\">2.1.1 总体告警趋势</h3>\n")
	fmt.Fprintf(&b, "  <p class=\"ai-senso-mdr-para\">%s 期间，安全运营中心开展威胁监测与响应工作，共监测到安全告警 %d 条，其中超危 %d 条，高危 %d 条，中危 %d 条，低危 %d 条，具体分布如下：</p>\n",
		html.EscapeString(period), data.TotalAlerts, data.CriticalAlerts, data.HighAlerts, data.MediumAlerts, data.LowAlerts)
	sevItems := []MDRAlertTypeStat{}
	if data.CriticalAlerts > 0 {
		sevItems = append(sevItems, MDRAlertTypeStat{Name: "超危", Count: data.CriticalAlerts, Detail: fmt.Sprintf("%d 条", data.CriticalAlerts)})
	}
	if data.HighAlerts > 0 {
		sevItems = append(sevItems, MDRAlertTypeStat{Name: "高危", Count: data.HighAlerts, Detail: fmt.Sprintf("%d 条", data.HighAlerts)})
	}
	if data.MediumAlerts > 0 {
		sevItems = append(sevItems, MDRAlertTypeStat{Name: "中危", Count: data.MediumAlerts, Detail: fmt.Sprintf("%d 条", data.MediumAlerts)})
	}
	if data.LowAlerts > 0 {
		sevItems = append(sevItems, MDRAlertTypeStat{Name: "低危", Count: data.LowAlerts, Detail: fmt.Sprintf("%d 条", data.LowAlerts)})
	}
	if len(sevItems) > 0 {
		b.WriteString(renderMDRTitledDonutSVG("安全告警风险等级分布", sevItems))
	} else {
		b.WriteString("  <p class=\"ai-senso-mdr-para\">本统计周期暂无分级告警明细数据。</p>\n")
	}

	if len(data.DailyTrend) > 0 {
		fmt.Fprintf(&b, "  <p class=\"ai-senso-mdr-para\">%s 期间，整体告警呈%s，具体趋势如下：</p>\n", html.EscapeString(period), html.EscapeString(trendDir))
		b.WriteString(renderMDRWeeklyTrendLineSVG("整体告警趋势", data.DailyTrend))
	} else {
		b.WriteString("  <p class=\"ai-senso-mdr-para\">本次输入未提供逐日分桶告警数据，暂不绘制按日趋势折线图。</p>\n")
	}

	// 2.1.2 外部攻击告警
	b.WriteString("  <h3 class=\"ai-senso-mdr-h3\">2.1.2 外部攻击告警</h3>\n")
	extImpact := strings.TrimSpace(data.ExternalImpactNote)
	if extImpact == "" {
		extImpact = "暂未产生因互联网攻击者恶意攻击导致业务系统故障情况。"
	}
	fmt.Fprintf(&b, "  <p class=\"ai-senso-mdr-para\">%s 期间，安全运营中心监测到来自互联网的攻击告警 %d 条，%s</p>\n",
		html.EscapeString(period), data.ExternalAlertCount, html.EscapeString(extImpact))
	if len(data.ExternalAlertTypes) > 0 {
		b.WriteString("  <p class=\"ai-senso-mdr-para\">外部攻击告警类型分布 TOP 情况如下：</p>\n")
		b.WriteString(renderMDRVerticalBarSVG("外部攻击告警类型分布TOP5", data.ExternalAlertTypes))
	}
	if len(data.ExternalAttackerIP) > 0 {
		fmt.Fprintf(&b, "  <p class=\"ai-senso-mdr-para\">%s 期间，对发布在互联网上资产发起恶意攻击的 IP TOP%d 详情如下：</p>\n", html.EscapeString(period), len(data.ExternalAttackerIP))
		b.WriteString("  <table class=\"ai-senso-mdr-blue-table\" aria-label=\"外部攻击来源IP TOP\">\n")
		b.WriteString("    <thead><tr><th>序号</th><th>攻击 IP</th><th>归属地</th><th>主要攻击类型</th><th>告警次数</th><th>告警占比</th></tr></thead>\n    <tbody>\n")
		for i, r := range data.ExternalAttackerIP {
			fmt.Fprintf(&b, "      <tr><td>%d</td><td class=\"ai-senso-mdr-nowrap\">%s</td><td>%s</td><td>%s</td><td>%d</td><td class=\"ai-senso-mdr-nowrap\">%s</td></tr>\n",
				i+1, mdrDash(r.IP), mdrDash(r.Location), mdrDash(r.MainType), r.Count, mdrDash(r.Ratio))
		}
		b.WriteString("    </tbody>\n  </table>\n")
	}
	if len(data.ExternalTargetIP) > 0 {
		fmt.Fprintf(&b, "  <p class=\"ai-senso-mdr-para\">%s 期间的被攻击 IP TOP%d 详情如下：</p>\n", html.EscapeString(period), len(data.ExternalTargetIP))
		b.WriteString("  <table class=\"ai-senso-mdr-blue-table\" aria-label=\"被攻击 IP TOP\">\n")
		b.WriteString("    <thead><tr><th>序号</th><th>被攻击 IP</th><th>资产名称</th><th>主要受攻击类型</th><th>告警次数</th><th>告警占比</th></tr></thead>\n    <tbody>\n")
		for i, r := range data.ExternalTargetIP {
			fmt.Fprintf(&b, "      <tr><td>%d</td><td class=\"ai-senso-mdr-nowrap\">%s</td><td>%s</td><td>%s</td><td>%d</td><td class=\"ai-senso-mdr-nowrap\">%s</td></tr>\n",
				i+1, mdrDash(r.IP), mdrDash(r.AssetName), mdrDash(r.MainType), r.Count, mdrDash(r.Ratio))
		}
		b.WriteString("    </tbody>\n  </table>\n")
	}

	// 2.1.3 内部风险告警
	b.WriteString("  <h3 class=\"ai-senso-mdr-h3\">2.1.3 内部风险告警</h3>\n")
	fmt.Fprintf(&b, "  <p class=\"ai-senso-mdr-para\">%s 期间，安全运营中心监测发现内部资产触发的安全告警 %d 起，内部主要告警类型为%s。</p>\n",
		html.EscapeString(period), data.InternalAlertCount, html.EscapeString(intMain))
	if len(data.InternalAlertTypes) > 0 {
		b.WriteString("  <p class=\"ai-senso-mdr-para\">内部风险告警类型分布 TOP 情况如下：</p>\n")
		b.WriteString(renderMDRVerticalBarSVG("内部风险告警分布TOP5", data.InternalAlertTypes))
	}
	if len(data.InternalRiskAssets) > 0 {
		fmt.Fprintf(&b, "  <p class=\"ai-senso-mdr-para\">%s 期间，安全运营中心从内网资产存在的安全风险视角进行风险资产管理，按照本周期新增与内网资产相关的安全告警情况，梳理出存在内部风险的资产 TOP%d 详情如下：</p>\n", html.EscapeString(period), len(data.InternalRiskAssets))
		b.WriteString("  <table class=\"ai-senso-mdr-blue-table\" aria-label=\"内部风险资产 TOP\">\n")
		b.WriteString("    <thead><tr><th>序号</th><th>风险 IP</th><th>资产名称</th><th>主要告警类型</th><th>告警次数</th><th>告警占比</th></tr></thead>\n    <tbody>\n")
		for i, r := range data.InternalRiskAssets {
			fmt.Fprintf(&b, "      <tr><td>%d</td><td class=\"ai-senso-mdr-nowrap\">%s</td><td>%s</td><td>%s</td><td>%d</td><td class=\"ai-senso-mdr-nowrap\">%s</td></tr>\n",
				i+1, mdrDash(r.IP), mdrDash(r.AssetName), mdrDash(r.MainType), r.Count, mdrDash(r.Ratio))
		}
		b.WriteString("    </tbody>\n  </table>\n")
	}

	// 2.2 事件管理
	b.WriteString("\n  <h2 class=\"ai-senso-mdr-h2\">2.2 事件管理</h2>\n")
	b.WriteString("  <h3 class=\"ai-senso-mdr-h3\">2.2.1 事件概述</h3>\n")
	overviewRows := data.EventSummaryRows
	if len(overviewRows) == 0 && len(data.Events) > 0 {
		for _, ev := range data.Events {
			asset := strings.TrimSpace(ev.DestIP)
			if asset == "" || asset == "未提供" || asset == "无" {
				asset = strings.TrimSpace(ev.SourceIP)
			}
			st := strings.TrimSpace(ev.DisposalStatus)
			if st == "" {
				st = "待处置"
			}
			overviewRows = append(overviewRows, MDRWeeklyEventOverviewRow{
				Date:      strings.TrimSpace(ev.AlertTime),
				EventName: strings.TrimSpace(ev.EventName),
				Asset:     asset,
				Level:     strings.TrimSpace(ev.EventLevel),
				Status:    st,
			})
		}
	}
	fmt.Fprintf(&b, "  <p class=\"ai-senso-mdr-para\">%s 期间，安全运营中心共分析发现 %d 起需本地安全工程师协调处置的安全事件，其中待闭环 %d 起。请及时关注待闭环事件，根据内部安全情况对安全事件进行处置闭环。安全事件情况如下：</p>\n",
		html.EscapeString(period), len(overviewRows), activeTotal)
	if len(overviewRows) > 0 {
		b.WriteString("  <table class=\"ai-senso-mdr-blue-table\" aria-label=\"安全事件概述表\">\n")
		b.WriteString("    <thead><tr><th>序号</th><th>日期</th><th>事件名称</th><th>受影响资产</th><th>威胁等级</th><th>处置情况</th></tr></thead>\n    <tbody>\n")
		for i, r := range overviewRows {
			fmt.Fprintf(&b, "      <tr><td>%d</td><td class=\"ai-senso-mdr-nowrap\">%s</td><td class=\"left\">%s</td><td>%s</td><td class=\"ai-senso-mdr-nowrap\">%s</td><td class=\"ai-senso-mdr-nowrap\">%s</td></tr>\n",
				i+1, mdrDash(r.Date), mdrDash(r.EventName), mdrDash(r.Asset), mdrDash(r.Level), mdrDash(r.Status))
		}
		b.WriteString("    </tbody>\n  </table>\n")
	}

	b.WriteString("  <h3 class=\"ai-senso-mdr-h3\">2.2.2 事件详情</h3>\n")
	if len(data.Events) == 0 {
		b.WriteString("  <p class=\"ai-senso-mdr-para\">本统计周期未生成需本地安全工程师协同处置的安全事件工单。</p>\n")
	}
	for idx, ev := range data.Events {
		b.WriteString(renderMDREventArticle(idx+1, ev))
	}

	// 2.3 策略优化
	b.WriteString("\n  <h2 class=\"ai-senso-mdr-h2\">2.3 策略优化</h2>\n")
	if len(data.PolicyOptimizations) > 0 {
		note := strings.TrimSpace(data.PolicySummaryNote)
		if note == "" {
			note = fmt.Sprintf("%s 期间，安全运营中心根据安全告警的新增情况及安全事件的跟踪反馈，为提高安全运营工作效率，提高本地安全设备告警准确度，开展规则优化 %d 次。策略优化详情如下：", period, len(data.PolicyOptimizations))
		}
		fmt.Fprintf(&b, "  <p class=\"ai-senso-mdr-para\">%s</p>\n", html.EscapeString(note))
		b.WriteString("  <table class=\"ai-senso-mdr-blue-table\" aria-label=\"策略优化详情表\">\n")
		b.WriteString("    <thead><tr><th>序号</th><th>日期</th><th>优化原因</th><th>属性</th><th>涉及组件</th><th>状态</th></tr></thead>\n    <tbody>\n")
		for i, p := range data.PolicyOptimizations {
			fmt.Fprintf(&b, "      <tr><td>%d</td><td class=\"ai-senso-mdr-nowrap\">%s</td><td class=\"left\">%s</td><td class=\"ai-senso-mdr-nowrap\">%s</td><td class=\"ai-senso-mdr-nowrap\">%s</td><td class=\"ai-senso-mdr-nowrap\">%s</td></tr>\n",
				i+1, mdrDash(p.Date), mdrDash(p.Reason), mdrDash(p.Category), mdrDash(p.Component), mdrDash(p.Status))
		}
		b.WriteString("    </tbody>\n  </table>\n")
	} else {
		b.WriteString("  <p class=\"ai-senso-mdr-para\">本次输入未提供策略优化记录。</p>\n")
	}

	// 2.4 威胁情报预警
	b.WriteString("\n  <h2 class=\"ai-senso-mdr-h2\">2.4 威胁情报预警</h2>\n")
	if len(data.ThreatIntelWarnings) > 0 {
		note := strings.TrimSpace(data.IntelSummaryNote)
		if note == "" {
			note = fmt.Sprintf("%s 期间，安全运营中心依托威胁情报中心共享预警，共通告漏洞/情报预警 %d 次。请根据预警通告中的信息进行内部资产核对，并按照官方修复建议进行处置修复。预警详细情况如下：", period, len(data.ThreatIntelWarnings))
		}
		fmt.Fprintf(&b, "  <p class=\"ai-senso-mdr-para\">%s</p>\n", html.EscapeString(note))
		b.WriteString("  <table class=\"ai-senso-mdr-blue-table\" aria-label=\"威胁情报预警详情表\">\n")
		b.WriteString("    <thead><tr><th>序号</th><th>日期</th><th>预警通告</th><th>影响范围</th><th>风险等级</th><th>通告详情</th></tr></thead>\n    <tbody>\n")
		for i, w := range data.ThreatIntelWarnings {
			fmt.Fprintf(&b, "      <tr><td>%d</td><td class=\"ai-senso-mdr-nowrap\">%s</td><td class=\"left\">%s</td><td class=\"left\">%s</td><td class=\"ai-senso-mdr-nowrap\">%s</td><td class=\"left\">%s</td></tr>\n",
				i+1, mdrDash(w.Date), mdrDash(w.Title), mdrDash(w.Scope), mdrDash(w.RiskLevel), mdrDash(w.Detail))
		}
		b.WriteString("    </tbody>\n  </table>\n")
	} else {
		b.WriteString("  <p class=\"ai-senso-mdr-para\">本次输入未提供威胁情报预警记录。</p>\n")
	}

	// 三、下一步安全运营计划 (paragraph + numbered list matching customer template)
	b.WriteString("\n  <h1 class=\"ai-senso-mdr-h1\">三、下一步安全运营计划</h1>\n")
	planIntro := strings.TrimSpace(data.NextPlanIntro)
	if planIntro == "" {
		planIntro = fmt.Sprintf("目前单位内部整体安全情况%s，近期主要安全工作如下：", statusText)
	}
	fmt.Fprintf(&b, "  <p class=\"ai-senso-mdr-para\">%s</p>\n", html.EscapeString(planIntro))
	planItems := data.NextPlanItems
	if len(planItems) == 0 {
		planItems = []string{
			"跟进处置未闭环安全事件；",
			"持续开展安全监测响应工作；",
			"协助进行安全工单处置闭环；",
		}
	}
	b.WriteString("  <ul class=\"ai-senso-mdr-plan-list\">\n")
	for i, item := range planItems {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if len(item) >= 2 && item[0] >= '1' && item[0] <= '9' && (strings.HasPrefix(item[1:], "、") || strings.HasPrefix(item[1:], ".")) {
			fmt.Fprintf(&b, "    <li>%s</li>\n", html.EscapeString(item))
		} else {
			fmt.Fprintf(&b, "    <li>%d、%s</li>\n", i+1, html.EscapeString(item))
		}
	}
	b.WriteString("  </ul>\n")

	// 名词解释
	b.WriteString("\n  <h1 class=\"ai-senso-mdr-h1\">名词解释</h1>\n")
	glossary := data.Glossary
	if len(glossary) == 0 {
		glossary = defaultMDRGlossary()
	}
	b.WriteString("  <ul class=\"ai-senso-mdr-glossary-list\">\n")
	for _, g := range glossary {
		fmt.Fprintf(&b, "    <li>%s：%s</li>\n", html.EscapeString(g.Term), html.EscapeString(g.Definition))
	}
	b.WriteString("  </ul>\n</main>\n</body>\n</html>\n")
	return b.String()
}

func renderMDRTitledDonutSVG(title string, items []MDRAlertTypeStat) string {
	raw := renderMDRDonutSVG(items)
	if strings.TrimSpace(title) == "" {
		return raw
	}
	escaped := html.EscapeString(title)
	raw = strings.Replace(raw, `aria-label="告警类型TOP分布"`, `aria-label="`+escaped+`"`, 1)
	return strings.Replace(raw, ">告警类型TOP分布</text>", ">"+escaped+"</text>", 1)
}

func renderMDRWeeklyTrendLineSVG(title string, points []MDRWeeklyTrendPoint) string {
	maxVal := 1
	for _, p := range points {
		if p.Count > maxVal {
			maxVal = p.Count
		}
	}
	// Nice rounded ceiling for Y axis
	step := niceAxisStep(maxVal, 5)
	yMax := step * 5
	if yMax < maxVal {
		yMax = step * 6
	}

	const (
		left   = 76.0
		right  = 776.0
		top    = 58.0
		bottom = 252.0
	)
	chartW := right - left
	chartH := bottom - top

	var b strings.Builder
	b.WriteString("  <div class=\"ai-senso-mdr-chart-card\">\n")
	fmt.Fprintf(&b, "    <svg viewBox=\"0 0 820 306\" width=\"100%%\" role=\"img\" aria-label=\"%s\">\n", html.EscapeString(title))
	fmt.Fprintf(&b, "      <text x=\"410\" y=\"28\" text-anchor=\"middle\" font-size=\"17.5\" font-weight=\"700\" fill=\"#595959\">%s</text>\n", html.EscapeString(title))

	// Horizontal grid lines + Y axis ticks
	ticks := yMax / step
	for i := 0; i <= ticks; i++ {
		val := i * step
		y := bottom - (float64(val)/float64(yMax))*chartH
		stroke := "#e6e9ef"
		if i == 0 {
			stroke = "#cbd5e1"
		}
		fmt.Fprintf(&b, "      <line x1=\"%.1f\" y1=\"%.1f\" x2=\"%.1f\" y2=\"%.1f\" stroke=\"%s\" stroke-width=\"1\"/>\n", left, y, right, y, stroke)
		fmt.Fprintf(&b, "      <text x=\"%.1f\" y=\"%.1f\" text-anchor=\"end\" font-size=\"11.5\" fill=\"#666\">%d</text>\n", left-9, y+4, val)
	}
	fmt.Fprintf(&b, "      <line x1=\"%.1f\" y1=\"%.1f\" x2=\"%.1f\" y2=\"%.1f\" stroke=\"#4472c4\" stroke-width=\"1.2\"/>\n", left, top, left, bottom)

	n := len(points)
	xs := make([]float64, n)
	ys := make([]float64, n)
	var polyPts []string
	var sumX, sumY, sumXY, sumXX float64
	for i, p := range points {
		var x float64
		if n == 1 {
			x = left + chartW/2
		} else {
			x = left + (chartW/float64(n))*(float64(i)+0.5)
		}
		y := bottom - (float64(p.Count)/float64(yMax))*chartH
		xs[i] = x
		ys[i] = y
		polyPts = append(polyPts, fmt.Sprintf("%.1f,%.1f", x, y))
		fi := float64(i)
		sumX += fi
		sumY += float64(p.Count)
		sumXY += fi * float64(p.Count)
		sumXX += fi * fi
	}

	// Dotted linear regression trendline (matching customer Word chart)
	if n >= 2 {
		fn := float64(n)
		denom := fn*sumXX - sumX*sumX
		if math.Abs(denom) > 1e-6 {
			slope := (fn*sumXY - sumX*sumY) / denom
			intercept := (sumY - slope*sumX) / fn
			v0 := math.Max(0, math.Min(float64(yMax), intercept))
			v1 := math.Max(0, math.Min(float64(yMax), intercept+slope*float64(n-1)))
			ty0 := bottom - (v0/float64(yMax))*chartH
			ty1 := bottom - (v1/float64(yMax))*chartH
			fmt.Fprintf(&b, "      <line x1=\"%.1f\" y1=\"%.1f\" x2=\"%.1f\" y2=\"%.1f\" stroke=\"#4472c4\" stroke-width=\"1.8\" stroke-dasharray=\"3,4\"/>\n", xs[0], ty0, xs[n-1], ty1)
		}
	}

	fmt.Fprintf(&b, "      <polyline points=\"%s\" fill=\"none\" stroke=\"#4472c4\" stroke-width=\"2.6\"/>\n", strings.Join(polyPts, " "))
	for i, p := range points {
		labelY := ys[i] - 9
		if labelY < top+10 {
			labelY = ys[i] + 16
		}
		fmt.Fprintf(&b, "      <text x=\"%.1f\" y=\"%.1f\" text-anchor=\"middle\" font-size=\"12\" fill=\"#444\">%d</text>\n", xs[i], labelY, p.Count)
		fmt.Fprintf(&b, "      <text x=\"%.1f\" y=\"%.1f\" text-anchor=\"middle\" font-size=\"11.5\" fill=\"#666\">%s</text>\n", xs[i], bottom+22, html.EscapeString(p.Date))
	}

	b.WriteString("    </svg>\n  </div>\n")
	return b.String()
}

func renderMDRVerticalBarSVG(title string, items []MDRAlertTypeStat) string {
	limit := len(items)
	if limit > 5 {
		limit = 5
	}
	slice := items[:limit]
	maxVal := 1
	for _, it := range slice {
		if it.Count > maxVal {
			maxVal = it.Count
		}
	}
	step := niceAxisStep(maxVal, 5)
	yMax := step * 5
	if yMax < maxVal {
		yMax = step * 6
	}

	const (
		left   = 76.0
		right  = 776.0
		top    = 58.0
		bottom = 252.0
	)
	chartW := right - left
	chartH := bottom - top

	var b strings.Builder
	b.WriteString("  <div class=\"ai-senso-mdr-chart-card\">\n")
	fmt.Fprintf(&b, "    <svg viewBox=\"0 0 820 306\" width=\"100%%\" role=\"img\" aria-label=\"%s\">\n", html.EscapeString(title))
	fmt.Fprintf(&b, "      <text x=\"410\" y=\"28\" text-anchor=\"middle\" font-size=\"17.5\" font-weight=\"700\" fill=\"#595959\">%s</text>\n", html.EscapeString(title))

	ticks := yMax / step
	for i := 0; i <= ticks; i++ {
		val := i * step
		y := bottom - (float64(val)/float64(yMax))*chartH
		stroke := "#e6e9ef"
		if i == 0 {
			stroke = "#cbd5e1"
		}
		fmt.Fprintf(&b, "      <line x1=\"%.1f\" y1=\"%.1f\" x2=\"%.1f\" y2=\"%.1f\" stroke=\"%s\" stroke-width=\"1\"/>\n", left, y, right, y, stroke)
		fmt.Fprintf(&b, "      <text x=\"%.1f\" y=\"%.1f\" text-anchor=\"end\" font-size=\"11.5\" fill=\"#666\">%d</text>\n", left-9, y+4, val)
	}

	slotW := chartW / float64(limit)
	barW := math.Min(54.0, slotW*0.42)
	for i, it := range slice {
		cx := left + slotW*(float64(i)+0.5)
		bh := (float64(it.Count) / float64(yMax)) * chartH
		if it.Count > 0 && bh < 3 {
			bh = 3
		}
		by := bottom - bh
		fmt.Fprintf(&b, "      <rect x=\"%.1f\" y=\"%.1f\" width=\"%.1f\" height=\"%.1f\" fill=\"#4472c4\"/>\n", cx-barW/2, by, barW, bh)
		fmt.Fprintf(&b, "      <text x=\"%.1f\" y=\"%.1f\" text-anchor=\"middle\" font-size=\"12.5\" fill=\"#444\">%d</text>\n", cx, by-8, it.Count)
		label := it.Name
		if len([]rune(label)) > 10 {
			label = string([]rune(label)[:10]) + "…"
		}
		fmt.Fprintf(&b, "      <text x=\"%.1f\" y=\"%.1f\" text-anchor=\"middle\" font-size=\"12\" fill=\"#595959\">%s</text>\n", cx, bottom+22, html.EscapeString(label))
	}

	b.WriteString("    </svg>\n  </div>\n")
	return b.String()
}

func niceAxisStep(maxVal, targetTicks int) int {
	if maxVal <= 0 {
		return 1
	}
	raw := float64(maxVal) / float64(targetTicks)
	pow10 := math.Pow(10, math.Floor(math.Log10(raw)))
	norm := raw / pow10
	var mult float64
	switch {
	case norm <= 1:
		mult = 1
	case norm <= 2:
		mult = 2
	case norm <= 5:
		mult = 5
	default:
		mult = 10
	}
	step := int(math.Ceil(mult * pow10))
	if step < 1 {
		step = 1
	}
	return step
}

func renderMDRWeeklyFeishuMarkdown(data *MDRWeeklyReportData) string {
	dailyLike := &MDRDailyReportData{
		ReportPeriod:    data.ReportPeriod,
		CoverageSummary: data.CoverageSummary,
		Events:          data.Events,
	}
	if strings.TrimSpace(dailyLike.CoverageSummary) == "" {
		dailyLike.CoverageSummary = fmt.Sprintf("本周期累计监测安全告警 %d 条（超危 %d、高危 %d、中危 %d、低危 %d），外部攻击 %d 次，内部风险 %d 条",
			data.TotalAlerts, data.CriticalAlerts, data.HighAlerts, data.MediumAlerts, data.LowAlerts, data.ExternalAlertCount, data.InternalAlertCount)
	}
	md := renderMDRFeishuMarkdown(dailyLike)
	return strings.Replace(md, "安全运营事件通告（日报）", "安全运营事件通告（周报）", 1)
}
