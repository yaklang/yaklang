# Reify

Reify 是 Yaklang 的程序表示接入框架。它把文件格式、目标平台和指令集分开建模，用统一的 Artifact 连接文件加载、架构解析和低层程序表示。

## 设计轴

| 维度 | 类型 | 实现单位 |
| --- | --- | --- |
| 输入种类 | `core.InputKind` | native、bytecode、source |
| 文件格式 | `core.Format` | 一个 Loader 对应一种格式 |
| 操作系统 | `core.OperatingSystem` | Target 字段，不是分派键 |
| 指令集 | `core.Architecture` | 一个 Parser 对应一种架构 |
| 字节序 | `core.ByteOrder` | ByteReader 的读取模式 |
| 指令操作 | `core.Opcode` | LowIR 指令的 Kind |
| 产物语言 | `core.Language` | 语言层在 Loader 之后识别，见 [语言层](docs/language.md) |

Loader 和 Parser 使用两条独立的分派路径。ELF、PE、Mach-O、COFF、ar 与 MZ 各自有独立 loader 包；十三种架构都有解码器。操作系统、ABI 和执行模式属于 Target，随请求传给 parser。产物语言不参与这两条分派：语言层在 loader 完成后读取编译器元数据、恢复符号并按函数挂 ABI 覆盖，见 [语言层](docs/language.md)。

```text
path ── os.File ── ByteReader ── Format ── Loader ── Artifact
                                                     │
                                   Reader + Loader + Parser + Target + Image
                                                     │
                                          Region / EntryRegion
                                                     │
                                    Architecture ── Parser
                                                     ├── Disassemble ── 汇编文本
                                                     │
                                                   LowIR ── function → block → instruction
                                                     │
                                lowir2ssa ── YakSSA ──┴── ssa2source ── C 源码
```

## 目录

```text
common/yak/reify/
├── core/                  # 公共契约与共享数据
│   ├── kind.go            # InputKind、Format、OS、Architecture、ByteOrder
│   ├── target.go          # Target
│   ├── reader.go          # ByteReader（按字节序读取，边界受限）
│   ├── image.go           # Image、Section
│   ├── language.go        # LanguageReport、ABI、置信度
│   ├── stringmodel.go     # Strings：布局、编码与 Decode
│   ├── symbol.go          # Symbol、SymbolAt
│   ├── artifact.go        # Artifact、Region
│   ├── loader.go          # Loader 接口与 CheckResult
│   ├── parser.go          # Parser、Disassembler 接口与结果
│   ├── lowir.go           # LowIR、Function、Block、Instruction、Value、Operand
│   ├── lowirtext/         # LowIR 文本编解码
│   ├── asm2lowir/         # 机器码 → LowIR；边界与符号编排
│   ├── symbol/            # Symbol + funcdefs/ C 函数签名
│   ├── lowir2ssa/         # LowIR → YakSSA；pass/ 下为 LowIR 变形
│   ├── ssa2source/        # YakSSA → C；csource/ 为默认渲染器，pass/ 为 SSA pass
│   └── validate.go        # Target、Image、Artifact 校验
├── clr/                   # 托管 PE：CLI 元数据、CIL 方法体与 IL → LowIR
├── managed.go             # 托管 lift / save 入口与方法选择
├── reify.go               # 统一 API：load、lift、pass options
├── loader/
│   ├── catalog.go         # 全局 Catalog：注册、检测、打开、检查
│   ├── language/          # 语言层：契约、注册表、符号合并
│   │   ├── c/             # 默认层：C 标签与 NUL 字符串，无 ABI 覆盖
│   │   ├── golang/        # Go pclntab 恢复、ABI 与字符串模型
│   │   └── rust/          # Rust v0/legacy 解码器、恢复与字符串模型
│   ├── fileformat/        # ELF、PE、Mach-O Loader
│   │   └── elf/           # ELF Loader、符号与 BoundaryHints
│   └── arch/              # 按 Architecture 注册的 Parser
│       ├── arch.go        # 注册表与其他架构骨架
│       └── amd64/         # AMD64 parser、函数边界与解码
│           ├── parser.go
│           ├── decode.go
│           ├── disasm.go
│           ├── lift.go
│           └── regs.go
├── cmd/reify/             # 命令行入口
└── docs/                  # 架构、接口、语言层、LowIR、SSA 和命令文档
```

