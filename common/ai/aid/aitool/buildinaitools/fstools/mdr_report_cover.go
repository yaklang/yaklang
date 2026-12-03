package fstools

import (
	_ "embed"
	"encoding/base64"
	"fmt"
	"html"
	"io"
	"strings"

	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
)

// Brand marks and hero illustration embedded as offline WebP assets for the
// AI MDR daily/weekly report cover.
//
//go:embed assets/ai_mdr_asiainfo_logo.webp
var asiaSafeLogo []byte

//go:embed assets/ai_mdr_product_logo.webp
var mdrLogo []byte

//go:embed assets/ai_mdr_hero.webp
var mdrServiceIllustration []byte

func registerMDRReportCoverTool(factory *aitool.ToolFactory, fsys filesys_interface.FileSystem) error {
	return factory.RegisterTool(
		"render_mdr_report_cover",
		aitool.WithDescription("Add or refresh the original AsiaInfo/MDR cover page in a generated MDR daily or weekly HTML report. Embeds the exact logos and illustration from the supplied report template; preserves the report body."),
		aitool.WithVerboseName("Apply MDR Report Cover"),
		aitool.WithVerboseNameZh("套用亚信报告封面"),
		aitool.WithStringParam("file",
			aitool.WithParam_Required(true),
			aitool.WithParam_Description("Path to the generated .html report"),
		),
		aitool.WithStringParam("report-type",
			aitool.WithParam_Required(true),
			aitool.WithParam_Description("日报 or 周报"),
		),
		aitool.WithStringParam("customer-name", aitool.WithParam_Description("Customer name; leave empty when unknown")),
		aitool.WithStringParam("report-period", aitool.WithParam_Description("Report date for a daily report or date range for a weekly report")),
		aitool.WithStringParam("operator-name", aitool.WithParam_Description("Operations contact; leave empty when unknown")),
		aitool.WithSimpleCallback(func(params aitool.InvokeParams, stdout io.Writer, stderr io.Writer) (any, error) {
			path := strings.TrimSpace(params.GetString("file"))
			if path == "" {
				return nil, fmt.Errorf("HTML report path is required")
			}
			ext := strings.ToLower(fsys.Ext(path))
			if ext != ".html" && ext != ".htm" {
				return nil, fmt.Errorf("report cover can only be applied to .html or .htm files")
			}

			raw, err := fsys.ReadFile(path)
			if err != nil {
				return nil, fmt.Errorf("read HTML report %q: %w", path, err)
			}
			document := string(raw)
			if !strings.Contains(strings.ToLower(document), "<html") {
				return nil, fmt.Errorf("file %q does not look like a complete HTML document", path)
			}
			if err := validateMDRBodyStructure(document); err != nil {
				return nil, err
			}

			reportType := strings.TrimSpace(params.GetString("report-type"))
			if reportType == "" {
				reportType = "日报"
			}
			title, periodLabel := mdrCoverTitle(reportType)
			cover := mdrCoverHTML(
				title,
				periodLabel,
				params.GetString("customer-name"),
				params.GetString("report-period"),
				params.GetString("operator-name"),
			)

			styleBlock := mdrCoverStyleBlock()
			var replaceErr error
			document, replaceErr = upsertHTMLMarkedBlock(
				document,
				"<!-- ai-senso-mdr-cover-style:start -->",
				"<!-- ai-senso-mdr-cover-style:end -->",
				styleBlock,
				"</head>",
				true,
			)
			if replaceErr != nil {
				return nil, replaceErr
			}
			document, replaceErr = upsertHTMLMarkedBlock(
				document,
				"<!-- ai-senso-mdr-cover:start -->",
				"<!-- ai-senso-mdr-cover:end -->",
				cover,
				"<body",
				false,
			)
			if replaceErr != nil {
				return nil, replaceErr
			}

			if err := fsys.WriteFile(path, []byte(document), 0644); err != nil {
				return nil, fmt.Errorf("write covered HTML report %q: %w", path, err)
			}
			stdout.Write([]byte(fmt.Sprintf("AsiaInfo MDR %s cover applied; original logos and illustration are embedded in %s\n", reportType, path)))
			return map[string]string{"file": path, "report_type": reportType, "cover": "applied"}, nil
		}),
	)
}

