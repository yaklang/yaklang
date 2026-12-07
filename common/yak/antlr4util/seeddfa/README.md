# Pre-Warmed ANTLR Seed DFA Assets (`assets/*.dfa.zst`)

本目录存放 7 门重度 ANTLR 前端（`c`、`cpp`、`csharp`、`golang`、`java`、`kotlin`、`rust`）的预热 SLL `ParserATNSimulator` 种子状态表（`assets/*.dfa.zst`），用于在首个文件解析前毫秒级恢复高频决策的标量 DFA 状态与符号化谓词树，消除冷启动 ATN 闭包开销。

## 1. 全量资产清单与 `.g4` 映射表

| 种子资产文件 (`assets/*.dfa.zst`) | 对应语法定义 (`.g4`) | 生成的 Parser ATN 入口 | 运行时挂载点 | 单语言定向刷新命令 |
| :--- | :--- | :--- | :--- | :--- |
| `assets/c.dfa.zst` | `common/yak/antlr4c/CLexer.g4`, `CParser.g4` | `antlr4c/parser.GetParserSerializedATN()` | `c2ssa/builder.go` (`&seeddfa.C`) | `go test -count=1 -run '^TestGenerateSeedDFA$' ./common/yak/ssaapi -args -seeddfa.regen -seeddfa.lang=c` |
| `assets/cpp.dfa.zst` | `common/yak/cpp/CPPLexer.g4`, `CPPParser.g4` | `cpp/parser.GetCPPParserSerializedATN()` | `cpp/cpp2ssa/builder.go` (`&seeddfa.CPP`) | `go test -count=1 -run '^TestGenerateSeedDFA$' ./common/yak/ssaapi -args -seeddfa.regen -seeddfa.lang=cpp` |
| `assets/csharp.dfa.zst` | `common/yak/csharp/CSharpLexer.g4`, `CSharpParser.g4` | `csharp/parser.GetCSharpParserSerializedATN()` | `csharp/csharp2ssa/builder.go` (`&seeddfa.CSharp`) | `go test -count=1 -run '^TestGenerateSeedDFA$' ./common/yak/ssaapi -args -seeddfa.regen -seeddfa.lang=csharp` |
| `assets/golang.dfa.zst` | `common/yak/antlr4go/GoLexer.g4`, `GoParser.g4` | `antlr4go/parser.GetGoParserSerializedATN()` | `go2ssa/builder.go` (`&seeddfa.Go`) | `go test -count=1 -run '^TestGenerateSeedDFA$' ./common/yak/ssaapi -args -seeddfa.regen -seeddfa.lang=golang` |
| `assets/java.dfa.zst` | `common/yak/java/JavaLexer.g4`, `JavaParser.g4` | `java/parser.GetJavaParserSerializedATN()` | `java/java2ssa/builder.go` (`&seeddfa.Java`) | `go test -count=1 -run '^TestGenerateSeedDFA$' ./common/yak/ssaapi -args -seeddfa.regen -seeddfa.lang=java` |
| `assets/kotlin.dfa.zst` | `common/yak/kotlin/KotlinLexer.g4`, `KotlinParser.g4` | `kotlin/parser.GetKotlinParserSerializedATN()` | `kotlin/kotlin2ssa/builder.go` (`&seeddfa.Kotlin`) | `go test -count=1 -run '^TestGenerateSeedDFA$' ./common/yak/ssaapi -args -seeddfa.regen -seeddfa.lang=kotlin` |
| `assets/rust.dfa.zst` | `common/yak/rust/RustLexer.g4`, `RustParser.g4` | `rust/parser.GetRustParserSerializedATN()` | `rust/rust2ssa/builder.go` (`&seeddfa.Rust`) | `go test -count=1 -run '^TestGenerateSeedDFA$' ./common/yak/ssaapi -args -seeddfa.regen -seeddfa.lang=rust` |

---

## 2. 资产安全属性与 `.g4` 变更四层防呆机制

