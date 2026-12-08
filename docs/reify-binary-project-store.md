# Reify 二进制项目库：分层存储与懒加载设计（v1）

状态：v1 已实现（2026-11-30）。v2 的 `index/show/lift` 分层、后台 handle、
按行版本失效与实测见 [`reify-binary-project-store-v2.md`](reify-binary-project-store-v2.md)；
v2 已在 `feat/reify/lazy-binary-project-store` 工作区实现。

v1 原文保留：代码在 `common/yak/reify/project/`，CLI 在
`common/yak/reify/cmd/reify-project/`。

## 1. 目标

把一个二进制变成可查询的“项目”：

- 导入时只读容器头、符号表、语言元数据，**不做反汇编，不做 LowIR**。
- 符号、节区、函数边界查询直接读库。
- 第一次查看某个函数时，才解析该函数；结果落库。再次查询直接读库。
- 同一函数的并发查询只解析一次。
- 分析器版本或加载器版本变化后，派生层自动失效并可按需重建。
- 给 AI/前端提供分页、按名/按地址定位、明确错误的查询接口。

非目标（v1 不做）：跨项目全局搜索、增量刷新符号表、访问控制、把反汇编文本当
唯一真相源（原文仍以二进制为准）。

## 2. 三层的边界

| 层 | 内容 | 何时写入 | 何时读取 |
| --- | --- | --- | --- |
| 基础层 | 二进制身份、节区、符号、导入/导出标记、函数边界、重定位 | 导入时，一次事务 | 任意查询 |
| 汇编层 | 单函数反汇编文本、指令地址索引、指令数/字节数 | 首次 `Assembly` / `LowIR` / `FunctionDetail` | 函数详情、地址定位 |
| LowIR 层 | 基本块、指令文本、内存访问、调用点 | 首次 `LowIR` / `FunctionDetail` | 函数详情、规则/AI 分析 |

函数边界从符号表推导，不来自反汇编：

1. 取 `kind=function` 且非导入的符号；
2. 大小为 0 时用下一个函数地址，仍为 0 时用所在节区的文件末尾；
3. 一律裁剪到节区 file-backed 范围，并限制在 64 KiB（`MaxFunctionBytes`）；
4. 没有符号的二进制（完全 strip）保留入口点作为唯一函数 `entry`。

导入只调用 `loader.OpenFile`（容器 + 符号 + pclntab 等元数据），因此
`TestImportDoesNotParse` 可以在导入后断言分析器调用次数为 0。

### 汇编层与 LowIR 层的关系

`asm2lowir.Parse(WithAssembly)` 一次解析同时得到反汇编文本和 LowIR。因此：

- 请求 LowIR 时，同一次解析也写入汇编层；之后请求汇编层是缓存命中。
- 只请求汇编层时，用 `Disassemble`，不构建 LowIR。
- 请求源码视图不隐含汇编/LowIR 层；三者独立按需物化（避免为了源码多跑一遍
  反汇编，也避免源码请求把用户没要的数据写进库）。

## 3. 物理布局

一个项目 = 一个 SQLite 文件：

```
$YAKIT_HOME/reify-projects/<sha256>.sqlite      # 默认
~/yakit-projects/reify-projects/<sha256>.sqlite  # 未设置 YAKIT_HOME
```

`project_id` 就是二进制内容的 sha256；文件内容相同则项目相同。数据库使用：

- 自定义 DSN：`_journal_mode=WAL`、`_synchronous=FULL`、`_busy_timeout=10000`、
  `_foreign_keys=on`；
- 写连接池 1 条连接，读连接池 4 条只读连接（`mode=ro&_query_only=true`）；
- 写事务串行化（`writeMu`），读不被写阻塞；
- `PRAGMA user_version = 1`，读到更高版本直接报 `ErrUnsupportedSchema`。

### 表结构（v1）

基础层：

