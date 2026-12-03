# SSA 内存建模设计

## 结论

内存不走 LLVM MemorySSA 的整条版本链。实现分四层：

1. **成员 SSA**：字段、下标和指针算术的结果都是普通 SSA 值，不额外造内存版本。
2. **对象与访问事实**：`common/yak/ssa/memory` 记录对象、布局、成员当前值、分配、释放、解引用和访问。
3. **别名事实与查询**：`common/yak/ssa/alias` 记录赋值、Phi、成员、偏移和对象边，按“对象 + 投影路径”回答 points-to 与别名关系。
4. **生命周期分析**：`common/yak/ssaapi/lifetime` 在 CFG 上消费前两层事实，报告 UAF、double-free、leak、NPD 和未初始化读。

事实在 SSA 构造时写入，不做事后扫描。前端标注源语言的操作，例如 `ssa.MarkHeapAlloc`、`ssa.MarkFree`、`ssa.MarkDeref`，但不运行生命周期分析。C 前端还把实际的内存操作放入基本块。

> **实现现状（2026-12-03 重构）**：`common/yak/ssa/memory` 与
> `common/yak/ssa/alias` 已删除。内存事实统一写入 `Program.MemFacts()`
> 管理的三张关系表 `ir_mem_objects_v1`、`ir_mem_ops_v1`、
> `ir_alias_edges_v1`，类型字节布局随 `ir_types_v2` 持久化。本文下面
> 关于进程内 `memory.Store` / `alias.Store` 与 `ir_programs` JSON 快照
> 的章节保留为历史设计记录；查询接口以 `Program.MemFacts()` 和
> `Program.ResolvePlaces()` 为准。

## 1. 包边界

| 包 | 职责 | 允许导入 |
| --- | --- | --- |
| `common/yak/ssa/ssadb` | 关系表定义、批量写入和按程序/函数/站点查询 | 标准库、gorm |
| `common/yak/ssa` | SSA 构造；emit 时写事实；`MemFactStore` 双模缓存；`ResolvePlaces` | `ssa/ssadb` |
| `common/yak/ssaapi/lifetime` | UAF、leak、double-free、NPD、未初始化读、越界读 | `ssa`、`ssa/ssadb` |
| `common/yak/ssaapi` | SyntaxFlow 原生查询；把事实转成查询结果 | 以上全部 |

`ssadb` 不导入 `ssa`：门槛表只接收 value ID、对象 ID、偏移和类型名。`ssa` 不导入 `lifetime`。`lifetime` 不再拥有分配/释放注册表，也不再使用进程级 `progStates sync.Map`。

## 2. 内存如何表示

### 2.1 对象

```go
type ObjectKind uint8

const (
    ObjectUnknown ObjectKind = iota
    ObjectHeap
    ObjectStack
    ObjectGlobal
    ObjectParam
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

对象是“一块可被访问的存储”。对象 ID 通常取产生它的 SSA value ID：

- 堆对象：`malloc/calloc/realloc/new` 的结果；
- 栈对象：LowIR 帧槽、C 局部聚合；
- 参数对象：函数形参；
- 聚合对象：`make`、结构体字面量、数组字面量。

`Escape` 记录对象是否作为实参传出或写入全局。当前只用于查询和泄漏判断辅助，不驱动优化。

### 2.2 布局

```go
type Field struct {
    Name     string
    Offset   int64
    Size     int64
    TypeName string
}

type Layout struct {
    Size   int64
    Fields []Field
}
```

布局描述“类型长什么样”。字段定义属于类型系统，字段值属于对象实例。

- `layoutForTypeDepth` 从 `ObjectType` 或 `Blueprint` 生成布局，递归深度上限 8，避免自引用类型无限展开。
- 字段偏移按成员声明顺序累加；宽度由 `typeWidthDepth` 给出，未知宽度按 8 字节计。
- Go/Java 的字段默认零初始化；C 的成员初始化状态由 `Member.Initialized` 记录。
- 二进制恢复的真实偏移尚未写入布局；当前布局用于源码前端和 LowIR 的类型化访问。

### 2.3 位置

```go
type ProjectionKind uint8

const (
    ProjectionField ProjectionKind = iota
    ProjectionIndex
    ProjectionUnknown
)

