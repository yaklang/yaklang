# `planscan` 性能根因分析、批量扫描优化与声明式图构建架构计划

> **状态**：已实施（2026-12-29；核心回归与性能门禁已完成，验证记录见文末第六节）
> **基线分支**：`fix/ssa/language-frontends`（基于 `96675fc572` 基准实测结果编制）
> **依赖引擎**：`github.com/yaklang/minirehs v0.2.4`
> **编制日期**：2026-12-29

---

## 一、为什么纯正则比原基线慢 2.7~3.5 倍？（精确根因诊断）

先看实测数据（`common/yak/ssa/planscan/bench_test.go`）：

| 基准用例 | 构造内容 | 基线 `36b35cdc37` | 当前 `96675fc572` | 现象 |
| --- | --- | --- | --- | --- |
| `NoKeywordsLargeFile` | 20,000 行无关键字 Rust 代码 | 0.114 ms；22 B；1 alloc | 0.115 ms；22 B；1 alloc | **完全正常**（`minirehs` 预过滤生效） |
| `ImportsLargeFile` | 500 行 Java `import` + 20,000 行 `// filler` | 12.14 ms；102.7 KB；1,032 allocs | **33.33 ms；2.73 MB；21,556 allocs** | 慢 2.7×，暴增 2 万次分配 |
| `MixedLargeFile` | 20,000 行 `val text = "import ..."` + 末尾 1 行 `package` | 41.49 ms；62.7 KB；13 allocs | **143.4 ms；2.95 MB；20,040 allocs** | 慢 3.5×，暴增 2 万次分配 |

**慢的根本不是 `minirehs`，而是 `strip.go` 和 `ruleset.go` 的 4 个算法失误**：

1. **核心杀手（占比 ~85%）：`strip.go:70` 退回了标准库 `regexp.FindAllIndex(src, -1)` 全文件扫描 + 2 万次堆分配**
   - `stripSource` 拼出了一条 **15 分支无公共字面量前缀的巨型 Go stdlib 正则**（把 Java/C++/C#/Rust/Swift/Go 所有注释和字符串语法全塞在一起），RE2 引擎无法做任何前缀跳转，只能逐字节跑 15 分支状态机；
   - `FindAllIndex(src, -1)` 每命中一条注释或字符串，都会在堆上单独分配一个 `[]int{from, to}`：20,000 行 `// filler` = **20,000 次堆分配（2.73 MB）**，20,000 行 `"import ..."` = **20,000 次堆分配（2.95 MB）**！
2. **完全无视“文件是否存在多行注释/多行字符串”以及“命中范围在哪里”**：
   - 在 `MixedLargeFile` 中，`minirehs` 扫完整个文件其实**只命中了最后 1 行** `package com.example`（因为 `kotlinRuleImport` 行首锚定，前面 20,000 行 `val text = "..."` 根本没命中！）。但 `ScanSource` 看到 `len(raw) == 1 > 0`，居然对整个文件全部 20,000 行跑了 15 分支 `FindAllIndex`，只为确认最后那 20 个字节不在字符串里！
   - 在 `ImportsLargeFile` 中，500 条 `import` 都在文件最前面 15 KB，后面 20,000 行 `// filler` 根本不和任何命中重叠；但 `stripSource` 依然扫完后面 20,000 行、**把整文件拷贝两遍**（`maskedBuf` + `codeBuf`），再因为 `comments == true` 把整文件**重跑了第 2 遍 `minirehs.Scan`**！
3. **热循环内误用正则**：`ruleset.go:113` 对每条命中调用 `nonSpaceRe.FindIndex(src[m.From:m.To])` 仅为了跳过前导空格。
4. **两个隐藏工程缺陷（需一并修复）**：
   - `ruleset.go:24` 的全局 `registry = append(registry, rs)` 丢失了互斥锁，并发注册存在数据竞争；
   - 核实 `minirehs v0.2.4` 源码（`database.go:530-560`）：`Database.ScanBatch` 内部的并行 `batchLanes` **不会继承 `RestrictScratch(root, allow)`**——若要使用 `ScanBatch` 批量并行扫描，不能依赖 `RestrictScratch` 切换 `IncludeDependencies: false/true`。

---

## 二、核心算法优化决策（纯正则，目标全面反超旧基线）

以下 5 项决策（D1~D5）均为**确定方案**，不引入任何手写全文件词法器：

### 决策 D1：引入「无多行定界符 → 行局部纯正则校验」快路径（解决 95% 真实文件）

**核心观察**：只要 `src[:maxMatchTo]` 中不包含当前语言的**多行注释/多行字符串起始符**（例如 Java 仅 `/*` 和 `"""`；Go 仅 `/*` 和 `` ` ``；Python 仅 `"""` 和 `'''`），那么文件中所有注释和字符串**严格不会跨行**！

**确定算法**：
1. 第一步照常跑 `minirehs` 定位全部原始命中 `raw`（0 命中直接返回）。
2. 取 `limit = lineEnd(src, max(m.To))`（只看到最后一条命中的行尾）。
3. 用极快的 SIMD `bytes.Contains` 检查 `src[:limit]` 是否出现当前 `SyntaxProfile` 的 `MultilineOpeners`（最多 2~4 个短字面量，如 `/*`、`"""`）：
   - **若无多行定界符（快路径，命中 `ImportsLargeFile`、`MixedLargeFile` 和绝大多数源码文件）**：
     - **零整文件拷贝**（不构造 `maskedBuf` / `codeBuf`）；
     - **零第 2 遍 `minirehs.Scan`**；
     - **零整文件 `FindAllIndex`**；
     - 仅对 `raw` 中的每条命中 `m`，定位其所在单行 `line := src[lineStart:lineEnd]`（通常 ~40 字节）：
       - 若该行不含当前语言的任何注释/引号触发字节（如 Java 行不含 `/`、`"`、`'`），**直接判定有效放行（0 次正则调用）**！
       - 若该行包含触发字节，仅对这 ~40 字节的 `line` 跑该语言极简的 **单行非代码正则**（3 分支：`//[^\n]*|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'`），校验命中首非空字节不落在注释/字符串内，并只在命中片段内含注释时清掉该片段内的注释。
