# SSA 并行单元编译：开发与门禁主文档

本文件是这条开发线的**唯一主文档**，随分支提交演进。证据目录
`/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/` 只保存原始
产物和本文件的同步副本，不另行维护第二套结论。

- 分支：`test-1/for-artex/enhance/ssa/parallel-unit-compile`
- Worktree：`/home/wlz/Developer/yaklang-workspace/test-1-for-artex-enhance-ssa-parallel-unit-compile`
- 当前代码提交：性能代码停在 `d07ea5fe5e`（蓝图成员按指令 ID 替换，2026-10-23T07:14+08:00）；其后只有文档提交。本地 go.mod 仍只有未提交的 javajive replace。ARTEX 门禁仍是 R-9 的 `c9293114ce`，本轮没有复跑 ARTEX。
- 推进顺序（硬约束）：**功能修好 → 小项目达到预期 → 大项目**。不跳步、不并行抢跑。
- 状态约定：**已证实**＝有可复现命令/夹具或直读产物支撑；**待验证**＝仅推断或样本不足。

---

## 0. 当前状态看板

| 项目 | 状态 |
|---|---|
| 阶段 | **2A 验收进行中：Hue 必须 exit 0、四阶段 succeeded、墙钟≤1200s，3GiB available 护栏不变**。旧两次护栏停止均不通过（§10） |
| 小项目（Go / ARTEX 821 文件快照） | **未达标**：R-9 同二进制三次 `ir_codes` 300176–300273（跨度 97），源区间 92434–92445 |
| 大项目（Java/PHP/Python/Go/C） | 已执行用户指定的 OFBiz / Hue 专项运行（§9），不作为多语言门禁通过证据 |
| yaklang 全量自扫描 | **未启动**（门禁禁止） |
| 语言门禁体系 | 仅完成 A 线；B 的语言能力盘点与统一入口**未实现**，只做了口径设计 |
| 最近一次运行 | 2026-10-23T07:16–07:58 Hue `hue-bp-01` exit 0、四阶段 succeeded，墙钟 41m 50s（2509.952s）。比 35m 27s 和 38m 35s 都慢。未过 30m，也未过 20m。见 §10.4–10.5。未推送。 |
| 最近一次确定性结论 | 2026-10-22T16:36+08:00：`overflowState` 已恢复结构体类型，`Request` 锚点三次一致；结构计数跨度 262→97，Undefined 跨度 112→34。剩余差异集中在包级常量就绪顺序、闭包 FreeValue 继承和无源码合成函数桶。 |
| 未解决高优先级问题 | ISSUE-006 / 007 / 008 / 009 / 010 / 011 / 012 / 015 / 016 / 017（见 §6）。016 的确定性回归已绿，ARTEX 未复跑。017：Hue 仍未跑完 |

### 0.1 各语言门禁状态

| 语言 | 小项目 | 大项目候选 | 门禁状态 |
|---|---|---|---|
| Go | ARTEX（821 文件冻结快照） | yaklang 自身（10333 go） | **进行中，未达标** |
| Java | 未选定/未运行 | javacms/core（7767）或 spring-project（32377） | 未开始 |
| PHP | 未选定/未运行 | moodle（7732） | 未开始 |
| Python | 未选定/未运行 | pythoncms（4281） | 未开始 |
| C | 待确认现有夹具与支持程度 | — | 未开始 |
| JavaScript / Yak | 未盘点 | — | 未开始 |

---

## 1. 小项目验收口径（硬门禁，不可放宽）

小项目（当前为 ARTEX）必须**同时**满足：

1. 多次运行的结构计数与调用边一致。任何计数浮动必须有机制解释，并证明不影响语义；
   不允许"给出一个区间就算通过"。
2. 调用点 callee 解析正确，`Undefined` 有效性分类（`UndefinedMemberValid` /
   `UndefinedMemberInValid`）不随运行变化。
3. `ir_offsets` 的**源区间集合**稳定，不是只比较行数。
4. 原有测试、`-race`、go2ssa 全包全绿。历史旧 SHA 的绿不能替代最新修改后的验证。
5. 运行在既有时间/内存预算内，3GiB `MemAvailable` 护栏不触发；不改默认并发/超时/预算。
6. 门禁脚本可重复执行，第二次运行与同身份基线一致；失败样本不得用来生成允许漂移的基线。

每次运行（小项目/大项目/诊断对照）强制：独立 run 目录、独立 DB、独立
`YAKIT_HOME`/`TMPDIR`/`GOTMPDIR`，并保留 CPU / heap / goroutine(debug=2) /
mutex / block / allocs / runtime / db-stats 全部证据。profile 是后续优化输入，
不是可选附件。

---

## 2. 提交记录

> 规则：每次 commit 追加一节。格式固定为「SHA + 标题 + 文件/行数」「问题与根因（已证实/待验证）」
> 「测试：命令、范围、真实退出码」「随后运行记录」。本文件建立时对此前提交做回溯补录。

### 2.1 `c732096e4e` perf(ssa): drop settled ordinary versions from scope chains

- 改动：`common/yak/ssa/scope_value_release.go`、`common/yak/ssa/ssautil/limited_link.go`、
  `common/yak/ssa/ssautil/scope.go` 及 2 个测试；5 文件 +120 / −2。
- 问题：版本链（scope chain）保留所有已 settled 的普通版本，长链让遍历与查找随版本数线性变慢。
- 根因（已证实）：`limited_link`/`scope` 的读路径逐节点遍历；普通版本一旦 settled 不再影响后续语义，
  却仍留在链上。
- 测试：`common/yak/ssa`、`common/yak/ssa/ssautil` 相关用例；`-race` 在上述两包通过（详见
  `ssa-review-20261019/yak-memory-20261020/`）。
- 运行记录：见 §3 R-1 / R-2（ARTEX 与 rebase 后复跑）。该提交后 ARTEX `ir_codes` 与
  `ir_offsets` 出现变化，归因仍未完全闭合（见 ISSUE-005）。

### 2.2 `65f4f3dbfa` fix(ssa): read version chains under the scope lock

- 改动：`common/yak/ssa/ssautil/scope.go`、`common/yak/ssa/ssautil/concurrent_link_test.go`；
  2 文件 +88 / −5。
- 问题：并发读版本链时未持锁，`-race` 报 21 个 data race（`Last`/`Append`、
  `GetAllVariableNames`/`ForEach`）。
- 根因（已证实）：链节点的读操作绕过了既有 `linkMu`；不是缺少新锁，而是读路径没进锁。
- 决策：**不**在 `LinkNode` 内新增 mutex（会引入新的锁层次与拷贝成本）。
- 测试：`TestConcurrentReadTrim` 加入回归；`-race` 三包通过。
- 运行记录：无独立项目运行（race-only 修复）。

### 2.3 `60d30c12d5` fix(ssa): settle index dedup only for flushed ids

- 改动：9 文件 +429 / −25（`database_cache_index.go` 为主，含 `index_release_test.go` 等）。
- 问题：索引去重水位把"已分配但尚未 flush"的 ID 也当作已落盘，导致后续新关系被丢掉，
  `ir_indices_v1` 与 offset 关联不完整。
- 根因（已证实）：水位取的是 `nextID+1` 而非"最后一次成功 flush 的 value id"；`IrIndex`
  本身没有唯一约束，只有非唯一 `idx_ir_indices_program_value`。
- 测试：新增 `TestReleaseSettledKeepsUnflushedIndexWritable`、`FindByVariableEx`、去重用例；
  `-race` 三包通过。
- 运行记录：R-3（`artex-20261020-1600-60d30c12d571`）**未通过门禁**：
  `ir_codes=426884`（相对参考 +37799）、`ir_offsets=247012`（−3912）。

### 2.4 `6480924e2a` fix(ssadb): restore dialect index check after rebase

- 改动：`common/yak/ssa/ssadb/database.go`；1 文件 +9。
- 问题：rebase 后 `hasNamedIndex` 方言判断丢失，索引存在性检查恒走错分支。
- 根因（已证实）：rebase 冲突解决时该helper被丢。
- 测试：ssadb 包用例 + 后续 core/ARTEX 复跑。
- 运行记录：R-4（`core-20261020-142004-6480924e2a55`，core 50 分钟上限内完成，用户认可 core 达标）。

### 2.5 `958fd9e8b4` fix(ssa): 导出集在首次 PreHandler 确定，import 绑定延迟到 Binding 阶段

- 改动：4 文件 +496 / −13
  - `common/yak/go2ssa/builder_ast.go` +163
  - `common/yak/ssa/member_relations.go` +16
  - `common/yak/go2ssa/test/export_method_resolution_test.go` 新增 94
  - `common/yak/ssaapi/go_declaration_reference_test.go` 新增 236
- 问题：并行单元编译下，跨包静态方法调用的 callee 解析到新发射的 `Undefined`，而不是声明处
  创建的方法函数；同时 import 命名空间在不同运行拿到不同的导出成员数（少 60 个 `DB$*`、
  整文件缺 `DB$SetBool` 键），且成员关系正反两向用了两个不同 key。
- 根因（已证实，三处独立）：
  1. 方法分类过晚：`buildMethodDeclFront` 只在 lazy body 真正构建时才
     `fun.Type.IsMethod=true`，导出遍历 `!IsMethod()` 于是把接收者方法发布成包级函数。
  2. 导出集物化时序：`handleImportPackage` 在依赖的 prehandler 尚未跑完全部文件时就
     `ExportValue.ForEach`，读到顺序相关的部分快照。
  3. 成员关系键：`AddObjectKeyPair`（反）+ `AddMember`（正）各发射一个 const 键，只共享字符串。
- 修复要点：
  - 导出集在首次 prehandler 按 Go 规则确定：排除接收者方法、`main`、未导出名
    （`goExportedName`：首字符 `unicode.IsUpper`）、与类型同名的合成构造函数；全局变量同样过滤。
  - 方法在声明阶段即 `SetMethod(true)`，`bindGoMethod` 挂到接收者类型方法集与蓝图；
    类型未就绪时捕获声明库并注册 `DeferredBuildKindBinding` 重试。
  - import 命名空间改在 Binding 阶段一次性绑定完整 `ExportValue`。
  - 新增 `BindMemberRelation`：同一 key 写正向与反向，幂等。
  - **方法调用保持成员调用表示**（承载接收者与参数，保数据流），身份经
    `GetMethod(receiver.Type, name)` 解析到声明函数。首版曾直接返回函数本体，
    破坏 topdef/side-effect/接口/闭包断言，已回退。
- 测试（真实退出码）：
  - `scripts/ssa-test.sh`：`./common/yak/go2ssa/...` exit 0（`go2ssa` 0.009s、`go2ssa/test` 18.214s）。
  - 四个新回归全 PASS：`TestGoImportedStaticMethodCallees`（并发 1/4 × 值/指针/返回值接收者）、
    `TestGoPreHandlerMethodDeclarationIdentity`、`TestGoPreHandlerEarlyImportBindsCompleteExportSet`、
    `TestGoPreHandlerImportRelationUsesSingleKey`。
  - `-race`：`ssa` 14.748s、`ssautil` 1.162s、`ssaapi` 48.001s、`go2ssa/test` 90.506s，
    全部 `ok`，`DATA RACE=0 FAIL=0`。
  - `go build ./common/yak/cmd/yak.go` exit 0。
- 运行记录：R-5（`artex-958fd9e8b4-20261021-033904`）——见 §3，**未通过**。

### 2.6 `c0e7b83589` fix(ssa): 具名非结构类型的方法也挂到类型方法集

- 改动：`common/yak/go2ssa/builder_ast.go`、`common/yak/go2ssa/test/export_method_resolution_test.go`；
  2 文件 +42 / −7。
- 问题：`type Status string`、`type companyScopeInputs []db.ScopeInput` 这类定义类型的接收者方法
  在导出表里是 `AliasType`，而 `bindGoMethod` 只对 `*ssa.ObjectType` 调 `AddMethod`，
  方法函数存在且 `is_method=true`，但调用方 `s.Terminal()` 无法从接收者类型解析回声明。
- 根因（已证实）：`bindGoMethod` 的类型判断过窄；`AliasType` 同样有方法集
  （`baseType.AddMethod`），被跳过。
- 修复：只要类型实现 `AddMethod(string, *ssa.Function)` 就挂上；指针接收者 verbose 标记仍只用于结构体。
- 测试：新增 `TestGoNamedNonStructMethodResolves`；与既有导入静态方法回归一起
  `-count=1` exit 0（`go2ssa/test` 0.161s）。
- 运行记录：R-6（`artex-c0e7b83589-20261021-040658`）——见 §3，**未通过**。
- 说明：本次提交**未**附带 `-race` 全量重跑；`-race` 绿仍是 `958fd9e8b4` 的结论，不能自动覆盖
  本次改动（见 ISSUE-010 旁注与 §5 待办）。

### 2.7 `27d7e2b4b7` perf(ssa): cap the WAL, keep the ANTLR cache, and count DB writes

- 改动：12 文件 +192 / −41。`common/consts/database.go`、`ssa.go`、
  `common/yak/ssaapi/ssa_compile_utils.go`、`struct_scan_state.go`、
  `common/yak/ssa/ssadb/db_op_stats.go`、`database.go`、`common/yak/ssa/func.go`、`type.go` 及测试。
- 问题（1102 中止跑的监控，已证实）WAL 没有上限，争抢磁盘时涨到 577MiB；
  结构扫描逐规则 info 占了日志七成；db-stats 四个桶全是 0；
  方法调用打出 22 次 `method call, but object is nil`。
- 根因（已证实）：
  - go-sqlite3 v0.0.2 没有通用 `_pragma` DSN（上游未合并），`db.Exec` 的 PRAGMA 只落到连接池里的一个连接。
    改在 `SQLiteExtend` 的 ConnectHook 里对每个新连接执行 `journal_size_limit=64MiB`。
  - 这个 GORM fork 在 `gorm.Open` 时把 `gorm.DefaultCallback` 复制一次就不再读。回调挂到已经打开的库上等于没挂。
    改为导入 `ssadb` 时挂到默认回调。
  - `SetMethod` 会用调用点的接收者类型覆盖方法自己的声明类型。声明类型一旦记下就不再替换。
- 待验证：保留 ANTLR 缓存能否减少 ATN 分配。R-8 的 final alloc_space 仍是
  `AdaptivePredict` 占 73.7%，不支持“每 25 个文件重置就是这 70% 分配的原因”。
- 测试（提交前，不是全套）：`TestSSADatabaseOpenOptions`、
  `TestDBOpCallbacksTimeCreatesOnDatabasesOpenedLater`、`TestSetMethodKeepsTheDeclaringReceiver`、
  `TestAntlrCacheResetDefaults` 均 exit 0。本 SHA 没有重跑完整 `scripts/ssa-test.sh`、`-race` 和 go2ssa 全包。
- 运行记录：R-8。**未通过**门禁，未推送。

### 2.8 `c9293114ce` fix(ssa): retarget forward named types and keep unknown zeros typed

- 时间：2026-10-22T16:10+08:00。8 文件 +487 / −13。改动：新增
  `common/yak/go2ssa/forward_type.go`（218 行）、
  `common/yak/ssaapi/go_ir_state_test.go`（178 行）；
  `builder_ast.go`、`builder_literal.go`、`zero_value_test.go`、
  `common/yak/ssa/fake_import.go`、`ssa_predefined.go`、`type.go`。
- 问题（已证实，R-8 同二进制差异的最小复现，不是再跑一次 ARTEX）：
  1. 外层文件先到时，`Compactor.overflow` 的类型是 `any`（kind 6），不是声明的结构体。
  2. `Context.Tasks` 同样停在 `any` 时，已声明的 `Store.Get` 被记成 `UndefinedMemberInValid`。
  3. `Any` / `Blueprint` 的零值被 `EmitConstInst(0)` 写成已知数字。
  4. 虚拟 `http.Request` 的 `Range` 和容器 range 落在第一个引用文件上，两种文件顺序都会发生。
- 根因（已证实）：
  - `buildTypeName` 在同包名字尚未导出时直接 `CreateAnyType()`，之后没有把字段指回真正的声明。
  - `getDefaultValue` 对 `ClassBluePrint` 和 default 分支返回数字 `0`，不保留类型。
  - `fakeGetType` / `fakeImportType` 把引用点 token 交给 `CreateBlueprint`，合成节点继承了使用处光标。
- 修复：绑定阶段把前向名字替换成已导出的同一个类型对象；未知零值改为带原类型的 `Undefined`（`SetTypeExact`，不走 `Blueprint.Apply`）；Go/TS/Python 路径的虚拟类型不再继承引用处 range。没有用排序或删指令让计数变小。
  Java/PHP 的导入点 range 在这一版被误删，见 §2.9。
- 测试（`scripts/ssa-test.sh`，`YAKIT_HOME`/`TMPDIR` 在 `/mnt/data/scan-outputs/ir-state-20261022-1443/`）：
  - 修复前 RED：`forward-red.log`、`virtual-red.log`、`unknown-zero-red.log` 均为 exit 1。
  - 修复后 `TestGoIRState|TestGoDefaultValue`：go2ssa 与 ssaapi exit 0。
  - `./common/yak/go2ssa/...` 最后一次 exit 0（0.012s + 19.292s）。
  - `ssaapi -run TestGo` exit 0（0.840s，在空闲清理改动之前）。
  - `ssaapi/test/golang` exit 0（7.342s，同样在该清理之前）。
  - `-race -run '^(TestFakeImport|TestGoIRState|TestGoDefaultValue)'` 三包 exit 0（ssa 1.698s、go2ssa 5.609s、ssaapi 2.908s），在最后一次代码改动之后。
- 构建：`go build -o /mnt/data/scan-outputs/ir-state-20261022-1443/yak ./common/yak/cmd/yak.go` exit 0。
  sha256 `21853986c6815af02ad3f4d95c5f1b21889980eceb76ad695cb6e900b238ac32`。
- 未验证（截至提交时）：完整 `scripts/ssa-test.sh` 没跑；`ssa`/`ssadb`/`ssaapi` 全量 `-race` 没跑；
  没有单独的落库再加载断言；**ARTEX 没有复跑**。R-8 的结构计数和源区间差集不能据此宣布消失。未推送。

### 2.9 `511b63174c` fix(ssa): keep the import range for languages that pass one

- 问题（已证实）：完整套件在 `common/yak/java/tests` 的 `TestImportSourceCodeRange` 失败。
  该用例要求导入类型以 `import java.io.PrintWriter;` 作为来源位置之一。
- 根因：`c9293114ce` 让所有语言的虚拟类型都不带 range，把 Java/PHP 已有的导入点语义一起删了。
  这是用 Go 的修复去覆盖其他语言的合法行为。
- 修复：`createVirtualBlueprint` 按 token 区分。Java/PHP 传导入语句 token，保留原行为；
  Go/TS/Python 传空时清空 range。Go 的两个 `ImportTypeFromLib` 调用显式传 `nil`。
- 测试：`TestImportSourceCodeRange` exit 0；`TestGoIRState*`、`TestGoDefaultValue*` exit 0。
- 影响：ARTEX 的 Go 路径等价（`c9293114ce` 也是无条件清空，现在只是显式传 `nil`），
  R-9 的 Go 产物不需要重跑。
