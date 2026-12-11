package yaklib

import (
	"fmt"
	"strings"
	"sync"

	"github.com/yaklang/secvec"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/secvectag"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

// 本文件把 github.com/yaklang/secvec 的载荷 / 文档 / HTTP 流量分析能力暴露为 Yak 脚本标准库 `secvec.*`。
//
// 设计目标：
//   - 所有"载荷类"入参同时接受 string 与 []byte，Yak 脚本调用者不需要关心类型转换；
//   - 只读分析（Analyze* / Embed / Similarity / ClusterPayloads）与写回（ApplyToHTTPFlow）严格分离；
//   - 默认零分配快路径（AnalyzePayloadFast / TagHTTP 的默认 balanced 模式）可直接用于 MITM
//     hijackSaveHTTPFlow / mirrorHTTPFlow 这类热加载钩子。

// ---------------------------------------------------------------------------
// options
// ---------------------------------------------------------------------------

// secvecYakOptions is the shared option bag of every secvec.* entry point.
//
// A single bag keeps the Yak surface small: the same `secvec.mode/mode` style
// options can be passed to TagHTTP, TagHTTPFlow, AnalyzeHTTP, AnalyzeDocument
// and ClusterPayloads, and irrelevant ones are simply ignored by the callee.
type secvecYakOptions struct {
	cfg       secvectag.Config
	profile   secvec.SensitivityProfile
	topN      int
	threshold float32
	clientIP  string
	latencyMs float64

	err error
}

// secvecYakOpt is an option applied to secvecYakOptions.
type secvecYakOpt func(*secvecYakOptions)

func newSecvecYakOptions(opts []secvecYakOpt) (*secvecYakOptions, error) {
	o := &secvecYakOptions{
		cfg:       secvectag.DefaultConfig(),
		profile:   secvec.SensitivityBalanced,
		topN:      secvectag.DefaultDocumentTopN,
		threshold: secvec.DefaultClusterConfig(secvec.SpacePayload).SimilarityThreshold,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(o)
		}
	}
	if o.err != nil {
		return nil, o.err
	}
	return o, nil
}

// secvecTierRank orders the calibrated triage tiers; unknown tiers are rejected
// by the option constructors so a typo never silently weakens the tagger.
var secvecTierRank = map[string]int{
	secvec.TierBenign:   0,
	secvec.TierLowNoise: 1,
	secvec.TierReview:   2,
	secvec.TierHigh:     3,
	secvec.TierCritical: 4,
}

// mode 设置流量打标的成本/精度档位，取值为 "fast"、"balanced"（默认）或 "full"
// 在 yak 中通过 secvec.mode 调用，可传给 secvec.TagHTTP / secvec.TagHTTPFlow / secvec.ApplyToHTTPFlow
// 参数:
//   - mode: "fast" 只走零分配快路径；"balanced" 命中后补中文解释并扫描长请求正文；"full" 额外产出 128d SQ8 向量与 MITRE ATT&CK 归因
//
// 返回值:
//   - 一个 secvec.TagHTTP 等函数可接收的配置选项
//
// Example:
// ```
// // 最高吞吐：只做零分配分诊，不产出解释
// res = secvec.TagHTTP(req, resp, secvec.mode("fast"))~
// ```
func secvecOptWithMode(mode string) secvecYakOpt {
	return func(o *secvecYakOptions) {
		switch strings.ToLower(strings.TrimSpace(mode)) {
		case "fast":
			o.cfg.Mode = secvectag.ModeFast
		case "", "balanced":
			o.cfg.Mode = secvectag.ModeBalanced
		case "full":
			o.cfg.Mode = secvectag.ModeFull
		default:
			o.err = fmt.Errorf("secvec: invalid mode %q (want fast|balanced|full)", mode)
		}
	}
}

// minTier 设置允许产出攻击标签的最低风险水位（默认 "T2_Review"）
// 在 yak 中通过 secvec.minTier 调用
// 参数:
//   - tier: "T0_Benign"、"T1_LowNoise"、"T2_Review"、"T3_High"、"T4_Critical" 之一
//
// 返回值:
//   - 一个流量打标函数可接收的配置选项
//
// Example:
// ```
// // 只关注高置信度命中
// res = secvec.TagHTTP(req, resp, secvec.minTier("T3_High"))~
// ```
func secvecOptWithMinTier(tier string) secvecYakOpt {
	return func(o *secvecYakOptions) {
		tier = strings.TrimSpace(tier)
		if _, ok := secvecTierRank[tier]; !ok {
			o.err = fmt.Errorf("secvec: invalid minTier %q (want T0_Benign..T4_Critical)", tier)
			return
		}
		o.cfg.MinAttackTier = tier
	}
}

