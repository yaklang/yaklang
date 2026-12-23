# 反编译对象库与语言抽象层设计（历史方案）

> **这是 2026-11-20 的设计稿，不是当前实现。** 下文的“现状”、测量数据和拟议命令均以设计时为准。
> 当前的 [`reify project` 二进制项目库](binary-project-store.md)缓存函数元数据与文本块，SSAIR 由 `reify.Save` 写入 `ssadb`。
> 本文提出的独立 SSA 二进制对象格式和 HIR 层不属于该实现。

原分支：`test/reify/large-binary-parse`
范围：只覆盖反编译链路（reify）。编译侧 code-scan 已有 ssadb，不在本文改动范围。

## 0. 结论

1. **对象库用独立格式，不复用 ssadb 的行式 schema。**
   复用 SSA 的语义与字段（opcode / operands / phis / args / types），不复用
   `ir_codes` 的一指令一行。理由见 §4：19M 条指令按行存约 13 GB，按函数对象存
   目标 40–80 MB（SSA 二进制 + zstd；文本 zstd 为 79 MB）。
2. **默认存四样：manifest、facts、SSA 二进制对象、source。**
   asm 与 LowIR 默认可重建、不存；LowIR 作为可选层，用于 SSA 失效后的再分析。
   **`ssairtext` 不是可回读的存储格式**：实测对真实输出 `ssairtext.Parse`
   直接失败（`unknown operand "phi [t9]"`）。SSA 对象需要自己的二进制编码。
3. **“只存 ssair”今天做不到；能落地的最小方案是 LowIR + facts + source。**
   最小目标只要求第二次不重跑 asm/lowir；实测 asm+LowIR 只占 15–30 秒，
   真正贵的是 facts（10–26 分钟）与逐函数转换（约占单函数成本 41%）。
   LowIR 文本有可用的 `lowirtext.Parse`，可以按函数回读；
   SSA 二进制 codec 完成后，才能用 SSA 对象替代 LowIR 做分析基座。
4. **SSA 与源码之间加一层 HIR（方案 B），HIR 只从 SSA 构建。**
   SSA 负责内存抽象与分析；HIR 负责 if/loop/try 等语言中立结构、变量与类型。
   C/Go/Python 只做 emitter。当前 C 渲染器把结构化和 `uint64_t` 文本混在一起；
   新增语言会复制 `structure.go`（789 行）与 `ssa2source.go`（1310 行）的大部分逻辑。
5. **对象库对本仓库的“二进制大项目测试”分支价值最大**，绝对收益来自
   60k–250k 函数的重复转换；`re-compile-vertify` 在流程形态上最需要按函数
   比对，但它的 testcase 只有 KB 级，绝对时间收益小。

## 1. 现状与实测基线

### 1.1 两套 SSA 的现状

| 侧 | 入口 | 持久化 | 数据形态 |
| --- | --- | --- | --- |
| 编译侧 | code-scan / yaklang 源码 | ssadb：`ir_programs`、`ir_codes`、`ir_const_pool_v1`、`ir_indices_v1`、`ir_offsets` | 一指令一行，可查询 |
| 反编译侧 | reify lift | 无 | 流式写 stdout；进程结束即丢 |

反编译侧当前只有流式输出：`Stream`（asm/lowir）和 `StreamSSA`（ssair/source）。
每次运行都从文件字节重新解码、重新转换、重新收集 facts。

### 1.2 实测（本分支，2026-11-20）

环境：31 GiB 内存，`GOMEMLIMIT=1536MiB`，串行执行。

| 输入 | 大小 | 函数 | 指令 | asm | LowIR | source |
| --- | --- | --- | --- | --- | --- | --- |
| task | 73 MB | 60,301 | 19,245,606 | 17.0 s / 264 MB | 15.0 s / 988 MB | 30 min 未完成 |
| buf | 80 MB | 68,000 | 19,840,517 | 16.5 s / 266 MB | 15.0 s / 1,018 MB | 30 min 未完成 |
| droid | 307 MB | 3,827 | 3,656,786 | — | 5.1 s / 196 MB | 619.8 s / 25.1 MB |
| yak | 317 MB | 251,429 | 83,655,881 | — | 364.7 s / 4.24 GB | 未跑 |

droid 的 619.8 s 包含约 436 s 磁盘等待，user CPU 183.7 s。

`source` 的耗时分解（探针，droid 3,827 函数，空 facts）：

| 阶段 | 时间 | 占比 | 说明 |
| --- | --- | --- | --- |
| `lowir2ssa.Convert` | 10.0 s | 30% | LowIR → YakSSA |
| `pass.ApplySelected` | 3.8 s | 11% | 类型/返回/参数推断 |
| `ssa2source.Render` | 19.4 s | 58% | 结构化 + 文本 |
| 合计 | 33.3 s | 100% | 8.7 ms/函数 |

真实 droid 运行 user CPU 183.7 s，比探针多约 150 s，差额是 facts 多轮重转换。
task/buf 的 30 分钟超时同样由 facts 轮次 + 逐函数转换主导，不是单个巨型函数。

文本压缩（zstd -3，T4）：

| 内容 | 原始 | 压缩后 | 比例 |
| --- | --- | --- | --- |
| LowIR 文本（task 前 200 MB） | 200 MB | 29.4 MB | 14.7% |
| ssair 文本（go_hello） | 14.0 MB | 2.33 MB | 16.6% |
| source 文本（task 前 20 MB） | 20 MB | 3.25 MB | 16.2% |

去重：

- task 的 60,301 个 LowIR 函数正文，**全部唯一**；完整函数文本重复只占 0.58%
  （5.7 MB / 988 MB）。
- 跨二进制、去掉地址后取样（task/buf 各前 150 MB）：6,538 / 6,697 个函数，
  交集 5,195，Jaccard 0.646。样本偏向 Go 标准库，不能外推到全量。

### 1.3 目标

- 300 MB 级二进制反编译一次后，下一次渲染或分析不重跑 asm/lowir。
- 第二次运行从磁盘取，峰值内存不超过首次的 2 倍。
- 目标场景是 60k–250k 函数；设计要为这个量级服务，而不是为 KB 级 fixture。

## 2. 存什么

### 2.1 分层

