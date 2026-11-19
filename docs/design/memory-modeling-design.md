# SSA 内存建模设计

## 结论

采用“对象 + 投影 + 内存 SSA”三层模型：

1. **对象层**：每个分配点、栈槽、全局符号是一个 `MemoryObject`，带 kind、大小、类型和逃逸级别。
2. **投影层**：字段和数组统一表示为 `Place{Base, Projections}`；投影是 `Deref`、`Field`、`Index`、`Subslice`、`Unknown`。
3. **内存状态层**：每个函数有一条内存版本链 `MemoryDef / MemoryUse / MemoryPhi`，按 `MemoryLocation`（对象 + 投影路径）索引。

LowIR 的 `load/store` 先解析成 `Place`，再生成内存 SSA；反编译回写时按 `Place` 还原 `p->f`、`a[i]`、`m[i][j]`。短期只加查询和规则，不改核心 IR；中期在 SSA 层落地内存 SSA；长期补跨过程摘要。

调研依据见 [memory-modeling-survey.md](memory-modeling-survey.md)。

## 1. 目标与现有模型

### 1.1 目标

C/C++/Rust 的裸指针、字段偏移、指针算术、数组下标、堆生命周期要落在同一套表示上；Go/Java 复用同一套对象与投影，不另建模型。两条反编译分支（`feature/reify/binary-ssa-syntaxflow`、`feature/reify/struct-recover`）共用该模型。

### 1.2 现有 SSA 结构

- `ssa.Value` 是值接口（`common/yak/ssa/ssa.go:158`），`ssa.Instruction` 在 `ssa.go:29`，`ssa.User` 在 `ssa.go:202`。
- `ssa.Make` 表示对象/切片/映射的构造（`ssa.go:1316`，构造器 `NewMake` 在 `common/yak/ssa/instruction.go:8`）。`ssa.Make` 有 `Len`、`Cap`、`low/high/step`、`parentI`，但没有元素类型和维度。
- 字段读写是“成员变量”：`BuildObjectAddFieldBuild`（`common/yak/ssa/object.go:19`）用 `CreateMemberCallVariable`（`common/yak/ssa/member_call_api.go:307`）为每个键建变量；`ssa.ParameterMember`（`ssa.go:1046`）记录对象与键。
- `ssa.ObjectType`（`common/yak/ssa/type.go:1086`）有 `Len`、`Keys`、`KeyTypes`、`FieldTypes`，支持 `AddField`；Go 数组字面量在 `buildArrayTypeLiteral` 中被降成 `NewSliceType`，长度被丢弃。
- 未初始化标记是 `ssa.Undefined`（`ssa.go:1190`）与 `UndefinedValueValid`（`ssa.go:1180`）；`EmitValueOnlyDeclare` 在 `common/yak/ssa/InstructionEmit.go:472` 设置该标记。
- `ssaapi.Value` 包装层提供 `GetTopDefs`（`common/yak/ssaapi/exclusive_z_top_defs.go:17`）、`GetBottomUses`（`exclusive_z_bottom_use.go:10`）、`IsMember/GetObject/GetKey`（`values.go:943-963`）。
- 生命周期引擎在 `common/yak/ssa/lifetime/`：`registry.go` 的 `RegisterAlloc/RegisterKill/RegisterDeref`，`pointsto.go` 的 `PointsTo/MayAlias`，`summary.go` 的 `buildCalleeSummaries`，`uaf.go` 的 `FindUAFUses`，`leak.go` 的 `FindMemLeaks`。
- LowIR 到 SSA 的转换在 `common/yak/reify/core/lowir2ssa/lowir2ssa.go`：`emitLoad`（1215 行）、`emitStore`（1257 行）、`memoryName`（1390 行）、`memoryVariable`（1405 行）。内存槽用地址值的 `valueKey` 命名，`load` 返回当前变量值或 `load:unknown` 标记。
- 反编译回写在 `common/yak/reify/core/ssa2source`：`Render`（`ssa2source.go:33`）遍历函数与指令；struct-recover 分支的 C 渲染是 `csource.RenderSSA`（`ssa2source/render.go:15`），模型是 `StructDef{Name,Size,Union,Offset,Fields}`、`Local{Name,Type,Base,Offset,...}`、`Field`（`csource/model.go:59`），字段表由 `ssaEmitter.structFields`（`csource/emit_ssa.go:2096`）提供。