// includeRoleTags 设置是否额外产出非攻击的业务角色标签（secvec:req:login/admin/upload/export/rpc 等）
// 在 yak 中通过 secvec.includeRoleTags 调用
// 参数:
//   - b: 是否产出业务角色标签，默认 false
//
// 返回值:
//   - 一个流量打标函数可接收的配置选项
//
// Example:
// ```
// res = secvec.TagHTTP(req, resp, secvec.includeRoleTags(true))~
// ```
func secvecOptWithIncludeRoleTags(b bool) secvecYakOpt {
	return func(o *secvecYakOptions) { o.cfg.IncludeRoleTags = b }
}

// includeColorTags 设置 T4_Critical 命中时是否追加 Yakit 颜色标签（YAKIT_COLOR_RED）
// 在 yak 中通过 secvec.includeColorTags 调用
// 参数:
//   - b: 是否追加颜色标签，默认 false（避免覆盖用户已有颜色）
//
// 返回值:
//   - 一个流量打标函数可接收的配置选项
//
// Example:
// ```
// res = secvec.ApplyToHTTPFlow(flow, secvec.includeColorTags(true))~
// ```
func secvecOptWithIncludeColorTags(b bool) secvecYakOpt {
	return func(o *secvecYakOptions) { o.cfg.IncludeColorTags = b }
}

// enableLongDoc 设置是否对 4KB~64KB 的长请求正文做零截断定位扫描（默认开启）
// 在 yak 中通过 secvec.enableLongDoc 调用
// 参数:
//   - b: 是否扫描长请求正文
//
// 返回值:
//   - 一个流量打标函数可接收的配置选项
//
// Example:
// ```
// res = secvec.TagHTTP(req, resp, secvec.enableLongDoc(false))~
// ```
func secvecOptWithEnableLongDoc(b bool) secvecYakOpt {
	return func(o *secvecYakOptions) { o.cfg.EnableLongDocScan = b }
}

// enableRespLongDoc 设置是否对长响应正文也做零截断定位扫描（默认关闭，成本较高）
// 在 yak 中通过 secvec.enableRespLongDoc 调用
// 参数:
//   - b: 是否扫描长响应正文，离线审计场景可开启以提升召回
//
// 返回值:
//   - 一个流量打标函数可接收的配置选项
//
// Example:
// ```
// res = secvec.TagHTTP(req, resp, secvec.enableRespLongDoc(true))~
// ```
func secvecOptWithEnableRespLongDoc(b bool) secvecYakOpt {
	return func(o *secvecYakOptions) { o.cfg.EnableRespLongDocScan = b }
}

// enableEdgeGuard 设置是否启用按客户端 IP 的 EdgeGuard 短路（高密炸弹/洪泛/跨 CWE 扫网）
// 在 yak 中通过 secvec.enableEdgeGuard 调用
// 参数:
//   - b: 是否启用 EdgeGuard，默认 false
//
// 返回值:
//   - 一个流量打标函数可接收的配置选项
//
// Example:
// ```
// res = secvec.TagHTTP(req, resp, secvec.enableEdgeGuard(true), secvec.clientIP("10.0.0.9"))~
// ```
func secvecOptWithEnableEdgeGuard(b bool) secvecYakOpt {
	return func(o *secvecYakOptions) { o.cfg.EnableEdgeGuard = b }
}

// clientIP 为本次打标指定客户端 IP，配合 secvec.enableEdgeGuard 做按 IP 的隔离短路
// 在 yak 中通过 secvec.clientIP 调用
// 参数:
//   - ip: 客户端 IP 字符串
//
// 返回值:
//   - 一个流量打标函数可接收的配置选项
//
// Example:
// ```
// res = secvec.TagHTTP(req, resp, secvec.clientIP("203.0.113.7"))~
// ```
func secvecOptWithClientIP(ip string) secvecYakOpt {
	return func(o *secvecYakOptions) { o.clientIP = strings.TrimSpace(ip) }
}

// latencyMs 为本次打标指定请求往返延迟（毫秒），参与双向态势判定
// 在 yak 中通过 secvec.latencyMs 调用
// 参数:
//   - ms: 延迟毫秒数，必须为非负值
//
// 返回值:
//   - 一个流量打标函数可接收的配置选项
//
// Example:
// ```
// res = secvec.TagHTTP(req, resp, secvec.latencyMs(12.5))~
// ```
func secvecOptWithLatencyMs(ms float64) secvecYakOpt {
	return func(o *secvecYakOptions) {
		if ms < 0 {
			o.err = fmt.Errorf("secvec: latencyMs must be >= 0, got %v", ms)
			return
		}
		o.latencyMs = ms
	}
}

