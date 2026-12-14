# `common/secvectag` — yaklang 内部流量 `secvec` 快速打标

`common/secvectag` 在 [`github.com/yaklang/secvec`](https://github.com/yaklang/secvec)（`v0.2.7`）之上提供了面向
`yaklang` 内部 HTTP 流量（`schema.HTTPFlow`、MITM mirror、流量录制、历史流量分析）的**非阻断、并发安全、低误报**自动打标层。

> 定位：**风险评分 / 告警分诊 / 特征归因**，为流量写入结构化安全标签 + 风险水位（`T0_Benign` ~ `T4_Critical`）
> + CWE + 命中参数摘要。**绝不阻塞代理转发，也绝不替代单阈值硬阻断 WAF。**

---

## 1. 快速使用

```go
import "github.com/yaklang/yaklang/common/secvectag"

tagger, err := secvectag.DefaultTagger() // 进程级单例，懒加载
if err != nil { return err }

// 1) 原始报文（推荐：MITM / 录制热路径）
res := tagger.TagRawHTTP(rawReq, rawResp, clientIP, latencyMs)
// 2) 已有 schema.HTTPFlow（只读，不修改 flow）
res = tagger.TagHTTPFlow(flow)
// 3) 计算并写回 flow.Tags（`secvec:` 前缀，去重，确定性排序）
res = tagger.ApplyToHTTPFlow(flow)
```

`res` 的关键字段：

| 字段 | 含义 |
| --- | --- |
| `Tags` | 去重 + 确定性排序的标签，可直接 `flow.AddTag(res.Tags...)` |
| `IsAttack` / `MaxTier` / `Severity` | 是否命中攻击、最高水位（`T0..T4`）、0..4 等级 |
| `PrimaryLabel` / `PrimaryCN` / `PrimaryCWE` / `Confidence` | 最高优先级命中的类别、中文名、CWE、置信度 |
| `RequestClass` / `ResponseClass` / `TrafficClass` | 128d 请求/响应/双向态势分类 |
| `ParamHits` | 命中参数/文档片段摘要（location/name/label/cwe/tier/confidence） |
| `ExplainCN` | 中文白盒解释（`ModeBalanced`/`ModeFull` 命中时） |
| `EdgeShortCut` / `Skipped` | EdgeGuard 短路 / 静态资源·空流·短路快通标记 |
| `SQ8Vec` | 仅 `ModeFull`：128d SQ8 量化向量，用于离线聚类/检索 |

---

## 2. 配置与模式

```go
cfg := secvectag.DefaultConfig()   // 推荐配置
cfg.Mode = secvectag.ModeFast      // 最高吞吐：只走零分配 PredictFast2x
cfg.EnableEdgeGuard = true         // 按 IP 短路高密炸弹 / 洪泛 / 跨 CWE 扫网
cfg.EnableLongDocScan = true       // 长请求正文零截断定位（默认开）
cfg.EnableRespLongDocScan = false  // 长响应正文零截断定位（默认关，成本高）
cfg.IncludeRoleTags = true         // 额外输出 secvec:req:login/admin/upload/export/rpc
cfg.IncludeColorTags = true        // T4_Critical 追加 YAKIT_COLOR_RED
cfg.MinAttackTier = "T3_High"      // 提高攻击标签门槛
tagger, err := secvectag.NewTagger(cfg)
```

| 模式 | 行为 |
| --- | --- |
| `ModeFast` | 全程 `PredictFast2x` 零分配，不产出解释、不 `EnrichATTACK` |
| `ModeBalanced`（默认） | 洁净流量走快路径；命中 ≥ `MinAttackTier` 补跑 `Predict2x`（TopDrivers + 中文解释）；4KB~64KB **请求**正文跑 `AnalyzeDocumentTopN` |
| `ModeFull` | 额外产出 `SQ8Vec`，主命中补 `EnrichATTACK()` 并把 MITRE ATT&CK 技术编号并入 `ExplainCN` |

`Config` 的零值只有 tier 下限与字节上限会被补默认值；**请始终从 `DefaultConfig()` 出发**（`SkipStaticAssets` /
`EnableLongDocScan` / `EnableRespLongDocScan` 为 `bool`，零值即关闭）。

---

## 3. 性能保护与降噪规则

1. **静态资源快通**：`SkipStaticAssets=true`（默认）时，`.png/.jpg/.gif/.webp/.svg/.ico/.woff/.woff2/.ttf/.css/.map/.mp4/.zip`
   等静态后缀 + `2xx/3xx` 直接返回（实测 ~170ns, 1 alloc）。
2. **标量快通（`secvec.FastScalarGate`）**：参数循环先跑零分配标量门控，纯数字标量（`page=2`、`size=20`、`price=19.9`）
   与标准哈希/UUID（`550e8400-e29b-41d4-a716-446655440000`）直接放行，不再进入 `PredictFast2x`；
   该门控只对严格良性标量短路（命中时 `pred.IsAttack` 恒为 false），因此不影响攻击召回。
3. **有界截断**：请求/响应最多各扫 64 KB（`MaxReqBytes` / `MaxRespBytes`）。
4. **长正文零截断定位**：4 KB ~ 64 KB（更大正文取头 3/4 + 尾 1/4 窗口）的文本/JSON/HTML/Markdown **请求**正文走
   `secvec.AnalyzeDocumentTopN(body, SensitivityBalanced, 3)`，返回精确 `[ByteStart, ByteEnd)`，可发现藏在中尾部的注入载荷，
   且不会误报围栏代码块 / `.min.js`。**响应**正文默认只由 `DissectHTTP` + `ResponseModel` 负责；
   需要响应侧文档级召回（离线审计）时显式打开 `EnableRespLongDocScan`。
5. **二进制正文跳过**：`image/* audio/* video/* font/* application/zip|gzip|pdf|wasm|protobuf|octet-stream`、
   `multipart/*`、带 `Content-Encoding` 的报文不做文档扫描。
6. **纯正常流量零标签**：`T0_Benign` / `T1_LowNoise` 且无响应泄露、无攻击态势时 `Tags` 为空；`IncludeRoleTags=false`
   时不会写入任何业务角色标签，绝不污染历史流量列表。
7. **整体态势类标签更严格**：`RequestClass` / `ResponseClass` / `TrafficClass` 是流级启发式，只有
   ≥ `max(MinAttackTier, T3_High)` 才会产出 `secvec:resp:*` / `secvec:tfc:*` / `secvec:req:debug-probe` 标签，
   避免把「200 + 空 JSON」误标成「利用被拦截」。
8. **热门路径不做解释**：`Predict2x` / `EnrichATTACK` 只对命中条目执行（`ModeFast` 完全不执行）。

---

## 4. 标签命名规范（`secvec:` 前缀，兼容 `schema.HTTPFlow.Tags` 的 `|` 分隔）

| 类别 | 标签 |
| --- | --- |
| 漏洞家族 | `secvec:sqli` `secvec:xss` `secvec:cmdi` `secvec:path-traversal` `secvec:ssti` `secvec:ssrf` `secvec:deser` `secvec:jndi` `secvec:xxe` `secvec:webshell` `secvec:nosql-ldap` `secvec:crlf` `secvec:open-redirect` `secvec:auth-tamper` `secvec:prompt-inj` `secvec:obfusc` `secvec:recon-probe` |
| CWE | `secvec:CWE-89` `secvec:CWE-79` `secvec:CWE-78` `secvec:CWE-918` … |
| 风险水位 | `secvec:T2` `secvec:T3` `secvec:T4` |
| 响应失陷 | `secvec:resp:stack-trace` `secvec:resp:secret-leak` `secvec:resp:dir-listing` `secvec:resp:cmd-echo` `secvec:resp:abnormal-dump` |
| 双向态势 | `secvec:tfc:exploit-succeeded` `secvec:tfc:exploit-blocked` `secvec:tfc:recon-scan` `secvec:tfc:brute` `secvec:tfc:sensitive-leak` `secvec:tfc:ai-probe` |
| 业务角色（`IncludeRoleTags`） | `secvec:req:login` `secvec:req:admin` `secvec:req:query` `secvec:req:export` `secvec:req:upload` `secvec:req:debug-probe` `secvec:req:rpc` `secvec:req:static` |
| 颜色（`IncludeColorTags`） | `YAKIT_COLOR_RED`（仅 T4） |

---

## 5. 在线防走私白名单（误报热更新）

```go
// payload 必须是"线上原样"的参数值（百分号编码形式），secvec 直接嵌入原始字节。
if err := tagger.AddVerifiedAllowlist("", []byte("select%20*%20from%20orders%20where%20status%3D1")); err != nil { ... }
```

* 内部用 `atomic.Pointer[taggerSnapshot]` 持有只读模型快照：**克隆模型 → `LearnVerifiedAllowlistSlice` → 原子替换**，
  读路径永远无锁；`Generation()` 每次热更新自增，`AllowlistCount()` 返回当前生效条目数。
* secvec 会为参数向量附加 HTTP 上下文维度（`[88..127]`），因此打标器在否决时会额外做一次**上下文无关 64d 投影**复核
  （`allowlistVetoedContextFree`），保证用裸 payload 学到的白名单能真正否决 HTTP 上下文增强后的判定。
* secvec 自带 3 层防走私锁：在已认证良性载荷上追加新的利用原语 / 结构突破字符 / 熵跳变 / 3-4gram 漂移时**不会**被否决。
* `ClearVerifiedAllowlist()` 可回滚全部在线白名单。

---

## 6. 接入 `yaklang` 流量保存链路（`common/yakgrpc/yakit`）

默认**关闭**，通过 gRPC 全局配置 `GlobalNetworkConfig.SecvecAutoTagConfig` 统一开启、配置与持久化（复用
`GetGlobalNetworkConfig` / `SetGlobalNetworkConfig` / `ResetGlobalNetworkConfig`）：

```go
config, _ := client.GetGlobalNetworkConfig(ctx, &ypb.GetGlobalNetworkConfigRequest{})
config.SecvecAutoTagConfig = &ypb.SecvecAutoTagConfig{
    Enabled:          true,       // 默认 false
    Mode:             "fast",     // fast / balanced / full，默认 balanced
    MinAttackTier:    "T3_High",  // 默认 T2_Review
    IncludeColorTags: true,       // T4_Critical 追加 YAKIT_COLOR_RED，默认 false
}
_, err := client.SetGlobalNetworkConfig(ctx, config)

// 关闭自动打标并恢复默认值
_, err = client.ResetGlobalNetworkConfig(ctx, &ypb.ResetGlobalNetworkConfigRequest{})
```

`SetGlobalNetworkConfig` 会先校验 `Mode` / `MinAttackTier`，非法值直接返回错误，不修改持久化配置与运行态。
仅上述四个字段可通过 gRPC 配置；`EnableLongDocScan`、`EnableRespLongDocScan`、`EnableEdgeGuard`、`IncludeRoleTags`、
`MaxReqBytes` / `MaxRespBytes`、`SkipStaticAssets` 始终取 `secvectag.DefaultConfig()` 的内部默认值。

进程内 Go 调用与兼容环境变量（显式 gRPC 配置优先）：

```bash
YAK_SECVEC_HTTPFLOW_AUTOTAG=1 yak grpc
```

```go
// 代码显式开启（会立即构建 tagger，避免首个流量触发模型加载）
if err := yakit.EnableHTTPFlowSecvecAutoTag(); err != nil { ... }
yakit.DisableHTTPFlowSecvecAutoTag()

// 显式打标（不受全局开关影响，Yak 脚本 / 分析任务可直接调用）
res, err := yakit.ApplySecvecTagsToHTTPFlow(flow)

// 已入库流量的异步补标（只更新 tags 列 + 重算 hash，不动入库前 Hash）
res, err := yakit.UpdateHTTPFlowTagsWithSecvec(flow)
```

挂载点（全部在**调用方 goroutine、入库之前**执行，保证 `Tags` 与 `Hash` 单次写入一致）：

| 入口 | 覆盖场景 |
| --- | --- |
| `InsertHTTPFlow` / `InsertHTTPFlowObserved` | 同步入库（WebFuzzer、HAR、爬虫等） |
| `InsertHTTPFlowExObserved` | MITM mirror / 流量录制（即使写库被异步派发，也在派发前完成打标，不会与 MITM 侧读取 `flow.Tags` 竞争） |
| `saveHTTPFlow` | `HTTPFlowStreamRecorder.Finalize`（此时才有完整响应体，能命中 `secvec:resp:cmd-echo` 等响应信号） |
| `CreateOrUpdateHTTPFlow` | upsert 去重入库 |

开关关闭时：`ApplyToHTTPFlow` 不会被调用，零成本、零 `Tags` / `Hash` 变化 —— 这就是全量历史 `HTTPFlow` / MITM 单测的回归保护。

---

## 7. 性能基线（AMD Ryzen 9 5900X，`go test -bench . -benchmem`）

### 7.1 热路径优化前后对比（`-count=3` 中位数）

| 基准 | 优化前 | 优化后 | 变化 | allocs |
| --- | --- | --- | --- | --- |
| `TagRawHTTP_BenignJSONAPI` | 27,000 ns / 20 allocs | **17,000 ns / 13 allocs** | −37%（标量快通命中 `page`/`size`） | −7 |
| `TagRawHTTP_MultiParamBenign`（16 参数） | 93,700 ns / 39 allocs | **79,600 ns / 31 allocs** | −15%（数字/UUID 参数免模型） | −8 |
| `TagRawHTTP_Body64KTruncated` | 550,000 ns / 12 allocs | **12,100 ns / 11 allocs** | −97.8%（响应长正文扫描改为可关） | −1 |
| `TagRawHTTP_Parallel-24` | 1,477 ns / 16 allocs | **905 ns / 11 allocs** | −39% | −5 |
| `TagRawHTTP_AttackSQLi` | 39,700 ns / 41 allocs | 39,000 ns / 40 allocs | 持平（攻击载荷本就要过模型） | −1 |
| `TagRawHTTP_ResponseCmdEcho` | 49,100 ns / 91 allocs | 48,300 ns / 90 allocs | 持平 | −1 |
| `TagRawHTTP_StaticAssetSkip` | 176 ns / 1 alloc | 171 ns / 1 alloc | 持平 | 0 |

优化点：

1. **参数循环接入 `secvec.FastScalarGate`**：`secvectag` 在 `PredictFast2x` 之前先跑一次零分配
   `EvaluateSliceFast(p.Vec2x[:])`，纯数字标量 / 标准哈希·UUID 直接放行。
   `PVec2x[0..63]` 与 `PVec` 位完全一致（Matryoshka 前缀恒等），且门控命中时 `pred.IsAttack` 恒为 false，
   所以这一步不会掩盖任何攻击（`AttackSQLi` / 白名单 / 防走私测试均保持通过）。
2. **响应长正文扫描拆分为独立开关** `EnableRespLongDocScan`（默认 `false`）：
   之前 64 KB JSON/HTML 响应会无条件跑 `AnalyzeDocumentTopN`（占该用例 ~97% 耗时）；
   现在默认只对 **请求** 正文做长文零截断定位，响应侧风险由 `DissectHTTP` + `ResponseModel` 负责，
   需要响应侧召回时显式打开开关（`BenchmarkTagRawHTTP_LongResponseDocument30K_OptIn` ≈ 450,000 ns）。

### 7.2 全量基线

| 基准 | ns/op | allocs/op | 说明 |
| --- | --- | --- | --- |
| `TagRawHTTP_StaticAssetSkip` | ~171 | 1 | 静态资源快通 |
| `TagRawHTTP_BenignJSONAPI` | ~17,000 | 13 | 洁净 JSON API（参数快通 + 3 个流级模型） |
| `TagRawHTTP_MultiParamBenign` | ~79,600 | 31 | 16 参数正常请求（数字/UUID/短标识符混合） |
| `TagRawHTTP_AttackSQLi` | ~39,000 | 40 | SQLi 参数命中 + 解释补跑 |
| `TagRawHTTP_ResponseCmdEcho` | ~48,300 | 90 | 命令回显 + 双向态势闭环 |
| `TagRawHTTP_Body64KTruncated` | ~12,100 | 11 | 256 KB 响应：只扫首 64 KB，不再跑文档扫描 |
| `TagRawHTTP_LongRequestDocument30K` | ~869,000 | 75 | 30 KB 长 **请求** 正文 `AnalyzeDocumentTopN` 本地化（默认开） |
| `TagRawHTTP_LongResponseDocument30K_OptIn` | ~450,000 | 45 | 30 KB 长 **响应** 正文本地化（`EnableRespLongDocScan=true`） |
| `TagRawHTTP_Parallel-24` | ~905 | 11 | 24 线程并发（每 op 墙钟） |
| `PayloadPredictFast2x` | ~3,600 | **0** | 零分配快路径（secvec 核心） |
| `DissectHTTP` | ~4,700 | 9 | 单遍 HTTP 解剖 |

> 长正文文档扫描（~8 µs/KB，由 secvec 流式引擎决定）仍是唯一的重成本项。它在 4 KB~64 KB **文本请求**正文上默认开启，
> 响应侧需要 `EnableRespLongDocScan=true`；极端吞吐场景可通过 `EnableLongDocScan=false` 关闭请求侧扫描。

---

## 8. Yak 脚本调用（`secvec.*` 标准库）

`common/yak/script_engine.go` 已注册 `yaklang.Import("secvec", yaklib.SecvecExports)`，因此 Yak 脚本、
MITM 插件、全局热加载钩子（`hijackSaveHTTPFlow` / `mirrorHTTPFlow`）和 AI Agent 都可以直接调用：

```yak
// 1) 单载荷分析：完整 128d（高危自动补 MITRE ATT&CK）/ 零分配极速分诊
pred, err = secvec.AnalyzePayload("1 union select username, password from users")
if err == nil && pred.is_attack {
    yakit.Info("命中 %s (%s) tier=%s conf=%.2f", pred.cn_name, pred.cwe, pred.tier, pred.confidence)
}
fast, _ = secvec.AnalyzePayloadFast("<script>alert(1)</script>")

// 2) 长文档零截断定位（4KB~64KB 以上大正文也适用）
doc, _ = secvec.AnalyzeDocument(body, secvec.profile("balanced"), secvec.topN(3))
for _, f := range doc.findings {
    println(f.byte_start, f.byte_end, f.dominant_chain, f.attack_score)
}

// 3) 向量与相似度（入参可以是原始载荷，也可以是 secvec.Embed/Embed2x 的返回值）
sim = secvec.Similarity("1 union select password from users", "1 union select password from admin")
vec128 = secvec.Embed2x("../../etc/passwd")

// 4) HTTP 流量分析 / 快速打标
report, _ = secvec.AnalyzeHTTP(rawReq, rawResp, secvec.latencyMs(12))
tags, _ = secvec.TagHTTP(rawReq, rawResp, secvec.mode("balanced"), secvec.minTier("T3_High"))

// 5) 直接给 MITM 流量打标（热加载钩子内）
//    注意：hijackSaveHTTPFlow 拿到的 flow 就是 *schema.HTTPFlow
res, err = secvec.ApplyToHTTPFlow(flow, secvec.includeColorTags(false))
// 只读分析用 secvec.TagHTTPFlow(flow)，它不会修改 flow

// 6) 聚类 / 白名单
clusters, _ = secvec.ClusterPayloads(payloads, secvec.similarityThreshold(0.8))
secvec.AddAllowlist("", "select%20*%20from%20orders%20where%20status%3D1")
secvec.ClearAllowlist()
```

> 全局自动打标**不再通过 Yak 标准库暴露**。请使用 gRPC `GlobalNetworkConfig.SecvecAutoTagConfig`
> （`GetGlobalNetworkConfig` / `SetGlobalNetworkConfig` / `ResetGlobalNetworkConfig`）开启、配置与持久化；
> `secvec.ApplyToHTTPFlow` / `secvec.TagHTTPFlow` 等单流显式打标不受全局开关影响。

| 导出函数 | 说明 |
| --- | --- |
| `AnalyzePayload(payload)` | 完整 128d 分析（CWE / CNName / Tier / Confidence / Credibility / ExplanationCN / TopDrivers，高危自动 `EnrichATTACK`） |
| `AnalyzePayloadFast(payload)` | 零分配极速分诊 |
| `AnalyzeDocument(body, opts...)` | 长正文/大文档零截断定位 |
| `Embed(payload)` / `Embed2x(payload)` | 64d / 128d 向量 |
| `Similarity(a, b)` | 128d 余弦相似度（支持原始载荷或向量） |
| `AnalyzeHTTP(rawReq, rawResp, opts...)` | 全栈分析（参数命中 + 三向态势 + `attacker` 画像） |
| `TagHTTP(rawReq, rawResp, opts...)` | 快速流量打标 |
| `TagHTTPFlow(flow, opts...)` | 只读分析 `*schema.HTTPFlow` |
| `ApplyToHTTPFlow(flow, opts...)` | 分析并 `flow.AddTag(...)` 写回 |
| `ClusterPayloads(payloads, opts...)` | 批量载荷无监督聚类打标 |
| `AddAllowlist(label, payload)` / `ClearAllowlist()` | 默认 Tagger 白名单热更新 |
| 选项 | `mode` `minTier` `includeRoleTags` `includeColorTags` `enableLongDoc` `enableRespLongDoc` `enableEdgeGuard` `clientIP` `latencyMs` `profile` `topN` `similarityThreshold` |

---

## 9. 测试覆盖

* 攻击召回：SQLi / XSS / CMDi / SSRF / Log4Shell(JNDI) / 路径穿越 / 命令回显 / 堆栈泄露 / 密钥泄露
* 降噪：5 类真实业务流量零标签、静态资源快通、`MinAttackTier` 门槛、流级标签更严格水位
* 性能保护：64 KB 截断窗口内命中 / 窗口外不扫、长请求正文中尾部定位（默认）、长响应正文定位（`EnableRespLongDocScan=true`）、
  关闭长正文扫描后不再产出本地化命中、标量快通不影响攻击召回
* 并发：`-race` 多协程打标 + 白名单热更新 + flow 适配器并发
* 在线白名单：否决 + 防走私（追加 UNION 仍然命中）+ 清空回滚
* 接入：默认关闭零影响、开启后端到端落库（重启后从 DB 读回标签）、异步派发前打标且不重复、用户标签保序、upsert 路径
* Yak 脚本：`common/yak/yaklib/secvec_test.go`（Go 层覆盖全部导出函数）+ `common/yak/script_engine_secvec_test.go`
  （真实 `yak.Run` 执行脚本调用 `secvec.AnalyzePayload / AnalyzeDocument / AnalyzeHTTP / TagHTTP / ApplyToHTTPFlow /
  ClusterPayloads / Similarity`）
