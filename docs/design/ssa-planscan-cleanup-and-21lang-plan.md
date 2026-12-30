# `planscan` 架构收口、冗余清理与全 21 语言统一实施计划（Decision-Complete 终版）

> **状态**：已锁定全部决策，可供直接执行
> **工作目录**：`/home/wlz/Developer/yaklang-workspace/fix-ssa-language-frontends`
> **分支**：`fix/ssa/language-frontends`（已完成 `origin/main` 同步，当前工作树已包含 Perl / Erlang / Ruby / R / Fortran 共 21 个语言前端；严禁使用 `git checkout`/`git switch`/`git branch` 切分支）
> **编制日期**：2026-12-30

---

## 一、目标与不可违背的红线

1. **单一入口、零双套并存**：每个语言包只允许存在 **1 个** `planscan.NewPlanner(...)`。`common/yak/ssa/planscan/` 之外禁止任何 `MustRuleSet` / `NewRuleSet` 调用，全部旧 `xxxPlanRules` 及死扫描/建图函数必须彻底删除。
2. **纯 `minirehs` 单引擎，零影子实现**：删除 `LineOnly`/`LinePrefix`/`regexp.ReplaceAllFunc`/`unsafe.Pointer` 影子引擎及 4 套冗余编译缓存。所有规则 100% 统一走 `minirehs`（每 `Planner` 最多 `fullDB` + `partOnlyDB` 两套只读 DB，供 `Scan` 与 `ScanBatch` 使用；严禁对 `ScanBatch` 依赖 `RestrictScratch`）。
3. **禁止尾部整串拷贝与二次大范围正则**：严禁在任何语言回调中写 `string(res.Masked[m.To:])` 后再跑正则。尽量把完整字面量形式与动态兜底形式直接表达为 `minirehs` 规则，回调只对命中短片段 `res.Masked[m.From:m.To]` 做轻量提取。
4. **体量控制**：`common/yak/ssa/planscan/` 非测试 `.go` 代码总行数 **`<= 700` 行**；现有 16 语言 `compile_unit.go` 总行数较 `ab4627f95c` 显著净减少。
5. **覆盖全 21 语言**：现有 16 语言清理完毕 + `origin/main` 新增 5 语言（Perl / Ruby / Erlang / R / Fortran）全部按同一机制落地并通过全套契约、防误报、竞态与基准门禁。

---

## 二、`common/yak/ssa/planscan` 精确契约与已发现 Bug 修复

### 2.1 `PlannerConfig` 精确字段与语义

```go
type RuleRole uint8

const (
	RolePackage         RuleRole = iota // 提取当前文件包/命名空间/模块 -> FileFacts.CurrentPackages
	RoleImport                          // 提取静态依赖 -> FileFacts.Imports
	RoleDynamicFallback                 // 动态兜底：若该命中区间未被任意 RoleImport 区间包含，则置 DynamicAll=true
	RoleDynamicAll                      // 无条件置 DynamicAll=true（如修改 package.path / @INC）
	RoleCustom                          // 交给语言 ExtractCustom 处理（仅少数复杂语法）
)
```

- **`RoleDynamicFallback` 的精确去重语义（必须按区间包含，禁止按 `m.From` 相等！）**：
  - 对一条 `RoleDynamicFallback` 命中 `fb`，只要存在任意一条 `RoleImport` 命中 `imp` 满足 **`imp.From <= fb.From && fb.To <= imp.To`**（例如 `imp` 匹配了带缩进的 `"  source ./a.sh"` `[0,15)`，而 `fb` 匹配了 `"source "` `[2,9)`），即认为该调用已被静态解析，**不触发** `DynamicAll`；否则置 `facts.DynamicAll = true`。
- **Kotlin `.kts` 脚本扩展名的明确处理（`DepOnlyExtensions`）**：
  - `PlannerConfig` 保留 2 个清晰扩展名字段：
    - `Extensions []string`：主源码扩展名（AST-only 与完整模式均扫描）；
    - `DepOnlyExtensions []string`：仅 `IncludeDependencies == true` 时才扫描的源码扩展名（例如 Kotlin 配置 `Extensions: [".kt"]`, `DepOnlyExtensions: [".kts"]`，确保 AST-only 模式下 `.kts` 读取次数为 `0`、且 `.kts` 永远归入 `dir:` 而非 `kotlin:` 包单元）。
  - 彻底删除 `NeedFullCode`、`NeedFullCodeWhenDeps`、`PackageExtensions`、`LineOnly`、`LinePrefix`、`registeredRuleSetName`。
- **公共短片段提取器（定义在 `planscan`）**：
  - `ExtractQuoted(snippet string) []string`：提取短片段中第一个（或全部）双引号/单引号/反引号字面量内容并去引号；
  - `ExtractGroup(re *regexp.Regexp) func(string) []string`：从短片段中取首个非空子捕获组。
- **保留的干净性能优化（不引入 `unsafe` / 影子引擎）**：
  - **D1 行局部快路径**：`src[:limit]` 不含当前 profile 的多行起始符时，仅校验命中的单行（不拷贝整文件，不重跑第 2 遍 `minirehs`）；
  - **D2 前缀截断**：多行文件仅截断掩码到 `src[:limit]`（仅 `QualifiedRefs == true && opts.IncludeDependencies` 时掩码整文件）；
  - **D3 有界 `ScanBatch`**：`BatchMaxFiles = 64`、`BatchMaxBytes = 4 << 20`，用 `fullDB` / `partOnlyDB` 双库并行扫描；
  - **D5 `HeaderStopRe`**：仅 Go（全模式）和 Java/Kotlin（仅 `IncludeDependencies == false`）配置，带 `!bytes.Contains(src[:stopPos], []byte("/*"))` 安全守卫。

### 2.2 5 大 `SyntaxProfile` 精确正则（同时修复当前工作树 `profile.go` 中的 4 个 Bug！）

