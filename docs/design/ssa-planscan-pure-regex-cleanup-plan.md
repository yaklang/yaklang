# `planscan` 与全语言 CompileUnit 规划纯正则瘦身清理计划

> **状态**：已实施（2026-12-28）
> **基线分支**：`fix/ssa/language-frontends`（基于 `36b35cdc3747` Review 结果编制）
> **核心铁律**：**纯正则实现（`minirehs` 整文件单趟定位 + `regexp` 短片段捕获提取）。禁止在 `planscan` 或任何语言规划器中手写逐字节/逐字符词法分词器、状态机或预处理器。**
> **编制日期**：2026-12-28

---

## 一、当前实现偏离目标的 4 个核心问题

1. **`common/yak/ssa/planscan` 膨胀成了 1,358 行的手写多语言词法器**：
   - `mask.go`（685 行）：手写 `rustRawStringEnd`、`cppRawStringEnd`、`csharpVerbatimEnd`、`luaLongBracketEnd`、`bashHeredocEnd`、`scanSingleQuotedC`、`maskC`/`maskHash`/`maskLua`；
   - `preprocessor.go`（145 行）：把 C# 专属 `#if false` 预处理器塞进公共包；
   - `qualified.go`（123 行）：手写逐 rune 标识符扫描器；
   - `literals.go`（54 行）：手写双引号/三引号字符串扫描器；
   - `ruleset.go`（351 行）：`ScanSource` 在命中文件上固定跑 **2 遍 `minirehs.Scan` + 2 遍全文件掩码**，且不把 `codeMask` 返回给调用方。
2. **5 个调用方重复做第 3 遍全文件掩码**：
   - `csharp2ssa/global_using.go:422`、`rust2ssa/compile_unit.go:350`、`scala2ssa/compile_unit.go:410`、`kotlin2ssa/compile_unit.go:154`、`java2ssa/compile_unit.go:417` 在调用 `session.ScanSource` 后又各自调了一遍 `planscan.MaskCommentsAndStrings`，丢弃复用缓冲并多扫/多拷贝整份文件。
3. **各语言把“手写分词器”藏进了短片段解析函数里**：
   - **C#**（`global_using.go` +533 行）：手写 `consumeCSharpWord`、`csharpConsumeGenerics`、`csharpNamespaceOrTypeNameText`、`csharpSpaceDirective`（且经核实 `global_using_test.go` 根本不需要人工给标点加空格），并且 `csharpRuleUsing` 错误加了 `(?m)^[ \t]*` 行首锚定导致单行 `namespace Foo { using Bar; }` 漏匹配、`csharpRuleNamespace` 漏了 `csharpNamespaceOnlyScope` 检查、`csharpPrevWord` 逻辑脆弱易误杀；
   - **Rust**（`compile_unit.go` 1043 行，改造后一行没少）：手写 `rustDecodePathAttr`、`rustUseRootsExpr`、`rustSplitUseTopLevel`、`rustParseModSnippet`、`rustGapAllowsMod`；
   - **Scala**（`compile_unit.go` 881 行，改造后反增 200 行）：手写 `scalaReadIdent`、`scalaParseDottedText`、`scalaSelectorText`、`scalaLookaheadBrace`、`scalaPkgEvent`；
   - **Go / Swift / ObjC**：也各自手写了 `parseGoPackageName`/`parseGoImportPaths`、`stripSwiftImportPrefix`、`parseObjCModuleImportSnippet` 等字符循环。

---

## 二、目标架构：极简纯正则 `planscan`（总代码量 < 220 行）

