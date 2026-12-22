package aispec

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"os"
	"reflect"
	"strings"
	"time"

	"github.com/yaklang/yaklang/common/utils/lowhttp/poc"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"

	"github.com/yaklang/yaklang/common/utils/imageutils"

	"github.com/h2non/filetype"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/yaklib/codec"

	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
)

// RawHTTPRequestResponseCallback captures the raw request bytes, response debug data,
// and the final usage info parsed from the response body/stream.
// The response is exposed as header bytes plus a body preview because streaming responses
// may not be fully buffered in memory.
type RawHTTPRequestResponseCallback func(requestBytes []byte, responseHeaderBytes []byte, bodyPreview []byte, usageInfo *ChatUsage)
type RawHTTPResponseHeaderCallback func(headerBytes []byte)

// ModelInfoCallback receives the resolved provider/model and, for new callers,
// the effective thinking level. The variadic form lets existing internal call
// sites continue invoking it with provider/model only.
type ModelInfoCallback func(provider, model string, thinkingLevel ...string)

type AIConfig struct {
	// Runtime-owned image delivery must not change a caller's selected model.
	PreserveImageModel bool  `json:"-"`
	RequestByteLimit   int64 `json:"-"`
	NetworkDebug       bool  `json:"network_debug"`
	// ModelRequestStatus reports queue/recovery state separately from model tokens.
	ModelRequestStatus func(string)

	// Script is trusted Yak source executed by the yak-script provider. It is
	// stored with the model configuration, not fetched from a remote URL.
	Script string `json:"script"`
	// EnableNativeToolCalling is a script provider capability, not a per-call request mode.
	EnableNativeToolCalling bool `json:"enable_native_tool_calling"`
	// gateway network config
	BaseURL        string `json:"base_url" app:"name:base_url,verbose:BaseURL,desc:BaseURL,id:3"`
	Endpoint       string `json:"endpoint" app:"name:endpoint,verbose:Endpoint,desc:Endpoint,id:4"`
	EnableEndpoint bool   `json:"enable_endpoint" app:"name:enable_endpoint,verbose:启用Endpoint,desc:启用Endpoint配置,id:5"`
	Domain         string `json:"domain"`
	NoHttps        bool   `json:"no_https"`

	// basic model
	Model    string  `json:"model" app:"name:model,verbose:模型名称,id:2,type:list,required:true"`
	Timeout  float64 // `app:"name:请求超时时长"`
	Deadline time.Time

	APIKey  string `json:"api_key" app:"name:api_key,verbose:ApiKey,desc:APIKey / Token,required:true,id:1,type:list"`
	Proxy   string `json:"proxy" app:"name:proxy,verbose:代理地址,id:6"`
	APIType string `json:"api_type" app:"name:api_type,verbose:API类型,id:7,required:false,default:chat_completions"`
	Host    string
	Port    int

	StreamHandler           func(io.Reader)
	ReasonStreamHandler     func(reader io.Reader)
	Type                    string `json:"Type"`
	PreferredTier           consts.ModelTier
	DisableProviderFallback bool
	// DisableGlobalRetry skips global RetryForever loops for this call (used by
	// capability probes so an HTTP 400 or unreachable probe does not block forever).
	DisableGlobalRetry bool
	// YieldOnClientError lets RetryForever return HTTP 400/422 immediately so an
	// outer capability-negotiation layer (such as LiteCall) can downgrade parameters,
	// while still retrying 408/429/5xx and transport errors.
	YieldOnClientError bool
	// DisableStream forces the upstream request to use non-streaming mode
	// even if the caller originally requested streaming. The response
	// callbacks (StreamHandler etc.) still fire with the full payload,
	// allowing the caller to re-chunk it to the downstream client.
	DisableStream bool
	Context       context.Context

	FunctionCallRetryTimes int
	// FunctionCallMode selects the structured-output transport. Nil uses the
	// LiteForge default (JSON text stream); true explicitly selects native calls.
	FunctionCallMode *bool

	HTTPErrorHandler func(error)

	Images []*ImageDescription
	// Videos 视频输入列表，用于 Qwen Omni 等多模态模型的 video_url 通路
	// 关键词: AIConfig.Videos, 视频输入承载
	Videos []*VideoDescription

	Headers []*ypb.KVPair
	// ThinkingLevel 统一表达思考强度：
	//   ""       — 不注入思考参数（auto，走模型默认）
	//   "none"   — 显式关闭思考
	//   "low"    — 低强度
	//   "medium" — 中强度
	//   "high"   — 高强度
	//   "xhigh"  — 超高强度（需探测支持）
	//   "max"    — 最大强度（需探测支持）
	ThinkingLevel string `json:"thinking_level,omitempty"`
	// 以下为可选模型采样/推理参数（与 ypb.ThirdPartyApplicationConfig 对齐）；nil 或空串表示不写入上游请求
	MaxTokens        *int64   `json:"max_tokens,omitempty"`
	Temperature      *float64 `json:"temperature,omitempty"`
	TopP             *float64 `json:"top_p,omitempty"`
	TopK             *int64   `json:"top_k,omitempty"`
	FrequencyPenalty *float64 `json:"frequency_penalty,omitempty"`

	// ToolCallCallback is called when the AI response contains tool_calls.
	// If set, tool_calls will NOT be converted to <|TOOL_CALL...|> format in the output stream.
	// If not set, the original behavior (converting to <|TOOL_CALL...|> format) is preserved.
	ToolCallCallback func([]*ToolCall)
	// FinishReasonCallback receives the terminal reason and complete raw response body.
	FinishReasonCallback func(string, []byte)
	// ToolCallArgumentsStreamHandler, when set, receives a reader that
	// streams the incremental function_call arguments as raw bytes.
	// Used by functioncall mode to feed tool_call arguments into the
	// same text-parsing pipeline as regular content.
	ToolCallArgumentsStreamHandler func(io.Reader)

	// Tools defines the available tools that the model may call
	Tools []Tool
	// ToolChoice controls which (if any) tool is called by the model
	ToolChoice any

	// ModelInfoCallback is invoked after gateway CheckValid succeeds but before Chat,
	// providing the resolved provider type and model name as early as possible.
	ModelInfoCallback ModelInfoCallback
	// ModelInfoConfirmCallback is invoked after Chat returns successfully,
	// confirming the provider and model that actually produced the response.
	ModelInfoConfirmCallback ModelInfoCallback

	// RawHTTPResponseCallback is called with the raw HTTP response header and body preview
	// when an AI response completes. Used for debugging AI call failures.
	RawHTTPResponseCallback func(headerBytes []byte, bodyPreview []byte)
	// RawHTTPResponseHeaderCallback is called as soon as the raw HTTP response header
	// has been fully received, before the response body is consumed.
	RawHTTPResponseHeaderCallback RawHTTPResponseHeaderCallback
	// RawHTTPRequestResponseCallback is called with the raw HTTP request bytes,
	// response debug data, and final usage info when an AI response completes.
	RawHTTPRequestResponseCallback RawHTTPRequestResponseCallback

	// UsageCallback is invoked once after the AI streaming response finishes,
	// carrying the final ChatUsage parsed from the OpenAI-compatible
	// stream_options.include_usage payload (Qwen Omni etc.). Cb may be called
	// with nil if the upstream did not return any usage block.
	// 关键词: AIConfig.UsageCallback, token usage callback
	UsageCallback func(*ChatUsage)

	// RawMessages 用于完整透传客户端原始 messages 数组到上游 LLM，
	// 而不是只透传一个 prompt 字符串。设置后，gateway 的 Chat(s) 会把这
	// 个数组带入 ChatBaseContext.RawMessages，chatBaseChatCompletions 会
	// 跳过「仅 prompt 的单 user 包装」；若同时存在 ImageUrls/VideoUrls，
	// 仍会合并进最后一条 user（mergeRawMessagesWithGatewayMedia）。
	//
	// 主要使用场景: aibalance 等中转层希望保留客户端 messages 的 role 顺
	// 序与 content 结构，最大化上游隐式缓存的前缀命中率。
	//
	// 关键词: AIConfig.RawMessages, messages 完整透传, 隐式缓存前缀稳定
	RawMessages []ChatDetail

	// ModelUsageType 标识本次请求由调用方的哪一档「模型用途类型」(tier) 发起：
	// "intelligent"(高质) / "lightweight"(快速) / "vision"(视觉)，对齐 consts.Tier*。
	// 仅 aibalance gateway 会把它注入请求头 X-Yak-AI-Model-Usage-Type 上报给中转层，
	// 用于服务端做用量保护降级；不复用通用 Headers，避免把内部头泄漏给第三方 provider。
	// 关键词: AIConfig.ModelUsageType, X-Yak-AI-Model-Usage-Type, tier 上报
	ModelUsageType string
}

