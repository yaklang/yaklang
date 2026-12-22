# ssa2llvm

`ssa2llvm` 负责把 YakSSA lowering 到 LLVM IR，并继续产出汇编、目标文件和原生可执行文件。当前主路径是 **AOT 编译 + `libyak.a` 运行时链接**，不再依赖早期的 JIT-only 试验路径。

当前统一约定：

- 调用 ABI 统一为单参数 `InvokeContext`
- 普通 Yak 函数、builtin/stdlib、runtime shadow method、`go` 异步调用都经由 `yak_runtime_invoke`
- 复杂对象通过 Go object + shadow object + Boehm GC 混合模型运行
- 测试以“最终二进制可运行且输出正确”为准，不再依赖 hook/stub 复制运行时行为

## 依赖安装

在 Ubuntu/Debian 上执行：

```bash
./common/yak/ssa2llvm/scripts/install_deps_ubuntu.sh
```

脚本会安装 `ssa2llvm` 运行和测试所需依赖（LLVM、clang、zlib/zstd、libgc 等）。

## 构建运行时静态库

链接原生二进制前，需要先准备 `libyak.a`：

```bash
./common/yak/ssa2llvm/scripts/build_runtime_go.sh
```

产物位置：

- `common/yak/ssa2llvm/runtime/libyak.a`

带 **`ssa2llvm_runtime_debug`** 的诊断版（`GCLOG`、`[yak-runtime]` 等，见「三条独立轨道」）：

```bash
SSA2LLVM_RUNTIME_DEBUG=1 ./common/yak/ssa2llvm/scripts/build_runtime_go.sh
```

## 构建 CLI

```bash
go build -o ./ssa2llvm ./common/yak/ssa2llvm/cmd
```

常用命令示例：

```bash
./ssa2llvm compile demo.yak
./ssa2llvm compile demo.yak --emit-llvm
./ssa2llvm compile demo.yak --emit-asm
./ssa2llvm compile demo.yak -c
./ssa2llvm run demo.yak
```

### Yak 插件类型（`--plugin-type`）

把 Yakit 插件脚本编成带 CLI 的原生二进制时，可指定插件外壳：

| `--plugin-type` | 说明 |
|-----------------|------|
| `yak`（默认） | 不包外壳；适合 coreplugin、完整脚本 |
| `codec` | 读 `--param`，调用 `handle(param)`，打印结果 |
| `port-scan` | 用 CLI 拼扫描结果对象，调用 `handle(result)` |
| `mitm` | **不支持**（编译报错） |

```bash
# codec 示例
./ssa2llvm compile -o codec.bin plugin.yak --plugin-type codec
./codec.bin --param "hello"

# 原生 Yak / coreplugin 示例
./ssa2llvm compile -o detect.bin "./path/to/SSA 项目探测.yak" --plugin-type yak
export YAKIT_HOME="$PWD/.db"
./detect.bin --target /path/to/project --language php
```

`yakit.Info` / `yakit.Code` 等在二进制中会输出到 stdout（如 `[yakit][info]`、`[code] {...}`）。细节见 **`docs/yak-plugin-types.md`**。

## 运行时交付模式

### 1. 默认模式：链接本地 `libyak.a`

适合源码仓库内开发与测试。编译前先执行 `build_runtime_go.sh` 即可。

### 2. 嵌入 runtime 到 CLI

```bash
./common/yak/ssa2llvm/scripts/build_runtime_embed.sh
go build -tags ssa2llvm_gzip_embed -o ./ssa2llvm ./common/yak/ssa2llvm/cmd
```

会在 `common/yak/ssa2llvm/runtime/embed/` 下生成：

- `ssa2llvm-runtime.tar.gz`
- `ssa2llvm-runtime-src.tar.gz`

### 3. 现场编译 runtime：`--stdlib-compile`

```bash
./ssa2llvm compile demo.yak --stdlib-compile
```

该模式会释放 `ssa2llvm-runtime-src.tar.gz`，再执行 `go build -buildmode=c-archive` 生成临时 `libyak.a`，最后进入 clang 链接阶段。

## Profile、混淆与链接预处理（三条独立轨道）

三者正交，语义分开配置：

1. **Go 运行时诊断**：仅当使用构建标签 **`ssa2llvm_runtime_debug`** 编译 `runtime_go` 时，才启用 `GCLOG` 与 `[yak-runtime]` 等诊断输出；默认静态库/嵌入构建不包含这些路径。
2. **LLVM obfuscators**：写在 profile 的 **`obfuscators`** 里（addsub、virtualize 等），走 SSA/LLVM 混淆管线。
3. **`link_prep`**：链接前对 **`libyak.a` / obf 归档** 做符号级处理（当前为 C 链接可见运行时符号重命名）。**不属于** obfuscator，也不挂 `KindLLVM`。

