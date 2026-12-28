# 全 14 语言 CompileUnit 规划统一迁移至 `minirehs` 多正则单趟扫描计划

> **状态**：已实施（2026-12-28）
> **基线分支**：`fix/ssa/language-frontends`（基于 `185e0e453702` Review 结果编制）
> **依赖版本**：`github.com/yaklang/minirehs v0.2.4`（已在 `go.mod` 中，无需新增第三方依赖）
> **编制日期**：2026-12-28

---

## 一、背景与 Review 问题总结

在 `a0de06b84e48..185e0e453702` 完成 `ssa.UnitPlanner` 与 `ssa.CompileCapabilities` 接口统一后，代码库在**规划期源码扫描实现**上出现了严重的方案分裂与过度设计：

1. **5 个语言引入了手写全文件词法分词器（合计 ~2,600 行）**：
   - `rust2ssa/compile_unit.go`（1042 行，`lexRust` → `[]rustToken`）
   - `scala2ssa/compile_unit.go`（688 行，`lexScala` → `[]scalaToken` + `skip[]` + `pkgAt[]`）
   - `kotlin2ssa/compile_unit.go`（347 行，`lexKotlin` → `[]kotlinToken`）
   - `lua2ssa/modules.go`（381 行，`lexLua` → `[]luaToken`）
   - `yak2ssa/compile_unit.go`（167 行，`lexYakIncludes` → `[]yakIncludeToken`）
   - 这些实现为了避开注释/字符串误命中，把整份源码的每个标识符、数字、标点、换行全量分词并分配成大切片，既带来显著的 CPU/GC 分配开销，又维护了 5 套半残词法器。
2. **其余语言各自为战，存在规划期重解析与多趟扫描**：
   - `csharp2ssa` 在规划期直接调用 **ANTLR `CSharpLexer`** 全量词法化每个 `.cs` 文件；
   - `bash2ssa` 在规划期对每个 `.sh` 文件完整调用 **`mvdan/sh` AST Parser** 再 `syntax.Walk`；
   - `java2ssa` 对同一份 `.java` 源码跑 **7 条独立标准库 `regexp`** + `text/scanner`（扫 8 遍）；
   - `php2ssa`（4 遍 `regexp`）、`ts2ssa`（3 遍 `regexp`）、`python2ssa`（整文件复制 + 切行 + 3 条 `regexp`）、`cfamily/cunit`（两次 `JoinLogicalLines` 整文件拆行）；
   - `go2ssa` 使用 `go/parser` 解析文件头。

**核心原则**：CompileUnit 规划阶段的本质是**轻量、保守的静态分区与依赖拓扑提取**，不是完整语法分析。全 14 个语言统一收敛到 **`github.com/yaklang/minirehs` 多正则单趟扫描**，彻底消除手写词法器、规划期 AST/ANTLR Lexer 与多趟 `regexp` 扫描，实现机制统一、代码精简、高吞吐与低分配。

---

## 二、基于 `minirehs` 的公共底座设计（`common/yak/ssa/planscan`）

```mermaid
flowchart LR
    subgraph Shared["common/yak/ssa/planscan（统一底座）"]
        DB["CompiledRuleSet<br/>sync.Once 编译不可变 minirehs.Database<br/>(BackendEngine + SIMD/AC Prefilter)"]
        SES["Session<br/>单次 PlanCompileUnits 复用 1 份 Scratch<br/>defer Close() + RestrictScratch"]
        MASK["轻量非代码过滤<br/>按需跳过注释与字符串区间<br/>(零 []Token 分配)"]
        DB --> SES --> MASK
    end

    subgraph Langs["全 14 个语言前端"]
        L1["定义 2~7 条带字面量锚点的 minirehs.Pattern"]
        L2["回调中仅对命中短片段 src[From:To] 做轻量提取"]
        L1 --> DB
        MASK --> L2
    end
```

### 2.1 `minirehs v0.2.4` 选型与关键约束（已核实源码）