## 快速使用

在 Yaklang 工作树根目录运行，例如 `feature-decompile/`：

```bash
OUT=/mnt/data/scan-outputs/reify
mkdir -p "$OUT/bin"
go build -o "$OUT/bin/reify" ./common/yak/reify/cmd/reify

"$OUT/bin/reify" loaders
"$OUT/bin/reify" parsers
"$OUT/bin/reify" inspect --json /bin/true
"$OUT/bin/reify" check /bin/true
"$OUT/bin/reify" lift --mode asm --address 0x2590 --size 48 /bin/true
"$OUT/bin/reify" lift --mode lowir --address 0x2590 --size 48 /bin/true
"$OUT/bin/reify" lift --mode ssair --address 0x2590 --size 48 /bin/true
"$OUT/bin/reify" lift --mode source --address 0x2590 --size 48 /bin/true
"$OUT/bin/reify" lift --mode asm --asm-syntax intel --address 0x2590 --size 48 /bin/true
"$OUT/bin/reify" lift --mode all --func main /bin/ls
"$OUT/bin/reify" lift --mode source --address 0xmain --size 0x40 /bin/ls
"$OUT/bin/reify" lift --mode source --raw /bin/true
"$OUT/bin/reify" lift --json --mode lowir /bin/true
"$OUT/bin/reify" strings --at greeting ./fixture

# lift 到 SSA 后直接审计
"$OUT/bin/reify" audit /bin/ls '*() as $call' --section .text

# lift 到 SSA，落库到 ssadb，再从数据库审计
export YAKIT_HOME="$OUT/yakit-home"
"$OUT/bin/reify" save /bin/ls --name ls-binary --section .text
"$OUT/bin/reify" audit --program ls-binary 'printf(* as $args) as $call'
"$OUT/bin/reify" audit --program ls-binary \
  --db "$OUT/yakit-home/default-yakssa.db" 'printf(* as $args) as $call'
"$OUT/bin/reify" audit --program ls-binary '*?{opcode: call} as $call'
```

`lift` 默认输出 `asm`。默认恢复并解码全部已发现函数；`--section` 选择单个节，`--func` 选择一个函数，`--address/--size` 选择地址区间。`--mode` 选择 `asm`、`lowir`、`ssair`、`source` 或 `all`。`source` 输出 C，`c` 作为旧名称仍被接受。默认使用 Intel 语法；`--asm-syntax att` 切换 GNU/AT&T。用 `--address` 和 `--size` 可以限定一个连续代码区域。两个参数必须同时给出。

`save` 先调用 lift 得到 `Result.Program`，再调用 `Program.SaveToDatabase()` 写入 ssadb。新程序先写到临时程序名；写完后才在一个事务内替换同名旧程序。参数错误、文件缺失或 lift 失败都不会修改旧程序。`YAKIT_HOME` 选择数据库目录；同名程序默认拒绝写入，加 `--replace` 允许替换。`audit <file> '<syntaxflow>'` 在内存 SSA 上执行 SyntaxFlow。`audit --program <name> '<syntaxflow>'` 从 ssadb 加载程序后执行；`--db` 可指定数据库文件。规则也可以写到 `--rule`。`--json` 输出结构化结果。

`ssair` 输出 YakSSA 文本。`source` 输出可编译 C；C 是当前唯一的 source 语言。

`source` 输出可编译的 C，支持 `arch.All()` 的 13 种架构和 ELF、PE、COFF、Mach-O 四种容器。结构体和变量名来自 DWARF：ELF 读 `.debug_*`，PE/COFF 先解析长名称表，Mach-O 读 `__DWARF` 段。`ld64.lld` 链接后不保留 DWARF，因此 Mach-O 可执行文件只保持行为，Mach-O 目标文件可恢复名字。

批量导出四种模式：

```bash
common/yak/reify/scripts/lift-all.sh -o /mnt/data/scan-outputs/reify-lift /bin/true
```

