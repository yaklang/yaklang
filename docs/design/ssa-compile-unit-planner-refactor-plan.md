# SSA CompileUnit 规划接口重构与全语言覆盖实施计划

> **状态**：已实施（2026-12-25）
> **基线分支**：`fix/ssa/language-frontends`（基于 `a49b70f538` 评估）
> **编制日期**：2026-12-25

---

## 一、重构背景与问题诊断

当前 `common/yak/ssa` 与 `common/yak/ssaapi` 围绕编译单元规划（CompileUnit Planning）和调度策略累积了明显的结构性债：

1. **规划契约被硬拆为两步，导致各前端分裂出 3 种实现**：
   - `ssa.UnitPartitioner` 拆出了 `PartitionCompileUnits(fs, files)` 和 `CompileUnitDependencies(fs, units)` 两个无状态方法，但生产代码（`ssaapi`）中唯一的调用点是 `common/yak/ssaapi/compile_units.go` 的 `buildCompileUnitPlanEdges`，永远顺序调用两者（仅 AST-only 模式下跳过依赖提取）。
   - 结果同样需要读源码做分区和依赖分析的 3 个前端演化出 3 套写法：
     - `go2ssa`：新增了旁路接口 `ssa.CompileUnitPlanner`（`PlanCompileUnits`），被迫同时维护 3 个导出方法；
     - `csharp2ssa`：在 `SSABuilder` 上挂了带 `sync.RWMutex` 的可变状态 `s.fileScans` 跨两次调用缓存扫描结果；
     - `java2ssa`：至今仍在两个方法里把所有 `.java` 文件各读一遍。
2. **能力接口碎片化（Capability Soup）与隐式三态陷阱**：
   - `ssa.Builder` 周边已堆出 6 个与编译单元规划/调度相关的接口（`UnitPartitioner`、`CompileUnitPlanner`、`SplitCyclePredeclarer`、`ConcurrentUnitBuilder`、`ConcurrentUnitPreHandler`、`MethodLookupBuilder`），其中 4 个是单方法返回 `bool` 的接口，运行时类型断言散落在 `ssa_compile_init.go`、`ssa_compile_fs.go`、`compile_units.go`、`compile_units_prehandler.go` 四处。
   - `ConcurrentUnitPreHandler` 存在反直觉的**隐式三态**：未实现时自动回退为 `ConcurrentUnitBuildEnabled()`（Java/Python/TS 借此隐式开启），实现并返回 `false` 时才强制关闭（Go），实现并返回 `true` 时强制开启（PHP）。
   - 嵌入 `ssa.Builder` 的装饰器/测试探针（如 `goDeclarationProbe`、`phpPrehandlerProbe`）会丢失所有可选接口，不得不手工重复转发。
3. **14 个语言前端的 Unit 规划覆盖度参差不齐**：
   - 目前仅 7 个语言（Go、Java、C#、Python、TS/JS、PHP、C）具备完整规划与静态依赖图；
   - 另外 7 个语言（**C++、Kotlin、Scala、Rust、Lua、Bash、Yak**）要么完全停留在默认目录分区，要么仅有局部启发式边，而它们在静态语义上**均具备实现或大幅完善 CompileUnit 规划的条件**。

---

## 二、目标架构设计

```mermaid
flowchart TB
    subgraph Core["common/yak/ssa（统一契约）"]
        B["ssa.Builder"]
        UP["UnitPlanner<br/>PlanCompileUnits(fs, files, UnitPlanOptions)"]
        CAP["CompileCapabilities()<br/>5 项显式布尔策略"]
        BASE["PreHandlerBase<br/>零值默认能力 + DefaultPartitionCompileUnits"]
        B --> UP
        B --> CAP
        BASE -.默认实现.-> B
    end

    subgraph Engine["common/yak/ssaapi（单一调度路径）"]
        PLAN["buildCompileUnitPlanEdges<br/>直调 PlanCompileUnits"]
        TOPO["topoCompileUnits<br/>读 caps.PredeclareSplitCycles"]
        CUT["restrictToEntryReachability<br/>读 caps.DependencyGraphComplete"]
        WORK["unitWorkerCounts / init<br/>读 caps.Concurrent* & DeferMethod*"]
        PLAN --> TOPO --> CUT --> WORK
    end

    subgraph Frontends["14 个语言前端"]
        G1["单次扫描核心<br/>Go / Java / C# / Kotlin / Scala"]
        G2["目录/文件 + 静态/动态边<br/>Python / TS / PHP / C / C++ / Lua / Bash / Yak"]
        G3["Crate/Module 树<br/>Rust"]
    end

    Core --> Engine
    Frontends --> Core
```

### 2.1 `common/yak/ssa` 接口定义

在 `common/yak/ssa/compile_unit.go` 中**删除**以下 6 个旧接口：
- `UnitPartitioner`
- `CompileUnitPlanner`
- `SplitCyclePredeclarer`
- `ConcurrentUnitBuilder`
- `ConcurrentUnitPreHandler`
- `MethodLookupBuilder`

替换为简洁、显式的统一契约：

