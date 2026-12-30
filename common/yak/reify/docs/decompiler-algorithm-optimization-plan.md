# Reify 反编译引擎算法审计与全量优化计划

> **文档状态**：Phase 5 阶段 5.6 与 readable 流水线性能收口已完成；Stage 5.4 评分与低负载复测待完成；代码 HEAD `3dd28fb2ed`
> **记录时间**：`2026-12-24T17:37:32+08:00`（CST）
> **状态更新**：`2026-12-30T02:06:31+08:00`（CST）
> **基准分支**：`test/ga/reify`（HEAD `64ecef7283`）
> **对比基线产物**：Plan 5 最终门禁 `/mnt/data/scan-outputs/reify-phase5-20261229-final-gate7`；R-Z/R-G 评分产物 `/mnt/data/scan-outputs/reify-opt2-20261224-1607`、`/mnt/data/scan-outputs/reify-compare-20261224-1500` 本地缺失，相关分数标记为未验证（unverified）。
> **目标读者**：Reify 加载器、IR/SSA、结构体恢复与 C 反编译后端研发人员
> **文档目的**：完整记录当前反编译质量/性能/内存/覆盖度现状、从算法角度定位的全流水线瓶颈，以及覆盖全部缺陷的分阶段修复与验证计划（作为后续实施的唯一事实来源）。

---

## 1. 执行摘要（Executive Summary）

当前 `test/ga/reify` 分支在默认口径（`reify lift --mode source --raw`）下完成了两轮以 64 位指针 cast 简化与 fallthrough goto 清理为主的优化，100 个可对比二进制 **100/100 成功、0 超时**，匹配函数评分相比本轮起点累计提升 **+179（R-Z）**、**+188（R-G）**。当前进展（s69final3）：100/100 成功、0 超时、clang 100/100 0 errors、全量测试 EXIT 0；对齐当前样本 1,633/979 函数，R-Z **-238**（W/T/L 581/301/751，deficit 2.554，lines 43.27、gotos 2.26、casts 14.33），R-G **+1,588**（663/100/216，deficit 2.824，lines 36.97、gotos 1.78、casts 10.78）。峰值 RSS **671.52 MiB**（目标 <700 MiB 已达成），`macho-swift/swift-frontend` 7.73s（大 Mach-O <8s 已达成）；同负载背靠背 6 样本 final 墙钟与基线持平或更快。R-Z gotos 2.26 仍高于 <1.5/<1.3 目标，P2-5 旧 CFG 文本 pass 精简、P3-3 统一类型求解/单轮渲染、P3-5 剩余项仍未完成。但深度审计表明，**纯文本后处理已触及收益天花板**，引擎在 **反编译质量、运行耗时、峰值内存与函数覆盖度** 四个维度均存在明显的底层算法瓶颈：

1. **反编译质量**：对 Ghidra 总体领先（`+722`），但仅赢在 macOS Mach-O，在 **所有 ELF / PE 分类均落后于 Ghidra**；对 Zword 仍落后 **`-2145`**，核心差距集中在 **casts（44.17 vs 16.00，2.76×）**、**gotos（3.52 vs 0.83，4.24×）** 与 **lines（61.91 vs 49.08，+26%）**。
2. **CPU 性能**：仅输出 32–512 个函数的大 Mach-O（Swift/ObjC）耗时高达 **14–36s**（`swift-frontend` 35.81s、`iterm2` 26.51s、`sourcekit-lsp` 20.91s、`otty` 16.66s、`The_Unarchiver` 16.34s），根源在于多处 $O(N^2)$ / $O(C \times S)$ / $O(I^2)$ / $O(D \log R)$ 退化、无缓存全符号表 C++ Demangle、单函数最多 **7 轮完整 C 重渲染**、**25+ 趟单函数文本重写** 以及 opt2 新增的 **7 趟全翻译单元扫描**。
3. **内存占用**：`macho-objc/Dictionary` 仅产出 2.68 万行 C 却消耗 **2,022 MiB RSS**，多个样本突破 1 GiB，根源在于 LowIR 未及时释放、8 并发 worker 稠密缓存放大、全镜像 Fixups/语言报告常驻、`boundindex` 1.58 GiB 归并分配以及 `cold_split` 针对稀疏截断边界的越界合并。
4. **函数覆盖度**：`elf-arm64/busybox`（4/783）、`macho-objc/pbcopy`（1/36）、`macho-arm64/jq`（6/76）、`app-bundles/Chrome`（2/5）、`swift-frontend`（32/159,080）覆盖塌缩，源自 `selectFunctions` 静默裁剪、无条件 `Budgeted=true`、`finishRanges` 先于 `addTailScan` 吞并 `.text` 及 `truncateBoundaries` 提前 `break`。

### 总体目标（End-State Targets）

本计划的目标是将上述全部问题按阶段彻底修完，达成以下量化指标：

| 维度 | 当前基线（opt2） | 目标值 | 核心手段 |
|---|---:|---:|---|
| **R-Z 总分（1,661 函数）** | `-2145`（166W/154T/1341L） | **`≥ -400` 甚至转正** | Phase 2 结构化 + Phase 3 类型/数据流重构 |
| **R-Z 均值：casts / gotos / lines** | `44.17` / `3.52` / `61.91` | **`< 20` / `< 1.3` / `≤ 52`** | 统一 SSA 类型约束、整治 `memcpy`、升级 `cStructurer` |
| **R-G 总分（980 函数）** | `+722`（518W/81T/381L） | **`≥ +1200` 且 ELF/PE 全分类转正** | 消除 `memcpy` 噪声 + 补齐 ELF/PE 外部符号解析 |
| **大 Mach-O 最慢单文件耗时** | `35.81s`（`swift-frontend`） | **`< 8s`**（常规大样本 `< 5s`） | Phase 1 根除 $O(N^2)$/$O(C\times S)$/$O(D\log R)$ 与 7× 重渲染 |
| **100 文件峰值 RSS** | `2,022 MiB`（`Dictionary`） | **`< 700 MiB`** | `WithDiscardIR`、稀疏缓存回退、释放全镜像临时结构 |
| **覆盖塌缩样本恢复** | `busybox` 4、`jq` 6、`swift-frontend` 32 | **在 512 函数预算内稳定饱满输出** | Phase 4 修复边界发现、`selectFunctions` 与预算采样 |
| **正确性与稳定性** | 100/100 成功，0 超时，单测全绿 | **保持 100/100 成功、0 超时、单测与 clang 编译测试全绿** | 每 Phase 强门禁回归 |

---

## 2. 对比基线数据与现状诊断

### 2.1 三分对比演进（Scorecard Metrics v4）

| 对比 | 阶段 | 匹配函数 `n` | 总分 `score` | 胜/平/负（W/T/L） | `deficit` 均值 | `lines` | `gotos` | `casts` | `untyped` | `unknowns` |
|---|---|---:|---:|---|---:|---:|---:|---:|---:|---:|
| R-Z | 基线（`1f208f718a`） | 1,661 | `-2324` | 152 / 127 / 1382 | 11.368 | 62.78 | 3.99 | 67.87 | 5.00 | 0 |
| R-Z | t6（`8847c0b78a`） | 1,661 | `-2266` | 158 / 130 / 1373 | 10.178 | 62.40 | 3.99 | 59.53 | — | 0 |
| **R-Z** | **opt2（`15e123de43`）** | **1,661** | **`-2145`** | **166 / 154 / 1341** | **7.801** | **61.91** | **3.52** | **44.17** | **4.98** | **0** |
| Zword 参考 | 同批 1,661 样本 | 1,661 | — | — | — | 49.08 | 0.83 | 16.00 | 13.04 | 1.31 |
| R-G | 基线 | 980 | `+534` | 493 / 72 / 415 | 9.104 | 54.32 | 3.06 | 50.09 | 4.87 | 0 |
| R-G | t6 | 980 | `+607` | 500 / 88 / 392 | 8.000 | 53.97 | 3.06 | 43.96 | — | 0 |
| **R-G** | **opt2** | **980** | **`+722`** | **518 / 81 / 381** | **6.321** | **53.58** | **2.70** | **32.59** | **4.87** | **0** |
| Ghidra 参考 | 同批 980 样本 | 980 | — | — | — | 144.58 | 3.30 | 42.18 | 16.97 | 1.60 |
| Z-G | 基线未变 | 980 | `+1539` | 685 / 100 / 195 | 3.454 | 38.41/144.58 | 0.59/3.30 | 10.30/42.18 | 11.10/16.97 | 0.73/1.60 |

### 2.2 分目录平台拆解（opt2）

| 分类 | R-G (`n`, `score`, W/T/L) | R-G 失分主因 | R-Z (`n`, `score`, W/T/L) | R-Z 失分主因 |
|---|---:|---|---:|---|
| `macho-objc` | 386, **`+468`** (237/27/122) | 全面领先 | 534, `-778` (30/42/462) | casts `-463`, lines `-422`, gotos `-123` |
| `macho-swift` | 357, **`+413`** (222/15/120) | gotos `-2` | 563, `-610` (88/57/418) | casts `-352`, lines `-342`, gotos `-93` |
| `macho-universal` | 41, **`+86`** (30/3/8) | 全面领先 | 62, `-96` (5/2/55) | casts `-51`, lines `-45`, gotos `-30` |
| `elf-arm64` | 74, **`-96`** (6/24/44) | casts `-50`, untyped `-30`, gotos `-18` | 103, `-155` (6/11/86) | casts `-69`, lines `-60`, gotos `-28` |
| `pe-x86` | 29, **`-71`** (0/1/28) | casts `-28`, lines `-27`, gotos `-14`, untyped `-11` | 49, `-73` (2/7/40) | casts `-47`, lines `-44`, gotos `-23` |
| `pe-x86_64` | 40, **`-49`** (8/5/27) | casts `-33`, lines `-16`, gotos `-13` | 80, `-117` (6/2/72) | lines `-62`, casts `-58`, gotos `-22` |
| `app-bundles` | 21, **`-19`** (6/0/15) | casts `-17`, gotos `-12` | 22, `-41` (2/1/19) | lines `-18`, casts `-18`, gotos `-12` |
| `macho-arm64` | 6, **`-7`** (0/1/5) | casts `-5`, gotos `-2` | 46, `-76` (3/5/38) | casts `-44`, lines `-34`, gotos `-26` |
| `elf-x86_64` | 26, **`-3`** (9/5/12) | casts `-19`, gotos `-7` | 122, `-129` (11/17/94) | casts `-92`, lines `-78`, gotos `-59` |
| `elf-x86` | —（Ghidra 超时） | — | 20, `-8` (8/1/11) | casts `-12`, lines `-8`, gotos `-8` |
| `pe-packed` | —（Ghidra 超时） | — | 60, `-62` (5/9/46) | casts `-43`, lines `-39`, gotos `-10` |

### 2.3 典型函数对比剖析（`elf-arm64/cat` `0x22d4`）

直接对照 `reify-final2-out/elf-arm64__cat.c` 与 Zword 输出中的同一函数 `0x22d4`（GNU coreutils `error_tail`）：

- **Zword 输出**：26 行、**2 个 cast**、0 `goto`、0 `memcpy`、0 死 spill；完整还原参数类型 `(uint32_t x0, uint32_t x1, const char *x2, uint128_t *x3)`、结构体成员读写 `v3->field_28`/`v3->field_30` 及外部符号 `__vfprintf_chk`/`__overflow`/`fflush_unlocked`/`exit`/`error_message_count`。
- **Reify 输出**：存在 5 类典型算法级噪声：
  1. **强行 `memcpy` staging**：`{ void * __reify_lv = 0; memcpy(&__reify_lv, (((uint8_t *)(v2145)) + 0x28), 8); v2149 = (__reify_lv); }`；
  2. **死 callee-saved prologue spill**：`(*(uint64_t *)((frame - 0x50))) = v2052; (*(uint64_t *)((frame - 0x48))) = v2053;`（`v2052`/`v2053` 仅为 `0` 初始化）；
  3. **32 位掩码与未折叠位测试**：`(p1 & 0xffffffffULL) == 0`，以及相邻函数 `0x2380` 中的 `(!((((((uint64_t)((uint64_t)((int32_t)(v2239)))) >> 0x1fULL) & 0x1ULL) == 0)))`（本质是 `(int32_t)v2239 < 0`）；
  4. **指针↔整数域乒乓**：`if ((uint64_t)(v2149) < (uint64_t)(v2152))`、`(*(uint8_t *)(uintptr_t)(v2149)) = 0xaU;`、`__reify_v128_load((uintptr_t)((((uintptr_t)(p3)) + 0x10ULL)))`；
  5. **外部 PLT/GOT 符号未还原与同构结构体冗余**：调用输出为 `sub_0x1e48`/`sub_0x1f68`/`sub_0x1c38`；文件头部输出 12 份字段完全相同的 `recovered_stack_0x20_5..15`。

