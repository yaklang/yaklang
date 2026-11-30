package fstools

import (
	"os"
	"strings"
	"testing"
)

func TestValidateMDRBodyStructure(t *testing.T) {
	valid := `<!doctype html><html><head><meta charset="utf-8"></head><body><main class="ai-senso-mdr-body"><h1 class="ai-senso-mdr-h1">一、安全运营总结</h1><h1 class="ai-senso-mdr-h1">二、安全运营详情</h1></main></body></html>`
	if err := validateMDRBodyStructure(valid); err != nil {
		t.Fatalf("expected valid MDR body to pass, got error: %v", err)
	}

	missingBoth := `<!doctype html><html><head></head><body><div class="page"><h1>一、运营摘要</h1></div></body></html>`
	err := validateMDRBodyStructure(missingBoth)
	if err == nil {
		t.Fatalf("expected missing required headings to fail")
	}
	if !strings.Contains(err.Error(), "一、安全运营总结") || !strings.Contains(err.Error(), "二、安全运营详情") {
		t.Fatalf("expected error to list both missing headings, got: %v", err)
	}
}

func TestMDRCoverStyleUnifiesWidthAndInjectsBodyComponents(t *testing.T) {
	style := mdrCoverStyleBlock()
	for _, token := range []string{
		"--ai-senso-mdr-page-width: min(100%, 960px);",
		".ai-senso-mdr-cover {",
		"width: var(--ai-senso-mdr-page-width);",
		".ai-senso-mdr-body,",
		".ai-senso-mdr-summary-box {",
		".ai-senso-mdr-summary-lead {",
		".ai-senso-mdr-para {",
		".ai-senso-mdr-ticket {",
		".ai-senso-mdr-glossary {",
	} {
		if !strings.Contains(style, token) {
			t.Fatalf("expected mdrCoverStyleBlock to contain %q", token)
		}
	}
}

func TestUpsertHTMLMarkedBlockIdempotent(t *testing.T) {
	doc := `<!doctype html><html><head><meta charset="utf-8"></head><body><main class="ai-senso-mdr-body"><h1>一、安全运营总结</h1><h1>二、安全运营详情</h1></main></body></html>`
	style := mdrCoverStyleBlock()
	cover := mdrCoverHTML("MDR 安全运营日报", "报告日期", "测试客户", "2026-11-30", "张三")

	doc, err := upsertHTMLMarkedBlock(doc, "<!-- ai-senso-mdr-cover-style:start -->", "<!-- ai-senso-mdr-cover-style:end -->", style, "</head>", true)
	if err != nil {
		t.Fatalf("insert style failed: %v", err)
	}
	doc, err = upsertHTMLMarkedBlock(doc, "<!-- ai-senso-mdr-cover:start -->", "<!-- ai-senso-mdr-cover:end -->", cover, "<body", false)
	if err != nil {
		t.Fatalf("insert cover failed: %v", err)
	}

	// Second upsert must replace in place without duplicating.
	doc2, err := upsertHTMLMarkedBlock(doc, "<!-- ai-senso-mdr-cover:start -->", "<!-- ai-senso-mdr-cover:end -->", cover, "<body", false)
	if err != nil {
		t.Fatalf("second cover upsert failed: %v", err)
	}
	if strings.Count(doc2, "<!-- ai-senso-mdr-cover:start -->") != 1 {
		t.Fatalf("expected exactly 1 cover block, got %d", strings.Count(doc2, "<!-- ai-senso-mdr-cover:start -->"))
	}
}

