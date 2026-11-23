# SSA 内存建模设计

## 结论

不采用 LLVM MemorySSA 式的整条内存版本链。采用四层结构：

1. **成员 SSA**：字段和下标仍是普通 SSA 值，由 `CreateMemberCallVariable` 维护。
2. **对象与位置事实**：`common/yak/ssa/memory` 保存对象、分配、释放、解引用、引用和访问事实。
3. **别名查询**：`common/yak/ssa/alias` 根据赋值、Phi、成员边计算 points-to 和 may-alias。
4. **生命周期分析**：`common/yak/ssaapi/lifetime` 在上层 CFG 上消费事实，报告 UAF、double-free、leak、NPD 和未初始化读。

事实在 SSA 构造时写入，不做事后扫描。AST2SSA 前端只负责把源码语义标注为 `ssa.MarkHeapAlloc`、`ssa.MarkFree`、`ssa.MarkDeref`，不运行分析。

调研依据见 [memory-modeling-survey.md](memory-modeling-survey.md)。

## 1. 包边界

| 包 | 职责 | 允许导入 |
| --- | --- | --- |
| `common/yak/ssa/memory` | 对象、布局、Place、访问、分配/释放/解引用、引用边 | 标准库 |
| `common/yak/ssa/alias` | 赋值、Phi、成员边；points-to 与 alias 结果 | `ssa/memory` |
| `common/yak/ssa` | SSA 构造；在 emit 时写事实；暴露 `Program.Memory()` / `Program.Alias()` | 上面两个包 |
| `common/yak/ssaapi/lifetime` | UAF、leak、double-free、NPD、未初始化读 | `ssa`、`ssa/memory`、`ssa/alias` |

`memory` 和 `alias` 不导入 `ssa`。事实以 value ID 为键，跨包传递不携带 SSA 指针。`ssa` 不反向导入 `lifetime`。

## 2. 数据模型

### 2.1 对象

```go
type ObjectKind uint8

const (
    ObjectUnknown ObjectKind = iota
    ObjectHeap
    ObjectStack
    ObjectGlobal
    ObjectAggregate
)

type Object struct {
    ID        int64
    Kind      ObjectKind
    Size      int64
    TypeName  string
    AllocSite int64
    Escape    EscapeLevel
    Layout    *Layout
}
```

对象 ID 使用产生它的 value ID。堆分配由前端调用 `ssa.MarkHeapAlloc` 记录；`make`、聚合字面量由 `emitMake` 记录为 `ObjectAggregate`。

### 2.2 位置

```go
type Projection struct {
    Kind       ProjectionKind // Field / Index / Unknown
    Key        string
    Offset     int64
    Size       int64
    Index      int64
    IndexKnown bool
}

type Place struct {
    Object int64
    Path   []Projection
}
```

字段名来自类型系统或成员变量键；偏移和宽度暂未强制要求。`alias.PlaceOf` 从成员边回溯到对象，返回投影路径。

### 2.3 别名结果

```go
type Result uint8

const (
    NoAlias Result = iota
    MayAlias
    PartialAlias
    MustAlias
)
```

规则：

- 同一 value ID：`MustAlias`。
- 两个不同对象，或同一对象上已知不相交的字段/索引：`NoAlias`。
- 同一对象、路径相交但无法证明完全相同：`MayAlias`。
- 任一查询没有 points-to 或没有对象事实：`MayAlias`。**未知不等于 NoAlias。**

`NoAlias` 只在有证据时返回。调用方不得把查询失败当成“无别名”。

### 2.4 事实存储

`memory.Store` 保存：

- `objects`：对象表；
- `allocs`：分配 value → 对象；
- `frees`：释放 call → 被释放指针；
- `derefs`：解引用 site → 指针；
- `refs` / `pointers`：引用边及反向边；
- `accesses`：Load / Store / Free / Deref 访问记录。

`alias.Store` 保存：

- `assigns`：`dst = src`；
- `phis`：`dst = phi(edges...)`；
- `members`：`dst = base.key`；
- `objects`：直接表示对象的值。

## 3. 构造期写入点

| 位置 | 写入事实 |
| --- | --- |
| `ssa.Point(pointer, reference)` | 引用边，同时写 `memory.SetReference` |
| `FunctionBuilder.emitMake` | 聚合对象；有父值时写 alias 成员边 |
| `Variable.Assign` | 成员写入的 alias 边和 Store 访问 |
| `Call.handleCalleeFunction` | 跨过程 `ArgMember` 的 alias 成员边 |
| `FunctionBuilder.EmitPhi` | Phi 输入边 |
| `ssa.MarkHeapAlloc` | 堆对象、分配映射、`__HeapAlloc__<id>` verbose name |
| `ssa.MarkFree` | 释放调用及参数 |
| `ssa.MarkDeref` | 显式解引用 site |

`__HeapAlloc__<id>` 让程序从数据库重新加载后仍能识别堆分配点；其余内存事实目前是进程内状态。

前端标注：

- `c2ssa`：`malloc/calloc` → `MarkHeapAlloc`；`free/realloc` → `MarkFree`；`*p` → `MarkDeref`。
- `java2ssa`：`new` 的对象占位符 → `MarkHeapAlloc`；构造调用结果通过 `Point` 指向该对象。
- `lowir2ssa`：`malloc/calloc/realloc` → `MarkHeapAlloc`；`free` → `MarkFree`；`add base, offset` 的地址值写 alias 成员边。

## 4. 查询接口