// profile 设置文档分析灵敏度，取值为 "balanced"（默认）、"strict" 或 "code"
// 在 yak 中通过 secvec.profile 调用，用于 secvec.AnalyzeDocument
// 参数:
//   - p: "balanced" 平衡（抑制 min.js/源码/文章内围栏示例）；"strict" 高告警（围栏内攻击链也报）；"code" 代码/富文本/RAG 场景（更强源码与文章抑制）
//
// 返回值:
//   - 一个文档分析函数可接收的配置选项
//
// Example:
// ```
// rep = secvec.AnalyzeDocument(body, secvec.profile("strict"))~
// ```
func secvecOptWithProfile(p string) secvecYakOpt {
	return func(o *secvecYakOptions) {
		switch strings.ToLower(strings.TrimSpace(p)) {
		case "", "balanced":
			o.profile = secvec.SensitivityBalanced
		case "strict":
			o.profile = secvec.SensitivityStrict
		case "code":
			o.profile = secvec.SensitivityCodeAndDocSafe
		default:
			o.err = fmt.Errorf("secvec: invalid profile %q (want balanced|strict|code)", p)
		}
	}
}

// topN 设置文档分析最多返回多少个本地化片段（默认 3）
// 在 yak 中通过 secvec.topN 调用
// 参数:
//   - n: 片段数量上限，必须大于 0
//
// 返回值:
//   - 一个文档分析函数可接收的配置选项
//
// Example:
// ```
// rep = secvec.AnalyzeDocument(body, secvec.topN(5))~
// ```
func secvecOptWithTopN(n int) secvecYakOpt {
	return func(o *secvecYakOptions) {
		if n <= 0 {
			o.err = fmt.Errorf("secvec: topN must be > 0, got %d", n)
			return
		}
		o.topN = n
	}
}

// similarityThreshold 设置载荷聚类的余弦相似度阈值（默认 0.78），越大簇越紧
// 在 yak 中通过 secvec.similarityThreshold 调用，用于 secvec.ClusterPayloads
// 参数:
//   - v: 相似度阈值，取值范围 (0, 1]
//
// 返回值:
//   - 一个聚类函数可接收的配置选项
//
// Example:
// ```
// rep = secvec.ClusterPayloads(payloads, secvec.similarityThreshold(0.85))~
// ```
func secvecOptWithSimilarityThreshold(v float64) secvecYakOpt {
	return func(o *secvecYakOptions) {
		if v <= 0 || v > 1 {
			o.err = fmt.Errorf("secvec: similarityThreshold must be in (0,1], got %v", v)
			return
		}
		o.threshold = float32(v)
	}
}

// ---------------------------------------------------------------------------
// shared state
// ---------------------------------------------------------------------------

var (
	secvecEngineOnce sync.Once
	secvecEngineInst *secvec.Engine
	secvecEngineErr  error

	secvecTaggerCacheMu  sync.Mutex
	secvecTaggerCache    = make(map[secvectag.Config]*secvectag.Tagger)
	secvecTaggerCacheMax = 16
)

// secvecEngine returns the process wide multi-tier secvec engine.
func secvecEngine() (*secvec.Engine, error) {
	secvecEngineOnce.Do(func() {
		secvecEngineInst, secvecEngineErr = secvec.NewDefaultEngine()
	})
	return secvecEngineInst, secvecEngineErr
}

// secvecTaggerFor returns a (cached) tagger for cfg. The default configuration is
// routed to secvectag.DefaultTagger() so that secvec.AddAllowlist / ClearAllowlist
// and the yakit auto-tag hook all share one model snapshot.
func secvecTaggerFor(cfg secvectag.Config) (*secvectag.Tagger, error) {
	if cfg == secvectag.DefaultConfig() {
		return secvectag.DefaultTagger()
	}
	secvecTaggerCacheMu.Lock()
	defer secvecTaggerCacheMu.Unlock()
	if tagger, ok := secvecTaggerCache[cfg]; ok && tagger != nil {
		return tagger, nil
	}
	tagger, err := secvectag.NewTagger(cfg)
	if err != nil {
		return nil, err
	}
	if len(secvecTaggerCache) >= secvecTaggerCacheMax {
		secvecTaggerCache = make(map[secvectag.Config]*secvectag.Tagger)
	}
	secvecTaggerCache[cfg] = tagger
	return tagger, nil
}

// ---------------------------------------------------------------------------
// input coercion
// ---------------------------------------------------------------------------

// secvecYakBytes coerces a Yak value into the raw bytes secvec embeds. string and
// []byte are passed through without copying semantics changes; numbers, bools and
// anything else fall back to their string form so scripts never have to cast.
func secvecYakBytes(v interface{}) []byte {
	switch ret := v.(type) {
	case nil:
		return nil
	case []byte:
		return ret
	case string:
		return []byte(ret)
	case fmt.Stringer:
		return []byte(ret.String())
	default:
		return []byte(utils.InterfaceToString(v))
	}
}

