# 在申威（linux/sw64）上构建 yak

sw64 是申威（Sunway）处理器使用的 ISA。上游 Go 没有该架构的 port，只能用社区维护的 `go1.24.x linux/sw64` 工具链。

## 关键点：必须显式指定 `-modfile`

sw64 需要五个带 `sw64` 支持的依赖 fork（版本与 `go.mod` 中钉住的完全一致），它们只写在 `go.sw64.mod` / `go.sw64.sum` 里：

```sh
GOTOOLCHAIN=local \
CGO_ENABLED=1 \
CGO_LDFLAGS=-ldbus-1 \
GOFLAGS=-modfile=go.sw64.mod \
go build -tags gzip_embed -o yak common/yak/cmd/yak.go
```

`-modfile` 是**必须**的。普通构建（linux/amd64 等）使用根 `go.mod`，不会看到任何 sw64 源文件；不要把这五条 `replace` 加回 `go.mod`，否则所有平台都会使用 fork。

## 为什么需要 fork

sw64 的 ABI 派生自 Alpha/OSF，与通用 Linux 不同：

| 项目 | sw64 | 通用 Linux（amd64） |
| --- | --- | --- |
| `openat` | 450 | 257 |
| `copy_file_range` | 515 | 326 |
| `struct stat` | 136 字节（Alpha 布局） | 144 字节 |
| `O_CLOEXEC` | `0x200000` | `0x80000` |
| `O_NONBLOCK` | `0x4` | `0x800` |
| `recvmmsg` / `sendmmsg` | 479 / 503 | 299 / 307 |
| ioctl 方向/长度编码 | Alpha 编码 | 通用编码 |

| 模块 | 原版本 | fork tag |
| --- | --- | --- |
| `golang.org/x/sys` | v0.30.0 | `github.com/yaklang/go-sys` `v0.30.0-sw64.2` |
| `golang.org/x/net` | v0.35.0 | `github.com/yaklang/go-net` `v0.35.0-sw64.1` |
| `github.com/creack/pty` | v1.1.23 | `github.com/yaklang/go-pty` `v1.1.23-sw64.1` |
| `github.com/tklauser/go-sysconf` | v0.3.12 | `github.com/yaklang/go-sysconf` `v0.3.12-sw64.1` |
| `github.com/josharian/native` | v1.1.0 | `github.com/yaklang/go-native` `v1.1.0-sw64.1` |

每个 fork 的改动都是纯增量的（新增 `*_sw64.go` 等文件 + 少量 build tag 行），其他架构行为不变。所有 `*_sw64.go` 文件都带显式 `//go:build linux && sw64`——`_linux_sw64.go` 不是 Go 认识的隐式 GOOS/GOARCH 后缀。

## 构建环境

```sh
# 编译工具链
sudo dnf install -y gcc gcc-c++ glibc-devel
# pcap 自带的 sw64 静态 libpcap.a 链接时需要 libdbus-1
sudo dnf install -y dbus-devel

# 社区 go1.24.6 linux/sw64 工具链
export GOROOT=/opt/go-1.24.6
export PATH=$GOROOT/bin:$PATH
export GOTOOLCHAIN=local
```

不需要 `libpcap-devel`（`github.com/yaklang/pcap` 自带 sw64 头文件与静态库）。

`GOTOOLCHAIN=local` 也是必须的：`auto` 会尝试下载不存在的 `golang.org/toolchain@...linux-sw64`。

## 已知限制

- 非官方工具链，需要单独安装。
- sw64 syscall 表没有 `fchmodat2` / `mount_setattr` / `mseal` / `cachestat` / `kexec_file_load`，`x/sys` 对应 wrapper 在 sw64 上返回 `ENOSYS`。
- 升级上述依赖时，在对应 fork 从新版本 tag 重新拉基线、打新 tag，**不要移动已发布的 tag**；然后同步更新 `go.sw64.mod` 与 `go.sw64.sum`。
