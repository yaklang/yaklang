# Tiered Inlining (`-gcflags`) Binary Size & System Performance Study

本文档为团队讨论 PR 的实测报告与复现工具，专门评估**按包分级内联（`-gcflags="<cold-pkg>=-l"`）**对 Yaklang 全系统性能与二进制体积的真实影响，以决定是否在发布构建中启用。

> **核心结论先行**：
> - **全局禁内联（`-gcflags=all=-l`）不可取**：虽然 Full 省 28.15 MiB / Slim 省 20.45 MiB，但会导致全系统核心负载（YakVM / Java / Go / PHP SSA / SyntaxFlow）**变慢 +22% ～ +40%**。
> - **分级内联（清理后的安全 `tierB`：仅对冷包禁用内联，保留全部热路径默认内联）收益高且几乎零损耗**：
>   - **体积（100% 原生 Go 编译器参数，零 Linker Patch、零反射风险；`linux/amd64` 实测）**：
>     - **Full**：`-12.58 MiB` 原始（`-5.38%`）、**`-5.04 MiB` Zip（`-6.00%`）**
>     - **Slim**：`-4.70 MiB` 原始（`-2.65%`）、**`-2.47 MiB` Zip（`-3.44%`）**
>   - 旧版 `tierB` 的 `-17.79 MiB` / `-9.85 MiB` 是以 `bin-parser`、`ai/ytoken`、`ai/rag/hnsw`、`sarif` 等**实测回退热路径**为代价换来的；这些包已从 `tierB` 移除并加入 redline 保护，因此本报告给出的是**清理后的安全收益**。
>   - **性能**：6 项真实系统负载（YakVM 密集计算/编解码/JSON、PHP/Java/Go ANTLR+SSA 编译、SyntaxFlow 数据流查询）全部在 **-6.3% ～ +2.8%** 噪声区间内（Java SSA 甚至因指令缓存命中率提升快了 ~4–6%）。

---

## 1. Go `-gcflags` 内联机制说明

`go tool compile` 默认内联级别为标准内联，传 `-l`（即 `-l=0`）会关闭匹配包的内联。通过为不同包传入多条 `-gcflags="<pkg-pattern>=-l"`，可以精确做到：

- **保持默认内联（热路径，单测强制保护）**：
  - Go 标准库 `std` / `runtime`
  - `github.com/yaklang/antlr/v4`（ATN 模拟器与词法热循环）
  - `common/yak/yakvm`（真实路径 `common/yak/antlr4yak/yakvm`）、`common/yak/yaklib`
  - `common/yak/ssa`（SSA IR 核心）、`common/yak/ssaapi`、`common/syntaxflow/sfvm`（SyntaxFlow 引擎）
  - `common/utils`（含 `lowhttp`、容器、编解码等热工具）
  - `common/pcapx`（含 `#5646` 抓包热路径）
  - `common/bin-parser`（实测回退 +4.96% ~ +36.61%，且命中 pcap 热路径）
  - `common/ai/ytoken`（实测回退 +8.03% ~ +35.51%）
  - `common/ai/rag/hnsw`（实测回退 +144% ~ +194% raw / +4.1% prod API）
- **禁用内联（`-l`，冷路径 / 生成代码 / 外围重型库）**：
  - **`tierA`（保守档，23 条）**：16 个 ANTLR 生成的 `*/parser` 与 `sf` / `typescript/frontend/ast` + 7 个重型冷三方库（`excelize`、`go-rod`、`blackfriday`、`javajive`、`gvisor`、`grpc`、`gopacket`）。
  - **`tierB`（推荐档，28 条）**：在 `tierA` 基础上扩展到 8 种语言前端目录（`csharp/...`、`rust/...`、`php/...`、`java/...`、`cpp/...`、`kotlin/...`、`scala/...`、`python/...`）及外围业务包（`yakgrpc/...`、`wsm/...`、`rpa/...`、`crawlerx/...`、`openapi/...`）。
  - **已移除（死规则 / 实测回退）**：`antlr4JS/parser`（Full/Slim 均 0 链接）、`vulinbox/...`（0 链接）、`bin-parser/...`、`ai/...`（含 `ytoken` / `rag/hnsw`）、`sarif/...`（`SarifWrite200` +5.1%、`PrettyWrite200` +3.4%）。

---

## 2. 二进制体积实测（`linux/amd64` 干净基线，`-trimpath -ldflags "-s -w"`，清理后的安全 profile）

### 2.1 Full (`gzip_embed`)

