# Tiered Inlining (`-gcflags`) Binary Size & System Performance Study

本文档为团队讨论 PR 的实测报告与复现工具，专门评估**按包分级内联（`-gcflags="<cold-pkg>=-l"`）**对 Yaklang 全系统性能与二进制体积的真实影响，以决定是否在发布构建中启用。

> **核心结论先行**：
> - **全局禁内联（`-gcflags=all=-l`）不可取**：虽然 Full 省 28.15 MiB / Slim 省 20.45 MiB，但会导致全系统核心负载（YakVM / Java / Go / PHP SSA / SyntaxFlow）**变慢 +22% ～ +40%**。
> - **分级内联（`tierB`：仅对冷包禁用内联，保留全部热路径默认内联）收益极高且几乎零损耗**：
>   - **体积（100% 原生 Go 编译器参数，零 Linker Patch、零反射风险）**：
>     - **Full**：`-16.61 MiB` 原始（`-7.28%`）、**`-6.10 MiB` Zip（`-7.53%`）**
>     - **Slim**：`-9.45 MiB` 原始（`-5.52%`）、**`-3.79 MiB` Zip（`-5.50%`）**
>   - **性能**：6 项真实系统负载（YakVM 密集计算/编解码/JSON、PHP/Java/Go ANTLR+SSA 编译、SyntaxFlow 数据流查询）全部在 **-6.3% ～ +2.8%** 噪声区间内（Java SSA 甚至因指令缓存命中率提升快了 ~4–6%）。

---

## 1. Go `-gcflags` 内联机制说明

`go tool compile` 默认内联级别为标准内联，传 `-l`（即 `-l=0`）会关闭匹配包的内联。通过为不同包传入多条 `-gcflags="<pkg-pattern>=-l"`，可以精确做到：

- **保持默认内联（热路径，单测强制保护）**：
  - Go 标准库 `std` / `runtime`
  - `github.com/yaklang/antlr/v4`（ATN 模拟器与词法热循环）
  - `common/yak/yakvm`、`common/yak/yaklib`
  - `common/yak/ssa`（SSA IR 核心）、`common/syntaxflow/sfvm`（SyntaxFlow 引擎）
  - `common/utils`（含 `lowhttp`、容器、编解码等热工具）
- **禁用内联（`-l`，冷路径 / 生成代码 / 外围重型库）**：
  - **`tierA`（保守档，24 条）**：17 个 ANTLR 生成的 `*/parser` 与 `sf` / `typescript/frontend/ast` + 7 个重型冷三方库（`excelize`、`go-rod`、`blackfriday`、`javajive`、`gvisor`、`grpc`、`gopacket`）。
  - **`tierB`（推荐档，33 条）**：在 `tierA` 基础上扩展到 8 种语言前端目录（`csharp/...`、`rust/...`、`php/...`、`java/...`、`cpp/...`、`kotlin/...`、`scala/...`、`python/...`）及外围业务包（`yakgrpc/...`、`ai/...`、`wsm/...`、`vulinbox/...`、`rpa/...`、`crawlerx/...`、`bin-parser/...`、`sarif/...`、`openapi/...`）。

---

## 2. 二进制体积实测（`main` 基线，`darwin/arm64`，`-trimpath -ldflags "-s -w"`）

### 2.1 Full (`gzip_embed`)

| 策略 | 原始体积 | 原始减少 | Zip 体积 | Zip 减少 | `__text` | `__gopclntab` |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: |
| `default`（默认全内联） | 228.10 MiB | — | 81.01 MiB | — | 92.13 MiB | 68.10 MiB |
| `tierA`（冷 parser + 7 三方库） | 217.95 MiB | **-10.15 MiB (-4.45%)** | 77.28 MiB | **-3.73 MiB (-4.60%)** | 88.32 MiB | 65.66 MiB |
| **`tierB`（推荐分级档）** | **211.49 MiB** | **-16.61 MiB (-7.28%)** | **74.91 MiB** | **-6.10 MiB (-7.53%)** | **85.11 MiB** | **63.71 MiB** |
| `all`（`-gcflags=all=-l`） | 199.96 MiB | -28.15 MiB (-12.34%) | 69.64 MiB | -11.37 MiB (-14.04%) | 79.76 MiB | 60.88 MiB |