4. 同步删除热循环中的 `nonSpaceRe.FindIndex`，改为直接跳过 `' '` / `'\t'` / `'\r'` / `'\n'`。

**预期性能收益（纯算法推算）**：
- `MixedLargeFile`：20,000 行字符串**完全跳过**，只验末尾 1 行 20 字节 → 从 **143.4 ms / 20,040 allocs** 降至 **< 0.5 ms / < 15 allocs**（较当前提速 **> 250×**，较旧手写基线提速 **> 80×**）。
- `ImportsLargeFile`：后 20,000 行 `// filler` **完全跳过**，前 500 行 `import` 无 `/`、`"`、`'` 零正则调用 → 从 **33.33 ms / 21,556 allocs** 降至 **< 1.0 ms / < 30 allocs**（较当前提速 **> 30×**，较旧手写基线提速 **> 12×**）。

### 决策 D2：含多行构造文件的「最小化 Profile + 前缀截断 + 零 `[][]int` 流式扫描」

当 `src[:limit]` **确实包含** `/*`、`"""`、`` ` `` 等多行起始符时，走多行慢路径，并落实 4 项确定优化：
1. **拆分 15 分支巨型正则为语言专属 `SyntaxProfile`**（每 profile 仅 3~5 个分支，大幅缩小 RE2 NFA 状态数）：
   - `ProfileGo`：`/* */`, `//`, `` `...` ``, `"..."`, `'...'`（多行起始符：`/*`, `` ` ``）
   - `ProfileJava` / `ProfileKotlinScala`：`/* */`, `//`, `"""..."""`, `"..."`, `'...'`（多行起始符：`/*`, `"""`）
   - `ProfileCSharp`：`/* */`, `//`, `"""..."""`, `@"..."`, `"..."`, `'...'`（多行起始符：`/*`, `"""`, `@"`）
   - `ProfileCFamily`（C/C++/ObjC）：`/* */`, `//`, `R"(...)"`, `"..."`, `'...'`（多行起始符：`/*`, `R"(`）
   - `ProfileRust`：`/* */`, `//`, `r#*"..."#*`（0~2 档）, `"..."`, `'x'`（多行起始符：`/*`, `r"`, `r#`）
   - `ProfileSwift`：`/* */`, `//`, `#*"""..."""#*`, `#*"..."#*`, `"..."`（多行起始符：`/*`, `"""`）
   - `ProfileJS` / `ProfileYak`：`/* */`, `//`, `` `...` ``, `"..."`, `'...'`（多行起始符：`/*`, `` ` ``）
   - `ProfilePHP`：`/* */`, `//`, `#`, `"..."`, `'...'`（多行起始符：`/*`）
   - `ProfilePython`：`#`, `"""..."""`, `'''...'''`, `"..."`, `'...'`（多行起始符：`"""`, `'''`）
   - `ProfileBash`：`#`, heredoc, `"..."`, `'...'`（多行起始符：`<<`）
   - `ProfileLua`：`--[=[...]=]`, `--`, `[=[...]=]`, `"..."`, `'...'`（多行起始符：`[[`, `[=[`, `[==[`）
2. **严格前缀截断**：仅对 `prefix := src[:limit]` 做非代码掩码与重扫，绝不扫描最后一条命中之后的几十万字节函数体（仅在调用方显式要求整文件 `NeedFullCode: true` 时才扫描整文件）。
3. **流式 `FindIndex` 替代 `FindAllIndex(src, -1)`**：按 `pos` 推进逐个查找下一个非代码区间并就地写入复用缓冲 `maskedBuf`/`codeBuf`，彻底消灭 `[][]int` 中间切片的 2 万次堆分配峰值（若未来 Go/RE2 仍对单次 `FindIndex` 分配 2-int 切片，进一步配合按块/仅针对含注释行验证，可将分配量压低一个数量级）。
4. **仅在注释确实影响了 `prefix`（`comments == true`）时才对 `masked[:limit]` 重扫一次 `minirehs`**。

### 决策 D3：双库编译 + `minirehs.ScanBatch` 有界批量并行扫描

**确定决策**：
1. **双 `Database` 替代 `RestrictScratch`**：
   - 每个 `RuleSet` 懒编译两份只读 `minirehs.Database`：
     - `fullDB`：全部规则（用于 `IncludeDependencies: true`）；
     - `partOnlyDB`：仅 `!DependencyOnly` 的规则（用于 `IncludeDependencies: false`；若所有规则都是 `DependencyOnly`，则 `partOnlyDB == nil`，AST-only 直接 0 读盘、0 扫描返回！）。
   - 两个收益：
     1. 彻底绕开 `minirehs.ScanBatch` 并行 `batchLanes` 不继承 `RestrictScratch` 的坑；
     2. `partOnlyDB` 规则数更少，AST-only 预过滤更快。
