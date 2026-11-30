# code-scan 前端 kind：source 与 binary

本文说明 `yak code-scan` 如何从「只跑源码语言」扩展为「源码语言 + 二进制」两类 SSA 前端，
以及 Java 归档反编译为什么归入 binary，而不是第三种顶层 kind。

## 1. 目标

- `yak code-scan` 保留 `--all-language`，新增 `--all-binary`。
- 默认行为不变：不传新参数时只编译现有语言集合。
- 顶层只保留两类 kind：
  - `source`：所有源码语言前端，等价于现有行为。
  - `binary`：所有非源码输入。内部有子类型 `native` 和 `java-archive`，对外只暴露 `binary`。
- 三类输入都能产出 SSA，后续扫描、入库、风险链路一致：
  - 源码 → 语言前端 → SSA（现有）。
  - 原生二进制 → reify → LowIR → lowir2ssa → SSA。
  - Java 归档（jar/war/ear）→ 反编译为 Java 源码 → Java 前端 → SSA。
- 结果、数据库、日志都能看出程序来自哪个 kind。

## 2. Kind 模型

`ssaconfig.FrontendKind` 只有两个取值：

| kind | 含义 | 语言前端 |
| --- | --- | --- |
| `source` | 源码语言前端，现有全部语言 | 由 `ssaconfig.Language` 决定 |
| `binary` | 非源码输入，内部再分子类型 | native 记为 `C`；java-archive 为 `JAVA` |

- 空值按 `source` 解释，保证旧配置、旧 JSON、旧脚本不变。
- `--all-language` 仍然是 `source` kind 内部的「遍历全部语言」，不是新 kind。
- 子类型只用于日志、程序命名和识别逻辑，不写进 `frontend_kind` 字段，也不作为 CLI 参数。

配置落点：`ssaconfig.Config.Frontend`（JSON 字段 `Frontend`）。

```json
{
  "Frontend": {
    "kind": "binary",
    "include": ["source", "binary"]
  }
}
```

- `kind`：当前这份编译配置属于哪一类。每个 per-kind 子配置只写自己的 kind。
- `include`：扫描请求的 kind 列表。空表示 `[source]`。
- JSON 里的非法 kind 直接报错，不静默降级为 source。

## 3. 注册模型

注册表位于 `ssaapi`，注册项由真正拥有该前端的包在 `init()` 里写入。

```go
type FrontendKindRegistration struct {
    Kind     ssaconfig.FrontendKind   // source / binary
    Subtype  string                   // source: ""；binary: native / java-archive
    Language ssaconfig.Language       // 预处理结果要交给哪个语言前端；native 为 C
    Match    func(ctx, path string) (bool, error)
    Prepare  func(ctx, path string) (*FrontendKindPrepared, error)
    Describe string
}
```

- `Match`：识别条件。只对**文件**调用，目录由调用方展开。
  - native：reify loader 的头部探测（ELF / PE / Mach-O 等）。
  - java-archive：`.jar/.war/.ear` 后缀 + zip 魔数。
  - `source` 不注册 `Match`，它是兜底 kind。
- `Prepare`：预处理。返回一个源码树目录和要使用的语言前端。
  - java-archive：把归档成员反编译成 `.java` 写入临时目录。
  - native：没有源码树，由编译驱动直接构建 SSA。
- `Language`：预处理后交给哪个语言前端编译。java-archive 是 `JAVA`。
- 同一 kind 可以有多个子类型注册项；重复 `(kind, subtype)` 直接报错。

注册发生在：

- `ssaapi`：注册表原语、解析与 claim 规则，不感知具体输入格式。
- `ssa_compile`：注册 `source`、`binary/native`、`binary/java-archive`，因为它是编译驱动层，
  已经依赖 reify、javaclassparser 和 Java 编译链路。
- 没链接 `ssa_compile` 的构建只有 `source`；请求 `binary` 会得到明确错误，不会静默降级。

## 4. Java 反编译解耦

现状：jar/war 由 Java 前端内部的 `OpenArchiveCodeSource` 打开，`WrapWithPreprocessedFS`
把 `.class` 以 `.java` 文本形式暴露给解析器。反编译逻辑嵌在 Java 前端的文件系统里。

新结构：

1. `binary/java-archive` 注册项的 `Match` 判断输入是不是 Java 归档。
2. `Prepare` 用 `javaclassparser` 的 jar reader 读取成员，
   把 class 的反编译结果写成真实 `.java` 文件，落到本次运行的临时目录：
   `$YAKIT_HOME/temp/java-decompile-<target>-<rand>/`。
3. 生成一份新的编译配置：
   - `Frontend.Kind = binary`
   - `BaseInfo.Language = java`
   - `CodeSource.Kind = local`，`LocalFile = 临时目录`
4. 交给现有 Java 语言前端，走正常源码编译，不新增第二条 Java 编译路径。
5. 编译结束删除临时目录。`ir_sources`、`ir_codes` 已落库，删除不影响后续扫描。

这样：

- 反编译是「预处理」，不是 Java 前端内部分支。
- Java 前端仍然只接收 `.java` 源文件，接口不变。
- 换反编译器只需要换注册项的 `Prepare`。

路径语义：风险路径指向临时目录里的 `.java`；程序名记录原始输入名（见 §6.2）。

