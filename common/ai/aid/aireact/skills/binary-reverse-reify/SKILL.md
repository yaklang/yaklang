---
name: binary-reverse-reify
description: 使用 Reify 内置工具逆向分析原生二进制（ELF/PE/Mach-O/COFF/ar/MZ）、WebAssembly、裸固件与 Firmware 镜像、.NET 程序集和 Java 字节码（.class/.jar/.war/.apk/.dex），完成格式识别、入口与符号定位、反汇编、伪代码反编译、结构体恢复、调用图、交叉引用、数据提取和大文件持久化分析。
metadata:
  display_name_zh-CN: 二进制逆向与反编译 (Reify)
---

# 二进制逆向与反编译 (Reify)

适用于二进制、固件、.NET 程序集、Java 字节码与 APK 的结构化逆向。Reify 返回统一 JSON 报告；先用轻量检查定位目标，再对确定地址或函数调用分析与数据读取工具。

## 工具选择：问题到调用

`reify_*` 工具默认不在通用工具清单中展示；先通过 `require_tool` 加载需要的工具说明，再调用：

| 问题 | 工具与参数 |
| --- | --- |
| 判断文件格式、架构与语言 | `reify_inspect` 参数 `path`，`view="detect"` |
| 找入口与 main | `reify_inspect` 参数 `view="entry"`，可加 `debug_file="auto"` |
| 看节表与可执行节 | `reify_inspect` 参数 `view="sections"`、`exec_only=true`、`program_headers=true` |
| 找函数边界与过滤函数 | `reify_inspect` 参数 `view="functions"`、`filter`、`limit`、`offset`；边界可疑时加 `check_boundary=true` |
| 查符号与导入 | `reify_inspect` 参数 `view="symbols"`（`symbol_include`、`symbol_kind`）或 `view="imports"`（`with_plt=true`） |
| 动态依赖与导入可达性 | `reify_inspect` 参数 `view="dynamic"`、`reachability=true` |
| 反汇编单函数/多函数 | `reify_analyze` 参数 `action="disasm"`、`function`（逗号分隔多函数）或 `address`/`range`、`size`；`asm_syntax`、`annotate`、`jump_tables` |
| 看伪 C 伪代码 | `reify_analyze` 参数 `action="source"`、`function`；省略内联数据用 `code_only=true`，打包可达被调函数用 `self_contained=true` |
| 切换 IR 表示层 | `reify_analyze` 参数 `action="lift"`、`mode="asm\|lowir\|ssair\|source\|all"`、`function` 或 `address`/`size` |
| 恢复结构体布局 | `reify_analyze` 参数 `action="structs"`、`struct_name`、`min_fields` |
| 一个地址的综合解释 | `reify_analyze` 参数 `action="explain"`、`address` |
| 查看调用图 | `reify_analyze` 参数 `action="calls"`、`function` 或 `address`、`depth`、`reverse`、`all` |
| 伪代码行与指令追踪 | `reify_analyze` 参数 `action="trace"`、`function`+`line` 或 `address` |
| DWARF 行号查询 | `reify_analyze` 参数 `action="addr2line"`、`address`、`inline=true` |
| 搜索字符串、常量或字节 | `reify_search` 参数 `action="search"`、`value`、`kind`、`substring`、`regex`、`case_insensitive`、`with_refs=true` |
| 枚举可打印字符串 | `reify_search` 参数 `action="strings"`、`min_len`、`encoding`、`used_by`、`with_refs=true` |
| 查地址被谁引用 | `reify_search` 参数 `action="xref"`、`address`/`addresses`、`sources="insn,reloc,got,data"`、`from_strings`、`with_values=true` |
| 按类型解码数据 | `reify_search` 参数 `action="extract"`、`address`/`addresses`、`kind`、`size`、`context`、`file_offset=true` |
| 解析结构体数组表 | `reify_search` 参数 `action="table"`、`address`、`stride`、`count`、`fields`、`resolve_relocations=true`、`deref_string=true` |
| 十六进制转储 | `reify_search` 参数 `action="dump"`、`section` 或 `address`、`size`、`max_bytes`、`file_offset=true` |
| Java 类/方法列表 | `reify_analyze` 参数 `action="java"`、`class_name`、`limit`、`offset` |
| Java/APK/DEX 反编译 | `reify_analyze` 参数 `action="java"`、`class_name`、`decompile=true`；Multi-Release JAR 用 `jdk_version` |
| .NET CIL 分析 | 先 `reify_inspect` 看格式（kind=dotnet, format=pe-dotnet）；再 `reify_analyze` 参数 `action="disasm"`、`action="lift"` 或 `action="source"`、`function`；统一走 Yaklang msil 主线 |
| 裸固件/HEX/S-Record | 先 `reify_inspect` 参数 `loader="raw"`（或 `ihex`/`srec`）、`arch`、`bits`、`endian`、`base_addr`；随后分析工具沿用同一组目标参数 |
| 大文件跨轮复用 | `reify_project` 参数 `op="create"` → `op="analyze"` → `op="read"`；目录与索引见 `op="list"` / `op="stats"` |

## 三步定位工作流