对 5 个代表性样本（`elf-x86_64/ls`、`elf-arm64/cat`、`pe-x86_64/cmd.exe`、`macho-objc/launchd`、`macho-swift/iterm2`，合计 16.2 万行）做剩余 cast 分布统计，前 7 名几乎完全由**类型域失配 + 原始字节指针算术**驱动：`(uint64_t)` 15,814、`(uintptr_t)` 14,508、`(uint64_t *)` 6,860、`(uint32_t)` 6,038、`(uint8_t *)` 5,515、`(int32_t)` 2,677、`(uint32_t *)` 2,096，同时含 **8,126 次 `memcpy(`** 与 **6,834 个 `goto`**。

### 2.4 性能、内存与覆盖度 Top 异常样本（opt2）

> 注：`reify-final2-out` 运行期间宿主机并发存在其他重负载（`loadavg≈12`），因此总墙钟 `181.4s (t6) → 278.6s (final2)` 不可直接等价为 opt2 回归，但以下单文件耗时与 RSS 异常由算法与内存模型本身主导（t6 空闲期同批样本峰值 RSS 同样为 `2,051.9 MiB`，`sourcekit-lsp` 16.78s、`swift-package` 10.19s、`iterm2` 10.05s）。

| 样本 | t6 耗时 | opt2 耗时 | opt2 RSS | 输出行数 | 输出/总函数数 | 主导瓶颈 |
|---|---:|---:|---:|---:|---:|---|
| `macho-swift/swift-frontend` | 6.97s | **35.81s** | **1,227.4 MiB** | 107,804 | **32 / 159,080** | `boundindex` $O(N^2)$、全符号表 C++ Demangle + $O(C\times S)$ VTable、Swift/ObjC 全解析、预算截断 |
| `macho-swift/iterm2` | 10.05s | **26.51s** | 817.5 MiB | 25,485 | 507 / 136,019 | `boundindex` $O(N^2)$、Mach-O Fixups、Swift+ObjC 双解析、7× C 重渲染 |
| `macho-swift/sourcekit-lsp` | 16.78s | **20.91s** | 459.7 MiB | 26,074 | 512 / 136,872 | 同上 + 全符号表 RTTI Demangle |
| `macho-swift/otty` | 7.64s | **16.66s** | 740.1 MiB | 56,728 | 510 / 81,230 | 同上 + 7 趟 `simplifyRenderedC` |
| `macho-objc/The_Unarchiver` | 4.37s | **16.34s** | 694.4 MiB | 16,976 | 512 / 3,794 | ObjC 全量解析 + `structrecover` + 25+ 文本 pass |
| `macho-objc/Dictionary` | 4.9s | 4.81s | **2,022.3 MiB** | 26,832 | 512 / 2,090 | LowIR+SSA+Machine+8×Worker 稠密缓存 + `__DATA_CONST` 抓取 + `cold_split` 越界合并 |
| `elf-arm64/busybox` | — | 0.20s | 108.1 MiB | 91 | **4 / 783** | `Budgeted=true` + `finishRanges` 吞并 `.text` + `selectFunctions` 丢弃表驱动函数 |
| `macho-arm64/jq` | — | 0.15s | 131.3 MiB | 2,121 | **6 / 76** | `selectFunctions` 丢弃间接回调/分发表函数 |
| `macho-objc/pbcopy` | — | 0.20s | 100.7 MiB | 237 | **1 / 36** | `finishRanges` 吞并 + `isARM64LeafCandidate` 漏 `BR` stub + `selectFunctions` |

### 2.5 执行链路与瓶颈分布总览

```mermaid
flowchart TD
    A["CLI: reify lift --mode source --raw"] --> B["Layer 1: Loader + Language + Boundary\n(Mach-O Fixups / 8x Detect / Swift+ObjC / boundindex O(N^2) / arm64 tailScan)"]
    B --> C["Layer 2a: asm2lowir\n(cold_split 越界合并 / eh.go 重解析+线性FDE / truncateBoundaries)"]
    C --> D["Layer 2b: LowIR Passes + lowir2ssa\n(stackcanary O(I^2) / AVL+O(D)支配 / pPartitionIndex O(K^2) / FIFO中断 / 子字转发受限)"]
    D --> E["Layer 3: structrecover + ssa2source/pass\n(VTableInfoOf O(C*S) / KnownClassScopes 3xDemangle / offset-0冲突 / 1-bit InferTypes)"]
    E --> F["Layer 4: csource Structurer + C Emitter\n(cStructurer while/do-while硬伤 / maybeUnalignedAccess强memcpy / 7轮重渲染 / 25+文本pass / 7趟simplifyRenderedC)"]
    F --> G["Raw C Output\n(高casts / 高gotos / 2GiB峰值RSS / 低覆盖)"]
```

---

## 3. 全流水线算法瓶颈详细清单

### 3.1 Layer 1：加载器、语言元数据与函数边界发现

| 编号 | 位置 | 符号 / 逻辑 | 复杂度 / 行为 | 影响 |
|---|---|---|---|---|
| **L1-1** | `loader/arch/internal/boundindex/index.go:21-56` | `(*Index).Add`, `Flush` | 每 64 次插入触发全量分配并线性归并，**$O(N^2)$** 时间与分配 | 15.9 万函数 ARM64 镜像（`swift-frontend`）归并 2,485 次，产生约 **1.58 GiB** 堆分配抖动 |
| **L1-2** | `core/ssa2source/csource/model.go:260-263`<br>`core/structrecover/classes.go:567`<br>`core/symbol/symbol.go:499-550` | `loadRecovered` → `VTableInfoOf`<br>`KnownClassScopes` → `metadataScope` | 回调内每次重建 `NewVTableIndex` 扫全符号表：**$O(|Classes| \times |Symbols|)$**；无缓存对全量 `_ZTV`/`_ZTI`/`_ZTS` 调 `cpp.Demangle`（每类 3×） | `swift-frontend`/`sourcekit-lsp` 等 C++/Swift 大镜像数秒级纯浪费 CPU |
| **L1-3** | `core/ssa2source/csource/model.go:192-238`<br>`core/ssa2source/csource/emit_ssa.go:228-238` | `loadRecovered` 重定位提示<br>`syntheticIR` | `len(Functions) > 64` 时将全镜像 `Relocations` 拷贝 2–3 份并建 3 套索引；`<= 64` 时因 `syntheticIR` 留空 `Size`/`Blocks` 导致窗口过滤得 0 条 | 512 函数 lift 下巨量内存与 CPU；≤64 函数丢失重定位提示 |
| **L1-4** | `loader/arch/arm64/boundaries.go:53-171, 370-377, 563-678` | `DiscoverBoundaries`, `addTailScan`, `regionData`, `isInsideKnownFunction` | 无视 `MetadataOnly`/`largeWellIndexed`；遇间隙将整块 `__TEXT`（100–250 MiB）拷贝入堆并每 4B 试解码最多 32 条指令；非预算模式线性扫 `s.entries`（**$O(I \times N)$**） | 大 ARM64 Mach-O 100–250 MiB 额外堆占用与无谓解码 |
| **L1-5** | `loader/fileformat/macho/macho.go:99, 171, 335`<br>`loader/fileformat/macho/fixups.go:205-212, 296-470` | `LoadProfile`, `NewFatFile`, `parseChainedFixupsDetailed` | 忽略 `Skip*`；Fat 二进制加载全部架构 slice；逐 8B 读全数据段（8 MiB `pageCache` 抖动）并双份保留 `PointerFixups`（64–200+ MiB 永不释放） | 启动慢 + 持续抬高 RSS |
| **L1-6** | `loader/language/language.go:112-200`<br>`loader/language/objc/parse.go:714`<br>`loader/language/golang/golang.go:53`<br>`loader/language/rust/plugin.go:22-90` | `language.Inspect`, 8× `Detect`, `Swift/ObjC RecoverWithDetail` | 命中 `ConfidenceCertain` 仍跑完 8 个探测器（含对非 Go 调 `debug/buildinfo.Read`、Rust 读 4 MiB rodata）；全量解析并永久持有 `*swift.Report`/`*objc.Report`；`parseProtocolLists` $O(P^2)$ 去重 | 大 Swift/ObjC 镜像启动延迟与永久 RSS 占用 |
| **L1-7** | `cmd/reify/cli.go:786-790`<br>`core/asm2lowir/cold_split.go:467-512`<br>`core/ssa2source/csource/emit_ssa.go:3050-3123, 7474`<br>`core/asm2lowir/eh.go:19-74, 116-127` | `lift`（未设 `WithDiscardIR`）<br>`coldFragmentRegion`<br>`initDenseCaches`<br>`buildArtifactEHIndex`/`lookupFDE` | LowIR+SSA+Machine+StructRecover+8 并发 worker 稠密缓存（58B×span，上限 930 MiB）同时驻留；`cold_split` 用截断边界误合并最多 16×64 KiB 代码；`eh.go` 重复解析且 `lookupFDE` 回退 $O(F)$ 线性扫描 | **2,022 MiB RSS**（`Dictionary`）的直接成因 |
| **L1-8** | `core/ssa2source/csource/emit_ssa.go:461-667`<br>`core/asm2lowir/asm2lowir.go:686-795`<br>`loader/arch/arm64/boundaries.go:87-94, 635-656` | `selectFunctions`, `discover`, `truncateBoundaries`, `finishRanges` | `selectFunctions` 只要从 `main` 命中 ≥2 函数就静默丢弃所有表驱动/ObjC 函数；`asm2lowir.go:779` 无条件 `Budgeted=true` 使下方阈值判断成死代码；`finishRanges` 在 `addTailScan` 前拉长吞并 `.text`；`truncateBoundaries` 按比例缩放且遇超大函数直接 `break` | `busybox`(4/783)、`pbcopy`(1/36)、`jq`(6/76)、`Chrome`(2/5)、`swift-frontend`(32/159k) 覆盖塌缩 |

### 3.2 Layer 2：Lifting（`asm2lowir`）与 LowIR → SSA（`lowir2ssa`）

