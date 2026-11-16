package aicommon

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yaklang/yaklang/common/utils/omap"

	"github.com/google/uuid"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/ai"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/aiconfig"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/aiskillloader"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/aid/aitool/buildinaitools"
	"github.com/yaklang/yaklang/common/ai/aid/aitool/buildinaitools/fstools"
	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/ai/ytoken"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/chanx"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
	"google.golang.org/protobuf/proto"
)

// DefaultPeriodicVerificationInterval 是 verification iter 门的基础节拍.
// 当前基础节拍为 20 iter；verification_gate.go 另有 token 门冷静期和
// 首次提前门 (iter=3)。详见
// reactloops/docs/16-verification-frequency-experiment.md.
// 关键词: DefaultPeriodicVerificationInterval 20, iter 门基础节拍, verification 节流
const DefaultPeriodicVerificationInterval = 20
const DefaultGoalMinIterations = 6
const GoalModeIterationBuffer = 2

// DefaultMaxSubAgentConcurrency 是子 Agent 默认最大并发数（同时运行数量）。
const DefaultMaxSubAgentConcurrency = 5

// AbsoluteMaxSubAgentConcurrency 是子 Agent 并发数的硬上限。
const AbsoluteMaxSubAgentConcurrency = 20

// DefaultTimelineContentSizeLimit 是运行时上下文的服务端默认压缩阈值，单位是 token。
// 保留 SDK 与辅助循环的原始默认值；质量模型的可编辑默认值独立为 500,000。
const DefaultTimelineContentSizeLimit = 300 * 1024

type ConfigOption func(*Config) error

var configIDOptionCode = reflect.ValueOf(configIDOption("").apply).Pointer()

const ConfigKeyToolCallIntervalReviewExtraPrompt = "tool_call_interval_review_extra_prompt"

type configIDOption string

func (id configIDOption) apply(c *Config) error {
	if c.m == nil {
		c.m = &sync.Mutex{}
	}
	c.m.Lock()
	defer c.m.Unlock()
	c.Id = string(id)
	// Also update Emitter's id to keep them in sync
	if c.Emitter != nil {
		c.Emitter.SetId(c.Id)
	}
	return nil
}

// GetLastIDFromConfigOptions returns the final id configured by WithID in opts.
// It scans from the end and stops on the first matching WithID option.
func GetLastIDFromConfigOptions(opts ...ConfigOption) (string, bool) {
	for i := len(opts) - 1; i >= 0; i-- {
		opt := opts[i]
		if opt == nil {
			continue
		}
		if reflect.ValueOf(opt).Pointer() == configIDOptionCode {
			// The code pointer identifies WithID's method, not its receiver.
			// Read this option's captured ID by applying only that known setter.
			var probe Config
			_ = opt(&probe)
			return probe.Id, true
		}
	}
	return "", false
}

type ConfigInitStatus struct {
	PersistentSessionRestored *utils.AtomicBool
	ConsumptionState          *ConfigConsumptionState
	m                         *sync.Mutex
}

func NewConfigInitStatus() *ConfigInitStatus {
	return &ConfigInitStatus{
		PersistentSessionRestored: utils.NewAtomicBool(),
		ConsumptionState:          NewConfigConsumptionState(),
		m:                         &sync.Mutex{},
	}
}

func (cis *ConfigInitStatus) String() string {
	return fmt.Sprintf(
		"PersistentSessionRestored: %v, ConsumptionTracked: %v",
		cis.PersistentSessionRestored.IsSet(),
		cis.GetOrCreateConsumptionState() != nil,
	)
}

func (cis *ConfigInitStatus) SetPersistentSessionRestored(value bool) {
	cis.PersistentSessionRestored.SetTo(value)
}

func (cis *ConfigInitStatus) IsPersistentSessionRestored() bool {
	return cis.PersistentSessionRestored.IsSet()
}

func (cis *ConfigInitStatus) GetOrCreateConsumptionState() *ConfigConsumptionState {
	if cis == nil {
		return nil
	}
	if cis.m == nil {
		cis.m = &sync.Mutex{}
	}
	cis.m.Lock()
	defer cis.m.Unlock()
	if cis.ConsumptionState == nil {
		cis.ConsumptionState = NewConfigConsumptionState()
	}
	return cis.ConsumptionState
}

type toolManagerConfigUpdate struct {
	manager *buildinaitools.AiToolManager
	apply   func(*buildinaitools.AiToolManager) error
}

type Config struct {
	// Embedded structs
	*Emitter
	*BaseCheckpointableStorage
	*KeyValueConfig

	/*
		Basic config
	*/
	// Identity
	Id string

	// async wait
	wg sync.WaitGroup

	// config lock
	m *sync.Mutex

	// Context controller
	Ctx    context.Context
	cancel context.CancelFunc

	// counter
	Seq           int64
	SeqIdProvider *utils.AtomicInt64IDProvider

	// session id
	PersistentSessionId string
	// SessionSource is persisted to ai_sessions_v1.source (e.g. ide, cli).
	SessionSource      string
	SessionTitle       string
	SessionPromptState *SessionPromptState
	ImageInput         *ypb.AIImageInputConfig
	// AIWorkSpaceID is the session binding. Use GetAIWorkSpaceID at runtime;
	// explicit workspace creation may replace an unbound session once.
	AIWorkSpaceID      int64
	aiWorkSpaceStateMu sync.Mutex

	// Session-owned workspace monitor. It listens to workspace model hooks and
	// reloads profile data independently of the ReAct session runtime.
	aiWorkSpaceMonitorMu          sync.Mutex
	aiWorkSpaceMonitorCancel      context.CancelFunc
	aiWorkSpaceMonitorDone        chan struct{}
	aiWorkSpaceMonitorUnsubscribe func()
	aiWorkSpaceMonitorDB          func() *gorm.DB
	aiWorkSpaceSessionDB          func() *gorm.DB

	// memory triage id
	MemoryTriageId string

	/*
		Event
	*/
	// Input Event Loop
	StartInputEventOnce sync.Once
	EventInputChan      *chanx.UnlimitedChan[*ypb.AIInputEvent]
	EventLoopStartHook  func()
	EventLoopDoneHook   func()

	InputEventManager *AIInputEventProcessor

	// hotPatch loop
	HotPatchBroadcaster *chanx.Broadcaster[ConfigOption]
	HotPatchOptionChan  *chanx.UnlimitedChan[ConfigOption]
	StartHotPatchOnce   sync.Once
	hotPatchLoopWG      sync.WaitGroup

	// output Event Handle
	EventHandler           func(e *schema.AiOutputEvent)
	DisableOutputEventType []string
	SaveEvent              bool
	LegionResultRuntime    LegionResultRuntime
	reActActionPolicy      ReActActionPolicy

	// asyncGuardian process special output event
	Guardian *AsyncGuardian

	/*
		AI Call
	*/
	AICallbacks *AICallbacks

	// Optional per-runtime helper implementation; the default uses the registered LiteForge.
	LiteForgeExecutor           LiteForgeExecuteCallback
	promptOverflowJudge         promptOverflowJudgeState
	promptOverflowLimit         promptOverflowLimitState
	modelContextState           modelContextState
	modelContextSettingsEnabled bool
	primaryModelContextConfig   *ypb.AIModelConfig
	// promptOverflowRetryMax bounds compress-and-retry rounds per iteration
	// after a confirmed prompt overflow. 0 disables the retry.
	promptOverflowRetryMax int

	// userUsageCallback 由用户脚本通过 ai.usageCallback(...) 注册并经
	// aiengine.WithAIConfig 透传. Tiered AI 路径
	// (GetXxxAIModelCallback -> CreateCallbackFromConfig) 重新构造 callback 时
	// 不会读取 aispec.AIConfig.UsageCallback, 因此独立保存在这里,
	// 各 tier callback 在调用 LoadAIService 之前再注入到 opts,
	// 从而让上游 LLM 末帧的 token usage (cached_tokens 等) 触达用户脚本.
	// 关键词: usageCallback Tiered 透传, cached_tokens 客户端可见
	userUsageCallback func(*aispec.ChatUsage)

	//aiServiceName
	AiServerName string
	AiModelName  string

	// ai call config
	AiCallTokenLimit       int64
	AiAutoRetry            int64
	AiTransactionAutoRetry int64
	aiRetryWaitFunc        func(context.Context, time.Duration) error
	PromptHook             func(string) string

	/*
		Prompt Manager
	*/
	// TopToolsCount 是 Tool Inventory 段的候选池上限 (按 getPrioritizedTools
	// 排序后取前 N 个), 真正展示给 LLM 的工具数量再由 aicommon.SelectToolsByTokenBudget
	// 按 token 预算从候选池里二次裁剪, 同时保底 ToolInventoryMinCount 个.
	// 这个字段不是"实际展示数量", 而是"候选数量上限", 用 WithTopToolsCount(N)
	// 可以缩窄候选池 (例如限制只看排序最前的 30 个), 但展示上限仍以 token 预算为准.
	// 关键词: TopToolsCount 候选池上限, token 预算二次裁剪, 保底 20
	TopToolsCount          int
	ShowForgeListInPrompt  bool // Whether to show forge list in base prompt (default false, forges discoverable via search_capabilities)
	AiForgeManager         AIForgeFactory
	ContextProviderManager *ContextProviderManager
	UserPresetPrompt       string // max 4000 chars, retained for request-scoped compatibility; global guidance comes from AIGlobalConfig.AIPresetPrompt

	/*
		AI Tool
	*/
	// tool manager
	AiToolManager *buildinaitools.AiToolManager
	// Built-in policy/capability options defer manager writes until NewConfig
	// can isolate an explicitly injected MCP session. User options run once.
	collectingToolManagerOptions bool
	pendingToolManagerUpdates    []toolManagerConfigUpdate
	inheritedToolManager         bool

	// browserSessionTracker records browser ids opened by yak tools for session cleanup.
	browserSessionTracker              BrowserSessionTracker
	browserHTTPFlowIdentityResolver    BrowserHTTPFlowIdentityResolver
	browserAttachmentReferenceResolver BrowserAttachmentReferenceResolver

	// tool config
	DisableToolUse               bool
	AiToolManagerOption          []buildinaitools.ToolManagerOption
	EnableAISearch               bool
	DisableWebSearch             bool  // disable enhanced web search tool, default false (enabled)
	DisallowMCPServers           bool  // 禁用 MCP Servers，默认为 false（即默认启用）
	EnableSubagentsInPlan        bool  // PLAN 阶段允许派发调查子 Agent，默认关闭；不授予执行或递归派发权限。
	EnableDispatchSubReactAgents bool  // Enable dispatching sub ReAct agents for parallel execution of subtasks (default: false, disabled)
	PreferDispatchSubReactAgents bool  // Bias the top-level loop toward dispatch_sub_react_agents for parallelizable work.
	MaxSubAgents                 int64 // Max simultaneous sub-agent concurrency (multi-agent mode).

	// ExtraMCPServers 会话级显式挂载的 MCP server（不读 profile DB、不进全局列表）。
	// 仅在本字段非空时激活，默认 nil，对现有流程零影响。
	ExtraMCPServers []*ExtraMCPServer

	// RestrictToolsToExtraMCPServers 为 true 时，会话的工具集被钳制为仅 ExtraMCPServers
	// 暴露的工具：禁用工具搜索/forge/内置工具，使 agent 无法触达本地 yak 工具（如 ssa-risk）。
	RestrictToolsToExtraMCPServers bool

	// Interactive(review/require_user/sync) features
	// endpoint manager
	Epm *EndpointManager

	// require_user and review config
	AllowRequireForUserInteract bool
	AgreePolicy                 AgreePolicyType
	AiAgreeRiskControl          RiskControl
	AgreeInterval               time.Duration
	AgreeAIScoreLow             float64 // 0 ~ low ~ mid ~ 1 ; default 0.4
	AgreeAIScoreMiddle          float64 // default 0.7
	AgreeManualCallback         func(context.Context, *Config) (aitool.InvokeParams, error)

	// Dynamic planning: when enabled, YOLO/Auto modes will call AI review callbacks
	// for plan and task review decisions instead of blindly auto-continuing.
	DisableDynamicPlanning bool
	AiPlanReviewControl    PlanningReviewControl
	AiTaskReviewControl    PlanningReviewControl

	// sync config
	SyncMutex *sync.RWMutex
	SyncMap   map[string]func() any

	/*
		AI Memory :     General Memory = Timeline + Triage + Other Context
	*/
	// timeline
	Timeline                  *Timeline
	TimelineBroadcaster       *TimelineBroadcaster
	TimelineContentSizeLimit  int // in tokens
	TimelineTotalContentLimit int // in tokens

	// triage
	MemoryTriage        MemoryTriage
	DisableMemoryTriage bool // 禁用 Memory Triage（智能记忆处理），默认为 false（即默认启用）

	MemoryPoolSize int64
	MemoryPool     *omap.OrderedMap[string, *MemoryEntity]
	// other context
	PersistentMemory []string

	/*
		PE Mode special config
	*/
	// Plan manager
	AllowPlanUserInteract    bool
	ForceManualPlanReview    bool
	PlanUserInteractMaxCount int64

	// PlanPrompt: Additional context that will be injected into the Plan phase only.
	// This content appears once during plan initialization and does not affect subsequent task execution.
	PlanPrompt string

	// FrozenBlockPartitionProducer holds explicit prompt frozen-block partitions.
	FrozenBlockPartitionProducer *FrozenBlockPartitionProducer

	// result processer
	GenerateReport               bool
	MaxTaskContinue              int64
	PeriodicVerificationInterval int64

	// other
	ExtendedActionCallback map[string]func(config *Config, action *Action)
	EnableTaskAnalyze      bool

	/*
		Re-Act Mode special config
	*/
	// Call PE
	EnablePlanAndExec  bool // Enable plan and execution action
	EnableDetachedPlan bool // Use detached plan review instead of legacy async plan-and-execute
	HijackPERequest    func(ctx context.Context, planPayload string) error

	// default Task for call tool directly
	DefaultTask AIStatefulTask

	// Interval review config for long-running tool execution
	// By default, AI will periodically review tool execution progress
	// Set DisableIntervalReview to true to disable this feature
	DisableIntervalReview             bool          // Disable interval review during tool execution (default: false, meaning enabled)
	IntervalReviewDuration            time.Duration // Duration between reviews (default 60s)
	ToolCallIntervalReviewExtraPrompt string        // Extra prompt injected into tool-call interval review
	syntaxFlowRulesMu                 sync.RWMutex
	// DisableCommandSecurityRules is the master command-security switch. When
	// true, neither built-in nor custom rules run.
	DisableCommandSecurityRules bool
	// DisableBuiltinSyntaxFlowRules disables only the built-in Bash SyntaxFlow
	// rules. User-authored rows still run unless the master switch is set.
	DisableBuiltinSyntaxFlowRules bool
	ToolComposeConcurrency        int // Legacy shared concurrency option, still used by fast-context grep (default 2)
	PlanExecTaskConcurrency       int // Max concurrent executable tasks per PE DAG stage (default 1)

	// verificationWatchdogToolBlockingStart/End are registered by reactloops.ReActLoop
	// around synchronous invoker tool execution (aireact.executeToolCallInternal) so the
	// verification watchdog timer does not fire while the ReAct thread is blocked in a tool.
	verificationWatchdogToolBlockingStart func()
	verificationWatchdogToolBlockingEnd   func()

	// iteration limit
	MaxIterationCount      int64
	EnableGoalMode         bool
	GoalMinIterations      int64
	GoalDurationSeconds    int64  // Declared goal window length in seconds; -1 = never auto-finish, 0 = disabled
	GoalAcceptanceCriteria string // Goal mode acceptance criteria; non-empty enables one main-model review turn
	// goalTime owns the task-scoped goal time windows. The deadline itself is
	// stored on each AIStatefulTaskBase; Config only keeps the declared policy
	// and routes imperative commands to the owning task.
	goalTime                 *GoalTimeManager
	agentPolicyRevision      uint64
	agentPolicyEmitHandler   func()
	agentPolicyHotpatchMu    sync.Mutex
	DisableIncreaseIteration bool

	// task config
	EnhanceKnowledgeManager            *EnhanceKnowledgeManager
	DisableEnhanceDirectlyAnswer       bool
	DisableIntentRecognition           bool // 禁用意图识别（用于测试环境，避免子循环消耗 mock 响应）
	AllowSyncInitContext               bool // 首轮同步增强上下文，默认 false；后续按需识别意图
	SyncPerceptionTrigger              bool // 感知调度处同步调用 TriggerPerception（否则 goroutine 异步）
	DisablePerception                  bool // 禁用感知层（用于测试环境，避免异步 AI 调用干扰 mock 回调）
	EnableFunctionCallMode             bool // 启用原生 functioncall (tool_calls) 模式
	functionCallModeExplicit           bool
	legacyAICallbackConfigured         bool
	singleAIModelMode                  bool // 单模型简易模式：辅助任务统一调度，详见 config_auxiliary_scheduler.go
	singleAIModelModeResolved          bool // NewConfig freezes the effective mode after applying options.
	PerTaskUserInteractiveLimitedTimes int64
	userInteractLimitExplicit          bool
	clarificationPolicy                func() (allowed, blocking bool, limit int64)
	clarificationCounts                map[clarificationBudget]int64
	clarificationMu                    sync.Mutex
	disableBlockingClarification       bool

	/*
		Meta Info
	*/
	Keywords               []string // AI task keywords, maybe tools name, maybe task keywords ,help ai's decision
	ForgeName              string   // if current config use in forge , this is the forge name
	AgentMode              string
	CodingWorkspaceID      string
	CodingWorkingDirectory string
	CodingWorktreeID       string
	CodingBaseRef          string
	CodingBaseCommit       string
	CodingWorkspaceRoots   []string
	CodingSourceRoots      []string
	Workdir                string
	Language               string // Response language preference

	/*
		debug config
	*/
	NetworkDebug bool
	DebugPrompt  bool
	DebugEvent   bool

	// other Options
	OtherOption []any

	// focus config
	Focus string

	// output schema
	// worked for liteforge
	LiteForgeActionName   string
	LiteForgeOutputSchema string

	// init status
	InitStatus *ConfigInitStatus
	// origin options
	originOptions []ConfigOption

	ExtendedForge []*schema.AIForge

	/*
		Skill Loader Configuration
	*/
	// skillLoader is the loader for AI skills
	// When set, it enables the loading_skills and change_skill_view_offset actions in ReActLoop
	// Multiple sources can be added via WithSkillsLocalDir, WithSkillsZipFile, WithSkillsFS
	skillLoader *aiskillloader.AutoSkillLoader

	// Session 入口使用独立 manager；loop 保留自己的 manager，通过 Timeline 互相可见。
	// 不经 ConvertConfigToOptions 传播，避免子 config 重新绑定父 manager。
	skillsContextManagerMu sync.Mutex
	skillsContextManager   *aiskillloader.SkillsContextManager

	// disableAutoSkills controls whether to automatically load skills from the default directory
	// (~/.yakit-projects/ai-skills). Default is false (auto-load enabled).
	// Use WithDisableAutoSkills(true) to disable this behavior (e.g., in tests).
	disableAutoSkills bool

	// restoredSkillNames holds skill names restored from a previous persistent session.
	// These are loaded back into SkillsContextManager when a new ReActLoop starts.
	restoredSkillNames []string

	// enabledCapabilities holds startup/hotpatch pre-enabled capabilities.
	enabledCapabilities            []EnabledCapability
	skillHotloadHandler            skillHotloadHandler
	forgeHotloadHandler            forgeHotloadHandler
	skillUnloadHandler             skillUnloadHandler
	forgeUnloadHandler             forgeUnloadHandler
	capabilityInventoryEmitHandler capabilityInventoryEmitHandler
	sessionSnapshot                *sessionSnapshotState
	sessionSnapshotDocument        *sessionSnapshotDocumentStore
	hotpatchCurrentTaskIdResolver  func() string
	capabilityHotpatchHandler      func(enable bool, caps []EnabledCapability)

	/*
		Lazy WorkDir for semantic artifact directory naming
	*/
	// DatabaseRecordID is the gorm primary key ID from AIAgentRuntime
	DisableCreateDBRuntime bool // some liteforge or async lite agent , not save runtime to database, keep persistSession data clean
	DatabaseRecordID       uint
	// workDir is the lazily-created working directory path (set once, never changes)
	workDir         string
	workDirOnce     sync.Once
	workDirMu       sync.RWMutex
	artifactsPinned bool
}

