# Release-Time Go Linker Reflect-Pruning (`tools/reflect-prune-link`)

本文档用于说明 PR #5488 的实现原理、全平台 CI 实测收益，以及后续**方法级 / Linker 级**进一步缩减二进制体积的候选方案与风险评估，供团队共同评审决策。

---

## 1. 问题背景与核心原理

Go 链接器（`cmd/link/internal/ld/deadcode.go`）在检测到程序任意位置存在动态 `reflect.Value.MethodByName` / `reflect.Type.MethodByName` 调用时，会将全局标志 `d.reflectSeen` 置为 `true`。YakVM 的脚本运行时与 `yak2ssa` 必须使用动态反射，因此 `d.reflectSeen` 在 Yak 二进制中恒为 `true`。

其副作用是：**链接器被迫保留整个二进制中所有可达类型的全部导出方法**（即使它们从未被直接调用、从未通过接口分发、也永远不会被 Yak 脚本反射调用）——例如上万个 ANTLR/AST 生成方法、内部解析器方法、内部编排方法等。

### 我们的非侵入式方案

`tools/reflect-prune-link` 是一个零三方依赖的纯 Go 工具，通过 `go build -overlay` 在临时目录编译一份带极小补丁的 `cmd/link`，仅在 `deadcode.go` 的 `reflectSeen` 保活分支增加过滤条件：

```go
// 原始逻辑：
if (d.reflectSeen && (m.isExported() || d.dynlink)) || d.ifaceMethod[m.m] || d.genericIfaceMethod[m.m.name]

// 补丁后：
if (d.reflectSeen && (m.isExported() || d.dynlink) && !yakReflectFilter.match(d.ldr, m.src)) || d.ifaceMethod[m.m] || d.genericIfaceMethod[m.m.name]
```

关键安全边界：
1. **绝不裁剪直接调用的方法**。
2. **绝不裁剪任何满足接口的方法**（`d.ifaceMethod` / `d.genericIfaceMethod` 100% 保持原样）。
3. **绝不影响日常开发构建**：仅在发布流水线（`reuse-build.yml` / `exp-cross-build.yml` / `build-linux-manylinux.sh`）显式启用，支持 `reflect_prune_profile=off` 一键回退至原生 Go 链接器。
4. **Go 升级安全保护**：`PatchDeadcodeSource` 校验精确代码锚点，若未来升级 Go 导致 `deadcode.go` 结构变更会显式报错（不会静默失效）。
5. **跨平台实现**：
   - **Linux (`manylinux2014`) & macOS**：通过 `-overlay` + `-toolexec` 在 `/tmp` 构建并调用 patched `link`，**完全不修改 `GOROOT`**（兼容 `:ro` 挂载）。
   - **Windows**：由于 `-toolexec` 会导致 `cmd/go` 对 `compile` 禁用 `@argsfile`，使 473 个文件的 `javajive/classparser` 超过 Windows `CreateProcess` 的 32 KB 命令行上限，因此在临时 CI runner 上采用 `try/finally` 临时替换 `GOTOOLDIR\link.exe` 并在构建结束后自动还原的方案。

### 重要运行时约束（为什么不能随意裁剪）

Go 链接器在跳过未达方法时，不会改写 `.rodata` 中类型描述符的 `uncommonType.Mcount`，而是将未保活方法的 `m.Mtyp` 重定位留空。因此：
- 对于**永远不会被 `reflect.Type.Method(i)` 遍历**的内部包：裁剪 100% 透明安全。
- 对于**会被 `yak2ssa`（`common/yak/ssa/extern_instance.go:459`）或 Yak 脚本遍历 `t.Method(i)`** 的类型：若其方法被裁剪，调用 `reflect.(*rtype).Method(i)` 会在 `internal/abi.(*FuncType).NumIn()` 触发空指针 panic。
- 因此，**所有会枚举方法的位置都必须使用无 panic 助手**（`common/utils.SafeReflect*`）：`yakvm` 原生方法缓存、
  `document.go`、`yakdocument/dumper.go`、`ssa/extern_instance.go`、`antlr4yak`/`antlr4Lua` 运算符、`yaklib number`、
  `utils/cli`、`codecgrpc` 共 9 处生产调用点；字段访问、直接调用、接口分发保持原样。
  被裁方法会退化为「方法不可用」，而不是让整个脚本引擎崩溃。
- **最佳实践**：所有 `yaklib` 导出签名、内置 AI 工具（77 个）及内置核心插件（49 个）可达、且**不经过上述助手**的类型包，
  必须保持在 `!` 保护名单中；并用全新 `YAKIT_HOME` 启动初始化 + `common/yak` 反射闭包锚点作为强制回归门禁。

### 反射裁剪的可审计报告与回归锚点

为了避免“只知道裁了 N 个方法，却不知道哪些包真的失去了方法”，链接器补丁内置了**逐包统计**（不改变任何裁剪判定逻辑）：

- `YAK_REFLECT_PRUNE_VERBOSE=1`：`stderr` 输出 `pruned N reflect-only exported methods` 以及每个包被裁掉的方法数（如 `common/yak/php/parser: 2440`）。
- `YAK_REFLECT_PRUNE_REPORT=<path>`：写出确定性的 JSON 报告：

```json
{
  "all": false,
  "exclude_patterns": 4,
  "allow_patterns": 16,
  "total_pruned": 29181,
  "pruned_by_package": {
    "github.com/yaklang/yaklang/common/yak/csharp/parser": 4174,
    "github.com/yaklang/yaklang/common/yak/typescript/frontend/ast": 3300
  }
}
```

匹配语义（`patch.go` 的 `yakReflectPruneFilter.match`）：

1. **先剥离泛型实参**：`stripGenericArgs` 去掉符号名中 `[...]` 内的实参（支持嵌套），因此
   `.../utils/omap.(*OrderedMap[string,*common/yak/ssa.Function]).Get` 不会再被 `common/yak/ssa.`
   或 `/parser.` 误命中（这是修复前 `utils/omap` 82 个 panic、`utils` 44 个 panic 的根因）。
2. **白名单优先**：`!pattern` 同时匹配 `ldr.SymPkg(src)`（补尾 `.` 后）与剥离泛型后的符号名，
   因此被保护包（如 `!common/yak/ssaapi.`）**绝不会**因为符号名里出现被排除包的字符串而被裁剪。
3. **黑名单**：`pattern` 同时匹配剥离泛型后的符号名与 owning package，保证只裁剪真正属于目标包的类型。

可执行的回归锚点（`go test`）：

- `common/yak/reflect_prune_anchor_test.go`：
  - `TestReflectPruneScriptClosureAnchor`：从真实 Yak 脚本引擎全局表（`engine.GetFntable()`）出发遍历**可达反射类型闭包**（导出字段、指针/切片/数组/map/chan 元素、函数签名，且对每个命名类型同时探测 `T` 与 `*T`），对每个类型逐个调用 `NumMethod()/Method(i)`；支持 `YAK_REFLECT_GOLDEN_OUT` 生成 golden NDJSON 与 `YAK_REFLECT_GOLDEN_COMPARE` 做 golden diff。股票构建（无裁剪）必须 0 panic。
  - `TestReflectPruneNativeMethodFieldAccessAnchor`：执行 `ssa.Parse` + `prog.Program.Funcs` 的最小脚本，覆盖 `native_method.go` 反射路径。
  - `TestEngineToDocumentHelperWithVerboseInfo`：文档生成路径会对闭包内每个类型调用 `reflect.Type.Method(i)`（含未导出字段/方法签名遍历），是最严格的门禁。
