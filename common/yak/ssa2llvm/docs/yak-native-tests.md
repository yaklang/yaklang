# Yak 算法与工具的原生执行测试

这些测试使用发布用的 `ssa2llvm compile` 编译 [Yak 源文件](../tests/testdata/yak_e2e/)，再启动生成的可执行文件。Go 子测试同时要求进程退出码为 0、整段输出与预期一致。没有解释器回退。

## 运行

从仓库根目录运行。前置条件和 ssa2llvm CI 相同：已安装构建依赖，Go 工具链已打运行时补丁，已生成嵌入资源。算法和 codec 用 `core` 层，HTTP 与 pcapx 用 `net` 层。已有这两层时不需要下载依赖、启动外部服务或授予抓包权限；pcap 用例只读测试进程生成的 pcap 文件。

```sh
bash scripts/ssa-test.sh -tags ssa2llvm_yak_e2e -count=1 -v \
  -run '^TestYakAOT(Algorithms|Tools)$' ./common/yak/ssa2llvm/tests
```

不传 `ssa2llvm_yak_e2e` 标签时，Go 不编译这组测试。只运行一个用例时，可用 `-run '^TestYakAOTTools$/^http_post$'`。测试使用临时目录，不要求固定端口。编译参数 `-f ""` 优先执行脚本顶层语句；脚本内名为 `check` 的闭包不会被当作入口。只有脚本没有顶层语句时，才回退到 `check`。

CI 默认不运行这组测试。手动触发 `ssa2llvm-test` 时把输入 `yak_e2e` 设为 `true`，工作流会追加 `yak_e2e` 分组。

## 算法用例

| 子测试 | 状态 | 校验点 |
| --- | --- | --- |
| `sort` | 已验证 | 5 元素比较网络，标量排序，输出 `-2 1 3 5 5` |
| `fibonacci` | 已验证 | 递归与迭代分别计算 0、1、10 的结果 |
| `postfix` | 已验证 | 标量槽位作栈计算 `8 3 - 4 +`，输出 `9`，检查减法的操作数顺序 |
| `binary_search` | 已验证 | 循环内用计算下标读切片，5 个探针输出 `0 4 3 -1 -1` |
| `reverse_words` | 已验证 | `Split` 加降序循环加嵌套 `if` 累加字符串，保留 UTF-8 |
| `loop_slice_write` | 已验证 | 循环体内写切片元素，循环外读到最后一次写入 |
| `append_loop` | 已验证 | 循环内 `append` 重新赋值，`len` 与元素读一致 |
| `nested_index` | 已验证 | 嵌套循环用内层下标读外层切片 |
| `string_accum` | 已验证 | 循环携带字符串累加器，空串判断与拼接正确 |

后 4 个用例是修复回归的固定 fixtures，不是新的算法题。

## 已修复的误编译

2026-12-01 之前，下列写法能编译通过但产出错误结果。修复后每个形态都有对应的测试或 fixture。

1. `values[mid]` 的读被提到函数入口。前端把参数成员建在入口块，编译器只在首次使用时替它发一次字段读，循环体随后反复重载该槽。

   修复：键在入口块之外定义时，参数成员读在每次使用处重新求值。

2. 循环内 `a[0] = 9` 的写丢失，循环外读到旧元素。

   修复：成员 phi 不再按它的合并边求值，改为在使用处从容器读字段。容器由循环体里的 `set_field` 更新。

3. 循环内 `append` 重新赋值后，循环外读元素用旧底层数组，或报 index out of range。

   修复：成员读 phi 从循环携带的对象（最后一次 `append` 的结果）读字段。

4. 循环携带字符串累加器的 `+` 被降成整数加法，`!=` 比较地址。

   修复：`+` 的任一侧在 SSA 上可能是字符串（含 phi 边）就选拼接；运行时相等比较对未打标签的字也识别 C 字符串。

## 工具支持矩阵

范围是本目录的 AOT 测试，不代表 Yak 解释器或整个工具模块。

| 层 | Yak 调用 | 验证方法 |
| --- | --- | --- |
| `core` | `codec.Sha256` | 对 `yak` 比较固定的十六进制摘要 |
| `core` | `codec.EncodeBase64` / `DecodeBase64`、`codec.EncodeToHex` / `DecodeHex` | 分别比较编码输出 `eWFr`、`79616b` 和解码后的 `yak` |
| `core` | `codec.AESECBEncrypt` / `AESECBDecrypt` | 对公开测试输入比较 AES-128-ECB 密文，再检查解密明文；短密钥必须返回错误 |
| `net` | `os.Getenv`、`poc.Post`、`poc.body`、`poc.header`、`poc.timeout`、`poc.noRedirect`、`poc.save`、`poc.GetStatusCodeFromResponse`、`poc.GetHTTPPacketBody` | Go 服务核对方法、路径、请求头；Yak 从真实回包读取 201 和服务端回显的请求体 |
| `net` | `pcapx.OpenPcapFile`、`pcapx.pcap_onProtocolMessage` | 测试生成固定的单包 DNS 回包 pcap，Yak 读文件并在回调里打印协议与状态；断言 `dns`、`decoded`、事件数 `1` |

AES 使用 PKCS#7 填充和固定测试密钥。只做加解密接口的回归测试。可独立核对密文：

```sh
printf %s yak | openssl enc -aes-128-ecb -K 30313233343536373839616263646566 | od -An -v -tx1
# 3b 84 a2 fd 51 a2 b4 3c a3 ae ef e2 8c 1d 03 90
```

### pcapx 为什么在 net 层

`pcapx` 读取 pcap/pcapng 文件并解码协议，属于网络能力，因此放在 `net` 层。只有 `pcapdb` 留在 `staticanalyze` 层，因为它需要项目数据库。

AOT 构建保持 Yak 的完整功能：`common/mutate` 的 `yso:*` 标签和 `common/yserx` 的 `java.Decompile` 在 LLVM 模式下照常注册。因此 net 归档经 `common/bin-parser` 和 `common/poc` 间接包含 JavaJive。这是接受的代价：本分支优先保证功能完整和测试通过，不优化归档体积。

`java` 模块本身仍只在 `staticanalyze` 层。只调用 `http`、`poc` 或 `pcapx` 的脚本选择 net 层，不注册 `java` 导出表，但归档里会带上 JavaJive 的代码。

验证：

```sh
go run ./common/yak/ssa2llvm/cmd/tiers select pcapx
# net

go run ./common/yak/ssa2llvm/cmd/tiers select java
# staticanalyze
```

## 层选择

`runtime/tiers` 定义 `core < net < staticanalyze` 三层，每层是一个独立构建的 `libyak.a`。`scripts/build_tiers.sh` 逐层构建，任一层缺少归档就报错退出。

链接用哪一层由编译产物决定。编译器先按 SSA 依赖表选最小的覆盖层；生成目标文件后再读它引用的 `yak_register_module_*` 符号，把目标文件声明的模块并入选择。磁盘上缺目标层时按 `core < net < staticanalyze` 向后回退，只增大二进制，不改正确性。链接前还会核对目标文件请求的每个模块都在归档中，缺失时报模块名，而不是让 lld 崩溃。

```sh
go run ./common/yak/ssa2llvm/cmd/tiers list
# core net staticanalyze
```
