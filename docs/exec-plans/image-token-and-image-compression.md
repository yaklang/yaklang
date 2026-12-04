# 图片 token 估算与图片入口压缩任务清单

## 背景

当前工作分支：`feat/aicache-image-projection`

已有 PR：<https://github.com/yaklang/yaklang/pull/5629>

本地已完成但尚未推送：

```text
e13b26f29 fix(ai): dedupe repeated timeline image markers
```

该提交修复 review 指出的“同一张图被多个 Timeline item 引用时，预算按一张图计算，但 projection 实际发送多张图”的问题。

本轮任务不是 prompt/context 压缩，而是：

1. 更准确地估算图片 token；
2. 图片进入系统时统一做图片本身的缩放/压缩；
3. 图片压缩和后续上下文压缩明确分层。

## 当前已确认的实测结论

使用当前数据库中的三个主模型，真实请求 aibalance，测得的图片相关 token 增量如下。

单图增量 / 第二张边际：

| 模型 | 512 | 768 | 1024 | 1536 |
|---|---:|---:|---:|---:|
| glm-5.3-flash | 363 / 363 | 786 / 786 | 1,371 / 1,371 | 3,027 / 3,027 |
| memfit-minimax-m3 | 326 / 396 | 787 / 785 | 1,372 / 1,370 | 3,027 / 3,028 |
| kimi-k2.7-code | 359 / 371 | 782 / 794 | 1,367 / 1,382 | 3,031 / 3,021 |

当前三个模型的 `ImageTokenEstimator` 都为空，因此全部走 `conservative`：

| 尺寸 | 当前 conservative |
|---|---:|
| 512 | 1,280 |
| 768 | 2,560 |
| 1024 | 4,352 |
| 1536 | 9,472 |

结论：

- glm-5.3-flash 精确接近 28×28 网格：`ceil(side/28)^2 + 2`
- memfit-minimax-m3 也接近 28×28 网格；512 的两张图平均为 361，其余尺寸约 `ceil(side/28)^2 + 2`
- kimi-k2.7-code 同样接近 28×28 网格
- 当前 conservative 对这三个模型高估约 3.1–3.6 倍，会导致 1536 图片第 3 张就触发上下文压缩
- MiniMax 直连需要 `X-Memfit-OTP-Auth`；应用内由 aibalance gateway 自动生成

### 与当前 conservative 的差距

| 尺寸 | 当前 conservative | GLM 实际 | 高估 | MiniMax 实际 | 高估 |
|---|---:|---:|---:|---:|---:|
| 512 | 1,280 | 363 | 3.53× | 361 | 3.55× |
| 768 | 2,560 | 786 | 3.26× | 786 | 3.26× |
| 1024 | 4,352 | 1,371 | 3.17× | 1,371 | 3.17× |
| 1536 | 9,472 | 3,027 | 3.13× | 3,028 | 3.13× |

`VisualTokenLimit=24,000` 下，最多可容纳的图片数：

| 尺寸 | 当前 conservative | GLM | MiniMax |
|---|---:|---:|---:|
| 512 | 18 | 66 | 66 |
| 768 | 9 | 30 | 30 |
| 1024 | 5 | 17 | 17 |
| 1536 | 2 | 7 | 7 |

## 任务 1：模型级图片 token 估算

### 目标

用简单、稳定的几何估算替代“所有模型统一 conservative”，不实现完整视觉 tokenizer。

### 设计

在 `aimedia.EstimateImageTokens` 增加：

```text
grid32 = ceil(width/32) * ceil(height/32) + 2
grid28 = ceil(width/28) * ceil(height/28) + 2
```

保留：

```text
patch32
tile512
conservative
```

模型策略：

| 模型 | estimator |
|---|---|
| glm-5.3-flash | grid28 |
| memfit-minimax-m3 | grid28 |
| kimi-k2.7-code | grid28 |
| 未知模型 | conservative |

### 需要处理

- [ ] 新增 `grid28` / `grid32` estimator
- [ ] 同一 `image_id` 只计一次，不按 Timeline 引用次数重复计费
- [ ] `prepareImages` 和 `DescribeImage` 使用同一套 estimator 解析逻辑
- [ ] 空 estimator 时的已知模型 profile
- [ ] 未知模型继续 conservative
- [ ] 单元测试覆盖 512 / 768 / 1024 / 1536

### 注意

`DescribeImage` 当前写死：

```go
EstimateImageTokens(..., "conservative")
```

需要和主循环图片估算收敛，否则 native 和 vision 两条路线口径不一致。

## 任务 2：图片入口统一处理与图片压缩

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

新增统一的图片归一化：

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

优先复用已有配置：

- `AIImageInputConfig.MaxLongEdge`
- 可选新增单图 `MaxImageBytes`
- 视觉 token 用任务 1 的 estimator 辅助

暂不把 `MaxRequestBytes` 当作单图上限；它是整个请求的上限。

### 分层

```text
图片进入
  -> 图片级 normalize
  -> 写入 Timeline
  -> 组装 prompt
  -> 图片总量仍超过上下文阈值
       才触发现有 prompt/context 压缩
```

不要在图片入口直接触发 prompt 压缩。

## 任务 3：统一图片预算状态

### 需要

- [ ] 按唯一图片统计 token/bytes
- [ ] 同一张图多个 Timeline 引用只算一次、只发一次
- [ ] 图片压缩后更新预算
- [ ] 图片压缩和上下文压缩不要互相误触发
- [ ] 压缩请求自身不能再触发图片 ingress 压缩
- [ ] 避免每轮重复压缩抖动

## 任务 4：测试

- [ ] estimator：512 / 768 / 1024 / 1536
- [ ] 同一图片多 Timeline 引用只展开一次
- [ ] 大图 ingress 后缩小
- [ ] 小图不变
- [ ] 原图保留
- [ ] model view 用于 Timeline/prompt
- [ ] 图片总量超阈值后仍能进入上下文压缩
- [ ] 图片压缩不会触发 prompt 压缩

## 实施顺序

1. 推送 `e13b26f29`，回复 PR review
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

3. GLM / MiniMax / Kimi 的 estimator 是写入数据库模型配置，还是代码内置已知模型 profile？
   建议两者都支持：模型配置优先，空值时有已知模型兜底。

## 完成标准

- 三个主模型的图片 token 估算与实际数量同量级
- 大图进入系统后只保留一份可发送的 model view，不再反复派生
- 原图仍可查看/裁剪
- 图片过大只压缩图片，不误触发 prompt 压缩
- 相关测试通过，PR 更新