// WithModelUsageType 设置本次请求的模型用途类型(tier)，由 aibalance gateway 注入
// X-Yak-AI-Model-Usage-Type 请求头上报给中转层。空字符串表示不上报。
// 关键词: WithModelUsageType, tier 上报 option
func WithModelUsageType(usageType string) AIConfigOption {
	return func(c *AIConfig) {
		c.ModelUsageType = strings.TrimSpace(usageType)
	}
}

func WithExtraHeader(headers map[string]string) AIConfigOption {
	return func(c *AIConfig) {
		for key, value := range headers {
			key = strings.TrimSpace(key)
			if key == "" {
				continue
			}
			exists := false
			for _, current := range c.Headers {
				if current == nil {
					continue
				}
				if current.GetKey() == key && current.GetValue() == value {
					exists = true
					break
				}
			}
			if !exists {
				c.Headers = append(c.Headers, &ypb.KVPair{
					Key:   key,
					Value: value,
				})
			}
		}
	}
}

func WithExtraHeaderString(key string, value string) AIConfigOption {
	return func(c *AIConfig) {
		c.Headers = append(c.Headers, &ypb.KVPair{
			Key:   key,
			Value: value,
		})
	}
}

func AppendCustomHeadersToPocOptions(opts []poc.PocConfigOption, headers map[string]string) []poc.PocConfigOption {
	for key, value := range headers {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		opts = append(opts, poc.WithReplaceHttpPacketHeader(key, value))
	}
	return opts
}

func ExtraHeadersToMap(headers []*ypb.KVPair) map[string]string {
	if len(headers) == 0 {
		return nil
	}
	result := make(map[string]string, len(headers))
	for _, header := range headers {
		if header == nil {
			continue
		}
		key := strings.TrimSpace(header.GetKey())
		if key == "" {
			continue
		}
		result[key] = header.GetValue()
	}
	return result
}

// WithEnableThinking 是兼容 wrapper：true → ThinkingLevel="high"，false → ThinkingLevel="none"。
// 新代码应直接使用 WithThinkingLevel。
func WithEnableThinking(t any) AIConfigOption {
	return func(config *AIConfig) {
		if utils.IsNil(t) {
			return
		}
		switch v := t.(type) {
		case *bool:
			if v == nil {
				return
			}
			if *v {
				config.ThinkingLevel = "high"
			} else {
				config.ThinkingLevel = "none"
			}
		case bool:
			if v {
				config.ThinkingLevel = "high"
			} else {
				config.ThinkingLevel = "none"
			}
		default:
			b := parseThinkingToggleFromAny(t)
			if b {
				config.ThinkingLevel = "high"
			} else {
				config.ThinkingLevel = "none"
			}
		}
	}
}

func parseThinkingToggleFromAny(t any) bool {
	switch strings.ToLower(strings.TrimSpace(utils.InterfaceToString(t))) {
	case "yes", "y", "true", "1", "enable", "on", "auto", "a", "enabled":
		return true
	default:
		return false
	}
}

// normalizeThinkingLevel 将用户输入的 effort 字符串归一化为 ThinkingLevel。
// "off"/"none"/"disabled" → "none"，"auto"/"default"/"" → ""，其他原样返回（小写）。
func normalizeThinkingLevel(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "auto", "default":
		return ""
	case "off", "none", "disabled":
		return "none"
	default:
		return strings.ToLower(strings.TrimSpace(s))
	}
}

func WithMaxTokens(n int64) AIConfigOption {
	return func(c *AIConfig) {
		v := n
		c.MaxTokens = &v
	}
}

