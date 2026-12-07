# 无调试信息的结构体恢复

`core/structrecover` 从 LowIR 转换后产生的内存事实重建聚合布局。它不读取 DWARF，
输入只有 SSA 值与 `MemFacts`。这条路径服务于 `ssa2source/csource` 的回退分支：
没有调试信息时，成员访问只能写成 `*(int64_t *)(base + 8)`；恢复布局后，渲染器
自动输出 `p->field_<offset>`、`p->field_<offset>[i]` 和结构体声明。

`reify structs` 是同一流程的诊断入口，不是独立后端。

## 证据

每条访问事实提供以下证据：

| 证据 | 来源 | 用途 |
| --- | --- | --- |
| 对象 | `Program.ResolvePlaces` / `MemFacts` | 把访问归到同一起点 |
| 字节偏移 | LowIR 常量加法、`place.Path`、`PtrOffset.ConstOffset` | 字段位置 |
| 宽度 | SSA 值类型（`i8`/`i32`/`i64`/`ptr64`） | 字段大小 |
| 读/写 | `MemOpLoad` / `MemOpStore` | 字段方向，低权重证据 |
| 索引步长 | `MemOpIndexAddr` + `MemOpFlagIndexScaled` | 数组 |
| 指针使用 | 载入值成为后续访问的基址 | 指针字段与指针深度 |
| 字符串使用 | `strlen`/`strcmp`/`strcpy` 等调用参数 | `char *` 字段 |
| 间接调用 | 载入值出现在 `call` 目标 | 函数指针 |
| 帧地址逃逸 | 帧地址作为调用实参 | 栈上聚合的边界 |

基址解析在 `resolveID` 中完成：常量偏移做加减，类型转换透明，Phi 要求所有入边
一致；`load` 结果沿“槽 → 写入值”回溯。这样 `a->next` 这类“先载入指针、再在
指针上取字段”的链能落到同一个对象上。参数与调用实参、Phi 入边用并查集合并为
同一对象；栈实参只作为指针来源，不把参数对象改成帧相对。

命名字符串数组使用另一条证据：`memcpy`/`memset`/`strncpy` 的长度参数给出区间，
但只有区间末字节已有直接访问时才接受，避免无关调用造出字段。

## P1 确定性布局

1. 按访问事实的基址对象分组。
2. 同一偏移合并访问，宽度取最大访问宽度。
3. 排序、合并重叠区间；字节间隙保留。
4. 按兼容形状跨对象合并：小布局的每个字段必须与大布局同偏移、同宽度；
   大布局可以多出字段。指针字段指向的布局若形状不同则保持独立，避免把
   被指向类型并进容器类型。
5. 宽字段内部出现更窄访问时拆成按窄宽度对齐的字段。例如一次 8 字节读
   覆盖两个相邻 `int`，随后 4 字节写只触及后一个，会拆成 `0:4` 与 `4:4`。
6. 指针字段的形状相同时还要比较一级指针深度：自引用结点保持同一类型，
   外层句柄（`char **`）与它指向的指针表（`char *`）保持两个类型。

字段数不足 `MinFields` 的对象在合并后丢弃。

## P2 约束与概率细化

- **数组**：连续三个以上等宽、等步长的字段折叠为一个数组字段，记录 `Stride`
  与 `Count`；`MemOpIndexAddr` 的常量索引同时给出 `Count`，因此两元素数组
  也能保留为数组字段。
- **指针**：载入值被当作地址使用时，来源字段标记为指针，并记录 `PointerTo`。
- **递归类型**：指针目标与自身签名相同时标记 `Recursive`。
- **联合/重叠**：重叠布局标记 `Union`；宽度冲突的较窄访问保存在
  `UnionMembers`，C 输出按真实成员宽度打印 `/* union: ... */` 注释和共享字节区间。
- **指针深度**：沿 `PointerTo` 链记录 `1`（`char *`）、`2`（`char **`）等；
  字符串调用直接给出深度 `1`。
- **语言布局**：`WithLanguage` 接收 `golang`/`rust`/`cpp`，识别切片、字符串、
  接口、`Vec`、`str` 与 C++ 对象的常见三段/两段布局，写入 `Struct.Flavor`。
