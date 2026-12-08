# 图片 token 实测数据与架构设计方案

本文是当前图片 token 估算、图片派生压缩相关工作的单一记录与执行方案，包含：

- 当前数据库主模型的真实测试数据与控制变量说明
- 与当前 `conservative` 算法的对比
- 架构设计（不可变原图 + 确定性派生缓存 + 单一真源 Estimator）
- 详细接口规范、分层边界、测试清单与实施步骤

## 当前背景

- 分支：`feat/aicache-image-projection`
- PR：<https://github.com/yaklang/yaklang/pull/5629>
- 本地已提交、尚未推送：
  - `e13b26f29b fix(ai): dedupe repeated timeline image markers`
  - `63a9b95786 docs(ai): record image token measurements and estimator tasks`
  - `05f32527e9 docs(ai): consolidate image token measurements and goals`

`e13b26f29b` 修复了 review 指出的问题：同一张图片被多个 Timeline item 引用时，预算按一张图计算，但 projection 实际发送多张图。
（注：审查 `e13b26f29b` 时发现 `common/ai/aid/aireact/reactloops/image_input.go` 中 `if number == 0` 在赋值 `number = len(s.inputs)` 之后，导致首次附加图片的 `Attached image 1: ...` 永远不会输出，纳入本次前置修复。）

当前要解决两件正交的事：

1. **更准确、统一地估算模型视觉 token**（覆盖 `native` 主循环与 `describe` 视觉模型两条路线）；
2. **对发送给模型的单张图片做确定性、带缓存的缩放与字节压缩**（避免重复 derive 和 PNG 体积膨胀，且不污染原图与 Timeline）。

注意：第 2 件是**图片级派生压缩**，不是 prompt/timeline 上下文压缩。

## 测试方法

### 配置来源

```text
~/yakit-projects/yakit-profile-plugin.db
  general_storages -> AI_GLOBAL_CONFIG
```

### 当前数据库主模型

```text
glm-5.3-flash
memfit-minimax-m3
kimi-k2.7-code
```

### 请求方式

- 服务：`https://aibalance.yaklang.com/v1/chat/completions`
- 同一段文本：
  - string baseline：`Reply with OK.`
  - array baseline：`[{"type":"text","text":"Reply with OK."}]`
- 图片请求：
  - one image：array baseline + 一张图
  - two images：array baseline + 两张不同图
- 图片尺寸：512、768、1024、1536 的正方形 PNG
- `max_tokens=4`，`stream=false`

### 控制变量

严格图片 token 不应只拿“纯文本字符串”和“带图 content array”直接相减，因为消息结构不同。

本次使用：

```text
单图增量     = one_image_prompt_tokens - array_baseline_prompt_tokens
第二张边际   = two_image_prompt_tokens - one_image_prompt_tokens
```

第二张边际可以抵消请求级固定开销，是更接近“每多一张图”的成本。

API 只返回 `prompt_tokens`，无法完全拆出“视觉 embedding token”和“每张图特殊 token”。因此下面的值是**图片相关 token 增量**，不是绝对纯视觉 embedding 数。

### MiniMax 特殊点

`memfit-minimax-m3` 直连需要：

```http
X-Memfit-OTP-Auth: base64(totp_code)
```

应用内由 aibalance gateway 自动生成；手工测试才需要自己算 TOTP。

## 当前模型实测数据

### 单图增量 / 第二张边际

| 模型 | 512 | 768 | 1024 | 1536 |
|---|---:|---:|---:|---:|
| glm-5.3-flash | 363 / 363 | 786 / 786 | 1,371 / 1,371 | 3,027 / 3,027 |
| memfit-minimax-m3 | 326 / 396 | 787 / 785 | 1,372 / 1,370 | 3,027 / 3,028 |
| kimi-k2.7-code | 359 / 371 | 782 / 794 | 1,367 / 1,382 | 3,031 / 3,021 |

### 纯文本 baseline

| 模型 | string baseline | array baseline |
|---|---:|---:|
| glm-5.3-flash | 16 | 16 |
| memfit-minimax-m3 | 180 | 180 |
| kimi-k2.7-code | 5 | 11 |