- `tools/reflect-prune-link/*_test.go`：补丁锚点漂移、泛型实参剥离与白名单语义（直接编译注入的 matcher 源码）、profile 白名单、逐包报告、端到端裁剪、以及 `.github/workflows` 门禁脚本的回归校验。

---

## 2. 当前方案（`tier2` = Tier C）实测收益

> **重要更新**：2.1 / 3.x 表格中的 `tier2` 行是**历史档位**（不同提交、不同黑名单内容）的实测值，仅作为容量规划对照保留。
> 本 PR 当前实现的 `tier2`（内部称 **Tier C**）已改为「生成解析器 + 生成/传输/内部包」的精确黑名单（14 条 exclude + 15 条 `!` 保护），
> 并在**同一份 profile** 下用 `common/yak` 反射闭包锚点（4731 类型 / 10512 方法）验证 0 意外裁剪。
> 最终实测见 2.2。

### 2.1 全平台 13 个 CI 产物对比（`v1.4.9-beta8` vs PR #5488 `tier2`，修复前）

CI Run: https://github.com/yaklang/yaklang/actions/runs/44754788571 （7 Full + 6 Slim 全部构建通过，仅单独 PR #5488，**未叠加 PR #5487**）：

| 产物 | 基线原始体积 | `tier2` 原始体积 | 原始体积减少 | 基线 Zip | `tier2` Zip | Zip 减少 |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: |
| `yak_darwin_amd64` | 235M | **221M** | **-14M (-6.0%)** | 85.84 MiB | **83.73 MiB** | -2.11 MiB (-2.46%) |
| `yak_darwin_arm64` | 229M | **214M** | **-15M (-6.6%)** | 82.65 MiB | **80.32 MiB** | -2.33 MiB (-2.82%) |
| `yak_linux_amd64` | 234M | **221M** | **-13M (-5.6%)** | 85.65 MiB | **83.54 MiB** | -2.12 MiB (-2.47%) |
| `yak_linux_arm64` | 227M | **213M** | **-14M (-6.2%)** | 80.74 MiB | **78.54 MiB** | -2.20 MiB (-2.73%) |
| `yak_windows_amd64.exe` | 237M | **223M** | **-14M (-5.9%)** | 86.19 MiB | **83.90 MiB** | -2.28 MiB (-2.65%) |
| `yak_windows_arm64.exe` | 227M | **213M** | **-14M (-6.2%)** | 79.97 MiB | **77.74 MiB** | -2.23 MiB (-2.79%) |
| `yak_windows_legacy_amd64.exe` | 237M | **223M** | **-14M (-5.9%)** | 86.19 MiB | **83.91 MiB** | -2.28 MiB (-2.65%) |
| `yak-slim_darwin_amd64` | 178M | **174M** | **-4M (-2.2%)** | 73.18 MiB | **72.34 MiB** | -0.85 MiB (-1.16%) |
| `yak-slim_darwin_arm64` | 172M | **168M** | **-4M (-2.3%)** | 70.18 MiB | **69.35 MiB** | -0.82 MiB (-1.18%) |
| `yak-slim_linux_amd64` | 178M | **173M** | **-5M (-2.8%)** | 73.02 MiB | **72.18 MiB** | -0.84 MiB (-1.15%) |
| `yak-slim_linux_arm64` | 170M | **166M** | **-4M (-2.4%)** | 68.73 MiB | **67.95 MiB** | -0.78 MiB (-1.14%) |
| `yak-slim_windows_amd64.exe` | 179M | **175M** | **-4M (-2.2%)** | 73.19 MiB | **72.29 MiB** | -0.89 MiB (-1.22%) |
| `yak-slim_windows_arm64.exe` | 170M | **166M** | **-4M (-2.4%)** | 67.90 MiB | **67.12 MiB** | -0.78 MiB (-1.15%) |

> 注：叠加 PR #5487（代码与内联/泛型瘦身：Full -9.03 MiB / Slim -5.23 MiB）后，Full 预计降至 **~204–214M（总省 ~22–24M）**，Slim 预计降至 **~161–170M（总省 ~9–10M）**。

### 2.2 最终 Tier C（`tier2`）本地实测（`linux/amd64`，无 `gzip_embed` 资源包，`-trimpath -ldflags "-s -w"`）

同一提交、同一构建环境，`off`（stock）vs `tier2`（Tier C）对比：

| 构建 | 裁剪方法数 | 原始体积 (B) | 原始体积 (MiB) | 原始减少 | `gzip -6` (B) | `gzip -6` 减少 |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: |
| Full `off`（基线） | 0 | 252,842,352 | 241.13 | — | 88,824,335 | — |
| **Full `tier2`（Tier C）** | **48,401** | **234,923,728** | **224.04** | **-17,918,624 B (-17.09 MiB, -7.09%)** | **86,230,550** | **-2,593,785 B (-2.47 MiB, -2.92%)** |
| Slim `off`（基线） | 0 | 188,812,112 | 180.07 | — | 75,820,962 | — |
| **Slim `tier2`（Tier C）** | **20,460** | **181,290,992** | **172.89** | **-7,521,120 B (-7.17 MiB, -3.98%)** | **74,551,861** | **-1,269,101 B (-1.21 MiB, -1.67%)** |

Tier C 的 14 条 exclude（`tools/reflect-prune-link/profiles.go` 的 `tier2`，其余为 `!` 保护）：

```
/parser.                              generated ANTLR/AST parsers（21 个包）
common/syntaxflow/sf.                 generated syntaxflow parser
common/yak/typescript/frontend/ast.   generated TS AST
common/suricata/parser.               generated suricata rule grammar
common/yakgrpc/ypb                    generated protobuf model（Get*/ProtoReflect/Descriptor）
common/yakgrpc.                       gRPC server internals
google.golang.org/grpc                gRPC transport/internals
google.golang.org/protobuf/internal   protobuf internals
common/lowtun/netstack/gvisor         vendored gVisor network stack
common/yak/ssa.                       SSA IR（仅当前包，不含 ssaapi/ssadb）
common/sarif.                         SARIF model
common/cybertunnel.                   tunnel internals（不含 tpb）
github.com/yaklang/antlr/v4.          ANTLR runtime
github.com/go-rod/rod                  browser CDP generated bindings
```

安全保护（`!`）：`bin-parser`、`ssaapi`、`ssa/ssadb`、`cybertunnel/tpb`、`goja`、`gorm`、`gopacket`、`pcapx`、
`suricata/{config,engine,match,pcre}`、`utils/omap`、`utils/dbcache`、`javajive`。

> 说明：`common/yak/antlr4yak.` / `common/yak/antlr4yak/yakvm.` 曾被评估纳入 Tier C，但其包内测试（`TestMemberMethodBinding`、
> `TestNativeMethodCache`）与 yakvm 原生方法反射真实使用这些类型的方法，裁剪后出现 `no such field or method`，因此**未纳入**。
> 同理 `common/sarif` 的测试与 `common/cybertunnel` 的运行时代码经实测均正常，予以保留在 Tier C 中。

