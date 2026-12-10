# 第三方代码声明 / Third-Party Notices

本目录（`common/gadget/`）下的 `php`、`pickle`、`dotnet` 三个包是
[`github.com/vulncheck-oss/go-exploit`](https://github.com/vulncheck-oss/go-exploit)
对应子包的本地化移植（vendored subset），原项目采用 **Apache License 2.0**。

| 本地包 | 上游路径 | 说明 |
|---|---|---|
| `common/gadget/php` | `phpggc/` | PHP POP 链生成（对应 ambionics/phpggc 的链目录，Apache-2.0） |
| `common/gadget/pickle` | `pickle/` | Python pickle opcode 组装与常用 RCE 预设 |
| `common/gadget/dotnet` | `dotnet/` | .NET BinaryFormatter / LOSFormatter / SOAPFormatter / JSON 载荷与 ViewState 加密 |

## 移植时的改动

1. 包名与导入路径改为本仓库路径。
2. **移除私有工具包 `dotnet/internal/`**（原 `output` / `random` / `transform` / `encryption`
   轮子），改为使用 Go 标准库与仓库既有基建：
   - 小端整数打包 → `encoding/binary`；
   - XML 转义 / Base64 → `encoding/xml` / `encoding/base64`；
   - 随机字符串 → `common/utils`；
   - PKCS#7 填充 → `common/yak/yaklib/codec`；
   - SP800-108 HMAC-SHA512 仅保留单一函数并内聚到 `viewstate.go`。
3. 移除对上游日志系统的依赖：所有失败路径改为返回标准 `error`，不再静默吞错或直接写
   stdout/stderr；必要调试日志接入 `common/log`。
4. 统一各语言错误模型：预设与 Provider 生成接口返回 `([]byte, error)`（.NET 为
   `(string, error)` / `([]byte, error)`）。
5. 新增强类型注册表 `registry.go`：`php.NewProvider()`、`pickle.NewProvider()`、
   `dotnet.NewProvider()` 实现 `common/gadget.Provider`；`pickle` 额外实现
   `gadget.Disassembler`，`dotnet` 额外实现 `gadget.ViewStateWrapper`。
6. 删除本 PR 早期临时引入的 `exports.go` 平铺导出表与 `common/gadget/dispatch/` 反射分发层。

## 静态资源 / XOR-gzip

`php`、`pickle`、`dotnet` 三个包的 gadget 类名、模板和标识符已从 Go 源码外置到
`static.tar.gz`，避免明文特征被静态扫描器或杀软误报。每个包包含：

| 包 | 明文源码目录 | 提交的归档 | 加载入口 | XOR key |
|---|---|---|---|---|
| `common/gadget/dotnet` | `dotnet/static/` | `dotnet/static.tar.gz` | `dotnet/embed.go` | `yaklang-gadget-dotnet-v1` |
| `common/gadget/php` | `php/static/` | `php/static.tar.gz` | `php/embed.go` | `yaklang-gadget-php-v1` |
| `common/gadget/pickle` | `pickle/static/` | `pickle/static.tar.gz` | `pickle/embed.go` | `yaklang-gadget-pickle-v1` |

- `static/` 是维护用明文源码，仅供审阅和重新打包；CI 明文扫描会跳过该目录。
- `static.tar.gz` 是实际提交并由 `//go:embed` 加载的 XOR 归档，文件扩展名沿用
  `.tar.gz` 但内容已整体 XOR，不再以 gzip magic `1f 8b 08` 开头。
- XOR 仅用于资源混淆（避免明文特征），不是加密；运行时由
  `common/utils/gzip_embed` 解码。

修改 `static/` 后必须重新生成归档并提交新的 `static.tar.gz`。如果 `gzip-embed`
工具不在 `PATH` 中，可先构建：

```bash
GZIP_EMBED=$(bash scripts/build-gzip-embed.sh)
PATH="$(dirname "$GZIP_EMBED"):$PATH" go generate ./common/gadget/dotnet ./common/gadget/php ./common/gadget/pickle
```

各包均带有以下测试，`go generate` 后应全部通过：

- archive ↔ source 一致性测试（`TestStaticArchiveMatchesSources`）；
- archive 非明文测试（`TestStaticArchiveObfuscated`，确认无 gzip 头和 gadget 明文特征）；
- golden 载荷哈希测试（`TestGoldenPayloadHashes`），确保外置前后生成结果字节级一致。

## 脚本引擎导出状态

非 Java 载荷通过现有 `yso` 库暴露，不占用 `php` / `pickle` / `python` / `dotnet`
顶层命名空间：

- `yso.php(chain, ...args)`
- `yso.pickle(chain, ...args)`
- `yso.dotnet(chain, ...args)`
- `yso.payloadList(lang)` / `yso.payloadHelp(lang, chain)`

`common/yak/script_engine.go` 使用 `gadget/exports` 把这些入口合并进已有的
`yso` 导出表。Go 侧仍通过 `php.NewProvider()` / `pickle.NewProvider()` /
`dotnet.NewProvider()` 使用，CLI 侧通过 `yak yso php|python|dotnet` 子命令使用。

上游 Apache-2.0 许可证全文见 <https://www.apache.org/licenses/LICENSE-2.0>。
分发本仓库时请保留本声明及上游版权信息。
