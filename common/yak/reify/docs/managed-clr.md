# CLR 托管程序集（Managed PE / CIL）

本文说明 Reify 对 .NET 托管 PE 程序集的识别、解析、CIL 方法体解码与提升路径。
实现把格式读取和程序分析分开：Reify 只读取文件结构，不运行 CLR 运行时，也不执行 IL。

## 1. 术语

- **CLR**（Common Language Runtime）：.NET 的托管代码运行时，负责加载程序集、JIT 编译和执行 CIL。本仓库用 `clr` 作为相关解析代码的目录名，但该目录不实现 CLR 虚拟机或任何执行行为。
- **CLI**（Common Language Infrastructure）：ECMA-335 定义的基础设施规范，包含 PE 中的 CLI 头、元数据表、签名和 CIL 指令集。
- **CIL / IL**（Common Intermediate Language）：托管方法体中的字节码。方法体不在元数据表中，而是从 `MethodDef.RVA` 指向的位置按需读取。
- **Managed PE**：带 CLI 头的 PE32/PE32+ 映像。常见于 .NET Framework、.NET Core / .NET 5+、Mono 和 Unity 程序集。PE 的 `Machine` 字段往往只描述承载壳（例如 `I386`），不能用来选择指令集解码器。
- **Native / Mixed-mode**：不含 CLI 头的 PE 是原生程序；同时包含原生代码和托管代码的混合模式映像，其 IL 方法体仍按 CIL 解析。

## 2. 为什么不能按原生 PE 解码

托管 PE 在节中存放的是 IL 字节流，不是机器码。若把 IL 交给 x86/AMD64 解码器，输出可能看起来像指令，但语义无意义。因此 loader 在发现 CLI 元数据后，把产物类型改为 `core.KindBytecode`，并挂载 `Artifact.Managed`：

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
   - 读取运行时主/次版本、Flags、EntryPointToken、资源目录和若干扩展目录字段。
   - 读取元数据根（BSJB）；CLI 头损坏或元数据越界时返回错误（`TestLoadRejectsBrokenManagedHeader`）。
3. 构造 `core.ManagedImage` 并挂到 Artifact。`Check` 和 `inspect` 只给出摘要（程序集、模块、类型数、方法数、IL 方法数、入口点），不解码方法体。

入口点是 MethodDef token（`0x06......`）时输出方法签名；是 File token（`0x26......`）或未知 token 时保留 token 文本。

### 3.2 元数据解析

`clr/metadata.go` 与 `clr/session.go` 按 ECMA-335 解析：

- BSJB 根、版本字符串和流表；接受压缩 `#~` 或未压缩 `#-` 表流。
- 堆：`#Strings`、`#US`（用户字符串）、`#GUID`、`#Blob`。
- ECMA-335 表 0x00–0x2C，包括 Module、TypeRef、TypeDef、Field、MethodDef、MemberRef、TypeSpec、MethodSpec、Assembly、AssemblyRef、NestedClass、InterfaceImpl 等；列布局、编码索引（coded index）与压缩整数按规范解码。
- 表行数与列宽越界时返回错误或诊断，流地址、重复流名与截断头都会被拒绝。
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
- 每条 IL 指令映射为 `il.<mnemonic>` 结构化内建；操作数引用块内求值栈上的值，调用族按签名计算弹栈与压栈数量。
- `switch` 降低为条件分支链与合成块；分支、条件分支、返回和抛出的控制流保留为 LowIR 边。
- 求值栈只在单个基本块内跟踪，不重建跨块栈状态；异常处理区间只记录在方法体中，不生成 SSA 异常边。
- 后续复用现有流水线：`lowir2ssa.Convert` → YakSSA passes → `ssairtext` / `ssa2source`。托管程序使用 C 语言配置渲染源码，`save` 走同一 SSA 数据库缓存；整份 IL 作为一次转换单元，函数边界由 CLI 元数据直接提供。

## 5. 命令

### 5.1 `reify managed`

```sh
reify managed <file>                         # 摘要
reify managed --types --limit 20 <file>      # TypeDef 列表
reify managed --methods --limit 20 <file>    # MethodDef 列表
reify managed --type System.String <file>    # 单个类型详情
reify managed --method System.String::Concat <file>  # 解码并打印 IL
reify managed --method 0x06000001 <file>     # 按 token 选择方法
reify managed --check <file>                 # 解码全部 IL 并检查结构错误
reify managed --json <file>                  # 机器可读输出
```

`--limit` 默认 200，`0` 表示全部。`--method` 选择同名重载时全部输出。`--check` 把结构性错误计为硬错误；存在硬错误时退出码非零。

### 5.2 `inspect` / `check`

托管映像的 `inspect` 与 `check` 输出 `Kind: bytecode` 和托管摘要（程序集、运行时版本、元数据版本、类型/方法/IL 方法计数）。它们不读取方法体。

### 5.3 `lift` 与 `save`

`lift` 和 `save` 对托管映像使用托管路径，不经过架构 parser：

- 不传选择条件时提升全部 IL 方法。
- `--func <name>` 支持简单名与 `Type::Method` 形式，匹配多个重载时全部提升。
- `--address <value>` 接受方法 token、RVA，或映像基址加 RVA。
- `--mode asm` 输出 IL 文本；`lowir` 输出 LowIR；`ssair` 输出 YakSSA；`source` 输出 C 源码。
- 流式模式沿用 `--workers`、`--batch-size`、`--fast` 与 `--summary`；`--summary` 只输出计数和诊断。`save` 将同一 Lower/SSA 结果写入程序数据库。

## 6. 诊断与限制

- 这是结构化读取器，不做 ECMA-335 完整验证、类型检查或 IL 执行。
- 跨基本块的 IL 求值栈不重建；不能从 IL 栈机语义恢复所有跨块数据依赖。
- 异常处理区间会影响基本块切分，但不映射为 SSA 的异常控制流边。
- 不加载被引用程序集，不解析资源、自定义特性参数或 P/Invoke 目标。
- 混合模式映像当前统一进入托管路径，只提升 IL 方法体；native 方法体不会自动交给原生 x86/AMD64 解码器。
- 常见诊断码：`il-unknown-opcode`、`il-truncated`、`il-branch-target`、`il-block-end`、`il-decode-error`、`il-local-signature`、`il-eh-section`、`il-token-error`、`clr-signature-error`、`clr-method-list`、`clr-field-list`、`clr-nested-cycle`。`--check` 将其中的结构错误视为硬错误。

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
go test ./common/yak/reify/clr ./common/yak/reify/loader/fileformat/pe ./common/yak/reify/core ./common/yak/reify/cmd/reify
```

## 参考

- [ECMA-335: Common Language Infrastructure (CLI)](https://ecma-international.org/publications-and-standards/standards/ecma-335/)：元数据表（II.22）、签名编码（II.23.1.16）、方法头（II.25.4.2）与 CIL 指令集（III）。

[返回 README](../README.md)