- 完整套件（2026-10-22T16:45:48 启动，16:56:58 结束）：
  `scripts/ssa-test.sh` 无额外参数，`YAKIT_HOME` 在工作树 `.db/full-suite-20261022-1650/yakit`。
  日志 `/mnt/data/scan-outputs/ir-state-20261022-1609/full-ssa-test-2.log`，28293 行。
  `^ok` 98 行，`^--- FAIL` 和 `^FAIL` 都是 0。最后一包 `common/yak/syntaxflow_scan` 10.773s 通过，
  日志停在脚本最后一行，进程已退出。
  日志里有 `SyntaxFlow Scan Init Program By Names Failed`，对应用例自己断言缺失程序，
  包仍是 `ok`。这一次覆盖了修复后的代码（含 Java range 修正）。
  `ssa`/`go2ssa` 全量 `-race`：exit 0（ssa 13.597s、go2ssa 1.049s，0 条 DATA RACE）。
  仍未跑：`ssadb`/`ssaapi` 全量 `-race`。

### 2.10 `fc28d378bb` perf(ssa): keep instruction batches inside the byte budget

- 问题（已证实，见 §9.6）：2026-10-22 的 Hue 编译主线程停在
  `FlushInstructionSaver` 和 `SQLiteTx.Commit` 上，CPU 利用低，同一天先被
  3GiB 护栏停在 review 67%。当时同时观测到堆增长和 GC 开销，但没有证据证明它们
  都是 DB 等待造成的；本轮 §10 另核对机器内存归因，不能把堆差写成泄漏或因果证明。
- 根因（已证实，各有失败测试）：
  1. `Cache` 把记录包成 `*saveTask[D]` 后没有把 `WithSaveByteBudget` 传给 `Save`，
     32MB 上限被静默丢掉，批次只受行数限制。
  2. 批量释放作用域时 `GetBasicBlockByID` 回读已经落盘的基本块。
     回读造不出编译期 `ScopeTable`，反而把 IR 和成员图装回内存。
  3. residency 的 `skipEviction` 在 `c.mu` 里执行，谓词可以重入这张表。
- 修复：字节预算按 `task.data` 计量后再交给 `Save`；释放只看
  `residentInstruction`，不再回读已溢出的块；谓词先取快照、锁外判断、回锁复核 generation。
  没有改 ttlcache，没有放宽护栏、并发或超时。
- 文件：6 个，+304/−59。`cache.go`、`databasex.go`、
  `database_cache_instruction.go`、`scope_value_release.go`，加
  `hue_regression_test.go`、`hue_release_regression_test.go`。
- 测试（日志在 `/mnt/data/scan-outputs/hue-perf-fix-20261022-1800/tests/`，按日志判定）：
  RED 两份都是断言失败（`red-dbcache.log` 字节 `"12" <= "10"` 失败，
  五个谓词子测试在锁内；`red-ssa-release.log` 回读计数 1）。
  GREEN：`dbcache` 全包 4.911s exit 0；`dbcache -race` 6.118s exit 0；
  `ssa` 全包 12.993s exit 0；释放相关 `-race` 1.604s exit 0。
  没有 `--- FAIL`，没有 DATA RACE。
- 随后项目运行：§9.6 的 `hue-rerun-20261022-1854`。没有跑完，不能把单测通过当成 Hue 已修好。

### 2.11 `4c0b822b37` fix(ssa): preserve dirty relations and EOF source ranges

- 9文件 +306/−29：`common/utils/memedit/editor.go` +24；`common/yak/ssa/database_cache_instruction.go` +24/−12；
  `common/yak/ssa/ssadb/{code.go,offset.go}` 各+2/−2；`common/yak/ssaapi/pprof_collector.go` +19/−13；
  新 `ssa/relation_persist_budget_test.go` 90行、`ssadb/source_range_eof_test.go` 43行、
  `ssaapi/pprof_memory.go` 62行、`ssaapi/runtime_memory_test.go` 40行。
- 已证根因、RED/GREEN、原始退出码、命令范围详见§10.2，关联ISSUE-019/020/021。
  保留成员关系两向、显式UPDATE、EOF来源和正常异常诊断，不改GC/并发/资源护栏。
- 相关12包全部取得全量通过记录，新增/释放定向race覆盖ssa/ssadb/ssaapi，exit0且无DATA RACE。
  没有声称全语言脚本或ssaapi全量race通过。
- yak构建：23:26:28–23:31:41+08:00，exit0，312.237s，未剥离符号；
  `/mnt/data/scan-outputs/hue-2a-20261022-2207/yak`，sha256
  `1d6c07c860aa4e02ea6af1e8ac6ea0dd6863bdded697fe226f316ff78b2d7e49`。
  为满足pre-commit gate，二进制在提交前构建，Go内嵌VCS是d88756a325+modified；源码内容对应本提交+本地replace。
  构建前后javajive Go源指纹一致，见`tests/build/javajive-{before,after}.json`。
- 随后项目：§10.3 的 hue-accept-01 未通过。go.mod本地replace未提交，未push。

### 2.12 `8f39b98a9f` fix(ssa): assign name-pool ids without a transaction per name

- 4文件 +219/−26：`common/yak/ssa/ssadb/name_cache.go` +94/−26（含结构与Flush）、
  新 `ssadb/name_cache_batch_test.go` 110行、`database_cache.go` +8、`database_cache_index.go` +7。
- 已证：`GetID` 持有 NameCache 写锁做 `FirstOrCreate`。hue-accept-01 在 review 63% 时，
  该调用停在 `SQLiteTx.Commit`，另一 goroutine 停在 `BEGIN`；索引保存于 23:49:30、23:50:30、
  23:51:30 报 `database is locked`（共 4 次）。指令 batch 29 只有 4199 条，cost=4m5.5s。
- 修复：锁外从全表 MAX(name_id) 分配 id，`Flush` 批量插入；`FlushAuxSavers` 和索引保存前先刷名字。
  不改 busy_timeout、GOGC、并发或 3GiB 护栏。
- RED：`tests/red-name-cache/test.log`，`TestNameCacheGetIDDoesNotWriteEachName` 断言 0 行但得到 32 行。
  第一次并发用例的 0 id 是 `:memory:` 不共享连接，已改文件库，不是产品结论。
  修正实现时的同 goroutine 二次加锁（测试超时）后 GREEN：
  定向+既有名字缓存用例见 `tests/green-name-cache/test.log`（包 ok 55.394s，exit 0）；
  ssadb 全包 `tests/green-ssadb/test.log` ok 9.538s；ssa 全包 `tests/green-ssa/test.log` ok 94.500s。
- 随后项目：用本提交重新构建后再跑 Hue。本提交本身没有 Hue 通过记录。

---

## 3. 运行记录

> 目录约定：`/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/`。
> 除注明外，目标均为 phase2 冻结快照 `phase2-20261020-213104/source-snapshots/artex`
> （821 文件，manifest sha256 `f969ffeb972f95932b65909dabb39341facac06a5a07f4affbc7443eb81310a8`）。

### R-1 ARTEX 参考运行（历史参考，不冒称单并发）

- 项目/版本：ARTEX，同上快照。
- 编译器：`1c952ca9c7`。该早期 run 的二进制 hash/快照 manifest 尚未从本目录证据恢复，记为 **待核对**；不可把 phase2 后来重建的 `736484cd…` hash 冒充为此 run 的 binary hash。
- run 目录：`artex-optimization-20261016/artex-20261019-1934-1c952ca9c7cf/`；DB 同目录 `ssadb.db`。
- 命令：`yak code-scan -t <snapshot> -l golang --database <run>/ssadb.db --format irify --output <run>/report/artex --no-save-risk --debug <run> --log-level info`。
- 结果：exit 0；关键计数 `ir_programs=1, ir_codes=389085, ir_offsets=250924, ir_sources=396`；
  `ConstInst=194152`，`Call=20729`，`Function=4258`。
- profile：`cpu-pprof/`、`memory-pprof/`、`goroutine-pprof/`、`mutex-pprof/`、`block-pprof/`、
  `allocs-pprof/`、`db-stats/`、`runtime-stats/` 均非空。
- 差异/判定：作为历史参考。**注意**：其命令未显式设置 `compile_concurrency=1`，
  不能称为"已证实单并发基线"（本文件早期版本曾误称，已更正）。
- 暴露问题：无（但它是后续比较的计数基准之一）。
- 下一步：以同快照做多次同构建重复。

### R-2 ARTEX 修复链中段（60d30c12d5，并行实现）

- 编译器：`60d30c12d5`，binary sha256 `4aa904a6803bad04397f2cb12adb139b1621d204b74d45c87e818ea0fcb46159`。
- run 目录：`artex-optimization-20261016/artex-20261020-1600-60d30c12d571/`。
- 结果：compile exit 0，`ir_programs=1, ir_codes=426884, ir_offsets=247012, ir_sources=396,
  ir_types=311304, ir_indices_v1=204799`；`DB$SetBool` 常量数以本 run 的只读 DB 普查为准，不纳入严格同二进制方差组。
- profile：八类目录齐全（`*-pprof`、`db-stats`、`runtime-stats`）。
- 差异/判定：相对 R-1 `ir_codes +37799`、`ir_offsets −3912` → **门禁未过**。
- 暴露问题：ISSUE-005（offset 身份漂移）、ISSUE-006（重复运行计数不稳）。
- 下一步：同 SHA 重复 4 次量化方差。

### R-3 同构建重复（`60d30c12d5`，4 次，默认并发）

- 目录：`phase2-20261020-213104/nondeterminism-default-20261021-003417/run-01..04`。
- 结果：`ir_codes` = 430604 / 419690 / 415784 / 419267；`ir_offsets` = 247047 / 246296 / 246279 / 248549；
  四次 `Call=20729`。
- 判定：**同二进制、同输入、默认参数下已存在显著运行期方差**。已证实。
- 暴露问题：ISSUE-006。
- 下一步：加单并发对照，判断是否并行边界导致。

### R-4 core 项目复跑（`6480924e2a`）

- 目录：`ssa-review-20261019/core-rerun-final-20261020/core-20261020-142004-6480924e2a55/`。
- 结果：wall 2297s（<50min 上限），`scan_exit=0`，`Risk=10893`，final barrier 干净。
- profile：五/十/十五/二十/二十五分钟快照与 final 共六件套齐全。
- 判定：core 达标（用户认可）。
- 暴露问题：无新增。

### R-5 ARTEX `958fd9e8b4`（修复后首跑，默认并发）

- 编译器：`958fd9e8b4`（clean HEAD），binary sha256 `de98cdd64280aa1fd6eaa81c015d44ee0d1159fa7805e7e2ebe302a8f30ff0cb`。
- run 目录：`phase3-20261021-0210/artex-958fd9e8b4-20261021-033904/`；
  DB `<run>/ssadb.db`；`YAKIT_HOME=<run>/yakit-home`；`TMPDIR=<run>/tmp`。
- 结果：exit 0，wall 109s；`ir_programs=1, ir_codes=290608, ir_offsets=246871, ir_sources=396,
  ir_types=175096, ir_indices_v1=203563`；`ConstInst=97120`；`DB$SetBool` 常量 0。
- 关键结构 vs R-1：`Call/BinOp/If/Jump/Return/Parameter/Next/Loop/Switch/ExternLib/UnOp` **完全一致**。
- profile：八类目录非空（cpu 2 / memory 3 / goroutine 6 / mutex 3 / block 3 / allocs 2 /
  db-stats 3 / runtime-stats 3）。该构建的 collector 不打印 phase2 的 `[observe]` 行与
  `127.0.0.1` 监听地址，wrapper 的严格探针据此提前退出；**扫描与产物本身完整**
  （已人工核对全部目录与 `code scan done`）。此为 wrapper 缺陷，见 ISSUE-013。
- 差异/判定：
  - `ConstInst` 少约 97k：接收者方法与未导出函数不再被发布成包级成员键（符合修复预期，
    `Type$method` 每 body 常量 290 种/10624 行 → 0）。
  - `DB$SetBool` 常量为 0，与 R-1 一致；R-2 的 144 行 `DB$*` 键才是要修的问题。
  - 但 `Phi/FreeValue/ParameterMember/Undefined/SideEffect` 与 R-6 相差数百 → 未过门禁。
- 暴露问题：ISSUE-006/007/008/011。
- 下一步：同构建重复。

### R-6 ARTEX `c0e7b83589`（别名方法修复后，默认并发）

- 编译器：`c0e7b83589`，binary sha256 `c758f9118a5d50a3e79252e11a39e9cc1850e75cafcd51ea7b158b54d6044536`。
- run 目录：`phase3-20261021-0210/artex-c0e7b83589-20261021-040658/`。
- 结果：exit 0，wall 111.02s；`ir_codes=290616, ir_offsets=249025, ir_indices_v1=203734,
  ir_types=175174`；`DB$SetBool` 常量 0。
- profile：八类目录非空。
- 差异/判定：与 R-5 相比 `Phi 7912→8136`、`FreeValue 14825→14517`、`ParameterMember 10004→9880`、
  `Undefined 24564→24495`、`SideEffect 5297→5562`。两构建不同，**不能当作同二进制方差证据**。
- 暴露问题：ISSUE-006/007/008。
- 下一步：固定单一构建做 4 次默认 + 单并发对照（即 R-7）。

### R-7 A 稳定性实验（同一构建 `c0e7b83589`，9 次串行隔离运行）

- 目录：`phase3-20261021-0210/A-stability-20261021-1025/`。
- 二进制：`binary/yak`，sha256 `c758f9118a5d50a3e79252e11a39e9cc1850e75cafcd51ea7b158b54d6044536`（全部扫描同一二进制；扫描期间 tracked diff 为空）。
- 输入：同上快照；每次运行前后逐文件校验 manifest，全部通过。
- 顺序：完整 smoke（106.11s，不计入正式样本）→ 默认 4 次 → 配置入口默认对照 1 次 →
  `compile_concurrency=1` 3 次。全串行，无大项目。
- 命令：同上；单并发通过 `--config` 的 `SSACompile.compile_concurrency` 设置，日志确认
  `concurrency=1 peak_active=1`。**没有**用 `GOMAXPROCS` 冒充。
- 结果（默认）：

| 样本 | ir_codes | Phi | FreeValue | ParameterMember | Undefined | SideEffect | ir_offsets |
|---|---:|---:|---:|---:|---:|---:|---:|
| default-01 | 290837 | 8049 | 14909 | 9987 | 24502 | 5421 | 246692 |
| default-02 | 291736 | 8237 | 15323 | 9920 | 24520 | 5814 | 251787 |
| default-03 | 289323 | 7851 | 14022 | 9879 | 24474 | 5125 | 245854 |
| default-04 | 290739 | 8095 | 14636 | 10010 | 24483 | 5551 | 250381 |

- 结果（单并发诊断）：

| 样本 | ir_codes | Phi | FreeValue | ParameterMember | Undefined | SideEffect | ir_offsets | 产品结果 |
|---|---:|---:|---:|---:|---:|---:|---:|---|
| config-auto | 290379 | 7997 | 14493 | 10038 | 24484 | 5347 | 247673 | 完成 |
| single-01 | 291419 | 7738 | 14277 | 10600 | 24687 | 5533 | 250654 | 完成 |
| single-02 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | **失败，不纳入方差** |
| single-03 | 292048 | 7796 | 14456 | 10688 | 24698 | 5728 | 251796 | 完成 |

- `single-02`：CLI 进程退出码确为 0，但日志明确
  `SaveIrIndexBatch failed: database is locked` → `FlushAuxSavers: index store flush failed` →
  `ssa_compile_project.go:264 cleaning up program data due to error` → review `status=failed`。
  **判失败**，不得当作"全零稳定样本"。见 ISSUE-009/010。
- 语义核查（源锚点归一化，非跨 run 原始 ID）：

| 对照 | 调用点 | callee 有效性分类变化 | callee opcode 变化 | offset 独立区间 removed/added |
|---|---|---:|---:|---:|
| default-01 vs 02 | 20729 全匹配 | 24 | 15 | 145 / 192 |
| default-01 vs 03 | 20729 全匹配 | 14 | 5 | 163 / 183 |
| default-01 vs 04 | 20729 全匹配 | 268 | 12 | 432 / 177 |
| single-01 vs 03 | 20729 全匹配 | 31 | 14 | 233 / 243 |

- 已证实：`Function` 亦出现 `4261/4261/4261/4259`，`BasicBlock` `39691/39691/39691/39689`，
  浮动不止用户列出的五类。
- 已证实：**单并发完整样本之间也存在 callee 语义与 offset 集合差异**，故不能归因为"并行边界"
  或"Phi 合并顺序"单一原因。
- 已证实（跨修复）：phase2 两个严格同二进制旧样本（`60d30c12d5`，codes 430604 / 419690）
  同样有 callee kind 变化 29 处、opcode 变化 1 处、offset 集合 59/63。语义不确定性早于本次修复存在。
  待验证：当前剩余差异是否全部同一根因。
- profile：9 次运行八类目录均非空，goroutine debug=2 保留；CPU/heap/allocs/mutex/block 全部
  经 `go tool pprof` 符号化，落在各 `profile-analysis/*-top.txt` 与 `profile-summary.json`。
- 预算：默认 4 次 wall 110.08–114.08s，RSS 峰值 3.68–4.20GiB；全轮最低 `MemAvailable`
  约 19.66GiB（>3GiB），guard 未触发。全部运行在 300s 前自然结束，故无 5 分钟快照时点。
- 判定：**未通过**。`verify_a_gate.py` → `validation-01.json`：`passed=false`,
  `large_project_allowed=false`, `baseline_promoted=false`，真实退出码 1。
- 暴露问题：ISSUE-006/007/008/009/010/011/012/013。
- 下一步：修 `serial-signature` 路径（§4），再以新构建复跑。

### R-8 同二进制三连（`27d7e2b4b7`，2026-10-22T11:43–11:58）

- 项目/版本：ARTEX phase2 快照，821 文件，manifest `f969ffeb972f95932b65909dabb39341facac06a5a07f4affbc7443eb81310a8`。
- 编译器：HEAD `27d7e2b4b767c7c9ce7a717a054816ae52f60192`。二进制
  `post-signature-20261022-1141-binary/yak`，sha256
  `db47febaec5c12b911c215d21f20889e8939868fdc2f3b1f8495bc93c8283a57`。
  `yak version --json` 的 GitHash 是 `-`（构建没注入 git 信息），以上面的 HEAD 和 sha256 为准。
- 时间：启动前 `date -Iseconds` = `2026-10-22T11:41:01+08:00`；构建完成 `11:43:07+08:00`；
  战役 `11:43:24` 到 `11:58:17+08:00`。启动前 `/dev/sdc` 采样 2 秒忙碌 0%。
- 命令：`run_post_signature_artex.py` 依次跑 default-01、default-02（CLI 默认并发）、
  single-01（`compile_concurrency=1`，仅诊断）。每次独立 DB、`YAKIT_HOME`、`TMPDIR`。
  未改默认并发、超时或护栏。
- run 目录：`phase3-20261021-0210/post-signature-20261022-1141/`。launcher 日志在同级
  `post-signature-20261022-1141.launcher.log`。
- 结果（只读 `ir_codes` / `ir_offsets`，`deleted_at IS NULL`）：