| 编号 | 位置 | 符号 / 逻辑 | 复杂度 / 行为 | 影响 |
|---|---|---|---|---|
| **L2-1** | `core/lowir2ssa/lowir2ssa.go:6004-6021`<br>`core/lowir2ssa/memory_index.go:723-744`<br>`core/lowir2ssa/loops.go:51-138, 228-239` | `blockDominates`, `combineAnchorBlock`, `analyzeLoops` | `blockDominates` 线性沿 `idom` 上爬 **$O(D)$**，在每次持久化 AVL `makeRegNode` 中最多调 4 次，将 $O(\log R)$ 放大为 **$O(D \log R)$**；`loops.go` 同样 **$O(E \cdot D) + O(L \cdot V)$** | 大 CFG 函数内存数据流与循环分析急剧变慢 |
| **L2-2** | `core/lowir2ssa/memory_index.go:371-473, 920-965` | `pPartitionIndex.insert/delete`, `queryMayOverlap`, `equalPRegMap` | 每次增删整表克隆 `buckets` map（**$O(K^2)$**）；不同基址时遍历全部其他桶（$O(R)$）；树形不一致时展平为两切片比较 | 指针基址多的函数出现二次方拷贝与大量 GC 分配 |
| **L2-3** | `core/lowir2ssa/memory_forward.go:45-70, 256-274`<br>`core/lowir2ssa/memory.go:774-863` | `hasOverlappingWrite`, `hasOverlappingStackArgWrite`, `planMemoryJoins` | 每次 load 线性扫全函数所有 `BlockEffects`（**$O(I^2)$**）；`planMemoryJoins` 对每个循环携带键线性扫 `Regions` 与 `BlockEffects` | 大函数负载转发二次方耗时 |
| **L2-4** | `core/lowir2ssa/pass/stackcanary.go:19-34, 194-352, 931-971, 1066-1220`<br>`core/lowir2ssa/pass/stackframe.go:85, 97, 381-403`<br>`core/lowir2ssa/pass/valuekey.go:15-31` | `RemoveStackCanary`, `scanGlobal`, `singleUserIntrinsic`, `branchOn`, `deadCodeElimination`, `blockUsesFrameBase`, `valueKey` | 无 canary 仍跑完整 `scanGlobal`；`singleUserIntrinsic`/`branchOn`/`deadCodeElimination` 均为 **$O(I^2)$**，`blockIndex` 为 $O(V)$ 线性扫描；`blockUsesFrameBase` 每块调两遍且内部 **$O(G^2 \cdot I_g)$**；`valueKey` 每次新建 2 个 map 无复用 | 每个函数必经的 LowIR 热点 |
| **L2-5** | `core/lowir2ssa/memory_df.go:548-680`<br>`core/lowir2ssa/memory_addr.go:478-643`<br>`core/lowir2ssa/lowir2ssa.go:7016-7684`<br>`core/lowir2ssa/phi_opt.go:438-823` | `solveMemoryDataflowIndexed`, `computeStaticFrameOffsets`, `propagateInterproceduralArity`, `simplifyFunctionPhis` | 内存数据流用 FIFO 而非 RPO，易打爆 `16V+256` 触发 **`Aborted=true`** 放弃全函数转发；静态帧偏移、跨过程 arity 均为无工作表全扫 **$O(V\cdot I)$** / **$O(F\cdot|\text{Calls}|)$**；PHI 化简外层循环重跑 Tarjan 且递归存在深栈风险（**$O(P^2)$**） | 性能劣化 + 触发 `Aborted` 后 C 输出暴增栈重载 |
| **L2-6** | `core/lowir2ssa/lowir2ssa.go:1340-1444, 2544, 2987, 5766` | `resetFunctionState`, `recordStoreFact`, `castType`, `sameRegisterInput` | `memoryReadIDs`/`scalarMemReadIDs` 跨函数永不重置；`valueKeyMemo` 用 `clear` 保留峰值桶；每条 `OpStore` 发射死 `ConstInst(0)`；热路径用 `.String()==.String()` 判类型相等 | 内存泄漏 + 无谓指令膨胀 + 字符串分配 |
| **L2-7** | `core/lowir2ssa/lowir2ssa.go:224-237, 590-600`<br>`plan.go:199` | `PreparePart`（`NativeSelect` 失效）、`PassDropDeadFlags` 顺序 | `PreparePart` 忽略 `NativeSelect`，使流式路径把 `cmov`/`csel` 拆为 3 块 + 1 PHI；`PassDropDeadFlags` 排在 `SplitSelect`/`DuplicateReturns` 之后导致死标志 select 被拆成死控制流菱形 | 直接制造冗余 `if/else`、`goto` 与死临时变量 |
| **L2-8** | `core/lowir2ssa/memory_forward.go:380-405`<br>`core/lowir2ssa/lowir2ssa.go:5360-5372`<br>`core/lowir2ssa/memory_df.go:635`<br>`core/lowir2ssa/phi_opt.go:220-231` | `decideLoadForward`, `reusesLoadMarker`, `frameAddressEscapes`, `computeRegisterLiveness` | 除 `4→2` 外禁用所有子字转发（`extractSubword` 已支持 `<=8B`）；禁用 int/float 位转换转发与 C 模式 load-marker 转发；`frameAddressEscapes` 单布尔导致任意局部变量取址就清空全部调用点栈转发；`OpCall` 处不 kill caller-saved | 直接推高栈重载、staging `memcpy`、冗余 PHI 与行数 |
| **L2-9** | `core/lowir2ssa/pass/stackframe.go`<br>`core/asm2lowir/annotate.go` & loader PLT/GOT 符号解析 | Callee-saved 死 spill、ELF ARM64/PE 外部符号 | prologue/epilogue callee-saved 寄存器（如 ARM64 `x29`/`x30`/`x19`）写栈未识别清除；部分 ELF ARM64/PE 外部调用未映射为符号名（`sub_0x1e48` 而非 `__vfprintf_chk`） | 直接导致 `elf-arm64`/`pe-x86` 在 R-G 和 R-Z 上大失分 |

### 3.3 Layer 3：结构体恢复与类型推断

| 编号 | 位置 | 符号 / 逻辑 | 复杂度 / 行为 | 影响 |
|---|---|---|---|---|
| **L3-1** | `core/structrecover/recover.go:1205-1333, 3695-3806, 4588-4848`<br>`core/structrecover/refine.go:59-145, 284-379`<br>`core/structrecover/stack.go:248-326` | 候选合并、`trimArrayBase`、`splitOverlaps`、`indexCallSiteBases`、`buildStack` | `byOffset[0]` 几乎碰撞全部结构体，退化为 **$O(C \cdot M \cdot (F \log F + |M_L||M_R|))$**；`trimArrayBase` **$O(F^2)$**（上限 4096 项）；`splitOverlaps` 8 趟 $O(F^2)$；循环内反复拼 `Signature()` 字符串；`buildStack` 重复排序 | 大程序 `structrecover` CPU 与分配热点 |
| **L3-2** | `core/ssa2source/csource/emit_ssa.go:8378-8394`<br>`core/ssa2source/csource/indexed_access.go:46-52` | `maybeUnalignedAccess`, `noteRawAccess` | 对非结构体、非帧且 `width >= 2` 的几乎全部指针访问返回 `true`（即使自然对齐 offset 0），强行生成 `{ T __reify_lv; memcpy(...); }`；且 `noteRawAccess` **主动清空 `elementUses[base].pointee`**，阻止指针收敛为 `T *` | **Casts（44.17）与 `memcpy` 膨胀的头号根因** |
| **L3-3** | `core/ssa2source/pass/infer.go`<br>`core/ssa2source/pass/return_types.go:48-57` | `InferTypes`, `RefineReturnTypes` | 仅做 1-bit `ptr` vs `non-ptr` 推断；返回值强收口到 4 个粗桶（`null`/`ptr64`/`i64`/`any`），不传播整数宽度（`i8/i16/i32/i64`）、有符号性、浮点、具体 `T*`/结构体指针 | 指针↔整数域失配、`uint64_t` 兜底与 `(p0 & 0xffffffffULL)` 泛滥 |
| **L3-4** | `core/ssa2source/csource/emit_ssa.go:6230-6250`<br>`core/ssa2source/csource/cast_policy.go:304-318`<br>`core/ssa2source/csource/structure_c.go:1933, 2117` | 指针算术、`callArgText`、`switch` 表达式、位测试输出 | 指针加减/比较/位运算普遍包 `(uintptr_t)`/`(uint64_t)`；`switch ((uint64_t)(...))` 无条件强转；符号位移位测试与双否定未折叠 | 剩余 `(uint64_t)`/`(uintptr_t)` 占总 cast 近半 |
| **L3-5** | `core/structrecover/stack.go` & `render.go` | 栈结构体命名与输出 | 多个完全同构的 `recovered_stack_0x20_5..15` 重复定义输出，未做结构等价去重 | 抬高文件头部冗余与结构体引用类型分裂（引入不必要指针强转） |

### 3.4 Layer 4：控制流结构化、C 代码发射与文本后处理

| 编号 | 位置 | 符号 / 逻辑 | 复杂度 / 行为 | 影响 |
|---|---|---|---|---|
| **L4-1** | `core/ssa2source/csource/emit_ssa.go:3354-3386`<br>`core/ssa2source/csource/integer_view.go:93-164` | `e.function` 6 轮重渲染循环、`planIntegerViews` | 用“渲染完整 C 文本 → 正则扫文本投票 → 重置重渲染”替代 IR 级类型推断，单函数最多执行 **7 遍完整 C 代码生成** | 极大放大 `csource` CPU 与临时字符串内存 |
| **L4-2** | `core/ssa2source/csource/emit_ssa.go:3391-3425`<br>`core/ssa2source/csource/copy_liveness.go:27-276`<br>`guards.go:46-53`, `crossed_arms.go:100-116`, `share_join.go:99-171`, `dead_copies.go:196-203` | 25+ 趟单函数文本重写、`mergeCopyNames`、`remapSourceRanges` | 每函数串行 25+ 次字符串扫描/编辑/重建；4 处二次方扫描 `sourceRanges`；`copy_liveness` 在文本上重建行级 CFG 做 **$O(|CopyVars|\cdot|Lines| + |CopyVars|^2)$** 活跃分析 | 大函数发射与清洗耗时高且规则脆弱难维护 |
| **L4-3** | `core/ssa2source/csource/simplify.go:243-263, 327-365`<br>`core/ssa2source/csource/emit_ssa.go:183, 199, 213` | `simplifyRenderedC`, `collectStagingCastEdits`, `spanContains` | 对整份 5+ MB 翻译单元连续执行 **7 趟** `codeSpans` + 全量字符串拷贝；`spanContains` 线性扫描 spans 导致 **$O(\text{Matches} \times \text{Spans})$** | 整文件后处理退化为显著 CPU + 内存峰 |
| **L4-4** | `core/ssa2source/csource/inline_policy.go:33`<br>`core/ssa2source/csource/structure_c.go:207`<br>`core/ssa2source/csource/phi_coalesce.go:278-584` | `dominance.Build` vs `computeCHKDom`<br>`planPhiEdgeNames` (`phiRenameBlocked`) | 每函数重复计算 2 次支配树；`planPhiEdgeNames` 嵌套遍历同块所有 PHI 边，复杂度 **$O(|Phis|^2 \cdot |Preds|^2) + O(|Phis|\cdot|Preds|\cdot|Insts|)$** | 大汇聚块函数性能退化 |
| **L4-5** | `core/ssa2source/csource/structure_c.go:206, 1024-1070, 1168-1450, 1595-1645`<br>`core/ssa2source/csource/inline_policy.go:186-239`<br>`core/ssa2source/csource/live_uses.go:166` | `cStructurer` (`emitLoop`, `isCleanHeaderBlock`, `canContinueAtMerge`, `megaCFG`)<br>`planSimpleLoadInlining`, `canInlineAtUses` | ① `while(cond)` 要求 `len(header.Phis)==0`（几乎全退化为 `while(1)+break`）；② `do-while` 只查 `latch==header` 却又要求 `len(blocks)>1`（自相矛盾，1 块与多块全漏）；③ `isCleanHeaderBlock` 禁 load 阻止 `p && p->x` 折叠；④ 严格单前驱/`idom==owner` 门控 + 无小块尾复制；⑤ `>2048` 块关闭 `computePostDom`；⑥ 保守内联物化大量单次 load 临时变量 | **Gotos（3.52 vs 0.83）与 Lines（61.91 vs 49.08）差距的核心根因** |

---

## 4. 全量分阶段修复计划（Master Implementation Plan）

> **原则**：遵循仓库 `docs/performance.md` 正确性优先门禁——不靠跳过解码、删诊断或压低覆盖换性能；每一 Phase 均可独立提交、独立测试、独立出基准对比报告。

```mermaid
flowchart LR
    P0["Phase 0\n纯净基线与 pprof 剖析"] --> P1["Phase 1\n纯算法复杂度与 RSS 热点清零\n(零语义风险)"]
    P1 --> P2["Phase 2\n控制流结构化器升级\n(主攻 Gotos & Lines)"]
    P1 --> P3["Phase 3\nSSA 数据流与统一类型系统重构\n(主攻 Casts & 消除 7x 重渲染)"]
    P2 --> P4["Phase 4\n边界发现与覆盖度策略修复"]
    P3 --> P4
    P4 --> FV["Final Gate\n100 语料全跑 + 评分 + clang 验证 + 文档回填"]
```

---

### Phase 0：纯净性能基线与 pprof 热点量化

