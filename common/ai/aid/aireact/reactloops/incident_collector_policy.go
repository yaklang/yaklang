package reactloops

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/utils"
)

// 终端取证采集（incident_collector）路由策略。
//
// 背景：incident_collector 是 Go 注册的内置工具，不在 profile DB 的 ai_yak_tools
// 索引里，模型既看不到它（Tool Inventory 只展示 TopTools），也搜不到它
// （search_capabilities 走 BM25 查库）。结果是面对采集器端点时，模型只能拿
// do_http_request 手搓协议：探测路由、试鉴权头、猜 POST /v1/jobs 的参数，
// 既低效又对只读采集端点产生攻击性探测流量。
//
// 本策略做两件事：
//  1. 识别「采集器取证」意图（ApplyIncidentCollectorPolicy），把
//     incident_collector 顶到推荐能力最前；
//  2. 在真正执行工具前做硬拦截（GuardCollectorToolCall）：目标命中采集器
//     端点且本轮尚未使用 incident_collector 时，拒绝 do_http_request 一类的
//     通用 HTTP 探测，并把工具 Schema 预加载进最近使用缓存，让模型下一轮
//     能直接调用。
//
// 关键词: incident_collector 路由, 采集器取证, do_http_request 拦截,
//
//	LoopStateRequireIncidentCollector
const (
	// IncidentCollectorToolName 是内置终端取证采集工具名。
	IncidentCollectorToolName = "incident_collector"

	// LoopStateRequireIncidentCollector 标记本轮任务被识别为采集器取证任务。
	LoopStateRequireIncidentCollector = "require_incident_collector_first"

	// LoopStateIncidentCollectorInvoked 标记本轮已经调用过 incident_collector。
	LoopStateIncidentCollectorInvoked = "incident_collector_invoked"
)

// collectorIntentTerms 用于识别「这是在和终端取证采集器打交道」的用户意图。
// 命中任意一个即认为可能是采集器任务；真正的拦截还要叠加端点判定。
//
// 这里刻意不收录裸端口 "8765"：端口扫描类任务也会出现 8765，单凭端口无法
// 区分「采集器取证」与「扫一个恰好跑在 8765 上的服务」。端点判定另有
// IsCollectorEndpointURL 负责端口/路径识别。
var collectorIntentTerms = []string{
	"采集器", "取证", "溯源", "终端取证", "主机取证",
	"incident_collector", "incident collector", "collector",
	"agent_version", "read_only_host",
}

// collectorURLEndpointPrefixes 是采集器固定只读 API 的路径前缀。
var collectorURLEndpointPrefixes = []string{
	"/v1/health",
	"/v1/jobs",
}

// rawCollectorHTTPTools 是「会绕过内置工具、直接手搓采集器协议」的通用工具。
// 只拦这些工具，避免误伤 bash/read_file 等正常能力。
var rawCollectorHTTPTools = map[string]bool{
	"do_http_request": true,
	"simple_crawler":  true,
}

// IsIncidentCollectorTool 判断工具名是否为终端取证采集工具。
func IsIncidentCollectorTool(name string) bool {
	return strings.EqualFold(strings.TrimSpace(name), IncidentCollectorToolName)
}

// IsRawCollectorHTTPTool 判断工具是否属于会手搓采集器协议的通用 HTTP 工具。
func IsRawCollectorHTTPTool(name string) bool {
	return rawCollectorHTTPTools[strings.ToLower(strings.TrimSpace(name))]
}

// DetectCollectorIntent 判断文本是否在描述终端取证采集场景。
func DetectCollectorIntent(text string) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	return containsAnyFold(text, collectorIntentTerms...)
}