## 5. 原生二进制链路

```text
binary/native Match(reify.Check)
  -> reify.Lift(mode=ssair, cache=DBWrite)
     -> loader 读取 ELF/PE/Mach-O
     -> asm2lowir
     -> lowir2ssa.Convert
  -> Program.SaveToDatabase()
  -> ssaapi.FromDatabase() 交给扫描
```

- 程序语言记为 `C`：这是 reify 现有约定，让 C 语言规则可用。
- 程序行 `frontend_kind = binary`，因此可以和普通 C 源码程序区分。
- `--memory` 扫描时使用内存 cache，不落库。

## 6. code-scan 调度

### 6.1 默认路径

请求 kind 为空 → `[source]`。

- `source` 编译一次，语言由现有探测决定。
- 传 `--all-language` 时，`source` 内部遍历全部语言，行为与今天一致。
- 不传 `--all-binary` 时，注册表里的 binary 项完全不会被调用。

### 6.2 加入 binary

`--all-binary` 把 `binary` 追加到请求列表：

```text
请求 kind = [source, binary]（--all-binary）
         或 [source]          （默认）
```

调度步骤：

1. 解析 kind（在收集代码源之前，避免收集环节把 jar 改指到解压目录）。
2. `source`：
   - 目标本身是文件，且该文件被 `binary` 命中 → 跳过 `source`，避免同一输入编译两遍。
   - 目标是目录 → 正常编译；若 `binary` 也在运行，则隐藏归档文件
     （`jar_recursive_parse=false`），归档交给 binary。
3. `binary`：
   - 目标是文件 → 识别子类型，构建一个程序。
   - 目标是目录 → 有界遍历，按注册项识别原生二进制和 Java 归档，每个输入构建一个程序。
     目录遍历复用 `--exclude-file` 与默认排除规则。
   - 单个输入失败只记录错误并继续下一个输入。
4. 所有 kind 编译完成后，把程序集合交给现有 SSA/struct/source 扫描阶段。

程序命名：

- `source`：保持调用方传入的 program name，兼容旧行为；`--all-language` 仍加语言后缀。
- `binary`：`<base>-binary-<相对路径>`，路径分隔符转 `.`，超长截断；重名追加序号。
  子类型不进入程序名，日志里可见。

### 6.3 失败与部分成功

- 每个 kind 的编译错误分别记录，join 后作为本次运行的错误返回。
- `binary` 的某个输入失败不阻止其它输入；已建好的程序照常进入扫描。
- `ErrNoFoundCompiledFile`（该 kind 没有可编译文件）按「跳过」处理，不算失败。
- 只有一个 source kind 时保留原有的「编译失败即中止」行为。
- 多 kind（或 `--all-language` 的多次编译）时，单个 kind 失败不阻止其它 kind；
  只要至少一个程序可用，扫描阶段照常执行。
- 是否成功仍由阶段结果决定：有可用阶段则 `Succeeded=true`，失败 kind 记录在错误里。

## 7. 命令行

新增：

```text
--all-binary    compile every binary input once and scan each program: native
                executables via reify and jar/war/ear archives via Java
                decompile; adds the binary frontend to the source run and can
                be combined with --all-language
```

保留：

```text
--all-language  compile every supported source language once and scan each program
```

校验：

| 组合 | 结果 |
| --- | --- |
| 默认 | 只跑 source |
| `--all-language` | source，遍历全部语言 |
| `--all-binary` | source（按探测语言）+ binary |
| `--all-language --all-binary` | source 全语言 + binary |
| `--program` + `--all-binary` | 错误：binary 需要源码输入 |
| `--all-binary` + 不存在的目标 | 错误：目标必须存在 |
| `--config` + `--all-binary` | 支持：等价于配置 `include` 追加 `binary` |

`--all-language` 与 `--language` 仍然互斥；`--all-binary` 和它们不冲突。

## 8. 兼容性

- 不传新参数时：
  - 请求 kind 为空，只跑 `source`；
  - 语言探测、编译单元、并发、错误处理都不变；
  - 程序名不变；
  - `ir_programs.frontend_kind` 写 `source`。
- 新增数据库列 `ir_programs.frontend_kind`，由现有 schema 注册自动迁移，旧行保持空值。
- 新增报告字段 `frontend_kind`（irify JSON 头），值 `source` / `binary` / `mixed`。
  SARIF 风险不新增字段；程序名仍然携带 kind 信息。
- 旧 JSON 配置没有 `Frontend` 段，读取时按 `source` 处理。

## 9. 测试与验收

单元测试：

- kind 解析、默认值、非法值、JSON 往返。
- 注册表的注册、查找、重复注册、未注册 kind 报错。
- claim 规则：文件目标被 binary 命中时 source 跳过；目录目标 source 隐藏归档。
- 部分失败：一个 kind 失败、另一个成功时结果仍可用。
- jar 识别 + 反编译落目录 + 清理；native 识别；目录发现输入；程序命名。

端到端：

- 默认：`yak code-scan -t <go 项目>` 行为与改动前一致。
- `--all-binary`：
  - 原生二进制产出 SSA 并跑扫描；
  - jar 产出 SSA 并跑扫描。
- `--all-language --all-binary` 同时运行，互不影响。
- binary 的单个输入损坏时，其余输入与 source 仍产出结果。