func WithTemperature(v float64) AIConfigOption {
	return func(c *AIConfig) {
		x := v
		c.Temperature = &x
	}
}

func WithTopP(v float64) AIConfigOption {
	return func(c *AIConfig) {
		x := v
		c.TopP = &x
	}
}

func WithTopK(n int64) AIConfigOption {
	return func(c *AIConfig) {
		v := n
		c.TopK = &v
	}
}

func WithFrequencyPenalty(v float64) AIConfigOption {
	return func(c *AIConfig) {
		x := v
		c.FrequencyPenalty = &x
	}
}

// WithReasoningEffort 是兼容 wrapper：将 effort 字符串统一写入 ThinkingLevel。
// "off"/"none"/"disabled" → "none"，"auto"/"default"/"" → ""（不注入）。
// 新代码应直接使用 WithThinkingLevel。
func WithReasoningEffort(s string) AIConfigOption {
	return func(c *AIConfig) {
		c.ThinkingLevel = normalizeThinkingLevel(strings.TrimSpace(s))
	}
}

// WithThinkingLevel 设置统一思考强度等级。
// 合法值：""/"none"/"low"/"medium"/"high"/"xhigh"/"max"。其他值原样保留，由注入层 matcher 负责降级。
func WithThinkingLevel(level string) AIConfigOption {
	return func(c *AIConfig) {
		c.ThinkingLevel = strings.ToLower(strings.TrimSpace(level))
	}
}

func WithHost(h string) AIConfigOption {
	return func(c *AIConfig) {
		c.Host = h
	}
}

func WithPort(p int) AIConfigOption {
	return func(c *AIConfig) {
		c.Port = p
	}
}

func WithNoHTTPS(b bool) AIConfigOption {
	return func(c *AIConfig) {
		c.NoHttps = b
	}
}

func newBaseAIConfig() *AIConfig {
	return &AIConfig{
		Timeout:                120,
		FunctionCallRetryTimes: 5,
		HTTPErrorHandler: func(err error) {
			log.Debugf("ai request failed: %s", err)
		},
	}
}

func hasExplicitConfigBeyondType(c *AIConfig) bool {
	if c == nil {
		return false
	}
	if c.APIKey != "" ||
		c.Script != "" ||
		c.Model != "" ||
		c.Domain != "" ||
		c.BaseURL != "" ||
		c.Endpoint != "" ||
		c.Proxy != "" ||
		c.Host != "" ||
		c.Port != 0 ||
		c.NoHttps ||
		c.EnableEndpoint ||
		strings.TrimSpace(c.APIType) != "" ||
		len(c.Headers) > 0 ||
		strings.TrimSpace(c.ThinkingLevel) != "" ||
		c.MaxTokens != nil ||
		c.Temperature != nil ||
		c.TopP != nil ||
		c.TopK != nil ||
		c.FrequencyPenalty != nil ||
		c.PreferredTier != "" ||
		c.DisableProviderFallback ||
		c.Context != nil ||
		len(c.Images) > 0 ||
		len(c.Videos) > 0 {
		return true
	}
	return false
}

func optsOnlySetType(opts ...AIConfigOption) bool {
	probe := newBaseAIConfig()
	for _, p := range opts {
		p(probe)
	}
	if strings.TrimSpace(probe.Type) == "" {
		return false
	}
	return !hasExplicitConfigBeyondType(probe)
}

// NewDefaultAIConfig builds AIConfig from options.
// Full tiered / legacy defaults apply when the caller passes Type alone; otherwise only
// missing credentials such as APIKey and Model are backfilled without overriding explicit options.
func NewDefaultAIConfig(opts ...AIConfigOption) *AIConfig {
	if optsOnlySetType(opts...) {
		return _NewDefaultAIConfig(opts...)
	}

	c := newBaseAIConfig()
	for _, p := range opts {
		p(c)
	}
	mergeMissingAIConfigDefaults(c)
	prepareNetworkDebug(c)
	return c
}

func loadAIConfigDefaults(c *AIConfig) {
	if c == nil || strings.TrimSpace(c.Type) == "" {
		return
	}
	loaded := false
	if tiered := consts.GetTieredAIConfig(); tiered != nil {
		candidates := append(append([]*ypb.AIModelConfig{}, tiered.IntelligentConfigs...), tiered.LightweightConfigs...)
		candidates = append(candidates, tiered.VisionConfigs...)
		for _, modelCfg := range candidates {
			if modelCfg == nil || modelCfg.GetProvider() == nil {
				continue
			}
			if !strings.EqualFold(strings.TrimSpace(modelCfg.GetProvider().GetType()), strings.TrimSpace(c.Type)) {
				continue
			}
			for _, opt := range BuildOptionsFromConfig(modelCfg) {
				opt(c)
			}
			loaded = true
			break
		}
	}
	if !loaded {
		err := consts.GetThirdPartyApplicationConfig(c.Type, c)
		if err != nil {
			log.Debug(err)
		}
	}
}

func mergeMissingAIConfigDefaults(c *AIConfig) {
	if c == nil || strings.TrimSpace(c.Type) == "" {
		return
	}
	defaults := newBaseAIConfig()
	defaults.Type = c.Type
	loadAIConfigDefaults(defaults)
	if c.APIKey == "" && defaults.APIKey != "" {
		c.APIKey = defaults.APIKey
	}
	if c.Model == "" && defaults.Model != "" {
		c.Model = defaults.Model
	}
}

func _NewDefaultAIConfig(opts ...AIConfigOption) *AIConfig {
	c := newBaseAIConfig()
	for _, p := range opts {
		p(c)
	}
	loadAIConfigDefaults(c)
	for _, p := range opts {
		p(c)
	}
	prepareNetworkDebug(c)
	return c
}

type AIConfigOption func(*AIConfig)

// WithScript selects the source implementing chat(request, emit) for yak-script.
func WithScript(source string) AIConfigOption {
	return func(c *AIConfig) { c.Script = source }
}

func WithNativeToolCalling(enabled bool) AIConfigOption {
	return func(c *AIConfig) { c.EnableNativeToolCalling = enabled }
}

