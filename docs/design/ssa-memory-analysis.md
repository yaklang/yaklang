# SSA 内存分析设计

## 结论

当前仓库已有可运行的 C 堆对象生命周期分析。它能查找泄漏、释放后使用、双重释放、空指针解引用，并提供函数内 may-points-to 与浅层释放摘要。

其他问题尚无统一分析接口。未初始化读、越界访问、释放后返回、所有权转移、引用计数错误都需要新增事件信息、语言前端支持和误报控制。

本设计分两步落地：先复用现有 SyntaxFlow 和 C 生命周期 API 建立可执行样例；再补充跨语言内存事件和函数摘要。未实现的类别必须标为待实现，不能用名称匹配冒充语义检测。

## 术语与现有 SSA 模型

仓库内搜索“蓝值”“绿值”“blue value”“green value”没有找到定义或代码用法。因此本设计不把“蓝值/绿值”当作已有 SSA 概念。

代码中可以确认的两层对象是：

- `common/yak/ssa/ssa.go:158` 的 `ssa.Value`。它同时提供指令、成员、类型、引用关系和 use-def 信息。
- `common/yak/ssaapi/values.go:54` 的 `ssaapi.Value`。它包装 SSA 值，并附加 SyntaxFlow 的前驱、锚点、查询状态和程序上下文。
- `common/yak/ssa/blue_print.go:69` 的 `ssa.Blueprint` 是类定义蓝图。它不是指针对象或运行时堆对象。
- `ssa.Make` 表示容器或切片构造，定义在 `common/yak/ssa/ssa.go:1316`。它保存切片 parent、low、high、step、Len、Cap，但不构成完整的逐元素内存模型。

后续文档与 API 统一使用“SSA 值”“指令”“抽象内存对象”“字段路径”。如果“蓝值/绿值”在需求中指其他特定概念，需要先给出定义和代码位置。

## 问题类别与 SSA 需求