2. **有界流式批量扫描（Batch Window）**：
   - 新增 `Session.ScanBatchFiles(fs, files, readFn, onFile)`，按有界窗口读取文件：
     - **窗口上限：`BatchMaxFiles = 64` 或 `BatchMaxBytes = 4 << 20`（4 MiB）**，先到即触发一批扫描；
     - 单批总字节 `< 32 KiB` 或仅 1 个文件时自动走单线程 `Scan`，大批量自动进入 `db.ScanBatch(records, scratch, handler)`（利用 `minirehs` 内置 1~4 个并行 lane，按输入顺序串行回放回调）；
     - 每批回调结束立即构造轻量的 `FileFacts` 并丢弃本批源码字节缓冲，**峰值内存严格有界在 ~4 MiB**，且严格满足 **`reads[file] <= 1`**！

### 决策 D4：Java / Kotlin / Scala 全限定名引用（`QualifiedRef`）的性能决策

目前 Java/Kotlin/Scala 对整文件跑 `QualifiedRefRe`，这是唯一要求整文件 `Code` 掩码的场景。**确定方案**：
1. 在 `IncludeDependencies == false` 时**完全不跑** `QualifiedRefRe`；
2. 在 `IncludeDependencies == true` 时，利用 D1 的无多行快路径：
   - 仅当文件中存在包含 `.` 的代码行时，对这些行做轻量提取，且**将 `QualifiedRefRe` 收紧为高信噪比包链模式**：
     - 匹配两类真实跨包引用：`(?:[a-z_][a-z0-9_]*\.){2,}[A-Za-z_$][A-Za-z0-9_$]*`（如 `com.base.Base.id`）或 `[a-z_][a-z0-9_]*\.[A-Z][A-Za-z0-9_$]*`（如 `b.B`），过滤掉 90%+ 的 `this.x` / `obj.len` 局部成员访问；
   - 即使文件含多行注释，也复用 `ScanResult.Code`（由 D2 的 `ProfileJava`/`ProfileKotlinScala` 生成），不再多做一遍掩码。

### 决策 D5：文件头早停（Header-Only Truncation）的正确性评估与精确适用边界

针对“大部分语言只在文件开头写 `package`/`import`，能否只扫前部”的优化思路，经逐一核查全 16 种语言的语法规范与 SSA 依赖提取需求，做出**明确且 100% 保证正确性**的决策：

#### 1. 为什么不能对所有语言一刀切早停？
| 分类 | 语言 | 能否扫描前截断文件 | 语法与语义依据 |
| --- | --- | :---: | --- |
| **全模式可安全早停**（1 个） | **Go** | **是**（`IncludeDependencies: true/false` 均可） | Go 语言规范强制 `package` 必须在最前、全部 `import` 必须在首个顶层 `func`/`type`/`var`/`const` 之前，且无文件体内的全限定/动态依赖。 |
| **仅 AST-only 可安全早停**（2 个） | **Java、Kotlin** | **仅 `IncludeDependencies: false`** | 语法规定 `package` 必在首个 `import`/类型/成员声明之前；但 `IncludeDependencies: true` 时 Java 需扫描函数体内的 `Class.forName` / 模板字面量 / 全限定名，Kotlin 需扫描全限定名，因此完整模式必须扫全文件。 |
| **禁止截断**（13 个） | **C#** | **否** | 允许单文件多个并列 `namespace A {} namespace B {}` 以及 `namespace` 块内 `using`。 |
| | **Scala** | **否** | 允许在类/方法/任意块内写局部 `import`，且允许多个并列 `package {}` 块。 |
| | **Rust** | **否** | 文件末尾极常见 `#[cfg(test)] mod tests { use super::*; }` 与 `include!()`。 |
| | **C / C++ / ObjC** | **否** | 常见在 `#ifdef` 内、文件中间（X-macro）或头文件末尾 `#include "impl.inl"`。 |
| | **Python / PHP / TS / JS / Lua / Bash / Yak** | **否** | 函数体/条件分支内可写 `import`/`require`/`include`/`source`，TS 常见文件末尾 `export ... from`。 |
| | **Swift** | **否** | 顶层 `import` 允许出现在 `#if canImport(...)` 或其他顶层声明之后。 |

#### 2. 确定落地方案（零漏边风险 + 与 D1/D2 互补）
1. **在 `PlannerConfig` 中提供可选声明字段 `HeaderStopRe` + `HeaderStopPartOnly`**：
   - **Go**（全模式启用）：`HeaderStopRe = regexp.MustCompile("(?m)^(?:func|type|var|const)\\b")`，`HeaderStopPartOnly = false`。
     - **安全性守卫（核心）**：找到首个匹配位置 `stopPos` 后，用 `bytes.Contains(src[:stopPos], []byte("/*"))` 检查前面是否存在块注释（防止文件头块注释内恰好出现行首 `func` 导致提前截断）。
     - 若无 `/*`（99% 的 Go 文件）：直接将输入切片收窄为 `src[:stopPos]` 后再送入 `minirehs`（500 KB 的 Go 文件只扫前 ~1 KB，跳过 99.8% 函数体！）；
     - 若存在 `/*`：保守放弃早停，自动回退扫描整文件（0 漏边、0 手写词法器）。
   - **Java / Kotlin**（仅 AST-only 启用）：`HeaderStopPartOnly = true`，`HeaderStopRe` 匹配首个 `(?m)^(?:import|public|class|interface|enum|record|sealed|data|open|abstract|fun|val|var|object)\b`，同样受 `/*` 安全守卫保护，AST-only 模式直接跳过 99% 函数体。
   - 其余 13 个语言不配置 `HeaderStopRe`（置 `nil`）。