func WithContext(ctx context.Context) AIConfigOption {
	return func(c *AIConfig) {
		c.Context = ctx
	}
}

// WithBaseURL 设置 AI 服务的基础 URL，用于自定义 API 端点或使用代理服务。
//
// 参数：
// - baseURL(string): API 基础 URL
//
// 返回值：
// - r1(aispec.AIConfigOption): AI 配置选项
//
// Example:
// ```go
// // 使用自定义 API 地址
// client = ai.OpenAI(
//
//	ai.apiKey("sk-xxx"),
//	ai.baseURL("https://xxx.com/v1"),
//
// )
// ```
func WithBaseURL(baseURL string) AIConfigOption {
	return func(c *AIConfig) {
		if baseURL != "" {
			c.BaseURL = baseURL
		}
	}
}

func WithEndpoint(endpoint string) AIConfigOption {
	return func(c *AIConfig) {
		if endpoint != "" {
			c.Endpoint = endpoint
		}
	}
}

func WithEnableEndpoint(enable bool) AIConfigOption {
	return func(c *AIConfig) {
		c.EnableEndpoint = enable
	}
}

func WithStreamAndConfigHandler(h func(reader io.Reader, cfg *AIConfig)) AIConfigOption {
	return func(c *AIConfig) {
		c.StreamHandler = func(reader io.Reader) {
			h(reader, c)
		}
	}
}

// WithReasonStreamHandler 设置推理过程的流式输出回调，用于获取 AI 的思考过程。
//
// 参数：
// - h(func(io.Reader)): 推理流处理回调函数
//
// 返回值：
// - r1(aispec.AIConfigOption): AI 配置选项
//
// Example:
// ```go
// response = ai.Chat(
//
//	"介绍一下 SQL 注入",
//	ai.onReasonStream(fn(reader) {
//	    io.ReadEvery1s(
//	        context.New(),
//	        reader,
//	        func(data) {
//	            println(string(data))
//	            return true
//	        },
//	    )
//	}),
//
// )~
// ```
func WithReasonStreamHandler(h func(io.Reader)) AIConfigOption {
	return func(c *AIConfig) {
		c.ReasonStreamHandler = h
	}
}

// WithStreamHandler 设置流式输出的回调函数，用于实时接收 AI 响应数据。
//
// 参数：
// - h(func(io.Reader)): 流式数据处理回调函数
//
// 返回值：
// - r1(aispec.AIConfigOption): AI 配置选项
//
// Example:
// ```go
// response = ai.Chat(
//
//	"介绍一下 SQL 注入",
//	ai.onStream(fn(reader) {
//	    io.ReadEvery1s(
//	        context.New(),
//	        reader,
//	        func(data) {
//	            println(string(data))
//	            return true
//	        },
//	    )
//	}),
//
// )~
// ```
func WithStreamHandler(h func(io.Reader)) AIConfigOption {
	return func(c *AIConfig) {
		c.StreamHandler = h
	}
}

// WithDebugStream 启用流式输出调试模式，用于开发调试。
//
// 参数：
// - h(...bool): 是否启用调试（默认 true）
//
// 返回值：
// - r1(aispec.AIConfigOption): AI 配置选项
//
// Example:
// ```go
// // 启用调试模式
// response = ai.Chat("测试消息", ai.debugStream(true))~
// // 输出内容将包含调试信息 TTFT(Time to First Token) first byte(token) delay in second
// println(response)
// ```
func WithDebugStream(h ...bool) AIConfigOption {
	return func(c *AIConfig) {
		if len(h) <= 0 || h[0] {
			c.StreamHandler = func(r io.Reader) {
				start := time.Now()
				reader := bufio.NewReader(r)
				_, err := reader.ReadByte()
				if err == nil {
					log.Infof("first byte(token) delay: %v", time.Since(start))
				}
				reader.UnreadByte()
				io.Copy(os.Stdout, reader)
			}
		} else {
			c.StreamHandler = nil
		}
	}
}

// WithDomain 设置服务域名，用于某些特定的 AI 服务提供商。
//
// 参数：
// - domain(string): 域名字符串
//
// 返回值：
// - r1(aispec.AIConfigOption): AI 配置选项
//
// Example:
// ```go
// client = ai.OpenAI(
//
//	ai.apiKey("sk-xxx"),
//	ai.domain("api.openai.com"),
//
// )
// ```
func WithDomain(domain string) AIConfigOption {
	return func(c *AIConfig) {
		c.Domain = domain
	}
}

// WithModel 指定要使用的 AI 模型名称。
//
// 参数：
// - model(string): 模型名称（如 "gpt-4"、"gpt-3.5-turbo"）
//
// 返回值：
// - r1(aispec.AIConfigOption): AI 配置选项
//
// Example:
// ```go
// // 使用 GPT-4
// client = ai.OpenAI(
//
//	ai.apiKey("sk-xxx"),
//	ai.model("gpt-4"),
//
// )
//
// // 使用 GPT-3.5
// client = ai.OpenAI(
//
//	ai.apiKey("sk-xxx"),
//	ai.model("gpt-3.5-turbo"),
//
// )
// ```
func WithModel(model string) AIConfigOption {
	return func(c *AIConfig) {
		c.Model = model
	}
}

func WithChatImageContent(image ...any) AIConfigOption {
	return func(c *AIConfig) {
		for _, i := range image {
			switch v := i.(type) {
			case string:
				if utils.GetFirstExistedFile(v) != "" {
					log.Infof("add image_url.url with: %v", utils.ShrinkString(v, 200))
					WithImageFile(v)(c)
				} else if strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "https://") {
					log.Infof("add image_url.url with: %v", utils.ShrinkString(v, 200))
					c.Images = append(c.Images, &ImageDescription{
						Url: v,
					})
				} else if utils.MatchAllOfGlob(v, `data:image/*;base64*`) {
					log.Infof("add image_url.url with: %v", utils.ShrinkString(v, 200))
					c.Images = append(c.Images, &ImageDescription{
						Url: v,
					})
				} else {
					log.Warnf("invalid image: %s", v)
				}
			case *ImageDescription:
				if v.Url != "" {
					log.Infof("add image_url.url with: %v", utils.ShrinkString(v.Url, 200))
					c.Images = append(c.Images, v)
				} else {
					log.Warnf("invalid image %v", v)
				}
			case *ChatContent:
				if v.Type == "image_url" {
					log.Infof("add image_url.url with: %v", utils.ShrinkString(v.ImageUrl, 200))
					c.Images = append(c.Images, &ImageDescription{
						Url: utils.MapGetString(utils.InterfaceToGeneralMap(v.ImageUrl), "url"),
					})
				} else {
					log.Warnf("invalid chat content image: %v", v)
				}
			case ChatContent:
				if v.Type == "image_url" {
					c.Images = append(c.Images, &ImageDescription{
						Url: utils.MapGetString(utils.InterfaceToGeneralMap(v.ImageUrl), "url"),
					})
				} else {
					log.Warnf("invalid chat content image: %v", v)
				}
			default:
				log.Warnf("unsupported image type: %T, value: %v", i, i)
			}
		}

	}
}