// AICallbacks stores callback generators, not live callbacks. Wrapped tier
// callbacks are derived lazily by Config.wrapper so consumption accounting is
// always attached to the config that actually issues the request.
type AICallbacks struct {
	Original           AICallbackFactory
	QualityPriorityRaw AICallbackFactory
	SpeedPriorityRaw   AICallbackFactory
	VisionPriorityRaw  AICallbackFactory
}

func (callbacks *AICallbacks) RawClone() *AICallbacks {
	if callbacks == nil {
		return &AICallbacks{}
	}
	return &AICallbacks{
		Original:           callbacks.Original,
		QualityPriorityRaw: callbacks.QualityPriorityRaw,
		SpeedPriorityRaw:   callbacks.SpeedPriorityRaw,
		VisionPriorityRaw:  callbacks.VisionPriorityRaw,
	}
}

func (c *Config) ensureAICallbacks() *AICallbacks {
	if c.AICallbacks == nil {
		c.AICallbacks = &AICallbacks{}
	}
	return c.AICallbacks
}

// snapshotAICallbacks copies the factory set so a generation is not affected by
// a concurrent option application that replaces one of the fields.
func (c *Config) snapshotAICallbacks() AICallbacks {
	if c == nil {
		return AICallbacks{}
	}
	if c.m != nil {
		c.m.Lock()
		defer c.m.Unlock()
	}
	if c.AICallbacks == nil {
		return AICallbacks{}
	}
	return *c.AICallbacks
}

func (c *Config) setOriginalAICallbackLocked(cb AICallbackType) {
	c.setOriginalAICallbackFactoryLocked(FixedAICallbackFactory(cb))
}

func (c *Config) setQualityPriorityAICallbackLocked(cb AICallbackType) {
	c.setQualityPriorityAICallbackFactoryLocked(FixedAICallbackFactory(cb))
}

func (c *Config) setSpeedPriorityAICallbackLocked(cb AICallbackType) {
	c.setSpeedPriorityAICallbackFactoryLocked(FixedAICallbackFactory(cb))
}

func (c *Config) setVisionPriorityAICallbackLocked(cb AICallbackType) {
	c.setVisionPriorityAICallbackFactoryLocked(FixedAICallbackFactory(cb))
}

func (c *Config) setOriginalAICallbackFactoryLocked(factory AICallbackFactory) {
	callbacks := c.ensureAICallbacks()
	callbacks.Original = factory
}

func (c *Config) setQualityPriorityAICallbackFactoryLocked(factory AICallbackFactory) {
	callbacks := c.ensureAICallbacks()
	callbacks.QualityPriorityRaw = factory
}

func (c *Config) setSpeedPriorityAICallbackFactoryLocked(factory AICallbackFactory) {
	callbacks := c.ensureAICallbacks()
	callbacks.SpeedPriorityRaw = factory
}

func (c *Config) setVisionPriorityAICallbackFactoryLocked(factory AICallbackFactory) {
	callbacks := c.ensureAICallbacks()
	callbacks.VisionPriorityRaw = factory
}

func (c *Config) setFastAICallbackLocked(cb AICallbackType) {
	callbacks := c.ensureAICallbacks()
	callbacks.Original = FixedAICallbackFactory(cb)
	callbacks.QualityPriorityRaw = nil
	callbacks.SpeedPriorityRaw = nil
	callbacks.VisionPriorityRaw = nil
}

func (c *Config) setAICallbacksLocked(callbacks *AICallbacks) {
	c.AICallbacks = &AICallbacks{}
	if callbacks == nil {
		return
	}
	c.setOriginalAICallbackFactoryLocked(callbacks.Original)
	c.setQualityPriorityAICallbackFactoryLocked(callbacks.QualityPriorityRaw)
	c.setSpeedPriorityAICallbackFactoryLocked(callbacks.SpeedPriorityRaw)
	c.setVisionPriorityAICallbackFactoryLocked(callbacks.VisionPriorityRaw)
}

func (c *Config) GetRawAICallbacks() *AICallbacks {
	callbacks := c.snapshotAICallbacks()
	return &callbacks
}

// generateAICallback resolves one factory. A nil factory means "not
// configured"; a generation error is surfaced to the caller instead of being
// hidden behind a fallback tier.
func generateAICallback(factory AICallbackFactory, model *ypb.AIModelConfig) (AICallbackType, error) {
	if factory == nil {
		return nil, nil
	}
	return factory(model)
}

func (c *Config) GetOriginalAICallback() AICallbackType {
	if c == nil {
		return nil
	}
	cb, err := generateAICallback(c.snapshotAICallbacks().Original, nil)
	if err != nil {
		return nil
	}
	return cb
}

func (c *Config) GetQualityPriorityAICallback() AICallbackType {
	if c == nil {
		return nil
	}
	cb, err := generateAICallback(c.snapshotAICallbacks().QualityPriorityRaw, nil)
	if err != nil || cb == nil {
		return nil
	}
	return c.wrapper(cb, consts.TierIntelligent)
}

func (c *Config) GetSpeedPriorityAICallback() AICallbackType {
	if c == nil {
		return nil
	}
	cb, err := generateAICallback(c.snapshotAICallbacks().SpeedPriorityRaw, nil)
	if err != nil || cb == nil {
		return nil
	}
	return c.wrapper(cb, consts.TierLightweight)
}

func (c *Config) GetVisionPriorityAICallback() AICallbackType {
	if c == nil {
		return nil
	}
	cb, err := generateAICallback(c.snapshotAICallbacks().VisionPriorityRaw, nil)
	if err != nil || cb == nil {
		return nil
	}
	return c.wrapper(cb, consts.TierVision)
}

func (c *Config) GetQualityPriorityRawAICallback() AICallbackType {
	if c == nil {
		return nil
	}
	cb, err := generateAICallback(c.snapshotAICallbacks().QualityPriorityRaw, nil)
	if err != nil {
		return nil
	}
	return cb
}

func (c *Config) GetSpeedPriorityRawAICallback() AICallbackType {
	if c == nil {
		return nil
	}
	cb, err := generateAICallback(c.snapshotAICallbacks().SpeedPriorityRaw, nil)
	if err != nil {
		return nil
	}
	return cb
}

func (c *Config) GetVisionPriorityRawAICallback() AICallbackType {
	if c == nil {
		return nil
	}
	cb, err := generateAICallback(c.snapshotAICallbacks().VisionPriorityRaw, nil)
	if err != nil {
		return nil
	}
	return cb
}

// NewConfig creates a new Config with options
func NewConfig(ctx context.Context, opts ...ConfigOption) *Config {
	config := newConfig(ctx)

	// Apply options
	config.collectingToolManagerOptions = true
	for _, opt := range opts {
		opt(config)
	}
	config.collectingToolManagerOptions = false
	// A caller-supplied single callback has historically produced text actions.
	// Keep that protocol unless the caller explicitly selects native tool calls.
	if config.legacyAICallbackConfigured && !config.functionCallModeExplicit {
		config.EnableFunctionCallMode = false
		config.SetConfig("EnableFunctionCallMode", false)
	}
	// The global switch is a construction-time default. Callback roles,
	// auxiliary policy, subsystem gates, and consumption metadata must all use
	// the same effective mode for the lifetime of this Config.
	if !config.singleAIModelModeResolved {
		config.singleAIModelMode = config.singleAIModelMode || consts.IsSingleAIModelMode()
		config.singleAIModelModeResolved = true
	}
	config.originOptions = opts
	callerToolManager := config.AiToolManager
	isolateToolManager := len(config.ExtraMCPServers) > 0
	if isolateToolManager && callerToolManager != nil {
		// Session MCP callbacks and restrictions must not enter a caller's
		// reusable manager, even if later ReAct construction fails.
		config.AiToolManager = callerToolManager.ForkForSession()
	}

	// Initialize checkpoint storage
	config.BaseCheckpointableStorage = NewCheckpointableStorageWithDB(config.id, consts.GetGormProjectDatabase())

	// Initialize endpoint manager
	config.Epm = NewEndpointManagerContext(ctx)
	config.Epm.SetConfig(config)
	if !config.AICallbackAvailable() {
		if err := WithTieredAICallback(config.IsSingleAIModelMode())(config); err != nil || !config.AICallbackAvailable() {
			log.Errorf("Failed to set AI callback: %v", err)
		}
	}
	config.applyProviderFunctionCallDefault()
	if consumptionState := config.ensureConsumptionState(); consumptionState != nil {
		consumptionState.InitializeEffectiveSingleModelMode(config.IsSingleAIModelMode())
	}
	originTimeline := config.Timeline
	// Only create new Timeline if not already set via options (e.g., WithTimeline)
	// This ensures that when a parent coordinator passes its Timeline to a child invoker,
	// the child uses the same Timeline instance for proper timeline diff tracking
	if config.Timeline == nil {
		config.Timeline = NewTimeline(config, nil)
	}
	config.Timeline.SoftBindConfig(config, config)

	// init default task
	config.DefaultTask = NewStatefulTaskBase(
		"default-task",
		"",
		config.Ctx,
		config.Emitter,
		true,
	)

	// Initialize tool manager if not set
	if config.AiToolManager == nil {
		config.AiToolManager = buildinaitools.NewToolManager(config.AiToolManagerOption...)
	}
	for _, update := range config.pendingToolManagerUpdates {
		manager := update.manager
		if isolateToolManager {
			if manager != callerToolManager {
				continue // A replaced caller manager must remain untouched too.
			}
			manager = config.AiToolManager
		}
		if err := update.apply(manager); err != nil {
			log.Warnf("apply deferred tool manager update failed: %v", err)
		}
	}
	config.pendingToolManagerUpdates = nil
	// A queued child must not replay its old policy onto the parent's live
	// capability manager. Explicitly supplied managers retain mutation semantics.
	if config.inheritedToolManager && !isolateToolManager {
		config.DisallowMCPServers = config.AiToolManager.DisallowMCPServers()
	} else if config.AiToolManager != nil {
		config.AiToolManager.SetDisallowMCPServers(config.DisallowMCPServers)
	}

	// A Config constructed with an explicit Timeline owns that live runtime and
	// must not replace it with an older row from the same persistent session.
	// Fresh session owners still restore their checkpoint.
	if !config.InitStatus.IsPersistentSessionRestored() && originTimeline == nil {
		config.restorePersistentSession()
	}

	config.restoreEvidenceTimeline()

	// Auto-load skills from all well-known directories unless explicitly disabled.
	// Scanned dirs: ~/yakit-projects/ai-skills, ~/.cursor/skills, $CWD/.cursor/skills
	// RefreshFromDirs is protected by a 60-second cooldown inside AutoSkillLoader.
	if !config.disableAutoSkills && config.skillLoader == nil {
		loader := config.ensureSkillLoader()
		if loader != nil {
			loader.RefreshFromDirs(consts.GetAllAISkillsDirs())
		}
	}
	config.loadSkillMDForgesIntoSkillLoader()

	if len(config.enabledCapabilities) > 0 {
		if err := config.applyEnabledImmediateCapabilities(); err != nil {
			log.Warnf("apply enabled capabilities failed: %v", err)
		}
	}

	ensureCapabilityManagers(config)

	// Single-model simple mode: automatically enable existing subsystem
	// disable switches so their internal AI calls are not triggered.
	if config.IsSingleAIModelMode() {
		config.applySingleModelModeDefaults()
	}

	config.initializeTimelineBroadcast()
	return config
}

// newConfig creates a new Config with default values
func newConfig(ctx context.Context) *Config {
	if ctx == nil {
		ctx = context.Background()
	}

	ctx, cancel := context.WithCancel(ctx)
	id := uuid.New().String()

	// Initialize ID generator
	seq := rand.Int64N(300) + 200 // avoid zero seq number
	var provider = utils.NewAtomicInt64IDProvider(seq)
	initStatus := NewConfigInitStatus()

	config := &Config{
		AgentMode:                          ypb.AgentModeSecurity,
		HotPatchBroadcaster:                chanx.NewBroadcastChannel[ConfigOption](ctx, 10),
		KeyValueConfig:                     NewKeyValueConfig(),
		Ctx:                                ctx,
		cancel:                             cancel,
		StartInputEventOnce:                sync.Once{},
		EventInputChan:                     chanx.NewUnlimitedChan[*ypb.AIInputEvent](ctx, 10),
		HotPatchOptionChan:                 chanx.NewUnlimitedChan[ConfigOption](ctx, 10),
		InputEventManager:                  NewAIInputEventProcessor(),
		Id:                                 id,
		Seq:                                seq,
		SeqIdProvider:                      provider,
		AgreePolicy:                        AgreePolicyManual,
		AgreeAIScoreLow:                    0.4,
		AgreeAIScoreMiddle:                 0.7,
		AiAgreeRiskControl:                 DefaultAIAssistantRiskControl,
		AiPlanReviewControl:                DefaultAIPlanReviewControl,
		AiTaskReviewControl:                DefaultAITaskReviewControl,
		MaxIterationCount:                  100,
		Language:                           "zh", // Default to Chinese
		TopToolsCount:                      100,
		ContextProviderManager:             NewContextProviderManager(),
		AiAutoRetry:                        5,
		AiTransactionAutoRetry:             5,
		TimelineContentSizeLimit:           DefaultTimelineContentSizeLimit,
		promptOverflowRetryMax:             promptOverflowDefaultRetryMax,
		Guardian:                           NewAsyncGuardian(ctx, id),
		PerTaskUserInteractiveLimitedTimes: 1, // Default to 1 time
		EnablePlanAndExec:                  true,
		AllowRequireForUserInteract:        true,
		ToolComposeConcurrency:             2,
		PlanExecTaskConcurrency:            1,
		Workdir:                            "",
		MemoryPoolSize:                     10 * 1024, // 10k tokens
		MemoryPool:                         omap.NewOrderedMap(make(map[string]*MemoryEntity)),
		MaxTaskContinue:                    3,
		PeriodicVerificationInterval:       DefaultPeriodicVerificationInterval,
		GoalMinIterations:                  DefaultGoalMinIterations,
		MaxSubAgents:                       DefaultMaxSubAgentConcurrency,
		GenerateReport:                     true,
		EnableFunctionCallMode:             true,  // 默认开启原生 functioncall 模式
		DisallowMCPServers:                 false, // 默认启用 MCP Servers
		MemoryTriageId:                     "default",
		m:                                  new(sync.Mutex),
		InitStatus:                         initStatus,
		AiCallTokenLimit:                   40 * 1024, // Default to 40 k
		aiRetryWaitFunc:                    aiRetryWaitFuncFromContext(ctx),
		SessionPromptState:                 NewSessionPromptState(),
	}
	config.AiToolManagerOption = append(config.AiToolManagerOption,
		buildinaitools.WithNoToolsCache(),
		buildinaitools.WithEnableAllTools(),
	)

	// NOTE: session_artifacts provider is intentionally NOT registered into
	// ContextProviderManager. Routing the artifacts listing through Pure
	// Dynamic / AutoContext flooded the dynamic segment with file metadata
	// every turn. Artifact files remain available to the UI and download paths,
	// but are intentionally absent from ordinary prompt construction.
	// 关键词: session_artifacts 反注册, prompt 移除, Pure Dynamic 反污染

	// Initialize emitter
	config.Emitter = NewEmitter(id, func(e *schema.AiOutputEvent) (*schema.AiOutputEvent, error) {
		if config.Guardian != nil {
			config.Guardian.Feed(e)
		}
		return e, config.emitBaseHandler(e)
	})

	config.ensureAICallbacks()

	// Sync EnableFunctionCallMode to KeyValueConfig so that NewReActLoop can
	// read it via config.GetConfigBool("EnableFunctionCallMode").
	if config.EnableFunctionCallMode {
		config.SetConfig("EnableFunctionCallMode", true)
	}

	return config
}

/*
	config option
*/

// WithID sets the runtime id for the config.
func WithID(id string) ConfigOption {
	return configIDOption(id).apply
}

// WithContext sets the context (and optional cancel) for the config.
func WithContext(ctx context.Context) ConfigOption {
	return func(c *Config) error {
		if ctx == nil {
			return utils.Error("context cannot be nil")
		}
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		defer c.m.Unlock()
		ctx, cancel := context.WithCancel(ctx)
		c.Ctx = ctx
		c.cancel = cancel
		return nil
	}
}

// WithPersistentSessionId sets persistentSessionId.
func WithPersistentSessionId(sid string) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.PersistentSessionId = sid
		c.m.Unlock()
		return nil
	}
}

// WithSessionSource sets the client/source label stored on ai_sessions_v1.
func WithSessionSource(src string) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.SessionSource = strings.TrimSpace(src)
		c.m.Unlock()
		return nil
	}
}

func WithDisableCreateDBRuntime(disable bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.DisableCreateDBRuntime = disable
		c.m.Unlock()
		return nil
	}
}

func WithSessionPromptState(state *SessionPromptState) ConfigOption {
	return func(c *Config) error {
		if state != nil {
			c.SessionPromptState = state
		}
		return nil
	}
}

func WithSessionTitle(title string) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.SessionTitle = title
		c.m.Unlock()
		return nil
	}
}