1. **`ProfileC`**（C/C++/ObjC/Go/Java/Kotlin/Scala/C#/Rust/Swift/TS/PHP/Yak）：
   - **必须修复 Bug 1**：`reCRaw` 补上缺失的结尾双引号：`R"\([\s\S]*?\)"`（原 `R"\([\s\S]*?\)` 漏了 `"`！）。
   - **必须修复 Bug 2**：当 `o.RustRaw == true` 时，`reChar`（`'(?:\\.|[^'\\\n])'`）必须**替换** `reSq`（而非叠加在 `reSq` 之前），否则 Rust 生命周期 `'a` 到 `'b` 会被 `reSq` 当成单引号字符串吞掉中间代码！
   - 选项：`Triple`（`"""`）、`Verbatim`（`@"..."`）、`Backtick`（`` `...` ``）、`CppRaw`、`RustRaw`、`SwiftRaw`、`Nested`（1 级嵌套 `/* /* */ */`）、`HashComment`（PHP `#`）。
2. **`ProfileHash`**（Python / Bash / Perl / Ruby / R）：
   - 注释：`#[^\n]*`（`HashBoundary == true` 时为 `(?:^|[ \t\r\n;&|()])#[^\n]*`）；`Heredoc == true` 时追加 heredoc 分支并加 `<<` 到 `openers`；
   - 字符串：默认 `reDq | reSq`；`Triple == true` 加 `"""` / `'''`；`Backtick == true` 加 `` `...` ``；Ruby/Perl 多行 POD/块注释如有需要可加 `(?m)^=begin\b[\s\S]*?^=end\b` 或 `^=pod\b[\s\S]*?^=cut\b`（非必须，按标准 `#` 已覆盖常见场景）。
3. **`ProfileLua`**（Lua）：
   - 注释：`--[==[...]==]` / `--[=[...]=]` / `--[[...]]` / `--[^\n]*`；字符串：长括号 + 单/双引号；`openers`: `[[`, `[=[`, `[==[`.
4. **`ProfileErlang`**（Erlang）：
   - **必须修复 Bug 3**：`str` 必须包含单引号原子与 `$%` 字符字面量：`reDq | reSq | \$[^\n]`，`comment` 为 `%[^\n]*`。这样 `'foo%bar'` 和 `$%` 都会先匹配非注释分支，绝不会误开启注释！
5. **`ProfileFortran`**（Fortran）：
   - **必须修复 Bug 4**：Fortran 字符串通过双写引号转义（`'(?:''|[^'\n])*'|"(?:""|[^"\n])*"`），注释为 `![^\n]*`（兼容固定格式 `.f`/`.for`/`.f77` 第 1 列注释：`(?:^|\n)[cC*][^\n]*`）。

---

## 三、全 21 语言精确实现规范

### 3.1 新增 5 个语言（逐一锁定规则、防坑点与能力位）

#### 1. Perl (`common/yak/perl/perl2ssa/compile_unit.go`)
- **能力位**：`CompileCapabilities{DependencyGraphComplete: true}`（静态 `use`/`require`/`do` 精确连边，动态形式与 `@INC` 修改发 `DynamicAll`）。
- **配置**：`Extensions: [".pl", ".pm", ".t", ".cgi"]`（若文件无后缀也允许扫描，可通过 `Extensions: nil` 让所有已过滤的 Perl 文件参与，避免漏掉 shebang 无后缀脚本！）、`Profile: ProfileHash`、`PartitionMode: PartitionByDirectory`、`ResolveMode: ResolveNone`（由轻量 `ResolveExtra` 同时查 `packageToKey` 与 `fileToKey`）。
- **精确 `minirehs` 规则**：
  1. `perlRulePkg` (`RolePackage`): `(?m)^[ \t]*package[ \t]+[A-Za-z_][A-Za-z0-9_:]*`（提取包名 `Foo::Bar`）
  2. `perlRuleUse` (`RoleImport`, `EdgeKind: "use"`, `DependencyOnly: true`): `(?m)^[ \t]*use[ \t]+[A-Za-z_][A-Za-z0-9_:]*`（提取模块名；`Normalize` 过滤掉 `strict`/`warnings`/`utf8`/`vars`/`constant`/`lib`/`feature`/`Exporter`/`base`/`parent` 及 `v\d+` 版本 pragma）
  3. `perlRuleBaseParent` (`RoleImport`, `EdgeKind: "use"`, `DependencyOnly: true`): `(?m)^[ \t]*use[ \t]+(?:base|parent)[ \t]+[^\r\n;]+`（提取引号/qw 内的 `Foo::Bar` 父类模块名）
  4. `perlRuleRequireLit` (`RoleImport`, `EdgeKind: "require"`, `DependencyOnly: true`): `\b(?:require|do)[ \t]*\(?\s*(?:"[^"\r\n]+"|'[^'\r\n]+')`（提取字面量文件路径）
  5. `perlRuleRequireMod` (`RoleImport`, `EdgeKind: "require"`, `DependencyOnly: true`): `(?m)(?:^|;[ \t]*)require[ \t]+[A-Za-z_][A-Za-z0-9_:]*[ \t]*;`（提取裸模块名 `require Foo::Bar;`）
  6. `perlRuleDynFallback` (`RoleDynamicFallback`, `DependencyOnly: true`): `(?m)(?:^|;[ \t]*)(?:require[ \t]+[^\r\n;]|do[ \t]+[^\{\r\n;])`（**关键防坑**：明确排除 `do { ... }` 代码块，防止每个 `do {}` 块误触 `DynamicAll`！）
  7. `perlRuleINC` (`RoleDynamicAll`, `DependencyOnly: true`): `@INC\b|\buse[ \t]+lib\b`（修改模块搜索路径时保守 `DynamicAll`，注意 `use lib` 静态路径若想保留全量更安全，直接发 `DynamicAll` 或解析相对 lib 路径；此处锁定：修改 `@INC` 发 `DynamicAll`，`use lib` 仅当参数含 `$` 变量时发 `DynamicAll`——即规则只写 `@INC\b|use[ \t]+lib[ \t]+[^'"\r\n;]*\$`）。