| 层 | 内容 | 重建成本 | 默认 | 理由 |
| --- | --- | --- | --- | --- |
| L0 input | 路径、大小、sha256、format、arch、language | 读文件头 | 存 | 缓存键的根；不复制原始字节 |
| L0 boundary | 函数边界、符号名、字符串表、section 表 | 秒级 | 存 | 小；没有它无法定位函数 |
| L1 asm | 汇编文本 | 17 s / 264 MB | 不存 | 派生；文本大，收益低 |
| L2 lowir | 归一化机器 IR | 5–15 s / 0.2–1 GB | 可选 | 派生；文本可被 `lowirtext.Parse` 回读，是今天唯一可重载的分析基座 |
| L3 ssa0 | 转换后、facts pass 前的 SSA | 30% 单函数成本 | 可选 | 事实无关，可复用于不同 facts；需要二进制 codec |
| L3 ssa1 | facts pass 后的最终 SSA | 41% 单函数成本 | 存 | 渲染与分析的主对象；需要二进制 codec |
| L3 ssair text | 现有 `ssairtext` 输出 | 仅格式化 | 不存 | 只用于展示；实测不能回读成 Program |
| L4 facts | 跨函数摘要（返回类型、参数数、void、调用边） | 10–26 min | 存 | 最贵的派生数据，必须缓存 |
| L4 source | 每函数源码文本 | 58% 单函数成本 | 存 | 渲染缓存；秒开 |
| L5 hir | 语言中立结构化 IR（只从 SSA 派生） | 结构化成本 | 可选 | 多语言 emitter 的共享层（§8） |
| idx | pack 偏移索引、catalog 索引 | 扫 pack | 不存 | 纯索引，可重建 |

“不存”的判定只有两条：

1. 重建成本远小于存储收益（asm、pack idx、catalog 索引）。
2. 纯派生且体积随输入线性放大（asm；LowIR 默认不存，作为可选层）。

注意：**所有反编译产物都是派生的**。对象库本质是缓存，不是事实来源。
唯一的事实是输入字节和工具版本。因此每个对象都必须可丢弃、可重建，
不允许出现“对象库损坏后无法重算”的路径。

### 2.2 最小方案：只存 SSA

定义“只存 SSA”为：每函数一份最终 SSA（ssa1）+ 一份 facts。
不存 asm、LowIR、source、hir。

**前提：SSA 必须能被回读。** 现有两条路都不满足：

- `ssairtext.Format` 的输出，`ssairtext.Parse` 无法解析。实测 go_hello 的
  真实输出在解析到 `phi [t9]` 时报 `unknown operand`。该包自述是
  “smaller than the printer output; unsupported forms fail loudly”。
- `lowirtext.Parse` 可以按函数回读：go_hello 抽样 494 个、droid 抽样 479 个
  函数，0 失败。但 LowIR 不是 SSA，回读后仍要跑转换。

因此“只存 SSA”要新增一个**二进制 SSA 序列化器**（直接序列化
`ssa.Function` 的 opcode/operands/results/phis/blocks/types，不经过文本）。
这是本方案的主要实现成本，估 500–800 行，另加版本化与 golden 测试。

| 指标 | task（73 MB） | droid（307 MB） | yak（317 MB） |
| --- | --- | --- | --- |
| SSA 文本原始（仅参考） | ~480 MB | 90.9 MB | ~2.1 GB |
| SSA 二进制原始（8–12 B/指令，未验证） | ~150–230 MB | ~30–44 MB | ~670 MB–1.0 GB |
| SSA 二进制 zstd（压缩率 25–35%，未验证） | ~40–80 MB | ~8–15 MB | ~170–350 MB |
| facts | ~15 MB / 压缩 3 MB | ~1 MB / 0.2 MB | ~60 MB / 12 MB |
| 磁盘合计 | ~45–85 MB | ~8–17 MB | ~185–365 MB |
| 第二次渲染 | 跳过解码+转换+passes，仍跑 render（约 5 min） | 约 20–30 s | 约 30–60 min |
| 第二次分析 | 可用；pass 已应用 | 可用 | 可用 |
| 实现成本 | SSA codec + facts + catalog + pack：约 2–2.5k 行 | 同左 | 同左 |

这个方案满足“不重跑 asm/lowir”，也能跳过转换与 facts。
但 task 的第二次渲染仍要跑 58% 的单函数成本，约 5 分钟；yak 约 30–60 分钟。
它没有消除 render。

### 2.3 今天可落地的最小方案：LowIR + facts + source

在 SSA codec 完成前，LowIR 文本是唯一“写出后能读回”的中间层。
它比 asm 高一层，回读后不需要重新反汇编；配合 facts 与 source，
第二次渲染可以直接取 source，分析可以按函数解析 LowIR 再转换。

| 指标 | task | droid | yak |
| --- | --- | --- | --- |
| LowIR 文本 / zstd | 988 MB / 145 MB | 196 MB / 29 MB | 4.24 GB / 640 MB |
| facts（估算） | ~15 MB / 3 MB | ~1 MB / 0.2 MB | ~60 MB / 12 MB |
| source 文本 / zstd | ~110 MB / 18 MB | 25.1 MB / 4 MB | ~575 MB / 93 MB |
| 磁盘合计 | ~166 MB | ~33 MB | ~745 MB |
| 第二次渲染 | 直接读 source，秒级 | 秒级 | 约 10–20 s（I/O 主导） |
| 第二次分析 | 按函数解析 LowIR，重跑转换（30%）+ passes（11%） | 约 12 s | 约 10–25 min |
| 实现成本 | LowIR 对象 + facts + source + catalog + pack：约 1.5–2k 行 | 同左 | 同左 |

这是**当前代码状态下**能满足 300 MB 目标的最小方案：
不重跑 asm/lowir，不重跑 facts，渲染直接取 source。
代价是分析路径仍要跑 LowIR→SSA 转换。

### 2.4 推荐方案：SSA 二进制 + facts + source

SSA codec 完成后，用 SSA 对象替换 LowIR 作为分析基座。

| 指标 | task | droid | yak |
| --- | --- | --- | --- |
| SSA 二进制 + facts | ~45–85 MB | ~8–17 MB | ~185–365 MB |
| source 原始 / zstd | ~110 MB / 18 MB | 25.1 MB / 4 MB | ~575 MB / 93 MB |
| 磁盘合计 | ~63–103 MB | ~12–21 MB | ~280–460 MB |
| 第二次渲染 | 读 18 MB + 写正文，秒级 | 秒级 | 约 10–20 s |
| 第二次分析 | 直接反序列化 SSA，跳过转换 | 约 3–5 s | 约 1–3 min |
| 增量重渲染（改 emitter） | 有 SSA，重跑 render；无 facts 轮次 | 约 20 s | 约 30–60 min |
| 实现成本 | 最小方案 + SSA codec + source blob + emitter 版本键 | 同左 | 同左 |