// WithAICallback 设置统一的 AI 回调（导出名为 aiagent.aiCallback）
// WARNING 粗粒度的ai callback 设置，只可在测试或者功能固定单一的ai模块（如知识库蒸馏）使用，其他位置应该用 WithAutoTieredAICallback
// 参数:
//   - cb: AI 回调函数
//
// 返回值:
//   - 配置选项
//
// Example:
// ```
// // cb 由 aicommon 构造（示意性示例）
// opt = aiagent.aiCallback(cb)
// println(opt)
// ```
func WithAICallback(cb AICallbackType) ConfigOption {
	return func(c *Config) error {
		c.legacyAICallbackConfigured = true
		if c.m == nil {
			c.m = &sync.Mutex{}
		}

		// if callback is nil, use default ai.Chat
		if cb == nil {
			cb = AIChatToAICallbackType(ai.Chat)
		}

		oCb := cb
		c.m.Lock()
		c.setOriginalAICallbackLocked(oCb)
		c.setQualityPriorityAICallbackLocked(cb)
		c.setSpeedPriorityAICallbackLocked(cb)
		c.setVisionPriorityAICallbackLocked(cb)
		c.m.Unlock()
		return nil
	}
}

// WithFastAICallback 快速 ai callback 设置, 只做设置，不做任何其他的处理 包括 wrapper：主要使用场景：调用主线无关的liteforge时
func WithFastAICallback(cb AICallbackType) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}

		c.m.Lock()
		defer c.m.Unlock()
		c.setFastAICallbackLocked(cb)
		return nil
	}
}

func WithAICallbacks(callbacks *AICallbacks) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.setAICallbacksLocked(callbacks)
		c.m.Unlock()
		return nil
	}
}

// WithInheritTieredAICallback captures callbacks and their quality-context binding
// when the options are prepared, including for children waiting in a queue.
// A nil explicit model stays nil so global model selection remains dynamic.
// Pending overflow recovery is runtime-local and is deliberately not inherited.
func WithInheritTieredAICallback(parent *Config, force bool) ConfigOption {
	var raw *AICallbacks
	var contextEnabled bool
	var model *ypb.AIModelConfig
	if parent != nil {
		if parent.m != nil {
			parent.m.Lock()
			defer parent.m.Unlock()
		}
		raw = parent.AICallbacks.RawClone()
		contextEnabled = parent.modelContextSettingsEnabled
		if parent.primaryModelContextConfig != nil {
			model = proto.Clone(parent.primaryModelContextConfig).(*ypb.AIModelConfig)
		}
	}
	return func(c *Config) error {
		if raw == nil {
			return nil
		}
		if raw.QualityPriorityRaw == nil && raw.SpeedPriorityRaw == nil && raw.VisionPriorityRaw == nil && !force {
			return nil
		}
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.setAICallbacksLocked(raw)
		c.modelContextSettingsEnabled = contextEnabled
		c.primaryModelContextConfig = nil
		if model != nil {
			c.primaryModelContextConfig = proto.Clone(model).(*ypb.AIModelConfig)
		}
		c.m.Unlock()
		return nil
	}
}

func WithToolManager(tm *buildinaitools.AiToolManager) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.AiToolManager = tm
		c.m.Unlock()
		return nil
	}
}

// WithQualityPriorityAICallback 设置质量优先档的 AI 回调（导出名为 aiagent.planAICallback / coordinatorAICallback）
// 参数:
//   - cb: AI 回调函数
//
// 返回值:
//   - 配置选项
//
// Example:
// ```
// // cb 由 aicommon 构造（示意性示例）
// opt = aiagent.planAICallback(cb)
// println(opt)
// ```
func WithQualityPriorityAICallback(cb AICallbackType) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.setQualityPriorityAICallbackLocked(cb)
		c.m.Unlock()
		return nil
	}
}

// WithSpeedPriorityAICallback 设置速度优先档的 AI 回调（导出名为 aiagent.taskAICallback）
// 参数:
//   - cb: AI 回调函数
//
// 返回值:
//   - 配置选项
//
// Example:
// ```
// // cb 由 aicommon 构造（示意性示例）
// opt = aiagent.taskAICallback(cb)
// println(opt)
// ```
func WithSpeedPriorityAICallback(cb AICallbackType) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.setSpeedPriorityAICallbackLocked(cb)
		c.m.Unlock()
		return nil
	}
}

// WithVisionPriorityAICallback sets the session-scoped callback for image understanding.
func WithVisionPriorityAICallback(cb AICallbackType) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.setVisionPriorityAICallbackLocked(cb)
		c.m.Unlock()
		return nil
	}
}

// WithTieredAICallback configures quality, speed, and vision callbacks using
// tiered AI configuration. singleModelMode optionally overrides the Config
// mode used only while constructing these callbacks.
func WithTieredAICallback(singleModelMode ...bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		single := c.IsSingleAIModelMode()
		if len(singleModelMode) > 0 {
			single = singleModelMode[0]
		}

		// Check if tiered AI config is enabled
		if !single && !consts.IsTieredAIModelConfigEnabled() {
			log.Debugf("Tiered AI config not enabled, skipping tiered callback configuration")
			return nil
		}

		c.modelContextSettingsEnabled = true
		serviceName, modelName, err := GetIntelligentAIModelInfo(single)
		if err != nil {
			log.Warnf("Failed to get service and model name from tiered config: %v", err)
		} else {
			log.Debugf("Configuring tiered AI callbacks with service=%s model=%s", serviceName, modelName)
			c.AiModelName = modelName
			c.AiServerName = serviceName
		}

		// Configure quality priority callback (uses intelligent model)
		intelligentFactory, err := newTierAICallbackFactory(consts.TierIntelligent, single)
		if err == nil {
			c.m.Lock()
			c.setQualityPriorityAICallbackFactoryLocked(intelligentFactory)
			c.m.Unlock()
			log.Debugf("Configured quality priority callback from intelligent model")
		} else {
			log.Warnf("Failed to load intelligent model callback: %v", err)
		}

		lightweightFactory, err := newTierAICallbackFactory(consts.TierLightweight, single)
		if err == nil {
			c.m.Lock()
			c.setSpeedPriorityAICallbackFactoryLocked(lightweightFactory)
			c.m.Unlock()
			log.Debugf("Configured speed priority callback from lightweight model")
		} else {
			log.Warnf("Failed to load lightweight model callback: %v", err)
		}

		visionFactory, err := newTierAICallbackFactory(consts.TierVision, single)
		if err == nil {
			c.m.Lock()
			c.setVisionPriorityAICallbackFactoryLocked(visionFactory)
			c.m.Unlock()
			log.Debugf("Configured vision priority callback from vision model")
		} else {
			log.Warnf("Failed to load vision model callback: %v", err)
		}

		return nil
	}
}

// GetUserUsageCallback 返回用户脚本通过 ai.usageCallback(...) 注册的 callback,
// 由 Tiered AI 路径 (GetXxxAIModelCallback) 在创建 LoadAIService 时再次注入到 opts
// 中, 修复 React loop 内 chat 不触发用户 callback 的 bug.
// 关键词: GetUserUsageCallback, Tiered AI usage 透传
func (c *Config) GetUserUsageCallback() func(*aispec.ChatUsage) {
	if c == nil {
		return nil
	}
	return c.userUsageCallback
}

// SetUserUsageCallback 设置 user 端的 UsageCallback. 一般由 aiengine.WithAIConfig
// 在解析 ai.usageCallback(cb) 时调用. nil 表示禁用.
// 关键词: SetUserUsageCallback
func (c *Config) SetUserUsageCallback(cb func(*aispec.ChatUsage)) {
	if c == nil {
		return
	}
	if c.m == nil {
		c.m = &sync.Mutex{}
	}
	c.m.Lock()
	defer c.m.Unlock()
	c.userUsageCallback = cb
}

// SetVerificationWatchdogToolBlockingHooks registers callbacks invoked immediately
// before and after synchronous blocking tool execution in the ReAct invoker.
// Pass nil for both to clear. Used by reactloops to pause the verification watchdog
// while a tool holds the ReAct thread.
func (c *Config) SetVerificationWatchdogToolBlockingHooks(start, end func()) {
	if c == nil {
		return
	}
	if c.m == nil {
		c.m = &sync.Mutex{}
	}
	c.m.Lock()
	defer c.m.Unlock()
	c.verificationWatchdogToolBlockingStart = start
	c.verificationWatchdogToolBlockingEnd = end
}

// RunVerificationWatchdogToolBlockingStart runs the registered start hook if any.
func (c *Config) RunVerificationWatchdogToolBlockingStart() {
	if c == nil {
		return
	}
	if c.m == nil {
		return
	}
	c.m.Lock()
	fn := c.verificationWatchdogToolBlockingStart
	c.m.Unlock()
	if fn != nil {
		fn()
	}
}

// RunVerificationWatchdogToolBlockingEnd runs the registered end hook if any.
func (c *Config) RunVerificationWatchdogToolBlockingEnd() {
	if c == nil {
		return
	}
	if c.m == nil {
		return
	}
	c.m.Lock()
	fn := c.verificationWatchdogToolBlockingEnd
	c.m.Unlock()
	if fn != nil {
		fn()
	}
}

// WithUserUsageCallback 把 user 端 UsageCallback 写入 Config, 供 Tiered AI 路径
// 在重新构造 chat opts 时注入 aispec.WithUsageCallback.
// 关键词: WithUserUsageCallback, ai.usageCallback 透传
func WithUserUsageCallback(cb func(*aispec.ChatUsage)) ConfigOption {
	return func(c *Config) error {
		c.SetUserUsageCallback(cb)
		return nil
	}
}

// WithAutoTieredAICallback automatically configures tiered AI callbacks if tiered config is enabled
// Otherwise, it falls back to the provided default callback
func WithAutoTieredAICallback(defaultCallback AICallbackType) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}

		// Check if tiered AI config is enabled
		if c.IsSingleAIModelMode() || consts.IsTieredAIModelConfigEnabled() {
			// Try to configure tiered callbacks
			if err := WithTieredAICallback(c.IsSingleAIModelMode())(c); err == nil {
				// Also set the original callback if not already set
				if defaultCallback != nil { // force set original callback to default if tiered config is enabled, to ensure async tasks have a valid callback
					c.m.Lock()
					c.setOriginalAICallbackLocked(defaultCallback)
					c.m.Unlock()
				}
				return nil
			}
		}

		// Fall back to default callback for all priorities
		if defaultCallback != nil {
			c.m.Lock()
			c.setOriginalAICallbackLocked(defaultCallback)
			c.setQualityPriorityAICallbackLocked(defaultCallback)
			c.setSpeedPriorityAICallbackLocked(defaultCallback)
			c.setVisionPriorityAICallbackLocked(defaultCallback)
			c.m.Unlock()
		}
		return nil
	}
}

// AI retry / limits
func WithAITransactionAutoRetry(n int64) ConfigOption {
	return func(c *Config) error {
		if n < 0 {
			return utils.Error("ai transaction auto retry must be >= 0")
		}
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.AiTransactionAutoRetry = n
		c.m.Unlock()
		return nil
	}
}

// WithPromptOverflowRetryMax bounds compress-and-retry rounds after a confirmed
// prompt overflow. 0 disables the retry and keeps the previous behavior.
func WithPromptOverflowRetryMax(n int) ConfigOption {
	return func(c *Config) error {
		if n < 0 {
			return utils.Error("prompt overflow retry max must be >= 0")
		}
		c.promptOverflowRetryMax = n
		return nil
	}
}

// WithAIRetryWaitFunc overrides how retry delays are waited. It is primarily
// useful for deterministic tests that need to observe retries without sleeping
// for the production backoff duration. A nil function restores the default,
// context-aware timer.
func WithAIRetryWaitFunc(wait func(context.Context, time.Duration) error) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		defer c.m.Unlock()
		c.aiRetryWaitFunc = wait
		c.Ctx = withAIRetryWaitFuncContext(c.Ctx, wait)
		return nil
	}
}

// GetAIRetryWaitFunc returns the configured retry waiter for child runtimes.
func (c *Config) GetAIRetryWaitFunc() func(context.Context, time.Duration) error {
	if c == nil {
		return nil
	}
	return c.aiRetryWaitFunc
}

func WithAiCallTokenLimit(limit int64) ConfigOption {
	return func(c *Config) error {
		if limit < 0 {
			return utils.Error("ai call token limit must be >= 0")
		}
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.AiCallTokenLimit = limit
		c.m.Unlock()
		return nil
	}
}

func WithPromptHook(hook func(string) string) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.PromptHook = hook
		c.m.Unlock()
		return nil
	}
}

// UserPresetPromptMaxLength is the maximum size of user preset prompt in tokens.
const UserPresetPromptMaxLength = 4000

func WithUserPresetPrompt(prompt string) ConfigOption {
	return func(c *Config) error {
		if TokenCountExceeds(prompt, UserPresetPromptMaxLength) {
			prompt = ShrinkByTokens(prompt, UserPresetPromptMaxLength)
		}
		c.UserPresetPrompt = prompt
		return nil
	}
}

// ============ Skill Loader Configuration ============
// These options provide user-friendly ways to configure AI skills.
// Skills are loaded from SKILL.md files and made available to the ReActLoop
// via the loading_skills and change_skill_view_offset actions.
//
// Multiple sources can be accumulated: calling WithSkillsLocalDir, WithSkillsZipFile,
// or WithSkillsFS multiple times will add sources to the same loader, not replace it.

// ensureSkillLoader lazily initializes the skill loader on first use.
func (c *Config) ensureSkillLoader() *aiskillloader.AutoSkillLoader {
	if c.skillLoader == nil {
		loader, err := aiskillloader.NewAutoSkillLoader()
		if err != nil {
			log.Errorf("failed to create skill loader: %v", err)
			return nil
		}
		c.skillLoader = loader
	}
	return c.skillLoader
}

// WithSkillsLocalDir adds a local directory as a skill source.
// This is the most user-friendly option for loading skills from a directory.
// The directory should contain subdirectories, each with a SKILL.md file.
// Can be called multiple times to add multiple directories.
//
// Example:
//
//	aicommon.WithSkillsLocalDir("/path/to/skills")
//	aicommon.WithSkillsLocalDir("/another/path/to/skills")
func WithSkillsLocalDir(dirPath string) ConfigOption {
	return func(c *Config) error {
		loader := c.ensureSkillLoader()
		if loader == nil {
			return utils.Error("failed to ensure skill loader")
		}
		_, err := loader.AddLocalDir(dirPath)
		if err != nil {
			return utils.Wrapf(err, "failed to add skills from directory: %s", dirPath)
		}
		return nil
	}
}

// WithSkillsArchiveFile adds an archive file as a skill source.
// Useful for distributing skills as a single file.
// Supported archive formats are zip, tar, tar.gz and tgz.
// The archive should contain subdirectories, each with a SKILL.md file.
// Can be called multiple times to add multiple archive files.
//
// Example:
//
//	aicommon.WithSkillsArchiveFile("/path/to/skills.tar.gz")
func WithSkillsArchiveFile(archivePath string) ConfigOption {
	return func(c *Config) error {
		loader := c.ensureSkillLoader()
		if loader == nil {
			return utils.Error("failed to ensure skill loader")
		}
		_, err := loader.AddArchiveFile(archivePath)
		if err != nil {
			return utils.Wrapf(err, "failed to add skills from archive: %s", archivePath)
		}
		return nil
	}
}

// WithSkillsZipFile adds an archive file as a skill source.
// Deprecated: use WithSkillsArchiveFile instead.
func WithSkillsZipFile(zipPath string) ConfigOption {
	return WithSkillsArchiveFile(zipPath)
}

// WithSkillsFS adds a filesystem as a skill source.
// Advanced option for custom filesystem implementations.
// The filesystem should contain subdirectories, each with a SKILL.md file.
// Can be called multiple times to add multiple filesystems.
//
// Example:
//
//	vfs := filesys.NewVirtualFs()
//	vfs.AddFile("my-skill/SKILL.md", skillContent)
//	aicommon.WithSkillsFS(vfs)
func WithSkillsFS(fsys fi.FileSystem) ConfigOption {
	return func(c *Config) error {
		loader := c.ensureSkillLoader()
		if loader == nil {
			return utils.Error("failed to ensure skill loader")
		}
		_, err := loader.AddSource(fsys)
		if err != nil {
			return utils.Wrapf(err, "failed to add skills from filesystem")
		}
		return nil
	}
}

// WithSkillLoader replaces the skill loader with a pre-configured one.
// Advanced option for users who want full control over skill loading.
// Note: this replaces any previously added sources.
//
// Example:
//
//	loader, _ := aiskillloader.NewAutoSkillLoader(
//	    aiskillloader.WithAutoLoad_LocalDir("/path/to/skills"),
//	)
//	aicommon.WithSkillLoader(loader)
func WithSkillLoader(loader *aiskillloader.AutoSkillLoader) ConfigOption {
	return func(c *Config) error {
		c.skillLoader = loader
		return nil
	}
}

// GetSkillLoader returns the configured SkillLoader.
// This is used internally by ReActLoop to access skills.
// Returns nil interface if no skill loader is configured (avoids typed-nil interface pitfall).
func (c *Config) GetSkillLoader() aiskillloader.SkillLoader {
	if c.skillLoader == nil {
		return nil
	}
	return c.skillLoader
}

// IsAutoSkillsDisabled reports whether automatic skill discovery and built-in
// skill loading are disabled for this config.
func (c *Config) IsAutoSkillsDisabled() bool {
	if c == nil {
		return true
	}
	return c.disableAutoSkills
}

// GetRestoredSkillNames returns skill names restored from a previous persistent session.
func (c *Config) GetRestoredSkillNames() []string {
	return c.restoredSkillNames
}

// SaveLoadedSkillNames persists the given skill names to the DB for the current persistent session.
func (c *Config) SaveLoadedSkillNames(skillNames []string) {
	if c.PersistentSessionId == "" {
		return
	}
	db := c.GetDB()
	if db == nil {
		return
	}
	joined := strings.Join(skillNames, ",")
	if err := yakit.UpdateAIAgentRuntimeLoadedSkillNames(db, c.PersistentSessionId, joined); err != nil {
		log.Warnf("failed to save loaded skill names for session [%s]: %v", c.PersistentSessionId, err)
	}
}

func (c *Config) AppendRelatedRuntimeID(runtimeID string) {
	if c == nil || c.PersistentSessionId == "" {
		return
	}
	db := c.GetDB()
	if db == nil {
		return
	}
	if err := yakit.AppendAISessionMetaRelatedRuntimeID(db, c.PersistentSessionId, runtimeID); err != nil {
		log.Warnf("failed to append related runtime id for session [%s]: %v", c.PersistentSessionId, err)
	}
}

// WithDisableAutoSkills controls automatic loading of skills from the default directory
// and built-in embedded skills.
// By default (false), NewConfig will automatically load skills from ~/.yakit-projects/ai-skills
// if the directory exists, and NewReAct will load built-in skills.
// Pass true to disable that behavior.
//
// This is typically used in test environments to isolate tests from user-installed skills.
//
// Example:
//
//	config := aicommon.NewConfig(ctx, aicommon.WithDisableAutoSkills(true))
func WithDisableAutoSkills(disable bool) ConfigOption {
	return func(c *Config) error {
		c.disableAutoSkills = disable
		return nil
	}
}