- **统一后端选型：`minirehs.WithBackend(minirehs.BackendEngine)`**
  - 利用字面量预过滤（CGO 下 SIMD Teddy、纯 Go 下 Aho-Corasick）+ RE2 精确偏移验证，返回准确的 `[From, To)` 字节区间；
  - 支持 **`minirehs.RestrictScratch(sc, allow)`**：同一个 `Database` 在 `IncludeDependencies: false`（AST-only）时可直接关闭所有依赖规则 ID，仅保留分区规则 ID（如 `package` / `namespace`），避免重复编译两套 Database；
  - 不在 `Scratch` 中常驻额外后台 worker goroutine，生命周期简单可控。
  - （后续在 Benchmark 中同步对比 `BackendEngine` 与 `BackendMVS + WithReportLocation(true)`，保留按实测切换的扩展点。）
- **`Database` 与 `Scratch` 生命周期规范**：
  - 每个语言在包级通过 `sync.Once` 编译一次不可变 `minirehs.Database`（并发只读安全）；
  - 每次 `PlanCompileUnits` 调用开头通过 `planscan.OpenSession(ruleSet, allowedIDs)` 获取**唯一一份** `Scratch`，`defer session.Close()`，整批所有文件复用该 `Scratch`（严禁在单文件循环内反复 `NewScratch`）。
- **严格控制 `AlwaysOn` 规则数**：
  - 每条注册到 `minirehs` 的正则必须尽可能包含长度 `>= 2` 的**必需字面量**（如 `package`、`import`、`mod`、`use`、`extern`、`include`、`require`、`dofile`、`loadfile`、`source`、`using`、`namespace`、`Class.forName`、`@ComponentScan`、`@SpringBootApplication` 等），使 `db.Info().NumAlwaysOn == 0`；
  - 当某个大源码文件根本不含这些关键字时，prefilter 直接零命中返回，不执行任何 RE2 引擎回溯。
- **命中排序**：
  - `minirehs.Database.Scan` 按触发的 pattern 逐条回调，跨不同 `PatternID` 不保证全局 `From` 有序；
  - `planscan.Session.Scan(data)` 内部复用 `[]minirehs.Match` 缓冲，仅收集该文件的少量命中（通常 0~30 条），需要顺序语义时（如 Scala 链式/嵌套 `package`、Rust `#[path = "..."]` 紧跟 `mod`、C# 嵌套 `namespace`）仅对这几十条命中按 `From` 排序即可。

### 2.2 统一注释与字符串排除机制（杜绝手写全文件 Tokenizer）

不在任何语言包里再写 `[]Token` 分词器，统一由 `common/yak/ssa/planscan` 提供 **3 种语法家族的轻量注释/字符串过滤**：

| 语法家族 | 覆盖语言 | 注释与字符串规则 |
| --- | --- | --- |
| `CommentFamilyC` | Go、Java、Kotlin、Scala、Rust、C#、C、C++、TS/JS、PHP、Yak | `// ...` 行注释、`/* ... */` 块注释（Rust/Scala/Kotlin 可选开启嵌套块注释计数）、双引号/单引号/反引号字符串（Rust 支持 `r#*"..."#*`、Scala/Kotlin 支持 `"""..."""`） |
| `CommentFamilyHash` | Python、Bash | `# ...` 行注释、单/双引号（Python 支持三引号 `"""`/`'''`，Bash 支持 heredoc 简化跳过） |
| `CommentFamilyLua` | Lua | `-- ...` 行注释、`--[=[...]=]` 长括号注释、引号与 `[=[...]=]` 长字符串 |

**执行策略（两级快路径，零 `[]Token` 分配）**：
1. **快路径（推荐默认）**：
   - 先用 `minirehs` 在原始 `[]byte` 上扫描，若命中数为 0，直接返回（绝大多数无关/纯数据文件根本不进入注释分析）；
   - 当存在命中时，仅检查这些命中偏移是否落在非代码区间：若文件不含块注释/多行字符串特征字节，行级指令仅做当前行前缀检查（`From` 之前同行的 `//` / `#` / `--`）；若存在块注释或字符串，使用 `planscan` 复用的原地字节扫描器（`Session` 内复用 `[]byte` 缓冲将非代码区间覆写为空格、保留 `\n`）再跑一次 `minirehs` 扫描即可——**只分配 0~1 个复用字节缓冲，绝不构建 `[]Token` 结构体切片**！
   - 对于需要从字符串字面量中提取内容的规则（如 Java `Class.forName("...")`/模板字符串、Python `import_module("...")`、PHP `require "..."`、Go `import "..."`、Lua `require("...")`、Yak `include "..."`、Rust `#[path = "..."]`）：只屏蔽**注释区间**，保留字符串字面量原文，由 `minirehs` 直接匹配完整调用/指令片段！
   - 这直接解决了一个常见坑：**屏蔽注释而不误杀字符串参数**（如 `planscan.MaskComments(src, family, buf)` 仅把注释内容替换为空格、完整保留换行与字符串内容；对于需要排除“字符串内部出现的伪指令”如 `echo "source foo.sh"` 或 `val s = "import fake.Pkg"`，再提供 `planscan.MaskCommentsAndStrings` 或 `planscan.IsInNonCode` 按规则按需选用）。

