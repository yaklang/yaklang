# Reify 二进制项目库 v2：分层读取、后台 handle、缓存（实现稿）

状态：已在 `feat/reify/lazy-binary-project-store` 工作区实现；本文描述
`common/yak/reify/project` 与 `reify-project` CLI 的实际语义。

> M1 已升级到 schema v3：LowIR 改为分块压缩 Blob，新增临时库、零库
> `stream`、原子导入和 `save-ssa`。v3 文档见
> [`reify-binary-project-store-v3.md`](reify-binary-project-store-v3.md)。
> 本文保留 v2 的查询语义与后台任务契约描述。

v1 文档见 [`reify-binary-project-store.md`](reify-binary-project-store.md)。
v2 不改变“一个二进制一个 SQLite 项目库”的物理布局，只把查询面拆成
`index / show / lift` 三层，并补上后台任务与按行版本失效。

## 1. 与入口契约的对应

入口层 `AI-RE-DESIGN.md` 的 canonical 命令映射：

| 入口命令 | 后端命令 | 是否解析 | 返回 |
| --- | --- | --- | --- |
| `reify index` | `reify-project index` | 否 | `units[]`、`page`、`target_id` |
| `reify show` | `reify-project show` | 否 | `unit`、`layout`、`xrefs`、`cache`、`latest_job` |
| `reify lift`（前台） | `reify-project lift --wait` | 是，或命中缓存 | `result`、`job`、`text`/IR |
| `reify lift`（后台） | `reify-project lift` | 入队，不阻塞 | `job` handle |
| `reify job status` | `reify-project job status` | 否 | `job.state`、`progress`、`error` |
| `reify job result` | `reify-project job result` | 否 | 已缓存结果 |

三层触发时机：

- `index`：只读 `functions` 表。**永不打开二进制，永不再解析。**
- `show`：只读 `functions/sections/artifacts/parse_jobs`。**永不解析。**
  `layout` 来自导入的节区表；`xrefs` 固定 `unavailable`；`fields/strings`
  固定 `unavailable`。
- `lift`：唯一会解析的入口。缓存命中时直接读库；未命中时创建 job。
  `--wait` 只是“在当前进程跑 job 并轮询”，不改变 `lift` 才解析的语义。

标识规则与入口文档对齐：

```text
target_id = tgt:sha256:<binary-sha256>
unit_id   = unit:fn:0x<addr>:<percent-encoded-name>
parent_id = unit:module:<filename>
```

`unit_id` 不含时间、随机数和绝对路径；名字中的 `:`/`#`/`@`/空白等按
percent-encode。旧形式 `fn:0x...:name` 放在 `legacy_ids`，同时继续接受
`name` 和 `0xaddr` 作为选择器。

## 2. 三层 API

### 2.1 `index`（列表层）

输入：`name`、`contains`、`offset`、`limit`、`cursor`。
默认 50，最大 500；`limit=0` 等于默认值，不是无限。

每条 `unit`：

| 字段 | 说明 |
| --- | --- |
| `unit_id`、`target_id`、`parent_id` | 稳定身份 |
| `kind` | 目前固定 `function` |
| `name`、`qualified_name` | 符号名 |
| `address`、`size`、`range` | 原生地址与地址区间 |
| `boundary`、`symbol_source`、`selected_by` | 边界来源 |
| `parsed.assembly/lowir/source` | 当前 analyzer/loader 版本下是否已有缓存 |
| `cache.{asm,lowir,source}` | `missing/stale/cached`，带版本、耗时、摘要 |
| `legacy_ids` | 兼容选择器 |

写入：无。`index` 不写库。

### 2.2 `show`（详情层）

输入：`unit_id`、`name` 或 `0xaddr`；`--include` 只影响入口层的展示选择。

返回：

- `unit`：同上。
- `layout`：节区名、节区地址/大小、文件偏移、可用字节、可执行/可写。
- `xrefs`：`{"status":"unavailable","reason":"..."}`，不返回假边。
- `fields`/`strings`：`unavailable`。
- `cache`：每层状态；`stale` 表示有旧版本行，但不会当命中。
- `latest_job`：最近一次 job（含失败/超时/取消状态）。
- `coverage`：元数据完整时 `complete`。
- `diagnostics`：版本不一致等说明。

写入：无。`show` 使用只读连接，不打开 writer、不做迁移、不 checkpoint。
旧 schema 第一次被只读命令打开时，`ensureSchema` 会做一次 v1→v2 迁移，
之后只读。

### 2.3 `lift`（解析层）

模式：`asm`、`lowir`、`source`、`ssair`、`all`。

- `asm`：只反汇编，写 `asm_artifacts` + `asm_lines` + 文本 payload。
- `lowir`：一次 `Parse` 同时写汇编与 LowIR；之后 `asm` 请求命中。
- `source`：渲染伪源码，写 `derived_views`。
- `ssair`：按需渲染；异步 job 的输出写入内容寻址 payload，`result_digest`
  指向它，不写 `lowir_artifacts`。