### 2.2 Slim (`gzip_embed,irify_exclude`)

| 策略 | 原始体积 | 原始减少 | Zip 体积 | Zip 减少 | `__text` | `__gopclntab` |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: |
| `default`（默认全内联） | 171.27 MiB | — | 68.97 MiB | — | 71.10 MiB | 46.54 MiB |
| `tierA`（冷 parser + 7 三方库） | 167.57 MiB | **-3.70 MiB (-2.16%)** | 67.25 MiB | **-1.72 MiB (-2.49%)** | 69.56 MiB | 45.58 MiB |
| **`tierB`（推荐分级档）** | **161.82 MiB** | **-9.45 MiB (-5.52%)** | **65.18 MiB** | **-3.79 MiB (-5.50%)** | **66.64 MiB** | **43.80 MiB** |
| `all`（`-gcflags=all=-l`） | 150.82 MiB | -20.45 MiB (-11.94%) | 60.16 MiB | -8.81 MiB (-12.77%) | 61.51 MiB | 41.13 MiB |

> **亮点**：分级内联消除的是高熵机器码（`__text`）和内联树（`__gopclntab`），**Zip 压缩包转化率高达 ~37–40%**（`tierB` 直接把 Full Zip 压掉 **6.10 MiB**、Slim Zip 压掉 **3.79 MiB**）。

---

## 3. 全系统真实负载性能实测（每项 3 轮取中位数，预热 `YAKIT_HOME`）

| 负载场景 | `default` | `tierA` | `tierB`（推荐） | `all`（`-gcflags=all=-l`） |
| :--- | ---: | ---: | ---: | ---: |
| **YakVM 综合**（50k 循环 + 5k Base64 + 3k JSON） | 181 ms | **179 ms (-1.1%)** | **186 ms (+2.8%)** | 254 ms (**+40.3% 变慢**) |
| **YakVM 纯计算**（200k 位运算紧循环） | 481 ms | **477 ms (-0.8%)** | **480 ms (-0.2%)** | 634 ms (**+31.8% 变慢**) |
| **PHP ANTLR + SSA**（15x 完整解析+SSA） | 83 ms | **80 ms (-3.6%)** | **82 ms (-1.2%)** | 109 ms (**+31.3% 变慢**) |
| **Java ANTLR + SSA**（20x 完整解析+SSA） | 143 ms | **134 ms (-6.3%)** | **137 ms (-4.2%)** | 176 ms (**+23.1% 变慢**) |
| **Go ANTLR + SSA**（40x 完整解析+SSA） | 189 ms | **188 ms (-0.5%)** | **187 ms (-1.1%)** | 252 ms (**+33.3% 变慢**) |
| **SyntaxFlow 查询**（30x 污点流规则匹配） | 55 ms | **56 ms (+1.8%)** | **53 ms (-3.6%)** | 71 ms (**+29.1% 变慢**) |

### 为什么 `tierB` 连 Java/PHP 解析反而略快了一点？
1. ANTLR 解析真正的 CPU 热点在 `github.com/yaklang/antlr/v4` 的 ATN 模拟器和词法扫描循环（以及 `common/yak/ssa` 核心），这些热路径在 `tierB` 中**保持 100% 默认内联**；
2. 生成的 `parser` 与 `*2ssa` 则是体积庞大、分支稀疏的规则函数，关闭它们的内联减少了 7 MiB 机器码膨胀，反而提升了 CPU L1/L2 指令缓存（I-Cache）命中率。

---

## 4. 本地一键复现

```bash
# 校验热路径保护 / 编译器 -m / 日志调用栈 / workflow anchor 单测（必须 GREEN）
go test -v -count=1 ./tools/tiered-inlining/... ./common/sarif

# 查看 tierB 生成的 -gcflags 列表
go run ./tools/tiered-inlining --profile=tierB
```

### 4.1 死规则门禁：`--check-profiles`（持续 CI 阻断门禁）

```bash
# Full 构建：当前 tierB 必须 RED（2 条 inert：antlr4JS/parser、vulinbox/...）
go run ./tools/tiered-inlining --check-profiles --profile=tierB --tags=gzip_embed

# Slim 构建：当前 tierB 必须 RED（14 条 inert；java/... 仍链接 templateconst，因此不算 inert）
go run ./tools/tiered-inlining --check-profiles --profile=tierB --tags=gzip_embed,irify_exclude
```