本地验证命令（全部 GREEN）：

```bash
# 链接器/锚点/工作流单测
go test -v -count=1 ./tools/reflect-prune-link/...

# 股票 golden + Tier C 三锚点 + golden diff
YAK_REFLECT_GOLDEN_OUT=/tmp/golden.ndjson go test -v -count=1 -run '^TestReflectPruneScriptClosureAnchor$' ./common/yak
YAK_REFLECT_PRUNE_REPORT=/tmp/prune-report.json YAK_REFLECT_GOLDEN_COMPARE=/tmp/golden.ndjson \
  go test -v -count=1 \
  -toolexec="$PRUNE_DIR/reflect-prune-link exec --link $PRUNE_DIR/yak-link --profile tier2 --verbose --" \
  -run '^(TestReflectPruneScriptClosureAnchor|TestReflectPruneNativeMethodFieldAccessAnchor|TestEngineToDocumentHelperWithVerboseInfo)$' \
  ./common/yak
# 期望：reachable 4731 types / 10512 methods
#       stock: 0 pruned / 0 panic；Tier C: 793 pruned methods（全部命中 tier2 模式）、0 意外 panic，golden diff OK
```

---

## 2.3 `allowlist` 模式：默认全裁剪 + 生成式 Keep 白名单

> **状态：实验性 profile（默认发布档位仍是 `tier2` / Tier C）。**
> `allowlist` 是叠加在 Tier C 之上的独立实验分支，只增加一个新的 `--profile allowlist` 与 `keep_allowlist.txt`，
> 不改动 `tier1`/`tier2` 的任何模式；发布流水线的 `reflect_prune_profile` 默认值保持 `tier2`（Tier C），
> 需要瘦身实验时显式选择 `allowlist` 即可（`tier1`/`tier2`/`off` 行为与字节完全不变）。

`tier2` 是黑名单模式（只裁剪列出的包）。`allowlist` 模式反过来：**默认裁剪所有仅在反射中可见的导出方法（`reflectSeen`），只保留 Keep 白名单中的接收者类型/包**。

`tools/reflect-prune-link/keep_allowlist.txt` 由 **`tools/reflect-prune-allowlist-gen`** 生成，**只依赖本仓库**（不读取任何外部语料）。当前仓库内该文件共 **739 条 keep 规则**，与 `common/` 下 **15 条显式 `//yak:reflect-keep` + 6 条 `//yak:reflect-deny-pkg`** 指令一致（生成器会校验指令语法与唯一出处）：

| 来源 | 内容 |
| :--- | :--- |
| Source 1 | `yaklang.New().GetFntable()` 的实时脚本 API 签名闭包（**四层有界自动发现**，见下节），并把脚本可见接口解析到仓库内具体实现（`types.Implements`） |
| Source 2 | 与代码同址（co-located）的源码指令：`//yak:reflect-keep`、`//yak:reflect-keep <rule>`、`//yak:reflect-deny`、`//yak:reflect-deny-pkg [subtree]` |
| Source 3 | GORM 模型 Hook 扫描（`BeforeSave`/`BeforeCreate`/`AfterSave`/`TableName`…，防止 `unreachable method called` 崩溃） |

**`tools/` 中零业务/三方硬编码**：生成器不出现任何 yak 业务包名或第三方模块名。Source 1 的边界墙完全由通用规则 + 仓库内自声明构成：

| 规则 | 匹配 | 行为 |
| :--- | :--- | :--- |
| 生成产物（硬阻断） | `*/parser`、`*/parser/*` | 永远阻断，第一手签名也不放行 |
| Go internal 包（硬阻断） | `*/internal`、`*/internal/*` | 永远阻断 |
| 仓库内自声明（硬阻断） | 包内 `//yak:reflect-deny-pkg`（精确包）/`//yak:reflect-deny-pkg subtree`（含子包） | 永远阻断；显式 `//yak:reflect-keep` 可覆盖 |
| 第三方模块（软边界） | 首段含 `.` 且不属于本仓库 `go.mod` 模块的外部导入路径（Go 标准库首段无 `.`，`time`/`net/http` 等始终自动派生） | **签名可达**（`fromStructField == false`：仓库内/标准库签名直接点名，或另一三方类型的方法签名返回）→ 保留类型，并在同一 `-depth` 预算内展开其**自身方法签名**；**仅经结构体字段到达**（`fromStructField`）→ 阻断，除非该类型有显式 `//yak:reflect-keep` |
| 外部结构体字段 | 外部 struct 的导出字段 | 永不爬取，避免 `*rod.Page`、`*grpc.ClientConn` 等三方句柄仅因字段出现而进入白名单 |
| 外部接口实现 | 外部接口的具体实现 | 只展开接口契约的方法签名；**永不调用 `resolveInterface`**，绝不遍历第三方模块的实现 |

#### Source 1 四层自动发现策略（Go 公共契约自动派生）

生成器从全局表出发，按四层**有界**闭包自动发现脚本可见的 Go 公共契约，因此绝大多数「脚本会读到/调用」的类型不再需要手写 `//yak:reflect-keep`：

| 层 | 规则 | 典型例子 |
| :--- | :--- | :--- |
| ① 函数签名 | 全局函数**没有 receiver**，`In(0)` 是真实参数（回调参数同样展开）；只有具体类型的方法值 `T.Method(i).Type` 才把 `In(0)` 当 receiver 跳过。返回值/参数按 `-depth` 限制跳数 | `func(cb func(*T))` 里的 `T` |
| ② 接口契约 | `reflect` 报告的接口方法类型**没有 receiver**，`In(0)` 是真实参数；非平凡**仓库内**接口再解析具体实现（经结构体字段到达的接口只保留契约；**外部接口只展开契约方法签名，永不解析实现**） | `http.RoundTripper.RoundTrip(*http.Request)` |
| ③ 导出结构体字段 | 闭包内（配置深度 `-depth` 内）**仓库内/Go 标准库** struct 的导出字段，字段类型深度 +1 并标记 `fromStructField`；字段层是有界的一跳读取（字段类型在配置深度之外即为终点） | `exec.Cmd.ProcessState` → `os.ProcessState`、`LowhttpResponse.TraceInfo`、`SnapshotResult.RefMap`、`RAGSystem.VectorStore` → `SQLiteVectorStoreHNSW` |
| ④ 三方类型自身方法签名 | 当**仓库内/标准库**签名或另一三方类型的方法签名到达第三方类型时，保留该类型并在同一 `-depth` 预算内展开其**自身方法签名**（含外部接口契约）；外部 struct 的导出字段永不爬取 | `html.Node`、`ldap.Conn`、`excelize.File` → `excelize.Cols`、`regexp2.Regexp` → `regexp2.Match`、`ProtoReflect()` → `protoreflect.Value` |

因此「第二跳」三方类型（如 `regexp2.Match` 来自 `regexp2.Regexp.FindNextMatch`、`excelize.Cols` 来自 `*excelize.File` 的方法、`protoreflect.Value` 来自 `ProtoReflect()`）现在会随其第一手类型的**自身方法签名**自动发现，无需再手写指令；剩余的手写指令只用于**包级反射桥**（`goja`、`gorm`、`pcapdb`）等无法由签名闭包表达的规则。


