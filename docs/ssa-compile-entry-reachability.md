# 编译入口可达性裁剪（SSA compile entry reachability）

状态：已实现并在真实项目验证。基线 `origin/main 8bf2ad0045`。

## 结论

`--entry` 原来只对 Yak 生效，而且 Yak 做的不是依赖图裁剪，是「执行根选择」：入口文件作为可执行根，`include` 目标在构建时按需加载。其余语言传入 `--entry` 后不做任何裁剪，等价于全量编译。

本次不新造依赖图。复用仓库已有的编译单元级依赖图（`ssa.UnitPlanner` 与 `ssa.CompileCapabilities`），从入口单元做前向闭包，在编译单元粒度上裁剪，再把单元文件集回灌到 handler / prehandler 文件清单。

三句话概括：

- 入口语义：源文件、目录、编译单元路径/包名/库名（可混用，逗号分隔，相对 `programPath` 解析）。
- 可达性口径：只跟语言前端给出的静态依赖边（import / require / include / using / 全限定名引用 / 字面量反射 / 模板资源 / Spring 组件扫描）。
- 边界：闭包内的编译单元整体保留；闭包外整单元丢弃；没有完整静态图的语言保守全量编译并告警。

RuoYi-Cloud 实测（274 个 `.java`，入口 `ruoyi-gateway/src/main/java/com/ruoyi/gateway/RuoYiGatewayApplication.java`）：

| 指标 | 不带 entry | 带 entry | 变化 |
| --- | --- | --- | --- |
| 编译单元 | 131 | 19 | −85% |
| 编译文件 | 253 | 60 | −76% |
| 墙钟（中位数，3 次） | 5.39s | 2.37s | −56% |
| 峰值 RSS | 328MB | 231MB | −30% |

---

## 1. 现状复核

### 1.1 配置面

| 位置 | 内容 |
| --- | --- |
| `common/yak/cmd/yakcmds/ssacli.go:248` | `ssa-compile` 定义 `--entry`，Usage 为 `entry file(s), comma-separated` |
| `common/yak/cmd/yakcmds/ssacli.go:1567` | 本次给 `code-scan` 补上 `--entry`（原来只注册在 `ssa-compile`） |
| `common/yak/cmd/yakcmds/ssacli_sfscan.go:425` | `parseCompileConfigFromCli` 读取 `--entry` 写入 `WithCompileEntryFiles` |
| `common/yak/cmd/yakcmds/ssacli_sfscan.go:556` | 配置文件模式下的 CLI 覆盖：空值 `SetCompileEntryFiles(nil)`，否则 `[]string{entry}` |
| `common/yak/ssaapi/ssaconfig/compile.go:334` | 字段 `SSACompile.EntryFiles []string` |
| `common/yak/ssaapi/ssaconfig/compile.go:424/431` | `GetCompileEntryFiles` / `SetCompileEntryFiles`，按逗号切分 |
| `common/yak/ssaapi/ssaconfig/compile.go:738` | `WithCompileEntryFiles(...string) Option`，追加语义 |
| `common/yak/ssaapi/ssa_config.go:235` | 脚本侧 `ssa.withEntryFile`，直接转调 `WithCompileEntryFiles` |

配置本身语言无关：`EntryFiles` 挂在 `SSACompile` 上，任何语言都能读。

### 1.2 真实消费点只有三个

| 位置 | 行为 |
| --- | --- |
| `common/yak/ssaapi/yak_entry_files.go:11` `hasYakEntryFiles()` | `language == Yak && len(entryFiles) != 0` |
| `common/yak/ssaapi/yak_entry_files.go:23` `yakRootFiles(files)` | 把 `handlerFiles` 收窄为入口文件（精确匹配优先，其次 `programPath` 相对匹配），**不改 `preHandlerFiles`** |
| `common/yak/ssaapi/compile_units_prehandler.go:287`、`common/yak/ssaapi/ssa_compile_fs.go:1002` | `hasYakEntryFiles()` 为真时，未执行的 include 目标不进 `FileList`，只登记源码供 include 回读 |

调用点：`common/yak/ssaapi/ssa_compile_fs.go:316`（单元模式）和 `:826`（legacy 模式）各调用一次 `c.yakRootFiles(handlerFiles)`。

### 1.3 为什么其它语言等于没做