### 1.3 差距

| 编号 | 差距 | 影响 |
| --- | --- | --- |
| G1 | 没有内存版本链 | 无法回答写是否覆盖读；GVN/死存储/重排无依据 |
| G2 | 字段是扁平成员变量 | 无法表达字段偏移、类型、部分写；别名只能靠变量名 |
| G3 | 数组长度在 Go 前端被丢弃 | 越界不可判定；多维数组退化为切片 |
| G4 | LowIR 内存槽按地址值键控 | 同一对象的字段访问被拆成多个 `mem_N`；`p+i` 只是加法 |
| G5 | 未知调用没有内存效果 | 调用后仍认为旧内存有效；漏报 UAF/泄漏 |
| G6 | 跨过程只有释放参数摘要 | 指针传入被调函数释放、字段写入、逃逸都不完整 |
| G7 | 没有移动/丢弃事件 | Rust move/drop、C++ 析构无法表达 |
| G8 | 没有对象/SROA 信息 | 结构体无法拆成标量，回写只能猜 |
| G9 | 没有初始化状态 | 未初始化读不可判定；store-before-load 只能靠变量是否有值 |

## 2. 统一内存模型

### 2.1 对象层

新增包 `common/yak/ssa/memory`，文件 `object.go`：

```go
type ObjectKind uint8

const (
    ObjectHeap ObjectKind = iota
    ObjectStack
    ObjectGlobal
    ObjectParam
    ObjectUnknown
)

type EscapeLevel uint8

const (
    EscapeNone EscapeLevel = iota
    EscapeArg
    EscapeGlobal
)

type MemoryObject struct {
    ID        int64      // 分配点 value id；全局用符号 id
    Kind      ObjectKind
    Type      ssa.Type
    Size      int64      // 未知为 0
    Alloc     ssa.Value  // malloc/new/alloca/global 定义
    Func      *ssa.Function
    Escape    EscapeLevel
    Fields    map[int64]FieldInfo // offset -> field
}
```

- 堆对象在 `RegisterAlloc` 时创建；栈对象由 `alloca`/栈槽创建；全局对象按符号创建。
- `Size` 来自分配参数（`malloc(n)` 的常量）、DWARF、或类型大小；未知记 0，后续边界判定返回“未知”。
- `Escape` 由 `escape.go` 的 `AnalyzeEscape` 计算：返回值、存入全局、传给未知调用都提升级别。

### 2.2 投影层

`common/yak/ssa/memory/place.go`：

```go
type ProjectionKind uint8

const (
    ProjectionDeref ProjectionKind = iota
    ProjectionField
    ProjectionIndex
    ProjectionSubslice
    ProjectionUnknown
)

type Projection struct {
    Kind     ProjectionKind
    Offset   int64       // Field
    Size     int64       // Field/Index 元素宽度
    Type     ssa.Type    // Field/Index 元素类型
    Name     string      // Field 名称（来自 DWARF/结构体恢复）
    Index    ssa.Value   // Index 下标
    Count    ssa.Value   // Index 上界；nil 表示未知
    Stride   int64       // Index 步长
}

type Place struct {
    Base        ssa.Value
    Projections []Projection
}
```

- `Place.String()` 生成稳定键：`obj:<id>/f:0x10:4/i:<index-id>`。
- `Place.Canonical()` 合并相邻常量 `Field`，把 `Index(const)` 折算成 `Field`，用于去重。
- `Place.Location()` 返回 `MemoryLocation{Object int64, Path []Projection}`；对象 id 由 `ObjectOf(base)` 解析。