| 问题 | 必需信息 | 当前能力与判定边界 | 误报控制 |
|---|---|---|---|
| 内存泄漏 | 分配点、释放点、对象别名、函数出口、返回逃逸、路径可达性、调用副作用 | `lifetime.FindMemLeaks` 跟踪已注册堆对象的路径状态。出口只要存在仍存活路径就报告。当前分配注册来自 C 前端，未知调用和容器所有权不完整。已注册 C 对象可作静态 may-leak 判定；跨库所有权仍不确定。 | 把返回对象视作逃逸；未知调用默认按摘要处理或降低置信度；只在可达出口报告；对条件释放保留 may-leak 说明。 |
| double free | 分配点、释放事件、别名集、控制流顺序、路径状态、调用摘要 | `FindUAFUses` 把二次释放作为 `KindDoubleFree`。`mergeStates` 合并路径状态。当前主要覆盖 C `free` 与浅层形参摘要。已知释放调用和别名上可作静态路径判定。 | 只有同一抽象对象在可达路径上先后释放才报告；过滤未知释放函数；分支合并维持 may 状态。 |
| use-after-free | 释放点、后续读写、指针别名、字段敏感性、路径可达性、跨函数摘要 | `FindUAFUses`、`checkUses`、`handleInst`、`handleCall` 跟踪释放后使用。`PointsTo`/`MayAlias` 提供函数内 may-alias。字段使用可从 member/object 关系读取，但没有统一字段路径对象。已注册 C 释放和使用可以近似判定。 | 仅把可达释放后的值使用作为候选；保持 may-alias，不把空 points-to 当作无别名证明；保留 `FreeCall` 作为报告证据。 |
| 未初始化读 | 声明与初始定义、每条控制流路径的赋值覆盖、字段默认值、语言默认初始化、闭包和调用写入 | SSA 有 `UndefinedValueValid`，由 `EmitValueOnlyDeclare` 产生。Java `VisitVariableDeclarator` 对无初始化声明生成该值；Go 有零值语义。当前没有跨语言 definite-assignment 查询，也没有区分局部变量、字段、零值和不可达定义的统一 API。可作启发式，不可把所有 Undefined 当漏洞。 | 仅当读点的到达定义仍为未初始化哨兵时报告；按语言区分默认值和编译期 definite-assignment；路径合并要求至少一条可达未初始化路径；排除仅声明未读取的变量。 |
| 越界读/写 | 索引读写点、基址、静态或符号长度、索引区间、分支约束、字段/切片长度、语言运行时边界检查 | Go `buildIndexExpression` 只生成索引值，`ReadMemberCallValue`/`CreateMemberCallVariable` 生成读写成员；`ssa.Make` 有 Len/Cap 与 slice 边界表达式，但没有统一数组 extent/索引区间分析。Java 数组访问也无统一范围证明。常量可判；符号索引只能近似。 | 区分静态常量越界与运行时检查；保留语言语义（Go/Java 越界通常触发异常）；只对同一对象的 extent 比较；未知长度不报告确定性越界。 |
| 释放后返回 | 释放事件、返回值来源/别名、路径顺序、调用边界、所有权约定 | `Return.Results` 保存返回值，UAF 的 use 检查可见返回指令，但结果没有单独分类。可复用生命周期路径状态实现 C 确定性子类；跨语言释放与借用规则需摘要。 | 仅报告返回值与已释放对象 may-alias 且释放先于 return 的可达路径；区分返回拥有所有权的分配对象与已释放对象；未知调用返回值降低置信度。 |
| 所有权转移（move） | move/borrow/clone/drop 事件、值路径、所有权状态、作用域结束、调用参数/返回约定 | SSA `Value` 的引用和 use-def 边不等同于语言所有权。当前无 Rust 前端，语言枚举与 builder 注册也没有 Rust；因此当前不能从 Rust 源码生成可分析 IR。C++ 分支也未注册。此类别暂不可判。 | 不从普通赋值推断 move；语言前端必须发出显式 transfer/borrow/drop 事件；借用检查结果需带来源位置和作用域证据。 |
| 引用计数错误 | retain/release 调用、计数区间、对象别名、初始计数、析构/释放点、跨过程及框架回调摘要 | 没有引用计数状态机或 retain/release 摘要。Java 对象生命周期不能直接等同引用计数；只有引入 Netty 等框架模型后才能判断其约定。当前不可普遍静态判定。 | 仅对已配置框架 API 和可信摘要建模；跟踪计数上下界而非假设精确值；忽略未知反射/异步回调路径或降低置信度；重复释放需与对象析构状态结合。 |

“释放后返回”作为 UAF 的可见子类单独分类。Rust 的 move/drop 和引用计数错误需要独立所有权/计数模型，不能由一般 use-def 链推导。

## 现有能力盘点

### SSA 值、指令与字段

- `ssa.Value` 暴露 `GetValues`、`GetUsers`、`GetReference`、`GetPointer` 和 member/object/key 接口，定义在 `common/yak/ssa/ssa.go:29-205`。
- `ssa.ParameterMember` 表示参数成员，定义在 `common/yak/ssa/ssa.go:1046`。
- `ssa.SideEffect` 表示副作用，定义在 `common/yak/ssa/ssa.go:1281`；`ssa.Return` 保存结果 ID，定义在 `common/yak/ssa/ssa.go:1301`。
- `ssa.Make` 保存容器与切片构造边界，但索引访问没有统一的 read/write 与 extent 事件。
- `ssaapi.Value.GetTopDefs` 和 `GetBottomUses` 分别做数据流回溯与前向使用分析，位于 `common/yak/ssaapi/exclusive_z_top_defs.go:17`、`common/yak/ssaapi/exclusive_z_bottom_use.go:10`。这两者适合编写规则，不维护生命周期状态。
- 字段值通过 `AddMember`、`GetMemberPairs`、`GetObject`、`GetKey` 表示。尚无跨过程、字段敏感的 points-to heap graph，也没有统一的 field-path 抽象。

### 生命周期、别名与跨过程