- **解析逻辑**：
  - `use` / `require` 模块名 `Foo::Bar` → 先查 `idx.PackageToKey["Foo::Bar"]`，未命中再转为 `Foo/Bar.pm` 查相对目录 / `lib/Foo/Bar.pm` / 项目尾后缀匹配 `fileToKey`；
  - `require`/`do` 字面量路径 → 查相对当前文件目录及项目根 `fileToKey`（无后缀尝试 `.pm`/`.pl`）。

#### 2. Ruby (`common/yak/ruby/ruby2ssa/compile_unit.go`)
- **能力位**：`CompileCapabilities{DependencyGraphComplete: true}`。
- **配置**：`Extensions: [".rb", ".rake", ".gemspec", ".ru"]`、`Profile: ProfileHash`、`PartitionMode: PartitionByFile`、`UnitKeyPrefix: "ruby:"`、`DeclaredLibrary: true`、`ResolveMode: ResolveNone`（用轻量 `ResolveExtra` 区分 `require_relative` 与 `require`/`load`）。
- **精确 `minirehs` 规则**：
  1. `rubyRuleReqRelLit` (`RoleImport`, `EdgeKind: "require_relative"`, `DependencyOnly: true`): `(?m)(?:^|;[ \t]*)require_relative[ \t]*\(?\s*(?:"[^"\r\n]+"|'[^'\r\n]+')`
  2. `rubyRuleReqLit` (`RoleImport`, `EdgeKind: "require"`, `DependencyOnly: true`): `(?m)(?:^|;[ \t]*)(?:require|load)[ \t]*\(?\s*(?:"[^"\r\n]+"|'[^'\r\n]+')`
  3. `rubyRuleDynFallback` (`RoleDynamicFallback`, `DependencyOnly: true`): `(?m)(?:^|;[ \t]*)(?:require_relative|require|load)(?:[ \t]+|\()`（**关键防坑**：锚定语句起点，绝不匹配 `YAML.load(x)`、`JSON.load(x)`、`obj.require`、`def load`！且要求后接空白或 `(`，不匹配 `require_all` 等其他方法名）。
- **解析逻辑**：
  - `require_relative`: 严格相对当前文件目录 `path.Join(UnitDir(fs, file), raw)`（无后缀补 `.rb`）；
  - `require`/`load`: 依次查项目根 `raw`、`lib/` + `raw`、相对当前目录（无后缀补 `.rb`）。

#### 3. Erlang (`common/yak/erlang/erlang2ssa/compile_unit.go`)
- **能力位**：`CompileCapabilities{DependencyGraphComplete: false}`（Erlang 允许不写 `-import` 直接远端调用 `mod:fn()`，因此规划用于排序，不用于入口裁剪）。
- **配置**：`Extensions: [".erl", ".hrl", ".escript"]`、`Profile: ProfileErlang`、`PartitionMode: PartitionByFile`、`UnitKeyPrefix: "erlang:"`、`DeclaredLibrary: true`、`ResolveMode: ResolveNone`（轻量 `ResolveExtra`）。
- **精确 `minirehs` 规则**：
  1. `erlRuleModule` (`RolePackage`): `(?m)^[ \t]*-module[ \t]*\([ \t]*[a-z][A-Za-z0-9_@]*[ \t]*\)`
  2. `erlRuleInclude` (`RoleImport`, `EdgeKind: "include"`, `DependencyOnly: true`): `(?m)^[ \t]*-include(?:_lib)?[ \t]*\([ \t]*"[^"\r\n]+"[ \t]*\)`
  3. `erlRuleImportMod` (`RoleImport`, `EdgeKind: "import"`, `DependencyOnly: true`): `(?m)^[ \t]*-(?:import|behaviou?r)[ \t]*\([ \t]*[a-z][A-Za-z0-9_@]*`
- **解析逻辑**：
  - `include`: 相对当前目录、项目根、`include/` 目录、以及 `-include_lib("app/include/x.hrl")` 去掉首段 app 后的相对/后缀匹配查 `fileToKey`；
  - `import`: 查 `idx.PackageToKey[mod]`（由 `-module(mod)` 填充），回退查 `mod.erl` 文件名匹配。

#### 4. R (`common/yak/rlang/compile_unit.go`)
- **能力位**：`CompileCapabilities{DependencyGraphComplete: true}`。
- **配置**：`Extensions: [".r"]`（Planner 扩展名匹配已不区分大小写，自动覆盖 `.R`）、`Profile: ProfileHash`、`PartitionMode: PartitionByFile`、`UnitKeyPrefix: "r:"`、`DeclaredLibrary: true`、`ResolveMode: ResolveByRelativeFile`、`ResolveExts: [".R", ".r"]`。
- **精确 `minirehs` 规则**：
  1. `rRuleSourceLit` (`RoleImport`, `EdgeKind: "source"`, `DependencyOnly: true`): `(?:^|[^A-Za-z0-9_.$@])(?:sys\.)?source[ \t]*\([ \t]*(?:file[ \t]*=[ \t]*)?(?:"[^"\r\n]+"|'[^'\r\n]+')`（支持位置参数 `source("a.R")` 与命名参数 `source(file = "a.R")`，排除 `obj$source` / `obj@source`！）
  2. `rRuleDynFallback` (`RoleDynamicFallback`, `DependencyOnly: true`): `(?:^|[^A-Za-z0-9_.$@])(?:sys\.)?source[ \t]*\(`（同上排除 `obj$source`/`obj@source`，未被 `rRuleSourceLit` 包含时触发 `DynamicAll`）。