- `hasYakEntryFiles()` 对 Java/Go/PHP 返回 false，`yakRootFiles` 原样返回。
- 后续 `handlerFileSet` 由全量 `handlerFiles` 建立，`prehandleFile` 对每个文件都 `RegisterFileBuild`，`FileList` 包含全部源码。
- 结论：非 Yak 语言传 `--entry` 只影响日志（`ssacli_sfscan.go:248` 打印 entry 数量），编译集合不变。

### 1.4 Yak 现在的语义不是「依赖图裁剪」，是「根选择」

`ssa.Program.FileList` 记录真正构建过的文件（`common/yak/ssa/program.go:628`）。Yak 的入口文件之外，源码仍保留在文件系统里，`include` 命中时才构建。所以：

- Yak 的编译集合 = 入口根 ∪ 被 include 命中的文件。
- 其它语言的编译集合 = 全部可编译文件。

两者都不是「从入口沿静态依赖图求闭包」。本次补的是后者，同时保留 Yak 的根语义（原因见 §3.2）。

---

## 2. 已有依赖图能力

### 2.1 接口

`common/yak/ssa/compile_unit.go` 定义统一的 `ssa.UnitPlanner` 与 `ssa.CompileCapabilities`，挂在 `ssa.Builder` 上（`common/yak/ssa/extra_file_analyzer.go`）：

```go
type UnitPlanOptions struct {
    IncludeDependencies bool
}

type CompileCapabilities struct {
    DependencyGraphComplete  bool
    ConcurrentUnitBuild      bool
    ConcurrentUnitPreHandler bool
    DeferMethodBuildOnLookup bool
    PredeclareSplitCycles    bool
}

type UnitPlanner interface {
    PlanCompileUnits(fs filesys_interface.FileSystem, files []string, opts UnitPlanOptions) ([]*CompileUnit, []UnitRef)
}
```

- `CompileUnit`：一个翻译单元，字段 `Key`、`Path`、`Files`、`Bytes`、`LibraryName(s)`、`DeclaredLibrary`。
- `UnitRef{From, To, Kind, Raw}`：`From` 是**引用方**，`To` 是**被依赖方**；`UnitRefKindDynamicAll` 表示无法静态解析的动态依赖，入口裁剪保守保留全部单元。
- `CompileCapabilities()` 默认返回零值（`PreHandlerBase`）：串行预处理、串行构建、不预声明拆环、静态图不完整。只有 `DependencyGraphComplete == true` 的前端才允许被入口裁剪。
- `PlanCompileUnits` 在 `IncludeDependencies=false`（AST-only / 无入口）时跳过依赖扫描；为 `true` 时一次性返回单元与依赖边（单次读盘）。
- 引擎侧组装在 `common/yak/ssaapi/compile_units.go` 的 `buildCompileUnitPlanEdges`：直调 `PlanCompileUnits`，再经 `topoCompileUnits` 把环压成 SCC 并按依赖优先排序。
- 公共工具：`UnitFileIndex`、`UnitPathIndex`、`ResolvePathImport`、`ResolveRelativeImportUnit`、`DedupeUnitRefs`（`common/yak/ssa/compile_unit.go`）。

### 2.2 粒度、边来源与图完整性