| 任务 ID | 工作内容 | 输出与验收标准 |
|---|---|---|
| **P0-1** | 在宿主机空闲条件下，采集 6 个代表性样本（`swift-frontend`、`iterm2`、`The_Unarchiver`、`Dictionary`、`elf-x86_64/ls`、`elf-arm64/cat`）的 CPU pprof、Heap inuse/alloc_space pprof、wall time 与 RSS；输出写入 `/mnt/data/scan-outputs/<run-id>/{cpu,mem,goroutine}/`。 | 产出基线 `summary.md`，量化 L1/L2/L3/L4 实际 CPU 与内存占比，锁定各 Phase 预期收益权重。 |
| **P0-2** | 固化自动化回归脚本（在空闲态复用 `score_compare.py` + `scripts/ssa-test.sh` + clang 编译测试），作为后续 Phase 1–4 的统一门禁。 | 脚本一键可复现，无残留后台进程。 |

---

### Phase 1：纯算法复杂度与内存热点全面修复（零语义变更）

**目标**：在不改变反编译逻辑语义的前提下，彻底清零所有 $O(N^2)$ / $O(C\times S)$ / $O(I^2)$ / $O(D\log R)$ 退化与主要 RSS 放大器，把大 Mach-O 耗时降至现状的 25–40%，峰值 RSS 从 `2,022 MiB` 压至 `< 700 MiB`。

| 任务 ID | 对应缺陷 | 目标文件与改造方案 | 验收与单测 |
|---|---|---|---|
| **P1-1** | L1-1 | `loader/arch/internal/boundindex/index.go`：`Add()` 仅追加至 `pending`，移除每 64 次插入自动 `Flush()`；仅在 `Next()`/`Contains()`/`Flush()` 等查询边界按需排序去重归并（对齐 x86 策略）。 | 新增 20 万地址基准单测，alloc 降 >95%，结果位级等价。 |
| **P1-2** | L1-2, L1-3 | `core/ssa2source/csource/model.go` + `core/structrecover/classes.go` + `core/symbol/symbol.go`：<br>1. `NewVTableIndex(artifact)` 提到 `loadRecovered` 闭包外一次构建，并在 `VTableIndex` 内按类名后缀建 map（消除 `ztc`/`thunks` 线性扫与 `virtualBaseOffset` 全符号扫）；<br>2. `KnownClassScopes`/`ClassSpelling` 加 `scope -> spelling` memo 缓存，并按需仅对当前 lifted 函数引用到的 RTTI/符号触发 `cpp.Demangle`；<br>3. `syntheticIR` 补齐函数地址区间，放宽/统一窗口化重定位传递，消除 >64 函数时的 3× 全表拷贝。 | 单测覆盖 C++ 虚表/多继承恢复结果一致；`swift-frontend` 模型构建耗时下降 >80%。 |
| **P1-3** | L1-4 | `loader/arch/arm64/boundaries.go`：对 `MetadataOnly || largeWellIndexed`（如含完整 `LC_FUNCTION_STARTS` 的大 Mach-O）跳过 `addTailScan` 与全 `__TEXT` 堆拷贝；`isInsideKnownFunction` 改用有序切片二分查找替代线性遍历 `s.entries`。 | 新增 ARM64 大索引边界单测；确认大 Mach-O 不再整段复制 `__TEXT`。 |
| **P1-4** | L1-5, L1-6 | `loader/fileformat/macho/{macho,fixups}.go` + `loader/language/language.go` + `objc/parse.go`：<br>1. `macho.LoadProfile` 正确透传 `Skip*`；Fat 二进制仅解析目标架构 slice 的 symtab/load commands；<br>2. `parseChainedFixupsDetailed` 按页块批量读取（减少 8B `ReadAt` 与锁抖动），直接写入单一结构避免双份 `PointerFixups` 拷贝，在 `language.Inspect` 完成后按需释放无用临时映射；<br>3. `language.Inspect` 命中 `ConfidenceCertain` 后跳过不兼容探测（非 Go 不调 `debug/buildinfo.Read`、非 Rust 不读 4 MiB rodata）；`objc/parse.go:714` 协议去重改为 map；`--mode source --raw` 释放不需要的完整 `*swift.Report`/`*objc.Report` 明细。 | 全量 `loader/...` 单测通过；验证 Swift/ObjC 符号恢复与 `inspect` 输出不变。 |
| **P1-5** | L1-7 | `cmd/reify/cli.go` + `core/asm2lowir/eh.go` + `core/ssa2source/csource/emit_ssa.go`：<br>1. `reify lift --mode source --raw` 开启 `WithDiscardIR()`，SSA 构建后立即释放 LowIR；<br>2. `eh.go` 复用 `artifact.Hints.EHFrame` 并对 `allFDEs` 排序后改二分查找 `lookupFDE`；<br>3. `initDenseCaches` 在 `span > maxDenseSpan` 或极稀疏（`span > 8*count && span > 65536`）时自动回退至紧凑 map，且不保留超大切片容量，避免 8 worker 乘数爆 RSS；<br>4. `--raw` 跳过无用的 `Result.Data` 字节拷贝，且提前评估 `InlineDataLimit` 避免先全量抓进内存再转 external。 | `Dictionary` 峰值 RSS 实测下降 >50%；全量 `reify/...` 单测通过。 |
| **P1-6** | L2-1 | `core/lowir2ssa/{lowir2ssa,loops,memory_index}.go`：在 `converter` 上基于 `c.idom` 一次性构建 Euler tour `(domIn, domOut)`（复用 `phi_opt.go:863` 算法），使 `blockDominates` 降为 **$O(1)$**；`loops.go` 复用 $O(1)$ 支配检查，并用局部排序替代每循环 $O(V)$ 全块扫描。 | `lowir2ssa` 支配/循环/内存索引单测全绿；大 CFG 基准显著提速。 |
| **P1-7** | L2-2, L2-3 | `core/lowir2ssa/{memory_index,memory_forward,memory}.go`：<br>1. `pPartitionIndex` 用持久化树或按桶 COW 切片/只读共享索引替代每次整表克隆 `buckets` map；<br>2. 为 `BlockEffects` 建立按空间/槽位区间的倒排索引，消除 `hasOverlappingWrite` / `hasOverlappingStackArgWrite` 的 $O(I^2)$ 全块扫描与 `planMemoryJoins` 线性扫描；<br>3. `equalPRegMap` 改为流式迭代器/栈式遍历比较，零切片分配。 | `memory_*_test.go` 全部通过，大函数内存数据流时间与分配数显著下降。 |
| **P1-8** | L2-4 | `core/lowir2ssa/pass/{stackcanary,stackframe,valuekey}.go`：<br>1. `stackcanary.go` 快速预检是否含任何 TLS/canary/stack_chk 特征再跑 `scanGlobal`；构建 `blockID -> index` map、单趟 def-use 索引替换 `singleUserIntrinsic`/`branchOn`，并将 `deadCodeElimination` 改为 worklist；<br>2. `valuekey.go` 支持单 pass 内共享/复用 `valueKeyer` 缓存；<br>3. `stackframe.go` 合并重复的 `blockUsesFrameBase` 调用，并用倒排 `slot -> loads` 替代 $O(G^2 \cdot I_g)$ 扫描。 | `stackcanary_test.go`、`stackframe*_test.go` 全通过，无回归。 |
| **P1-9** | L2-5, L2-6 | `core/lowir2ssa/{memory_df,memory_addr,lowir2ssa,phi_opt}.go`：<br>1. `solveMemoryDataflowIndexed` 改为 **RPO 优先级工作表**（替代 FIFO），显著减少迭代次数并避免误触发 `Aborted=true`；<br>2. `computeStaticFrameOffsets` 与 `propagateInterproceduralArity` 改为 RPO 工作表 + 预计算每块 kill 掩码 + 反向调用图工作表；<br>3. `simplifyFunctionPhis` 改为单工作表增量触发 + 迭代版 Tarjan + 批量压缩 `blk.Phis`；<br>4. `resetFunctionState` 重置 `memoryReadIDs`/`scalarMemReadIDs` 并按上限缩容 `valueKeyMemo`；`recordStoreFact` 改用块指令位置索引，停止每条 `OpStore` 发射死 `ConstInst(0)`；类型判等增加指针相等快路径，地址解析加 memo。 | `lowir2ssa` 全量单测通过；验证复杂函数 `df.Aborted` 次数归零或大幅下降。 |
| **P1-10** | L3-1 | `core/structrecover/{recover,refine,stack}.go`：<br>1. 候选合并改用多特征签名/尺寸+非零偏移优先分桶，消除 offset-0 全表退化，缓存 `Members` 集合避免双循环；<br>2. `trimArrayBase` 改为基于偏移差频率/哈希表或步长聚类，消除 $O(F^2)$（4096 项）；<br>3. `refine.go` 缓存 `Signature()`，`indexCallSiteBases` 外提 `classesOf`，`buildStack` 合并单次排序。 | `structrecover/...` 全单测通过；大程序恢复耗时下降。 |
| **P1-11** | L4-3, L4-4 | `core/ssa2source/csource/{simplify,inline_policy,structure_c,phi_coalesce,guards,crossed_arms,share_join,dead_copies}.go`：<br>1. `simplifyRenderedC` 合并为**单趟词法扫描 + 单次 edit 合并应用**（7 趟 → 1 趟），`spanContains` 改二分查找（$O(\log|\text{Spans}|)$）；<br>2. `planInlining` 与 `cStructurer` 共享同一份支配树；<br>3. `planPhiEdgeNames` 预建 `block` 级 PHI 边使用计数 map 消除 $O(|Phis|^2 \cdot |Preds|^2)$；<br>4. `sourceRanges` 相关查找改用有序二分定位（消除 `guards`/`crossed_arms`/`share_join`/`dead_copies` 4 处二次方扫描）。 | `csource/...` 全单测通过，`simplify_test.go` 与 SourceMap 测试全绿；`otty`/`swift-frontend` C 发射阶段显著提速。 |

---

### Phase 2：控制流结构化器升级（主攻 Gotos `3.52 → <1.3`、Lines `61.9 → ~50`）

**目标**：从 CFG 算法层面替代脆弱的文本补丁，系统性降低 `goto`、冗余 `while(1)` 与控制流样板行数。

| 任务 ID | 对应缺陷 | 改造方案 | 验收与量化目标 |
|---|---|---|---|
| **P2-1** | L4-5 (循环) | **修复 `while (cond)` 与 `do-while` 恢复**（`csource/structure_c.go:1282-1450`）：<br>1. 放宽 `while (cond)` 对 `len(header.Phis) == 0` 的硬限制：当 header 仅含循环条件表达式与可在入口前/latch 末尾安全发射的 PHI 边赋值时，直接生成 `while (cond) { ... }`（必要时支持 `for (init; cond; step)` 识别）；<br>2. 修复 `do-while` 判定中 `latch == header` 与 `len(lp.blocks) > 1` 的自相矛盾 bug，同时支持 **1 块自环** 与 **多块单入口单出口 `do { ... } while (cond);`**（header 无条件进循环体、latch 末尾条件跳回 header）；<br>3. 循环体内未随主路径输出的块按支配/拓扑序结构化嵌套，避免一律平铺到 `while(1)` 尾部加 label。 | 新增 1-block/multi-block `do-while`、带 PHI `while` 与嵌套循环单测；全语料 `while(1)` 与循环 `goto` 大幅下降。 |
| **P2-2** | L4-5 (短路) | **支持含安全只读 load 的短路 `&&`/`||` 折叠**（`structure_c.go:1213-1280, 1595-1645`）：<br>放宽 `isCleanHeaderBlock`，允许包含无副作用纯只读内存加载（且不跨越任何 store/call，长度受控）的条件块参与短路条件合成，直接恢复 `if (p != NULL && p->flag == 0)` 与多条件链。 | 新增 `p && p->field` 短路折叠与副作用隔离单测（保证不会提升跨 store 的 load 或引发空指针提前解引用）。 |
| **P2-3** | L4-5 (区域精化) | **受控 CFG 级小块尾复制 + 广义提前退出 / 共享清理块结构化**：<br>1. 在结构化前/中对仅含 1–3 条语句（如 `return expr;`、简单赋值+`return`、无副作用清理）且无循环回边的共享汇合块做 CFG 级尾复制（受总复制预算约束，防代码膨胀），直接消除大量共享 `return`/`error` 的 `goto`；<br>2. 放宽 `canContinueAtMerge` 对 `idom[merge] == block` 的僵化要求：允许一侧分支终止（`return`/`break`/`continue`/`noreturn`）时另一侧自然顺序直落（消除 `else` 缩进与 `goto`）；<br>3. 对多出口循环引入结构化 `break` 路由或出口状态精化（参考 DREAM/Phoenix 区域归约思想）。 | 匹配函数 R-Z `gotos` 均值从 `3.52` 降至 **`< 1.5`**，R-G `gotos` 稳定领先 Ghidra；不引入不可约 CFG 死循环（含模糊/回归验证）。 |
| **P2-4** | L4-5 (大 CFG) | **消除 `megaCFG > 2048` 一刀切放弃后支配**：将后支配计算替换为高效 Lengauer-Tarjan 或分区域/带上限的高效实现，并消除 `ssa2source/structure.go:828` `reachesJoin` 的 $O(V(V+E))$ DFS。 | 2048+ 块大型状态机函数恢复正常 `if/else`/`switch` 结构且无超时。 |
| **P2-5** | L4-2 | **收敛与退役冗余文本后处理 pass**：随着 P2-1~P2-4 在 CFG 层原生生成干净控制流，逐步把 `mergeGotoArms`、`flattenElse`、`shareJoin`、`joinCrossedArms`、`recoverCountedLoop`、`recoverPointerLoop`、`copy_liveness` 等易碎且耗时的文本级正则重写下沉到结构化 IR/AST 层或精简合并，降低每函数 25+ 趟字符串重写开销。 | 单函数文本 pass 数量减少 ≥50%，C 发射耗时进一步下降，全量 `csource` 回归测试通过。 |