```go
// UnitPlanOptions 控制 PlanCompileUnits 的工作范围。
// AST-only 且无入口裁剪时 IncludeDependencies 为 false，前端应跳过依赖扫描与无关配置文件读取。
type UnitPlanOptions struct {
	IncludeDependencies bool
}

// CompileCapabilities 声明语言前端的编译单元规划与并发调度策略。
// 零值代表最保守行为：串行 prehandler、串行 body build、即时 lookup、不预声明拆分环、非完整静态依赖图。
type CompileCapabilities struct {
	// DependencyGraphComplete 表示 PlanCompileUnits(..., IncludeDependencies: true)
	// 产出的静态依赖图（含 UnitRefKindDynamicAll 保守边）对于入口可达性裁剪是完备的。
	DependencyGraphComplete bool
	// ConcurrentUnitBuild 表示允许对独立编译单元并发构建库函数体。
	ConcurrentUnitBuild bool
	// ConcurrentUnitPreHandler 表示允许对独立编译单元并发执行 PreHandlerProject。
	// 该字段必须显式声明，不再从 ConcurrentUnitBuild 隐式推导。
	ConcurrentUnitPreHandler bool
	// DeferMethodBuildOnLookup 表示跨库 lookup 不在调用方 goroutine 顺手触发目标方法构建，
	// 统一交由调度器在目标库所属波次内 drain（仅在 ConcurrentUnitBuild == true 时生效）。
	DeferMethodBuildOnLookup bool
	// PredeclareSplitCycles 表示前端的 PreHandlerProject 仅做声明登记、幂等且不保留 AST，
	// 当大 SCC 被拆跨批次时，允许保留 Tarjan 顺序并对跨批次前向边提供方做声明前瞻。
	PredeclareSplitCycles bool
}

// UnitPlanner 是语言前端的统一编译单元规划入口。
type UnitPlanner interface {
	PlanCompileUnits(fs filesys_interface.FileSystem, files []string, opts UnitPlanOptions) ([]*CompileUnit, []UnitRef)
}
```

在 `common/yak/ssa/extra_file_analyzer.go` 中：
- `ssa.Builder` 嵌入 `UnitPlanner`，并增加 `CompileCapabilities() CompileCapabilities`。
- 导出 `ssa.DefaultPartitionCompileUnits(language ssaconfig.Language, fs filesys_interface.FileSystem, files []string) []*CompileUnit`。
- `*PreHandlerBase` 提供不解引用 receiver 的安全默认实现：
  - `CompileCapabilities() CompileCapabilities` 返回零值 `CompileCapabilities{}`；
  - `PlanCompileUnits(fs, files, _)` 返回 `DefaultPartitionCompileUnits("", fs, files), nil`。

> **边界说明**：`ssa.ProjectPreparer`、`fileBuildOrderer`、`projectFileClassifier`、`projectAntlrCacheProvider`、`ParseFileAST` 属于**携带具体行为/数据变换的扩展钩子**，而非布尔策略开关，保持原有扩展点形态不变。

### 2.2 `common/yak/ssaapi` 调度层收口

| 文件 | 改动说明 |
| --- | --- |
| `common/yak/ssaapi/compile_units.go` | `buildCompileUnitPlanEdges` 直接调用 `builder.PlanCompileUnits(fs, files, ssa.UnitPlanOptions{IncludeDependencies: dependencies})`；删除 `CompileUnitPlanner` 分支判断与 `predeclaresSplitCycles` 辅助函数，改用 `builder.CompileCapabilities().PredeclareSplitCycles`。 |
| `common/yak/ssaapi/compile_units_prehandler.go` | `unitWorkerCounts` 直接读取 `caps := c.LanguageBuilder.CompileCapabilities()`，**移除 `ConcurrentUnitPreHandler` 未实现时回退到 `ConcurrentUnitBuild` 的隐式逻辑**；`splitCycleDeclarations` 直接读取 `caps.PredeclareSplitCycles`。 |
| `common/yak/ssaapi/ssa_compile_init.go` | 改为读取 `c.LanguageBuilder.CompileCapabilities().DeferMethodBuildOnLookup`。 |
| `common/yak/ssaapi/ssa_compile_fs.go` | 改为一次性读取 `caps := c.LanguageBuilder.CompileCapabilities()` 设置 `SetConcurrentUnitBuild` 与 `SetDeferMethodBuildOnLookup`。 |
| `common/yak/ssaapi/compile_entry_reachability.go` | 改为读取 `c.LanguageBuilder.CompileCapabilities().DependencyGraphComplete`。 |
| `common/yak/ssaapi/go_declaration_reference_test.go` / `compile_units_parallel_test.go` | 删除 `goDeclarationProbe` / `phpPrehandlerProbe` 上手工转发的能力方法，直接依靠嵌入 `ssa.Builder` 自动透传。 |

---

## 三、现有 7 个已支持语言的迁移与优化

以下 7 个语言当前已具备完整静态依赖图，迁移至统一接口后能力位严格保持当前运行时语义：

| 语言 | `GraphComplete` | `ConcurrentBuild` | `ConcurrentPreHandler` | `DeferMethodLookup` | `PredeclareSplitCycles` | 迁移与优化要点 |
| --- | :---: | :---: | :---: | :---: | :---: | --- |
| **Go** (`go2ssa`) | `true` | `true` | `false` | `true` | `false` | 合并 `PlanCompileUnits`/`PartitionCompileUnits`/`CompileUnitDependencies` 为单一 `PlanCompileUnits`；`IncludeDependencies: false` 仅 `PackageClauseOnly` 且不读 `go.mod`，`true` 时单次 `ImportsOnly` 读文件头并读一次 `go.mod`。 |
| **Java** (`java2ssa`) | `true` | `true` | `true` | `true` | `false` | **升级为单次扫描**：读每个 `.java` 仅 1 次，在同一次读取中提取 `package` 以及轻量依赖事实（imports、qualified refs、`Class.forName`、`@SpringBootApplication`/`@ComponentScan` 扫描包、模板字面量；所有提取字符串均 `strings.Clone`，不持有整文件源码），消除二次读文件。显式声明 `ConcurrentUnitPreHandler: true`。 |
| **C#** (`csharp2ssa`) | `true` | `false` | `false` | `false` | `false` | 单次扫描的 `fileScans` 退化为 `PlanCompileUnits` 局部变量，**彻底删除 `SSABuilder.fileScans` 字段与 `csharpFileScanState`（含 `sync.RWMutex`）**；保留 `s.constructors.reset()`、`s.declaredTypes.reset()` 与 `s.prepareGlobalUsings(...)` 生命周期。 |
| **Python** (`python2ssa`) | `true` | `true` | `true` | `false` | `false` | 调用 `ssa.DefaultPartitionCompileUnits(ssaconfig.PYTHON, fs, files)`；仅当 `opts.IncludeDependencies` 时执行 `scanPyImportEdges`。显式声明 `ConcurrentUnitPreHandler: true`。 |
| **TS/JS** (`ts2ssa`) | `true` | `true` | `true` | `false` | `false` | 调用 `ssa.DefaultPartitionCompileUnits(ssaconfig.TS, fs, files)`；仅当 `opts.IncludeDependencies` 时扫描相对 import / `require` / 动态字面量 `import()`。显式声明 `ConcurrentUnitPreHandler: true`。 |
| **PHP** (`php2ssa`) | `true` | `false` | `true` | `false` | `false` | 调用 `ssa.DefaultPartitionCompileUnits(ssaconfig.PHP, fs, files)`；仅当 `opts.IncludeDependencies` 时扫描字面量 `include`/`require` 及 `__DIR__` 拼接，并对动态路径发 `UnitRefKindDynamicAll`。 |
| **C** (`c2ssa`) | `true` | `false` | `false` | `false` | `false` | 将 `#include` 扫描与路径解析辅助函数下沉到 `common/yak/cfamily/cunit`（与 C++ 复用）；`PlanCompileUnits` 按 `opts.IncludeDependencies` 决定是否扫描。 |