该模式用 `go list -e -deps [-tags ...] <target>` 求出目标二进制真实的链接依赖宇宙，再与每条 pattern 的 `go list` 结果求交；任何 pattern 的 `linked_dep_matches == 0` 都会让退出码非 0。`go list -e -deps` 只读取构建元数据，**不需要** `*.tar.gz` embed 资产存在。

在 `.github/workflows/essential-tests.yml` 的 `tiered-inlining-anchors` job 中，该命令**没有** `continue-on-error`：一旦出现死规则，Essential Tests 会真正失败。

### 4.2 持续 CI 锚点（必须 GREEN）

`.github/workflows/essential-tests.yml` 的 `tiered-inlining-anchors` job 在 `paths` 命中 `tools/**` 时运行：

```bash
go test -v -count=1 ./tools/tiered-inlining/... ./common/sarif
```

对应的永久断言（全部为 `tools/tiered-inlining/` 下的单测）：

| 文件 | 锚点内容 |
| :--- | :--- |
| `gcflags_test.go` | 热路径（YakVM / SSA / sfvm / yaklib / utils / `pcapx`）永不被 `-l` 覆盖；`ProfilePatterns` 返回隔离副本 |
| `anchor_test.go` | 编译器 `-m` 级证明（`-l` 真的取消内联、tierB 下 yakvm 仍内联）；`--check-profiles` 纯逻辑单测；日志调用栈 `-l` 前后逐字节一致；`-X` build stamp + `go version -m` 截断 caveat |
| `workflow_test.go` | `essential-tests.yml` 保持 `tools/**` 触发、`go test` 锚点、无 `continue-on-error` 的 `--check-profiles`，并接入 `essential-tests-gate` |
| `../sarif/log_caller_inlining_test.go` | `log.*` / `utils.ErrorStack` 的 file:line 归因在默认与 `-l` 构建下完全一致 |

### 4.3 二进制自报 profile（`-X` build stamp）

```bash
go build -ldflags "-X main.inliningProfile=tierB" -o yak-tierB ./common/yak/cmd
yak-tierB version   # 输出 InliningProfile: tierB
```

注意 `go version -m` **不可靠**：重复传入多个 `-gcflags` 时构建信息只保留**最后一条**，因此二进制必须通过 `-X` 自报 profile（`tools/tiered-inlining/anchor_test.go` 对此有永久断言）。

### 4.4 本地基准复现（非 CI 门禁）

`bench.sh` 与 `bench_test.go` 仅用于本地复跑上文的 4 策略体积 / 性能对比，**不进入持续 CI**：

```bash
# 复跑完整的 4 策略体积 + 性能基准对比
bash ./tools/tiered-inlining/bench.sh
```

---

## 5. 团队评审讨论点

本 PR **仅新增持续 CI 门禁与永久锚点**（死规则 `--check-profiles`、编译器 `-m` / 日志调用栈 / `-X` build stamp 单测），**尚未修改任何 CI 发布脚本**，也未合入易在共享 runner 上抖动的基准/语义脚本。是否采纳 `tierB` 接入发布构建，供大家评审后决定：

1. **是否采纳 `tierB` 接入发布构建（`reuse-build.yml` / `exp-cross-build.yml` / `build-linux-manylinux.sh`）？**
   - 零工具链 Patch、零反射风险、跨 Windows/macOS/Linux 原生支持（标准 Go `-gcflags`）。
   - 单独收益即达 **Full -16.6 MiB（Zip -6.1 MiB）/ Slim -9.5 MiB（Zip -3.8 MiB）**，且几乎零性能损耗。
2. **是否还有其他业务热路径需要加入 `gcflags_test.go` 的永久保护白名单？**（例如 `common/yakgrpc` 的高频流式接口、或 `common/ai` 的某些热路径）
3. **与其他优化 PR 的叠加顺序**：本方案与 #5487（源码/泛型瘦身）、#5489（ANTLR `-no-visitor`）及 #5488（Linker 反射裁剪）均可独立正交叠加。