---

### Phase 3：SSA 数据流完善、统一类型系统与可读性跃升（主攻 Casts `44.17 → <20`、消除 7 轮 C 重渲染）

**目标**：从根源解决 casts 2.76×、lines +26%、7 轮 C 重渲染，以及 ELF/PE 对 Ghidra 的全面落后。

| 任务 ID | 对应缺陷 | 改造方案 | 验收与量化目标 |
|---|---|---|---|
| **P3-1** | L2-7 | **修复 `PreparePart` 忽略 `NativeSelect` + 调整 `PassDropDeadFlags` 顺序**：<br>1. `PreparePart` 正确遵守 `settings.NativeSelect`，停止在流式路径提前将 `cmov`/`csel` 拆成 3 块 + PHI；<br>2. 在 `plan.go:199` 中将 `PassDropDeadFlags` 前移至 `SplitSelect` 与 `DuplicateReturns` 之前，确保死标志 select 在分裂前即被消除。 | 新增流式 `NativeSelect` 与移位标志死代码消除单测；验证流式与非流式路径 CFG 块数一致。 |
| **P3-2** | L2-8 | **解锁 SSA 精确内存转发与细粒度逃逸分析**：<br>1. 放开 `memory_forward.go:380-405` 中 `extractSubword` 对全部 `<= 8B` 子字读取的转发（`8→4/2/1`、`4→1`、`2→1`），并允许 int↔float 位转换转发；<br>2. 在 `memory_df.go:635` 引入按栈偏移粒度的 `escapedOffsets`（对齐发射阶段已有逻辑），仅在调用点失效已逃逸偏移，保留所有私有栈槽跨调用转发；<br>3. 评估在安全前提下恢复单次/无别名冲突的 load-marker 栈转发，并细化 `computeRegisterLiveness` 在已知 ABI 调用点的 caller-saved 寄存器 kill。 | `memory_*_test.go` + 跨平台行为测试全通过；栈重载与临时变量数量显著下降。 |
| **P3-3** | L3-3, L4-1 | **构建统一 SSA 双向类型约束求解器，消灭 7 轮 C 重渲染**：<br>1. 升级 `core/ssa2source/pass/infer.go` 与 `return_types.go`：将 1-bit `ptr` 格扩展为完整类型格（`Top` / `i8,u8,i16,u16,i32,u32,i64,u64` / `f32,f64` / `ptr(T)` / `struct*` / `Bottom`），结合已知库函数签名、内存读写宽度、比较/算术有符号性、结构体恢复结果与跨函数实参/返回值做工作表双向传播；<br>2. 将 `planIntegerViews` / `planPointerViews` / `planDerefPointees` 的决策完全前移到 SSA 阶段（不再扫描已渲染的 C 字符串投票），将 `e.function()` 的渲染固定为 **1 轮**（最多 1 次轻量校验），彻底省掉 6 轮冗余完整 codegen。 | `e.function()` 渲染轮次从最多 7 轮降至 **1 轮**；`casts` 均值显著下降；跨函数参数如 `uint32_t`/`const char *`/`struct *` 准确传播，大幅减少 `(p0 & 0xffffffffULL)` 与 `(uint64_t)`。 |
| **P3-4** | L3-2, L3-4 | **整治 `maybeUnalignedAccess` 与指针算术强制 cast（关联决策点 D1）**：<br>1. 不再对所有非结构体、非帧的 `≥2B` 指针访问一刀切生成 `{ T __reify_lv; memcpy(...); }`；对已知对齐/基址类型明确/offset 为自然对齐倍数的指针访问直接生成 `*(T *)p` / `p->field` / `p[i]`（保留严格可编译模式下对真实未对齐/字节重叠访问的 `memcpy` 保护）；<br>2. 修复 `noteRawAccess` 不应清空已有合法的 `elementUses[base].pointee`；<br>3. 指针已具具体类型 `T *` 时，算术/比较/索引直接使用指针语义，去掉冗余 `(uintptr_t)`/`(uint64_t)` 中转与 `switch ((uint64_t)(...))`。 | `memcpy(` 总量下降 **>70%**；R-Z `casts` 均值降至 **`< 20`**；所有 clang `-Werror` 语义测试（或对应模式门禁）通过。 |
| **P3-5** | L2-9, L3-4, L3-5 | **清理残留代码噪声（Spill / 位惯用法 / 外部符号 / 重复结构体）**：<br>1. 完善 `pass/stackframe.go` 与 `csource` 死 spill 清理：识别并消除各架构（尤其 ARM64 `x19-x30`、x86_64 `rbx/rbp/r12-r15`）仅在 prologue 保存、epilogue 恢复且从未取址逃逸的 callee-saved 栈槽读写；<br>2. 在 SSA/发射层增加常见位运算与比较惯用法折叠：`((int32_t)x >> 31) & 1 != 0` → `(int32_t)x < 0`、`!((x == 0))` → `x != 0`、无意义重复宽转 `(uint64_t)((uint64_t)(...))`；<br>3. 修复 ELF ARM64 / PE 的 PLT/GOT 外部符号解析链路（确保 `elf-arm64/cat` 中 `__vfprintf_chk`/`__overflow`/`fflush_unlocked`/`exit` 等正确解析，不再输出 `sub_0x1e48`）；<br>4. 在 `structrecover` 输出阶段对字段布局完全同构的匿名栈结构体（如 `recovered_stack_0x20_5..15`）做结构哈希去重合并。 | `elf-arm64` / `pe-x86` / `pe-x86_64` 对 Ghidra 评分全部显著回升并力争转正；匿名同构结构体数量归零。 |
| **P3-6** | L4-5 (内联) | **放宽安全表达式与单次使用 load 内联策略**（`inline_policy.go`, `live_uses.go`）：<br>在严格保持内存副作用顺序（不跨越可别名 store/call）与表达式复杂度上限的前提下，允许单次使用 load 直接内联到算术、比较与函数实参中，并允许安全的同块/支配域内 PHI-derived 纯表达式内联，减少无意义临时变量声明与行膨胀。 | R-Z `lines` 均值降至 **`≤ 52`**；所有求值顺序测试（`call_order_test.go` 等）全通过。 |

---

### Phase 4：边界发现、冷块合并与覆盖度策略修复

**目标**：在不突破默认预算护栏的前提下，根除因逻辑缺陷造成的函数覆盖塌缩与错误冷块合并。

| 任务 ID | 对应缺陷 | 改造方案 | 验收与量化目标 |
|---|---|---|---|
| **P4-1** | L1-8 (`Budgeted` + `finishRanges`) | 1. 修复 `core/asm2lowir/asm2lowir.go:779-795`：仅在总可执行代码字节数或已知函数数**真正超过预算**时才置 `hints.Budgeted = true`（恢复死代码分支），小/中型二进制（如 `busybox`、`jq`、`pbcopy`）允许正常运行 `walkDirectCalls` 与代码指针目标发现；<br>2. 调整 `loader/arch/arm64/boundaries.go:87-94` 顺序：在 `addTailScan()` 之后再对剩余无界尾部做 `finishRanges()`，或仅将已知有大小符号标记已覆盖，避免最后一个零大小入口提前吞并整段 `.text`；同时在 `isARM64LeafCandidate` 中补充识别 `BR x16`/`BR x17` stub 终止符。 | `elf-arm64/busybox`、`macho-objc/pbcopy` 等样本边界发现数显著恢复，无超时。 |
| **P4-2** | L1-8 (`selectFunctions`) | 重构 `core/ssa2source/csource/emit_ssa.go:461-667` `selectFunctions()`（关联决策点 D3）：全镜像 `lift` 模式下不再仅凭 `main`/`_start` 的 256B 直接调用 BFS 静默丢弃其他已解码函数（改为保留全部非 PLT 已解码函数，或将导出符号/ObjC 方法/大函数表纳入根集），仅在用户显式指定 `--func` 时按单函数/调用图裁剪。 | `busybox`、`jq`、`Chrome`、ObjC 应用不再静默丢失已解码函数；全语料有效对比覆盖大幅提升。 |
| **P4-3** | L1-8 (`truncateBoundaries`) & L1-7 (`cold_split`) | 1. 改进 `asm2lowir.go:686-758` `truncateBoundaries`：遇到单个超大函数导致 `bytes + size > maxBytes` 时**跳过继续选取后续函数**而非直接 `break`；引入单函数字节软上限或合理分桶采样，避免 `swift-frontend` 因个别超大函数将 512 预算压垮到 32；<br>2. 修复 `cold_split.go:467-512`：冷分支边界查询传入**截断前的完整已知边界索引**（而非仅 512 函数的稀疏切片），杜绝将 64 KiB–1 MiB 无关邻近函数误并入冷块。 | `swift-frontend` 输出函数数恢复合理区间（不再因单一大函数提前中止）；冷块误合并归零，进一步压低 RSS。 |

---

## 5. 待确认的关键设计决策（ADRs）

以下 4 项设计权衡直接影响 Phase 2–4 的接口契约与实现细节，需在编码前对齐确认：

| 决策 ID | 议题 | 推荐方案 | 备选方案 | 状态 |
|---|---|---|---|---|
| **D1** | **C 输出契约：严格可编译（`-Werror -O2` 无 UB）vs 高可读反编译** | **方案 B（双档解耦）**：默认 `--mode source` 面向逆向阅读与安全审计（允许自然对齐直接解引用 `*(T *)p` / `p->field`、减少防御性 `memcpy` 与全量零初始化，直接对标 Zword/Ghidra）；保留 `--compilable`（或测试专用开关）保持严格别名安全与可重编译语义。 | **方案 A（单路径保守）**：继续强制默认输出通过 `clang -Werror -O2` 执行，仅在严格 C 合法前提下优化（casts 降幅预计比方案 B 少 ~25–35%）。 | `[待确认]` |
| **D2** | **实施顺序** | **P0 → P1 → P2 + P3 → P4**：先用 P0 拿到纯净 pprof，再用 P1 零风险把耗时/RSS 压下来（加快后续每轮 100 样本迭代验证 3–4×），随后集中攻克 P2（goto/lines）与 P3（casts/类型/7×重渲染），最后收口 P4（覆盖度）。 | 先做 P2+P3 冲 R-Z 评分，后做 P1 性能（但每轮 100 样本验证仍需 4–5 分钟且 7 轮重渲染与 P3 强耦合）。 | `[待确认]` |
| **D3** | **全镜像 `selectFunctions` 默认行为** | 全镜像 `lift`（未指定 `--func`）默认**输出预算内全部已解码非 PLT 函数**（取消仅保留 `main` 直接可达函数的静默裁剪），保持 512 函数 / 512 KiB 默认预算不变。 | 保留 `main` BFS 裁剪，但扩大数据表扫描上限并把 ObjC/导出符号加入根集。 | `[待确认]` |
| **D4** | **Phase 0 立即启动采样** | 先基于当前 HEAD 采一轮空闲态 CPU/Heap pprof（6 样本，约 2 分钟），把各热点精确百分比填入本计划后立刻启动 Phase 1。 | 跳过 Phase 0 直接按静态复杂度清单开始 Phase 1。 | `[待确认]` |

