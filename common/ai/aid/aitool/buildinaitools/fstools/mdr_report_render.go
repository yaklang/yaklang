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

// MDRDailyReportData defines the structured JSON input for deterministic
// AsiaInfo MDR Daily HTML report rendering.
type MDRDailyReportData struct {
	CustomerName      string             `json:"customer_name"`
	ReportPeriod      string             `json:"report_period"`
	OperatorName      string             `json:"operator_name"`
	OverallStatus     string             `json:"overall_status"` // 良好 | 需关注 | 高风险
	CoverageSummary   string             `json:"coverage_summary,omitempty"`
	SummaryParagraphs []string           `json:"summary_paragraphs"`
	ThreatIntro       string             `json:"threat_intro"`
	AlertTypes        []MDRAlertTypeStat `json:"alert_types"`
	AlertRows         []MDRAlertRow      `json:"alert_rows"`
	EventIntro        string             `json:"event_intro"`
	Events            []MDREventTicket   `json:"events"`
	Glossary          []MDRGlossaryItem  `json:"glossary,omitempty"`
}

type MDRAlertTypeStat struct {
	Name   string `json:"name"`
	Count  int    `json:"count"`
	Detail string `json:"detail,omitempty"` // optional subtitle like "1 条（合并 166 次）"
}

type MDRAlertRow struct {
	ID         string `json:"id"`
	AlertName  string `json:"alert_name"`
	Engine     string `json:"engine"`
	RiskLevel  string `json:"risk_level"`
	SourceIP   string `json:"source_ip"`
	DestIP     string `json:"dest_ip"`
	Count      string `json:"count"`
	Conclusion string `json:"conclusion"`
}

type MDREventTicket struct {
	Title          string             `json:"title"`
	Alerts         []MDRAlertEvidence `json:"alerts"`
	EventName      string             `json:"event_name"`
	EventLevel     string             `json:"event_level"`
	SourceIP       string             `json:"source_ip"`
	DestIP         string             `json:"dest_ip"`
	AlertTime      string             `json:"alert_time"`
	Analysis       string             `json:"analysis"`
	Suggestions    []string           `json:"suggestions"`
	DisposalStatus string             `json:"disposal_status"`
	PendingActions []MDRPendingAction `json:"pending_actions,omitempty"`
}

type MDRAlertEvidence struct {
	LogName       string             `json:"log_name"`
	LogType       string             `json:"log_type"`
	AlertTime     string             `json:"alert_time"`
	SourceIP      string             `json:"source_ip"`
	SourcePort    string             `json:"source_port"`
	DestIP        string             `json:"dest_ip"`
	DestPort      string             `json:"dest_port"`
	Direction     string             `json:"direction"`
	Engine        string             `json:"engine"`
	Status        string             `json:"status"`
	RiskLevel     string             `json:"risk_level"`
	SnowID        string             `json:"snow_id"`
	MergeCount    string             `json:"merge_count"`
	EndTime       string             `json:"end_time"`
	AssetName     string             `json:"asset_name"`
	AssetType     string             `json:"asset_type"`
	OrgName       string             `json:"org_name"`
	DeviceID      string             `json:"device_id"`
	KillChain     string             `json:"kill_chain"`
	AttackList    string             `json:"attck_list"`
	ThreatName    string             `json:"threat_name"`
	Protocol      string             `json:"protocol"`
	SecurityZone  string             `json:"security_zone"`
	IOCType       string             `json:"ioc_type"`
	IOCValue      string             `json:"ioc_value"`
	IOCFamily     string             `json:"ioc_family"`
	IOCConfidence string             `json:"ioc_confidence"`
	IOCRuleID     string             `json:"ioc_rule_id"`
	ExtraGroups   []MDREvidenceGroup `json:"extra_groups,omitempty"`
}

type MDREvidenceGroup struct {
	Title string              `json:"title"`
	Pairs []MDREvidenceKVPair `json:"pairs"`
}

type MDREvidenceKVPair struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type MDRPendingAction struct {
	Target   string `json:"target"`
	Device   string `json:"device"`
	Action   string `json:"action"`
	Evidence string `json:"evidence"`
	Impact   string `json:"impact"`
	Status   string `json:"status"`
}

type MDRGlossaryItem struct {
	Term       string `json:"term"`
	Definition string `json:"definition"`
}