| 样本 | exit | 墙钟 | ir_codes | ir_offsets | RiskNums | RSS 峰值 | 最低 MemAvailable | WAL |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| default-01 | 0 | 362.42s | 299830 | 255591 | 590 | 4003 MiB | 19.72 GiB | 67108864 |
| default-02 | 0 | 280.42s | 299691 | 255457 | 590 | 4160 MiB | 20.02 GiB | 67108864 |
| single-01 | 0 | 240.63s | 299953 | 255587 | 590 | 2324 MiB | 21.93 GiB | 67108864 |

- 三次都没有 `database is locked`，没有空 IR，没有触发 3GiB 护栏，六类 profile 目录无 0 字节文件。
  启动日志里没有找到 `runtime profile rates active` 这一行；mutex/block 文件本身非空。
- 与串行基线（389085 / 194152 / Call 20729）：Call 三次都是 **20729**。
  `ir_codes` 仍比基线少约 9 万，这是签名修复之后就有的量级，不是本提交新带来的。
  RiskNums 相同不当成语义等价。
- opcode 跨度（max−min，三次）：Phi **0**（8850）；Call **0**；
  FreeValue 17（14240/14240/14223）；ParameterMember 39（12277/12244/12283）；
  Undefined 112（26101/26026/26138）；SideEffect 4（6817/6815/6813）；
  ConstInst 116；Make 10；Function 5；BasicBlock 5。
- Undefined 有效性（`extra_information.undefined_kind`）：
  ValueInValid 4764/4763/4782（跨度 19）；MemberInValid 6874/6931/6850（跨度 81）；
  MemberValid 14463/14332/14506（跨度 174）。分类不稳定。
- 源区间：395 个真实源文件的 `quoted_code` sha256 三次相同，源文本没变。
  库里的 `source_code_hash` 几乎全部不同，不能拿它当文件身份。
  按（去掉带时间戳的项目前缀后的路径，起始，结束）做集合：
  规模 92518 / 92515 / 92516。default-01 比 default-02 多 23、少 20；
  default-01 比 single-01 多 114、少 112。集合不相等。
- 调用边：Call 条数相同。拿掉 `#<id>` 这种指令编号之后，有名称的调用是
  20616 / 20615 / 20615。default 两次只差 `domain` 3 对 2。
  对单并发还多了空名称 +1 和 `.Archiver` −1。不是完全一致。
- `method call, but object is nil` 三次都是 22 条。`SetMethod` 不再覆盖声明类型没有消掉这些日志。
  次数稳定，不能据此说它就是 139 条指令差的原因。
- WAL：三个库都是恰好 67108864 字节。上一次中止跑是 577MiB。上限生效（已证实）。
- db-stats：不再全零。default-01 终态 query=80919（total_ms=360503，error_count=104）、
  update=75、create=1。批量写指令没进 create 桶，写入耗时仍然没有覆盖主路径。
- 分配：default-02 final alloc_space 86.92GB，`ParserATNSimulator.AdaptivePredict` cum 64.05GB（73.69%）。
  保留缓存并没有拿掉这一块。不与中止的 1102 跑（52.5GB）直接比大小。
- 判定：
  1. 结构计数：未过。同二进制跨度 262 条，没有机制证明这些浮动不影响语义。
  2. callee / Undefined 分类：未过。MemberValid 跨度 174，MemberInValid 跨度 81。
  3. 源区间集合：未过。默认两次差集 23 和 20，对单并发约 114。
  4. 测试：未完成。本 SHA 只跑了上面四个定向测试，没有完整套件、`-race`、go2ssa 全包。
  5. 预算：护栏未触发。墙钟 240–362s，高于 1715 那两次的 178–188s；默认并发 RSS 峰值约 4GiB。
  6. 可重复：未过。第二次默认运行与第一次不相等（codes −139，offsets −134）。
- 不推送。不开 yaklang 全量和大项目。

### R-9 IR 状态修复后三连（`c9293114ce`，2026-10-22T16:13–16:36）

- 编译器：HEAD `ccf0420f9d`（代码提交 `c9293114ce`）；二进制
  `ir-state-20261022-1609/yak`，sha256
  `21853986c6815af02ad3f4d95c5f1b21889980eceb76ad695cb6e900b238ac32`。
  manifest 与 R-8 相同，`run_post_signature_artex.py` sha256
  `624851080983fa8e648c7bc8d45778c072bddf911f21221e400f171d03954d80`。
- run 目录：`phase3-20261021-0210/ir-state-20261022-1609/`。证据汇总在同级
  `/mnt/data/scan-outputs/ir-state-20261022-1609/summary.md`。
- 启动前 `/dev/sdc` 3 秒采样忙碌 81.3%（`gopls` 读 Go module cache，256 reads/s），
  没有并发扫描进程。这个背景写进下面的墙钟里，不当作代码回归归因。

| 样本 | exit | 墙钟 | ir_codes | ir_offsets | RiskNums | RSS 峰值 | 最低 MemAvailable | WAL |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| default-01 | 0 | 669.92s | 300191 | 255593 | 590 | 3855 MiB | 17.07 GiB | 67108864 |
| default-02 | 0 | 330.05s | 300176 | 255580 | 590 | 3961 MiB | 18.82 GiB | 67108864 |
| single-01 | 0 | 355.81s | 300273 | 255635 | 590 | 2305 MiB | 18.67 GiB | 67108864 |

- 三次都 exit 0，`product_stage_failed=false`，无 `database is locked`、无 panic、无护栏，
  八类 profile 目录都非空。DB 425MB，与 R-8 的 425MB 一致，没有存储回退。
- `step3_instructions.close`：default-02 36.59s（R-8 33.83s），single-01 70.15s（R-8 34.05s）。
  default-01 的 670s 与磁盘争抢同时发生，**待验证**，不能归因到本提交。
- 结构：`Call` 三次都是 **20729**，`Phi` 8851/8851/8850。
  opcode 跨度：ConstInst 62、Undefined 34、Make 22、ParameterMember 6、FreeValue 5、
  Function 4、BasicBlock 4、Phi 1、SideEffect 1。R-8 同类跨度为 116/112/10/39/17/5/5/0/4。
- Undefined 有效性：kind0 6670/6641/6659（跨度 29），kind2 6770/6768/6778（跨度 10），
  kind3 14621/14621/14627（跨度 6）。R-8 是 19/81/174。
- 源区间（去项目前缀路径，起，止）：92445 / 92443 / 92434。规范化 `#<id>` 后的
  （路径，起，止，名字）集合：default-01 对 default-02 多 38 / 少 21；default 对 single 约 967–1041。
- 已修验证（ARTEX 真实产物）：`Compactor.overflow` 三次都是 `Make` + kind 13
  `struct {ClassBluePrint: Mutex,number,boolean}`；`Request` 相关偏移锚定的函数三次一致
  （总计 494/494/495），不再出现 `provider.go` 与 `Config.retryDelay` 两种宿主。
- 剩余根因（有库内证据）：
  1. **包级常量/变量未就绪就被读**：`db/llmretry.go:3425-3734`（`LLMRetryPolicy` 读
     `settingLLMRetryPolicy`）在 default-01 比 default-02 少 10 个 ConstInst、多 10 个
     Undefined（kind 0）；`server/llmretry.go`、`server_mgmt.go`、`llmpool.go`、`server.go`
     各有 3–5 个同类互换。
  2. **闭包 FreeValue 继承随构建顺序变**：`notify/webhook.go:4734-4862` 与 `:4924-5184`
     在 default-01 各多 4 个 FreeValue（`#516.low/high/critical/medium`），default-02 没有；
     `server/task_llm.go:13249-13346` 反向多 3 个。
  3. **无源码合成函数桶**：`@virtual`/`@main` 的 `:0-0` 桶仍有 ConstInst −9、Undefined −4、
     Make +1、Function +1 的差。
- pprof（详见 `summary.md`）：
  - CPU 以 GC 为主，末段 30s `scanSpan` cum 47.42%，`scanObjectsSmall` cum 33.18%；
    首段 30s `ParserATNSimulator.closureWork` cum 17.70%，`regexp.match` cum 14.29%。
  - alloc_space 87.47GB，其中 `NewATNConfig` 29.00GB（33.16%）、`NewJPCMap2` 9.20GB、
    `NewBaseSingletonPredictionContext` 7.03GB、`JStore.Put` 4.88GB、`JMap.Put` 3.22GB。
    保留 ANTLR DFA 缓存没有降低累计 ATN 分配（R-8 是 86.92GB）。退出时 in-use 只有 306MB。
  - 300s 时 713 个 goroutine，691 个在 select，约 320 个是 `CacheExWithKey`/`ttlcache`
    清理定时器；2 个在 `LazyInstruction.check` 的 sync.Once 上等待，无死锁。
  - block 延迟 89067s，79.22% 是 `CacheExWithKey[string,*uint8].cleanupFlightEntries` 的
    空转 select；mutex 延迟 3998s，97.84% flat 是 `Mutex.Unlock`，cum 39.70% 在
     `ttlcache.OnEviction`。
- 判定：
  1. 结构计数：未过（跨度 97，默认两次差 15）。
  2. callee / Undefined 分类：未过（kind0 跨度 29）。
  3. 源区间集合：未过（92445/92443/92434）。
  4. 测试：提交时定向回归 + `-race` 已绿；完整套件在 `.db/full-suite-20261022-1650` 另行运行。
  5. 预算：通过（最低 17.07GiB，墙钟 < 1200s）。
  6. 可重复：未过（default-01 与 default-02 不等）。
- 不推送。下一步先修包级常量就绪与闭包 FreeValue 归属，再谈多语言门禁。

---

## 4. 机制分析：为什么 body 顺序会改变 callee 语义

> 当前阶段（2026-10-21T12:30+08:00）：声明绑定阶段签名与位置 Tuple 键已落到未提交工作区；精确顺序回归已绿，但 go2ssa 全包因到 SQLite `database is locked`，不能说修复已完成，更不能说 ARTEX 已达标。

### 4.1 现象

夹具（真实 Go 前端，单线程，显式指定 body 顺序，无 sleep、无概率复跑）：

```go
type Service struct{}
func (s *Service) Value() string { return "value" }
func New() *Service { return &Service{} }
func Use() { s := New(); s.Value() }
```

`TestGoSerialBodyOrderPreservesStaticCallee`，`-count=1`：

- 顺序 `Service$Value → New → Use`：PASS。
- 顺序 `Use → New → Service$Value`：FAIL，
  `undefined[#23.Value]` 的 Kind 为 `UndefinedMemberInValid`（2）。
- 真实退出码 1；测试自身 0.109s（含前置构建，整轮 wall 91.309s）。
- 证据：`A-stability-20261021-1025/serial-body-order-red/`。

### 4.2 链路

1. `builder_ast.go` `buildFunctionDeclFront` 用 `b.NewFunc(funcName)` 建出函数身份并登记变量，
   但 `buildSignature` 与 `handleFunctionType` 仍在 `AddLazyBuilder(...)` 的闭包内执行。
   ⇒ **函数类型（参数类型、返回类型）在声明阶段是空的**，只有 body 真正构建后才补齐。
   `buildMethodDeclFront` 同理。
2. `Use` 的 body 先构建时，`s := New()` 的返回类型未知（`New` 的类型还没有 result），
   于是 `s` 的类型不是 `*Service`。
3. `s.Value()` 走 `member_call.go getFieldValue` → `checkCanMemberCallExistEx`；
   后者用 `value.GetProgram().getMethod(objTyp, "Value", true)`（peek=true，不触发构建）。
   接收者类型不是 `*Service`，方法集查不到 ⇒ `res.exist=false`。
4. `member_call.go createDefaultMember` 的 `writeUndefined()` 依据 `res.exist` 固化
   `un.Kind = UndefinedMemberInValid`。
5. 之后 `New` 与 `Service$Value` 的 body 构建补齐了签名与方法体，**但已经固化的 callee
   分类不会被回填修正**。⇒ 最终 IR 里留下 invalid callee。

### 4.3 为什么"并发=1"仍然受影响

- `compile_unit.go` 的 `deferMethodBuildOnLookup/buildOnLookup` 是**前端调度策略**，
  与 worker 数无关：并发单元构建启用后，lookup 不再顺手 drain 对方的 body，改由调度器决定。
- 因此 worker=1 仍可能出现"调用方先建 body、被调方后建 body"。
- 另外 `lazy_builder.go drainLazyBuilders` → `forEachFunction` → `p.Funcs.Keys()`，
  以及蓝图方法集遍历，都是 Go map 迭代；`common/utils/map.go` 的 `SafeMapWithKey.Keys`
  直接 range。官方规范：map 迭代顺序未指定、不同次迭代不保证相同
  （核验 2026-10-21T11:12:46+08:00，https://go.dev/ref/spec#For_range）。
  ⇒ 即使串行，**body 构建顺序本身**在多次运行间也不确定。

### 4.4 能解释多少 ARTEX 差异（已证实 / 待验证）

- **已证实**：这条路径足以把"静态可判定方法调用"变成 `UndefinedMemberInValid`，
  并在单线程下稳定复现，因此它能解释至少一部分 callee 有效性分类变化。
- **已证实**：`single-01 vs single-03` 的 31 处 kind 变化 / 14 处 opcode 变化中，至少
  `norma/llm/accumulate.go Accumulator.Add` 的 `a.flushThinking()`（ParameterMember ↔
  UndefinedMemberInValid）与 `agent/tools_insert.go` 的 `t.as.GetByIDsInScope(...)`
  属于"接收者类型/方法可见性未就绪"这一族。
- **待验证**：24 / 15 / 5 类浮动各自有多大比例由本条解释；是否还存在第二条独立路径
  （例如版本链裁剪、Phi incoming 合并、offset 写入竞争）。
  **处理办法**：修复本条后以同构建复跑；若仍有剩余差异，继续抓下一条，直到清零或全部可解释。
  在此之前不宣布"同源"。

### 4.5 修复方案选择

- 方案 A（采用，验证中）：**在声明绑定阶段（所有 Front/PreHandler 类型声明已收集、body 尚未构建时）就固定签名**——参数类型、返回类型、接收者归属。沿用现有签名解析器一次性建立参数/命名返回值的声明节点与作用域，不重复发射；lazy body 只构建语句、块、表达式。不提前构建任何函数 body。
- 方案 B（排除）：首次被引用时"确定性先建签名"。理由是它把构建副作用带进查询路径：
  查询时机不同仍会改变 ID 分配与类型实例归属，且并发查询会引入锁与重入风险；
  同时 `getMethod(peek=true)` 的既有契约就是"查询不构建"，破坏它会波及
  `DeferredBuildKind*` 调度与所有前端。
- 补充：必须把 `drainLazyBuilders` 等"遍历 lazy 集合"的地方改为确定性顺序，
  或保证语义与顺序无关。这里两者都做——签名先固定（语义无关），遍历排序（可复现）。
- **不得**用"全量 eager 构建"换稳定：lazy 的性能收益（大全局字面量、大批量 flush 后低驻留）
  必须保留。

---

## 5. 待办（按顺序）

当前（2026-10-22T19:33+08:00）：Hue 三处确定性修复已提交，同输入重跑仍被护栏停在
review 67%（ISSUE-017）。下一步不是放宽护栏或开 datart/ofbiz，而是继续查
主线程串行 `Flush`/`Commit` 和活对象为什么在 67% 仍然把机器可用内存打到 3GiB。
下面 1–6 是更早的 ARTEX 签名顺序待办，没有被本轮核销。

1. 已完成：扩展 RED（指针/值/多返回/命名多返回工厂 × 正反 body 顺序；跨包跨文件提前 import 两种文件顺序）并保存失败输出。
2. 已落到工作区、未提交：声明绑定阶段一次性建签名（不提前构建 body）；Tuple 结果槽用位置键；lazy 候选按源位置排序。
3. 当前阻塞：重跑被 SQLite 锁打败的 `Test_InterfaceMethodArgumentTypeCheckRegression`，区分环境竞争与产品回归；然后跑 go2ssa 全包、既有新回归、`-race`（`ssa`/`ssautil`/`ssaapi`/`go2ssa/test`）。
4. 全绿后才提交并按 §2 格式补本节；用新二进制在同一快照复跑 ARTEX：≥2 次默认 + 1 次单并发，
   全部独立 run/DB/`YAKIT_HOME`/`TMPDIR` + 八类 profile。
5. 复跑后核对：24 处 kind 变化、15 处 opcode 变化是否消失；结构计数、调用边、
   offset 源区间是否收敛；耗时与内存是否仍在预算内。
6. 通过后才进入多语言小项目门禁盘点与实现；未通过则继续定位剩余差异。

---

## 6. 问题清单