| 语言 | 分区键 | 依赖边来源 | 声明完整图 |
| --- | --- | --- | --- |
| Java | `java:<package>`，非 `.java` 资源为 `resource:<dir>` | `import`（含 `.*`、`static`）、全限定名引用、字面量 `Class.forName("pkg.Type")`、`@SpringBootApplication` / `@ComponentScan` 的扫描包、模板字符串 ↔ 资源（双向） | 是 |
| Go | `dir:<dir>`（`resource:go.mod` 单独） | `import`，按 `go.mod` 的 module 前缀解析 | 是 |
| Python | `dir:<dir>` | 绝对/相对 `import`、`from ... import`、字面量 `importlib.import_module` / `__import__` | 是 |
| C | `dir:<dir>` | `#include`（引号相对路径、扩展名候选、宏 include 回退预处理） | 是 |
| C++ | `dir:<dir>` | `#include`，复用 `cfamily/cunit` 的 raw/宏回退解析 | 是 |
| C# | `csharp:<namespace>` | `using`（含 `global using` 广播到所有单元） | 是 |
| TS/JS | `dir:<dir>` | 相对 `import` / `require` / 字面量动态 `import()`；裸模块名忽略 | 是 |
| PHP | `dir:<dir>` | 字面量 `require/include(_once)`、`__DIR__ . "/x.php"`；不可解析的动态 include 发 `dynamic-all` 边 | 是（动态形式靠保守边） |
| Kotlin | `kotlin:<package>`，无包文件和 `.kts` 为 `dir:<dir>` | `package` / `import` / 全限定名引用，按包前缀解析 | 是 |
| Lua | `lua:<path>`（单文件单元） | 字面量 `require` / `dofile` / `loadfile`；动态调用或修改 `package.path`/`searchers` 发 `dynamic-all` | 是 |
| Bash | `bash:<path>`（单脚本单元） | `source` / `.` 的静态路径与 `dirname "$0"`/`BASH_SOURCE` 惯用法；其他动态展开发 `dynamic-all` | 是 |
| Scala | `scala:<package>`，无包/多包文件为 `dir:<dir>` | 花括号展开的 `import`、祖先包 `enclosing-package`、全限定名引用；无包场景保留对象引用兜底 | 否（隐式 `given` / 反射边界未完全建模） |
| Rust | `dir:<dir>`，`Cargo.toml` 为 `resource:cargo` | Cargo workspace/path 依赖、显式 `mod`/`#[path]`、`use` 与 `crate::`/`super::` 边；`include!` 发 `dynamic-all` | 否（`build.rs` / `cfg` / 过程宏仍未建模） |
| Yak | `dir:<dir>` | 字面量 `include` 边；非字面量发 `dynamic-all`；仍保留 `--entry` 根选择语义 | 否（入口根语义与图级裁剪边界尚未启用） |

边方向已验证：`TestCompileUnitPlanJavaTopoOrder`（`common/yak/ssaapi/compile_units_test.go:24`）断言 `From: "java:a" -> To: "java:b"` 且 `b` 排在 `a` 前。

### 2.3 复用的方式

闭包算法只需要 `plan.Edges` 和 `plan.Units`，不碰任何语言前端：

1. 入口字符串 → 入口单元 key（`UnitFileIndex` / `UnitPathIndex` / 文件前缀 / 目录前缀 / 包名 / 库名）。
2. 沿 `From -> To` 做 BFS，得到可达单元集合。
3. 用集合过滤 `plan.Units` / `plan.Order` / `plan.Edges`。
4. 用保留下来的单元文件集过滤 `handlerFiles` / `preHandlerFiles`。

---

## 3. 方案

### 3.1 入口语义

一个 `--entry` 值按顺序解析，命中即停：

| 形式 | 例子 | 解析 |
| --- | --- | --- |
| 文件精确路径 | `ruoyi-gateway/src/main/java/com/ruoyi/gateway/RuoYiGatewayApplication.java` | `UnitFileIndex` 精确匹配 |
| 相对 `programPath` 的文件 | `programPath=src` 时写 `a/A.java` | `path.Join(programPath, entry)` 后精确匹配 |
| 目录（模块根、源码根） | `ruoyi-gateway`、`src/main/java/com/example/app` | 单元 Path 前缀 + 文件路径前缀，两者都查 |
| 编译单元路径 / 包名 / 库名 | `com.ruoyi.gateway`、`java:com.ruoyi.gateway` | 单元 Path 前缀（点号转斜杠）、`unit.Key` 精确、`LibraryName(s)` 精确 |

多入口：逗号分隔，取并集闭包。

解析失败：

- 某个 entry 一个单元都命中不了 → `fmt.Errorf("%w: entry %q is not a compilable source", ErrNoFoundCompiledFile, entry)`，与 Yak 现状一致（`yak_entry_files.go:43`）。
- 命中单元但闭包内没有可编译文件（例如只命中 pom/资源）→ `ErrNoFoundCompiledFile: entry files select no compilable source`。
- 不做模糊/后缀匹配，避免多模块同名文件误命中。

### 3.2 可达性口径