// secvecYakFloatVector recognizes a numeric Yak array / Go float slice.
func secvecYakFloatVector(v interface{}) ([]float32, bool) {
	switch ret := v.(type) {
	case []float32:
		return ret, true
	case []float64:
		out := make([]float32, len(ret))
		for i, f := range ret {
			out[i] = float32(f)
		}
		return out, true
	case [secvec.DimPVec]float32:
		return ret[:], true
	case [secvec.DimPVec2x]float32:
		return ret[:], true
	case []interface{}:
		if len(ret) == 0 {
			return nil, false
		}
		out := make([]float32, len(ret))
		for i, item := range ret {
			f, ok := secvecYakFloat(item)
			if !ok {
				return nil, false
			}
			out[i] = f
		}
		return out, true
	}
	return nil, false
}

// secvecYakFloat strictly converts a scalar Yak value into float32. Unlike
// utils.InterfaceToFloat64 it rejects non-numeric values so that a plain
// payload string is never mistaken for a vector.
func secvecYakFloat(v interface{}) (float32, bool) {
	switch ret := v.(type) {
	case float32:
		return ret, true
	case float64:
		return float32(ret), true
	case int:
		return float32(ret), true
	case int8:
		return float32(ret), true
	case int16:
		return float32(ret), true
	case int32:
		return float32(ret), true
	case int64:
		return float32(ret), true
	case uint:
		return float32(ret), true
	case uint8:
		return float32(ret), true
	case uint16:
		return float32(ret), true
	case uint32:
		return float32(ret), true
	case uint64:
		return float32(ret), true
	}
	return 0, false
}

// secvecYakEmbedDim embeds a payload into a 64d or 128d vector.
func secvecYakEmbedDim(raw []byte, dim int) []float32 {
	if dim == secvec.DimPVec {
		v := secvec.EmbedPayload(raw)
		return v[:]
	}
	v := secvec.EmbedPayload2x(raw)
	return v[:]
}

// secvecYakCosine computes the tier-local normalized cosine similarity that
// secvec itself uses (64d blocks are normalised independently).
func secvecYakCosine(a, b []float32) float32 {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	if n == 0 {
		return 0
	}
	if n == secvec.DimPVec {
		var va, vb secvec.PVec
		copy(va[:], a[:n])
		copy(vb[:], b[:n])
		return secvec.Cosine(va, vb)
	}
	ua := make([]float32, n)
	ub := make([]float32, n)
	secvec.TierUnitInto(ua, a[:n])
	secvec.TierUnitInto(ub, b[:n])
	// TierUnitInto normalises every 64d block independently, so the raw dot
	// product of an n-dim vector with itself is the block count; averaging keeps
	// the public similarity in [-1, 1] and gives identical vectors exactly 1.0.
	blocks := (n + secvec.DimPVec - 1) / secvec.DimPVec
	if blocks < 1 {
		blocks = 1
	}
	return secvec.DotSlice(ua, ub) / float32(blocks)
}

// ---------------------------------------------------------------------------
// payload / document analysis
// ---------------------------------------------------------------------------

// AnalyzePayload 对单个载荷做完整 128d 分析，返回类别、中文名、CWE、水位、置信度、可信度、
// 中文白盒解释与 TopDrivers；当命中达到 T3_High 及以上时会自动补充 MITRE ATT&CK 归因
// 在 yak 中通过 secvec.AnalyzePayload 调用
// 参数:
//   - payload: 待分析载荷，支持 string 与 []byte
//
// 返回值:
//   - 载荷分析结果（secvec.Prediction），含 label/cn_name/cwe/tier/confidence/credibility/explanation_cn/top_drivers 等字段
//   - 错误信息，成功时为 nil
//
// Example:
// ```
// pred, err = secvec.AnalyzePayload("1 union select username, password from users")
// assert err == nil, "analyze payload should succeed"
// assert pred.is_attack, "sql injection payload should be flagged"
// println(pred.cwe, pred.cn_name, pred.tier)
// ```
func AnalyzePayload(payload interface{}) (*secvec.Prediction, error) {
	vec := secvec.EmbedPayload2x(secvecYakBytes(payload))
	return secvecAnalyzeVec2x(vec)
}

// AnalyzePayloadFast 对单个载荷做零分配极速分诊（不产出中文解释与 TopDrivers）
// 在 yak 中通过 secvec.AnalyzePayloadFast 调用
// 参数:
//   - payload: 待分析载荷，支持 string 与 []byte
//
// 返回值:
//   - 载荷分诊结果（secvec.Prediction）
//   - 错误信息，成功时为 nil
//
// Example:
// ```
// pred, err = secvec.AnalyzePayloadFast("<script>alert(document.cookie)</script>")
// assert err == nil, "fast triage should succeed"
// assert pred.is_attack, "xss payload should be flagged"
// ```
func AnalyzePayloadFast(payload interface{}) (*secvec.Prediction, error) {
	model, err := secvec.DefaultPayloadModel()
	if err != nil {
		return nil, fmt.Errorf("secvec: load payload model: %w", err)
	}
	pred := model.PredictFast2x(secvec.EmbedPayload2x(secvecYakBytes(payload)))
	return &pred, nil
}