| ID | 发现时间 | 现象 | 根因 | 状态 | 关联 commit |
|---|---|---|---|---|---|
| ISSUE-001 | 2026-10-20 21:xx | 接收者方法被当作包级导出发布 | 方法分类延迟到 body 构建 | 已修 | `958fd9e8b4` |
| ISSUE-002 | 2026-10-20 23:35 | import 成员随运行少 60 个 `DB$*`、整文件缺键 | prehandler 期读到部分导出快照 | 已修 | `958fd9e8b4` |
| ISSUE-003 | 2026-10-21 00:0x | 正/反向成员关系重复、键身份不一致 | 两向各自发射 const 键 | 已修 | `958fd9e8b4` |
| ISSUE-004 | 2026-10-21 03:5x | `type Status string` 方法无法解析 | `bindGoMethod` 只认 `ObjectType` | 已修 | `c0e7b83589` |
| ISSUE-005 | 2026-10-20 16:02 | ARTEX `ir_offsets −3912`，v3 规范化后仍有 145839 matched | 身份漂移（多因）；非单一提交可归因 | 待验证 | `df79d3d142` 起 |
| ISSUE-006 | 2026-10-21 00:34 | 同二进制同输入默认并发 4 次 `ir_codes` 415784–430604 | 未知；已排除"仅 426884 样本" | 开放 | — |
| ISSUE-007 | 2026-10-21 10:5x | 同二进制 callee `Undefined` 有效性/opcode 随运行变化；与工作线程数无关 | 至少一条：声明期签名缺失 + lazy 顺序 | 开放（已定位子路径） | 待修 |
| ISSUE-008 | 2026-10-21 10:5x | `ir_offsets` 源区间集合每次不同（单并发 233/243） | 未知，可能与本条/写入时序相关 | 开放 | — |
| ISSUE-009 | 2026-10-21 10:50 | 独立 DB 仍出现 `database is locked`，编译数据被清理 | SQLite 写并发/连接复用；待定位具体 saver | 开放 | — |
| ISSUE-010 | 2026-10-21 10:51 | 产品 stage `failed`（review 失败、DB 清空）但 CLI 退出码 0 | CLI 未把 stage 失败映射为退出码 | 开放 | — |
| ISSUE-011 | 2026-10-21 10:4x | `Function` 4261/4261/4261/4259、`BasicBlock` 39691/39691/39691/39689 | 与 ISSUE-007 同族或独立 | 开放 | — |
| ISSUE-012 | 2026-10-21 10:5x | 默认并发下 11 个 SetBool 调用有 1 个操作数指纹不同（单并发两样本全匹配） | 待验证 | 待验证 | — |
| ISSUE-013 | 2026-10-21 03:40 | `958fd9e8b4` 构建不打印 `[observe]` 行，wrapper 误判"profile 初始化缺失"提前退出 | wrapper 探针假设了 phase2 overlay 的日志格式 | 开放（证据需人工核对） | — |
| ISSUE-014 | 2026-10-21 11:1x | 显式 body 顺序 `Use→New→Method` 时静态调用退化为 `UndefinedMemberInValid`，反序正常 | 签名在 lazy body 内建立；固化后不回填 | 工作区已绿，未提交；ARTEX 未复跑 | — |
| ISSUE-015 | 2026-10-21 12:1x | 多返回 `(T, error)` 工厂在声明期建签名后仍把接收者解成 `error` | `buildResult` 把每个返回槽都用键 0，后面的 `error` 覆盖第 0 返回 | 工作区已绿，未提交 | — |
| ISSUE-016 | 2026-10-22 14:2x | 同二进制下结构体字段退化为 number `0`，`ParameterMember` 与 `UndefinedMemberInValid` 对调，外部类型位置随第一个引用文件漂移 | 后声明的具名类型被冻成 `any`；未知零值写成数字 `0`；虚拟类型记下引用处 range | 主项已修并在 R-9 验证：`.overflow` 恢复结构体，`Request` 锚点一致；PM/Undefined 对调仍有小量残留 | `c9293114ce` |
| ISSUE-017 | 2026-10-22 18:15 | Hue 两次在 review 67% 被 `MemAvailable<3GiB` 停掉，exit 2；现要求完整四阶段≤1200s | 原三处机制已修；机器 available 大幅下降主要来自同时运行的 Coremail（§10.1），Hue 自身关系持久化重复展开另见 019 | 开放；没有完整通过样本 | `fc28d378bb` |
| ISSUE-018 | 2026-10-22 22:07 | Hue RSS 增0.639GiB但系统available降5.218GiB，旧报告归因缺失 | 已证：同期Coremail PID4141471 RSS增4.710GiB；两采样对齐误差≤约2.5s，差额约0.13GiB未逐页归属 | 历史主归因已闭合；新跑记录5秒top5/smaps/heap/系统cache | 运行诊断，无需改2B代码 |
| ISSUE-019 | 2026-10-22 22:18 | 新增成员重新序列化已保存的owner整图；先叶子后owner时显式UPDATE被丢弃 | 已证：关系展开先DFS、后过滤已持久化记录，插入副本占据CodeID去重槽，遮住显式UpdateExisting根 | 已修，相关包与定向race通过；Hue待验收 | `4c0b822b37` |
| ISSUE-020 | 2026-10-22 22:21 | Hue多条合法EOF引用报offset out of range，加载丢失该源码区间 | 已证：GetPositionByOffsetWithError按字符位置拒绝offset==length；持久化半开区间应允许EOF边界 | 四类RED→GREEN及race；超长IrOffset仍断言报错 | `4c0b822b37` |
| ISSUE-021 | 2026-10-22 22:19 | 原runtime-stats缺HeapIdle/Inuse/Released，5分钟间隔无法解释最后2分钟 | 已证：字段测试失败，轻量采样端点404 | 定向GREEN及race；5秒外部采样器已自检 | `4c0b822b37` |
| ISSUE-022 | 2026-10-23 00:04 | Hue review 停在 63%，新名字的 FirstOrCreate 与指令提交互相阻塞 | 已证：goroutine 中 GetID 持锁进入 Commit，另一连接停在 BEGIN；32 名字 RED 写出 32 行 | 已修，ssadb/ssa 全包通过；Hue 待重跑 | `8f39b98a9f` |

### 6.1 已修问题的回归发现记录

- ISSUE-001/002/003：在 R-5 得到验证（`Type$method` 常量 290 种/10624 行 → 0；
  `DB$SetBool` 常量 0 与 R-1 一致）。
- ISSUE-004：由 ARTEX `c0e7b83589` 前的类型对比发现（3 个 `AliasType` 方法不是 object member），
  修复后单测 `TestGoNamedNonStructMethodResolves` 覆盖。
- ISSUE-007/008/014：在 R-7（A 稳定性实验）中被发现并量化。工作区修复后，精确顺序回归已绿，但尚未用新二进制复跑 ARTEX，不能宣布它们已消失。
- ISSUE-015：由签名提前后的多返回失败暴露；改为位置键后，`declaration-order-regressions` 已覆盖 `(T, error)` 与命名多返回。
- ISSUE-016：由 R-8 的 `overflowState → number 0`、任务工具成员有效性和 `Request` 宿主漂移收成三个不依赖扫描的回归。工作区修复后 `TestGoIRState` 与 `TestGoDefaultValue` 已绿。没有 ARTEX 复跑，不能说 R-8 的差集已经没了。

---

## 7. 证据索引

| 证据 | 路径 |
|---|---|
| ARTEX 修复后首跑 | `phase3-20261021-0210/artex-958fd9e8b4-20261021-033904/` |
| 别名修复后运行 | `phase3-20261021-0210/artex-c0e7b83589-20261021-040658/` |
| A 稳定性实验（9 次） | `phase3-20261021-0210/A-stability-20261021-1025/` |
| A 判定报告 | `phase3-20261021-0210/A-stability-20261021-1025/report.md` |
| fail-closed 校验 | `phase3-20261021-0210/A-stability-20261021-1025/validation-01.json` |
| 确定性顺序 RED | `phase3-20261021-0210/A-stability-20261021-1025/serial-body-order-red/` |
| 语义审计器 | `phase3-20261021-0210/A-stability-20261021-1025/audit_semantics.py` |
| 对照比较器 | `phase3-20261021-0210/A-stability-20261021-1025/compare_semantics.py` |
| phase2 同构建重复 | `phase2-20261020-213104/nondeterminism-default-20261021-003417/` |
| phase3 早期门禁说明 | `phase3-20261021-0210/artex-semantic-gate.md` |


## 8. R-7 逐次运行明细（由原始 JSON/pprof 补录）

本节每次运行独立记录。源码版本与二进制身份不因日期或 program 名改变；风险数不是等价性证明。全部路径为实际绝对路径。

### R-7/smoke-full — 2026-10-21T10:35:24.322940+08:00

- 项目/输入：ARTEX，821 文件；manifest `f969ffeb972f95932b65909dabb39341facac06a5a07f4affbc7443eb81310a8`。
- 编译器：`c0e7b8358912718be98e8e1a620e9532914be052`；binary sha256 `c758f9118a5d50a3e79252e11a39e9cc1850e75cafcd51ea7b158b54d6044536`。
- run：`/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/smoke-full`；DB：`/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/smoke-full/ssadb.db`。
- 隔离：`YAKIT_HOME=/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/smoke-full/yakit-home`；`TMPDIR=/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/smoke-full/tmp`；GOTMPDIR 同 run；无并发/规则预算环境覆盖，workers 配置=None（1 仅诊断）。
- 命令：

```sh
/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/binary/yak code-scan -t /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase2-20261020-213104/source-snapshots/artex -l golang --database /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/smoke-full/ssadb.db --format irify --output /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/smoke-full/report/artex --no-save-risk --debug /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/smoke-full --log-level info
```

- 进程 exit **0**；产品阶段：完成；wall **106.106s**；RSS 峰值 **4097148KiB**；最低 MemAvailable **21387308KiB**；guard=None。
- 计数：`{"ir_codes": 290242, "ir_indices_v1": 203203, "ir_offsets": 247205, "ir_programs": 1, "ir_sources": 396, "ir_types": 174970, "ssa_risks": 0}`；Risk：`{"RiskNums": 590, "actual_risks_len": 590}`。
- opcode 全表（未省略派生类）：

```json
{"BasicBlock": 39691, "BinOp": 8624, "Call": 20729, "ConstInst": 97059, "ExternLib": 1765, "FreeValue": 14499, "Function": 4261, "If": 8256, "Jump": 19537, "Loop": 1423, "Make": 8846, "Next": 1106, "Parameter": 7177, "ParameterMember": 9926, "Phi": 7987, "Return": 8100, "SideEffect": 5349, "Switch": 282, "TypeValue": 387, "UnOp": 744, "Undefined": 24494}
```

- Profile 实际文件（同 run、均非空）：
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/smoke-full/cpu-pprof`：`20261021-103527-initial.cpu.prof`, `20261021-103627-103627.cpu.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/smoke-full/memory-pprof`：`20261021-103527-initial.mem.prof`, `20261021-103627-early01.mem.prof`, `20261021-103703-final.mem.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/smoke-full/goroutine-pprof`：`20261021-103527-initial.goroutine.debug2.txt`, `20261021-103527-initial.goroutine.prof`, `20261021-103627-early01.goroutine.debug2.txt`, `20261021-103627-early01.goroutine.prof`, `20261021-103703-final.goroutine.debug2.txt`, `20261021-103703-final.goroutine.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/smoke-full/mutex-pprof`：`20261021-103527-initial.mutex.prof`, `20261021-103627-early01.mutex.prof`, `20261021-103703-final.mutex.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/smoke-full/block-pprof`：`20261021-103527-initial.block.prof`, `20261021-103627-early01.block.prof`, `20261021-103703-final.block.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/smoke-full/allocs-pprof`：`20261021-103527-initial.allocs.prof`, `20261021-103703-final.allocs.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/smoke-full/db-stats`：`20261021-103527-initial.db.json`, `20261021-103627-early01.db.json`, `20261021-103703-final.db.json`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/smoke-full/runtime-stats`：`20261021-103527-initial.runtime.json`, `20261021-103627-early01.runtime.json`, `20261021-103703-final.runtime.json`。
- CPU 要点（initial 完整样本的符号化 flat top，不把总 CPU 等同 wall）：63.92s 14.82% 14.82%    139.33s 32.31%  runtime.scanObjectsSmall；50.84s 11.79% 26.61%     50.84s 11.79%  runtime.spanClass.sizeclass (inline)；43.71s 10.14% 36.74%    105.16s 24.38%  runtime.tryDeferToSpanScan。
- 内存要点（final retained heap）：Showing nodes accounting for 210.09MB, 58.23% of 360.78MB total；分配累计见 `allocs-top.txt`，不据此声称泄漏。
- goroutine debug=2：20261021-103527-initial.goroutine.debug2.txt=618, 20261021-103627-early01.goroutine.debug2.txt=669, 20261021-103703-final.goroutine.debug2.txt=647；mutex/block aggregate wait 不当作死锁证明。
- 对照判定/问题/下一步：只证明 profiling smoke 自然运行超过30s且各类profile可读，不晋升稳定性基线；下一步4次默认采样。

### R-7/default-01 — 2026-10-21T10:37:11.456356+08:00

- 项目/输入：ARTEX，821 文件；manifest `f969ffeb972f95932b65909dabb39341facac06a5a07f4affbc7443eb81310a8`。
- 编译器：`c0e7b8358912718be98e8e1a620e9532914be052`；binary sha256 `c758f9118a5d50a3e79252e11a39e9cc1850e75cafcd51ea7b158b54d6044536`。
- run：`/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-01`；DB：`/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-01/ssadb.db`。
- 隔离：`YAKIT_HOME=/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-01/yakit-home`；`TMPDIR=/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-01/tmp`；GOTMPDIR 同 run；无并发/规则预算环境覆盖，workers 配置=None（1 仅诊断）。
- 命令：

```sh
/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/binary/yak code-scan -t /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase2-20261020-213104/source-snapshots/artex -l golang --database /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-01/ssadb.db --format irify --output /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-01/report/artex --no-save-risk --debug /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-01 --log-level info
```

- 进程 exit **0**；产品阶段：完成；wall **110.099s**；RSS 峰值 **4401568KiB**；最低 MemAvailable **21084404KiB**；guard=None。
- 计数：`{"ir_codes": 290837, "ir_indices_v1": 203784, "ir_offsets": 246692, "ir_programs": 1, "ir_sources": 396, "ir_types": 175177, "ssa_risks": 0}`；Risk：`{"RiskNums": 590, "actual_risks_len": 590}`。
- opcode 全表（未省略派生类）：

```json
{"BasicBlock": 39691, "BinOp": 8624, "Call": 20729, "ConstInst": 97069, "ExternLib": 1765, "FreeValue": 14909, "Function": 4261, "If": 8256, "Jump": 19537, "Loop": 1423, "Make": 8818, "Next": 1106, "Parameter": 7177, "ParameterMember": 9987, "Phi": 8049, "Return": 8100, "SideEffect": 5421, "Switch": 282, "TypeValue": 387, "UnOp": 744, "Undefined": 24502}
```

- Profile 实际文件（同 run、均非空）：
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-01/cpu-pprof`：`20261021-103714-initial.cpu.prof`, `20261021-103814-103814.cpu.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-01/memory-pprof`：`20261021-103714-initial.mem.prof`, `20261021-103814-early01.mem.prof`, `20261021-103853-final.mem.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-01/goroutine-pprof`：`20261021-103714-initial.goroutine.debug2.txt`, `20261021-103714-initial.goroutine.prof`, `20261021-103814-early01.goroutine.debug2.txt`, `20261021-103814-early01.goroutine.prof`, `20261021-103853-final.goroutine.debug2.txt`, `20261021-103853-final.goroutine.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-01/mutex-pprof`：`20261021-103714-initial.mutex.prof`, `20261021-103814-early01.mutex.prof`, `20261021-103853-final.mutex.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-01/block-pprof`：`20261021-103714-initial.block.prof`, `20261021-103814-early01.block.prof`, `20261021-103853-final.block.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-01/allocs-pprof`：`20261021-103714-initial.allocs.prof`, `20261021-103853-final.allocs.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-01/db-stats`：`20261021-103714-initial.db.json`, `20261021-103814-early01.db.json`, `20261021-103853-final.db.json`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-01/runtime-stats`：`20261021-103714-initial.runtime.json`, `20261021-103814-early01.runtime.json`, `20261021-103853-final.runtime.json`。
- CPU 要点（initial 完整样本的符号化 flat top，不把总 CPU 等同 wall）：59.89s 14.89% 14.89%    131.95s 32.79%  runtime.scanObjectsSmall；47.95s 11.92% 26.80%     47.95s 11.92%  runtime.spanClass.sizeclass (inline)；41.91s 10.42% 37.22%    100.74s 25.04%  runtime.tryDeferToSpanScan。
- 内存要点（final retained heap）：Showing nodes accounting for 172.16MB, 54.74% of 314.48MB total；分配累计见 `allocs-top.txt`，不据此声称泄漏。
- goroutine debug=2：20261021-103714-initial.goroutine.debug2.txt=618, 20261021-103814-early01.goroutine.debug2.txt=669, 20261021-103853-final.goroutine.debug2.txt=647；mutex/block aggregate wait 不当作死锁证明。
- 对照判定/问题/下一步：FAIL（整轮对照）：调用点数量/位置相同，但callee、结构/派生计数与offset区间变化，不是已证明无害浮动。问题 ISSUE-006/007/008/011/012；下一步声明签名顺序修复与复测。

### R-7/default-02 — 2026-10-21T10:39:02.585932+08:00

- 项目/输入：ARTEX，821 文件；manifest `f969ffeb972f95932b65909dabb39341facac06a5a07f4affbc7443eb81310a8`。
- 编译器：`c0e7b8358912718be98e8e1a620e9532914be052`；binary sha256 `c758f9118a5d50a3e79252e11a39e9cc1850e75cafcd51ea7b158b54d6044536`。
- run：`/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-02`；DB：`/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-02/ssadb.db`。
- 隔离：`YAKIT_HOME=/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-02/yakit-home`；`TMPDIR=/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-02/tmp`；GOTMPDIR 同 run；无并发/规则预算环境覆盖，workers 配置=None（1 仅诊断）。
- 命令：

```sh
/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/binary/yak code-scan -t /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase2-20261020-213104/source-snapshots/artex -l golang --database /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-02/ssadb.db --format irify --output /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-02/report/artex --no-save-risk --debug /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-02 --log-level info
```

- 进程 exit **0**；产品阶段：完成；wall **114.083s**；RSS 峰值 **3879112KiB**；最低 MemAvailable **21651116KiB**；guard=None。
- 计数：`{"ir_codes": 291736, "ir_indices_v1": 204403, "ir_offsets": 251787, "ir_programs": 1, "ir_sources": 396, "ir_types": 174972, "ssa_risks": 0}`；Risk：`{"RiskNums": 590, "actual_risks_len": 590}`。
- opcode 全表（未省略派生类）：

```json
{"BasicBlock": 39691, "BinOp": 8624, "Call": 20729, "ConstInst": 96989, "ExternLib": 1765, "FreeValue": 15323, "Function": 4261, "If": 8256, "Jump": 19537, "Loop": 1423, "Make": 8851, "Next": 1106, "Parameter": 7177, "ParameterMember": 9920, "Phi": 8237, "Return": 8100, "SideEffect": 5814, "Switch": 282, "TypeValue": 387, "UnOp": 744, "Undefined": 24520}
```

- Profile 实际文件（同 run、均非空）：
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-02/cpu-pprof`：`20261021-103905-initial.cpu.prof`, `20261021-104005-104005.cpu.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-02/memory-pprof`：`20261021-103905-initial.mem.prof`, `20261021-104005-early01.mem.prof`, `20261021-104048-final.mem.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-02/goroutine-pprof`：`20261021-103905-initial.goroutine.debug2.txt`, `20261021-103905-initial.goroutine.prof`, `20261021-104005-early01.goroutine.debug2.txt`, `20261021-104005-early01.goroutine.prof`, `20261021-104048-final.goroutine.debug2.txt`, `20261021-104048-final.goroutine.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-02/mutex-pprof`：`20261021-103905-initial.mutex.prof`, `20261021-104005-early01.mutex.prof`, `20261021-104048-final.mutex.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-02/block-pprof`：`20261021-103905-initial.block.prof`, `20261021-104005-early01.block.prof`, `20261021-104048-final.block.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-02/allocs-pprof`：`20261021-103905-initial.allocs.prof`, `20261021-104048-final.allocs.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-02/db-stats`：`20261021-103905-initial.db.json`, `20261021-104005-early01.db.json`, `20261021-104048-final.db.json`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-02/runtime-stats`：`20261021-103905-initial.runtime.json`, `20261021-104005-early01.runtime.json`, `20261021-104048-final.runtime.json`。
- CPU 要点（initial 完整样本的符号化 flat top，不把总 CPU 等同 wall）：57.68s 14.78% 14.78%    126.05s 32.31%  runtime.scanObjectsSmall；46.08s 11.81% 26.59%     46.08s 11.81%  runtime.spanClass.sizeclass (inline)；40.65s 10.42% 37.01%     97.30s 24.94%  runtime.tryDeferToSpanScan。
- 内存要点（final retained heap）：Showing nodes accounting for 169.79MB, 54.84% of 309.63MB total；分配累计见 `allocs-top.txt`，不据此声称泄漏。
- goroutine debug=2：20261021-103905-initial.goroutine.debug2.txt=618, 20261021-104005-early01.goroutine.debug2.txt=663, 20261021-104048-final.goroutine.debug2.txt=647；mutex/block aggregate wait 不当作死锁证明。
- 对照判定/问题/下一步：FAIL（整轮对照）：调用点数量/位置相同，但callee、结构/派生计数与offset区间变化，不是已证明无害浮动。问题 ISSUE-006/007/008/011/012；下一步声明签名顺序修复与复测。

### R-7/default-03 — 2026-10-21T10:40:57.724620+08:00