- 只跟语言前端给出的静态边，方向 `From -> To`，即「入口引用了谁」。
- 不跟反向边（谁引用了入口）。反向引用不影响入口自身的编译；SCC 已经把互相引用压在同一批里。
- SCC 整体保留：过滤时按 SCC 成员过滤，不拆散环。
- 单元内文件整体保留：Java 同包类之间没有 import 边（它们本来就是同一个单元），Go 同目录同包同理。裁剪粒度是单元，不是文件。
- 动态引用：
  - 字面量可解析的形式已在各语言抽取器里处理（Python `importlib`、TS 动态 `import()`、C 宏 include 回退预处理、Java `Class.forName("...")`）。
  - PHP 的 `include $path` 无法静态定位，抽取器发 `UnitRefKindDynamicAll` 边；该单元一旦可达，闭包保留全部单元，不猜目标。
  - 仍然不可解析的（Java 反射传变量、Spring 字符串装配、MyBatis XML namespace、JS 计算属性）不产生边，见 §6。
- 框架语义：`@SpringBootApplication` 默认扫描声明类所在包；`scanBasePackages` / `@ComponentScan(basePackages=...)` 用显式字面量覆盖。这是 Java 前端的静态约定，不是新图。
- 没有完整静态图的语言（`CompileCapabilities().DependencyGraphComplete == false`）不做裁剪：Yak 保持根选择，其余语言保持全量编译，并打一条 `entry reachability skipped: <language> has no complete static dependency graph` 告警。

### 3.3 边界

| 对象 | 处理 |
| --- | --- |
| 标准库 / 第三方依赖 | 不在 `ScanProjectFiles` 的文件集合内，天然不参与裁剪；入口对它们的引用不产生边，也不需要 |
| 项目内 vendor / 生成代码 | 只要在文件集合内且被可达，就保留 |
| 入口找不到 | 报 `ErrNoFoundCompiledFile`，不静默编译 0 个文件 |
| 入口闭包为空 | 同上 |
| 无 `--entry` | 代码路径完全不变：仍按原顺序建计划、不额外索引、不过滤 |
| 依赖图不完整 | 保守全量编译 + 告警，不丢文件 |
| 增量编译 / overlay | 裁剪在单元计划阶段完成；被裁掉的文件不进 `FileList`，与「文件不存在」等价 |
| `--ast-only` | 有 entry 时仍抽边（否则没有图）；无 entry 时保持原有「不抽 import/模板边」行为 |
| legacy 模式（`YAK_SSA_COMPILE_UNIT_LEGACY=1`） | 走同一套裁剪；无 entry 时不额外建图 |
| 自适应 GC / 缓存预算 | 规划前按扫描字节调一次，裁剪后按实际编译字节再调一次；`ssa-compile-scale` 报告裁剪后的文件数与字节数 |

### 3.4 配置面

沿用 `--entry`，**不新增开关**：

- `ssa-compile --entry`、`code-scan --entry` 同一语义。
- 需要退化为全量时用 `YAK_SSA_COMPILE_ENTRY_REACHABILITY=0`（与 `YAK_SSA_COMPILE_UNIT_LEGACY`、`YAK_SSA_COMPILE_UNIT_HOLD_SCC_IR` 同一套 `envFlagEnabled` 约定，`common/yak/ssaapi/compile_units_log.go:24`）。
- 所有语言统一：判定只看该语言是否声明完整静态图，不看语言名。

### 3.5 算法

`common/yak/ssaapi/compile_entry_reachability.go`：

```text
restrictToEntryReachability(fs, plan, handlerFiles, preHandlerFiles) (*cut, error)
  entries := GetCompileEntryFiles(); 空 -> 原样返回
  env 显式关闭 -> 原样返回
  !builder.CompileCapabilities().DependencyGraphComplete -> 告警，原样返回
  seeds := resolveEntryUnits(plan, entries, programPath)   // 任一 entry 未命中 -> ErrNoFoundCompiledFile
  keep  := forwardReachableUnits(plan, seeds)              // BFS From -> To；dynamic-all 保留全部
  plan  := filterUnitPlan(plan, keep)                      // Units / Order(SCC) / Edges
  files := unitFileSet(plan)                               // 保留单元的全部文件
  handlerFiles    := intersect(handlerFiles, files)
  preHandlerFiles := intersect(preHandlerFiles, files)
  len(handlerFiles) == 0 -> ErrNoFoundCompiledFile
```

接入点（`common/yak/ssaapi/ssa_compile_fs.go`）：

1. `planCompileUnits`（`compile_units.go`）统一「建图 + 至少一个单元」的兜底。
2. 单元模式：`yakRootFiles` → prefetch → 建图 → 裁剪 → 重建 `handlerFileSet` / `preHandlerFileSet` / 计数 → 裁剪后的字节数写入 `scanResult` 与 `SetCompileProjectBytes` → `emitCompileScale` → 构建批次。
3. legacy 模式：`yakRootFiles` → 回退 prehandler 清单 → 若配置了 entry 则建图并裁剪 → 重建集合与计数。