// secvecAnalyzeVec2x runs the full 128d prediction and enriches ATT&CK for
// high-confidence attack verdicts.
func secvecAnalyzeVec2x(vec secvec.PVec2x) (*secvec.Prediction, error) {
	model, err := secvec.DefaultPayloadModel()
	if err != nil {
		return nil, fmt.Errorf("secvec: load payload model: %w", err)
	}
	pred := model.Predict2x(vec)
	if pred.IsAttack && !pred.IsOOD && secvecTierRank[pred.TriageTier()] >= secvecTierRank[secvec.TierHigh] {
		pred.EnrichATTACK()
	}
	return &pred, nil
}

// AnalyzeDocument 对长正文/大文档做零截断定位分析，返回体裁判定、聚合向量与精确
// [byte_start, byte_end) 本地化命中片段，藏在正文中尾部的注入不会被截断窗口丢掉
// 在 yak 中通过 secvec.AnalyzeDocument 调用，可配合 secvec.profile 与 secvec.topN 使用
// 参数:
//   - body: 待分析正文，支持 string 与 []byte
//   - opts: 可选项，如 secvec.profile("balanced"|"strict"|"code")、secvec.topN(3)
//
// 返回值:
//   - 文档分析报告（secvec.DocumentReport），含 dominant_genre/high_density_bomb/findings 等字段
//   - 错误信息，成功时为 nil
//
// Example:
// ```
// body = "普通正文..." + "\n1' UNION SELECT username, password FROM users\n" + "更多正文..."
// rep, err = secvec.AnalyzeDocument(body, secvec.profile("balanced"), secvec.topN(3))
// assert err == nil, "document analysis should succeed"
// println(rep.dominant_genre, len(rep.findings))
// ```
func AnalyzeDocument(body interface{}, opts ...secvecYakOpt) (*secvec.DocumentReport, error) {
	o, err := newSecvecYakOptions(opts)
	if err != nil {
		return nil, err
	}
	rep := secvec.AnalyzeDocumentTopN(secvecYakBytes(body), o.profile, o.topN)
	return &rep, nil
}

// Embed 返回载荷的 64d 核心安全向量，可用于本地聚类、检索或相似度计算
// 在 yak 中通过 secvec.Embed 调用
// 参数:
//   - payload: 待向量化载荷，支持 string 与 []byte
//
// 返回值:
//   - 长度为 64 的 float 向量
//
// Example:
// ```
// vec = secvec.Embed("1 union select password from users")
// println(len(vec))
// ```
func Embed(payload interface{}) []float32 {
	vec := secvec.EmbedPayload(secvecYakBytes(payload))
	return vec[:]
}

// Embed2x 返回载荷的 128d 扩展安全向量（含 HTTP 上下文维度预留），可用于本地聚类与检索
// 在 yak 中通过 secvec.Embed2x 调用
// 参数:
//   - payload: 待向量化载荷，支持 string 与 []byte
//
// 返回值:
//   - 长度为 128 的 float 向量
//
// Example:
// ```
// vec = secvec.Embed2x("<script>alert(1)</script>")
// println(len(vec))
// ```
func Embed2x(payload interface{}) []float32 {
	vec := secvec.EmbedPayload2x(secvecYakBytes(payload))
	return vec[:]
}

// Similarity 计算两个载荷（或两个向量）之间的 128d 余弦相似度，取值范围 [-1, 1]
// 入参可以是原始 string/[]byte（自动嵌入为 128d 向量），也可以是 secvec.Embed/Embed2x 返回的向量；
// 一侧是向量时另一侧会按同样的维度嵌入，便于"载荷 vs 原型向量"的比对
// 在 yak 中通过 secvec.Similarity 调用
// 参数:
//   - a: 载荷（string/[]byte）或 float 向量
//   - b: 载荷（string/[]byte）或 float 向量
//
// 返回值:
//   - 余弦相似度，范围 [-1, 1]
//
// Example:
// ```
// s = secvec.Similarity("1 union select password from users", "1 union select password from admin")
// assert s > 0.8, "two union-select payloads should be very similar"
// ```
func Similarity(a, b interface{}) float32 {
	va, okA := secvecYakFloatVector(a)
	vb, okB := secvecYakFloatVector(b)
	switch {
	case okA && okB:
		return secvecYakCosine(va, vb)
	case okA:
		return secvecYakCosine(va, secvecYakEmbedDim(secvecYakBytes(b), len(va)))
	case okB:
		return secvecYakCosine(secvecYakEmbedDim(secvecYakBytes(a), len(vb)), vb)
	default:
		return secvecYakCosine(
			secvecYakEmbedDim(secvecYakBytes(a), secvec.DimPVec2x),
			secvecYakEmbedDim(secvecYakBytes(b), secvec.DimPVec2x),
		)
	}
}

// ---------------------------------------------------------------------------
// HTTP traffic analysis & tagging
// ---------------------------------------------------------------------------