- 项目/输入：ARTEX，821 文件；manifest `f969ffeb972f95932b65909dabb39341facac06a5a07f4affbc7443eb81310a8`。
- 编译器：`c0e7b8358912718be98e8e1a620e9532914be052`；binary sha256 `c758f9118a5d50a3e79252e11a39e9cc1850e75cafcd51ea7b158b54d6044536`。
- run：`/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-03`；DB：`/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-03/ssadb.db`。
- 隔离：`YAKIT_HOME=/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-03/yakit-home`；`TMPDIR=/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-03/tmp`；GOTMPDIR 同 run；无并发/规则预算环境覆盖，workers 配置=None（1 仅诊断）。
- 命令：

```sh
/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/binary/yak code-scan -t /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase2-20261020-213104/source-snapshots/artex -l golang --database /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-03/ssadb.db --format irify --output /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-03/report/artex --no-save-risk --debug /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-03 --log-level info
```

- 进程 exit **0**；产品阶段：完成；wall **113.086s**；RSS 峰值 **3855104KiB**；最低 MemAvailable **21253184KiB**；guard=None。
- 计数：`{"ir_codes": 289323, "ir_indices_v1": 202593, "ir_offsets": 245854, "ir_programs": 1, "ir_sources": 396, "ir_types": 175024, "ssa_risks": 0}`；Risk：`{"RiskNums": 590, "actual_risks_len": 590}`。
- opcode 全表（未省略派生类）：

```json
{"BasicBlock": 39691, "BinOp": 8624, "Call": 20729, "ConstInst": 97069, "ExternLib": 1765, "FreeValue": 14022, "Function": 4261, "If": 8256, "Jump": 19537, "Loop": 1423, "Make": 8821, "Next": 1106, "Parameter": 7177, "ParameterMember": 9879, "Phi": 7851, "Return": 8100, "SideEffect": 5125, "Switch": 282, "TypeValue": 387, "UnOp": 744, "Undefined": 24474}
```

- Profile 实际文件（同 run、均非空）：
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-03/cpu-pprof`：`20261021-104101-initial.cpu.prof`, `20261021-104201-104201.cpu.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-03/memory-pprof`：`20261021-104101-initial.mem.prof`, `20261021-104201-early01.mem.prof`, `20261021-104242-final.mem.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-03/goroutine-pprof`：`20261021-104101-initial.goroutine.debug2.txt`, `20261021-104101-initial.goroutine.prof`, `20261021-104201-early01.goroutine.debug2.txt`, `20261021-104201-early01.goroutine.prof`, `20261021-104242-final.goroutine.debug2.txt`, `20261021-104242-final.goroutine.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-03/mutex-pprof`：`20261021-104101-initial.mutex.prof`, `20261021-104201-early01.mutex.prof`, `20261021-104242-final.mutex.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-03/block-pprof`：`20261021-104101-initial.block.prof`, `20261021-104201-early01.block.prof`, `20261021-104242-final.block.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-03/allocs-pprof`：`20261021-104101-initial.allocs.prof`, `20261021-104242-final.allocs.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-03/db-stats`：`20261021-104101-initial.db.json`, `20261021-104201-early01.db.json`, `20261021-104242-final.db.json`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-03/runtime-stats`：`20261021-104101-initial.runtime.json`, `20261021-104201-early01.runtime.json`, `20261021-104242-final.runtime.json`。
- CPU 要点（initial 完整样本的符号化 flat top，不把总 CPU 等同 wall）：60.93s 15.25% 15.25%    134.39s 33.64%  runtime.scanObjectsSmall；49.35s 12.35% 27.60%     49.35s 12.35%  runtime.spanClass.sizeclass (inline)；42.27s 10.58% 38.19%    101.93s 25.51%  runtime.tryDeferToSpanScan。
- 内存要点（final retained heap）：Showing nodes accounting for 202.60MB, 56.96% of 355.70MB total；分配累计见 `allocs-top.txt`，不据此声称泄漏。
- goroutine debug=2：20261021-104101-initial.goroutine.debug2.txt=618, 20261021-104201-early01.goroutine.debug2.txt=663, 20261021-104242-final.goroutine.debug2.txt=647；mutex/block aggregate wait 不当作死锁证明。
- 对照判定/问题/下一步：FAIL（整轮对照）：调用点数量/位置相同，但callee、结构/派生计数与offset区间变化，不是已证明无害浮动。问题 ISSUE-006/007/008/011/012；下一步声明签名顺序修复与复测。

### R-7/default-04 — 2026-10-21T10:42:51.917406+08:00

- 项目/输入：ARTEX，821 文件；manifest `f969ffeb972f95932b65909dabb39341facac06a5a07f4affbc7443eb81310a8`。
- 编译器：`c0e7b8358912718be98e8e1a620e9532914be052`；binary sha256 `c758f9118a5d50a3e79252e11a39e9cc1850e75cafcd51ea7b158b54d6044536`。
- run：`/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-04`；DB：`/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-04/ssadb.db`。
- 隔离：`YAKIT_HOME=/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-04/yakit-home`；`TMPDIR=/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-04/tmp`；GOTMPDIR 同 run；无并发/规则预算环境覆盖，workers 配置=None（1 仅诊断）。
- 命令：

```sh
/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/binary/yak code-scan -t /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase2-20261020-213104/source-snapshots/artex -l golang --database /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-04/ssadb.db --format irify --output /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-04/report/artex --no-save-risk --debug /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-04 --log-level info
```

- 进程 exit **0**；产品阶段：完成；wall **110.082s**；RSS 峰值 **4314780KiB**；最低 MemAvailable **20610912KiB**；guard=None。
- 计数：`{"ir_codes": 290739, "ir_indices_v1": 203968, "ir_offsets": 250381, "ir_programs": 1, "ir_sources": 396, "ir_types": 175276, "ssa_risks": 0}`；Risk：`{"RiskNums": 590, "actual_risks_len": 590}`。
- opcode 全表（未省略派生类）：

```json
{"BasicBlock": 39689, "BinOp": 8624, "Call": 20729, "ConstInst": 97064, "ExternLib": 1765, "FreeValue": 14636, "Function": 4259, "If": 8256, "Jump": 19537, "Loop": 1423, "Make": 8822, "Next": 1106, "Parameter": 7177, "ParameterMember": 10010, "Phi": 8095, "Return": 8100, "SideEffect": 5551, "Switch": 282, "TypeValue": 387, "UnOp": 744, "Undefined": 24483}
```

- Profile 实际文件（同 run、均非空）：
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-04/cpu-pprof`：`20261021-104254-initial.cpu.prof`, `20261021-104354-104354.cpu.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-04/memory-pprof`：`20261021-104254-initial.mem.prof`, `20261021-104355-early01.mem.prof`, `20261021-104434-final.mem.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-04/goroutine-pprof`：`20261021-104254-initial.goroutine.debug2.txt`, `20261021-104254-initial.goroutine.prof`, `20261021-104355-early01.goroutine.debug2.txt`, `20261021-104355-early01.goroutine.prof`, `20261021-104434-final.goroutine.debug2.txt`, `20261021-104434-final.goroutine.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-04/mutex-pprof`：`20261021-104254-initial.mutex.prof`, `20261021-104355-early01.mutex.prof`, `20261021-104434-final.mutex.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-04/block-pprof`：`20261021-104254-initial.block.prof`, `20261021-104355-early01.block.prof`, `20261021-104434-final.block.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-04/allocs-pprof`：`20261021-104254-initial.allocs.prof`, `20261021-104434-final.allocs.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-04/db-stats`：`20261021-104254-initial.db.json`, `20261021-104355-early01.db.json`, `20261021-104434-final.db.json`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/default-04/runtime-stats`：`20261021-104254-initial.runtime.json`, `20261021-104355-early01.runtime.json`, `20261021-104434-final.runtime.json`。
- CPU 要点（initial 完整样本的符号化 flat top，不把总 CPU 等同 wall）：63.08s 15.12% 15.12%    136.58s 32.73%  runtime.scanObjectsSmall；49.81s 11.94% 27.06%     49.81s 11.94%  runtime.spanClass.sizeclass (inline)；41.28s  9.89% 36.95%    102.11s 24.47%  runtime.tryDeferToSpanScan。
- 内存要点（final retained heap）：Showing nodes accounting for 187.50MB, 52.16% of 359.48MB total；分配累计见 `allocs-top.txt`，不据此声称泄漏。
- goroutine debug=2：20261021-104254-initial.goroutine.debug2.txt=618, 20261021-104355-early01.goroutine.debug2.txt=668, 20261021-104434-final.goroutine.debug2.txt=647；mutex/block aggregate wait 不当作死锁证明。
- 对照判定/问题/下一步：FAIL（整轮对照）：调用点数量/位置相同，但callee、结构/派生计数与offset区间变化，不是已证明无害浮动。问题 ISSUE-006/007/008/011/012；下一步声明签名顺序修复与复测。

### R-7/config-auto — 2026-10-21T10:44:43.090097+08:00

- 项目/输入：ARTEX，821 文件；manifest `f969ffeb972f95932b65909dabb39341facac06a5a07f4affbc7443eb81310a8`。
- 编译器：`c0e7b8358912718be98e8e1a620e9532914be052`；binary sha256 `c758f9118a5d50a3e79252e11a39e9cc1850e75cafcd51ea7b158b54d6044536`。
- run：`/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/config-auto`；DB：`/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/config-auto/ssadb.db`。
- 隔离：`YAKIT_HOME=/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/config-auto/yakit-home`；`TMPDIR=/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/config-auto/tmp`；GOTMPDIR 同 run；无并发/规则预算环境覆盖，workers 配置=0（1 仅诊断）。
- 命令：

```sh
/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/binary/yak code-scan -t /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase2-20261020-213104/source-snapshots/artex -l golang --database /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/config-auto/ssadb.db --format irify --output /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/config-auto/report/artex --no-save-risk --debug /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/config-auto --log-level info --config /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/config-auto/diagnostic-config.json
```

- 进程 exit **0**；产品阶段：完成；wall **109.086s**；RSS 峰值 **4202192KiB**；最低 MemAvailable **21137868KiB**；guard=None。
- 计数：`{"ir_codes": 290379, "ir_indices_v1": 203498, "ir_offsets": 247673, "ir_programs": 1, "ir_sources": 396, "ir_types": 175242, "ssa_risks": 0}`；Risk：`{"RiskNums": 590, "actual_risks_len": 590}`。
- opcode 全表（未省略派生类）：

```json
{"BasicBlock": 39691, "BinOp": 8624, "Call": 20729, "ConstInst": 97113, "ExternLib": 1765, "FreeValue": 14493, "Function": 4261, "If": 8256, "Jump": 19537, "Loop": 1423, "Make": 8825, "Next": 1106, "Parameter": 7177, "ParameterMember": 10038, "Phi": 7997, "Return": 8100, "SideEffect": 5347, "Switch": 282, "TypeValue": 387, "UnOp": 744, "Undefined": 24484}
```

- Profile 实际文件（同 run、均非空）：
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/config-auto/cpu-pprof`：`20261021-104445-initial.cpu.prof`, `20261021-104545-104545.cpu.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/config-auto/memory-pprof`：`20261021-104445-initial.mem.prof`, `20261021-104546-early01.mem.prof`, `20261021-104624-final.mem.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/config-auto/goroutine-pprof`：`20261021-104445-initial.goroutine.debug2.txt`, `20261021-104445-initial.goroutine.prof`, `20261021-104546-early01.goroutine.debug2.txt`, `20261021-104546-early01.goroutine.prof`, `20261021-104624-final.goroutine.debug2.txt`, `20261021-104624-final.goroutine.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/config-auto/mutex-pprof`：`20261021-104445-initial.mutex.prof`, `20261021-104546-early01.mutex.prof`, `20261021-104624-final.mutex.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/config-auto/block-pprof`：`20261021-104445-initial.block.prof`, `20261021-104546-early01.block.prof`, `20261021-104624-final.block.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/config-auto/allocs-pprof`：`20261021-104445-initial.allocs.prof`, `20261021-104624-final.allocs.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/config-auto/db-stats`：`20261021-104445-initial.db.json`, `20261021-104546-early01.db.json`, `20261021-104624-final.db.json`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/config-auto/runtime-stats`：`20261021-104445-initial.runtime.json`, `20261021-104546-early01.runtime.json`, `20261021-104624-final.runtime.json`。
- CPU 要点（initial 完整样本的符号化 flat top，不把总 CPU 等同 wall）：63.25s 14.77% 14.77%    139.44s 32.57%  runtime.scanObjectsSmall；49.69s 11.61% 26.38%     49.69s 11.61%  runtime.spanClass.sizeclass (inline)；43.24s 10.10% 36.48%    104.29s 24.36%  runtime.tryDeferToSpanScan。
- 内存要点（final retained heap）：Showing nodes accounting for 331.99MB, 46.60% of 712.35MB total；分配累计见 `allocs-top.txt`，不据此声称泄漏。
- goroutine debug=2：20261021-104445-initial.goroutine.debug2.txt=618, 20261021-104546-early01.goroutine.debug2.txt=666, 20261021-104624-final.goroutine.debug2.txt=647；mutex/block aggregate wait 不当作死锁证明。
- 对照判定/问题/下一步：仅用于控制 --config 入口变量，worker=0恢复机器默认；不是稳定性通过样本。下一步与显式worker=1比较。

### R-7/single-01 — 2026-10-21T10:46:33.232504+08:00

- 项目/输入：ARTEX，821 文件；manifest `f969ffeb972f95932b65909dabb39341facac06a5a07f4affbc7443eb81310a8`。
- 编译器：`c0e7b8358912718be98e8e1a620e9532914be052`；binary sha256 `c758f9118a5d50a3e79252e11a39e9cc1850e75cafcd51ea7b158b54d6044536`。
- run：`/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-01`；DB：`/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-01/ssadb.db`。
- 隔离：`YAKIT_HOME=/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-01/yakit-home`；`TMPDIR=/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-01/tmp`；GOTMPDIR 同 run；无并发/规则预算环境覆盖，workers 配置=1（1 仅诊断）。
- 命令：

```sh
/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/binary/yak code-scan -t /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase2-20261020-213104/source-snapshots/artex -l golang --database /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-01/ssadb.db --format irify --output /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-01/report/artex --no-save-risk --debug /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-01 --log-level info --config /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-01/diagnostic-config.json
```

- 进程 exit **0**；产品阶段：完成；wall **123.088s**；RSS 峰值 **2342728KiB**；最低 MemAvailable **22912040KiB**；guard=None。
- 计数：`{"ir_codes": 291419, "ir_indices_v1": 204393, "ir_offsets": 250654, "ir_programs": 1, "ir_sources": 396, "ir_types": 174349, "ssa_risks": 0}`；Risk：`{"RiskNums": 590, "actual_risks_len": 590}`。
- opcode 全表（未省略派生类）：

```json
{"BasicBlock": 39692, "BinOp": 8624, "Call": 20729, "ConstInst": 97657, "ExternLib": 1765, "FreeValue": 14277, "Function": 4262, "If": 8256, "Jump": 19537, "Loop": 1423, "Make": 8843, "Next": 1106, "Parameter": 7177, "ParameterMember": 10600, "Phi": 7738, "Return": 8100, "SideEffect": 5533, "Switch": 282, "TypeValue": 387, "UnOp": 744, "Undefined": 24687}
```

- Profile 实际文件（同 run、均非空）：
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-01/cpu-pprof`：`20261021-104636-initial.cpu.prof`, `20261021-104736-104736.cpu.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-01/memory-pprof`：`20261021-104636-initial.mem.prof`, `20261021-104736-early01.mem.prof`, `20261021-104831-final.mem.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-01/goroutine-pprof`：`20261021-104636-initial.goroutine.debug2.txt`, `20261021-104636-initial.goroutine.prof`, `20261021-104736-early01.goroutine.debug2.txt`, `20261021-104736-early01.goroutine.prof`, `20261021-104831-final.goroutine.debug2.txt`, `20261021-104831-final.goroutine.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-01/mutex-pprof`：`20261021-104636-initial.mutex.prof`, `20261021-104736-early01.mutex.prof`, `20261021-104831-final.mutex.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-01/block-pprof`：`20261021-104636-initial.block.prof`, `20261021-104736-early01.block.prof`, `20261021-104831-final.block.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-01/allocs-pprof`：`20261021-104636-initial.allocs.prof`, `20261021-104831-final.allocs.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-01/db-stats`：`20261021-104636-initial.db.json`, `20261021-104736-early01.db.json`, `20261021-104831-final.db.json`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-01/runtime-stats`：`20261021-104636-initial.runtime.json`, `20261021-104736-early01.runtime.json`, `20261021-104831-final.runtime.json`。
- CPU 要点（initial 完整样本的符号化 flat top，不把总 CPU 等同 wall）：53.29s 16.15% 16.15%    119.08s 36.09%  runtime.scanObjectsSmall；44.22s 13.40% 29.55%     44.22s 13.40%  runtime.spanClass.sizeclass (inline)；37.37s 11.33% 40.88%     91.48s 27.73%  runtime.tryDeferToSpanScan。
- 内存要点（final retained heap）：Showing nodes accounting for 348.89MB, 46.43% of 751.37MB total；分配累计见 `allocs-top.txt`，不据此声称泄漏。
- goroutine debug=2：20261021-104636-initial.goroutine.debug2.txt=618, 20261021-104736-early01.goroutine.debug2.txt=666, 20261021-104831-final.goroutine.debug2.txt=647；mutex/block aggregate wait 不当作死锁证明。
- 对照判定/问题/下一步：FAIL（与另一完整单并发样本对照）：31处callee有效性、14处opcode差异、offset集合233/243。问题 ISSUE-007/008/014；下一步确定性RED→GREEN。

### R-7/single-02 — 2026-10-21T10:48:37.653975+08:00

- 项目/输入：ARTEX，821 文件；manifest `f969ffeb972f95932b65909dabb39341facac06a5a07f4affbc7443eb81310a8`。
- 编译器：`c0e7b8358912718be98e8e1a620e9532914be052`；binary sha256 `c758f9118a5d50a3e79252e11a39e9cc1850e75cafcd51ea7b158b54d6044536`。
- run：`/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-02`；DB：`/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-02/ssadb.db`。
- 隔离：`YAKIT_HOME=/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-02/yakit-home`；`TMPDIR=/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-02/tmp`；GOTMPDIR 同 run；无并发/规则预算环境覆盖，workers 配置=1（1 仅诊断）。
- 命令：

```sh
/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/binary/yak code-scan -t /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase2-20261020-213104/source-snapshots/artex -l golang --database /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-02/ssadb.db --format irify --output /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-02/report/artex --no-save-risk --debug /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-02 --log-level info --config /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-02/diagnostic-config.json
```

- 进程 exit **0**；产品阶段：**失败**（review failed，空库，不能以 exit=0 放行）；wall **189.145s**；RSS 峰值 **2156644KiB**；最低 MemAvailable **22460028KiB**；guard=None。
- 计数：`{"ir_codes": 0, "ir_indices_v1": 0, "ir_offsets": 0, "ir_programs": 0, "ir_sources": 0, "ir_types": 0, "ssa_risks": 0}`；Risk：`{"RiskNums": 567, "actual_risks_len": 567}`。
- opcode 全表（未省略派生类）：

```json
{}
```

