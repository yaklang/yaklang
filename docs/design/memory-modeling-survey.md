# 内存建模调研

## 结论

主流编译器用三种手段表达内存：显式内存 SSA（LLVM、GCC、SVF）、节点图上的内存依赖边（HotSpot C2、Graal）、以及类型系统加 Place/Projection（Rust）。三者共同点是：**把“内存状态”变成一等值**，并让每个读写点显式依赖某个内存版本。字段和数组都用“基址 + 投影”表达，别名分析只负责回答两个投影是否可能重叠。

本仓库当前没有内存状态值。字段是成员变量，`LowIR` 的 `load/store` 被降成“按地址值键控的内存变量”，没有版本链、字段投影和边界。三者的差距决定了本次设计的方向。

检索时间：2026-11-18 20:17–20:35 +08:00。版本与链接见各节和文末。

## 背景：两条反编译分支的共同问题

- 解析分支 `feature/reify/binary-ssa-syntaxflow`：从机器码到 LowIR 到 YakSSA，再交给 SyntaxFlow 审计。
- 结构体恢复分支 `feature/reify/struct-recover`：从机器码恢复结构体布局，再回写源码形态。

两条分支都要回答同一组问题：

1. 二进制里的裸指针恢复到 SSA 后，字段访问如何表示成“对象 + 偏移投影”，而不是一个扁平变量？
2. 数组下标、指针算术 `p+i` 如何表示成“基址 + 索引投影”，并保留元素宽度与维度？
3. 这些投影如何再还原成 `p->field`、`a[i]`、`m[i][j]`，并与 C 渲染器对接？

C/C++/Rust 因为允许指针算术、裸内存和手工生命周期，问题最尖锐。Go/Java 有边界检查和 GC，但仍需要字段/数组投影与别名信息。

## 1. LLVM MemorySSA

