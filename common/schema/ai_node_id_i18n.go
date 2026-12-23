package schema

import (
	"encoding/json"
	"strconv"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

type I18n struct {
	Zh string `json:"zh"`
	En string `json:"en"`
}

// NewI18n builds a bilingual pair for AIOutputI18n / NodeIdVerbose.
// Empty side is filled from the other; both empty returns nil.
func NewI18n(zh, en string) *I18n {
	if zh == "" && en == "" {
		return nil
	}
	if en == "" {
		en = zh
	}
	if zh == "" {
		zh = en
	}
	return &I18n{Zh: zh, En: en}
}

// ToAIOutputMap returns keys matching Front AIOutputI18n / useAINodeLabel (Zh / En).
func (i18n *I18n) ToAIOutputMap() map[string]string {
	if i18n == nil {
		return nil
	}
	return map[string]string{
		"Zh": i18n.Zh,
		"En": i18n.En,
	}
}

type i18nCacheEntry struct {
	once   sync.Once
	result *I18n
}

var i18nDynamicCache sync.Map

const i18nCacheKeyPrefix = "ai_i18n_node_id_"

func getNodeIdI18nFromDB(nodeId string) *I18n {
	db := GetGormProfileDatabase()
	if db == nil {
		return nil
	}
	keyStr := strconv.Quote(i18nCacheKeyPrefix + nodeId)
	var storage GeneralStorage
	if err := db.Where("key = ?", keyStr).First(&storage).Error; err != nil {
		return nil
	}
	val := storage.Value
	if val == "" {
		return nil
	}
	unquoted, err := strconv.Unquote(val)
	if err != nil {
		unquoted = val
	}
	var result I18n
	if err := json.Unmarshal([]byte(unquoted), &result); err != nil {
		return nil
	}
	if result.Zh == "" && result.En == "" {
		return nil
	}
	return &result
}

func saveNodeIdI18nToDB(nodeId string, i18n *I18n) {
	db := GetGormProfileDatabase()
	if db == nil {
		return
	}
	raw, err := json.Marshal(i18n)
	if err != nil {
		return
	}
	keyStr := strconv.Quote(i18nCacheKeyPrefix + nodeId)
	valueStr := strconv.Quote(string(raw))
	db.Model(&GeneralStorage{}).Where("key = ?", keyStr).Assign(map[string]interface{}{
		"key": keyStr, "value": valueStr,
	}).FirstOrCreate(&GeneralStorage{})
}

var nodeIdMapper = map[string]*I18n{
	"context_compression_warning": {
		Zh: "上下文压缩警告",
		En: "Context Compression Warning",
	},
	"react_recovery_warning": {
		Zh: "Agent Recovery Warning",
		En: "Agent Recovery Warning",
	},
	"todo_added": {
		Zh: "待办任务",
		En: "TODO Added",
	},
	"todo_doing": {
		Zh: "待办进行中",
		En: "TODO In Progress",
	},
	"todo_completed": {
		Zh: "待办完成",
		En: "TODO Completed",
	},
	"todo_reason": {
		Zh: "进展",
		En: "Progress",
	},
	"task-dependency": {
		Zh: "任务依赖",
		En: "Task Dependency",
	},
	"http_flow": {
		Zh: "HTTP 数据包",
		En: "HTTP Flow",
	},
	"directly_call_tool_params": {
		Zh: "快速工具调用",
		En: "Direct Tool Call",
	},
	"loading_skills_names": {
		Zh: "加载技能列表",
		En: "Loading Skills List",
	},
	"load_skill_resources_path": {
		Zh: "额外加载技能资源",
		En: "Load Extra SKILL Resource",
	},
	"load_skill_resources_type": {
		Zh: "技能资源类型",
		En: "Skill Resource Type",
	},
	"load_skill_resources_pattern": {
		Zh: "技能资源搜索模式",
		En: "Skill Resource Search Pattern",
	},
	"load_skill_resources_skill_name": {
		Zh: "技能资源范围",
		En: "Skill Resource Scope",
	},
	"internet_research": {
		Zh: "互联网调研",
		En: "Internet Research",
	},
	"internet-research": {
		Zh: "互联网调研",
		En: "Internet Research",
	},
	"load_capability": {
		Zh: "加载能力",
		En: "Loading Capabilities",
	},
	"sub_react_agents_report": {
		Zh: "子 Agent 执行汇报",
		En: "Sub Agents Execution Report",
	},
	// Legacy wait stream node id retained for replaying older sessions.
	"sub_react_agents_wait": {
		Zh: "等待子 Agent",
		En: "Waiting for Sub Agents",
	},
	"dispatch_sub_react_agents": {
		Zh: "下发子 Agent",
		En: "Dispatch Sub Agents",
	},
	"sub_react_agent_goal": {
		Zh: "子 Agent 任务目标",
		En: "Sub Agent Goal",
	},
	"load_tool": {
		Zh: "加载工具",
		En: "Loading Tools",
	},
	"query_mcp_servers": {
		Zh: "查询 MCP 服务器",
		En: "Query MCP Servers",
	},
	"query_mcp_tools": {
		Zh: "查询 MCP 工具",
		En: "Query MCP Tools",
	},
	"loading_skills_name": {
		Zh: "加载技能",
		En: "Loading Skills",
	},
	"change_skill_view_offset_name": {
		Zh: "技能视图技能名",
		En: "Skill View Skill Name",
	},
	"change_skill_view_offset_value": {
		Zh: "技能视图偏移",
		En: "Skill View Offset",
	},
	"perception": {
		Zh: "意图感知",
		En: "Perception",
	},
	"flow-findings": {
		Zh: "流量分析发现",
		En: "Flow Analysis Findings",
	},
	"intent": {
		Zh: "意图识别",
		En: "Intent Recognition",
	},
	"intent_analysis": {
		Zh: "意图分析",
		En: "Intent Analysis",
	},
	"intent_finalized": {
		Zh: "意图识别完成",
		En: "Intent Finalized",
	},
	"intent_recognition_finalized": {
		Zh: "意图识别完成",
		En: "Intent Recognition Finalized",
	},
	"intent_recommended_tools": {
		Zh: "推荐工具",
		En: "Recommended Tools",
	},
	"intent_recommended_forges": {
		Zh: "推荐蓝图",
		En: "Recommended Forges",
	},
	"intent_context_enrichment": {
		Zh: "能力上下文",
		En: "Capability Context",
	},
	"search_capabilities": {
		Zh: "能力搜索",
		En: "Capability Search",
	},
	"search_capabilities_start": {
		Zh: "开始搜索能力",
		En: "Capability Search Started",
	},
	"search_capabilities_analysis": {
		Zh: "能力意图分析",
		En: "Capability Intent Analysis",
	},
	"search_capabilities_completed": {
		Zh: "能力搜索完成",
		En: "Capability Search Completed",
	},
	"load_capability_intent_analysis": {
		Zh: "能力候选分析",
		En: "Capability Candidate Analysis",
	},
	"[LOAD_CAPABILITY_INTENT_DONE]": {
		Zh: "能力候选已识别",
		En: "Capability Candidates Identified",
	},
	"web_search_recommended": {
		Zh: "建议使用网页搜索",
		En: "Web Search Recommended",
	},
	"semantic_search_yaklang_samples": {
		Zh: "Yaklang样本语义搜索",
		En: "Yaklang Samples Semantic Search",
	},
	"search-relative-knowledge-base": {
		Zh: "选择相关知识库",
		En: "Search Relative Knowledge Base",
	},
	"rewrite_user_query_for_knowledge_enhance": {
		Zh: "知识增强：重写用户查询",
		En: "Knowledge Enhance: Rewrite User Query",
	},
	"interval-review": {
		Zh: "进度检查",
		En: "Progress Check",
	},
	"infra-file-write": {
		Zh: "写入文件",
		En: "Write File",
	},
	"infra-file-modify": {
		Zh: "修改文件",
		En: "Modify File",
	},
	"infra-file-insert": {
		Zh: "插入文件内容",
		En: "Insert File Content",
	},
	"infra-file-delete": {
		Zh: "删除文件内容",
		En: "Delete File Content",
	},
	"infra-code-verify": {
		Zh: "验证代码",
		En: "Verify Code",
	},
	"code-audit-recon": {
		Zh: "项目探索",
		En: "Project Recon",
	},
	"code-audit-scan": {
		Zh: "代码审计扫描",
		En: "Code Audit Scan",
	},
	"code-audit-verify": {
		Zh: "漏洞验证",
		En: "Vulnerability Verify",
	},
	"code-audit-report": {
		Zh: "审计报告",
		En: "Audit Report",
	},
	"knowledge-compress": {
		Zh: "压缩精炼",
		En: "Knowledge Compress",
	},
	"reference_material": {
		Zh: "参考资料",
		En: "Reference Material",
	},
	"human_readable_result": {
		Zh: "结果摘要",
		En: "Human Readable Result",
	},
	"delivery_files_snapshot": {
		Zh: "交付文件",
		En: "Delivery Files",
	},
	"plan-facts": {
		Zh: "事实",
		En: "Plan Facts",
	},
	"plan-document": {
		Zh: "任务执行指导文档",
		En: "Guidance Document",
	},
	"plan-tasks": {
		Zh: "任务计划",
		En: "Task Plan",
	},
	"plan-mode": {
		Zh: "规划模式",
		En: "Plan Mode",
	},
	"plan-evidence": {
		Zh: "证据",
		En: "Plan Evidence",
	},
	"plan-recon": {
		Zh: "侦察工具执行",
		En: "Recon Tool Execution",
	},
	"plan-web-search": {
		Zh: "联网搜索",
		En: "Web Search",
	},
	"plan-file-ops": {
		Zh: "文件检索",
		En: "File Operations",
	},
	"infosec-recon-tool": {
		Zh: "侦察工具执行",
		En: "Recon Tool Execution",
	},
	"infosec-api-pool": {
		Zh: "API 池整理",
		En: "API Pool Collecting",
	},
	"infosec-js-crawl": {
		Zh: "JS 爬取分析",
		En: "JS Crawl Analysis",
	},
	"semantic_questions": {
		Zh: "语义搜索条件",
		En: "Semantic Search Questions",
	},
	"search_patterns": {
		Zh: "代码搜索条件",
		En: "Search Patterns",
	},
	"semantic_search_code": {
		Zh: "代码语义搜索",
		En: "Semantic Code Search",
	},
	"init-search-code-sample": {
		Zh: "初始化代码样本搜索",
		En: "Initialize Code Sample Search",
	},
	"init-search-rule-sample": {
		Zh: "初始化规则样本搜索",
		En: "Initialize Rule Sample Search",
	},
	"syntaxflow-rule": {
		Zh: "SyntaxFlow 规则",
		En: "SyntaxFlow Rule",
	},
	"code_sample_title": {
		Zh: "代码样本",
		En: "Code Sample",
	},
	"mcp-loader": {
		Zh: "MCP加载器",
		En: "MCP Loader",
	},
	"java_decompiler": {
		Zh: "Java反编译器",
		En: "Java Decompiler",
	},
	"java-decompile-jar": {
		Zh: "JAR 反编译",
		En: "Decompile JAR",
	},
	"java-list-files": {
		Zh: "列出 Java 文件",
		En: "List Java Files",
	},
	"java-read-file": {
		Zh: "读取 Java 文件",
		En: "Read Java File",
	},
	"java-rewrite-file": {
		Zh: "重写 Java 文件",
		En: "Rewrite Java File",
	},
	"java-check-syntax": {
		Zh: "Java 语法检查",
		En: "Check Java Syntax",
	},
	"java-compare-backup": {
		Zh: "对比备份",
		En: "Compare with Backup",
	},
	"fast-memory-fetch": {
		Zh: "快速记忆检索",
		En: "Fast Memory Fetch",
	},
	"grep_yaklang_samples": {
		Zh: "搜索Yaklang样本",
		En: "Search Yaklang Samples",
	},
	"search_yaklang_samples": {
		Zh: "RAG 语义搜索Yaklang样本",
		En: "RAG Semantic Search Yaklang Samples",
	},
	"grep_samples_result": {
		Zh: "样本搜索结果",
		En: "Sample Search Result",
	},
	"query_yaklang_document": {
		Zh: "查询 Yaklang 文档",
		En: "Query Yaklang Document",
	},
	"yaklang-init-search": {
		Zh: "初始化样例搜索",
		En: "Init Sample Search",
	},
	"yaklang-run-self-test": {
		Zh: "运行自测",
		En: "Run Self-Test",
	},
	"batch-compress": {
		Zh: "记忆压缩",
		En: "Memory Compression",
	},
	"write_yaklang_code": {
		Zh: "编写 Yaklang 代码",
		En: "Writing Yaklang",
	},
	"default": {
		Zh: "通用",
		En: "General",
	},
	// 从注释中的 AIStreamNodeIdToLabel 获取的 nodeId
	"re-act-loop": {
		Zh: "推理与行动",
		En: "Reason and Act",
	},
	"call-forge": {
		Zh: "智能应用",
		En: "AI Forge",
	},
	"call-tools": {
		Zh: "工具调用",
		En: "Tool Call",
	},
	"generating-tool-call-params": {
		Zh: "生成工具参数",
		En: "Generating Params",
	},
	"review": {
		Zh: "审查系统",
		En: "Review System",
	},
	"liteforge": {
		Zh: "轻量智能应用",
		En: "Lite Forge",
	},
	"directly_answer": {
		Zh: "直接回答",
		En: "Direct Answer",
	},
	"memory-reducer": {
		Zh: "记忆裁剪",
		En: "Memory Reducer",
	},
	"memory-timeline": {
		Zh: "记忆浓缩",
		En: "Memory Timeline",
	},
	"execute": {
		Zh: "执行",
		En: "Execute",
	},
	"summary": {
		Zh: "总结",
		En: "Summary",
	},
	"summary-status": {
		Zh: "状态总结",
		En: "Status Summary",
	},
	"summary-short": {
		Zh: "简短总结",
		En: "Short Summary",
	},
	"summary-long": {
		Zh: "任务总结",
		En: "Task Summary",
	},
	"create-subtasks": {
		Zh: "创建子任务",
		En: "Create Subtasks",
	},
	"freedom-plan-review": {
		Zh: "计划审查",
		En: "Plan Review",
	},
	"dynamic-plan": {
		Zh: "动态规划",
		En: "Dynamic Plan",
	},
	"re-act-verify": {
		Zh: "核实结果",
		En: "Verify Results",
	},
	"result": {
		Zh: "结果输出",
		En: "Result Output",
	},
	"plan": {
		Zh: "任务规划",
		En: "Task Planning",
	},
	"main-plan": {
		Zh: "主任务",
		En: "Main Plan",
	},
	"plan-review": {
		Zh: "任务规划反思",
		En: "Plan Review",
	},
	"plan-review-status": {
		Zh: "计划审查状态",
		En: "Plan Review Status",
	},
	"plan-review-reason": {
		Zh: "计划审查依据",
		En: "Plan Review Reason",
	},
	"plan-review-decision": {
		Zh: "计划审查结论",
		En: "Plan Review Decision",
	},
	"task-review": {
		Zh: "任务反思",
		En: "Task Review",
	},
	"task-review-status": {
		Zh: "任务审查状态",
		En: "Task Review Status",
	},
	"task-review-reason": {
		Zh: "任务审查依据",
		En: "Task Review Reason",
	},
	"task-review-adjustment": {
		Zh: "后续任务调整",
		En: "Pending Task Adjustment",
	},
	"task-review-decision": {
		Zh: "任务审查结论",
		En: "Task Review Decision",
	},
	"main-plan-goal": {
		Zh: "主任务目标",
		En: "Main Plan Target",
	},
	"decision": {
		Zh: "决策",
		En: "Decision",
	},
	"output": {
		Zh: "通用输出",
		En: "General Output",
	},
	"forge": {
		Zh: "智能应用",
		En: "AI Forge",
	},
	"re-act-loop-thought": {
		Zh: "思考",
		En: "Thought",
	},
	"thought": {
		Zh: "思考",
		En: "Thought",
	},
	"re-act-loop-answer-payload": {
		Zh: "AI 响应",
		En: "AI Response",
	},
	"file_edit": {
		Zh: "文件改动",
		En: "File Edit",
	},
	"http-flow-analysis-evidence": {
		Zh: "HTTP 流量分析证据",
		En: "HTTP Flow Analysis Evidence",
	},
	"http-flow-query": {
		Zh: "流量查询",
		En: "Flow Query",
	},
	"http-flow-detail": {
		Zh: "流量详情",
		En: "Flow Detail",
	},
	"http-flow-match": {
		Zh: "流量匹配",
		En: "Flow Match",
	},
	"fuzz-test": {
		Zh: "Fuzz 测试",
		En: "Fuzz Test",
	},
	"set-http-request": {
		Zh: "设置 HTTP 请求",
		En: "Set HTTP Request",
	},
	"modify-http-request": {
		Zh: "修改 HTTP 请求",
		En: "Modify HTTP Request",
	},
	"generate-risk": {
		Zh: "生成漏洞风险",
		En: "Generate Risk",
	},
	"enhance-query": {
		Zh: "知识增强",
		En: "Knowledge Enhancement",
	},

	// 从代码中找到的其他 nodeId
	"action": {
		Zh: "行动",
		En: "Action",
	},
	"iteration": {
		Zh: "迭代",
		En: "Iteration",
	},
	"knowledge": {
		Zh: "知识",
		En: "Knowledge",
	},
	"yakit": {
		Zh: "Yakit 执行结果",
		En: "Yakit Execution Result",
	},
	"status": {
		Zh: "状态",
		En: "Status",
	},
	"plan-executing-loading-status-key": {
		Zh: "计划执行状态",
		En: "Plan Execution Status",
	},
	"permission": {
		Zh: "权限",
		En: "Permission",
	},
	"review-require": {
		Zh: "审查请求",
		En: "Review Required",
	},
	"review-release": {
		Zh: "审查释放",
		En: "Review Release",
	},
	"filesystem": {
		Zh: "文件系统",
		En: "File System",
	},
	"stream-finished": {
		Zh: "流结束",
		En: "Stream Finished",
	},
	"prompt": {
		Zh: "提示",
		En: "Prompt",
	},
	"system": {
		Zh: "系统",
		En: "System",
	},
	"ai-reviewer": {
		Zh: "AI 审查员",
		En: "AI Reviewer",
	},
	"queue_info": {
		Zh: "队列信息",
		En: "Queue Info",
	},
	"timeline": {
		Zh: "时间线",
		En: "Timeline",
	},
	"risk-control": {
		Zh: "风险控制",
		En: "Risk Control",
	},
	"task-analyst": {
		Zh: "任务分析",
		En: "Task Analyst",
	},
	"write_code": {
		Zh: "编写代码",
		En: "Write Code",
	},
	"modify_code": {
		Zh: "修改代码",
		En: "Modify Code",
	},
	"query_document": {
		Zh: "查询文档",
		En: "Query Document",
	},
	"yakdoc_search": {
		Zh: "搜索标准库 API",
		En: "Search Yakdoc APIs",
	},
	"yakdoc_get_all_library_names": {
		Zh: "列出标准库",
		En: "List Yak Libraries",
	},
	"yakdoc_library_details": {
		Zh: "查询库概览",
		En: "Yakdoc Library Details",
	},
	"yakdoc_function_details": {
		Zh: "查询函数文档",
		En: "Yakdoc Function Details",
	},
	"yakdoc_variable_details": {
		Zh: "查询变量文档",
		En: "Yakdoc Variable Details",
	},
	"focus-on": {
		Zh: "专注",
		En: "Focus On",
	},
	"lose-focus": {
		Zh: "通用模式",
		En: "Lose Focus",
	},
	"react_task_mode_changed": {
		Zh: "任务执行模式变更",
		En: "Task Execution Mode Changed",
	},
	"react_task_status_changed": {
		Zh: "任务状态变更",
		En: "ReAct Task Status Changed",
	},
	"react_task_enqueue": {
		Zh: "任务入队",
		En: "ReAct Task Enqueue",
	},
	"react_task_dequeue": {
		Zh: "任务出队",
		En: "ReAct Task Dequeue",
	},
	"react_task_created": {
		Zh: "任务创建",
		En: "ReAct Task Created",
	},
	"react_task_cleared": {
		Zh: "任务队列清空",
		En: "ReAct Task queue Cleared",
	},
	// 日志级别相关的 nodeId
	"info": {
		Zh: "信息",
		En: "Info",
	},
	"warning": {
		Zh: "警告",
		En: "Warning",
	},
	"error": {
		Zh: "错误",
		En: "Error",
	},
	"debug": {
		Zh: "调试",
		En: "Debug",
	},
	"trace": {
		Zh: "跟踪",
		En: "Trace",
	},
	"fatal": {
		Zh: "致命错误",
		En: "Fatal",
	},

	// 动态生成的工具相关 nodeId 模式
	"tool-stdout": {
		Zh: "工具标准输出",
		En: "Tool Standard Output",
	},
	"tool-stderr": {
		Zh: "工具标准错误",
		En: "Tool Standard Error",
	},

	// 工具调用相关的具体 nodeId (这些是动态生成的，但可以提供通用翻译)
	"tool-print-stdout": {
		Zh: "打印工具输出",
		En: "Print Tool Output",
	},
	"tool-print-stderr": {
		Zh: "打印工具错误",
		En: "Print Tool Error",
	},

	// 其他在代码中发现的 nodeId
	"event_trigger_node": {
		Zh: "事件触发节点",
		En: "Event Trigger Node",
	},
	"mirror_trigger_node": {
		Zh: "镜像触发节点",
		En: "Mirror Trigger Node",
	},
	"scan-progress": {
		Zh: "扫描进度",
		En: "Scan Progress",
	},
	"plan_error": {
		Zh: "计划错误",
		En: "Plan Error",
	},
	"plan_warning": {
		Zh: "计划警告",
		En: "Plan Warning",
	},
	"plan_execution": {
		Zh: "计划执行",
		En: "Plan Execution",
	},
	"tool_execution": {
		Zh: "工具执行",
		En: "Tool Execution",
	},
	"directly_answer_required": {
		Zh: "需要直接回答",
		En: "Direct Answer Required",
	},
	"re-select-tool": {
		Zh: "重新选择工具",
		En: "Re-select Tool",
	},
	"re-select-tool-failed": {
		Zh: "重新选择工具失败",
		En: "Re-select Tool Failed",
	},
	"error-calling-tool": {
		Zh: "调用工具错误",
		En: "Error Calling Tool",
	},
	"document_query_results": {
		Zh: "文档查询结果",
		En: "Document Query Results",
	},
	"gen_code": {
		Zh: "生成代码",
		En: "Generate Code",
	},
	"tool-result-history": {
		Zh: "工具结果历史",
		En: "Tool Result History",
	},
	"tool-params": {
		Zh: "工具参数",
		En: "Tool Parameters",
	},
	"tool-result": {
		Zh: "工具结果",
		En: "Tool Result",
	},
	"verification": {
		Zh: "验证",
		En: "Verification",
	},
	"evidence_content": {
		Zh: "记录",
		En: "Recording Evidence",
	},
	"answer": {
		Zh: "回答",
		En: "Answer",
	},
	"base": {
		Zh: "基础",
		En: "Base",
	},
	"wrong-tool": {
		Zh: "错误工具",
		En: "Wrong Tool",
	},

	// AddToTimeline 中使用的 nodeId (去除重复项)
	"directly-answer": {
		Zh: "直接回答",
		En: "Direct Answer",
	},
	"finish": {
		Zh: "完成",
		En: "Finish",
	},
	"USER-Original-Query": {
		Zh: "用户原始查询",
		En: "User Original Query",
	},
	"code_modified": {
		Zh: "代码修改",
		En: "Code Modified",
	},
	"note": {
		Zh: "备注",
		En: "Note",
	},

	// 工具调用相关的 timeline nodeId
	"call[*] error": {
		Zh: "调用错误",
		En: "Call Error",
	},

	// 其他发现的 nodeId
	"re-act-runtime": {
		Zh: "ReAct 运行时",
		En: "ReAct Runtime",
	},
	"react-task": {
		Zh: "ReAct 任务",
		En: "ReAct Task",
	},

	"yaklang-code": {
		Zh: "Yaklang 代码",
		En: "Yaklang Code",
	},
	"report_generating": {
		Zh: "报告生成",
		En: "Report Generating",
	},
	"report-content": {
		Zh: "报告内容",
		En: "Report Content",
	},
	"report-finish": {
		Zh: "报告已完成",
		En: "Report Finished",
	},
	"report-read-reference": {
		Zh: "读取报告参考",
		En: "Read Report Reference",
	},
	"report-grep-reference": {
		Zh: "检索报告参考",
		En: "Grep Report Reference",
	},
	"skill-audit-phase1": {
		Zh: "Skill 审计探索",
		En: "Skill Audit Explore",
	},
	"skill-audit-phase2": {
		Zh: "Skill 静态分析",
		En: "Skill Static Analysis",
	},
	"skill-audit-findings": {
		Zh: "Skill 审计发现",
		En: "Skill Audit Findings",
	},
	"skill-audit-report": {
		Zh: "Skill 审计报告",
		En: "Skill Audit Report",
	},
	"python-script": {
		Zh: "Python 脚本",
		En: "Python Script",
	},
	"write_python_script": {
		Zh: "编写 Python 脚本",
		En: "Write Python Script",
	},
	"plan_exec_fail": {
		Zh: "任务规划执行失败",
		En: "plan and execute failed",
	},
	"re_act_fail": {
		Zh: "ReAct 任务执行中断",
		En: "ReAct Task Execution Interrupted",
	},
	"re_act_success": {
		Zh: "ReAct 任务执行成功",
		En: "ReAct Task Execution Success",
	},
	"knowledge_enhance": {
		Zh: "知识增强",
		En: "Knowledge Enhancement",
	},
	"knowledge-single-relevance": {
		Zh: "知识相关性分析",
		En: "Knowledge Relevance Analysis",
	},
	"knowledge-chunk-relevance": {
		Zh: "知识分片相关性分析",
		En: "Knowledge Chunk Relevance Analysis",
	},
	"http_flow_analyze": {
		Zh: "HTTP 流量分析",
		En: "HTTP Flow Analyze",
	},
	"ai-error": {
		Zh: "AI 调用错误",
		En: "AI Invocation Error",
	},
	"rate-limit": {
		Zh: "请求限频",
		En: "Rate Limited",
	},
	"daily-token-exceeded": {
		Zh: "日额度超限",
		En: "Daily Token Exceeded",
	},
	"notify": {
		Zh: "系统通知",
		En: "System Notification",
	},
	// 429 通知类型：与 aicommon.notify429Type* 常量对齐，作为 notify 事件的
	// NodeId，由 NodeIdAndTypeToI18n 翻译为 NodeIdVerbose 供前端 i18n 展示。
	"rate_limited": {
		Zh: "限流",
		En: "Rate Limited",
	},
	"quota_exceeded": {
		Zh: "额度耗尽",
		En: "Quota Exceeded",
	},
	"network_error": {
		Zh: "网络错误",
		En: "Network Error",
	},
	"api_error": {
		Zh: "API 错误",
		En: "API Error",
	},
	"authentication_failed": {
		Zh: "鉴权失败",
		En: "Authentication Failed",
	},
}

var eventTypeMapper = map[EventType]*I18n{
	EVENT_TOOL_CALL_RESULT: {
		Zh: "工具结果",
		En: "Tool Result",
	},
}

// EnsureStreamNodeIdI18n ensures a stream nodeId has i18n translation available
// before events are emitted. The provider is injected by the Emitter and uses
// the Config's own AI callback, so mock callbacks in tests automatically cover it.
func EnsureStreamNodeIdI18n(nodeId string, provider func(string) *I18n) {
	if _, ok := nodeIdMapper[nodeId]; ok {
		return
	}
	if strings.HasPrefix(nodeId, "tool-") &&
		(strings.HasSuffix(nodeId, "-stdout") || strings.HasSuffix(nodeId, "-stderr")) {
		return
	}

	entryI, _ := i18nDynamicCache.LoadOrStore(nodeId, &i18nCacheEntry{})
	entry := entryI.(*i18nCacheEntry)
	entry.once.Do(func() {
		defer func() {
			if r := recover(); r != nil {
				log.Warnf("stream nodeId i18n translation panicked for %q: %v", nodeId, r)
			}
		}()

		if dbResult := getNodeIdI18nFromDB(nodeId); dbResult != nil {
			entry.result = dbResult
			return
		}
		if provider != nil {
			translated := provider(nodeId)
			if translated != nil && (translated.Zh != "" || translated.En != "") {
				entry.result = translated
				saveNodeIdI18nToDB(nodeId, translated)
			}
		}
	})
}

func NodeIdToI18n(nodeId string, isStream bool) *I18n {
	if val, ok := nodeIdMapper[nodeId]; ok {
		return val
	}

	if isStream && strings.HasPrefix(nodeId, "tool-") {
		if strings.HasSuffix(nodeId, "-stdout") {
			return &I18n{
				Zh: "工具标准输出流",
				En: "Tool Standard Output",
			}
		} else if strings.HasSuffix(nodeId, "-stderr") {
			return &I18n{
				Zh: "工具标准错误流",
				En: "Tool Standard Error",
			}
		}
	}

	if isStream {
		// Pure read path: translation is populated by EnsureStreamNodeIdI18n
		// which runs before stream events are emitted.
		if cached, ok := i18nDynamicCache.Load(nodeId); ok {
			entry := cached.(*i18nCacheEntry)
			if entry.result != nil {
				return entry.result
			}
		}
		if dbResult := getNodeIdI18nFromDB(nodeId); dbResult != nil {
			return dbResult
		}
	}

	return &I18n{
		Zh: nodeId,
		En: nodeId,
	}
}

func NodeIdAndTypeToI18n(nodeId string, eventType EventType, isStream bool) *I18n {
	if eventType == "" {
		return NodeIdToI18n(nodeId, isStream)
	}
	if val, ok := eventTypeMapper[eventType]; ok {
		return val
	}
	return NodeIdToI18n(nodeId, isStream)
}

func (i18n *I18n) I18nToYPB_I18n() *ypb.I18N {
	return &ypb.I18N{
		Zh: i18n.Zh,
		En: i18n.En,
	}
}