func TestRenderMDRDailyReportHTMLMultiAlertAndStructure(t *testing.T) {
	data := &MDRDailyReportData{
		CustomerName:  "xxx科技有限公司",
		ReportPeriod:  "2026-11-30",
		OperatorName:  "xxx",
		OverallStatus: "高风险",
		SummaryParagraphs: []string{
			"今日统计窗口（2026-11-30 08:09:20 至 2026-11-30 13:09:20，XDR 开放接口完整返回，无截断）内，安全运营中心共监测到告警 3 条，其中超危告警 0 条、高危告警 2 条、中危告警 0 条、低危告警 1 条。本周期暂未发现外部边界直接攻击成功的安全情况。",
			"安全运营中心围绕外部攻击、内部风险威胁、勒索病毒、银狐病毒、异常行为、远控木马通信等方向持续开展监测与分析。今日共生成需本地安全工程师协同处置的安全事件工单 2 条（确认恶意 1 起同源关联事件、信息不足待取证 1 起），主要涉及内网主机 192.168.24.103 银狐 / NanoCore 远控木马感染与恶意域名通信、以及内网主机 192.168.24.104 可疑 Taskkill 执行，目前全部处置建议均处于「待我确认，尚未执行」状态。",
			"整体来看，今日内网存在明确的终端恶意程序感染与远控通信风险，需尽快确认并下发终端隔离、域名封堵及恶意文件清理动作，持续跟踪相关工单处置闭环。",
		},
		ThreatIntro: "今日安全运营中心基于 XDR 开放接口（覆盖 EDR 与 NDR 检测引擎；TDA/DS 独立平台本次未单独查询）共监测告警 3 条（合并 193 次），告警类型分布 TOP 情况如下：",
		AlertTypes: []MDRAlertTypeStat{
			{Name: "NanoCore 恶意家族活动", Count: 166, Detail: "1 条 / 合并 166 次"},
			{Name: "查询蠕虫相关域名", Count: 26, Detail: "1 条 / 合并 26 次"},
			{Name: "可疑 Taskkill 执行", Count: 1, Detail: "1 条 / 合并 1 次"},
		},
		AlertRows: []MDRAlertRow{
			{ID: "E01", AlertName: "检测到 NanoCore 恶意家族活动事件", Engine: "EDR", RiskLevel: "高危", SourceIP: "192.168.24.103", DestIP: "未提供", Count: "166", Conclusion: "确认恶意"},
			{ID: "E02", AlertName: "检测到查询蠕虫相关域名：hackerinvasion.f3322.net", Engine: "NDR", RiskLevel: "高危", SourceIP: "192.168.24.103", DestIP: "192.168.24.10", Count: "26", Conclusion: "确认恶意"},
			{ID: "E03", AlertName: "检测到可疑的 Taskkill 执行", Engine: "EDR", RiskLevel: "低危", SourceIP: "未提供", DestIP: "192.168.24.104", Count: "1", Conclusion: "信息不足"},
		},
		EventIntro: "今日安全运营中心从外部攻击视角、内部风险威胁视角（勒索、银狐病毒、异常行为等）持续开展安全监测与处置工作，产生需本地安全工程师协助处置的安全工单 2 条（其中工单 1 关联 EDR 与 NDR 同源告警 2 条）。事件详情如下：",
		Events: []MDREventTicket{
			{
				Title: "192.168.24.103 银狐 / NanoCore 恶意家族活动与恶意域名通信事件",
				Alerts: []MDRAlertEvidence{
					{
						LogName: "检测到 NanoCore 恶意家族活动事件", LogType: "恶意程序 / 威胁情报",
						AlertTime: "2026-11-30 00:20:14", SourceIP: "192.168.24.103",
						Engine: "EDR", Status: "未处置", RiskLevel: "高危",
						SnowID: "7850190908588449792", MergeCount: "166 次", EndTime: "2026-11-30 13:19:11",
						AssetName: "asiainfo-PC", AssetType: "终端 / PC 主机", OrgName: "默认租户总部",
						DeviceID: "E34E7CA2981C43E9A243", KillChain: "命令控制、目的执行", AttackList: "TA0040",
						ThreatName: "NanoCore 恶意家族", IOCType: "Worm（蠕虫）", IOCValue: "hackerinvasion.f3322.net",
						IOCFamily: "银狐", IOCConfidence: "高危 / 高（TI_DETECT）", IOCRuleID: "0108BP8EVPJLLFTH（至 2026-12-01）",
					},
					{
						LogName: "检测到查询蠕虫相关域名：hackerinvasion.f3322.net", LogType: "恶意程序 / 蠕虫活动",
						AlertTime: "2026-11-30 00:16:39", SourceIP: "192.168.24.103", SourcePort: "50644",
						DestIP: "192.168.24.10", DestPort: "53", Direction: "内对内",
						Engine: "NDR", Status: "未处置", RiskLevel: "高危",
						SnowID: "7850179979339522048", MergeCount: "26 次", EndTime: "2026-11-30 12:19:16",
						AssetName: "WinServer2012-R2", SecurityZone: "DMZ 区", DeviceID: "65D684C7E8324E02BA3D",
						KillChain: "载荷投递", AttackList: "TA0001", Protocol: "DNS",
						IOCType: "蠕虫 / 银狐 C2 域名", IOCValue: "hackerinvasion.f3322.net", IOCConfidence: "高危（TI_DETECT）",
					},
				},
				EventName:  "192.168.24.103 银狐 / NanoCore 恶意家族活动与恶意域名通信事件",
				EventLevel: "高危",
				SourceIP:   "asiainfo-PC(192.168.24.103)",
				DestIP:     "WinServer2012-R2(192.168.24.10) / hackerinvasion[.]f3322[.]net",
				AlertTime:  "2026-11-30 00:16:39 至 2026-11-30 13:19:11",
				Analysis:   "【证据事实】内网终端 192.168.24.103（asiainfo-PC）于 00:16:39 起通过 NDR 检出向内网 DNS 服务器 192.168.24.10:53 持续解析恶意动态域名 hackerinvasion[.]f3322[.]net（合并 26 次），并于 00:20:14 起通过 EDR 检出 NanoCore 恶意家族活动（合并 166 次）；威胁情报库独立确认该域名属「银狐」蠕虫类高危 C2。【分析推断】EDR 与 NDR 两条独立证据链同源互证，构成“域名解析—远控外联”完整失陷活动链。",
				Suggestions: []string{
					"通过 TrustOne 对主机「asiainfo-PC(192.168.24.103)」执行进程终止、文件隔离及网络隔离，并开展全盘查杀与持久化项排查。",
					"在防毒墙（AE）及边界网关封禁恶意域名 hackerinvasion.f3322.net，阻断 192.168.24.103 异常外联。",
					"排查内网 DNS 服务器 192.168.24.10 日志，确认是否存在其他终端解析该恶意域名。",
				},
				DisposalStatus: "待我确认，尚未执行",
				PendingActions: []MDRPendingAction{
					{Target: "192.168.24.103", Device: "TrustOne", Action: "进程终止 / 文件隔离", Evidence: "EDR NanoCore 告警（合并 166 次）+ 银狐高危 IOC", Impact: "可能导致该终端部分进程中断", Status: "待我确认，尚未执行"},
					{Target: "hackerinvasion.f3322.net", Device: "TrustOne / AE", Action: "域名封堵 / 阻断通信", Evidence: "TI_DETECT 高危蠕虫 / 银狐 C2 域名（NDR 合并 26 次）", Impact: "仅阻断恶意动态域名访问，不影响正常业务", Status: "待我确认，尚未执行"},
				},
			},
			{
				Title: "192.168.24.104 检测到可疑的 Taskkill 执行事件",
				Alerts: []MDRAlertEvidence{
					{
						LogName: "检测到可疑的 Taskkill 执行", LogType: "异常行为 / 主机可疑行为",
						AlertTime: "2026-11-30 12:47:52", DestIP: "192.168.24.104",
						Engine: "EDR", Status: "信息不足", RiskLevel: "低危",
						SnowID: "7848656963300384768", MergeCount: "1 次",
						AttackList: "TA0007 / TA0005 / TA0002",
					},
				},
				EventName:  "192.168.24.104 检测到可疑的 Taskkill 执行事件",
				EventLevel: "低危",
				SourceIP:   "未提供",
				DestIP:     "192.168.24.104",
				AlertTime:  "2026-11-30 12:47:52",
				Analysis:   "【证据事实】EDR 引擎上报 192.168.24.104 存在可疑 Taskkill 执行，当前日志缺少进程树、完整命令行及父进程 ID，且无恶意 IOC 与攻击者 IP。【分析推断】Taskkill 既可能用于防御削弱，也可能是正常运维操作，当前证据不足以定性，暂不建议直接封禁。",
				Suggestions: []string{
					"由本地安全工程师登录 192.168.24.104 核查 12:47:52 前后的进程创建日志与命令行参数，确认是否为合法运维操作。",
					"排查 192.168.24.104 与失陷终端 192.168.24.103 是否存在东西向通信。",
				},
				DisposalStatus: "待本地取证核查，暂未下发阻断处置",
			},
		},
	}

	doc := renderMDRDailyReportHTML(data)
	if err := validateMDRBodyStructure(doc); err != nil {
		t.Fatalf("rendered daily report failed structure check: %v", err)
	}
	for _, want := range []string{
		"ai-senso-mdr-cover",
		"一、安全运营总结",
		"二、安全运营详情",
		"告警类型TOP分布",
		"告警详情（共 2 条关联告警，点击左侧箭头展开/折叠）",
		`<details class="ai-senso-mdr-xdr-item" open>`,
		`<details class="ai-senso-mdr-xdr-item">`,
		"【亚信安全 安全运营事件通告】",
		"名词解释",
	} {
		if !strings.Contains(doc, want) {
			t.Fatalf("rendered daily report missing expected token %q", want)
		}
	}
	if out := os.Getenv("MDR_PREVIEW_OUT"); out != "" {
		if err := os.WriteFile(out, []byte(doc), 0644); err != nil {
			t.Fatalf("write preview file %q: %v", out, err)
		}
	}
}