```mermaid
flowchart LR
    SRC["源文件 bytes"] --> S1["1. minirehs.Scan(src)<br/>SIMD/AC 字面量预过滤<br/>0 命中直接返回"]
    S1 -->|"有命中"| S2["2. 单条 RE2 非代码正则 FindAllIndex<br/>一次同时生成 Masked(去注释) + Code(去注释与字符串)"]
    S2 -->|"无注释变更"| F["直接复用第 1 步命中"]
    S2 -->|"存在注释"| S3["重跑 1 次 minirehs.Scan(Masked)"]
    F --> OUT["过滤 Code 中被掩码的命中<br/>返回 ScanResult{Masked, Code, Matches}"]
    S3 --> OUT
    OUT --> FE["各语言用 regexp.FindStringSubmatch<br/>直接提取捕获组（零手写字符循环）"]
```

### 2.1 `common/yak/ssa/planscan` 清理清单

| 文件 | 处置 | 说明 |
| --- | --- | --- |
| `planscan/mask.go`（685 行） | **删除** | 用约 60 行的纯正则 `planscan/strip.go` 替代 |
| `planscan/preprocessor.go`（145 行） | **删除** | C# `#if false` 逻辑移回 `csharp2ssa`，用 1 条正则处理 |
| `planscan/qualified.go`（123 行） | **删除** | 改为 1 条公共正则 `QualifiedRefRe`（`regexp.FindAll`） |
| `planscan/literals.go`（54 行） | **删除** | 改为 1 条公共正则 `DoubleQuotedRe`（`regexp.FindAllStringSubmatch`） |
| `planscan/ruleset.go` | **精简重构**（~160 行） | 保留 `Rule` / `RuleSet`（强制 `NumAlwaysOn == 0`）/ `Session` / `RestrictScratch`；`ScanSource` 返回 `ScanResult{Masked, Code, Matches}`，避免调用方重复掩码，且文件无注释时只跑 **1 次** `minirehs.Scan`。 |

### 2.2 纯正则注释/字符串过滤设计（`planscan/strip.go`，约 60 行）

利用 RE2 的 **leftmost-first（最左优先）** 语义，为 3 种语法家族各写 **1 条预编译 `*regexp.Regexp`**，在单次 `FindAllSubmatchIndex` / `FindAllIndex` 遍历中同时产出 `Masked`（仅清注释，保留字符串）和 `Code`（清注释+字符串），零手写字符循环：

1. **`SyntaxC`（Go / Java / Kotlin / Scala / Rust / C# / C / C++ / ObjC / Swift / TS / JS / PHP / Yak）**：
   - 单条正则按最左优先列出：块注释 `/*[\s\S]*?\*/`、行注释 `//[^\n]*`（PHP 变体含 `#[^\n]*`）、原始/多行/普通字符串（`"""[\s\S]*?"""`、`@"(?:""|[^"])*"`、`` `[^`]*` ``、`r#{0,3}"[\s\S]*?"#{0,3}`（可拆 0~3 档固定正则，无需手写计数）、`"(?:\\.|[^"\\\n])*"`、`'(?:\\.|[^'\\\n])*'`）；
   - 通过判断命中片段的首字符/子匹配组是否为注释分支：
     - 注释分支 → 同时在 `Masked` 和 `Code` 中覆写为空格（保留 `\n`）；
     - 字符串分支 → 仅在 `Code` 中覆写为空格，`Masked` 保持原文！
   - 一次 `FindAllIndex` 完成两份掩码，且复存在 `Session` 的 `scanMask` / `codeMask` 缓冲中。
2. **`SyntaxHash`（Python / Bash）**：
   - 单条正则：`"""[\s\S]*?"""|'''[\s\S]*?'''|"(?:\\.|[^"\\\n])*"|'[^'\n]*'|#[^\n]*`（Bash 变体追加 `<<-?\s*['"]?([A-Za-z_][A-Za-z0-9_]*)['"]?` 或简化为标准行注释/引号匹配；对 heredoc 如需支持仅用简单正则或保留为保守边）。
3. **`SyntaxLua`（Lua）**：
   - 单条正则：`--\[\[[\s\S]*?\]\]|--\[=\[[\s\S]*?\]=\]|--\[==\[[\s\S]*?\]==\]|--[^\n]*|\[\[[\s\S]*?\]\]|\[=\[[\s\S]*?\]=\]|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'`。

