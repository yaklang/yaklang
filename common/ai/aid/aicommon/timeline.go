package aicommon

import (
	"cmp"
	"fmt"
	"github.com/google/uuid"
	"strings"
	"sync"
	"sync/atomic"
	"text/template"
	"time"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon/promptloader"
	"github.com/yaklang/yaklang/common/log"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/omap"

	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/ytoken"
	"github.com/yaklang/yaklang/common/schema"
)

type Timeline struct {
	persistMu         sync.Mutex // serialize snapshot + DB write; older saves cannot overwrite a newer receipt
	mu                sync.RWMutex
	timelineID        string              // runtime identity; never persisted or copied
	broadcastReceipts map[string]struct{} // runtime-only; never persisted or copied
	// Runtime observers have independent locks and never enter persistence or prompts.
	itemInputCallbacks      timelineCallbackRegistry[TimelineItemInputEvent]
	freezeCallbacks         timelineCallbackRegistry[TimelineFreezeResult]
	compressFreezeCallbacks timelineCallbackRegistry[TimelineCompressFreezeEvent]
	summaryCallbacks        timelineCallbackRegistry[TimelineSummaryEvent]
	memoryCallbacks         timelineCallbackRegistry[TimelineMemoryEvent]
	// Serializes runtime cache updates and their journal deltas across shared configs.
	toolCacheMu sync.Mutex
	// Serializes AI workspace snapshot diff+append so concurrent CRUD updates
	// cannot create duplicate or out-of-order workspace mutations.
	aiWorkSpaceMu sync.Mutex

	extraMetaInfo    func() string // extra meta info for timeline, like runtime id, etc.
	config           AICallerConfigIf
	trajectoryConfig *Config // original persistent owner, never rebound to nested helpers
	ai               AICaller

	idToTs           *omap.OrderedMap[int64, int64]
	tsToTimelineItem *omap.OrderedMap[int64, *TimelineItem]
	idToTimelineItem *omap.OrderedMap[int64, *TimelineItem]
	// compressedHead 是运行态唯一有效压缩段（single source of truth）
	compressedHead *TimelineCompressedHead
	// compressedHistory 仅用于追溯，不参与当前并列渲染
	compressedHistory []*TimelineCompressedHistoryNode
	sessionMemory     *timelineSessionMemory // shared session extraction ledger; compression input only
	promotedState     *TimelinePromotedState
	freezeState       *TimelineFreezeState
	// Private framing key: persisted only in the internal Timeline snapshot.
	userInputBoundaryKey string
	// Runtime-only cursor for user messages appended through the input journal.
	userInputRevision   uint64
	userInputItemID     int64
	evidenceInitialized bool // namespace survives rollback and empty serialized journals

	// this limit is used to limit the timeline dump content size (in tokens).
	totalDumpContentLimit int64

	// bucketByteSize 为 GroupByMinutes 子桶的字节预算（渲染后的紧凑 Render 字节）。
	// 0 表示使用 TimelineDumpDefaultBucketByteSize；负数表示禁用字节切分（仅按时间桶）。
	// 关键词: bucketByteSize, 字节子桶, prefix cache
	bucketByteSize int64

	// bucketSizer 为动态桶大小决策器。非 nil 时优先于 bucketByteSize, 在
	// 同一时间桶内按 sizer 提供的 budget 做切分; 为 nil 时退回固定 budget 路径,
	// 与原行为字节完全等价。该字段仅影响 GroupByMinutes(public 别名) 路径,
	// 显式调用 GroupByMinutesAndBytes(N, X) 时仍走传统固定值 (向后兼容)。
	// 关键词: bucketSizer, 动态桶大小, 主动缓存调优
	bucketSizer BucketSizer

	branchTimeline        atomic.Bool
	memoryCoveredState    string // internal extraction watermark; never rendered into prompts
	memoryFinalizePending bool   // normal completion or interruption still requires memory processing
}

func (m *Timeline) OrderInsertId(id int64, item *TimelineItem) {
	omap.OrderInsert(m.idToTimelineItem, id, item, cmp.Less[int64])
}

func (m *Timeline) OrderInsertTs(ts int64, item *TimelineItem) {
	omap.OrderInsert(m.tsToTimelineItem, ts, item, cmp.Less[int64])
}