### 与代码同址的指令（co-located declarations）

所有业务/三方暴露都写在“拥有该暴露”的源码文件里（注释级，零运行时代码），改代码的人一眼就能看到。指令行是**纯机器语法**（类似 `//go:embed`），只允许下表列出的精确形式；人类可读的原因写在指令正上方的普通 `//` 注释里（中间不要插入空的 `//` 行）：

| 指令 | 位置 | 含义 |
| :--- | :--- | :--- |
| `//yak:reflect-keep` | `type Foo` 声明上方 | 保留 `type:<当前包>.Foo` |
| `//yak:reflect-keep type:<pkg>.<Type>` | 文件级 / 包注释 / 声明上方 | 保留一个精确的 linkfilter 规则；解析复用 `linkfilter.ParseKeepRule`，与 `keep_allowlist.txt` 语法 100% 一致，记录 `file:line` |
| `//yak:reflect-keep pkg:<pkg>[/...]` | 文件级 / 包注释 / 声明上方 | 保留一个包（或子树）规则，语法同 `keep_allowlist.txt` |
| `//yak:reflect-deny` | `type Foo` 声明上方 | 显式禁止该类型 |
| `//yak:reflect-deny-pkg` | 包内任意 `.go` 文件（推荐稳定 `doc.go`，规则多时用零代码 `reflect_keep.go`） | 精确禁止本包被自动派生 |
| `//yak:reflect-deny-pkg subtree` | 同上 | 禁止本包及所有子包被自动派生 |

指令行出现内联原因（`# ...`、`-- ...`、`: ...`）、多余 token 或非法规则时，生成器会直接报 `file:line` 错误。

显式 `//yak:reflect-keep` **始终优先于**边界墙与 `//yak:reflect-deny-pkg`。四层自动发现之后仍需要手写指令的只剩**包级反射桥**（`common/yak/yaklib/js.go` 的 `goja`、`common/schema/reflect_keep.go` 的 `gorm`、`common/pcapx/pcapdb/exports.go` 的 `pcapdb`）等无法由签名闭包表达的规则，以及少数**无法由签名到达的二次反射入口**（如 `common/bin-parser` 的 dissector `this`、`urfavecli` 的 help 模板、`reactloops`/`utils/cli`/`codecgrpc` 的按名反射）。当前全仓共 **15 条显式 `//yak:reflect-keep` + 6 条 `//yak:reflect-deny-pkg`**（`grep -rn 'yak:reflect-' common/ | wc -l # 21`）。

#### 指令放置规则（export map 优先）

指令必须与该暴露**同址**，并遵循固定的放置顺序（`grep -rn 'yak:reflect-' common/` 是唯一出处）：

1. **包内已有 export map**（`var Exports` / `var ExcelExports` / `var LdapExports` …）→ 把指令放在**该 export map 的正上方**：人类可读的原因用普通 `//` 注释写在上方，纯指令行紧贴 export map 声明，**不要再新建 `reflect_keep.go`**（例如 `common/utils/yakgit/exports.go`、`common/utils/fileparser/excelparser/exports.go`）；
2. **包内没有 export map**（纯模型/工具包，如 `common/utils/sysproc`、`common/schema`、`common/cybertunnel/tpb`）→ 使用零代码 `reflect_keep.go` 集中声明；
3. 只保留**类型声明本身**（会随类型走）→ 直接写在 `type Foo` 声明上方（本 PR 后这类指令已全部由四层自动发现取代）。

引擎内部包则在自身目录（`common/yak/ssa/doc.go`、`common/syntaxflow/sf/doc.go`、`common/yakgrpc/ypb/doc.go`、`common/yak/antlr4yak/doc.go`、`common/lowtun/netstack/gvisor/doc.go`、`common/yak/typescript/frontend/ast/doc.go`）声明 `//yak:reflect-deny-pkg`。

```bash
grep -rn 'yak:reflect-' common/ | wc -l   # 所有保留/拒绝决策的唯一出处
```

```bash
# Pass 1：生成候选白名单
go run ./tools/reflect-prune-allowlist-gen -out /tmp/keep-pass1.txt -verbose

# 用候选白名单构建 Full + Slim 并输出 YAK_REFLECT_PRUNE_REPORT
YAK_REFLECT_PRUNE_KEEP_FILE=/tmp/keep-pass1.txt YAK_REFLECT_PRUNE_REPORT=/tmp/pass1-full.json \
  go build -trimpath -tags gzip_embed -ldflags "-s -w" \
  -toolexec="/tmp/reflect-prune-link exec --link /tmp/yak-link --profile allowlist --strict-keep --" \
  -o /tmp/yak-full common/yak/cmd/yak.go
# （Slim 用 -tags "gzip_embed,irify_exclude"，同理产出 /tmp/pass1-slim.json）

# Pass 2：删除在任一构建中 0 命中的规则（保留注释与分组）
go run ./tools/reflect-prune-allowlist-gen \
  -prune-with-report /tmp/pass1-full.json -prune-with-report /tmp/pass1-slim.json \
  -out tools/reflect-prune-link/keep_allowlist.txt

# 用最终白名单重新链接：Full 与 Slim 都必须 unreachable_keep_rules: []
go build -trimpath -tags gzip_embed -ldflags "-s -w" \
  -toolexec="/tmp/reflect-prune-link exec --link /tmp/yak-link --profile allowlist --strict-keep --" \
  -o /tmp/yak-allowlist common/yak/cmd/yak.go
```

Pass 2 取**多个报告的命中数最小值**：同一份白名单同时嵌入 Full 与 Slim 时，规则必须在两个构建中都可达，否则 `--strict-keep` 会在其中一个构建失败。

```bash
# 1) 构建打过补丁的 linker（一次）
reflect-prune-link prepare -o /tmp/yak-link

# 2) 用内置固定白名单裁剪（零额外文件）
go build -toolexec="/tmp/reflect-prune-link exec --link /tmp/yak-link --profile allowlist --strict-keep --" ...

# 3) 换成任意生成器产出的白名单文件
go build -toolexec="/tmp/reflect-prune-link exec --link /tmp/yak-link --profile allowlist --keep-file /path/to/generated-allowlist.txt --" ...

# 查看/校验最终生效的白名单（规范化后的规则）
reflect-prune-link allowlist                 # 内置 keep_allowlist.txt
reflect-prune-link allowlist --keep-file F   # 外部文件
```

### 白名单文件格式（`keep_allowlist.txt`）

按行解析，`#` 注释、空行忽略、自动 trim / 去重：

| 规则 | 含义 |
| :--- | :--- |
| `type:<import/path>.<Type>` | 精确匹配接收者类型 `T` 与 `*T`（泛型实例 `T[...]` 也命中） |
| `pkg:<import/path>` | 精确匹配该包（`ldr.SymPkg`） |
| `pkg:<import/path>/...` | 匹配该包及其所有子包 |

兼容写法：`<import/path>.<Type>`（首字母大写的 Type 视为类型规则）、`<pkg>.*`、`<pkg>/...`、以及用于显式保留的 `!` 前缀。

### 可达性校验（`--strict-keep`）