- `all`：`asm+lowir+source`，不含 `ssair`。

`lift` 返回：

```json
{
  "target_id": "tgt:sha256:...",
  "unit_id": "unit:fn:0x...:...",
  "mode": "lowir",
  "job_id": "job:...",
  "cache_hit": false,
  "assembly": {...},
  "lowir": {...},
  "source": {...},
  "text": "...",
  "stats": {"parse_millis": 0, "persist_millis": 0, "instruction_count": 0},
  "result_digest": "sha256:...",
  "result_size": 123,
  "coverage": "complete",
  "job": {...}
}
```

写入：仅在成功解析后，一个函数一次事务；失败/超时/取消全部回滚，不留下
半层 artifact。`ssair` 例外：输出作为 job payload 写入内容寻址存储，不进入
`Stats` 的 LowIR 计数。

## 3. 后台任务模型

### 3.1 Handle

`StartLift` / `lift --async` 立即返回：

```json
{
  "job_id": "job:24hex",
  "project_id": "<sha256>",
  "target_id": "tgt:sha256:<sha256>",
  "unit_id": "unit:fn:0x401000:main",
  "mode": "lowir",
  "options_key": "default",
  "state": "queued",
  "phase": "queue",
  "progress": {
    "phase": "queue",
    "done": 0,
    "total": 0,
    "indeterminate": true,
    "percent": null,
    "message": ""
  },
  "attempt": 1,
  "cache_hit": false,
  "error": null,
  "worker": null,
  "created_at": 1796728910000,
  "deadline_at": 1796729030000
}
```

`state`：`queued | running | cancelling | succeeded | failed | timeout | cancelled`。
`phase`：`queue | open_binary | parse | persist | render | done`。
`progress.total=0` 时 `indeterminate=true`，`percent=null`；不伪造百分比。

缓存命中时返回合成 handle：

```text
job_id = cache:<function-id>:<mode>:<options-key>
state  = succeeded
```

合成 handle 不写库、不产生 fsync；`job result` 在同一进程可读，
`job status` 不保证能查到。再次 `lift` 会重新得到命中。

### 3.2 查询进度

```bash
reify-project job status <project-id> <job-id> --json
reify-project job wait   <project-id> <job-id> --timeout 30s --json
reify-project job result <project-id> <job-id> --json
reify-project job list   <project-id> --active --json
```

- `status` 只读一次库；`wait` 轮询 50ms 起、退避到 500ms，超时返回当前
  handle，不把“等待超时”写成解析失败。
- `lift --wait --timeout` 只限制等待；job 仍在后台跑。
- `progress` 在 phase 边界更新；解析内部没有逐指令百分比，`total=0`。

### 3.3 失败、超时、取消

`error.code` 对齐入口错误码：

| code | 触发 | retryable |
| --- | --- | --- |
| `timeout` | job 超过 `deadline_at` | true |
| `cancelled` | 用户取消 | false |
| `unit_not_found` | 函数不存在 | false |
| `input_not_found` | 源文件缺失/大小变化 | true |
| `usage_error` | 参数错误 | false |
| `backend_failed` | 解析器/数据库错误 | true |
| `internal_error` | 其他内部错误 | false |

- 超时：worker 用 `context.WithDeadline` 取消；在 parse/persist 边界检查。
  已经写入的层不回滚（若失败发生在写事务内则由事务回滚）。job 标记
  `timeout`，不返回成功。
- 取消：`job cancel` 对 queued 立即置 `cancelled`；对 running 置
  `cancelling`，worker 在下一个边界退出并写 `cancelled`。
- 崩溃恢复：running 且 30s 无心跳 → `RecoverJobs` 标记
  `failed`, `code=worker_lost`, `retryable=true`；`job recover` 不自动重跑。
- 部分成功：`all` 的 `asm/lowir` 已提交而 `source` 失败时，job 失败，
  库中保留已提交层；`coverage=partial` 由结果读取方标注。

### 3.4 Worker

```bash
reify-project worker run   --store DIR --project ID [--once]
reify-project worker start --store DIR --project ID
reify-project worker status --store DIR
reify-project worker stop  --store DIR
```

- 每个 store 一个 `flock`（`worker.lock`）+ `worker.pid`，默认并发 1。
- `lift --async` 发现 worker 未运行时会 spawn 同二进制的
  `worker run`；worker 持有 store 锁，CLI 退出后继续服务。
- worker 进程内复用同一个 `core.Artifact`：123 MB 的 node 只打开/解析符号表
  一次，后续函数直接按 region 反汇编。