// TimelineDumpDefaultBucketByteSize 是 Dump / GroupByMinutes 默认的字节子桶上限（64KB）。
// 用于在同一绝对时间桶内进一步切块，避免短时巨量 tool 输出拖垮单个 open 桶的前缀缓存。
//
// **调优历史 (2026-05)**: 默认值从 16KB 调整为 64KB。
// 原因: dashscope/qwen 的 frozen 段变化会触发整段 user1 重新建块。
// 桶切得越小, 同一时间桶内触发 flush 越多, cache_create 次数越多。
// 离线重放实验 (见 TIMELINE_BUCKET_TUNING.md) 在真实 session (90 events) 上显示:
//   - 16K 默认: net_cost = -1.99M (基线)
//   - 64K 默认: net_cost = -3.12M (省 1.13M, 提升 56%)
//
// 在密集工具场景 (dense_tools, 20 events / 3 min):
//   - 16K 默认: net_cost = +127K (亏损)
//   - 64K 默认: net_cost = -215K (转亏为盈)
//
// 64K 在所有测过的场景里都 ≥ 16K, 不存在劣化。
//
// 关键词: TimelineDumpDefaultBucketByteSize, 字节子桶默认, 主动缓存调优, 64K
const TimelineDumpDefaultBucketByteSize = 64 * 1024

// TimelineDumpLegacyBucketByteSize is the former default. Keep this exported
// value for callers that explicitly configure the historical 16 KiB bucket.
// Deprecated: use an explicit bucket size with SetTimelineBucketByteSize.
const TimelineDumpLegacyBucketByteSize = 16 * 1024

func (m *Timeline) Valid() bool {
	if m == nil {
		return false
	}
	if m.config == nil {
		return false
	}
	if m.ai == nil {
		return false
	}
	return true
}

func (m *Timeline) GetIdToTimelineItem() *omap.OrderedMap[int64, *TimelineItem] {
	return m.idToTimelineItem
}

func (m *Timeline) GetTimelineItemIDs() []int64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	ids := make([]int64, 0, m.idToTimelineItem.Len())
	for _, id := range m.idToTimelineItem.Keys() {
		item, ok := m.idToTimelineItem.Get(id)
		if !ok || item == nil || item.deleted || isPromotableTimelineItem(item) {
			continue
		}
		ids = append(ids, id)
	}
	return ids
}

// GetMaxID 返回当前 timeline 中最大的条目 ID。
// 如果 timeline 为空则返回 0。
func (m *Timeline) GetMaxID() int64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.getMaxIDLocked()
}

func (m *Timeline) getMaxIDLocked() int64 {
	ids := m.idToTimelineItem.Keys()
	maxID := m.frozenThroughLocked()
	for _, id := range ids {
		if id > maxID {
			maxID = id
		}
	}
	if m.compressedHead != nil && m.compressedHead.CoveredEndItemID > maxID {
		maxID = m.compressedHead.CoveredEndItemID
	}
	for _, h := range m.compressedHistory {
		if h != nil && h.CoveredEndItemID > maxID {
			maxID = h.CoveredEndItemID
		}
	}
	return maxID
}

// TruncateAfter retires entries after a checkpoint. A checkpoint inside the
// current summary cannot be restored exactly, so reject it without mutation.
func (m *Timeline) TruncateAfter(checkpointID int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.compressedHead != nil && checkpointID < m.compressedHead.CoveredEndItemID {
		err := fmt.Errorf("cannot truncate timeline at %d inside compressed history through %d", checkpointID, m.compressedHead.CoveredEndItemID)
		log.Warn(err)
		return err
	}
	for _, id := range m.idToTimelineItem.Keys() {
		if id > checkpointID {
			m.retireTimelineItemLocked(id)
		}
	}
	if checkpointID < m.frozenThroughLocked() {
		m.invalidateFreezeFromLocked(checkpointID + 1)
	}
	m.rebuildPromotedStateLocked(m.frozenThroughLocked())
	return nil
}

// Indexes may hold separate objects after restore, or share objects with a
// read view. Replace both references instead of mutating shared tombstones.
func (m *Timeline) retireTimelineItemLocked(id int64) {
	if item, ok := m.idToTimelineItem.Get(id); ok && item != nil {
		copy := *item
		copy.deleted = true
		m.idToTimelineItem.Set(id, &copy)
		if ts, ok := m.idToTs.Get(id); ok {
			m.tsToTimelineItem.Set(ts, &copy)
		}
	}
}

func (m *Timeline) ClearRuntimeConfig() {
	m.ai = nil
	m.config = nil
	m.trajectoryConfig = nil
}

func (m *Timeline) SetAICaller(ai AICaller) {
	if ai == nil {
		log.Error("set ai caller is nil")
		return
	}
	m.ai = ai
}

func (m *Timeline) GetAICaller() AICaller {
	if m.ai == nil {
		return nil
	}
	return m.ai
}

func (m *Timeline) CopyReducibleTimelineWithMemory() *Timeline {
	m.mu.RLock()
	defer m.mu.RUnlock()
	tl := &Timeline{
		config:                m.config,
		idToTs:                m.idToTs.Copy(),
		tsToTimelineItem:      m.tsToTimelineItem.Copy(),
		idToTimelineItem:      m.idToTimelineItem.Copy(),
		compressedHead:        cloneTimelineCompressedHead(m.compressedHead),
		compressedHistory:     cloneTimelineCompressedHistory(m.compressedHistory),
		sessionMemory:         m.sessionMemory,
		memoryCoveredState:    m.memoryCoveredState,
		memoryFinalizePending: m.memoryFinalizePending,
		promotedState:         cloneTimelinePromotedState(m.promotedState),
		freezeState:           cloneTimelineFreezeState(m.freezeState),
		userInputBoundaryKey:  m.userInputBoundaryKey,
		evidenceInitialized:   m.evidenceInitialized,
		totalDumpContentLimit: m.totalDumpContentLimit,
		bucketByteSize:        m.bucketByteSize,
		bucketSizer:           m.bucketSizer,
	}
	tl.branchTimeline.Store(m.branchTimeline.Load())
	return tl
}

