# SSA 内存建模与分析底座重构实施方案

> [!IMPORTANT]
> **核心原则**：不另起炉灶造重型 RPO 抽象解释器，而是深度融合 Yaklang 现有的三大基建：**`ssadb` 单行关系表流式持久化** + **SSA / Member-SSA 值流与 `TopDef/BottomUse` 跨函数追踪** + **Phi 入边感知的局部 CFG 可达性裁剪**。

---

## 一、架构全景与数据流向

```mermaid
flowchart LR
    subgraph Compile["1. 编译期 (流式低内存)"]
        FE["多语言前端<br/>C / C++ / Rust / Go / Java / LowIR"]
        MEM["Program.MemStore<br/>(Memory 模式存内存索引 / DBWrite 走 dbcache.Save)"]
        DB[("ssadb 关系表<br/>ir_mem_objects_v2<br/>ir_mem_ops_v2<br/>ir_alias_edges_v2<br/>+ ir_types_v2 布局")]
        FE -->|"单行事实写入"| MEM
        MEM -->|"每 8192 指令 / Batch Barrier 刷盘清空"| DB
    end

    subgraph Bridge["2. 追踪桥接层 (按需懒加载)"]
        TD["GetTopDefs / GetBottomUses<br/>+ WithMemoryAlias()"]
        LY["IrType 字节区间布局<br/>Struct / Union(offset=0) / Array"]
        DB -->|"按 func_id / target_id 索引单查 + 小容量 LRU"| TD
        LY --> TD
    end

    subgraph Checkers["3. 锚点驱动检查层 (零 RPO 不动点)"]
        OOB["<oob()> 分配容量与越界"]
        UAF["<uaf()> / <doubleFree()>"]
        LEAK["<memLeak()>"]
        UNINIT["<uninitializedRead()>"]
        NPD["<npd()> / <nullCheck()>"]
        ALIAS["<pointsTo()> / <aliases()>"]
    end

    DB -->|"SQL 索引拉取锚点"| Checkers
    TD --> Checkers
```

---

## 二、模块级详细设计

### 1. 存储层：`ssadb` 单行关系表与双模缓存