- **置信度**：`hits / (hits + conflicts)`；冲突来自宽度不一致或区间重叠。

## P3 命名与类型选择

`Namer` 有两个实现：

- `HeuristicNamer`：`struct_<n>`、`field_<offset>`，稳定且离线可用。
- `LLMNamer`：把候选布局编码成 JSON 交给模型，模型只返回名字；偏移、宽度和
  字段边界全部保持恢复结果不变。测试用注入的 `ChatFunc`，不访问网络。

`RenderC` 输出可编译的 C 声明，按真实偏移插入 `pad_<offset>` 字节数组。

## 栈帧聚合

负偏移访问按 `(函数, 帧基址)` 分组，不再直接丢弃：

- 帧地址用于 `call` 实参时，按被调函数的成员布局或连续访问区间确定聚合范围，
  生成 `StackVar`（`aggregate=true`）。
- 只有读写的标量槽生成 `aggregate=false` 的槽位，并记录指向的恢复对象。
- 顶层保存寄存器槽和 canary 槽被跳过，窗口默认 256 字节。

`csource` 把聚合渲染成 `struct recovered_stack_<n>` 普通局部变量，字段访问写成
`recovered_stack_1.field_0`；标量槽按恢复到的对象类型声明为 `struct recovered_<n> *`，
因此 `slot_10->field_8` 能直接通过 C 编译器检查。

## 反编译中的使用

`csource.LoadModel` 在没有 DWARF 时调用 `RecoverDetailed`：

- 恢复结果写入 `Model.Structs`，按 `recovered_<n>` 命名，字段按偏移命名。
- `Result.BaseOf` 把基址值映射到对象；`Model.Recovered` 再映射到结构指针类型。
  载入值不继承源对象的类型，避免把 `char **` 表误当成容器本体。
- 参数声明、栈槽声明和成员访问都查询这张表，因此 `p->field_8` 能通过
  C 编译器检查。
- 栈槽里保存的指针目标由 `StackVar.Object` 给出，标量槽直接声明为
  `struct recovered_<n> *`。
- 读取保存的 `%rbp` 时按帧基址处理，不再把 `-8` 位移带进每个局部变量偏移。
- `main` 包装返回 `reify_main()` 的值，恢复后的退出码与原程序一致。
- 恢复失败或布局不完整时保持原来的裸指针表达式，行为不变。

## 命令

```sh
reify structs ./a.out            # 表格：结构、字段、成员数、置信度
reify structs --json ./a.out     # JSON，含 c_source
reify structs --c ./a.out        # 只打印 C 声明
reify structs --func walk ./a.out
reify structs --language cpp ./a.out   # 指定语言提示（c/cpp/golang/rust）
```

`--func` 会自动加入两类直接被调函数：

- 接收帧地址的函数体。被调函数通过参数写回调用者栈聚合时，字段 0、4 等偏移
  仍能进入同一程序。
- 通过返回值、出参或全局存储发布指针的函数体。返回值看指针类型，出参看参数
  保存，全局存储看绝对地址写；标量被调函数不加入，避免无关布局污染。
- 递归跟随被调函数的直接调用，最多 4 层；避免无界展开。

返回值与出参的指针会通过 `(调用点, 返回/出参槽)` 记录回调用者。调用点在转换
时先遇到被调函数名，后续函数体带后缀；转换结束后只对指针返回、指针出参和
空返回带参数的调用做一次重连，不需要完整调用图。绝对全局地址另用符号表
基准折叠：同一个全局对象的 `+0`、`+4` 字段进入同一个布局。没有符号表时
原始绝对存储只保留为恢复事实，不参与源码渲染。

## 测试

`core/structrecover/testdata/*.json` 每个用例包含：

```json
{"name":"...", "lowir":[...], "ssair":[...], "source":[...],
 "expected":{"structs":[{"fields":[{"offset":0,"size":4,"kind":"int"}],"members":1}]}}
```

测试解析 `lowir`，调用 `lowir2ssa.Convert`，再比对恢复结果。`ssair` 与 `source`
保留为同一用例的可读上下文。

## 已知边界