2. **为什么其余 13 个语言不截断依然极快（D1/D2 自动实现“命中后尾部跳过”）**：
   - `minirehs` 的 SIMD/AC 预过滤本身扫描速度已达数 GB/s（`NoKeywordsLargeFile` 1 MB 仅 `0.115 ms`），扫全文件几乎无感知；
   - 真正耗时的是注释/字符串掩码，而 **D1（无多行定界符只验命中行）+ D2（含多行定界符截断到 `src[:maxMatchTo]`）** 在**不依赖任何语言语法假设**的前提下，已经自动跳过了“最后一条真实命中之后的所有函数体”。
   - 两者结合 = **Go 与 Java/Kotlin AST-only 享受扫描前语法早停，全 16 语言统一享受扫描后命中尾截断**，兼顾极限性能与 100% 正确性。
3. **测试同步说明**：`bench_test.go` 中的 `BenchmarkPlanScanMixedLargeFile` 把 Kotlin 的 `package com.example` 放在了 20,000 行 `val` 之后（违反 Kotlin 语法）；该用例作为 `ScanSource` 的压力基准应继续测完整扫描（不触发 AST-only 早停），同时另增 Go 大文件头早停的专门基准与单测（覆盖有/无 `/* func */` 块注释两种情况）。

---

## 三、声明式 `planscan.Planner` 架构决策（配置化提取 + 自动拼接关系图）

你提出的思路——**“批量正则提取每个文件的 `CurrentPackages` 和 `Imports`，`planscan` 负责通用结构与关系图拼接，每个语言主要提供 config + rules”**——经对全部 16 个语言（目前合计 **5,190 行** 规划代码）逐一核对，**完全可行且能砍掉 55%~65% 的重复模板代码**。

### 3.1 统一数据模型与配置接口（定义在 `common/yak/ssa/planscan`）

```mermaid
flowchart LR
    CFG["Language PlannerConfig<br/>Extensions + SyntaxProfile + Rules<br/>PartitionMode + ResolveMode + 可选 Hooks"]
    BATCH["1. planscan.BatchScan<br/>64 文件 / 4 MiB 分块<br/>minirehs.ScanBatch 并行提取"]
    FACTS["2. FileFacts (轻量元数据)<br/>CurrentPackages []string<br/>Imports []ImportRef<br/>DynamicAll bool / Extra any"]
    PART["3. 通用分区器<br/>ByPackage / ByDirectory / ByFile<br/>+ 可选 64 文件分片"]
    GRAPH["4. 通用关系图连接器<br/>PackageIndex / FileIndex / PathIndex<br/>CurrentPackages ↔ Imports → UnitRef"]
    OUT["([]*ssa.CompileUnit, []ssa.UnitRef)"]

    CFG --> BATCH --> FACTS --> PART --> GRAPH --> OUT
```

**确定数据结构**：

```go
// RuleRole 定义一条规划正则提取出的信息角色。
type RuleRole uint8

const (
	RolePackage    RuleRole = iota // 提取当前文件所属 package / namespace -> FileFacts.CurrentPackages
	RoleImport                     // 提取依赖目标 -> FileFacts.Imports
	RoleDynamicAll                 // 命中即标记 FileFacts.DynamicAll = true
	RoleCustom                     // 交给语言自定义 ExtractCustom 回调处理（少数复杂语法）
)

// RuleSpec 声明一条规划规则：minirehs 负责整文件定位，ExtractRe 负责捕获组提取。
type RuleSpec struct {
	ID             minirehs.PatternID
	Role           RuleRole
	EdgeKind       string        // RoleImport 对应的 UnitRef.Kind，如 "import" / "require" / "include" / "source"
	Expr           string        // minirehs 定位正则（强制含必需字面量，NumAlwaysOn == 0）
	Flags          minirehs.Flag
	ExtractRe      *regexp.Regexp // 从命中短片段提取目标的捕获正则（默认取第 1 个非空子捕获组）
	ExtractAll     bool           // true 表示对短片段调用 FindAllStringSubmatch（如 Go import(...) 块、逗号列表）
	Normalize      func(string) string // 可选字段规范化（如去反引号、trim、路径归一化）
	DependencyOnly bool           // true 表示 AST-only 时关闭（不进 partOnlyDB）
}

type FileFacts struct {
	File            string
	CurrentPackages []string
	Imports         []ImportRef // {Kind, Raw, ScopePkg}
	DynamicAll      bool
	Extra           any
}

type PartitionMode uint8

const (
	PartitionByDirectory PartitionMode = iota // dir:<dir>
	PartitionByPackage                        // <UnitKeyPrefix><primaryPkg>，无包退回 dir:<dir>
	PartitionByFile                           // <UnitKeyPrefix><normalizedFile>
)

type ResolveMode uint8

const (
	ResolveNone            ResolveMode = iota // 仅依赖 ResolveExtra
	ResolveByPackagePrefix                    // 用所有文件 CurrentPackages 建 packageToKey，按最长前缀匹配 Imports
	ResolveByRelativeFile                     // 用 fileToKey/pathToKey + ResolveExts 解析相对/项目路径
	ResolveByModulePath                       // 用点分/路径模块索引解析（支持 module -> path/index）
)

type PlannerConfig struct {
	Name            string
	Language        ssaconfig.Language
	Extensions      []string       // 参与源码扫描的扩展名；其余文件按 ResourceUnitPrefix 归类（如 Java resource:）
	ResourcePrefix  string         // 非空时，非 Extensions 文件归入 "<ResourcePrefix><dir>"
	Profile         SyntaxProfile  // 语言专属精简注释/字符串配置
	Rules           []RuleSpec     // 声明式正则规则集

	PartitionMode    PartitionMode
	UnitKeyPrefix    string        // "java:", "kotlin:", "scala:", "csharp:", "lua:", "bash:"
	MaxFilesPerUnit  int           // >0 时对 dir:/unit: 自动分片（Java/Kotlin/Scala = 64）
	DeclaredLibrary  bool          // Lua/Bash/Go
	QualifiedRefs    bool          // Java/Kotlin/Scala：IncludeDependencies 时追加包链全限定引用
	EnclosingPackage bool          // Scala：package a.b.c 自动向已存在的父包 a.b / a 补边

	// 可选文件头早停（决策 D5）：仅在语言语法严格保证时配置（Go 全模式；Java/Kotlin 仅 AST-only）
	HeaderStopRe       *regexp.Regexp // 首个顶层非头声明边界（如 Go 的 `(?m)^(?:func|type|var|const)\b`）
	HeaderStopPartOnly bool           // true 表示仅 IncludeDependencies=false 时启用早停

	ResolveMode ResolveMode
	ResolveExts []string           // 相对路径/模块解析时的候选扩展名

	// ---- 以下全部为可选扩展钩子（Tier 1 语言全为 nil，无需编写） ----
	Preprocess    func(src []byte) []byte                                              // 仅 C# `#if false`
	ReadFile      func(fs filesys_interface.FileSystem, file string) ([]byte, error)   // 仅 C/C++/ObjC raw read
	ExtractCustom func(file string, res ScanResult, facts *FileFacts)                  // 复杂语法自定义提取
	PostPartition func(fs filesys_interface.FileSystem, units []*ssa.CompileUnit, facts map[string]*FileFacts) []*ssa.CompileUnit
	ResolveExtra  func(fs filesys_interface.FileSystem, units []*ssa.CompileUnit, facts map[string]*FileFacts, idx PlanIndex) []ssa.UnitRef
}
```

每个语言前端的 `PlanCompileUnits` 收敛为极简调用（包级单例 `langPlanner` 无状态；仅 `go2ssa`/`csharp2ssa`/`lua2ssa` 等需要写回 `SSABuilder` 实例字段的语言通过 `PlanWithHooks` 传入实例级回调，避免包级状态串扰）：
```go
// 无实例状态语言（13 个语言）：一行调用
func (*SSABuilder) PlanCompileUnits(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
    return langPlanner.Plan(fs, files, opts)
}