func TestParseMDRDailyReportJSONStrictValidation(t *testing.T) {
	// Unknown nested keys (e.g. LLM guessing src_ip / attacker_ip / alert_name) must fail loudly
	badCases := []struct {
		name string
		raw  string
	}{
		{
			name: "unknown_event_src_ip",
			raw:  `{"events":[{"event_name":"test","src_ip":"1.1.1.1"}]}`,
		},
		{
			name: "unknown_alert_row_attacker_ip",
			raw:  `{"alert_rows":[{"name":"test","attacker_ip":"1.1.1.1"}]}`,
		},
		{
			name: "unknown_alert_evidence_alert_name",
			raw:  `{"events":[{"event_name":"test","alerts":[{"alert_name":"bad"}]}]}`,
		},
		{
			name: "missing_alert_row_alert_name",
			raw:  `{"alert_rows":[{"id":"1","risk_level":"高危"}]}`,
		},
		{
			name: "missing_alert_evidence_log_name",
			raw:  `{"events":[{"event_name":"test","alerts":[{"snow_id":"123"}]}]}`,
		},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseMDRDailyReportJSON(tc.raw); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}

	valid := `{
		"customer_name":"亚信安全",
		"report_period":"2026-11-30",
		"overall_status":"高风险",
		"alert_rows":[{"id":"1","alert_name":"检测到银狐恶意家族活动事件","engine":"EDR","risk_level":"高危","source_ip":"192.168.24.103","dest_ip":"8.8.8.8","count":"306","conclusion":"确认攻击"}],
		"events":[{"event_name":"银狐外联","event_level":"高危","source_ip":"192.168.24.103","dest_ip":"8.8.8.8","alert_time":"2026-11-30 00:15:22","analysis":"test","suggestions":["封禁"],"disposal_status":"待确认","alerts":[{"log_name":"检测到银狐恶意家族活动事件","log_type":"恶意程序","alert_time":"2026-11-30 00:15:22","source_ip":"192.168.24.103","dest_ip":"8.8.8.8","engine":"EDR","risk_level":"高危","snow_id":"123","merge_count":"306"}]}]
	}`
	parsed, err := parseMDRDailyReportJSON(valid)
	if err != nil {
		t.Fatalf("expected valid JSON to parse, got error: %v", err)
	}
	if len(parsed.Events) != 1 || parsed.Events[0].Alerts[0].LogName != "检测到银狐恶意家族活动事件" {
		t.Fatalf("unexpected parsed result: %+v", parsed)
	}
}