| 表 | 关键列 | 索引 |
| --- | --- | --- |
| `project_info` | `project_id`、`schema_version`、`analyzer_version`、`loader_version` | 单行 |
| `binaries` | `sha256`、格式、架构、位宽、字节序、入口、导入耗时、计数 | `sha256` UNIQUE |
| `sections` | 名称、文件偏移/大小、虚拟地址/内存大小、标志、可写、可执行 | `(binary_id,id)`、`(binary_id,virtual_address)` |
| `symbols` | 名称、mangled、地址、大小、kind、imported、库、来源、调用约定、identity JSON | 名称、mangled、地址、`(kind,imported)` |
| `functions` | 名称、mangled、地址、大小、边界来源、符号来源、选择来源 | `(binary_id,address)`、`(binary_id,name)` |
| `relocations` | 地址、值、符号 | `(binary_id,address)` |

汇编层与内容寻址存储：

| 表 | 关键列 | 说明 |
| --- | --- | --- |
| `payload_blobs` | `sha256`、原始大小、块大小、块数 | 相同文本只存一份（去重） |
| `payload_chunks` | `(sha256, chunk_index)`、原始偏移/大小、zlib BLOB | 256 KiB 一块，区间读只解压覆盖块 |
| `asm_artifacts` | `function_id` UNIQUE、指令数、字节数、`text_sha256`、解析耗时 | 一个函数一份汇编结果 |
| `asm_lines` | `artifact_id`、地址、字节长度、行偏移/长度 | 指令地址索引；文本按偏移从块存储取 |

LowIR 层：

| 表 | 关键列 | 索引 |
| --- | --- | --- |
| `lowir_artifacts` | `function_id` UNIQUE、块/指令/值/内存访问/调用计数、解析耗时 | — |
| `lowir_blocks` | 序号、block id、地址、指令数 | `(artifact_id,sequence)` |
| `lowir_instructions` | 序号、block、地址、kind、文本、effects | `(block_id,sequence)`、`(artifact_id,address)`、`(artifact_id,kind)` |
| `lowir_memory_accesses` | 指令、read/write/readwrite、宽度、地址表达式 | `(artifact_id,access)` |
| `lowir_calls` | 指令、目标文本、目标地址 | `(artifact_id,target)` |

可选渲染视图：

| 表 | 关键列 | 说明 |
| --- | --- | --- |
| `derived_views` | `(function_id, view, options_key)` UNIQUE、`content_sha256`、大小、解析耗时 | v1 只写 `view=source`；SSAIR 不落库 |

### 分页

所有列表用 keyset 分页，不用 OFFSET：

```sql
SELECT ... FROM symbols WHERE binary_id=? AND id > ? ORDER BY id LIMIT ?  -- limit+1 判断还有下一页
```

游标是上一页最后一行的 id（十进制字符串）。并发插入不会造成重复/跳过；代价是
不能随机跳页。`Page[T]` 返回 `items`、`next_cursor`、`limit`。上限 1000 行/页，
默认 100。

## 4. 缓存键与失效

派生行的缓存键等价于：

```
(binary sha256) × (loader version) × (analyzer version) × (view, options_key)
```

- `binary sha256`：数据库文件名与 `project_info.project_id`。
- `loader_version`：基础元数据版本；变化时 `Store.Reimport` 重新抽取基础层。
- `analyzer_version`：反汇编/LowIR/源码渲染版本；变化时删除全部派生行。
- `options_key`：同一函数同一视图的不同渲染选项（v1 源码固定 `default`）。
- 每行同时记录 `analyzer_version` 和 `loader_version`，读路径也带版本条件，避免
  手工拷贝数据库后误命中。

失效流程在打开项目时执行（`alignVersions`）：

1. 对比 `project_info` 中的版本与当前 `options`；
2. 任一不同：在一个连接上依次删除 `derived_views`、`lowir_artifacts`、
   `asm_artifacts`、`payload_blobs`（块级联删除）；
3. 更新 `project_info` 版本与 `updated_at`；
4. 基础层保留，下次查询函数时按需重建。

`Store.Reimport` 强制重新抽取基础层并清空派生层；源文件已移动时用
`WithSourcePath` 指定新路径。源文件大小与导入时不一致会返回
`ErrSourceUnavailable`，提示调用 `Reimport`。

## 5. SSAIR 与源码：存还是不存

判断标准：

- 重建成本高、结果确定、体积可控、会被反复查询 → 存；
- 重建便宜，或随上游实现频繁变化，或体积膨胀明显，或可从上游直接导出 → 不存。