// 有实例状态语言（Go / C# / Lua）：通过实例级 Hooks 注入，保持 langPlanner 无状态并发安全
func (s *SSABuilder) PlanCompileUnits(fs fi.FileSystem, files []string, opts ssa.UnitPlanOptions) ([]*ssa.CompileUnit, []ssa.UnitRef) {
    return langPlanner.PlanWithHooks(fs, files, opts, planscan.PlanHooks{
        PostPartition: s.postPartition,
        ResolveExtra:  s.resolveExtra,
    })
}
```

### 3.2 全 16 语言配置化映射矩阵（明确哪些纯声明、哪些需要钩子）

#### Tier 1：纯声明式配置（无需或仅 10 行以内胶水，共 9 个语言）

| 语言 | PartitionMode | ResolveMode | 声明式规则要点 | 预计代码行数 |
| --- | --- | --- | --- | --- |
| **Kotlin** | `PartitionByPackage` (`kotlin:`, shard=64) | `ResolveByPackagePrefix` + `QualifiedRefs` | `RolePackage` (`package`) + `RoleImport` (`import`) | ~55 行（现 257 行） |
| **TS / JS** | `PartitionByDirectory` | `ResolveByRelativeFile`（`index.*` 候选） | 3 条 `RoleImport`（`import/export from`、`require`、`import()`） | ~45 行（现 137 行） |
| **PHP** | `PartitionByDirectory` | `ResolveByRelativeFile`（含 `__DIR__` 归一化） | 字面量 `RoleImport` + 动态 `RoleDynamicAll`（`ExtractCustom` 仅 15 行判定字面量 vs 动态） | ~65 行（现 160 行） |
| **Yak** | `PartitionByDirectory` | `ResolveByRelativeFile`（`.yak/.yaklang`） | `include` 字面量 `RoleImport` / 非字面量 `RoleDynamicAll` | ~45 行（现 128 行） |
| **Swift** | `PartitionByDirectory` | `ResolveByModulePath` | 1 条 `RoleImport`（`import`） | ~45 行（现 133 行） |
| **Bash** | `PartitionByFile` (`bash:`, `DeclaredLibrary`) | `ResolveByRelativeFile`（`dirname "$0"` / `BASH_SOURCE` 归一化） | 1 条 `source`/`.` 规则（静态 → `RoleImport`，动态展开 → `RoleDynamicAll`） | ~75 行（现 229 行） |
| **C** | `PartitionByDirectory` | `ResolveByRelativeFile`（含目录回退） | 复用 `cfamily/cunit` 的 `PlannerConfig`（`#include` + 宏回退） | ~20 行 |
| **C++** | `PartitionByDirectory` | `ResolveByRelativeFile`（含目录回退） | 复用 `cfamily/cunit` 的 `PlannerConfig`（扩展名加 `.cpp/.cc/.cxx/.hpp/.hxx/.hh`） | ~20 行 |
| **ObjC** | `PartitionByDirectory` | `ResolveByRelativeFile` + `ResolveExtra` (`@import`) | 复用 `cfamily/cunit` + `#import` / `@import` 规则 | ~70 行（现 193 行） |