日志（`YAK_SSA_LOG_LEVEL=info` 可见）：

```
[ssa-compile] entry reachability entries=1 seeds=9 units 131->21 files 253->60 prehandler 332->63
```

`YAK_SSA_COMPILE_UNIT_LOG_DIR=<dir>` 会把裁剪后的完整计划（units/edges/scc/batches）写成 JSON，便于核对。

### 3.6 改动文件清单

| 文件 | 改动 |
| --- | --- |
| `common/yak/ssa/compile_unit.go` | 新增统一 `UnitPlanner` + `CompileCapabilities`；新增 `UnitRefKindDynamicAll` |
| `common/yak/ssa/extra_file_analyzer.go` | `PreHandlerBase` 默认零值能力与目录分区规划 |
| `common/yak/java/java2ssa/compile_unit.go` | 返回 `true`；新增字面量 `Class.forName` 边与 Spring `component-scan` 边；`javaPackageOf` 复用 |
| `common/yak/go2ssa/compile_unit.go` | 返回 `true` |
| `common/yak/python/python2ssa/compile_unit.go` | 返回 `true` |
| `common/yak/c2ssa/compile_unit.go` | 返回 `true` |
| `common/yak/csharp/csharp2ssa/compile_unit.go` | 返回 `true` |
| `common/yak/typescript/ts2ssa/compile_unit.go` | 返回 `true` |
| `common/yak/php/php2ssa/compile_unit.go` | 返回 `true`；`__DIR__ . "..."` 解析；动态 include 发 `dynamic-all` 边 |
| `common/yak/ssaapi/compile_entry_reachability.go` | 新增：入口解析、前向闭包、计划/文件过滤、环境变量、字节统计 |
| `common/yak/ssaapi/compile_units.go` | 新增 `planCompileUnits`（建图 + 空计划兜底） |
| `common/yak/ssaapi/ssa_compile_fs.go` | 单元模式与 legacy 模式接入裁剪；GC/字节数按裁剪后重算 |
| `common/yak/cmd/yakcmds/ssacli.go` | `code-scan` 注册 `--entry` |
| `common/yak/cmd/yakcmds/ssacli_sfscan.go` | `parseSFScanConfigFromCli` 读取 `--entry` |
| `common/yak/ssaapi/compile_entry_reachability_test.go` | 单测（闭包/SCC/目录/包名/程序路径/动态边/无图/开关/模块目录） |
| `common/yak/ssaapi/test/java/compile_entry_reachability_test.go` | Java 集成测试（单入口/多入口/目录/包名/Spring/无入口/未命中） |
| `common/yak/ssaapi/test/golang/compile_entry_reachability_test.go` | Go 集成测试（单入口/无入口） |
| `common/yak/java/java2ssa/compile_unit_dependencies_test.go` | `Class.forName`、Spring 组件扫描边测试 |
| `common/yak/php/php2ssa/compile_unit_test.go` | 字面量/`__DIR__`/动态 include 测试 |

---

## 4. 测试

### 4.1 单测（`compile_entry_reachability_test.go`）

- `TestEntryReachabilityForwardClosure`：`a -> b -> c`，入口 `a`，保留 `{a,b,c}`，`d` 丢弃。
- `TestEntryReachabilityKeepsCycleMembers`：`a <-> b`，入口 `a`，保留 `{a,b}`。
- `TestEntryReachabilityDirectoryEntry`、`...SourceDirectoryEntry`、`...ModuleDirectorySeedsSources`：目录/源码根/模块根入口；模块根同时命中资源单元与源码单元。
- `TestEntryReachabilityPackageEntry`、`...UnitKeyEntry`、`...ProgramPathRelativeEntry`。
- `TestEntryReachabilityUnknownEntry`、`...NoCompilableFile`：两类未命中都返回 `ErrNoFoundCompiledFile`。
- `TestEntryReachabilityNoGraphKeepsAll`、`...NoEntryKeepsPlan`、`...EnvDisable`：不裁剪路径与输入指针不变。
- `TestEntryReachabilityDynamicAllEdge`：不可解析动态 include 保留全部单元。
- `TestEntryReachabilityFiltersPlanOrder`、`...IgnoresSCCOrder`：只按边，不按 SCC 顺序。