| 派生数据 | 重建成本（实测） | 确定性 | 体积 | v1 决策 | 理由 |
| --- | --- | --- | --- | --- | --- |
| 反汇编文本 | 0.3–5 ms/函数 | 高（同一解析器版本） | 13 B/指令量级 | 存 | 便宜但查询频繁；地址索引让“按地址看指令”无需重解析 |
| LowIR | 0.1–5 ms/函数（含汇编） | 高 | 35 B/指令量级 | 存 | 规则/AI 的主查询对象；结构化行比文本更贵重建 |
| 伪源码 | 70–400 ms/函数（含 SSA 构建） | 低（同一二进制两次渲染可能包含/省略 panic 分支） | 12 B/字符量级 | 按需存 | 重建成本约为 LowIR 的 20 倍；只在明确请求 `Source` 时写，`options_key` 留出渲染选项维度 |
| SSAIR | 与源码同量级（一次 lift） | 低（SSA 构建细节随版本变化） | 大（值/块/指令全量） | 不存 | 版本波动最大，且 `reify.Lift(ModeSSAIR)` 可按需重算；v1 提供 `SSAIR` 查询但不落库 |
| 临时反汇编字符串 | 已是汇编层 | — | — | 不单独存 | 与汇编层重复 |
| 源文件内容 | 无需重建 | 高 | 原始大小 | 不存 | 以 `source_path` 引用；大小变化即拒绝解析 |

扩展点：`derived_views` 的 `view` + `options_key` 已经能容纳 `ssair`、不同
`ssa2source` 选项或不同反汇编语法；需要时把对应 `Layer` 加进 `Analyzer` 即可，
不需要改表。

## 6. 并发与一致性

- **同函数单次解析**：`ensure` 用 `(function_id, group)` 做 singleflight。
  `group=code` 覆盖汇编/LowIR（浅层请求会等待正在进行的深层解析），
  `group=source` 单独。等待者在 `done` 关闭后重新查库，不重复解析。
- **安装后再检查**：领导者在注册 flight 后、真正解析前再查一次缓存，堵住
  “前一个领导者刚写完并删除 flight”的窗口，保证两个领导者不会同时解析。
- **写事务**：一次函数解析的汇编 + LowIR + 源码行在同一事务提交；失败全部回滚。
- **读连接**：只读池 + WAL，读不阻塞写；`busy_timeout` 处理跨进程写竞争。
- **跨进程**：同一项目文件可被多个进程打开；WAL 保证读一致性，写事务由 SQLite
  串行化（单写连接 + `BEGIN`）。

## 7. 接口

Go：`project.OpenStore` → `Import` / `OpenID` → `Project`。

| 方法 | 作用 | 是否解析 |
| --- | --- | --- |
| `Sections` | 全部节区 | 否 |
| `Symbols(SymbolQuery)` | 分页符号，支持名称/子串/kind/imported/地址范围 | 否 |
| `Functions(FunctionQuery)` | 分页函数边界，带 `parsed` 状态 | 否 |
| `Relocations` | 分页重定位 | 否 |
| `ResolveSymbol` | 按名/mangled/地址 | 否 |
| `ResolveFunction` | 按名/mangled/地址（含地址所在函数） | 否 |
| `AddressMap` | 地址 → 节区/文件偏移/函数/已缓存指令 | 否（只读已缓存指令） |
| `Assembly(ref)` | 汇编层 | 首次是 |
| `LowIR(ref)` | LowIR 层 | 首次是 |
| `FunctionDetail(ref)` | 汇编 + LowIR | 首次是 |
| `Source(ref)` | 伪源码（可选缓存） | 首次是 |
| `SSAIR(ref)` | SSA 文本，不落库 | 每次都是 |
| `Stats` | 行数、逻辑体积、库大小 | 否 |

错误：`ErrProjectNotFound`、`ErrSourceUnavailable`、`ErrNoFunction`、
`ErrUnsupportedSchema`、`ErrInvalidProjectID`，查询参数错误用 `*QueryError`
（字段名 + 原因），与“找不到”区分。

### CLI