### 2.3 全限定名引用（Java / Kotlin / Scala）的统一高效方案

Java、Kotlin、Scala 都存在不写 `import` 直接写全限定名引用（如 `com.example.util.Helper.run()`）的场景。直接把 `[A-Za-z_]+\.[A-Za-z_]+` 放进全局 `minirehs` 会沦为 `always-on` 规则并在每份文件上产生海量误匹配。

**统一两步法（零 `always-on`，仍保证单次读文件）**：
- **第 1 步（单次读文件扫描声明与导入）**：每个文件只读 1 次，先跑固定 `minirehs.Database` 提取 `package`、`import`、`Class.forName` 等强锚点规则；若文件需要检查全限定名（且 `IncludeDependencies: true`），只收集文件内形如 `a.b.C` 的候选或更优地：
- **方案 2A（推荐，单次读取 + 轻量筛选）**：在 `planscan` 中提供通用 `ScanQualifiedRefs(maskedBytes []byte)` 或 `minirehs` 规则只针对项目中实际声明过的**顶级包前缀集合**动态编译（单项目一次 `minirehs.Compile`，如项目只有 `com`、`org`、`app` 三个顶层包，就只编译 `(?:\b(?:com|org|app)(?:\.[A-Za-z_$][A-Za-z0-9_$]*)+)`——**带强字面量 prefilter，命中率极高，彻底避免匹配 `this.foo`、`list.size` 等海量局部成员访问**！注意若要保持单次 `fs.ReadFile`，需在内存中或流式规划中权衡：全限定名检查如果放在单次读取内，则用轻量 `ScanQualifiedRefs` 仅记录包含 `.` 且非关键字的标识符链并按项目包前缀在后续过滤，不分配 `[]Token`）。
- 两种方案对比将在实施时用真实 Java/Kotlin/Scala 语料跑 benchmark 选最优（**硬约束：每个源文件 `fs.ReadFile` 次数必须严格 `<= 1`**，且禁止 `[]Token` 全文件分词）。

---

## 三、全 14 语言 `minirehs` 正则规则与迁移清单

以下列出**全部 14 个语言**迁移到 `planscan`（`minirehs`）后的具体规则集、移除内容与关键边界：

### 3.1 原 A 类（5 个手写 Lexer 语言 — 重点彻底瘦身）