字段命名的来源优先级：DWARF/struct-recover 的 `StructDef` > 语言前端类型（`ObjectType.Keys`）> `field_<offset>`。

### 2.3 内存状态层

`common/yak/ssa/memory/state.go`：

```go
type AccessKind uint8

const (
    AccessLoad AccessKind = iota
    AccessStore
    AccessAlloc
    AccessFree
    AccessCall
    AccessUnknown
)

type MemoryState struct {
    ID     int64
    Func   *ssa.Function
    Entry  bool // liveOnEntry
}

type MemoryDef struct {
    State    *MemoryState
    Location MemoryLocation
    Kind     AccessKind
    Value    ssa.Value // store 的值；alloc/free 的对象
    Origin   ssa.Instruction
}

type MemoryUse struct {
    State    *MemoryState
    Location MemoryLocation
    Origin   ssa.Instruction
}

type MemoryPhi struct {
    State *MemoryState
    Preds []*MemoryState
    Block *ssa.BasicBlock
}
```

规则：

- 每个函数有 `liveOnEntry`，支配所有访问。
- `store` 产生 `MemoryDef`；精确字段写只定义该 `MemoryLocation`，未知偏移写定义 `Path{Unknown}`。
- `load` 产生 `MemoryUse`。
- 未知调用产生“所有逃逸对象的 `Path{Unknown}` may-def”。
- 汇合点按前驱插入 `MemoryPhi`。
- 查询接口：`ClobberingDef(state, location) *MemoryDef`、`UsesOf(state, location) []*MemoryUse`，按需遍历，不建全图。

与 LLVM MemorySSA 的差异：LLVM 是单分区 + walker + AA；本设计按 `MemoryLocation` 分区，字段敏感是内建能力，`Unknown` 投影承担 may-def。代价是位置键需要稳定，跨函数要摘要。

### 2.4 堆/栈/全局

| 来源 | ObjectKind | 分配点 | 生命周期 |
| --- | --- | --- | --- |
| `malloc/calloc/realloc/new` | Heap | 调用指令 | `free/delete` 或泄漏 |
| `alloca`/栈槽/局部对象 | Stack | 函数入口或 `alloca` | 函数返回 |
| 全局符号/`.data/.bss` | Global | 符号 | 程序生命周期 |
| 形式参数 | Param | `ssa.Parameter` | 调用者决定 |

释放事件 `MemoryFree` 记录对象、释放调用和调用点；`free` 后的 `MemoryUse` 即 UAF 候选。

### 2.5 字段敏感

- 字段写只定义 `Field(offset,size,type)` 对应的位置。
- 结构体整体写定义 `Path{Unknown}`，覆盖所有字段。
- 字段读查 `ClobberingDef`；若最近定义是 `Unknown` 路径，返回“可能来自任意字段”，供误报控制使用。
- 字段偏移来自 DWARF（`common/yak/reify/core/dwarf.go` 的 `DwarfFromSections`）或 struct-recover 的 `StructDef`；没有类型时用常量偏移建 `Field`，名称留空。

### 2.6 数组索引抽象

- `Index{Index, Count, ElemSize, Stride}`。`Count` 来自 `ObjectType.Len`、`Make.Len`、分配大小/元素宽度、DWARF 数组上界。
- 常量下标：`Index(const)` 规范化为 `Field(index*ElemSize, ElemSize)`，便于字段/元素统一。
- 变量下标：保留 `Index`，边界判定需要 `Count` 与路径条件。
- 多维数组：嵌套 `Index`，或 `Subslice` 后接 `Index`；`Stride` 保留行宽。
- `Count == nil` 时边界结论是“未知”，不得报越界。

### 2.7 指针指向集与逃逸

- `PointsToSet(obj)` 是 may 集合；来源：分配点、`&x`、参数、全局、phi、调用返回值。
- `MayAlias(a, b Place)`：对象不同且都不是 `Unknown` → false；对象相同且投影可证明不相交（不同常量字段且无 `Unknown`）→ false；否则 true。
- 逃逸格：`EscapeNone < EscapeArg < EscapeGlobal`；返回值、存入全局、传给未知调用按格提升。
- 函数内用包含式（Andersen 风格）求解；跨函数先用参数/返回值摘要，后续再做全程序。