func (m *Timeline) SoftDelete(id ...int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, i := range id {
		m.invalidateFreezeFromLocked(i)
		m.retireTimelineItemLocked(i)
	}
	m.rebuildPromotedStateLocked(m.frozenThroughLocked())
}

// CreateSubTimeline 用入参 ids 限定活跃 item 集合，构造一个新的 sub-timeline
// 关键词: CreateSubTimeline, 子 timeline 构造, compressedHead 继承
//
// compressedHead 继承语义：sub-timeline 始终继承主 timeline 的 compressedHead 与 compressedHistory，
// 保证任何派生的 sub.Dump() 都包含完整的压缩记忆，与 ids 解耦。
func (m *Timeline) CreateSubTimeline(ids ...int64) *Timeline {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.createSubTimelineLocked(ids...)
}

func (m *Timeline) createSubTimelineLocked(ids ...int64) *Timeline {
	tl := NewTimeline(m.ai, m.extraMetaInfo)
	tl.userInputBoundaryKey = m.userInputBoundaryKey
	if m.config != nil {
		tl.config = m.config
	}
	tl.ai = m.ai
	tl.bucketByteSize = m.bucketByteSize
	tl.bucketSizer = m.bucketSizer
	tl.compressedHead = cloneTimelineCompressedHead(m.compressedHead)
	tl.compressedHistory = cloneTimelineCompressedHistory(m.compressedHistory)
	tl.sessionMemory = m.sessionMemory
	for _, id := range ids {
		ts, ok := m.idToTs.Get(id)
		if !ok {
			continue
		}
		tl.idToTs.Set(id, ts)
		if ret, ok := m.idToTimelineItem.Get(id); ok {
			tl.OrderInsertId(id, ret)
		}
		if ret, ok := m.tsToTimelineItem.Get(ts); ok {
			tl.OrderInsertTs(ts, ret)
		}
	}

	return tl
}

func (m *Timeline) IsBranchTimeline() bool {
	if m == nil {
		return false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.branchTimeline.Load()
}

func (m *Timeline) markBranchTimeline(branch bool) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.branchTimeline.Store(branch)
}

func (m *Timeline) SoftBindConfig(config AICallerConfigIf, aiCaller AICaller) {
	m.mu.Lock()
	if config != nil {
		m.config = config
		if owner, ok := config.(*Config); ok && m.trajectoryConfig == nil && !m.branchTimeline.Load() && !owner.DisableCreateDBRuntime && owner.PersistentSessionId != "" {
			m.trajectoryConfig = owner
		}
	}
	if utils.IsNil(m.ai) && !utils.IsNil(aiCaller) {
		m.setAICaller(aiCaller)
	}
	m.mu.Unlock()
	if config != nil {
		m.SetTimelineContentLimit(config.GetTimelineContentSizeLimit())
	}
}

func NewTimeline(ai AICaller, extraMetaInfo func() string) *Timeline {
	tl := &Timeline{
		extraMetaInfo:        extraMetaInfo,
		ai:                   ai,
		tsToTimelineItem:     omap.NewOrderedMap(map[int64]*TimelineItem{}),
		idToTimelineItem:     omap.NewOrderedMap(map[int64]*TimelineItem{}),
		idToTs:               omap.NewOrderedMap(map[int64]int64{}),
		promotedState:        newTimelinePromotedState(),
		freezeState:          &TimelineFreezeState{},
		userInputBoundaryKey: newUserInputBoundaryKey(),
	}
	tl.sessionMemory = newTimelineSessionMemory(tl, nil)
	return tl
}

// NewPrivateTimeline starts an empty agent history. It is not a session owner;
// its private source is archived by the parent when that agent is released.
func NewPrivateTimeline(ai AICaller, extraMetaInfo func() string) *Timeline {
	tl := NewTimeline(ai, extraMetaInfo)
	tl.markBranchTimeline(true)
	// Private worker history is still part of the persistent session. Reuse
	// its original owner even when the worker cannot create a DB runtime.
	if parent, ok := ai.(*Config); ok && parent != nil && parent.Timeline != nil {
		parent.Timeline.mu.RLock()
		tl.trajectoryConfig = parent.Timeline.trajectoryConfig
		parent.Timeline.mu.RUnlock()
	}
	return tl
}