---

## 四、重点补齐：当前未完善但可支持的 7 个语言实施方案

目前 **C++、Kotlin、Scala、Rust、Lua、Bash、Yak** 这 7 个语言尚未实现完整 CompileUnit 规划（或缺少精准分区/动态保守边）。下面按语言逐一说明现状、实现方案、边界策略与能力位演进。

### 4.1 C++ (`cpp2ssa`) — 可完整支持（`DependencyGraphComplete: true`）

- **现状**：未实现 `PlanCompileUnits`，仅走默认目录分区，无 `#include` 依赖边；`builder.go` 中留有 `TODO(entry-reachability)`。
- **实现方案**：
  1. **下沉公共模块**：将 `common/yak/c2ssa/compile_unit.go` 中的 `readUnitSourceRaw`、`hasMacroInclude`、`resolveCInclude` 抽到 `common/yak/cfamily/cunit`（参数化支持的文件扩展名和候选头扩展名），供 `c2ssa` 与 `cpp2ssa` 共用。
  2. **单元分区**：按目录分区 `dir:<normalized-dir>`。
     - 常规 C++ 项目：`.cpp` / `.cc` / `.cxx` 与被纳入的头文件按目录归组；
     - Header-only 项目（仅含 `.hpp` / `.hxx` / `.hh` / `.h`）：头文件同样按目录入单元。
  3. **依赖提取（`IncludeDependencies: true`）**：
     - 对所有 C++ 源码与头文件（`.cpp`/`.cc`/`.cxx`/`.hpp`/`.hxx`/`.hh`/`.h`）优先走 `readUnitSourceRaw` 扫描 `#include "..."` 和 `#include <...>`（复用 `preprocess.JoinLogicalLines` + `preprocess.ParseIncludePath`）；
     - 仅当存在宏展开 include（`#include MACRO_PATH`）时回退 `ssa.ReadUnitSource`（触发预处理展开）；
     - 解析顺序：项目相对路径 → 相对当前文件目录 → 无扩展名候选（`.hpp/.hxx/.hh/.h/.cpp/.cc/.cxx/.c`）→ 目录级回退（头文件目录对应的编译单元）；
     - 产出 `UnitRef{From: unit.Key, To: to, Kind: "include", Raw: raw}`。
  4. **能力位**：`CompileCapabilities{DependencyGraphComplete: true}`。

### 4.2 Kotlin (`kotlin2ssa`) — 可完整支持（`DependencyGraphComplete: true`）

- **现状**：未实现 `PlanCompileUnits`，仅走默认目录分区，无包或 import 边；`builder.go` 留有 `TODO(entry-reachability)`。但 `kotlin2ssa` 已有完整的 `package` 和 `import`（含 `.*` 与 `as Alias`）解析模型。
- **实现方案（单次扫描）**：
  1. **单次源码扫描**：在 `common/yak/kotlin/kotlin2ssa/compile_unit.go` 新增 `scanKotlinFile(src string)`（轻量正则/词法，跳过注释与字符串字面量）：
     - 始终提取：`package` 声明（支持反引号标识符如 ``package a.`in`.b``，行末分号可选）；
     - 当 `opts.IncludeDependencies == true` 时同一次读取提取：
       - `import a.b.C`、`import a.b.*`、`import a.b.C as Alias`（去掉 `as ...` 与末尾 `.*`）；
       - 源码中类似 Java 的全限定引用（如 `com.example.util.Helper.run()`）。
  2. **单元分区**：
     - `.kt` 文件：有 `package` 声明的归入 `kotlin:<pkg>`（`Path: ssa.PackagePath(pkg)`）；无 `package` 声明的归入 `dir:<dir>`；
     - `.kts` 脚本文件：归入 `dir:<dir>`（或 `script:<path>`），避免与普通包混在一起；
     - 对无包大目录可复用类似 `javaMaxFilesPerUnit` 的分片机制，防止单目录阻塞并发。
  3. **依赖提取**：
     - 构建 `packageToKey` 映射（`kotlin:<pkg>` → unit key），按最长包前缀解析 `import`（`Kind: "import"`）和全限定引用（`Kind: "qualified"`）；
     - 外部 JDK / Kotlin stdlib / 第三方 jar 不在 `packageToKey` 内，自然忽略（与 Java 一致）。
  4. **能力位**：`CompileCapabilities{DependencyGraphComplete: true}`。

### 4.3 Scala (`scala2ssa`) — 升级为包级分区 + 精确 import / 祖先包边