## 3. LowIR 到 SSA 的映射

### 3.1 现状

`lowir2ssa.emitLoad` 用 `valueKey(defs, addressID)` 生成 `mem_N`，`emitStore` 把值赋给同名变量；`p->f` 是 `add p, 0x10` 后再 `load`，两个字段共享不了对象，`p+i` 只是普通加法。`core.Instruction.Effects` 已有 `read_memory/write_memory/volatile/atomic/unknown`，但没有进入 SSA 语义。

### 3.2 映射表

| LowIR | 识别规则 | SSA 结果 |
| --- | --- | --- |
| `load addr` | `addr` 解析成 `Place` | `MemoryLoad{Place, State}`，结果类型取 `Results[0].Type` |
| `store addr, value` | 同上 | `MemoryStore{Place, State, value}` |
| `call @malloc/@calloc/@realloc/@new` | 符号名 + 大小参数 | `MemoryAlloc{Object, Size}`，并 `RegisterAlloc` |
| `call @free/@delete` | 符号名 + 指针参数 | `MemoryFree{Object}`，并 `RegisterKill` |
| `add base, const` | `base` 是指针，常量匹配字段偏移 | `Place{Base, Field(offset,size,type)}` |
| `add base, const` | 常量是元素宽度倍数 | `Place{Base, Index(const/elemSize)}` |
| `add base, index` | 有 `mul index, elemSize` 或已知元素宽度 | `Place{Base, Index(index)}` |
| `mul index, const` | 作为地址链的一部分 | 折叠进 `Index.ElemSize` |
| `intrinsic @x86...` | 无内存语义 | 保持 opaque，不产生内存事件 |
| `call @unknown` | `EffectCall` | `MemoryDef{Path{Unknown}}` 覆盖逃逸对象 |

### 3.3 地址解析

新增 `common/yak/reify/core/lowir2ssa/place.go`：

```go
func (c *converter) placeOf(valueID core.ValueID, depth int) (memory.Place, bool)
func (c *converter) projectionOfAdd(base memory.Place, offset int64, typ core.ValueType) memory.Projection
func (c *converter) elementSizeOf(typ core.ValueType) int64
```

- `placeOf` 递归解析 `add/sub/mul/constant/copy/phi`；遇到未知定义返回 `ProjectionUnknown`。
- `projectionOfAdd`：若 `base.Type` 是结构体指针且偏移匹配字段表 → `Field`；若基址是数组/切片 → `Index`；否则 `Field(offset, unknown)`。
- 字段表由 `lowir2ssa.Options` 新增 `Structs map[int64]memory.StructLayout` 注入，来源是 DWARF 或 struct-recover。

### 3.4 具体改动点

- `common/yak/reify/core/lowir2ssa/lowir2ssa.go`：`convertInstruction` 的 `OpLoad/OpStore` 分支改调 `emitMemoryLoad/emitMemoryStore`；保留旧 `emitLoad/emitStore` 作为无 Place 时的回退。
- `common/yak/reify/core/lowir2ssa/lowir2ssa.go:1390 memoryName` 与 `:1405 memoryVariable` 由 `placeKey` 取代；旧键只用于兼容。
- `common/yak/ssa/InstructionEmit.go`：新增 `EmitMemoryLoad`、`EmitMemoryStore`、`EmitMemoryAlloc`、`EmitMemoryFree`，内部调用 `memory.NewDef/NewUse` 并挂到当前函数。
- `common/yak/ssa/ssa.go`：新增 `MemoryLoad`、`MemoryStore` 指令类型，或复用 `SideEffect` 加 `MemoryAccess` 注解；推荐新增类型，避免 `SideEffect` 语义膨胀。
- `common/yak/ssa/memory/state.go`：`NewFunctionState(fn)` 初始化 `liveOnEntry`；`FunctionBuilder` 持有 `*memory.FunctionState`。