func mdrCoverTitle(reportType string) (title, periodLabel string) {
	lower := strings.ToLower(reportType)
	if strings.Contains(reportType, "周") || strings.Contains(lower, "week") {
		return "AI MDR 安全运营周报", "报告运营周期"
	}
	return "AI MDR 安全运营日报", "报告运营周期"
}

func mdrCoverHTML(title, periodLabel, customerName, reportPeriod, operatorName string) string {
	valueOrMissing := func(value string) string {
		value = strings.TrimSpace(value)
		if value == "" {
			return "未提供"
		}
		return html.EscapeString(value)
	}
	reviewer := strings.TrimSpace(operatorName)
	if reviewer == "" {
		reviewer = "安全运营服务管家"
	} else {
		reviewer = html.EscapeString(reviewer)
	}
	asiaLogo := base64.StdEncoding.EncodeToString(asiaSafeLogo)
	mdrLogoData := base64.StdEncoding.EncodeToString(mdrLogo)
	hero := base64.StdEncoding.EncodeToString(mdrServiceIllustration)
	return fmt.Sprintf(`<!-- ai-senso-mdr-cover:start -->
<section class="ai-senso-mdr-cover" aria-label="%s 封面">
  <header class="ai-senso-cover-header">
    <div class="ai-senso-brand-group">
      <img class="ai-senso-asia-logo" src="data:image/webp;base64,%s" alt="亚信 AsiaInfo">
      <div class="ai-senso-brand-divider"></div>
      <div class="ai-senso-product-brand">
        <img class="ai-senso-mdr-logo" src="data:image/webp;base64,%s" alt="AI MDR Logo">
        <span class="ai-senso-product-title">AI MDR 数字员工</span>
      </div>
    </div>
    <div class="ai-senso-status-badge">
      <span class="ai-senso-pulse-dot"></span>
      AI 智能体守护中 · 7×24h
    </div>
  </header>

  <div class="ai-senso-hero-section">
    <div class="ai-senso-hero-wrapper">
      <div class="ai-senso-hero-glow"></div>
      <img class="ai-senso-mdr-hero" src="data:image/webp;base64,%s" alt="AI MDR 数字员工安全运营核心插图">
    </div>
    <div class="ai-senso-flow-capsule">
      <div class="ai-senso-capsule-lead">
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <path d="M12 2L3 7v6c0 5.55 3.84 10.74 9 12 5.16-1.26 9-6.45 9-12V7l-9-5zm-2 16l-4-4 1.41-1.41L10 15.17l6.59-6.59L18 10l-8 8z"/>
        </svg>
        智能运营闭环
      </div>
      <div class="ai-senso-flow-steps">
        <span>全维感知</span>
        <span class="ai-senso-flow-sep">›</span>
        <span>智能研判</span>
        <span class="ai-senso-flow-sep">›</span>
        <span>自动响应</span>
        <span class="ai-senso-flow-sep">›</span>
        <span>专家复核闭环</span>
      </div>
    </div>
  </div>

  <div class="ai-senso-title-section">
    <h1 class="ai-senso-mdr-cover-title">%s</h1>
    <p class="ai-senso-mdr-cover-subtitle">AI 数字员工全天候自动化分析与闭环处置 · 安全管家协同兜底</p>
  </div>

  <div class="ai-senso-meta-card" aria-label="报告信息">
    <div class="ai-senso-meta-grid">
      <div class="ai-senso-meta-item">
        <span class="ai-senso-meta-label">客户名称</span>
        <span class="ai-senso-meta-value">%s</span>
      </div>
      <div class="ai-senso-meta-item">
        <span class="ai-senso-meta-label">%s</span>
        <span class="ai-senso-meta-value">%s</span>
      </div>
      <div class="ai-senso-meta-item">
        <span class="ai-senso-meta-label">责任数字员工</span>
        <span class="ai-senso-meta-value">🤖 威胁分析专家</span>
      </div>
      <div class="ai-senso-meta-item">
        <span class="ai-senso-meta-label">运营复核人员</span>
        <span class="ai-senso-meta-value">🛡️ %s</span>
      </div>
    </div>
  </div>
</section>
<!-- ai-senso-mdr-cover:end -->`,
		html.EscapeString(title), asiaLogo, mdrLogoData, hero, html.EscapeString(title),
		valueOrMissing(customerName), html.EscapeString(periodLabel), valueOrMissing(reportPeriod), reviewer)
}