脚本按 `1asm`、`2lowir`、`3ssair`、`4source` 顺序生成 `<name>.1asm.txt`、`<name>.2lowir.txt`、`<name>.3ssair.txt`、`<name>.4source.txt` 和 `version`。无 `-a/-s` 时输出到 `<output>/all`。`version` 记录版本、提交哈希和输入摘要。

示例程序在 `test/examples/`：`hello.c` 是最小入口；`linked_list.c` 含结构体、成员访问、循环、条件、函数调用、malloc 和 free；`control_flow.c` 用 `classify` 与 `accumulate` 演示 if/else 与 for。`go_hello.go`、`go_interface.go`、`rust_hello.rs`、`rust_trait.rs` 是语言层样例，构建命令写在文件头与 [test/examples/README.md](test/examples/README.md)。

代码中的调用链：

```go
artifact, err := loader.Default.OpenFile(ctx, path)
if err != nil {
    return err
}
defer artifact.Close()

entry, err := artifact.EntryRegion(48)
if err != nil {
    return err
}
result, err := asm2lowir.Parse(ctx, artifact, asm2lowir.WithRegion(entry), asm2lowir.WithExact())
```

## 当前能力

- ELF、PE 和 Mach-O 的头部、目标平台、入口与节元数据。
- Mach-O 同时接受 thin 与 universal（fat）文件；fat 文件按 ARM64、AMD64、首个切片的顺序选择一个切片，并产生 `fat-slice-selected` 诊断。
- PE 解析导出表、导入表与 `.pdata` 异常目录；Mach-O 解析 `LC_MAIN`、`LC_FUNCTION_STARTS` 与符号表。
- ELF 导入导出：`.dynsym`、`.symtab`、`.rela.plt`/`.rela.dyn`，映射 PLT 与 GOT 地址到符号名。
- 调用目标与函数名解析：`puts`、`__libc_start_main`、`main`；无符号时保留 `sub_0x<地址>`。
- C 函数定义表：返回类型、参数类型和可变参数。
- SSA pass：`apply-function-define` 设置调用类型，`infer-types` 传播指针类型并渲染 `NULL`，`redefine-type-value` 把字符串参数换成字符串常量。
- 源码常量默认十六进制；字符串地址和符号地址带注释。
- 按 Format 选择 loader，按 Architecture 选择 parser。
- AMD64 解码器：通用寄存器、内存访问、算术与逻辑、比较与条件跳转、调用与返回、栈操作、部分 SSE 移动与按位操作。
- RISCV64/RISCV32 解码器：共享 `loader/arch/internal/riscv`，用 `riscv64asm` 解码，支持压缩指令（2 字节）；整数 ALU、加载存储、分支调用、AMO/LR/SC 原子与浮点不透明路径。
- PPC64/PPC 解码器：共享 `loader/arch/internal/ppc`，用 `ppc64asm` 解码大端与小端；整数 ALU、旋转移位、SPR 访问、ISEL、加载存储、分支调用与向量不透明路径。
- MIPS64/MIPS 解码器：共享 `loader/arch/internal/mips`，解码器手写在 `format.go`（MIPS32/MIPS64 主操作码表 + SPECIAL/SPECIAL2/SPECIAL3/REGIMM/CP0/CP1），大端与小端都支持。
- 386 解码器：与 AMD64 共用同一套 x86 解码与提升实现（`loader/arch/internal/x86`），差异只在默认位宽、寄存器名（`eax`/`esp`/`eflags`）与栈槽宽度（4 字节）。
- S390X 解码器：`s390xasm` 解码 2/4/6 字节变长指令（大端）；整数 ALU、三寄存器形式、加载存储、比较并分支、子程序调用与 PC 相对地址。
- LOONG64 解码器：`loong64asm` 解码定长 4 字节指令；整数 ALU、分支调用、加载存储与 `LU32I.D`/`LU52I.D` 常数构造。
- 8086 解码器：与 386、AMD64 共用同一套 x86 实现，选择 16 位模式与 16 位寄存器组（`sp`/`bp`/`ax`/`flags`）。
- ARM 解码器（32 位 ARM 与 Thumb/Thumb-2）：整数算术与逻辑、移位、乘法、位域、条件执行、加载存储三种寻址、PUSH/POP/LDM/STM、分支与调用；Thumb 由手写解码器处理 16 位与 32 位编码，`IT` 块按 mask 改写条件；ARM 与 Thumb 可以混在同一个二进制里，模式由边界提示决定。
- ARM64 解码器：整数算术与逻辑、位域、条件选择、条件比较、加载/存储（含前后索引）、分支与调用、指针认证（PAC）编码、SIMD 与浮点保留为不透明向量操作。
- AMD64 汇编文本：按地址、机器字节输出；`--asm-syntax att|intel` 切换语法。
- AMD64 LowIR：一个代码区域提升为一个 Function，包含基本块、值、操作、目标与效果。
- LowIR → YakSSA：值、算术、比较和控制流进入 YakSSA；通用寄存器和内存槽提升为带位宽类型的变量；只有汇编 `call` 生成 YakSSA `Call`。
- 内置 stack canary 与标准栈帧检测，默认删除；可用 `--lowir-pass` 自定义 pass 列表。
- ELF 函数边界恢复：符号表、`.eh_frame`、`init/fini_array`、PLT、入口、递归下降和尾部扫描；边界来源写入 `ssair`/`source` 函数头。
- PE 与 Mach-O 的函数边界来自格式元数据（`LC_FUNCTION_STARTS`、导出表、`.pdata`）、符号表与直接调用目标；`.eh_frame` 解析在 AMD64 与 ARM64 之间共用。
- YakSSA → C：`ssa2source.Render` 调用默认的 `ssa2source/csource` 渲染器；输出结构体、命名局部变量和 `p->field`。`RenderText` 只保留为调试用文本。
- 无调试信息结构体恢复：`core/structrecover` 只用内存访问事实重建字段偏移、宽度、指针与数组。`renderssa` 的回退路径自动把恢复结果写入 C 类型并渲染 `p->field_<offset>`；`reify lift --mode ssair` 默认输出结构表和 JSON 的 `structs` 字段，`--c` 只打印声明。
- 命令行只读检查，不执行输入。

