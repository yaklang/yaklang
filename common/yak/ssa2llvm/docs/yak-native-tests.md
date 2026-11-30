# Yak 算法与工具的原生执行测试

这些测试使用发布用的 `ssa2llvm compile` 编译 [Yak 源文件](../tests/testdata/yak_e2e/)，再启动生成的可执行文件。Go 子测试同时要求进程退出码为 0、整段输出与预期一致。没有解释器回退。

## 运行

从仓库根目录运行。前置条件和 ssa2llvm CI 相同：已安装构建依赖，Go 工具链已打运行时补丁，已生成嵌入资源。算法和 codec 用 `core` 层，HTTP 用 `net` 层。已有这两层时不需要下载依赖、启动外部服务或授予抓包权限。

```sh
bash scripts/ssa-test.sh -tags ssa2llvm_yak_e2e -count=1 -v \
  -run '^TestYakAOT(Algorithms|Tools)$' ./common/yak/ssa2llvm/tests
```

不传 `ssa2llvm_yak_e2e` 标签时，Go 不编译这组测试。只运行一个用例时，可用 `-run '^TestYakAOTTools$/^http_post$'`。测试使用临时目录，不要求固定端口。

CI 默认不运行这组测试。手动触发 `ssa2llvm-test` 时把输入 `yak_e2e` 设为 `true`，工作流会追加 `yak_e2e` 分组。

## 算法用例

| 子测试 | 状态 | 校验点 |
| --- | --- | --- |
| `sort` | 已验证 | 5 元素比较网络，标量排序，输出 `-2 1 3 5 5` |
| `fibonacci` | 已验证 | 递归与迭代分别计算 0、1、10 的结果 |
| `postfix` | 已验证 | 标量槽位作栈计算 `8 3 - 4 +`，输出 `9`，检查减法的操作数顺序 |
| `binary_search` | 跳过 | 循环内用计算下标读切片，原生程序报 index out of range |
| `reverse_words` | 跳过 | Split 加降序循环加嵌套 if，函数返回指针样数字 |

跳过的用例保留源码和预期输出。编译器修好后把 `skip` 字段删掉即可启用。

## 当前无法编译的写法

以下现象在 2026-12-01 用 `core` 层逐条复现。它们决定算法用例的形状，也说明为什么排序和栈没有使用切片。

1. 循环体内对切片元素赋值被丢弃。

   ```yak
   a = [1, 2, 3]
   for i = 0; i < 2; i++ { a[0] = 9 }
   println(a[0])   // 输出 1
   ```

2. `append` 重新赋值切片后，循环外读到旧底层数组。

   ```yak
   a = [1, 2, 3]
   for i = 0; i < 2; i++ { b = [4, 5]; a = b }
   println(len(a)) // 2
   println(a[0])   // 1
   ```

3. 嵌套循环内用内层下标读切片越过边界。

   ```yak
   a = [5, -2, 3]
   for r = 0; r < 2; r++ {
       for k = 0; k < 3; k++ { println(a[k]) }
   }
   // panic: index "3" out of range
   ```

4. 循环内用计算下标读切片同样报越界，`binary_search` 即此形态。

5. 函数内 `line.Split` 加降序循环加嵌套 `if` 累加字符串，返回值为指针样数字，不是字符串。

## 工具支持矩阵

范围是本目录的 AOT 测试，不代表 Yak 解释器或整个工具模块。

| 层 | Yak 调用 | 验证方法 |
| --- | --- | --- |
| `core` | `codec.Sha256` | 对 `yak` 比较固定的十六进制摘要 |
| `core` | `codec.EncodeBase64` / `DecodeBase64`、`codec.EncodeToHex` / `DecodeHex` | 分别比较编码输出 `eWFr`、`79616b` 和解码后的 `yak` |
| `core` | `codec.AESECBEncrypt` / `AESECBDecrypt` | 对公开测试输入比较 AES-128-ECB 密文，再检查解密明文；短密钥必须返回错误 |
| `net` | `os.Getenv`、`poc.Post`、`poc.body`、`poc.header`、`poc.timeout`、`poc.noRedirect`、`poc.save`、`poc.GetStatusCodeFromResponse`、`poc.GetHTTPPacketBody` | Go 服务核对方法、路径、请求头；Yak 从真实回包读取 201 和服务端回显的请求体 |

AES 使用 PKCS#7 填充和固定测试密钥。只做加解密接口的回归测试。可独立核对密文：

```sh
printf %s yak | openssl enc -aes-128-ecb -K 30313233343536373839616263646566 | od -An -v -tx1
# 3b 84 a2 fd 51 a2 b4 3c a3 ae ef e2 8c 1d 03 90
```

### 为什么不打开网卡

解释器注册的模块是 `pcapx`，不是 `pcap`。标准 [AOT 层列表](../runtime/tiers/tiers.go) 不包含 `pcapx`，所以测试不调用 `pcapx.StartSniff`。是否具有本机抓包权限与模块是否被打包是两个问题。

```sh
go run ./common/yak/ssa2llvm/cmd/tiers select pcapx
# tiers: no runtime tier provides yaklib module(s) pcapx; tiers are core < net < staticanalyze
```

上面是层选择工具的错误，不是网卡权限错误。CI 的替代用例是 `http_post`：它验证回环发包和回包解析，不读取网卡流量。`pcapdb` 是 `staticanalyze` 层的另一模块；本组没有验证其文件导入或实时抓包接口。