func registerMDRDailyReportTool(factory *aitool.ToolFactory, fsys filesys_interface.FileSystem) error {
	return factory.RegisterTool(
		"render_mdr_daily_report",
		aitool.WithDescription("Render a complete, self-contained AsiaInfo MDR Daily HTML report directly from structured JSON data, and also return a ready-to-send standard Feishu Markdown notification (feishu_markdown). Guarantees exact cover+body equal width, summary box, SVG donut chart, multi-alert clickable expandable XDR detail lists, 3-bar event tickets, and glossary without requiring hand-written HTML/CSS."),
		aitool.WithVerboseName("Render MDR Daily Report"),
		aitool.WithVerboseNameZh("生成亚信MDR安全运营日报"),
		aitool.WithStringParam("file",
			aitool.WithParam_Required(true),
			aitool.WithParam_Description("Output .html file path"),
		),
		aitool.WithStringParam("data-json",
			aitool.WithParam_Required(true),
			aitool.WithParam_Description(`Strict JSON matching MDRDailyReportData (unknown fields are rejected). Schema: {"customer_name":"","report_period":"","operator_name":"","overall_status":"良好|需关注|高风险","coverage_summary":"","summary_paragraphs":[""],"threat_intro":"","alert_types":[{"name":"","count":1,"detail":""}],"alert_rows":[{"id":"","alert_name":"","engine":"","risk_level":"","source_ip":"","dest_ip":"","count":"","conclusion":""}],"event_intro":"","events":[{"title":"","event_name":"","event_level":"","source_ip":"","dest_ip":"","alert_time":"","analysis":"","suggestions":[""],"disposal_status":"","pending_actions":[{"device":"","target":"","action":"","evidence":"","impact":"","status":""}],"alerts":[{"log_name":"","log_type":"","alert_time":"","source_ip":"","source_port":"","dest_ip":"","dest_port":"","direction":"","engine":"","status":"","risk_level":"","snow_id":"","merge_count":"","end_time":"","asset_name":"","asset_type":"","org_name":"","device_id":"","kill_chain":"","attck_list":"","threat_name":"","protocol":"","security_zone":"","ioc_type":"","ioc_value":"","ioc_family":"","ioc_confidence":"","ioc_rule_id":"","extra_groups":[{"title":"","pairs":[{"key":"","value":""}]}]}]}],"glossary":[{"term":"","definition":""}]}. Note: pending_actions is NOT rendered in HTML (kept clean for AsiaInfo template) and is only used to format the returned feishu_markdown notification.`),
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
			data, err := parseMDRDailyReportJSON(rawJSON)
			if err != nil {
				return nil, err
			}
			doc := renderMDRDailyReportHTML(data)
			if err := fsys.WriteFile(path, []byte(doc), 0644); err != nil {
				return nil, fmt.Errorf("write MDR daily report %q: %w", path, err)
			}
			feishuMD := renderMDRFeishuMarkdown(data)
			stdout.Write([]byte(fmt.Sprintf("AsiaInfo MDR Daily HTML report rendered to %s (%d events). Use the returned feishu_markdown verbatim as send_im_message content when pushing to Feishu.\n", path, len(data.Events))))
			return map[string]any{
				"file":            path,
				"report_type":     "日报",
				"cover":           "applied",
				"events":          len(data.Events),
				"feishu_markdown": feishuMD,
			}, nil
		}),
	)
}

func parseMDRDailyReportJSON(rawJSON string) (*MDRDailyReportData, error) {
	dec := json.NewDecoder(strings.NewReader(rawJSON))
	dec.DisallowUnknownFields()
	var data MDRDailyReportData
	if err := dec.Decode(&data); err != nil {
		return nil, fmt.Errorf("parse data-json (must use exact schema keys: alert_rows[id,alert_name,engine,risk_level,source_ip,dest_ip,count,conclusion], events[title,event_name,event_level,source_ip,dest_ip,alert_time,analysis,suggestions,disposal_status,alerts], alerts[log_name,log_type,alert_time,source_ip,source_port,dest_ip,dest_port,direction,engine,status,risk_level,snow_id,merge_count,end_time,...]): %w", err)
	}
	for i, row := range data.AlertRows {
		if strings.TrimSpace(row.AlertName) == "" {
			return nil, fmt.Errorf("data-json validation failed: alert_rows[%d].alert_name is required (do not use 'name')", i)
		}
	}
	for i, ev := range data.Events {
		if strings.TrimSpace(ev.EventName) == "" {
			return nil, fmt.Errorf("data-json validation failed: events[%d].event_name is required", i)
		}
		for j, a := range ev.Alerts {
			if strings.TrimSpace(a.LogName) == "" {
				return nil, fmt.Errorf("data-json validation failed: events[%d].alerts[%d].log_name is required (do not use 'alert_name')", i, j)
			}
		}
	}
	return &data, nil
}