type Projection struct {
    Kind       ProjectionKind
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

Place 表示“哪个对象、走哪条字段/下标路径”。字段名来自类型或成员键；数组下标和指针偏移来自 SSA 常量或地址计算。

访问事实：

```go
type Access struct {
    Kind   AccessKind // Load / Store / Free / Deref
    Site   int64
    Ptr    int64
    Place  Place
    Width  int64
    Known  bool
    Source string
}
```

`memory.Store` 保存：

- `objects`：对象表；
- `allocs`：分配 value → 对象；
- `frees`：释放 call → 被释放指针；
- `derefs`：解引用 site → 指针；
- `refs` / `pointers`：引用边及反向边；
- `accesses`：Load / Store / Free / Deref 访问；
- `members`：对象到字段的当前值、布局、初始化状态和写入点；
- `layouts`：按类型名保存的字段布局。

### 2.4 成员值

成员值不是新的内存版本。`CreateMemberCallVariable` 仍为 `base.field` 创建普通 SSA 值，`Variable.Assign` 更新该值的定义。

`memory.Member` 额外保存：

```go
type Member struct {
    Object      int64
    Key         string
    Value       int64
    Field       Field
    Initialized bool
    StoreSite   int64
}
```

它回答“这个对象这个字段最后一次写入的值是什么、是否初始化、在哪写入”。读取成员时写一条 Load 访问；写入成员时写 Store 访问并更新 `Member.Value`。

### 2.5 C：到达值与有序访问是同一份 IR 的两类操作数

以 `s.n = 17; first = s.n; second = s.n; s.n = 23;` 为例。下列是示意指令，不是两次编译结果：

```text
addr0 = fieldaddr s, "n"
store addr0, 17
addr1 = fieldaddr s, "n"
first = load addr1 reaching 17
addr2 = fieldaddr s, "n"
second = load addr2 reaching 17
addr3 = fieldaddr s, "n"
store addr3, 23
```

- `fieldaddr.X/Y` 保留已求值的基址和键。变量下标仍是 SSA 操作数，不是字符串形式的偏移。`a[next()] += 1` 只调用一次 `next`，随后 load 和 store 使用同一地址 ID。
- `load.X` 是运行时地址；`load.Reaching` 是成员 SSA 提供的可选到达定义。两者都进入 def-use。SyntaxFlow 的 `#->` 沿到达定义查值；执行器必须读取地址，不能用该估计替换 load。返回、算术、调用使用 load 的 ID，而不是到达定义的 ID。
- 两次读取可以具有相同的到达定义，却必须有不同的位置和 ID。`BasicBlock.Insts` 给出执行次序。`memory.Access.Site` 指向 load/store，而不是 RHS。构造作用域变量、创建默认成员或取地址本身不是源代码读写。
- 文件级对象由声明 ID 标识；不同函数访问同一存储，局部遮蔽不访问该存储。结构体按值边界以 `value-copy` 表达，数组实参保留存储身份。构造结构体时，内嵌数组和结构体通过带声明类型的地址绑定到外层存储；这类初始化指令不是源代码写入事实。按值复制需要复制这些子对象，不能把它们当作指针字段共享。
- 数据库存储两类信息：指令行保存操作数和块内次序，应用行保存对象和别名事实。释放构建器和块对象时保留函数的有序块 ID；冷加载后按函数指令行枚举函数、按块 ID 读取 CFG。只恢复事实快照不足以运行路径分析。旧 load 没有 `unop_reaching` 时仍为单地址读。

前端不接收执行模式开关。具体后端能否执行某种地址、指针或外部调用，是该后端的支持范围，不改变解析结果。固定数组长度与字段类型不是目标机器的 ABI 布局。本节未声明完整 C 指针执行支持。

### 2.6 内存如何被分析

内存分析不是遍历所有指令重算状态，而是分两类消费事实：

1. **对象级查询**：`AccessesForObject`、`Members`、`GetMember`、`ModRef` 直接读事实。用于未初始化读、字段敏感查询和调试。
2. **路径级分析**：`lifetime` 在函数 CFG 上做 may 状态合并，读取 `allocs`、`frees`、`derefs`、`accesses`，并维护路径内 points-to。用于 UAF、double-free、leak、NPD。

路径状态只关心对象存活状态，不重建内存 SSA。状态在基本块入口合并：

- UAF / double-free：对象一旦 `Freed`，后续 deref 或再次 free 即命中；多条前驱中只要有一条 `Freed` 就按 may 报告。
- leak：对象在函数出口仍 `Alive`，且没有通过返回值逃逸，即报告；形参不报，责任在调用方。
- NPD：指针的 points-to 集合含空值或未知空值时，解引用点报告。
- 未初始化读：声明或成员没有初始化事实就被读取时报告。

这避免为每个读写点造版本链，也避免把“内存状态”复制进每个 SSA 值。

## 3. 别名如何表示

### 3.1 要解决的问题

没有别名时，下面两类判断都会错：

```c
p = malloc(16);
q = p;
free(p);
*q = 1;          // 必须能追到 q 与 p 同对象
```

```c
struct Pair { int x; int y; };
struct Pair *p = ...;
p->x = 1;
p->y = 2;        // 不应因为都经 p 访问就判成同一字段
```

第一个问题要求“值到对象”的传递闭包。第二个问题要求“同一对象的不同投影不别名”。只用 value ID 相等无法回答，只用“同一个基指针”又会把不同字段混在一起。

### 3.2 边

`alias.Store` 保存五类边：

| 边 | 含义 | 写入点 |
| --- | --- | --- |
| `Assign(dst, src)` | `dst = src` | 指针复制、结构体值复制 |
| `Phi(dst, edges...)` | `dst = phi(edges...)` | `EmitPhi` |
| `Member(dst, base, key, off, size, known)` | `dst = base.key` 或 `base[index]` | 成员读写、地址投影 |
| `Offset(dst, base, delta)` | `dst = base + delta` | 指针算术、LowIR `add/sub` |
| `MarkObject(value)` | 值直接表示对象 | 栈槽、参数、分配结果 |

`objects` 集合记录直接对象值；`pointers` 记录被标记为 pointer-like 的值。Go 的 `&T{}` 在类型系统里丢失指针类型，前端用 `ssa.MarkPointerLike` 补记，后续复制仍保持同一对象。

### 3.3 Place 与别名判定

`Places(objects, valueID)` 从 value ID 出发，沿 `alloc → object`、`reference`、`assign`、`phi`、`member`、`offset` 走到对象，累积投影路径。路径在写入时反转，保证从对象根到叶子的顺序。

别名结果：

```go
type Result uint8

const (
    NoAlias Result = iota
    MayAlias
    PartialAlias
    MustAlias
)
```

判定顺序：

1. 同一 value ID：`MustAlias`。
2. 两个值都有 Place：
   - 对象不同：`NoAlias`。
   - 对象相同，路径完全相同：`MustAlias`。
   - 路径前缀相同、一方是另一方的子路径：`PartialAlias`。
   - 路径在已知字段/下标上完全不相交：`NoAlias`。
   - 其余相交或未知：`MayAlias`。
3. 任一值没有 Place：`MayAlias`。

`NoAlias` 只在有对象和路径证据时返回。未知、解析失败、跨程序都返回 `MayAlias`，调用方不得把查询失败当成“无别名”。

### 3.4 字段敏感与数组敏感

字段敏感来自 `Member` 边的 key、offset、size。`p->x` 和 `p->y` 在同一对象上路径不同，偏移区间不重叠，返回 `NoAlias`。

数组敏感来自 `Member` 或 `Offset` 的索引/偏移：

- 已知下标不同且元素宽度已知：`NoAlias`；
- 下标未知：`PartialAlias` 或 `MayAlias`；
- `p+0` 归一化为 `p`，不产生空 key 的伪投影。

### 3.5 别名在分析中的使用

`lifetime` 的路径状态不复制完整 Place，只保存每个 value 的路径内 points-to 对象集合。这个集合由 CFG 状态转移从 SSA def-use 边维护：

- `free(p)` 释放 `p` 在当前路径上的 points-to 对象；
- `q = p` 后 `q` 在当前路径上继承同一对象；
- deref `q` 时按对象查存活状态；
- 成员访问按对象和字段查 `memory` 的初始化/访问事实。

路径内 points-to 和 `alias.Store` 的全局 points-to 是两套用途不同的数据。前者服务 UAF/leak 的路径合并，后者服务跨值、字段和下标查询。`pointsTo()` 和 `aliases()` 两个 SyntaxFlow 原生查询直接读 `Program.Alias()`，不经过旧的 lifetime points-to 表。

## 4. 构造期写入点

| 位置 | 写入事实 |
| --- | --- |
| `ssa.Point(pointer, reference)` | 引用边，同时写 `memory.SetReference` |
| `FunctionBuilder.emitMake` | 聚合对象；有父值时写 alias 成员边 |
| `Variable.Assign` | 成员写入的 alias 边、对象成员当前值、Store 访问 |
| `readMemberCallValueEx` | 成员读取的 alias 边和 Load 访问 |
| `CopyValue` | 指针/切片/映射句柄复制保留同一对象；结构体值复制保留独立对象 |
| `Call.handleCalleeFunction` | 跨过程 `ArgMember` 的 alias 成员边 |
| `FunctionBuilder.EmitPhi` | Phi 输入边 |
| `ssa.MarkHeapAlloc` | 堆对象、分配映射、`__HeapAlloc__<id>` verbose name |
| `ssa.MarkFree` | 释放调用及参数 |
| `ssa.MarkDeref` | 显式解引用 site |
| `ssa.MarkPointerLike` | Go 地址表达式丢失指针类型时补 pointer-like |

`__HeapAlloc__<id>` 是旧数据库的兜底标记。新编译会同时把完整事实写入 `ir_programs.memory_facts` 和 `ir_programs.alias_facts`。

前端标注：

- `c2ssa`：`malloc/calloc` → `MarkHeapAlloc`；`free/realloc` → `MarkFree`；`*p` → `MarkDeref`。
- `java2ssa`：`new` 的对象占位符 → `MarkHeapAlloc`；构造调用结果通过 `Point` 指向该对象。Java 不写 `__HeapAlloc__` 前缀，避免破坏 verbose name。
- `go2ssa`：`&T{}` 等地址表达式 → `MarkPointerLike`；`make` → 聚合对象。
- `lowir2ssa`：`malloc/calloc/realloc` → `MarkHeapAlloc`；`free` → `MarkFree`；参数 → `ObjectParam`；帧槽 → `ObjectStack`；`add/sub` 地址 → `Offset`。

### 4.1 数据库持久化

编译结束前，`Program.ExportMemoryFacts` 序列化两个事实库：

- `memory.Snapshot`：对象、分配、释放、解引用、引用、指针、访问、成员和布局；
- `alias.Snapshot`：赋值、Phi、成员、偏移、对象和 pointer-like 标记。

`UpdateToDatabaseWithWG` 把两个 JSON 写入 `ir_programs.memory_facts` 和 `ir_programs.alias_facts`。`NewProgramFromDB` 在创建 SSA 程序后调用 `RestoreMemoryFacts`，把快照恢复到进程内事实库。

子程序和应用共享同一个应用级事实库。value ID 在应用编译缓存内唯一，查询可以从一个文件进入另一个文件；数据库只需要保存应用的一份快照。

## 5. 查询接口

```go
func (p *Program) Memory() *memory.Store
func (p *Program) Alias() *alias.Store

func MarkHeapAlloc(v Value)
func MarkFree(call Value, args ...Value)
func MarkDeref(site, ptr Value)
func MarkPointerLike(v Value)
```

`memory.Store` 的查询：

```go
func (s *Store) Object(id int64) (*Object, bool)
func (s *Store) AllocObject(valueID int64) (objectID int64, ok bool)
func (s *Store) GetMember(objectID int64, key string) (Member, bool)
func (s *Store) Members(objectID int64) []Member
func (s *Store) AccessesForObject(objectID int64) []Access
func (s *Store) ModRef(objectID int64) ModRef
```

`alias.Store` 的查询：

```go
func (s *Store) PointsTo(objects *memory.Store, valueID int64) map[int64]struct{}
func (s *Store) Places(objects *memory.Store, valueID int64) []memory.Place
func (s *Store) PlaceOf(objects *memory.Store, valueID int64) (memory.Place, bool)
func (s *Store) Alias(objects *memory.Store, left, right int64) Result
func (s *Store) MayAlias(objects *memory.Store, left, right int64) bool
```

查询使用 seed 所属程序的事实库。同一应用的子程序共享事实库和指令 ID；只由应用行保存快照，独立库没有所属应用时自行保存。

## 6. 生命周期分析

`lifetime.registry` 只是 `memory.Store` 的只读视图：

- `IsAlloc`、`ListHeapAllocs`、`ListFreeCalls`、`ListDerefSites` 从事实库读取；
- `uaf.go`、`leak.go`、`npd.go` 在 CFG 上合并路径状态；数据库不缓存这些分析的告警；
- 路径内 points-to 由 SSA def-use 边维护，`alias.Store` 提供跨值、字段和下标查询；
- `uninitialized.go` 直接读 `memory.Store` 的访问和成员初始化事实。

跨过程行为：

- 函数读取成员视为隐式输入，写入成员视为隐式输出；
- `FunctionSideEffect` 和 `ArgMember` 保留调用点绑定；
- `summary.go` 使用释放参数摘要；未知调用不得当作无副作用。

未初始化读同时使用两条证据：

- 声明值没有初始化；
- 成员的 `Member.Initialized` 为 false 且存在读取访问。

C 的默认零值常量按“与声明 range 相同”识别为零初始化，不把 `int x = 0;` 误报为未初始化。Go/Java 字段默认零初始化。

## 7. LowIR 映射

| LowIR | SSA 事实 |
| --- | --- |
| `malloc/calloc` | 调用结果标记为堆对象 |
| `realloc` | 新结果标记为堆对象，旧参数标记为释放 |
| `free(p)` | `MarkFree(call, p)` |
| `load [p+off]` | `p+off` 写成员/偏移边，指向 `p` 的对象 |
| `store [p+off], v` | 同上，并记录 Store 访问 |
| `sub rsp, N` 帧槽 | `ObjectStack` 栈槽；`MarkObject` 使地址值直接 points-to 该槽 |
| 形参 | `ObjectParam` 对象，支持参数成员访问 |

`normal-alias.lowir` 的 `p+0` 现在能 points-to 到 `p` 的对象，内存键也归一为 `p`，因此 store 的值可以被 load 读到。跨函数调用会把被调函数对直接形参的存储摘要到调用点实参对象上。

## 8. 语言状态

| 语言 | 状态 | 说明 |
| --- | --- | --- |
| C | 已实现 | 堆分配、释放、解引用、字段别名、UAF/leak/double-free 查询 |
| Java | 已实现对象身份 | `new` 对象和构造结果有 points-to；字段成员可查询；未初始化读规则可命中 |
| Go | 已实现对象别名 | `&T{}` 标记为 pointer-like；`p := n` 保留同一对象；切片/映射句柄共享；结构体值保持独立对象 |
| LowIR | 已实现基础别名 | malloc/free 标注、`p+off` 偏移边、帧槽对象、参数对象和 `p+0` 内存键归一 |
| C++ | 已实现基础标记 | `new` 标堆对象，`delete` 建带参数的 free 调用，`->` 标解引用；UAF 规则覆盖 use-after-free 和 double-delete |
| Rust | 已实现基础标记 | `Box::new`/`String::from` 标堆对象，`drop` 标释放，堆值 `let moved = old` 标移动；UAF 规则覆盖 use-after-drop 和 use-after-move |

## 9. 测试

测试目录：`common/yak/ssaapi/test/memory/`。

每个有前端和规则的语言只保留一个规则测试：错误样本必须命中，正常样本必须不命中。

| 语言 | 规则 | 错误样本 | 正常样本 |
| --- | --- | --- | --- |
| C | `*<uaf()>` | UAF、free-through-alias、double-free、release-after-return | 对应 normal 样本 |
| Go | 常量下标 `4`（仅检查 IR 保留该常量） | 含下标 `4` 的读、写样本 | 不含该常量的对应样本 |
| Java | `*<uninitializedRead()>` | 未初始化读 | normal 未初始化读 |
| LowIR | `*<memLeak()>` | 堆泄漏 | 已释放的堆对象 |
| C++ | `*<uaf()>` | use-after-free、double-delete | 全部 normal C++ 样本 |
| Rust | `*<uaf()>` | use-after-drop、use-after-move | 全部 normal Rust 样本 |

C++ 的删除后使用样本检查 `consume(node)`，不是已经折叠的 `node->value`。Rust 的移动样本只断言结果非空；当前实现会同时报告 `consume(moved)` 和 `consume(original)`，所以这个结果不能证明规则能区分新旧所有者。`println!` 没有进入该前端的 SSA，也不能作为合法使用的对照。C++ 的泄漏样本不在 `uaf()` 的覆盖范围内。

`common/yak/ssaapi/c_memory_ir_test.go` 在同一次解析中检查操作数、指令次序和到达定义，并在清空程序缓存后重复检查。`db_memory_facts_test.go` 另以漏释放和正常释放作对照，要求新加载的 `memLeak()` 结果与项目编译结果按分配 ID 一致。这两个测试不调用原生后端。

原生对照使用参考后端 `736d9ca8b6`，不要求合并其分支。对照探针在传给后端的程序上查询到 `17`，再运行产物得到 `17 23 1\n`。该探针与 5 个参考样本（`struct_basic`、`globals`、`global_aggregates`、`global_initializers`、`struct_values`）的 stdout 字节和退出码均与 `musl-gcc` 相同。这个结果只覆盖这 6 个程序。

别名单元测试在 `common/yak/ssa/alias/store_test.go`，覆盖赋值、Phi、引用、字段、索引、偏移、PartialAlias 和未知值。

运行：

```sh
scripts/ssa-test.sh -count=1 ./common/yak/ssaapi/test/memory/...
```

## 10. 已知缺口

- 旧数据库没有 `ir_mem_objects_v1` / `ir_mem_ops_v1` / `ir_alias_edges_v1`
  时只能恢复 `__HeapAlloc__` 前缀；新编译会写入关系表。
- 三张关系表按 `(program_name, ...)` 建复合索引；删除和增量替换程序时一并清理。
- 字段偏移来自类型顺序或类成员顺序；二进制恢复的真实偏移尚未写入 `Layout`。
- 跨过程摘要只覆盖直接参数存储；`memcpy`、间接参数和未知调用仍不定义目标。
- C 标量局部变量仍由前端降为零值；只有成员初始化状态接入了 `uninitializedRead()`。
- C 文件级对象有跨调用共享的运行时地址；`Reaching` 只提供当前作用域的估计，不是跨调用修改后的精确常量。
- Rust 分配识别只检查调用末端名字；同名的 `new`、`from` 也会被标记。移动目前按释放旧值处理，不等于完整的借用或所有权分析。
- 越界访问只处理编译期可确定的下标/偏移和已知容量；动态下标与未知容量不报告。
- 数组元素宽度和真实索引尚未全部写入 Place；部分 LowIR 路径仍只有常量偏移。

## 11. 决策

1. **不用 MemorySSA 版本链**：成员值本身就是 SSA 值，额外版本链会重复表达 def-use。
2. **字段定义属于类型系统，字段值属于对象实例**：`memory.Member` 是查询索引，不是字段定义。
3. **未知必须保守**：没有 points-to 或路径证据时返回 `MayAlias`，不能返回 `NoAlias`。
4. **不保留兼容层**：旧的 `ssa/lifetime` 已移到 `ssaapi/lifetime`，`RegisterAlloc/RegisterKill/RegisterDeref` 已删除；调用方使用 `MarkHeapAlloc/MarkFree/MarkDeref`。
5. **事实在 emit 时维护**：不新增 parse 后的分析 pass。
6. **别名与生命周期分离**：`ssa/alias` 只回答 points-to 和别名；`ssaapi/lifetime` 只做路径级生命周期判断；SyntaxFlow 原生查询直接读事实库。

## 12. 后续工作

1. 对动态下标做区间/Guard 求值，扩大越界检查的覆盖。
2. 扩展跨过程摘要到间接参数、返回值、`memcpy` 和未知调用。
3. 从二进制恢复真实字段偏移和宽度，写入 `memory.Layout`。
4. 扩展 C++/Rust 的字段、数组和所有权建模。
5. 增加数组边界和元素宽度分析，把 Go 的越界规则从“常量保留”升级为语义判定。
