package ssaconfig

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

type Config struct {
	ctx            context.Context       `json:"-"`
	Mode           Mode                  `json:"Mode,omitempty"` // 配置模式，可以从 JSON 指定
	BaseInfo       *BaseInfo             `json:"BaseInfo,omitempty"`
	CodeSource     *CodeSourceInfo       `json:"CodeSource,omitempty"`
	Frontend       *FrontendConfig       `json:"Frontend,omitempty"`
	SSACompile     *SSACompileConfig     `json:"SSACompile,omitempty"`
	SyntaxFlow     *SyntaxFlowConfig     `json:"SyntaxFlow,omitempty"`
	SyntaxFlowScan *SyntaxFlowScanConfig `json:"SyntaxFlowScan,omitempty"`
	SyntaxFlowRule *SyntaxFlowRuleConfig `json:"SyntaxFlowRule,omitempty"`
	ScanPolicy     *ScanPolicyConfig     `json:"ScanPolicy,omitempty"` // 扫描策略配置
	Output         *OutputConfig         `json:"Output,omitempty"`

	// 其他配置项可以在这里添加
	ExtraInfo map[string][]any `json:"-"` // 用于存储外部传入的其他信息

	// 清理函数列表，用于清理临时文件等资源
	cleanupFuncs []func() `json:"-"`
}

type Option func(*Config) error

type Mode int

const (
	ModeProjectBase           Mode = 1 << iota // - 基础模式
	modeSSACompile            Mode = 1 << iota // - 编译模式
	ModeSyntaxFlowScanManager Mode = 1 << iota // - 扫描管理器模式
	ModeSyntaxFlow            Mode = 1 << iota // - SyntaxFlow模式
	ModeSyntaxFlowRule        Mode = 1 << iota // - 规则模式
	ModeCodeSource            Mode = 1 << iota // - 源码配置模式
	ModeOutput                Mode = 1 << iota // - CLI输出配置模式

	ModeSSACompile = ModeProjectBase | modeSSACompile | ModeCodeSource

	ModeSyntaxFlowScan Mode = ModeProjectBase | ModeSyntaxFlow | ModeSyntaxFlowRule | ModeSyntaxFlowScanManager
	ModeProjectCompile      = ModeProjectBase | ModeCodeSource | modeSSACompile
	// all
	ModeAll = ModeProjectBase | modeSSACompile | ModeSyntaxFlow | ModeSyntaxFlowRule | ModeCodeSource | ModeSyntaxFlowScanManager | ModeOutput
)