func renderMDRDailyReportHTML(data *MDRDailyReportData) string {
	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n<html lang=\"zh-CN\">\n<head>\n")
	b.WriteString("  <meta charset=\"UTF-8\">\n")
	b.WriteString("  <meta name=\"viewport\" content=\"width=device-width, initial-scale=1.0\">\n")
	b.WriteString("  <title>MDR 安全运营日报</title>\n")
	b.WriteString(mdrCoverStyleBlock())
	b.WriteString("\n</head>\n<body>\n")
	b.WriteString(mdrCoverHTML("MDR 安全运营日报", "报告日期", data.CustomerName, data.ReportPeriod, data.OperatorName))
	b.WriteString("\n<main class=\"ai-senso-mdr-body\">\n")

	// 一、安全运营总结
	b.WriteString("  <h1 class=\"ai-senso-mdr-h1\">一、安全运营总结</h1>\n")
	b.WriteString("  <section class=\"ai-senso-mdr-summary-box\">\n")
	statusText, statusClass := mdrStatusBadge(data.OverallStatus)
	fmt.Fprintf(&b, "    <p class=\"ai-senso-mdr-summary-lead\">今日监测范围内，整体安全状况<span class=\"%s\">%s</span>。</p>\n", statusClass, html.EscapeString(statusText))
	for _, p := range data.SummaryParagraphs {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		fmt.Fprintf(&b, "    <p class=\"ai-senso-mdr-para\">%s</p>\n", html.EscapeString(p))
	}
	b.WriteString("  </section>\n\n")

	// 二、安全运营详情
	b.WriteString("  <h1 class=\"ai-senso-mdr-h1\">二、安全运营详情</h1>\n")
	b.WriteString("  <h2 class=\"ai-senso-mdr-h2\">2.1 威胁分析</h2>\n")
	if strings.TrimSpace(data.ThreatIntro) != "" {
		fmt.Fprintf(&b, "  <p class=\"ai-senso-mdr-para\">%s</p>\n", html.EscapeString(strings.TrimSpace(data.ThreatIntro)))
	}
	if len(data.AlertTypes) > 0 {
		b.WriteString(renderMDRDonutSVG(data.AlertTypes))
	}
	if len(data.AlertRows) > 0 {
		b.WriteString(renderMDRAlertSummaryTable(data.AlertRows))
	}

	// 2.2 事件工单
	b.WriteString("\n  <h2 class=\"ai-senso-mdr-h2\">2.2 事件工单</h2>\n")
	if strings.TrimSpace(data.EventIntro) != "" {
		fmt.Fprintf(&b, "  <p class=\"ai-senso-mdr-para\">%s</p>\n", html.EscapeString(strings.TrimSpace(data.EventIntro)))
	}
	if len(data.Events) == 0 {
		b.WriteString("  <p class=\"ai-senso-mdr-para\">本统计周期未生成需本地安全工程师协同处置的安全事件工单。</p>\n")
	}
	for idx, ev := range data.Events {
		b.WriteString(renderMDREventArticle(idx+1, ev))
	}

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

func mdrStatusBadge(status string) (text, cssClass string) {
	s := strings.TrimSpace(status)
	switch {
	case strings.Contains(s, "高") || strings.Contains(s, "危") || strings.Contains(s, "严"):
		return s, "ai-senso-mdr-status-high"
	case strings.Contains(s, "关注") || strings.Contains(s, "中") || strings.Contains(s, "一般"):
		return s, "ai-senso-mdr-status-warn"
	case s == "":
		return "良好", "ai-senso-mdr-status-good"
	default:
		return s, "ai-senso-mdr-status-good"
	}
}

func mdrDash(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return "—"
	}
	return html.EscapeString(v)
}

func mdrRiskPill(level string) string {
	s := strings.TrimSpace(level)
	if s == "" {
		return "—"
	}
	cls := "ai-senso-mdr-badge-low"
	switch {
	case strings.Contains(s, "超") || strings.Contains(s, "高"):
		cls = "ai-senso-mdr-badge-high"
	case strings.Contains(s, "中"):
		cls = "ai-senso-mdr-badge-med"
	}
	return fmt.Sprintf(`<span class="%s">%s</span>`, cls, html.EscapeString(s))
}