```bash
go build -o /tmp/reify-project ./common/yak/reify/cmd/reify-project

# 导入（只写元数据）
reify-project import /bin/ls --store ./store

# 基础查询（不解析）
reify-project sections  <project-id> --store ./store
reify-project symbols   <project-id> --contains main --store ./store
reify-project functions <project-id> --limit 20 --store ./store

# 函数详情：首次解析并落库，第二次读缓存
reify-project show <project-id> 0x436ea0 --store ./store
reify-project show <project-id> runtime.gcDrain --store ./store

# 源码视图（按需缓存）、SSAIR（不缓存）
reify-project source <project-id> 0x436ea0 --store ./store
reify-project ssair  <project-id> 0x436ea0 --store ./store

# 地址定位与统计
reify-project address <project-id> 0x436ea0 --store ./store
reify-project stats   <project-id> --store ./store
```

所有命令支持 `--json`；`import --json` 输出 `project_id`、库大小、导入毫秒数、
三层计数，`show --json` 输出 `view` 和 `elapsed_ms`，便于测量脚本直接消费。

### Go 示例

```go
store, err := project.OpenStore(project.DefaultStoreDir())
if err != nil { return err }
handle, err := store.Import(ctx, "/bin/ls")
if err != nil { return err }
defer handle.Close()

page, err := handle.Symbols(ctx, project.SymbolQuery{NameContains: "error", Limit: 20})
if err != nil { return err }

view, err := handle.FunctionDetail(ctx, "0x326a") // 首次解析并落库
if err != nil { return err }
fmt.Println(view.Assembly.Text, view.LowIR.InstructionCount, view.CacheHit)
```

## 8. 实测（2026-11-30，SATA 数据盘 `/mnt/data`）

这些数字在 rebase 到 `feature/ssa/memory-analysis` 之前测得（基线 `46cebb735c`）。
rebase 后 `/bin/ls` 的汇编索引与 LowIR 文本逐行比对不变；源码文本会随 SSA 变化。
因此缓存键升到 `loader-2` / `analyzer-2`，旧库的派生层会重建。

样本：

| 样本 | 大小 | 符号 | 函数 | 导入（元数据） | 库大小 | 导入峰值 RSS |
| --- | --- | --- | --- | --- | --- | --- |
| `control_flow`（gcc -O1 -g） | 17.1 KiB | 40 | 8 | 5–13 ms | 176 KiB | 38 MiB |
| `control_flow` strip 后 | 14.1 KiB | 13 | 1（入口） | 11 ms | 约 170 KiB | 38 MiB |
| `/bin/ls`（strip） | 163 KiB | 247 | 3 | 9–269 ms | 204 KiB | 40 MiB |
| `/usr/lib/go/bin/go` | 15.2 MiB | 16 197 | 16 133 | 624–951 ms | 7.25 MiB | 69 MiB |

单函数 GC 密集样本 `runtime.gcDrain`（1 397 B，1 368 条汇编/LowIR 指令）：

| 操作 | 首次 | 第二次（缓存） |
| --- | --- | --- |
| `FunctionDetail`（库调用） | 106 ms（解析 38–68 ms，其余为 1 368 行落库） | 2–3 ms |
| `FunctionDetail`（CLI 墙钟） | 359–410 ms（含 12 ms 进程启动与退出时 WAL checkpoint） | 17–25 ms |
| `Source`（库调用） | 85 ms（渲染 71 ms） | <1 ms |
| `Source`（CLI 墙钟） | 114 ms | 15 ms |
| `SSAIR` | 与 `Source` 同量级 | 每次都重算 |
| 首查进程峰值 RSS | 71 MiB | 39 MiB |

`/bin/ls` 的 `error_at_line`（160 条指令）：首查库调用 21 ms、墙钟 52 ms；二次 0 ms、
墙钟 11 ms。

分层体积（`gcDrain`）：汇编文本 18 377 B / 1 368 条（解码覆盖 1 397 B）；LowIR 文本
48 504 B / 93 块 / 1 368 条 / 136 次内存访问 / 20 个调用点；源码 17 079 B。全库
7.25 MiB 中基础层占绝大部分（16 k 符号 + 16 k 函数），派生行按函数增长；三个派生
层合计约 84 KiB，对比导入的 7.25 MiB 可忽略。