| 语言 | 删除的旧代码 | `minirehs` 规则集（全带必需字面量） | `IncludeDependencies: false` | 关键边界处理 |
| --- | --- | --- | --- | --- |
| **Rust** (`rust2ssa/compile_unit.go`) | 删除 `rustToken`、`lexRust`、`skipRust*`、`parseRustModDecl`、`rustPathAttribute`、`rustUseRoots`（删 ~500 行） | 1. `patPathAttr`: `#\s*!?\s*\[\s*path\s*=\s*(?:"[^"\r\n]+"\|r#*"[^"\r\n]+"#*)`<br/>2. `patMod`: `\bmod\s+(?:r#)?[A-Za-z_][A-Za-z0-9_]*\s*(?:;\|{)`<br/>3. `patUse`: `\buse\s+[^;]+;`<br/>4. `patExternCrate`: `\bextern\s+crate\s+(?:r#)?[A-Za-z_][A-Za-z0-9_]*`<br/>5. `patIncludeMacro`: `\binclude!\s*[\(\[]`<br/>6. `patCrateSuper`: `\b(?:crate\|super)\s*::` | 不扫 `.rs` 依赖（保留 crate root 识别与目录归并；仅需判 crate root 时走 `RestrictScratch` 只跑 `patCrateSuper`+`patPathAttr`+`patUse`） | 先用 `MaskComments`（支持 Rust 嵌套 `/* */`）清注释；对命中的少量 `#[path]` 和 `mod` 按 `From` 排序配对；保留 `Cargo.toml` 解析逻辑；对 `use {a::x, b::y};` 仅在命中的几十字节短串上拆分根名。 |
| **Scala** (`scala2ssa/compile_unit.go`) | 删除 `scalaToken`、`lexScala`、`skip[]`、`pkgAt[]` 及全套 token 解析函数（删 ~450 行） | 1. `patPkgObj`: `\bpackage\s+object\s+(?:` + `` `[^`\r\n]+` `` + `\|[A-Za-z_$][A-Za-z0-9_$]*)`<br/>2. `patPkg`: `(?m)^[ \t]*package[ \t]+[^\r\n;{]+`<br/>3. `patImport`: `(?m)^[ \t]*import[ \t]+[^\r\n;]+`<br/>4. `patDecl`: `\b(?:object\|class\|trait\|enum)[ \t]+(?:` + `` `[^`\r\n]+` `` + `\|[A-Za-z_$][A-Za-z0-9_$]*)` | `RestrictScratch` 仅开 `patPkg` + `patPkgObj` | 先用 `MaskComments`（支持嵌套 `/* */`）清注释；多行 `import a.b.{\n X, Y\n}` 从 `patImport` 命中处若检测到未闭合 `{`，只向后截取到对应 `}` 再拆解花括号选择器；支持链式 `package a\npackage b` 与花括号嵌套 `package a { package b { ... } }`（仅按命中的 `package` 偏移追踪大括号深度，不 tokenize 整文件）。 |
| **Kotlin** (`kotlin2ssa/compile_unit.go`) | 删除 `kotlinToken`、`lexKotlin`、`parseKotlinDotted`（删 ~180 行） | 1. `patPkg`: `(?m)^[ \t]*package[ \t]+[^\r\n;{]+`<br/>2. `patImport`: `(?m)^[ \t]*import[ \t]+[^\r\n;]+` | `RestrictScratch` 仅开 `patPkg`（`.kts` 不读文件） | 清注释后匹配；去除反引号标识符包裹 `` `in` ``、去除 `as Alias` 与 `.*`；全限定名引用按 §2.3 统一机制提取。 |
| **Lua** (`lua2ssa/modules.go`) | 删除 `luaToken`、`lexLua`（删 ~180 行） | 1. `patPkgMut`: `\bpackage\s*\.\s*(?:path\|searchers\|loaders)(?:\s*\[[^\]]*\])?\s*=[^=]`<br/>2. `patCall`: `\b(?:require\|dofile\|loadfile)\b` | `IncludeDependencies: false` 完全不读文件（reads == 0） | 清 Lua 注释（`--` 与 `--[=[...]=]`）后匹配；命中 `patCall` 时排除前接 `.` / `:` 或 `function ` 的定义/方法调用，向后直接读取紧跟的 `("...")` / `"..."` / `'...'` / `[[...]]` 判定字面量或动态调用（发 `UnitRefKindDynamicAll`）。 |
| **Yak** (`yak2ssa/compile_unit.go`) | 删除 `yakIncludeToken`、`lexYakIncludes`（删 ~90 行） | 1. `patInclude`: `\binclude\b` | `IncludeDependencies: false` 完全不读文件（reads == 0） | 清 C-style 注释与排除字符串内误命中后，从 `patInclude` 偏移向后提取紧跟的 `"..."` / `` `...` `` 字面量，非字面量发 `UnitRefKindDynamicAll`。 |

### 3.2 原 B/C 类（其余 9 个语言 — 全部统一到 `minirehs`）

| 语言 | 替换的旧扫描方式 | `minirehs` 规则集（全带必需字面量） | `IncludeDependencies: false` | 关键边界处理 |
| --- | --- | --- | --- | --- |
| **Go** (`go2ssa/compile_unit.go`) | 替换 `go/parser.ParseFile`（移除 `go/parser`、`go/token` 依赖） | 1. `patPkg`: `(?m)^[ \t]*package[ \t]+[A-Za-z_][A-Za-z0-9_]*`<br/>2. `patImportSingle`: `(?m)^[ \t]*import[ \t]+(?:(?:\.\|_\|[A-Za-z_][A-Za-z0-9_]*)[ \t]+)?(?:"[^"\r\n]+"\|` + `` `[^`]+` `` + `)`<br/>3. `patImportBlock`: `(?ms)^[ \t]*import[ \t]*\([^)]*\)` | `RestrictScratch` 仅开 `patPkg`；跳过读取 `go.mod` | 先用 `MaskComments` 清 `//` 和 `/* */`；仅取首个 `package` 声明（忽略 `package _`）；注意排除函数体内多行 raw string `` `...\nimport "fake"...` ``（可限定在首个顶层 `func`/`type`/`var`/`const` 之前或用字符串区间过滤）；`go.mod` 仍用 `modfile.ModulePath`（或同步 `minirehs` 提取 `module`/`go` 行）。 |
| **Bash** (`bash2ssa/compile_unit.go`) | 替换规划期 `mvdan/sh` 整棵 AST 解析与 `syntax.Walk` | 1. `patSource`: `(?m)(?:^\|[;&\|][ \t]*)(?:source\|\.)[ \t]+[^\r\n#;&\|]+` | `IncludeDependencies: false` 完全不读文件（reads == 0） | 先清 `#` 注释与过滤字符串内假阳性（如 `echo "source foo.sh"` 不会被行首/命令分隔符锚点误匹配，仍做引号边界核验）；从匹配片段拆出首个参数：字面量相对路径、`$(dirname "$0")/`、`${BASH_SOURCE[0]%/*}/` 解析目标脚本，其他含 `$` / `` ` `` 的展开参数发 `UnitRefKindDynamicAll`。 |
| **Java** (`java2ssa/compile_unit.go`) | 替换 7 条独立 `regexp` + `text/scanner` | 1. `patPkg`: `(?m)^[ \t]*package[ \t]+[A-Za-z_][A-Za-z0-9_.]*[ \t]*;`<br/>2. `patImport`: `(?m)^[ \t]*import[ \t]+(?:static[ \t]+)?[A-Za-z_][A-Za-z0-9_.]*(?:\.\*)?[ \t]*;`<br/>3. `patForName`: `\bClass\s*\.\s*forName\s*\(\s*"[^"]+"`<br/>4. `patSpringBoot`: `@SpringBootApplication\b(?:\s*\([^)]*\))?`<br/>5. `patCompScan`: `@ComponentScan\s*\([^)]*\)`<br/>6. `patTemplateStr`: 仅在项目存在模板资源时提取字符串字面量（或合并正则） | `RestrictScratch` 仅开 `patPkg` | 清注释后单趟匹配；`javaQualifiedReferences` 按 §2.3 统一机制替换 `text/scanner`，避免整文件多趟扫描。 |
| **C#** (`csharp2ssa/compile_unit.go` & `global_using.go`) | 替换规划期 ANTLR `CSharpLexer`（`defaultCSharpTokens`） | 1. `patNamespace`: `(?m)^[ \t]*namespace[ \t]+[A-Za-z_@][A-Za-z0-9_.@]*[ \t]*(?:;\|{)`<br/>2. `patUsing`: `(?m)^[ \t]*(?:global[ \t]+)?using[ \t]+(?:static[ \t]+)?[^;\r\n{]+;` | `RestrictScratch` 仅开 `patNamespace` + `global using`（因分片/文件排序依赖 global 文件优先） | 清 C-style 注释与 `#if false` 失活块；排除局部 `using var x = ...;`（保留原有赋值等号校验逻辑：别名 `=` 必须紧跟单个标识符）；支持块级嵌套 `namespace A { namespace B { ... } }`（只基于命中偏移计算大括号层级）；提取的 `global using ...;` 片段继续交给 `prepareGlobalUsings` 构建 detached AST。 |
| **Python** (`python2ssa/compile_unit.go`) | 替换整文件 `pyBlankNonCode` 复制 + 切行 + 3 条 `regexp` | 1. `patFrom`: `(?m)(?:^\|;)[ \t]*from[ \t]+[^;\r\n#]+import\b`<br/>2. `patImport`: `(?m)(?:^\|;)[ \t]*import[ \t]+[^;\r\n#]+`<br/>3. `patDyn`: `(?:__import__\|import_module)[ \t]*\([^)\r\n]+` | `IncludeDependencies: false` 完全不读文件（reads == 0） | 使用 `planscan` 的 `CommentFamilyHash`（含三引号 docstring 屏蔽）避免注释/docstring 假阳性；保留相对导入（`from ..pkg import x`）、逗号列表、`as` 别名及 `package="..."` 动态导入解析逻辑。 |
| **TS / JS** (`ts2ssa/compile_unit.go`) | 替换 3 条独立 `regexp`（3 遍 → 1 遍） | 1. `patImportExport`: `(?m)^[ \t]*(?:import(?:\s+type)?(?:\s+[^'";]+?\s+from)?\|export(?:\s+type)?\s+[^'";]+?\s+from)\s*['"][^'"]+['"]`<br/>2. `patRequire`: `\brequire\s*\(\s*['"][^'"]+['"]\s*\)`<br/>3. `patDynImport`: `\bimport\s*\(\s*['"][^'"]+['"]\s*\)` | `IncludeDependencies: false` 完全不读文件（reads == 0） | 清 C-style 注释后单趟匹配；仅解析 `.` 开头的相对路径，忽略裸包名。 |
| **PHP** (`php2ssa/compile_unit.go`) | 替换 3 条独立 `regexp` + 重复计数（4 遍 → 1 遍） | 1. `patIncludeAll`: `(?i)\b(?:require\|include)(?:_once)?\b[^\r\n;]*`（单条锚点即可！） | `IncludeDependencies: false` 完全不读文件（reads == 0） | 清注释（`//`、`#`、`/* */`）后，单条 `patIncludeAll` 一次扫出所有 include/require 语句片段：能匹配字面量路径或 `__DIR__`/`dirname(__FILE__)` 拼接的发 `require` 边，不能解析的直接标记 `dynamic = true` 发 `UnitRefKindDynamicAll`，4 遍降为 1 遍！ |
| **C / C++** (`cfamily/cunit/cunit.go`) | 替换两次 `preprocess.JoinLogicalLines` 整文件拆行 | 1. `patInclude`: `(?m)^[ \t]*#[ \t]*include\b(?:[^\r\n]*\\\r?\n)*[^\r\n]*` | `IncludeDependencies: false` 完全不读文件（reads == 0） | 一次单趟匹配所有 `#include` 逻辑行（含反斜杠续行）：字面量 `"..."` / `<...>` 直接收集；一旦某行命中 `#include` 但非字面量且非空注释，记为宏 include，仅对该文件回退一次 `ssa.ReadUnitSource`（预处理展开）后再扫一遍 `patInclude`。彻底消除对无 `#include` 或普通文件的整文件拆行切片分配。 |

