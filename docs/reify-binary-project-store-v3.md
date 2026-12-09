# Reify 二进制项目库 v3：统一存储内核（M1）

状态：已实现 `common/yak/reify/project` 的 M1 范围；本文记录 v3 的落盘模型、
接口边界与实测数字。v2 的分层读取语义继续有效，见
[`reify-binary-project-store-v2.md`](reify-binary-project-store-v2.md)。

## 1. 分层与触发

| 操作 | 打开二进制 | 写项目库 | 解析函数 |
| --- | --- | --- | --- |
| `import` | 只读头/节区/符号/边界 | 是，写 `.building` 后原子发布 | 否 |
| `index` / `list` / `show` | 否 | 否 | 否 |
| `lift` 缓存命中 | 否 | 否（只读句柄也可命中） | 否 |
| `lift` 冷启动 | 是，复用 `core.Artifact`/`ByteReader` | 是，单事务 | 是 |
| `stream` | 是 | 否，零库 | 是，按批 |
| `save-ssa` | 是 | 写 ssadb 分块，不写项目库 | 是，按批 |

`show` 只返回函数边界、节区布局与 cache 状态；xrefs/结构体/字符串仍显式
`unavailable`。

## 2. 磁盘布局

- 持久库：`<store>/<sha256>.sqlite`。
- 导入暂存：`<sha256>.sqlite.building.<pid>.<nanos>`，sibling `.lock` 持
  `flock`；checkpoint 后 `os.Link` 原子发布，再删除暂存文件。
- 临时库：`<store>/tmp/<pid>-<nanos>-<sha16>.sqlite`，同名前缀 `.lock`；
  `CloseAndRemove` 删除库、`-wal`、`-shm` 和锁。
- 写连接：WAL、`synchronous=NORMAL`、`_txlock=immediate`、单连接。
  `WithSyncFull()` 切回 FULL。
- 读连接：`mode=ro`、`_query_only=true`；WAL 为空时额外 `immutable=1`，
  因而 `index/show` 不创建 WAL/SHM、不产生写或 fsync。WAL 非空时仍走普通
  只读路径，保证读到已提交数据。

## 3. v3 紧凑 LowIR

`lowir_artifacts` 保留函数级元数据，新增：

- `payload_sha256` / `payload_size` / `payload_encoding`：指向
  `payload_blobs` 的内容寻址 Blob。
- `legacy_rows`：1 表示仍按 v2 关系表读取，0 表示紧凑 Blob。

新写入把 blocks、instructions、memory accesses、calls 编码为 gob，按
256 KiB 分块 zlib 压缩。`lowir_calls` 只保留稀疏调用索引
（`instruction_sequence`），用于跨函数查询，不重复存储全量指令。
`lowirDigest` 直接返回 `payload_sha256`，不再重读全表并 JSON 序列化。

大函数（>2048 条汇编）不写 `asm_lines` 行；读取时从已存的汇编文本重建地址
映射，避免一次写入数万行。

`binaries` 新增 `source_mtime_ns` 与 `source_sample_sha256`。懒解析前校验
大小、mtime 和首/中/尾 4 KiB 采样哈希；不符返回 `ErrInputChanged`，要求
`Reimport`。

## 4. 旧库迁移

`SchemaVersion=3`。v1/v2 库在读写打开时自动迁移：

- v1 → v2 → v3；v2 → v3。
- 旧 `lowir_calls` 重建为新表，保留 `instruction_id` 供 legacy join。
- 旧 LowIR 行不搬迁，继续通过 `legacy_rows=1` 回退读；下一次 `lift --force`
  或重建时写紧凑格式。
- 只读 `list` 可以在未迁移的 v2 库上工作；`stats/index/show` 打开时执行迁移。

## 5. 实测（2026-12-09，node 123,655,872 B）

机器有并发 `code-scan` 时数字波动，表中同时给出低负载与高负载观测。

| 指标 | 结果 | 条件 |
| --- | --- | --- |
| `import` 墙钟 | 6.64 s（低负载）/ 10.5 s（并发 scan） | store-node-m1 / store-node-final3 |
| `import` 峰值 RSS | 237,396 KiB | 同上 |
| `import` 分析器调用 | 0 | `TestImportDoesNotParse` |
| `index --limit 50` | 19–20 ms | 3 次 |
| `show` | 24 ms | 3 次 |
| `index/show` 写 syscall | 0 pwrite / 0 fsync | strace，WAL 为空 |
| `index/show` 打开原二进制 | 0 | strace |
| 64 KiB 函数冷 `lift --mode lowir` | parse 1301 ms，persist 46–49 ms | 0x7be960，31,848 指令 |
| 同函数缓存命中 | 29.8–31.4 ms（稳态）；首读 74 ms | 只读句柄，5 次 |
| 缓存命中库内写 | 0 | 合成 `cache:` handle，不写 job 行 |
| 导入 SIGKILL | 无最终 `.sqlite`；重新 import 成功 | 暂存 `.building` 由下次 import 清理 |
| v2 → v3 迁移 | user_version 2→3，101,437 函数可读 | 旧库副本 |
| v2 legacy LowIR 读 | cache hit，29 条指令 | `0x73d000` |
| `save-ssa` `/bin/ls` | 336 函数、5,895 blocks、100,269 指令、2.80 s | `--fast` |

12 MB Go 二进制的流式 Save RSS 门槛未验证：本机可用的 9–16 MB ELF 中没有
Go 构建样本。`save-ssa` 的 `/bin/ls` 只证明分块路径可跑通，不替代该门槛。

## 6. 能力边界

M1 已有：

- 元数据导入、只读 list/index/show、按函数懒解析 asm/lowir/source/ssair；
- 后台 job、跨进程 claim 去重、read-only 缓存命中；
- v3 紧凑 LowIR、payload 区间读、临时库、零库 stream、分块 save-ssa；
- 原子导入、WAL/NORMAL/immediate、SIGKILL 清理、v1/v2 迁移。

M1 未做（M2）：

- `catalog.sqlite`、Store 配额 LRU、`pinned`、孤儿临时库 GC、payload GC；
- Windows 真实文件锁、Worker 多项目调度、SIGTERM 排空、并发度配置；
- PE `.pdata` / Mach-O `LC_FUNCTION_STARTS` 边界增强；
- 独立 `reify` 仓库的 canonical CLI/MCP 映射与 evidence 落盘。

不支持的能力继续返回显式 `unavailable`，不伪造成功。