耗时波动：同一操作在 IO 压力高时出现过 0.4–6.1 s 的样本；安静时如上表。最坏一次
（`/proc/pressure/io full` 约 8–17%）：166 KiB 的 `/bin/ls` 导入墙钟 6.5–7.8 s、元数据
269–833 ms；`error_at_line` 首查墙钟 2.8 s、库调用 2.45 s，但解析仍是 6 ms，二次查询
6 ms。`strace -c`
显示单次首查只有 24 次 `pwrite64`、6 次 `fsync`，其余时间在等页缓存回写。结论：
首查延迟由“解析 + 行落库 + fsync”构成，在本机慢盘上 fsync 可能占 50% 以上；命中
延迟稳定在毫秒级。库和报告按工作区规则放在 `/mnt/data/scan-outputs/`。

复现命令（`<project-id>` 取 `import --json` 的 `project_id`）：

```bash
BIN=/mnt/data/scan-outputs/reify-project-20261130/reify-project
STORE=/mnt/data/scan-outputs/reify-project-20261130/final-go
$BIN import /usr/lib/go/bin/go --store "$STORE" --json
$BIN show <project-id> 0x436ea0 --store "$STORE" --json
$BIN show <project-id> 0x436ea0 --store "$STORE" --json
$BIN stats <project-id> --store "$STORE" --json
```

## 9. 限制与风险

1. **完全 strip 的二进制**只有入口一个函数边界；可按地址区间查询指令，但无法
   枚举内部函数。后续可以接入 `BoundaryDiscoverer` 或函数起始表（Mach-O
   `LC_FUNCTION_STARTS`、PE 异常目录）扩边界。
2. **可重定位对象**（`.o`）中多个函数可能共享地址 0；导入按地址去重会丢边界。
   现有 reify 对象文件测试覆盖首函数，项目库 v1 未覆盖该形状。
3. **函数大小上限 64 KiB**：超大函数会被截断，LowIR 只覆盖前 64 KiB。
4. **汇编行索引依赖渲染格式**（`0x地址  字节  助记符`）。格式变化时文本仍会
   存储，但 `asm_lines` 可能为空，地址定位退化为节区/函数级。
5. **源码视图与二进制漂移**：只校验 `source_path` 的大小；同大小替换不会被发现。
   需要强一致时先 `Reimport`（重新计算 sha256 并刷新基础层）。
6. **跨进程并发写**：SQLite 单写者，`busy_timeout=10 s`；长时间写事务会阻塞其他
   进程的写。当前写事务按函数粒度，通常毫秒级。
7. **版本失效是全项目粒度**：分析器升级会清空全部派生行，不是按函数惰性失效。
   对超大项目会带来一次全量重建成本；可通过把版本写进每个 artifact（已做）实现
   按行惰性失效，v1 未做。
8. **磁盘延迟**：`synchronous=FULL` 换来崩溃安全，代价是每次提交至少一次 fsync；
   在慢盘上首查落库可能远慢于解析本身（本次观察到 20 ms 到 2.3 s 的墙钟波动）。
9. **源码渲染不稳定**：同一二进制、同一函数在两次独立进程中可能得到不同文本
   （例如 panic 边界分支被保留或省略）。缓存保存首次结果；`--refresh` 可能得到
   不同的、同样有效的文本。不要把源码文本当内容哈希的稳定来源。

## 10. 后续扩展

- 每项目 catalog/索引库（类似 PCAP profile DB），支持跨项目列举与标签，不必扫描目录。
- 边界发现：接入 `DiscoverBoundaries` 的函数起始表，补齐 strip 二进制。
- 按行版本失效：保留旧 artifact，查询时按版本回退，避免全项目清空。
- 压缩策略：按层选择块大小/zstd；当前 zlib `BestSpeed` 偏向 CPU 与随机读。
- `derived_views` 增加 `ssair`、不同 `ssa2source` 选项；对大对象做区间读 API 暴露。
- 多二进制项目：`binaries` 已是多行结构，v1 限定一项目一文件，后续可放宽。
