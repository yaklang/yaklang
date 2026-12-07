# 图片 token 实测数据与目标分析

本文是当前图片 token 估算、图片入口压缩相关工作的单一记录文件，包含：

- 当前数据库主模型的真实测试数据
- 控制变量说明
- 与当前 `conservative` 算法的对比
- 目标设计
- 实施步骤和待确认项

## 当前背景

- 分支：`feat/aicache-image-projection`
- PR：<https://github.com/yaklang/yaklang/pull/5629>
- 本地已提交、尚未推送：
  - `63a9b9578 docs(ai): record image token measurements and estimator tasks`
  - `e13b26f29 fix(ai): dedupe repeated timeline image markers`

`e13b26f29` 修复了 review 指出的问题：同一张图片被多个 Timeline item 引用时，预算按一张图计算，但 projection 实际发送多张图。

当前要做的是两件不同的事：

1. 更准确地估算图片 token；
2. 图片进入系统时统一做图片本身的缩放/压缩。

注意：第 2 件不是 prompt/timeline 上下文压缩。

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

- `glm-5.3-flash`：精确接近 28×28 网格
  ```text
  ceil(side/28)^2 + 2
  ```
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

- `qwen4-max`：精确 32×32 网格
  ```text
  (side/32)^2 + 2
  ```
- `deepseek-v4.1-flash`：不是简单 28/32 网格，需要单独校准；暂时可用 `patch32` 作为偏安全上限
- 这两条数据用于未来 profile 保留，不改变当前三个主模型的 `grid28` 结论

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

## 目标 1：模型级图片 token 估算

### 目标

用简单、稳定的几何估算替代“所有模型统一 conservative”，不实现完整视觉 tokenizer。

### estimator

新增：

```text
grid28 = ceil(width/28) * ceil(height/28) + 2
grid32 = ceil(width/32) * ceil(height/32) + 2
```

保留：

```text
patch32
tile512
conservative
```

### 模型策略

| 模型 | estimator |
|---|---|
| glm-5.3-flash | grid28 |
| memfit-minimax-m3 | grid28 |
| kimi-k2.7-code | grid28 |
| qwen4-max | grid32 |
| deepseek-v4.1-flash | 单独校准，暂时 patch32 上限 |
| 未知模型 | conservative |

### 要求

- [ ] 同一 `image_id` 只计一次，不按 Timeline 引用次数重复计费
- [ ] `prepareImages` 和 `DescribeImage` 使用同一套 estimator 解析逻辑
- [ ] 空 estimator 时有已知模型 profile 兜底
- [ ] 未知模型继续 conservative
- [ ] 单元测试覆盖 512 / 768 / 1024 / 1536

### 当前不一致点

`DescribeImage` 当前写死：

```go
EstimateImageTokens(..., "conservative")
```

需要和主循环图片估算收敛，否则 native 和 vision 两条路线口径不一致。

## 目标 2：图片入口统一处理与图片压缩

### 目标

图片进入系统时统一做图片本身的归一化：

- 尺寸过大 -> 等比缩小
- 字节过大 -> 重新编码/降质
- 视觉 token 过大 -> 进一步缩小

不是触发 prompt/timeline 压缩。

### 当前问题

- 原图直接进入 catalog 和 ToolResult
- `MaxLongEdge` 只在发送前 `aimedia.Derive` 时生效
- 同一张大图可能反复 derive
- `VisualTokenLimit` 当前只触发上下文压缩，不压缩图片
- 入口分散：
  - `RegisterToolImages`
  - `ImportImageAttachment`
  - `inspect_image`
  - MCP image resource

### 设计

新增：

```go
type NormalizeOptions struct {
    MaxLongEdge int
    MaxPixels   int64
    MaxBytes    int64
}

type NormalizedImage struct {
    Original *Image
    Model    *Image
}
```

所有入口统一走：

```go
Config.IngestImage(ctx, source, img)
```

职责：

1. 校验、解码
2. 判断尺寸/字节是否超限
3. 等比缩放
4. 重新编码
5. 保留原图
6. 生成 model view
7. 返回 Timeline 应使用的图片引用

### 原图与模型图

建议保留两份：

```text
original   -> ReadAIImage(original) / inspect_image / 重新裁剪
model view -> Timeline / 主模型 / 缓存
```

不要让图片一进入就被不可逆覆盖。

### 阈值

优先复用：

- `AIImageInputConfig.MaxLongEdge`
- 可选新增单图 `MaxImageBytes`
- 视觉 token 用目标 1 的 estimator 辅助

`MaxRequestBytes` 是整个请求的上限，不应直接当作单图上限。

## 目标 3：分层

```text
图片进入
  -> 图片级 normalize
  -> 写入 Timeline
  -> 组装 prompt
  -> 图片总量仍超过上下文阈值
       才触发现有 prompt/context 压缩
```

不要在图片入口直接触发 prompt 压缩，也不要用 `VisualTokenLimit` 代替图片尺寸阈值。

## 测试清单

- [ ] estimator：512 / 768 / 1024 / 1536
- [ ] 同一图片多 Timeline 引用只展开一次
- [ ] 大图 ingress 后缩小
- [ ] 小图不变
- [ ] 原图保留
- [ ] model view 用于 Timeline/prompt
- [ ] 图片总量超阈值后仍能进入上下文压缩
- [ ] 图片压缩不会触发 prompt 压缩
- [ ] native / describe / auto 三条路线

## 实施顺序

1. 推送 `e13b26f29` 和文档提交，回复 PR review
2. 完成任务 1：estimator + profile + 测试
3. 完成任务 2：`aimedia.NormalizeImage` + `Config.IngestImage`
4. 接入 tool / attachment / inspect_image / MCP 入口
5. 处理图片预算和 context compression 的边界
6. 补测试和文档

## 待确认

1. 原图是否保留？
   建议保留，catalog 区分 `original` 和 `model view`。

2. 单图压缩阈值：
   - 只做 `MaxLongEdge`
   - 还是同时加 `MaxImageBytes`
   - 是否再加单图 `MaxVisualTokens`

3. estimator 配置方式：
   - 数据库模型配置优先
   - 空值时用已知模型 profile 兜底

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