这是 v1 推荐默认值。source 是纯文本对象，写入成本低；它把“第二次渲染”
从分钟级降到秒级，是收益/成本比最高的一层。

### 2.5 全层方案：再加 LowIR 与 asm

| 指标 | task | droid | yak |
| --- | --- | --- | --- |
| 推荐方案 | ~63–103 MB | ~12–21 MB | ~280–460 MB |
| + LowIR zstd | +145 MB | +29 MB | +640 MB |
| + asm zstd（按 13.7 B/指令、15% 压缩估） | +40 MB | +8 MB | +175 MB |
| 合计 | ~248–288 MB | ~49–58 MB | ~1.10–1.28 GB |
| 额外收益 | SSA 失效后省 15 s 解码；反汇编失效时省 17 s | 省 5–10 s | 省 60 s |
| 额外成本 | LowIR/asm 编码与解析、失效级联、容量约 2.5–3 倍 | 同左 | 同左 |

结论：asm 不存。LowIR 是否保留取决于是否先做 SSA codec：
没有 codec 时 LowIR 是必需层；有 codec 后 LowIR 降为可选（`--store-lowir`），
只在“分析器要直接读 LowIR”或“SSA 版本频繁变动”的场景打开。

### 2.6 方案对比总表

| 方案 | 存什么 | 磁盘（task / droid） | 第二次渲染 | 第二次分析 | 实现成本 |
| --- | --- | --- | --- | --- | --- |
| 只存 SSA | ssa1 + facts | 45–85 MB / 8–17 MB | 约 5 min / 20–30 s | 跳过转换，直接读 SSA | SSA codec + catalog + pack，约 2–2.5k 行 |
| 推荐 | SSA + facts + source | 63–103 MB / 12–21 MB | 秒级 / 秒级 | 同上 | 只存 SSA + source blob + 版本键，约 +200 行 |
| 全层 | 推荐 + LowIR + asm | 248–288 MB / 49–58 MB | 秒级 | 同上；SSA 失效时可从 LowIR 重转 | 全层 + 失效级联 + 编码/解析，约 +0.5–1k 行 |
| 今天的过渡方案 | LowIR + facts + source | 166 MB / 33 MB | 秒级 | 按函数解析 LowIR，重跑转换 | LowIR 对象 + catalog + pack，约 1.5–2k 行 |

结论：**只存 SSA 是“够用”的下限，推荐方案只多 200 行实现、约 20% 磁盘，
就把第二次渲染降到秒级。** 全层的额外磁盘主要花在 LowIR 上（+145 MB），
asm 只多 40 MB 但收益只有几秒，不推荐默认开启。

### 2.7 键与失效

四级键，逐级复用：

```text
input_key   = sha256(file bytes) + size + format + arch + loader_version
facts_key   = input_key + facts_pipeline_version + options
ssa_key     = facts_key + pass_list + converter_version
source_key  = ssa_key + emitter_version + target_language
```

- 换 emitter：只失效 source；SSA/facts 复用。
- 换 pass：失效 SSA 与 source；facts 仍可复用（facts 只依赖三个前置 pass）。
- 换工具提交：默认全部失效。可用 `--store-reuse-version` 放宽，风险自负。
- 换输入：全部失效。

每个对象头记录 `format_version` 与 `tool_version`。未知版本按未命中处理，
不报错、不崩溃。

## 3. 存储格式

### 3.1 目录布局

```text
<store>/
  objects/
    ab/cdef...              # 松散对象
    pack/pack-<sha>.pack
    pack/pack-<sha>.idx
  catalog.db                # SQLite，WAL
  tmp/
  LOCK
```

默认位置 `os.UserCacheDir()/reify/store`，可用 `--store` 覆盖。
对象库不放在输入目录，不修改输入文件。

### 3.2 松散对象

```text
magic   "RYO1"        4 B
kind    u8            1 B    manifest/facts/ssa/source/lowir/asm/hir
flags   u8            1 B    bit0 zstd, bit1 delta
size    u64           8 B    解压后字节数
crc32   u32           4 B    解压后校验
payload               zstd(kind-specific bytes)
```

文件名 = `sha256(kind || payload)` 的十六进制，前两位做目录。
对象内容不含绝对路径、时间戳、随机数；同一输入必须得到同一哈希。

### 3.3 pack 与索引

```text
pack:
  "RYPK" u32 version
  u32 object_count
  entries...
  sha256(pack 内容)

entry:
  u8 flags            # type + OFS_DELTA / REF_DELTA
  varint stored_size
  varint original_size
  payload             # zstd frame 或 delta 指令

idx:
  "RYIX" u32 version
  u32 fanout[256]     # 累积计数，二分定位
  u8  oid[count][32]  # 按 oid 排序
  u32 offset[count]   # pack 内偏移；>4 GB 用 u64 表
  u32 crc[count]
  sha256(idx 内容)
```

与 .git 的对应：

| .git | 本设计 | 说明 |
| --- | --- | --- |
| loose object | `objects/xx/…` | 同样的两级目录、同样按内容寻址 |
| packfile | `pack-*.pack` | 同样把多个对象合并成一个顺序文件 |
| pack idx v2 | `pack-*.idx` | fanout + 排序 oid + 偏移 + CRC |
| OFS_DELTA | 同 | 基对象在同一个 pack 内，存相对偏移 |
| REF_DELTA | 同 | 基对象用 oid 引用，可跨 pack |
| `git gc` | `reify store gc` | 合并松散对象、删无引用 pack |
| `git fsck` | `reify store fsck` | 校验哈希、CRC、悬挂引用 |

差异：git 的 blob 是用户内容，必须逐字节保真；reify 的对象是派生数据，
可以按格式版本重建。因此 reify 允许 `fsck` 删除损坏对象并重算，git 不允许。

### 3.4 规范化与去重

直接对现有文本做内容寻址，去重率接近零：LowIR 文本含绝对地址、块地址、
函数名，同一段代码在不同二进制里字节不同。实测 task 内部完整函数文本重复
只有 0.58%。

要获得跨二进制去重，对象必须先规范化：