Kimi 的 array 比 string 多 6 tokens，说明旧版只用 string baseline 会低估图片相关开销；本次已改用 array baseline。

### 实测规律

- `glm-5.3-flash`：精确接近 28×28 网格：`ceil(side/28)^2 + 2`
- `memfit-minimax-m3`：同样接近 28×28 网格；512 的单图/边际有固定开销分配差异，两张平均为 361，其余尺寸约 `ceil(side/28)^2 + 2`
- `kimi-k2.7-code`：同样接近 28×28 网格

验证：

| 尺寸 | ceil(side/28)^2 + 2 | GLM 实测 | MiniMax 两张平均 | Kimi 实测范围 |
|---|---:|---:|---:|---:|
| 512 | 363 | 363 | 361 | 359–371 |
| 768 | 786 | 786 | 786 | 782–794 |
| 1024 | 1,371 | 1,371 | 1,371 | 1,367–1,382 |
| 1536 | 3,027 | 3,027 | 3,027.5 | 3,021–3,031 |

结论：当前三个主模型都可以用 `grid28`，不需要为每家实现复杂视觉 tokenizer。

## 历史参考数据

数据库之前配置过、当前不在主模型列表中的模型：

| 模型 | 512 | 768 | 1024 | 1536 |
|---|---:|---:|---:|---:|
| deepseek-v4.1-flash | 184 / 185 | 382 / 383 | 652 / 653 | 994 / 995 |
| qwen4-max | 258 / 258 | 578 / 578 | 1,026 / 1,026 | 2,306 / 2,306 |

规律：

- `qwen4-max`：精确 32×32 网格：`(side/32)^2 + 2`
- `deepseek-v4.1-flash`：不是简单 28/32 网格，需要单独校准；暂时可用 `patch32` 作为偏保守安全上限
- 这两条数据用于内置已实测模型族 Profile，不改变当前三个主模型的 `grid28` 结论

## 与当前 conservative 的对比

当前三个模型的 `ImageTokenEstimator` 都为空，因此全部使用：

```text
conservative = max(256 + 4*patches, 85 + 170*tiles)
```

| 尺寸 | 当前 conservative | GLM 实际 | 高估 | MiniMax 实际 | 高估 |
|---|---:|---:|---:|---:|---:|
| 512 | 1,280 | 363 | 3.53× | 361 | 3.55× |
| 768 | 2,560 | 786 | 3.26× | 786 | 3.26× |
| 1024 | 4,352 | 1,371 | 3.17× | 1,371 | 3.17× |
| 1536 | 9,472 | 3,027 | 3.13× | 3,028 | 3.13× |

`VisualTokenLimit = 24,000` 下，最多可容纳的同尺寸图片数：

| 尺寸 | 当前 conservative | GLM | MiniMax |
|---|---:|---:|---:|
| 512 | 18 | 66 | 66 |
| 768 | 9 | 30 | 30 |
| 1024 | 5 | 17 | 17 |
| 1536 | 2 | 7 | 7 |

当前算法在 1536 图片第 3 张就触发上下文压缩；实际 GLM/MiniMax 大约第 8 张才需要压缩。

---

## 架构设计原则（三层解耦）

遵循 [agent-image-context.md](../agent-image-context.md) 的核心不变量：**不可变原图（Resource/Timeline）与确定性派生视图（Cached Delivery Projection）彻底解耦，Token 估算单一真源。**

> **为什么不在图片入口做 `IngestImage` 双图写入 Timeline？**
> 1. `aimedia.Image.ID` 基于内容 SHA-256。若 Timeline 存压缩后的 `model view`、Catalog 存 `original`，会造成双 ID 分裂，导致 `inspect_image(image_id, x, y, w, h)` 坐标错位或维护脆弱映射。
> 2. 图片摄入是模型无关的客观观察；入口层耦合模型/配置会导致切换模型、修改 `MaxLongEdge`、`describe` 路线或子 Agent 继承时，Timeline 内固化的 `model view` 失效。
> 3. 现有 MCP / Tool / Attachment / `inspect_image` 裁剪均已收敛到 `Catalog.Register`；重复 derive 与 PNG 体积膨胀的真正根因在于 `aimedia.Derive` 缺少**字节自适应编码**与**内容寻址派生缓存**。