---

## 四、测试与性能验收计划

### 4.1 底座与机制单测（`common/yak/ssa/planscan`）

1. **`TestRuleSetPrefilterQuality`**：遍历所有 14 个语言的 `planscan.RuleSet`，断言：
   - 所有规则编译成功且 `db.Info().NumAlwaysOn == 0`（强制每条规划正则都具备必需字面量，防止退化为全量 RE2 扫描）；
   - `RestrictScratch` 切换 `IncludeDependencies: false / true` 行为准确无串扰；
   - 并发安全测试（`-race`）：多 goroutine 共享同一只读 `RuleSet`、各自持有独立 `Session`，无数据竞争且 `Close()` 后无 goroutine 泄漏。
2. **`TestCommentAndStringMasking`**：覆盖 3 种语法家族的边界用例：
   - 行注释（`//`、`#`、`--`）、块注释（`/* */`、嵌套 `/* /* */ */`、Lua `--[=[ ... ]=]`）；
   - 字符串中包含注释符号（如 `"http://example.com"` 不应触发行注释截断）；
   - 注释中包含引号（如 `// don't break` 不应触发未闭合字符串）；
   - 多行原始字符串（Go `` `...` ``、Rust `r##"..."##`、Scala/Kotlin `"""..."""`、Python `'''...'''`）。