func (m *Timeline) ExtraMetaInfo() string {
	if m.extraMetaInfo == nil {
		return ""
	}
	return m.extraMetaInfo()
}

func (m *Timeline) SetTimelineContentLimit(contentSize int64) {
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.totalDumpContentLimit = contentSize
}

// GetTimelineContentLimit returns the threshold used by the pre-prompt
// compression measurement.
func (m *Timeline) GetTimelineContentLimit() int64 {
	if m == nil {
		return 0
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.totalDumpContentLimit
}

// SetTimelineBucketByteSize 设置 GroupByMinutes 在同一时间桶内的字节子桶预算。
// n > 0 时使用该值；n == 0 时恢复默认（TimelineDumpDefaultBucketByteSize）；
// n < 0 时禁用字节切分，仅按分钟时间桶分组（与旧行为一致）。
// 关键词: SetTimelineBucketByteSize, 字节子桶配置
func (m *Timeline) SetTimelineBucketByteSize(n int64) {
	if m == nil {
		return
	}
	m.bucketByteSize = n
}

func (m *Timeline) getEffectiveBucketByteSize() int64 {
	if m == nil {
		return TimelineDumpDefaultBucketByteSize
	}
	if m.bucketByteSize < 0 {
		return -1
	}
	if m.bucketByteSize == 0 {
		return TimelineDumpDefaultBucketByteSize
	}
	return m.bucketByteSize
}

// SetTimelineBucketSizer 设置动态桶大小决策器, 影响 GroupByMinutes 默认路径。
// 传入 nil 等价于禁用动态算法, 退回 SetTimelineBucketByteSize / 默认常量。
//
// 与 SetTimelineBucketByteSize 的关系: 二者并存, sizer 优先级更高 (非 nil 时
// 覆盖固定 byteSize)。显式调用 GroupByMinutesAndBytes(N, X) 仍走固定值,
// 不被 sizer 影响, 用于老路径与单测兼容。
//
// 关键词: SetTimelineBucketSizer, 动态桶大小配置, 主动缓存
func (m *Timeline) SetTimelineBucketSizer(sizer BucketSizer) {
	if m == nil {
		return
	}
	m.bucketSizer = sizer
}

// GetTimelineBucketSizer 返回当前已设置的 sizer (可能为 nil)。
// 关键词: GetTimelineBucketSizer
func (m *Timeline) GetTimelineBucketSizer() BucketSizer {
	if m == nil {
		return nil
	}
	return m.bucketSizer
}

func (m *Timeline) setAICaller(ai AICaller) {
	m.ai = ai
}

func (m *Timeline) PushToolResult(toolResult *aitool.ToolResult) {
	m.mu.Lock()
	var notifications []func()
	defer m.unlockAndNotifyTimeline(&notifications)
	now := time.Now()
	ts := now.UnixMilli()
	for m.tsToTimelineItem.Have(ts) {
		ts++
	}
	id := toolResult.GetID()
	if id <= 0 {
		log.Warnf("push tool result to timeline but id is invalid, id: %v", id)
		return
	}
	if m.idToTs.Have(id) {
		log.Warnf("push tool result to timeline but id already exist, id: %v", id)
	}
	m.idToTs.Set(id, ts)

	item := &TimelineItem{
		createdAt: now,
		value:     toolResult,
	}

	m.pushTimelineItem(ts, toolResult.GetID(), item, &notifications)
}

func (m *Timeline) pushTimelineItem(ts int64, id int64, item *TimelineItem, notifications *[]func()) {
	if item.historyID == "" {
		item.historyID = uuid.NewString()
	}
	m.invalidateFreezeFromLocked(id)
	m.OrderInsertId(id, item)
	m.OrderInsertTs(ts, item)

	m.emitTimelineItemAsync(item)
	m.emitTimelineImagesAsync(item)
	m.collectItemInputCallbackLocked(notifications, item)
}

func (m *Timeline) emitTimelineItemAsync(item *TimelineItem) {
	if m.config != nil {
		emitTimelineItemAsync(m.config.GetEmitter(), item)
	}
}

// emitTimelineImagesAsync is the UI-facing image event. It fires once, when an
// image-bearing item enters Timeline, and never during prompt preparation or a
// model call. Reusing the same image in later requests therefore does not emit
// duplicate image cards.
func (m *Timeline) emitTimelineImagesAsync(item *TimelineItem) {
	if m == nil || m.config == nil || item == nil {
		return
	}
	emitter := m.config.GetEmitter()
	if emitter == nil {
		return
	}
	payload := timelineImageEventPayload(item)
	if payload == nil {
		return
	}
	if tool, ok := item.value.(*aitool.ToolResult); ok {
		if tool.ImageScope != "" {
			payload["scope"] = tool.ImageScope
		}
		if callID := tool.ToolCallID; callID != "" {
			emitter = emitter.PushEventProcesser(func(event *schema.AiOutputEvent) *schema.AiOutputEvent {
				event.CallToolID = callID
				return event
			})
		}
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Warnf("Timeline image async emit panic recovered: %v", r)
			}
		}()
		_, _ = emitter.EmitJSON(schema.EVENT_TYPE_STRUCTURED, "image_context", payload)
	}()
}