// LoadBuiltinSkillsFS adds a built-in skills filesystem to the skill loader.
// It respects disableAutoSkills: if auto-skills are disabled, this is a no-op.
// This is called by aireact.NewReAct to load embedded production skills
// that ship with the binary.
func (c *Config) LoadBuiltinSkillsFS(fsys fi.FileSystem) error {
	if c.disableAutoSkills {
		return nil
	}
	loader := c.ensureSkillLoader()
	if loader == nil {
		return utils.Error("failed to ensure skill loader")
	}
	_, err := loader.AddSource(fsys)
	return err
}

// LoadBuiltinSkillsFromDir loads skills from a local directory on disk.
// It respects disableAutoSkills: if auto-skills are disabled, this is a no-op.
// This is the preferred way to load skills: built-in skills are first extracted
// to the directory, then loaded from there, allowing users to view and modify them.
// Uses RescanLocalDir to always re-walk the directory, since built-in skills may
// have been freshly extracted after the initial RefreshFromDirs scan.
func (c *Config) LoadBuiltinSkillsFromDir(dirPath string) error {
	if c.disableAutoSkills {
		return nil
	}
	loader := c.ensureSkillLoader()
	if loader == nil {
		return utils.Error("failed to ensure skill loader")
	}
	_, err := loader.RescanLocalDir(dirPath)
	return err
}

// Consumption pointers
func WithAIConsumptionPointers(input *int64, output *int64, tierStats ...*omap.OrderedMap[consts.ModelTier, *ConsumptionStats]) ConfigOption {
	return func(c *Config) error {
		state := c.ensureConsumptionState()
		if state == nil {
			return nil
		}
		state.SetConsumptionPointers(input, output)
		if len(tierStats) > 0 && tierStats[0] != nil {
			state.SetTierConsumptionStats(tierStats[0])
		}
		return nil
	}
}

func WithHotPatchOptionChan(ch *chanx.UnlimitedChan[ConfigOption]) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.HotPatchOptionChan = ch
		c.m.Unlock()
		return nil
	}
}

// WithEmitter reuses an existing emitter instead of creating a fresh one in NewConfig.
// PE task execution passes the task-scoped emitter so child invokers inherit TaskIndex
// processors and other stacked event metadata from the parent coordinator.
func WithEmitter(emitter *Emitter) ConfigOption {
	return func(c *Config) error {
		if emitter != nil {
			c.Emitter = emitter
		}
		return nil
	}
}

// WithLegionResultRuntime installs the server-side result runtime that routes
// AI tool and focus-script risks/assets back to Legion. Desktop and client-only
// runtimes leave it unset; their risks stay in process-local SQLite.
func WithLegionResultRuntime(runtime LegionResultRuntime) ConfigOption {
	return func(c *Config) error {
		c.LegionResultRuntime = runtime
		return nil
	}
}

func (c *Config) GetLegionResultRuntime() LegionResultRuntime {
	if c == nil {
		return nil
	}
	return c.LegionResultRuntime
}

// Event / output
func WithEventHandler(handler func(e *schema.AiOutputEvent)) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.EventHandler = handler
		c.m.Unlock()
		return nil
	}
}

// WithEventLoopStartHook registers a callback invoked when the ReAct input event loop starts.
func WithEventLoopStartHook(hook func()) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.EventLoopStartHook = hook
		c.m.Unlock()
		return nil
	}
}

// WithEventLoopDoneHook registers a callback invoked when the ReAct input event loop exits.
func WithEventLoopDoneHook(hook func()) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.EventLoopDoneHook = hook
		c.m.Unlock()
		return nil
	}
}

func WithDisableOutputEventType(types ...string) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.DisableOutputEventType = append([]string{}, types...)
		c.m.Unlock()
		return nil
	}
}

func WithSaveEvent(v bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.SaveEvent = v
		c.m.Unlock()
		return nil
	}
}

func WithGuardianEventTrigger(eventTrigger schema.EventType, callback GuardianEventTrigger) ConfigOption {
	return func(config *Config) error {
		config.m.Lock()
		defer config.m.Unlock()

		if config.Guardian == nil {
			return utils.Error("BUG: guardian cannot be empty (ASYNC Guardian)")
		}
		return config.Guardian.RegisterEventTrigger(eventTrigger, callback)
	}
}

func WithGuardianMirrorStreamMirror(streamName string, callback GuardianMirrorStreamTrigger) ConfigOption {
	return func(config *Config) error {
		config.m.Lock()
		defer config.m.Unlock()

		if config.Guardian == nil {
			return utils.Error("BUG: guardian cannot be empty (ASYNC Guardian)")
		}
		return config.Guardian.RegisterMirrorStreamTrigger(streamName, callback)
	}
}

// Prompt/tool/blueprint related
func WithTopToolsCount(n int) ConfigOption {
	return func(c *Config) error {
		if n < 0 {
			return utils.Error("top tools count must be >= 0")
		}
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.TopToolsCount = n
		c.m.Unlock()
		return nil
	}
}

// WithShowForgeListInPrompt controls whether the AI Forge list is rendered in the base prompt.
// Default is false: forges are hidden from prompt and discoverable via search_capabilities tool.
// Set to true to restore the original behavior of showing forge list directly in the prompt.
func WithShowForgeListInPrompt(show bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.ShowForgeListInPrompt = show
		c.m.Unlock()
		return nil
	}
}

func WithAIBlueprintManager(factory AIForgeFactory) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.AiForgeManager = factory
		c.m.Unlock()
		return nil
	}
}

func WithDynamicContextProvider(name string, provider ContextProvider) ConfigOption {
	return func(c *Config) error {
		if name != "" {
			c.ContextProviderManager.Register(name, provider)
		}
		return nil
	}
}

// WithTracedDynamicContextProvider registers a dynamic context provider with tracing capabilities
// It tracks changes between calls and provides diff information
func WithTracedDynamicContextProvider(name string, provider ContextProvider) ConfigOption {
	return func(c *Config) error {
		if name != "" {
			c.ContextProviderManager.RegisterTracedContent(name, provider)
		}
		return nil
	}
}

func WithAiToolManagerOptions(opts ...buildinaitools.ToolManagerOption) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		defer c.m.Unlock()
		if c.AiToolManagerOption == nil {
			c.AiToolManagerOption = make([]buildinaitools.ToolManagerOption, 0)
		}
		c.AiToolManagerOption = append(c.AiToolManagerOption, opts...)
		return nil
	}
}

func WithAiToolManager(manager *buildinaitools.AiToolManager) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.AiToolManager = manager
		c.inheritedToolManager = false
		c.m.Unlock()
		return nil
	}
}

// WithInheritedAiToolManager shares the parent's live authority without replaying
// a configuration snapshot's MCP policy when this child is constructed later.
// Apply after the copied parent options, before any explicit child overrides.
func WithInheritedAiToolManager(manager *buildinaitools.AiToolManager) ConfigOption {
	return func(c *Config) error {
		if err := WithAiToolManager(manager)(c); err != nil {
			return err
		}
		c.inheritedToolManager = manager != nil
		return nil
	}
}

// WithDisableToolUse 禁用工具调用（导出名为 aiagent.disableToolUse）
// 参数:
//   - disable: 是否禁用工具调用
//
// 返回值:
//   - 配置选项
//
// Example:
// ```
// opt = aiagent.disableToolUse(true)
// println(opt)
// ```
func WithDisableToolUse(disable bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.DisableToolUse = disable
		c.m.Unlock()
		return nil
	}
}

func (c *Config) IsToolUseDisabled() bool {
	if c.m != nil {
		c.m.Lock()
		defer c.m.Unlock()
	}
	return c.DisableToolUse
}

// GetDisableCommandSecurityRules reads the master switch while a session
// hotpatch may update it.
func (c *Config) GetDisableCommandSecurityRules() bool {
	if c == nil {
		return true
	}
	c.syntaxFlowRulesMu.RLock()
	defer c.syntaxFlowRulesMu.RUnlock()
	return c.DisableCommandSecurityRules
}

// WithDisableCommandSecurityRules is the master command-security switch.
// Disabling it skips both built-in and custom Bash rules.
func WithDisableCommandSecurityRules(disable bool) ConfigOption {
	return func(c *Config) error {
		c.syntaxFlowRulesMu.Lock()
		c.DisableCommandSecurityRules = disable
		c.syntaxFlowRulesMu.Unlock()
		return nil
	}
}

// GetDisableBuiltinSyntaxFlowRules reads the built-in-only switch while a
// session hotpatch may update it.
func (c *Config) GetDisableBuiltinSyntaxFlowRules() bool {
	if c == nil {
		return true
	}
	c.syntaxFlowRulesMu.RLock()
	defer c.syntaxFlowRulesMu.RUnlock()
	return c.DisableBuiltinSyntaxFlowRules
}

// WithDisableBuiltinSyntaxFlowRules disables only the built-in Bash SyntaxFlow
// rule source; user-authored rules still run.
func WithDisableBuiltinSyntaxFlowRules(disable bool) ConfigOption {
	return func(c *Config) error {
		c.syntaxFlowRulesMu.Lock()
		c.DisableBuiltinSyntaxFlowRules = disable
		c.syntaxFlowRulesMu.Unlock()
		return nil
	}
}

func WithEnableToolManagerAISearch(enable bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		defer c.m.Unlock()
		c.EnableAISearch = enable
		return nil
	}
}

// queueToolManagerUpdateLocked defers only built-in manager mutations during
// constructor option collection. The caller must hold c.m.
func (c *Config) queueToolManagerUpdateLocked(apply func(*buildinaitools.AiToolManager) error) bool {
	if !c.collectingToolManagerOptions || c.AiToolManager == nil {
		return false
	}
	c.pendingToolManagerUpdates = append(c.pendingToolManagerUpdates, toolManagerConfigUpdate{
		manager: c.AiToolManager,
		apply:   apply,
	})
	return true
}

func WithDisallowMCPServers(disallow bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		defer c.m.Unlock()
		c.DisallowMCPServers = disallow
		c.inheritedToolManager = false // An explicit override is a policy mutation.
		deferred := c.queueToolManagerUpdateLocked(func(manager *buildinaitools.AiToolManager) error {
			manager.SetDisallowMCPServers(disallow)
			return nil
		})
		if c.AiToolManager != nil && !deferred {
			c.AiToolManager.SetDisallowMCPServers(disallow)
		}
		if c.AiToolManagerOption == nil {
			c.AiToolManagerOption = make([]buildinaitools.ToolManagerOption, 0)
		}
		c.AiToolManagerOption = append(c.AiToolManagerOption, buildinaitools.WithDisallowMCPServers(disallow))
		return nil
	}
}

func WithEnableDispatchSubReactAgent(enable bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		defer c.m.Unlock()
		c.EnableDispatchSubReactAgents = enable
		return nil
	}
}

func WithPreferDispatchSubReactAgents(enable bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		defer c.m.Unlock()
		c.PreferDispatchSubReactAgents = enable
		return nil
	}
}

func WithEnableMultiAgentMode(enable bool) ConfigOption {
	return func(c *Config) error {
		if err := WithEnableDispatchSubReactAgent(enable)(c); err != nil {
			return err
		}
		return WithPreferDispatchSubReactAgents(enable)(c)
	}
}

func WithMaxSubAgents(n int64) ConfigOption {
	return func(c *Config) error {
		if n < 0 {
			return utils.Error("max sub agents must be >= 0")
		}
		if n == 0 {
			n = DefaultMaxSubAgentConcurrency
		}
		if n > AbsoluteMaxSubAgentConcurrency {
			n = AbsoluteMaxSubAgentConcurrency
		}
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.MaxSubAgents = n
		c.m.Unlock()
		return nil
	}
}

// ExtraMCPServer 描述一个会话级显式挂载的 MCP server。
// AllowedTools 非空时，client 侧只保留名字在白名单内的工具，server 多暴露的一律丢弃。
type ExtraMCPServer struct {
	Server       *schema.MCPServer
	AllowedTools []string
}

// WithExtraMCPServers 为本会话挂载额外的 MCP server（内存态，不落 profile DB、不进全局列表）。
func WithExtraMCPServers(servers ...*ExtraMCPServer) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		defer c.m.Unlock()
		for _, s := range servers {
			if s == nil || s.Server == nil {
				continue
			}
			c.ExtraMCPServers = append(c.ExtraMCPServers, s)
		}
		return nil
	}
}

// WithRestrictToolsToExtraMCPServers 钳制会话工具集为仅 ExtraMCPServers 暴露的工具，
// 禁用工具搜索/forge/内置工具，确保 agent 只能调用注入的 session MCP 工具。
func WithRestrictToolsToExtraMCPServers(restrict bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		defer c.m.Unlock()
		c.RestrictToolsToExtraMCPServers = restrict
		return nil
	}
}

func WithDisableWebSearch(disable bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		defer c.m.Unlock()
		c.DisableWebSearch = disable
		return nil
	}
}

func WithJarOperator() ConfigOption {
	return func(c *Config) error {
		tools, err := fstools.CreateJarOperator()
		if err != nil {
			return utils.Errorf("create jar operator tools: %v", err)
		}
		return WithTools(tools...)(c)
	}
}

// WithOmniSearchTool 启用全网搜索工具（导出名为 aiagent.omniSearchTool）
// 参数:
//   - 无
//
// 返回值:
//   - 配置选项
//
// Example:
// ```
// opt = aiagent.omniSearchTool()
// println(opt)
// ```
func WithOmniSearchTool() ConfigOption {
	return func(c *Config) error {
		return nil
	}
}

func WithQwenNoThink() ConfigOption {
	return WithPromptHook(func(origin string) string {
		return origin + "/nothink"
	})
}

// WithAllowRequireForUserInteract 设置是否允许向用户发起交互请求（导出名为 aiagent.allowRequireForUserInteract）
// 参数:
//   - v: 是否允许用户交互
//
// 返回值:
//   - 配置选项
//
// Example:
// ```
// opt = aiagent.allowRequireForUserInteract(true)
// println(opt)
// ```
func WithAllowRequireForUserInteract(v bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.AllowRequireForUserInteract = v
		c.m.Unlock()
		if !v {
			return c.cancelPendingClarifications()
		}
		return nil
	}
}

// GetAgreePolicy returns the active review policy. It is intentionally a
// getter rather than a public field read so callers holding the narrower
// AICallerConfigIf interface can still resolve security-rule interactions.
func (c *Config) GetAgreePolicy() AgreePolicyType {
	if c == nil {
		return AgreePolicyManual
	}
	if c.m != nil {
		c.m.Lock()
		defer c.m.Unlock()
	}
	return c.AgreePolicy
}

// WithAgreePolicy 设置操作审批策略（导出名为 aiagent.agreePolicy）
// 参数:
//   - p: 审批策略，如自动、AI、手动等
//
// 返回值:
//   - 配置选项
//
// Example:
// ```
// // p 由 aicommon 提供（示意性示例）
// opt = aiagent.agreePolicy(p)
// println(opt)
// ```
func WithAgreePolicy(p AgreePolicyType) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.AgreePolicy = p
		c.m.Unlock()
		return nil
	}
}

// WithAIAgree 设置由 AI 自动审批操作（导出名为 aiagent.agreePolicyAI）
// 参数:
//   - 无
//
// 返回值:
//   - 配置选项
//
// Example:
// ```
// opt = aiagent.agreePolicyAI()
// println(opt)
// ```
func WithAIAgree() ConfigOption {
	return func(c *Config) error {
		c.m.Lock()
		defer c.m.Unlock()
		c.AgreePolicy = AgreePolicyAI
		return nil
	}
}

// WithAgreeManual 设置由人工手动审批操作（导出名为 aiagent.agreeManual）
// 参数:
//   - 无
//
// 返回值:
//   - 配置选项
//
// Example:
// ```
// opt = aiagent.agreeManual()
// println(opt)
// ```
func WithAgreeManual() ConfigOption {
	return func(c *Config) error {
		c.m.Lock()
		defer c.m.Unlock()
		c.AgreePolicy = AgreePolicyManual
		return nil
	}
}

// WithAgreeAuto 设置自动审批通过所有操作（导出名为 aiagent.agreeAuto）
// 参数:
//   - 无
//
// 返回值:
//   - 配置选项
//
// Example:
// ```
// opt = aiagent.agreeAuto()
// println(opt)
// ```
func WithAgreeAuto() ConfigOption {
	return func(c *Config) error {
		c.m.Lock()
		defer c.m.Unlock()
		c.AgreePolicy = AgreePolicyAuto
		return nil
	}
}

func WithAiAgreeRiskControl(rc RiskControl) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.AiAgreeRiskControl = rc
		c.m.Unlock()
		return nil
	}
}

func WithDisableDynamicPlanning(b ...bool) ConfigOption {
	return func(c *Config) error {
		if len(b) > 0 {
			c.DisableDynamicPlanning = b[0]
		} else {
			c.DisableDynamicPlanning = true
		}
		return nil
	}
}

func WithAiPlanReviewControl(rc PlanningReviewControl) ConfigOption {
	return func(c *Config) error {
		c.AiPlanReviewControl = rc
		return nil
	}
}

func WithAiTaskReviewControl(rc PlanningReviewControl) ConfigOption {
	return func(c *Config) error {
		c.AiTaskReviewControl = rc
		return nil
	}
}

func WithAgreeInterval(d time.Duration) ConfigOption {
	return func(c *Config) error {
		if d < 0 {
			return utils.Error("agree interval cannot be negative")
		}
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.AgreeInterval = d
		c.m.Unlock()
		return nil
	}
}

func WithAgreeAIScoreLowMid(low, mid float64) ConfigOption {
	return func(c *Config) error {
		if low < 0 || low > 1 || mid < 0 || mid > 1 {
			return utils.Error("agree scores must be in [0,1]")
		}
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.AgreeAIScoreLow = low
		c.AgreeAIScoreMiddle = mid
		c.m.Unlock()
		return nil
	}
}

func WithAgreeAIRiskCtrlScore(score float64) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		low := score
		if score > 0.2 {
			low = score - 0.2
		}
		c.m.Lock()
		c.AgreeAIScoreLow = low
		c.AgreeAIScoreMiddle = score
		c.m.Unlock()
		return nil
	}
}

func WithAgreeManualCallback(cb func(context.Context, *Config) (aitool.InvokeParams, error)) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.AgreeManualCallback = cb
		c.m.Unlock()
		return nil
	}
}

// Memory / timeline
func WithMemoryLimits(contentSizeLimit, totalContentLimit int) ConfigOption {
	return func(c *Config) error {
		if contentSizeLimit < 0 || totalContentLimit < 0 {
			return utils.Error("memory limits cannot be negative")
		}
		if c == nil {
			return nil
		}
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.TimelineTotalContentLimit = totalContentLimit
		c.m.Unlock()
		c.applyTimelineContentSizeLimit(contentSizeLimit)
		return nil
	}
}

