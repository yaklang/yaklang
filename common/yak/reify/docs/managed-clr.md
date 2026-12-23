# CLR 托管程序集（Managed PE / CIL）

本文说明 Reify 对 .NET 托管 PE 程序集的识别、解析、CIL 方法体解码与提升路径。
实现把格式读取和程序分析分开：Reify 只读取文件结构，不运行 CLR 运行时，也不执行 IL。

## 1. 术语

- **CLR**（Common Language Runtime，公共语言运行时）：.NET 执行托管代码的运行环境。运行时可以用即时编译器（JIT）将 CIL 转为本机指令。Reify 的 `clr` 包只做静态解析，不实现运行时。
- **CLI**（Common Language Infrastructure）：ECMA-335 定义的基础设施规范，包含 PE 中的 CLI 头、元数据表、签名和 CIL 指令集。
- **CIL / IL**（Common Intermediate Language）：托管方法体中的字节码。方法体不在元数据表中，而是从 `MethodDef.RVA` 指向的位置按需读取。
- **Managed PE**：带 CLI 头的 PE32/PE32+ 映像。PE 的 `Machine` 字段描述容器的目标架构，不能据此把 IL 方法当作机器码解码。
- **Native / Mixed-mode**：不含 CLI 头的 PE 是原生程序；同时包含原生代码和托管代码的混合模式映像，其 IL 方法体仍按 CIL 解析。

## 2. 为什么不能按原生 PE 解码

托管 PE 中的 IL 方法体存放的是字节码，不是机器码。若把 IL 交给 x86/AMD64 解码器，输出可能看起来像指令，但语义无意义。因此 loader 在发现 CLI 元数据后，把产物类型改为 `core.KindBytecode`，并挂载 `Artifact.Managed`：

```go
Artifact.Kind     == core.KindBytecode
Artifact.Managed  != nil   // *core.ManagedImage
```

`Target` 仍保留 PE 容器给出的架构、位数与字节序，用于描述容器；托管提升不经过架构 parser。

## 3. 加载与数据模型

### 3.1 PE 容器与 CLI 头

入口在 `loader/fileformat/pe/pe.go`：

1. 打开 PE 后检查可选头的数据目录项 14（COM descriptor）。没有该项时走普通原生 PE 路径。
2. 读取 CLI 头（`IMAGE_COR20_HEADER`）：
   - 头大小至少 72 字节；校验元数据 RVA 与大小。
   - 读取运行时主/次版本、Flags 与 EntryPointToken；不解析资源目录和扩展目录。
   - 读取元数据根（BSJB）；CLI 头损坏或元数据越界时返回错误（`TestLoadRejectsBrokenManagedHeader`）。
3. 构造 `core.ManagedImage` 并挂到 Artifact。此时不解码方法体。

入口点是 MethodDef token（`0x06......`）时输出方法签名；是 File token（`0x26......`）或未知 token 时保留 token 文本。

### 3.2 元数据解析

`clr/metadata.go` 与 `clr/session.go` 按 ECMA-335 解析：

- BSJB 根、版本字符串和流表；接受压缩 `#~` 或未压缩 `#-` 表流。
- 堆：`#Strings`、`#US`（用户字符串）、`#GUID`、`#Blob`。
- 按 ECMA-335 的表布局计算列宽和行偏移，解析模型需要的表，如 Module、TypeRef、TypeDef、Field、MethodDef、MemberRef、TypeSpec、MethodSpec、Assembly、AssemblyRef、NestedClass 和 InterfaceImpl。能定位表不代表已解释其中的所有字段。
- 表流截断、流地址越界或重复流名时返回错误；模型引用或签名无法解析时记录诊断。
- 解析后形成格式无关的模型：`ManagedImage` 保存程序集、模块、类型、方法、字段、成员引用、类型/方法实例化与签名。类型只引用 `Methods` 索引，方法表只保存一份。
- 方法签名、字段签名与局部变量签名由 `clr/signature.go` 解释；支持基本类型、数组、指针、`ByRef`、泛型参数、自定义修饰符等 ECMA-335 元素类型。无法解释的签名产生 `clr-signature-error` 诊断。
- 程序集引用只记录名称、版本、区域设置与公钥 token；解析阶段不加载依赖程序集。

