# 大二进制性能与算法

本文记录大二进制解析/提升的实测瓶颈、已采用的算法和未采用的方案。
测量日期：2026-12-06（CST，+08:00）。基线：`origin/main 4f53710aa3`。

## 1. 结论

大二进制的主要问题不是解码，而是提升阶段的算法复杂度。

- 返回块复制原来是 O(块数 × 返回块数)。`opencode2`（242 MB）的
  SSA 提升超过 1200 秒仍未结束，属于实际卡死。
- 改为前驱索引 + FIFO worklist 后，同一输入 17.6 秒完成。
- `--summary` 只需要计数和诊断，不再渲染 LowIR/SSAIR/source 正文。
- PE 语料 69 次运行、Linux 15 个目标 ssair 全部 0 失败，计数与基线一致。

## 2. 返回块复制

### 2.1 原实现

`lowir2ssa/pass.DuplicateReturnBlocks` 在缺少 Phi 时把共享返回块复制到
每个前驱。原实现每次处理一个返回块都重新扫描全部块，复制后从切片删除
该块，再从第一个块重新开始：

```text
for {
  for each block {
    if return epilogue {
      preds = scan all blocks for jumps to block
      copy epilogue into each pred
      remove block
      restart
    }
  }
}
```

每个返回块都要 `O(B)` 扫描，删除还会移动切片；最坏复杂度
`O(B × E)`，`B` 是块数，`E` 是返回块数。

### 2.2 新实现

一次建立 `BlockID -> 前驱` 索引，把所有返回块放入 FIFO。复制后把新的
返回块加入队列，最后一次性压缩块切片。复杂度 `O(B + J)`，`J` 是
无条件跳转边数；复制指令本身的成本单独计算。

实现位置：`common/yak/reify/core/lowir2ssa/pass/taildup.go`。

### 2.3 为什么需要返回块复制

YakSSA 转换在普通汇合点不为每个寄存器建 Phi；共享返回块里的寄存器写
必须在每个前驱可见。复制返回块保持线性顺序语义，避免最后一个写覆盖
分支结果。该变换属于 tail duplication / return block duplication。

参考：

- LLVM `TailDuplication` pass：
  https://github.com/llvm/llvm-project/blob/main/llvm/lib/CodeGen/TailDuplication.cpp
- Leopoldseder et al., "Dominance-Based Duplication Simulation (DBDS):
  Code Duplication to Enable Compiler Optimizations", CGO 2018：
  https://research.jku.at/en/publications/dominance-based-duplication-simulation-dbds-code-duplication-to-e/

## 3. 摘要模式

`reify lift --summary` 以前仍会格式化每条 LowIR/SSAIR/source 指令，然后
写入 `io.Discard`。新增 `SkipText` 后只做转换和计数：

- LowIR：跳过 `lowirtext.FormatHeaderTo` / `FormatFunctionTo`。
- SSAIR/source：跳过 `ssairtext.FormatTo` / `ssa2source.RenderFunctionTo`。
- 函数数、块数、指令数、值数和诊断数与完整输出一致。

`--batch-size` 暴露流式批大小，便于在内存和并行度之间取舍。
SSA/source 的默认批大小从 64 降到 16：大项目同时减少在途批数和峰值
RSS，小项目没有可见开销。

## 4. 实测

所有数字为单次运行，机器 32 核、31 GiB，缓存位于 `/mnt/work`。
`--summary --fast` 表示跳过跨过程预处理。

| 目标 | 模式 | 改前 | 改后 | 说明 |
| --- | --- | ---: | ---: | --- |
| opencode2 512 KiB 区域 | ssair | 6.15 s | 0.46 s | 同一函数，仅返回块复制变化 |
| opencode2 242 MB | ssair | >1200 s 超时 | 17.6 s | `--summary --fast`；RSS 6.8 GiB |
| opencode2 242 MB | source | 未测 | 14.8 s | `--summary --fast`；RSS 5.8 GiB |
| opencode2 242 MB | lowir | 14.5 s | 7.7 s | `--summary --fast`；RSS 7.6→5.4 GiB |
| msedge.dll 368 MB | lowir | 204.3 s | 176.6 s | `--summary --fast`；RSS 1,596→1,392 MiB |
| msedge.dll 368 MB | ssair | 未测 | 289.6 s | `--summary --fast`；RSS 1,532 MiB |
| c-index-test | ssair | 98.9 s | 90.3 s | 同一机器、`--summary` 无 `--fast` |
| reify-self | ssair | 281.9 s | 154.7 s | 旧报告对照，`--summary` |
| node | ssair | 107.7 s | 67.9 s | 旧报告对照，`--summary` |
| rex | ssair | 113.9 s | 46.6 s | 旧报告对照，`--summary` |