- 函数内地址改为相对函数入口的偏移。
- 调用目标改为符号名（无符号时用 `sub_0x…` 的稳定名）。
- 块按 RPO 重新编号；SSA 值按定义顺序重新编号。
- 常量进入每程序的常量池，对象内只存池索引。
- 字符串进入符号表，对象内只存索引。

规范化后取样（task/buf 前 150 MB）Jaccard 0.646。这个数字偏向 Go 标准库，
全量未验证。设计上按“可能 30–60% 共享”预留，不按 65% 做容量承诺。

`ssairtext` 的输出含绝对地址，而且**不能回读**：`ssairtext.Parse` 对真实输出
报 `unknown operand "phi [t9]"`。它只适合调试打印，不能作为对象 payload。
SSA 对象必须用独立的二进制编码；编码时同时做规范化（相对地址、RPO 编号、
常量池/符号表索引），这样去重与体积收益才能同时拿到。

### 3.5 相似函数 / 块的 delta

- 精确去重之后，再对 `(arch, shape_hash)` 相同的函数做 delta。
  `shape_hash` = opcode 序列 + 块数 + 指令数的哈希。
- delta 指令沿用 git 的 copy/insert 两段式；链深上限 16；delta 大于基对象
  50% 时放弃，直接存全文。
- 块级 delta 只对大于 1 KB 的块启用，避免小对象开销。
- 先做整对象 zstd + 每程序 64 KB zstd 字典；delta 在实测收益 >10% 后再开。

原因：单二进制内部精确重复只有 0.58%，delta 的收益主要来自“相似但不相同”
的函数（Go wrapper、错误分支、Rust 单态化）。这部分没有实测数据，不能先承诺。

## 4. 索引与 ssadb 的关系

### 4.1 不复用 ssadb 的 schema

| 维度 | ssadb `ir_codes` | 本设计 |
| --- | --- | --- |
| 粒度 | 一指令一行 | 一函数一对象 |
| task 规模 | 19.2M 行 | 60,301 个对象 |
| 单行/对象开销 | 约 500–800 B + 索引 | 1–2 KB 压缩后 |
| 估算磁盘 | 13–16 GB | 40–80 MB（SSA 二进制目标；文本 zstd 为 79 MB） |
| 写入 | 批量事务、行级 upsert | 顺序追加 pack |
| 读取 | 按 code_id 行查询 | oid → pack idx → mmap |
| 去重 | 无 | 内容寻址 + 规范化 |
| 并发 | SQLite 单写、WAL | 单写 + 只读 mmap |
| 用途 | 查询/规则执行 | 冷启动渲染 |

不复用的具体理由：

1. **写放大**。ssadb 的 4.6 GB / 5.4M 行是源码项目实测；反编译 task 有 19.2M
   条指令，按同比例约 16 GB。对象库压缩后 40–80 MB，差 200–400 倍。
2. **读取路径不匹配**。渲染只需要“按函数取一段连续字节”。行式表要按
   code_id 逐行取，再在内存里重建函数，是 N+1 查询。
3. **没有内容寻址**。ssadb 的 code_id 是程序内编号，跨二进制无法去重；
   对象库的 oid 是内容哈希。
4. **锁与生命周期**。ssadb 是单写 SQLite，长事务会阻塞读；对象库的 pack
   是不可变文件，读路径无锁。
5. **字段不对齐**。`ir_codes` 的 `SourceCodeStartOffset`、`Variable`、
   `ObjectMembers` 等字段服务源码 SSA；二进制函数没有这些语义。
6. **Overlay 语义不同**。ssadb 的增量是源码文件层；对象库的增量是函数内容层。

### 4.2 复用什么

- **SSA 语义**：继续用 `ssa.Program` / `ssa.Function` 作为转换结果，不另造 IR。
- **字段集合**：对象序列化沿用 `IrCode` 的核心字段（opcode、operands、
  results、phis、args、blocks、types），只是打包成函数 blob。
- **常量池思路**：`ir_const_pool_v1` 的“文本只存一次”直接借用，作为每程序
  的 `strings` 对象。
- **facts 扩展调用边**：现有 `Facts` 已有 ReturnPointer/UsedResults/Arities/
  ReturnTypes/VoidFunctions；`collectFacts` 内部还维护了 `callees`。把
  caller→callee 边表一起落盘，分析可以在不加载全部 SSA 的情况下做调用图
  过滤。边表按函数名索引，重名函数会合并；这与现有 facts 的名称键限制一致，
  在 catalog 里用 `(address, mode)` 保留精确身份。
- **不复用行编码**：也可以把 `IrCode` 行序列化成 blob，但行布局是为查询设计的：
  约 50 列、大量空字段、JSON 数组文本，按对象存仍是 500–800 B/指令；而
  `code_id` 外键、program 作用域等 DB 语义在对象库里没有意义。只复用字段名
  与含义，不复用行编码。
- **可选桥接**：`reify store export-ssadb --program <id>` 把某函数的 SSA 对象
  物化成 `ir_codes` 行，供 syntaxflow 查询。默认不写，避免两套存储同时膨胀。

### 4.3 catalog

单独一个 SQLite 文件，WAL，单写多读：

```sql
programs(
  program_id TEXT PRIMARY KEY,      -- input_key 的十六进制
  input_path TEXT, input_sha256 TEXT, input_size INTEGER,
  format TEXT, arch TEXT, language TEXT,
  tool_version TEXT, options_json TEXT,
  manifest_oid TEXT, facts_oid TEXT,
  created_at INTEGER, last_used_at INTEGER, bytes INTEGER
);

functions(
  program_id TEXT, function_id INTEGER,
  address INTEGER, size INTEGER, name TEXT, boundary_source TEXT,
  shape_hash TEXT,
  ssa_oid TEXT, source_oid TEXT, lowir_oid TEXT, hir_oid TEXT,
  ssa_bytes INTEGER, source_bytes INTEGER,
  PRIMARY KEY(program_id, function_id)
);
CREATE INDEX idx_functions_name ON functions(program_id, name);
CREATE INDEX idx_functions_addr ON functions(program_id, address);

packs(pack_oid TEXT PRIMARY KEY, path TEXT, objects INTEGER, bytes INTEGER, created_at INTEGER);
```

- catalog 只存 oid，不存 pack 偏移；对象偏移只在 pack idx 里，重新打包不需要
  改 catalog。需要快速定位时用进程内 `(pack, offset)` 缓存加速，重启后由
  idx 重建。