未传 `--profile` 时保持历史行为：**不重命名**运行时符号。加载 profile 后若省略 `link_prep` 整节，则 **默认开启** 符号随机化；内置 `resilience-*` 与 `debug-stable-runtime` 通过 `link_prep.randomize_runtime_symbols: false` 固定稳定导出名。细节、工具链（`ar` / `nm` / `objcopy`）与 ELF 注意点见 **`docs/link-prep.md`**。

## 当前覆盖的关键能力

- 普通函数调用、递归调用、`go` 异步调用（含异步 `SideEffect` 延后到同步点再读值）
- `defer` / `panic` / `recover` / `try-catch-finally`
- `sync.NewWaitGroup` / `NewSizedWaitGroup` / `NewLock` / `NewMutex` / `NewRWMutex`
- `sync.NewMap` / `NewPool` / `NewOnce` / `NewCond` 构造入口
- Go shadow object 反射方法分发
- `make([]int)` / `make([]int, n)` / `append(a, x)` 这类 slice 基础能力
- closure freevalue / parameter capture 基线
- **Yak 插件类型**：`cli` 收参、`yakit` 日志/`Code`、`codec` / `port-scan` 外壳（见 `docs/yak-plugin-types.md`）
- **yaklib 导出**：`ssa.NewConfig`、`codec.*` 等经 runtime 派发；map 成员写、side-effect / phi 有回归测试

## 测试与验证

建议在 worktree 内准备独立 DB 目录再跑测试：

```bash
mkdir -p .db
export YAKIT_HOME="$PWD/.db"
./common/yak/ssa2llvm/scripts/build_runtime_go.sh
go test ./common/yak/ssa2llvm/... -count=1 -timeout=30m
```

如果出现 `runtime library not found`，通常说明还没先构建 `common/yak/ssa2llvm/runtime/libyak.a`。

全量 `tests` 包在 Linux 上约需 8–10 分钟；Go 默认 10 分钟包超时可能不够，请使用 `-timeout=30m`。插件与 `yakit.Code` 可单独跑：

```bash
go test ./common/yak/ssa2llvm/tests/ -run 'TestYakPluginType|TestYaklibSSA_|TestCorePlugin_RunSSADetect' -count=1
```

## 机制文档

- Yak 插件类型、`cli`、`yakit`：`common/yak/ssa2llvm/docs/yak-plugin-types.md`
- `link_prep`、运行时符号重命名与 profile 默认：`common/yak/ssa2llvm/docs/link-prep.md`
- builtin ID、stdlib 与 runtime shadow method：`common/yak/ssa2llvm/docs/dispatch-and-stdlib.md`
- `InvokeContext`、函数调用、closure binding 与 goroutine：`common/yak/ssa2llvm/docs/context-call-and-goroutine.md`
- `defer` / `panic` / `recover` / `try-catch-finally`：`common/yak/ssa2llvm/docs/error-handling.md`
- GC、shadow object、async roots：`common/yak/ssa2llvm/docs/gc-mechanism.md`

## 关键目录

- `common/yak/ssa2llvm/compiler`：SSA → LLVM lowering、wrapper、call/error lowering、函数级编译上下文
- `common/yak/ssa2llvm/runtime`：`libyak.a`、ABI 定义、Go runtime glue、embed 资源
- `common/yak/ssa2llvm/tests`：从 IR 到最终二进制输出的集成测试
- `common/yak/ssa2llvm/obfuscation`：SSA/LLVM obfuscator 注册与实现

## Binary size

`build_cli.sh` builds the core/net/staticanalyze ladder, then embeds one tier in
the CLI. The default is the largest tier (staticanalyze), so the binary can
compile any script offline. That archive is about 440 MB; the CLI's own code
and embedded yaklang resources add another ~700 MB before stripping.

- Release builds must use `build_cli.sh`; it passes `-ldflags '-s -w'`.
  A plain `go build` keeps debug info and is about 1.3 GB.
- To shrink the fallback, set `SSA2LLVM_EMBED_TIER=core` (or `net`). Run
  `scripts/build_tiers.sh` to produce `build/tiers/` and ship it next to the
  binary: the compiler looks in
  `SSA2LLVM_TIER_DIR`, `<exe-dir>/ssa2llvm-tiers/`, and
  `$YAKIT_HOME/ssa2llvm/tiers/`.
- Without the on-disk ladder, a script that needs a larger module set fails
  with an explicit "embedded runtime has no yaklib module ..." error.