// WithType 指定 AI 服务提供商类型。
//
// 参数：
// - t(string): 服务类型（如 "openai"、"chatglm"、"moonshot" 等）
// 返回值：
// - r1(aispec.AIConfigOption): AI 配置选项
//
// Example:
// ```go
// // 使用 OpenAI
// response, err = ai.Chat("你好",
//
//	ai.apiKey("sk-xxx"),
//	ai.type("openai"),
//
// )
//
// // 使用 ChatGLM
// response, err = ai.Chat("你好",
//
//	ai.apiKey("your-key"),
//	ai.type("chatglm"),
//
// )
// ```
func WithType(t string) AIConfigOption {
	return func(config *AIConfig) {
		config.Type = t
	}
}

// WithPreferredTier 指定优先使用的模型分层（导出名为 ai.preferredTier）
// 参数:
//   - tier: 模型分层，如智能、轻量、视觉
//
// 返回值:
//   - AI 配置选项
//
// Example:
// ```
// opt = ai.preferredTier("lightweight")
// println(opt)
// ```
func WithPreferredTier(tier consts.ModelTier) AIConfigOption {
	return func(config *AIConfig) {
		config.PreferredTier = tier
	}
}

func WithDisableProviderFallback(disable bool) AIConfigOption {
	return func(config *AIConfig) {
		config.DisableProviderFallback = disable
	}
}

func WithDisableGlobalRetry(disable bool) AIConfigOption {
	return func(config *AIConfig) {
		config.DisableGlobalRetry = disable
	}
}

func WithYieldOnClientError(yield bool) AIConfigOption {
	return func(config *AIConfig) {
		config.YieldOnClientError = yield
	}
}

// WithSpeedPriority 设置速度优先（使用轻量模型，导出名为 ai.speedPriority）
// 参数:
//   - 无
//
// 返回值:
//   - AI 配置选项
//
// Example:
// ```
// response = ai.Chat("快速总结这段文本", ai.speedPriority())~
// println(response)
// ```
func WithSpeedPriority() AIConfigOption {
	return WithPreferredTier(consts.TierLightweight)
}

// WithQualityPriority 设置质量优先（使用智能模型，导出名为 ai.qualityPriority）
// 参数:
//   - 无
//
// 返回值:
//   - AI 配置选项
//
// Example:
// ```
// response = ai.Chat("深入分析这个漏洞", ai.qualityPriority())~
// println(response)
// ```
func WithQualityPriority() AIConfigOption {
	return WithPreferredTier(consts.TierIntelligent)
}

// WithVisionPriority 设置视觉优先（使用视觉模型，导出名为 ai.visionPriority / ai.imageAI）
// 参数:
//   - 无
//
// 返回值:
//   - AI 配置选项
//
// Example:
// ```
// response = ai.Chat("分析这张截图", ai.imageFile("/tmp/demo.png"), ai.imageAI())~
// println(response)
// ```
func WithVisionPriority() AIConfigOption {
	return WithPreferredTier(consts.TierVision)
}

// WithTimeout 设置请求超时时间（单位：秒）。
//
// 参数：
// - timeout(float64): 超时时间（秒）
//
// 返回值：
// - r1(aispec.AIConfigOption): AI 配置选项
//
// Example:
// ```go
// // 设置 60 秒超时
// client = ai.OpenAI(
//
//	ai.apiKey("sk-xxx"),
//	ai.timeout(60),
//
// )
//
// // 长时间任务设置更长超时
// response = ai.Chat(
//
//	"生成一个完整的渗透测试报告",
//	ai.apiKey("sk-xxx"),
//	ai.timeout(180),  // 3 分钟
//
// )~
// ```
func WithTimeout(timeout float64) AIConfigOption {
	return func(c *AIConfig) {
		c.Timeout = timeout
	}
}

// WithProxy 设置 HTTP 代理服务器，用于网络请求。
//
// 参数：
// - p(string): 代理服务器地址（支持 http/https/socks5）
//
// 返回值：
// - r1(aispec.AIConfigOption): AI 配置选项
//
// Example:
// ```go
// // HTTP 代理
// client = ai.OpenAI(
//
//	ai.apiKey("sk-xxx"),
//	ai.proxy("http://127.0.0.1:7890"),
//
// )
//
// // SOCKS5 代理
// client = ai.OpenAI(
//
//	ai.apiKey("sk-xxx"),
//	ai.proxy("socks5://127.0.0.1:1080"),
//
// )
// ```
func WithProxy(p string) AIConfigOption {
	return func(c *AIConfig) {
		c.Proxy = p
	}
}

func WithAPIType(apiType string) AIConfigOption {
	return func(c *AIConfig) {
		c.APIType = strings.TrimSpace(apiType)
	}
}

func WithDisableStream(b bool) AIConfigOption {
	return func(c *AIConfig) {
		c.DisableStream = b
	}
}

// WithAPIKey 设置 AI 服务的 API 密钥，这是访问 AI 服务的必需凭证。
//
// 参数：
// - k(string): API 密钥字符串
//
// 返回值：
// - r1(aispec.AIConfigOption): AI 配置选项
//
// Example:
// ```go
// client = ai.OpenAI(
//
//	ai.apiKey("sk-xxxxxxxxxxxxxxxx"),
//
// )
// ```
func WithAPIKey(k string) AIConfigOption {
	return func(c *AIConfig) {
		c.APIKey = strings.TrimSpace(k)
	}
}