- 函数行只在首次写入时插入，后续命中只更新 `last_used_at`（按程序批量更新，
  不按函数更新，避免 60k 次写）。
- 对象内容永不进 SQLite；避免大 blob 与 vacuum。
- `function_id` 是程序内按地址排序的稠密序号，不是 LowIR 的局部 ID：
  LowIR 的 ID 只在一个 boundary/批次内有效。唯一地址冲突（PLT 别名、
  ARM/Thumb 同地址）由 `(address, mode)` 区分，序号仍唯一。
- 按名字查找走 `idx_functions_name`；重名函数返回多行，由调用方选择。

## 5. 读写路径

### 5.1 流式写入

`Stream` / `StreamSSA` 已经是逐函数处理，写入点天然对齐：

```text
for each function:
    bytes := serialize(function)          # 序列化时就计算哈希
    if store.Has(kind, bytes.hash): skip
    store.Put(kind, bytes)                # 追加到 run pack 缓冲
```

- 大跑（>1,000 函数）直接写 run pack，不写松散对象：60k 个松散文件会造成
  inode 与 fsync 压力。
- 小跑或增量（<1,000 函数）写松散对象，便于单函数更新。
- run pack 缓冲 8 MB，顺序追加；结束时写 idx、fsync、rename。
- facts 收敛后写一个对象；manifest 在第一次写入前写。
- catalog 在每个 pack 完成后一个事务提交。

### 5.2 异步 pack

- 触发：run pack 达到 64 MB、对象数达到 10k、或运行结束。
- 单写 goroutine，按 `(kind, shape_hash)` 排序后顺序写；不阻塞渲染。
- 完成后：fsync pack → rename pack → fsync idx → rename idx → 删除松散对象
  → catalog 事务。
- 崩溃在任意一步都只会留下未引用对象；不会产生悬挂 oid。
- 合并（repack）：垃圾对象超过 30%，或 pack 数超过 64。
- 长跑每完成一个 pack 就提交 catalog，因此进程被杀后已封包的函数可以复用；
  未封包的函数下次重算。

### 5.3 只读路径

```text
oid -> catalog? (只有 manifest/facts 需要) -> pack idx 二分 -> mmap 切片
    -> 校验 crc -> zstd 解压 -> LRU 插入
```

- pack 文件用 `mmap` 只读映射；idx 也 mmap。
- 解压后的对象进有界 LRU：默认总预算 256 MB，按 kind 分配
  （SSA 128 MB、source 64 MB、其他 64 MB）。
- source 对象通常只读一次，LRU 允许直接淘汰，不占长期预算。
- 并发读用 singleflight 合并同一 oid 的解压。
- `RenderFunctionTo` 按函数取 source；未命中则取 SSA，跑 passes，渲染，
  回写 source。回写是异步的，不阻塞输出。

### 5.4 300 MB 目标的实际路径

droid（307 MB）第二次运行：

1. 顺序读全文件算 sha256（307 MB；页缓存命中约 0.3 s，冷盘由带宽决定）。
2. 查 catalog → manifest、facts。
3. 遍历函数，按 source_oid 取 25 MB 文本；未命中则取 SSA 对象
   （文本 91 MB；二进制目标 30–44 MB）。
4. 输出 25 MB。

预计 2–5 s（I/O 主导），不触碰 asm/LowIR，不跑 facts。首次 619.8 s。
冷盘时第 1 步可能占分钟级；这是输入读取成本，不是反编译成本。

如果 emitter 变了但 SSA 没变：跳过 facts 与转换，重跑 render，约 20 s。
如果 pass 变了：facts 仍在，SSA 失效，从 LowIR 重转；LowIR 若未存，先花
5 s 解码。

## 6. 取舍与风险

### 6.1 写放大

- 松散对象：每对象 2 次 fsync（tmp + rename），60k 对象不可接受 → 用 run pack。
- run pack：一次顺序写 + 一次 idx 写 + 一次 fsync，写放大接近 1。
- catalog：每 pack 一个事务；不按函数提交。
- zstd -3 的 CPU 成本：200 MB 用 0.14 s（T4），可忽略。

### 6.2 pack 时机

- 运行中不 repack；只在结束时合并。
- 下一次运行的读取可能跨多个 pack；idx 二分后顺序读，影响小。
- 后台 repack 必须拿写锁；与正在运行的 lift 冲突时排队，不抢锁。

### 6.3 崩溃一致性

- 对象先落盘（fsync + rename），catalog 后提交。
- 崩溃只会留下孤儿对象，`fsck` 可清理；不会出现 catalog 指向不存在的 oid。
- pack 的 idx 最后 rename；idx 缺失时整个 pack 视为不存在。
- 对象头带 crc32 与解压后大小；解压前校验上限，防 zip bomb。

### 6.4 去重率预估

| 场景 | 预估 | 依据 |
| --- | --- | --- |
| 同一输入重跑 | 100% | input_key 相同 |
| 同工具、同输入、换输出模式 | 100% | facts/SSA/source 全部命中 |
| 换 emitter | SSA 100%，source 0% | source_key 含 emitter 版本 |
| 同 Go 版本的两个二进制 | 30–60%（未验证） | 取样 Jaccard 0.646，偏向标准库 |
| 单二进制内部 | 0.6% | task 实测 |
| 换工具提交 | 0% | 默认保守失效 |

保守容量规划：按“同输入 1 份 + 跨二进制共享 30%”估算。
task+buf 两个 73/80 MB Go 二进制，SSA+source 合计约 130–200 MB；
共享 30% 后约 90–140 MB。

### 6.5 其他风险

- **工具版本抖动**：开发期提交频繁，默认全失效会让缓存几乎不命中。
  提供 `--store-reuse-version`，只对显式验证过的版本组合放宽。
- **对象格式演进**：格式版本进对象头；不兼容时按未命中重算，不迁移。
- **磁盘上限**：`--store-max-bytes`，按 `last_used_at` 淘汰整个 program；
  不淘汰正在使用的 program。
- **并发**：`LOCK` 文件 flock 串行化 catalog 写；每个进程写独立的
  `run-<pid>-<rand>.pack`，结束时合并。读者不拿锁，只读已 rename 的 pack。
- **隐私**：catalog 记录输入路径；`--store-no-path` 只存哈希。
- **可调试性**：对象是二进制；提供 `reify store cat <oid>` 解码为文本，
  否则线上问题无法定位。

## 7. 与现有流式改造的衔接