链接器在每个可达的「仅反射可见」方法上做一次 Keep 匹配，并在 `YAK_REFLECT_PRUNE_REPORT` 中输出：

```json
{
  "mode": "allowlist",
  "keep_rules": 506,
  "strict_keep": true,
  "total_pruned": 67310,
  "kept_by_rule": { "pkg:github.com/yaklang/yaklang/common/yak/yaklib/...": 554, "type:...": 1 },
  "unreachable_keep_rules": [],
  "pruned_by_package": { "...": 7119 }
}
```

规则命中数 `kept_by_rule[rule] == 0` 表示该条白名单**在本二进制中不可达或完全无用**（目标包/类型不可达，或它保护的方法本来就会被直接调用/接口调用保留）。`--strict-keep`（等价 `YAK_REFLECT_PRUNE_STRICT_KEEP=1`）会把任意一条 `0` 命中规则当作链接错误并逐条打印，因此白名单里永远不会存在“死条目”。

> 注意：`--strict-keep` 以“本次链接的二进制”为准，因此给单个小包跑测试时大量白名单必然不可达；它只应用于 release 全量二进制。

### 可插拔 Registry API

白名单层是一组干净的 Go 类型/函数，方便替换任意生成器：

```go
type KeepRule struct { Kind KeepRuleKind; Package, Type string }
type KeepRuleKind string // KeepRuleType / KeepRulePackage / KeepRulePackageSubtree

ParseKeepAllowlist(raw string) ([]KeepRule, error)
ParseKeepRule(entry string) (KeepRule, error)
FormatKeepAllowlist(rules []KeepRule) string
LoadKeepAllowlist(path string) ([]KeepRule, error)   // 外部生成器
DefaultKeepAllowlist() ([]KeepRule, error)           // //go:embed keep_allowlist.txt
FilterReachableKeepRules(rules []KeepRule, keptByRule map[string]int) (reachable, unreachable []KeepRule)
```

实现位于 `tools/reflect-prune-link/linkfilter`，同一份源码（`LINKER_INJECT_*` 标记区间）通过 `go:embed` 注入到 `cmd/link/internal/ld/deadcode.go`，并有单测保证 wrapper 与 linker 的解析/匹配/报告完全一致。缓存身份（`link -V=full`）同时 hash 白名单规则与文件内容，改动白名单一定会触发重新链接。

### 本地实测（`linux/amd64`，`gzip_embed`，`-trimpath -ldflags "-s -w"`）

| 构建 | 裁剪方法数 | 原始体积 (B) | 原始体积 (MiB) | `gzip -9` (B) | `gzip -9` (MiB) |
| :--- | ---: | ---: | ---: | ---: | ---: |
| `yak-stock`（不裁剪） | 0 | 245,272,976 | 233.91 | 88,113,428 | 84.03 |
| `yak-tier2` | 29,181 | 234,250,352 | 223.40 | 86,597,090 | 82.59 |
| **`yak-allowlist`（506 条生成式 Keep，`--strict-keep`）** | **67,310** | **214,880,720** | **204.93** | **82,083,340** | **78.28** |
| `yak-stock-slim` | 0 | 185,768,880 | 177.16 | 75,341,276 | 71.85 |
| `yak-tier2-slim` | 2,780 | 184,784,208 | 176.22 | 75,192,895 | 71.71 |
| **`yak-allowlist-slim`（`--strict-keep`）** | **36,403** | **168,075,632** | **160.29** | **71,066,223** | **67.77** |

> 本工作区（无 `gzip_embed` 资源包，`-trimpath -ldflags "-s -w"`）用 **727 条 Keep（外部方法签名展开策略）**复测：Full **223,400,528 B（213.04 MiB，裁剪 65,095 个方法）**，Slim **172,073,424 B（164.08 MiB，裁剪 34,142 个方法）**；相对 718 条基线（本环境复现 Full 223,384,144 B / Slim 172,057,040 B）分别仅 **+16,384 B（+0.02 MiB）**，两次 `--strict-keep` 均为 `unreachable_keep_rules: []`，且 506/506 与 718/718 既有规则 100% 仍被覆盖。相比 718 条只新增 9 条第二跳三方/跨模块类型（`archive/zip.File`/`FileHeader`、`go-git plumbing.ReferenceName`/`ReferenceType`、`gopacket.Endpoint`/`EndpointType`/`Flow`/`LayerType`、`javajive/classparser.ConstantUtf8Info`）。当前 `keep_allowlist.txt` 共 **739 条**（含 1ae9906 补入的二次反射入口与 15 条显式指令）。

相对 `stock`：Full **-28.98 MiB (-12.4%)**，Slim **-17.62 MiB (-9.9%)**；相对 `tier2`：Full **-18.93 MiB**，Slim **-16.49 MiB**。两次 release 链接的 `unreachable_keep_rules` 均为 `[]`。

> 生成式白名单修复了旧 23 条包级白名单的“保实现、丢脚本 API”问题：117/117 `MustPass` 脚本通过（旧白名单 87/117），117 个官方脚本 + 1,068 个社区插件语料中的方法调用对白名单 100% 可达（仅剩 VM 内建/未导出/接口静态类型等非 Go 方法误报）。

### 运行时优雅降级（`common/utils/reflect_safe.go`）

被裁掉的方法在运行时有两种失败形态，`SafeReflectMethod` 都做了无 panic 处理：

1. 方法类型元数据（`Mtyp`）被删除：`reflect.Type.Method(i)` 在 `internal/abi.(*FuncType).NumIn` 空指针 panic —— recover 后返回 `(reflect.Method{}, false)`；
2. 方法类型元数据仍在（签名与其他保留方法共享），但函数体被链接器重定向到 `runtime.unreachableMethod`：调用会触发**不可 recover** 的 `fatal error: unreachable method called` —— 通过 `runtime.FuncForPC(pc).Name() == "runtime.unreachableMethod"` 识别并返回 `false`。

所有 `typ.Method(i)` / `MethodByName` 枚举点（`yakvm` 原生方法缓存、`document.go`、`yakdocument/dumper.go`、`ssa/extern_instance.go`、`antlr4yak`/`antlr4Lua` 运算符、`yaklib number`、`utils/cli`、`codecgrpc`）都改用该助手；字段访问、直接调用、接口分发保持原样。

### 文档/补全同源白名单对齐（`doc.gob.zst`）

`doc.gob.zst`（Yakit IDE 自动补全、`yakdoc` 帮助、AI `loop_yaklangcode` 库选择）由 stock 工具链生成，若不按同一份 `keep_allowlist.txt` 过滤，就会为被裁掉的内部类型（如 `*ssa.Program.GetFunction`、`rod` 内部实现）生成补全，运行时直接 `no such field or method`。

对齐点（单一实现，零重复）：