## 4. 从 SSA 恢复到高级语言

### 4.1 渲染规则

| Place 形态 | C 渲染 |
| --- | --- |
| `Base` + `Field(offset,name,type)` | `base->name`（指针）或 `base.name`（值） |
| `Base` + `Field(offset)` 无名 | `*(T*)((char*)base + 0x10)` |
| `Base` + `Index(const)` | `base[i]` |
| `Base` + `Index(var)` | `base[i]`，`i` 为表达式 |
| 嵌套 `Index` | `base[i][j]` |
| `Subslice` + `Index` | `&base[i]` 或 `base[i]` |
| `Deref` | `*p` |
| `Unknown` | 保留地址表达式，加注释 |

### 4.2 与 struct-recover 的 C 渲染对接

struct-recover 分支已有：

- `csource.RenderSSA(ctx, program, artifact, machine)`（`ssa2source/render.go:15`）。
- `StructDef{Name,Size,Union,Offset,Fields}`、`Field`、`Local`（`csource/model.go:59`）。
- `ssaEmitter.structDef`（`csource/emit_ssa.go:262`）输出结构体定义；`ssaEmitter.structFields`（`:2096`）按类型取字段表。

本设计新增 `memory.StructLayout` 与 `memory.FieldInfo`，并在渲染前把 `MemoryObject.Fields` 注入 `ssaEmitter`：

```go
// common/yak/ssa/memory/layout.go
type FieldInfo struct {
    Offset int64
    Size   int64
    Type   ssa.Type
    Name   string
}
type StructLayout struct {
    Name   string
    Size   int64
    Fields []FieldInfo
}
func LayoutFromStructDef(def *csource.StructDef) StructLayout
```

接线方式：

1. `csource.RenderSSA` 先调用 `memory.RecoverPlaces(program)`，得到每条 `MemoryLoad/Store` 的 `Place`。
2. `ssaEmitter` 把 `Place` 交给 `renderPlace`：有 `Field.Name` 且 `StructDef` 命中 → `p->name`；否则回退 `*(T*)((char*)p+off)`。
3. `structDef` 只输出被引用到的结构体；`structFields` 按 `Offset` 查 `FieldInfo`。
4. 没有 DWARF 时，`LayoutFromStructDef` 返回空，渲染保持现有“地址 + 偏移”形式，不伪造字段名。

### 4.3 指针算术的还原

- `p + i` 且 `i` 是 `Index` → `&p[i]` 或 `p + i`，取决于上下文是否取地址。
- `p + 0x10` 且命中字段 → `p->f`；不命中 → `(char*)p + 0x10`。
- 常量折叠后的 `p + 4` 若等于 `p[1]` → 优先渲染 `p[1]`，并在注释保留字节偏移。

## 5. 跨语言

| 语言 | 对象来源 | 字段 | 数组 | 生命周期 |
| --- | --- | --- | --- | --- |
| C | malloc/calloc/realloc，栈槽，全局 | 结构体偏移 + DWARF | 指针 + 下标/步长 | free，返回逃逸 |
| C++ | new/delete，构造/析构 | 继承偏移 + vtable | 同上 | 析构、RAII |
| Rust | Box/Vec，栈槽 | 字段投影 | 切片/数组 | move/drop，借用 |
| Go | make/new，逃逸分析 | 结构体字段 | slice（len/cap） | GC，无显式 free |
| Java | new，字段/数组 | 字段 | 数组（length） | GC，引用计数 API 例外 |

- Go：`Make.Len/Cap` 进入 `Index.Count`；`ObjectType.Len` 保留数组长度（修复 `buildArrayTypeLiteral` 丢弃长度）。
- Java：字段用 `ObjectType.Keys`；数组用 `Index`；`ReferenceCounted.retain/release` 作为 API 摘要，不建通用引用计数模型。
- Rust：`Place` 与 MIR 的 `Place/ProjectionElem` 对齐；`move/drop` 作为 `MemoryEvent`，由前端或规则注入。