- **现状**：`scala2ssa/compile_unit.go` 按目录分区，依赖边用 `object`/`class` 名称与标识符正则启发式匹配（易误连成大环），且 `DependencyGraphComplete: false`。
- **实现方案（单次扫描）**：
  1. **单次源码扫描**：提取 Scala 特有的包与导入语法：
     - 包声明：支持顶层 `package a.b.c`、链式 `package a\npackage b`、花括号嵌套 `package a { package b { ... } }` 以及 `package object foo`；
     - 当 `opts.IncludeDependencies == true` 时同时提取：
       - `import a.b.C`、`import a.b.{C, D => E}`、`import a.b._`（Scala 2）与 `import a.b.*`（Scala 3）；
       - 祖先包可见性：Scala 中处于 `package a.b.c` 的代码无需 `import` 即可直接访问 `package a.b` 和 `package a` 的定义；
       - 全限定名引用（如 `a.b.Obj.fn(...)`）。
  2. **单元分区**：
     - 单顶层包的 `.scala` 文件归入 `scala:<pkg>`（`Path: ssa.PackagePath(pkg)`）；
     - 含多个并列花括号包的文件归入其首个主包（或 `dir:<dir>`），并将该文件声明的所有包都注册进 `packageToKey`（同 C# 多 namespace 策略）；
     - 无包文件归入 `dir:<dir>`。
  3. **依赖提取**：
     - 展开花括号导入列表（如 `import a.b.{X, Y}` 拆为 `a.b.X`、`a.b.Y`）后按 `packageToKey` 解析（`Kind: "import"`）；
     - 对每个 `scala:a.b.c`，若项目中存在 `scala:a.b` 或 `scala:a`，自动补边 `Kind: "enclosing-package"`；
     - 全限定引用匹配 `packageToKey`（`Kind: "qualified"`）；
     - 若需兼容现有无包/隐式 `object` 调度测试，可保留针对未声明包目录的轻量对象引用兜底。
  4. **能力位**：
     - 保留 `PredeclareSplitCycles: true`；
     - `DependencyGraphComplete`：待上述精确包分区 + 花括号导入 + 祖先包边 + 全限定引用全部落地并验证无漏边后，评估升级为 `true`（若需进一步覆盖 `given`/隐式导入边界则先保持 `false` 并在矩阵测试注明边界）。

### 4.4 Rust (`rust2ssa`) — 从目录启发式升级为 Cargo + Module 树规划

- **现状**：`rust2ssa/compile_unit.go` 已实现基于 `main.rs`/`lib.rs` 识别 crate root、把含 `crate::`/`super::` 的子目录合并到 crate root、并输出 `parent -> child` 的 `module` 边；但未解析 `Cargo.toml`（workspace 多 crate / 自定义入口路径）、未解析显式 `mod foo;` / `#[path = "..."]`、未提取跨 crate `use` 边。
- **实现方案（单次扫描）**：
  1. **`Cargo.toml` 识别**：
     - 将 `Cargo.toml` 归入 `resource:cargo` 单元（类比 Go 的 `resource:go.mod`）；
     - 单次读取解析 `[package] name`、`[lib] name/path`、`[[bin]] path`、`[workspace] members` 及 `[dependencies]` 中的本地 `path = "..."` 依赖；
     - 无 `Cargo.toml` 时保留现有 `main.rs` / `lib.rs` 目录启发式。
  2. **单次 `.rs` 扫描与分区**：
     - 一次读取每个 `.rs` 文件，同时收集：
       - 模块声明：`mod foo;` 以及带路径属性的 `#[path = "rel/file.rs"] mod foo;`；
       - 导入/引用：`use crate::...`、`use super::...`、`use <other_crate>::...`、`extern crate <other_crate>`；
       - 动态/宏信号：`include!(...)`、`include_str!`（仅 `include!` 影响源码树）。
     - 保留对强耦合 `crate::`/`super::` 子目录与 crate root 的归并策略（或建双向边形成 SCC，确保 `rust2ssa` 现有跨文件解析不退化）。
  3. **依赖提取（`IncludeDependencies: true`）**：
     - 显式 `mod foo;` 解析到同级 `foo.rs`、`foo/mod.rs` 或 `#[path = ...]` 目标单元（`Kind: "mod"`）；
     - workspace 本地 crate 依赖解析 `use <dep_crate>::...` → 目标 crate 单元（`Kind: "crate-dep"`）；
     - 若文件包含 `include!(...)` 等无法静态定位目标的源码包含宏，发 `UnitRefKindDynamicAll`。
  4. **能力位**：
     - 第一阶段先保持 `DependencyGraphComplete: false`（因 `build.rs`、`#[cfg]`、过程宏可能引入非标准源码路径），重点交付准确的 crate/module 分区和拓扑排序；
     - 若后续验证无宏/条件编译漏边且通过 `UnitRefKindDynamicAll` 兜底，可再评估开启 `DependencyGraphComplete: true`。

### 4.5 Lua (`lua2ssa`) — 补齐 `dofile`/`loadfile` 与动态保守边（可升级为 `DependencyGraphComplete: true`）

