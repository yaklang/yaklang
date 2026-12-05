# 第三方代码声明 / Third-Party Notices

本目录（`common/gadget/`）下的 `php`、`pickle`、`dotnet` 三个包是
[`github.com/vulncheck-oss/go-exploit`](https://github.com/vulncheck-oss/go-exploit)
对应子包的本地化移植（vendored subset），原项目采用 **Apache License 2.0**。

| 本地包 | 上游路径 | 说明 |
|---|---|---|
| `common/gadget/php` | `phpggc/` | PHP POP 链生成（对应 ambionics/phpggc 的链目录，Apache-2.0） |
| `common/gadget/pickle` | `pickle/` | Python pickle opcode 组装与常用 RCE 预设 |
| `common/gadget/dotnet` | `dotnet/` + `output/` `random/` `transform/` `encryption/` | .NET BinaryFormatter / LOSFormatter / SOAPFormatter 载荷与 ViewState 加密 |

移植时的改动：

1. 包名与导入路径改为本仓库路径；上游框架内部依赖（`output` / `random` / `transform` / `encryption`）
   收拢到 `common/gadget/dotnet/internal/`。
2. 移除对上游日志系统的依赖（`output.PrintfFrameworkError` 等），改为静默返回。
3. `transform/encode.go` 中的 `slices.Chunk`（Go 1.23+）改写为等价循环，以兼容本仓库 `go 1.22` 语言版本。
4. 新增 `exports.go`，把生成函数以 map 形式暴露给 yak 脚本（`php.*` / `pickle.*` / `dotnet.*`）。

上游 Apache-2.0 许可证全文见 <https://www.apache.org/licenses/LICENSE-2.0>。
分发本仓库时请保留本声明及上游版权信息。
