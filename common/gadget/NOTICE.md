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

## 脚本引擎导出状态

本阶段**未**将 `php` / `pickle` / `python` / `dotnet` 注册到 Yak 脚本引擎顶层命名空间；
`common/yak/script_engine.go` 中早期临时注册已撤回。脚本侧高层 API 将在后续阶段按
`docs/yso-deserialization.md` 第 6 节的原则单独设计合入。

上游 Apache-2.0 许可证全文见 <https://www.apache.org/licenses/LICENSE-2.0>。
分发本仓库时请保留本声明及上游版权信息。