func WithAllowPlanUserInteract(v bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.AllowPlanUserInteract = v
		c.m.Unlock()
		return nil
	}
}

func WithForceManualPlanReview(b ...bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		if len(b) > 0 {
			c.ForceManualPlanReview = b[0]
		} else {
			c.ForceManualPlanReview = true
		}
		c.m.Unlock()
		return nil
	}
}

// WithPlanPrompt sets additional context that will be injected into the Plan phase only.
// This content appears once during plan initialization and does not affect subsequent task execution.
// It is useful for providing planning-specific instructions or constraints.
func WithPlanPrompt(prompt string) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.PlanPrompt = prompt
		c.m.Unlock()
		return nil
	}
}

func WithDisableToolsName(toolsName ...string) ConfigOption {
	return func(c *Config) error {
		return WithAiToolManagerOptions(buildinaitools.WithDisableTools(toolsName))(c)
	}
}

func WithEnableToolsName(toolsName ...string) ConfigOption {
	return func(c *Config) error {
		return WithAiToolManagerOptions(buildinaitools.WithEnabledTools(toolsName))(c)
	}
}

func WithPlanUserInteractMaxCount(i int64) ConfigOption {
	return func(c *Config) error {
		c.m.Lock()
		defer c.m.Unlock()

		if i <= 0 {
			i = 3
		}
		c.PlanUserInteractMaxCount = i
		return nil
	}
}

// WithSystemFileOperator 为 AI 启用系统文件操作工具集（导出名为 aiagent.systemFileOperator）
// 参数:
//   - 无
//
// 返回值:
//   - 配置选项
//
// Example:
// ```
// opt = aiagent.systemFileOperator()
// println(opt)
// ```
func WithSystemFileOperator() ConfigOption {
	return func(config *Config) error {
		tools, err := fstools.CreateSystemFSTools()
		if err != nil {
			return utils.Errorf("create system fs tools: %v", err)
		}
		return WithTools(tools...)(config)
	}
}

// WithTools 为 AI 批量添加可用工具（导出名为 aiagent.tools）
// 参数:
//   - tool: 一个或多个 AI 工具对象
//
// 返回值:
//   - 配置选项
//
// Example:
// ```
// // tool 由 aitool 构造（示意性示例）
// opt = aiagent.tools(tool)
// println(opt)
// ```
func WithTools(tool ...*aitool.Tool) ConfigOption {
	return func(c *Config) error {
		return WithAiToolManagerOptions(buildinaitools.WithExtendTools(tool, true))(c)
	}
}

func WithMemoryTriage(mt MemoryTriage) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.MemoryTriage = mt
		c.m.Unlock()
		return nil
	}
}

func WithNoOpMemoryTriage() ConfigOption {
	return WithMemoryTriage(NewNoOpMemoryTriage())
}

// WithDisableMemoryTriage disables the built-in memory triage (intelligent memory
// processing). When enabled, a no-op MemoryTriage is installed instead of the
// default AIMemory instance, so no embedding/DB/AI calls are made for memory.
// This is useful for lightweight or stateless sessions where memory overhead
// is undesired.
func WithDisableMemoryTriage(disable bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.DisableMemoryTriage = disable
		c.m.Unlock()
		return nil
	}
}

func WithMemoryPoolSize(sz int64) ConfigOption {
	return func(c *Config) error {
		if sz < 0 {
			return utils.Error("memory pool size cannot be negative")
		}
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.MemoryPoolSize = sz
		c.m.Unlock()
		return nil
	}
}

func WithEnablePlanAndExec(enable bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.EnablePlanAndExec = enable
		c.m.Unlock()
		return nil
	}
}

func WithEnableDetachedPlan(enable bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.EnableDetachedPlan = enable
		c.m.Unlock()
		return nil
	}
}

// WithDisableToolCallerIntervalReview disables interval review during tool execution.
// By default, interval review is ENABLED for long-running tool calls.
// AI will periodically review tool execution progress and decide whether to continue.
// Use this option to disable this safety feature if needed.
func WithDisableToolCallerIntervalReview(disable bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.DisableIntervalReview = disable
		c.m.Unlock()
		return nil
	}
}

// WithToolCallerIntervalReviewDuration sets the duration between interval reviews during tool execution.
// Default is DefaultToolCallIntervalReviewDuration if not set.
func WithToolCallerIntervalReviewDuration(duration time.Duration) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		if duration <= 0 {
			duration = DefaultToolCallIntervalReviewDuration
		}
		c.m.Lock()
		c.IntervalReviewDuration = duration
		c.m.Unlock()
		return nil
	}
}

// WithToolCallIntervalReviewExtraPrompt injects extra instructions into the interval review prompt
// that runs while long-running tools are executing.
func WithToolCallIntervalReviewExtraPrompt(prompt string) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		prompt = strings.TrimSpace(prompt)
		c.m.Lock()
		c.ToolCallIntervalReviewExtraPrompt = prompt
		c.m.Unlock()
		c.SetConfig(ConfigKeyToolCallIntervalReviewExtraPrompt, prompt)
		return nil
	}
}

func WithToolComposeConcurrency(n int) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		if n <= 0 {
			n = 2
		}
		c.m.Lock()
		c.ToolComposeConcurrency = n
		c.m.Unlock()
		return nil
	}
}

func WithPlanExecTaskConcurrency(n int) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		if n <= 0 {
			n = 1
		}
		c.m.Lock()
		c.PlanExecTaskConcurrency = n
		c.m.Unlock()
		return nil
	}
}

func WithHijackPERequest(fn func(ctx context.Context, planPayload string) error) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.HijackPERequest = fn
		c.m.Unlock()
		return nil
	}
}

// Misc / meta
func WithMaxIterationCount(n int64) ConfigOption {
	return func(c *Config) error {
		if n < 0 {
			return utils.Error("max iteration count must be >= 0")
		}
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.MaxIterationCount = n
		c.m.Unlock()
		return nil
	}
}

var DisableIncreaseIteration string = "DisableIncreaseIteration"

func WithDisableIncreaseIteration(disable bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.DisableIncreaseIteration = disable
		c.m.Unlock()
		c.SetConfig(DisableIncreaseIteration, disable)
		return nil
	}
}

func WithEnableGoalMode(enable bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.EnableGoalMode = enable
		c.m.Unlock()
		return nil
	}
}

// WithGoalMinIterations sets the iteration gate; zero explicitly disables it.
// Config construction supplies the default when this option is not provided.
func WithGoalMinIterations(n int64) ConfigOption {
	return func(c *Config) error {
		if n < 0 {
			return utils.Error("goal min iterations must be >= 0")
		}
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.GoalMinIterations = n
		c.m.Unlock()
		return nil
	}
}

// WithGoalDurationSeconds sets the goal-mode time window in seconds.
// >0: start counting now; finish is rejected until the deadline passes.
// -1: finish is never auto-accepted (never-ending mode).
// 0: time window gate is disabled (default).
func WithGoalDurationSeconds(seconds int64) ConfigOption {
	return func(c *Config) error {
		if err := validateGoalDurationSeconds(seconds); err != nil {
			return err
		}
		c.setGoalDurationSeconds(seconds)
		return nil
	}
}

func validateGoalDurationSeconds(seconds int64) error {
	if seconds < -1 || seconds > int64((1<<63-1)/time.Second) {
		return utils.Error("goal duration must be -1, 0, or a representable positive duration")
	}
	return nil
}

// WithGoalAcceptanceCriteria sets the goal-mode acceptance criteria.
// When non-empty, a finish attempt after the time window (or when no
// time window is set) triggers an LLM review against this criteria.
func WithGoalAcceptanceCriteria(criteria string) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.GoalAcceptanceCriteria = strings.TrimSpace(criteria)
		c.m.Unlock()
		return nil
	}
}

func WithEnhanceKnowledgeManager(m *EnhanceKnowledgeManager) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.EnhanceKnowledgeManager = m
		c.m.Unlock()
		return nil
	}
}

// WithAICallback sets the AI callback for LLM interactions
func WithAIServiceName(name string) ConfigOption {
	return func(cfg *Config) error {
		if cfg.m == nil {
			cfg.m = &sync.Mutex{}
		}
		cfg.m.Lock()
		defer cfg.m.Unlock()
		cfg.AiServerName = name
		return nil
	}
}

func WithAIModelName(name string) ConfigOption {
	return func(cfg *Config) error {
		if cfg.m == nil {
			cfg.m = &sync.Mutex{}
		}
		cfg.m.Lock()
		defer cfg.m.Unlock()
		cfg.AiModelName = name
		return nil
	}
}

func WithAIChatInfo(serviceName string, modelName string) ConfigOption {
	return func(cfg *Config) error {
		if cfg.m == nil {
			cfg.m = &sync.Mutex{}
		}
		cfg.m.Lock()
		cfg.AiServerName = serviceName
		cfg.AiModelName = modelName
		cfg.m.Unlock()
		cfg.applyProviderFunctionCallDefault()
		return nil
	}
}

// Resolve the default before loops assemble their protocol-specific prompts.
// This also handles choosing a provider from the desktop model selector before
// a new task. Explicit protocol options and legacy callbacks keep their mode.
func (c *Config) applyProviderFunctionCallDefault() {
	c.m.Lock()
	defer c.m.Unlock()
	if c.functionCallModeExplicit || c.legacyAICallbackConfigured {
		return
	}
	provider := &ypb.ThirdPartyApplicationConfig{Type: c.AiServerName}
	// Resolving a protocol must not bootstrap global routing: that can replace
	// caller-supplied callbacks in subsequent configs or child agents.
	if model := aiconfig.FindModelConfig(consts.GetIntelligentAIConfigs(), c.AiServerName, c.AiModelName); model != nil {
		provider = model.GetProvider()
	}
	c.EnableFunctionCallMode = aispec.ProviderFunctionCallDefault(provider)
	c.SetConfig("EnableFunctionCallMode", c.EnableFunctionCallMode)
}

func WithDisableEnhanceDirectlyAnswer(disable bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.DisableEnhanceDirectlyAnswer = disable
		c.m.Unlock()
		return nil
	}
}

// WithAllowSyncInitContext opts into synchronous context enrichment before the
// default loop's first response. It defaults to false; planning, PE tasks and
// explicit capability discovery can still enrich context during execution.
// Memory loading remains asynchronous regardless of this option.
func WithAllowSyncInitContext(allow bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.AllowSyncInitContext = allow
		c.m.Unlock()
		c.SetConfig("AllowSyncInitContext", allow)
		return nil
	}
}

// WithDisableIntentRecognition disables intent recognition in loop_default's buildInitTask.
// This is primarily used in test environments where the mock AI callback cannot handle
// the intent recognition sub-loop (loop_intent), which would consume mock responses
// intended for the main test flow.
func WithDisableIntentRecognition(disable bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.DisableIntentRecognition = disable
		c.m.Unlock()
		// Also set in KV config so buildInitTask can check via GetConfigBool
		c.SetConfig("DisableIntentRecognition", disable)
		return nil
	}
}

// WithSyncPerceptionTrigger makes perception triggers run on the caller goroutine;
// when false (default), they spawn a goroutine.
func WithSyncPerceptionTrigger(enable bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.SyncPerceptionTrigger = enable
		c.m.Unlock()
		c.SetConfig("SyncPerceptionTrigger", enable)
		return nil
	}
}

// WithDisablePerception disables the perception layer in all loops created from this config.
// When disabled, no perception AI evaluations are triggered and the perception ContextProvider
// is not registered. This is primarily used in test environments where async perception calls
// would interfere with mocked AI callbacks.
func WithDisablePerception(disable bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.DisablePerception = disable
		c.m.Unlock()
		c.SetConfig("DisablePerception", disable)
		return nil
	}
}

// IsSingleAIModelMode returns whether single-model simple mode is enabled.
// In this mode, auxiliary AI tasks use the centralized Skip/Run policy.
func (c *Config) IsSingleAIModelMode() bool {
	if c == nil {
		return false
	}
	if c.singleAIModelModeResolved {
		return c.singleAIModelMode
	}
	return c.singleAIModelMode || consts.IsSingleAIModelMode()
}

// WithSingleAIModelMode enables or disables single-model simple mode.
// When enabled, auxiliary AI calls (title generation, intent recognition,
// knowledge compression, perception, etc.) use the centralized Skip/Run
// policy. It does not rewrite callbacks configured by other options.
func WithSingleAIModelMode(enable bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.singleAIModelMode = enable
		c.m.Unlock()
		return nil
	}
}

// WithEnableFunctionCallMode enables native functioncall (tool_calls) mode for
// ReAct loops created from this config, including nested focus modes and forks.
// Native mode exposes each available action as a provider function. Text mode
// uses the framework's @action JSON protocol without provider tool schemas.
func WithEnableFunctionCallMode(enable bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.EnableFunctionCallMode = enable
		c.functionCallModeExplicit = true
		c.m.Unlock()
		c.SetConfig("EnableFunctionCallMode", enable)
		return nil
	}
}

// WithDisableSessionTitleGeneration disables the automatic session title generation in ReAct
func WithDisableSessionTitleGeneration(disable bool) ConfigOption {
	return func(c *Config) error {
		c.SetConfig("disable_session_title_generation", disable)
		return nil
	}
}

func WithContextProvider(cpm *ContextProviderManager) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.ContextProviderManager = cpm
		c.m.Unlock()
		return nil
	}
}

func WithPerTaskUserInteractiveLimitedTimes(n int64) ConfigOption {
	return func(c *Config) error {
		if n < 0 {
			n = 3
		}
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.PerTaskUserInteractiveLimitedTimes = n
		c.userInteractLimitExplicit = n > 0
		c.m.Unlock()
		return nil
	}
}

func WithKeywords(keys ...string) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.Keywords = append([]string{}, keys...)
		c.m.Unlock()
		return nil
	}
}

func WithForgeName(name string) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.ForgeName = name
		c.m.Unlock()
		return nil
	}
}

func WithWorkdir(dir string) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.Workdir = dir
		c.m.Unlock()
		return nil
	}
}

func WithLanguage(lang string) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.Language = lang
		c.m.Unlock()
		return nil
	}
}

// WithDebugPrompt 开启 prompt 调试输出（导出名为 aiagent.debugPrompt）
// 参数:
//   - v: 可选，是否开启（默认 true）
//
// 返回值:
//   - 配置选项
//
// Example:
// ```
// opt = aiagent.debugPrompt(true)
// println(opt)
// ```
func WithDebugPrompt(v ...bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		if len(v) == 0 {
			v = []bool{true}
		}
		b := v[0]
		c.m.Lock()
		c.DebugPrompt = b
		c.m.Unlock()
		return nil
	}
}

func WithDebugEvent(v bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.DebugEvent = v
		c.m.Unlock()
		return nil
	}
}

// WithAgreeYOLO 设置 YOLO 模式，自动通过所有审批（导出名为 aiagent.agreeYOLO）
// 参数:
//   - b: 可选，是否开启 YOLO（默认 true）
//
// 返回值:
//   - 配置选项
//
// Example:
// ```
// opt = aiagent.agreeYOLO()
// println(opt)
// ```
func WithAgreeYOLO(b ...bool) ConfigOption {
	if len(b) > 0 && !b[0] {
		return func(c *Config) error {
			return nil
		}
	}
	return WithAgreePolicy(AgreePolicyYOLO)
}

// Add new config option helpers to match aid options used elsewhere.

// WithSequence 设置起始序列号并安装自增 id 生成器（导出名为 aiagent.offsetSeq）
// WithSequence sets the starting sequence/id and installs a simple id generator that increments it.
// 参数:
//   - seq: 起始序列号
//
// 返回值:
//   - 配置选项
//
// Example:
// ```
// opt = aiagent.offsetSeq(1000)
// println(opt)
// ```
func WithSequence(seq int64) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		defer c.m.Unlock()
		c.Seq = seq
		c.SeqIdProvider = utils.NewAtomicInt64IDProvider(seq)
		return nil
	}
}

func WithSeqIdProvider(provider *utils.AtomicInt64IDProvider) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		defer c.m.Unlock()
		c.SeqIdProvider = provider
		return nil
	}
}

func WithInitConfigStatus(status *ConfigInitStatus) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		if status == nil {
			status = NewConfigInitStatus()
		}
		c.m.Lock()
		c.InitStatus = status
		c.m.Unlock()
		return nil
	}
}

func WithAIKBPath(path string) ConfigOption {
	return func(c *Config) error {
		c.SetConfig("aikb_path", path)
		return nil
	}
}

func WithAIKBRagPath(path string) ConfigOption {
	return func(c *Config) error {
		c.SetConfig("aikb_rag_path", path)
		return nil
	}
}

func WithAIKBResultMaxSize(maxSize int64) ConfigOption {
	return func(opt *Config) error {
		if maxSize <= 0 {
			maxSize = 20 * 1024 // Default 20KB
		}
		// Hard limit: cannot exceed 20KB
		if maxSize > 20*1024 {
			log.Warnf("aikb result max size %d exceeds hard limit 20KB, setting to 20KB", maxSize)
			maxSize = 20 * 1024
		}
		opt.SetConfig("aikb_result_max_size", int64(maxSize))
		return nil
	}
}

// WithTool 添加单个 AI 工具（导出名为 aiagent.tool）
// WithTool is a convenience wrapper to add a single tool (delegates to WithTools).
// 参数:
//   - tool: AI 工具对象
//
// 返回值:
//   - 配置选项
//
// Example:
// ```
// // tool 由 aitool 构造（示意性示例）
// opt = aiagent.tool(tool)
// println(opt)
// ```
func WithTool(tool *aitool.Tool) ConfigOption {
	return func(c *Config) error {
		return WithTools(tool)(c)
	}
}

func WithConsumption(input, output *int64, logUUID string, tierStats ...*omap.OrderedMap[consts.ModelTier, *ConsumptionStats]) ConfigOption {
	return func(c *Config) error {
		state := c.ensureConsumptionState()
		if state == nil {
			return nil
		}
		state.SetConsumptionPointers(input, output)
		if logUUID != "" {
			state.SetConsumptionUUID(logUUID)
		}
		if len(tierStats) > 0 && tierStats[0] != nil {
			state.SetTierConsumptionStats(tierStats[0])
		}
		return nil
	}
}

// WithExtendedActionCallback 注册扩展 action 回调（导出名为 aiagent.extendedActionCallback）
// WithExtendedActionCallback sets the ExtendedActionCallback map.
// 参数:
//   - name: action 名称
//   - callback: 回调函数，参数为 (config, action)
//
// 返回值:
//   - 配置选项
//
// Example:
// ```
// opt = aiagent.extendedActionCallback("custom", func(config, action) { dump(action) })
// println(opt)
// ```
func WithExtendedActionCallback(name string, callback func(config *Config, action *Action)) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		if c.ExtendedActionCallback == nil {
			c.ExtendedActionCallback = make(map[string]func(config *Config, action *Action))
		}
		c.ExtendedActionCallback[name] = callback
		c.m.Unlock()
		return nil
	}
}