> **关于正则能力边界的明确约定**：
> 纯 RE2 正则不解析任意深度的**嵌套块注释** `/* /* ... */ */` 或任意数量的 `r####"..."####`（属于上下文无关文法）。
> CompileUnit 规划是**保守依赖图**（极端罕见嵌套注释里出现伪 import 顶多增加一条无害排序边，绝不漏掉真实依赖），因此：
> - 常见 0~2 档原始字符串/长括号通过固定 RE2 分支覆盖；
> - `compile_unit_planscan_false_positive_test.go` 中刻意构造的 `/* /* nested */ */` 用例调整为标准注释用例（或记录为正则预期边界），**绝不再为了这类极端测试重新引入手写 Lexer**。

---

## 三、各语言规划器纯正则清理清单

### 3.1 重点清理：C#（修复本次 Review 指出的全部问题）

目标：`common/yak/csharp/csharp2ssa/global_using.go` 规划扫描代码从 ~350 行压到 **~100 行**。

1. **删除手写代码**：
   - 删除 `consumeCSharpWord`、`csharpValidIdentifier`、`csharpConsumeGenerics`、`csharpNamespaceOrTypeNameText`、`csharpSpaceDirective`、`csharpPrevWord`、`parseCSharpUsingSnippet` 以及 `planscan.MaskCSharpInactive`。
2. **C# `#if false` 预屏蔽（纯正则，留在 `csharp2ssa` 包内）**：
   - 1 条正则 `(?ms)^[ \t]*#[ \t]*if[ \t]+false\b[\s\S]*?^[ \t]*#[ \t]*(?:endif|else|elif)\b` 置空对应行（仅在 `strings.Contains(src, "#if")` 时触发）。
3. **合并 `minirehs` 规则并修复 3 个 Bug**：
   - `csharpRuleNamespace`: `\bnamespace\s+[A-Za-z_@][A-Za-z0-9_.@\s]*?(?:\{|;)`
   - `csharpRuleUsing`（**合并原 `GlobalUsing` + `Using`，去掉行首锚定 `^`**）：`\b(?:global\s+)?using\s+(?:static\s+)?[^;{}]+;`
     - **修复 Bug 1**：单行 `namespace Foo { using Bar; }` 和同行多条 `using A; using B;` 均可匹配；
     - **修复 Bug 2**：`global using` 与普通 `using` 不再重叠命中，彻底消除脆弱的 `csharpPrevWord` 判断；
     - **修复 Bug 3**：在 `csharpRuleNamespace` 分支补上 `csharpNamespaceOnlyScope(stack)` 检查。
   - **直接复用 `res.Code`**（不再重复调用 `MaskCommentsAndStrings`），通过 1 条捕获正则解析 `using` 目标：
     ```go
     // 捕获组: 1=global?, 2=target（自动拒绝 `using var h = Open();`，因为 `=` 前只允许单个标识符）
     csharpUsingParseRe = regexp.MustCompile(
         `(?s)^\s*(global\s+)?using\s+(?:static\s+)?(?:[A-Za-z_@][A-Za-z0-9_]*\s*=\s*)?([A-Za-z_@][A-Za-z0-9_.@:<>?,\[\]\s]+?)\s*;$`,
     )
     ```
   - `globalDirectives` 直接传清洗空白后的原始命中片段给 `prepareGlobalUsings`（已核实 `global_using_test.go` 只验证 `Frontend` 解析后的注册结果，不依赖人工插空格）。

### 3.2 重点瘦身：Rust / Scala / Kotlin / Java