```go
// tools/reflect-prune-link/linkfilter/reflect.go
NewReflectAllowlist(rules []KeepRule) *ReflectAllowlist
LoadReflectAllowlist(path string) (*ReflectAllowlist, error)
(*ReflectAllowlist).AllowsReflectType(typ reflect.Type) bool   // T/*T/generic，与 linker 同语义
(*ReflectAllowlist).AllowsPackage(pkgPath string) bool
(*ReflectAllowlist).MatchedRule(typ reflect.Type) (KeepRule, bool)

// common/yak/document.go
DocumentHelperOptions{ReflectAllowlist *linkfilter.ReflectAllowlist}
DocumentHelperWithOptions(funcMap, opts) / EngineToDocumentHelperWithOptions(engine, opts)
DocumentHelperWithAllowlist(funcMap, rules) / EngineToDocumentHelperWithAllowlist(engine, rules)
DocumentHelperWithVerboseInfo / EngineToDocumentHelperWithVerboseInfo  // 环境变量 YAK_DOC_REFLECT_ALLOWLIST 生效
```

过滤语义（与被裁二进制严格一致）：

- 白名单内类型：方法、声明、文档、VSCode 片段 **100% 保留**；
- 非白名单具体类型：**0 个方法**入库，且不再递归其方法签名（否则会把更多内部类型拉进来）；
- 导出结构体字段：**全部保留**（`allowlist` 裁剪后字段访问仍可用）；
- 接口方法：**永远保留**（Go linker 从不裁接口方法）；
- 包级库函数（`ssa.Parse`、`str.ToUpper`、`http.Get`）：**永远保留**（直接 func 值，非反射可达）。

生成入口：`generate_doc.go` / `generate_web_doc.go` 支持 `-reflect-allowlist <path>`（默认取 `YAK_DOC_REFLECT_ALLOWLIST`）；`generate_doc.sh` 与 `.github/workflows/{reuse-build,exp-cross-build}.yml` 在 `REFLECT_PRUNE_PROFILE=allowlist`（或 `YAK_REFLECT_PRUNE_KEEP_FILE` 已设置）时自动传入，`tier2`/`off` 流水线保持字节不变。

实测（`linux/amd64`，同一 commit 生成两次）：

| 产物 | `.gob.zst` | 解压 `.gob` | 结构体方法 |
| :--- | ---: | ---: | ---: |
| 不裁剪 | 1,487,016 B | 11,785,572 B | 21,425 |
| `-reflect-allowlist keep_allowlist.txt` | **1,139,204 B (-23.39%)** | **9,033,249 B (-23.35%)** | **9,932 (-53.64%)** |

其中 `*ssa.Program` 136 → 0、`*ssa.Function` 121 → 0、`*rod.Page` 149 → 0、`*yakvm.VirtualMachine` 30 → 0，而 `*ssaapi.Program` 75 → 75、`*mutate.FuzzHTTPRequest` 83 → 83、`*browser.BrowserInstance` 10 → 10、`time.Time` 45 → 45、库函数 3,095 → 3,095 全部保留。回归锚点：`common/yak/document_allowlist_test.go`、`tools/reflect-prune-link/linkfilter/linkfilter_test.go`。

---

## 3. 方法级进一步缩减空间（同一 `main` 基线实测全景）

> 本节表格是**历史档位**（`main` 提交、`darwin/arm64`、`gzip_embed`）的精确字节数，用于容量规划；
> 其中的 `tier2` 行**不是**本 PR 当前的 Tier C，最终 Tier C 实测见 2.2。

以下为同一 `main` 提交在 `darwin/arm64`（`-trimpath -ldflags "-s -w"`）下，不同裁剪档位的精确字节数对比：

### 3.1 Full (`gzip_embed`) 各档位实测

| 档位 | 规则规模 | 裁剪方法数 | 原始体积 | 相对 `main` 减少 | 叠加 PR #5487 预计 |
| :--- | :--- | ---: | ---: | ---: | ---: |
| `off` (`main` 基线) | 0 | 0 | 228.10 MiB (`239,184,210` B) | — | ~219.1 MiB |
| `tier1`（纯 ANTLR/AST） | 4 条 | 31,791 | 216.33 MiB (`226,839,234` B) | **-11.77 MiB (-5.16%)** | ~207.3 MiB |
| **`tier2`（当前 PR 默认，已验证）** | **9 条 + 6 白名单** | **38,099** | **213.90 MiB (`224,286,402` B)** | **-14.21 MiB (-6.23%)** | **~204.9 MiB** |
| 方案 A（`tier3` 扩展黑名单候选） | 25 条 + 8 白名单 | 47,008 | 207.64 MiB (`217,730,530` B) | **-20.46 MiB (-8.97%)** | **~198.6 MiB** |
| 方案 B（反向白名单，预估） | `ALL` + `!yaklib` | ~65,000+ | ~198–202 MiB | **~-26 ～ -30 MiB** | **~189–193 MiB** |
| `ALL`（理论极限，不可直接运行脚本） | 全部 | 78,069 | 191.36 MiB (`200,651,970` B) | **-36.75 MiB (-16.11%)** | ~182.3 MiB |

### 3.2 Slim (`gzip_embed,irify_exclude`) 各档位实测

| 档位 | 规则规模 | 裁剪方法数 | 原始体积 | 相对 `main` 减少 | 叠加 PR #5487 预计 |
| :--- | :--- | ---: | ---: | ---: | ---: |
| `off` (`main` 基线) | 0 | 0 | 171.27 MiB (`179,590,114` B) | — | ~166.0 MiB |
| `tier1`（纯 ANTLR/AST） | 4 条 | 4,477 | 169.82 MiB (`178,065,074` B) | **-1.45 MiB (-0.85%)** | ~164.6 MiB |
| **`tier2`（当前 PR 默认，已验证）** | **9 条 + 6 白名单** | **11,333** | **167.22 MiB (`175,346,658` B)** | **-4.05 MiB (-2.36%)** | **~162.0 MiB** |
| 方案 A（`tier3` 扩展黑名单候选） | 25 条 + 8 白名单 | 19,003 | 161.38 MiB (`169,222,098` B) | **-9.89 MiB (-5.77%)** | **~156.2 MiB** |
| 方案 B（反向白名单，预估） | `ALL` + `!yaklib` | ~33,000+ | ~153–157 MiB | **~-14 ～ -18 MiB** | **~148–152 MiB** |
| `ALL`（理论极限，不可直接运行脚本） | 全部 | 47,394 | 147.16 MiB (`154,311,570` B) | **-24.11 MiB (-14.08%)** | ~141.9 MiB |

---

## 4. 修复后旧 `tier2` 之后的剩余可裁剪分布（`go tool nm -size` 实测）

> 本节统计基于**修复后的旧 `tier2`**（不含 Tier C 新增包）。Tier C 已把 `common/yakgrpc/ypb`、`common/yak/ssa`、
> `common/sarif`、`common/cybertunnel`、`google.golang.org/{grpc,protobuf/internal}`、`go-rod/rod`、`gvisor`
> 纳入裁剪，因此下表中对应行（尤其 `ypb` 6,075 / `common/yakgrpc` 1,222 / `common/sarif` 737）已不再计入剩余量。

`tier2` → `ALL` 之间剩余 **37,393 个反射保活方法（分布在 1,390 个包）**，仅 `.text` 代码段占 **8.55 MiB**（叠加 `.rodata`/类型表/`pclntab` 后约 **22.5 MiB Full / 20.1 MiB Slim**）。Top 包级分布及 `yaklib` 暴露审计如下：

