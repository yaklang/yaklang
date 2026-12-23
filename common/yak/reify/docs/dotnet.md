# .NET 程序集（PE / CIL）

本文描述 Reify 如何按既有三轴架构处理 .NET PE 程序集：PE loader 识别容器与元数据、`msil` 架构 parser 解码 CIL、`dotnet` 语言层报告程序集与恢复符号。

## 分层

| 层 | 位置 | 职责 |
| --- | --- | --- |
| 文件格式 | `loader/fileformat/pe` | 读取 PE 与 CLI 头，解析元数据并生成标准 `Image.Symbols`、`Hints`、`.dotnet.*` 只读映射节 |
| 共享元数据 | `loader/internal/dotnetmeta` | BSJB 元数据根、表流、堆、签名、属性、方法头与 token 名称解析 |
| 指令集 | `loader/arch/msil` | `ArchMSIL` parser：解码 CIL 方法体、提升 LowIR、反汇编与边界发现 |
| 语言层 | `loader/language/dotnet` | 识别 .NET 产物，生成 `LanguageReport`，恢复 `Symbol.Identity` |
| 公共契约 | `core` | `ArchMSIL`、`LanguageDotNet`、`SourceDotNetMeta` |

`loader/internal/dotnetmeta` 是三个 package 共用的内部实现；顶层 `reify` 与 `cmd/reify` 不引用它。`msil` 与 `dotnet` 只通过标准 `ByteReader`、`Image.Sections`、`ParseRequest.ReadMemory` 读取数据，`ParseRequest` 没有 .NET 专用字段。

## PE loader

PE 可选头数据目录 14（COM descriptor）非零时，loader 按 RVA 读取 72 字节 `IMAGE_COR20_HEADER`：

- 检查 `cb` 不小于 72，读取运行时主/次版本、元数据 RVA 与大小、Flags、EntryPointToken。
- 元数据目录必须存在且完整落在 PE 原始节的文件数据内。
- 解析 BSJB 元数据根、`#~` 表流与 `#Strings` / `#US` / `#GUID` / `#Blob` 堆；元数据解析诊断并入 Artifact。
- 命中托管映像后 `Artifact.Kind` 为 `bytecode`，`Target.Architecture` 为 `msil`。`Target.Bits`、OS、ABI、机器标识（`Target.Machine`）与 `Image.ObjectType`（`PE32` / `PE32+`）仍来自 PE 头。

PE loader 不改写输入文件，而是登记三个只读文件映射节，供 parser 与语言层通过标准节读取：

| 节名 | 虚拟地址 | 文件内容 |
| --- | --- | --- |
| `.dotnet.meta` | `dotnetmeta.MetaBaseAddr` | 原文件中元数据目录的 BSJB 字节，大小为元数据大小 |
| `.dotnet.cli` | `dotnetmeta.CLIBaseAddr` | 原文件中 72 字节 COR20 头 |
| `.dotnet.pe` | `dotnetmeta.PEBaseAddr` | 从文件偏移 0 开始的 DOS/COFF/可选头/节表头部，用于读取 `ImageBase` 与头长度 |

`inspect` 的节表会列出这三个节。它们与原 PE 节虚拟地址不重叠，不作为可执行区域。

### 标准符号、入口与提示

loader 为每个有效 IL 方法写入 `Image.Symbols`：

- 条件：`MethodDef` 的 `RVA != 0`，且实现标志低两位为 0（IL）；方法头可通过 PE 文件映射解析。
- `Address = ImageBase + Method.RVA`。
- `Size = 方法头大小 + CodeSize`，不包含 4 字节对齐后的异常处理节。
- `Name = 声明类型全名::方法名`（命名空间通过类型全名保留）。若同一“类型全名::方法名”对应多个 `MethodDef` 行，则每个名称追加 `@0x<RVA>`，例如 `Demo.Program::Concat@0x1000` 与 `Demo.Program::Concat@0x1010`。
- `Kind = function`，`Source = dotnet-metadata`。