## 6. 分阶段落地

### 6.1 短期（不改核心 IR）

1. 新增只读查询包 `common/yak/ssa/memory/query.go`：`PlaceOfValue`、`FieldOfMember`、`IndexChain`，从现有 `ParameterMember`/`Make`/`BinOp` 推导 Place。
2. `ssaapi` 原生查询：`<memoryPlace()>`、`<fieldOffset()>`、`<indexValue()>`，注册在 `common/yak/ssaapi/sf_native_call.go`，实现放 `sf_native_call_memory.go`。
3. LowIR 测试集用结构断言：调用名、常量偏移、`add/mul` 链、`mem_N` 变量；语义类标 `TODO(模型)`。
4. 不做：内存 SSA、跨过程摘要、自动越界判定。

### 6.2 中期（SSA 层）

1. 新建 `common/yak/ssa/memory/`：`object.go`、`place.go`、`state.go`、`layout.go`、`escape.go`。
2. `ssa.FunctionBuilder` 增加 `Memory *memory.FunctionState`；`EmitMemoryLoad/Store/Alloc/Free` 在 `InstructionEmit.go`。
3. `lowir2ssa` 改用 `placeOf`/`placeKey`；`Options.Structs` 注入布局。
4. `ssa2source/csource` 的 `renderPlace` 消费 `Place`；`structFields` 接 `StructLayout`。
5. `lifetime` 的 `RegisterAlloc/RegisterKill/RegisterDeref` 改为写 `MemoryObject`/`MemoryFree`，旧 API 保留兼容。

### 6.3 长期（跨过程）

1. `memory/summary.go`：`FunctionMemorySummary{ParamPointsTo, ParamEscape, FreeParams, FieldWrites, Returns}`；`BuildMemorySummaries(program)` 迭代到不动点（上限 16 轮，与现有 `buildCalleeSummaries` 一致）。
2. 调用点把实参 Place 与摘要合并；未知调用按 `Path{Unknown}` 传播。
3. 数据库持久化：`MemoryEvent` 以 verbose name 或独立表保存；重载后重建 `MemoryObject`。
4. 越界/未初始化：结合 `Index.Count`、路径条件和 `UndefinedValueValid` 给出“确定/可能/未知”三级结论。

## 7. 具体接口与文件

| 文件 | 新增/修改 | 作用 |
| --- | --- | --- |
| `common/yak/ssa/memory/object.go` | 新增 `MemoryObject`、`ObjectKind`、`EscapeLevel` | 对象层 |
| `common/yak/ssa/memory/place.go` | 新增 `Place`、`Projection`、`Place.Canonical` | 投影层 |
| `common/yak/ssa/memory/state.go` | 新增 `MemoryState/Def/Use/Phi`、`ClobberingDef` | 内存 SSA |
| `common/yak/ssa/memory/layout.go` | 新增 `StructLayout`、`FieldInfo`、`LayoutFromStructDef` | 字段表 |
| `common/yak/ssa/memory/escape.go` | 新增 `AnalyzeEscape` | 逃逸 |
| `common/yak/ssa/memory/query.go` | 新增 `PlaceOfValue`、`FieldOfMember`、`IndexChain` | 短期只读查询 |
| `common/yak/ssa/memory/summary.go` | 新增 `FunctionMemorySummary`、`BuildMemorySummaries` | 跨过程 |
| `common/yak/ssa/InstructionEmit.go` | 新增 `EmitMemoryLoad/Store/Alloc/Free` | builder |
| `common/yak/ssa/ssa.go` | 新增 `MemoryLoad/MemoryStore` 指令类型 | IR |
| `common/yak/reify/core/lowir2ssa/place.go` | 新增 `placeOf`、`projectionOfAdd`、`elementSizeOf` | 地址解析 |
| `common/yak/reify/core/lowir2ssa/lowir2ssa.go` | 修改 `emitLoad/emitStore`、`memoryName/memoryVariable` | 映射 |
| `common/yak/ssaapi/sf_native_call_memory.go` | 新增 `memoryPlace/fieldOffset/indexValue` | 查询 |
| `common/yak/reify/core/ssa2source/csource/emit_ssa.go` | 新增 `renderPlace`，修改 `structFields` | 回写 |
| `common/yak/ssa/lifetime/registry.go` | 改为写 `MemoryObject/Free` | 复用 |