// WithDisallowRequireForUserPrompt 禁止向用户发起交互请求（导出名为 aiagent.disallowRequireForUserPrompt）
// WithDisallowRequireForUserPrompt disables require-for-user-interact.
// 参数:
//   - 无
//
// 返回值:
//   - 配置选项
//
// Example:
// ```
// opt = aiagent.disallowRequireForUserPrompt()
// println(opt)
// ```
func WithDisallowRequireForUserPrompt() ConfigOption {
	return WithAllowRequireForUserInteract(false)
}

// WithManualAssistantCallback 设置人工审批回调（导出名为 aiagent.manualAssistantCallback）
// WithManualAssistantCallback is an alias to the agree/manual callback setter.
// 参数:
//   - cb: 回调函数，参数为 (ctx, config)，返回审批参数与错误
//
// 返回值:
//   - 配置选项
//
// Example:
// ```
// opt = aiagent.manualAssistantCallback(func(ctx, config) { return {"suggestion": "continue"}, nil })
// println(opt)
// ```
func WithManualAssistantCallback(cb func(context.Context, *Config) (aitool.InvokeParams, error)) ConfigOption {
	return WithAgreeManualCallback(cb)
}

// WithEventInputChan sets a custom event input channel.
func WithEventInputChanx(ch *chanx.UnlimitedChan[*ypb.AIInputEvent]) ConfigOption {
	return func(c *Config) error {
		if ch == nil {
			return utils.Error("event input chan cannot be nil")
		}
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.EventInputChan = ch
		c.m.Unlock()
		return nil
	}
}

// WithDebug 同时开启 prompt 与 event 调试输出（导出名为 aiagent.debug）
// WithDebug toggles both prompt and event debug flags.
// 参数:
//   - v: 是否开启调试
//
// 返回值:
//   - 配置选项
//
// Example:
// ```
// opt = aiagent.debug(true)
// println(opt)
// ```
func WithDebug(v bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.DebugPrompt = v
		c.DebugEvent = v
		c.m.Unlock()
		return nil
	}
}

// WithGenerateReport toggles GenerateReport.
func WithGenerateReport(v bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.GenerateReport = v
		c.m.Unlock()
		return nil
	}
}

func WithEnablePETaskAnalyze(v bool) ConfigOption {
	return func(c *Config) error {
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.EnableTaskAnalyze = v
		c.m.Unlock()
		return nil
	}
}

func WithMaxTaskContinue(n int64) ConfigOption {
	return func(c *Config) error {
		if n < 0 {
			return nil
		}
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.MaxTaskContinue = n
		c.m.Unlock()
		return nil
	}
}

func WithPeriodicVerificationInterval(n int64) ConfigOption {
	return func(c *Config) error {
		if n < 0 {
			return nil
		}
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.PeriodicVerificationInterval = n
		c.m.Unlock()
		return nil
	}
}

func WithAppendOtherOption(opts any) ConfigOption {
	return func(c *Config) error {
		if opts == nil {
			return nil
		}
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.OtherOption = append(c.OtherOption, opts)
		c.m.Unlock()
		return nil
	}
}

// WithAppendPersistentContext 追加持久化记忆的键（导出名为 aiagent.appendPersistentMemory）
// WithAppendPersistentContext appends keys to PersistentMemory.
// 参数:
//   - keys: 一个或多个记忆键
//
// 返回值:
//   - 配置选项
//
// Example:
// ```
// opt = aiagent.appendPersistentMemory("target", "scope")
// println(opt)
// ```
func WithAppendPersistentContext(keys ...string) ConfigOption {
	return func(c *Config) error {
		if len(keys) == 0 {
			return nil
		}
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.PersistentMemory = append(c.PersistentMemory, keys...)
		c.m.Unlock()
		return nil
	}
}

// WithAIAutoRetry 设置 AI 调用失败时的自动重试次数（导出名为 aiagent.aiAutoRetry）
// WithAIAutoRetry sets AiAutoRetry count.
// 参数:
//   - n: 重试次数（>= 0）
//
// 返回值:
//   - 配置选项
//
// Example:
// ```
// opt = aiagent.aiAutoRetry(3)
// println(opt)
// ```
func WithAIAutoRetry(n int64) ConfigOption {
	return func(c *Config) error {
		if n < 0 {
			return utils.Error("ai auto retry must be >= 0")
		}
		if c.m == nil {
			c.m = &sync.Mutex{}
		}
		c.m.Lock()
		c.AiAutoRetry = n
		c.m.Unlock()
		return nil
	}
}

// WithAITransactionRetry 设置 AI 事务（单次交互）的自动重试次数（导出名为 aiagent.aiTransactionRetry）
// WithAITransactionRetry alias to existing WithAITransactionAutoRetry for naming compatibility.
// 参数:
//   - n: 重试次数
//
// 返回值:
//   - 配置选项
//
// Example:
// ```
// opt = aiagent.aiTransactionRetry(3)
// println(opt)
// ```
func WithAITransactionRetry(n int64) ConfigOption {
	return WithAITransactionAutoRetry(n)
}

// WithDisableOutputEvent 禁用指定类型的输出事件（导出名为 aiagent.disableOutputType）
// WithDisableOutputEvent is a name-compatible wrapper for disabling output event types.
// 参数:
//   - types: 一个或多个事件类型
//
// 返回值:
//   - 配置选项
//
// Example:
// ```
// opt = aiagent.disableOutputType("stream")
// println(opt)
// ```
func WithDisableOutputEvent(types ...string) ConfigOption {
	return WithDisableOutputEventType(types...)
}

// WithTimelineLimit sets the timeline content size limit (deprecated name, kept for compatibility).
// The value is applied to the bound Timeline as well. Writing only the config field leaves
// compression on the previous threshold, so the new setting looks successful but does not take effect.
func WithTimelineLimit(limit int) ConfigOption {
	return func(c *Config) error {
		if limit < 0 {
			return utils.Error("timeline limit cannot be negative")
		}
		if c == nil {
			return nil
		}
		c.applyTimelineContentSizeLimit(limit)
		return nil
	}
}

// applyTimelineContentSizeLimit stores the base threshold and pushes it onto the live timeline.
// The main-loop compressor also reads the config field, so both views must move together.
func (c *Config) applyTimelineContentSizeLimit(limit int) {
	if c == nil {
		return
	}
	if c.m == nil {
		c.m = &sync.Mutex{}
	}
	c.m.Lock()
	c.TimelineContentSizeLimit = limit
	timeline := c.Timeline
	c.m.Unlock()
	if timeline == nil {
		return
	}
	timeline.SetTimelineContentLimit(int64(limit))
}

func WithTimeline(t *Timeline) ConfigOption {
	return func(c *Config) error {
		c.m.Lock()
		defer c.m.Unlock()
		c.Timeline = t
		return nil
	}
}

// WithTimelineContentLimit 设置 timeline 内容大小上限（导出名为 aiagent.timelineContentLimit）
// WithTimelineContentLimit sets timeline content size limit (keeps naming parity).
// 参数:
//   - limit: 内容大小上限
//
// 返回值:
//   - 配置选项
//
// Example:
// ```
// opt = aiagent.timelineContentLimit(4096)
// println(opt)
// ```
func WithTimelineContentLimit(limit int) ConfigOption {
	return WithTimelineLimit(limit)
}

func WithEventInputChan(ch chan *ypb.AIInputEvent) ConfigOption {
	return func(c *Config) error {
		if ch != nil {
			go func() {
				for event := range ch {
					if c.DebugEvent {
						log.Debugf("Received event: %s", event)
					}
					c.EventInputChan.SafeFeed(event)
				}
			}()
		}
		return nil
	}
}

func WithFocus(focus string) ConfigOption {
	return func(c *Config) error {
		c.m.Lock()
		c.Focus = focus
		c.m.Unlock()
		return nil
	}
}

func WithLiteForgeOutputSchema(i string) ConfigOption {
	return func(c *Config) error {
		c.m.Lock()
		c.LiteForgeOutputSchema = i
		c.m.Unlock()
		return nil
	}
}

func WithLiteForgeOutputSchemaFromAIToolOptions(params ...aitool.ToolOption) ConfigOption {
	return func(c *Config) error {
		c.m.Lock()
		defer c.m.Unlock()

		t := aitool.NewWithoutCallback("output", params...)
		c.LiteForgeOutputSchema = t.ToJSONSchemaString()
		c.LiteForgeActionName = "call-tool"
		return nil
	}
}

func WithLiteForgeActionName(i string) ConfigOption {
	return func(c *Config) error {
		c.m.Lock()
		c.LiteForgeActionName = i
		c.m.Unlock()
		return nil
	}
}

func WithMemoryTriageId(id string) ConfigOption {
	return func(c *Config) error {
		c.m.Lock()
		c.MemoryTriageId = id
		c.m.Unlock()
		return nil
	}
}

func (c *Config) GetPersistentSessionID() string {
	if c == nil {
		return ""
	}
	return c.PersistentSessionId
}

func WithForges(forge ...*schema.AIForge) ConfigOption {
	return func(c *Config) error {
		c.m.Lock()
		c.ExtendedForge = append(c.ExtendedForge, forge...)
		c.m.Unlock()
		return nil
	}
}

/*
	implement methods
*/

func (c *Config) CallAI(request *AIRequest) (*AIResponse, error) {
	for _, cb := range []AICallbackType{
		c.GetQualityPriorityAICallback(),
		c.GetSpeedPriorityAICallback(),
		c.GetOriginalAICallback(),
	} {
		if cb == nil {
			continue
		}
		return cb(c, request)
	}
	return nil, utils.Error("no any ai callback is set, cannot found ai config")
}

// PrimaryAICallbackBinding is the main-model routing of one ReAct round.
//
// The loop generates it once from the same model snapshot that sized the
// prompt, holds it, and uses it for every request of the round (including
// retries and context compression). Quality routing and prompt budget therefore
// always describe the same model, even if a hot-patch swaps the global tier
// between prompt assembly and the request.
type PrimaryAICallbackBinding struct {
	// ModelConfig is the cloned snapshot the callbacks were generated from.
	ModelConfig *ypb.AIModelConfig
	// Quality is the generated quality-tier callback, or nil when the config
	// has no quality factory. Compression uses it so the recovery request stays
	// on the model whose token budget produced the prompt.
	Quality AICallbackType
	// Callback is the normal main call target: quality, then speed, then
	// original, mirroring Config.CallAI.
	Callback AICallbackType
}

// GeneratePrimaryAICallback materializes the main-model callback for one round.
// A non-nil model pins quality routing to that snapshot; nil keeps dynamic tier
// selection for consumers that do not size prompts (for example LiteForge).
func (c *Config) GeneratePrimaryAICallback(model *ypb.AIModelConfig) (*PrimaryAICallbackBinding, error) {
	callbacks := c.snapshotAICallbacks()
	binding := &PrimaryAICallbackBinding{}
	if model != nil {
		binding.ModelConfig = proto.Clone(model).(*ypb.AIModelConfig)
	}

	if cb, err := generateAICallback(callbacks.QualityPriorityRaw, binding.ModelConfig); err != nil {
		return nil, err
	} else if cb != nil {
		binding.Quality = c.wrapper(cb, consts.TierIntelligent)
		binding.Callback = binding.Quality
		return binding, nil
	}

	if cb, err := generateAICallback(callbacks.SpeedPriorityRaw, nil); err != nil {
		return nil, err
	} else if cb != nil {
		binding.Callback = c.wrapper(cb, consts.TierLightweight)
		return binding, nil
	}

	cb, err := generateAICallback(callbacks.Original, nil)
	if err != nil {
		return nil, err
	}
	if cb == nil {
		return nil, utils.Error("no any ai callback is set, cannot found ai config")
	}
	binding.Callback = cb
	return binding, nil
}

func (c *Config) CallOriginalAI(request *AIRequest) (*AIResponse, error) {
	for _, cb := range []AICallbackType{
		c.GetOriginalAICallback(),
	} {
		if cb == nil {
			continue
		}
		return cb(c, request)
	}
	return nil, utils.Error("no any ai callback is set, cannot found ai config")
}

func (c *Config) CallQualityPriorityAI(request *AIRequest) (*AIResponse, error) {
	for _, cb := range []AICallbackType{
		c.GetQualityPriorityAICallback(),
		c.GetOriginalAICallback(),
	} {
		if cb == nil {
			continue
		}
		return cb(c, request)
	}
	return nil, utils.Error("no quality priority ai callback is set")
}

func (c *Config) CallSpeedPriorityAI(request *AIRequest) (*AIResponse, error) {
	for _, cb := range []AICallbackType{
		c.GetSpeedPriorityAICallback(),
		c.GetOriginalAICallback(),
	} {
		if cb == nil {
			continue
		}
		return cb(c, request)
	}
	return nil, utils.Error("no speed priority ai callback is set")
}

func (c *Config) Feed(endpointId string, params aitool.InvokeParams) {
	if c.Epm != nil {
		c.Epm.Feed(endpointId, params)
	}
}

func (c *Config) GetEndpointManager() *EndpointManager {
	if c.Epm == nil {
		// lazily create endpoint manager and bind to this config
		c.Epm = NewEndpointManagerContext(c.Ctx)
		c.Epm.SetConfig(c)
	}
	return c.Epm
}

func (c *Config) CallAfterInteractiveEventReleased(eventID string, params aitool.InvokeParams) {
	if c.Timeline == nil || c.Epm == nil || len(params) == 0 {
		return
	}
	ep, found := c.Epm.LoadEndpoint(eventID)
	if !found || ep.GetReviewType() != schema.EVENT_TYPE_REQUIRE_USER_INTERACTIVE {
		return // Tool/plan reviews are already recorded by CallAfterReview.
	}
	select {
	case <-ep.sig.Done():
	default:
		return // A cancelled wait without an answer must not record a default choice.
	}
	// Preserve the question, option meanings and complete response, including
	// selected values and extra_info, in the exact user-input Timeline journal.
	c.Timeline.PushUserInteraction(UserInteractionStage_Review, c.AcquireId(),
		string(utils.Jsonify(ep.GetReviewMaterials())), string(utils.Jsonify(params)))
}

func (c *Config) CallAfterReview(seq int64, reviewQuestion string, userInput aitool.InvokeParams) {
	if c.Timeline != nil {
		c.Timeline.PushUserInteraction(UserInteractionStage_Review, seq, reviewQuestion, string(utils.Jsonify(userInput)))
	}
}

func (c *Config) AcquireId() int64 {
	if c.SeqIdProvider == nil {
		// fallback: create a simple generator if missing
		var gen = rand.Int64N(300) + 200
		c.Seq = gen
		c.SeqIdProvider = utils.NewAtomicInt64IDProvider(gen)
	}
	return c.SeqIdProvider.NewID()
}

func (c *Config) GetSessionPromptState() *SessionPromptState {
	if c == nil {
		return nil
	}
	if c.SessionPromptState == nil {
		c.SessionPromptState = NewSessionPromptState()
	}
	return c.SessionPromptState
}

func (c *Config) GetSessionTitle() string {
	if c == nil {
		return ""
	}
	return c.SessionTitle
}

func (c *Config) SetSessionTitle(title string) {
	if c == nil {
		return
	}
	if c.m == nil {
		c.m = &sync.Mutex{}
	}
	c.m.Lock()
	c.SessionTitle = title
	c.m.Unlock()
}

func (c *Config) GetPrevSessionUserInput() string {
	return c.GetSessionPromptState().GetPrevSessionUserInput()
}

func (c *Config) GetUserInputHistory() []schema.AIAgentUserInputRecord {
	return c.GetSessionPromptState().GetUserInputHistory()
}

func (c *Config) SetUserInputHistory(history []schema.AIAgentUserInputRecord) {
	state := c.GetSessionPromptState()
	state.m.Lock()
	defer state.m.Unlock()
	state.UserInputHistory = append([]schema.AIAgentUserInputRecord(nil), history...)
	c.GetTimeline().importUserInputHistory(history, c.AcquireId)
}

func (c *Config) AppendUserInputHistory(userInput string, timestamp time.Time) (string, error) {
	state := c.GetSessionPromptState()
	state.m.Lock()
	defer state.m.Unlock()
	record := schema.AIAgentUserInputRecord{Round: len(state.UserInputHistory) + 1, Timestamp: timestamp, UserInput: userInput}
	if timeline := c.GetTimeline(); timeline != nil {
		timeline.pushUserInputRecord(record, c.AcquireId())
	}
	state.UserInputHistory = append(state.UserInputHistory, record)
	return schema.QuoteUserInputHistory(state.UserInputHistory)
}

func (c *Config) GetSessionEvidenceRendered() string {
	if c != nil {
		if timeline := c.GetTimeline(); timeline != nil {
			if store, found := timeline.evidenceStore(); found {
				return store.Render()
			}
		}
	}
	return c.GetSessionPromptState().GetSessionEvidenceRendered()
}

func (c *Config) ApplySessionEvidenceOps(ops []EvidenceOperation) {
	c.ApplySessionEvidenceOpsWithChange(ops)
}

// ApplySessionEvidenceOpsWithChange reports an atomic business-content change;
// timestamp-only retries do not notify consumers or grow the evidence journal.
// The existing AICallerConfigIf write API remains unchanged.
func (c *Config) ApplySessionEvidenceOpsWithChange(ops []EvidenceOperation) bool {
	if c == nil || len(ops) == 0 {
		return false
	}
	if c.GetTimeline() == nil {
		state := c.GetSessionPromptState()
		state.m.Lock()
		defer state.m.Unlock()
		store := UnmarshalEvidenceStore(state.evidenceJSON)
		before := store.Render()
		store.ApplyOperations(ops)
		store.ShrinkToTokenBudget(sessionEvidenceTokenBudget)
		state.evidenceJSON = store.Marshal()
		return store.Render() != before
	}
	return c.applyEvidenceToTimeline(ops)
}

// GetVerificationTodoRendered returns the rendered TODO snapshot for the
// current session, suitable for prompt injection (loop prompt timeline-open
// section). An empty work set renders an explicit empty-list marker.
//
// 关键词: GetVerificationTodoRendered, prompt 注入, 全局 TODO
func (c *Config) GetVerificationTodoRendered(currentScope VerificationTodoScope) string {
	return c.GetSessionPromptState().GetVerificationTodoRendered(currentScope)
}

// ApplyTodoDelta applies one normal ReAct action's optional todo_delta to the
// in-memory TODO store in the shared SessionPromptState.
//
// 关键词: ApplyTodoDelta, ReAct 增量写入, SessionPromptState 同步
func (c *Config) ApplyTodoDelta(scope VerificationTodoScope, delta *TodoDelta) []VerificationTodoApplyResult {
	if c == nil {
		return nil
	}
	return c.GetSessionPromptState().ApplyTodoDelta(scope, delta)
}

func (c *Config) ValidateTodoDelta(scope VerificationTodoScope, delta *TodoDelta) error {
	return c.GetSessionPromptState().ValidateTodoDelta(scope, delta)
}