### 4.2 全 14 语言 VirtualFS → Plan/Unit 契约回归与补强

复用并强化现有测试（无需推翻重写，直接验证新扫描器与预期 100% 一致）：
- **`common/yak/ssaapi/compile_unit_contract_test.go`**：`TestCompileUnitPlanAllLanguagesContract` 全部 14 个语言全通过，重点校验：
  - `IncludeDependencies: true` 的 `Units`、`Edges`、`Order`（拓扑序 + SCC 环合并）；
  - `IncludeDependencies: false` 的空 `Edges`、一致 `Units` 及最小文件读取数；
  - 单次读取不变量（任意源文件 `reads[file] <= 1`）；
  - 同一 `Builder` 跨项目复用零残留。
- **`common/yak/ssaapi/compile_unit_graph_matrix_test.go`**：14 语言 `CompileCapabilities` 矩阵锁死不变。
- **补充“注释/字符串防误报”回归用例**（覆盖全部 14 语言）：在各语言 `compile_unit_test.go` 中确保以下假阳性场景均不会产生伪边：
  - 行注释 / 块注释中的 `package` / `import` / `mod` / `use` / `require` / `source` / `include` / `#include`；
  - 字符串字面量（含多行 raw string / docstring）中的伪指令（如 Go raw string 里的 `\nimport "fake"`、Bash `echo "source ./fake.sh"`、Python docstring 里的 `import fake`、Rust raw string 里的 `mod fake;`）。

