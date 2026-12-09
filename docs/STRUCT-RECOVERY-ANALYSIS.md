# Sunshine `main`：结构体在哪一步丢失？

**结论：有些字段原本就恢复了。两个 72 字节的分配点则先被并入 280 字节的地址视图，随后被筛掉。** 这不是反汇编没读出宽度，也不是缺少 DWARF 就不能恢复成员。另一个 272 字节堆对象被大布局过滤器删除。下面区分机器指令、SSA 内存事实、候选布局和最终 C；它们不是同一层的证据。

## 样本和对照

- 基线：`282982f041`，2026-12-09 22:05–22:13 +08:00。`/usr/bin/sunshine`：23,669,320 字节，SHA-256 `23edad6bd0ecd352a2116e3bf5b19c9d5b306fbd2530b3321696d1ab8e6a9e7d`。
- `reify.Lift(WithFunction("main"), WithMode(ModeSource))`：`0xd0b00 + 12376`，一个 LowIR 函数，`artifact.DWARF == nil`。只静态读取，不运行 Sunshine。下文不把认证函数或 opencode 的数据计入 `main`。
- **ASM / C** 行号分别指原始 [`sunshine-main.asm`](file:///mnt/data/scan-outputs/reify-dogfood-20261209-212450/out/sunshine-main.asm) / [`sunshine-main.c`](file:///mnt/data/scan-outputs/reify-dogfood-20261209-212450/out/sunshine-main.c)。原 `REPORT.md` 位于其父目录，未见 `GAPS.md`。原导出工具与本分支不是同一提交，不以临时变量声明或总行数做 A/B。
- **本分支证据**：[`main-before.lowir`](file:///mnt/data/scan-outputs/reify-struct-main-20261209-220546/main-before.lowir)、`main-before.ssa`、`main-before.{objects,ops,layouts}.json` 和 `main-before.c` 在同一目录。`probe.go` 调用仓库的 lift 和 recovery；`observe.py` 的 Go overlay 只在形状合并前、筛选前打印候选，不改算法。`observe.log` 保留两个时点的成员表。`vN` 和 JSON 中的 ID 对应同一转换；文本 SSA 的 `tN` 是另外的编号。

## 5 个假设

| 假设 / 判定 | 指令、伪 C 与 SSA 证据 | 影响和修法 |
|---|---|---|
| 1. 类型信息缺失：缺真实名字，不缺所有布局 | 段表有 `.dynsym`、`.gnu_debuglink`，没有 `.symtab`、`.debug_info`；`main` 是动态符号。ASM 44–46 对同一 `rbx` 写 `+24/8`、`+32/4`、`+0/8`（偏移/字节数）。SSA 对象 `1278` 是容量 40 的堆分配，候选字段恰为 `0:8,24:8,32:4`。C 99260、99263 已是 `v1278->field_24`、`v1278->field_32`。 | 不能把 `field_24` 命名成某个配置字段。保留偏移名；缺失字段的首选修复不依赖外部调试文件。 |
| 2. LowIR 没有原生 aggregate：是表示方式，不是此例断点 | ASM `0xd16e3` 向 `[rax+0x20]` 写 4 字节；`0xd1711` 向 `[r15+0x28]` 写 8 字节，`0xd16ee` 已把原 `rax` 保存到 `r15`。LowIR 2100–2105、2132–2137 是 `add` + `store`；SSA `MemOpStore` 的 `(target, value, width)` 是 `(2752,2753,4)` 和 `(2776,2768,8)`，`BaseOf` 都是 2749。C 101093、101109 却仍是解引用。 | `collectAccess` 已得到正确的偏移和宽度。`LoadModel → loadRecovered → RecoverDetailed` 已经接通；不用再造一套 aggregate IR。要保住候选，渲染时只使用实际观测的字段。另有真丢失：ASM 385、387 将同一 `r11` 写到 `+8` 和 `+16`；C 99166、99170 两次都在，`1171` 的合并前候选却只有 `0:8,16:8`。`recordStoreFact` 以值 ID 作 SiteID，默认 ordinal 均为 0；`RecordOp` 以 `(site,kind,ordinal)` 去重。应给不同写入独立序号。 |
| 3. 跨函数无类型：依赖函数体，不是所有调用都丢 | ASM 89、92、100 分别传完整堆指针、其 `+24` 内部地址并调用 `0xfe290`。LowIR 358 有 call；C 99364 是 `sub_0xfe290(&(v1381->field_24), v1381)`，但原型（C 92995）无参数表。本次 lift 不含该被调函数体。相反，已有 `param-cross-functions.json` 夹具同时含调用方和被调方；基线 C 42–44 的 3 个 `p0` 都是同一个 `struct recovered_1 *`，两个 setter 的 `+4/4`、`+8/8` 已能渲染。`cross-return.json` 的工厂自身返回已知堆对象，但生成的原型仍是 `void *`。 | `indexCalls`、`ssaParams` 已能传参数布局。只有明确函数体和一致返回证据才应提升工厂签名；不为外部调用捏造原型，不把内部地址当对象首地址。 |
| 4. 别名不足：本例以**过度合并**为主 | ASM `0xd16dd`、`0xd1832` 各分配 `0x48`。C 101090、101383 是两个分配点。`MemObjectHeap` 记录 `2749:72`、`2975:72`。两者合并前各有 `32:4,40:8,56:8,64:8`；最后两项来自 SIMD 字拷贝，不能称为两个源语言成员。筛选前的成员列表却是 `[-23734201,2749,2975]`，含与静态地址视图合并而来的 `272:8`，跨度 280。另一个例子是 `v1171`：24 字节堆视图被并入含 `v2030` 的 48 字节混宽候选，`model.loadRecovered` 跳过整个 union。 | `compatibleLayouts` 允许部分相同偏移的布局合并；堆容量直到 `applyAllocSizes` 才参与。不能用相同偏移证明对象相同。把确知的容量用于合并门槛，让不能容纳全部访问的分配点保持独立。真实混宽保留原始访问。 |
| 5. 只认栈：否；筛选条件过宽 | 堆字段见 C 99260；栈字段见 C 99257；参数见上面的 setter。另看 ASM 745–754：分配 `0x110`，对 `[rbx+0x38]` 写 8 字节。C 101625、101633 仍是裸指针。筛选前 `[3217,5317]` 有 `0:8,56:8,…,264:8`，跨度 272，未识别数组。 | `filterInteriorOnly` 把无零偏移的普通视图视为噪声，也删除跨度大于 256 且数组覆盖不足 1/4 的视图。它没有区分裸地址与容量已知的堆对象。保留容量内的多字段堆视图；首个字段前显式填充，不猜零偏移字段。未知地址、单槽、越界及宽度冲突不是放宽筛选的理由。 |

## 验收口径

优先对照相同的分配和指令，而不是计算全文出现多少个 `->`（取地址的 SSA 临时变量也会产生 `->`）。首个闭环检查 `0xd16e3` 与 `0xd1711` 的实际写入，以及第二个 72 字节分配点的同型写入。检查生成的声明中 `field_32` 为 4 字节、`field_40` 为 8 字节；不能出现捐赠自静态视图的 `field_272`。其次检查同一值写入两个位置时事实不丢，并让已有跨函数夹具同时验证签名、布局和访问形态。保留原始解引用不是失败：没有足够证据的地址不应添加类型。

## 第一次闭环结果

三项改动，2026-12-09 22:18 +08:00 重新 lift 同一 `/usr/bin/sunshine`。改动后 `v2749` 与 `v2975` 共用 `struct recovered_11`；`v3217` 使用 272 字节的 `struct recovered_5`。

1. **按分配容量阻止跨对象合并。** `build()` 的合并循环在 `compatibleLayouts` 之后检查两边成员已知的最小堆容量。并集末端超过任一容量就拒绝合并。`2749`/`2975` 不再吸收绝对地址视图。
2. **筛选保留容量内的堆视图。** `filterInteriorOnly` 对已知容量且范围不超容量的布局，不再要求零偏移字段，也不再用 256 字节稀疏阈值和数组覆盖率删除它。声明用 `__pad` 补齐未观测前缀。没有容量的同类形状仍按原规则删除。
3. **每个写入点独立编号。** `recordStoreFact` 用 `NextOpOrdinal` 给同一被存值的多次写入分配不同 `ArgOrdinal`。`(site, kind, ordinal)` 不再互相覆盖。

### 改前 / 改后

改前，`main-before.c` 101090–101109：

```c
v2749 = (uint64_t)(Znwm((uint64_t)(0x48ULL)));
(*(int32_t *)(uintptr_t)((uint8_t *)(uintptr_t)(v2749) + 32)) = (int32_t)(0x2ULL);
(*(int64_t *)(uintptr_t)((uint8_t *)(uintptr_t)(v2749) + 40)) = (int64_t)(v2768);
```

改后，`main-after.c` 101184–101203：

```c
v2749 = (struct recovered_11 *)(Znwm((uint64_t)(0x48ULL)));
v2749->field_32 = (int32_t)(0x2ULL);
v2749->field_40 = (int64_t)(v2768);
```

```c
struct recovered_11 {
    uint8_t __pad_0[32];
    int32_t field_32;
    uint8_t __pad_1[4];
    int64_t field_40;
    uint8_t __pad_2[8];
    int64_t field_56;
    int64_t field_64;
};
```

第二个分配点同样改后，`main-after.c` 101479–101496：

```c
v2975->field_32 = (int32_t)(0xfULL);
v2975->field_40 = (int64_t)(v2994);
```

### 回归测试

- `heap-store-ordinals.json`：同一次 `malloc(0x48)`，同一被存值写 `+16` 和 `+24`。把序号改回固定 0 后只剩 `+24`，测试失败；修复后 `16:8,24:8,32:4,40:8` 同时存在。
- `heap-allocation-boundary.json`：`malloc(0x48)` 的 `32:4,40:8` 与绝对地址视图的 `0:4,32:4,64:4,96:4`。删除容量检查后两者合并成 100 字节布局，测试失败；修复后堆对象保持 72 字节，静态视图保持独立。
- `filter_test.go`：新增无零偏移堆视图、272 字节稀疏堆视图、同形状但无容量的反例。
- 全量 `./common/yak/reify/...` 通过（17.4s 测试段）；`go build ./common/yak/cmd/yak.go` 通过。

## 真实样本第二轮：opencode 与 sunshine 的可复现缺陷

时间：2026-12-09 23:32 +08:00。样本为本机 `/usr/bin/opencode`（273,500,336 字节）与 `/usr/bin/sunshine`（23,669,320 字节，SHA-256 见上）。只做静态 lift，不运行样本。全部检查用同一分支的 `reify.Lift`：

| 函数 | 区间 | 函数体指令 |
| --- | --- | --- |
| `sunshine main` | `0xd0b00 + 12376` | 9099 |
| `opencode uv_version_string` | `0x2d71680 + 11` | 19 |
| `opencode uv_timer_init` | `0x33eb870 + 162` | 195 |
| `opencode napi_get_node_version` | `0x33e7de0 + 42` | 61 |
| `opencode _ZN2v815ArrayBufferView10ByteLengthEv` | `0x2a02770 + 118` | 175 |

### 缺陷与修法

1. **只读大节区按节区起点生成数据数组。** `uv_version_string` 只有 11 字节，返回值指向 `.rodata` 中的 `"1.51.0"`，旧输出却生成 `__reify_data_0[1048576]`，C 文件 6,555,745 字节。现在无对象符号的只读大节区从引用所在 8 KiB 窗口读取；符号给出大小仍按符号范围，可写节区保留前缀数组。`uv_version_string.c` 降到 53,338 字节。提交 `1a9522d6a1`。
2. **ELF 前导下划线被删除。** `debugName` 对所有目标去掉一个 `_`，`_Znwm` 变成 `Znwm`，原型和调用都指向不存在的符号；`_start` 会变成 `start`。改为只在 PE/COFF 去前缀。`sunshine main` 恢复 `uint64_t _Znwm();` 和 `_Znwm(0x18)` 等调用。提交 `3ac133b545`。
3. **C++ 名称未 demangle。** `_ZN2v815ArrayBufferView10ByteLengthEv` 输出为 `reify__ZN...`。选中的函数建立稳定 C 名：Itanium demangle、清洗标点、`::` 折叠、重载冲突追加名称哈希；声明、定义和调用共用同一映射。现在输出 `reify_v8_ArrayBufferView_ByteLength_`。提交 `b515e01c97`。
4. **外部调用未按原型截断参数。** `abort(v70)` 与 `void abort(void)` 冲突。为 `abort`、`__stack_chk_fail` 登记空参数表，调用参数按原型截断或补零，变参函数保持原样。`ByteLength` 输出 `abort()`。提交 `cf653eb467`。
5. **成员访问与声明类型不一致。** `sunshine main` 有 42 处 `gcc -fsyntax-only` 错误：生成的 `uint64_t` 值直接用于 `->`，栈上的 `recovered_stack_N` 结构值被当指针，`strerror` 与 `<string.h>` 声明冲突。成员访问前对生成值补结构指针强制转换；结构值局部取地址后再用 `->`；把 `strerror`、`strstr`、`strchr` 等加入 `headerExterns`。错误数 42 → 0。提交 `cf1bb4a420`。

### 结果

| 指标 | 改前 | 改后 |
| --- | --- | --- |
| `sunshine main` C 字节 | 9,803,639 | 3,519,234 |
| `sunshine main` gcc 错误 | 42 | 0 |
| `uv_version_string` C 字节 | 6,555,745 | 53,338 |
| `uv_version_string` 数据数组 | 1,048,576 | 8,192 |
| `napi_get_node_version` C 字节 | 3,986 | 55,261 |
| `ByteLength` C 字节 | 21,754 | 73,124 |
| 5 个函数的 gcc 错误 | 42 | 0 |

`napi_get_node_version` 与 `ByteLength` 变大是预期：0x10918c8 和 0x2deda9 以前是裸数字，现在带 8 KiB 窗口数据并有类型正确的访问表达式。`recovered_11` 仍在：`v3033 = (struct recovered_11 *)(_Znwm(0x48)); ((struct recovered_11 *)(uintptr_t)(v3033))->field_32 = 0xf;`，`field_40` 写 8 字节；`uv_timer_init` 的 `p1->field_8 … field_88` 保持。

### 验证与遗留

- `gcc -std=c11 -fsyntax-only`：5 个样本均 0 error，只有未使用标签/变量告警。
- `./scripts/ssa-test.sh -count=1 ./common/yak/reify/...` 全通过；`go build -o $RUN/yak ./common/yak/cmd/yak.go` 通过（328,386,160 字节）。
- 遗留：TLS 访问 `fs:[off]` 仍按绝对地址 `off` 渲染，能编译但不可运行；无函数体的内部调用仍是 `sub_0x...` 且无参数表；无 DWARF 函数保留 6 个 ABI 参数；8 KiB 窗口可能截断跨窗口的大表。这些没有足够证据在本轮自动修复。