#### 5. Fortran (`common/yak/fortran/fortran2ssa/compile_unit.go`)
- **能力位**：`CompileCapabilities{DependencyGraphComplete: true}`（Fortran `module`/`use`/`include` 为完全静态依赖）。
- **配置**：`Extensions: [".f", ".for", ".f77", ".fpp", ".f90", ".f95", ".f03", ".f08"]`、`Profile: ProfileFortran`、`PartitionMode: PartitionByFile`、`UnitKeyPrefix: "fortran:"`、`DeclaredLibrary: true`、`ResolveMode: ResolveNone`（轻量 `ResolveExtra`）。
- **精确 `minirehs` 规则**（全部带 `minirehs.FlagCaseless`）：
  1. `fRuleModule` (`RolePackage`): `(?m)^[ \t]*module[ \t]+[a-z_][a-z0-9_]*`（提取后转小写；**关键防坑**：提取函数直接过滤 `module procedure`、`module function`、`module subroutine`、`module pure`、`module elemental`、`module recursive`！）
  2. `fRuleUse` (`RoleImport`, `EdgeKind: "use"`, `DependencyOnly: true`): `(?m)^[ \t]*use(?:[ \t]*,[ \t]*(?:intrinsic|non_intrinsic))?[ \t]*(?:::[ \t]*)?[a-z_][a-z0-9_]*`（提取模块名转小写）
  3. `fRuleInclude` (`RoleImport`, `EdgeKind: "include"`, `DependencyOnly: true`): `(?m)^[ \t]*#?[ \t]*include[ \t]+(?:'[^'\r\n]+'|"[^"\r\n]+")`
- **解析逻辑**：
  - `use`: 查 `idx.PackageToKey[strings.ToLower(mod)]`；
  - `include`: 相对当前目录及项目根查 `fileToKey`。

---

### 3.2 现有 16 个语言的精确清理、防坑规则与旧单测迁移

每个语言**必须删除所有旧 `xxxPlanRules` 及死代码**，以下重点锁死有坑点的语言及 4 个需迁移的旧单测：