- `common/yak/ssa/lifetime/registry.go:29-77` 提供 `RegisterAlloc`、`RegisterKill`、`RegisterDeref`。分配点会写 `__HeapAlloc__` verbose name，以便数据库重载后识别。
- `common/yak/ssa/lifetime/pointsto.go:9-74` 提供 `PointsTo`、`PointsToRelated`、`MayAlias`、`AliasesOf`。这是函数内 CFG OUT 并集的 may-points-to，不是字段敏感、全程序精确别名分析。
- `common/yak/ssa/lifetime/uninitialized.go` 的 `FindUninitializedReads` 查找前端显式标记为 `UndefinedValueValid` 且有可达 use 的声明。它不推断被前端降为默认常量的变量。
- `common/yak/ssa/lifetime/summary.go:40` 的 `buildCalleeSummaries` 收集 `freeParams`、`freeDerefParams`、`derefParams`，并迭代传播，最多 16 轮。它不是一般化函数内存摘要。
- `common/yak/ssa/lifetime/uaf.go:173` 的 `FindUAFUses` 和 `FindUAFUsesRelated` 负责生命周期路径分析。`handleInst`、`handleCall` 分别处理指令和调用；`checkUses` 报告释放后使用。`mergeStates` 合并 UAF 状态。
- `common/yak/ssa/lifetime/leak.go:53` 的 `FindMemLeaks` 用 `mergeStatesMayAlive` 保留任一可达前驱上存活的状态，并排除返回逃逸对象。
- `common/yak/ssaapi/sf_cfg_reach.go` 有 `reachableOptions`、`resolveICFGCallee`、`icfgReturnSuccessors`，可做有限深度 ICFG 可达性；它没有携带对象状态或内存副作用摘要。

### 前端注册

- C 分配识别在 `common/yak/c2ssa/builder_express.go:117` 的 `emitHeapAllocFromArgs`，支持 malloc/calloc/realloc 等包装。
- `emitHeapPointer` 调用 `lifetime.RegisterAlloc`；`registerStarDeref` 调用 `RegisterDeref`；free 调用点在 `builder_express.go:1039-1047` 注册 `RegisterKill`。
- Java 局部变量处理在 `common/yak/java/java2ssa/visit_stmt_block_expr.go:1116`、`VisitVariableDeclarator`。无初始化变量由 `EmitValueOnlyDeclare` 表示。这里没有未初始化读分析。
- Go 索引和切片边界生成在 `common/yak/go2ssa/builder_express.go:412-438`。`buildIndexExpression` 只返回索引 SSA 值，未注册边界访问事件。
- 支持语言枚举在 `common/yak/ssaapi/ssaconfig/language.go`；builder 映射在 `common/yak/ssaapi/ssa_language_builder_creater.go`。当前都没有 Rust 或 C++。

### SyntaxFlow

- SyntaxFlow 能用 `#->`、`->`、`GetTopDefs`/`GetBottomUses` 表达值流，也可以调用注册的原生函数。
- 生命周期原生调用注册在 `common/yak/ssaapi/sf_native_call.go:1614-1620`，实现分别在 `sf_native_call_uaf.go`、`sf_native_call_lifetime_query.go`、`sf_native_call_lifetime_ext.go`。
- 当前可查询 `<uaf()>`、`<doubleFree()>`、`<heapAlloc()>`、`<freeCall()>`、`<derefSite()>`、`<memLeak()>`、`<pointsTo()>`、`<aliases()>`、`<npd()>`。
- `uaf` 原生函数注释明确限制为 C 的 malloc/calloc/realloc/free，过程内、简单拷贝别名与浅层释放形参摘要。不能把它描述成跨语言生命周期分析。
- 内置规则已有 C CWE-416、C CWE-401 和 Java CWE-772 资源管理规则。规则存在不代表 SSA 层有通用堆模型。

## 判定策略与置信度