`core.ManagedImage` 的只读查询接口：

| 接口 | 用途 |
| --- | --- |
| `Summary()` | 轻量计数，供 `check` / `inspect` 使用 |
| `MethodByToken` / `TypeByToken` | 按元数据 token 查询 |
| `TypeByFullName` | 按命名空间全名或短名查询类型 |
| `MethodsOfType` | 查询某类型的全部方法 |
| `MethodsByName` | 按简单名或 `Type::Method` 查询，未限定类型名时允许命名空间后缀匹配；同名重载全部返回 |

### 3.3 方法体解码

`clr/session.go` 与 `clr/body.go` 按需读取 `MethodDef.RVA` 的方法体：

- 支持 tiny 与 fat 方法头；fat 头读取 `MaxStack`、代码大小、局部变量签名 token、初始化标志与附加节标志。
- 读取 CIL 指令流：单字节 opcode 与 `0xFE` 双字节 opcode；操作数覆盖常量、局部变量/参数索引、元数据 token、分支偏移和 `switch` 跳转表。
- 解析分支目标到指令边界；指向指令中间的跳转报 `il-branch-target`。未知 opcode、截断指令和越界方法体分别产生诊断。
- 读取 `#US` 用户字符串、局部变量签名与异常处理节（catch / filter / finally / fault 起止范围）。
- `Session.DecodeMethod` 解码单个方法，`Session.DecodeAll` 遍历全部 IL 方法，`Session.Disassemble` 输出文本形式。
- 方法是否可解码由 `ManagedMethod.IsIL` 判断：RVA 非零且实现标志为 IL；native/runtime 方法不进入 IL 解码。

## 4. 到 LowIR 与 SSA

`clr/lowir.go` 把 IL 方法体转换为 `core.LowIR`：

- 每个 IL 方法对应一个 `core.Function`，地址为映像基址加方法 RVA，边界种类为符号。
- 基本块起点包括方法入口、每个分支目标、终结指令之后的指令、异常处理区间边界；块内按顺序发射指令，块末尾缺少终结指令时补显式跳转或 trap。
- 常规指令映射为 `il.<mnemonic>` 内建操作，`nop` 生成 `OpNop`。操作数引用块内求值栈上的值；调用族能解析签名时，按签名计算弹栈与压栈数量。
- 跳转、条件分支和返回分别生成 `OpJump`、`OpBranch` 和 `OpReturn`。`switch` 展开为条件分支链与合成块。`throw`、`break` 和无有效目标的控制流生成 `OpTrap`，不连接到异常处理块。
- 求值栈只在单个基本块内跟踪，不重建跨块栈状态；异常处理区间只记录在方法体中，不生成 SSA 异常边。
- 后续复用 `lowir2ssa.Convert` → YakSSA passes → `ssairtext` / `ssa2source`。源码模式生成 C 表示，不还原原始 C#。`save` 把选中的 IL 方法作为一个转换单元写入 `ssadb`。

例如，[PE 测试样本](../loader/fileformat/pe/pe_test.go)中的 `MethodDef` token `0x06000001` 对应 `static void Program::Main()`。该方法只有一条 `ret`。`TestLoadParsesManagedAssembly` 验证它生成 1 个函数、1 个基本块和 1 条 `OpReturn`。

## 5. 命令

### 5.1 `reify managed`

下面用 `app.dll` 表示待分析的托管程序集。先列出方法，再用文件中实际存在的类型名、方法名或 token 替换示例值。

```sh
reify managed app.dll
reify managed --types --limit 20 app.dll
reify managed --methods --limit 20 app.dll
reify managed --type Program app.dll
reify managed --method 'Program::Main' app.dll
reify managed --method 0x06000001 app.dll
reify managed --check app.dll
reify managed --json app.dll
```

`--method` 会匹配同名重载。`--limit` 默认 200，`0` 表示不限制；它也限制 `--type` 和 `--method` 列出的方法数。`managed --check` 不受列表上限影响；它解码全部 IL 方法并统计结构错误，存在硬错误时退出码为 1。

### 5.2 `inspect` / `check`

