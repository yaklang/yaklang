// Package aiprojection parses prompts and projects them into provider-visible
// messages before ChatBase sends a request. Its pre-send hook also records cache
// observations and can replace the outgoing message list.
package aiprojection

import (
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/utils"
)

// gCache 是 aiprojection 全局唯一的缓存观察表
// 关键词: aicache, gCache
var gCache = newGlobalCache(defaultMaxRequests)

// gPrinter 是 aiprojection 全局唯一的节流打印器
// 关键词: aicache, gPrinter
var gPrinter = newThrottlePrinter(minPrintInterval)

// Register the combined projection and observation hook once per process.
func init() {
	aispec.RegisterChatBaseHijackHook(ProjectAndObserve)
}

// ProjectAndObserve is the ChatBase pre-send hook. It parses the outer prompt
// once, records cache statistics, then projects the parsed structure into messages.
// ChatBase copies hijacked messages to RawMessages before serializing either
// chat-completions or responses requests. Debug dump I/O runs asynchronously.
func ProjectAndObserve(model, msg string) *aispec.ChatBaseHijackResult {
	if msg == "" {
		return nil
	}
	// Match the process nonce before any schema/cache/replay parser runs.
	// Unauthenticated literals are temporarily opaque, including broken tags.
	prepared, authenticated := prepareProjection(msg, projectionNonce)
	parsed := parseCanonical(prepared)
	split := parsed.CacheSplit()
	// Diagnostics and cache hashes never contain the process secret or escapes.
	split.Original = restoreProjectionText(split.Original)
	split.Bytes = len(split.Original)
	for _, chunk := range split.Chunks {
		chunk.Content = restoreProjectionText(chunk.Content)
		chunk.Bytes = len(chunk.Content)
		chunk.Hash = hashSectionContent(chunk.Section, chunk.Content)
	}
	rep := gCache.Record(split, model)
	// 传 gCache 让 advice 多输出 reusable_aitag_in_dynamic 跨 turn 诊断;
	// gCache 自身已经更新了 dynamicSubtagSightings。
	// 关键词: Observe advice 跨 turn 状态, AITag 漂移诊断
	rep.Advices = buildAdvicesWithCache(rep, split, gCache)
	gPrinter.Trigger(rep)
	utils.Debug(func() {
		// dumpDebug 是文件 I/O，放后台 goroutine 调度；不阻塞同步 hook。
		go dumpDebug(rep, split, gCache)
	})

	// 把本次观测的 SeqId 作为关联 ID 透传给 ChatBase, ChatBase 会把它复制到
	// SSE 末帧 ChatUsage.MirrorCorrelationID 上, 让上层 (例如 cachebench)
	// 用稳定 ID 把 dump 文件 (000XXX.txt 名为 SeqId) 与 token usage 精确 join,
	// 避免之前按数组下标对齐时因 stream-finished 漏 callback 累计错位的归因 bug.
	// 关键词: ProjectAndObserve CorrelationID, dump usage 精确 join
	projectedPrompt, actionTools := projectActionSchemaTags(prepared)
	projectionSections := parsed.Sections()
	if len(actionTools) > 0 {
		projectionSections = parseCanonical(projectedPrompt).Sections()
	}
	projection := Project(ProjectionInput{Sections: projectionSections, ActionTools: actionTools})
	projectedMessages, actionResponsesProjected := expandActionResponseMessages(projection.Messages)
	result := &aispec.ChatBaseHijackResult{}
	if authenticated || strings.Contains(msg, projectionNonce) || projection.Metadata.CacheProjected || len(actionTools) > 0 || actionResponsesProjected {
		result.IsHijacked = true
		result.Messages = projectedMessages
		result.Tools = projection.Tools
	}
	restoreProjectionResult(result)
	// 默认使用服务端隐式前缀缓存: 移除投影生成的 cache_control，保留消息切分、
	// 正文、工具定义和调用历史。显式断点只匹配固定位置，会阻止增长中的历史前缀
	// 参与自动缓存；只有白名单模型才保留显式 cache_control。
	// 调用方显式提供的 RawMessages 仍原样优先，不会被这里改写。
	if !modelUsesExplicitCache(model) {
		for _, message := range result.Messages {
			if parts, ok := message.Content.([]*aispec.ChatContent); ok {
				for _, part := range parts {
					if part != nil {
						part.CacheControl = nil
					}
				}
			}
		}
	}
	result.ImagesPlaced = result.IsHijacked && projection.Metadata.ImagesPlaced
	if rep != nil && rep.SeqId > 0 {
		result.CorrelationID = strconv.FormatInt(rep.SeqId, 10)
	}
	return result
}

// explicitCacheControlModels 是允许保留显式 cache_control 的模型白名单，
// 使用大小写不敏感的子串匹配。默认空表示所有模型都走服务端隐式前缀缓存；
// 只有实测显式断点更优的模型才加入这里。
var explicitCacheControlModels = []string{}

func modelUsesExplicitCache(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" {
		return false
	}
	for _, pattern := range explicitCacheControlModels {
		p := strings.ToLower(strings.TrimSpace(pattern))
		if p != "" && strings.Contains(m, p) {
			return true
		}
	}
	return false
}

// ResetForTest 仅测试使用: 重置全局状态
// 关键词: aicache, ResetForTest
func ResetForTest() {
	gCache = newGlobalCache(defaultMaxRequests)
	gPrinter = newThrottlePrinter(minPrintInterval)
}

// SetMinCachableUserSegmentBytesForTest 仅测试使用: 临时覆盖 P2.1 短 prompt
// 阈值合并阈值 (minCachableUserSegmentBytes), 返回 restore 函数恢复原值.
//
// 跨包测试需要走 4/3 段 happy path 但 fixture 内容很短 (低于默认 1024 byte)
// 时使用; 同包测试可用 cache_projection_test.go 的 disableProjectionThresholdMerge.
//
// 用法:
//
//	restore := aiprojection.SetMinCachableUserSegmentBytesForTest(0)
//	defer restore()
//
// 关键词: aicache, P2.1, 阈值合并, 测试 helper, 跨包覆盖
func SetMinCachableUserSegmentBytesForTest(threshold int) (restore func()) {
	saved := minCachableUserSegmentBytes
	minCachableUserSegmentBytes = threshold
	return func() {
		minCachableUserSegmentBytes = saved
	}
}