// WithImageFile 传入图片文件路径，自动读取并发送给 AI 进行分析。
//
// 参数：
// - i(string): 图片文件路径
//
// 返回值：
// - r1(aispec.AIConfigOption): AI 配置选项
//
// Example:
// ```go
// // 分析本地图片
// response = ai.Chat(
//
//	"这张图片中有什么漏洞特征？",
//	ai.imageFile("/path/to/screenshot.png"),
//
// )~
// println(response)
//
// // 分析验证码
// response = ai.Chat(
//
//	   "识别这个验证码",
//		ai.imageFile("./captcha.jpg"),
//
// )~
// println(response)
// ```
func WithImageFile(i string) AIConfigOption {
	return func(config *AIConfig) {
		if utils.GetFirstExistedFile(i) == "" {
			log.Warnf("file: %v is not existed", i)
			return
		}

		data, err := os.ReadFile(i)
		if err != nil {
			log.Warnf("file: %v read error: %v", i, err)
			return
		}

		name, err := filetype.Image(data)
		if err != nil {
			log.Warnf("file: %v is not image: %v", i, err)
			return
		}

		var buf bytes.Buffer
		buf.WriteString("data:")
		buf.WriteString(name.MIME.Value)
		buf.WriteString(";")
		buf.WriteString("base64,")
		buf.WriteString(codec.EncodeBase64(data))
		config.Images = append(config.Images, &ImageDescription{
			Url: buf.String(),
		})
	}
}

// WithImageBase64 传入 Base64 编码的图片数据，用于图像识别场景。
//
// 参数：
// - b64(string): 传入 Base64 编码的图片数据，支持纯 base64 字符串或data:image/ 格式。
//
// 返回值：
// - r1(aispec.AIConfigOption): AI 配置选项
//
// Example:
// ```go
// // 从网络获取图片并分析
// rsp, req, err = poc.Get("https://help-static-aliyun-doc.aliyuncs.com/assets/img/zh-CN/5929730761/p529185.jpg")
//
//	if err != nil{
//	   die(err)
//	}
//
// imageBytes = rsp.GetBody()
// dump(imageBytes)
// b64ImageBytes = codec.EncodeBase64(imageBytes)
//
// response, err = ai.Chat("分析这张图片", ai.imageBase64(b64ImageBytes))
//
//	if err != nil{
//	   die(err)
//	}
//
// println(response)
// ```
func WithImageBase64(b64 string) AIConfigOption {
	return func(config *AIConfig) {
		if strings.HasPrefix(b64, "data:image/") {
			for img := range imageutils.ExtractImage(b64) {
				b64 = img.Base64()
			}
		}

		raw, err := codec.DecodeBase64(b64)
		if err != nil {
			log.Warnf("decode error: %v", err)
			return
		}
		name, err := filetype.Image(raw)
		if err != nil {
			log.Warnf("input is not image: %v", err)
			return
		}

		var buf bytes.Buffer
		buf.WriteString("data:")
		buf.WriteString(name.MIME.Value)
		buf.WriteString(";")
		buf.WriteString("base64,")
		buf.WriteString(b64)
		config.Images = append(config.Images, &ImageDescription{
			Url: buf.String(),
		})
	}
}

// WithImageRaw 传入原始图片字节数据，用于图像识别场景。
//
// 参数：
// - raw([]byte): 图片的原始字节数据
//
// 返回值：
// - r1(aispec.AIConfigOption): AI 配置选项
//
// Example:
// ```go
// // 从网络获取图片并分析
// rsp, req, err = poc.Get("https://help-static-aliyun-doc.aliyuncs.com/assets/img/zh-CN/5929730761/p529185.jpg")
//
//	if err != nil{
//	   die(err)
//	}
//
// imageBytes = rsp.GetBody()
// dump(imageBytes)
//
// response, err = ai.Chat("分析这张图片", ai.imageRaw(imageBytes))
//
//	if err != nil{
//	   die(err)
//	}
//
// println(response)
// ```
func WithImageRaw(raw []byte) AIConfigOption {
	return func(config *AIConfig) {
		name, err := filetype.Image(raw)
		if err != nil {
			log.Warnf("input is not image: %v", err)
			return
		}

		var buf bytes.Buffer
		buf.WriteString("data:")
		buf.WriteString(name.MIME.Value)
		buf.WriteString(";")
		buf.WriteString("base64,")
		buf.WriteString(codec.EncodeBase64(raw))
		config.Images = append(config.Images, &ImageDescription{
			Url: buf.String(),
		})
	}
}

// 视频输入关键词: WithVideoUrl, WithVideoBase64, WithVideoRaw, omni 视频输入

// WithVideoUrl 传入视频 URL（http(s) 或 data:video/...;base64,...），用于 Qwen Omni 类模型。
// 关键词: ai.videoUrl, omni 视频 URL 输入
// 参数:
//   - u: 视频 URL 或 data URI
//
// 返回值:
//   - AI 配置选项
//
// Example:
// ```
// opt = ai.videoUrl("https://example.com/demo.mp4")
// println(opt)
// ```
func WithVideoUrl(u string) AIConfigOption {
	return func(config *AIConfig) {
		if u == "" {
			return
		}
		log.Infof("add video_url with: %v", utils.ShrinkString(u, 200))
		config.Videos = append(config.Videos, &VideoDescription{
			Url: u,
		})
	}
}

// WithVideoBase64 传入 Base64 编码的视频数据，自动包装为 data URI。
// 注意阿里云百炼 omni 模型的 base64 上限为 10MB，调用方需自行控制。
// omni 模型 video_url 的 base64 要求 data URI 不携带 mime type，
// 即 data:;base64,xxxx 形式。
// 关键词: ai.videoBase64, omni base64 视频输入
// 参数:
//   - b64: Base64 编码的视频数据（或 data URI）
//
// 返回值:
//   - AI 配置选项
//
// Example:
// ```
// opt = ai.videoBase64(codec.EncodeBase64(file.ReadFile("/tmp/demo.mp4")~))
// println(opt)
// ```
func WithVideoBase64(b64 string) AIConfigOption {
	return func(config *AIConfig) {
		if b64 == "" {
			return
		}
		// 已是 data URI 直接放进去
		if strings.HasPrefix(b64, "data:") {
			config.Videos = append(config.Videos, &VideoDescription{Url: b64})
			return
		}
		var buf bytes.Buffer
		buf.WriteString("data:;base64,")
		buf.WriteString(b64)
		config.Videos = append(config.Videos, &VideoDescription{Url: buf.String()})
	}
}

