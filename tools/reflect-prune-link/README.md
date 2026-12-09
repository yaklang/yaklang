# Release-Time Go Linker Reflect-Pruning (`tools/reflect-prune-link`)

`tools/reflect-prune-link` 通过非侵入式 `go build -overlay` + `-toolexec` 包装 Go 链接器（`cmd/link/internal/ld/deadcode.go`），在发布构建阶段按受控规则裁剪未被直接调用、也未被接口分发、仅因 `d.reflectSeen` 被动保活的内部导出方法，从而显著减小 `yak` 发布二进制体积。

## 1. 工作原理与安全边界

Go 链接器只要在程序中检测到动态 `reflect.Value.MethodByName` / `reflect.Type.MethodByName` 调用，就会将 `d.reflectSeen` 置为 `true`，导致所有可达类型的全部导出方法都被强制保活（包括上万个 ANTLR/AST 生成方法、gRPC/protobuf 生成方法、`go-rod` CDP 绑定、vendored gVisor 等）。

补丁仅在 `deadcode.go` 的 `reflectSeen` 分支加入过滤器：

```go
// 原始逻辑：
if (d.reflectSeen && (m.isExported() || d.dynlink)) || d.ifaceMethod[m.m] || d.genericIfaceMethod[m.m.name]

// 补丁后：
if (d.reflectSeen && (m.isExported() || d.dynlink) && !yakReflectFilter.match(d.ldr, m.src)) || d.ifaceMethod[m.m] || d.genericIfaceMethod[m.m.name]
```

核心不变量：
1. **绝不裁剪直接调用的方法**。
2. **绝不裁剪任何满足接口的方法**（`d.ifaceMethod` / `d.genericIfaceMethod` 保持原样）。
3. **泛型实参剥离**：`stripGenericArgs` 先剥离符号名中的 `[...]` 类型实参，避免泛型容器（如 `omap.OrderedMap[string, *ssa.Function]`）被类型实参所属包误命中。
4. **保护优先**：`!` 前缀规则同时匹配 `ldr.SymPkg` 与剥离泛型后的符号名，优先于黑名单生效。
5. **一键回退**：所有发布流水线（`reuse-build.yml` / `exp-cross-build.yml` / `build-linux-manylinux.sh`）均支持 `reflect_prune_profile=off` 完整回退到原生 Go 链接器。
6. **Go 升级防静默漂移**：`PatchDeadcodeSource` 校验精确代码锚点，Go 升级导致 `deadcode.go` 变更时会显式报错。
7. **跨平台构建**：
   - **Linux (`manylinux2014`) & macOS**：通过 `-overlay` + `-toolexec` 在临时目录构建并调用 patched `link`，不修改 `GOROOT`（兼容 `:ro` 挂载）。
   - **Windows**：为避免 `-toolexec` 禁用 `@argsfile` 触发 `CreateProcess` 32 KB 命令行上限（如 473 个文件的 `javajive/classparser`），在临时 CI runner 上通过 `try/finally` 临时替换 `GOTOOLDIR\link.exe` 并在构建结束后还原。

## 2. 运行时无 Panic 契约

Go 链接器裁剪反射保活方法时，不会改写 `uncommonType.Mcount`，而是将被裁方法的 `m.Mtyp` 留空（或指向 `runtime.unreachableMethod`）。因此所有会遍历 `reflect.Type.Method(i)` 或动态调用 `MethodByName` 的生产入口均已改为使用 `common/utils.SafeReflect*`（共 9 处：`yakvm/native_method.go`、`common/yak/document.go`、`common/yakdocument/dumper.go`、`common/yak/ssa/extern_instance.go`、`antlr4yak`/`antlr4Lua` 运算符、`yaklib/builtin/number.go`、`common/utils/cli/cli.go`、`codec/codegrpc/codec_flow_exec.go`），确保被裁方法安全退化为“方法不可用”而非触发 panic。

## 3. 内置档位（`on` / `off`）

| 档位 | 行为 |
| :--- | :--- |
| `on`（默认） | 14 条生成解析器/内部传输包黑名单 + 15 条脚本可见包 `!` 保护规则（见 `profiles.go`） |
| `off` / `none` | 完全关闭裁剪，直接走原生 Go 链接器 |

### 实测收益（`linux/amd64`，`-trimpath -ldflags "-s -w"`）