// AnalyzeHTTP 对一对原始 HTTP 请求/响应报文做完整全栈分析：参数级命中、请求/响应/双向态势
// 以及攻击源画像（Attacker：角色、CWE、是否利用成功、触发证据）
// 在 yak 中通过 secvec.AnalyzeHTTP 调用，可配合 secvec.latencyMs 使用
// 参数:
//   - rawReq: 原始 HTTP 请求报文，支持 string 与 []byte
//   - rawResp: 原始 HTTP 响应报文，支持 string 与 []byte
//   - opts: 可选项，如 secvec.latencyMs(12)
//
// 返回值:
//   - 全栈流量分析报告（secvec.FlowAnalysisReport）
//   - 错误信息，成功时为 nil
//
// Example:
// ```
// req = "GET /api/user?id=1 union select password from users HTTP/1.1\r\nHost: a.com\r\n\r\n"
// resp = "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n\r\n[]"
// rep, err = secvec.AnalyzeHTTP(req, resp)
// assert err == nil, "http analysis should succeed"
// println(rep.top_payload.label, rep.attacker.role_cn)
// ```
func AnalyzeHTTP(rawReq, rawResp interface{}, opts ...secvecYakOpt) (*secvec.FlowAnalysisReport, error) {
	o, err := newSecvecYakOptions(opts)
	if err != nil {
		return nil, err
	}
	engine, err := secvecEngine()
	if err != nil {
		return nil, fmt.Errorf("secvec: load engine: %w", err)
	}
	rep := engine.AnalyzeHTTP(secvecYakBytes(rawReq), secvecYakBytes(rawResp), secvec.FlowMeta{LatencyMs: o.latencyMs})
	return &rep, nil
}

// TagHTTP 对一对原始 HTTP 报文快速打标，返回去重且确定性排序的 `secvec:` 标签、
// 是否攻击、最高水位、主命中类别/CWE、命中参数摘要与中文解释
// 在 yak 中通过 secvec.TagHTTP 调用，可配合 secvec.mode/minTier/includeRoleTags/
// includeColorTags/enableLongDoc/enableRespLongDoc/enableEdgeGuard/clientIP/latencyMs 使用
// 参数:
//   - rawReq: 原始 HTTP 请求报文，支持 string 与 []byte
//   - rawResp: 原始 HTTP 响应报文，支持 string 与 []byte
//   - opts: 可选项，见上文
//
// 返回值:
//   - 打标结果（secvectag.TagResult），tags 可直接写入 flow.tags
//   - 错误信息，成功时为 nil
//
// Example:
// ```
// req = "POST /ping HTTP/1.1\r\nHost: a.com\r\nContent-Type: application/x-www-form-urlencoded\r\n\r\nhost=127.0.0.1;cat+/etc/passwd"
// resp = "HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\n\r\nroot:x:0:0:root:/root:/bin/bash"
// res, err = secvec.TagHTTP(req, resp, secvec.mode("balanced"))
// assert err == nil, "tag http should succeed"
// assert res.is_attack, "command injection should be flagged"
// println(res.tags)
// ```
func TagHTTP(rawReq, rawResp interface{}, opts ...secvecYakOpt) (*secvectag.TagResult, error) {
	o, err := newSecvecYakOptions(opts)
	if err != nil {
		return nil, err
	}
	tagger, err := secvecTaggerFor(o.cfg)
	if err != nil {
		return nil, fmt.Errorf("secvec: build tagger: %w", err)
	}
	res := tagger.TagRawHTTP(secvecYakBytes(rawReq), secvecYakBytes(rawResp), o.clientIP, o.latencyMs)
	return &res, nil
}

// TagHTTPFlow 只读分析 *schema.HTTPFlow 并返回打标结果，不会修改 flow
// 在 yak 中通过 secvec.TagHTTPFlow 调用
// 参数:
//   - flow: 待分析的 HTTPFlow 对象
//   - opts: 可选项，见 secvec.TagHTTP
//
// 返回值:
//   - 打标结果（secvectag.TagResult）
//   - 错误信息，成功时为 nil
//
// Example:
// ```
// res, err = secvec.TagHTTPFlow(flow, secvec.mode("balanced"))
// assert err == nil, "tag flow should succeed"
// println(res.tags)
// ```
func TagHTTPFlow(flow *schema.HTTPFlow, opts ...secvecYakOpt) (*secvectag.TagResult, error) {
	return secvecTagHTTPFlow(flow, false, opts)
}