| 类别 | 可静态判定 | 近似判定 | 暂不可判 |
|---|---|---|---|
| 泄漏 | 注册分配/释放、有限 CFG 内无逃逸的对象 | 条件释放、未知调用、浅层跨过程摘要 | 未建模 allocator、异步持有、跨语言所有权 |
| double free | 同一抽象对象在可达路径重复释放 | may-alias、复杂回调或间接调用 | 释放 API 未注册、反射/动态库行为未知 |
| UAF | 已注册对象经 CFG 路径释放后再次读取/释放 | points-to 并集、字段访问和调用摘要 | 无 allocator/free 模型的语言 |
| 未初始化读 | 语言前端明确标记未初始化且读点到达该定义 | 路径合并、字段默认值和闭包写入 | 当前缺少到达定义状态与语言初始化策略 |
| 越界 | 常量索引与已知固定长度冲突 | 符号区间、切片容量和条件约束 | 未知长度、指针算术和复杂别名 |
| 释放后返回 | 已知释放事件先于返回，且返回值 points-to 同对象 | may-alias 或跨函数返回摘要 | 未建模释放与返回约定 |
| move | 前端发出显式 move/drop/borrow 事件后可分析局部状态 | 库调用和跨函数转移摘要 | 当前 Rust/C++ 前端缺失，当前暂不可判 |
| 引用计数 | 配置框架 API 摘要并能闭合所有计数路径 | 回调、异步、别名与条件 release | 无框架摘要或计数逃逸时暂不可判 |

报告分级建议：

1. `确定`：对象身份明确，访问顺序在 CFG 上可达，语义由前端或 API 摘要确认。
2. `较高`：对象 may-alias 集合唯一，但存在少量未知调用或控制路径。
3. `提示`：区间、字段或调用边界有未知项；列出导致降级的依据。
4. 不支持语言或模型时不输出漏洞结论，报告“不支持/未分析”，避免把规则未命中误作安全。

## 落地方案

### 短期：SyntaxFlow 规则与最少 API 补强

1. 保留现有 C 生命周期 API 与规则，先把 C 的泄漏、UAF、double-free、NPD 正负例固定到 `common/yak/ssaapi/test/memory/c/`。
2. 对 C 的释放后返回，复用 `uaf()` 结果和 `ssa.Return` 类型在 SyntaxFlow 中标记子类。当前 `checkUses` 已将 Return 作为释放后使用点处理，不再维护第二套生命周期遍历。
3. 未初始化读增加有限查询：Java 等前端显式保留 `UndefinedValueValid` 且有可达 use 时，原生调用 `<uninitializedRead()>` 返回读指令。它不推断被前端降为默认常量的变量，也不求解路径上的赋值覆盖。
4. 未初始化和范围检查的其他场景先写独立研究样例。只有确认对应 SSA 表示能区分“未初始化到达读”和“已初始化读”、能保留数组长度后，才扩展原生函数。禁止用变量名、函数名或注释文本伪装语义命中。
5. `common/syntaxflow/sfbuildin/buildin/c/` 保持规则查询薄层。复杂路径状态留在 `common/yak/ssa/lifetime`，规则仅筛选范围、配置报告等级和证据。

### 中期：统一内存事件与函数摘要

将分析专用数据放在 `common/yak/ssa/lifetime/`，避免把漏洞策略直接塞入通用 `ssa.Value`。建议分阶段增加：

```go
type MemoryEventKind uint8
const (
    EventAlloc MemoryEventKind = iota
    EventFree
    EventRead
    EventWrite
    EventReturn
    EventTransfer
    EventRetain
    EventRelease
    EventIndexRead
    EventIndexWrite
)

type MemoryEvent struct {
    InstID int64
    Kind MemoryEventKind
    ObjectID int64
    FieldPath []int64
    IndexID int64
    ExtentID int64
    Confidence Confidence
}

type FunctionMemorySummary struct {
    FreedParams []int
    DerefParams []int
    ReturnAliases []int
    EscapedParams []int
    OwnershipEffects []OwnershipEffect
    RefCountEffects []RefCountEffect
}
```

建议接口和改动位置：