| 构建 | 裁剪方法数 | 基线原始体积 | `on` 原始体积 | 原始减少 | `gzip -6` 减少 |
| :--- | ---: | ---: | ---: | ---: | ---: |
| **Full** | 48,401+ | 241.13 MiB | **224.04 MiB** | **-17.09 MiB (-7.09%)** | **-2.47 MiB (-2.92%)** |
| **Slim (`irify_exclude`)** | 20,460+ | 180.07 MiB | **172.89 MiB** | **-7.17 MiB (-3.98%)** | **-1.21 MiB (-1.67%)** |

> 注：随着 `main` 上新增解析器代码，当前最新基线下 Full 实测可裁剪 54,000–61,000+ 个反射保活方法；全仓 `go test ./...`（614 个含测试包）在 `--profile on` 下验证 0 回归。

## 4. CLI 用法

```bash
# 1. 编译 patched Go 链接器
CGO_ENABLED=0 go build -buildvcs=false -o /tmp/reflect-prune-link ./tools/reflect-prune-link
/tmp/reflect-prune-link prepare -o /tmp/yak-link

# 2. 使用 --profile on 构建 yak
go build \
  -toolexec="/tmp/reflect-prune-link exec --link /tmp/yak-link --profile on --verbose --" \
  -o /tmp/yak \
  common/yak/cmd/yak.go

# 3. 审计逐包裁剪报告（纯 Go，无需 Python）
YAK_REFLECT_PRUNE_REPORT=/tmp/prune-report.json \
  go build -toolexec="/tmp/reflect-prune-link exec --link /tmp/yak-link --profile on --" \
  -o /tmp/yak common/yak/cmd/yak.go
/tmp/reflect-prune-link check-report /tmp/prune-report.json
```

支持子命令：
- `prepare -o <path>`：用 `-overlay` 编译带补丁的 `cmd/link`。
- `exec --link <path> [--profile on|off] [--keep-file <path>] [--strict-keep] [--verbose] -- <tool> <args...>`：`-toolexec` 包装器，同时将过滤器内容写入 `-V=full` 缓存标识防止 Go build cache 串味。
- `patterns [--profile on|off]` / `profiles`：打印内置档位规则。
- `allowlist --keep-file <path>`：规范化并打印外部 keep allowlist 规则。
- `check-report [--min-pruned 1] [--top 10] <report.json>`：校验并打印 `YAK_REFLECT_PRUNE_REPORT` 逐包统计。

## 5. CI 门禁与本地复现

本地直接运行与 CI 完全一致的门禁脚本：

```bash
# 全量运行（构建 + 冷启动门禁 + 全部单测 + stock/on/off 反射闭包锚点）
./scripts/ci/test-reflect-prune.sh

# 仅跑构建与冷启动门禁（对应 Essential Tests / prepare-yak）
./scripts/ci/test-reflect-prune.sh --mode build --yak-out /tmp/yak

# 仅跑工具单测与反射闭包锚点（对应 Essential Tests / reflect-prune-anchors）
./scripts/ci/test-reflect-prune.sh --mode anchors
```

门禁覆盖项：
1. `go test -count=1 ./tools/reflect-prune-link/...`：补丁锚点漂移、泛型实参剥离、缓存标识、端到端裁剪、`check-report` 及 workflow 契约单测。
2. 剪枝后 `yak` 在全新 `YAKIT_HOME` 下执行 `str`/`js`/`ssa.Parse`+`SyntaxFlow` 启动与反射门禁。
3. 原版链接器录制 `common/yak` 反射闭包 golden（`YAK_REFLECT_GOLDEN_OUT`）。
4. `--profile on`（`YAK_REFLECT_GOLDEN_PROFILE=on`）：校验仅 `on` 档黑名单类型被裁剪、`SafeReflect*` 全闭包零 panic、`check-report` 确认实际发生裁剪，且 `TestEngineToDocumentHelperWithVerboseInfo` / `TestReflectPruneNativeMethodFieldAccessAnchor` 通过。
5. `--profile off`（`YAK_REFLECT_GOLDEN_PROFILE=off`）：**零跳过全量双向比对** + 硬断言 `prunedTypes == 0 && prunedMethods == 0 && rawPanics == 0`，证明回滚档与原版 Go 链接器完全等价；同时运行 `TestDiffReflectGoldenModes` 负对照单测校验比较器本身。