func TestRenderMDRFeishuMarkdownAndNoPendingActionsInHTML(t *testing.T) {
	data := &MDRDailyReportData{
		ReportPeriod:    "2026-11-29 15:44:00 至 2026-11-30 15:44:42",
		CoverageSummary: "告警接口分页查询已完成，无上游截断，窗口内告警已完整取出",
		Events: []MDREventTicket{
			{
				EventName:   "银狐/NanoCore 恶意家族 C2 外联",
				EventLevel:  "高",
				SourceIP:    "192.168.24.103（asiainfo-PC）",
				DestIP:      "8.8.8.8:53、192.168.24.10:53",
				AlertTime:   "2026-11-29 00:11:38 至 2026-11-30 15:55:11",
				Analysis:    "4 条高危告警共享 IOC hackerinvasion.f3322.net。",
				Suggestions: []string{"失陷终端隔离核查", "阻断恶意域名解析"},
				PendingActions: []MDRPendingAction{
					{Device: "TrustOne/LinkOne", Target: "192.168.24.103", Action: "终端隔离与恶意进程排查"},
					{Device: "AE 防毒墙", Target: "192.168.24.103", Action: "IP 黑名单封禁"},
				},
			},
		},
	}

	// HTML must NOT render the pending_actions table
	doc := renderMDRDailyReportHTML(data)
	if strings.Contains(doc, "建议处置对象") || strings.Contains(doc, "待确认处置清单") {
		t.Fatalf("HTML daily report must not render pending_actions table")
	}

	// Feishu Markdown must match standard AsiaInfo notification format
	md := renderMDRFeishuMarkdown(data)
	for _, want := range []string{
		"【亚信安全 安全运营事件通告】",
		"**报告类型**：安全运营事件通告（日报）",
		"**告警查询窗口**：2026-11-29 15:44:00 至 2026-11-30 15:44:42",
		"**查询覆盖情况**：告警接口分页查询已完成，无上游截断，窗口内告警已完整取出",
		"**事件数量**：1 个安全事件",
		"**E01 银狐/NanoCore 恶意家族 C2 外联**",
		"事件编号：E01",
		"事件名称：银狐/NanoCore 恶意家族 C2 外联",
		"事件等级：高",
		"源IP：192.168.24.103（asiainfo-PC）",
		"目的IP：8.8.8.8:53、192.168.24.10:53",
		"告警时间：2026-11-29 00:11:38 至 2026-11-30 15:55:11",
		"事件分析：4 条高危告警共享 IOC hackerinvasion.f3322.net。",
		"处置建议：失陷终端隔离核查；阻断恶意域名解析",
		"处置动作（待确认，未执行）：",
		"  TrustOne/LinkOne，目标 192.168.24.103，终端隔离与恶意进程排查",
		"  AE 防毒墙，目标 192.168.24.103，IP 黑名单封禁",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("feishu markdown missing expected line %q\nactual:\n%s", want, md)
		}
	}
}