`opencode2 save --fast` 现在可以完成：591.2 秒、峰值 7,006 MiB、
数据库 2.7 GB、4,991 个函数、10,178,258 个值。

### 4.1 峰值内存

`opencode2` ssair（默认批 16）的 `GODEBUG=gctrace=1` 显示：
GC 目标峰值 6,400 MiB，GC 后存活堆峰值约 2,628 MiB，进程 RSS 约
5,900 MiB。峰值主要来自 GC 目标，不是泄漏；运行结束后的 in-use
堆只有约 18 MiB。

可选参数：

| 参数 | 墙钟 | 峰值 RSS | 说明 |
| --- | ---: | ---: | --- |
| 默认 | 15.3 s | 5,923 MiB | GOGC=100 |
| `GOGC=50` | 17.2 s | 5,065 MiB | 更多 GC |
| `GOMEMLIMIT=4GiB` | 28.8 s | 4,127 MiB | GC CPU 明显上升 |
| `GOMEMLIMIT=3GiB` | 85.0 s | 3,985 MiB | 接近抖动 |

因此不设置默认内存上限；批大小 16 是吞吐与内存的默认折中。

PE 语料（17 个文件，含 3 个托管程序）
`scan-pe-clr.sh` 69 次运行，0 失败；69 次运行的
Functions/Instructions/Diagnostics 与改前逐项一致。

Linux 代表性语料 15 个目标 ssair 全部 0 失败。

## 5. 评估过但未采用的方案

### 5.1 Braun 的按需 SSA 构造

Braun et al., "Simple and Efficient Construction of Static Single Assignment
Form", CC 2013：
https://publikationen.bibliothek.kit.edu/en/1000038481

该算法不先建支配树，按需求值并在需要时插入 incomplete phi。当前实现使用
Cytron 的支配边界构造。修复返回块复制后，512 KiB 函数的 SSA 时间从
6.15 秒降到 0.46 秒，profile 主要落在 GC，而不是支配树；重写 SSA 构造
没有可证明的收益，因此未改。

### 5.2 Superset disassembly

Bauman et al., "Superset Disassembly: Statically Rewriting x86 Binaries
Without Heuristics", NDSS 2018：
https://www.ndss-symposium.org/wp-content/uploads/2018/02/ndss2018_05A-4_Bauman_paper.pdf

当前线性扫描在剥离 Mach-O 上受函数起始表限制。Superset 方案可以覆盖
更多代码，但会产生大量伪函数和数据区误判，需要先解决边界评分。
本次不改边界发现。

### 5.3 GC 参数

`GOGC=400` 在 c-index-test 上把 42.2 秒降到 25.3 秒，但峰值 RSS 从
465 MiB 升到 1,044 MiB。默认不修改 GC 参数；需要吞吐时由调用方设置
`GOGC` 或 `GOMEMLIMIT`。

## 6. 复现

```sh
cd /home/wlz/Developer/yaklang-workspace/test-reify-large-binary
export GOCACHE=/mnt/work/cache/go-build
export GOMODCACHE=/mnt/work/cache/go-mod
export GOTMPDIR=/mnt/work/cache/go-tmp
export TMPDIR="$GOTMPDIR"

RUN=/mnt/data/scan-outputs/reify-opt-20261205
go build -o "$RUN/reify-opt3" ./common/yak/reify/cmd/reify

"$RUN/reify-opt3" lift --mode ssair --section "" --summary --fast /usr/bin/opencode2
"$RUN/reify-opt3" lift --mode lowir --section "" --summary --fast \
  /mnt/data/scan-outputs/reify-large-binary-20261130/corpus/pe/msedge.dll
"$RUN/reify-opt3" save --name reify-opencode2-opt3 --fast /usr/bin/opencode2
```

## 7. 其他参考

- Cytron et al., "Efficiently Computing Static Single Assignment Form and the
  Control Dependence Graph", TOPLAS 1991：
  https://doi.org/10.1145/115372.115320
- Andriesse et al., "An In-Depth Analysis of Disassembly on Full-Scale
  x86/x64 Binaries", USENIX Security 2016：
  https://www.usenix.org/conference/usenixsecurity16/technical-sessions/presentation/andriesse