// WithVideoRaw 传入视频原始字节，自动 base64 包装为 data URI。
// omni 模型 video_url 的 base64 要求 data URI 不携带 mime type。
// 关键词: ai.videoRaw, omni 视频原始字节输入
// 参数:
//   - raw: 视频原始字节
//
// 返回值:
//   - AI 配置选项
//
// Example:
// ```
// opt = ai.videoRaw(file.ReadFile("/tmp/demo.mp4")~)
// println(opt)
// ```
func WithVideoRaw(raw []byte) AIConfigOption {
	return func(config *AIConfig) {
		if len(raw) == 0 {
			return
		}
		b64 := codec.EncodeBase64(raw)
		var buf bytes.Buffer
		buf.WriteString("data:;base64,")
		buf.WriteString(b64)
		config.Videos = append(config.Videos, &VideoDescription{Url: buf.String()})
	}
}

// WithNoHttps 禁用 HTTPS，使用 HTTP 协议进行通信。
//
// 参数：
// - b(bool): true 表示禁用 HTTPS
//
// 返回值：
// - r1(AIConfigOption): AI 配置选项
//
// Example:
// ```go
// // 本地测试环境使用 HTTP
// client = ai.OpenAI(
//
//	ai.apiKey("test-key"),
//	ai.baseURL("localhost:8080"),
//	ai.noHttps(true),
//
// )
// ```
func WithNoHttps(b bool) AIConfigOption {
	return func(c *AIConfig) {
		c.NoHttps = b
	}
}

// WithFunctionCallRetryTimes 设置函数调用失败时的重试次数。
//
// 参数：
// - times(int): 重试次数
//
// 返回值：
// - r1(aispec.AIConfigOption): AI 配置选项
//
// Example:
// ```go
//
//	funcs = {
//	   "searchVulnerability": func(keyword) {
//	      return {"result": sprintf("搜索漏洞: %s", keyword)}
//	    },
//	   "scanTarget": func(target, port) {
//	     return {"target": target, "port": port, "status": "scanning"}
//	  },
//	}
//
// // 设置重试 3 次
// result = ai.FunctionCall(
//
//	"扫描目标 127.0.0.1:8080",
//	funcs,
//	ai.funcCallRetryTimes(3),
//
// )~
// dump(result)
// ```
func WithFunctionCallRetryTimes(times int) AIConfigOption {
	return func(c *AIConfig) {
		c.FunctionCallRetryTimes = times
	}
}

// WithFunctionCallMode selects native arguments or JSON text for structured
// output. It does not alter ordinary Chat requests.
func WithFunctionCallMode(enable bool) AIConfigOption {
	return func(c *AIConfig) { c.FunctionCallMode = &enable }
}

func WithHTTPErrorHandler(h func(error)) AIConfigOption {
	return func(c *AIConfig) {
		c.HTTPErrorHandler = h
	}
}

// WithToolCallCallback 设置 tool_calls 回调函数，用于在 AI 响应中包含 tool_calls 时接管其处理逻辑。启用后，tool_calls 将不再以默认的占位标记形式输出，而是直接通过回调函数返回解析后的 ToolCall 对象。 目前只在项目内部测试脚本使用
// 参数：
// - cb(func([]*ToolCall)): 当 AI 响应中包含 tool_calls 时触发的回调函数
//
// 返回值：
// - r1(aispec.AIConfigOption): AI 配置选项
//
// Example:
// ```
// opt = ai.toolCallCallback(func(toolCalls) { dump(toolCalls) })
// println(opt)
// ```
func WithToolCallCallback(cb func([]*ToolCall)) AIConfigOption {
	return func(c *AIConfig) {
		c.ToolCallCallback = cb
	}
}

func WithFinishReasonCallback(cb func(string, []byte)) AIConfigOption {
	return func(c *AIConfig) {
		c.FinishReasonCallback = cb
	}
}

// WithToolCallArgumentsStreamHandler sets a handler that receives a reader
// streaming the incremental function_call arguments as raw bytes. When set,
// tool_call arguments flow through this handler in addition to being
// delivered via ToolCallCallback. Used by functioncall mode to unify the
// action parsing pipeline.
func WithToolCallArgumentsStreamHandler(h func(io.Reader)) AIConfigOption {
	return func(c *AIConfig) {
		c.ToolCallArgumentsStreamHandler = h
	}
}

// WithTools sets the available tools that the model may call
func WithTools(tools []Tool) AIConfigOption {
	return func(c *AIConfig) {
		c.Tools = tools
	}
}

// WithToolChoice controls which (if any) tool is called by the model
// Can be "none", "auto", "required", or a specific function: {"type": "function", "function": {"name": "my_function"}}
func WithToolChoice(choice any) AIConfigOption {
	return func(c *AIConfig) {
		c.ToolChoice = choice
	}
}