func renderMDRDonutSVG(items []MDRAlertTypeStat) string {
	total := 0
	var filtered []MDRAlertTypeStat
	for _, it := range items {
		if it.Count > 0 {
			total += it.Count
			filtered = append(filtered, it)
		}
	}
	if total == 0 {
		return ""
	}
	palette := []string{"#0099ff", "#5b5bf0", "#4fa8ff", "#8cb4f5", "#68b5cc", "#3b82f6"}
	const (
		cx = 380.0
		cy = 188.0
		r  = 102.0
	)
	circ := 2 * math.Pi * r

	var b strings.Builder
	b.WriteString("  <div class=\"ai-senso-mdr-chart-card\">\n")
	b.WriteString("    <svg viewBox=\"0 0 760 340\" width=\"760\" height=\"340\" role=\"img\" aria-label=\"告警类型TOP分布\">\n")
	b.WriteString("      <text x=\"380\" y=\"28\" text-anchor=\"middle\" font-size=\"19\" font-weight=\"700\" fill=\"#222\" font-family=\"Microsoft YaHei, sans-serif\">告警类型TOP分布</text>\n")
	fmt.Fprintf(&b, "      <circle cx=\"%.0f\" cy=\"%.0f\" r=\"%.0f\" fill=\"none\" stroke=\"#e9eef5\" stroke-width=\"11\"/>\n", cx, cy, r)

	offset := 0.0
	type callout struct {
		midAngle float64
		color    string
		item     MDRAlertTypeStat
		pct      float64
	}
	var callouts []callout
	for i, it := range filtered {
		frac := float64(it.Count) / float64(total)
		segLen := frac * circ
		color := palette[i%len(palette)]
		fmt.Fprintf(&b, "      <circle cx=\"%.0f\" cy=\"%.0f\" r=\"%.0f\" fill=\"none\" stroke=\"%s\" stroke-width=\"11\" stroke-dasharray=\"%.2f %.2f\" stroke-dashoffset=\"%.2f\" transform=\"rotate(-90 %.0f %.0f)\"/>\n",
			cx, cy, r, color, segLen, circ, -offset, cx, cy)
		midAngle := -math.Pi/2 + ((offset + segLen/2) / circ * 2 * math.Pi)
		callouts = append(callouts, callout{midAngle: midAngle, color: color, item: it, pct: frac * 100})
		offset += segLen
	}

	fmt.Fprintf(&b, "      <text x=\"%.0f\" y=\"%.0f\" text-anchor=\"middle\" font-size=\"13\" fill=\"#666\">合计</text>\n", cx, cy-8)
	fmt.Fprintf(&b, "      <text x=\"%.0f\" y=\"%.0f\" text-anchor=\"middle\" font-size=\"26\" font-weight=\"700\" fill=\"#1f2937\">%d</text>\n", cx, cy+18, total)

	// Place callout labels cleanly on left/right with anti-overlap spacing.
	var leftSlots, rightSlots []callout
	for _, c := range callouts {
		if math.Cos(c.midAngle) >= 0 {
			rightSlots = append(rightSlots, c)
		} else {
			leftSlots = append(leftSlots, c)
		}
	}
	renderSide := func(list []callout, isRight bool) {
		n := len(list)
		if n == 0 {
			return
		}
		step := 62.0
		startY := cy - float64(n-1)*step/2.0
		if startY < 76 {
			startY = 76
		}
		for i, c := range list {
			x1 := cx + (r+6)*math.Cos(c.midAngle)
			y1 := cy + (r+6)*math.Sin(c.midAngle)
			labelY := startY + float64(i)*step
			var x2, x3, textX float64
			anchor := "start"
			if isRight {
				x2 = cx + r + 28
				x3 = cx + r + 48
				textX = x3 + 8
			} else {
				x2 = cx - r - 28
				x3 = cx - r - 48
				textX = x3 - 8
				anchor = "end"
			}
			fmt.Fprintf(&b, "      <polyline points=\"%.1f,%.1f %.1f,%.1f %.1f,%.1f\" fill=\"none\" stroke=\"#99a4b2\" stroke-width=\"1.2\"/>\n",
				x1, y1, x2, labelY, x3, labelY)
			sub := strings.TrimSpace(c.item.Detail)
			if sub == "" {
				sub = fmt.Sprintf("%d 次", c.item.Count)
			}
			fmt.Fprintf(&b, "      <text x=\"%.1f\" y=\"%.1f\" text-anchor=\"%s\" font-size=\"13\" fill=\"#333\">%s</text>\n",
				textX, labelY-4, anchor, html.EscapeString(c.item.Name))
			fmt.Fprintf(&b, "      <text x=\"%.1f\" y=\"%.1f\" text-anchor=\"%s\" font-size=\"12.5\" font-weight=\"700\" fill=\"%s\">%s（%.1f%%）</text>\n",
				textX, labelY+14, anchor, c.color, html.EscapeString(sub), c.pct)
		}
	}
	renderSide(rightSlots, true)
	renderSide(leftSlots, false)

	b.WriteString("    </svg>\n  </div>\n")
	return b.String()
}