- 停止：`worker stop` 发 SIGTERM；worker 取消当前 job 后退出。
- 无 PC 平台：`flock` 只有 Unix 语义；Windows 需要入口层退化为
  `--wait` 或返回 `job_backend_unavailable`。

### 3.5 跨进程去重

`parse_claims` 主键：

```text
(function_id, mode_group, options_key, analyzer_version, loader_version)
```

`mode_group`：`asm/lowir → code`，`source → source`，`ssair → ssair`，
`all → all`。入队时 `INSERT ... ON CONFLICT DO NOTHING`；冲突则返回已有
`job_id`。同一函数同一模式在任意进程并发只产生一个 job。不同模式之间
（`lowir` 与 `source`）不保证只解析一次，但 artifact 写入幂等。

## 4. 缓存

### 4.1 键

```text
cache_key =
  binary_sha256                 # 项目库文件名 / project_id
  × loader_version              # 基础元数据
  × analyzer_version            # 反汇编/LowIR/源码
  × function_id                 # 项目内稳定行 id
  × mode/view                   # asm|lowir|source|ssair|all
  × options_key                 # 渲染选项，默认 default
```

`ssair` 不持久化，永远 `cache.hit=false`；异步 `ssair` 的文本写到
`payload_blobs/payload_chunks`，以 `result_digest` 引用。

### 4.2 粒度与失效

- 粒度：一个函数 × 一个层 × 一个 options_key；payload 按内容寻址跨函数共享。
- 读路径带 `analyzer_version` 和 `loader_version` 条件；旧版本行显示 `stale`，
  不会当命中。
- analyzer 升级：**不再全项目 DELETE**。`alignVersions` 只更新
  `project_info`；每个函数第一次被 `lift` 时替换自己的旧行。
- loader 升级：基础元数据本身变化，`alignVersions` 要求 `Reimport`；
  `Reimport` 重新抽基础层并清派生层。
- 二进制 hash 变化：新项目库，旧缓存不参与。
- 旧 payload 不立即 GC；后续可做引用计数/按项目清理。
- `Stats` 只统计当前 analyzer/loader 版本的行；stale 行仍在库里。

### 4.3 并发

- 进程内：保留 `(function_id, group)` singleflight；浅层请求等待深层解析。
- 跨进程：`parse_claims` + job 行；worker 心跳每 2s 续租，租约 30s。
- 写：每个函数一次事务；SQLite 单写连接 + WAL；读连接不阻塞写。
- 缓存命中：不写 job 行，避免一次 fsync 把 20ms 命中变成 1s。

## 5. 实测

环境：2026-12-08 19:21 +08:00，node 123,655,872 B（ELF, not stripped），
143,834 symbols，101,437 functions；`/mnt/data` SATA，load average ≈20.8，
`/proc/pressure/io` some avg10 ≈26%。运行目录
`/mnt/data/scan-outputs/reify-lazy-design-20261208-1840/`，二进制
`reify-project-v2`，项目库 `store-node-v4/`。

### 5.1 首屏

| 操作 | 当前 v2 | v1 基线（同机、旧实现/更吵负载） |
| --- | --- | --- |
| `import`（元数据，一次性） | 6.94s 墙钟；`import_millis=6739`；RSS 229 MB；库 161 MB | 9.8s 墙钟；`import_millis=6614` |
| `index --limit 50` | 15–18 ms（5 次） | `functions --limit 100` 39–82 ms 热；首查 464 ms |
| `show` 单函数 | 38–44 ms（5 次） | 无等价命令；`functions --name` 32–37 ms，`address` 75–186 ms |
| `lift --async` 入队 | 33 ms（首次，含 spawn worker）；16 ms（worker 已起） | 不存在 |
| 缓存命中 `lift` 任意模式 | ≈35 ms 墙钟；库内 `elapsed_ms` 0–2 ms | 不存在“不写库”的命中 |

### 5.2 单函数解析

`_init`（32 B）：

| 操作 | 首次 | 缓存命中 |
| --- | --- | --- |
| `lift --mode asm` | 0.629 s 墙钟；parse 449 ms，persist 4 ms | 35–49 ms |
| `lift --mode lowir` | 0.382 s 墙钟；parse 303 ms，persist 9 ms | 40–46 ms |

5 KB 函数（`0x1a79b80`，5,394 指令）：

| 操作 | 首次 | 缓存命中 |
| --- | --- | --- |
| `lift --mode lowir` | 0.596 s；parse 415 ms，persist 58 ms | 33–35 ms |

64 KB 函数（`0x7be960`，31,848 指令，1,646 call）：

| 操作 | 首次 | 缓存命中 |
| --- | --- | --- |
| `lift --mode lowir` | 1.267 s；parse 305 ms，persist 601 ms | 149–165 ms |

v1 的同函数基线：首次 480 s（persist 约 478 s），二次 0.77–1.25 s。
首次下降约 380 倍；二次下降约 5–8 倍。