// WithModelInfoCallback 在选定模型并开始调用前触发的回调（导出名为 ai.modelInfoCallback）。
// 兼容 func(provider, model string)；新调用方可使用
// func(provider, model, thinkingLevel string) 获取最终思考强度。
// 参数:
//   - cb: 回调函数，参数为 (provider, model)
//
// 返回值:
//   - AI 配置选项
//
// Example:
// ```
// opt = ai.modelInfoCallback(func(provider, model) { println(provider, model) })
// println(opt)
// ```
func normalizeModelInfoCallback(cb any) ModelInfoCallback {
	// A typed-nil function is not a nil interface. Wrapping it would defer a
	// nil-function panic until the gateway actually selects a model.
	if value := reflect.ValueOf(cb); value.IsValid() && value.Kind() == reflect.Func && value.IsNil() {
		return nil
	}
	switch callback := cb.(type) {
	case nil:
		return nil
	case ModelInfoCallback:
		return callback
	case func(provider, model string):
		return func(provider, model string, _ ...string) {
			callback(provider, model)
		}
	case func(provider, model, thinkingLevel string):
		return func(provider, model string, thinkingLevels ...string) {
			thinkingLevel := ""
			if len(thinkingLevels) > 0 {
				thinkingLevel = thinkingLevels[0]
			}
			callback(provider, model, thinkingLevel)
		}
	case func(provider, model string, thinkingLevel ...string):
		return ModelInfoCallback(callback)
	default:
		// Named legacy two-argument function types were accepted by the old
		// strongly typed option. Convert only that exact signature.
		legacyType := reflect.TypeOf((func(string, string))(nil))
		if value := reflect.ValueOf(cb); value.IsValid() && value.Type().ConvertibleTo(legacyType) {
			legacy := value.Convert(legacyType).Interface().(func(string, string))
			return func(provider, model string, _ ...string) {
				legacy(provider, model)
			}
		}
		log.Warnf("unsupported model info callback type: %T", cb)
		return nil
	}
}

func WithModelInfoCallback(cb any) AIConfigOption {
	return func(c *AIConfig) {
		c.ModelInfoCallback = normalizeModelInfoCallback(cb)
	}
}

// WithModelInfoConfirmCallback 在模型调用成功确认后触发的回调（导出名为 ai.modelInfoConfirmCallback）。
// 同时兼容二参数和包含 thinkingLevel 的三参数函数。
// 参数:
//   - cb: 回调函数，参数为 (provider, model)
//
// 返回值:
//   - AI 配置选项
//
// Example:
// ```
// opt = ai.modelInfoConfirmCallback(func(provider, model) { println(provider, model) })
// println(opt)
// ```
func WithModelInfoConfirmCallback(cb any) AIConfigOption {
	return func(c *AIConfig) {
		c.ModelInfoConfirmCallback = normalizeModelInfoCallback(cb)
	}
}

// WithRawHTTPResponseCallback 注册原始 HTTP 响应回调，可获取响应头与响应体预览（导出名为 ai.rawHTTPResponseCallback）
// 参数:
//   - cb: 回调函数，参数为 (headerBytes, bodyPreview)
//
// 返回值:
//   - AI 配置选项
//
// Example:
// ```
// opt = ai.rawHTTPResponseCallback(func(header, body) { println(string(header)) })
// println(opt)
// ```
func WithRawHTTPResponseCallback(cb func(headerBytes []byte, bodyPreview []byte)) AIConfigOption {
	return func(c *AIConfig) {
		c.RawHTTPResponseCallback = cb
	}
}

// WithRawHTTPResponseHeaderCallback 注册原始 HTTP 响应头回调（导出名为 ai.rawHTTPResponseHeaderCallback）
// 参数:
//   - cb: 响应头回调函数
//
// 返回值:
//   - AI 配置选项
//
// Example:
// ```
// opt = ai.rawHTTPResponseHeaderCallback(func(header) { dump(header) })
// println(opt)
// ```
func WithRawHTTPResponseHeaderCallback(cb RawHTTPResponseHeaderCallback) AIConfigOption {
	return func(c *AIConfig) {
		c.RawHTTPResponseHeaderCallback = cb
	}
}

// WithRawHTTPRequestResponseCallback 注册原始 HTTP 请求/响应回调（导出名为 ai.rawHTTPRequestResponseCallback）
// 参数:
//   - cb: 请求/响应回调函数
//
// 返回值:
//   - AI 配置选项
//
// Example:
// ```
// opt = ai.rawHTTPRequestResponseCallback(func(req, rsp) { dump(req, rsp) })
// println(opt)
// ```
func WithRawHTTPRequestResponseCallback(cb RawHTTPRequestResponseCallback) AIConfigOption {
	return func(c *AIConfig) {
		c.RawHTTPRequestResponseCallback = cb
	}
}

// WithUsageCallback registers a callback that receives the final token usage
// (prompt/completion/total) parsed from the streaming response. Useful for
// downstream cost accounting. The callback may receive nil if the upstream
// did not surface a usage block.
//
// 关键词: AIConfig WithUsageCallback, 视频蒸馏 token 用量回调
// 参数:
//   - cb: 回调函数，参数为本次对话的 token 用量信息（可能为 nil）
//
// 返回值:
//   - AI 配置选项
//
// Example:
// ```
// opt = ai.usageCallback(func(usage) { dump(usage) })
// println(opt)
// ```
func WithUsageCallback(cb func(*ChatUsage)) AIConfigOption {
	return func(c *AIConfig) {
		c.UsageCallback = cb
	}
}

// WithRawMessages 让上层把客户端原始的 messages 数组完整透传到上游 LLM，
// 不再被 gateway 拍平为单条 user 消息。
//
// 行为：当 RawMessages 非空时，gateway 的 Chat(s) 会把它带入
// ChatBaseContext.RawMessages，chatBaseChatCompletions 跳过单 user 包装，
// 以 RawMessages 为请求 messages 的基础；gateway 注入的图片/视频 URL
// 会并入最后一条 user。
//
// 主要使用场景: aibalance 等中转层希望保留客户端 messages 的 role 顺序与
// content 结构，最大化上游隐式缓存的前缀命中率。
//
// 关键词: WithRawMessages, messages 完整透传, 隐式缓存前缀稳定
// 参数:
//   - msgs: 原始 messages 数组（保留 role 顺序与 content 结构）
//
// 返回值:
//   - AI 配置选项
//
// Example:
// ```
// // msgs 为客户端原始消息列表（示意性示例）
// opt = ai.rawMessages(msgs)
// println(opt)
// ```
func WithRawMessages(msgs []ChatDetail) AIConfigOption {
	return func(c *AIConfig) {
		c.RawMessages = msgs
	}
}

// WithModelRequestStatus reports provider queue/recovery state without emitting model text.
func WithModelRequestStatus(cb func(string)) AIConfigOption {
	return func(c *AIConfig) { c.ModelRequestStatus = cb }
}