### 7.1 现有流式的边界

- `Stream`：asm/lowir，逐函数解码、格式化、写出；峰值 = 最大函数。
- `StreamSSA`：先 `collectFacts`（1–4 轮，逐函数转换），再逐函数
  convert → passes → render → release；峰值 = 最大函数 + facts。
- 两者都已经“按函数”处理，是对象库的天然写入点。

### 7.2 接入点

`Stream`（asm/lowir）：`--store-lowir` 时在写出正文的同一个循环里写
LowIR 对象；asm 不写。manifest 只在第一次写入前写一次。
`StreamSSA` 的计数 walk 与渲染 walk 共用同一批 boundary，LowIR 对象在
计数 walk 里写，渲染 walk 只读。

```text
StreamSSA:
  manifest := store.LoadManifest(input_key)
  facts    := store.LoadFacts(facts_key)        // 命中则跳过 collectFacts
  if facts == nil:
      facts = collectFacts(...)                 // 首次路径
      store.PutFacts(facts)                     // 先落盘，渲染中断也不丢
  for each boundary:
      fnKey := (program_id, function_ordinal)
      if src := store.LoadSource(fnKey); src != nil:
          write(src); continue                  // 最快路径
      // v1：SSA 二进制对象；v0：LowIR 对象 + 转换
      ssa := store.LoadSSA(fnKey)               // 次快路径（codec 完成后）
      if ssa == nil {
          if ir := store.LoadLowIR(fnKey); ir != nil {
              ssa = convert(ir)                 // v0 回退，只跑转换
          } else {
              ssa = convertOne(...)             // 首次路径
              store.PutLowIR(ir, lowir_key)
          }
          store.PutSSA(ssa, ssa_key)
      }
      applyPasses(ssa, facts)
      src = render(ssa)
      store.PutSource(src, source_key)
      write(src)
```

facts 在渲染开始前落盘：task 的 facts 要 10–26 分钟，如果等渲染结束再写，
进程中断就全部丢失。source/SSA 对象逐函数写，长跑被杀后已完成的函数仍可复用。，`collectFacts` 的每一轮也可以把 `ssa0` 写入对象库；
下一轮直接读 ssa0，只跑 passes。这样即使首次运行，也能把 30% 的转换成本
省掉一部分。ssa0 默认关闭（磁盘换时间），`--store-ssa0` 打开。
codec 未完成时，v0 只能复用 LowIR：存 LowIR，回读后重新转换。

### 7.3 CLI

```text
--store <dir>          启用对象库（默认关闭还是默认开启，见下）
--no-store             禁用
--store-lowir          额外存 LowIR
--store-ssa0           存 facts pass 前的 SSA
--store-max-bytes N    容量上限
--store-rebuild        忽略命中，全部重算并覆盖
--store-gc             运行后回收
```

默认策略建议：**首次发布默认关闭，验证一致性后默认开启**。
理由：对象库改变“输出从哪来”，必须先证明命中与未命中的输出逐字节一致；
在默认开启前，用 `--store` 显式验证一个版本周期。

### 7.4 正确性门禁

- 对同一输入，`--store` 首次运行与 `--no-store` 输出必须逐字节一致。
- 第二次运行（全命中）输出必须与第一次逐字节一致。
- 对象损坏注入测试：截断 pack、翻转字节、删 idx，必须回退重算而不是输出错文。
- 现有 39 个 reify 测试包全部通过。

## 8. SSA 与源码之间的语言抽象层（HIR）

### 8.1 现状：直接生成（方案 A）

当前 `ssa2source` 的实际结构：

- `structure.go`（789 行）计算支配树、循环、if/merge，然后**直接往
  `strings.Builder` 写文本**；`emitIf`、`emitLoop`、`renderBlockInstructions`
  同时做结构化和 C 格式化。
- `ssa2source.go`（1310 行）里内联 `uint64_t`、`void *`、`int64_t` 等 C 类型；
  `*(void *)(unknown)` 这类文本直接拼在渲染函数里。
- `pass/`（约 2,000 行）做类型与返回推断，产出的是 SSA 层面的类型，不是
  语言中立的程序结构。
- struct-recover 分支的 `csource`（约 5,800 行）另有一套 C 专用 Model，
  从 LowIR 直接生成 C；两套 C 渲染器已经出现重复。
- struct-recover 的 `ssamachine` 是分支内的临时 side table，保存 SSA 转换时
  折叠掉的内存访问与 frame。它证明内存事实目前没有进入 SSA 本体；目标是把
  这些分析下沉到 SSA 的内存抽象，HIR 不再直接消费 side table。
- 因此 HIR 的构建接口只接收 SSA。LowIR、`ssamachine`、`csource` 的 Model
  都不进入 HIR。

这是典型的方案 A：SSA → 目标语言文本，结构化与格式化耦合。

### 8.2 两条路线

**A. 直接从 SSA 生成 C / Python / Go**

每种语言一个渲染器：各自做支配树、循环识别、phi 消除、变量命名、
类型映射、内存访问格式化、运行时调用。

**B. SSA → HIR → 各语言 emitter**

HIR 保存：函数、参数、变量、结构化控制流树（if/loop/try/switch）、类型、
内存引用、调用。内存不再以机器 load/store 出现，而是 SSA 内存分析给出的
对象/区域/路径；每种语言只做 HIR → 文本，加一个语言 profile（类型拼写、
运行时函数、GC/所有权策略）。

### 8.3 五个问题

#### 1）控制流结构化放在哪一层，三种语言能否共用

放在 HIR。C、Go、Python 都有 if/while/for/switch/break/continue，
结构化结果可以直接共用。

- 循环：从 SSA 的 loop header / latch / exit 还原为 `Loop{Kind, Init, Cond,
  Body, Post}`；`Kind` 取 while / do-while / for。`Kind` 是语义提示：
  Go 没有 do-while、Python 没有 for(;;)，各自 emitter 用 while/break 降级。
- 分支：`If{Cond, Then, Else}`；merge 处的 phi 在 HIR 里消解为赋值。
- switch：SSA 里是连续比较链；在 HIR 做一次 switch 恢复，三种语言都能输出。
- 不可归约 CFG：HIR 保留 `Dispatch{State, Cases}`（状态机），C 可输出
  goto，Go/Python 输出循环 + switch。不要在各自 emitter 里各写一套。