func TestRenderMDRWeeklyReportHTMLAndStrictJSON(t *testing.T) {
	// Unknown field must fail loudly
	if _, err := parseMDRWeeklyReportJSON(`{"unknown_field":123}`); err == nil {
		t.Fatalf("expected unknown field in weekly data-json to fail")
	}

	data := &MDRWeeklyReportData{
		CustomerName:       "亚信安全（默认租户总部）",
		ReportPeriod:       "2026-11-24 至 2026-11-30",
		OperatorName:       "亚信安全 MDR 安全运营中心",
		OverallStatus:      "高风险",
		TotalAlerts:        4748,
		CriticalAlerts:     20,
		HighAlerts:         684,
		MediumAlerts:       920,
		LowAlerts:          3124,
		TrendDirection:     "上升趋势",
		ExternalAlertCount: 1148,
		ExternalMainType:   "HTTP 弱密码登录尝试与 Web 漏洞攻击",
		InternalAlertCount: 612,
		InternalMainType:   "银狐/NanoCore 恶意家族活动",
		InternalSummaryTip: "需重点排查处置",
		EventClosedCount:   0,
		EventActiveTotal:   3,
		NextPlanSummary:    "持续开展实时安全监测与预警，跟进闭环处置中安全工单。",
		DailyTrend: []MDRWeeklyTrendPoint{
			{Date: "2026/11/24", Count: 420},
			{Date: "2026/11/25", Count: 510},
			{Date: "2026/11/26", Count: 380},
			{Date: "2026/11/27", Count: 640},
			{Date: "2026/11/28", Count: 590},
			{Date: "2026/11/29", Count: 720},
			{Date: "2026/11/30", Count: 1488},
		},
		ExternalAlertTypes: []MDRAlertTypeStat{
			{Name: "HTTP弱密码", Count: 850},
			{Name: "SQL注入攻击", Count: 140},
			{Name: "敏感文件探测", Count: 97},
			{Name: "漏洞攻击", Count: 42},
			{Name: "信息泄露", Count: 19},
		},
		ExternalAttackerIP: []MDRWeeklyAttackerRow{
			{IP: "10.23.69.11", Location: "内网测试区", MainType: "HTTP弱密码 / SQL注入", Count: 982, Ratio: "85.54%"},
			{IP: "10.23.69.45", Location: "内网测试区", MainType: "敏感文件探测", Count: 86, Ratio: "7.49%"},
			{IP: "10.23.71.8", Location: "内网测试区", MainType: "漏洞扫描", Count: 42, Ratio: "3.66%"},
		},
		ExternalTargetIP: []MDRWeeklyTargetRow{
			{IP: "192.168.24.11", AssetName: "WinServer2008（通达OA）", MainType: "HTTP弱密码 / SQL注入 / RCE", Count: 1038, Ratio: "90.42%"},
			{IP: "192.168.24.18", AssetName: "Web-Portal", MainType: "敏感文件探测", Count: 54, Ratio: "4.70%"},
		},
		InternalAlertTypes: []MDRAlertTypeStat{
			{Name: "银狐恶意家族", Count: 306},
			{Name: "NanoCore远控", Count: 205},
			{Name: "恶意DNS外联", Count: 77},
			{Name: "管理共享异常", Count: 15},
			{Name: "可疑进程执行", Count: 9},
		},
		InternalRiskAssets: []MDRWeeklyRiskAssetRow{
			{IP: "192.168.24.103", AssetName: "asiainfo-PC", MainType: "银狐 / NanoCore 恶意家族", Count: 583, Ratio: "95.26%"},
			{IP: "192.168.24.104", AssetName: "Workstation-04", MainType: "释放银狐标志文件", Count: 14, Ratio: "2.29%"},
			{IP: "192.168.24.13", AssetName: "FileSrv-01", MainType: "ADMIN$/C$ 管理共享写权限", Count: 8, Ratio: "1.31%"},
		},
		Events: []MDREventTicket{
			{
				Title:      "192.168.24.103 银狐/NanoCore 恶意家族活动事件",
				EventName:  "192.168.24.103 银狐/NanoCore 恶意家族活动事件",
				EventLevel: "高危",
				SourceIP:   "192.168.24.103（asiainfo-PC）",
				DestIP:     "8.8.8.8:53、192.168.24.10:53",
				AlertTime:  "2026-11-29 00:11:38 至 2026-11-30 15:55:11",
				Analysis:   "终端 192.168.24.103 持续触发银狐（306 次）与 NanoCore（205 次）高危告警，并向内外部 DNS 解析恶意域名 hackerinvasion.f3322.net（威胁情报命中银狐家族蠕虫域名，高置信度）。",
				Suggestions: []string{
					"经确认后通过 TrustOne 对 192.168.24.103 执行终端网络隔离、终止恶意进程并全盘查杀。",
					"在 TrustOne / AE 防毒墙阻断恶意域名 hackerinvasion.f3322.net 通信。",
				},
				DisposalStatus: "待处置",
				Alerts: []MDRAlertEvidence{
					{
						LogName: "检测到银狐恶意家族活动事件", LogType: "恶意程序", AlertTime: "2026-11-29 00:15:22",
						SourceIP: "192.168.24.103", DestIP: "8.8.8.8", DestPort: "53", Direction: "内对外",
						Engine: "EDR/NDR", Status: "未处置", RiskLevel: "高危", SnowID: "7853099706831495168",
						MergeCount: "306 次", IOCType: "域名", IOCValue: "hackerinvasion.f3322.net",
						IOCFamily: "银狐 / 蠕虫", IOCConfidence: "高",
					},
				},
			},
		},
		PolicyOptimizations: []MDRWeeklyPolicyRow{
			{Date: "2026.11.28", Reason: "网段 192.168.24.10 为内部 DNS 服务器，常规解析告警降噪", Category: "告警降噪", Component: "AI XDR", Status: "已闭环"},
			{Date: "2026.11.30", Reason: "关注内部弱口令登录失败及通达OA RCE 高危告警", Category: "新增事件", Component: "AI XDR", Status: "已闭环"},
		},
		ThreatIntelWarnings: []MDRWeeklyIntelWarningRow{
			{Date: "20261130", Title: "P1-银狐恶意家族 C2 域名预警通告", Scope: "全网 Windows 终端及出口 DNS", RiskLevel: "高危", Detail: "已命中 hackerinvasion.f3322.net，建议边界封堵并排查"},
			{Date: "20261130", Title: "P2-通达OA 远程代码执行漏洞风险通告", Scope: "WinServer2008（192.168.24.11）", RiskLevel: "高危", Detail: "建议尽快升级官方安全补丁并重置弱口令"},
		},
		NextPlanItems: []string{
			"跟进处置未闭环安全事件（优先闭环 192.168.24.103 与 192.168.24.11 高危工单）；",
			"持续开展安全监测响应工作；",
			"协助进行安全工单处置闭环；",
		},
	}

	doc := renderMDRWeeklyReportHTML(data)
	if err := validateMDRBodyStructure(doc); err != nil {
		t.Fatalf("weekly report failed structure check: %v", err)
	}
	for _, want := range []string{
		"MDR 安全运营周报",
		"ai-senso-mdr-weekly-card",
		"安全告警风险等级分布",
		"整体告警趋势",
		"外部攻击告警类型分布TOP5",
		"内部风险告警分布TOP5",
		"ai-senso-mdr-blue-table",
		"2.2.1 事件概述",
		"2.2.2 事件详情",
		"2.3 策略优化",
		"2.4 威胁情报预警",
		"三、下一步安全运营计划",
		"1、跟进处置未闭环安全事件",
		"名词解释",
	} {
		if !strings.Contains(doc, want) {
			t.Fatalf("weekly HTML missing expected token %q", want)
		}
	}

	md := renderMDRWeeklyFeishuMarkdown(data)
	if !strings.Contains(md, "安全运营事件通告（周报）") || !strings.Contains(md, "事件编号：E01") {
		t.Fatalf("unexpected weekly feishu markdown:\n%s", md)
	}

	if out := os.Getenv("MDR_WEEKLY_PREVIEW_OUT"); out != "" {
		if err := os.WriteFile(out, []byte(doc), 0644); err != nil {
			t.Fatalf("write weekly preview file %q: %v", out, err)
		}
	}
}
