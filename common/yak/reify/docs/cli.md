# 命令行

入口：[cmd/reify/main.go](../cmd/reify/main.go)。命令用于查看注册项、加载元数据、检查头部，以及按阶段渲染 AMD64 或 ARM64 代码区域。

## 构建

在 Yaklang 工作树根目录执行，例如 `feature-decompile/`：

```bash
OUT=/mnt/data/scan-outputs/reify
mkdir -p "$OUT/bin"
go build -o "$OUT/bin/reify" ./common/yak/reify/cmd/reify
```

## 命令

| 命令 | 参数 | 输出 |
| --- | --- | --- |
| `loaders` | `--json` 可选 | 按 Format 注册的 loader |
| `parsers` | `--json` 可选 | 按 Architecture 注册的 parser 与解码器状态 |
| `inspect` | `<file>`，`--json`、`--format` 可选 | Artifact、Target、Image、节、语言报告和诊断 |
| `check` | `<file>`，`--json`、`--format` 可选 | 头部检查、loader、parser 和字节码语言报告 |
| `strings` | `<file>`，`--at` 必填，`--json`、`--format` 可选 | 按语言模型解码一个字符串 |
| `lift` | `<file>`，`--mode`、`--json`、`--format` 可选 | 汇编、LowIR、YakSSA 或 C 源码 |
| `help` | 无 | 用法 |

`lift` 的 `--mode`：

| 模式 | 输出 | 状态 |
| --- | --- | --- |
| `asm` | 地址、机器字节和汇编；`--asm-syntax att|intel` | 已实现，默认 |
| `lowir` | 块、值、操作、目标和效果 | 已实现 |
| `ssair` | 带类型、对齐 `=` 的 YakSSA 文本 | 已实现 |
| `source` | C 源码 | 已实现 |
| `all` | 同一次解码输出四段，分隔为 `===== 1asm =====` 等 | 已实现 |

`lift` 的转换选项：