- 只有地址逃逸或连续访问的栈槽才提升为聚合；单个标量槽仍按标量渲染。
- 只有一个指针成员的容器与其指针表形状相同，可能合并成一个类型；行为仍正确，
  但不会得到两个不同的 `struct`。多字段容器保持独立。
- 指针目标靠“载入值被再次寻址”判定；经过多层复制或跨过程传递时会漏判。
  参数与实参的并查集只覆盖 LowIR 直接可解析的调用链。
- Rust/Go/C++ 的布局识别是启发式：只标记常见形状，不做完整语言 ABI 还原。
- 32 位和 16 位 x86 的 cdecl 参数都放在调用者栈上。`lowir2ssa` 按访问宽度
  把正帧偏移的读绑定成 `arg0`、`arg1`… 参数；16 位槽宽由 load 宽度决定，
  缺少的前序槽会补齐。
- Go/Rust/C++ 二进制常用 C 关键字、`_` 作为成员名，也引用与 libc 头同名的结构
  （`timeval`、`timespec`、`_IO_FILE`）。生成的 C 现在重命名这些成员和结构，并且
  不再包含 `<stdlib.h>`，改为声明所需原型。
- 联合保留冲突成员的偏移、宽度和类型；同名成员的**语义名**仍由命名器推断，
  不从调试信息读取。
- 数组要求三次等步长访问、索引事实，或一次带长度参数的库调用加末字节访问。
  纯 C 的常量下标 `a[0]`/`a[1]` 没有 `MemOpIndexAddr`，与两个相邻标量在 LowIR
  中不可区分，仍会保留为两个字段；带索引事实的数组按真实 `Count` 建模。
- 只有 `MemOpIndexAddr` 的常量索引能给出两元素数组的 `Count`。
- 宽字段拆分依赖更窄访问的偏移对齐；完全没有窄访问时保持宽字段。
  例外是重复的“2 字节 + 1 字节”三字节步长序列（打包 RGB），会按字节拆开。
- 指定 `--func` 时加入接收帧地址、返回指针或通过出参写指针的直接被调函数；
  跨过程多层指针仍依赖直接可解析的调用链。
- 绝对地址视图和普通对象中全字段位于零偏移之后的视图会被丢弃。调用者传入的
  指针参数若只访问内部字段，会保留为 `interior` 视图；这类视图的字段相对参数
  指针，不能当成完整的零偏移对象。256 字节以上且字段不超过 3 个的稀疏视图，
  只有数组区间覆盖至少四分之一跨度时保留；多个小数组不能用首尾字段掩盖中间
  空隙。
- 没有符号表时，绝对全局按 store 地址聚类；8 字节宽的领先 store 与后面
  8 字节对齐的 4 字节连续 run 会拆成相邻对象，把 pair 的字段偏移保持在
  pair 内。完全 `strip-all` 后没有函数符号，只能对整程序恢复；此时不能按
  函数名选择入口，函数边界和调用图不可用。
- 208 字节 `fileinfo` 形状会补全 Linux x86_64 `struct stat` 的标准 ABI：
  0/8/16/24/28/32/36/40/48/56/64 以及 72/88/104 的 16 字节
  `timespec`、120 的 24 字节保留数组。补全只用于这个固定形状；未观测字段
  的读写标志不伪造，名称仍由命名器给出。

## 真实二进制抽样

2026-12-06 对 stripped 系统二进制做了一次抽样。用 debuginfod 取回
`.gnu_debuglink` 对应的调试文件，再用 `eu-unstrip` 合并出带符号的副本；
`pahole` 提供 DWARF 结构体布局作为对照。过滤前的输出包含多兆字节的绝对地址
视图和 100 KiB 级稀疏视图；加入“全字段都从零偏移之后开始则丢弃、256 字节
以上稀疏视图必须由数组区间覆盖足够跨度”的门槛后，结果如下：