func timelineImageEventPayload(item *TimelineItem) map[string]any {
	refs := timelineItemImages(item)
	if len(refs) == 0 {
		return nil
	}
	images := make([]map[string]any, 0, len(refs))
	for _, ref := range refs {
		if ref.Image == nil || ref.Image.ID == "" {
			continue
		}
		images = append(images, map[string]any{
			"image_id":           ref.Image.ID,
			"mime_type":          ref.Image.MIMEType,
			"width":              ref.Image.Width,
			"height":             ref.Image.Height,
			"size_bytes":         ref.Image.SizeBytes,
			"sha256":             ref.Image.SHA256,
			"path":               ref.Image.Path,
			"source":             ref.Image.Source,
			"failed_tool_result": ref.FailedToolResult,
		})
	}
	if len(images) == 0 {
		return nil
	}
	return map[string]any{
		"state":            "attached",
		"timeline_item_id": item.GetID(),
		"history_id":       item.historyID,
		"images":           images,
	}
}

func emitTimelineItemAsync(emitter *Emitter, item *TimelineItem) {
	// Emit timeline item asynchronously to avoid blocking when EventHandler
	// writes to an unbuffered channel that hasn't been consumed yet
	//
	// 关键词: 异步 emit panic 兜底, send on closed channel 兜底, defer recover
	// 这个匿名 goroutine 是测试 cleanup 后产生 send on closed channel panic
	// 的高发路径之一: pushTimelineItem 在主流程已结束、outputChan 已被测试关
	// 闭后仍可能被触发. 即便 Emitter.emit 自身已 defer recover, 这里再加一
	// 层 recover 形成 belt-and-suspenders, 杜绝因 channel 关闭引起的进程退出.
	_, evidence := timelineEvidenceDisplay(item)
	if (!isPromotableTimelineItem(item) || evidence) && emitter != nil {
		go func() {
			defer func() {
				if r := recover(); r != nil {
					log.Warnf("Timeline async emit panic recovered: %v", r)
				}
			}()
			emitter.EmitTimelineItem(item)
		}()
	}
}

func (m *Timeline) PushUserInteraction(stage UserInteractionStage, id int64, systemPrompt string, userExtraPrompt string) {
	m.mu.Lock()
	var notifications []func()
	defer m.unlockAndNotifyTimeline(&notifications)
	now := time.Now()
	ts := now.UnixMilli()
	for m.tsToTimelineItem.Have(ts) {
		ts++
	}
	m.idToTs.Set(id, ts)

	item := &TimelineItem{
		createdAt: now,
		value: &UserInteraction{
			ID:              id,
			SystemPrompt:    systemPrompt,
			UserExtraPrompt: userExtraPrompt,
			Stage:           stage,
		},
	}

	m.pushTimelineItem(ts, id, item, &notifications)
}

// TimelineDumpDefaultIntervalMinutes 是 Dump / String / DumpBefore 默认使用的分桶分钟数
// 关键词: TimelineDumpDefaultIntervalMinutes, Dump 默认 interval
const TimelineDumpDefaultIntervalMinutes = 3

// TimelineDumpDefaultAITagName 是 Dump / String / DumpBefore 默认使用的 aitag tag 名
// 关键词: TimelineDumpDefaultAITagName, Dump aitag tag
const TimelineDumpDefaultAITagName = "TIMELINE"