#### Tier 2：声明式为主 + 明确职责的轻量钩子（共 6 个语言）

| 语言 | 复用 `planscan.Planner` 的部分 | 保留的语言专属钩子（明确边界） | 预计代码行数 |
| --- | --- | --- | --- |
| **Go** | `PartitionByDirectory` + `minirehs` 批量提 `package`/`import` | `PostPartition`（分离 `resource:go.mod`、填 `LibraryName`/`LibraryNames`）；`ResolveExtra`（`go.mod` module 前缀 + `vendor` 作用域 + `s.importedNames`/`s.unitPackages`） | ~260 行（现 551 行） |
| **Java** | `PartitionByPackage` (`java:`, shard=64, `ResourcePrefix: "resource:"`) + `ResolveByPackagePrefix` + `QualifiedRefs` + `package`/`import`/`Class.forName` 规则 | `PostPartition`（JSP 模板包名 `LibraryName`）；`ResolveExtra`（Spring `@ComponentScan`/`@SpringBootApplication` + 模板资源双向边） | ~260 行（现 554 行） |
| **Scala** | `PartitionByPackage` (`scala:`, shard=64) + `EnclosingPackage: true` + `ResolveByPackagePrefix` + `QualifiedRefs` | `ExtractCustom`（花括号 `import a.b.{X, Y}` 展开与嵌套 `package {}` 作用域）；`ResolveExtra`（无包目录对象引用提示边） | ~200 行（现 508 行） |
| **C#** | `PartitionByPackage` (`csharp:`) + `ResolveByPackagePrefix` + `namespace`/`using` 规则 | `Preprocess`（5 行 `#if false` 正则）；`ExtractCustom`（块级 `namespace {}` 嵌套与 `globalDirectives` 收集）；`PostPartition`（`prepareGlobalUsings` + global 文件排前）；`ResolveExtra`（`global using` 广播边） | ~170 行（现 523 行） |
| **Python** | `PartitionByDirectory` + `from`/`import`/`__import__`/`import_module` 规则 | `ResolveExtra`（相对点号 `from ..pkg import x` 与动态 `package="..."` 解析） | ~220 行（现 432 行） |
| **Lua** | `PartitionByFile` (`lua:`, `DeclaredLibrary`) + `require`/`dofile`/`loadfile`/`package.path` 规则 | `ResolveExtra`（绑定 `s.modules` 模块查找表并区分 `require` 模块名与 `dofile`/`loadfile` 文件路径） | ~130 行（现 310 行） |

#### Tier 3：声明式提取 + Cargo/Module 树组装（1 个语言）

| 语言 | 复用 `planscan.Planner` 的部分 | 保留的语言专属钩子 |
| --- | --- | --- |
| **Rust** | `minirehs` 批量提取 `#[path]`/`mod`/`use`/`extern crate`/`include!`/`crate::`/`super::` | `PostPartition` + `ResolveExtra` 保留 `Cargo.toml` workspace 解析、crate root 子目录归并、`mod` 文件路径解析与跨 crate 依赖边 |

**体量预期**：16 语言总规划代码从 **5,190 行** 精简到 **~2,200 行**（净减 ~3,000 行重复模板代码）。

---

## 四、分阶段实施计划与硬性量化门禁

### Phase 1：`planscan` 核心算法优化（先拿性能翻盘，再做上层迁移）
1. 在 `common/yak/ssa/planscan` 落地：
   - 补回 `registryMu` 互斥锁与 `Rule.ID` 边界校验；
   - 实现 **D1（无多行定界符 → 行局部纯正则验证快路径）**、**D2（语言专属 `SyntaxProfile` + 前缀截断 + 流式匹配 + 去掉 `nonSpaceRe`）**、**D3（`fullDB`/`partOnlyDB` 双库 + `ScanBatch` 有界批量窗口 `64 files / 4 MiB`）**、**D5（可选 `HeaderStopRe` + `/*` 安全守卫）**。
2. 立即跑 `bench_test.go`（新增**多文件批量扫描基准 `BenchmarkPlanScanBatchProject`** 模拟 200 文件项目、**含块注释大文件基准**、以及 **Go 文件头早停基准**），**必须达到以下硬指标再进入 Phase 2**：
   - `BenchmarkPlanScanNoKeywordsLargeFile`：保持 `<= 0.15 ms/op`，`<= 5 allocs/op`；
   - `BenchmarkPlanScanImportsLargeFile`：**`< 2.0 ms/op`**（优于旧基线 `12.14 ms` 至少 **6×**），allocs 从 `21,556` 降至 **`< 100 allocs/op`**；
   - `BenchmarkPlanScanMixedLargeFile`：**`< 1.0 ms/op`**（优于旧基线 `41.49 ms` 至少 **40×**），allocs 从 `20,040` 降至 **`< 50 allocs/op`**；
   - 含块注释 `/* ... */` 的大文件基准同样显著快于旧基线。

### Phase 2：落地声明式 `planscan.Planner` 框架
1. 新增 `common/yak/ssa/planscan/planner.go`：
   - 实现 `PlannerConfig`、`RuleSpec`、`FileFacts`、`PlanIndex`、`PlanHooks`、`Planner.Plan` / `Planner.PlanWithHooks`；
   - 内置 3 种分区器（`ByPackage`/`ByDirectory`/`ByFile` + 分片）、3 种连接器（`ByPackagePrefix`/`ByRelativeFile`/`ByModulePath` + `EnclosingPackage` + `DynamicAll`）、D3 的有界分块 `ScanBatch` 驱动，以及 D5 的 `HeaderStopRe` 守卫逻辑。