- `lifetime.RegisterMemoryEvent(inst, event)`：替代只记录 alloc/kill/deref 的零散扩展点。前端仍调用 `RegisterAlloc` 等薄包装，保持向后兼容。
- `lifetime.AnalyzeFunctionMemory(fn, opts) []Finding`：在现有 `FindUAFUses`、`FindMemLeaks` 之上复用 CFG 遍历和路径合并。
- `lifetime.BuildFunctionMemorySummaries(program)`：把当前只追踪 free/deref 的 `calleeSummaries` 扩展为返回别名、逃逸、move 与 retain/release 的参数效果。
- C 前端在 `builder_express.go` 发出 alloc/free/read/write 事件；Go 前端在 `buildIndexExpression` 和索引读写分支发出 index 事件；Java 前端在字段/数组访问与变量声明处发出读写/初始化事件。
- `ssa.Make` 可先补齐固定数组长度与切片长度/容量的稳定 getter。若数据库持久化不足，再更新 `ssa/database_marshal.go` 的序列化逻辑和 round-trip 测试。
- Rust/C++ 前端未合入前，不为它们编造事件。前端合入时再实现语言枚举、builder 注册、事件映射和语义回归。

跨过程摘要要记录“参数被释放/解引用/返回/逃逸/转移”“返回值别名参数”“引用计数净变化范围”。只有这些效果能从数据库恢复，扫描重载后才能维持一致结论。当前 registry 只对分配 verbose name 做了持久化标记，kill/deref 表仍是进程内状态，因此跨 DB 重载的一般化事件必须有明确持久化设计。

## 语言与测试边界

- C：前端和生命周期查询均已存在，可作为第一批语义正负例。
- Go：SSA 前端已存在；当前内存查询没有 Go allocator、slice/index bounds 或 Go 资源所有权模型。
- Java：SSA 前端已存在；当前生命周期原生查询没有 Java heap ownership 或引用计数模型。Java CWE-772 规则属于资源管理模式，不能等同 Java GC 内存泄漏。
- C++：本工作树没有语言枚举或 builder 注册。按任务要求只留占位目录，不引入 C++ 语法包。
- Rust：没有语言枚举、builder 注册或 Rust SSA 包。保留 move/drop 语义样例供前端分支合并后启用；当前不能跑 Rust SSA 正负断言。

## 外部语义核验

核验时间：2026-11-18 19:18:24 +08:00。Rust 官方 E0382 错误文档与 `std::mem::drop` 文档可读取。Go 官方仓库中的语言规范副本可读取。Oracle Java 规范页的网络请求失败，未据此断言 Java 规范细节。

- [Rust E0382](https://doc.rust-lang.org/error_codes/E0382.html)
- [Rust std::mem::drop](https://doc.rust-lang.org/std/mem/fn.drop.html)
- [Go 语言规范](https://go.dev/ref/spec)；本次直接请求受网络限制，交叉核对了 [Go 官方仓库的规范源文件](https://github.com/golang/go/blob/master/doc/go_spec.html)。
- [Java 语言规范第 15 章](https://docs.oracle.com/javase/specs/jls/se21/html/jls-15.html) 与[第 16 章](https://docs.oracle.com/javase/specs/jls/se21/html/jls-16.html)本次未能读取，涉及规范的断言留待复核。
- [Netty ReferenceCounted 约定](https://github.com/netty/netty/blob/4.1/common/src/main/java/io/netty/util/ReferenceCounted.java)：引用计数从 1 开始，retain 增加计数，release 减少计数。此约定只适用于对应 API，不外推到所有 Java 对象。

## 风险与待办

1. 当前内存生命周期模型对 C 专用，不能作为 Go/Java/Rust/C++ 已支持的声明。
2. may-points-to 使用函数内 OUT 并集；精度、字段敏感和跨函数传播不足以支持复杂项目的确定性告警。
3. 未初始化读已增加有限的 SSA 查询：`UndefinedValueValid` 声明若在可达指令中被使用就返回读点。它不涵盖被前端降为默认常量的 C/Go 变量，也不做路径上的赋值覆盖求解。其他范围检查、move、引用计数仍缺统一事件模型。
4. Rust/C++ 前端缺失会阻止对应样例进入现有 SSA/SyntaxFlow 测试流程。
5. Oracle Java 规范页未核验；实现 Java 语义规则前需重试权威规范访问。
6. 注册表中 kill/deref 事件当前不具备通用数据库持久化，跨数据库重载需补专项测试。