- `--asm-syntax intel|att`：汇编语法，默认 `intel`；`att` 输出 GNU/AT&T 语法。
- `--func NAME`：反编译一个已恢复函数；不能和 `--address/--size` 同用。Rust 函数可用展示名（`rust_hello::add`）或原始编码名（`_RNvCs4FrXkKnA8Dq_10rust_hello3add`）。Go 泛型可用展示名（`main.(*Box[int]).Get`）或原始 pclntab 名（`main.(*Box[go.shape.int]).Get`）。
- `--address` 也接受函数符号名（`sum_points` 或 `0xsum_points`）。
- `--lowir-pass NAME[,NAME...]`：只运行指定的 LowIR pass，默认运行全部默认 pass（含去 canary 和栈帧）。只影响 `ssair`、`source` 和 `all`；`lowir` 输出 asm2lowir 得到的普通 LowIR。
- `--ssa-pass NAME[,NAME...]`：只运行指定的 SSA pass，默认运行标准 pass 序列。
- `--format NAME`：强制使用某个 loader（`elf`、`pe`、`macho`、`coff`、`archive`、`mz`）。只在格式没有魔数时需要，例如 COM 映像。
- `--summary`：只在[流式模式](#lift)隐藏正文并输出范围、计数和诊断。默认 `ssair` 和 `source` 不是流式模式。

`lift` 的区域选择：

- 原生文件未指定区域时自动发现函数。是否抽样取决于[提升路径](#lift)。
- `--section NAME` 只解码指定节。
- `--func NAME` 只解码指定函数。
- `--address ADDRESS --size SIZE` 解码指定映像地址和字节数。两个参数必须同时给出。

标志可以放在文件名之前或之后。输入文件只读打开，结果写入标准输出。

```bash
"$OUT/bin/reify" loaders
"$OUT/bin/reify" parsers --json
"$OUT/bin/reify" inspect --json /bin/true
"$OUT/bin/reify" check /bin/true
"$OUT/bin/reify" lift --mode asm --address 0x2590 --size 48 /bin/true
"$OUT/bin/reify" lift --mode lowir --address 0x2590 --size 48 /bin/true
"$OUT/bin/reify" lift --mode ssair --address 0x2590 --size 48 /bin/true
"$OUT/bin/reify" lift --mode source --address 0x2590 --size 48 /bin/true
"$OUT/bin/reify" lift --mode asm --asm-syntax intel --address 0x2590 --size 48 /bin/true
"$OUT/bin/reify" lift --mode source --func main /bin/true
"$OUT/bin/reify" lift --mode all --func main /bin/true
"$OUT/bin/reify" lift --json --mode lowir /bin/true
"$OUT/bin/reify" strings --at 0x2590 /bin/true
```

.NET 托管 PE 仍使用同一组命令；`inspect` 报告 `Target: msil`、`Parser: msil`、`Language: dotnet` 与 `.dotnet.*` 节，`lift` 按标准管线解码 CIL。详见 [.NET 程序集（PE / CIL）](dotnet.md)。

Mach-O 中的 Objective-C 二进制同样使用这一组命令：

```bash
"$OUT/bin/reify" inspect --json "$RUN/objc_binary"
"$OUT/bin/reify" strings --at 0x100004178 "$RUN/objc_binary"
"$OUT/bin/reify" lift --mode source --func '-[Demo greet:]' "$RUN/objc_binary"
```

`inspect` 报告 `Language: objective-c (certain)`、`__objc_*` 节证据、类/元类/方法/属性/ivar/协议/category/selector 与 `msgSend` stub；JSON 的 `artifact.language.objc` 给出完整结构。`strings` 的 `cfstring-or-nul` 模型同时接受 `__cfstring` 常量描述符（8 位与 UTF-16 编码）与 NUL 结尾字符串。`lift --func` 可直接使用恢复出的 `-[Class selector]`、`+[Class selector]`、`-[Class(Category) selector]` 或 `objc_msgSend$selector` 符号。`check` 也会在 `check.language.objc` 输出同样的结构。

Swift 二进制使用同一组命令：

```bash
"$OUT/bin/reify" inspect --json "$RUN/swift_binary"
"$OUT/bin/reify" strings --at 0x100000a00 "$RUN/swift_binary"
"$OUT/bin/reify" lift --mode asm --func 'main.Foo.bar()' "$RUN/swift_binary"
```

`inspect` 报告 `Language: swift (certain)`、`__swift5_*` 节证据、类型/字段/协议/遵从与反混淆符号；JSON 的 `artifact.language.swift` 给出完整结构。Swift 与 ObjC 混合镜像保持 `Language: swift`，同时在 `artifact.language.objc` 保留 ObjC 类与方法符号。`check --json` 同样输出 `check.language.swift`。`lift --func` 接受反混淆后的名称，也接受原始 `Mangled` 名称。

Go 与 Rust 产物（容器仍是 ELF/PE/Mach-O）：

```bash
"$OUT/bin/reify" inspect "$RUN/go_hello_stripped"
"$OUT/bin/reify" lift --mode all --func main.Add "$RUN/go_hello_stripped"
"$OUT/bin/reify" lift --mode all --func rust_hello::add "$RUN/rust_hello"
"$OUT/bin/reify" lift --mode all --func _RNvCs4FrXkKnA8Dq_10rust_hello3add "$RUN/rust_hello"
"$OUT/bin/reify" lift --mode source --func 'main.(*Box[int]).Get' "$RUN/go_generic_stripped"
"$OUT/bin/reify" lift --mode source --func 'main.(*Box[go.shape.int]).Get' "$RUN/go_generic_stripped"
```

`strings` 用检测到的语言模型解码一个值：

- C（`nul-terminated`）：`--at` 是字节地址，读到 NUL 为止。
- Go/Rust（`pointer-length`）：`--at` 是描述符地址，读指针与长度后再读字节。
- Objective-C（`cfstring-or-nul`）：`--at` 指向 `__cfstring` 常量描述符时按 isa/flags/指针/长度解码（支持 8 位与 UTF-16LE 常量），否则按 NUL 结尾字节解码（selector 与 C 字符串）。该布局描述同一镜像内的两种表示，不是语言标签。
- Swift（NUL 结尾 UTF-8）：`--at` 是字符串字面量或 `__swift5_reflstr` 中的字节地址。
- `--at` 也接受符号名。Go 允许非法 UTF-8，Rust 模型会拒绝。

```text
Scope: one string
Input: "fixture"
Language: c (none)
Strings: nul-terminated (bytes, nul-terminated)
Address: 0x404028
Value: "reify-string"
```

`inspect` 始终打印 `Language` 行。语言提供覆盖时还会输出 `ABI` 与 `Strings` 行；没有语言覆盖的产物不打印这两行，仍按平台约定处理。剥离符号的 Go 产物会显示 `Evidence [pclntab]`，Rust 产物会显示 demangle 后的函数名。样例构建命令见 [test/examples/README.md](../test/examples/README.md)。

## loaders 与 parsers

`loaders` 的 JSON 是 `core.LoaderInfo` 数组：

```json
[
  {"kind": "archive", "name": "ar", "description": "Unix ar archives; members load with their own format"},
  {"kind": "coff", "name": "COFF", "description": "Windows COFF object files"},
  {"kind": "elf", "name": "ELF", "description": "ELF images; the target OS comes from the ELF OS ABI"},
  {"kind": "macho", "name": "Mach-O", "description": "Mach-O images; universal slices are selected by architecture"},
  {"kind": "mz", "name": "MZ", "description": "MS-DOS MZ executables and COM images"},
  {"kind": "pe", "name": "PE", "description": "PE images; the target OS comes from the PE subsystem"}
]
```

`parsers` 的 JSON 是 `core.ParserInfo` 数组：

```json
[
  {"kind": "386", "name": "386", "available": true},
  {"kind": "amd64", "name": "amd64", "available": true},
  {"kind": "arm", "name": "arm", "available": true},
  {"kind": "arm64", "name": "arm64", "available": true}
]
```

二十五种架构都有解码器。

## inspect

文本输出包含：

```text
Scope: metadata only; no disassembly or SSA
Input: "/bin/true"
Size: 43320 bytes
Loader: ELF
Format: elf
Target: unknown/amd64, 64-bit, little-endian, abi ELFOSABI_NONE, machine EM_X86_64
Parser: amd64 (available)
Language: go (certain)
Compiler: go1.27.4-X:nodwarf5
Evidence [buildinfo]: go1.27.4-X:nodwarf5
Evidence [section]: .gopclntab
Evidence [pclntab]: 1481 functions
ABI: language override (9 argument registers, return rax, no callee-saved)
Strings: go (pointer+length, utf-8, not nul-terminated)
Object: ET_DYN
Header entry: 0x2590
SECTION       FILE OFFSET  FILE SIZE  VIRTUAL ADDRESS  MEMORY SIZE
...
```

JSON 结构：

```json
{
  "scope": "metadata-only",
  "artifact": {
    "origin": {"name": "/bin/true", "size": 43320},
    "kind": "native",
    "format": "elf",
    "target": {
      "os": "unknown",
      "architecture": "amd64",
      "bits": 64,
      "byte_order": "little",
      "abi": "ELFOSABI_NONE",
      "machine": "EM_X86_64"
    },
    "image": {
      "object_type": "ET_DYN",
      "entry_point": 9616,
      "sections": []
    }
  },
  "parser": {"kind": "amd64", "name": "amd64", "available": true}
}
```

节数组和空诊断在示例中省略。`Target.OS` 为 unknown 时，表示 ELF OS ABI 没有给出系统信息，不代表宿主系统。

## check

`check` 解析完整头部并报告所选 loader 与 parser，不构建 Artifact。

```json
{
  "scope": "metadata-only",
  "check": {
    "path": "/bin/true",
    "size": 43320,
    "loader": {"kind": "elf", "name": "ELF", "description": "..."},
    "kind": "native",
    "format": "elf",
    "target": {"os": "unknown", "architecture": "amd64", "bits": 64, "byte_order": "little"},
    "object_type": "ET_DYN",
    "sections": 28,
    "language": {"language": "go", "confidence": "certain", ...},
    "parser": {"kind": "amd64", "name": "amd64", "available": true}
  }
}
```

文本输出末行固定为 `No instructions or SSA were checked.`。`check` 不解码方法体；字节码产物会在 `Language` 报告中填语言层识别的运行时、程序集与证据。native 产物也会运行轻量语言检测：Objective-C 在 `check` 文本中显示 `Language: objective-c` 与 `Objective-C: ...` 计数，`--json` 的 `check.language.objc` 包含完整元数据结构。

## .NET 程序集

.NET PE 使用标准三轴管线，`lift`、`save` 与其他产物共用参数和预算。元数据与 CIL 的细节见 [.NET 程序集（PE / CIL）](dotnet.md)。

| 需求 | 标准命令 |
| --- | --- |
| 查看头部、目标与语言证据 | `reify inspect app.dll`、`reify check app.dll` |
| 反汇编一个 IL 方法 | `reify lift --mode asm --func 'Demo.Program::Concat@0x1000' app.dll` |
| 提升为 LowIR / SSAIR | `reify lift --mode lowir --func 'Demo.Program::Concat@0x1000' app.dll` |
| 全镜像流式摘要 | `reify lift --mode lowir --no-structs --summary app.dll` |
| 保存到 ssadb | `reify save --name demo-dll app.dll` |

- `check` 只验证 PE/CLI 头和元数据并填入 `Language` 报告，不解码方法体。
- `lift` 使用标准的 `--func`、`--address`、`--size`、`--section`、`--workers`、`--batch-size`、`--fast`、`--summary` 与 `--no-structs`。`--address` 是映像虚拟地址（`ImageBase + RVA`），没有 RVA 或 token 专用入口。
- 重载方法在 `Image.Symbols` 中写作 `Type::Method@0xRVA`；无重载时使用 `Type::Method`。未指定函数、地址或节时自动发现全部 IL 方法，并受默认 512 函数 / 512 KiB 扫描预算约束，超限时输出 `partial`。
- CIL 提升只建模块内求值栈；异常处理区间只切分基本块，尚未生成 SSA 异常边。`#US` 字符串可在反汇编中显示，但通用 `strings --at <addr>` 模型不解码元数据堆。
- `inspect --json` 报告元数据事实；方法表与函数符号由 `project` 和标准符号索引提供。

## lift

直接读取文件时，`asm`、`lowir` 和 `ssair --no-structs` 默认可走流式路径。
`--json`、`--callees`、结构体恢复和 `--mode source|all` 会改用非流式路径。
只有流式路径处理 `--summary`。例如，查看全镜像 SSAIR 计数：

```sh
reify lift --mode ssair --no-structs --section "" --summary --fast app
```

- **流式路径**：`--workers` 控制并行度，`--batch-size` 指定每批函数数。`--fast` 跳过跨过程预处理。`--summary` 让 LowIR 和 SSAIR 跳过正文渲染；汇编正文会被丢弃。
- **非流式路径**：默认 `ssair` 需要结构体恢复。未指定函数、地址和节时，`reify.Lift` 的默认预算为 512 个函数和 512 KiB 代码。超预算时按地址分布抽样；`Status: partial` 不表示已解码全部函数。
- **字节码产物**（如 `msil`）：同样走以上两条路径，使用相同的预算与并行参数，没有特例。

### asm

默认模式输出汇编。文本头部给出区域和指令数，随后一行一条指令：

```text
Scope: amd64 assembly
Region: address=0x2590 size=48
Instructions: 14
Diagnostics: 0
0x2590  f3 0f 1e fa               endbr64
0x2594  31 ed                     xor ebp, ebp
0x2596  49 89 d1                  mov r9, rdx
0x2599  5e                        pop rsi
...
```

JSON 结构：

```json
{
  "scope": "amd64-assembly",
  "mode": "asm",
  "region": {"address": 9616, "offset": 9616, "size": 48},
  "assembly": "0x2590  f3 0f 1e fa  endbr64\n...",
  "instructions": 14
}
```

空的 `diagnostics` 字段会省略。汇编由 parser 的可选 `Disassembler` 能力生成。`--asm-syntax att` 输出 GNU/AT&T 语法；没有该能力的架构返回 `ErrNoDisassembler`。

边界恢复按优先级合并：符号表、`.eh_frame`、`init/fini_array`、PLT、入口、直接/ GOT call 目标、尾部扫描。报告头会打印：

```text
Boundaries: symbol=13 eh_frame=8 init_array=2 plt=5 entry=1 call_target=0 scan=0 duplicates=10
```

`ssair` / `source` 的每个函数头带 `; boundary: symbol` 或 `// boundary: eh_frame`。

### lowir

`--mode lowir` 输出区域统计和 LowIR 文本：

```text
Scope: amd64 LowIR
Region: address=0x2590 size=48
Functions: 1
Blocks: 2
Instructions: 59
Values: 37
Diagnostics: 1
target: unknown/amd64 (64-bit, little-endian)
function f1 @ 0x2590
block b1 @ 0x2590
  0x2590  intrinsic @x86.endbr64
  0x2594  v1:i32 = read_register %ebp [read_register]
  ...
Note [block-falls-off-region]: block at 0x25b6 reaches the end of the decoded region
```

JSON 结构：

```json
{
  "scope": "amd64-lowir",
  "mode": "lowir",
  "region": {"address": 9616, "offset": 9616, "size": 48},
  "ir": {
    "target": {
      "os": "unknown",
      "architecture": "amd64",
      "bits": 64,
      "byte_order": "little",
      "abi": "ELFOSABI_NONE",
      "machine": "EM_X86_64"
    },
    "functions": [
      {
        "id": 1,
        "address": 9616,
        "blocks": [
          {
            "id": 1,
            "address": 9616,
            "instructions": [
              {
                "kind": "intrinsic",
                "operands": [{"kind": "symbol", "name": "x86.endbr64"}],
                "address": 9616
              }
            ]
          }
        ]
      }
    ]
  },
  "diagnostics": [
    {"code": "block-falls-off-region", "message": "block at 0x25b6 reaches the end of the decoded region"}
  ]
}
```

示例只显示第一条指令。实际结果按 `functions → blocks → instructions` 组织。

### ssair

`--mode ssair` 先构建 LowIR，再调用 `lowir2ssa.Convert`，最后输出 YakSSA 文本：

```text
Scope: amd64 SSair
Region: address=0x401136 size=24
Functions: 1
Diagnostics: 0
main
type: () -> null
entry_0: (<nil condition>)
	<i64>    t4  = <i64> 8
	<i64>    t5  = <i64> t3 sub <i64> 8
	<string> t6  = <string> x86.flags.sub
	<i64>    t7  = type_cast[i64] <string> x86.flags.sub
	<i32>    t8  = <i32> 4202500
	<i64>    t9  = type_cast[i64] <i32> 4202500
	<any>    t12 = call <any> puts (<i64> t9) binding[] member[]
	...
```

JSON 增加 `ssair` 字段，并保留 `ir` 与 `diagnostics`：

```json
{
  "scope": "amd64-ssair",
  "mode": "ssair",
  "region": {"address": 4198710, "offset": 4406, "size": 24},
  "ssair": "main\ntype: () -> null\n...",
  "ir": {"target": {}, "functions": []},
  "diagnostics": []
}
```

### all

`--mode all` 复用一次解码，按固定顺序输出四段；JSON 同时填充 `assembly`、`ir`、`ssair`、`source` 和 `boundary_stats`。

### source

`--mode source` 在同一个 YakSSA 程序上调用 `ssa2source.Render`：

```text
Scope: amd64 source
Region: address=0x401136 size=24
Functions: 1
Diagnostics: 0
function main() {
    puts("hello, reify");
    return 0x0;
}
```

JSON 增加 `source` 字段。`source` 输出可编译 C，控制流用标签和 `goto` 保留。

数值类型保留位宽：`i8`、`i16`、`i32`、`i64`、`ptr64`、`i1`。部分寄存器由类型区分。合流点插入 Phi，边数等于前驱数；`RenderText` 把 Phi 展开为该汇合点的一次赋值。

源码中的常量默认是十六进制。可打印字符串地址和符号地址会追加注释。函数名和调用目标来自 ELF 符号表、PLT 与 GOT 重定位；没有符号时保留 `sub_0x<地址>`。

转换规则和诊断码见 [SSA 文档](ssa.md)。

### source（C）

`source` 经过 LowIR → YakSSA → `ssa2source/csource` 生成可编译 C；`--mode c` 是它的旧名称，仍被接受。寄存器放在一个全局结构体里，机器栈是一块字节缓冲区，控制流用标签和 `goto` 保留。输入带 DWARF 时，结构体定义、字段名、局部变量名和函数签名来自调试信息；此时结构体成员访问写成 `p->field`，栈槽写成命名局部变量。没有 DWARF 时只能保留地址和偏移，不能恢复名字。

支持 `arch.All()` 的 25 种架构，以及 ELF、PE、COFF、Mach-O 四种容器。ELF 直接读取 `.debug_*`；PE 和 COFF 读取长名称表解析后的 `.debug_*`；Mach-O 读取 `__DWARF` 段。当前 `ld64.lld` 链接后不保留 DWARF，所以 Mach-O 目标文件可以恢复名字，链接后的 Mach-O 可执行文件只能保持行为。

`--raw` 只输出 C 文本，不输出 `Scope`/`Region` 报告头，便于直接交给编译器：

```bash
"$OUT/bin/reify" lift --mode source --raw program > program.c
clang -O0 -fno-pie -no-pie -o program.recovered program.c
```

JSON 的 `source` 字段就是 C 文本。

## 批量导出

[scripts/lift-all.sh](../scripts/lift-all.sh) 用 `go run` 依次执行四种模式：

```bash
common/yak/reify/scripts/lift-all.sh -o /mnt/data/scan-outputs/reify-lift /bin/true
```

输出根由 `-o` 指定，默认 `./reify-out`。无 `-a/-s` 时写入 `<root>/all`；用 `-a ADDRESS -s SIZE` 只拆一个映像地址区间，例如单个函数，写入指定的 `-o` 目录。用 `-x intel|att` 切换汇编语法，默认 Intel。

| 文件 | 内容 |
| --- | --- |
| `<name>.1asm.txt` | 汇编 |
| `<name>.2lowir.txt` | LowIR |
| `<name>.3ssair.txt` | 带类型 YakSSA |
| `<name>.4source.txt` | C 源码 |
| `version` | 版本、提交哈希、分支、时间、输入路径、SHA-256 与区间 |

任一模式失败时，脚本把错误写入对应文件，继续其余模式，最后返回 1。

示例二进制：[test/examples/hello.c](../test/examples/hello.c)。默认的位置无关构建与 `-fno-pie -no-pie` 的固定装载地址构建都支持。

```bash
gcc -O1 -o /tmp/hello common/yak/reify/test/examples/hello.c
main_addr=$(nm -S --defined-only /tmp/hello | awk '$4 == "main" {print "0x"$1}')
main_size=$(nm -S --defined-only /tmp/hello | awk '$4 == "main" {print "0x"$2}')

common/yak/reify/scripts/lift-all.sh -o /tmp/hello-all /tmp/hello
common/yak/reify/scripts/lift-all.sh -o /tmp/hello-main -a "$main_addr" -s "$main_size" /tmp/hello
```

### 解码行为

- 区域按线性顺序解码。遇到无法解码的字节时停止，并返回已经产生的汇编或 LowIR。
- `asm` 和 `lowir` 是同一解码与提升管线的两个视图，报告相同诊断。`asm` 不构建 LowIR，但仍会执行提升检查。
- 无法解码时产生 `decode-error` 诊断；区域末尾截断也走这条路径。至少解码一条指令时命令返回 0。
- 未支持的指令产生 `unsupported-instruction` 诊断，并在 LowIR 中保留 `x86.<mnemonic>` 内建操作。
- 块到达区域末尾时补 `trap`，并产生 `block-falls-off-region` 诊断。

## 平台与地址解释

- ELF：OS 来自 OS ABI，架构来自机器字段与类别，字节序来自数据编码。
- PE：OS 来自子系统，地址由 ImageBase 加 RVA 得到；固件子系统为 unknown。
- Mach-O：OS 为 `darwin`；入口来自 `LC_MAIN`，缺失时产生诊断 `entry-point-unavailable`；universal 文件先选切片，并产生诊断 `fat-slice-selected`。
- COFF 对象：Target 来自机器字段；符号地址是节相对偏移加 loader 分配的节基址。
- ar 归档：Target 取自首个可解析成员；每个成员各自占一段不重叠地址，节名加成员前缀（`a.o:.text`）。
- MZ：OS 为 `dos`，架构为 8086，位数 16。COM 映像没有头部，`check`、`inspect` 与 `lift` 需要 `--format mz` 显式指定格式；自动检测无法区分裸机器码与普通二进制文件。
- .NET 程序集：PE 目录项 14 命中时读取 CLI 头与 BSJB 元数据，`Kind` 为 `bytecode`，`Target.Architecture` 为 `msil`，`Parser` 为 `msil`，`Language` 为 `dotnet`；PE loader 登记只读 `.dotnet.*` 映射节与标准 IL 函数符号。
- 缺少入口字段时不输出 `entry_point`；这不表示文件没有入口。
- 入口和节地址是映像地址，不是 ASLR 后的运行时地址。
- `lift` 解释全部二十五种注册架构。
- 托管 PE 由独立的 `msil` 架构 parser 解码 CIL；`Target.Bits`、OS、ABI 与 `Target.Machine` 仍保留容器事实，`Image.Sections` 保留原生节并增加 `.dotnet.*` 只读映射节。
- `ssair` 和 `source` 依赖 LowIR，因此只对已实现解码器的架构有效。

## 返回码

| 返回码 | 含义 |
| --- | --- |
| `0` | 帮助、列表、检查、加载或部分解码完成 |
| `1` | 文件、格式、区域、解析、转换、取消或输出错误 |
| `2` | 命令或参数错误 |

`check` 只验证头部和节范围。`lift` 只做静态解码，不执行输入，也不证明文件安全或语义完整。`debug/*` 解析器不是对抗性输入的安全沙箱；不可信文件应在资源隔离环境中处理。

## 开发验证

使用项目指定脚本：

```bash
RUN=/mnt/data/scan-outputs/reify-test
mkdir -p "$RUN/yakit" "$RUN/tmp"
export YAKIT_HOME="$RUN/yakit"
export SSA_DATABASE_RAW="$RUN/ssadb.db"
export TMPDIR="$RUN/tmp"
scripts/ssa-test.sh -count=1 ./common/yak/reify/...
```

测试覆盖 ByteReader、Image/Artifact 校验、区域映射、六个格式 loader、Catalog 注册与分派、parser 目标校验、二十五种架构解码、汇编渲染与 LowIR 提升、.NET 元数据与 CIL 提升，以及 CLI 的 lift 模式。

## 参考资料

- [Go debug/elf](https://pkg.go.dev/debug/elf)
- [Go debug/pe](https://pkg.go.dev/debug/pe)
- [Go debug/macho](https://pkg.go.dev/debug/macho)
- [golang.org/x/arch/x86/x86asm](https://pkg.go.dev/golang.org/x/arch/x86/x86asm)
- [Microsoft PE/COFF 格式](https://learn.microsoft.com/en-us/windows/win32/debug/pe-format)

[返回 README](../README.md)