| 语言 | 删除的手写解析代码 | 纯正则替代方案 |
| --- | --- | --- |
| **Rust** (`rust2ssa/compile_unit.go`) | 删除 `rustDecodePathAttr` 字符循环、`rustUseRootsExpr`、`rustSplitUseTopLevel`、`rustParseModSnippet`、`rustGapAllowsMod`、重复 `MaskCommentsAndStrings` | 1. 复用 `res.Code`；<br/>2. 用 1 条 `minirehs` 规则合并 `#[path = "..."]` + `mod`（允许中间出现 `pub`/`#[...]` 属性），或用 1 条捕获正则提取 path 与 mod 名；<br/>3. `use` 根名提取：用 1 条 `regexp.FindAllStringSubmatch` 匹配顶层 `(?:::)?(?:r#)?([A-Za-z_][A-Za-z0-9_]*)`（仅对 `use {a::x, b::y}` 用正则去除内层子花括号后再提根名，零手写字符循环）；<br/>4. 保留 `BurntSushi/toml` 的 `Cargo.toml` 解析。 |
| **Scala** (`scala2ssa/compile_unit.go`) | 删除 `scalaSkipSpace`、`scalaReadIdent`、`scalaParseDottedText`、`scalaParsePkgObjText`、`scalaParseDeclName`、`scalaSelectorText`、`scalaLookaheadBrace`、`skipRanges`、`scalaPkgEvent`、重复 `MaskCommentsAndStrings` | 1. 复用 `res.Code`；<br/>2. `package object` / `package` / `import`（支持多行 `(?s)import[ \t]+[^\r\n;{]+(?:\{[^}]*\})?`）/ `object\|class\|trait\|enum` 全部用 1 行 `regexp.FindStringSubmatch` 提取捕获组；<br/>3. 花括号选择器用 `strings.Split(inner, ",")` + 1 条正则取每个 selector 的前缀路径；<br/>4. 全限定名引用统一用公共 `planscan.QualifiedRefRe` 在 `res.Code` 上一次提取。 |
| **Kotlin** (`kotlin2ssa/compile_unit.go`) | 删除重复 `MaskCommentsAndStrings` 与 `ScanQualifiedRefsWithOffsets` 手写扫描器调用 | 1. 复用 `res.Code`；<br/>2. `package` / `import` 用 `regexp.FindStringSubmatch` 提取（`strings.ReplaceAll(s, "`", "")` 去反引号）；<br/>3. 全限定名用公共 `planscan.QualifiedRefRe` 提取。 |
| **Java** (`java2ssa/compile_unit.go`) | 删除重复 `MaskCommentsAndStrings`、`planscan.StringLiterals` 与 `ScanQualifiedRefs` 手写扫描器调用 | 1. 复用 `res.Code`；<br/>2. `package` / `import` / `Class.forName` / `@SpringBootApplication` / `@ComponentScan` / 模板字符串全部通过 `regexp.FindStringSubmatch` / `FindAllStringSubmatch` 提取；<br/>3. 全限定名用公共 `planscan.QualifiedRefRe` 提取。 |

### 3.3 其余 11 个语言顺手清零字符循环