| 二进制 | 函数 | 恢复布局 | 与 DWARF 形状完全一致 | 语义目标 |
| --- | --- | ---: | ---: | --- |
| /bin/ls | main | 6 | 2 | `fileinfo` 208 字节未完整恢复 |
| /bin/ls | gobble_file.constprop.0 | 8 | 4 | 只恢复 `fileinfo` 的子视图 |
| /bin/ls | print_dir | 9 | 未重新统计 | 208 字节视图的 24:144 是嵌套 `stat`；内层按 x86_64 ABI 补全 |
| /usr/bin/git | main | 10 | 5 | 小工具结构为主，`commit` 80 字节未整体恢复 |
| /usr/bin/git | lookup_commit | 1 | 1 | 32 字节形状与 `alloc_state` 一致，非语义命中 |
| /usr/bin/git | cmd_cat_file | 9 | 3 | 多个 100–208 字节视图未匹配 |
| /usr/bin/node | `GetNow` | 6 | 未统计 | `Environment` 字段 200/208/1552，见下表 |

“完全一致”只比较字段偏移和宽度，不比较语义名；16 字节 `timespec` 这类常见
形状会带来巧合命中，因此上表不能当成精确率。抽样前先用 `eu-unstrip` 合并
调试文件，否则 stripped 二进制没有函数符号：

```sh
eu-unstrip /bin/ls ls.debug -o ls-unstripped
reify structs --func gobble_file.constprop.0 --json ls-unstripped
reify structs --func lookup_commit --json git-unstripped
reify structs --func main --json /usr/bin/node
```

`/bin/ls`、`git` 和 `/usr/bin/node` 都是 stripped。`/bin/ls` 的 208 字节
`fileinfo` 布局在 24 偏移处恢复出 144 字节嵌套结构，内层偏移按 Linux
x86_64 `struct stat` ABI 补全（0/8/16/24/28/32/36/40/48/56/64/72/88/104/120），
渲染为匿名嵌套 `struct`；`fileinfo` 的 168/196/200 字段留在外层。

`node` 的 Arch debuginfo 本次按 buildid 取回：

```sh
curl -L --retry 3 -o node.debug \
  https://debuginfod.archlinux.org/buildid/d5c6c1c89a0642c04a7c7381b85e3ad41ce71241/debuginfo
eu-unstrip /usr/bin/node node.debug -o node-unstripped
gdb --batch -ex 'set pagination off' -ex 'ptype /o node::Environment' node-unstripped
```

文件大小 2,269,029,480 字节；DWARF 中 `node::Environment` 为 3272 字节。
用 `reify structs --func` 时 `--func` 参数必须是 mangled 名，例如
`_ZN4node11Environment6GetNowEv`，不是 `node::Environment::GetNow()`。
`GetNow` 和 `GetNowUint64` 的抽样结果如下：

| 函数 | 恢复字段（offset:size） | DWARF 对照 | offset/width 命中 | 指针类型命中 |
| --- | --- | --- | ---: | ---: |
| `GetNow` | 200:8, 208:8, 1552:8 | `isolate_`, `isolate_data_`, `timer_base_` | 3/3, 3/3 | 1/2 |
| `GetNowUint64` | 208:8, 1552:8 | `isolate_data_`, `timer_base_` | 2/2, 2/2 | 1/1 |

合并去重后 offset 3/3、width 3/3（100%）；`isolate_` 在恢复结果中是整数，
不是指针，因此指针类型只有 1/2。恢复的 span 是 1560 字节，只覆盖被访问的
字段，不是完整的 3272 字节 `Environment`。原始 JSON 在
`/mnt/data/scan-outputs/real-sample-20261206/`。

32 位用户态验证使用发行版 `qemu-user` 包中的 `qemu-i386`。本机没有 root，
因此把包解到 `/mnt/work/cache/qemu-user-root`，不修改系统：

```sh
curl -L -o qemu-user.pkg.tar.zst \
  https://geo.mirror.pkgbuild.com/extra/os/x86_64/qemu-user-11.1.4-1-x86_64.pkg.tar.zst
bsdtar -xf qemu-user.pkg.tar.zst -C qemu-user-root
PATH=$PWD/qemu-user-root/usr/bin:$PATH \
  ./scripts/ssa-test.sh -count=1 -run TestQEMUI386UserMode ./common/yak/reify/test
```