### 4.3 性能与内存分配 Benchmark 对比

在 `common/yak/ssa/planscan` 及重点语言（Rust、Scala、Kotlin、Lua、Java、C#、Go、C++）新增/运行规划基准测试：
- 构造中等与大文件样例（含大函数体、无导入数据文件、多导入文件），对比改造前后（手写 Lexer / ANTLR Lexer / 多趟 `regexp` vs `minirehs`）：
  - 吞吐（`ns/op` / `MB/s`）显著提升；
  - 内存分配（`B/op`、`allocs/op`）大幅下降（消灭整文件 `[]Token` 与整文件行切片分配）。

---

## 五、分阶段实施顺序与门禁标准

1. **Step 1（底座）**：实现 `common/yak/ssa/planscan` 及单元测试（`minirehs` 封装 + 3 家族注释/字符串轻量掩码 + `NumAlwaysOn == 0` 校验）。
2. **Step 2（止损：砍掉 5 个手写 Lexer）**：迁移 **Rust、Scala、Kotlin、Lua、Yak**，彻底删除 `lexRust`、`lexScala`、`lexKotlin`、`lexLua`、`lexYakIncludes` 及对应 `*Token` 类型，跑通全套单测。
3. **Step 3（统一：迁移其余 9 个语言）**：迁移 **Go、Bash、Java、C#、Python、TS/JS、PHP、C、C++** 到 `planscan`，移除规划期 `go/parser`、`mvdan/sh` AST、`CSharpLexer`、多趟标准库 `regexp` 与二次 `JoinLogicalLines`。
4. **Step 4（验证与门禁）**：
   - 全仓检查规划期代码中无手写 `*Token` / `lex*` 分词器残留、无规划期 ANTLR Lexer / AST 解析残留；
   - 按 `AGENTS.md` 规范导出 NVMe 缓存路径，运行 `go build -o "$RUN/yak" ./common/yak/cmd/yak.go` 与 `scripts/ssa-test.sh -count=1` 全量验证 `ssa`、`ssaapi` 及全部 14 个语言前端包（含 `-race` 与 benchmark 对比数据）。


---

## 六、实施与验证记录（2026-12-28）

- 已新增公共底座 `common/yak/ssa/planscan`：`RuleSet`（懒编译 + `BackendEngine` + 强制字面量校验）、`Session`（复用单个 `Scratch` 与掩码缓冲、`Close` 幂等）、`RestrictScratch` 模式隔离、3 个语法家族注释/字符串掩码、限定名引用与字符串字面量提取。
- 已迁移全部 14 个语言前端（C 与 C++ 共用 `cfamily/cunit`，共 13 个 RuleSet），删除 5 套手写规划分词器、规划期 `go/parser`、`mvdan/sh` AST、`C#Lexer`、多趟标准库 `regexp` 与 `JoinLogicalLines` 扫描。
- 已新增测试：
  - `common/yak/ssa/planscan/planscan_test.go`：13 个生产 RuleSet 的 `NumAlwaysOn == 0` 校验、模式隔离与复用、并发共享 RuleSet、3 个家族掩码边界、C# `#if false` 预处理屏蔽。
  - `common/yak/ssaapi/compile_unit_planscan_false_positive_test.go`：14 语言注释/字符串伪指令零伪边回归，以及 Scala 多行花括号 import / 限定名、Bash `.`+Tab、PHP `#` 注释、C# `#if false`+换行 global using 边界。
  - `common/yak/ssa/planscan/bench_test.go`：无关键字文件、多 import 大文件、字符串混合大文件基准。