- **现状**：`lua2ssa/modules.go` 已实现单文件 `lua:<path>` 分区和字面量 `require("a.b")` 边；但遇到 `package.path = ...` 时直接 `return nil` 丢弃所有边，且未检测非字面量 `require(var)`、`dofile`、`loadfile`，故 `DependencyGraphComplete: false`。
- **实现方案（对齐 PHP 的 `UnitRefKindDynamicAll` 机制）**：
  1. **单元分区**：保持每文件独立单元 `lua:<normalized-path>`（`DeclaredLibrary: true`），满足同目录下 chunk 互引和顺序敏感需求。
  2. **依赖提取（`IncludeDependencies: true`）**：
     - 字面量 `require("a.b")` / `require 'a.b'` → 复用现有无歧义 `p.lua` / `p/init.lua` 查找，发 `Kind: "require"` 边；
     - 新增字面量 `dofile("x.lua")` / `loadfile("x.lua")` → 相对当前文件目录及项目根查找，发 `Kind: "dofile"` / `"loadfile"` 边；
     - **动态保守边（替代原有的 `return nil`）**：在以下场景保留已有静态边的同时，追加 `UnitRef{From: u.Key, Kind: ssa.UnitRefKindDynamicAll, Raw: f}`：
       1. 文件修改了 `package.path` / `package.searchers` / `package.loaders`；
       2. 存在动态参数调用（总 `require`/`dofile`/`loadfile` 调用数 > 字面量匹配数，跳过注释与字符串内部，方式同 PHP 的 `hasDynamicPHPInclude`）。
     - 每次 `PlanCompileUnits` 开头重置 `s.modules = nil`，仅在 `IncludeDependencies: true` 且存在静态模块边时绑定新 `luaModules` 实例，避免跨项目残留。
  3. **能力位**：`CompileCapabilities{DependencyGraphComplete: true}`（静态项目可精确入口裁剪，动态项目由 `UnitRefKindDynamicAll` 自动保守全量编译）。

### 4.6 Bash (`bash2ssa`) — 基于 `mvdan/sh` AST 提取 `source`/`.`（可升级为 `DependencyGraphComplete: true`）

- **现状**：`bash2ssa` 无 `PlanCompileUnits`，走默认目录分区；但 `bash2ssa/source.go` 已明确只解析项目内相对路径的静态 `source` / `.`，且 Bash 使用轻量的 `mvdan.cc/sh/v3/syntax` 解析器（无 ANTLR 开销，天然准确跳过注释和 heredoc）。
- **实现方案**：
  1. **单元分区**：
     - 按单脚本独立单元 `bash:<normalized-path>`（或 `dir:<dir>`；推荐使用 `bash:<normalized-path>`，因为同目录下的 `main.sh` 和 `util.sh` 常存在互相或链式 `source`，单文件单元能让拓扑序与入口裁剪精确到脚本级别）。
  2. **依赖提取（`IncludeDependencies: true`）**：
     - 使用 `syntax.NewParser(syntax.Variant(syntax.LangBash))` 轻量遍历每个脚本的 `CallExpr`（每文件仅读 1 次）：
       - 命中命令名 `source` 或 `.` 且有参数 `Args[1]` 时：
         - **纯静态相对路径**（复用 `staticWord`，如 `source ./lib/util.sh`、`. lib/core.sh`）→ 相对当前脚本目录及项目根解析，发 `Kind: "source"` 边；
         - **常见脚本相对目录惯用法**（`source "$(dirname "$0")/lib.sh"`、`source "${BASH_SOURCE[0]%/*}/lib.sh"`）→ 归一化为相对当前脚本目录路径解析，发 `Kind: "source"` 边；
         - **绝对路径**（如 `/etc/profile`）：若命中项目内文件则连边，否则视为宿主机外部文件忽略（与 `source.go` 一致）；
         - **其他动态展开**（如 `source "$f"`、`source "${APP_DIR}/init.sh"`）→ 发 `UnitRef{From: u.Key, Kind: ssa.UnitRefKindDynamicAll, Raw: file}`。
  3. **能力位**：`CompileCapabilities{DependencyGraphComplete: true}`。

### 4.7 Yak (`yak2ssa`) — 提取 `include` 边并明确与 `--entry` 根语义的边界

- **现状**：`yak2ssa` 无 `PlanCompileUnits`，走默认目录分区；同时 `ssaapi` 为 Yak 保留了历史上的 `hasYakEntryFiles()` / `yakRootFiles()` 根选择语义（入口文件作执行根，被 `include` 的文件按需加载，不主动进入 `FileList`）。
- **实现方案**：
  1. **单元分区**：
     - 保持 `dir:<normalized-dir>`（复用 `DefaultPartitionCompileUnits(ssaconfig.Yak, fs, files)`），确保 `yak2ssa/project_order.go` 的 `fileBuildOrderer` 在同目录单元内重排文件的机制完全兼容。
  2. **依赖提取（`IncludeDependencies: true`）**：
     - 在 `common/yak/yak2ssa/compile_unit.go` 扫描 `include` 语句（跳过行注释 `//`、块注释 `/* */` 及字符串内部）：
       - 字面量 `include "rel/path.yak"` / ``include `rel/path.yak` `` → 相对当前文件目录及项目根查找 `.yak` / `.yaklang` 目标单元，发 `UnitRef{From: unit.Key, To: to, Kind: "include", Raw: raw}`；
       - 非字面量 `include expr` → 发 `UnitRef{From: unit.Key, Kind: ssa.UnitRefKindDynamicAll, Raw: file}`。
  3. **能力位与 `--entry` 兼容策略（需决策确认）**：
     - **推荐分两步**：
       - 第一步先交付 `PlanCompileUnits` 依赖图（改善全量编译时的跨目录拓扑序与内存窗口），暂保持 `DependencyGraphComplete: false`，完全不破坏现有 `hasYakEntryFiles()` 的根选择与 `FileList` 语义；
       - 第二步如希望 Yak 的 `--entry` 也在 `preHandlerFiles` 阶段做图级裁剪，需同步协调 `yakRootFiles()` 与 `restrictToEntryReachability()`（保留 `handlerFiles` 仅为入口根、仅对 `preHandlerFiles` 做前向闭包裁剪），验证所有 Yak `--entry` 回归测试后再开启 `DependencyGraphComplete: true`。

---

## 五、测试方案设计（核心：构造 VirtualFS 验证 Plan 与 Unit）

测试体系以 **“构造 `filesys.NewVirtualFs()` → 驱动规划器 → 严格断言 `Units` / `Edges` / `Order` / 读取次数”** 为核心，分 4 层覆盖全部 14 种语言和整个调度机制。

### 5.1 Layer 1：能力矩阵与调度器机制测试（`common/yak/ssaapi`）