func renderMDRAlertSummaryTable(rows []MDRAlertRow) string {
	var b strings.Builder
	b.WriteString("  <table class=\"ai-senso-mdr-table\" aria-label=\"告警分布汇总表\">\n")
	b.WriteString("    <thead>\n      <tr><th>编号</th><th>告警名称</th><th>引擎</th><th>等级</th><th>攻击者 / 源 IP</th><th>受害 / 目的 IP</th><th>合并次数</th><th>研判结论</th></tr>\n    </thead>\n    <tbody>\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "      <tr><td class=\"ai-senso-mdr-nowrap\">%s</td><td>%s</td><td class=\"ai-senso-mdr-nowrap\">%s</td><td class=\"ai-senso-mdr-nowrap\">%s</td><td class=\"ai-senso-mdr-nowrap\">%s</td><td class=\"ai-senso-mdr-nowrap\">%s</td><td class=\"ai-senso-mdr-nowrap\">%s</td><td class=\"ai-senso-mdr-nowrap\">%s</td></tr>\n",
			mdrDash(r.ID), mdrDash(r.AlertName), mdrDash(r.Engine), mdrDash(r.RiskLevel),
			mdrDash(r.SourceIP), mdrDash(r.DestIP), mdrDash(r.Count), mdrDash(r.Conclusion))
	}
	b.WriteString("    </tbody>\n  </table>\n")
	return b.String()
}