- Profile 实际文件（同 run、均非空）：
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-02/cpu-pprof`：`20261021-104840-initial.cpu.prof`, `20261021-104940-104940.cpu.prof`, `20261021-105040-105040.cpu.prof`, `20261021-105140-105140.cpu.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-02/memory-pprof`：`20261021-104840-initial.mem.prof`, `20261021-104941-early01.mem.prof`, `20261021-105041-early02.mem.prof`, `20261021-105141-early03.mem.prof`, `20261021-105145-final.mem.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-02/goroutine-pprof`：`20261021-104840-initial.goroutine.debug2.txt`, `20261021-104840-initial.goroutine.prof`, `20261021-104941-early01.goroutine.debug2.txt`, `20261021-104941-early01.goroutine.prof`, `20261021-105041-early02.goroutine.debug2.txt`, `20261021-105041-early02.goroutine.prof`, `20261021-105141-early03.goroutine.debug2.txt`, `20261021-105141-early03.goroutine.prof`, `20261021-105145-final.goroutine.debug2.txt`, `20261021-105145-final.goroutine.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-02/mutex-pprof`：`20261021-104840-initial.mutex.prof`, `20261021-104941-early01.mutex.prof`, `20261021-105041-early02.mutex.prof`, `20261021-105141-early03.mutex.prof`, `20261021-105145-final.mutex.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-02/block-pprof`：`20261021-104840-initial.block.prof`, `20261021-104941-early01.block.prof`, `20261021-105041-early02.block.prof`, `20261021-105141-early03.block.prof`, `20261021-105145-final.block.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-02/allocs-pprof`：`20261021-104840-initial.allocs.prof`, `20261021-105145-final.allocs.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-02/db-stats`：`20261021-104840-initial.db.json`, `20261021-104941-early01.db.json`, `20261021-105041-early02.db.json`, `20261021-105141-early03.db.json`, `20261021-105145-final.db.json`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-02/runtime-stats`：`20261021-104840-initial.runtime.json`, `20261021-104941-early01.runtime.json`, `20261021-105041-early02.runtime.json`, `20261021-105141-early03.runtime.json`, `20261021-105145-final.runtime.json`。
- CPU 要点（initial 完整样本的符号化 flat top，不把总 CPU 等同 wall）：54.06s 16.27% 16.27%    120.70s 36.32%  runtime.scanObjectsSmall；43.82s 13.19% 29.46%     43.82s 13.19%  runtime.spanClass.sizeclass (inline)；37.26s 11.21% 40.67%     91.69s 27.59%  runtime.tryDeferToSpanScan。
- 内存要点（final retained heap）：Showing nodes accounting for 284.13MB, 44.97% of 631.87MB total；分配累计见 `allocs-top.txt`，不据此声称泄漏。
- goroutine debug=2：20261021-104840-initial.goroutine.debug2.txt=618, 20261021-104941-early01.goroutine.debug2.txt=667, 20261021-105041-early02.goroutine.debug2.txt=653, 20261021-105141-early03.goroutine.debug2.txt=653, 20261021-105145-final.goroutine.debug2.txt=650；mutex/block aggregate wait 不当作死锁证明。
- 对照判定/问题/下一步：FAIL，数据库锁失败导致清库；与基线不具备可比的完整IR，**不纳入方差区间**。问题 ISSUE-009/010；下一步查 saver/事务与CLI错误传播。

### R-7/single-03 — 2026-10-21T10:51:47.424414+08:00

- 项目/输入：ARTEX，821 文件；manifest `f969ffeb972f95932b65909dabb39341facac06a5a07f4affbc7443eb81310a8`。
- 编译器：`c0e7b8358912718be98e8e1a620e9532914be052`；binary sha256 `c758f9118a5d50a3e79252e11a39e9cc1850e75cafcd51ea7b158b54d6044536`。
- run：`/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-03`；DB：`/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-03/ssadb.db`。
- 隔离：`YAKIT_HOME=/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-03/yakit-home`；`TMPDIR=/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-03/tmp`；GOTMPDIR 同 run；无并发/规则预算环境覆盖，workers 配置=1（1 仅诊断）。
- 命令：

```sh
/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/binary/yak code-scan -t /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase2-20261020-213104/source-snapshots/artex -l golang --database /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-03/ssadb.db --format irify --output /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-03/report/artex --no-save-risk --debug /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-03 --log-level info --config /mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-03/diagnostic-config.json
```

- 进程 exit **0**；产品阶段：完成；wall **152.101s**；RSS 峰值 **2484936KiB**；最低 MemAvailable **22670896KiB**；guard=None。
- 计数：`{"ir_codes": 292048, "ir_indices_v1": 204897, "ir_offsets": 251796, "ir_programs": 1, "ir_sources": 396, "ir_types": 174627, "ssa_risks": 0}`；Risk：`{"RiskNums": 590, "actual_risks_len": 590}`。
- opcode 全表（未省略派生类）：

```json
{"BasicBlock": 39692, "BinOp": 8624, "Call": 20729, "ConstInst": 97758, "ExternLib": 1765, "FreeValue": 14456, "Function": 4262, "If": 8256, "Jump": 19537, "Loop": 1423, "Make": 8840, "Next": 1106, "Parameter": 7177, "ParameterMember": 10688, "Phi": 7796, "Return": 8100, "SideEffect": 5728, "Switch": 282, "TypeValue": 387, "UnOp": 744, "Undefined": 24698}
```

- Profile 实际文件（同 run、均非空）：
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-03/cpu-pprof`：`20261021-105150-initial.cpu.prof`, `20261021-105250-105250.cpu.prof`, `20261021-105350-105350.cpu.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-03/memory-pprof`：`20261021-105150-initial.mem.prof`, `20261021-105250-early01.mem.prof`, `20261021-105350-early02.mem.prof`, `20261021-105415-final.mem.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-03/goroutine-pprof`：`20261021-105150-initial.goroutine.debug2.txt`, `20261021-105150-initial.goroutine.prof`, `20261021-105250-early01.goroutine.debug2.txt`, `20261021-105250-early01.goroutine.prof`, `20261021-105350-early02.goroutine.debug2.txt`, `20261021-105350-early02.goroutine.prof`, `20261021-105415-final.goroutine.debug2.txt`, `20261021-105415-final.goroutine.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-03/mutex-pprof`：`20261021-105150-initial.mutex.prof`, `20261021-105250-early01.mutex.prof`, `20261021-105350-early02.mutex.prof`, `20261021-105415-final.mutex.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-03/block-pprof`：`20261021-105150-initial.block.prof`, `20261021-105250-early01.block.prof`, `20261021-105350-early02.block.prof`, `20261021-105415-final.block.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-03/allocs-pprof`：`20261021-105150-initial.allocs.prof`, `20261021-105415-final.allocs.prof`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-03/db-stats`：`20261021-105150-initial.db.json`, `20261021-105250-early01.db.json`, `20261021-105350-early02.db.json`, `20261021-105415-final.db.json`。
  - `/mnt/data/scan-outputs/ssa-review-20261019/artex-ir-delta-20261020/phase3-20261021-0210/A-stability-20261021-1025/single-03/runtime-stats`：`20261021-105150-initial.runtime.json`, `20261021-105250-early01.runtime.json`, `20261021-105350-early02.runtime.json`, `20261021-105415-final.runtime.json`。
- CPU 要点（initial 完整样本的符号化 flat top，不把总 CPU 等同 wall）：51.47s 15.71% 15.71%    113.73s 34.71%  runtime.scanObjectsSmall；43.11s 13.16% 28.87%     43.11s 13.16%  runtime.spanClass.sizeclass (inline)；36.98s 11.29% 40.15%     89.56s 27.33%  runtime.tryDeferToSpanScan。
- 内存要点（final retained heap）：Showing nodes accounting for 336.24MB, 45.32% of 741.95MB total；分配累计见 `allocs-top.txt`，不据此声称泄漏。
- goroutine debug=2：20261021-105150-initial.goroutine.debug2.txt=618, 20261021-105250-early01.goroutine.debug2.txt=667, 20261021-105350-early02.goroutine.debug2.txt=658, 20261021-105415-final.goroutine.debug2.txt=647；mutex/block aggregate wait 不当作死锁证明。
- 对照判定/问题/下一步：FAIL（与另一完整单并发样本对照）：31处callee有效性、14处opcode差异、offset集合233/243。问题 ISSUE-007/008/014；下一步确定性RED→GREEN。

### 2026-10-22 测试轮（先测试，未扫 ARTEX）

- 时间：2026-10-22T08:56:59+08:00 核对；套件 08:58:40 开始，09:17:38 结束。
- HEAD：`f4ee94667a`；工作区当时干净。与 `origin/test-1/for-artex/enhance/ssa/parallel-unit-compile` 比较：ahead 10 / behind 1。落后的那一笔是远端 `2decc27e4a todo`（本地已改写为 `266a19ed94`）。这 10 笔没有 `Co-authored-by`。未推送。
- 命令：`bash scripts/ssa-test.sh`，`YAKIT_HOME`/`TMPDIR` 在本 worktree `.db/ssa-test-20261022-0857`（`/tmp` 与 `/mnt/data` 同盘，已用 98%）。日志：该目录 `ssa-test.log`。
- 脚本进程退出码：0。这不是全绿：`bash script` 不会执行 shebang 的 `-e`，包失败后仍继续。
- 真实失败：
  - `TestDataflowMemberGo/field_flows_through_package-level_variable`：期望 `Parameter-cmd`，实际 `""`。包级字段的零值常量在另一个函数里被写入后，topdef 仍停在常量上。
  - `TestVerifiedRule/golang/CWE-942/cors/检测Golang_CORS配置错误漏洞(beego)`：`unsafe.go` 的 alert 符号表为空。重跑仍失败（exit 1，约 11.8s）。
  - `./common/syntaxflow/sfanalysis`：脚本超时 20s，当时机器负载高。隔离重跑 exit 0，耗时 19.235s。
- 修复：`common/yak/ssaapi/exclusive_z_top_defs.go`。常量成员只跟随其他函数里更新的同键写入，同函数内先读后写不改。复跑 `TestDataflowMemberGo` exit 0，0.254s。
- `-race -count=1`（2026-10-22T09:41 至 09:47）：`ssa` 14.079s、`ssadb` 8.253s、`ssautil` 1.171s、`ssaapi` 47.042s、`ssaconfig` 1.100s，都 exit 0，无 DATA RACE。`go2ssa/... -count=1` exit 0（测试包 18.182s）。
- beego 已查到的事实：`c.Ctx.Request.Header` 的类型仍是控制器结构体，该类型的方法 `Get` 是 `CorsVuln1Controller.Get`。`Header.Get("Origin")` 的 topdef 因此变成这个函数，到不了规则要的 `Parameter-c`，alert 为空。这不是本次 topdef 修复引入的，完整套件在修复前就失败。
- 门禁：当时测试未全绿，ARTEX 未跑。
- 2026-10-22T10:28+08:00 继续：`builder_express.go` 给未知外部成员套用了外层结构体类型，`c.Ctx.Request.Header` 与控制器共用 typeId，`.Get` 被指向 `CorsVuln1Controller.Get`。改为只把库全名写到成员自己的类型上。`TestGoExternalNestedCallDoesNotBindOuterMethod`、`TestGoUnknownExternalEmbeddedFields`、`go2ssa/...`（18.520s）和全部 `TestVerifiedRule`（19.889s）exit 0。`TestDataflowMemberGo` 仍 exit 0。
- 2026-10-22T10:36+08:00 `post-signature-20261022-1035/default-01` 在编译末尾打出 `database is locked`。指令批次被 saver 放大到 100482 行、持锁 22s，索引刷新的 `busy_timeout` 只有 10s。这不是可接受结果。随后把批次大小钉在配置值，SSA 的 busy_timeout 改为 60s，`GormTransaction` 遇到 SQLITE_BUSY 会整段重试。这次扫描用的是修复前的二进制，不能当通过样本。

## 9. OFBiz / Hue 专项 pprof 复核（2026-10-21）

### 9.1 范围与运行身份

- 核验时间：`2026-10-21T19:58:06+08:00`。用户明确要求只分析已有 pprof 和性能优化，不处理扫描正确性、不修改产品代码、不重扫。
- Worktree / 分支沿用首页。以下三个实际运行目录、源码、二进制、DB 和日志均保留，不覆盖。旧目录在 worktree 下是历史事实；本轮只读取这些产物，没有另启扫描。
- 每个 run 均使用 `YAKIT_HOME=<run>/yakhome`、`TMPDIR=<run>/tmp`、`GOMAXPROCS=32`、独立 `<run>/debug/ssadb.db`，命令为 `<binary> code-scan --config <run>/<project>.json --debug <run>/debug --log-level debug`。`GOTMPDIR` 未在 wrapper 显式配置；输入 manifest 未在启动时固化，不补造为严格 A/B 身份。

| 运行 | 输入 / binary（相对 worktree） | 实际 run（相对 worktree） | 结果 | CPU profiles |
|---|---|---|---|---:|
| OFBiz 旧版 | `/home/wlz/Target/irify-20261021/ofbiz-REL-16.11.06`；`build/yak` | `build/ofbiz-run-20261021-1730` | wall 2138s，exit 0，四阶段 succeeded | 32 |
| Hue 首次 | `/home/wlz/Target/irify-20261021/hue-release-4.11.0`；`build/yak-hue-20261021-1814` | `build/hue-run-20261021-1814` | wall 121s，CLI exit 0，但 review failed；不是完整编译性能样本 | 2 |
| Hue 修复后 | 同一 Hue 路径；`build/yak-hue-20261021-1828` | `build/hue-run-20261021-1828` | 18:29:19–18:51:06 +08:00，wrapper wall 1306s，exit 0，四阶段 succeeded | 21 |

- binary SHA256：OFBiz `dc8d124e3220e639dc600f714096591f79c5b82feabbb67095b76bf1cd353e75`；Hue 首次 `d89b9ef51ebed70c9b560c886dc8b01fff85d3016b2c1fdfa3ba40e93a4b50bf`；Hue 修复后 `b4147248566c7ce4ab98d7f70226fd96626e0b0e83e3f6ff7ea086cdcf9dc07d`。三者记录的 HEAD 均为 `bcd03c0918`，后两者包含未提交修改，不能只按 HEAD 当作同二进制。
- 原始 profile 位于各 run 的 `debug/{cpu-pprof,memory-pprof,allocs-pprof,mutex-pprof,block-pprof,goroutine-pprof,runtime-stats,db-stats}/`。合并检查 55 个 CPU profile，另检查 25 组 heap/mutex/block/goroutine 快照及累计 allocs。源码/规则扫描和编译窗口分别分析，不把各 profile 百分比简单平均。

### 9.2 分阶段 CPU / 墙钟口径

- Hue inspect 94.181s、review 1033.293s、analyze 77.676s；wrapper 墙钟 1306s 还含初始化、最终 report/debug 清理，不用阶段相加替代墙钟。
- Hue 的 `pre-handler time` 是约 803s 的外层桶，**不是纯预处理**：源代码还把 AST 预取、批次落盘/回收等纳入其中。单独的 45 条 `compile unit prehandler` cost 合计约 44.809s；45 条 pipeline SSA build cost 合计 122.846s；save 口径约 93.114s。中间未独立计时的部分不能凭桶名归因。
- OFBiz 编译窗口：19 个 CPU profile，采样墙钟 570.04s、CPU 2301.43s，约 4.04 核；`runtime.gcDrain` cum 56.13%，`Program.TryGetTemplate` cum 7.73%。这是该窗口，不是全程墙钟占比。
- Hue 编译窗口（18:31:22 起的 17 个样本）：采样墙钟 510.02s、CPU 1457.97s，约 2.86 核；`gcDrain` cum 722.58 CPU 秒 / 49.56%。其中 `gcDrainMarkWorkerIdle` 529.48 CPU 秒 / 36.32%，dedicated 193.10 CPU 秒 / 13.24%。不能把 idle GC 全当作抢占业务，更不能据此宣称减少 GC 就能让墙钟减半。
- 全程合并 CPU 中，OFBiz `gcDrain` cum 54.47%；Hue 源码/规则扫描还包含显著 regexp 工作。失败 Hue 仅有 60s 的 CPU 采样窗，不代表优化后的编译耗时。

### 9.3 Heap 与累计分配：主要优化证据

| 样本 | final alloc_space（pprof 报告单位） | 解释 |
|---|---:|---|
| OFBiz 旧版 | 919.79GB | `NewATNConfig` flat 139.73GB、`SafeSlice.Snapshot` 73.85GB、`NewJPCMap2` 60.48GB；旧 ANTLR cache reset files=1 的实现确有大量 parser/cache 分配 |
| Hue 首次 | 33.26GB | 基本是源码检测；regexp machine `add` / `alloc` flat 9.37GB / 5.64GB，不作为 SSA 编译对照 |
| Hue 修复后 | 399.14GB | 分配热点已经不是单纯的 per-file ANTLR reset，见下述 GORM / slice / 元数据 |

Hue 完整运行：

- runtime 采样峰值 RSS **18.856GiB**、HeapAlloc **11.265GiB**；末尾 heap profile inuse_space **7573.03MB**、inuse_objects **76,767,030**。这些是存活堆；399.14GB 是整个过程累计分配，不能称为 399GB 内存泄漏。
- GORM flat allocation：`Scope.AddToVars` **25.04GB**、`Scope.Fields` **20.22GB**、`prepareBatchCreateRow` **14GB**；后者 cum **58.29GB**，与其它 cum 栈有包含关系，不重复相加。
- `database/sql.driverArgsConnLocked` flat **14.55GB**；`go-sqlite3.SQLiteConn.exec` flat **14.36GB**，表明参数构造/SQL 执行包装有可观临时分配，不能全部归因于磁盘速度。
- `removeResidentIndex.func1` flat **19.71GB**：每删一个 id 都从 nil slice 开始 append，反复增长并复制整组。应先判是否命中、预分配一次；批量回收可按 key 聚合后一次 copy-on-write 过滤。
- `replaceBlueprintFieldReference.func1` flat **19.24GB**：源码 `common/yak/ssa/use.go:27–38` 先 make/copy，再确认是否有替换；未命中也已分配。可先定位命中再复制，或第一次命中时延迟创建新 slice。两处合计 **38.95GB**，约占总分配 9.76%；不据此承诺同等比例墙钟收益。
- final heap 中 `NewValue` 987.30MB、`NewRuneOffsetMap` 450.11MB，`Range.Clone` / `NewPosition` 分别存活约 431万 / 367万个对象；后续可以评估紧凑 offset / value 元数据与延迟构造，关注 live object 数而不只看字节。

### 9.4 已生效与仍需注意的路径

- Hue 45 个 batch 的 `peak_active` 中位数 27/31、最大31；OFBiz旧版243批中193批只有1个活跃 worker。调度层已有活跃度证据，但跨语言且 unit 形态不同，不能计算加速倍数；peak_active 也不等于持续消耗27个CPU核。
- Hue 46 次 type flush 日志合计71.278s，identity 快速跳过52,789,198 / 61,572,249次检查（85.74%），最后一次3,472,837类型中identity跳过3,142,110、耗时1.459s。仍会遍历resident全表，并不是完整dirty-only持久化；日志计时还不包含前置收集resident slice的全部成本。
- Hue final mutex累计1207.87s：`LazyBuilder.Build`路径占857.46s / 70.99%；可继续分 builder / unit 查重复触发与依赖等待，不据此直接删除锁。
- OFBiz final mutex热点中`ResidencyCache.Set`路径占60.37%；此前中途ANTLR锁接近99%的快照不能概括整次运行。
- Hue final block累计111.82h、其中98.42%是selectgo；goroutine初始618、采样峰664、末尾645。累计等待含大量缓存/collector常驻 goroutine 的等待，不是111小时墙钟或死锁证明。