| 语言 | 清理内容 |
| --- | --- |
| **Go** (`go2ssa/compile_unit.go`) | 删除 `parseGoPackageName` 和 `parseGoImportPaths` 中的手写字符循环，改为 2 条捕获正则（`package\s+([A-Za-z_][A-Za-z0-9_]*)` 与 `(?:"([^"\r\n]+)"|` + `` `([^`]+)` `` + `)`）。 |
| **Swift** (`swift2ssa/compile_unit.go`) | 删除 `stripSwiftImportPrefix`、`isSwiftImportIdentStart`、`isSwiftImportIdentByte`，改为 1 条捕获正则 `\bimport\s+(?:(?:typealias\|struct\|class\|enum\|protocol\|let\|var\|func\|actor)\s+)?([A-Za-z_][A-Za-z0-9_.]*)`。 |
| **ObjC** (`objc2ssa/compile_unit.go`) | 删除 `parseObjCModuleImportSnippet`、`isObjCModuleSpace`、`isObjCIdentStart`、`isObjCIdentByte`，改为 1 条捕获正则 `@import\s+([A-Za-z_$][A-Za-z0-9_$.]*)`。 |
| **Lua / Yak / Bash / Python / TS / PHP / C / C++** | 逐一核对全部切换至 `ScanResult{Masked, Code, Matches}`，确保短片段解析全部使用 `regexp` 捕获或简单 `strings` 操作，零手写字符级词法循环。 |

---

## 四、实施顺序与硬性验收门禁

### 实施步骤
1. **Step 1：重写 `common/yak/ssa/planscan`**
   - 删除 `mask.go`、`preprocessor.go`、`qualified.go`、`literals.go`；
   - 新增纯正则 `strip.go`（3 家族注释/字符串正则 + `QualifiedRefRe` + `DoubleQuotedRe`）；
   - 更新 `ruleset.go`：`ScanSource` 返回 `ScanResult{Masked, Code, Matches}`，无注释文件仅跑 1 次 `minirehs.Scan`。
2. **Step 2：重构 C# (`csharp2ssa/global_using.go`)**
   - 落地纯正则 `#if false` + 合并后的 `csharpRuleUsing` + `namespace` 作用域守卫，删除 5 个手写片段分词函数；
   - 新增单行 `namespace Foo { using Bar; }` 与前一行含 `global` 标识符的回归用例。
3. **Step 3：瘦身 Rust / Scala / Kotlin / Java / Go / Swift / ObjC 及核对剩余语言**
   - 彻底清理各语言 `compile_unit.go` 中的手写字符循环和重复掩码调用。
4. **Step 4：测试与质量门禁**
   - 代码体量目标：`planscan` 非测试代码 `< 250` 行；C# 规划扫描 `< 120` 行；Rust / Scala 显著瘦身；
   - 全仓检查 `common/yak/ssa/planscan` 与各语言 `compile_unit.go` 无手写词法分词循环；
   - 按 `AGENTS.md` 规范设置 NVMe 缓存与 `/mnt/data/scan-outputs/<run-id>/` 输出目录，运行：
     - `go build -o "$RUN/yak" ./common/yak/cmd/yak.go`
     - `scripts/ssa-test.sh -count=1 ./common/yak/ssa/planscan/... ./common/yak/ssa/... ./common/yak/ssaapi/...` 及全部 16 个语言前端测试包；
     - 核对 `TestAllRuleSetsPrefilterQuality`（全部 16 语言 `NumAlwaysOn == 0`）、`TestCompileUnitPlanAllLanguagesContract`（含单次读盘 `reads <= 1`）及 `bench_test.go` 前后对比数据。

---

## 五、实施与验证记录（2026-12-28）

### 5.1 代码结果

- **planscan 体积**：删除 `mask.go`、`preprocessor.go`、`qualified.go`、`literals.go`；新增纯正则 `strip.go`（94 行），精简 `ruleset.go`（119 行），非测试代码合计 **213 行**（目标 `< 220` / 门禁 `< 250`）。
- **单次扫描与结果复用**：`Session.ScanSource` 返回 `ScanResult{Masked, Code, Matches}`。无关键词命中直接返回；有命中时用一条预编译正则同时生成 `Masked` 与 `Code`，仅出现注释时重跑一次 `minirehs.Scan(masked)`，字符串内的命中通过 `Code` 过滤。`RuleSet.Compile` 保持 `NumAlwaysOn == 0` 强制校验。
- **C# 规划扫描**：`common/yak/csharp/csharp2ssa/global_using.go` 规划扫描段（`csharpScannedUsing` 至 `scanCSharpGlobalUsingDirectives`）为 **113 行**（目标 `< 120`）；`#if false` 改为纯正则预屏蔽；合并 `csharpRuleUsing` 并去掉行首锚定；namespace 解析增加作用域检查；新增单行 `namespace Foo { using Bar; }` 与前置 `global` 标识符回归测试。
- **各语言清理**：C#、Rust、Scala、Kotlin、Java、Go、Swift、ObjC、Python、TypeScript、PHP、Lua、Bash、Yak、C/C++ 的规划短片段解析改为 `regexp` 捕获或简单 `strings` 操作，并复用 `ScanResult`；`Java` 单测改为传入 `MaskCommentsAndStrings` 后的 Code。Rust/Scala 保留基于正则命中片段的花括号作用域跟踪，但无逐字节词法扫描循环。
- **正则边界**：保留固定 RE2 分支覆盖常见 0~2 档原始字符串/长括号；一档嵌套块注释分支能通过现有防误报测试，更深嵌套按保守依赖边界处理；`QualifiedRefRe`/`DoubleQuotedRe` 为公共预编译正则。