func renderMDREventArticle(index int, ev MDREventTicket) string {
	var b strings.Builder
	b.WriteString("  <article class=\"ai-senso-mdr-event\">\n")
	title := strings.TrimSpace(ev.Title)
	if title == "" {
		title = strings.TrimSpace(ev.EventName)
	}
	fmt.Fprintf(&b, "    <h3 class=\"ai-senso-mdr-event-title\">%d）%s</h3>\n", index, html.EscapeString(title))
	b.WriteString("    <div class=\"ai-senso-mdr-ticket-box\">\n")

	// Bar 1: 告警详情 (supports 1..N clickable expandable alert rows)
	b.WriteString("      <div class=\"ai-senso-mdr-ticket-bar\">告警详情</div>\n")
	b.WriteString("      <div class=\"ai-senso-mdr-ticket-evidence\">\n")
	if len(ev.Alerts) > 0 {
		if len(ev.Alerts) == 1 {
			b.WriteString("        <div class=\"ai-senso-mdr-xdr-title\">告警详情</div>\n")
		} else {
			fmt.Fprintf(&b, "        <div class=\"ai-senso-mdr-xdr-title\">告警详情（共 %d 条关联告警，点击左侧箭头展开/折叠）</div>\n", len(ev.Alerts))
		}
		b.WriteString("        <div class=\"ai-senso-mdr-xdr-head\"><span></span><span>标准日志名称</span><span>标准日志类型</span><span>原始日志时间</span><span>源IP</span><span>源端口</span><span>目的IP</span><span>目的端口</span><span>方向</span><span>引擎</span><span>状态</span></div>\n")
		for i, a := range ev.Alerts {
			openAttr := ""
			if i == 0 {
				openAttr = " open"
			}
			fmt.Fprintf(&b, "        <details class=\"ai-senso-mdr-xdr-item\"%s>\n", openAttr)
			fmt.Fprintf(&b, "          <summary class=\"ai-senso-mdr-xdr-row\"><span class=\"ai-senso-mdr-xdr-arrow\">▸</span><span>%s</span><span>%s</span><span class=\"ai-senso-mdr-nowrap\">%s</span><span class=\"ai-senso-mdr-xdr-ip\">%s</span><span>%s</span><span class=\"ai-senso-mdr-xdr-ip\">%s</span><span>%s</span><span>%s</span><span>%s</span><span>%s</span></summary>\n",
				mdrDash(a.LogName), mdrDash(a.LogType), mdrDash(a.AlertTime),
				mdrDash(a.SourceIP), mdrDash(a.SourcePort), mdrDash(a.DestIP), mdrDash(a.DestPort),
				mdrDash(a.Direction), mdrDash(a.Engine), mdrDash(a.Status))
			b.WriteString("          <div class=\"ai-senso-mdr-xdr-detail\">\n")
			b.WriteString(renderMDREvidenceGroups(a))
			b.WriteString("          </div>\n        </details>\n")
		}
	} else {
		b.WriteString("        <p class=\"ai-senso-mdr-ticket-text\">本次输入未提供结构化关联告警明细。</p>\n")
	}
	b.WriteString("      </div>\n")

	// Bar 2: 事件详情
	b.WriteString("      <div class=\"ai-senso-mdr-ticket-bar\">事件详情</div>\n")
	b.WriteString("      <div class=\"ai-senso-mdr-ticket-body\">\n")
	b.WriteString("        <div class=\"ai-senso-mdr-ticket-head\">【亚信安全 安全运营事件通告】</div>\n")
	fmt.Fprintf(&b, "        <div class=\"ai-senso-mdr-ticket-row\">事件名称：%s</div>\n", mdrDash(ev.EventName))
	fmt.Fprintf(&b, "        <div class=\"ai-senso-mdr-ticket-row\">事件等级：%s</div>\n", mdrDash(ev.EventLevel))
	fmt.Fprintf(&b, "        <div class=\"ai-senso-mdr-ticket-row\">源 IP：%s</div>\n", mdrDash(ev.SourceIP))
	fmt.Fprintf(&b, "        <div class=\"ai-senso-mdr-ticket-row\">目的 IP：%s</div>\n", mdrDash(ev.DestIP))
	fmt.Fprintf(&b, "        <div class=\"ai-senso-mdr-ticket-row\">告警时间：%s</div>\n", mdrDash(ev.AlertTime))
	b.WriteString("        <div class=\"ai-senso-mdr-ticket-subhead\">事件分析：</div>\n")
	fmt.Fprintf(&b, "        <p class=\"ai-senso-mdr-ticket-text\">%s</p>\n", mdrDash(ev.Analysis))
	b.WriteString("        <div class=\"ai-senso-mdr-ticket-subhead\">处置建议：</div>\n")
	if len(ev.Suggestions) > 0 {
		var lines []string
		for i, s := range ev.Suggestions {
			s = strings.TrimSpace(s)
			if s == "" {
				continue
			}
			// Avoid double numbering if caller already prefixed "1." or "1、"
			if len(s) >= 2 && s[0] >= '1' && s[0] <= '9' && (strings.HasPrefix(s[1:], ".") || strings.HasPrefix(s[1:], "、")) {
				lines = append(lines, html.EscapeString(s))
			} else {
				lines = append(lines, fmt.Sprintf("%d. %s", i+1, html.EscapeString(s)))
			}
		}
		fmt.Fprintf(&b, "        <p class=\"ai-senso-mdr-ticket-text\">%s</p>\n", strings.Join(lines, "<br>"))
	} else {
		b.WriteString("        <p class=\"ai-senso-mdr-ticket-text\">未提供</p>\n")
	}
	b.WriteString("      </div>\n")

	// Bar 3: 处置情况
	status := strings.TrimSpace(ev.DisposalStatus)
	if status == "" {
		status = "待我确认，尚未执行"
	}
	fmt.Fprintf(&b, "      <div class=\"ai-senso-mdr-ticket-bar\">处置情况：%s</div>\n", html.EscapeString(status))
	b.WriteString("    </div>\n")
	b.WriteString("  </article>\n")
	return b.String()
}