---

## 6. 统一验证门禁与操作规范

所有阶段实施与测量必须严格遵守工作区 `AGENTS.md` 与 `docs/performance.md`：

1. **磁盘与缓存隔离（强制）**：
   - Go 构建缓存与临时文件固定在 NVMe：
     ```sh
     export GOCACHE=/mnt/work/cache/go-build
     export GOMODCACHE=/mnt/work/cache/go-mod
     mkdir -p /mnt/work/cache/go-tmp
     export GOTMPDIR=/mnt/work/cache/go-tmp
     export TMPDIR="$GOTMPDIR"
     ```
   - 所有二进制产物、pprof、测试日志、100 样本 C 输出与 `YAKIT_HOME` 统一落盘至 `/mnt/data/scan-outputs/<run-id>/`，禁止写入 worktree、`/tmp` 或家目录。
2. **禁止直接运行 `go test`**：统一使用 worktree 内 `scripts/ssa-test.sh`：
   ```sh
   scripts/ssa-test.sh -count=1 -timeout 300s ./common/yak/reify/...
   ```
3. **无孤儿后台进程**：每轮测试/采样结束前检查并清理残留重进程，确认无后台泄露。
4. **每 Phase 必过四重门禁**：
   - **编译与单测门禁**：`go build` 与 `scripts/ssa-test.sh ./common/yak/reify/...` 100% 通过，且为每个修复点补充针对性单元/回归测试；
   - **语义正确性门禁**：`reify/test` 与 `csource` 中的 clang 编译执行测试（含 32 位地址截断、struct recovery、求值顺序、无 debuginfo 行为测试）全部通过；
   - **100 语料库对比门禁**：在可比负载下重跑 100 文件，100/100 `code=0`、0 超时、无新增 panic，用同口径 `score_compare.py`（v4）输出 R-Z / R-G 对比分与全语料 casts/gotos/lines 计数；
   - **性能与内存门禁**：对比同 6 个代表性样本的 CPU 时间中位数、墙钟耗时、峰值 RSS 与 pprof 热点消退情况，确认无性能/内存回归。

---

## 7. 风险登记簿与缓解措施

| 风险 | 严重度 | 触发场景 | 缓解措施 |
|---|---|---|---|
| **32 位指针截断 / 严格别名语义回归** | 高 | P3-4 精简 `memcpy` 与 `(uintptr_t)` 时误伤 32 位目标或真实未对齐/跨类型别名读写 | 保留 32 位 `wrapPtr32`/`__reify_p32` 独立路径；仅对明确对齐且无重叠的访问去 `memcpy`；若采纳 D1 方案 B，严格模式独立门禁回归 |
| **结构化器改动引发不可约 CFG 死循环或语义错位** | 高 | P2-1/P2-3 修改 `cStructurer` 循环与尾复制时处理复杂多入口循环/异常流 | 强制保留 `visited`/`inProgress` 环路保护与尾复制块数/指令数硬上限；补充不可约 CFG 与真实 C 算法（RC4/XTEA/SHA256/二分）反编译→重编译等价验证 |
| **SSA 统一类型推断振荡不收敛** | 中 | P3-3 双向约束求解遇到 union/多态槽位或自引用指针环 | 设计单调有限高类型格（每个值格高度 ≤ 4，保证最坏线性步数收敛），冲突一律单调降格至 `Bottom`（保守退回 `uint64_t`/`void *`），配工作表迭代上限 |
| **边界与覆盖度放开后触发单样本预算/内存反弹** | 中 | P4-1/P4-2 放开 `selectFunctions` 与 `Budgeted` 后，某些大二进制输出更多函数导致单文件变慢或 RSS 升高 | 必须将 P4 安排在 P1（RSS/性能修复）之后落地；严格维持 512 函数 / 512 KiB 默认上限，并在 100 样本全量重跑中校验最大耗时与峰值 RSS |
| **现有快照/字符串匹配类单测预期漂移** | 低 | P2/P3 改善生成 C 形态（去掉多余 `while(1)`/`memcpy`/cast）导致强绑定旧文本格式的测试失败 | 区分“语义正确但更简洁”与真实回归：语义类断言升级为结构/行为验证，并在 PR 中明确列出更新的黄金快照单测 |

---

## 8. 实施进度与验证记录

> 详细证据保存在 `/mnt/data/scan-outputs/` 对应 run-id；本表随每个里程碑更新。