```text
任意入口 (Tool / MCP / Attachment / inspect_image crop)
  │  仅做解码校验 + 落盘原图（已有 Catalog.Register，不改像素、不耦合模型）
  ▼
[Layer 1: 不可变资源层 & Timeline]
  Catalog:  .ai_images/<scope>/originals/<sha256>.<ext>
  Timeline: 永远只引用原图 image_id（ID 稳定、marker 稳定、inspect_image 始终裁原图）
  │
  ▼  消费时按需投影（prepareImages / DescribeImage / ReadAIImage）
[Layer 2: 确定性派生与缓存层（图片本身压缩）]
  Catalog.DeriveView(ctx, original, DeliverySpec)
    ├─ Key = sha256(original.SHA256, crop, DeliverySpec)
    ├─ 命中 .ai_images/<scope>/derived/<key>.<ext> -> O(1) 直接返回，零 CPU
    └─ 未命中 -> 几何约束(MaxLongEdge + MaxPixels) -> 编码/字节压缩(PNG/JPEG 质量阶梯) -> 落盘缓存
  │
  ▼  预算核算（native 与 describe 共用同一解析链）
[Layer 3: 模型级视觉 Token 估算 & 上下文预算]
  ResolveImageTokenEstimator(model) -> 估算派生图 tokens（按唯一 image_id 计一次）
    └─ 仅当多图视觉总量 / 总请求超出上下文阈值 -> 触发现有 Timeline 上下文压缩
```

---

## 目标 1：强类型 Token Estimator 与单一真源解析链

### 1.1 `aimedia` 纯几何估算器（`common/ai/aid/aimedia/derive.go`）

定义强类型 `TokenEstimator` 常量与校验函数：

```go
type TokenEstimator string

const (
    EstimatorConservative TokenEstimator = "conservative"
    EstimatorGrid28       TokenEstimator = "grid28"
    EstimatorGrid32       TokenEstimator = "grid32"
    EstimatorPatch32      TokenEstimator = "patch32"
    EstimatorTile512      TokenEstimator = "tile512"
)

func ParseTokenEstimator(raw string) (TokenEstimator, bool)
```

全整数向上取整公式（避免浮点精度误差）：

- `grid28`: `((int64(w)+27)/28) * ((int64(h)+27)/28) + 2`
- `grid32`: `((int64(w)+31)/32) * ((int64(h)+31)/32) + 2`
- `patch32`: `((int64(w)+31)/32) * ((int64(h)+31)/32)`
- `tile512`: `85 + 170 * (((int64(w)+511)/512) * ((int64(h)+511)/512))`
- `conservative`（默认兜底）: `max(256 + 4*patches, 85 + 170*tiles)`

保留 `EstimateImageTokens(width, height int, estimator string) int64` 签名兼容现有调用方，内部先经规范化解析（去空白、小写）。

### 1.2 `aicommon` 按模型厂统一解析链（`common/ai/aid/aicommon/image_estimator.go`）

```go
type ResolvedTokenEstimator struct {
    Estimator aimedia.TokenEstimator
    Source    string // "config" | "profile" | "default"
    Vendor    string // 命中模型厂时记录，如 "zhipu" | "moonshot" | "minimax" | "qwen" | "deepseek" | "volcengine" | "anthropic" | "openai" | "google"
}

func ResolveImageTokenEstimator(model *ypb.AIModelConfig) ResolvedTokenEstimator
```

解析优先级（清晰、可测试、对新版本模型和代理别名友好）：