1. **纯整数结构，不含任何源码文本**：
   `*.dfa.zst` 由 `github.com/yaklang/antlr/v4.ExportSeedDFA` 导出并用 `zstd` 压缩，仅包含整数类型的 ATN 状态编号、Token 类型编号、预测分支号与符号化谓词下标，不包含任何训练源码内容。
2. **运行时 100% 防过期兜底（绝不因未更新 Seed 导致报错或无法工作）**：
   每个 `.dfa.zst` 头部均内嵌对应解析器 `serializedATN` 的 **32 字节 SHA-256 指纹**。若修改了 `.g4` 并重新生成了 `*_parser.go`，但尚未刷新对应的 `.dfa.zst`：
   - 运行时 `antlr.ImportSeedDFA` 会在 `< 1 µs` 内检测到 SHA-256 不匹配，直接返回 `(false, nil)` 忽略旧种子表，**自动无感退回标准动态 ATN 闭包构建**，解析行为与语法树 **100% 正常可用**（仅失去冷启动预热加速，绝不会崩溃或产出错误 AST）。
3. **代码生成脚本自动联动刷新**：
   使用 `common/yak/antlr4util/antlr4`（或 `antlr4.bat`，各语言的 `gen.sh` / `antlr4-schema.sh` 均统一调用该脚本）重新生成上述 7 门语言的 `.g4` 时，脚本会在生成 Go 代码后**自动刷新对应语言的 `assets/<lang>.dfa.zst`**。
4. **双层 CI 指纹强校验门禁（防止遗漏提交新 Seed）**：
   - `common/yak/antlr4util/seeddfa` 中的 `TestSnapshotsValidateATNFingerprints`
   - `common/yak/ssaapi` 中的 `TestEmbeddedSeedDFA`
   两个测试均在 CI 中逐一校验全部 7 个 `.dfa.zst` 是否与当前生成的 Parser `serializedATN` 完全匹配。若手动绕过 `antlr4` 脚本更新了 `.g4` 而忘记刷新 `.dfa.zst`，CI 单测会立即报错并打印精确的一键刷新命令。
5. **精简构建零体积增量**：
   通过 `//go:build !irify_exclude`（见 `embedded.go` / `excluded.go`）隔离，`-tags irify_exclude`（CI `slim-gate`）下不嵌入任何 `.dfa.zst` 字节。

---

## 3. 如何生成 / 更新 `assets/*.dfa.zst`

### 方式一：通过 `antlr4` / `gen.sh` 生成脚本自动刷新（默认生效）
在对应语法目录执行原有的 `./gen.sh` 或 `./antlr4-schema.sh`（内部调用 `../antlr4util/antlr4`），生成 Go 解析器并校验 `@parser::adaptivePredict` 后，会自动触发对应语言的 `.dfa.zst` 重生成。
> 若在连续高频调试 `.g4` 期间希望暂时跳过刷新，可设置环境变量 `YAK_SKIP_SEED_DFA=1`。

### 方式二：`go generate` 一键全量重生成（零外部依赖，跨平台通用）
在仓库任意目录下直接执行（无需外部基准测试仓库，默认使用仓内各语言 `*2ssa/test/code` 与 parser 测试语料训练）：

```bash
go generate ./common/yak/antlr4util/seeddfa
```

若本地同时挂载了扩展基准集目录，也可传入 `YAK_AST_BENCH_ROOT` 获得更丰富的状态覆盖：

```bash
YAK_AST_BENCH_ROOT=/path/to/benchmarks go generate ./common/yak/antlr4util/seeddfa
```

### 方式三：按单门语言快速刷新（耗时约 2~5 秒）
当只修改了某一门语言（可选值：`c`、`cpp`、`csharp`、`golang`、`java`、`kotlin`、`rust`）的 `.g4` 时，可按语言定向刷新：

```bash
go test -count=1 -run '^TestGenerateSeedDFA$' ./common/yak/ssaapi -args -seeddfa.regen -seeddfa.lang=golang
```