### 9.5 仅性能的优化顺序与验证

1. **P0：消除两处索引/蓝图的无效复制与重复扩容**。工作区已改：未命中保留原切片；命中只分配一次且不改已发布快照。2026-10-21T20:16:22+08:00 的 256 元素 bench：miss `0 B/op, 0 allocs/op`，hit 路径每次删除一次精确分配。尚未用 Hue 同输入复跑，不能把 38.95GB 直接换成墙钟收益。
2. **P0/P1：降低固定schema持久化的ORM反射/参数装箱**。先检查调用形状，再评估typed bulk writer、bounded chunk和prepared statement复用。保持事务/Barrier/flush时序；不靠关闭持久化或降低耐久性换速度。
3. **P1：降低live metadata对象数**。聚焦Range/Position、Value/Scope、OrderedMap等；用紧凑结构和延迟初始化来减少可达对象与分配。保留必要元数据，不简单清空跨unit引用。
4. **P1：补齐混合阶段的独立耗时后再调流水线**。单列AST预取、prehandler、SSA build、FlushCompileUnit、FlushInstructionSaver、release、GC等耗时，再决定是否使用有上限的下一批预取。不要直接扩大batch或提高GOGC掩盖问题。
5. **P2：类型dirty队列/模板索引继续收尾**。identity已经省掉大量snapshot/hash，下一步才是减少全表遍历；模板索引需用新版OFBiz同输入验证，Hue不构成Java模板性能验收。

本轮无产品源码修改、无新测试/benchmark、无新扫描。上述收益均区分已测热点和待验证方案；后续只有同输入、同参数、不同二进制的独立run才用于量化收益。