| 阶段 / 任务 | 状态 | 本地提交 | 验证证据 |
|---|---|---|---|
| P0-1 pprof 基线（6 样本 CPU/Heap/goroutine） | 已完成 | （见下） | `/mnt/data/scan-outputs/reify-plan-20261224-2107/summary.md`、`profile-runs.json`、`cpu/`、`mem/`、`goroutine/` |
| P0-2 一键回归脚本 | 已完成 | （见下） | `scripts/reify-bench-gate.sh`（隔离缓存/输出、全量单测、100 语料串行运行） |
| P1 热点（boundindex/VTable/slice/profile/缓存/Euler） | 部分完成 | `215ed2c125`、`c70243127f`、后续提交 | p61 语料 100/100、`test-full-p59.log`；P0 发现 jump-table 26GB 分配，已修复 |
| P2 结构化器（goto/lines） | 部分完成 | `4e194d08ef`、`3d5913838e`、`e5ce44b61f`、本提交 | readable 模式 tail return/tail block 内联 + 守卫前向跳转/块尾跳转反转为 if/else（支持多引用标签保留）；修正已有 `} else` 链跳过与带缩进标签删除残留 `: ;`；s23/s24 全语料 100/100（s24 191.68s）（`test-full-s23.log` EXIT=0）；R-Z gotos 均值 3.52→2.85（loss 340）；P2-3 初始实现：在结构器内对共享小返回块（无 PHI、≤4 条纯指令、按函数 128 条指令复制预算）做尾复制并跳过不可达尾块，cat 等函数去掉死返回行；gotos 均值仍 2.85；后续 s63 结构器补齐多块 do-while、循环头 phi、短路读折叠，移除 megaCFG 并改用 Lengauer-Tarjan idom（`78157f25c5`、`b3bd8dcd1b`；`TestStructuredMultiBlockDoWhile`、`TestStructuredWhileWithLoopPhi`、`TestStructuredShortCircuitReadLoad`、`TestLengauerTarjanMatchesCHK` 通过）；P2-1/P2-3 其余/P2-5 仍待实施 |
| P3 类型/数据流/memcpy/cast | 部分完成 | `e7d8c5eae5`、`15e123de43`、`425514ba40`、`531f540117`、`4e194d08ef`、`8cf41fc7eb`、`46bc02526d`、`7104ac6a6c`、`a5eedb2aa1`、`8f32faf9c6`、`67fc0cbea1`、`2990b56207`、`70af12edec`、本提交 | readable 双档 + 恒等/嵌套 cast + 指针表达式传播；P3-4 直接标量/指针访问使全语料 memcpy 50,290→10,211（-79.7%）；readable 无符号标量 cast 解引用改为 alias-safe inline helper（`__reify_load/store_uN`，宏参数经 `uintptr_t` 收敛）；覆盖带/不带分组括号的读写与 `void **` 指针槽（`__reify_ptr_load/store`）；索引读写与 byte-pointer helper；`__reify_ptr/__reify_char_ptr` 消除 `(void *)(uintptr_t)` 双重转换，`__reify_v128_load/store` 地址宏消除调用点 `(uintptr_t)`，声明类型分析去除恒等标量 cast、指针转整数改 `__reify_ptr_bits/__reify_ptr_bits32`；修复 arm64 PAC BRAA/BLRAA link 位与目标寄存器解码（原误为 BLRAA 且指向 GOT 槽，导致尾调用贯穿全部 import stub）；s35 cast 均值 34.61→17.79；R-Z score -2049→-1251（胜 336/平 259/负 1038，deficit 3.625），R-G +782→+1182（deficit 3.545）；clang 严格扫描 clean 17→21/100、错误总数 15,526→7,052（-54.6%，`logs/clang-corpus-s35.json`）；s36–s38 补齐 Objective-C msgSend stub 参数透传（stub 参数从 x0/x2 连续绑定，调用与尾调用透传方法实参；x0 返回写回后续调用首参）+ 64 位 readable 指针表达式 cast 折叠（`_ptr`/`frame`/`&`/data 表达式转 `__reify_ptr_bits(_32)`）与 byte/float 指针重解释修复（Calculator clang 回归清零）；s45 100/100 187.06s，R-Z score -1251→-949（胜 392/平 291/负 950，deficit 3.292，casts 16.29），R-G +1182→+1278（胜 597/平 90/负 292，deficit 3.306，casts 11.61），clang clean 21/100、错误总数 7,052→6,875（`logs/clang-corpus-s45.json`，无 clean 回归）；s46 放宽 P3-2 宽写窄读子字转发（64→8/16/32、32→8/16 按端序提取；窄写宽读仍回读），100/100 142.83s，R-Z/R-G 保持 -949/+1278，clang 错误 6,875→6,869（`logs/clang-corpus-s46.json`，无 clean 回归）；s48 将 recovered struct/union 指针 cast 折叠为按类型头文件宏 `__reify_ptr_struct_*`（64 位非大端 readable），100/100 146.28s，R-Z score -949→-847（胜 416/平 308/负 909，deficit 3.235，casts 15.32），R-G +1278→+1310（胜 602/平 88/负 289，deficit 3.224，casts 10.97），clang clean 21/100、错误总数 6,869 不变且无回归（`logs/clang-corpus-s48.json`）；s49–s50 删除返回 v128 helper 的恒等 cast、删除赋值目标为整数且不窄于 load 宽度的 widening load cast（`70af12edec`），s49/s50 R-Z -803/-801、R-G +1,317/+1,320、clang 6,869 不变；s51 C++ runtime shim 固定元数裁剪实参；s52–s54 字符串字面量 store 按指针重解释为 `__reify_ptr_bits`；s55 `__reify_select` 结果类型优先 `materializedType`；s56 v128 变量转整数改 `__reify_v128_to_u64/u32`；s57 渲染出现 `frame` 但无 frame effect 时补齐 4KiB 本地 frame 声明（消除 507 处 undeclared frame）；s58 补齐 fortify/POSIX/stdlib 外部函数声明并避免 externPrototypes 重复/错误原型（bash clang 272→121、全语料 clang clean 22/100、错误总数 6,869→2,645）；s58 100/100 151.57s，R-Z score -767（434/325/874，deficit 3.144，casts 13.73），R-G +1,339（603/93/283，deficit 3.124，casts 10.10），全量 `scripts/ssa-test.sh` EXIT=0（`logs/test-full-s58.log`）；s61 增加 readable 类型后处理（`readable_typefix.go`）：按渲染声明解析指针/类型标签/float 位宽，修复指针赋值/返回/实参转换、指针宏算术、嵌套宏、指针字段 `->`、fp 位运算重解释、v128 参数转换，并修正声明解析把 cast 续行误认作声明、64 位外部调用返回类型误判（notepad/cmd 回归）与 `directJoinReturn` 跨行匹配；全量单测 EXIT=0；s61 100/100 193.21s，R-Z -771（433/325/875，deficit 3.144），R-G +1,337（602/94/283，deficit 3.124），clang 严格统计 clean 54/100、错误总数 172（s58 同口径 2,512，-93.2%）；运行时较 s58 +27%；P3-3 与剩余 clang 正确性门禁当时待实施；后续 s62/s63 增加 readable 指针/成员/类型后处理、C++ shim 与 extern 声明修复、可编译结构器修复；最终 s66fix2（`b3bd8dcd1b`）将简单 load 安全内联到标量链、phi 边和存储/地址表达式，并在内联 load 结果无栈槽时回退表达式分析、消除窄无符号 load 冗余宽度掩码：100/100 语料 OK、clang clean 100/100（0 errors，`logs/clang-s66fix2.json`）、全量 `scripts/ssa-test.sh` EXIT=0（`logs/test-full-s66fix2.log`）、`go build ./common/yak/cmd/yak.go` EXIT=0；s66fix2 lines 2,398,528（较 s62 2,406,636 少 8,108；较 s63 2,453,695 少 55,167），R-Z score -649（457/340/836，deficit 3.031；s62 -662，457/334/842），R-G +1422（630/101/248，deficit 3.086；s62 +1414，631/98/250）；全量单次墙钟 236.81s 受宿主机并发负载影响，同负载背靠背 3 样本与 s63 持平，性能回归未确认；P3-3/P3-5 与 P2-5 仍未开始/部分完成 |
| P4 边界/覆盖/预算 | 部分完成 | `215c8b1aa6`、`c70243127f`、本提交 | p61 100/100；arm64 COFF/Mach-O 边界截断修复，跨平台单测全绿；PAC 修复后 ARM64 ObjC/Swift tail scan 恢复 530 个扫描边界（如 Stickies），预算截断改为在元数据边界不超过预算时优先保留全部元数据并均匀采样扫描边界；s33 匹配 1633 个样本函数（原 1626+7 新覆盖）、100/100 语料运行、195.41s；s66fix2 全量 100/100、0 failed、0 timeouts、100/100 clang clean；覆盖与预算门禁保持通过 |
| 本轮增量（s67–s68：readable 融合/缓存、紧凑行化、尾链清理与调用序放宽） | 部分完成 | 本提交 | `final-s67d`：100/100 204.5s，clang 98/100（21 errors），R-Z -536 / R-G +1449；`final-s67q`：100/100 256.17s，clang 100/100 0 errors，R-Z -469 / R-G +1477；`final-s67v`（`compactMaxBlockLines=8`/`compactMaxCombinedLen=320`）：100/100 198.38s，lines 2,192,347，clang 100/100 0 errors，R-Z -407 / R-G +1492；`final-s67x`（compact 允许 return/goto/break/continue）：100/100 185.83s，lines 2,042,442，clang 100/100 0 errors，R-Z -270 / R-G +1549，R-Z lines 43.47；`final-s68final`（尾链 16/700 + 顶层 span 清理未引用 label）：100/100、0 failed、0 timeouts、259.96s，clang 100/100 0 errors，`logs/clang-s68final.json`，lines 2,034,972，R-Z -244（576/306/751，deficit 2.632；lines 43.27、gotos 2.45、casts 14.21、untyped 5.1、unknowns 0），R-G +1585（665/99/215，deficit 2.857；lines 36.95、gotos 1.95、casts 10.69、untyped 5.01、unknowns 0），峰值 RSS 1058.11 MiB、最大墙钟 25.10s；`scripts/ssa-test.sh -count=1 -timeout 300s ./common/yak/reify/...` EXIT=0（`logs/test-full-s68final.log`），`go build` EXIT=0。未达项：R-Z gotos 2.45（目标 <1.5）、峰值 RSS 1058 MiB（目标 <700 MiB）、大 Mach-O 墙钟受主机负载影响未验证；P2-5 旧 readable 文本 pass/循环未退役，P3-3 统一类型求解与单轮渲染未实施，P3-5 位惯用法/PLT 符号/结构体去重未实施 |
| 本轮增量（s69：64 位 fused readable/核心 pass 合组、GC 内存软上限、clone 尾块约束、break/continue 尾链与确定性排序） | 部分完成 | 本提交 | `final-s69final3`：100/100、0 failed、0 timeouts、164.84s：clang 100/100 0 errors（`logs/clang-s69final3.json`）；lines 2,037,892；峰值 RSS 671.52 MiB（`elf-x86_64/opencode`），最大墙钟 9.47s（`elf-x86_64/opencode`），`macho-swift/swift-frontend` 7.73s/667.39 MiB；`score-s69final3/out.txt` R-Z -238（581/301/751，deficit 2.554；lines 43.27、gotos 2.26、casts 14.33、untyped 5.1、unknowns 0），R-G +1588（663/100/216，deficit 2.824；lines 36.97、gotos 1.78、casts 10.78、untyped 5.01、unknowns 0）。同负载背靠背（`perf-backtoback-s69final3.json`，s68check 基线 vs s69final3，6 样本各 A/B/B/A）：swift-frontend 基线 7.67/7.65s、1041/1031 MiB → final 7.58/7.60s、667/669 MiB；iterm2 4.92/5.00s、915/886 MiB → 4.90/4.83s、660/661 MiB；其余 4 样本墙钟持平或更快，RSS 均低于基线或持平。`scripts/ssa-test.sh -count=1 -timeout 300s ./common/yak/reify/...` EXIT=0（`logs/test-full-s69final3.log`），`go build` EXIT=0。P2-5：readable 正文旧 `simplifyRenderedCWithReadable` 4 轮循环已并入分组 collector，64 位冲突改为单次快照优先编辑（32 位保留顺序回退），C 发射耗时/峰值内存显著下降；旧结构器文本 pass 未退役。P3-3 未实施：`infer.go`/`return_types.go` 仍是 1-bit 指针格，`e.function()` 仍最多 6 轮重渲染。P3-5 未实施：callee-saved 死 spill、sign-bit uint64 惯用法、PLT/GOT 外部符号与 structrecover 同构去重保持原状。未达项：R-Z gotos 2.26（目标 <1.5/<1.3）；剩余 goto 集中在不可约循环/共享汇合块，试过放宽 `canContinueAtMerge`/共享 Guard 反转/尾复制扩容均出现回归或测试失败（`TestInvertGotoBranchEdits`、`TestPrivateExitWithExternalPredecessor`），受控 clone 已限制到同 loop scope，继续压缩需要 CFG 原生结构化重构 |
| 本轮增量（s70：共享尾块克隆、字面量 cast 折叠、结构器预算复位、单 collector 快路径） | 部分完成 | 本提交 | `reify-plan-20261225-final3`：100/100、0 failed、0 timeouts、峰值 RSS 663.89 MiB；`clang -fsyntax-only` 100/100 0 errors（`clang-strict/`）；`scripts/reify-bench-gate.sh all` 全量 reify 测试通过；R-Z score +31（较 `s69final3` -238 提升 +269，W/T/L 650/301/682）；R-Z lines 43.35、gotos 1.29（raw 3691→2113）、casts 18.39（&lt;20）、untyped 5.10。实现：`readable_literal_cast.go` 折叠整数/浮点/void* 字面量 cast；`tail_clone.go` 克隆共享 return/break/continue 尾块（递归展开尾内前向 goto、单行化、跳过 &gt;100 cast 尾块）；`structure_c.go` 每次 render 复位 clone 预算并允许非循环交叉前驱的顶层尾块克隆；`readable_pipeline.go` 单 collector 跳过冲突位图。仍待：P2-5 退役旧文本 pass、P3-3 统一类型格/单轮渲染、P3-5 剩余项。 |
| 本轮增量（s71：ARM64 PLT 步长/未知 import 安全命名、libc 原型补全、P3-3 类型格、P3-5 死 frame store/位惯用法/同构栈结构去重） | 部分完成 | 本提交 | `/mnt/data/scan-outputs/reify-plan-20261225-final7`：`scripts/reify-bench-gate.sh all` 全量 reify 单测通过；语料 100/100、0 failed、0 timeouts、259.40s、峰值 RSS 673.16 MiB（`macho-swift/swift-frontend` 16.34s，静置独立 2 次 13.02/8.88s，&lt;8s 未验证）；clang 三口径 100/100 rc=0（`clang-plain/`、`clang-gnu/`、`clang-strict-nowarn/`：`-std=c11 -D_GNU_SOURCE -fsyntax-only -Wno-deprecated-non-prototype -Werror=implicit-function-declaration -Werror=implicit-int -Werror=int-conversion -Werror=incompatible-pointer-types`）；`score-bykey.txt` R-Z score +817（同一 evalquick 口径基线 s69final3 -251，提升 +1068；W/T/L 843/303/469，n=1615；基线 579/301/753，n=1633；ARM64 cat/cp/ls/mv/rm 因 PLT stub 退出匹配集合计少 18 个函数），lines 41.77、gotos 1.28（raw gotos 3691→2068）、casts 18.94（&lt;20）、untyped 4.22。实现：`loader/fileformat/elf/elf.go` 从 `.plt`/`.rela.plt` 尺寸推导 AArch64 16/24 步长，未知 import 的 PLT 提示名改为 C-safe `__reify_import_*`（保留 PLT 边界/函数选择且不与系统头冲突）；`funcdefs/posix.go`、`model.go`、`stdlibExterns` 补齐 `fopen64`、`fgets_unlocked`、`rawmemchr`、`basename`、`fchown`、`pwrite64`、`chdir`、`access`、`write`、`geteuid`、`syscall` 原型；`pass/typelattice.go` 增加固定点类型格并接入 `InferTypes`/`RefineReturnTypes`，`emit_ssa.go` 将 6 轮重渲染降为 1 次验证渲染（最多 2 次 body 渲染，`planIntegerViews` 文本反馈仍在）；P3-5 增 `planDeadFrameStores` 死 frame store 删除、`signBitComparison` 符号位反转折叠、`matchingStackStruct` 同构 `recovered_stack_*` 去重、readable 指针/向量/索引 cast 修复与回归单测（`bit_idiom_test.go`、`dead_spill_test.go`、`stack_dedup_test.go`、`typelattice_test.go`、`clang_regression_test.go`、`elf_symbols_test.go`）。仍待：P2-5 旧 readable 文本 pass 退役；P3-3 去除 `planIntegerViews` 文本反馈以严格单轮渲染；P3-5 剩余 `!((x == 0))` 布尔取反与 PE IAT 覆盖；大 Mach-O &lt;8s 未确认。 |
| 本轮增量（s72：P2-5 文本 pass 退役、P3-3 单轮 SSA 视图规划、P3-5 布尔取反扩展/PE IAT 测试、大 Mach-O 分配与并行 readable 优化） | 已完成 | 本提交 | `/mnt/data/scan-outputs/reify-plan-20261225-final8`：`scripts/reify-bench-gate.sh all` GATE_RC=0，全量 reify 单测通过；语料 100/100、0 failed、0 timeouts、185.99s，峰值 RSS 669.35 MiB，`macho-swift/swift-frontend` 7.57s（&lt;8s；独立 3 次 7.24/7.39/7.40s，RSS 659–662 MiB）；clang plain/GNU/strict 100/100 bad=0；R-Z score +813（n=1615，W/T/L 841/305/469），lines 41.76、gotos 1.25（raw 2014）、casts 19.55（&lt;20）、untyped 4.21；较 s71 score −4（W/T/L 843/303/469→841/305/469），gotos 2068→2014、casts 18.94→19.55、lines 41.77→41.76。P2-5：单函数文本 pass 29→13（−55.2%），退役 `recoverWordCopies`/`mergeCopyNames`/`joinConditions`/`shareTrailingCopy`/`shareLoopCopies`/`guardedSteps`/`joinCrossedArms`/`recoverCountedLoop`/`recoverPointerLoop`/`selectFieldInitializers`/`defaultParameters`/`recoverStringBuffer`/`recoverCellPointers`/`inlineFrameAddress`/`tailBlockGotoEdits`/重复 `stripUnusedLabels`，保留 `compactGuards`/`tailReturnEdits`/`initializeTemps` 等行为契约；csource 全绿。P3-3：`ssa_views.go` 在 SSA 上规划 integer/narrow/absolute/deref/pointer/frame views，移除 `planIntegerViews` 文本反馈与 `recoverWordCopies` 后处理，`directJoinReturnEdits` 带声明/返回类型修复 `void*`→整数返回，`function()` 单轮校验渲染；csource 与全量测试通过。P3-5：扩展布尔取反折叠到循环/守卫/`branchCondition` 回退与 `shareJoin`（quick12 `!((` 8,099→2,827），新增 `TestPEIATThunkResolvesImportName`，保留 ELF PLT 安全命名与 libc 原型；清理不可达/重复 pass。性能：`truncateBoundaries`/`inspectMachO` 精确预分配、`hasZendProvenance` 缓存、cast token 快速扫描、`SolveTypeLattice` 预分配、readable edit/mask 双缓冲复用（struct macro key clone）与独立 collector 并行、bitset 冲突表；race 构建 `macho-objc/assetutil` 无报告。 |
| Phase 5 Stage 5.1（readable 清理、原生宏下沉、行宽/缩进与类型修复） | 已完成 | `8dae6f8c8c` | strict clang 100/100；空 if/else 0、嵌套指针宏 0、break 后死代码 0；宏调用 110,425（较 final8 约 -94%）；最大行宽 140；全量 reify 测试通过。 |
| Phase 5 Stage 5.2（参数恢复、AArch64 变参格式串、严格原型与帧存储收口） | 已完成 | `7cd5509718` | 缺失参数 2,242→76；格式参数不足 3,022→69；栈帧 canary 942（目标 <3,000）；AArch64 格式串恢复；死帧存储按槽位放行；100/100 strict clang；全量 reify 测试通过。 |
| Phase 5 Stage 5.3/5.4/5.5 增量（32 位可读帧宏、goto 死代码、性能优化与门禁脚本） | 部分完成 | `7a19978353`、`86939f6d16` | `/mnt/data/scan-outputs/reify-phase5-20261228-final-gate2`：`scripts/reify-bench-gate.sh all` GATE_RC=0；全量 reify 测试通过（含 `reify/test` SyntaxFlow）；语料 100/100、0 failed、0 timeouts、162.46s、峰值 RSS 676.26 MiB；最慢 opencode 8.87s/676.26 MiB，swift-frontend 7.67s/670.56 MiB，sunshine 6.61s/674.62 MiB；strict clang 100/100 0 errors，警告 56,123（format-insufficient 69）；卫生指标：bytes 211,883,270、lines 3,499,363、lines_gt_140 0、macro_calls 108,811、nested_ptr 0、empty_if_else 0、missing_arg 76、stack_chk_fail 942、mask32 0、pe_x86_mask32 0、break_dead 0、goto_total 53,690。实现：64 位边扫描按块跳过非候选字节；缓存 readable 函数返回类型；32 位可读帧初始化辅助宏；goto 视为终止语句；CType/行缓冲/声明解析/尾克隆复用；门禁脚本生成清单回退作业、严格 clang 检查、卫生与报告。未达项：Top-20 goto 热点未攻克（目标 gotos<1.3 与热点下降未达成）；opencode 8.87s（目标 <6s）、sunshine 6.61s（目标 <5s）、串行语料 162.46s（目标 <140s）；R-Z/R-G 分数因评分产物缺失未验证；Stage 5.4 的 R-G 重跑与剩余符号/标点收口待完成。 |
| Phase 5 Stage 5.3/5.4/5.5 增量（可读并行清理、直达 goto/未用标签删除、扫描加速、门禁防作弊检查） | 部分完成 | `8e1db8ff09`、`f6123bd1db`、`16b2a407e9`、`633a88f43e`、`b5d29d7e5b`、`a81aeb89ad`、`07b3cbd214` | `/mnt/data/scan-outputs/reify-phase5-20261229-final-gate4`：`scripts/reify-bench-gate.sh all` GATE_RC=0，16/16 门禁检查通过；全量 reify 单测通过（含 `reify/test` SyntaxFlow）；语料 100/100、0 failed、0 timeouts、152.3s、峰值 RSS 674.48 MiB；最慢 swift-frontend 7.87s/659.40 MiB、opencode 7.87s/674.48 MiB、sunshine 5.91s/671.14 MiB；strict clang 100/100 0 errors，警告 56,113；卫生指标：bytes 211,758,258、lines 3,494,425、lines_gt_140/250/500 均 0、macro_calls 108,779、nested_ptr 0、empty_if_else/empty_if_else_both 0、missing_arg 76、stack_chk_fail 964、mask32 0、pe_x86_mask32 0、break_dead 0、goto_total 51,104（较 gate2 -2,586）。实现：readable 核心/声明/指针/尾块 collector 并行并按固定槽位合并，字面量 cast 去掉全文正则；删除直达下一标签（含跨纯右花括号）的 goto、删除无引用标签、换行后再次清理死代码（break 后死语句 497→0）；codeSpans/mask 改用块扫描，安全编辑后增量维护掩码缓存（测试验证等价与回退）；TypeLattice.Bits 缩为 uint8、eachCall 去掉临时候选切片；门禁报告加入硬性防作弊阈值与性能目标单列。未达项：Top-20 goto 热点仍需 CFG 原生结构化重构；性能目标未达（opencode 7.87s <6s、sunshine 5.91s <5s、串行语料 152.3s <140s；同负载不同时段 gate3 为 148.35s，存在主机负载波动）；R-Z/R-G 分数仍因评分产物缺失未验证；Stage 5.4 的 R-G 重跑、剩余符号/警告可读性收口未完成。 |
| Phase 5 Stage 5.5 性能收口与 5.4-2 括号清理（提前释放 SSA、可读编辑按块并行、模型加载/数据收集重叠、去掉同步 GC、类型格切片化、文本缓冲预分配、冗余条件括号剥离） | 部分完成 | `d558ce6779`、`7b2ba74129`、`e127cc8582`、`5385315e1e`、`7d84c7789c`、`8b6dcd77e0`、`594782c647` | `/mnt/data/scan-outputs/reify-phase5-20261229-final-gate6`：`scripts/reify-bench-gate.sh all` GATE_RC=0，16/16 门禁检查通过；全量 reify 单测通过（含 `reify/test` SyntaxFlow）；语料 100/100、0 failed、0 timeouts、179.97s、峰值 RSS 669.37 MiB；**opencode 5.6148s/目标 <6s 已达成、sunshine 4.0583s/目标 <5s 已达成**；串行语料墙钟受主机并发负载影响 179.97s（同实现并行 8 线程试跑 34–44s；gate5 193.03s），<140s 目标未验证；strict clang 100/100 0 errors，警告 56,113→50,894（parentheses-equality 归零，其余以整数-指针 cast 告警为主）；卫生指标：bytes 211,636,237、lines 3,492,531、lines_gt_140/250/500 均 0、macro_calls 108,771、nested_ptr 0、empty_if_else/empty_if_else_both 0、missing_arg 76、stack_chk_fail 945、mask32 0、pe_x86_mask32 0、break_dead 0、goto_total 51,105。实现：`--raw` 可读路径在渲染完函数体/头部后释放 SSA Program 与 Effect 引用并延后插入结构体指针宏；可读流水线按顶层块切分后用 8 个 worker 并行运行，冻结全量函数返回与参数签名，子 worker 使用独立缓存并顺序合并宏；`LoadModel` 与数据段收集并行；移除释放后的同步 `runtime.GC()`；`SolveTypeLattice` 的 live/fixed/result 改为按 ID 索引切片并保留 map 兼容接口；文本编辑 builder 预分配精确容量；`if`/`while`/`else-if` 输出剥离多余外层括号。未达项：Top-20 goto 热点仍需 CFG 原生结构化重构；串行语料 <140s 需在低负载主机复测；R-Z/R-G 评分仍因本地评分产物缺失标记未验证；clang 告警目标下降 ≥70% 未达（当前约 9.3%）；`pe-x86` R-Z 翻正与 5.4-3 完整污点/漏洞规则联动未验证。 |
| Phase 5 Stage 5.6（转换/死值/行打包清理、lowir2ssa 线性偏移折叠、goto 结构化削减、门禁卫生阈值） | 已完成（核心指标） | `aad4e9c03e`、`160c9bbf17`、`11e7185e3c`、`64ecef7283`、本提交 | `/mnt/data/scan-outputs/reify-phase5-20261229-final-gate7`：`scripts/reify-bench-gate.sh all` GATE_RC=0，22/22 检查通过；全量 reify 测试通过（含 `cmd/reify`、`reify/test`、`reify/project`），csource `-race` 通过；语料 100/100、0 failed、0 timeouts、208.09s（主机 load average 约 9）、峰值 RSS 670.94 MiB；strict clang 100/100 0 errors，告警 50,894→11,296（目标 `<20,000` 已达成）；卫生指标：lines 1,879,785、total_casts 617,296（目标 `<900,000`）、uintptr_t_casts 11,383（目标 `<150,000`）、uptr_chains 0、bslash_wrap 0、过滤后 lines_gt_140/250/500 均 0（raw 4,552/627/75）、macro_calls 91,071、nested_ptr 0、empty_if_else/empty_if_else_both 0、missing_arg 76、stack_chk_fail 826、mask32/pe_x86_mask32 0、break_dead 0、goto_total 34,691（目标 `<35,000` 已达成；p192 修复前 50,509）；`pe-x86__notepad.exe.c` 0x405ff4 的 10 步 `(uintptr_t)` 链已消除。实现：LowIR 到 SSA 折叠整数与基值为非指针类型的连续常量偏移；可读 C 消除标量/指针/void/中转 cast、删除死表达式、位测试重写、64 位 uintptr_t 链降为 uint64_t、ABI 指针整数 helper、frame v128/指针存储与共享整数视图；行打包下沉到可读管线并修复 `--raw` 与 JSON Source 输出不一致；共享目标 goto 反转、loop followID 仅采用真实退出目标、clone-tail 外部前驱限制、do/while(0) 块包装、直达 break、循环退出 flag 守卫与嵌套 frame 确定性顺序；新增 `readable_regressions.json` 覆盖转换/死值/位测试/分支/native/行宽/浮点桥接/goto/行打包，补齐 lowir2ssa `fold-linear-offset-chain` 夹具；门禁脚本加入 cast/uintptr/链/续行/超长行/告警阈值，并识别空语句标签作为跳转边界。未达/未验证项：R-Z/R-G 评分因本地评分产物缺失仍未验证；串行语料 `<140s`、opencode `<6s`、sunshine `<5s` 与最大 Mach-O `<8s` 受高主机负载影响在 gate7 未验证（gate6 低负载为 opencode 5.61s、sunshine 4.06s，需静置复测）；`--compilable ls` 仍有严格 clang 告警；剩余告警以 unused-value/format/null-dereference/pointer-integer-compare 为主。 |
| Phase 5 性能收口（readable 声明缓存/增量掩码与 goto 扫描优化） | 已完成（性能收口） | `3dd28fb2ed`、本提交 | `/mnt/data/scan-outputs/reify-phase5-20261230-perf4`：`scripts/reify-bench-gate.sh corpus` GATE_RC=0，22/22 检查通过；全量 `./common/yak/reify/...` 测试通过；语料 100/100、0 failed、0 timeouts、135.46s（目标 `<140s` 已达成；主机 load average 约 18）、峰值 RSS 672.7 MiB；strict clang 100/100 0 errors，告警 11,296 不变；卫生指标：lines 1,879,623、total_casts 617,281、uintptr_t_casts 11,384、uptr_chains 0、bslash_wrap 0、过滤后 lines_gt_140/250/500 均 0（raw 4,552/627/75）、macro_calls 91,071、nested_ptr 0、empty_if_else/empty_if_else_both 0、missing_arg 76、stack_chk_fail 811、mask32/pe_x86_mask32 0、break_dead 0、goto_total 34,686；样本耗时：opencode 6.7231s、swift-frontend 7.4372s、iterm2 4.5599s、sunshine 4.262s、fd 5.1675s。实现：函数声明解析支持多行头、使用 `strings.Builder` 并复用声明 map；readable 增量掩码支持跨字面量与注释的安全编辑并补齐等价测试；goto wrapper/loopflag/direct-break 改为单遍手动扫描与预分配，goto 反转复用已缓存掩码并手写跳转统计；标量/声明 cast 扫描跳过非类型括号，掩码文本括号匹配走快速路径。未达/未验证项：opencode `<6s` 目标在本次负载下为 6.72s（未达，需低负载复测）；其他性能目标达成；R-Z/R-G 评分仍因本地评分产物缺失未验证。 |