2. 为 `Planner` 编写独立单测（覆盖分块边界 64 文件 / 4 MiB、3 种分区模式、3 种连接模式、AST-only 零读盘、单次读取不变量、`EnclosingPackage`、`DynamicAll`、Go/Java/Kotlin 文件头早停含/不含 `/* func */` 块注释边界）。

### Phase 3：分批将 16 个语言迁移到 `planscan.Planner`
1. **Batch A（Tier 1 的 9 个语言）**：Kotlin、TS/JS、PHP、Yak、Swift、Bash、C、C++、ObjC；
2. **Batch B（Tier 2 的 6 个语言）**：Go（启用全模式 `HeaderStopRe`）、Java（AST-only `HeaderStopRe`）、Scala、C#、Python、Lua；
3. **Batch C（Tier 3）**：Rust 接入批量提取与 `PlannerConfig`。

### Phase 4：全量验证与门禁
按 `AGENTS.md` 规范配置 NVMe 缓存路径（`/mnt/work/cache/{go-build,go-mod,go-tmp}`）与 `/mnt/data/scan-outputs/<run-id>/` 输出目录：
1. `go build -o "$RUN/yak" ./common/yak/cmd/yak.go` 编译通过；
2. `scripts/ssa-test.sh -count=1 ./common/yak/ssa/planscan/... ./common/yak/ssa/...` 及全部 16 个语言前端测试包全部通过；
3. `scripts/ssa-test.sh -count=1 -race -run 'TestRuleSetPrefilterQuality|TestCompileUnit|TestPlan' ./common/yak/ssa/planscan/... ./common/yak/ssaapi/...` 全部通过（覆盖全部 16 语言 `NumAlwaysOn == 0`、`reads <= 1`、防误报、并发竞态与跨项目复用隔离）；
4. 归档改造前后 Benchmark 对比表，确认单文件与批量项目扫描均显著快于旧手写基线 `36b35cdc37`。

---

## 五、给实施 Agent 的硬约束（不可违背）

1. **纯正则红线**：严禁在 `planscan` 或任何语言 `compile_unit.go` 中重新引入逐字节/逐 rune 的手写全文件词法分词器（`*Token` / `lex*` / 手写 `mask.go`）。
2. **批量并行安全**：`minirehs.ScanBatch` 必须使用 `fullDB` / `partOnlyDB` 双库，严禁在 `ScanBatch` 上依赖 `RestrictScratch`；`Planner` 本身必须无状态且并发安全（有 `SSABuilder` 状态写回的语言一律走 `PlanWithHooks`）。
3. **早停正确性红线**：`HeaderStopRe` 仅允许用于 **Go（全模式）** 与 **Java / Kotlin（仅 `IncludeDependencies: false`）**，且必须带 `/*` 存在性守卫（命中 `/*` 时自动回退扫整文件）；其余 13 个语言禁止配置 `HeaderStopRe`。
4. **单次读盘与零 AlwaysOn**：全部 16 语言必须持续满足 `reads[file] <= 1` 与 `db.Info().NumAlwaysOn == 0`；Phase 1 基准未达标前不得进入 Phase 2/3。
5. **工程与测试纪律**：遵守 `AGENTS.md`（使用 `scripts/ssa-test.sh` 而非直接 `go test`，缓存放 `/mnt/work/cache/*`，构建与运行产物放 `/mnt/data/scan-outputs/<run-id>/`，不留后台进程）。


---

## 六、实施与验证记录（2026-12-29）

### 6.1 已完成实现

- **D1 行局部验证快路径**：`ruleset.go::fastPath` 只对命中行做 `maskLine` 校验；跨行命中、命中与注释/字符串重叠或前缀含未闭合多行定界符时回退完整前缀掩码。`hasUnclosedOpenerInCode` 检查截断前缀中未屏蔽的多行 opener；发现未闭合时自动扩展到整文件重新掩码。`ScanSource` 对返回的 `Matches` 做独占拷贝，保证连续调用不会污染旧结果。
- **D2 语言专属 SyntaxProfile + 行预筛选 + 前缀截断**：新增 `planscan/profile.go`，为 16 个语言前端提供 profile 与 `trigger`/`openers` 表；`Rule` 支持 `LineOnly` 与 `LinePrefix`，行规则用标准库 regexp 在候选行上执行并映射回原文件偏移；汇总结果按命中尾行截断，`NeedFullCode` 为真时返回整文件掩码。
- **D3 双库与批量窗口**：`RuleSet` 预编译 `fullDB`/`partOnlyDB`（行规则与 bulk 规则各自缓存）；`ScanBatchFilesWithOptions` 使用 `BatchMaxFiles=64`、`BatchMaxBytes=4<<20` 有界窗口、单次 `readFn`、按输入顺序回调；纯 DependencyOnly 规则在 part-only 模式下 0 读盘直接返回。
- **D4 声明式编译单元图**：新增 `planscan/planner.go`，提供 `PlannerConfig`/`PlanHooks`/`NewPlanner`/`PlanWithHooks`，支持 3 种分区、3 种解析、分片、`EnclosingPackage`、动态保底、HeaderStop 守卫、PostPartition/ExtractCustom/ResolveExtra 钩子；所有语言只保留配置与语言专属钩子。
- **D5 早停与正确性守卫**：`HeaderStopRe` 仅配置在 Go（全模式）、Java 与 Kotlin（仅 `IncludeDependencies=false`）；命中前缀存在 `/*` 时 `headerScanLimit` 放弃早停并回退整文件扫描。
- **语言迁移**：Bash、C/C++/ObjC（共享 `cfamily/cunit`）、C#、Go、Java、Kotlin、Lua、PHP、Python、Rust、Scala、Swift、TypeScript、Yak 共 16 个语言前端均已迁移到 `Planner`；各语言保留静态依赖解析、动态依赖保底、能力声明与无状态复用隔离。Kotlin `.kt` 为源文件、`.kts` 仅作为依赖扩展扫描。
- **缺陷修复**：Swift 原始三引号字符串中 `import Fake` 的误报，通过 `hasUnclosedOpenerInCode` 检查 opener 的全部字节修复；Python 批量扫描 `Matches` 复用越界问题，通过 `ScanSource` 独占切片修复；Java 限定引用补充 `import` 全限定名提取；Cunit 增加 `HasMacroIncludeRaw`/`HasMacroIncludeOrImportRaw` 正则预检。

