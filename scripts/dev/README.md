# yso-dev：反序列化生成器的开发工具

改 `common/yso` 或 `common/gadget/*` 时，不需要每次编 230MB 的 `yak` 引擎（链接很慢）。
`yso-dev` 只依赖这两个包，不链接 gRPC / 数据库 / 插件系统，迭代速度差两个数量级。

## 构建

```bash
# 需要 cgo（依赖链里有 go-pcre2-lite），所以 CGO_ENABLED=1
CGO_ENABLED=1 go build -o yso-dev ./scripts/dev/yso-dev
```

实测（Windows / 2 核 / 4G）：

| 场景 | 耗时 | 产物 |
|---|---|---|
| 首次构建 yso-dev | ~50s | 75 MB |
| 改一个 gadget 文件后重编 | **~1s** | 75 MB |
| 重编 yak 引擎（改同样文件） | **2–5 min** | 230 MB |

## 用法

```bash
# 列出某语言支持的链与函数签名
yso-dev list -lang php
yso-dev list -lang java

# 非 Java：位置参数按签名顺序
yso-dev gen -lang php -name LaravelRCE1 system id -o out.bin
yso-dev gen -lang python -name CreateOSSystem id -b
yso-dev gen -lang dotnet -name CreateTypeConfuseDelegate cmd "/c calc" BinaryFormatter -o out.bin

# Java：gadget + 链函数 + k:v 参数
yso-dev gen -lang java -name CommonsCollections6 -chain raw_cmd -params "cmd:whoami" -b
yso-dev gen -lang java -name GWT -chain raw_cmd -params "cmd:whoami" -o gwt.ser
```

flag 支持出现在位置参数之后（内部会重排），`-b` 输出 base64，`-o` 落文件。

## 什么时候还是要编引擎

- 验证 `yak yso` 子命令本身、脚本命名空间（`php.*` / `python.*` / `dotnet.*`）的注册
- 跑 gRPC、codec 插件等完整链路

这些场景建议在 `yso-dev` 里确认 payload 正确后，再编一次引擎做最终验收。