## 结构体恢复（无调试信息）

`core/structrecover` 的流程分三段：

1. **P1 确定性布局**：按基址对象分组访问，合并偏移与宽度；先按兼容形状合并
   跨对象实例，再把指针字段指向的对象保持为独立类型。
2. **P2 细化**：把窄访问切入的宽字段拆成更小的字段；等步长字段折叠为数组；
   载入值被再次寻址的字段标记为指针，并按目标布局计算 `T*`/`T**` 深度；
   `strlen`/`strcmp`/`strncpy` 等字符串调用把字段标成 `char *`，长度参数配合末字节
   访问恢复字符数组；间接调用标成函数指针；重叠布局标记为联合。
3. **P2 栈帧**：负偏移访问按函数与帧基址分组；地址逃逸到被调函数的连续槽位
   合成栈上聚合，`CSource` 再把它渲染成普通局部变量（`recovered_stack_1.field_0`），
   不逃逸的标量槽只保留类型。
4. **P3 命名**：默认按偏移命名；`LLMNamer` 只选择名字，不改布局。语言提示来自
   产物头（`golang`/`rust`/`cpp`），用于识别 `go-slice`、`go-string`、`go-interface`、
   `rust-vec`、`rust-str` 与 `cpp-object` 的常见布局。

没有 DWARF 时，`csource.LoadModel` 自动调用这条流程：恢复出的结构写入
`Model.Structs`，基址值与载入值经 `BaseOf` 映射到结构指针。函数参数、栈槽
载入值和堆对象访问因此都能渲染成 `p->field_0`、`p->field_16[i]`，而不是
裸 `*(int64_t *)(base + 8)`。栈上聚合、`char *` 成员和 `char **` 表也会进入
C 回退路径；`reify lift` 的 `--language cpp` 等
参数覆盖从产物头推断的语言提示。32/16 位 x86 的 cdecl 栈参数会绑定成函数
参数；Go/Rust/C++ 的真实二进制由 `test/native_recover_test.go` 做语法回归，
交叉架构栈布局由 `TestCrossArchStackLayouts` 验证。真实 PHP 和 muxterm
样本可分别用 `REIFY_PHP_BINARY`、`REIFY_MUXTERM_BINARY` 运行对应回归测试。