- try：异常也属于控制流。SSA 的异常边、throws、defer/cleanup 信息在 HIR
  恢复成统一的 `Try{Body, Catch[], Finally}`；没有异常边的调用保持普通
  `Call`。C 没有 try，emitter 降成错误返回、goto cleanup 或 setjmp；
  Go 降成 panic/recover；Python 直接输出 try/except/finally。语义在 HIR
  保留，语法由 emitter 决定。

结构恢复的质量标准：

- 优先恢复 `if/else`，不要保留裸条件跳转。
- 优先恢复 `for/while`，不要保留 label + goto。
- 连续比较链恢复成 `switch`；不要留成一串 `if`。
- 有异常边/throws/defer 时恢复 `Try{Body, Catch, Finally}`；没有就保持
  普通 `Call`，不伪造 try。
- 多出口、提前 return、break/continue 要落在正确层级；不能靠重复尾部
  代码绕过结构化。
- 结构化失败时降级为 `Dispatch`，不生成错误结构。

结论：if/loop/switch/try 都在 HIR 从 SSA 的 CFG 与异常边恢复一次，
三种语言共用结构；emitter 只做语法降级。

#### 2）内存模型差异在哪一层消解

HIR 不保存机器地址、宽度、字节序，也不出现机器 load/store。内存抽象在 SSA
层完成，HIR 只消费分析结果：

- **SSA 内存分析负责**：地址/偏移、宽度、符号、别名、栈槽与全局区分、
  结构体字段与数组步长、读写集合。
- **HIR 只看到语言中立的内存引用**：`MemRef{Base, Path, Type}`。
  `Path` 是字段/索引路径，`Base` 是 SSA 内存对象或变量。
  读是 `MemRef` 表达式，写是 `Assign{Target: MemRef}`。
- `Alloc{Size, Align}` 与 `Copy` 保留为语义操作；是否需要 malloc/free、
  new、GC 由 emitter profile 决定。
- 指针算术在 SSA 内存分析里已经折成 `MemRef` 的偏移或索引；HIR 不出现
  `ptr + n` 这类机器表达式。

语言差异放在 emitter 的 profile + 后端 pass：

| 差异 | C | Go | Python |
| --- | --- | --- | --- |
| 内存引用 | `p->f` / `a[i]` | `s.f` / `a[i]` / `unsafe` | `obj.f` / `mem[i]` |
| 结构体 | 原生 struct | 原生 struct（值语义） | class + `struct.pack/unpack` |
| 数组 | 指针/数组 | slice | list 或 `array` |
| 分配释放 | `malloc/free` | `new`，GC | 对象，GC |
| 未类型化内存 | `char*` | `[]byte` / `unsafe.Pointer` | `bytearray` / `memoryview` |

引用计数/GC **不在 HIR 做**：HIR 只标 `Alloc` 与 `Ownership` 事实；
是否需要 retain/release 由 C profile 决定（默认不做），Go/Python 不需要。

#### 3）代码复用与维护成本

以当前代码量为基准：

| 工作项 | A：每种语言重做 | B：HIR 共用 |
| --- | --- | --- |
| 支配树/循环/if 结构化 | 789 行 × N | 789 行一次 |
| phi 消解/变量命名 | 约 300 行 × N | 一次 |
| 类型映射/内存格式化 | 约 500 行 × N | profile 约 100 行 × N |
| 文本 emitter | 约 400 行 × N | 约 400 行 × N |
| 运行时/类型 profile | 约 300–600 行 × N | 约 300–600 行 × N |
| 新增第 4 种语言 | 约 2,500–3,500 行 | 约 800–1,200 行 |
| 修一个结构化 bug | 改 N 处 | 改 1 处 |

结论：A 的第 4 种语言成本约是 B 的 2.5–3 倍；B 的前期成本是多一层 IR 与
一次 C 渲染器重构。按当前已经有 C 与 struct-recover 两套 C 渲染器的事实，
B 的净成本更低。

#### 4）调试与验证

- HIR 可以序列化成稳定文本/JSON（地址规范化、块按 RPO 编号），做 golden
  比较：同一函数在不同工具版本、不同架构下的 HIR 可直接 diff。
- A 只能比最终源码文本（受格式影响大）或端到端二进制行为（需要 clang/qemu，
  慢，且失败无法定位是结构化还是 emitter）。
- B 可以分三层验证：
  1. HIR golden：结构化、变量、类型、内存操作是否正确。
  2. source golden：每种 emitter 的输出。
  3. 行为验证：re-compile-vertify 的 original/recovered/recompiled 对比。
- 失败定位：HIR 对但源码错 → emitter；HIR 错 → 结构化/类型恢复；
  源码对但行为错 → 编译器/运行时映射。
- HIR 还可以作为对象库的缓存层：存 HIR 一次，C/Go/Python 三种源码都从它
  派生；emitter 改动只失效对应语言的 source，不重跑结构化。

#### 5）结论与最小可行设计

选 **B**，分阶段落地：

**阶段 0：抽取 HIR，不改输出**
- 把 `structure.go` 的结构化结果变成 `hir.Function{Body}` 树；
- 把 `ssa2source.go` 的 C 文本生成改成 `hir → c emitter`；
- 对现有 testcases 做 HIR golden 与 C 输出逐字节对比；
- 这一阶段只重构，不新增语言。

**阶段 1：C emitter 稳定**
- 把 struct-recover 的 `csource` 类型/结构体模型并入 HIR 类型层；
- 统一两套 C 渲染器。

**阶段 2：Go emitter**
- 静态类型、GC、slice/string、`unsafe` 处理指针算术；
- 复用 HIR 结构化与变量命名；
- 优先于 Python：Go 的类型系统与 yak SSA 最接近，Go 二进制也是主要输入。

**阶段 3：Python emitter**
- 动态类型，类型标注可省略；
- 需要运行时 shim（`memoryview`/`struct`/`ctypes`）来承载指针与结构体；
- 语义差距最大，放在 HIR 稳定之后。

最小 HIR 范围：

```text
hir.Module{ Functions, Types, Strings }
hir.Function{ Name, Params, Vars, Body }
hir.Stmt = Seq | If | Loop | Switch | Try | Break | Continue | Return
         | Call | Assign | Alloc | Copy | Dispatch | Block
hir.Expr = Const | Var | BinOp | UnOp | Cast | MemRef | Call
hir.MemRef = {Base, Path, Type}          // 字段/索引路径，不含地址与宽度
hir.PathStep = Field | Index
hir.Type = Void | Int | Float | Bool | Ptr | Array | Struct | Func
```

