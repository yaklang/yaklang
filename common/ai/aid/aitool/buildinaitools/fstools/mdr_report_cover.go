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

// These are the original brand marks and MDR illustration extracted from the
// customer-provided daily/weekly report covers. Both documents use the same
// three image assets.
//
//go:embed assets/asia_safe_logo.png
var asiaSafeLogo []byte

//go:embed assets/mdr_logo.png
var mdrLogo []byte

//go:embed assets/mdr_service_illustration.png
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
		return "MDR 安全运营周报", "报告周期"
	}
	return "MDR 安全运营日报", "报告日期"
}

func mdrCoverHTML(title, periodLabel, customerName, reportPeriod, operatorName string) string {
	valueOrMissing := func(value string) string {
		value = strings.TrimSpace(value)
		if value == "" {
			return "未提供"
		}
		return html.EscapeString(value)
	}
	asiaLogo := base64.StdEncoding.EncodeToString(asiaSafeLogo)
	mdrLogoData := base64.StdEncoding.EncodeToString(mdrLogo)
	hero := base64.StdEncoding.EncodeToString(mdrServiceIllustration)
	return fmt.Sprintf(`<!-- ai-senso-mdr-cover:start -->
<section class="ai-senso-mdr-cover" aria-label="%s 封面">
  <div class="ai-senso-mdr-cover-content">
    <div class="ai-senso-mdr-brand-row">
      <img class="ai-senso-asia-logo" src="data:image/png;base64,%s" alt="亚信安全">
      <img class="ai-senso-mdr-logo" src="data:image/png;base64,%s" alt="MDR">
    </div>
    <img class="ai-senso-mdr-hero" src="data:image/png;base64,%s" alt="MDR 安全运营服务：资产感知、威胁分析、告警研判、响应处置">
    <h1 class="ai-senso-mdr-cover-title">%s</h1>
    <table class="ai-senso-mdr-cover-meta" aria-label="报告信息">
      <tbody>
        <tr><th>客户名称</th><td>%s</td></tr>
        <tr><th>%s</th><td>%s</td></tr>
        <tr><th>运营人员</th><td>%s</td></tr>
      </tbody>
    </table>
  </div>
  <div class="ai-senso-mdr-cover-footer">安全数字世界　护航产业互联</div>
</section>
<!-- ai-senso-mdr-cover:end -->`,
		html.EscapeString(title), asiaLogo, mdrLogoData, hero, html.EscapeString(title),
		valueOrMissing(customerName), html.EscapeString(periodLabel), valueOrMissing(reportPeriod), valueOrMissing(operatorName))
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
  position: relative; box-sizing: border-box; width: 210mm; height: 297mm;
  margin: 0 auto 20px; overflow: hidden; background: #fff; color: #454545;
  container-type: inline-size;
  page-break-after: always; break-after: page; font-family: "Microsoft YaHei", "Noto Sans CJK SC", Arial, sans-serif;
}
.ai-senso-mdr-cover-content {
  box-sizing: border-box; height: 100%; padding: 15mm 18mm 24mm;
  display: flex; flex-direction: column; align-items: center;
}
.ai-senso-mdr-brand-row {
  width: 100%; min-height: 17mm; display: flex; align-items: center; justify-content: center;
  gap: 9mm; margin: 2mm 0 8mm;
}
.ai-senso-asia-logo { width: 42mm; max-height: 13mm; object-fit: contain; }
.ai-senso-mdr-logo { width: 27mm; max-height: 17mm; object-fit: contain; }
.ai-senso-mdr-hero { display: block; width: 100%; max-width: 160mm; height: 99mm; object-fit: contain; }
.ai-senso-mdr-cover-title {
  margin: 8mm 0 17mm; color: #414141; font-size: 29pt; font-weight: 700;
  line-height: 1.25; text-align: center;
}
.ai-senso-mdr-cover-meta {
  width: 132mm; border-collapse: collapse; table-layout: fixed; color: #5a5a5a;
  font-size: 17pt; letter-spacing: .3mm;
}
.ai-senso-mdr-cover-meta th, .ai-senso-mdr-cover-meta td {
  height: 17mm; box-sizing: border-box; border: 1px solid #bcbcbc; padding: 3mm 4mm;
  font-weight: 400; text-align: center; vertical-align: middle; overflow-wrap: anywhere;
}
.ai-senso-mdr-cover-meta th { width: 31mm; white-space: nowrap; }
.ai-senso-mdr-cover-footer {
  position: absolute; right: 0; bottom: 0; left: 0; min-height: 10mm; box-sizing: border-box;
  display: flex; align-items: center; justify-content: center;
  color: #fff; font-size: 15pt; font-weight: 700; letter-spacing: .5mm;
  background: linear-gradient(90deg, #d2d2d2 0%, #91c64d 52%, #f2a052 100%);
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
  body { margin: 0; padding: 20px 16px 36px; background: #f2f4f7; }
  .ai-senso-mdr-cover {
    width: var(--ai-senso-mdr-page-width); height: auto; aspect-ratio: 210 / 297;
    box-shadow: 0 2px 12px rgba(25, 48, 81, .12);
  }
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
  .ai-senso-mdr-cover-content { padding: 7.14cqw 8.57cqw 11.43cqw; }
  .ai-senso-mdr-brand-row { min-height: 8.1cqw; gap: 4.3cqw; margin: .95cqw 0 3.8cqw; }
  .ai-senso-asia-logo { width: 20cqw; max-height: 6.2cqw; }
  .ai-senso-mdr-logo { width: 12.9cqw; max-height: 8.1cqw; }
  .ai-senso-mdr-hero { max-width: 76.2cqw; height: 47.1cqw; }
  .ai-senso-mdr-cover-title { margin: 3.8cqw 0 8.1cqw; font-size: 4.9cqw; }
  .ai-senso-mdr-cover-meta { width: 62.9cqw; font-size: 2.86cqw; }
  .ai-senso-mdr-cover-meta th, .ai-senso-mdr-cover-meta td {
    height: 8.1cqw; padding: 1.43cqw 1.9cqw;
  }
  .ai-senso-mdr-cover-meta th { width: 14.8cqw; }
  .ai-senso-mdr-cover-footer { min-height: 4.76cqw; font-size: 2.52cqw; }
}
@media print {
  body { margin: 0; padding: 0; background: #fff; }
  .ai-senso-mdr-cover { margin: 0; box-shadow: none; }
  .ai-senso-mdr-cover-footer,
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