// New 创建一个 SSA 配置对象（导出名为 ssa.NewConfig）
// 参数:
//   - mode: 配置模式，如 ssa.ModeAll、ssa.ModeProjectCompile
//   - opts: 配置可选项，如 ssa.withProgramName、ssa.withLanguage 等
//
// 返回值:
//   - 配置对象
//   - 错误信息
//
// Example:
// ```
// config = ssa.NewConfig(ssa.ModeProjectCompile, ssa.withLanguage("java"))~
// dump(config)
// ```
func New(mode Mode, opts ...Option) (*Config, error) {
	cfg := &Config{
		ctx:       context.Background(),
		ExtraInfo: map[string][]any{},
	}
	cfg.Mode = mode
	// New intentionally does not eagerly initialize nested config structs.
	// With... option functions should check c.Mode and create defaults when needed.
	for _, opt := range opts {
		if err := opt(cfg); err != nil {
			return nil, err
		}
	}
	cfg.NormalizeCodeSourceKind()
	if err := normalizeFrontendConfig(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func NewSyntaxFlowScanConfig(opts ...Option) (*Config, error) {
	return New(ModeSyntaxFlowScan, opts...)
}

// NewCLIScanConfig 创建CLI扫描配置，包含编译、扫描、输出等完整功能
func NewCLIScanConfig(opts ...Option) (*Config, error) {
	return New(ModeAll, opts...)
}

func (c *Config) IsSyntaxFlowScanConfig() bool {
	return c.Mode == ModeSyntaxFlowScan
}

func (c *Config) ToJSONRaw() ([]byte, error) {
	if c == nil {
		return nil, nil
	}
	return json.Marshal(c)
}

func (c *Config) ToJSONString() (string, error) {
	if c == nil {
		return "", nil
	}
	data, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (c *Config) Update(options ...Option) error {
	if c == nil {
		return nil
	}
	for _, option := range options {
		if option == nil {
			continue
		}
		if err := option(c); err != nil {
			return err
		}
	}
	c.NormalizeCodeSourceKind()
	return normalizeFrontendConfig(c)
}

// default factory functions - used by With... option helpers to create nested configs
func defaultCodeSourceConfig() *CodeSourceInfo {
	return &CodeSourceInfo{
		Auth:  &AuthConfigInfo{},
		Proxy: &ProxyConfigInfo{},
	}
}

func defaultSSACompileConfig() *SSACompileConfig {
	return &SSACompileConfig{
		StrictMode:               false,
		PeepholeSize:             0,
		ExcludeFiles:             []string{},
		EntryFiles:               []string{},
		ReCompile:                false,
		MemoryCompile:            false,
		Concurrency:              defaultCompileConcurrency(),
		CompileIrCacheTTL:        time.Second,
		CompileIrCacheMax:        5000,
		FilePerformanceLog:       false,
		Diagnostics:              false,
		StopOnCliCheck:           false,
		EnableIncrementalCompile: false,
		BaseProgramName:          "",
	}
}

func defaultSyntaxFlowConfig() *SyntaxFlowConfig {
	return &SyntaxFlowConfig{
		Memory:         false,
		ResultSaveKind: SFResultSaveNone,
	}
}

func defaultSyntaxFlowScanConfig() *SyntaxFlowScanConfig {
	return &SyntaxFlowScanConfig{
		IgnoreLanguage: false,
		// Leave concurrency at 0 so "unset" stays distinguishable from an
		// explicit value. GetScanConcurrency still falls back to
		// DefaultCPUConcurrency, but the scan may size its pool from memory
		// when the caller never chose a worker count.
		Concurrency:   0,
		RuleWorkLimit: DefaultScanRuleWorkLimit,
	}
}

func defaultBaseInfo() *BaseInfo {
	return &BaseInfo{}
}

func defaultSyntaxFlowRuleConfig() *SyntaxFlowRuleConfig {
	return &SyntaxFlowRuleConfig{}
}

func defaultOutputConfig() *OutputConfig {
	return &OutputConfig{
		OutputFormat: "sarif", // 默认输出格式
	}
}

// --- Context Get/Set 方法 ---

// WithContext 为 SSA 编译/查询设置上下文（导出名为 ssa.withContext）
// 参数:
//   - ctx: 上下文，用于控制取消与超时
//
// 返回值:
//   - 配置可选项
//
// Example:
// ```
// opt = ssa.withContext(context.Background())
// println(opt)
// ```
func WithContext(ctx context.Context) Option {
	return func(c *Config) error {
		c.ctx = ctx
		return nil
	}
}

func (c *Config) GetContext() context.Context {
	if c == nil || c.ctx == nil {
		return context.Background()
	}
	return c.ctx
}

func (c *Config) IsContextCancel() bool {
	if c == nil || c.ctx == nil {
		return false
	}
	select {
	case <-c.ctx.Done():
		return true
	default:
		return false
	}
}

// ## ------------------- extra option helper ------------------- ##

// --- ExtraInfo 扩展信息 Get/Set 方法 ---

func (c *Config) GetExtraInfo(key string) ([]any, bool) {
	if c == nil || c.ExtraInfo == nil {
		return nil, false
	}
	val, ok := c.ExtraInfo[key]
	return val, ok
}

func (c *Config) SetExtraInfo(key string, value any) {
	if c == nil {
		return
	}
	if c.ExtraInfo == nil {
		c.ExtraInfo = map[string][]any{}
	}
	c.ExtraInfo[key] = append(c.ExtraInfo[key], value)
}

type ExtraOption[C any] struct {
	fn    func(C, any)
	value any
}

func ApplyExtraOptions[C any](config C, c *Config) {
	for name, option := range c.ExtraInfo {
		_ = name
		for _, option := range option {
			if extraOpt, ok := option.(ExtraOption[C]); ok {
				extraOpt.fn(config, extraOpt.value)
			}
		}
	}
}

// type WithFunction[T any] func(T) Option

func SetOption[TValue, TCache any](
	name string,
	fn func(TCache, TValue),
) func(TValue) Option {
	return func(value TValue) Option {
		return func(c *Config) error {
			c.SetExtraInfo(name, ExtraOption[TCache]{
				fn: func(u TCache, a any) {
					if v, ok := a.(TValue); ok {
						fn(u, v)
					}
				},
				value: value,
			})
			return nil
		}
	}
}

// ## -------------------- json

func (c *Config) JSON() string {
	jsonBytes, err := json.Marshal(c)
	if err != nil {
		return ""
	}
	return string(jsonBytes)
}

func LoadConfigFromJSON(data []byte) (*Config, error) {
	var c Config
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, err
	}
	if c.Mode == 0 {
		return nil, errors.New("mode not specified in config json file")
	}
	if err := normalizeConfigLanguage(&c); err != nil {
		return nil, err
	}
	if err := normalizeFrontendConfig(&c); err != nil {
		return nil, err
	}
	return &c, nil
}

// normalizeConfigLanguage maps aliases such as "go" to the canonical
// Language value. Without it, a JSON config bypassed WithProjectRawLanguage
// and LanguageBuilderCreater missed the frontend; the compile then fell back
// to the first registered builder and parsed the whole project as that
// language (artex was scanned as TypeScript, with every .go file skipped).
func normalizeConfigLanguage(c *Config) error {
	if c == nil || c.BaseInfo == nil || c.BaseInfo.Language == "" {
		return nil
	}
	language, err := ValidateLanguage(string(c.BaseInfo.Language))
	if err != nil {
		return err
	}
	c.BaseInfo.Language = language
	return nil
}

func WithConfigJson(jsonStr string) Option {
	return func(c *Config) error {
		var temp Config
		if err := json.Unmarshal([]byte(jsonStr), &temp); err != nil {
			return err
		}
		if err := normalizeConfigLanguage(&temp); err != nil {
			return err
		}
		if err := normalizeFrontendConfig(&temp); err != nil {
			return err
		}
		*c = temp
		return nil
	}
}

// WithJsonRawConfig 从原始 JSON 字节加载并合并到配置中（导出名为 ssa.withJsonRawConfig）
// 参数:
//   - raw: JSON 格式的配置字节
//
// 返回值:
//   - 配置可选项
//
// Example:
// ```
// opt = ssa.withJsonRawConfig([]byte(`{"base_info":{"program_names":["demo"]}}`))
// println(opt)
// ```
func WithJsonRawConfig(raw []byte) Option {
	return func(c *Config) error {
		if raw == nil {
			return nil
		}
		err := json.Unmarshal(raw, &c)
		if err != nil {
			return err
		}
		if err := normalizeConfigLanguage(c); err != nil {
			return err
		}
		if err := normalizeFrontendConfig(c); err != nil {
			return err
		}

		// 自动将 ScanPolicy 应用到 RuleFilter
		if c.ScanPolicy != nil {
			_ = c.SetScanPolicy(c.ScanPolicy)
		}

		return nil
	}
}

// AddCleanupFunc 添加清理函数，用于在编译完成后清理临时资源（如 Git 克隆的临时目录）
func (c *Config) AddCleanupFunc(f func()) {
	if c == nil || f == nil {
		return
	}
	c.cleanupFuncs = append(c.cleanupFuncs, f)
}

// Cleanup 执行所有注册的清理函数
func (c *Config) Cleanup() {
	if c == nil {
		return
	}
	for _, f := range c.cleanupFuncs {
		if f != nil {
			f()
		}
	}
	// 清空清理函数列表，避免重复调用
	c.cleanupFuncs = nil
}