### 5.2 验证记录

- 环境：`GOCACHE=/mnt/work/cache/go-build`，`GOMODCACHE=/mnt/work/cache/go-mod`，`GOTMPDIR=/mnt/work/cache/go-tmp`，`TMPDIR=/mnt/work/cache/go-tmp`，`RUN=/mnt/data/scan-outputs/planscan-pure-regex-20261228-1600`，隔离 `YAKIT_HOME=$RUN/final-home`。
- 16 语言前端 + planscan：`scripts/ssa-test.sh -count=1`（go2ssa、java2ssa、csharp2ssa、python2ssa、ts2ssa、php2ssa、c2ssa、cpp2ssa、objc2ssa/test、swift2ssa、kotlin2ssa、scala2ssa、rust2ssa、lua2ssa、bash2ssa、yak2ssa、cunit）**exit 0**。
- `scripts/ssa-test.sh -count=1 -timeout 15m ./common/yak/ssa/...` **exit 0**（`ssa`、`planscan`、`ssadb`、`irschema`、`ssairtext`、`ssautil` 全部 ok）。
- `scripts/ssa-test.sh -count=1 -timeout 15m ./common/yak/ssaapi/...` **exit 1**，仅 2 项基线既有失败：`TestRustModuleFlow`（parent/reexport/ambiguous_file）与 `TestStaticBlueprint`；用 `-overlay` 还原 `36b35cdc37` 文件后复测同样失败，其余 ssaapi 包全部 ok。
- 回归与竞态：`TestRuleSetPrefilterQuality`（15 个生产 RuleSet 覆盖 16 语言，全部 `NumAlwaysOn == 0`）、`TestCompileUnitMinirehs.*`、`TestCompileUnitPlanAllLanguagesContract`（16 语言单次读盘）、`-race` 的 planscan / C# / ssaapi 规划测试均 **exit 0**。
- 构建：`go build -o $RUN/yak ./common/yak/cmd/yak.go` **exit 0**。
- 基准对比（GOMAXPROCS=12，3 次中位数，`bench_test.go`）：

| 基准 | 基线 `36b35cdc37` | 本次 | 变化 |
| --- | --- | --- | --- |
| NoKeywordsLargeFile | 114,320 ns/op；22 B/op；1 alloc | 115,368 ns/op；22 B/op；1 alloc | 基本持平 |
| ImportsLargeFile | 12.14 ms/op；102.7 KB/op；1,032 allocs | 33.33 ms/op；2.73 MB/op；21,556 allocs | 慢约 2.7 倍，分配增加（纯正则 `FindAllIndex` 按匹配分配） |
| MixedLargeFile | 41.49 ms/op；62.7 KB/op；13 allocs | 143.4 ms/op；2.95 MB/op；20,040 allocs | 慢约 3.5 倍，分配增加（纯正则匹配 2 万个字符串） |

- 剩余风险：命中密集的大文件上纯正则实现比原手写掩码慢 2.7~3.5 倍并产生较多临时分配；后续若需恢复性能，可在保持纯正则前提下改为分块或流式匹配，或对无命中快路径之外增加轻量预筛选。