func validateMDRBodyStructure(document string) error {
	var missing []string
	for _, heading := range []string{"一、安全运营总结", "二、安全运营详情"} {
		if !strings.Contains(document, heading) {
			missing = append(missing, heading)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf(
			"HTML report body does not match AsiaInfo MDR template (missing required section(s): %s). "+
				"Wrap the body in <main class=\"ai-senso-mdr-body\"> without duplicating the cover header, "+
				"and use the exact AsiaInfo sections: 一、安全运营总结、二、安全运营详情、名词解释",
			strings.Join(missing, "、"),
		)
	}
	return nil
}

func mdrCoverStyleBlock() string {
	return `<!-- ai-senso-mdr-cover-style:start -->
<style id="ai-senso-mdr-cover-style">
:root {
  --ai-senso-mdr-page-width: min(100%, 960px);
}
@page { size: A4 portrait; margin: 12mm; }
@page:first { margin: 0; }
.ai-senso-mdr-cover {
  position: relative; box-sizing: border-box; width: var(--ai-senso-mdr-page-width);
  margin: 0 auto 24px; padding: 44px 56px 52px; overflow: hidden;
  background: #ffffff; color: #1D2129; border-radius: 20px;
  box-shadow: 0 16px 48px rgba(0, 0, 0, 0.06), 0 2px 8px rgba(0, 0, 0, 0.03);
  display: flex; flex-direction: column;
  page-break-after: always; break-after: page;
  font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", sans-serif;
  -webkit-font-smoothing: antialiased;
}
.ai-senso-cover-header {
  display: flex; justify-content: space-between; align-items: center;
  padding-bottom: 20px; border-bottom: 1px solid #F2F3F5; position: relative; z-index: 2;
}
.ai-senso-brand-group { display: flex; align-items: center; gap: 16px; }
.ai-senso-asia-logo { height: 32px; max-width: 140px; object-fit: contain; display: block; }
.ai-senso-brand-divider { width: 1px; height: 20px; background: #E5E6EB; }
.ai-senso-product-brand { display: flex; align-items: center; gap: 9px; }
.ai-senso-mdr-logo {
  width: 32px; height: 32px; border-radius: 8px; object-fit: contain;
  box-shadow: 0 2px 6px rgba(22, 93, 255, 0.12); display: block;
}
.ai-senso-product-title { font-size: 15px; font-weight: 700; color: #1D2129; letter-spacing: -0.2px; }
.ai-senso-status-badge {
  display: flex; align-items: center; gap: 8px; font-size: 13px; font-weight: 500;
  color: #009A29; background: #E8FFEA; border: 1px solid #AFF0B5;
  padding: 5px 14px; border-radius: 20px; white-space: nowrap;
}
.ai-senso-pulse-dot {
  width: 8px; height: 8px; background-color: #00B42A; border-radius: 50%;
  box-shadow: 0 0 0 0 rgba(0, 180, 42, 0.6); animation: ai-senso-pulse 2s infinite;
}
@keyframes ai-senso-pulse {
  0% { box-shadow: 0 0 0 0 rgba(0, 180, 42, 0.6); }
  70% { box-shadow: 0 0 0 7px rgba(0, 180, 42, 0); }
  100% { box-shadow: 0 0 0 0 rgba(0, 180, 42, 0); }
}
.ai-senso-hero-section {
  display: flex; flex-direction: column; align-items: center; position: relative; margin: 18px 0 18px;
}
.ai-senso-hero-wrapper {
  width: 100%; max-width: 480px; aspect-ratio: 4 / 3;
  display: flex; align-items: center; justify-content: center; position: relative;
}
.ai-senso-hero-glow {
  position: absolute; width: 360px; height: 260px;
  background: radial-gradient(ellipse at center, rgba(22, 93, 255, 0.12) 0%, rgba(20, 201, 201, 0.05) 50%, transparent 72%);
  filter: blur(24px); pointer-events: none; z-index: 1;
}
.ai-senso-mdr-hero {
  width: 100%; height: 100%; object-fit: contain; position: relative; z-index: 2;
  mix-blend-mode: multiply;
  -webkit-mask-image: radial-gradient(ellipse 90% 84% at 50% 50%, #000 62%, transparent 98%);
  mask-image: radial-gradient(ellipse 90% 84% at 50% 50%, #000 62%, transparent 98%);
}
.ai-senso-flow-capsule {
  margin-top: -6px; display: inline-flex; align-items: center; background: #FFFFFF;
  border: 1px solid rgba(22, 93, 255, 0.22); border-radius: 28px; padding: 7px 22px;
  box-shadow: 0 4px 16px rgba(22, 93, 255, 0.06); gap: 12px; font-size: 13px;
  color: #4E5969; position: relative; z-index: 3; flex-wrap: wrap; justify-content: center;
}
.ai-senso-capsule-lead { display: flex; align-items: center; gap: 6px; font-weight: 600; color: #165DFF; }
.ai-senso-capsule-lead svg { width: 16px; height: 16px; fill: #165DFF; }
.ai-senso-flow-steps { display: flex; align-items: center; gap: 8px; font-size: 12px; color: #86909C; }
.ai-senso-flow-sep { color: #C9CDD4; font-weight: 700; }
.ai-senso-title-section { text-align: center; margin: 28px 0 28px; }
.ai-senso-mdr-cover-title {
  margin: 0 0 8px; font-size: 32px; font-weight: 800; color: #1D2129;
  letter-spacing: -0.4px; line-height: 1.3; text-align: center;
}
.ai-senso-mdr-cover-subtitle { margin: 0; font-size: 14px; color: #86909C; font-weight: 400; }
.ai-senso-meta-card {
  background: #FFFFFF; border: 1px solid #E5E6EB; border-radius: 12px;
  overflow: hidden; box-shadow: 0 2px 8px rgba(0, 0, 0, 0.02); margin-top: 4px;
}
.ai-senso-meta-grid {
  display: grid; grid-template-columns: repeat(2, 1fr); gap: 1px; background: #E5E6EB;
}
.ai-senso-meta-item {
  background: #FFFFFF; padding: 18px 24px; display: flex; flex-direction: column; gap: 6px;
}
.ai-senso-meta-label { font-size: 12px; font-weight: 500; color: #86909C; letter-spacing: 0.2px; }
.ai-senso-meta-value {
  font-size: 15px; font-weight: 600; color: #1D2129; display: flex; align-items: center; gap: 8px;
  overflow-wrap: anywhere;
}
/* AsiaInfo MDR body layout & template components */
.ai-senso-mdr-body {
  position: relative; box-sizing: border-box; width: 100%; margin: 0 auto; background: #fff; color: #222;
  font-family: "Microsoft YaHei", "PingFang SC", "Noto Sans CJK SC", Arial, sans-serif;
  font-size: 14.5px; line-height: 1.8;
}
.ai-senso-mdr-body::after {
  content: ""; display: block; height: 8px; margin: 32px -48px -48px;
  background: linear-gradient(90deg, #d2d2d2 0%, #91c64d 52%, #f2a052 100%);
}
.ai-senso-mdr-h1 {
  margin: 30px 0 16px; font-size: 24px; font-weight: 700; color: #111;
  letter-spacing: .5px; line-height: 1.35; border: none; padding: 0;
}
.ai-senso-mdr-body > .ai-senso-mdr-h1:first-child { margin-top: 0; }
.ai-senso-mdr-h2 {
  margin: 22px 0 10px; font-size: 18px; font-weight: 700; color: #1f2937; line-height: 1.4;
}
.ai-senso-mdr-h3 {
  margin: 16px 0 8px; font-size: 15.5px; font-weight: 700; color: #1f2937; line-height: 1.45;
}
.ai-senso-mdr-summary-box {
  position: relative; box-sizing: border-box; margin: 12px 0 24px; padding: 18px 24px 24px;
  border: 1px solid #d9d9d9; background: #fff; overflow: hidden;
}
.ai-senso-mdr-summary-box::after {
  content: ""; position: absolute; right: 20%; bottom: 0; width: 22%; height: 5px;
  background: linear-gradient(90deg, rgba(210, 210, 210, .35) 0%, #91c64d 72%, rgba(145, 198, 77, .15) 100%);
}
.ai-senso-mdr-summary-lead {
  margin: 0 0 14px; padding-bottom: 12px; border-bottom: 1px dashed #cfcfcf;
  font-size: 17px; font-weight: 700; color: #111; line-height: 1.5;
}
.ai-senso-mdr-status-good { color: #e67e22; }
.ai-senso-mdr-status-warn { color: #d97706; }
.ai-senso-mdr-status-high { color: #d93025; }
.ai-senso-mdr-para {
  margin: 12px 0; text-indent: 2em;
  font-family: "SimSun", "Songti SC", "Noto Serif CJK SC", "Microsoft YaHei", serif;
  font-size: 15px; line-height: 1.95; color: #222;
}
.ai-senso-mdr-event { margin: 18px 0 26px; }
.ai-senso-mdr-event-title {
  margin: 18px 0 10px; font-size: 16px; font-weight: 700; color: #111;
  font-family: "SimSun", "Songti SC", "Noto Serif CJK SC", "Microsoft YaHei", serif;
}
.ai-senso-mdr-ticket-box {
  box-sizing: border-box; margin: 8px 0 18px; border: 1px solid #8ea9db; background: #fff;
}
.ai-senso-mdr-ticket-bar {
  background: #4472c4; color: #fff; font-size: 14.5px; font-weight: 700;
  padding: 7px 14px; line-height: 1.5; letter-spacing: .3px;
}
.ai-senso-mdr-ticket-evidence {
  padding: 12px 14px; background: #fff; border-bottom: 1px solid #d9e1ec;
}
.ai-senso-mdr-xdr-title {
  margin: 0 0 8px; font-size: 13.5px; font-weight: 700; color: #1f2937;
}
.ai-senso-mdr-xdr-head {
  display: grid; grid-template-columns: 24px 1.6fr 1.1fr 1.25fr 1fr .55fr 1fr .55fr .65fr .6fr .65fr;
  gap: 4px; align-items: center; padding: 7px 6px; font-size: 11.5px; font-weight: 700;
  color: #4b5563; background: #f5f7fa; border-top: 1px solid #e5e7eb; border-bottom: 1px solid #e5e7eb;
}
.ai-senso-mdr-xdr-item { border-bottom: 1px solid #e5e7eb; }
.ai-senso-mdr-xdr-row {
  display: grid; grid-template-columns: 24px 1.6fr 1.1fr 1.25fr 1fr .55fr 1fr .55fr .65fr .6fr .65fr;
  gap: 4px; align-items: center; padding: 8px 6px; font-size: 11.5px; color: #374151;
  cursor: pointer; list-style: none; user-select: none;
}
.ai-senso-mdr-xdr-row::-webkit-details-marker { display: none; }
.ai-senso-mdr-xdr-row:hover { background: #f8fafc; }
.ai-senso-mdr-xdr-arrow {
  display: inline-flex; align-items: center; justify-content: center;
  width: 18px; height: 18px; color: #6b7280; font-size: 12px; transition: transform .15s ease;
}
.ai-senso-mdr-xdr-item[open] > .ai-senso-mdr-xdr-row .ai-senso-mdr-xdr-arrow { transform: rotate(90deg); }
.ai-senso-mdr-xdr-detail { padding: 4px 12px 12px 26px; background: #fff; }
.ai-senso-mdr-xdr-summary {
  width: 100%; border-collapse: collapse; margin: 0 0 12px; font-size: 11.5px;
  border-top: 1px solid #e5e7eb; border-bottom: 1px solid #e5e7eb;
}
.ai-senso-mdr-xdr-summary th {
  background: #f5f7fa; color: #4b5563; font-weight: 700; padding: 6px 6px;
  text-align: left; white-space: nowrap; border-bottom: 1px solid #e5e7eb;
}
.ai-senso-mdr-xdr-summary td {
  padding: 6px 6px; color: #374151; text-align: left; vertical-align: middle;
  word-break: normal; overflow-wrap: break-word;
}
.ai-senso-mdr-xdr-ip { color: #2b6cb0; white-space: nowrap; }
.ai-senso-mdr-ev-section { margin: 8px 0 4px; }
.ai-senso-mdr-ev-group {
  display: flex; align-items: center; justify-content: space-between;
  margin: 8px 0 5px; padding-left: 7px; border-left: 3px solid #2b6cb0;
  font-size: 12px; font-weight: 700; color: #1f2937; line-height: 1.3;
  cursor: pointer; list-style: none; user-select: none;
}
.ai-senso-mdr-ev-group::-webkit-details-marker { display: none; }
.ai-senso-mdr-ev-group::after { content: "⌄"; color: #9ca3af; font-size: 12px; font-weight: 400; }
.ai-senso-mdr-ev-section[open] > .ai-senso-mdr-ev-group::after { content: "⌃"; }
.ai-senso-mdr-ev-group:first-child { margin-top: 0; }
.ai-senso-mdr-kv-grid {
  width: 100%; border-collapse: collapse; margin: 4px 0 8px; font-size: 11.5px;
  table-layout: fixed; border: 1px solid #e5e7eb;
}
.ai-senso-mdr-kv-grid th, .ai-senso-mdr-kv-grid td {
  border: 1px solid #e5e7eb; padding: 5px 7px; text-align: left; vertical-align: middle;
  word-break: normal; overflow-wrap: break-word;
}
.ai-senso-mdr-kv-grid th { background: #f7f9fc; color: #6b7280; font-weight: 400; width: 11%; }
.ai-senso-mdr-kv-grid td { color: #1f2937; width: 14%; }
.ai-senso-mdr-badge-high {
  display: inline-block; padding: 1px 7px; border-radius: 3px;
  background: #e53e3e; color: #fff; font-size: 12px; font-weight: 700; line-height: 1.4;
}
.ai-senso-mdr-badge-med {
  display: inline-block; padding: 1px 7px; border-radius: 3px;
  background: #dd6b20; color: #fff; font-size: 12px; font-weight: 700; line-height: 1.4;
}
.ai-senso-mdr-badge-low {
  display: inline-block; padding: 1px 7px; border-radius: 3px;
  background: #718096; color: #fff; font-size: 12px; font-weight: 700; line-height: 1.4;
}
.ai-senso-mdr-ticket-body {
  padding: 14px 18px 18px; background: #fff; color: #111;
  font-family: "SimSun", "Songti SC", "Noto Serif CJK SC", "Microsoft YaHei", serif;
  font-size: 14.5px; line-height: 1.9;
}
.ai-senso-mdr-ticket {
  box-sizing: border-box; margin: 10px 0 14px; padding: 16px 20px;
  border: 1px solid #d9e1ec; border-left: 4px solid #4472c4; background: #fafbfd;
  font-size: 14px; line-height: 1.85; color: #222;
}
.ai-senso-mdr-ticket-head {
  margin: 0 0 6px; font-size: 15px; font-weight: 700; color: #111;
}
.ai-senso-mdr-ticket-row { margin: 2px 0; overflow-wrap: anywhere; }
.ai-senso-mdr-ticket-label { font-weight: 400; color: #111; }
.ai-senso-mdr-ticket-subhead { margin: 14px 0 4px; font-weight: 700; color: #111; }
.ai-senso-mdr-ticket-text { margin: 0 0 6px; color: #111; }
.ai-senso-mdr-status-line { margin: 8px 0 12px; font-size: 14.5px; font-weight: 700; color: #1f2937; }
.ai-senso-mdr-chart-card {
  box-sizing: border-box; margin: 14px 0 20px; padding: 16px 20px 14px;
  border: 1px solid #b8c9e4; background: #fff; text-align: center;
}
.ai-senso-mdr-chart-card svg { display: block; max-width: 100%; height: auto; margin: 0 auto; }
.ai-senso-mdr-table {
  width: 100%; border-collapse: collapse; margin: 12px 0 18px; font-size: 13.5px;
}
.ai-senso-mdr-table th, .ai-senso-mdr-table td {
  border: 1px solid #dcdfe6; padding: 8px 10px; text-align: left; vertical-align: middle;
  word-break: normal; overflow-wrap: break-word;
}
.ai-senso-mdr-table th { background: #f5f7fa; font-weight: 700; color: #1f2937; white-space: nowrap; }
.ai-senso-mdr-h3 { margin: 20px 0 10px; font-size: 16.5px; font-weight: 700; color: #111; line-height: 1.4; }
.ai-senso-mdr-weekly-card { border: 1px solid #d9dce3; background: #fff; margin: 12px 0 24px; }
.ai-senso-mdr-weekly-card-top { padding: 16px 26px 22px; }
.ai-senso-mdr-weekly-lead { margin: 0 0 14px; padding-bottom: 12px; border-bottom: 1px dashed #c8cdd6; font-size: 16px; font-weight: 700; color: #111; }
.ai-senso-mdr-weekly-item { margin: 14px 0 0; }
.ai-senso-mdr-weekly-bullet { font-size: 15.5px; font-weight: 700; color: #111; margin: 0 0 6px; }
.ai-senso-mdr-weekly-bullet::before { content: "●"; display: inline-block; margin-right: 10px; font-size: 13px; vertical-align: 1px; color: #111; }
.ai-senso-mdr-weekly-line { margin: 6px 0; font-size: 14.5px; line-height: 1.85; color: #222; }
.ai-senso-mdr-weekly-line.indent { padding-left: 24px; }
.ai-senso-mdr-num-red { color: #e02020; font-weight: 700; margin: 0 2px; }
.ai-senso-mdr-weekly-card-bottom { border-top: 1px solid #d9dce3; background: #f7f8fa; padding: 16px 26px 22px; }
.ai-senso-mdr-blue-table { width: 100%; border-collapse: collapse; margin: 10px 0 20px; font-size: 13.5px; }
.ai-senso-mdr-blue-table th { background: #4472c4; color: #fff; font-weight: 700; text-align: center; padding: 9px 10px; border: 1px solid #d9e1ec; white-space: nowrap; }
.ai-senso-mdr-blue-table td { text-align: center; padding: 8px 10px; border: 1px solid #e4e8ef; color: #222; vertical-align: middle; word-break: normal; overflow-wrap: break-word; }
.ai-senso-mdr-blue-table td.left { text-align: left; }
.ai-senso-mdr-blue-table tbody tr:nth-child(even) { background: #fafbfd; }
.ai-senso-mdr-plan-list { margin: 8px 0 20px; padding-left: 28px; font-size: 14.5px; line-height: 2; color: #222; list-style: none; }
.ai-senso-mdr-plan-list li { margin: 4px 0; }
.ai-senso-mdr-nowrap { white-space: nowrap; }
.ai-senso-mdr-glossary { margin: 10px 0; font-size: 14px; line-height: 1.85; color: #333; }
.ai-senso-mdr-glossary dt { margin-top: 10px; font-weight: 700; color: #111; }
.ai-senso-mdr-glossary dd { margin: 4px 0 8px 0; }
.ai-senso-mdr-glossary-list { list-style: none; padding: 0; margin: 12px 0 20px; }
.ai-senso-mdr-glossary-list li {
  position: relative; padding-left: 26px; margin: 14px 0;
  font-family: "SimSun", "Songti SC", "Noto Serif CJK SC", "Microsoft YaHei", serif;
  font-size: 14.5px; line-height: 1.9; color: #222;
}
.ai-senso-mdr-glossary-list li::before {
  content: "✧"; position: absolute; left: 0; top: 0; color: #333; font-size: 14px;
}
@media screen {
  body { margin: 0; padding: 20px 16px 36px; background: #F2F3F5; }
  .ai-senso-mdr-body,
  body > .page,
  body > .container,
  body > .report,
  body > main {
    box-sizing: border-box;
    width: var(--ai-senso-mdr-page-width) !important;
    max-width: var(--ai-senso-mdr-page-width) !important;
    margin-left: auto !important;
    margin-right: auto !important;
  }
  .ai-senso-mdr-body {
    padding: 36px 48px 48px;
    box-shadow: 0 2px 12px rgba(25, 48, 81, .10);
  }
}
@media (max-width: 680px) {
  .ai-senso-mdr-cover { padding: 28px 20px 32px; border-radius: 14px; }
  .ai-senso-brand-group { gap: 10px; }
  .ai-senso-asia-logo { height: 24px; }
  .ai-senso-mdr-logo { width: 26px; height: 26px; }
  .ai-senso-product-title { font-size: 13px; }
  .ai-senso-status-badge { font-size: 11px; padding: 4px 10px; }
  .ai-senso-meta-grid { grid-template-columns: 1fr; }
  .ai-senso-mdr-cover-title { font-size: 24px; }
  .ai-senso-flow-steps { font-size: 11px; }
}
@media print {
  body { margin: 0; padding: 0; background: #fff; }
  .ai-senso-mdr-cover { width: 100%; margin: 0; border-radius: 0; box-shadow: none; padding: 28px 36px 32px; }
  .ai-senso-status-badge,
  .ai-senso-pulse-dot,
  .ai-senso-flow-capsule,
  .ai-senso-mdr-body::after,
  .ai-senso-mdr-ticket-bar,
  .ai-senso-mdr-blue-table th,
  .ai-senso-mdr-badge-high,
  .ai-senso-mdr-badge-med,
  .ai-senso-mdr-badge-low,
  .ai-senso-mdr-summary-box::after { -webkit-print-color-adjust: exact; print-color-adjust: exact; }
  .ai-senso-mdr-body { width: auto; max-width: none; padding: 0; box-shadow: none; }
  .ai-senso-mdr-body::after { margin: 20px 0 0; }
}
</style>
<!-- ai-senso-mdr-cover-style:end -->`
}

func upsertHTMLMarkedBlock(document, startMarker, endMarker, block, insertionMarker string, before bool) (string, error) {
	start := strings.Index(document, startMarker)
	end := strings.Index(document, endMarker)
	if start >= 0 || end >= 0 {
		if start < 0 || end < start {
			return "", fmt.Errorf("HTML report contains an incomplete MDR cover marker pair")
		}
		end += len(endMarker)
		return document[:start] + block + document[end:], nil
	}
	marker := strings.ToLower(insertionMarker)
	index := strings.Index(strings.ToLower(document), marker)
	if index < 0 {
		return "", fmt.Errorf("HTML report is missing %s; cannot insert MDR cover", insertionMarker)
	}
	if before {
		return document[:index] + block + "\n" + document[index:], nil
	}
	tagEnd := strings.Index(document[index:], ">")
	if tagEnd < 0 {
		return "", fmt.Errorf("HTML report has an incomplete %s tag", insertionMarker)
	}
	insertAt := index + tagEnd + 1
	return document[:insertAt] + "\n" + block + "\n" + document[insertAt:], nil
}