外部原理依据（本机时间核验基准 `2026-10-21T19:58:06+08:00`）：[Go官方GC指南](https://go.dev/doc/gc-guide)（allocation rate / live heap / CPU取舍），[SQLite官方prepared statement生命周期](https://sqlite.org/c3ref/stmt.html)（bind/step/reset复用）。搜索服务429后改为直接读取官方页；不以未核实的版本/配置建议下结论。

### 9.6 2026-10-22 Hue 两次运行（护栏停止，都不是完成样本）

核验时间 `2026-10-22T19:33:54+08:00`。输入都是
`/home/wlz/Target/irify-20261021/hue-release-4.11.0`，语言 python。命令形状相同：
`yak code-scan -t <hue> -l python --database <run>/ssadb.db --format irify --output <run>/report/hue --no-save-risk --debug <run> --log-level info`。
环境：`YAKIT_HOME`、`TMPDIR`、`GOTMPDIR` 指向各 run，`YAK_DIAGNOSTICS_LOG_LEVEL=trace`，
`GOWORK=off`，`GOCACHE=/mnt/data/cache/go-build`。没有改 `GOMAXPROCS`，没有放宽 3GiB 护栏。
datart 和 ofbiz 都没有启动。

| 运行 | 代码 | 二进制 sha256 | 结果 |
|---|---|---|---|
| `irify-20261022-1715/hue` 17:16:03–18:15:42 | `3468dc20cf` | `51d8bc55c015f606872cc132e9c09443a0bbc5fc69183c6d3e259151dab8fe96` | exit 2，wall 3578.91s，RSS 峰 13,122,972 KiB，最低可用 2,979,092 KiB，护栏。最后一条指令保存 batch 221，persisted 2,870,330，单批最慢 29.21s |
| `hue-rerun-20261022-1854/hue` 18:58:30–19:29:30 | `fc28d378bb` | `afaa6e651a95400889dfe16c663d7084b92f6dc2dfb407bd81d91b1d9fb7e4e2` | exit 2，wall 1859.9s，RSS 峰 9,684,804 KiB，最低可用 3,135,572 KiB，护栏。最后一条指令保存 batch 164，persisted 2,005,047，单批最慢 49.23s |

- 两次都是 `guard=MemAvailable<3GiB`、`fatal=false`，日志里没有 `database is locked` 和 panic。
  控制台最后都是「语义检测 (review) stage=67% overall=50%」。
  新二进制 `yak version --json`：`BuildTime` `2026-10-22 18:58:16 +0800`，`GitHash` `-`，
  `GoVersion` `go1.27.3-X:nodwarf5`，`Version` `dev`。代码身份以 git `fc28d378bb` 为准，不以 `GitHash=-` 为准。
- 已证实的差异：同输入、同护栏下，后一次 RSS 峰从 12.51GiB 降到 9.24GiB，
  墙钟从 3579s 降到 1860s。这只说明更早碰到护栏，不说明编译能跑完，也不能换算成加速倍数。
  指令保存的最慢一批从 29.21s 变成 49.23s（batch 159，records 7570，persisted 1,973,994）。
  中位数 3.56s 对 4.43s，没有变快。
- 已证实的剩余卡点：5 分钟外部栈里，主 goroutine 仍在
  `Save.Flush` ← `FlushInstructionSaver` ← `compileBatchCleanup.run` 上收包等待。
  19:18 的内置 debug2 则在 `buildCompileUnitPipeline` 的 channel receive。
  串行刷盘没有消失。
- 待验证：最后两分钟 RSS 只从 8555MiB 到 9209MiB，MemAvailable 却从 8381MiB 掉到 3062MiB。
  这段可用内存下降大于本进程 RSS 增量，当时没有抓住其他进程，不能把原因安到某个具体程序。
- 不能和 2026-10-21 的 1306s、exit 0 样本直接比加速比。那次 HEAD 记录是 `bcd03c0918`，
  二进制还带未提交修改，命令也不是这两次的 `code-scan -l python`。
- 产物：两次都有独立 DB、六类内置 profile 和 300s 外部快照。
  新跑 `ssadb.db` 2.4G，WAL 64M。这是被 SIGQUIT 打断的库，不能当完整 IR 计数。

## 10. 2A：Hue 全量 ≤20 分钟验收（2026-10-22 晚）

### 10.1 历史约5GiB下降的归因（已证/剩余边界）

核验基准时间：`2026-10-22T22:07:07+08:00`；后续记录 `22:36:42+08:00`。
本轮证据根 `/mnt/data/scan-outputs/hue-2a-20261022-2207/`。

| 对齐时刻（+08:00） | Hue RSS KiB | 同机 Coremail RSS KiB | MemAvailable KiB |
|---|---:|---:|---:|
| 19:27:31 | 8,759,840 | 9,226,936（19:27:29.588） | 8,606,956 |
| 19:29:29 | 9,430,072 | 14,165,252（19:29:29.634） | 3,135,572 |
| 增量 GiB | +0.639 | +4.710 | −5.218 |

- Coremail 是 PID `4141471`，`materialize --debug /mnt/data/scan-outputs/coremail-java-recheck-20261022-1854 /home/wlz/Target/coremail`。
  原始 `manifest.json` 显示 19:01:31.643526 启动；其 `memory.tsv` 每5秒记录 elapsed/RSS。
  Hue 的 `rss.csv` 每2秒记录绝对时间。按最近时间对齐，两端点误差分别 −1.412s / +0.634s。
  **无需重造历史 top5：另一个运行保留的同期独立采样已直接证明该进程增量。**
- 证据：`analysis/memory-window-aligned.csv`；原始文件保持不变。
  两进程RSS增量合计5.349GiB，与available降幅差约0.13GiB。RSS含共享映射、采样非严格同时、
  available还考虑内核/可回收页，所以不能把相加当作逐页守恒；历史其余差额仍无法精确分类。
- 结论：**主要是另一进程的resident memory增长，不是Hue约5GiB的隐藏span/mmap持有。**
  不据此推断Hue自己没有驻留成本，也不把机器竞争从验收失败里扣掉。
- 原理核验（同上时间基准）：[Linux proc官方文档](https://docs.kernel.org/filesystems/proc.html)
  定义 `VmRSS=RssAnon+RssFile+RssShmem`，resident文件映射已计入RSS；MemAvailable是考虑页缓存/水位的估计。
  [Go runtime MemStats源码](https://go.dev/src/runtime/mstats.go) 区分HeapIdle−HeapReleased（可归还但仍保留）
  与HeapInuse−HeapAlloc（碎片上界），不能只拿HeapSys−HeapAlloc等同于实际RSS或泄漏。
  已联网读取官方源文件；网页answer提取失败后用官方GitHub原始源码核验。

### 10.2 定位、RED→GREEN 与运行约束

- ISSUE-019：`TestRelationPersistSkipsSavedClosure` 证明新增叶子时重复拉入已落盘整图；
  `TestRelationPersistKeepsExplicitUpdate/owner-first-false` 证明owner的真实UPDATE被关系INSERT副本吞掉。
  `tests/red-relations/result.json` exit1，均是真实断言失败，不是编译错误。
  修复只对关系-only邻居跳过已保存节点；所有显式根先登记，UpdateExisting保留；两向关系不删。
- ISSUE-020：只读旧Hue DB发现 `amqp/connection.py` 的持久化 `end=26305`，源码恰为26305字符。
  `TestPersistedSourceRangeAtEOF` 空/ASCII/尾换行/Unicode四类都RED（exit1）；
  新增独立的源区间边界API允许精确EOF，不修改原字符位置API语义，EOF+1仍报错。
- ISSUE-021：`TestRuntimeStatsExposeRetainedHeap` 缺字段RED，`TestPprofMemoryEndpoint` 404 RED；
  增加只读轻量端点 `/debug/ssa/memory` 和runtime-stats字段，不强制GC，不改变任何GC策略。
  包级定向GREEN：ssa 10.052s、ssadb 8.414s、ssaapi 0.507s，日志与退出码均0。
- 首轮失败仍保留：`tests/regression/test.log` 中ssa包2分钟超时，栈在
  `TestExactlyOnce_ReinsertAfterPersistExactlyOnce` 的 `sqlite3_close_v2`；不能记成GREEN。
  同时段 `/proc/diskstats` 的sdc busy约100%、写await约769ms；5秒I/O采样本轮go test自身写168MB。
  后续还出现ssadb/ssaapi/Python包超时。主动停止自己剩余测试进程组，并记录stopped.json（不伪造wrapper退出码）。
  第二次`regression-prepared`先等构建writeback，9包通过；3包因准备条件仍不满足没有执行，整体exit1。
  第三次只对测试可执行文件fsync后exec原参数（不做global sync、不改源码/用例/DB参数），补齐3包exit0：
  ssaapi 45.327s、python/test 25.400s、ssaapi/test/python 20.088s。
  合并两组已通过日志完整覆盖12包：memedit、dbcache、ssa、ssadb、ssautil、ssaapi、
  python/parser、python2ssa、python/test、ssaapi/test/python、go2ssa、go2ssa/test。
  命令统一由`scripts/ssa-test.sh -count=1 -p=1 -timeout=2m`进入；包级Go报告时间包含exec准备，
  不能把这些数字当作纯测试逻辑CPU时间。
  `race-focused-final`同样参数加`-race -run '^Test(RelationPersist|PersistedSourceRangeAtEOF|RuntimeStatsExposeRetainedHeap|PprofMemoryEndpoint|Release)'`，
  ssa 19.700s、ssadb 4.974s、ssaapi 30.969s，exit0，0条DATA RACE。整条命令墙钟1048.715s主要含编译/链接，未提高测试超时。
  完整命令/退出码见`tests/{prepared-results,final-results}.json`，覆盖核对见`analysis/verification.json`。
- 本地依赖：用户22:30指令要求 `go.mod` 保持未提交的
  `replace github.com/yaklang/javajive => /home/wlz/Developer/work/javajive-coremail-fix`。
  `go list -m -json` 已确认；不等待远端，不修改2B源码。构建/运行记录2B HEAD、dirty状态与Go源指纹。
- 验收：exit0、collect/inspect/review/analyze全部succeeded、墙钟≤1200s、available≥3GiB。
  源码 `syntaxflow_scan/stage.go` 的实际四阶段是collect/inspect/review/analyze；编译包含在review，
  report输出和collector收尾计入CLI总墙钟，不能当第五阶段或从1200s预算中剔除。
  run的5秒 `memory.jsonl` 同时保留RSS/RssAnon/RssFile、smaps_rollup与文件映射、
  HeapAlloc/Sys/Idle/Inuse/Released、MemAvailable/MemTotal/Cached/Buffers/SReclaimable及其他进程RSS top5。
  保留原6类pprof和300秒外部快照；内存护栏独立于慢profile下载，采样不阻塞护栏。
  不调整GOGC/GOMEMLIMIT/并发/超时；不以缩短到护栏的墙钟作为加速。

### 10.3 完整运行记录

2026-10-22T23:35:08+08:00：回归、race、本地依赖构建已过。准备启动
`/mnt/data/scan-outputs/hue-2a-20261022-2207/hue-accept-01/`，使用§2.11二进制；
此行仅为启动前记录，不是成功或实际开始时间。实际命令/环境/HEAD/本地replace/input manifest
由该run的`launch.json`记录；结束后追加exit、分阶段耗时、总墙钟、RSS峰、最低available与≤1200s判定。

hue-accept-01（二进制 sha256 `1d6c07c860aa4e02ea6af1e8ac6ea0dd6863bdded697fe226f316ff78b2d7e49`，
启动时 HEAD `ac42dabb83`，仅 go.mod dirty）：
- 开始 2026-10-22T23:42:05.383091+08:00，PID 411152；结束 2026-10-23T00:08:07.808554+08:00。
- exit_code=-15（超过 1200 秒且 review 仍为 63% 后，对进程组发送 SIGTERM；不是护栏 SIGQUIT）。
- wall_seconds=1562.41，超过 1200。peak_rss_kib=9324296（8.89GiB），peak_vm_hwm 相同。
  min_available_kib=17583740（约 16.8GiB），guard=null。没有碰到 3GiB 护栏。
- fatal=true，因为控制台有 `database is locked`。four_stages_succeeded=false，stages=[]
  （review 未结束，没有四阶段 status=succeeded 行）。accepted=false。
- 进度：collect 23:42:33 完成；inspect 23:42:34–23:44:10；review 23:44:26 从 0% 开始，
  23:44:39 到 40%，00:04:02 仍是 63% / overall 49%。
- 23:48:36 后的指令 batch 29（4199 条）cost=4m5.5s，期间 Dirty 约 3.2GiB 在回写，
  本进程 write_bytes 几乎不增加。这是提交等待写回，不是隐藏 RSS。
- 结论：未通过。停止是为了修复 ISSUE-022 后重跑，不把 1562 秒或 8.89GiB 当成完成样本。

hue-accept-02（`8f39b98a9f` / 文档 `4fefa08065`，二进制
`/mnt/data/scan-outputs/hue-2a-20261022-2207/yak-nameflush`，sha256
`20271cb4dcd42b37e801b18cbc1716d136106407cb7b7d4c573e728f2cea87f9`，with debug_info, not stripped）：
- `result.json`：started 2026-10-23T00:41:07.943008+08:00，finished 2026-10-23T01:02:34.930218+08:00，
  PID 547186，exit_code=-15（超过 1200 秒后 SIGTERM；进程在不可中断等待里，随后 SIGKILL 才退出）。
  wall_seconds=1286.972。peak_rss_kib=12316516（11.75GiB）。min_available_kib=14098348（13.45GiB）。
  guard=null。fatal=false（没有 panic，也没有 database is locked）。four_stages_succeeded=false。
  within_1200_seconds=false。accepted=false。
- 名字池修复生效的直接证据：整段控制台 `database is locked` 为 0。accept-01 有 4 次。
- 停止前最后进度是 review 67% / overall 50%，指令已持久化约 2,561,180 条。
  这不是 3GiB 护栏，也不能写成通过。
- 01:00 的 30 秒 CPU（75.98s 样本）里 gcBgMarkWorker 累计 51%，python lazy build 约 22%。
  同时 heap inuse 5397MB：`ssa.init.func1` 610MB、`NewValue` 590MB、OrderedMap 261MB、
  源码 LoadFiles 200MB、NewBasicType 184MB、NewVersioned 183MB、rememberIdentity 174MB。
  GC 在扫这批活对象，不是名字池锁。20 分钟仍未达到。

### 10.4 昨天能跑完、今天跑不完：环境（盘），不是编译变慢

判定时间 2026-10-23T03:59+08:00。输入未变：31335 文件 / 431,272,579 字节，manifest sha256 `799ce626a0c3e9f6e1c631a8d95f0df3473bf5180bff465b82e5affeba58a66a`（本轮重算一致）。

同一份昨天二进制 `b4147248566c7ce4ab98d7f70226fd96626e0b0e83e3f6ff7ea086cdcf9dc07d`，今天把库放在 `/mnt/data`（sdc）重跑 `hue-oldbin-01`：
- 开始 2026-10-23T02:48:13.973786+08:00，PID 679854。为让出 NVMe 对照而在 1127s 停止（exit -15，不是护栏）。
- 停止时 review 67% / overall 50%，已持久化 1,813,161 条。t+900s 是 review 66%、persisted 1,564,605。
- 昨天同一二进制、库在 NVMe（`build/hue-run-20261021-1828`，`/` = nvme0n1p2）t+900s 是 review 85%、persisted 4,197,331，t+1200s 已写满 5,414,178 并 exit 0，墙钟 1306s。
- 本进程写入 12.8GiB / 1127s ≈ 11.6MB/s，sdc 直写带宽被占满。

今天的新代码（`yak-nameflush` sha256 `20271cb4…`）把库放在 NVMe（`/var/tmp`，证据仍在 `/mnt/data/.../hue-nvme-01`）：
- 开始 2026-10-23T03:07:24，863s 时 review 85%、persisted 4,632,086，与昨天 t+900s 的 85% / 4,197,331 同步。
- exit 2，因钟 865.172s，原因 `MemAvailable<3GiB`（available 2,996,164KiB）。本进程 RSS 峰 16.39GiB。昨天同一进度 RSS 曾到 18.86GiB 且 available 仍有 5.09GiB，所以这次护栏是并发进程把剩余内存占满，不是这份代码比昨天更费内存。该跑不算通过，也不算代码回归。
- 进程写入 46.4GiB，库文件 5.1GiB，放大约 9.3 倍。

辣盘：`dd oflag=direct` 256MiB，sdc 14.2MB/s（空间从 86% 降到 48% 之后仍是这个数）；4KiB dsync 894kB/s。NVMe 同项昨天量到的是 GB/s 级。accept-02 在 sdc 上持续写 18.6GiB / 1287s = 14.8MB/s。按这个速度，写满约 5.4M 行（约 7.3KB/行，约 39GB）要 2700s 以上，进不了 1800s，更进不了 1200s。

三个子问题：
1. 今天 256 万条不是编译产出变少。NVMe 上同一份新代码在 review 85% 已写 463 万条，和昨天同进度的 420 万条同量级。sdc 上的 47% 是跑被时间门截断，不是 IR 被裁掉。
2. 批次变碎是代码差异，但不是墙钟回归的原因。旧二进制即使在今天的 sdc 上，批次仍是昨天那种大批（oldbin-01：39 批，mean 46,366，p90 160,270，max 278,473）。新代码即使在 NVMe 上也是小批（nvme-01：303 批，mean 15,305，p90 30,494），因为 `fc28d378bb` 让 32MiB 字节预算真正生效、`6402afccfd` 取消了批次 x5/x10。小批并没有阻止 NVMe 跑出昨天的速度。
3. review “卡在 67%”是真慢，不是计数器冻住。约 90 秒从 0 到 99% 的是 inspect（代码检测），不是 review。review 占 overall 的 0.30–0.60，stage 67% 对应 overall 约 50%，表示编译仍在往前走。

排除：活堆今天并不比昨天大（accept-02 同时刻 inuse 5.4GiB，昨天 review 后段 7.5–8.3GiB）。把 cache 从 32MB 调到 256MB 再加大 wal_autocheckpoint，在 50 万行、10 棵索引的合成负载上只少写 13%（`analysis/pragma-scale.json`），不够把 2700s 拉进 1800s，所以没有改 SSA 默认 cache。

ISSUE-023（已证，修复提交 `7c75b66ff0`，Hue 重跑未结束）：编译插入要同时维护十几棵非唯一索引。同一插入只留 UNIQUE 时写入是全套二级索引的 1/2.25（`analysis/pragma_amp_bench.py` 后的索引对照，40 万行：full 446.8MiB / 22.35s，unique-only 198.4MiB / 12.8s）。编译开始摘下这些索引的 CREATE 语句，结束后按原 DDL 建回；UNIQUE 不动。RED 见 `tests/red-suspend-indexes.log`（未定义函数，编译失败），GREEN 见 `tests/green-suspend-indexes.log`（ssadb 0.460s exit 0）。

hue-idx-01（`7c75b66ff0`，二进制 sha256 `e136ed2bc6beeb8f337594897ab600ab90c7e5d0ffd456df3b384d35a27c04f9`，库在 sdc）：
- 开始 2026-10-23T03:59:11+08:00，PID 860998。exit_code=0。wall_seconds=2447.504（40.8 分钟），超过 1800，也超过 1200。未通过时间门。
- 四阶段全部 succeeded：collect 0 / inspect 99,335ms（595 规则，7306 风险）/ review 2,153,697ms（28 规则，42392 风险）/ analyze 81,851ms（348 规则，2270 风险）。
- 昨天成功样本是 inspect 7277、review 42392、analyze 2288。review 风险数相同，analyze 差 18，inspect 差 29。不是规则被跳过。
- peak_rss_kib=18,772,836（17.9GiB）。min_available_kib=6,111,592（5.83GiB）。guard=null。没有撞 3GiB 护栏。
- 04:01:37 摘下 33 个二级索引。04:37:17 用 3m35.96s 按原 DDL 建回。最终库 5666MiB。进程写入约 29.5GiB，比 NVMe 对照的 46.4GiB 少，但 sdc 仍把 review 拉到 2154s（昨天 NVMe 上 review 1033s）。
- 控制台有 1 次被接住的 panic：`lazy builder panic`，`avro/txipc.py` 的 try 语句在 `EmitErrorCatch` 空指针。调用栈在 Python 语法构建，不经过索引。进程继续，exit 仍是 0。昨天成功日志里的 “panic” 只是注释和名为 panic 的调用，没有这个空指针。这次不能写成全程无 panic。
- 结论：第一次在 sdc 上跑完且 exit 0，但 2447s 不合格。二级索引推迟把写入从约 7.3KB/行降到约 4.2KB/行，不够进 30 分钟。

hue-cache-01（`25a73c234c`，二进制 sha256 `e09011b66e1de590113b49757d992f9ee92e8bc06f899ee6b45bd7971b3cbc3f`，库在 sdc）：
- 开始 2026-10-23T04:46:08.646963+08:00，PID 937667。exit_code=0。wall_seconds=2127.281（35.5 分钟）。比 hue-idx-01 的 2447s 少 320s，仍超过 1800，也超过 1200。未通过。
- 四阶段 succeeded：collect 0 / inspect 102,769ms（595 规则，7294 风险）/ review 1,845,592ms（28 规则，42392 风险）/ analyze 91,967ms（348 规则，2265 风险）。review 风险数再次与昨天的 42392 相同。
- peak_rss_kib=19,029,216（18.15GiB）。min_available_kib=5,808,376（5.54GiB）。guard=null。fatal=false（没有 panic，没有 database is locked）。
- 04:48:13 摘下 33 个索引，05:18:50 用 4m40.3s 建回。进程写入 24.2GiB，最终库 5.6GiB，放大约 4.3 倍。256MB 缓存把墙钟从 2447s 降到 2127s，还差 327s 才到 30 分钟。
- 编译屏障合计只有 563s（flush_inst 376s、flush_aux 261s）。review 的 1846s 里，屏障之外主要是构建本身和最后 4m40s 的索引重建。

hue-wal-01（`344e198f28`，wal_autocheckpoint=0，二进制 sha256 `9982bbefaeb5a7df08cf76a934cf2d68e080e01fb9f6f417c5922003c6ea7df9`）：
- 开始 2026-10-23T05:29:58+08:00，PID 1020647。06:07 主动停止（exit -15），因为 review 100% 已经是 06:02（开跑后 32 分钟），索引重建又花了 3m47s，WAL 涨到 12.75GiB 且主库还没折叠。到这里已经慢于 hue-cache-01 的全程 2127s，后面的整库检查点只会更慢。
- 停止时指令已持久化 5,409,756 条。peak_rss_kib=19,086,456。min_available_kib=3,482,388（3.32GiB），guard 还没触发，但 coremail materialize 同时占了约 8GiB。fatal=false。
- 结论：完全关掉自动检查点不适合这个负载。编译中途要读刚写进去的 IR，巨大 WAL 让读变慢。已改回有上限的检查点间隔（100000 页，约 400MB），不是 0，也不是 hue-cache-01 的 20000 页。

hue-wal400-01（`ce0d001015`，wal_autocheckpoint=100000，二进制 sha256 `83e0274adf015aa4ed3b5dd8e79896bedd3400f79667a3cc2c76773770444ac9`，库在 sdc）：
- 开始 2026-10-23T06:13:31.139673+08:00，PID 1072754。结束 06:52:06。exit_code=0。wall_seconds=2314.857。四阶段 succeeded：collect 0 / inspect 97,250ms（595 规则，7231 风险）/ review 2,011,704ms（28 规则，42392 风险）/ analyze 128,165ms（348 规则，2265 风险）。review 风险数仍与昨天的 42392 相同。
- peak_rss_kib=19,320,844（18.4GiB）。min_available_kib=7,909,660（7.54GiB）。guard=null。fatal=false。
- 06:15:28 摘下 33 个索引，06:48:48 用 5m33.35s 建回，随后 wal_checkpoint(TRUNCATE) 91.8ms。最终库 5,942,710,272 字节（5.53GiB），WAL 在编译期间停在约 0.45GiB 以下，没有再涨到十几 GB。sqlite_sequence：ir_codes 5,425,314、ir_types 3,471,824、ir_indices_v1 2,313,418、ir_offsets 2,110,697。
- 未通过。2315s 比 hue-cache-01 的 2127s 更慢。这一跑后半有本仓库测试的链接器在写 sdc，不能单独归因成「400MB 检查点比 80MB 更差」。
- 已证明的慢点不在 Go 的蓝图扫描：06:31 的 30s CPU 只有 43.41s 样本（1.4 核），其中 gcDrain 累计 62%；同一时刻的保存 goroutine 堆在 `sqlite3_step` 的事务提交。索引重建期间（06:46）CPU 样本只有 30ms/30s，在等磁盘。db.log 里超过阈值的读：ir_codes 347 次合计 231.9s（均 668ms）、ir_offsets 186 次合计 118.4s（均 637ms）。EXPLAIN 确认这些读走 UNIQUE 索引，不是全表扫描；慢是磁盘队列，不是缺索引。
- 补正：hue-cache-01 文档里的「屏障合计 563s」是持续时间解析错误。按 Go 复合 duration 重算，该跑 barrier 合计 913.4s（flush_inst 524.4s、flush_aux 333.9s）。wal400-01 同口径是 973.2s（flush_inst 532.7s、flush_aux 385.4s）。写入本身就已经接近 15 分钟。

`d07ea5fe5e`（蓝图成员按指令 ID 替换）：针对更早一份 CPU 样本里 `replaceBlueprintFieldReference` 占 14.33% 的全表扫描。RED 是无关成员 GetId 次数 512≠0（`tests/blueprint-red/test.log`，exit 1）。GREEN：定向 6.658s、相关包全量（ssa 17.409s、ssadb 22.457s、ssautil 0.828s、ssaapi 32.636s、python/parser 7.983s、python2ssa 2.433s、python/test 36.906s、ssaapi/test/python 13.402s、go2ssa 1.439s、go2ssa/test 34.217s）、定向 -race 18.064s、yak 构建 36.384s，全部 exit 0，无 DATA RACE。二进制 `/mnt/data/scan-outputs/hue-2a-20261022-2207/yak-blueprint-index` sha256 `939e2ad2d0d217a335701d76a0e14ede4384bad28a89b2bc120fb9752aa26e97`。

hue-bp-01（代码 `d07ea5fe5e`，启动时 HEAD 是只改文档的 `5ba0b77c57`，flags 模式，库在 sdc）：
- 开始 2026-10-23T07:16:36.901831+08:00，PID 1191048。结束后 exit_code=0，wall_seconds=2509.952。四阶段 succeeded：collect 0 / inspect 95,201ms（595 规则，7226 风险）/ review 2,200,792ms（28 规则，42392 风险）/ analyze 107,095ms（348 规则，2264 风险）。review 风险数仍是 42392。
- peak_rss_kib=20,245,228（19.3GiB）。min_available_kib=6,669,672（6.36GiB）。guard=null。fatal=false。
- 07:18:32 摘下 33 个索引，07:54:59 用 5m25.26s 建回。指令写入 write_ops=5,425,087，unique_persisted=5,412,150，unchanged_skipped=0。几乎没有重复更新。
- 45 次编译屏障合计 flush_inst 594.5s、flush_aux 523.3s、总等待 1171s。这段等待已经是构建覆盖不掉的残差。
- 本进程写出 24.4GiB，sdc 在这段里多写了 21.28GiB，最终库 5.6GiB。放大约 3.8 倍。有效写速 8.7MB/s，低于同盘顺序直写 14MB/s。
- dbstat（页 4096）：ir_codes 表 1.90GiB（5,425,087 行），ir_types 624MiB（3,471,099 行），ir_offsets 357MiB，ir_indices 292MiB。唯一索引 ux_ir_codes 268MiB、ux_ir_offsets 223MiB、ux_ir_types 172MiB。二级索引合计约 1.67GiB，就是那 5m25s。
- ir_types 按 string 聚合：`string` 1,394,895、`number` 888,812、`any` 608,949、`[]any` 122,336、`null` 105,050、`boolean` 54,615。这 6 种占 3.47M 行里的 3.17M。不同 string 只有 81,891 种。行是重复的，但现有测试要求可变基本类型保持各自的 id（`TestTypeStringsSharedInMemoryAndDatabase`），不能直接并成一个对象。
- 未通过。2510s 比 hue-cache-01 的 2127s 慢 383s，比 hue-wal400-01 的 2315s 慢 195s。蓝图索引没有改变写入量。t+19min 已持久化 369 万条，同一时刻的 wal400 是 408 万条。
- 64KiB 页对 4KiB 页的同盘小插入（40 万行，数据能进页缓存）检查点都是 6.6s / 88MiB，没有差异。不改页大小。SQLite 文档：页大小必须是 512–65536 的 2 的幂，只在建库前生效（https://sqlite.org/pragma.html ，核对时间 2026-10-23T08:04+08:00）。wal_autocheckpoint 的单位是页（https://sqlite.org/c3ref/wal_autocheckpoint.html）。

### 10.5 2026-10-23T11:11 只读审计：落库时机、磁盘、剩余瓶颈

核对时间 2026-10-23T11:11:50+08:00。本节没有新扫描、压测或写库。脚本与原始表在 `/mnt/data/scan-outputs/hue-2a-20261022-2207/analysis/status-20261023-105956/`。耗时按最近整秒写成 `xxm xxs`，括号内保留日志原值。

落库不是整个项目编完再一次插入，也不是每个 unit 的函数体刚构建完就独立提交：

- unit 是 SCC。一个编译批次里多个 SCC 按依赖并行构建（`executeCompileUnitBatch`）。构建结束后，`compileBatchCleanup.run` 才对这一批的全部 unit key 调一次 `FlushCompileUnit`，然后 `FlushInstructionSaver` 和 `FlushAuxSavers`。这是批次屏障，不是逐 unit 屏障。
- 批内只有一个条件提前刷盘：非增量编译时，某个 unit 的 deferred 回调发现常驻指令超过 100000，就对该 unit 调 `FlushCompileUnit`（`ssa_compile_fs.go`）。
- `FlushCompileUnit` 走 `MarkDirtyAsync`，编译线程入队后返回。真正堵住编译线程的是随后的 saver / aux 屏障。SQLite 仍是单写者（https://sqlite.org/wal.html，本轮直连核对）。
- hue-bp-01：45 次编译屏障，屏障行的 units 合计 1514；保存侧 380 个 SQL 批次，平均 14276 条。进入 `f5_save_db` 时已持久化 5,074,609 / 5,412,150，剩余 337,541；最终保存 07:44:31–07:49:33，即 05m 02s。write_ops=5,425,087，unchanged_skipped=0。大多数记录只写一次，不是把 540 万行攒到结尾再插。
- 构建本身很短：同一日志里 pipeline cost 合计 00m 57s，prehandler 合计 00m 27s。墙钟在等落库，不在等语法构建。把屏障从“一批”改成“每个 unit”不会减少要写的字节；在单写者和慢盘上，更多小事务通常增加提交次数。

磁盘（只读，2026-10-23T11:07:19+08:00 的 `smartctl -x /dev/sdc`）：

- `/mnt/data` 是 `/dev/sdc`，型号 SSD HEORIADY 1TB，固态盘，不是机械盘。SATA 3.0，当前链路 6.0 Gb/s；写缓存开、读预读关；调度器 mq-deadline；逻辑/物理扇区 512。本次启动的内核日志没有 sdc 的 I/O error 或 EXT4-fs error。ata5/ata6 link down 是空口，sdc 在 ata3。
- SMART 总评 PASSED。设备不在 smartctl 7.5/5706 库里，属性名是猜测，不能把 ID 181 的 raw 48113863 当成 4800 万次编程失败。可信的是 Device Statistics：通电 1688 小时，逻辑扇区写入 34,384,002,049（约 16396 GiB / 16.01 TiB），写命令 309,516,823，平均约 56 KiB；不可纠正错误 0，接口 CRC 0，ICRC 0，耐久度已用 2%，保留空间归一值 99，重映射 0，温度 40°C。短自检在 1546 小时和 1640 小时完成且无错误。
- 已证明的是慢，不是 SMART 失败。同盘 `dd oflag=direct` 256MiB 是 14.2MB/s，4KiB dsync 是 894kB/s。正常 SATA SSD 的顺序写应远高于这个数；原因还没有拆到主控、固件或盘体。fstrim.timer 上次触发是 2026-10-19，下次是 2026-10-26，审计时没有在跑，不能把这次慢归给正在执行的 TRIM。
- hue-bp-01 的 sdc 计数器是整盘的，不只是扫描进程：41m 48s 写 21.28 GiB，8.69 MiB/s，写完成等待 62ms，忙碌 71%，加权队列 6.38。进程 `write_bytes` 22.76 GiB。三段：构建加屏障 25m 24s 写 14.37 GiB（均写 253 KiB，等待 170ms）；最终保存 04m 57s 写 2.47 GiB（均写 18 KiB，忙碌 93%，等待只有 11ms）；索引重建 05m 21s 写 3.35 GiB、读 4.42 GiB（等待 118ms）。最终保存是小写，不是顺序大写。
- 按已测的 14.2MB/s 顺序直写，21.28 GiB 也要 25m 34s，进不了 20m（20m 只能写约 16.6 GiB）。30m 上限约 25.0 GiB，当前写入量只有有效速度从 8.69 MiB/s 提到接近直写速度才有机会。所以先要压字节和把小写改成更接近顺序的写，不能靠再扫一次 CPU 热点。

剩余瓶颈（hue-bp-01，按墙钟；此前最好的完整跑仍是 hue-cache-01 的 35m 27s）：

1. 45 次批次屏障合计 19m 31s：flush_inst 09m 55s，flush_aux 08m 43s，release_ordinary 00m 44s。07:31 的 30s CPU 样本有 66.80s（223%），前面是 `runtime.step`、`spanClass.sizeclass`、`scanObjectsSmall`，不是蓝图扫描。同一刻 f5 入口 heapAlloc 10683MB、heapObjects 1.084 亿、numGC 1990。
2. 最终保存 05m 02s。07:45 的 30s CPU 只有 1.02s，其中 `runtime.cgocall` 占 0.53s。进程在等 SQLite，不是 Go 算法占满核。
3. 二级索引建回 05m 25s。07:50 的 30s CPU 只有 20ms，堆在 `database/sql` 读行和 `runtime.cgocall`。
4. 构建与预处理合计约 01m 24s，不是这次墙钟的主因。
5. ir_types 的 347 万行里有 317 万行是 6 种重复基本类型。现有测试要求可变基本类型保持各自 id，不能直接并成一个对象。

未过门。下一刀必须减少设备写入或把现有小写改得更接近已测的顺序速度；再做一次不改 SQLite 字节的 CPU 优化，不会把 41m 50s 拉进 30m。

### 10.6 空库编译摘下 ir_codes 身份索引（代码已提交，Hue 未验证）

2026-10-23T11:32+08:00，在本机 NVMe 的 `.db/order-bench` 上用 SQLite WAL、`synchronous=NORMAL`、`cache_size=-1024`、每 16384 行提交，插 20 万行：

- `code_id` 全局有序：WAL 29.8MiB，0.22s。
- 打乱顺序、每个提交内部再排序：WAL 47.7MiB。排序没有减少字节，因为每一批仍然撒在整个键空间上。
- 打乱顺序且保持唯一索引：WAL 48.6MiB，0.52s。
- 插入时不建唯一索引，结束后一次 `CREATE UNIQUE INDEX`：WAL 30.0MiB（插入 27.4 + 建索引 2.6），0.16s + 0.10s。

这是 WAL 字节，不是 sdc 墙钟。hue-bp-01 的 `code_id` 不按插入顺序增长（`id=1` 的 `code_id=893`，`id=5420000` 的 `code_id=3050478`），所以唯一索引在维护期间是随机写。

代码只在 `ir_codes` 为空时摘 `ux_ir_codes_program_code`。已有行的共享库不摘，避免其他程序失去 `code_id` 查找。插入成功并提交后，把 sqlite rowid 记在按 `code_id` 寻址的表里；编译期点查和批量读取走主键。编译结束、二级索引恢复之前把这条唯一索引建回。测试：`TestSuspendIrCodeIdentityIndexOnEmptyTable`、`TestSuspendIrCodeIdentityIndexKeepsExistingRows`。`ssadb` 整包 8.386s 通过；`TestFastPathFlushCompileUnitDoesNotDuplicateIrRows` 和 `TestInstructionCache_TTLReloadFromDB` 通过。还没有新的 Hue 结果，不能当过门。