彻底移除 [program.go](common/yak/ssa/ssadb/program.go#L52) 中 `ir_programs` 的 `memory_facts` / `alias_facts` 大 JSON 列，改按 [index.go](common/yak/ssa/ssadb/index.go) 与 [offset.go](common/yak/ssa/ssadb/offset.go) 规范建立三张单行粒度关系表（同时注册到 [table_names.go](common/yak/ssa/ssadb/table_names.go)、[database.go](common/yak/ssa/ssadb/database.go)、[program_replace.go](common/yak/ssa/ssadb/program_replace.go)，兼容 SQLite / PostgreSQL / 达梦）：

#### 表 1：`ir_mem_objects_v2`（内存分配与容量表）
| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `program_name` | `string` | 程序标识 |
| `object_id` | `int64` | 对应分配指令或变量声明的 `ValueID` |
| `func_id` | `int64` | 所属函数 `CodeID`（全局对象为 `@main/@init` ID） |
| `kind` | `uint8` | `Heap` / `Stack` / `Global` / `Param` / `Aggregate` |
| `const_size` | `int64` | 编译期已知总字节数（未知为 `-1`） |
| `elem_size` | `int64` | 数组/缓冲区单元素字节宽度（非数组为 `0`） |
| `size_value_id` | `int64` | 动态分配大小表达式的 `ValueID`（如 `malloc(n)` 的 `n`） |
| `type_id` | `int64` | 关联 `ir_types_v2.type_id` 获取字段/Union/数组布局 |
| `flags` | `uint32` | 位标记：`ZeroInit`、`ExplicitUninit`、`PointerLike` 等 |

- **复合索引**：
  - `ux_ir_mem_objects_v2_prog_obj (program_name, object_id)` UNIQUE
  - `idx_ir_mem_objects_v2_prog_kind (program_name, kind)`（加速 `*<heapAlloc()>`、`<memLeak()>`、`<uninitializedRead()>` 锚点扫描）
  - `idx_ir_mem_objects_v2_prog_func (program_name, func_id)`

#### 表 2：`ir_mem_ops_v2`（内存生命周期与偏移访问事件表）
| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `program_name` | `string` | 程序标识 |
| `site_id` | `int64` | 发生操作的指令 `ValueID` |
| `func_id` | `int64` | 所属函数 `CodeID` |
| `block_id` | `int64` | 所属基本块 `CodeID` |
| `inst_order` | `int32` | 基本块内指令序号（支持 $O(1)$ 同块时序对比） |
| `op_kind` | `uint8` | `Free` / `Realloc` / `Move` / `Load` / `Store` / `Deref` / `IndexAddr` / `PtrOffset` |
| `arg_ordinal` | `int16` | 同一 `site_id` 释放多个参数时的序号（构成联合唯一键） |
| `target_id` | `int64` | 被释放/解引用/寻址的目标指针或基址 `ValueID` |
| `aux_value_id` | `int64` | 辅助 `ValueID`（`Store` 写入的右值，或 `IndexAddr/PtrOffset` 的动态下标/偏移值） |
| `const_offset` | `int64` | 编译期常量字节偏移（或常量下标） |
| `byte_width` | `int64` | 本次访问字节宽度（用于 OOB 与重叠判定） |
| `flags` | `uint32` | `OffsetKnown`、`IndexMode`（按元素步长还是字节偏移）等 |

- **复合索引**：
  - `ux_ir_mem_ops_v2_prog_site_ord (program_name, site_id, op_kind, arg_ordinal)` UNIQUE
  - `idx_ir_mem_ops_v2_prog_kind (program_name, op_kind)`（加速 `*<freeCall()>`、`*<derefSite()>`、`*<uaf()>`、`*<oob()>` 锚点定位）
  - `idx_ir_mem_ops_v2_prog_target (program_name, target_id)`
  - `idx_ir_mem_ops_v2_prog_func (program_name, func_id)`

#### 表 3：`ir_alias_edges_v2`（增量补充型底层指针/偏移边表）
> [!NOTE]
> **绝不重复存储** `IrCode` 已有的 `Phi`、普通变量赋值和普通 `Member`！仅存储纯 SSA 值流无法直接表达的底层地址与间接写穿关系。

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `program_name` | `string` | 程序标识 |
| `func_id` | `int64` | 所属函数 `CodeID` |
| `dst_id` | `int64` | 目标 `ValueID`（如地址表达式、派生指针、被间接写入槽位） |
| `src_id` | `int64` | 来源/基址 `ValueID` |
| `edge_kind` | `uint8` | `AddrOf` / `FieldAddr` / `PtrOffset` / `IndirectStore` |
| `field_key` | `string` | 字段名（若为字段寻址） |
| `const_offset` | `int64` | 精确字节偏移 |
| `byte_width` | `int64` | 字段/元素字节宽度 |
| `flags` | `uint32` | `OffsetKnown` 等 |

- **复合索引**：
  - `ux_ir_alias_edges_v2_prog_edge (program_name, dst_id, src_id, edge_kind, const_offset)` UNIQUE
  - `idx_ir_alias_edges_v2_prog_dst (program_name, dst_id)`（供 `TopDef` 逆向查基址）
  - `idx_ir_alias_edges_v2_prog_src (program_name, src_id)`（供 `BottomUse` 正向查派生指针）
  - `idx_ir_alias_edges_v2_prog_func (program_name, func_id)`

#### 双模存储适配（`ProgramCacheMemory` vs `ProgramCacheDBWrite/Read`）
参照 [database_cache_index.go](common/yak/ssa/database_cache_index.go) 实现统一的 `memFactStore` 接口挂在 `Program.Cache`：
- **内存模式**（如单测 `ssaapi.Parse`）：存储在 `Program` 私有的轻量切片与按 ID 索引表中，随 `Program` GC 自动回收。
- **DB 写入模式**（`ssa-compile`）：通过 `dbcache.Save` 批量缓冲（Chunk = 1000），在 `maybeFlushEmitted`（每 8192 条指令）与 Batch Barrier 同步 Flush 落盘，**编译期 Go 堆零累积**。
- **DB 读取模式**（`code-scan`）：走原生 SQL 绑定查询 + 绑定在 `Program` 上的定长 LRU 缓存（如缓存最近 256 个活跃 `func_id` 的内存行），彻底删除 `lifetime/context.go` 里的全局 `progStates sync.Map` 泄漏。

---

### 2. 类型布局增强：复用 `ssa.Type` / `IrType`
不再单独存 `layouts` JSON，统一在 `ssa` 类型层提供确定性的字节布局计算 `ComputeTypeByteLayout(typ Type)`：
- **Struct / ClassBluePrint**：按成员声明顺序与基础对齐规则计算 `[Offset, Offset + Size)`。
- **Union**：区分 `Struct` 与 `Union` 标记（C/C++ `union` 的所有字段 `Offset = 0`，总 `Size = max(field.Size)`）。
- **Array / Slice（定长栈/全局数组）**：保留元素宽度 `ElemSize` 与定长元素个数 `ElemCount`（总字节数 `ElemSize * ElemCount`），为 `<oob()>` 提供精确边界。

---

### 3. `TopDef` / `BottomUse` 内存桥接：`WithMemoryAlias()`
在 [analyze_context.go](common/yak/ssaapi/analyze_context.go) 中新增 `OperationOption`：**`WithMemoryAlias()`**（内存分析与 `<pointsTo()>` / `<aliases()>` / `<oob()>` 默认启用，不影响其他语言的常规污点规则，后续稳定后可平滑升级为默认）：

1. **间接地址与偏移穿透**：
   - `TopDef` 遇到 `dst` 在 `ir_alias_edges_v2` 中有 `AddrOf / FieldAddr / PtrOffset` 边时，累加字节偏移 `const_offset` 并继续向 `src` 追溯；遇到无 `Reaching` 的 `OpLoad(addr)` 时，追踪向 `addr` 写入过的 `IndirectStore` 右值。
   - `BottomUse` 从对象/指针向下追踪时，同步沿 `ir_alias_edges_v2(src_id)` 覆盖派生出的偏移指针与间接读取点。
2. **Union 与字节偏移等价匹配**：
   - 当 `_objectStack` 在具有字节布局的聚合对象（C/C++/LowIR struct 或 union）上按字段名未直接命中，或通过字节偏移寻址时，计算归一化区间 `[offset, offset + width)`，自动桥接字节区间相交的兄弟字段（打通 `union` 跨字段读写与 `(char*)&s + off` 别名）。
3. **统一 `<pointsTo()>` 与 `<aliases()>`**：
   - 归一化位置定义为 `ResolvedPlace{ObjectID, OffsetRange[Start, End), Exact}`。
   - `<pointsTo()>`：对种子运行 `GetTopDefs(WithMemoryAlias(), WithHook(...))`，返回命中的 `ir_mem_objects_v2`（及形参根对象）。
   - `<aliases(target=$b)>`：对比两侧 `ResolvedPlace` 集合的 `ObjectID` 与字节区间交集（支持 `MustAlias` / `PartialAlias` / `MayAlias` / `NoAlias`）。

---

### 4. 锚点驱动的五大检查器（零 RPO 不动点迭代）

所有检查器统一放在 `common/yak/ssaapi/memcheck`（对外保留 `lifetime` 兼容导出或直接替换内部实现），遵循 **“SQL 索引查锚点 $\to$ `TopDef/BottomUse(WithMemoryAlias())` 聚合关联事件 $\to$ 局部 CFG 可达性/区间判定”**：

#### (1) 新增：内存分配与越界检查 `<oob()>`（`NativeCall_OOB = "oob"`）
- **支持用法**：`*<oob()> as $hit`、`$buf<oob()>`、`<oob(target=$buf)>`。
- **判定流程**：
  1. 锚点：从 `ir_mem_ops_v2` 查询 `IndexAddr / PtrOffset / Load / Store`（带偏移或下标的操作；若有种子则按种子 `BottomUse` 过滤）。
  2. 容量解析：对基址跑 `TopDef(WithMemoryAlias())` 定位 `ir_mem_objects_v2`，获取总容量 `CapBytes`（优先 `const_size`；若为动态 `size_value_id` 则对其跑轻量常量/区间求值；结合栈数组/结构体字段 `IrType` 大小）。
  3. 偏移求值：累加链路上 `const_offset`；若含动态下标 `aux_value_id`，提取其 `TopDef` 常量或支配该基本块的 `If` Guard 上下界（如 `if (i < N)`）。
  4. 越界判定：若明确存在 `accessOffset < 0` 或 `accessOffset + byteWidth > CapBytes`，产出 `KindOOB` Finding（挂接 `:alloc` 与 `:index` 审计前驱边）。

#### (2) UAF 与 Double-Free（`<uaf()>` / `<doubleFree()>`）
- **判定流程**：
  1. 锚点：直接查 `ir_mem_ops_v2` 中 `op_kind IN (Free, Realloc, Move)`（大项目下仅加载含释放动作的极少数函数）。
  2. 关联聚合：对被释放指针通过 `TopDef(WithMemoryAlias())` 定位根对象（`Heap` 分配点或函数形参），再用带 Hook 的 `BottomUse(WithMemoryAlias())` 收集该根对象的全部 `Use/Deref` 与 `Free` 事件（跨函数释放/使用通过调用栈 `actx.callStack` 投影为同层函数的 `CallSite`）。
  3. **Phi 入边感知的局部 CFG 可达性**：
     - 同基本块：直接判 `freeOp.inst_order < useOp.inst_order`。
     - 跨基本块：在函数局部 CFG 上做轻量 BFS，检查 `freeBlock` 能否到达 `useBlock`：
       - **循环回边屏障**：路径不可穿过根对象自身的定义点 `Def`（消除循环内 `malloc -> use -> free` 下一轮的伪 UAF）。
       - **Phi 入边屏障**：若 `use` 通过 `Phi` 消费该指针，仅允许沿携带该对象的特定前驱边 `(pred -> phiBlock)` 进入（自动消除 `if (c) { free(p); p = NULL; } if (p) *p;` 误报）。
       - **Guard 屏障**：排除互斥分支条件。

#### (3) 内存泄漏 `<memLeak()>`
- **判定流程**：
  1. 锚点：查 `ir_mem_objects_v2` 中 `kind = Heap`（含跨函数返回新堆块的工厂调用点）。
  2. 收集释放与逃逸：对分配点跑受限深度的 `BottomUse(WithMemoryAlias())`，收集所有 `Free` 事件与 `Escape` 事件（作为 `Return` 返回、写入 `Global` 对象、写入形参指针指向的外部槽位/容器）。
  3. 局部 CFG 出口可达性：若未全局逃逸，在分配所在函数 CFG 上从 `allocBlock` 做一次 BFS，若存在不经过必达 `Free/Escape` 即可到达函数正常 `Exit/Return` 块的路径，则报告 `KindLeak`。

#### (4) 未初始化读取 `<uninitializedRead()>`
- **判定流程**：
  1. 前端规范化：确保 C/C++/Java/LowIR 中未初始化局部变量与未显式初始化的非零默认字段统一写入 `Undefined(UndefinedValueValid)` 或在 `ir_mem_objects_v2` 打上 `ExplicitUninit`（移除 `valueRange == objectRange` 这类脆弱启发式）。
  2. 顺着 SSA + Member-SSA 的 `BottomUse(WithMemoryAlias())` 查找可达的实际读取点（排除纯地址计算 `&x` 和写目标左值），若中途未被全路径覆盖写入（SSA `Phi` 仍保留 `Undefined` 分支），即精准命中。

#### (5) 空指针解引用 `<npd()>`
- **判定流程**：
  1. 锚点：查 `ir_mem_ops_v2` 中 `Deref / Load / Store`（排除纯构造期常量初始化）。
  2. 对目标指针跑 `TopDef(WithMemoryAlias())` 查找是否存在可达的 `Null` 源（`Const 0/NULL/nil`、显式置空写回等），并用支配/边上的 `NullCheck` Guard 裁剪掉已被 `if (p != NULL)` 保护的路径。

---

## 三、超大型项目性能预算清单

| 控制点 | 预算指标 | 保障机制 |
| --- | --- | --- |
| 编译期内存增量 | 固定缓冲上限（每 saver `SaveSize = 2000` 行） | 随 `FlushInstructionSaver` 流式落盘即释放，无全局常驻大图 |
| 全库扫描 I/O | 仅反序列化 SQL 锚点命中的函数 | `ir_mem_objects_v2` / `ir_mem_ops_v2` 复合索引先行过滤无关函数 |
| 单次数据流追踪 | 复用 `AnalyzeContext` 限流（`memberWriteFanoutLimit=32`, `dataflowValueLimit`） | 防止巨型分发函数或超宽结构体导致扇出爆炸 |
| 局部 CFG 可达性 | 单函数块数 `> 2000` 时仅做同块 + 直接后继快速检查 | 零 map 克隆，仅用一个 `visited []bool` 位图，微秒级完成 |
| 缓存生命周期 | 绑定在 `ssa.Program` 实例，块/边查询挂 256 容量 LRU | 删除全局 `progStates sync.Map`，扫描结束随 `Program` 完全释放 |

---

## 四、分步落地计划（4 个阶段）

1. **阶段 1：`ssadb` 三张关系表 + 双模 `memFactStore` + `IrType` 布局**
   - 实现 `IrMemObject`、`IrMemOp`、`IrAliasEdge` 表定义、索引迁移（含 PG/DM 适配）、`program_replace` 清理、以及 `ProgramCache` 的内存/DB 双模读写与批量刷盘单测。
   - 补齐 `ssa` 层的 `Struct / Union / Array` 字节偏移与容量计算。
2. **阶段 2：前端单行事实写入切换 + `WithMemoryAlias()` 桥接**
   - 将 `ssa`、`c2ssa`、`cpp2ssa`、`rust2ssa`、`java2ssa`、`go2ssa`、`lowir2ssa` 的内存分配（含栈/堆数组容量）、释放、解引用、偏移寻址切换到新关系表接口；删除 `ir_programs` 上的 `MemoryFacts/AliasFacts` JSON 逻辑。
   - 在 `TopDef` / `BottomUse` 中实现 `WithMemoryAlias()`，打通 `<pointsTo()>` 与 `<aliases()>`（覆盖 union 与指针算术单测）。
3. **阶段 3：五大锚点驱动检查器重构 + 新增 `<oob()>` 原语**
   - 实现无 RPO 迭代的 `OOB`、`UAF/DoubleFree`、`MemLeak`、`UninitializedRead`、`NPD` 检查器。
   - 注册 `<oob()>` SyntaxFlow 原语，并将 `<uaf()>` 等现有全部原语平滑切换到新实现；清理旧 `ssa/memory`、`ssa/alias` 与旧 `lifetime` 三套 Worklist。
4. **阶段 4：全语料库验收（含启用 Go/C/Java/LowIR OOB 规则测试）+ pprof 质量门禁**
   - 将 `common/yak/ssaapi/test/memory/...` 中原本占位的规则（如 Go 的常量 `'4'` 规则）升级为真实 `<oob()>` 等内存规则，跑通全部 6 语言 102+ 样本及数据库重载测试（`scripts/ssa-test.sh`）。
   - 编译 `yak` 二进制并按 `AGENTS.md` §4.1 / §5.3 / §6 规范完成编译与扫描性能及内存水位验证。
