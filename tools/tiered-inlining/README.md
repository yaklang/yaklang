# Tiered Inlining (`tools/tiered-inlining`)

`tools/tiered-inlining` 通过原生 Go 编译器参数 `-gcflags="<pkg>=-l"`，在发布构建阶段仅对冷路径/生成代码/外围重型包关闭内联，保留全部核心热路径的默认内联，以**零工具链补丁、零反射风险、零热路径性能回退**缩减 `yak` 二进制与压缩包体积。

## 1. 原理与热路径红线

Go 编译器默认开启标准内联，传入 `-gcflags="<pkg-pattern>=-l"` 会对匹配包关闭内联，显著减少 `.text` 机器码膨胀与 `.gopclntab`（`inltree` / `pctab`）体积。

- **保持默认内联的热路径（单测双向强制保护，见 `gcflags_test.go`）**：
  - `std` / `runtime`、`github.com/yaklang/antlr/v4`
  - `common/yak/antlr4yak/yakvm`、`common/yak/ssa`、`common/yak/ssaapi`、`common/yak/yaklib`、`common/syntaxflow/sfvm`
  - `common/utils`、`common/pcapx`、`common/bin-parser`、`common/ai/ytoken`、`common/ai/rag/hnsw`
- **禁用内联的冷包（`--profile=on`，28 条规则，见 `gcflags.go`）**：
  - 16 组生成解析器与语言前端目录（`csharp/...`、`rust/...`、`php/...`、`java/...`、`cpp/...`、`kotlin/...`、`scala/...`、`python/...`、`antlr4{go,c,yak,nasl,Lua}/parser`、`syntaxflow/sf`、`suricata/parser`、`typescript/frontend/ast`）
  - 7 个重型冷三方/vendored 库（`excelize/v2`、`go-rod/rod`、`blackfriday/v2`、`javajive`、`gvisor`、`google.golang.org/grpc`、`gopacket`）
  - 5 组外围冷业务包（`yakgrpc`、`wsm`、`rpa`、`crawlerx`、`openapi`）

支持档位：
- `on`（发布构建默认）：启用上述 28 条冷包 `-l` 规则，并通过 `-ldflags "-X main.inliningProfile=on"` 自报。
- `off` / `default` / `none`：关闭分级禁内联，回退至 Go 默认全内联。

---

## 2. Benchmark 实测报告（`main` 基线 `eb4ad3e8fb`，`linux/amd64`，Go `1.22.12`）

构建参数：`-trimpath -ldflags "-s -w"`，同机同基线对比 `off`（默认全内联）与 `on`（28 条冷包 `-l`）。

### 2.1 二进制与压缩体积

| 构建 | 档位 | 原始体积 | 原始变化 | `gzip -6` | 压缩变化 | `.text` | `.gopclntab` |
| :--- | :--- | ---: | ---: | ---: | ---: | ---: | ---: |
| **Full** | `off`（默认） | 229.49 MiB (`240,638,480` B) | — | 77.25 MiB (`81,000,843` B) | — | 95.32 MiB | 70.09 MiB |
| **Full** | **`on`** | **221.53 MiB (`232,292,816` B)** | **-7.96 MiB (-3.47%)** | **72.87 MiB (`76,404,533` B)** | **-4.38 MiB (-5.67%)** | **93.53 MiB** | **67.55 MiB** |
| **Slim (`irify_exclude`)** | `off`（默认） | 169.36 MiB (`177,583,888` B) | — | 64.14 MiB (`67,254,767` B) | — | 77.15 MiB | 46.43 MiB |
| **Slim (`irify_exclude`)** | **`on`** | **165.05 MiB (`173,067,344` B)** | **-4.31 MiB (-2.54%)** | **61.72 MiB (`64,719,324` B)** | **-2.42 MiB (-3.77%)** | **75.45 MiB** | **45.24 MiB** |

> 说明：由于 `.gopclntab`（高熵 varint 编码）与 `.text` 同步缩减，压缩体积收益比例（Full `-5.67%` / Slim `-3.77%`）显著高于原始体积比例。

### 2.2 全系统真实负载性能（预热 `YAKIT_HOME`，3 轮取中位数）

| 负载场景 | `off`（默认） | `on` | 变化 |
| :--- | ---: | ---: | ---: |
| **YakVM 综合**（50k 循环 + 5k Base64 + 3k JSON） | 185 ms (`186/185/185`) | **179 ms (`179/182/178`)** | **-3.2%** |
| **YakVM 纯计算**（200k 位运算紧循环） | 325 ms (`322/332/325`) | **323 ms (`318/326/323`)** | **-0.6%** |
| **PHP ANTLR + SSA**（15x 完整解析+SSA） | 44 ms (`46/44/41`) | **43 ms (`44/43/43`)** | **-2.3%** |
| **SyntaxFlow 查询**（30x 污点流规则匹配） | 10 ms (`10/11/10`) | **10 ms (`10/11/10`)** | **0.0%** |
| **Java ANTLR + SSA**（20x 完整解析+SSA） | 60 ms (`60/61/60`) | **60 ms (`60/60/60`)** | **0.0%** |
| **Go ANTLR + SSA**（40x 完整解析+SSA） | 106 ms (`105/107/106`) | **106 ms (`106/107/103`)** | **0.0%** |

结论：6 项真实系统负载均在 `-3.2% ~ 0.0%` 区间，**零性能回退**。

---

## 3. 用法与 CI 门禁

```bash
# 打印 -gcflags 列表
go run ./tools/tiered-inlining --profile=on

# 死规则门禁：校验每条规则在目标二进制中至少命中 1 个真实链接包
go run ./tools/tiered-inlining --check-profiles --profile=on --tags=gzip_embed

# 运行全部单测与编译/调用栈/workflow 锚点
go test -v -count=1 ./tools/tiered-inlining/...

# 构建并自报 profile（注意：go version -m 仅保留最后一条 -gcflags，因此通过 -X 自报）
go build -ldflags "-X main.inliningProfile=on" $(go run ./tools/tiered-inlining --profile=on) -o yak ./common/yak/cmd
./yak version
```

发布流水线（`reuse-build.yml`、`exp-cross-build.yml`、`.github/scripts/build-linux-manylinux.sh`）默认启用 `inlining_profile=on`，并支持 `inlining_profile=off` 一键回退。