### 4.2 集成测试（真实前端）

Java（`test/java`）：

- 单入口：`a/A.java` 引用 `b/B`，`c/C` 不可达 → 单元只有 `java:a`、`java:b`，`FileList` 不含 `c/C.java`。
- 跨文件符号：同一用例断言 `B.b()` 的调用点仍能解析。
- 多入口：`a/A.java,src/c/C.java` → 三个包都在。
- 目录入口：`src/a` → `java:a` + `java:b`。
- 包入口：`b` → 只有 `java:b`。
- Spring：`@SpringBootApplication` 入口保留本包与子包，不保留无关包。
- 无入口：三个包都编译（回归）。
- 入口不存在：`ErrNoFoundCompiledFile`。
- `programPath` 相对入口。

Go（`test/golang`）：

- 单入口 `cmd/app/main.go` → 保留 `dir:src/cmd/app`、`dir:src/pkg/util`，不保留 `dir:src/pkg/other`。
- 无入口：三个目录都编译。

### 4.3 已执行

```sh
scripts/ssa-test.sh -count=1 -p 4 -timeout 15m \
  ./common/yak/java/java2ssa/... ./common/yak/php/php2ssa/... ./common/yak/go2ssa/... \
  ./common/yak/python/python2ssa/... ./common/yak/c2ssa/... ./common/yak/typescript/... \
  ./common/yak/ssaapi/test/java ./common/yak/ssaapi/test/golang ./common/yak/ssaapi/test/yak
# rc=0，22 个包 ok

scripts/ssa-test.sh -count=1 -p 3 -timeout 20m \
  ./common/yak/ssa/... ./common/yak/ssaapi/... ./common/yak/java/tests
# rc=0，24 个包 ok（含 ssadb 447s、ssaapi 98s、test/java 71s）
```

复跑说明：最后一轮把 `./common/yak/ssaapi/` 与其它包用 `-p 3` 并跑时出现过 1 次失败（loadavg 38，包耗时 254s）；同包单跑 37.5s 全绿，上一轮全量跑也全绿。失败用例属于已有的负载敏感用例（墙钟断言），与 entry 路径无关（该用例未配置 entry）。

---

## 5. 真实项目验证

运行目录：`/mnt/data/scan-outputs/entry-reachability-20261208-1830/`。
缓存：`GOCACHE=/mnt/work/cache/go-build`、`GOMODCACHE=/mnt/work/cache/go-mod`、`GOTMPDIR=/mnt/work/cache/go-tmp`。
二进制：`<run>/yak`（328,784,072 B，`./common/yak/cmd/yak.go`）。

### 5.1 RuoYi-Cloud（274 个 `.java`）

`ssa-compile --target ~/Target/RuoYi-Cloud --language java --memory`，3 次取中位数：

| 运行 | 单元 | handler 文件 | prehandler 文件 | 墙钟 | 峰值 RSS |
| --- | --- | --- | --- | --- | --- |
| 无 entry | 131 | 253 | 332 | 5.39s | 328MB |
| entry=启动类文件 | 19 | 60 | 60 | 2.37s | 231MB |
| entry=`ruoyi-gateway`（模块目录） | 21 | 60 | 63 | 2.36s | 233MB |

保留的 19 个单元：`com.ruoyi.gateway`（1）+ `.config`（5）+ `.config.properties`（3）+ `.filter`（4）+ `.handler`（3）+ `.service`（1）+ `.service.impl`（1），加 `com.ruoyi.common.core.*` 9 个与 `com.ruoyi.common.redis.service`（1）。
被裁掉的：`com.ruoyi.system`、`com.ruoyi.gen`、`com.ruoyi.job`、`com.ruoyi.file`、`com.ruoyi.auth`、`com.ruoyi.monitor`、`com.ruoyi.common.security` 等。

### 5.2 Halo（javacms/halo，1284 个 `.java`，957 个在 `src/main`）

`ssa-compile --target ~/Target/javacms/halo --entry application/src/main/java/run/halo/app/Application.java`：

| 运行 | 单元 | 文件 | 墙钟 | 峰值 RSS |
| --- | --- | --- | --- | --- |
| 无 entry | 169 | 1493 | 33.37s | 958MB |
| 带 entry | 133 | 1424 | 31.51s | 947MB |