1. **显式配置优先**（`Source = "config"`）：`model.GetImageTokenEstimator()` 非空且经 `aimedia.ParseTokenEstimator` 解析有效时直接使用。
2. **模型名按模型厂模糊匹配**（`Source = "profile"`）：不绑定具体版本号，统一转小写并做分隔符分词（`/ - _ . : @ 空格`）+ 厂商关键字匹配，**优先于 Provider**，确保多模型网关（`aibalance`、`openrouter`、`siliconflow`、百炼、`custom` 代理）下按真实模型厂命中：
   - **zhipu**（`glm`、`chatglm`、`zhipu`）→ `grid28`
   - **moonshot**（`kimi`、`moonshot`）→ `grid28`
   - **minimax**（`minimax`、`abab`）→ `grid28`
   - **volcengine**（`doubao`、精确 token `seed`）→ `grid28`
   - **anthropic**（`claude`）→ `grid28`（与官方 `W×H/750` 误差 ≤4%）
   - **qwen**（`qwen`、`tongyi`、精确 token `qwq`/`qvq`）→ `grid32`
   - **google**（`gemini`）→ `grid32`
   - **deepseek**（`deepseek`）→ `patch32`（安全偏保守上限）
   - **openai**（`gpt`、`chatgpt`、精确 token `o1`/`o3`/`o4`）→ `tile512`
3. **单厂商 Provider / Domain / BaseURL 兜底**（`Source = "profile"`）：当模型名本身是无厂商信息的 endpoint/部署别名（如火山 `ep-xxxx`）时，按单厂商 provider 类型或官方域名匹配对应厂商。多模型网关（`aibalance`、`openrouter`、`siliconflow`、`custom`）及指向第三方自定义域名的 `openai` 协议代理不参与厂商兜底。
4. **未知厂商兜底**（`Source = "default"`）：`conservative`。

### 1.3 双路线收敛与可观测性