1. **升级 `common/yak/ssaapi/compile_unit_graph_matrix_test.go`**：
   - 将原 `TestEntryReachabilityLanguageMatrix` 升级为 **`TestCompileCapabilitiesLanguageMatrix`**：
     - 为全部 14 个注册语言维护一张权威能力期望表 `expectedCompileCapabilities[ssaconfig.Language]`，校验 5 个字段完全匹配；
     - 校验不变量：
       - 若 `DeferMethodBuildOnLookup == true`，则 `ConcurrentUnitBuild` 必须为 `true`；
       - `DependencyGraphComplete == false` 的语言必须在不支持原因表中有明确文档记录，反之亦然；
       - 零值 `&SSABuilder{}`（不经 `CreateBuilder`）调用 `CompileCapabilities()` 与 `PlanCompileUnits()` 不 panic。
2. **新增 `TestUnitWorkerCountsFromCapabilities`**（`compile_units_parallel_test.go` 或独立测试文件）：
   - 构造 fake `Builder` 覆盖全部组合：
     - `{ConcurrentUnitBuild: true, ConcurrentUnitPreHandler: false}`（Go 模式）→ `prehandleWorkers == 1, buildWorkers == N, drainUnscheduled == false`；
     - `{ConcurrentUnitBuild: true, ConcurrentUnitPreHandler: true}`（Java/Python/TS 模式）→ `prehandleWorkers == N, buildWorkers == N, drainUnscheduled == false`；
     - `{ConcurrentUnitBuild: false, ConcurrentUnitPreHandler: true}`（PHP 模式）→ `prehandleWorkers == N, buildWorkers == 1, drainUnscheduled == true`；
     - `{}`（全串行模式）→ `prehandleWorkers == 1, buildWorkers == 1, drainUnscheduled == true`；
   - **装饰器透传测试**：用 `type wrapper struct { ssa.Builder }` 包装真实前端（如 Go / Java / PHP / Scala），验证无需重写任何方法即可自动透传 `CompileCapabilities()` 和 `PlanCompileUnits()`。
3. **拆分环预声明与入口裁剪机制测试**：
   - 更新 `compile_entry_reachability_test.go` 改为配置 `CompileCapabilities{DependencyGraphComplete: ...}`；
   - 新增/验证 `PredeclareSplitCycles: true` 与 `false` 对比测试：同一环状图在 `true` 时保留 Tarjan 弹出序并触发 `splitCycleDeclarations` 前瞻，在 `false` 时按字典序排序且不触发前瞻。

### 5.2 Layer 2：全 14 语言 VirtualFS → Plan/Unit 通用契约套件（`common/yak/ssaapi/compile_units_test.go`）

复用并强化 `countingPlanFS`（包装 `*filesys.VirtualFS`，同时统计 `ReadFile` 与 `ReadFileRaw` 次数），新增 **`TestCompileUnitPlanAllLanguagesContract`** 表驱动测试，对**全部 14 种语言**逐一执行以下 5 项通用断言：

1. **完整规划断言（`IncludeDependencies: true`）**：
   - 断言 `plan.Units` 的完整 key 集合、每个 unit 的 `Files`、`Path`、`Language`、`LibraryName` / `LibraryNames`、`DeclaredLibrary`；
   - 断言 `plan.Edges` 包含所有预期 `UnitRef{From, To, Kind, Raw}`，且无自环（`From != To`）、无重复边；
   - 断言 `plan.Order` 满足依赖拓扑序（被依赖方严格排在引用方之前）。
2. **AST-only 契约断言（`IncludeDependencies: false`）**：
   - 断言 `plan.Edges` 为空；
   - 断言 `plan.Units` 的 key 集合和文件划分与完整模式完全一致；
   - 断言未读取无关文件（例如 Go 不读 `go.mod`，Rust 不读 `Cargo.toml`，仅按目录分区的语言不读任何源码文件，读取计数为 `0`）。
3. **单次读取不变量断言**：
   - 在完整模式下，对任意源码文件 `f`，断言 `fs.reads[f] <= 1`（彻底锁死 Go / Java / C# / Kotlin / Scala / C++ / Rust / Lua / Bash / Yak 不出现二次读盘）。
4. **环合并（SCC）断言**：
   - 对具备依赖边的语言，构造 `A ↔ B` 互引 VirtualFS，断言 `plan.Order` 将 `A` 和 `B` 归入同一个 SCC 切片。
5. **同一 Builder 跨项目复用隔离断言**：
   - 同一个 `builder := create()` 实例先后对项目 `vf1` 和 `vf2` 调用 `PlanCompileUnits(..., IncludeDependencies: true)`，断言第二次返回的 `Units` / `Edges` 中不包含任何 `vf1` 的路径、包名或全局依赖残留。

### 5.3 Layer 3：各语言 VirtualFS 测试用例矩阵（重点细化）

#### A. 新补齐 / 深度改造的 7 个语言专项 FS 测试清单