## 8. 决策与权衡

- **不直接照搬 LLVM 单分区**：反编译侧要恢复字段和数组，单分区会把所有字段合成一个版本，回写时无法区分。采用“位置键 + may-def”折中。
- **不新建独立内存 IR**：复用现有 `ssa.Value`/`Instruction`，减少两条反编译分支的迁移成本；新增指令类型只覆盖 load/store。
- **字段名不伪造**：没有 DWARF/结构体恢复时保留偏移形式，避免生成错误源码。
- **越界只给三级结论**：`Count` 缺失时不报确定越界，防止把未知当越界。
- **先查询后建链**：短期查询可以直接从现有 IR 推导，先让测试集与规则可用；中期再引入状态链。

## 9. 风险

1. 位置键的稳定性依赖对象 id；跨数据库重载需要持久化对象标识。
2. 未知调用的 may-def 过宽会导致误报，过窄会漏报；需要按逃逸级别收敛。
3. DWARF 与 struct-recover 的字段布局可能冲突；以 DWARF 为准，冲突时记录诊断。
4. 数组长度在现有 Go 前端被丢弃，修复前 `Index.Count` 只能来自分配大小。
5. Rust/C++ 前端未合入，move/drop 与析构只能先做样例和事件接口。
6. 跨过程摘要的复杂度接近现有 `buildCalleeSummaries`，需要限制轮数和对象数。

## 10. 验证计划

- LowIR 样例覆盖：结构体字段读写、指针传递、数组下标、`p+i`、多维数组、堆分配/释放、泄漏、double free、UAF、释放后返回、越界、未初始化、结构体数组、指针数组、跨函数释放。
- 正常用法与错误用法分列：源文件以 `normal-` / `error-` 前缀区分，LowIR 用 `kind` 注释头；覆盖矩阵与断言见 `common/yak/ssaapi/test/memory/README.md`。
- 能用现有能力断言的：调用名、常量偏移、`add/mul` 链、`mem_N` 变量、函数边界。
- 暂不能断言的：内存版本、字段敏感别名、边界判定、跨过程释放；测试标 `TODO(模型)`，并在 `common/yak/ssaapi/test/memory/README.md` 的统一索引中标注“未支持”。
- 回归：`scripts/ssa-test.sh` 跑新目录、`common/yak/reify/...`、`common/yak/ssaapi/test/c`、`common/yak/ssaapi`。

### 10.1 用例类别与所需能力

| 用例类别 | 所需能力 | 现状 |
| --- | --- | --- |
| 结构体字段读写、指针传递 | `Place.Field`、字段偏移与字段类型 | 只有常量偏移，受 G2/G4 限制 |
| 数组下标、`p+i`、多维数组 | `Place.Index`、元素大小、维度与步长 | 只有 `add/mul` 链，受 G3/G4 限制 |
| 泄漏、double free、UAF、释放后返回 | `MemoryAlloc/MemoryFree` 事件与 CFG 上的生命周期状态 | LowIR 没有 free 效果，受 G5 限制 |
| 越界读写 | 分配大小、数组长度、访问类型 | 分配大小与字节偏移可见，无判定，受 G3 限制 |
| 未初始化读 | 每个 `Place` 的初始化状态与路径覆盖 | 没有状态，受 G9 限制 |
| 结构体数组、指针数组 | 元素类型、元素大小、指针解引用链 | 只有常量，受 G4 限制 |
| 跨函数释放 | 函数摘要：参数是否释放、是否逃逸 | 只有 C 侧释放参数摘要，受 G6 限制 |