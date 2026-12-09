# Reify 二进制项目库（最新实现）

状态：`common/yak/reify/project` 当前实现；入口是 `reify project` 子命令，
不再提供独立 `reify-project` 可执行文件。

## 1. 两阶段读取

第一次请求只看文件信息和函数列表，不解析函数：

```sh
reify project show <project-id>
```

返回：

- `target_id`、二进制 sha256、路径、大小、格式、架构、位数、字节序；
- 节区表；
- 函数列表 `units[]`：`unit_id`、名字、地址、大小、边界来源、缓存状态；
- 分页信息。

第二次请求只解析指定的一个函数：

```sh
reify project show <project-id> <unit-id|name|address>
```

返回该函数的汇编和 LowIR。只解析这一个函数；尚未解析的其他函数保持
`missing`。加 `--meta` 只返回元数据，不解析。

`index` 与 `show <project-id>` 都只读：不打开原二进制，不写 WAL，不解析。
`lift` 是显式的单函数解析入口；`--mode` 选择层。

## 2. 函数为单位的解析与保存

默认单位是函数：

- `show <project-id> <ref>`：解析一个函数的汇编 + LowIR。
- `lift <project-id> <ref> --mode asm|lowir|source|ssair|all`：解析一个函数的一层
  或全部层。
- `save-ssa <project-id> --function <ref>`：把一个函数保存为 SSAIR。
- `save-ssa <project-id> --all`：显式的全程序选项，按批保存所有函数。

`save-ssa` 必须二选一：`--function` 或 `--all`。没有隐式的全程序解析。

## 3. 数据库与 ssadb 的关系

项目库只保存元数据、函数边界、缓存状态和内容寻址的文本块；SSAIR 不复制
到项目库。

- SSAIR 通过 `reify.Save` 写入 `ssadb`。
- 每个函数的保存结果记录在项目库的 `ssadb_links`：
  `target_id`、`unit_id`、`function_id`、`program_name`、`mode`。
- `ssadb_links` 只做关联，不保存指令；查询 SSAIR 仍使用 ssadb。
- schema v4 增加 `ssadb_links`；v1/v2/v3 库自动迁移。

## 4. 磁盘与事务

- 持久库：`<store>/<sha256>.sqlite`。
- 导入暂存：`<sha256>.sqlite.building.<pid>.<nanos>` + sibling `.lock`；
  checkpoint 后 `os.Link` 原子发布。SIGKILL 的 `.building` 由下次 import
  通过 flock 判断并清理。
- 临时库：`<store>/tmp/<pid>-<nanos>-<sha16>.sqlite` + `.lock`；
  `CloseAndRemove` 删除库、WAL、SHM、锁。
- 写连接：WAL、`synchronous=NORMAL`、`_txlock=immediate`、单连接；
  `WithSyncFull()` 可切 FULL。
- 读连接：`mode=ro`、`_query_only=true`；WAL 为空时 `immutable=1`，
  `show/index` 不创建 WAL/SHM、不产生 pwrite/fsync。WAL 非空时走普通
  只读路径。

## 5. 缓存

- 缓存键：`function_id + mode_group + options_key + analyzer_version +
  loader_version`。
- `parse_claims` 跨进程去重；同一函数同模式只允许一个 active claim。
- 缓存命中返回合成 `cache:` handle，不写 `parse_jobs`、不 fsync。
- 只读项目句柄可以命中缓存；未命中返回 `ErrReadOnly`，不会偷偷打开写连接。
- 大函数（>2048 条汇编）不写 `asm_lines` 行，读取时从汇编文本重建地址表。
- LowIR 使用 gob + 分块 zlib `payload_blobs`；`lowir_calls` 只保留稀疏调用
  索引。旧 v2 行通过 `legacy_rows=1` 回退读取。
- `lowirDigest` 直接使用 `payload_sha256`。

## 6. 内容寻址与漂移

`payload_blobs/payload_chunks` 按 sha256 分块存储压缩文本；区间读上限 8 MiB。
`binaries` 记录 `source_size`、`source_mtime_ns`、`source_sample_sha256`
（首/中/尾 4 KiB 采样）。懒解析前校验；同大小原地覆写返回 `ErrInputChanged`。

## 7. CLI

所有项目库命令都在 `reify project` 下：

```sh
reify project import <binary> [--store DIR] [--ephemeral] [--json]
reify project show <project-id> [--json]
reify project show <project-id> <ref> [--meta] [--json]
reify project lift <project-id> <ref> --mode asm|lowir|source|ssair|all [--wait] [--json]
reify project save-ssa <project-id> --function <ref> [--staged NAME] [--json]
reify project save-ssa <project-id> --all [--staged NAME] [--json]
reify project stream <binary> --mode ... [--output FILE]
reify project reimport <project-id> [--source PATH]
reify project stats <project-id> [--json]
reify project job status|wait|result|cancel|list <project-id> [<job-id>]
```

`--ephemeral` 使用临时库，进程结束删除。`stream` 是零库流式导出；`save-ssa`
写 ssadb，不写项目库。

普通 `reify` 入口也可以用项目库，但需要显式 `--store`：

```sh
reify inspect --store DIR <binary>              # 文件信息 + 函数列表
reify lift --store DIR --func REF --mode asm <binary>  # 单函数解析并缓存
```

不带 `--store` 时 `reify inspect/lift` 保持零库直解析路径；`reify save` 仍是
ssadb 直存路径，函数级 SSAIR 保存使用 `reify project save-ssa`。项目库 API 在
`common/yak/reify/project`：

```go
store, _ := project.OpenStore(dir)
handle, _ := store.Import(ctx, binaryPath)
page, _ := handle.Overview(ctx)          // 只读，函数列表
content, _ := handle.FunctionContent(ctx, ref) // 只解析一个函数
result, _ := handle.Lift(ctx, ref, project.LiftLowIR)
```

## 8. 实测（node 123,655,872 B，2026-12-09）

| 项 | 结果 |
| --- | --- |
| import 墙钟 | 6.64 s（低负载）/ 10.5 s（外部 scan 并发） |
| import 峰值 RSS | 237,396 KiB |
| import 分析器调用 | 0 |
| index / show 元数据 | 19–20 ms / 24 ms |
| index/show 写 syscall | 0 pwrite、0 fsync |
| 64 KiB 函数冷 lift | persist 46–49 ms，31,848 指令 |
| 只读缓存命中 | 29.8–31.4 ms 稳态；首读 74 ms |
| v2→v4 迁移 | 101,437 函数可读 |
| 单函数 save-ssa | 1 函数、5 blocks、172 指令、32 ms |
| `save-ssa /bin/ls --all` | 336 函数、100,269 指令、2.80 s |

12 MB Go 二进制全量 Save RSS ≤1.5 GiB 未验证：本机没有该 Go 样本。

## 9. 能力边界

已有：元数据导入、两阶段 show、单函数 lift、单函数/全量 save-ssa、ssadb
关联、v3 紧凑 LowIR、临时库、零库 stream、原子导入、只读缓存命中、v1/v2/v3
迁移。

未做（M2）：`catalog.sqlite`、配额 LRU、payload/临时库 GC、Windows 真实
文件锁、Worker 多项目调度、PE/Mach-O 边界增强、独立 reify 入口的完整
CLI/MCP 映射。不支持的能力返回显式 `unavailable`。