| 语言 | 构造的 VirtualFS 文件树与关键内容 | 期望 `plan.Units` | 期望 `plan.Edges` | 期望 `plan.Order` 与附加断言 |
| --- | --- | --- | --- | --- |
| **C++** | `src/main.cpp`: `#include "../include/util.hpp"`<br/>`include/util.hpp`: `#include "base.hpp"`<br/>`include/base.hpp`: `int base();`<br/>`extra/unused.cpp`: `int unused();` | `dir:src`, `dir:include`, `dir:extra`（另加一组 header-only FS：`a/a.hpp` include `b/b.hpp`） | `dir:src -> dir:include` (`include`, `../include/util.hpp`) | `dir:include` 在 `dir:src` 之前；每个文件 `reads <= 1`；入口 `src/main.cpp` 裁剪后仅留 `dir:src` + `dir:include`，丢弃 `dir:extra`；额外测宏 `#include HDR` 回退预处理场景 |
| **Kotlin** | `src/app/Main.kt`: `package com.app\nimport com.core.Helper as H\nimport com.util.*`<br/>`src/core/Helper.kt`: `package com.core\nval x = com.base.Base.id()`<br/>`src/util/Tools.kt`: `package com.util`<br/>`src/base/Base.kt`: `package com.base`<br/>`scripts/run.kts`: `println(1)` | `kotlin:com.app`, `kotlin:com.core`, `kotlin:com.util`, `kotlin:com.base`, `dir:scripts` | `kotlin:com.app -> kotlin:com.core` (`import`)<br/>`kotlin:com.app -> kotlin:com.util` (`import`)<br/>`kotlin:com.core -> kotlin:com.base` (`qualified`) | `com.base` 在 `com.core` 前，`com.core`/`com.util` 均在 `com.app` 前；每 `.kt` 文件 `reads == 1`；入口 `Main.kt` 裁剪掉 `scripts/run.kts` |
| **Scala** | `src/app/Main.scala`: `package com.app\nimport com.lib.{A, B => B2}`<br/>`src/lib/Types.scala`: `package com.lib\nclass A; class B`<br/>`src/sub/Child.scala`: `package com.lib.sub\nobject Child { val a = new A }`<br/>（另加 A↔B 互引环 FS） | `scala:com.app`, `scala:com.lib`, `scala:com.lib.sub` | `scala:com.app -> scala:com.lib` (`import`)<br/>`scala:com.lib.sub -> scala:com.lib` (`enclosing-package`) | `scala:com.lib` 在 `scala:com.app` 与 `scala:com.lib.sub` 之前；环测试验证 Tarjan 弹出序（因为 `PredeclareSplitCycles: true`）；每文件 `reads == 1` |
| **Rust** | `Cargo.toml`: workspace `[members = ["app", "core"]]`<br/>`app/Cargo.toml`: `name = "app"`, `core = { path = "../core" }`<br/>`app/src/main.rs`: `mod helper; use core::run;`<br/>`app/src/helper.rs`: `pub fn h() {}`<br/>`core/Cargo.toml`: `name = "core"`<br/>`core/src/lib.rs`: `pub fn run() {}` | `resource:cargo`、app crate 单元、helper 模块单元（或合并后的 crate root）、core crate 单元 | `app -> core` (`crate-dep`)；显式 `mod` 边与 `#[path = "..."]` 边 | `core` 排在 `app` 之前；子目录引用 `crate::` 时正确归并/建边；AST-only 模式不读 `Cargo.toml`（若独立分区不依赖它）或确保读取次数 `<= 1` |
| **Lua** | **FS 1（纯静态）**：<br/>`main.lua`: `local a = require("lib.a"); dofile("ext/b.lua")`<br/>`lib/a.lua`: `return {}`<br/>`ext/b.lua`: `return {}`<br/>`dead.lua`: `return {}`<br/>**FS 2（动态）**：<br/>`main.lua`: `require(name)` / `package.path = ...` | `lua:main.lua`, `lua:lib/a.lua`, `lua:ext/b.lua`, `lua:dead.lua` | FS 1: `lua:main.lua -> lua:lib/a.lua` (`require`), `lua:main.lua -> lua:ext/b.lua` (`dofile`)<br/>FS 2: 保留静态边 + `UnitRef{From: "lua:main.lua", Kind: UnitRefKindDynamicAll}` | FS 1: `lib/a.lua` 和 `ext/b.lua` 在 `main.lua` 前，入口 `main.lua` 裁剪掉 `dead.lua`；<br/>FS 2: 入口裁剪保守保留 `dead.lua`；跨项目复用 `s.modules` 无残留 |
| **Bash** | **FS 1（纯静态）**：<br/>`main.sh`: `source ./lib/util.sh`<br/>`lib/util.sh`: `. "$(dirname "$0")/core.sh"`<br/>`lib/core.sh`: `f() { echo 1; }`<br/>`other/unused.sh`: `echo 0`<br/>**FS 2（动态）**：<br/>`main.sh`: `source "$TARGET"` | `bash:main.sh`, `bash:lib/util.sh`, `bash:lib/core.sh`, `bash:other/unused.sh` | FS 1: `bash:main.sh -> bash:lib/util.sh` (`source`), `bash:lib/util.sh -> bash:lib/core.sh` (`source`)<br/>FS 2: `UnitRef{From: "bash:main.sh", Kind: UnitRefKindDynamicAll}` | FS 1: `core.sh` → `util.sh` → `main.sh`，入口 `main.sh` 裁剪掉 `other/unused.sh`；<br/>FS 2: 入口裁剪保留全部脚本；注释里的 `# source foo.sh` 不误报边 |
| **Yak** | **FS 1（纯静态）**：<br/>`app/main.yak`: `include "../lib/util.yak"`<br/>`lib/util.yak`: `fn = () => 1`<br/>`other/dead.yak`: `x = 1`<br/>**FS 2（动态）**：<br/>`app/main.yak`: `include targetPath` | `dir:app`, `dir:lib`, `dir:other` | FS 1: `dir:app -> dir:lib` (`include`, `../lib/util.yak`)<br/>FS 2: `UnitRef{From: "dir:app", Kind: UnitRefKindDynamicAll}` | FS 1: `dir:lib` 在 `dir:app` 前；注释/字符串内 `include` 不误报；同时回归验证 Yak 现有 `--entry` 根语义测试全部通过 |

#### B. 已有 7 个语言的测试迁移与增强清单