| 剩余 `.text` (KiB) | 剩余方法数 | 包路径 | `yaklib` 引用 | 评估备注 |
| ---: | ---: | :--- | :---: | :--- |
| 1,442.7 | 1,197 | `github.com/xuri/excelize/v2` | 0 | 单体最大漏网包（总二进制 ~2.5–3 MiB），可优先纳入 |
| 412.2 | 6,075 | `common/yakgrpc/ypb` | 16 | **不可整包裁剪**（`yaklib` 引用），需方案 C 方法级处理 |
| 288.3 | 1,628 | `common/ai/aid/aicommon` | 0 | 内部 AI 编排包，可纳入 |
| 264.9 | 1,222 | `common/yakgrpc` | 0 | gRPC 服务端内部包（注意排除 `ypb`） |
| 199.8 | 1,038 | `common/utils` | 多处 | 通用工具包，建议保留 |
| 149.0 | 995 | `common/yak/ssaapi` | 多处 | **必须保护**（Yak 脚本反射 `*ssaapi.Program` 等） |
| 143.3 ~ 33.0 | ~2,200 | 各语言 `*/parser`（csharp/rust/php/cpp/java/scala/kotlin/go/c/yak） | 0 | **传递保活漏洞**：因 `*2ssa` 嵌入 `*parser.BaseVisitor` 被反向拖活 |
| 137.4 | 737 | `common/sarif` | 0 | 内部 SARIF 报告模型，可纳入 |
| 127.1 | 266 | `common/openapi/openapi3` | 0 | 内部 OpenAPI 解析，可纳入 |
| 120.5 | 218 | `common/pcapx/pcapdb` | 16 | **必须保护**（内置 AI 工具 `pcap/load_pcapfile.yak` 使用） |
| 100.0 | 684 | `common/ai/aiforge` | 0 | 内部 AI Forge，可纳入 |
| 98.0 | 214 | `github.com/ProtonMail/go-crypto/openpgp/packet` | 0 | 内部加密包，可纳入 |
| 95.1 | 195 | `go/parser` | 0 | 内部 Go 源码解析，可纳入 |
| 92.8 | 626 | `common/ai/aid/coordinator` | 0 | 内部 AI 协调器，可纳入 |
| 83.8 | 165 | `debug/dwarf` | 0 | 内部 DWARF 调试解析，可纳入 |
| 76.6 | 128 | `github.com/russross/blackfriday/v2` | 0 | Markdown 渲染库，可纳入 |
| 71.1 | 311 | `common/ai/aid/aireact` | 0 | 内部 AI ReAct，可纳入 |
| 70.1 | 41 | `golang.org/x/image/draw` | 0 | 图像处理库，可纳入 |
| 69.8 | 158 | `common/browser` | 0* | **需保护**（实测内置 AI 工具 `browser/use_browser.yak` 反射调用） |
| 45.0 | 65 | `github.com/google/pprof/profile` | 0 | 性能剖析包，可纳入 |
| 44.4 | 113 | `github.com/go-git/go-git/v5` | 4 | **必须保护**（`yaklib` 引用） |

---

## 5. 三种后续演进方案对比（供团队评审）

### 方案 A：扩充黑名单（已在本 PR 以 Tier C 落地）
- **状态**：本 PR 的 `tier2`（Tier C）即方案 A 的第一批实现：生成解析器 + `ypb`/`yakgrpc`/`grpc`/`protobuf internal`/
  `rod`/`gvisor`/`ssa`/`sarif`/`cybertunnel`/`antlr runtime`，Full **-17.09 MiB（-7.09%）**、Slim **-7.17 MiB（-3.98%）**（见 2.2）。
- **后续可继续扩充的做法**：
  1. 补上 `*2ssa`（如 `csharp2ssa.`/`rust2ssa.`/`php2ssa.`/`java2ssa.`/`cpp2ssa.`/`scala2ssa.`/`kotlin2ssa.`/`go2ssa.`/`py2ssa.`/`ts2ssa.`/`js2ssa.`）以切断 `BaseVisitor` 传递保活链；
  2. 纳入 `excelize/v2`、`common/ai/aid/`、`common/ai/aiforge`、`common/sarif`、`common/openapi/`、`ProtonMail/go-crypto`、`blackfriday/v2`、`debug/dwarf`、`go/parser`、`x/image/`、`pprof/profile`、`common/netstackvm` 等已验证非脚本反射的大包（注意避开实测被内置 AI 工具触发的 `common/browser` 与 `ssa_compile`）。
- **剩余收益（历史档位 `tier3` 候选估算）**：再 Full **-20.5 MiB（总降 ~9%）**，Slim **-9.9 MiB（总降 ~5.8%）**。
- **风险与成本**：**低**。不改工具架构，仅增补 `profiles.go` 列表；每新增一条都必须在 `--profile tier2` 下跑通
  `common/yak` 反射闭包锚点（0 意外裁剪）+ 全量测试，并配合全新 `YAKIT_HOME`（77 AI 工具 + 49 核心插件）冒烟。

### 方案 B：反向白名单模式（`ALL` + 自动生成 `yaklib` 可达包白名单）
- **做法**：
  - 剩余 8.55 MiB `.text` 高度长尾（1,390 个包），手工维护黑名单边际递减。
  - 改为默认开启 `ALL` 裁剪，并通过 Go AST/类型检查脚本自动扫描 `common/yak/yaklib` 导出函数/常量的全部参数与返回值类型所属包 + Go 标准库 + 已知动态插件包，生成 `!` 白名单并接入 CI 校验。
- **收益**：Full **~-26 ～ -30 MiB**，Slim **~-14 ～ -18 MiB**；叠加 PR #5487 后 Full 可压至 **~190 MiB**、Slim 压至 **~149 MiB**（**对 Slim 收益翻倍以上**）。
- **风险与成本**：**中**。需要维护白名单生成/校验脚本，并用裁剪后的 `yak` 二进制跑全量集成测试，防止遗漏某个冷门 Yak 插件动态返回的三方类型。

### 方案 C：Linker 方法表压缩 + 方法名级细粒度裁剪
- **做法**：
  - Tier C 已经把 `common/yakgrpc/ypb`（6,075 个 `Get*`/`ProtoReflect`/`Descriptor` 方法）整体裁剪；
    方案 C 针对的是**剩余包内仍被脚本反射的少量方法**（如 `common/yak/ssaapi`、`common/utils`），在 `deadcode.go`
    裁剪未达方法的同时同步压缩 `uncommonType.methods` 并更新 `Mcount`（避免 `reflect.Type.Method(i)` 遇到空 `Mtyp` panic），
    从而支持**方法名级**白名单。
- **收益**：在方案 A/B 基础上额外再省 **~2.5–3 MiB**（Full & Slim 均有收益）。
- **风险与成本**：**高**。直接操作 Go 运行时 `abi.UncommonType` 二进制布局，跨 Go 大版本维护成本明显高于方案 A/B，建议仅在方案 A/B 落地后仍有强需求时再考虑。

---

## 6. 团队评审建议 Checklist

1. **当前 PR #5488（`tier2`）是否先合入？**
   - 已有全平台 13 产物 CI 实测（Full -13~15M / Slim -4~5M），77 AI 工具 + 49 核心插件全绿，且保留 `reflect_prune_profile=off` 一键回退开关。