// ApplyToHTTPFlow 分析 *schema.HTTPFlow 并把 `secvec:` 标签通过 flow.AddTag 直接写入该 flow，
// 适合在 MITM hijackSaveHTTPFlow / mirrorHTTPFlow 等热加载钩子里直接使用
// 在 yak 中通过 secvec.ApplyToHTTPFlow 调用
// 参数:
//   - flow: 待分析的 HTTPFlow 对象
//   - opts: 可选项，见 secvec.TagHTTP
//
// 返回值:
//   - 打标结果（secvectag.TagResult）
//   - 错误信息，成功时为 nil
//
// Example:
// ```
// res, err = secvec.ApplyToHTTPFlow(flow)
// assert err == nil, "apply tags should succeed"
// println(res.tags, flow.tags)
// ```
func ApplyToHTTPFlow(flow *schema.HTTPFlow, opts ...secvecYakOpt) (*secvectag.TagResult, error) {
	return secvecTagHTTPFlow(flow, true, opts)
}

func secvecTagHTTPFlow(flow *schema.HTTPFlow, apply bool, opts []secvecYakOpt) (*secvectag.TagResult, error) {
	o, err := newSecvecYakOptions(opts)
	if err != nil {
		return nil, err
	}
	tagger, err := secvecTaggerFor(o.cfg)
	if err != nil {
		return nil, fmt.Errorf("secvec: build tagger: %w", err)
	}
	if flow == nil {
		res := tagger.TagRawHTTP(nil, nil, "", 0)
		return &res, nil
	}
	var res secvectag.TagResult
	if o.clientIP == "" && o.latencyMs == 0 {
		if apply {
			res = tagger.ApplyToHTTPFlow(flow)
		} else {
			res = tagger.TagHTTPFlow(flow)
		}
		return &res, nil
	}
	clientIP := o.clientIP
	if clientIP == "" {
		clientIP = strings.TrimSpace(flow.IPAddress)
		if clientIP == "" {
			clientIP = secvecHostFromRemoteAddr(flow.RemoteAddr)
		}
	}
	res = tagger.TagRawHTTP(
		utils.UnsafeStringToBytes(flow.GetRequest()),
		utils.UnsafeStringToBytes(flow.GetResponse()),
		clientIP, o.latencyMs,
	)
	if apply && len(res.Tags) > 0 {
		flow.AddTag(res.Tags...)
	}
	return &res, nil
}

// secvecHostFromRemoteAddr strips the port from a "host:port" remote address.
func secvecHostFromRemoteAddr(remoteAddr string) string {
	remoteAddr = strings.TrimSpace(remoteAddr)
	if remoteAddr == "" {
		return ""
	}
	if idx := strings.LastIndex(remoteAddr, ":"); idx > 0 {
		host := remoteAddr[:idx]
		return strings.Trim(host, "[]")
	}
	return strings.Trim(remoteAddr, "[]")
}

// ---------------------------------------------------------------------------
// clustering
// ---------------------------------------------------------------------------

// ClusterPayloads 对一批载荷做无监督自动聚类打标（128d Canopy + 球面 KMeans），
// 返回每簇的成员下标、聚合度、中心向量、建议标签与新颖簇标记
// 在 yak 中通过 secvec.ClusterPayloads 调用，可配合 secvec.similarityThreshold 使用
// 参数:
//   - payloads: 载荷列表（字符串数组）
//   - opts: 可选项，如 secvec.similarityThreshold(0.78)
//
// 返回值:
//   - 聚类报告（secvec.ClusterReport）
//   - 错误信息，成功时为 nil
//
// Example:
// ```
// payloads = ["1 union select password from users", "1 union select password from admin", "hello world"]
// rep, err = secvec.ClusterPayloads(payloads, secvec.similarityThreshold(0.8))
// assert err == nil, "clustering should succeed"
// println(len(rep.clusters))
// ```
func ClusterPayloads(payloads []string, opts ...secvecYakOpt) (*secvec.ClusterReport, error) {
	o, err := newSecvecYakOptions(opts)
	if err != nil {
		return nil, err
	}
	model, err := secvec.DefaultPayloadModel()
	if err != nil {
		return nil, fmt.Errorf("secvec: load payload model: %w", err)
	}
	vecs := make([]secvec.PVec2x, 0, len(payloads))
	for _, payload := range payloads {
		vecs = append(vecs, secvec.EmbedPayload2x([]byte(payload)))
	}
	cfg := secvec.DefaultClusterConfig(secvec.SpacePayload)
	cfg.SimilarityThreshold = o.threshold
	rep := secvec.ClusterAndTag2x(vecs, model, cfg)
	return &rep, nil
}

// ---------------------------------------------------------------------------
// allowlist & global auto tag switch
// ---------------------------------------------------------------------------

// AddAllowlist 给默认 Tagger 添加一条"已人工确认为误报"的良性载荷白名单，
// 之后同样载荷不再产出攻击标签（追加新的利用原语仍会被检出，防走私）
// 在 yak 中通过 secvec.AddAllowlist 调用
// 参数:
//   - label: 良性业务类别标签，留空表示结构化良性锚点
//   - payload: 线上原样的参数值（百分号编码形态需保持一致），支持 string 与 []byte
//
// 返回值:
//   - 错误信息，成功时为 nil
//
// Example:
// ```
// err = secvec.AddAllowlist("", "select%20*%20from%20orders%20where%20status%3D1")
// assert err == nil, "add allowlist should succeed"
// ```
func AddAllowlist(label string, payload interface{}) error {
	tagger, err := secvectag.DefaultTagger()
	if err != nil {
		return fmt.Errorf("secvec: default tagger: %w", err)
	}
	raw := secvecYakBytes(payload)
	if len(raw) == 0 {
		return fmt.Errorf("secvec: empty allowlist payload")
	}
	return tagger.AddVerifiedAllowlist(label, raw)
}