CLI `EntryPointToken` 指向 IL `MethodDef` 时，`Image.Entry` 指向该 IL 方法地址；否则保留 PE 可选头原生入口（若有）。可执行 PE 节、`Hints.FunctionStarts` 等线索照常生成，但 `msil` parser 只使用 `SourceDotNetMeta` 函数符号作为 IL 方法边界；混合模式映像中的原生函数起点不会被当成 IL 方法。

混合模式 PE（同时包含原生机器码与 IL 方法）当前只提升 IL 方法。`Target.Architecture` 仍为 `msil`，原始机器字段与原生节信息保留；原生方法体尚未拆分给原生 parser。

## `loader/internal/dotnetmeta`

该包承载与容器无关的元数据逻辑，拆为：

- 元数据根与流读取、压缩整数与 UTF-16LE 解码（`metadata.go`）。
- 元数据类型模型（`model.go`）：映像、流、程序集、引用、类型、方法、字段、成员引用、TypeSpec、MethodSpec 与摘要。
- 表解析与名称缓存（`session.go`）、方法/字段签名解码（`signature.go`）、属性位渲染（`attributes.go`）。
- 共享元数据缓存（`metadata_cache.go`）：128 位采样键、single-flight、最近使用淘汰、256 MiB 预算，并携带 `CLIHeader` 与 `ImageBase`。
- 公共查询（`api.go`）：COR20 头解析、PE `ImageBase` 读取、IL 方法头解析、`#US` 用户字符串读取、token 显示名、独立签名与局部变量签名、`MethodStackInfo`、`MethodByRVA` / `MethodByToken` / `MethodSymbolName`。

`ParseMetadata` 只建元数据模型，不读取方法体。`MethodStackInfo` 供 `call` / `callvirt` / `newobj` / `calli` 在 LowIR 提升时计算弹栈与压栈数量。

## `loader/arch/msil`

`Parser` 实现 `core.Parser`、`core.Disassembler`、`core.BoundaryDiscoverer` 和 `core.ArchFactsProvider`，并注册在 `arch.All()` 中。

### 请求解析与缓存

- `Check` 接受 `Architecture == msil` 且地址位数 32 或 64 的目标。
- `Parse` 与 `Disassemble` 通过 `ParseRequest.ReadMemory` 读取 `.dotnet.cli` 与 `.dotnet.meta`：从 COR20 头得到元数据大小，从缓存条目得到 `ImageBase`，再用 `request.Address - ImageBase` 查找 `MethodByRVA`。只有缓存未命中时读取 `.dotnet.pe` 的 PE 可选头。
- `loader/internal/dotnetmeta` 共享元数据缓存：PE loader、`dotnet` 语言层与 `msil` parser 共用一次 BSJB 解析结果。缓存键由元数据大小与 4 段 64 字节确定性采样片段计算 128 位非密码学哈希；同 key 并发装载使用 single-flight，缓存上限为 8 份且总元数据预算 256 MiB，按最近使用淘汰。条目同时保存 `CLIHeader` 与 `ImageBase`。
- 方法头与 IL 字节从 `ParseRequest.Reader`（当前函数区域）读取；异常处理节位于区域之外时，通过 `ReadMemory` 按方法地址偏移读取。`MemberRef` 与 `MethodSpec` 的调用栈效应在解析元数据时预先缓存，`MethodStackInfo` 对已缓存 token 直接返回。
- 解析失败（无映射、地址低于基址、超 32 位 RVA、未知方法、非 IL 方法、请求区短于方法总大小）返回错误。单条指令畸形、分支无效、异常节错误等写入诊断并保留已解码部分。

### 方法体解码

- 支持 tiny 与 fat 方法头；fat 头要求至少 12 字节，头大小至少 12，代码大小非零且不超过 64 MiB。
- 支持单字节与 `0xfe` 双字节 opcode 表；解析短/长分支、`switch`、整数/浮点常量、局部/参数变量、metadata token 与 `#US` 字符串。`ldstr` 在 `Raw` 操作数位置保留 token，并在显示文本中渲染 `#US` 字符串。
- 诊断码包括 `il-truncated`、`il-unknown-opcode`、`il-branch-target`、`il-local-signature`、`il-token-error`、`il-eh-section`，方法体诊断会带方法 token 前缀。
- 异常处理节支持小/大两种 EH 表子句（catch、filter、finally、fault）；节头大小、数据区范围或异常范围越界会产生 `il-eh-section` 诊断。