- 在 `aicommon.Config` 增加 `ResolveVisionModel() (*ypb.AIModelConfig, error)`：复用 `resolveTierModelConfig(consts.TierVision, c.IsSingleAIModelMode())`（在自定义 legacy callback 或分级关闭时安全返回 `nil, nil`）。
- **`prepareImages`**（[image_input.go](file:///Users/rookie/Code/yaklang/common/ai/aid/aireact/reactloops/image_input.go)）与 **`DescribeImage`**（[image_observation.go](file:///Users/rookie/Code/yaklang/common/ai/aid/aicommon/image_observation.go)）统一调用 `aicommon.ResolveImageTokenEstimator(model)`，消除原先 `DescribeImage` 写死 `"conservative"` 造成的口径不一致。
- `image_context` 的 `usage` / `read` 事件新增 `image_token_estimator`、`estimator_source` 和 `estimator_vendor` 字段，便于线上验证估算精度。

---

## 目标 2：确定性图片派生管线与内容寻址缓存

### 2.1 `aimedia.DeliverySpec` 与 `DeriveWithSpec`（`common/ai/aid/aimedia/derive.go`）

```go
const (
    DefaultDeliveryMaxBytes    = int64(2 * 1024 * 1024) // 单图默认目标字节上限 2 MB（独立于请求级 MaxRequestBytes）
    DefaultDeliveryMinLongEdge = 512                    // 字节压缩兜底缩边的可读性底线
)

type DeliverySpec struct {
    Crop        image.Rectangle // 空矩形表示全图
    MaxLongEdge int             // 最大长边（必填 > 0）
    MaxPixels   int64           // 可选总像素上限（<=0 表示不单独限制，仅受 MaxLongEdge 约束）
    MaxBytes    int64           // 可选单图最大字节上限（<=0 表示不做字节降质，仅几何缩放）
    MinLongEdge int             // 字节超限时降边底线（<=0 默认 512，不大于 MaxLongEdge）
}

func DeriveWithSpec(ctx context.Context, original *Image, spec DeliverySpec) (*View, error)
```

保留 `Derive(ctx, original, crop, maxEdge)` 作为兼容包装（委托给 `DeriveWithSpec`）。

三段式无损优先、确定性压缩管线：

1. **Fast Path（零重编码）**：
   - 无裁剪（`crop == bounds`）
   - `w <= MaxLongEdge && h <= MaxLongEdge`
   - `MaxPixels <= 0 || int64(w)*int64(h) <= MaxPixels`
   - `MaxBytes <= 0 || original.SizeBytes <= MaxBytes`
   - 格式已在安全集合（`image/png`、`image/jpeg`、`image/webp`）
   → 直接返回 `&View{Image: original, Width: w, Height: h}`，**不解码、不重编码**。
2. **几何等比缩放**：
   - 计算缩放因子 `scale = min(1, MaxLongEdge/max(w,h), sqrt(MaxPixels/(w*h)))`（后者仅在 `MaxPixels > 0` 时参与）。
   - 使用 `draw.CatmullRom.Scale` 缩放，保证至少 1×1。
3. **自适应编码与字节收敛**：
   - 若 `MaxBytes <= 0`：按 PNG 编码返回（保持旧行为完全兼容）。
   - 若 `MaxBytes > 0`：
     - 检测像素是否含有效透明通道（`hasAlpha`）；
     - 含透明通道或目标像素较小时，先尝试 PNG；若 PNG `<= MaxBytes` 直接采用（保无损文字清晰度）；
     - 否则对不透明图像（或透明图合成白底后）尝试 **JPEG 质量阶梯**（`85 → 75 → 65`），命中 `<= MaxBytes` 即停（常见截图/照片体积直降 5×–10× 且零分辨率损失）；
     - 若 `q=65` 仍超过 `MaxBytes`，则按 `0.85×` 温和降边并重编码，直到 `<= MaxBytes` 或触达 `MinLongEdge`（绝不把图缩成不可读小图）。

### 2.2 `Catalog.DeriveView` 内容寻址派生缓存（`common/ai/aid/aimedia/derived_cache.go`）

- 缓存目录：`.ai_images/<scope>/derived/`（与 `originals/` 分离，**不写入 `index.json`**，不改变 `Catalog.Snapshot()`、`list_images` 和 `Catalog.Fork` 语义）。
- 缓存键：`cacheKey = sha256(original.SHA256 + canonical(spec))`（十六进制前缀/全量），文件名为 `<cacheKey>.<ext>`（同时记录轻量 JSON sidecar 或仅在命中时读取并校验 SHA-256 + 宽高，防止文件损坏）。
- 并发安全：写缓存使用临时文件 + `os.Link`/原子替换，读失败或损坏自动删除重建。
- **零原图污染、零 ID 分裂**：
  - Timeline 与 Catalog 永远持有不可变原图 `original`；
  - `View.Image` 是缓存的派生图，用于实际网络传输与 token 估算；
  - `aiprojection.RegisterWireImages` 仍以**原图 `original.ID`** 为 key（与 Timeline marker 严格对齐），承载派生图的 `DataURI`、`Bytes`、`Tokens`。

### 2.3 三大消费方统一接入

定义统一的默认模型发送策略 helper（例如 `aicommon.ModelDeliverySpec(policy *ypb.AIImageInputConfig) aimedia.DeliverySpec`）：

- `MaxLongEdge = int(policy.MaxLongEdge)`（默认 1536）
- `MaxBytes = aimedia.DefaultDeliveryMaxBytes`（默认 2 MB，且不超过 `policy.MaxRequestBytes/2`）
- `MinLongEdge = aimedia.DefaultDeliveryMinLongEdge`（512）

统一接入：

1. **`prepareImages`**（[image_input.go](file:///Users/rookie/Code/yaklang/common/ai/aid/aireact/reactloops/image_input.go)）：通过 `catalog.DeriveView`（无 catalog 时安全回退 `aimedia.DeriveWithSpec`）获取派生视图，并使用 `ResolveImageTokenEstimator(model)` 估算 token。同时按原图 ID 去重，确保同一 `image_id` 只 derive 一次、只计费一次、只展开一次。
2. **`DescribeImage`**（[image_observation.go](file:///Users/rookie/Code/yaklang/common/ai/aid/aicommon/image_observation.go)）：通过 `catalog.DeriveView` 获取派生视图，并通过 `ResolveVisionModel()` + `ResolveImageTokenEstimator` 计算视觉 token。
3. **`ReadAIImage`**（[grpc_ai_image.go](file:///Users/rookie/Code/yaklang/common/yakgrpc/grpc_ai_image.go)）：`thumbnail`（480）和 `model`（1536）变体走 `store.DeriveView`，UI 重复拉取缩略图不再重复解码缩放。

---

## 分层边界确认

| 层次 | 触发时机 | 输入 → 输出 | 修改原图/Timeline? | 依赖当前模型? |
|---|---|---|---|---|
| **1. 资源摄入** | Tool / MCP / Attachment / Crop | 原始字节 → `originals/` + 原图引用 | 写入原图与 Timeline | **否** |
| **2. 图片级压缩** | 消费投影时（带磁盘缓存） | `(原图, DeliverySpec)` → `derived/` 缓存图 | **否**（仅写可重建缓存） | **否**（KV Cache 稳定） |
| **3. 上下文压缩** | prompt 组装总量超阈值 | 唯一图片 token 之和 > `VisualTokenLimit` 或总 prompt 超限 → Timeline 摘要 | 压缩 Timeline | **是** |

---

## 实施计划与测试清单

### Phase 0：前置 Bug 修复（`e13b26f29b` 补漏）
- [x] 修复 [image_input.go](file:///Users/rookie/Code/yaklang/common/ai/aid/aireact/reactloops/image_input.go#L225-L241) 中首次附加图片未输出 `Attached image N: ...` 的 bug
- [x] 在 `image_input_test.go` 补充断言：首次出现输出 `Attached image 1: ...`，重复出现输出 `Image 1 is also referenced at timeline_item=...`

### Phase 1：统一 Estimator 体系
- [x] `aimedia`：新增 `TokenEstimator` 常量、`ParseTokenEstimator`、`grid28`、`grid32`，覆盖 512 / 768 / 1024 / 1536 及非正方形尺寸单测
- [x] `aicommon`：新增 `ResolveImageTokenEstimator`（config > profile > default）与 `Config.ResolveVisionModel`
- [x] 收敛 `prepareImages` 与 `DescribeImage` 使用同一 estimator 解析逻辑
- [x] `image_context` `usage` / `read` 事件记录 `image_token_estimator` 和 `estimator_source`
- [x] 覆盖 `native` / `describe` / `auto` 路线及已知/未知模型单测

### Phase 2：确定性派生压缩与缓存
- [x] `aimedia`：新增 `DeliverySpec` 与 `DeriveWithSpec`（Fast Path、几何缩放、PNG/JPEG 质量阶梯、`MaxBytes` + `MinLongEdge` 兜底）
- [x] `aimedia`：新增 `Catalog.DeriveView`（`.ai_images/<scope>/derived/` 内容寻址磁盘缓存，不污染 `index.json` / `Snapshot` / `Fork`）
- [x] `aicommon`：新增 `ModelDeliverySpec(policy)`
- [x] 接入 `prepareImages`、`DescribeImage`、`ReadAIImage`
- [x] 补全测试：
  - [x] 小图直通（原字节不变、零重编码）
  - [x] 大图/高体积图派生后缩小尺寸并显著压低字节，且满足 `MaxBytes`
  - [x] 同一大图多次 `DeriveView` 命中磁盘缓存，不重复解码/编码
  - [x] 原图完好保留，`inspect_image` 裁剪始终基于原图分辨率与坐标
  - [x] 图片级压缩不触发 prompt/timeline 上下文压缩；多图总量超 `VisualTokenLimit` 时仍正常触发上下文压缩
  - [x] `native` / `describe` / `auto` 三条路线与 `ReadAIImage` 回归通过

---

## 产物

实测原始数据：

```text
/tmp/model_image_token_glm_minimax_totp.json
/tmp/model_image_token_glm_minimax_totp.log
/tmp/model_image_token_controlled.json
/tmp/model_image_token_controlled.log
```

历史模型数据：

```text
/tmp/model_image_token_results_curl.json
/tmp/model_image_token_missing.json
```

任务清单和设计记录：

```text
docs/exec-plans/image-token-and-image-compression.md
```