先不做：协程、闭包捕获、C++ 虚表、Rust 生命周期。
这些用 `Closure`、`VTable` 标记预留，不进入第一版。try 已进入第一版。

优先级：**C（已有，做基准）→ Go（类型保真）→ Python（可读性，运行时成本最高）**。

### 8.4 HIR 与对象库的关系

- HIR 是 SSA 之后的派生层，可作为对象库的一种对象（`hir` kind）。
- source 对象按 `(hir_oid, language, emitter_version)` 派生；换语言不重跑
  结构化。
- 默认只存 HIR 与 C source；Go/Python source 按需生成并缓存。
- HIR 的规范化形式同样可以做 golden 与跨二进制去重。

### 8.5 决策：HIR 只从 SSA 构建

- HIR 的构建接口只接收 SSA（Program/Function/CFG/值图/异常边）。不接受
  LowIR、`ssamachine`、`csource.Model` 作为输入。
- HIR 不定义内存语义，只引用 SSA 内存分析产出的对象/区域/路径。SSA 新增的
  内存抽象与分析是 HIR 的前置条件。
- 统一优先：HIR 只保留 if/loop/switch/try/变量/类型这些跨语言语义；
  语法拼写、运行时函数、GC/所有权策略全部下沉到 emitter profile。
- 内存抽象与分析放在 SSA 层：地址、宽度、符号、别名、栈槽/全局、结构体
  字段、数组步长、读写集合。HIR 只消费 `MemRef`，不出现机器 load/store。
- 控制流从 SSA 的 CFG 与异常边恢复：if / loop / switch / try。不可归约
  CFG 用 Dispatch 状态机。try 是 HIR 的一等结构，C/Go/Python 各自降级。
- HIR 保持语言中立：不出现 `uint64_t`、`void *`、`for(;;)`、`try/except`
  这类目标语言拼写；这些在 emitter profile 里决定。
- 代价：SSA 需要新增内存抽象与分析。收益：只有一套内存模型；HIR 与对象库
  不依赖分支内的 side table。

## 9. 各反编译分支的数据形态对比

| 分支 | 数据形态 | 规模 | 重复模式 | 对象库价值 |
| --- | --- | --- | --- | --- |
| `feature/reify/multi-arch-formats` | 13 架构 × 6 格式的 LowIR/SSA/source 文本；JSON/text fixture | 单 fixture KB–MB；272 文件、+40k 行 | CI 每次重跑全部 fixture；跨架构无共享 | 低–中：fixture 小，缓存收益以秒计；规范化后可共享跨架构的通用函数 |
| `feature/reify/struct-recover` | DWARF 类型/结构体/局部变量 + C 源码；`csource` Model 约 5.8k 行 | 单二进制 MB 级；41 文件、+7.1k 行 | 同一 SSA 用不同类型假设反复渲染 C | 中–高：缓存 HIR/C，换类型假设只失效受影响函数；但类型环境变化会大范围失效 |
| `feature/reify/re-compile-vertify` | original/recovered/recompiled 二进制 + C + 行为结果；testcase C 算法 | 单 testcase KB–百 KB；42 文件、+2.1k 行 | 每个 testcase × 2 架构；recover→compile→run→compare 多阶段 | 高（流程形态）：按函数缓存 SSA/C，支持增量验证与 original/recompiled 函数级对比；绝对时间小 |
| `test/reify/large-binary-parse` | 每函数 LowIR/SSA/source + 跨函数 facts | 60k–250k 函数；73–317 MB 输入；25 文件、+2.5k 行 | 每次运行重跑 asm/lowir/facts/转换；开发期反复跑 | **最高（绝对收益）**：facts 10–26 min、转换 30%、render 58%；第二次可到秒级 |

结论：**对象库按大项目分支的数据形态设计**（每函数对象 + facts + source），
它是超集；`re-compile-vertify` 直接复用同一套对象做分阶段验证；
`struct-recover` 复用 HIR/source 缓存；`multi-arch-formats` 收益最小，
但可作为跨架构规范化的测试场。

## 10. 决策记录

| 编号 | 决策 | 理由 |
| --- | --- | --- |
| D1 | 独立对象库，不复用 ssadb 行式 schema | 19M 指令行存约 16 GB；对象存 79 MB；读写路径不同 |
| D2 | 复用 SSA 语义与字段，不另造 IR | 转换器、pass、syntaxflow 已有；避免两套语义漂移 |
| D3 | 默认存 manifest/facts/SSA 二进制/source；LowIR 过渡期必需 | facts 最贵；source 把第二次渲染降到秒级；`ssairtext` 不可回读 |
| D4 | asm 不存，LowIR 可选 | 重建 5–30 s；体积是 SSA 的 2–13 倍 |
| D5 | 大跑用 run pack，不写松散对象 | 60k 松散对象的 fsync/inode 成本不可接受 |
| D6 | catalog 存 oid，不存 pack 偏移 | repack 不改 catalog |
| D7 | 先做整对象去重 + zstd 字典，delta 后置 | 单二进制精确重复仅 0.58%；delta 收益未实测 |
| D8 | SSA 与源码之间加 HIR | 结构化/命名/类型共用；新增语言成本降到 1/3 |
| D9 | C → Go → Python 的顺序 | C 是基准；Go 类型最接近；Python 语义差距最大 |
| D10 | HIR 只从 SSA 构建；内存抽象在 SSA；if/loop/try 在 HIR 统一恢复 | 避免第二套内存模型；side table 不下沉到 HIR |

## 11. 未验证项

- `ssairtext.Parse` 在 go_hello 真实输出上失败（`phi [t9]`），只测了一个样本；
  SSA 二进制 codec 的大小（8–12 B/指令）是目标值，未实测。
- LowIR 文本回读只抽样了 go_hello 494 个、droid 479 个函数，未做全量。
- task/buf 的 SSA 文本大小为按 24.8 B/指令外推，未逐字节实测。
- facts 对象大小按函数数估算，未实测。
- 跨二进制去重率来自前 150 MB 取样，偏向 Go 标准库，全量未验证。
- delta 压缩收益未实测。
- Python emitter 的运行时 shim 范围未评估。
- SSA 内存抽象与分析尚未实现；HIR 的 `MemRef` 设计依赖它。
- 对象库默认开启前，必须完成 §7.4 的逐字节一致性门禁。