### LowIR 与控制流

每个方法输出一个 `core.Function`，`Address` 为方法头地址，块与指令地址为 `方法地址 + HeaderSize + IL 偏移`：

- 基本块起点：方法入口、分支目标、终结指令之后、异常处理 try/handler 边界。
- 块内维护求值栈，已知栈值时把值作为操作数；跨块求值栈不建模，块开始时栈状态未知。
- `ret` → `OpReturn`；无条件分支 → `OpJump`；条件分支 → `OpBranch`；`switch` 展开为合成二路分支块链，无效目标记 `il-block-target`。
- `nop` → `OpNop`；`throw`、`rethrow` 及其他无法连接的结束点生成 `OpTrap` 并附 `il.<name>` 标记。
- 非终结指令生成带 `il.<mnemonic>`（有操作数时附操作数）的 `OpIntrinsic`，并按其栈效果产生 64 位 opaque 结果；调用族通过元数据签名计算参数与返回值数量。
- 块若未以终结指令结束：有下一块时补 `OpJump`，否则生成 `il.fallthrough` 的 `OpTrap` 并记 `il-block-end`。

异常处理区间只影响基本块切分；当前不生成 SSA 异常边。`Facts()` 声明虚拟参数寄存器 `p0`–`p15`、返回寄存器 `r0` 与帧栈指针 `sp`（栈向低地址增长）；这些是统一 `lowir2ssa` 消费的模型，不表示真实 CLR 物理寄存器。

### 反汇编

`Disassemble` 对每条 IL 指令输出 `DisassemblyLine`：

- `Address = 方法地址 + HeaderSize + IL 偏移`。
- `Size` 为该 IL 指令的字节长度，`Bytes` 为原始 IL 字节（不含方法头），`Text` 含地址、十六进制字节、助记符与操作数。
- `Parse` 设置 `WithAssembly` 时，`ParseResult.Assembly` 为同类逐行文本。

### 边界发现

`DiscoverBoundaries` 从 `image.Symbols` 取 `Source == dotnet-metadata` 且大小为非零的函数。若映像没有 `.dotnet.meta` 节且完全没有此类符号，则回退为从 `FunctionStarts` 提示读取方法头计算大小；带 `.dotnet.*` 节但无 IL 符号的映像返回空列表，避免把混合模式原生函数误当 IL。

## `loader/language/dotnet`

`DotNet` 实现语言层接口与 `BytecodeSupport`：

- `Detect` 读取 `.dotnet.cli` 并校验 `.dotnet.meta` 节大小；元数据解析结果来自共享缓存。命中时置信度为 `certain`。`language.Detect` 用于 `check` 的轻量字节码报告，不恢复符号。
- `Runtime` 形式为 `CLR <major>.<minor> / <metadata version>`，例如 `CLR 2.5 / v4.0.30319`；元数据版本为空时只写 `CLR <major>.<minor>`。
- 证据记录 `.dotnet.meta` / `.dotnet.cli` 节、CLI 运行时/Flags/入口 token、元数据版本、模块名、程序集名/版本/公钥 token（存在时）以及类型数、方法数、IL 方法数。元数据解析诊断写入 `Notes`。
- `Notes` 同时记录当前限制：跨块求值栈与异常边未建模、`#US` 字符串未接入通用字符串模型；存在非 IL 方法体时标注混合模式只提升 IL。
- `Recover` 为每个 IL 方法返回函数符号，名称为 `Type::Method` 或重载消歧后的 `Type::Method@0xRVA`；容器已有同地址非零符号大小时直接复用，否则读取方法头计算。`Identity` 填 `Package=类型命名空间`、`Receiver=类型全名`（含嵌套类）`、`Function=方法名`、`Generic=GenericArity>0`。不覆盖平台 ABI。
- `Strings` 注册 `pointer-length` / `utf-8` 基础模型并明确标注限制。.NET `#US` 用户字符串是元数据堆中带压缩长度头的 UTF-16LE 数据，按 metadata token 定位，`reify strings --at <addr>` 不能直接按虚拟地址解码；`ldstr` 用户字符串可在反汇编文本中看到。