```go
func (p *Program) Memory() *memory.Store
func (p *Program) Alias() *alias.Store

func MarkHeapAlloc(v Value)
func MarkFree(call Value, args ...Value)
func MarkDeref(site, ptr Value)
```

`ssaapi/lifetime` 提供：

```go
func PointsTo(prog *ssa.Program, seed ssa.Value) []ssa.Value
func PointsToRelated(prog *ssa.Program, seeds []ssa.Value) []ssa.Value
func MayAlias(prog *ssa.Program, a, b ssa.Value) bool
func AliasesOf(prog *ssa.Program, seeds, against []ssa.Value) []ssa.Value
```

查询使用 seed 所属程序的事实库，因此库函数和主程序可以分别保存事实。

## 5. 生命周期分析

`lifetime` 不再拥有分配/释放注册表。`registry` 只是 `memory.Store` 的只读视图：

- `IsAlloc`、`ListHeapAllocs`、`ListFreeCalls`、`ListDerefSites` 从事实库读取；
- `PointsTo`、`MayAlias`、`AliasesOf` 调用 `alias`；
- `uaf.go`、`leak.go`、`npd.go`、`uninitialized.go` 仍在 CFG 上做路径状态合并。

跨过程行为：

- 函数读取成员视为隐式输入，写入成员视为隐式输出；
- `FunctionSideEffect` 和 `ArgMember` 保留调用点绑定；
- `summary.go` 仍使用释放参数摘要；未知调用不得当作无副作用。

## 6. LowIR 映射

| LowIR | SSA 事实 |
| --- | --- |
| `malloc/calloc` | 调用结果标记为堆对象 |
| `realloc` | 新结果标记为堆对象，旧参数标记为释放 |
| `free(p)` | `MarkFree(call, p)` |
| `load [p+off]` | `p+off` 写成员边，指向 `p` 的对象 |
| `store [p+off], v` | 同上，并记录 Store 访问 |
| `alloca` | 目前仍是普通 `Make` 聚合，未区分栈对象 |

`normal-alias.lowir` 的 `p+0` 现在能 points-to 到 `p` 的对象。内存变量仍按地址值键控，所以该 load 仍可能是 `load:unknown`；把内存键切换为 Place 是后续工作。

## 7. 语言状态

| 语言 | 状态 | 说明 |
| --- | --- | --- |
| C | 已实现 | 堆分配、释放、解引用、字段别名、UAF/leak/double-free 查询 |
| Java | 已实现对象身份 | `new` 对象和构造结果有 points-to；字段成员可查询 |
| Go | 部分实现 | `make` 对象身份和不同堆对象可判定；`p := n` 仍生成独立 `make(object{})`，指针拷贝别名未连接 |
| LowIR | 部分实现 | malloc/free 标注和 `p+off` 别名可用；内存键未改用 Place |
| C++ | 仅样本 | 无 C++ 前端；7 个 fixture 用于未来验证 |
| Rust | 仅样本 | 无 Rust 前端；9 个 fixture 用于未来验证 |

## 8. 测试

测试目录：`common/yak/ssaapi/test/memory/`。

- 包名 `memtest`；每个文件首行注释标明 `Memory tests` 或 `AA tests`。
- `alias_store_test.go`：字段、索引、Phi、引用、未知值的单元测试。
- `c/alias_test.go`：同一对象、不同分配、释放后别名写、结构体字段。
- `java/alias_test.go`：引用别名、不同对象。
- `golang/alias_test.go`：对象身份、不同堆对象。
- `lowir/alias_test.go`：`p+0` 的 points-to。
- 原有 `normal_test.go` / `memory_test.go` 保留正常用法和错误用法的结构断言。

运行：

```sh
scripts/ssa-test.sh -count=1 ./common/yak/ssaapi/test/memory/...
```

### 8.1 已知缺口

- Go `p := n` 的指针拷贝没有 alias 边；当前测试只断言 `n` 的对象身份。
- LowIR 内存槽仍按地址值键控，`p+0` 的 load 仍可能是标记。
- 数据库重新加载后只有 `__HeapAlloc__` 前缀可恢复；alias 边和释放事实不持久化。
- 字段偏移和宽度多为 0；`PlaceOf` 的字段敏感依赖成员键，不依赖真实布局。
- 没有 ModRef、逃逸摘要和调用点内存效果合并。
- C++/Rust 没有前端，只有 fixture。

## 9. 决策

1. **不用 MemorySSA 版本链**：成员值本身就是 SSA 值，额外版本链会重复表达 def-use。
2. **字段定义属于类型系统，字段值属于对象实例**：`ObjectMember` 是查询索引，不是字段定义。
3. **未知必须保守**：没有 points-to 时返回 `MayAlias`，不能返回 `NoAlias`。
4. **不保留兼容层**：旧的 `ssa/lifetime` 已移动到 `ssaapi/lifetime`，`RegisterAlloc/RegisterKill/RegisterDeref` 已删除；调用方使用 `MarkHeapAlloc/MarkFree/MarkDeref`。
5. **事实在 emit 时维护**：不新增 parse 后的分析 pass。

## 10. 后续工作

1. 连接 Go 指针拷贝：在赋值或 `Make` 复制处写 alias 边。
2. LowIR 内存键改用 `Place`，让 `p+0` 的 load 解析到同一对象。
3. 持久化 alias/释放事实，或在加载时从 IR 重建。
4. 增加 ModRef、逃逸级别和跨过程内存效果摘要。
5. 增加真实字段布局：`ObjectType` 的 offset/width 写入 `memory.Layout`。
6. 为 C++/Rust 增加前端后再启用语义断言。