1. **识别与定位**：先调用 `reify_inspect` 参数 `view="detect"`，再按需看 `view="entry"`、`view="sections"`、`view="functions"`。只读元数据，不执行目标。
2. **聚焦分析**：用第一步得到的函数名、`fn:0xADDR:name` 或十六进制地址调用 `reify_analyze` 的 `disasm` / `source` / `explain` / `calls`，不要对整个大二进制盲目反编译。
3. **取证与扩展**：需要常量、字符串引用或原始字节时调用 `reify_search` 的 `search` / `strings` / `xref` / `extract` / `dump`；结果不完整时按 `truncated`、`coverage` 与诊断信息缩小范围或翻页。

目标参数在 `reify_inspect`、`reify_analyze`、`reify_search` 中保持一致：`loader`、`arch`、`bits`、`endian`、`base_addr`、`target_mode`、`store`、`hex`、`timeout_seconds`。裸固件必须显式给出 `loader="raw"`（或 `ihex`/`srec`）与 `arch`。`hex=true`（默认）时地址与偏移输出为 `0x...` 字符串；需要直接算术或过滤时可用 `hex=false`。

## 预算与大文件

- `reify_inspect` 默认 `detail=summary`（参数 `"detail": "summary"`）；列表默认 `limit=100`，最大 2000。对话里先看摘要，只有需要完整列表或指令时才用 `detail="body"` 或 `detail="full"`。
- `reify_analyze` 默认 `limit=200`，结果可用 `offset` 翻页；`structs` 与未指定 `class_name` 的 `java` 默认 `summary`。反编译长函数时先用短 `limit` 或 `detail="body"` 控制上下文。
- 大体积二进制（通常大于 10 MiB）优先使用 `reify_project`：
  1. `op="create"` 参数 `path` 与 `store`，记录返回的 `project.project_id`。
  2. `op="analyze"` 参数 `store`、`id`、`function`（省略 `function` 时按 `limit`/`offset` 分析全部），结果会写入 SQLite 分析库并给出 `cache_hit`、`result_digest`、`stats`。
  3. `op="read"` 参数 `store`、`id`、`function`、`mode="source"` 或 `"ssair"` 读取缓存文本；`op="stats"` 看容量与计数，`op="list"` 选库，`op="gc"` 仅在明确需要清理时使用。
- 同一轮对话里多次分析同一目标时复用 `reify_project` 的缓存与同一个 `store`；不同任务使用独立 `store`，不要混用缓存。
- 每次调用都检查 `stats.output_bytes`、`stats.clipped` 与 `truncated`。预算不足时报告缺口并列明下一次调用的条件，不把截断结果当成完整答案。

## 批量并行调用

多个互不依赖的函数反编译或反汇编可以在工具层的 `directly_call_tool_params_group` 中并行提交。为每个子调用使用相同的 `reify_analyze` 工具、各自独立的 `function` 或 `address`，例如一次提交 3–8 个 `action="source"` 或 `action="disasm"` 子调用并各自带上合理的 `limit` 与 `detail`。先确保每个子调用的参数完整；若某个参数依赖前一个结果，改为顺序调用。批量调用属于工具层，不需要也不存在专用的 `reify_batch` 参数。

## 结果解释与证据溯源

- 每个报告首先检查 `ok`、`error.code` 和 `error.message`。业务失败（如 `unsupported_input`、`class_not_found`、`timeout`）会保留结构化报告；参数非法与路径为空会直接返回工具错误。
- 引用事实时带上证据字段：`source`、`confidence`、`coverage`、`stats`、`truncated`。函数边界与反编译文本的 `confidence` 为启发式结果时，明确说明置信度，不把它当成精确调试信息。
- `truncated` 非空或 `stats.clipped=true` 表示列表或文本被裁剪；`coverage` 不完整表示部分区域未扫描或被覆盖策略限制。报告范围与缺口，不声称已检查未返回的内容。
- 不支持的目标格式直接报告 `error.code` 与诊断信息；不要切换到 `read_file` 手工解析二进制后再假装是 Reify 结果。
- Java 类查询为空或未找到类时检查 `class_name` 与 `class_not_found`；.NET 与原生格式的判断以 `view="detect"` 的 `kind`/`format` 为准。

## 常见失败与重试

| `error.code` | 处置 |
| --- | --- |
| `input_not_found` | 核对 `path` 与 `store`；不要编造分析结果 |
| `unsupported_input` | 先用 `reify_inspect` 的 `view="detect"` 确认 `kind` 与 `format`；裸固件补 `loader="raw"` 与 `arch` |
| `class_not_found` | 用 `reify_analyze` 的 `action="java"` 列出类名后再读取或反编译 |
| `addr_unmapped` | 用 `view="sections"` 与 `address` 过滤确认地址落在哪个节 |
| `usage` | 检查互斥参数与枚举值，尤其是 `function` 与 `address` 的互斥以及 `range` 与 `address`/`size` 的互斥 |
| `timeout` | 缩小 `limit`、缩短 `range` 或改用 `reify_project` 增量分析后重试 |

参数校验失败时工具直接返回错误；后端业务失败时保留 `ok:false`、`error.code`、`diagnostics` 与 `stats`，应依据 `error.code` 重试。对同一输入做多次检查时保持目标参数一致：`loader`、`arch`、`bits`、`endian`、`base_addr`、`target_mode` 与 `store`。