// GetVerificationTodoMarkdownDelta returns the markdown snapshot computed
// against the current state without mutating it. Use this when you need the
// projected snapshot before committing the delta via ApplyTodoDelta.
func (c *Config) GetVerificationTodoMarkdownDelta(scope VerificationTodoScope, delta *TodoDelta) string {
	return c.GetSessionPromptState().GetVerificationTodoMarkdownDelta(scope, delta)
}

func (c *Config) SnapshotCanonicalTodos(scope VerificationTodoScope) ([]TodoOpenItem, string, []TodoClosedItem) {
	return c.GetSessionPromptState().SnapshotCanonicalTodos(scope)
}

// SnapshotVerificationTodoItems returns a deep-copied slice of the current
// TODO items, intended for structured event payloads.
func (c *Config) SnapshotVerificationTodoItems() []VerificationTodoItem {
	return c.GetSessionPromptState().SnapshotVerificationTodoItems()
}

func (c *Config) SnapshotVerificationTodoItemsByScope(scope VerificationTodoScope) []VerificationTodoItem {
	return c.GetSessionPromptState().SnapshotVerificationTodoItemsByScope(scope)
}

// GetVerificationTodoStats returns aggregated TODO stats.
func (c *Config) GetVerificationTodoStats() VerificationTodoStats {
	return c.GetSessionPromptState().GetVerificationTodoStats()
}

func (c *Config) GetVerificationTodoStatsByScope(scope VerificationTodoScope) VerificationTodoStats {
	return c.GetSessionPromptState().GetVerificationTodoStatsByScope(scope)
}

func (c *Config) HasActiveVerificationTodosByScope(scope VerificationTodoScope) bool {
	return c.GetSessionPromptState().HasActiveVerificationTodosByScope(scope)
}

func (c *Config) ActiveVerificationTodoItemsByScope(scope VerificationTodoScope) []VerificationTodoItem {
	return c.GetSessionPromptState().ActiveVerificationTodoItemsByScope(scope)
}

func (c *Config) FormatUserInputHistory() string {
	history := c.GetUserInputHistory()
	if len(history) == 0 {
		return ""
	}
	entries := c.formatUserInputHistoryEntries()
	var builder strings.Builder
	builder.WriteString("# Session User Input History\n")
	for _, entry := range entries {
		builder.WriteString(entry)
	}
	return builder.String()
}

func (c *Config) FormatUserInputHistoryAITag(nonce string, maxTokens int) string {
	body := c.formatUserInputHistoryForPrompt(maxTokens)
	if body == "" || strings.TrimSpace(nonce) == "" {
		return body
	}
	return fmt.Sprintf("<|PREV_USER_INPUT_%s|>\n%s\n<|PREV_USER_INPUT_END_%s|>", nonce, body, nonce)
}

func (c *Config) formatUserInputHistoryEntries() []string {
	history := c.GetUserInputHistory()
	if len(history) == 0 {
		return nil
	}
	entries := make([]string, 0, len(history))
	for _, item := range history {
		timestamp := "unknown"
		if !item.Timestamp.IsZero() {
			timestamp = item.Timestamp.Format("2006-01-02 15:04:05")
		}
		entries = append(entries, fmt.Sprintf("- Round %d | Time: %s | User Input: %s\n", item.Round, timestamp, item.UserInput))
	}
	return entries
}

func (c *Config) formatUserInputHistoryForPrompt(maxTokens int) string {
	entries := c.formatUserInputHistoryEntries()
	if len(entries) == 0 {
		return ""
	}
	header := "# Session User Input History\n"
	if maxTokens <= 0 {
		return header + strings.Join(entries, "")
	}

	marker := "[TRUNCATED_HEAD]\n"
	remaining := maxTokens - MeasureTokens(header)
	if remaining <= 0 {
		return header
	}

	markerTokens := MeasureTokens(marker)
	selected := make([]string, 0, len(entries))
	truncated := false
	for i := len(entries) - 1; i >= 0; i-- {
		entry := entries[i]
		needed := MeasureTokens(entry)
		if truncated {
			needed += markerTokens
		}
		if needed <= remaining {
			selected = append([]string{entry}, selected...)
			remaining -= MeasureTokens(entry)
			continue
		}

		keep := remaining
		if !truncated {
			keep -= markerTokens
		}
		if keep > 0 {
			// Keep the tail of the entry (most recent content is more relevant)
			tokens := ytoken.Encode(entry)
			if len(tokens) > keep {
				tokens = tokens[len(tokens)-keep:]
			}
			entry = marker + ytoken.Decode(tokens)
			selected = append([]string{entry}, selected...)
		}
		truncated = true
		break
	}

	return header + strings.Join(selected, "")
}

func (c *Config) GetRuntimeId() string {
	return c.Id
}

// CreateOrUpdateRuntimeRecord persists a runtime record unless DB runtime creation is disabled.
func (c *Config) CreateOrUpdateRuntimeRecord(runtime *schema.AIAgentRuntime) error {
	if c == nil || runtime == nil {
		return nil
	}
	if c.DisableCreateDBRuntime || c.GetDB() == nil {
		return nil
	}
	c.AppendRelatedRuntimeID(c.GetRuntimeId()) // just append self ID to related runtimes for long chain runtime

	dbID, err := yakit.CreateOrUpdateAIAgentRuntime(c.GetDB(), runtime)
	if err != nil {
		return err
	}
	c.DatabaseRecordID = dbID
	runtime.ID = dbID
	return nil
}

// GetConfiguredWorkDir returns the configured artifacts path without creating it.
func (c *Config) GetConfiguredWorkDir() string {
	c.workDirMu.RLock()
	defer c.workDirMu.RUnlock()
	if c.workDir != "" {
		return c.workDir
	}
	return c.Workdir
}

// IsWorkDirReady checks if the working directory has been created
func (c *Config) IsWorkDirReady() bool {
	c.workDirMu.RLock()
	defer c.workDirMu.RUnlock()
	return c.workDir != ""
}

// SetWorkDir sets the working directory path (called by ensureWorkDirectory, only sets once)
func (c *Config) SetWorkDir(path string) {
	c.workDirMu.Lock()
	defer c.workDirMu.Unlock()
	if c.workDir == "" {
		c.workDir = path
	}
}

// GetOrCreateWorkDir lazily creates and returns the working directory.
// Resolution order:
//  1. workDir (lowercase, set by ensureWorkDirectory via SetWorkDir)
//  2. Workdir (capital W, propagated from parent via ConvertConfigToOptions/WithWorkdir)
//  3. Fallback: create aispace/YYYY-MM-DD/{DatabaseRecordID}_session_{uuid}
//
// Normal flow: ensureWorkDirectory(userInput) will preemptively set both workDir and Workdir.
// In P&E mode, child configs receive Workdir from parent via ConvertConfigToOptions.
func (c *Config) GetOrCreateWorkDir() string {
	c.workDirMu.RLock()
	if c.workDir != "" {
		dir := c.workDir
		c.workDirMu.RUnlock()
		return dir
	}
	c.workDirMu.RUnlock()

	// Check if Workdir (capital W) was set by parent config via ConvertConfigToOptions.
	// This ensures P&E sub-invokers and forge executions reuse the parent's work directory
	// instead of creating their own fallback directories.
	if c.Workdir != "" {
		c.SetWorkDir(c.Workdir)
		return c.Workdir
	}

	c.workDirOnce.Do(func() {
		folderName := fmt.Sprintf("%d_session_%s",
			c.DatabaseRecordID,
			uuid.NewString(),
		)
		dirPath := consts.TempAIDir(time.Now().Format("2006-01-02"), folderName)
		c.workDirMu.Lock()
		if c.workDir == "" {
			c.workDir = dirPath
		}
		c.workDirMu.Unlock()
		log.Infof("created fallback work directory: %s", dirPath)
	})

	c.workDirMu.RLock()
	defer c.workDirMu.RUnlock()
	return c.workDir
}

func (c *Config) GetContextProviderManager() *ContextProviderManager {
	return c.ContextProviderManager
}

// IsArtifactsPinned checks if EmitPinDirectory has been called
func (c *Config) IsArtifactsPinned() bool {
	c.workDirMu.RLock()
	defer c.workDirMu.RUnlock()
	return c.artifactsPinned
}

// SetArtifactsPinned marks that EmitPinDirectory has been called
func (c *Config) SetArtifactsPinned() {
	c.workDirMu.Lock()
	defer c.workDirMu.Unlock()
	c.artifactsPinned = true
}

func (c *Config) IsCtxDone() bool {
	select {
	case <-c.Ctx.Done():
		return true
	default:
		return false
	}
}

func (c *Config) GetContext() context.Context {
	if c == nil {
		return context.Background()
	}
	ctx := c.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	// 把 c.userUsageCallback 注入 ctx, 让子调用 (aicommon.InvokeLiteForge / enhancesearch
	// HyDE 等走 MustGetSpeedPriorityAIModelCallback 路径的链路) 能从 ctx 拿到
	// user 端 ai.usageCallback, 修复 LLM 末帧 token usage 在子 LiteForge 调用上漏接的 BUG.
	// 关键词: GetContext, ctx 透传 user usage callback, P3-T5
	if cb := c.GetUserUsageCallback(); cb != nil {
		ctx = WithUserUsageCallbackContext(ctx, cb)
	}
	return ctx
}

func (c *Config) GetBrowserSessionTracker() BrowserSessionTracker {
	if c == nil {
		return nil
	}
	return c.browserSessionTracker
}

func (c *Config) SetBrowserSessionTracker(tracker BrowserSessionTracker) {
	if c == nil {
		return
	}
	c.browserSessionTracker = tracker
}

// AppendReportedRisk adds a compact summary of the given risk to the
// session-level ledger and broadcasts an immutable Timeline entry, deduplicating
// by target + type + parameter. Called from toolcall_invoke.go FeedBacker.
func (c *Config) AppendReportedRisk(risk *schema.Risk) bool {
	return c.appendReportedRiskToTimeline(risk)
}

// GetReportedRisks returns the raw JSON for DB persistence.
func (c *Config) GetReportedRisks() string {
	if c == nil {
		return ""
	}
	return c.GetSessionPromptState().GetReportedRisks()
}

// SetReportedRisks explicitly imports legacy runtime ledger JSON without
// changing Timeline history. It is not used by session restore.
func (c *Config) SetReportedRisks(json string) {
	if c == nil {
		return
	}
	c.GetSessionPromptState().SetReportedRisks(json)
}

func (c *Config) CallAIResponseConsumptionCallback(i int) {
	state := c.ensureConsumptionState()
	if state == nil {
		return
	}
	_, output := state.GetConsumptionPointers()
	if output == nil {
		return
	}
	atomic.AddInt64(output, int64(i))
}

func (c *Config) GetAITransactionAutoRetryCount() int64 {
	return c.AiTransactionAutoRetry
}

func (c *Config) GetToolComposeConcurrency() int {
	if c.ToolComposeConcurrency <= 0 {
		return 2
	}
	return c.ToolComposeConcurrency
}

func (c *Config) GetPlanExecTaskConcurrency() int {
	if c.PlanExecTaskConcurrency <= 0 {
		return 1
	}
	return c.PlanExecTaskConcurrency
}

func (c *Config) GetTimelineContentSizeLimit() int64 {
	return int64(c.TimelineContentSizeLimit)
}

func (c *Config) GetUserInteractiveLimitedTimes() int64 {
	if c.PerTaskUserInteractiveLimitedTimes <= 0 {
		return 3
	}
	return c.PerTaskUserInteractiveLimitedTimes
}

func (c *Config) GetMaxIterationCount() int64 {
	return c.MaxIterationCount
}

func (c *Config) GetAllowUserInteraction() bool {
	if c.m != nil {
		c.m.Lock()
		defer c.m.Unlock()
	}
	return c.AllowRequireForUserInteract
}

func (c *Config) RetryPromptBuilder(s string, err error) string {
	return buildRetryPrompt(s, err)
}

func (c *Config) GetEmitter() *Emitter {
	return c.Emitter
}

func (c *Config) NewAIResponse() *AIResponse {
	return NewAIResponse(c)
}

func (c *Config) CallAIResponseOutputFinishedCallback(s string) {
	// Minimal hook: no-op. Implementers can override by setting callbacks or using emitter.
	_ = s
}

func (c *Config) UpdateAIModelInfo(provider, model string) {
	c.m.Lock()
	defer c.m.Unlock()
	c.AiServerName = provider
	c.AiModelName = model
}

// EventFormat fills in common fields for AI output events
func (c *Config) EventFormat(e *schema.AiOutputEvent) *schema.AiOutputEvent {
	if c.PersistentSessionId != "" {
		e.SessionId = c.PersistentSessionId
	}
	// Fill TaskId from the current-task resolver when not explicitly set.
	// This is critical for plan-tree events (Type=plan, NodeId=system) that are
	// emitted from config/coordinator-level code paths.
	if strings.TrimSpace(e.TaskId) == "" {
		if taskId := c.resolveHotpatchCurrentTaskId(); taskId != "" {
			e.TaskId = taskId
		}
	}
	return e
}

func (c *Config) emitBaseHandler(e *schema.AiOutputEvent) error {
	question := e.Type == "ui_question"
	handoff := e.Type == schema.EVENT_TYPE_BROWSER_HANDOFF
	cancelled := c.Ctx.Err() != nil
	if cancelled && e.Type != schema.EVENT_TYPE_SUB_FORGE_TASK_TREE {
		if !question && !handoff {
			return nil
		}
		switch e.GetContentJSONPath("$.state") {
		case "cancelled", "completed", "skipped", "submitted":
			// A terminal prompt remains part of the session journal after shutdown.
		default:
			return c.Ctx.Err()
		}
	}

	e = c.EventFormat(e)

	if e.ShouldSave() {
		db := consts.GetGormProjectDatabase()
		if question || handoff || e.Type == "user_message" {
			db = c.GetDB() // Use the same project database as session recovery.
		}
		err := yakit.CreateOrUpdateAIOutputEvent(db, e)
		if err != nil {
			if question || handoff {
				return fmt.Errorf("save %s: %w", e.Type, err)
			}
			log.Errorf("create AI event failed: %v", err)
		}
	}

	// A cancelled caller must observe its durable terminal snapshot before
	// returning, even if a subscriber is blocked. Only delivery is detached.
	if (cancelled && (question || handoff)) || (e.Type == schema.EVENT_TYPE_SUB_FORGE_TASK_TREE && !e.IsSync && e.GetContentJSONPath("$.status") != "running") {
		go func() {
			defer func() {
				if failure := recover(); failure != nil {
					log.Errorf("terminal event handler panicked: %v", failure)
				}
			}()
			c.deliverEvent(e)
		}()
		return nil
	}
	c.deliverEvent(e)
	return nil
}

func (c *Config) deliverEvent(e *schema.AiOutputEvent) {
	if c.Guardian != nil {
		c.Guardian.Feed(e)
	}

	if c.EventHandler == nil {
		if e.IsStream {
			if c.DebugEvent {
				// 走统一的 DebugStreamPrinter, 合并同流 delta 到单行、
				// 串行化并发流、转义内嵌换行, 避免每个 token 一行刷屏。
				// 关键词: DEBUG 流式输出 fallback, AI emit stream coalesce
				GetDefaultDebugStreamPrinter().PrintStreamDelta(e)
			}
			return
		}

		// 非流事件来了, 先把可能存在的"活动流行"收尾, 避免日志夹心。
		if c.DebugEvent {
			GetDefaultDebugStreamPrinter().FlushIfActive()
		}

		if e.Type == schema.EVENT_TYPE_CONSUMPTION {
			if c.DebugEvent {
				log.Info(e.String())
			}
			return
		}
		if c.DebugEvent {
			log.Info(e.String())
		} else {
			//log.Info(utils.ShrinkString(e.String(), 200))
		}
		return
	}
	c.EventHandler(e)
}

// restorePersistentSession attempts to restore the timeline instance from a persistent session
func (c *Config) restorePersistentSession() {
	if c.PersistentSessionId == "" {
		return
	}

	runtime, err := yakit.GetLatestAIAgentRuntimeByPersistentSession(c.GetDB(), c.PersistentSessionId)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			log.Debugf("no runtime found for new persistent session [%s]", c.PersistentSessionId)
			return
		}
		log.Warnf("failed to fetch AI runtime for session [%s]: %v", c.PersistentSessionId, err)
		return
	}

	if runtime == nil {
		log.Debugf("no runtime found for persistent session [%s]", c.PersistentSessionId)
		return
	}

	timelineInstance, err := UnmarshalTimeline(runtime.GetTimeline())
	if err != nil {
		log.Errorf("failed to unmarshal timeline for session [%s]: %v", c.PersistentSessionId, err)
		return
	}

	// Bind config first so timeline can access it
	timelineInstance.SoftBindConfig(c, c)
	if !timelineInstance.Valid() {
		log.Errorf("restored timeline instance is invalid for session [%s]", c.PersistentSessionId)
		return
	}

	// Reassign IDs to all restored timeline items to avoid ID conflicts
	// This uses the current idGenerator to ensure sequential IDs
	lastID := timelineInstance.ReassignIDs(c.AcquireId)
	if lastID > 0 {
		log.Infof("reassigned timeline IDs, last assigned ID: %d", lastID)
	}

	c.Timeline = timelineInstance

	// Restore WorkDir from previous runtime so that Session Artifacts persist across restarts
	if runtime.WorkDir != "" {
		if utils.GetFirstExistedPath(runtime.WorkDir) != "" {
			c.SetWorkDir(runtime.WorkDir)
			c.Workdir = runtime.WorkDir
			log.Infof("restored work directory from persistent session [%s]: %s", c.PersistentSessionId, runtime.WorkDir)
		} else {
			log.Warnf("previous work directory no longer exists for session [%s]: %s, will create new one", c.PersistentSessionId, runtime.WorkDir)
		}
	}

	// Historical Timeline entries may still contain the complete structured
	// ToolExecutionResult. Once the original workdir is known, externalize those
	// envelopes exactly once and persist the canonical bounded string Data.
	if timelineInstance.migrateLegacyToolResults(c.GetOrCreateWorkDir()) {
		timelineInstance.Save(c.GetDB(), c.PersistentSessionId)
	}

	// Restore loaded skill names from previous session
	if runtime.LoadedSkillNames != "" {
		names := strings.Split(runtime.LoadedSkillNames, ",")
		var trimmed []string
		for _, n := range names {
			n = strings.TrimSpace(n)
			if n != "" {
				trimmed = append(trimmed, n)
			}
		}
		if len(trimmed) > 0 {
			c.restoredSkillNames = trimmed
			log.Infof("restored %d loaded skill names from persistent session [%s]: %v", len(trimmed), c.PersistentSessionId, trimmed)
		}
	}

	if history := runtime.GetUserInputHistory(); len(history) > 0 {
		c.SetUserInputHistory(history)
		log.Infof("restored %d user input history entries from session [%s], latest: %.80s",
			len(history), c.PersistentSessionId, c.GetPrevSessionUserInput())
	}

	if evidence := runtime.GetEvidence(); evidence != "" {
		c.GetSessionPromptState().SetSessionEvidence(evidence)
		log.Infof("restored session evidence from session [%s], length: %d runes",
			c.PersistentSessionId, len([]rune(evidence)))
	}

	c.restoreRecentToolsFromTimeline()

	c.InitStatus.SetPersistentSessionRestored(true)
	log.Infof("successfully restored timeline instance from persistent session [%s] with %d items",
		c.PersistentSessionId, timelineInstance.GetIdToTimelineItem().Len())
}