`TestQEMUI386UserMode` 用 `gcc -m32` 编译动态链接 ELF，在 qemu-i386 用户态
执行，输出 `42`，PASS（0.06 s）。16 位裸 COM 仍不能用 qemu-i386 用户态：
`qemu-i386 boot16.bin` 返回 `Exec format error`，因为用户态模拟器只接受
Linux ELF；16 位实模式继续由 `TestX86RealModeStackArgs` 的 qemu-system-i386
启动扇区验证。

## 真实二进制

除 JSON 夹具外，测试会用真实编译器产物验证：

- `linked_list.c`（amd64）：成员访问、字符数组、栈聚合。
- `pair32.c`（`gcc -m32`）：cdecl 栈参数、32 位指针宽度、栈聚合。
- Go `main.main`：Go DWARF 的关键字字段、匿名字段、运行时外部函数。
- Rust / C++ `main`：`::`、`<...>` 符号名和标准库类型。
- `yak` 的 `main.main` 与 `muxterm` 的 `main`：恢复出的 C 通过 `clang
  -fsyntax-only`。
- PHP 8.7 CLI：`php_array_merge` 的 48 字节布局 7 个偏移全部命中
  `_zend_array`；`_Bucket` 元素裁剪为 32 字节，0/8/16/24 字段命中。
  `_zend_string` 的 `8:8/17:8` 视图会归一化为 32 字节头：`gc 0:8`、
  `h 8:8`、`len 16:8`、`val 24:1`；通过条件包含这 4 个字段。
  设置 `REIFY_PHP_BINARY` 可重复运行 `TestPHPStructRecovery`。
- muxterm release：`ClientTheme` 恢复 81 字节，真实 88 字节；`colors[16]`
  的 24–71 字节位置正确；16 个三字节 RGB 元素的 48 个字节逐个按 1 字节
  字段恢复，背景/前景/光标 72–80 也补齐为 9 个字节字段。设置
  `REIFY_MUXTERM_BINARY` 可重复运行 `TestMuxtermThemeRecovery`。
- MIPS o32 的 `main` 不再把正帧偏移 20 的出参槽报成 32 字节结构；
  `TestMIPSFrameCalleeStruct` 只接受 8 字节 pair。
- 交叉编译的 amd64、arm64、armv7、riscv64、mips、ppc64、s390x、loong64
  栈聚合由 `TestCrossArchStackLayouts` 检查。
- `TestStaticGlobalStructRecovery` 检查静态全局 pair 通过符号基准折叠。
- `TestStaticGlobalStructRecoveryWithoutSymbol` 删除对象符号，检查地址聚类。
- `TestStaticGlobalStructRecoveryFullyStripped` 用 `objcopy --strip-all` 删除整个
  符号表，检查 8 字节 pair 仍恢复为 0/4 两个 4 字节字段。
- `TestMultiLevelHeapPointer` 检查堆指针跨两层被调函数仍能恢复 pair。
- `TestFileinfoNestedLayout` 检查 208 字节 `fileinfo` 的 24:144 嵌套结构，
  内层按 x86_64 `stat` ABI 补全，字段不重叠，72/88/104 是两层
  `timespec`。
- `TestUnnamedFieldsKeepLayout` 检查无名字段命名后仍保持
  `field_0`/`field_4`/`field_16` 和原始偏移、宽度、填充。
- `TestQEMUI386UserMode` 检查 qemu-i386 用户态执行 32 位 cdecl 二进制。

## 参考

- Zhuo Zhang et al. *OSPREY: Recovery of Variable and Data Structure via
  Probabilistic Analysis for Stripped Binary*. IEEE S&P 2021, pp. 813–832.
  DOI `10.1109/SP40001.2021.00051`.
  <https://www.cs.purdue.edu/homes/ye203/pub/SP21.pdf>
- Jay Bosamiya, Maverick Woo, Bryan Parno. *TRex: Practical Type Reconstruction
  for Binary Code*. USENIX Security 2025.
  <https://www.usenix.org/conference/usenixsecurity25/presentation/bosamiya>
- *TypeForge: Synthesizing and Selecting Best-Fit Composite Data Types for
  Stripped Binaries*. IEEE S&P 2025.
  <https://noobone123.github.io/papers/typeforge-sp25.pdf>