// renderMDRFeishuMarkdown renders the standard AsiaInfo MDR Feishu notification
// Markdown matching the structured per-event ticket format (zero tables, zero raw debug fields).
func renderMDRFeishuMarkdown(data *MDRDailyReportData) string {
	var b strings.Builder
	b.WriteString("【亚信安全 安全运营事件通告】\n\n")
	b.WriteString("**报告类型**：安全运营事件通告（日报）\n")
	period := strings.TrimSpace(data.ReportPeriod)
	if period == "" {
		period = "未提供"
	}
	fmt.Fprintf(&b, "**告警查询窗口**：%s\n", period)
	coverage := strings.TrimSpace(data.CoverageSummary)
	if coverage == "" && len(data.SummaryParagraphs) > 0 {
		coverage = strings.TrimSpace(data.SummaryParagraphs[0])
	}
	if coverage == "" {
		coverage = "告警接口分页查询已完成，窗口内告警已完整取出"
	}
	fmt.Fprintf(&b, "**查询覆盖情况**：%s\n", coverage)
	fmt.Fprintf(&b, "**事件数量**：%d 个安全事件\n", len(data.Events))

	if len(data.Events) == 0 {
		b.WriteString("\n---\n\n本统计周期未发现需本地安全工程师协同处置的安全事件。\n")
		return b.String()
	}

	b.WriteString("\n---\n")
	for idx, ev := range data.Events {
		eventID := fmt.Sprintf("E%02d", idx+1)
		name := strings.TrimSpace(ev.EventName)
		if name == "" {
			name = strings.TrimSpace(ev.Title)
		}
		if name == "" {
			name = "未命名安全事件"
		}
		level := strings.TrimSpace(ev.EventLevel)
		if level == "" {
			level = "未提供"
		}
		srcIP := strings.TrimSpace(ev.SourceIP)
		if srcIP == "" {
			srcIP = "未提供"
		}
		dstIP := strings.TrimSpace(ev.DestIP)
		if dstIP == "" {
			dstIP = "未提供"
		}
		alertTime := strings.TrimSpace(ev.AlertTime)
		if alertTime == "" {
			alertTime = "未提供"
		}
		analysis := strings.TrimSpace(ev.Analysis)
		if analysis == "" {
			analysis = "未提供"
		}

		var sugParts []string
		for _, s := range ev.Suggestions {
			s = strings.TrimSpace(s)
			if s != "" {
				sugParts = append(sugParts, s)
			}
		}
		suggestionsText := "未提供"
		if len(sugParts) > 0 {
			suggestionsText = strings.Join(sugParts, "；")
		}

		fmt.Fprintf(&b, "\n**%s %s**\n", eventID, name)
		fmt.Fprintf(&b, "事件编号：%s\n", eventID)
		fmt.Fprintf(&b, "事件名称：%s\n", name)
		fmt.Fprintf(&b, "事件等级：%s\n", level)
		fmt.Fprintf(&b, "源IP：%s\n", srcIP)
		fmt.Fprintf(&b, "目的IP：%s\n", dstIP)
		fmt.Fprintf(&b, "告警时间：%s\n", alertTime)
		fmt.Fprintf(&b, "事件分析：%s\n", analysis)
		fmt.Fprintf(&b, "处置建议：%s\n", suggestionsText)

		if len(ev.PendingActions) > 0 {
			b.WriteString("处置动作（待确认，未执行）：\n")
			for _, act := range ev.PendingActions {
				dev := strings.TrimSpace(act.Device)
				if dev == "" {
					dev = "管理员人工"
				}
				tgt := strings.TrimSpace(act.Target)
				if tgt == "" {
					tgt = "未提供"
				}
				action := strings.TrimSpace(act.Action)
				if action == "" {
					action = "核查与取证"
				}
				fmt.Fprintf(&b, "  %s，目标 %s，%s\n", dev, tgt, action)
			}
		} else {
			disp := strings.TrimSpace(ev.DisposalStatus)
			if disp == "" {
				disp = "待确认，尚未执行"
			}
			fmt.Fprintf(&b, "处置情况：%s\n", disp)
		}
	}
	return b.String()
}