| 语言 | 需更新的现有测试文件 | 需新增/强化的测试点 |
| --- | --- | --- |
| **Go** | `common/yak/go2ssa/compile_unit_packages_test.go`、`common/yak/ssaapi/compile_units_test.go` | 改调 `PlanCompileUnits(..., opts)`；保留并验证 `TestCompileUnitPlanGoReadsHeadersOnce`（单次读 + AST-only 不读 `go.mod` + 混合 `pkg`/`pkg_test`）。 |
| **Java** | `common/yak/java/java2ssa/{compile_unit_dependencies_test,compile_unit_shard_test,compile_cost_test,project_prepare_test}.go` | **新增 `TestJavaPlanCompileUnitsReadsSourcesOnce`**：用 `countingPlanFS` 断言 `.java` 源码读取次数严格为 `1`（AST-only 仅提 package、不扫模板和全限定引用）；验证 JSP 资源单元与 `java:<pkg>` 双向边及分片不变。 |
| **C#** | `common/yak/csharp/csharp2ssa/{global_using_test,declared_type_state_test}.go` | **新增 `TestCSharpPlanCompileUnitsSingleReadAndStateless`**：验证每个 `.cs` 文件读取次数严格为 `1`；验证删掉 `s.fileScans` 后连续规划两个项目无任何状态污染；验证 `global using` 目标边与多 namespace 归属正确。 |
| **Python** | `common/yak/python/test/compile_unit_imports_test.go` | 迁移至 `PlanCompileUnits`；补充 `IncludeDependencies: false` 读取次数为 `0` 与完整模式 `reads == 1` 断言。 |
| **TS/JS** | `common/yak/ssaapi/compile_units_test.go`（及 `ts2ssa` 包内补单测） | 补充 `.ts`/`.tsx`/`.js`/`.jsx` + `index.ts` 解析 + `IncludeDependencies: false` 读取 `0` 次测试。 |
| **PHP** | `common/yak/php/php2ssa/compile_unit_test.go` | 迁移至 `PlanCompileUnits`；验证静态 `require`/`__DIR__` 拓扑序与动态 `include $x` 发 `UnitRefKindDynamicAll`。 |
| **C** | `common/yak/c2ssa/{compile_unit_dependencies_test,compile_unit_dependencies_equiv_test}.go` | 迁移至 `PlanCompileUnits`（含 `cfamily/cunit` 公共单测），验证 raw read 优先、宏 include 回退预处理、AST-only 读取 `0` 次。 |

---

## 六、分阶段实施顺序与验收标准

### 阶段划分（建议按 PR/Commit 拆分为清晰步骤）

1. **Step 1：重构 `ssa` 核心契约与 `ssaapi` 调度层 + 迁移已有 7 语言 + 基础机制测试**
   - 删除 6 个旧接口，落地 `UnitPlanner` + `CompileCapabilities` + `DefaultPartitionCompileUnits`；
   - 收口 `ssaapi` 5 个调度文件；
   - 迁移 Go / Java（单次读）/ C#（去 `fileScans` 缓存）/ Python / TS / PHP / C + 7 个未完善语言先行适配 `CompileCapabilities()` 编译通过；
   - 落地 Layer 1 能力矩阵测试与调度器测试、以及 Java / C# / Go 单次读取测试。
2. **Step 2：逐一补齐 C++ / Kotlin / Lua / Bash 的 `PlanCompileUnits` 与入口可达性支持**
   - 下沉 `cfamily/cunit` 落地 C++；
   - 落地 Kotlin 单次扫描包+import 规划；
   - 升级 Lua 补齐 `dofile`/`loadfile` + `UnitRefKindDynamicAll`；
   - 落地 Bash 基于 `mvdan/sh` 的 `source`/`.` + `UnitRefKindDynamicAll`；
   - 同步更新能力矩阵测试及 Layer 2/3 VirtualFS 测试。
3. **Step 3：完善 Scala / Rust / Yak 的 `PlanCompileUnits`**
   - Scala 升级包分区 + 花括号导入 + 祖先包可见性边；
   - Rust 补齐 `Cargo.toml` workspace + `mod` / `#[path]` / 跨 crate `use` 边；
   - Yak 落地 `include` 边（按策略处理与 `hasYakEntryFiles()` 的兼容）；
   - 补全 14 语言全覆盖 VirtualFS 契约测试。
4. **Step 4：同步文档与最终门禁验证**
   - 更新 `docs/design/ssa-parallel-unit-compile.md`、`docs/ssa-compile-entry-reachability.md`、`docs/design/ssa-frontend.md`、`common/yak/ssaapi/docs/ssa-streaming-compile-memory-plan.md` 中的旧接口名与能力表。

### 验收标准（Quality Gates）

- **旧接口零残留**：Go 代码不再引用旧接口 `UnitPartitioner`、`CompileUnitPlanner`、`SplitCyclePredeclarer`、`ConcurrentUnitBuilder`、`MethodLookupBuilder`、旧 pre-handler 能力和旧 `PartitionCompileUnits` / `CompileUnitDependencies` 方法；`CompileCapabilities.ConcurrentUnitPreHandler` 是新能力字段。
- **单次扫描硬指标**：`TestCompileUnitPlanAllLanguagesContract` 中全部 14 种语言在 `IncludeDependencies: true` 下每源码文件 `reads <= 1`，在 `IncludeDependencies: false` 下 `edges == nil` 且无多余配置/依赖读取。
- **实施验证记录**（遵循 `AGENTS.md` 缓存与输出目录规范）：
  - `go build -o "$RUN/yak" ./common/yak/cmd/yak.go` 编译通过（2026-12-25）。
  - 14 个语言前端测试包及 `cfamily/cunit` 可通过；能力矩阵、14 语言契约、环与 builder 复用隔离、调度器定向测试通过。
  - `scripts/ssa-test.sh -count=1 -timeout 5m ./common/yak/ssa/...` 全量通过（103s）。
  - `scripts/ssa-test.sh -count=1 -timeout 12m ./common/yak/ssaapi` 全量通过（171.348s）；`ssareducer`、`ssaconfig`、`ssatest` 与 8 个语言入口可达性测试通过。
  - `scripts/ssa-test.sh -race` 定向编译单元、入口可达性与调度测试通过（3.670s，总耗时包含 race 重编译 658s）。
  - Bash 入口可达性旧回退测试已改为静态依赖裁剪断言，并新增动态 `source` 保留全部单元测试。