// IsCollectorEndpointURL 判断 URL 是否指向采集器的固定只读 API。
// 判定依据（任一即可）：默认端口 8765；路径落在 /v1/health 或 /v1/jobs。
func IsCollectorEndpointURL(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		// 不合法 URL 交给工具自身校验，路由层不做判断。
		return false
	}
	if parsed.Port() == "8765" {
		return true
	}
	path := strings.ToLower(parsed.Path)
	for _, prefix := range collectorURLEndpointPrefixes {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

// collectorTargetMatchesUserQuery 处理采集器部署在非默认端口的情况：
// 用户 query 里同时出现了采集器语义和该 host:port，就把这个端点视为采集器。
func collectorTargetMatchesUserQuery(loop *ReActLoop, raw string) bool {
	if loop == nil || !DetectCollectorIntent(loop.Get("user_query")) {
		return false
	}
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Host == "" {
		return false
	}
	// 必须精确到 host:port：同一台机器上别的端口是另一个服务，不能一并拦截。
	if parsed.Port() == "" {
		return false
	}
	query := strings.ToLower(loop.Get("user_query"))
	return strings.Contains(query, strings.ToLower(parsed.Host))
}

// isCollectorEndpointForLoop 是端点判定的完整版本：默认端口/固定路径，
// 或「用户明确说这是采集器」的 host:port。
func isCollectorEndpointForLoop(loop *ReActLoop, raw string) bool {
	return IsCollectorEndpointURL(raw) || collectorTargetMatchesUserQuery(loop, raw)
}

// incidentCollectorAvailable 判断当前运行时是否真的能加载该工具。
// 工具不可用时不能拦截，否则模型会陷入无解的重试。
func incidentCollectorAvailable(loop *ReActLoop) bool {
	if loop == nil || loop.GetConfig() == nil {
		return false
	}
	manager := loop.GetConfig().GetAiToolManager()
	if manager == nil {
		return false
	}
	tool, err := manager.GetToolByName(IncidentCollectorToolName)
	return err == nil && tool != nil
}

// collectorPolicyActive 判断本轮是否已进入「必须先走 incident_collector」状态。
func collectorPolicyActive(loop *ReActLoop) bool {
	if loop == nil {
		return false
	}
	if strings.TrimSpace(loop.Get(LoopStateRequireIncidentCollector)) == "true" {
		return true
	}
	return DetectCollectorIntent(loop.Get("user_query"))
}

// HasInvokedIncidentCollector 判断本轮是否已经调用过采集工具。
func HasInvokedIncidentCollector(loop *ReActLoop) bool {
	if loop == nil {
		return false
	}
	return strings.TrimSpace(loop.Get(LoopStateIncidentCollectorInvoked)) == "true"
}

// MarkIncidentCollectorInvoked 记录本轮已调用采集工具。
func MarkIncidentCollectorInvoked(loop *ReActLoop) {
	if loop == nil {
		return
	}
	loop.Set(LoopStateIncidentCollectorInvoked, "true")
	loop.Set(LoopStateRequireIncidentCollector, "true")
}

// ApplyIncidentCollectorPolicy 在意图阶段把 incident_collector 顶到推荐能力最前。
// 与 ApplyScriptEditExecutionPolicy 一样，这是推荐顺序调整，不是强制限制；
// 真正的强制在 GuardCollectorToolCall。
func ApplyIncidentCollectorPolicy(loop *ReActLoop, recommendedCaps []string) []string {
	normalized := dedupeCapabilityNames(recommendedCaps)
	if loop == nil {
		return normalized
	}
	if !DetectCollectorIntent(loop.Get("user_query")) {
		return normalized
	}
	if !incidentCollectorAvailable(loop) {
		return normalized
	}
	loop.Set(LoopStateRequireIncidentCollector, "true")
	normalized = moveCapabilityToFront(normalized, IncidentCollectorToolName)
	PreloadIncidentCollector(loop)
	return normalized
}

// PreloadIncidentCollector 把采集工具放进最近使用缓存，让下一轮 prompt
// 直接带上它的参数 Schema，模型无需再猜。
func PreloadIncidentCollector(loop *ReActLoop) bool {
	if loop == nil || loop.GetConfig() == nil {
		return false
	}
	manager := loop.GetConfig().GetAiToolManager()
	if manager == nil {
		return false
	}
	if manager.IsRecentlyUsedTool(IncidentCollectorToolName) {
		return false
	}
	tool, err := manager.GetToolByName(IncidentCollectorToolName)
	if err != nil || tool == nil {
		return false
	}
	loop.RecordRecentlyUsedTool(tool)
	return true
}

// ShouldBlockRawCollectorHTTP 判断这次调用是否应该被拦下来。
func ShouldBlockRawCollectorHTTP(loop *ReActLoop, toolName string, params aitool.InvokeParams) bool {
	if loop == nil || !IsRawCollectorHTTPTool(toolName) {
		return false
	}
	if HasInvokedIncidentCollector(loop) {
		return false
	}
	if !collectorPolicyActive(loop) {
		return false
	}
	if !incidentCollectorAvailable(loop) {
		return false
	}
	return isCollectorEndpointForLoop(loop, collectorURLFromParams(params))
}

// GuardCollectorToolCall 是统一入口：
//   - 调用 incident_collector 时记录状态并放行；
//   - 命中采集器端点却仍用通用 HTTP 工具时，阻断并给出可执行的替代步骤。
//
// 所有工具执行路径（标量、批量、原生函数调用）都在参数校验后调用它。
func GuardCollectorToolCall(loop *ReActLoop, toolName string, params aitool.InvokeParams) error {
	if loop == nil {
		return nil
	}
	if IsIncidentCollectorTool(toolName) {
		MarkIncidentCollectorInvoked(loop)
		return nil
	}
	if !ShouldBlockRawCollectorHTTP(loop, toolName, params) {
		return nil
	}

	rawURL := collectorURLFromParams(params)
	// 被拦时顺手把工具 Schema 预热，模型下一轮就能直接调用，而不是再撞一次墙。
	PreloadIncidentCollector(loop)
	feedback := buildCollectorRoutingFeedback(rawURL)
	if invoker := loop.GetInvoker(); invoker != nil {
		invoker.AddToTimeline("collector_routing_block", feedback)
	}
	return utils.Errorf("%s", feedback)
}

// collectorURLFromParams 从工具参数里取目标 URL，兼容常见大小写与别名。
func collectorURLFromParams(params aitool.InvokeParams) string {
	if params == nil {
		return ""
	}
	for _, key := range []string{"url", "URL", "target", "target_url", "targetURL", "base_url", "baseURL"} {
		if value := strings.TrimSpace(params.GetString(key)); value != "" {
			return value
		}
	}
	return ""
}

// buildCollectorRoutingFeedback 生成给模型看的路由纠偏提示。
func buildCollectorRoutingFeedback(rawURL string) string {
	target := strings.TrimSpace(rawURL)
	if target == "" {
		target = "http://<采集端IP>:8765"
	}
	// base_url 只接受 host:port，这里把路径/查询去掉，避免模型直接抄带路径的地址。
	if parsed, err := url.Parse(target); err == nil && parsed.Host != "" {
		target = parsed.Scheme + "://" + parsed.Host
	}
	return fmt.Sprintf(
		"检测到终端取证采集端点 %s：本轮必须使用内置工具 %s，已拒绝用通用 HTTP 工具手工探测它的接口。\n"+
			"请按固定步骤执行，不要探测路由、不要猜接口、不要更换鉴权头试错：\n"+
			"1. 若 Schema 尚未加载：{\"@action\":\"require_tool\",\"require_tool_payload\":\"%s\"}（工具已加入最近使用缓存，下一轮通常可直接调用）\n"+
			"2. 连接检查：directly_call_tool，directly_call_tool_name=%s，directly_call_tool_params={\"operation\":\"check_connection\",\"base_url\":\"%s\",\"token\":\"<用户提供的64位临时token>\"}\n"+
			"3. 采集前必须先向用户书面说明采集范围与时间窗并取得明确确认，然后 operation=start_collection 且 confirmed=true\n"+
			"4. 之后依次 get_status（轮询至 completed）、fetch_bundle（取回分析 bundle）、cleanup_bundle（清理本地临时副本）\n"+
			"该工具只支持主机与容器的固定只读取证，不能执行命令、不能做漏洞扫描。",
		target, IncidentCollectorToolName, IncidentCollectorToolName, IncidentCollectorToolName, target,
	)
}

// FilterCollectorRawHTTPCapability 供推荐阶段使用：采集器意图明确时，
// 把 do_http_request 从推荐能力里剔除，避免模型顺手选它。
func FilterCollectorRawHTTPCapability(loop *ReActLoop, recommendedCaps []string) []string {
	if loop == nil || !collectorPolicyActive(loop) || HasInvokedIncidentCollector(loop) {
		return recommendedCaps
	}
	if !incidentCollectorAvailable(loop) {
		return recommendedCaps
	}
	filtered := make([]string, 0, len(recommendedCaps))
	for _, name := range recommendedCaps {
		if IsRawCollectorHTTPTool(name) {
			continue
		}
		filtered = append(filtered, name)
	}
	return filtered
}