// ClearAllowlist 清空默认 Tagger 上全部在线良性载荷白名单
// 在 yak 中通过 secvec.ClearAllowlist 调用
// 返回值:
//   - 错误信息，成功时为 nil
//
// Example:
// ```
// err = secvec.ClearAllowlist()
// assert err == nil, "clear allowlist should succeed"
// ```
func ClearAllowlist() error {
	tagger, err := secvectag.DefaultTagger()
	if err != nil {
		return fmt.Errorf("secvec: default tagger: %w", err)
	}
	return tagger.ClearVerifiedAllowlist()
}

// EnableAutoTag 打开 yakit 全局自动打标开关：此后写入数据库的 HTTPFlow 都会自动附加
// `secvec:` 标签；可配合 secvec.mode/minTier 等选项定制
// 在 yak 中通过 secvec.EnableAutoTag 调用
// 参数:
//   - opts: 可选项，见 secvec.TagHTTP（mode/minTier/includeRoleTags/includeColorTags/...）
//
// 返回值:
//   - 错误信息，成功时为 nil
//
// Example:
// ```
// err = secvec.EnableAutoTag(secvec.mode("fast"), secvec.minTier("T3_High"))
// assert err == nil, "enable auto tag should succeed"
// println(secvec.AutoTagEnabled())
// ```
func EnableAutoTag(opts ...secvecYakOpt) error {
	o, err := newSecvecYakOptions(opts)
	if err != nil {
		return err
	}
	if err := yakit.EnableHTTPFlowSecvecAutoTagWithConfig(o.cfg); err != nil {
		return err
	}
	log.Infof("secvec: yakit global auto tag enabled (mode=%s min_tier=%s)", o.cfg.Mode, o.cfg.MinAttackTier)
	return nil
}

// DisableAutoTag 关闭 yakit 全局自动打标开关，已写入的标签不会被移除
// 在 yak 中通过 secvec.DisableAutoTag 调用
//
// Example:
// ```
// secvec.DisableAutoTag()
// assert !secvec.AutoTagEnabled(), "auto tag should be disabled"
// ```
func DisableAutoTag() {
	yakit.DisableHTTPFlowSecvecAutoTag()
}

// AutoTagEnabled 报告 yakit 全局自动打标开关当前是否开启
// 在 yak 中通过 secvec.AutoTagEnabled 调用
// 返回值:
//   - 是否已开启自动打标
//
// Example:
// ```
// println(secvec.AutoTagEnabled())
// ```
func AutoTagEnabled() bool {
	return yakit.HTTPFlowSecvecAutoTagEnabled()
}

var SecvecExports = map[string]interface{}{
	// 载荷 / 文档分析
	"AnalyzePayload":     AnalyzePayload,
	"AnalyzePayloadFast": AnalyzePayloadFast,
	"AnalyzeDocument":    AnalyzeDocument,
	"Embed":              Embed,
	"Embed2x":            Embed2x,
	"Similarity":         Similarity,

	// HTTP 流量分析与打标
	"AnalyzeHTTP":     AnalyzeHTTP,
	"TagHTTP":         TagHTTP,
	"TagHTTPFlow":     TagHTTPFlow,
	"ApplyToHTTPFlow": ApplyToHTTPFlow,

	// 聚类 / 白名单 / 全局自动打标
	"ClusterPayloads": ClusterPayloads,
	"AddAllowlist":    AddAllowlist,
	"ClearAllowlist":  ClearAllowlist,
	"EnableAutoTag":   EnableAutoTag,
	"DisableAutoTag":  DisableAutoTag,
	"AutoTagEnabled":  AutoTagEnabled,

	// 选项构造器
	"mode":                secvecOptWithMode,
	"minTier":             secvecOptWithMinTier,
	"includeRoleTags":     secvecOptWithIncludeRoleTags,
	"includeColorTags":    secvecOptWithIncludeColorTags,
	"enableLongDoc":       secvecOptWithEnableLongDoc,
	"enableRespLongDoc":   secvecOptWithEnableRespLongDoc,
	"enableEdgeGuard":     secvecOptWithEnableEdgeGuard,
	"clientIP":            secvecOptWithClientIP,
	"latencyMs":           secvecOptWithLatencyMs,
	"profile":             secvecOptWithProfile,
	"topN":                secvecOptWithTopN,
	"similarityThreshold": secvecOptWithSimilarityThreshold,
}