版本：LLVM 24.0.0 文档（`llvm.org/docs`，侧栏版本号）。来源：[MemorySSA](https://llvm.org/docs/MemorySSA.html)、[Alias Analysis](https://llvm.org/docs/AliasAnalysis.html)。

### 核心概念

- MemorySSA 是“内存的 SSA 形式”，目标是用 def-use/use-def 链快速回答“这个内存操作是否影响那个操作”。它替代 `MemoryDependenceAnalysis`，避免二次时间复杂度。
- 它是**过程内**分析，并且只用一个内存分区（single partition）。文档明确说明 GCC 最终也改为单分区。
- 三类内存访问：
  - `MemoryDef`：可能修改内存或引入顺序约束。store、函数调用、acquire 及以上的 load、volatile、fence 都是 `MemoryDef`。
  - `MemoryUse`：只读。load 或只读函数调用。
  - `MemoryPhi`：基本块入口合并多个可能到达的内存定义。它合并的是 **may-reach** 定义，不是 must-reach。
- 每个函数有一个特殊 `MemoryDef` 叫 `liveOnEntry`，支配所有访问，表示函数入口的内存状态。
- `MemorySSAWalker.getClobberingMemoryAccess(MA)` 用别名分析把“可能覆盖”收紧成“实际覆盖”。

### 数据结构

- `MemorySSA` 把每条 `Instruction` 映射到 `MemoryAccess`；基本块映射到 `MemoryPhi`。
- 每个 `MemoryAccess` 的操作数是“操作前的内存版本”；`MemoryDef` 产生的值是新版本。
- `MemoryDef(a)` 表示它可能覆盖 `a` 及其之前的定义。

### load/store 与别名

- load 是 `MemoryUse`，store/call 是 `MemoryDef`。
- 初始状态下每个 `MemoryDef` 都可能覆盖其他所有 `MemoryDef`；walker 借助 AA 缩小范围。
- AA 提供 `BasicAA`（局部、激进的 MustAlias/MayAlias/NoAlias）、`TBAA`（类型别名）、`ScopedNoAliasAA`、`GlobalsAA` 等。`ModRef` 信息回答调用是否读/写某位置。
- 批量内存操作（memcpy/memset 等）由内存内建函数优化处理；MemorySSA 只负责给出顺序约束，不负责批量语义。
- SROA 把聚合体拆成标量，GVN/EarlyCSE/LICM 在 MemorySSA 之上做重排与消除。文档点名 `GVNHoist` 和 `LICM` 是 MemorySSA 的用户。

### 优点

- 内存版本显式，读写依赖可查询，优化器不需要重复扫描。
- 单分区实现简单，walker 可按需精细化。
- 与 AA 解耦：MemorySSA 给保守答案，AA 负责收紧。

### 缺点

- 过程内，跨函数仍要靠摘要或内联。
- 单分区下，不同字段的依赖要靠 AA 分离；没有字段敏感的版本。
- 需要完整的指令级内存语义；对反编译得到的“未知效果”指令不友好。

### 可借鉴

- 用 `MemoryDef/Use/Phi` 给内存建版本链，作为字段/数组分析的骨架。
- 把“may-def”作为一等概念：部分字段写、未知调用都产生 may-def，而不是假装精确。
- 用 walker 式按需查询，避免为全程序建完整图。

## 2. GCC memory SSA（GIMPLE 虚拟操作数）

版本：GCC 16.2 internals（`gcc.gnu.org/onlinedocs/gccint`，版权页 1988–2026）。来源：[SSA Operands](https://gcc.gnu.org/onlinedocs/gccint/SSA-Operands.html)、[Alias analysis](https://gcc.gnu.org/onlinedocs/gccint/Alias-analysis.html)、[Memory model](https://gcc.gnu.org/onlinedocs/gccint/Memory-model.html)、[SSA](https://gcc.gnu.org/onlinedocs/gccint/SSA.html)。

### 核心概念

- GIMPLE 的每条语句带实操作数和**虚拟操作数**。局部标量是实操作数；结构体、数组、全局、可能别名变量用虚拟操作数。
- 虚拟操作数分 `VUSE` 和 `VDEF`，对应一个虚拟 SSA 名（通常写作 `.MEM`）。
- 部分定义、可能定义记为 **may definition**；完整覆盖记为 **must definition**。文档示例：`*p = 5` 在 `p` 可能指向 `a` 或 `b` 时，对 `a`、`b` 各产生一个虚拟定义。
- 内存模型采用 C/C++ 的 effective type，为类型别名分析提供依据。

### 数据结构

- 语句注解里维护 use/def 操作数列表，元素指向 `VAR_DECL`、`PARM_DECL` 或 `SSA_NAME`。
- 虚拟 SSA 名把冲突的内存访问串成 use-def 链和 immediate-use 链。
- 别名预言机（alias oracle）回答两个引用是否可能重叠；points-to 与 escape 分析提供指向集和逃逸信息。

### load/store 与别名

- load 带 `VUSE`；store 带 `VDEF`。
- `VDEF <.MEM_2(D)>` 表示用旧内存状态定义新状态；后续 load 用 `VUSE <.MEM_3>` 读新状态。
- 别名分析由两部分组成：虚拟 SSA 网提供“谁可能依赖谁”，别名预言机负责消歧。

### 优点

- may-def / must-def 的区分直接对应“字段部分写”和“数组元素写”。
- 虚拟操作数与真实操作数分离，编译器可以只对可分析部分做精确优化。
- 内存模型与语言语义绑定，TBAA 有明确依据。

### 缺点

- 虚拟 SSA 名是单分区，字段/元素区分靠别名和访问路径。
- 依赖 GIMPLE 的语句形状；反编译 IR 需要先有等价的“内存操作语句”。
- 文档明确这是编译器内部表示，不提供跨语言统一抽象。

### 可借鉴

- 我们的字段写应该产生“may-def + 投影路径”，而不是覆盖整个对象变量。
- 数组元素写同理：`a[i]` 是 `base(a) + index(i)` 的投影，不是新变量。
- 未知调用应该产生对全部可达对象的 may-def，而不是被忽略。

## 3. Java：HotSpot C2 与 Graal 的 Sea-of-Nodes

版本：OpenJDK 主线源码（`openjdk/jdk` master，2026-11-18 读取），GraalVM 25.5 / 25.0 文档。来源：[C2 IR Graph and Nodes](https://wiki.openjdk.org/display/HotSpot/C2+IR+Graph+and+Nodes)、[`memnode.hpp`](https://github.com/openjdk/jdk/blob/master/src/hotspot/share/opto/memnode.hpp)、[Graal Compiler](https://www.graalvm.org/latest/reference-manual/java/compiler/)、[Graal 源码 memory 包](https://github.com/oracle/graal/tree/master/compiler/src/jdk.graal.compiler/src/jdk/graal/compiler/nodes/memory)。

### C2：节点海里的内存边

- 每个 `Node` 的输入边是有序 use-def 集合，索引 0 是控制输入；纯计算节点可以没有控制依赖。
- 访存节点是 `MemNode` 子类（`LoadNode`、`StoreNode`、`LoadStoreNode`），内存状态边在 `MemNode::Memory`（索引 1）。
- 调用和 safepoint 是 `SafePointNode` 子类，内存边在 `TypeFunc::Memory`（索引 2）；调用的内存效果要通过 projection 节点取出。
- `MergeMemNode` 把内存切成 **alias class**（内存切片）。示例中 `f1`、`f2` 两个字段 store 各自产生 `X:NotNull+12`、`X:NotNull+16` 切片，`MergeMem` 在汇合点合并切片与“其余内存”。
- `Phi` 可以合并数据、内存和 I/O；`Region` 合并控制。
- 字段访问用 `TypePtr` 的偏移（`@X+12`、`@X+16`）；数组访问用 `TypeAryPtr` 与元素类型，`LoadNode/StoreNode` 携带地址类型和别名索引。

### Graal：显式内存图

- Graal IR 是图表示，节点之间的数据、控制、内存依赖都是边；GraalVM 文档把它描述为语言无关的图 IR。
- 内存相关节点在源码中独立成包：`MemoryPhiNode`、`MemoryMap`、`MemoryMapNode`、`MemoryKill`、`MemoryAnchorNode`（均已核对仓库目录）。
- `MemoryMap` 记录“每个位置最后一次写”，`MemoryPhi` 在控制汇合处合并内存状态；`MemoryKill` 表示调用等操作杀死一片内存。
- 字段/数组访问是带位置与类型的访存节点，依赖对应的内存状态；部分逃逸分析可以把不逃逸对象拆成标量。

### 优点

- 内存依赖是图上的显式边，重排序只需检查边，不需要重新扫描。
- alias class/切片让不同字段的写互不干扰，字段敏感是默认能力。
- 部分逃逸分析直接消除分配，说明“对象 + 字段”模型可支撑优化。

### 缺点

- 图 IR 与 SSA 基本块形状不同，转换成本高。
- C2 的切片是编译器内部类型系统驱动的，反编译侧没有同等类型信息。
- 节点海对“未知副作用”只能保守连边，容易退化。

### 可借鉴

- 字段访问必须带“对象 + 偏移/字段 + 类型”，数组访问必须带“基址 + 索引 + 元素类型 + 维度”。
- 内存汇合点用 `MemoryPhi`，调用用 `MemoryKill`/may-def 表达。
- 别名用“切片/alias class”做分区，避免把所有字段合成一个变量。

## 4. Rust：所有权、借用与 MIR Place/Projection

版本：Rust 1.102.0-nightly 文档；本地 `rustc 1.97.1`。来源：[The MIR (Mid-level IR)](https://rustc-dev-guide.rust-lang.org/mir/index.html)、[Borrow checking](https://rustc-dev-guide.rust-lang.org/borrow-check.html)。

### 核心概念

- MIR 是基于控制流图的 IR，没有嵌套表达式，所有类型显式。
- `Local` 是栈上的内存位置（参数、局部变量、临时值），用 `_1`、`_2` 编号；`_0` 是返回值位置。
- `Place` 是“内存位置表达式”，例如 `_1`、`_1.f`、`*_3`。`Place` 由基址和 **projection** 序列组成：`ProjectionElem` 包括字段、`Deref`、索引、常量索引、子切片、向下转型。
- 赋值语句是 `<Place> = <Rvalue>`；`Rvalue` 可以借用、复制或移动一个 place。
- `StorageLive` / `StorageDead` 标记局部变量存储期的开始与结束。
- 借用检查器在 MIR 上做数据流分析，保证 `&mut` 唯一、引用不越界、移动后不使用。

### 数据结构

- `Place { base: Local, projection: Vec<ProjectionElem> }`；`PlaceElem` 是投影元素。
- `StatementKind` 包含 `Assign`、`StorageLive`、`StorageDead`、`SetDiscriminant` 等。
- 借用信息以 region/loan 形式存在；drop 通过 drop elaboration 变成显式 `Drop` 终止。

### load/store 与别名

- 安全 Rust 没有任意指针算术；`Place` 的投影已经编码字段偏移和数组下标。
- `Deref` 投影对应引用解引用；借用的唯一性由类型系统静态保证，不需要 may-alias 求解。
- `move` 是“把 place 的值移走”，之后原 place 不可用；这给“释放后使用”提供了类型级判据。

### 优点

- Place/Projection 就是反编译侧想要的“基址 + 投影”模型，字段和数组统一表达。
- 生命周期与移动是静态规则，误报少。
- `StorageLive/Dead` 给出精确的栈对象生存期。

### 缺点

- 只适用于通过借用检查的安全代码；`unsafe`、裸指针、FFI 退化为 C 模型。
- 反编译得到的二进制没有类型和借用信息，无法直接复用规则。
- 没有“可能别名”概念，遇到 `unsafe` 指针需要另一套分析。

### 可借鉴

- 用 `Place(base, projections)` 作为字段/数组访问的统一表示。
- 用显式的 storage live/dead 和 move/drop 事件表达生命周期。
- 类型级规则能判定的（移动后使用）优先在类型/事件层判定，不放进通用指针分析。

## 5. 补充：MLIR memref、SVF、CompCert

### MLIR memref

版本：MLIR 文档（llvm.org，2026-11-18）。来源：[MemRef Dialect](https://mlir.llvm.org/docs/Dialects/MemRef/)。

- `memref` 类型携带元素类型、形状、布局（strided layout 的 offset/stride 或 affine map）和 memory space。
- 操作包括 `memref.alloc`、`memref.alloca`、`memref.dealloc`、`memref.load`、`memref.store`、`memref.subview`、`memref.dim`、`memref.cast`、`memref.reinterpret_cast`。
- 下标是显式 SSA 值；`subview` 产生“基址 + 偏移 + 步长”的视图，天然支持多维数组。
- 优点：形状/布局/内存空间是一等类型信息，越界和跨步访问可判定。缺点：需要前端提供完整类型，二进制恢复不到。
- 借鉴：数组建模要保留 shape、stride、offset；`subview` 对应多维数组切片。

### SVF

版本：SVF 主线 README（2026-11-18）。来源：[SVF](https://github.com/SVF-tools/SVF)、论文 [SVF: Interprocedural Static Value-Flow Analysis in LLVM](https://yuleisui.github.io/publications/cc16.pdf)（CC 2016）。

- SVF 在 LLVM IR 上做指针分析和值流分析，包含 memory SSA（MSSA）构造、内存区域与副作用建模、SVFG（稀疏值流图）。
- 指针分析结果用于构造跨过程内存 SSA；值流图把 def-use 关系稀疏化。
- 优点：跨过程、稀疏、可扩展。缺点：依赖 LLVM IR 和指针分析精度，配置复杂。
- 借鉴：内存 SSA 与指针分析可以迭代；先用保守指针集建图，再用图收紧。

### CompCert

版本：CompCert 文档（compcert.org，2026-11-18）。来源：[Module Memory](https://compcert.org/doc/html/compcert.common.Memory.html)。

- 内存状态 `mem` 由 block → offset → memval 的映射、每个地址的访问权限、下一个新鲜 block 编号组成。
- 四个基本操作：`load`、`store`、`alloc`、`free`；`free` 使 block 失效。
- 权限区分可读/可写/可执行；内存注入（injection）支持编译 pass 的语义保持证明。
- 优点：形式化、块模型清晰、越界与悬垂指针可精确定义。缺点：不是优化 IR，缺少字段/数组类型。
- 借鉴：用 block + offset + permission 作为底层内存模型；悬垂指针就是“block 已失效”。

## 6. 横向对比

| 项目 | 内存状态表示 | 字段 | 数组 | 别名 | 跨过程 |
| --- | --- | --- | --- | --- | --- |
| LLVM MemorySSA | `MemoryDef/Use/Phi` 单分区 | 靠 AA 与 GEP 路径 | 靠 AA 与 GEP | AA（BasicAA/TBAA/…） | 过程内，靠内联/摘要 |
| GCC | 虚拟 SSA 名 + `VUSE/VDEF` | may-def + 访问路径 | may-def + 访问路径 | alias oracle + points-to | 过程内为主 |
| C2 | 节点内存边 + `MergeMem` 切片 | `TypePtr` 偏移 | `TypeAryPtr` + 下标 | alias class | 内联后过程内 |
| Graal | 内存图 + `MemoryPhi/MemoryMap` | 访存节点 + 位置 | 访存节点 + 索引 | 内存图 + 类型 | 内联/部分逃逸 |
| Rust MIR | Place + Projection | 字段投影 | 索引投影 | 借用类型系统 | 单函数 MIR，跨函数靠单态化 |
| MLIR memref | 类型化 memref + load/store | 不直接表达 | shape/stride/offset | 受限 | 取决于 pass |
| SVF | MSSA + SVFG | 内存区域 | 内存区域 | 指针分析 | 支持 |
| CompCert | block/offset/permission | 不表达 | 不表达 | 精确块模型 | 全程序语义 |

## 7. 对本项目的影响

现有实现与上述模型的差距：

1. **没有内存版本**。字段写是成员变量赋值，读是成员变量取值；没有 `MemoryDef/Use/Phi`，无法回答“这次写是否覆盖那次读”。
2. **没有投影链**。`ssa.ParameterMember` 记录对象和键，但没有“基址 + 字段/索引投影”的统一结构；数组下标在 Go 前端被降成 `Make`/切片，长度被丢弃。
3. **没有 may-def**。未知调用不产生对可达对象的内存效果；生命周期分析只能用 `RegisterKill` 手工登记释放。
4. **LowIR 映射过粗**。`lowir2ssa.emitLoad/emitStore` 用地址值的 `valueKey` 生成 `mem_N` 变量，字段偏移只是 `add` 常量；没有对象、字段、元素宽度。
5. **反编译回写缺类型**。`ssa2source` 能结构化控制流，但没有字段/数组投影信息，无法稳定还原 `p->f`、`a[i]`。

设计文档 `docs/design/memory-modeling-design.md` 在这些结论上给出统一模型、LowIR 映射、回写规则和分阶段接口。

## 参考来源

检索与核验时间：2026-11-18 20:17–20:35 +08:00。

- LLVM 24.0.0：[MemorySSA](https://llvm.org/docs/MemorySSA.html)、[Alias Analysis](https://llvm.org/docs/AliasAnalysis.html)
- GCC 16.2：[SSA Operands](https://gcc.gnu.org/onlinedocs/gccint/SSA-Operands.html)、[Alias analysis](https://gcc.gnu.org/onlinedocs/gccint/Alias-analysis.html)、[Memory model](https://gcc.gnu.org/onlinedocs/gccint/Memory-model.html)、[SSA](https://gcc.gnu.org/onlinedocs/gccint/SSA.html)
- OpenJDK：[C2 IR Graph and Nodes](https://wiki.openjdk.org/display/HotSpot/C2+IR+Graph+and+Nodes)、[`memnode.hpp`](https://github.com/openjdk/jdk/blob/master/src/hotspot/share/opto/memnode.hpp)
- GraalVM 25.5/25.0：[Graal Compiler](https://www.graalvm.org/latest/reference-manual/java/compiler/)、[memory 节点包](https://github.com/oracle/graal/tree/master/compiler/src/jdk.graal.compiler/src/jdk/graal/compiler/nodes/memory)
- Rust 1.102.0-nightly：[MIR](https://rustc-dev-guide.rust-lang.org/mir/index.html)、[Borrow checking](https://rustc-dev-guide.rust-lang.org/borrow-check.html)
- MLIR：[MemRef Dialect](https://mlir.llvm.org/docs/Dialects/MemRef/)
- SVF：[仓库](https://github.com/SVF-tools/SVF)、[CC 2016 论文](https://yuleisui.github.io/publications/cc16.pdf)
- CompCert：[Module Memory](https://compcert.org/doc/html/compcert.common.Memory.html)