验证环境：`GOCACHE=/mnt/work/cache/go-build`、`GOMODCACHE=/mnt/work/cache/go-mod`、`GOTMPDIR=/mnt/work/cache/go-tmp`、`TMPDIR=/mnt/work/cache/go-tmp`、`YAKIT_HOME=/mnt/data/scan-outputs/review-fix-20261225-1454/yakit-home`。

| 检查 | 结果 |
| --- | --- |
| 14 语言前端包、语言 test 子包 + `planscan`（`scripts/ssa-test.sh -count=1 -timeout 10m ...`） | 全部通过 |
| `scripts/ssa-test.sh -count=1 -timeout 15m ./common/yak/ssa/... ./common/yak/ssaapi` | 全部通过（`ssaapi` 80.5s） |
| ssaapi 8 个语言测试包 `-run '^TestCompileEntryReachability'` | 全部通过 |
| `-race` planscan 测试与 ssaapi 规划/契约/入口回归 | 全部通过，无 `DATA RACE` |
| `go build -o .../yak ./common/yak/cmd/yak.go` | exit 0，缓存命中 23s（首次 71s），329 MiB |
| `BenchmarkPlanScanNoKeywordsLargeFile` | 114.6 µs/op，9075 MB/s，47 B/op，1 alloc/op |
| `BenchmarkPlanScanImportsLargeFile` | 11.20 ms/op，19.11 MB/s，122935 B/op，1034 allocs/op |
| `BenchmarkPlanScanMixedLargeFile` | 39.91 ms/op，18.54 MB/s，273969 B/op，17 allocs/op |

未记录改造前同机基准数据，因此上表只作为改造后基线，不声称前后对比倍数。

---

## 七、rebase 到 main 后补齐 ObjC 与 Swift（2026-12-28）

`fix/ssa/language-frontends` rebase 到 `main`（`e26eea9971`）后，主干新增了 ObjC 与 Swift 两个前端。两者已在本地提交 `e60884698a` 后继续迁移到 `planscan` 底座：

- **ObjC**（`common/yak/objc/objc2ssa/compile_unit.go`）
  - 新增生产 RuleSet `objc`：分别匹配 `#include`、`#import`（支持反斜杠续行）与 `@import` 模块声明，全部标记为 `DependencyOnly`。
  - 使用单个 `planscan.Session.ScanSource`（`CommentFamilyC`）完成注释/字符串过滤、指令提取；删除手写 `stripNonCode`、`parseObjCModuleImports` 与规划期 `preprocess.JoinLogicalLines` 扫描。
  - 共享 `cfamily/cunit` 的 `ParseIncludeDirective`、`ReadSourceRaw` 与 `ResolveInclude`；保留宏操作数回退到 `ssa.ReadUnitSource` 的兜底语义。
  - 能力保持 `DependencyGraphComplete: true`。
- **Swift**（`common/yak/swift/swift2ssa/compile_unit.go`）
  - 新增生产 RuleSet `swift`：匹配 `import` 声明，兼容属性（如 `@testable`）、访问修饰符与 `import struct/class/... Module.Path` 形式。
  - 使用 `planscan.Session.ScanSource`，开启 `NestedBlockComments` 与新增的 `MaskConfig.SwiftRawStrings`（支持 `#"..."#` 与 `#"""..."""#` 原始字符串），避免注释/字符串中的伪 `import` 产生边。
  - `PlanCompileUnits` 在 `IncludeDependencies: false` 时只做目录分区、不读源文件；依赖模式按模块路径匹配项目单元并生成 `kind=import` 边。
  - 能力保持 `DependencyGraphComplete: false`：SPM target 布局与同模块隐式可见性尚未建模，因此仍禁用入口裁剪，只把 import 边用于拓扑排序。
- **测试更新**
  - `planscan` 生产 RuleSet 质量检查扩展到 15 个（新增 `objc`、`swift`），并新增 `TestMaskSwiftRawStrings`。
  - `compile_unit_contract_test.go` 契约矩阵覆盖 16 个语言；Swift 夹具验证 `import` 边与 AST-only 不读源文件。
  - `compile_unit_planscan_false_positive_test.go` 覆盖 16 个语言，Swift 夹具加入普通字符串与原始字符串中的伪 `import`。
  - 新增 `swift2ssa/compile_unit_test.go`，覆盖 `@testable`、`import struct`、注释/字符串假阳性及 AST-only 空边。
  - ObjC 测试补断言 `#import` 生成的 `include` 边。