`reify check app.dll` 与 `reify inspect app.dll` 都不解码方法体。文本报告包含 `Kind: bytecode`、运行时版本、元数据版本、程序集名（如有）及类型、方法、IL 方法计数。`inspect` 还会显示可用的模块名和托管入口点。要检查方法体，使用 `reify managed --check app.dll`。

### 5.3 `lift` 与 `save`

`lift` 和 `save` 对托管映像使用托管路径，不经过架构 parser：

- 不传选择条件时提升全部 IL 方法。
- `--func <name>` 支持简单名与 `Type::Method` 形式，匹配多个重载时全部提升。
- `--address <value>` 接受方法 token、RVA 或映像基址加 RVA。无需 `--size`；`--section` 和 `--size` 不会裁剪 IL 方法体。
- `lift --mode asm` 输出 IL 文本；`lowir` 输出 LowIR；`ssair` 输出 YakSSA；`source` 输出 C 表示。

```sh
reify lift --mode asm --func 'Program::Main' app.dll
reify lift --mode lowir --address 0x06000001 app.dll
reify lift --mode ssair --func 'Program::Main' app.dll
reify save --name app-main --func 'Program::Main' app.dll
```

托管路径一次构造所选方法的 LowIR，不使用原生路径的函数抽样、并行分批或跨过程预处理。因此 `--workers`、`--batch-size` 和 `--fast` 不控制这条路径。`lift --summary` 也不会隐藏托管正文；输出仍包含完整格式化正文。

## 6. 诊断与限制

- 这是结构化读取器，不做 ECMA-335 完整验证、类型检查或 IL 执行。
- 跨基本块的 IL 求值栈不重建；不能从 IL 栈机语义恢复所有跨块数据依赖。
- 异常处理区间会影响基本块切分，但不映射为 SSA 的异常控制流边。
- 不加载被引用程序集，不解析资源、自定义特性参数或 P/Invoke 目标。
- 混合模式映像当前统一进入托管路径，只提升 IL 方法体；native 方法体不会自动交给原生 x86/AMD64 解码器。
- 方法体解码常见诊断码：`il-unknown-opcode`、`il-truncated`、`il-branch-target`、`il-decode-error`、`il-local-signature`、`il-eh-section`、`il-token-error`。`managed --check` 对 `DecodeAll` 返回的诊断统计硬错误，不执行 LowIR 转换。
- 元数据解析可报告 `clr-signature-error`、`clr-method-list`、`clr-field-list`、`clr-nested-cycle`。`il-block-end` 来自 LowIR 构造。不要把 `managed --check` 的硬错误数当作所有阶段的诊断总数。

## 7. 实现位置与测试

| 路径 | 职责 |
| --- | --- |
| `loader/fileformat/pe/pe.go` | COM descriptor / CLI 头读取、托管摘要与入口点 |
| `core/managed.go` | 与格式无关的托管模型与查询接口 |
| `clr/metadata.go` | BSJB 根、流、ECMA-335 表解析 |
| `clr/session.go` | 类型/方法名解析与元数据模型构建 |
| `clr/signature.go` | 方法、字段与局部变量签名解码 |
| `clr/body.go` | tiny/fat 方法头、CIL 解码与异常处理节 |
| `clr/opcodes.go` | CIL 操作码表与栈效果 |
| `clr/lowir.go` | IL 方法体 → LowIR 基本块与指令 |
| `managed.go` | `lift` / `save` 的托管入口、方法选择与输出 |
| `cmd/reify/managed.go` | `reify managed` 子命令与文本/JSON 报告 |

相关测试：

```sh
scripts/ssa-test.sh -count=1 ./common/yak/reify/clr ./common/yak/reify/loader/fileformat/pe
```

## 参考

- [Microsoft：托管执行过程](https://learn.microsoft.com/en-us/dotnet/standard/managed-execution-process)：编译器如何生成元数据和 CIL，以及 CLR 如何执行托管代码。
- [ECMA-335: Common Language Infrastructure (CLI)](https://ecma-international.org/publications-and-standards/standards/ecma-335/)：元数据布局与语义（第 II 部分）、CIL 指令集（第 III 部分）。

[返回 README](../README.md)