// Dump 输出 timeline 的 aitag-wrapped 渲染串。
//
// 等价于:
//
//	GroupByMinutes(TimelineDumpDefaultIntervalMinutes).
//	    GetAllRenderable().
//	    RenderWithFrozenBoundary(
//	        TimelineDumpDefaultAITagName,
//	        TimelineFrozenBoundaryTagName,
//	        TimelineFrozenBoundaryNonce,
//	    )
//
// 仅包含 reducer block + interval block，不包含 archive block（archive 暂时不展示在 Dump 中）。
// GroupByMinutes 在 3 分钟时间桶之上叠加默认字节子桶（见 TimelineDumpDefaultBucketByteSize /
// SetTimelineBucketByteSize），短时可切多个 interval 子块以保留前缀缓存。
//
// 输出在含混合 frozen+open 的场景下会自动加上
// <|AI_CACHE_FROZEN_semi-dynamic|>...<|AI_CACHE_FROZEN_END_semi-dynamic|>
// 边界标签把已冻结前缀包起来, 让下游 aicache hijacker 能用简单字符串
// IndexOf 精准定位到 frozen 与 open 的边界, 实现 §7.7.7 双 cc 命中所需
// 的 user1 (frozen prefix) / user2 (open tail) 切分。
//
// 全 frozen / 全 open 场景下不加边界, 保持与原 Render 字节一致, 退化路径
// 让 hijacker 走 2 段拼接 + aibalance 单 cc 兜底。
//
// 关键词: Timeline.Dump, GroupByMinutes 别名, aitag 包裹, 前缀缓存,
//
//	AI_CACHE_FROZEN 边界, hijacker 切割锚点, §7.7.7
func (m *Timeline) Dump() string {
	if m == nil {
		return ""
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.dumpLocked()
}

// DumpForPrompt renders the same raw bucket topology as Dump while applying
// prompt-only bookkeeping noise reduction to interval items.
func (m *Timeline) DumpForPrompt() string {
	if m == nil {
		return ""
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	blocks := m.groupByMinutesAndBytesLocked(TimelineDumpDefaultIntervalMinutes, m.getEffectiveBucketByteSize()).GetAllRenderable()
	return projectTimelineRenderableBlocksForPrompt(blocks).RenderWithFrozenBoundary(
		TimelineDumpDefaultAITagName,
		TimelineFrozenBoundaryTagName,
		TimelineFrozenBoundaryNonce,
	)
}

// DumpRecentForPrompt renders the newest prompt-visible Timeline items within
// a strict token budget. It is intended for speed-priority helper calls that
// only need the latest execution facts and must not inherit the full frozen
// session prefix.
//
// Selection happens from newest to oldest, but the returned items retain their
// original chronological order. Prompt-only noise projection is applied before
// accounting, and raw Timeline state is never mutated. If the newest single
// item exceeds the whole budget, only that item's head and tail are retained so
// the helper prompt remains bounded.
func (m *Timeline) DumpRecentForPrompt(tokenLimit int) string {
	return m.dumpRecentForPrompt(tokenLimit, false, false)
}

// DumpRecentForPromptWithLatestModelReplay is the main ReAct counterpart of
// DumpRecentForPrompt for speed-priority/lightweight decisions. It keeps the
// same hard budget and recent-item ordering while allowing only the newest
// successful decision replay into the projection.
func (m *Timeline) DumpRecentForPromptWithLatestModelReplay(tokenLimit int) string {
	return m.dumpRecentForPrompt(tokenLimit, true, false)
}

// DumpRecentOrdinaryForPrompt is paired with the exact user-input projection in
// lightweight loops. The independent recent-event budget never clips user input.
func (m *Timeline) DumpRecentOrdinaryForPrompt(tokenLimit int, includeLatestModelReplay bool) string {
	return m.dumpRecentForPrompt(tokenLimit, includeLatestModelReplay, true)
}

type TimelineRecentPrompt struct {
	Text   string
	Images []PromptImage
}

func (m *Timeline) DumpRecentOrdinaryWithImages(tokenLimit int, includeLatestModelReplay bool) TimelineRecentPrompt {
	var result TimelineRecentPrompt
	result.Text = m.dumpRecentForPrompt(tokenLimit, includeLatestModelReplay, true, &result.Images)
	return result
}

func (m *Timeline) dumpRecentForPrompt(tokenLimit int, includeLatestModelReplay bool, excludeUserInput bool, imageOutput ...*[]PromptImage) string {
	if m == nil || tokenLimit <= 0 {
		return ""
	}
	m.mu.RLock()
	defer m.mu.RUnlock()

	const (
		header    = "<|TIMELINE_RECENT|>\n"
		footer    = "\n<|TIMELINE_RECENT_END|>"
		truncated = "[older timeline entries omitted]\n"
	)
	baseTokens := MeasureTokens(header + footer)
	if baseTokens >= tokenLimit {
		return ""
	}

	remaining := tokenLimit - baseTokens
	selected := make([]string, 0)
	type imageEntry struct {
		text   string
		images []PromptImage
	}
	var imageEntries []imageEntry
	omitted := false
	var latestReplayID int64
	if includeLatestModelReplay {
		for i := m.tsToTimelineItem.Len() - 1; i >= 0; i-- {
			item, ok := omap.GetByIndex(m.tsToTimelineItem, i)
			if !ok || item == nil || item.deleted {
				continue
			}
			textItem, ok := timelineTextItem(item)
			if ok && strings.TrimSpace(textItem.PromptText) != "" && normalizeTimelinePromptCategory(extractTextEntryType(textItem.Text)) == "MODEL_THINKING" {
				latestReplayID = item.GetID()
				break
			}
		}
	}
	for i := m.tsToTimelineItem.Len() - 1; i >= 0; i-- {
		item, ok := omap.GetByIndex(m.tsToTimelineItem, i)
		if !ok || item == nil || item.deleted || isPromotableTimelineItem(item) {
			continue
		}
		if excludeUserInput && isTimelineUserInput(item) {
			continue
		}
		textItem, isText := timelineTextItem(item)
		isActionResponse := isText && normalizeTimelinePromptCategory(extractTextEntryType(textItem.Text)) == "FUNCTION_CALL_ACTION_RESPONSE"
		allowReplay := includeLatestModelReplay && (latestReplayID > 0 && item.GetID() == latestReplayID || isActionResponse)
		projected := projectTimelineItemForPromptWithModelReplay(item, allowReplay)
		if projected == nil {
			continue
		}
		content := strings.TrimSpace(projected.String())
		if content == "" {
			continue
		}
		cost := MeasureTokens(content)
		if len(selected) > 0 {
			cost += MeasureTokens("\n\n")
		}
		if cost > remaining {
			omitted = true
			if len(selected) == 0 {
				markerTokens := MeasureTokens(truncated)
				if remaining > markerTokens {
					shrunk := strings.TrimSpace(ShrinkTextBlockByTokens(content, remaining-markerTokens))
					if shrunk != "" {
						selected = append(selected, shrunk)
					}
				}
			}
			break
		}
		remaining -= cost
		selected = append([]string{content}, selected...)
		if images := timelineItemImages(projected); len(images) > 0 {
			imageEntries = append([]imageEntry{{content, images}}, imageEntries...)
		}
	}
	if len(selected) == 0 {
		return ""
	}

	body := strings.Join(selected, "\n\n")
	if omitted {
		body = truncated + body
	}
	result := header + body + footer
	// Tokenizers can merge differently across concatenation boundaries. Keep a
	// final guard so the public contract remains a hard upper bound.
	if resultTokens := MeasureTokens(result); resultTokens > tokenLimit {
		originalBody := body
		bodyBudget := tokenLimit - baseTokens
		for bodyBudget > 0 && resultTokens > tokenLimit {
			// Remove the measured overflow in one step. The previous one-token
			// decrement re-encoded the complete body once per excess token.
			bodyBudget -= max(1, resultTokens-tokenLimit)
			if bodyBudget <= 0 {
				return ""
			}
			body = strings.TrimSpace(ShrinkTextBlockByTokens(originalBody, bodyBudget))
			if body == "" {
				return ""
			}
			result = header + body + footer
			resultTokens = MeasureTokens(result)
		}
	}
	if ytoken.TokenCountExceeds(result, tokenLimit) {
		return ""
	}
	if len(imageOutput) > 0 && imageOutput[0] != nil {
		for _, entry := range imageEntries {
			// A clipped entry is text-only; never attach an image whose owning
			// item did not survive the actual lightweight prompt window.
			if strings.Contains(result, entry.text) {
				*imageOutput[0] = append(*imageOutput[0], entry.images...)
			}
		}
	}
	return result
}

func (m *Timeline) dumpLocked() string {
	return m.groupByMinutesAndBytesLocked(TimelineDumpDefaultIntervalMinutes, m.getEffectiveBucketByteSize()).
		GetAllRenderable().
		RenderWithFrozenBoundary(
			TimelineDumpDefaultAITagName,
			TimelineFrozenBoundaryTagName,
			TimelineFrozenBoundaryNonce,
		)
}

// String 是 Dump 的别名，为了兼容 fmt.Stringer 接口
func (m *Timeline) String() string {
	return m.Dump()
}

// DumpFrozenOpen 把 timeline 拆成 frozen 前缀 + open 尾段两段独立返回,
// 不带任何 frozen 边界标签外壳。调用方 (例如 LiteForge / aireact 模板)
// 自行决定如何拼接, 通常 frozen 段进 <|AI_CACHE_FROZEN_semi-dynamic|>
// 块, open 段进 <|PROMPT_SECTION_timeline-open|> 块, 实现 5 段稳定性
// 分层与 hijacker 双 cc 切片的精确边界。
//
// 等价于:
//
//	rb := m.GroupByMinutes(TimelineDumpDefaultIntervalMinutes).GetAllRenderable()
//	frozen = rb.RenderFrozenOnly(TimelineDumpDefaultAITagName)
//	open   = rb.RenderOpenOnly(TimelineDumpDefaultAITagName)
//
// 字节稳定性: frozen 段只受 frozen blocks (reducer + 非末 interval) 影响,
// open 段独立。两段拼接的字面量与 Dump() 在带 frozen 边界场景下完全等价
// (除掉 <|AI_CACHE_FROZEN_*|> wrap)。
//
// 关键词: Timeline.DumpFrozenOpen, frozen open 拆分, 5 段稳定性分层,
//
//	LiteForge timeline 拆分, hijacker 双 cc 切片
func (m *Timeline) DumpFrozenOpen() (frozen string, open string) {
	if m == nil {
		return "", ""
	}
	blocks := RenderTimelineFrozenOpen(m)
	return blocks.Frozen, blocks.Open
}

// DumpBefore 输出 ID <= beforeId 的部分 timeline，结构与 Dump 一致
// 通过 CreateSubTimeline 限定上界，再走 Dump 公共路径，避免修改 GroupByMinutes 签名
// 关键词: Timeline.DumpBefore, 子 timeline 上界, GroupByMinutes 复用, reducer 继承
//
// 注意: reducer 由 CreateSubTimeline 在源头全量继承，这里无需重复迁移。
func (m *Timeline) DumpBefore(beforeId int64) string {
	if m == nil {
		return ""
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.idToTimelineItem == nil {
		return ""
	}

	// 收集 ID <= beforeId 的活跃条目 ID
	var ids []int64
	m.idToTimelineItem.ForEach(func(id int64, _ *TimelineItem) bool {
		if id <= beforeId {
			ids = append(ids, id)
		}
		return true
	})
	if len(ids) == 0 {
		if m.compressedHead == nil || beforeId < m.compressedHead.CoveredEndItemID {
			return ""
		}
	}

	sub := m.createSubTimelineLocked(ids...)
	if sub == nil {
		return ""
	}
	if sub.compressedHead != nil && beforeId < sub.compressedHead.CoveredEndItemID {
		sub.compressedHead = nil
	}
	return sub.Dump()
}

var toolResultHistory = promptloader.MustLoad("ai/aid/aicommon/prompts/timeline/tool_result_history.txt")

func (m *Timeline) PromptForToolCallResultsForLastN(n int) string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.idToTimelineItem.Len() == 0 {
		return ""
	}

	var timelineItems = m.idToTimelineItem.Values()
	if len(timelineItems) > n {
		timelineItems = timelineItems[len(timelineItems)-n:]
	}

	// Extract ToolResult objects from TimelineItems
	var result []*aitool.ToolResult
	for _, item := range timelineItems {
		if toolResult, ok := item.value.(*aitool.ToolResult); ok {
			result = append(result, toolResult)
		}
	}

	templateData := map[string]interface{}{
		"ToolCallResults": result,
	}
	temp, err := template.New("tool-result-history").Parse(toolResultHistory)
	if err != nil {
		log.Errorf("error parsing tool result history template: %v", err)
		return ""
	}
	var promptBuilder strings.Builder
	err = temp.Execute(&promptBuilder, templateData)
	if err != nil {
		log.Errorf("error executing tool result history template: %v", err)
		return ""
	}
	return promptBuilder.String()
}

func (m *Timeline) PushText(id int64, fmtText string, items ...any) {
	var result string
	if len(items) > 0 {
		result = fmt.Sprintf(fmtText, items...)
	} else {
		result = fmtText
	}
	m.pushTextWithPromptProjection(id, result, "")
}

// PushTextWithPromptProjection stores a normal user-facing timeline string and
// an optional alternate representation used only while assembling prompts.
// The alternate text is never returned by TimelineItem.String or UI projection.
func (m *Timeline) PushTextWithPromptProjection(id int64, text, promptText string) {
	m.pushTextWithPromptProjection(id, text, promptText)
}

func (m *Timeline) pushTextWithPromptProjection(id int64, text, promptText string) {
	m.pushTextItem(&TextTimelineItem{ID: id, Text: text, PromptText: promptText})
}

func (m *Timeline) pushTextItem(text *TextTimelineItem) {
	m.mu.Lock()
	var notifications []func()
	defer m.unlockAndNotifyTimeline(&notifications)
	now := time.Now()
	ts := now.UnixMilli()
	for m.tsToTimelineItem.Have(ts) {
		ts++
	}
	m.idToTs.Set(text.ID, ts)

	item := &TimelineItem{
		createdAt: now,
		value:     text,
	}

	m.pushTimelineItem(ts, text.ID, item, &notifications)
}

// TimelineEntry 时间线条目
type TimelineItemOutput struct {
	Timestamp time.Time `json:"timestamp"`
	Type      string    `json:"type"` // "input", "thought", "action", "observation", "result"
	Content   string    `json:"content"`
}

func (m *TimelineItemOutput) String() string {
	return fmt.Sprintf("[%v][%s] %s", m.Timestamp, m.Type, m.Content)
}

func (m *Timeline) GetTimelineOutput() []*TimelineItemOutput {
	l := m.idToTimelineItem.Len()
	if l == 0 {
		return nil
	}
	return m.ToTimelineItemOutputLastN(l)
}

func (m *Timeline) ToTimelineItemOutputLastN(n int) []*TimelineItemOutput {
	l := m.tsToTimelineItem.Len()
	if l == 0 || n <= 0 {
		return nil
	}

	result := make([]*TimelineItemOutput, 0, n)
	for i := l - 1; i >= 0 && len(result) < n; i-- {
		item, ok := omap.GetByIndex(m.tsToTimelineItem, i)
		_, evidence := timelineEvidenceDisplay(item)
		if !ok || item == nil || item.deleted || (isPromotableTimelineItem(item) && !evidence) {
			continue
		}
		result = append([]*TimelineItemOutput{item.ToTimelineItemOutput()}, result...)
	}

	return result
}