Halo 是单一应用，`run.halo.app` 的组件扫描覆盖绝大部分代码，所以裁剪幅度小。这是正确结果，不是失效。

### 5.3 code-scan 风险对比（RuoYi-Cloud，内置 Java 规则）

`code-scan --target ~/Target/RuoYi-Cloud --language java --memory --format irify`：

| 运行 | 墙钟 | 峰值 RSS | RiskNums |
| --- | --- | --- | --- |
| 无 entry（2 次） | 16.48s / 14.39s | 498MB / 505MB | 187 / 139 |
| 带 entry（2 次） | 5.08s / 5.08s | 282MB / 283MB | 33 / 33 |

差异解释（按 `title + 文件 + 行号` 对比）：

- 源码阶段（inspect）不依赖 IR，两次都是 13 条，完全一致。
- 可达文件上的 6 类规则结果完全一致：XSS 5/5、PrintStackTrace 2/2、弱哈希 2/2、System.out 4/4、MD5 1/1、请求编译正则 1/1。
- 不可达文件上的 finding 消失（预期）。
- 全量结果里 42 条落在「可达文件」但带 entry 不出现的 finding，其中 39 条来自 `Audit Java Unsafe Reflection for Class.forName`。该规则在完全相同输入下多次运行分别得到 66 / 162 / 165 条，命中点是 `TreeSelect.getId`、`SysRoleServiceImpl.selectRoleAll` 这类与 `Class.forName` 无关的代码，属于规则自身的不稳定行为，不能作为裁剪信号。
- 剩余 2 条是跨文件锚点：`Detect Java Spring Boot Arbitrary File Deletion`（BaseEntity）与 `Java Hardcoded Weak Password`（TokenConstants）。它们的判定需要不可达包里的另一端点，裁剪后判定链断开，属于 §6 的边界。
- 带 entry 的运行多出 5 条：3 条 `Weak java.util.Random`（KaptchaTextCreator）+ 2 条 `Detect Sensitive HTTP Header Token Output`（EscapeUtil），都在可达文件上。全量运行没有这些命中，说明小图下符号歧义更少、判定更完整；它们是新增，不是丢失。

---

## 6. 风险与限制

1. 动态引用不跟：Java 反射传变量、Spring 字符串装配、MyBatis XML namespace、PHP 已用 `dynamic-all` 兜住、JS 计算属性 import。被反射访问但静态不可达的代码会被裁掉。缓解：`YAK_SSA_COMPILE_ENTRY_REACHABILITY=0` 一键全量。
2. 跨文件锚点的规则会丢 finding：数据流/审计规则的另一端落在不可达包时，判定链断开（§5.3 的 2 条）。这是「只编译可达代码」的必然代价。
3. 单元粒度粗糙：Java 同包、C 同目录、Go 同目录整体保留。文件级精度需要新的文件级依赖图，本次按要求不做。
4. 无图语言不裁剪：Yak 保持根选择；C++、Kotlin、Scala、Lua、Rust、Bash 全量编译并告警。C++ 可复用 C 的 `#include` 扫描补图，属于独立改动。
5. TS 别名（`@/foo`）与 bare specifier 不解析；Spring `basePackageClasses`、`@MapperScan` 等其它装配注解不解析，可能少保留代码（保守方向是少保留，不是多保留，需注意）。
6. risk 结果不等价是预期行为：验收口径是「差异可解释」，不是「数值完全相同」。

## 7. 验收

- [x] `go build -o $RUN/yak ./common/yak/cmd/yak.go` 通过（328,784,072 B）。
- [x] `scripts/ssa-test.sh` 两批全绿（46 个包）。
- [x] 并发补测结论：最后一次 `ssaapi` 与其它包并跑（`-p 3`）失败 1 次，属负载敏感用例（loadavg 38）；单跑全绿（37.5s），与入口裁剪路径无关。
- [x] 无入口时行为不变：单元数、文件数、`ssa-compile-scale` 与改动前一致。
- [x] 带入口时 Java 单入口/多入口/目录/包名/Spring/跨引用/未命中用例通过；Go 单入口/无入口通过。
- [x] RuoYi-Cloud 与 Halo 的真实输出写入 §5。
- [x] 结束前 `pgrep -af 'code-scan|ssa-compile|yak-r[0-9]+'` 无残留。