`inspect` 报告目标、架构、parser、语言证据与节表；`--func` 按 `Image.Symbols` 名称选择方法；`project` 使用标准符号索引；需要查询 IL 方法体时在目标范围内执行 `lift`。

## 命令行

统一命令按标准管线工作：

```sh
# 头部检查与元数据识别；不解码方法体
"$REIFY" check app.dll
"$REIFY" inspect app.dll
"$REIFY" inspect --json app.dll

# 反汇编单个重载方法
"$REIFY" lift --mode asm --func 'Demo.Program::Concat@0x1000' app.dll

# 提升为 LowIR 或 SSAIR
"$REIFY" lift --mode lowir --func 'Demo.Program::Concat@0x1000' app.dll
"$REIFY" lift --mode ssair --func 'Demo.Program::Concat@0x1000' app.dll

# 全镜像流式摘要（受默认函数数与字节预算约束）
"$REIFY" lift --mode lowir --no-structs --summary app.dll

# 保存到 ssadb 项目
"$REIFY" save --name demo-dll app.dll
```

- `check` 只检查 PE/CLI 头和元数据，并像其他字节码产物一样填充 `Language` 报告；不依次解码全部 IL 方法体。
- `inspect` 输出 `Kind: bytecode`、`Target: msil`、`Parser: msil`、`Language: dotnet`、运行时与证据，以及含 `.dotnet.*` 的节表。
- `lift` 使用标准选择参数：`--func` 按 `Image.Symbols` 中的名称选择；`--address` 取虚拟地址（`ImageBase + RVA`），`--size` 必须与 `--address` 搭配；`--section` 按 PE 节名选择。未指定函数、地址或节时自动发现全部 IL 符号，并受默认 512 函数 / 512 KiB 扫描预算限制，超出时标记 `partial`。
- `--summary` 在 CLI 流式路径中丢弃正文，仅输出范围、计数、语言报告与诊断；它不影响非流式 `all`、`source` 或带 `--json` 的完整输出。
- `--workers`、`--batch-size`、`--fast`、`--no-structs` 对 .NET 产物与原生产物含义相同，均走标准 `asm2lowir` / `stream` / `save` 管线。
- 未指定函数、地址或节时，`lift` 自动发现全部 IL 方法并按默认预算抽样，超出时标记 `partial`；需要完整检查时显式指定目标方法或范围。

## 当前限制

- 仅解码 `MethodDef` 标记为 IL 且 RVA 非零的方法；原生方法、运行时实现方法、依赖模块方法与资源中的方法不做提升。
- 元数据解析不跟随外部依赖程序集，不解析 `#US` 字符串到虚拟地址，也不为 `AssemblyRef` 解析外部类型定义。
- 每个方法只生成一个含基本块的 LowIR 函数；跨块求值栈类型与异常处理边尚未进入 SSA。`calli`、泛型实例化等只保留 token/签名显示与粗略栈效果。
- PE loader 不修改原节；`.dotnet.*` 是零拷贝文件映射节，修改输入文件后 Artifact 不负责重新解析。
- 畸形方法头的方法不会被 PE loader 列为可提升符号；其元数据事实仍在语言层报告中，符号大小可能为 0。

## 参考

- [ECMA-335: Common Language Infrastructure (CLI)](https://ecma-international.org/publications-and-standards/standards/ecma-335/)：第 II 部分元数据布局与逻辑，第 III 部分 CIL 指令集。
- [Microsoft：托管执行过程](https://learn.microsoft.com/en-us/dotnet/standard/managed-execution-process)：程序集、元数据与 CIL 执行模型。
- [ECMA-335 元数据规范](https://learn.microsoft.com/en-us/dotnet/framework/unmanaged-api/metadata/)。