参考实现和论文：

- OSPREY（IEEE S&P 2021）：事实 + 概率约束恢复变量与结构体。
  <https://www.cs.purdue.edu/homes/ye203/pub/SP21.pdf>
- TRex（USENIX Security 2025）：结构化类型、数组、联合与递归类型的约束推导。
  <https://www.usenix.org/conference/usenixsecurity25/presentation/bosamiya>
- TypeForge（IEEE S&P 2025）：先生成候选类型，再由 LLM 选择最佳声明。
  <https://noobone123.github.io/papers/typeforge-sp25.pdf>

## 性能

[历史基准](docs/performance.md)记录了返回块复制的改造：前驱索引和 FIFO 队列
把查找成本从 `O(B × E)` 降到 `O(B + J)`。当时 `opencode2`（242 MB）的
SSAIR 提升从超过 1200 秒超时降到 17.6 秒。这不是相对当前 `main` 的测量。

当前命令行只在流式路径处理 `--summary`。例如，原生文件的 SSAIR 摘要用
`reify lift --mode ssair --no-structs --summary <file>`。默认 SSAIR 会恢复
结构体，不走流式路径。详见[命令](docs/cli.md#lift)。

算法参考 LLVM
`TailDuplication`、Leopoldseder et al. 的 DBDS（CGO 2018）和 Cytron et al.
的 SSA 构造；未采用的 Braun SSA、superset disassembly 也在该文档记录。

## 当前边界

- 十三种注册架构都实现了 `Parse`；`arch.All` 不再返回任何 `Available() == false` 的 parser。
- AMD64 使用线性扫描，不依赖符号表恢复函数边界。一个 `ParseRequest` 区域当前产出一个 Function。`.text` 中的数据或填充也可能被当作指令。
- 未支持的 AMD64 指令保留为 `intrinsic`，并产生 `unsupported-instruction` 诊断。它们不会改变已支持的语义，也不会被静默丢弃。
- 解码在区域末尾截断时返回部分 LowIR，并产生 `decode-error` 诊断。
- LowIR 到 YakSSA 的转换在循环头插入 loop-carried Phi；普通分支汇合沿用变量。不做内存 SSA、语言级类型恢复和调用图恢复。
- 一个解析区域可以恢复多个 Function；边界来源和统计由 `asm2lowir.Result` 返回。
- 内部函数调用按被调函数实际读取的寄存器裁剪 arity；已知 C 签名优先。
- 汇编与 LowIR 报告相同诊断；`unsupported-instruction` 是提升阶段的限制，不是解码失败。
- Java、Python 与 VM 字节码尚未接入。
- ARM64 的 SIMD 与浮点通道语义未建模，只保留寄存器级数据流。
- 标准库 `debug/*` 解析器不是对抗性输入沙箱。

## 文档

- [架构](docs/architecture.md)：分派轴、调用链与所有权。
- [接口](docs/interfaces.md)：ByteReader、Loader、Catalog、Artifact、Parser。
- [CLR 托管程序集](docs/managed-clr.md)：CLI 元数据、CIL 方法体与提升路径。
- [二进制项目库](docs/binary-project-store.md)：当前 `reify project` 的函数缓存与 SSAIR 持久化。
- [对象库与 HIR 设计稿](docs/reify-object-store.md)：历史方案，未实现独立 SSA 对象格式和 HIR 层。
- [LowIR](docs/lowir.md)：具体表示、操作约束与效果。
- [SSA](docs/ssa.md)：LowIR 到 YakSSA、C 源码和限制。
- [命令](docs/cli.md)：命令、JSON、返回码与验证范围。
- [结构体恢复](docs/structrecover.md)：无调试信息时的证据、P1/P2/P3 流程与参考论文。
- [设计](docs/design.md)：算法、边界与取舍。
- [评估报告](docs/evaluation-report.md)：多尺度与多架构实测评估、缺陷分析、性能优化与回归验证总结。
- [性能与算法](docs/performance.md)：大二进制瓶颈、返回块复制复杂度、论文参考与实测。