2. **下一阶段优先选 方案 A 还是 方案 B？**
   - 追求最稳最省心：先推 **方案 A（`tier3`）**，把 Full 压到 **< 200M**、Slim 压到 **~156M**。
   - 追求 Slim 极致瘦身（< 150M）：投入一次自动化 AST 白名单扫描，直接上 **方案 B**。
3. **是否需要在 CI 中增加一条“使用裁剪后产物跑 `YAKIT_HOME` 初始化 + 关键 Yak 脚本冒烟”的门禁步骤？**（强烈建议，可提前拦截类似 `pcapx` / `browser` / `javajive` 被误裁的问题。）

---

## 7. Linker 扩展研究（非反射）：`__gopclntab` 前缀折叠 & `pcline` 行号表裁剪实测

除 `deadcode.go` 反射裁剪外，对 `tier2` 产物的段级剖析发现 `__gopclntab` 占整个二进制近 **30%**（Full `59.81 MiB` / Slim `44.60 MiB`，其中 `pcln/functab/inltree` `22.00 MiB`、`funcnametab` `20.36 MiB`、`pctab` `16.38 MiB`；泛型仅占 `funcnametab` 的 `9.9%` / `2.01 MiB`）。

我们基于同一 `-overlay` 通道对 `cmd/link/internal/ld/pcln.go` 做了两项非反射 Linker 实验并本地实测（`darwin/arm64`，`-trimpath -ldflags "-s -w"`，**叠加在 `tier2` 之上**）：

1. **`funcnametab` 路径前缀折叠**：在 `generateFuncnametab` 中将重复前缀 `github.com/yaklang/yaklang/common/` → `y/`、`github.com/yaklang/yaklang/` → `yk/`、`github.com/` → `gh/`（不影响反射与运行逻辑，仅缩短堆栈显示名）。
2. **`pctab` 行号表（`pcline`）裁剪**：在 `generatePctab` / `writeFuncs` 中跳过目标函数的 `pcline` 表并置偏移为 `0`（Go runtime 原生支持 `pcline == 0` 返回未知行号 `:0`；**`pcsp` 栈回溯与 `pcdata` GC 栈图 100% 保留**）。分为两档：
   - `cold`：仅裁剪三方库 + 生成的 ANTLR parser / `*2ssa`，**保留全部 Yaklang 业务代码行号**；
   - `ALL`：裁剪全部函数行号表（测理论上限）。

### 7.1 实测收益（原始二进制体积 & Zip 压缩体积，叠加在 `tier2` 之上）

#### Full (`gzip_embed`)

| 实验项（叠加在 `tier2` 之上） | 原始体积增量 | Zip 体积增量 | 相对 `main` 累计原始减少（不含 #5487） | 叠加 #5487 后预计 Full |
| :--- | ---: | ---: | ---: | ---: |
| `tier2` 基线 | +0.00 MiB | +0.00 MiB | -14.21 MiB | ~204.9 MiB |
| `+ fold (yaklang/common -> y/)` | **-5.94 MiB** | -0.13 MiB | -20.15 MiB | ~199.0 MiB |
| `+ fold (yaklang + github.com -> gh/)` | **-6.25 MiB** | -0.14 MiB | -20.46 MiB | ~198.6 MiB |
| `+ strip pcline (cold: 三方库 + parser)` | **-4.08 MiB** | **-2.56 MiB** | -18.29 MiB | ~200.8 MiB |
| `+ strip pcline (ALL)` | **-7.57 MiB** | **-4.95 MiB** | -21.78 MiB | ~197.3 MiB |
| **`+ fold(all) + strip pcline(cold)`（推荐平衡档）** | **-10.35 MiB** | **-2.71 MiB** | **-24.56 MiB** | **~194.5 MiB** |
| `+ fold(all) + strip pcline(ALL)`（极限档） | **-13.84 MiB** | **-5.10 MiB** | **-28.05 MiB** | **~191.0 MiB** |

#### Slim (`gzip_embed,irify_exclude`)

| 实验项（叠加在 `tier2` 之上） | 原始体积增量 | Zip 体积增量 | 相对 `main` 累计原始减少（不含 #5487） | 叠加 #5487 后预计 Slim |
| :--- | ---: | ---: | ---: | ---: |
| `tier2` 基线 | +0.00 MiB | +0.00 MiB | -4.05 MiB | ~162.0 MiB |
| `+ fold (yaklang/common -> y/)` | **-3.43 MiB** | -0.09 MiB | -7.48 MiB | ~158.6 MiB |
| `+ fold (yaklang + github.com -> gh/)` | **-3.75 MiB** | -0.10 MiB | -7.80 MiB | ~158.3 MiB |
| `+ strip pcline (cold: 三方库 + parser)` | **-2.61 MiB** | **-1.71 MiB** | -6.66 MiB | ~159.4 MiB |
| `+ strip pcline (ALL)` | **-5.97 MiB** | **-4.01 MiB** | -10.02 MiB | ~156.0 MiB |
| **`+ fold(all) + strip pcline(cold)`（推荐平衡档）** | **-6.36 MiB** | **-1.81 MiB** | **-10.41 MiB** | **~155.6 MiB** |
| `+ fold(all) + strip pcline(ALL)`（极限档） | **-9.72 MiB** | **-4.11 MiB** | **-13.77 MiB** | **~152.3 MiB** |

### 7.2 关键发现与取舍评估

1. **前缀折叠 vs 行号裁剪的互补特性**：
   - **前缀折叠**：立省 **6.25 MiB (Full) / 3.75 MiB (Slim)** 原始磁盘与 OSS 裸包体积，但因重复 ASCII 前缀本就极易被 LZ77 压缩，对 Zip 仅省 `~0.14 MiB`。运行时堆栈显示为 `y/yak/ssa.(*Program).handlerType.func1()`，清晰可读且零风险（仅需确认业务中无依赖 `runtime.FuncForPC(...).Name()` 做 `github.com/yaklang/yaklang/` 前缀精确匹配的逻辑）。
   - **`pcline` 行号表裁剪**：`pcline` 是高熵 varint delta 编码流，Zip 几乎压不动，因此 **Zip 转化率高达 ~65%**（Full Zip 实省 **2.56–4.95 MiB**，Slim Zip 实省 **1.71–4.01 MiB**），是极少数能显著压缩传输体积的纯链接优化！
2. **日志与堆栈副作用实测**：
   - `strip pcline (ALL)` 会让基于 `runtime.Caller` 的日志位置与 panic 堆栈全部显示为 `?:0`，**不建议直接用于生产排障**。
   - `strip pcline (cold)`（仅裁三方库与 ANTLR 生成 parser，保留 Yaklang 自身业务包及日志框架行号）：业务代码 panic 与日志行号 100% 完整保留，仅三方库/parser 内部帧显示 `?:0`，**综合性价比最高**。
3. **结论建议**：
   - 若团队认可，可在 PR #5488 合入后，在同一 `tools/reflect-prune-link` 通道中通过独立开关（如 `--fold-prefix` / `--strip-cold-pcline`）接入 **`fold(all) + strip pcline(cold)`**，可再白捡 **Full -10.35 MiB（Zip -2.71 MiB）** 与 **Slim -6.36 MiB（Zip -1.81 MiB）**，与 #5487 + #5488 叠加后 Full 直接压进 **~194 MiB**、Slim 压进 **~155 MiB**。