### 5.3 关键瓶颈与修复

- 64 KB 函数首次 480 s 的根因：`writeLowIRArtifact` 对每个 call 做一次
  `(name=? OR mangled=?) ORDER BY imported,id` 查询；SQLite 选择
  `idx_symbols_address` 全表扫描。实测 100 次 lookup 25.2 s；1,646 call
  约 415 s。v2 先收集 distinct call targets，分块 `IN` 批量查询，并补
  `(binary_id, name|mangled, imported, id)` 索引。
- 小函数首次 1.7 s 的根因：每次 parse 重新 `loader.OpenFile`，123 MB 二进制
  的符号表重复解析。v2 在 `Project`/worker 内缓存 `core.Artifact`，按
  size+mtime 校验；首次之后只按 region 反汇编。
- 缓存命中原先仍写一条 job 行，`synchronous=FULL` 下一次 fsync 可到 1 s。
  v2 用合成 `cache:` handle，不写库。
- 导入时先批量写基础表，最后一次性建索引；123 MB 导入从 14.4 s 降到 6.9 s
  （同一机器不同负载，仅作量级参考）。

## 6. backend 能做 / 必须入口层配合

### 6.1 backend（`common/yak/reify/project`）

- 计算/保存二进制 sha256；项目库路径与 `target_id`。
- 导入基础元数据；函数边界；节区；符号；重定位。
- `index`、`show`、`lift`；unit_id 生成；layout；`xrefs/fields/strings`
  的不可用声明。
- 缓存键、读写、失效；payload 内容寻址；`result_digest`。
- job 表、claim、进度、失败码、超时、取消、worker 心跳、崩溃恢复。
- 只读打开；v1→v2 schema 迁移。
- 单进程 singleflight；跨进程 claim 去重。

### 6.2 必须入口层做（reify CLI/MCP）

- `.reify/` 目录、`evidence/ev-<sha>.json`、`evidence_id`、`finding/path`、
  `manifest.json`、报告。
- Evidence 字段：`command`、`observed_at`、`parent_evidence_id`、
  `confidence`、`coverage`、`supersedes`、`contradicts`。
- 用 backend 的 `target_id`、`unit_id`、`result_digest`、后端版本写证据；
  `validated` 至少两条独立 Evidence 的规则。
- 输出预算：`summary ≤ 32 KiB`、`full inline ≤ 1 MiB`、超出写 evidence；
  后端只返回文本/`Page`，不决定证据文件。
- `--no-hash` 的 `tgt:size:...:mtime` 模式：backend 只接受真实 sha256；
  该模式不得写 evidence。
- MCP 会话跨调用保存 `job_id`；入口层负责把 `job status/result` 暴露成工具，
  以及重试/取消策略。
- `--timeout` 的入口级硬超时（如 10 min）：backend job 只做软超时；
  入口层超时后返回 handle，不杀进程；真正卡在不可中断调用时按
  AI-RE 的 SIGTERM/SIGKILL 策略处理。
- Java/struct unit 的映射；SyntaxFlow/program 生命周期；多目标搜索。
- 错误码到 CLI exit code/MCP error 的映射。

### 6.3 backend 明确不做

- 不实现 xref、结构体恢复、字符串提取（返回 `unavailable` + reason）。
- 不做 Java unit、SyntaxFlow、program 保存、MCP server。
- 不写 `.reify` 证据文件；不判断 `coverage/confidence` 的业务含义。
- 不跨项目全局搜索；一个项目库一个二进制。

## 7. 兼容与限制

- `show` 语义已改为“只读详情”；旧的“show 即解析”行为用
  `lift --mode all`。旧 `source`/`ssair` 命令仍保留同步解析，但新代码应走
  `lift`。
- `functions` 命令保留，等价于 `index` 的旧输出；`list` 仍列项目。
- 函数边界仍来自符号表；完全 strip 的二进制只有 `entry`。
- 函数大小上限 64 KiB 未变。
- 可重定位对象中同一地址、同一名字的两个函数会得到相同 `unit_id`；
  v2 未实现 `#2` 冲突后缀，入口层可用 `legacy_ids`/地址区分。
- `ssair` 异步输出写 payload 存储，可在后续 GC 中清理。
- `all` 不是一个跨层事务：`lowir` 成功、`source` 失败时保留 `lowir`，
  job 失败；调用方需要按 `coverage` 判断。
- 超时只在 phase 边界生效；如果 `reify.Lift`/parser 内部不检查 context，
  job 可能超过 deadline 直到调用返回。入口层必须保留硬超时兜底。
- worker `flock` 仅 Unix；Windows 未实现后台 worker。
- 旧 payload 不自动 GC；analyzer 升级后库里会保留旧行，直到对应函数被重写。