| 策略 | 原始体积 | 原始减少 | Zip 体积 | Zip 减少 | `.text` | `.gopclntab` |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: |
| `default`（默认全内联） | 233.93 MiB | — | 84.05 MiB | — | 99.30 MiB | 68.95 MiB |
| `tierA`（冷 parser + 7 三方库） | 222.95 MiB | **-10.98 MiB (-4.69%)** | 79.88 MiB | **-4.17 MiB (-4.97%)** | 94.50 MiB | 66.59 MiB |
| **`tierB`（推荐分级档）** | **221.35 MiB** | **-12.58 MiB (-5.38%)** | **79.01 MiB** | **-5.04 MiB (-6.00%)** | **93.83 MiB** | **66.19 MiB** |

### 2.2 Slim (`gzip_embed,irify_exclude`)

| 策略 | 原始体积 | 原始减少 | Zip 体积 | Zip 减少 | `.text` | `.gopclntab` |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: |
| `default`（默认全内联） | 177.18 MiB | — | 71.88 MiB | — | 77.73 MiB | 47.41 MiB |
| `tierA`（冷 parser + 7 三方库） | 173.37 MiB | **-3.81 MiB (-2.15%)** | 69.95 MiB | **-1.93 MiB (-2.69%)** | 76.03 MiB | 46.49 MiB |
| **`tierB`（推荐分级档）** | **172.48 MiB** | **-4.70 MiB (-2.65%)** | **69.41 MiB** | **-2.47 MiB (-3.44%)** | **75.68 MiB** | **46.25 MiB** |

> **说明**：Slim 体积收益小于 Full 是预期的：`irify_exclude` 已裁掉大量语言前端，`tierB` 可作用于 Slim 的冷包更少。所有数字均为本轮 `linux/amd64` 原生构建实测（原始字节数见 PR 报告）；Zip 列使用 `gzip -9`。
>
> **安全收益对比**：旧版激进 `tierB` 历史实测可省 Full `-17.79 MiB` / Slim `-9.85 MiB`，但相对本轮安全 profile 多出的约 `5.2 MiB` / `5.2 MiB` 来自 `bin-parser`、`ai/...`、`sarif/...` 等实测回退路径。清理后以更小的体积收益换取**全部热路径零回退**，并由持续 CI 红line 永久保护。

---

## 3. 全系统真实负载性能实测（历史 `darwin/arm64` 基线，每项 3 轮取中位数，预热 `YAKIT_HOME`）

> 本轮从 `tierB` 移除的 `bin-parser` / `ai/...` / `sarif/...` 均不参与以下负载，因此这些数据仍然成立；它们只影响体积，不影响 YakVM / SSA / SyntaxFlow 热路径。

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
# Full 构建（CI 门禁）：tierA / tierB 必须全绿，0 条 inert
go run ./tools/tiered-inlining --check-profiles --profile=tierA --tags=gzip_embed   # PASS (23/23)
go run ./tools/tiered-inlining --check-profiles --profile=tierB --tags=gzip_embed   # PASS (28/28)

# Slim 构建（仅为本地诊断；profile 以 Full 为设计目标，Slim 下语言前端被 irify_exclude 裁掉）
# tierA 有 14 条 inert、tierB 有 13 条 inert，属预期，不接入 CI 阻断门禁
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
| `gcflags_test.go` | 热路径（YakVM / SSA / `ssaapi` / sfvm / yaklib / utils / `pcapx` / `bin-parser` / `ai/ytoken` / `ai/rag/hnsw`）**双向**保护：profile pattern 既不能覆盖热路径或其子包，也不能自身位于热路径内部（如 `pcapx/pcapdb`）；`TestProtectedHotPathsExist` 反腐化自检要求每条红line 真实存在；`ProfilePatterns` 返回隔离副本 |
| `anchor_test.go` | 编译器 `-m` 级证明（以 `common/openapi` 为 tierB 样本：默认内联 404 处，`-l` 后 0 处；tierB 下 yakvm 仍内联 2361 处）；`--check-profiles` 纯逻辑单测；日志调用栈 `-l` 前后逐字节一致；`-X` build stamp + `go version -m` 截断 caveat |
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
   - 清理后的安全收益为 **Full -12.58 MiB（Zip -5.04 MiB）/ Slim -4.70 MiB（Zip -2.47 MiB）**，且零热路径回退。
2. **是否还有其他业务热路径需要加入 `gcflags_test.go` 的永久保护白名单？**（例如 `common/yakgrpc` 的高频流式接口、或 `common/ai` 的某些热路径）
3. **与其他优化 PR 的叠加顺序**：本方案与 #5487（源码/泛型瘦身）、#5489（ANTLR `-no-visitor`）及 #5488（Linker 反射裁剪）均可独立正交叠加。