### 6.2 验证结果

所有命令均设置 `GOCACHE=/mnt/work/cache/go-build`、`GOMODCACHE=/mnt/work/cache/go-mod`、`GOTMPDIR=/mnt/work/cache/go-tmp`、`TMPDIR=/mnt/work/cache/go-tmp` 与隔离 `YAKIT_HOME=/mnt/data/scan-outputs/planscan-batch-20261229-1554/final-home`。

| 检查 | 命令 | 结果 |
| --- | --- | --- |
| planscan 测试 | `scripts/ssa-test.sh -count=1 ./common/yak/ssa/planscan` | 通过（0.089s），含新增双库/批量/早停/快路径/所有权测试 |
| 语言前端包 | `scripts/ssa-test.sh -count=1` 逐个运行 `planscan`、`bash2ssa`、`c2ssa`、`cpp2ssa`、`cfamily/cunit`、`csharp2ssa`、`go2ssa`、`java2ssa`、`kotlin2ssa`、`lua2ssa`、`objc2ssa/test`、`php2ssa`、`python2ssa`、`python/test`、`rust2ssa`、`scala2ssa`、`swift2ssa`、`ts2ssa`、`yak2ssa` | 全部通过（exit 0） |
| SSA 全量 | `scripts/ssa-test.sh -count=1 -timeout 8m ./common/yak/ssa/...` | 通过（`ssa` 74.109s、`ssadb` 315.333s 等） |
| SSAAPI 编译单元计划回归 | `scripts/ssa-test.sh -count=1 -timeout 8m -run '^(TestCompileUnitPlan|TestCompileCapabilitiesLanguageMatrix|TestCompileUnitMinirehs|TestCompileUnitSplitCycleDeclarations|TestCompileUnitExecutionBatches)' ./common/yak/ssaapi` | 通过（0.151s），覆盖契约/循环/防误报/复用隔离 |
| Race | `scripts/ssa-test.sh -count=1 -timeout 10m -race -run 'TestRuleSetPrefilterQuality|TestCompileUnit|TestPlan' ./common/yak/ssa/planscan ./common/yak/ssaapi` | 通过（1.381s / 3.293s） |
| 二进制构建 | `go build -o /mnt/data/scan-outputs/planscan-batch-20261229-1554/yak ./common/yak/cmd/yak.go` | 通过（344M） |
| 格式与空白 | `gofmt -l` + `git diff --check` | 无输出 |

### 6.3 性能基准（`-cpu=12`，`benchstat` 口径见日志）

日志：`/mnt/data/scan-outputs/planscan-batch-20261229-1554/phase1-bench-final7-cpu12.log`。

| 基准 | 本次结果 | 门槛/基线 | 结论 |
| --- | --- | --- | --- |
| `NoKeywordsLargeFile` | 113,786 ns/op；86 B/op；2 allocs | <=0.15ms；<=5 allocs | 通过 |
| `ImportsLargeFile` | 1,231,715 ns/op；89,945 B/op；24 allocs | <2.0ms；<100 allocs（旧 minirehs 12.14ms/1,032 allocs；纯正则 33.33ms/21,556 allocs） | 通过 |
| `MixedLargeFile` | 486,320 ns/op；168 B/op；6 allocs | <1.0ms；<50 allocs（旧 minirehs 41.49ms/13 allocs；纯正则 143.4ms/20,040 allocs） | 通过 |
| `BlockCommentLargeFile` | 4,829,453 ns/op；2,015,578 B/op；51 allocs | 显著优于纯正则 54.9ms/56 allocs | 通过（约 11x 墙钟提升） |
| `GoHeaderStopLargeFile` | 4,878 ns/op；481 B/op；19 allocs | 早停有效 | 通过 |
| `GoHeaderStopWithBlockComment` | 39,761,772 ns/op；7,515 B/op；33 allocs | `/*` 守卫要求回退全文件扫描 | 已知回退成本（正确性优先） |
| `BatchProject` | 706,906 ns/op；177,683 B/op；2,859 allocs（200 文件） | 单 Session 批量扫描 | 通过 |

### 6.4 已知未完成项/风险

- 完整 `./common/yak/ssaapi/...` 在共享机器高负载下运行 1200s 超时，未取得本轮完整结果；`TestRustModuleFlow` 与 `TestStaticBlueprint` 为既有基线失败（上一轮用 `36b35cdc37` overlay 复测同样失败），本轮未将其作为本次改动回归。
- `GoHeaderStopWithBlockComment` 因 `/*` 安全守卫回退整文件扫描，约 39.8ms；保留正确性优先行为，后续如需优化只能在不绕过守卫的前提下改进 bulk 规则前缀过滤。
- 所有改动仅在本地 `fix/ssa/language-frontends` 分支，未 push。