func (c *Config) Add(i int) {
	c.wg.Add(1)
}

func (c *Config) Done() {
	c.wg.Done()
}

func (c *Config) Wait() {
	c.wg.Wait()
}

func (c *Config) SetContext(ctx context.Context) {
	if ctx == nil {
		return
	}

	if c.m == nil {
		c.m = &sync.Mutex{}
	}

	c.m.Lock()
	defer c.m.Unlock()
	subCtx, cancel := context.WithCancel(ctx)
	c.Ctx = subCtx
	c.cancel = cancel
}

func (c *Config) CallAITransaction(
	prompt string,
	callAi func(*AIRequest) (*AIResponse, error),
	postHandler func(rsp *AIResponse) error,
	requestOpts ...AIRequestOption,
) error {
	return CallAITransaction(c, prompt, callAi, postHandler, requestOpts...)
}

func ConvertConfigToOptions(i *Config) []ConfigOption {
	return convertConfigToOptions(i, true)
}

// ConvertConfigToOptionsWithoutHotPatch copies configuration without acquiring
// a subscription. Adapters which own their event channels, and one-shot result
// formatters, use this to avoid leaving an unused channel on the parent.
func ConvertConfigToOptionsWithoutHotPatch(i *Config) []ConfigOption {
	return convertConfigToOptions(i, false)
}

func convertConfigToOptions(i *Config, inheritHotPatch bool) []ConfigOption {
	// Return nil for nil input
	if i == nil {
		return nil
	}

	opts := make([]ConfigOption, 0)
	if i.TimelineBroadcaster != nil {
		opts = append(opts, WithTimelineBroadcaster(i.TimelineBroadcaster))
	}
	if len(i.PersistentMemory) > 0 {
		opts = append(opts, WithAppendPersistentContext(i.PersistentMemory...))
	}

	opts = append(opts, WithAllowRequireForUserInteract(i.AllowRequireForUserInteract))
	if i.browserHTTPFlowIdentityResolver != nil {
		opts = append(opts, WithBrowserHTTPFlowIdentityResolver(i.browserHTTPFlowIdentityResolver))
	}
	if i.browserAttachmentReferenceResolver != nil {
		opts = append(opts, WithBrowserAttachmentReferenceResolver(i.browserAttachmentReferenceResolver))
	}
	// Goal strategy itself is top-level only, but its no-blocking boundary must
	// survive a handoff into a coordinator or another nested runtime.
	opts = append(opts, func(c *Config) error {
		c.disableBlockingClarification = i.disableBlockingClarification || i.EnableGoalMode
		return nil
	})

	// aiCallback
	if i.AiServerName != "" {
		opts = append(opts, WithAIChatInfo(i.AiServerName, i.AiModelName))
	}

	// Keywords
	if len(i.Keywords) > 0 {
		opts = append(opts, WithKeywords(i.Keywords...))
	}

	// Disable tool use flag
	opts = append(opts, WithDisableToolUse(i.DisableToolUse))
	opts = append(opts, WithImageInput(i.GetImageInputConfig()))
	if workspaceID := i.GetAIWorkSpaceID(); workspaceID > 0 {
		opts = append(opts, WithAIWorkSpaceID(workspaceID))
	}
	if i.aiWorkSpaceMonitorDB != nil {
		opts = append(opts, WithAIWorkSpaceMonitorDB(i.aiWorkSpaceMonitorDB))
	}
	if i.aiWorkSpaceSessionDB != nil {
		opts = append(opts, WithAIWorkSpaceSessionDB(i.aiWorkSpaceSessionDB))
	}
	opts = append(opts, WithDisableCommandSecurityRules(i.GetDisableCommandSecurityRules()))
	opts = append(opts, WithDisableBuiltinSyntaxFlowRules(i.GetDisableBuiltinSyntaxFlowRules()))

	// Keep the policy with the shared manager: NewConfig applies this flag
	// to the manager, so a child default must not reopen parent MCP access.
	opts = append(opts, WithDisallowMCPServers(i.DisallowMCPServers))
	opts = append(opts, WithReActActionPolicy(i.reActActionPolicy))

	// Capability managers: child configs reuse parent instances when present.
	if i.AiToolManager != nil {
		opts = append(opts, WithAiToolManager(i.AiToolManager))
	}
	if len(i.AiToolManagerOption) > 0 {
		opts = append(opts, WithAiToolManagerOptions(i.AiToolManagerOption...))
	}
	if i.AiForgeManager != nil {
		opts = append(opts, WithAIBlueprintManager(i.AiForgeManager))
	}
	if i.skillLoader != nil {
		opts = append(opts, WithSkillLoader(i.skillLoader))
	}
	if i.disableAutoSkills {
		opts = append(opts, WithDisableAutoSkills(true))
	}

	// Agree policy mapping
	opts = append(opts, WithAgreePolicy(i.AgreePolicy))
	if i.AiAgreeRiskControl != nil {
		opts = append(opts, WithAiAgreeRiskControl(i.AiAgreeRiskControl))
	}

	// Other boolean/flag options
	opts = append(opts, WithAllowRequireForUserInteract(i.AllowRequireForUserInteract))
	opts = append(opts, WithAllowPlanUserInteract(i.AllowPlanUserInteract), WithPlanUserInteractMaxCount(i.PlanUserInteractMaxCount))
	opts = append(opts, WithEnablePlanAndExec(i.EnablePlanAndExec))
	opts = append(opts, WithEnableDetachedPlan(i.EnableDetachedPlan))
	opts = append(opts, WithEnableSubagentsInPlan(i.EnableSubagentsInPlan))
	opts = append(opts, WithGenerateReport(i.GenerateReport))
	// EnableDispatchSubReactAgents is intentionally omitted: only the top-level
	// ReAct agent may dispatch sub ReAct agents; forked child configs must not inherit it.
	// PreferDispatchSubReactAgents / MaxSubAgents / GoalMode 也只对顶层 agent 生效，避免子 agent
	// 被错误地强制并行偏好、并发上限或最小轮数约束。

	// Retry / limits
	if i.AiTransactionAutoRetry > 0 {
		opts = append(opts, WithAITransactionRetry(i.AiTransactionAutoRetry))
	}
	if i.AiAutoRetry > 0 {
		opts = append(opts, WithAIAutoRetry(i.AiAutoRetry))
	}
	if i.aiRetryWaitFunc != nil {
		opts = append(opts, WithAIRetryWaitFunc(i.aiRetryWaitFunc))
	}
	if i.AiCallTokenLimit > 0 {
		opts = append(opts, WithAiCallTokenLimit(i.AiCallTokenLimit))
	}
	if i.MaxIterationCount > 0 {
		opts = append(opts, WithMaxIterationCount(i.MaxIterationCount))
	}
	if i.DisableIncreaseIteration {
		opts = append(opts, WithDisableIncreaseIteration(i.DisableIncreaseIteration))
	}
	opts = append(opts, WithDisableToolCallerIntervalReview(i.DisableIntervalReview))
	if i.IntervalReviewDuration > 0 {
		opts = append(opts, WithToolCallerIntervalReviewDuration(i.IntervalReviewDuration))
	}
	if i.ToolCallIntervalReviewExtraPrompt != "" {
		opts = append(opts, WithToolCallIntervalReviewExtraPrompt(i.ToolCallIntervalReviewExtraPrompt))
	}
	if i.ToolComposeConcurrency > 0 {
		opts = append(opts, WithToolComposeConcurrency(i.ToolComposeConcurrency))
	}
	if i.LiteForgeExecutor != nil {
		opts = append(opts, WithLiteForgeExecutor(i.LiteForgeExecutor))
	}
	if i.KeyValueConfig != nil {
		if i.HaveConfig(ConfigKeyToolBatchMaxCalls) {
			opts = append(opts, WithToolBatchMaxCalls(i.GetConfigInt(ConfigKeyToolBatchMaxCalls, DefaultToolBatchMaxCalls)))
		}
		if i.HaveConfig(ConfigKeyToolBatchInvokeConcurrency) {
			opts = append(opts, WithToolBatchInvokeConcurrency(i.GetConfigInt(ConfigKeyToolBatchInvokeConcurrency, DefaultToolBatchInvokeConcurrency)))
		}
	}
	if i.PlanExecTaskConcurrency > 0 {
		opts = append(opts, WithPlanExecTaskConcurrency(i.PlanExecTaskConcurrency))
	}
	if i.MaxTaskContinue > 0 {
		opts = append(opts, WithMaxTaskContinue(i.MaxTaskContinue))
	}

	opts = append(opts, WithPeriodicVerificationInterval(i.PeriodicVerificationInterval))

	if i.PerTaskUserInteractiveLimitedTimes > 0 {
		opts = append(opts, WithPerTaskUserInteractiveLimitedTimes(i.PerTaskUserInteractiveLimitedTimes), func(c *Config) error { c.userInteractLimitExplicit = i.userInteractLimitExplicit; return nil })
	}

	// Timeline / memory limits
	if i.TimelineContentSizeLimit > 0 {
		opts = append(opts, WithTimelineContentLimit(i.TimelineContentSizeLimit))
	}

	if i.Timeline != nil {
		opts = append(opts, WithTimeline(i.Timeline))
	}
	if i.MemoryPoolSize > 0 {
		opts = append(opts, WithMemoryPoolSize(i.MemoryPoolSize))
	}
	if i.MemoryTriage != nil {
		opts = append(opts, WithMemoryTriage(i.MemoryTriage))
	}

	opts = append(opts, WithAgentMode(i.AgentMode), WithCodingWorkspace(i.CodingWorkspaceID, i.CodingWorkingDirectory), WithCodingDirectories(i.CodingWorktreeID, i.CodingSourceRoots, i.CodingWorkspaceRoots))
	opts = append(opts, WithCodingWorktreeBase(i.CodingBaseRef, i.CodingBaseCommit))

	// Misc
	if i.PromptHook != nil {
		opts = append(opts, WithPromptHook(i.PromptHook))
	}
	if i.Language != "" {
		opts = append(opts, WithLanguage(i.Language))
	}
	// Propagate work directory: check both Workdir (capital W, explicitly set) and
	// the lazy workDir (lowercase, set by ensureWorkDirectory) to ensure P&E sub-invokers,
	// forge executions, and other child configs share the same artifact directory.
	if i.Workdir != "" {
		opts = append(opts, WithWorkdir(i.Workdir))
	} else if i.IsWorkDirReady() {
		// The lazy workDir was set (e.g. by ensureWorkDirectory) but Workdir was not.
		// This shouldn't normally happen after our fix, but handle it defensively.
		dir := i.GetOrCreateWorkDir()
		if dir != "" {
			opts = append(opts, WithWorkdir(dir))
		}
	}

	// Propagate DatabaseRecordID so child configs can use it for fallback directory naming.
	// Without this, child configs would create fallback dirs with DatabaseRecordID=0.
	if i.DatabaseRecordID > 0 {
		dbRecordID := i.DatabaseRecordID
		opts = append(opts, func(c *Config) error {
			if c.DatabaseRecordID == 0 {
				c.DatabaseRecordID = dbRecordID
			}
			return nil
		})
	}

	if i.EventHandler != nil {
		opts = append(opts, WithEventHandler(i.EventHandler))
	}
	if i.LegionResultRuntime != nil {
		opts = append(opts, WithLegionResultRuntime(i.LegionResultRuntime))
	}

	if i.GetUserUsageCallback() != nil {
		opts = append(opts, WithUserUsageCallback(i.GetUserUsageCallback()))
	}

	if inheritHotPatch && i.HotPatchBroadcaster != nil {
		hotPatchChan := i.HotPatchBroadcaster.Subscribe()
		opts = append(opts, WithHotPatchOptionChan(hotPatchChan))
	}

	if i.EnhanceKnowledgeManager != nil {
		opts = append(opts, WithEnhanceKnowledgeManager(i.EnhanceKnowledgeManager))
	}

	if i.ContextProviderManager != nil {
		opts = append(opts, WithContextProvider(i.ContextProviderManager))
	}

	// Dynamic planning propagation
	opts = append(opts, WithDisableDynamicPlanning(i.DisableDynamicPlanning))
	if i.AiPlanReviewControl != nil {
		opts = append(opts, WithAiPlanReviewControl(i.AiPlanReviewControl))
	}
	if i.AiTaskReviewControl != nil {
		opts = append(opts, WithAiTaskReviewControl(i.AiTaskReviewControl))
	}

	// PlanPrompt - additional context for plan phase only
	if i.PlanPrompt != "" {
		opts = append(opts, WithPlanPrompt(i.PlanPrompt))
	}

	if i.UserPresetPrompt != "" {
		opts = append(opts, WithUserPresetPrompt(i.UserPresetPrompt))
	}

	if i.PersistentSessionId != "" {
		opts = append(opts, WithPersistentSessionId(i.PersistentSessionId))
	}
	if strings.TrimSpace(i.SessionSource) != "" {
		opts = append(opts, WithSessionSource(i.SessionSource))
	}
	if i.SessionTitle != "" {
		opts = append(opts, WithSessionTitle(i.SessionTitle))
	}
	if i.SessionPromptState != nil {
		opts = append(opts, WithSessionPromptState(i.SessionPromptState))
	}
	if store := i.getSessionSnapshotDocumentStore(); store != nil {
		opts = append(opts, func(c *Config) error {
			c.sessionSnapshotDocument = store
			return nil
		})
	}
	if i.FrozenBlockPartitionProducer != nil {
		opts = append(opts, WithFrozenBlockPartitionProducer(i.FrozenBlockPartitionProducer))
	}

	if i.Seq > 0 {
		opts = append(opts, WithSequence(i.Seq))
	}

	if i.SeqIdProvider != nil {
		opts = append(opts, WithSeqIdProvider(i.SeqIdProvider))
	}

	// Propagate intent recognition disable flag so sub-loops (PE task, plan)
	// do not accidentally run deep intent recognition in test environments.
	if i.DisableIntentRecognition {
		opts = append(opts, WithDisableIntentRecognition(true))
	}
	opts = append(opts, WithAllowSyncInitContext(i.AllowSyncInitContext))
	if i.SyncPerceptionTrigger {
		opts = append(opts, WithSyncPerceptionTrigger(true))
	}

	// Propagate perception disable flag so sub-loops inherit the setting.
	if i.DisablePerception {
		opts = append(opts, WithDisablePerception(true))
	}

	// Propagate functioncall mode flag so sub-loops inherit the setting.
	opts = append(opts, WithEnableFunctionCallMode(i.EnableFunctionCallMode))

	// A derived Config continues the parent's session even when a new global
	// setting has taken effect since the parent was constructed. Keep the
	// inherited effective mode separate from a new independent session's default.
	inheritedSingleModelMode := i.IsSingleAIModelMode()
	opts = append(opts, func(c *Config) error {
		c.singleAIModelMode = inheritedSingleModelMode
		c.singleAIModelModeResolved = true
		return nil
	})

	// once init config flag
	opts = append(opts, WithInitConfigStatus(i.InitStatus))

	opts = append(opts, WithContext(i.Ctx), WithNetworkDebug(i.NetworkDebug))

	// Propagate browser session tracker so child invokers (P&E, focus loops)
	// record browser.Open ids on the parent ReAct session for cleanup.
	if i.browserSessionTracker != nil {
		tracker := i.browserSessionTracker
		opts = append(opts, func(c *Config) error {
			c.browserSessionTracker = tracker
			return nil
		})
	}

	return opts
}

func (c *Config) GetConsumptionConfig() (*int64, *int64, string) {
	state := c.ensureConsumptionState()
	if state == nil {
		return nil, nil, ""
	}
	input, output := state.GetConsumptionPointers()
	return input, output, state.GetConsumptionUUID()
}

func (c *Config) OriginOptions() []ConfigOption {
	return c.originOptions
}

func (c *Config) AICallbackAvailable() bool {
	return !(c.GetQualityPriorityAICallback() == nil && c.GetSpeedPriorityAICallback() == nil && c.GetOriginalAICallback() == nil)
}

func (c *Config) InvokeLiteForge(prompt string, opts ...any) (*ForgeResult, error) {
	var callback AICallbackType
	if cb := c.GetSpeedPriorityAICallback(); cb != nil {
		callback = cb
	} else if cb := c.GetQualityPriorityAICallback(); cb != nil {
		callback = cb
	} else {
		callback = c.GetOriginalAICallback()
	}
	return c.invokeLiteForgeWithCallback(prompt, callback, opts...)
}

// invokeSpeedPriorityLiteForge preserves the auxiliary-task boundary: these
// calls may use the configured Speed callback and fall back only to Original,
// matching ReAct.InvokeSpeedPriorityLiteForge. It must never fall through to
// the Quality/Intelligence callback.
func (c *Config) invokeSpeedPriorityLiteForge(prompt string, opts ...any) (*ForgeResult, error) {
	callback := c.GetSpeedPriorityAICallback()
	if callback == nil {
		callback = c.GetOriginalAICallback()
	}
	return c.invokeLiteForgeWithCallback(prompt, callback, opts...)
}

func (c *Config) invokeLiteForgeWithCallback(prompt string, callback AICallbackType, opts ...any) (*ForgeResult, error) {
	// Supporting structured calls inherit the session protocol, just like child
	// loops. Standalone LiteForge invocations retain their own default.
	opts = append([]any{WithEnableFunctionCallMode(c.EnableFunctionCallMode),
		WithTimeline(c.Timeline), WithAppendPersistentContext(c.PersistentMemory...)}, opts...)
	opts = append(opts, WithFastAICallback(callback))
	opts = append(opts, WithDisableCreateDBRuntime(true)) // Avoid creating runtime records for lite forge calls
	if c.LiteForgeExecutor != nil {
		return c.LiteForgeExecutor(prompt, opts...)
	}
	return InvokeLiteForge(prompt, opts...)
}

// WithAgentMode selects the session persona. Unspecified mode is the security agent.
func WithAgentMode(mode string) ConfigOption {
	return func(c *Config) error {
		normalized, err := ypb.NormalizeAgentMode(mode)
		if err != nil {
			return err
		}
		c.AgentMode = normalized
		if normalized != ypb.AgentModeCoding {
			c.CodingWorkspaceID, c.CodingWorkingDirectory, c.CodingWorktreeID = "", "", ""
			c.CodingBaseRef, c.CodingBaseCommit = "", ""
			c.CodingSourceRoots, c.CodingWorkspaceRoots = nil, nil
		}
		return nil
	}
}