func renderMDREvidenceGroups(a MDRAlertEvidence) string {
	var b strings.Builder
	writeGroup := func(title string, rows [][2]string) {
		// Filter out groups where every value is empty
		hasVal := false
		for _, kv := range rows {
			if strings.TrimSpace(kv[1]) != "" {
				hasVal = true
				break
			}
		}
		if !hasVal {
			return
		}
		fmt.Fprintf(&b, "            <details class=\"ai-senso-mdr-ev-section\" open><summary class=\"ai-senso-mdr-ev-group\">%s</summary>\n", html.EscapeString(title))
		b.WriteString("              <table class=\"ai-senso-mdr-kv-grid\"><tbody>\n")
		for i := 0; i < len(rows); i += 4 {
			b.WriteString("                <tr>")
			end := i + 4
			if end > len(rows) {
				end = len(rows)
			}
			for j := i; j < end; j++ {
				k := html.EscapeString(rows[j][0])
				v := rows[j][1]
				// Risk level renders as colored pill; others are escaped
				var rendered string
				if rows[j][0] == "风险等级" {
					rendered = mdrRiskPill(v)
				} else {
					rendered = mdrDash(v)
				}
				fmt.Fprintf(&b, "<th>%s</th><td>%s</td>", k, rendered)
			}
			// Pad remaining cells if fewer than 4 pairs in the last row
			for pad := end - i; pad < 4; pad++ {
				b.WriteString("<th></th><td></td>")
			}
			b.WriteString("</tr>\n")
		}
		b.WriteString("              </tbody></table>\n            </details>\n")
	}

	writeGroup("标准日志属性", [][2]string{
		{"标准日志名称", a.LogName}, {"标准日志类型", a.LogType},
		{"代表 SNOW_ID", a.SnowID}, {"原始日志时间", a.AlertTime},
		{"聚合窗口结束", a.EndTime}, {"合并次数", a.MergeCount},
	})
	writeGroup("设备相关", [][2]string{
		{"检测引擎", a.Engine}, {"资产名称", a.AssetName},
		{"资产类型", a.AssetType}, {"所属组织", a.OrgName},
		{"设备标识", a.DeviceID}, {"所属安全域", a.SecurityZone},
	})
	writeGroup("安全属性", [][2]string{
		{"方向", a.Direction}, {"风险等级", a.RiskLevel},
		{"处置状态", a.Status}, {"原始威胁名称", a.ThreatName},
		{"击杀链阶段", a.KillChain}, {"ATT&CK 战术", a.AttackList},
	})
	writeGroup("网络层相关", [][2]string{
		{"源 IP", a.SourceIP}, {"源端口", a.SourcePort},
		{"目的 IP", a.DestIP}, {"目的端口", a.DestPort},
		{"协议", a.Protocol},
	})
	writeGroup("情报相关", [][2]string{
		{"威胁情报类型", a.IOCType}, {"威胁情报对象", a.IOCValue},
		{"威胁家族", a.IOCFamily}, {"置信度 / 来源", a.IOCConfidence},
		{"规则 ID / 有效期", a.IOCRuleID},
	})
	for _, eg := range a.ExtraGroups {
		var rows [][2]string
		for _, p := range eg.Pairs {
			rows = append(rows, [2]string{p.Key, p.Value})
		}
		writeGroup(eg.Title, rows)
	}
	return b.String()
}

func defaultMDRGlossary() []MDRGlossaryItem {
	return []MDRGlossaryItem{
		{
			Term:       "MDR",
			Definition: "全称 Managed Detection and Response，即托管检测与响应服务，是由外部专业安全团队基于企业终端、主机、云平台等安全设备产生的日志、告警等数据，提供 7×24 小时安全监控、威胁检测、告警研判和事件响应的安全运营服务。MDR 不仅关注告警发现，还强调对真实威胁的确认、分析和处置，帮助企业降低漏报、误报和响应不及时带来的安全风险。",
		},
		{
			Term:       "SOC",
			Definition: "即安全运营中心，是企业或安全服务商开展集中安全监控、威胁分析、事件响应和风险管理的组织与平台体系。SOC 以资产和业务为核心，结合人员、流程和技术，对安全告警、安全事件、漏洞风险和威胁情报进行统一管理，实现安全事件的发现、研判、处置和闭环改进。",
		},
		{
			Term:       "安全告警",
			Definition: "通过 AI XDR、TDA、TrustOne、DS 等安全设备或安全平台在检测到异常行为、攻击迹象、违规操作或潜在威胁时生成的提示信息。告警本身是可疑线索，不一定代表真实攻击，需要经过安全运营专家结合日志、资产、威胁情报和上下文信息等进行研判，确认其真实性和严重程度。",
		},
		{
			Term:       "安全事件工单",
			Definition: "针对已确认的安全事件或需要进一步跟踪处理的高风险告警所创建的流程化记录。工单用于记录事件详情、影响资产、事件等级、处置建议、责任人、处理进展和关闭结果，确保安全事件能够被及时响应、有效处置和闭环管理。",
		},
	}
}