| 语言 | 必须删除 | 精确规则与关键防坑 | 需同步迁移的包内单测 |
| --- | --- | --- | --- |
| **Yak** (`yak2ssa/compile_unit.go`) | `yakPlanRules`、`yakIncludeLiteralRe`、`yakIncludeScan`、`scanYakIncludes*`、`resolveYakInclude` | `RoleImport` (`include`): `\binclude[ \t]+(?:"(?:\\.|[^"\\\r\n])*"\|` + `` `[^`]*` `` + `)` + `ExtractQuoted`；`RoleDynamicFallback`: `\binclude\b`（区间包含去重，绝不拷贝 `res.Masked[m.To:]`） | `yak2ssa/compile_unit_test.go`（直接测 `PlanCompileUnits`，无需改动或补缩进用例） |
| **TypeScript/JS** (`ts2ssa/compile_unit.go`) | `jsPlanRules`、`jsUnitDependencies*`、`scanJSImportSpecs*`、`jsLiteralFromSnippet` | 3 条 `RoleImport` + `ExtractQuoted` + `Normalize`（仅保留 `.` 开头相对路径，其余返回 `""` 忽略）；`ProfileC` + `Backtick: true` | 无旧内部 helper 调用 |
| **PHP** (`php2ssa/compile_unit.go`) | `phpPlanRules`、`phpUnitDependencies*`、`phpIncludeLeadRe`、`phpDirConcatRe`、`phpLiteralTargetRe` | 3 条 `minirehs` 规则：<br/>1. `RoleImport` (`require`): `(?i)\b(?:require\|include)(?:_once)?[ \t]*\(?\s*(?:"[^"\r\n]+"\|'[^'\r\n]+')`<br/>2. `RoleImport` (`require-dir`): `(?i)\b(?:require\|include)(?:_once)?[ \t]*\(?\s*(?:__DIR__\|dirname[ \t]*\([ \t]*__FILE__[ \t]*\))[ \t]*\.[ \t]*(?:"[^"\r\n]+"\|'[^'\r\n]+')`<br/>3. `RoleDynamicFallback`: `(?i)\b(?:require\|include)(?:_once)?\b`<br/>`ProfileC` + `HashComment: true`；`ResolveExtra` 仅 15 行解析 `require-dir` | 无旧内部 helper 调用 |
| **Bash** (`bash2ssa/compile_unit.go`) | `bashPlanRules`、`bashMaskConfig`、`readBashWord` | 5 条 `minirehs` 规则（全部锚定语句起点，**绝不用 `\b\.`**）：<br/>1. `RoleImport` (`source`): `(?m)(?:^\|[;&\|][ \t]*)(?:source\|\.)[ \t]+(?:"(?:\$\(dirname[ \t]+"?\$0"?\)\|\$\(dirname[ \t]+"?\$\{BASH_SOURCE\[0\]\}"?\)\|\$\{BASH_SOURCE(?:\[0\])?%/\*\})/[^"\r\n$]+"\|(?:\$\(dirname[ \t]+"?\$0"?\)\|\$\{BASH_SOURCE(?:\[0\])?%/\*\})/[^\s"'#;&\|$]+)`（常见相对脚本目录惯用法）<br/>2. `RoleImport` (`source`): `(?m)(?:^\|[;&\|][ \t]*)(?:source\|\.)[ \t]+(?:'[^'\r\n]+'\|"[^"\r\n$` + "`" + `]+"\|[^\s"'#;&\|$` + "`" + `]+)`（纯字面量路径）<br/>3. `RoleDynamicFallback`: `(?m)(?:^\|[;&\|][ \t]*)(?:source[ \t]+\|\.[ \t]+)`（未被 1/2 覆盖则 `DynamicAll=true`）<br/>`ProfileHash` + `HashBoundary: true, Heredoc: true` | 无旧内部 helper 调用 |
| **Lua** (`lua2ssa/modules.go`) | `luaPlanRules`、`scanLuaModuleFacts*` | `minirehs` 规则（**关键防坑**：用 `(?:^|[^A-Za-z0-9_.:])` 排除 `obj.require`/`obj:dofile`，并在 `Extract`/`Fallback` 排除 `function require`）：<br/>1. `RoleImport` (`require`): `(?:^\|[^A-Za-z0-9_.:])require(?:[ \t]*\([ \t]*(?:"[^"\r\n]+"\|'[^'\r\n]+'\|\[=*\[[\s\S]*?\]=*\])[ \t]*\)\|[ \t]*(?:"[^"\r\n]+"\|'[^'\r\n]+'\|\[=*\[[\s\S]*?\]=*\]))`<br/>2. `RoleImport` (`dofile`/`loadfile`): 同上<br/>3. `RoleDynamicFallback`: `(?:^\|[^A-Za-z0-9_.:])(?:require\|dofile\|loadfile)(?:[ \t]*\([ \t]*\|[ \t]*['"\[\[])`<br/>4. `RoleDynamicAll`: `\bpackage\s*\.\s*(?:path\|searchers\|loaders)(?:\s*\[[^\]]*\])?\s*=[^=]`<br/>+ `PlanWithHooks` 绑定 `s.modules` | 无旧内部 helper 调用 |
| **Kotlin** (`kotlin2ssa/compile_unit.go`) | `kotlinPlanRules`、`scanKotlinFileWithSession`、`kotlinMaskConfig` | `Extensions: [".kt"]`, **`DepOnlyExtensions: [".kts"]`**（AST-only 不读 `.kts`！），`HeaderStopRe` + `HeaderStopPartOnly: true`，`PartitionByPackage` (`kotlin:`, shard=64)，`ResolveByPackagePrefix` + `QualifiedRefs: true` | 无旧内部 helper 调用 |
| **Go** (`go2ssa/compile_unit.go`) | `goPlanRules`、`scanGoHeader*` | `Extensions: [".go"]`, `ProfileC` + `Backtick: true`, `HeaderStopRe: (?m)^(?:func\|type\|var\|const)\b`（全模式早停）+ `PlanWithHooks` 处理 `go.mod` / `vendor` / `LibraryNames` | **[go2ssa/compile_unit_packages_test.go](file:///home/wlz/Developer/yaklang-workspace/fix-ssa-language-frontends/common/yak/go2ssa/compile_unit_packages_test.go)**：将 `goUnitPackageNames`/`goUnitPackageName` 改为内部经由 `goCompileUnitPlanner.Plan(..., IncludeDependencies: false)` 实现，或直接更新单测调用 `PlanCompileUnits` |
| **Java** (`java2ssa/compile_unit.go`) | `javaPlanRules` | `Extensions: [".java"]`, `ResourcePrefix: "resource:"`, `HeaderStopRe` + `HeaderStopPartOnly: true`, `QualifiedRefs: true` + `PostPartition`/`ResolveExtra`（JSP/Spring/模板） | **[java2ssa/compile_unit_dependencies_test.go:23](file:///home/wlz/Developer/yaklang-workspace/fix-ssa-language-frontends/common/yak/java/java2ssa/compile_unit_dependencies_test.go#L23)**：`javaQualifiedReferences` 改为调 `planscan.ExtractQualifiedRefs`（纯正则） |
| **C#** (`csharp2ssa/compile_unit.go`, `global_using.go`) | `csharpPlanRules` | `Extensions: [".cs"]`, `ProfileC` + `Triple: true, Verbatim: true`, `Preprocess`（正则 `#if false`）, `PlanWithHooks` 处理嵌套 `namespace` & `global using` | **[csharp2ssa/global_using_test.go:55,66,109,244](file:///home/wlz/Developer/yaklang-workspace/fix-ssa-language-frontends/common/yak/csharp/csharp2ssa/global_using_test.go)**：保留极薄测试入口 `scanCSharpFile`/`scanCSharpGlobalUsingDirectives`，内部直接复用 `csharpCompileUnitPlanner`（不另建 `MustRuleSet`！） |
| **Python** (`python2ssa/compile_unit.go`) | `pyPlanRules` | `Extensions: [".py"]`, `ProfileHash` + `Triple: true`, `ResolveExtra` 处理相对点号与动态 `package=` | **[python2ssa/compile_unit_import_scan_test.go:16](file:///home/wlz/Developer/yaklang-workspace/fix-ssa-language-frontends/common/yak/python/python2ssa/compile_unit_import_scan_test.go#L16)**：`scanPyImportEdges` 内部直接复用 `pyCompileUnitPlanner`（不另建 `MustRuleSet`！） |
| **Scala / Rust / Swift / C / C++ / ObjC** | 全部删 `scalaPlanRules`、`rustPlanRules`、`swiftPlanRules`、`cunitPlanRules`、`objcPlanRules` 及死扫描函数 | 各自仅保留唯一的 `NewPlanner(...)`（C/C++/ObjC 复用 `cunit.PlannerConfig`） | 无旧内部 helper 调用 |

---

## 四、完整测试思路与样例测试集（必须逐项实现）

### 4.1 测试分层思路

测试遵循 **“底座机制 → 逐语言单测（VirtualFS） → 全 21 语言统一契约矩阵 → 注释/字符串防误报矩阵 → 并发与性能基准”** 五层校验：
- **核心验证方法**：全部通过 `filesys.NewVirtualFs()`（外包 `contractCountingFS` 统计 `ReadFile` / `ReadFileRaw` 次数）构造真实多目录/多文件项目，运行 `PlanCompileUnits` / `buildCompileUnitPlanEdges`，**精确断言 5 件事**：
  1. `plan.Units`：精确 key 集合、每个 unit 的 `Path`/`Files`/`LibraryName`/`DeclaredLibrary`；
  2. `plan.Edges`：精确 `UnitRef{From, To, Kind, Raw}`（含静态边与 `UnitRefKindDynamicAll`）；
  3. `plan.Order`：拓扑序（被依赖方严格排在引用方前）与循环依赖 SCC 合并；
  4. **AST-only 与单次读盘不变量**：`IncludeDependencies: false` 时 `Edges` 必为空、`Units` 与完整模式完全一致、无需文件读取数为 `0`；`IncludeDependencies: true` 时任意文件 `reads <= 1`；
  5. **防误报与复用隔离**：注释/字符串/语言特例（如 `do {}`、`YAML.load`、`$%`、`obj$source`、`module procedure`）不产生伪边也不误触 `DynamicAll`；同一 `Builder` 连续规划两个项目零状态污染。

### 4.2 Layer 1：`planscan` 底座专项单测（`common/yak/ssa/planscan/`）

1. **`TestDynamicFallbackContainment`**：
   - 构造缩进代码 `"  include \"a.yak\"\n  include target\n"`，其中 `RoleImport` 匹配 `(?m)^[ \t]*include[ \t]+"[^"]+"`（`From=0`），`RoleDynamicFallback` 匹配 `\binclude\b`（`From=2`）：
   - 仅含第 1 行时，断言 `DynamicAll == false` 且提得 `"a.yak"`（验证区间包含而非 `From` 相等！）；
   - 含第 2 行时，断言 `DynamicAll == true`。
2. **`TestDepOnlyExtensionsASTOnlyZeroReads`**：
   - 配置 `Extensions: [".kt"]`, `DepOnlyExtensions: [".kts"]`；`IncludeDependencies: false` 时断言 `reads["run.kts"] == 0` 且 `dir:.` 仍包含 `run.kts`；`IncludeDependencies: true` 时断言 `reads["run.kts"] == 1` 且产出 `import` 边。
3. **`TestProfileSyntaxEdgeCases`**：
   - **C++ Raw String**：`const char *s = R"(\n#include "fake.h"\n)";` → 屏蔽内部 `#include`，不影响后续真实 `#include "real.h"`；
   - **Rust Lifetimes**：`fn f<'a, 'b>(x: &'a str) -> &'b str { use real::x; }` → `'a` 到 `'b` 中间的 `use real::x;` **不得**被误判为单引号字符串！
   - **Erlang**：`f() -> $%, 'a%b', "-include(\"fake.hrl\").".\n-include("real.hrl").` → `$%` 和 `'a%b'` 后的代码正常保留，不误开注释；
   - **Fortran**：`C use fake_fixed\n* use fake_star\n! use fake_bang\n  character :: s = 'don''t use fake_str'\n  use real_mod\n` → 仅命中 `real_mod`。
4. **保留并验证**：双库 `ScanBatch`（> 64 文件 & > 4 MiB 跨分块）、`HeaderStopRe`（含/不含 `/* func */` 守卫）、`-race` 并发安全。

### 4.3 Layer 2：新增 5 个语言的详细 VirtualFS 测试集（各语言 `compile_unit_test.go` + 同步加入 `ssaapi` 3 个全语言矩阵文件）

| 语言 | 测试文件与 VirtualFS 构造样例 | 期望 `Units` / `Edges` / `Order` 与反误报断言 |
| --- | --- | --- |
| **Perl** | `common/yak/perl/perl2ssa/compile_unit_test.go`<br/>**FS 1（静态拓扑 + `use base` + `require`）**：<br/>- `app/main.pl`: `use strict;\nuse warnings;\nuse My::Service;\nrequire "../util/helper.pl";\ndo { my $x = 1; };`<br/>- `lib/My/Service.pm`: `package My::Service;\nuse parent 'My::Core';`<br/>- `lib/My/Core.pm`: `package My::Core;\n1;`<br/>- `util/helper.pl`: `sub h { 1 }`<br/>- `dead/unused.pl`: `1;`<br/>**FS 2（动态）**：`app/dyn.pl`: `require $mod;`<br/>**FS 3（防误报）**：`app/fp.pl`: `# use My::Core;\nmy $s = "require '../util/helper.pl';";\ndo { my $y = 2; };` | - FS 1: `Units`: `dir:app`, `dir:lib/My`, `dir:util`, `dir:dead`；`Edges`: `dir:app -> dir:lib/My` (`use`), `dir:app -> dir:util` (`require`)；`Order`: `dir:lib/My` 与 `dir:util` 在 `dir:app` 前；**`do { my $x = 1; };` 绝不触发 `DynamicAll`**；入口 `app/main.pl` 裁剪掉 `dir:dead`。<br/>- FS 2: 包含 `UnitRef{From: "dir:app", Kind: UnitRefKindDynamicAll}`。<br/>- FS 3: `Edges` 为空且 `DynamicAll == false`。 |
| **Ruby** | `common/yak/ruby/ruby2ssa/compile_unit_test.go`<br/>**FS 1（静态 + 方法 `.load` 防误报）**：<br/>- `app/main.rb`: `  require_relative "../lib/service"\nYAML.load(str)\ndef load(x); x; end`<br/>- `lib/service.rb`: `require "core/helper"`<br/>- `lib/core/helper.rb`: `module Helper; end`<br/>- `extra/dead.rb`: `puts 1`<br/>**FS 2（动态）**：`app/dyn.rb`: `require target_name`<br/>**FS 3（防误报）**：`app/fp.rb`: `# require_relative "../lib/service"\ns = 'require "core/helper"'` | - FS 1: `Units`: `ruby:app/main.rb`, `ruby:lib/service.rb`, `ruby:lib/core/helper.rb`, `ruby:extra/dead.rb`；`Edges`: `main -> service` (`require_relative`), `service -> helper` (`require`)；`Order`: `helper` → `service` → `main`；**`YAML.load` 与 `def load` 绝不触发 `DynamicAll`**；入口 `app/main.rb` 裁剪掉 `extra/dead.rb`。<br/>- FS 2: 包含 `UnitRef{From: "ruby:app/dyn.rb", Kind: UnitRefKindDynamicAll}`。<br/>- FS 3: `Edges` 为空。 |
| **Erlang** | `common/yak/erlang/erlang2ssa/compile_unit_test.go`<br/>**FS 1（module/include/import/behaviour）**：<br/>- `src/app.erl`: `-module(app).\n-include("../include/defs.hrl").\n-behaviour(worker).\n-import(util, [run/1]).\nf() -> $%, 'ok%tag'.`<br/>- `src/worker.erl`: `-module(worker).`<br/>- `src/util.erl`: `-module(util).`<br/>- `include/defs.hrl`: `-define(X, 1).`<br/>**FS 2（防误报）**：`src/fp.erl`: `-module(fp).\n% -include("../include/defs.hrl").\nf() -> "-import(util, [run/1]).".` | - FS 1: `Units`: `erlang:src/app.erl`, `erlang:src/worker.erl`, `erlang:src/util.erl`, `erlang:include/defs.hrl`；`Edges`: `app -> defs.hrl` (`include`), `app -> worker` (`import`), `app -> util` (`import`)；`Order`: `defs.hrl`/`worker`/`util` 均在 `app` 前；`CompileCapabilities().DependencyGraphComplete == false`。<br/>- FS 2: `Edges` 为空。 |
| **R** | `common/yak/rlang/compile_unit_test.go`<br/>**FS 1（静态 + 命名参数 + `obj$source` 防误报）**：<br/>- `app/main.R`: `  source("../lib/util.R")\nsource(file = "../lib/extra.R")\nobj$source(x)`<br/>- `lib/util.R`: `sys.source("core.R")`<br/>- `lib/core.R`: `f <- function() 1`<br/>- `lib/extra.R`: `g <- function() 2`<br/>- `dead/unused.R`: `z <- 3`<br/>**FS 2（动态）**：`app/dyn.R`: `source(path_var)`<br/>**FS 3（防误报）**：`app/fp.R`: `# source("../lib/util.R")\ns <- "source('../lib/util.R')"` | - FS 1: `Units`: `r:app/main.R`, `r:lib/util.R`, `r:lib/core.R`, `r:lib/extra.R`, `r:dead/unused.R`；`Edges`: `main -> util`, `main -> extra`, `util -> core` (`source`)；`Order`: `core` → `util` → `main` 且 `extra` → `main`；**`obj$source(x)` 绝不触发 `DynamicAll`**；入口 `app/main.R` 裁剪掉 `dead/unused.R`。<br/>- FS 2: 包含 `UnitRef{From: "r:app/dyn.R", Kind: UnitRefKindDynamicAll}`。<br/>- FS 3: `Edges` 为空。 |
| **Fortran** | `common/yak/fortran/fortran2ssa/compile_unit_test.go`<br/>**FS 1（大小写无关 + `use` + `include` + `module procedure` 防误报）**：<br/>- `src/main.f90`: `PROGRAM Main\n  USE, NON_INTRINSIC :: Math_Mod\n  INCLUDE "consts.inc"\nEND PROGRAM`<br/>- `src/math.f90`: `MODULE math_mod\n  USE base_mod\n  INTERFACE f\n    MODULE PROCEDURE helper_proc\n  END INTERFACE\nEND MODULE`<br/>- `src/base.f90`: `module BASE_MOD\nend module`<br/>- `src/consts.inc`: `integer, parameter :: K = 1`<br/>- `src/dead.f90`: `module unused_mod\nend module`<br/>**FS 2（防误报，含固定格式）**：`src/fp.f`: `C     use base_mod\n*     include "consts.inc"\n! use math_mod\n      s = 'don''t use base_mod'` | - FS 1: `Units`: `fortran:src/main.f90`, `fortran:src/math.f90`, `fortran:src/base.f90`, `fortran:src/consts.inc`, `fortran:src/dead.f90`；`Edges`: `main -> math` (`use`), `main -> consts.inc` (`include`), `math -> base` (`use`)；`Order`: `base` → `math` → `main` 且 `consts.inc` → `main`；**`module procedure helper_proc` 不注册为模块名**；入口 `src/main.f90` 裁剪掉 `src/dead.f90`。<br/>- FS 2: `Edges` 为空。 |

### 4.4 Layer 3：现有语言新增反回归用例 + 全 21 语言 `ssaapi` 矩阵扩展

1. **现有动态语言补缩进与误报用例**：
   - `yak2ssa/compile_unit_test.go`：缩进 `  include "../lib/a.yak"`（断言不误触发 `DynamicAll`）+ 动态 `  include target`（断言触发 `DynamicAll`）；
   - `bash2ssa/compile_unit_test.go`：缩进 `  source ./lib/a.sh` + `  . ./lib/b.sh` + 浮点数 `x=1.5`（不误触发 `.` 规则）；
   - `lua2ssa/compile_unit_test.go`：`obj.require(x)`、`obj:dofile(x)`、`function require(x) end` 均不误触发 `DynamicAll`；
   - `php2ssa/compile_unit_test.go`：缩进 `  require __DIR__ . '/a.php';` 不误触发 `DynamicAll`。
2. **`ssaapi` 三个全语言矩阵文件同步覆盖全部 21 语言**：
   - `common/yak/ssaapi/compile_unit_graph_matrix_test.go`：补入 Perl(`true`)、Ruby(`true`)、R(`true`)、Fortran(`true`)、Erlang(`false` + 文档原因)；
   - `common/yak/ssaapi/compile_unit_contract_test.go`：补入上述 5 个语言的完整契约夹具与循环依赖夹具（验证单次读盘 `reads <= 1`、AST-only 空边/一致单元、跨项目无残留）；
   - `common/yak/ssaapi/compile_unit_planscan_false_positive_test.go`：补入上述 5 个语言的注释/字符串防误报夹具。

---

## 五、分步执行顺序与硬门禁命令

1. **Step 1（收尾 `planscan`）**：在当前工作树基础上修复 §2.2 的 4 个 profile bug，落地区间包含版 `RoleDynamicFallback`、`DepOnlyExtensions`、`ExtractQuoted`，确保 `common/yak/ssa/planscan/` 非测试 `.go` 总行数 **`<= 700`**，跑通 Layer 1 全部单测。
2. **Step 2（清零 16 个现有语言冗余）**：按 §3.2 逐语言删尽 `MustRuleSet`/`NewRuleSet` 与死扫描代码，迁好 4 个包内旧单测，补齐 Yak/Bash/Lua/PHP 缩进与防误报单测。
3. **Step 3（落地 5 个新语言与全 21 语言矩阵）**：按 §3.1 与 §4.3/§4.4 完成 Perl / Ruby / Erlang / R / Fortran 实现与测试，扩展 `ssaapi` 三个全语言矩阵至 21 语言。
4. **Step 4（硬门禁与验证，全部必须 0 违规通过）**：
   - **结构红线**：
     ```sh
     rg 'MustRuleSet|NewRuleSet' common/yak/ --glob '!common/yak/ssa/planscan/**'   # 必须为空
     rg 'unsafe\.Pointer|LineOnly|LinePrefix|ReplaceAllFunc' common/yak/ssa/planscan/ # 必须为空
     rg 'res\.Masked\[m\.To:\]' common/yak/                                         # 必须为空
     wc -l common/yak/ssa/planscan/!( *_test).go                                    # 合计必须 <= 700
     ```
   - **构建与测试**（遵守 `AGENTS.md`：NVMe 缓存 `/mnt/work/cache/*`，输出 `/mnt/data/scan-outputs/<run-id>/`，统一用 `scripts/ssa-test.sh`）：
     - `go build -o "$RUN/yak" ./common/yak/cmd/yak.go`
     - `scripts/ssa-test.sh -count=1 ./common/yak/ssa/planscan/... ./common/yak/ssa/...`
     - `scripts/ssa-test.sh -count=1` 跑通全部 **21 个语言前端测试包** + `common/yak/cfamily/cunit`
     - `scripts/ssa-test.sh -count=1 -race -run 'TestRuleSetPrefilterQuality|TestCompileUnit|TestPlan' ./common/yak/ssa/planscan ./common/yak/ssaapi`
     - `scripts/ssa-test.sh -bench=. -benchmem -run=^$ ./common/yak/ssa/planscan` 并如实记录纯 `minirehs` 基准数据到本计划文档末尾。
   - **收尾**：`gofmt -l` 无输出、无 `Co-authored-by:`、无后台残留进程。

---

## 六、实施结果与验证记录（2026-12-30）

- **planscan 结构**：`common/yak/ssa/planscan/planscan.go` 非测试行数 **697**（上限 700）。
- **结构门禁**：`MustRuleSet|NewRuleSet`（planscan 外）、`unsafe.Pointer|LineOnly|LinePrefix|ReplaceAllFunc`、`res.Masked[m.To:]` 均为 0 命中。
- **21 语言**：16 个既有前端全部迁移到 `NewPlanner`，新增 Perl/Ruby/Erlang/R/Fortran 的 `compile_unit.go` 与 VirtualFS 单测；`ssaapi` 能力矩阵、契约矩阵（含循环、单次读盘、AST-only、复用隔离）与注释/字符串误报矩阵均覆盖 21 语言。
- **测试**：`scripts/ssa-test.sh -count=1 ./common/yak/ssa/planscan/... ./common/yak/ssa/...`、全部 21 个语言前端包 + `cfamily/cunit`、`-race -run 'TestRuleSetPrefilterQuality|TestCompileUnit|TestPlan' ./common/yak/ssa/planscan ./common/yak/ssaapi` 均通过。
- **既有 16 语言 compile_unit 相关文件净行数**：基线（rebase 后 `ab4627f95c`）6008 行 → 当前 4335 行，减少 1673 行。

### 6.1 纯 minirehs 基准（`-bench=. -benchmem -run=^$ ./common/yak/ssa/planscan`）

日志：`/mnt/data/scan-outputs/planscan-21lang-20261230-1214/bench-final.log`（`GOMAXPROCS=32`，AMD Ryzen 9 5950X）。

| Benchmark | ns/op | B/op | allocs/op |
| --- | ---: | ---: | ---: |
| `BenchmarkPlanScanNoKeywordsLargeFile` | 121,900 | 22 | 1 |
| `BenchmarkPlanScanImportsLargeFile` | 3,514,944 | 48,793 | 516 |
| `BenchmarkPlanScanMixedLargeFile` | 18,383,074 | 16,421 | 6 |
| `BenchmarkPlanScanBlockCommentLargeFile` | 45,179,649 | 1,949,279 | 1,039 |
| `BenchmarkPlanBatchProject` | 872,145 | 127,471 | 3,664 |
| `BenchmarkPlanScanGoHeaderStopLargeFile` | 2,632 | 129 | 7 |
| `BenchmarkPlanScanGoHeaderStopWithBlockComment` | 24,844,879 | 1,659 | 7 |

说明：本表按终版纯 `minirehs` 扫描核心（已删除 `LineOnly`/`LinePrefix` 行前缀预过滤引擎）如实记录；含 500/12000 条命中的用例包含 minirehs 对命中模式执行 Go 正则校验的成本。块注释用例已保留快速块注释掩码，避免整文件 Go `.*?` 回溯式扫描。
