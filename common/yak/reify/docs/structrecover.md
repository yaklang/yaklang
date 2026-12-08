# 无调试信息的结构体恢复

`core/structrecover` 从 LowIR 转换后产生的内存事实重建聚合布局。它不读取 DWARF，
输入只有 SSA 值与 `MemFacts`。这条路径服务于 `ssa2source/csource` 的回退分支：
没有调试信息时，成员访问只能写成 `*(int64_t *)(base + 8)`；恢复布局后，渲染器
自动输出 `p->field_<offset>`、`p->field_<offset>[i]` 和结构体声明。

恢复不单独开子命令。`reify lift` 在 `ssair`、`source`、`all` 模式下默认恢复布局，
并在 SSAIR 输出后追加结构表；`--json` 的 `structs`、`stack`、`struct_c_source`
字段给出同一结果。`--no-structs` 保留只做转换的旧流式路径。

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
| 有无符号 | 载入值的使用：无符号比较/除法/模/逻辑右移、`intN` 转换 | `Field.Unsigned` |

基址解析在 `resolveID` 中完成：常量偏移做加减，类型转换透明，Phi 要求所有入边
一致；`load` 结果沿“槽 → 写入值”回溯。这样 `a->next` 这类“先载入指针、再在
指针上取字段”的链能落到同一个对象上。参数与调用实参、Phi 入边用并查集合并为
同一对象；栈实参只作为指针来源，不把参数对象改成帧相对。

## 有无符号

机器码没有 C 类型，字段的有无符号只能从载入值的**使用**取证：

- 无符号：无符号比较、无符号除法/取模/逻辑右移，或这些运算的
  操作数归一化形式。
- 有符号：`intN` 类型转换、有符号除法/取模/算术右移。
- 不是证据：32 位写入到 64 位寄存器的零扩展（寄存器模型一律零扩展）、
  位掩码（`x & 0xff`）。两种读法都有证据时按有符号处理；没有使用
  证据的字段保持 `int`。

证据沿类型转换链做广度优先跟踪：同宽转换、保留全部位的加宽转换和寄存器
复制都是透明的，不会改变值的解释。只统计与字段同宽的用途：先加宽到 64 位
再比较的操作不说明 32 位字段的有无符号。同宽的 `intN` 转换算有符号证据。
同一字段同时出现有符号和无符号证据时保持 `int`，不按票数决定。

实测（`gcc -O0`，`shr i32` 放在 10 次交替寄存器复制之后）：偏移 0 从
`int32_t` 变为 `uint32_t`，偏移 8 保持 `int32_t`。另一个样本里只做 64 位
比较、只做掩码、只按字节复制的 32 位字段都保持 `int32_t`。

2026-12-07 的真实输出：

| 样本 | 字段 | 结果 |
| --- | --- | --- |
| `git` `commit` | 72 | `uint32_t`（源码 `unsigned int index`） |
| `ls` `fileinfo` | 200 | `uint64_t` |
| `node` `Environment` | 1552 | `uint64_t`（`timer_base_`） |
| 新增 `unsigned` 样本 | 0/8/16/24 | `uint32_t`/`uint64_t`/`int32_t`/`int64_t` |

常量池同样保留无符号：`uint64` 常量按 Go 动态类型存放，`IsNumber` 识别它，
`CalcConstBinary` 的除/模/右移/比较按无符号折叠并保持 unsigned 拼写。
反编译源码中 `iN` 渲染为 `uintN_t`，`intN` 渲染为 `intN_t`。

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

## 跨函数汇合

一个对象常在多个函数里被访问：`init` 写前两个字段，`use` 写后面的字段，
`read` 只读一个字段。整程序恢复要把同一对象在不同函数里的证据合成一个布局。

- 绝对地址：`resolveID` 把 `type_cast` 后的常量还原成符号或重定位基址。
  修复前 `rawAddressResolved` 只看裸常量，经寄存器中转的全局写会被丢弃，
  同名全局只剩零散字段。
- 调用实参：转换器先遇到调用、后转换被调函数时，调用会留在 extern 桩上。
  恢复器按名字找到带参数的函数体并用它的参数表：读、写、转传参数的函数体都
  观察调用者的对象，不再只补“通过指针参数写入”的标量函数。
- 参数视图：同一实参位置（帧基址加偏移、符号基址或堆分配点）的参数共享一个
  对象标识。`build` 合并这些视图，即使某个视图只包含后段字段，也会补进完整
  布局。
- 堆实参：`malloc` 的返回值经寄存器交给多个 setter 时，参数与分配点按同一
  标识合并；`p->key`、`p->second`、`p->third` 在不同函数里的写证据进入一个
  布局。不同分配点（两个不同形状的对象）保持各自标识，不会只因共享前缀合并。
- 转传链：`main` 把堆指针交给 `forward`，`forward` 再交给 `leaf` 时，参数与
  实参的连接迭代到不动点，再按“实参位置 → 参数”的槽位并查集传递标识。
  三层以上的辅助链仍归到调用者的对象，不依赖函数遍历顺序。
- 分配点所有权：只有调用点把“调用者自有的对象”交给被调函数时才展开它。
  自有对象是帧地址、全局地址、从内存载入的值或分配结果；只把调用者自己的
  参数继续往下传的调用不算新证据。这样 C++ 方法体内大量 `this` 转传不会把
  无关视图拉进聚焦扫描。
- 全局实参：`set_a(g_one); set_b(g_one)` 的两个参数都解析到同一符号基址，
  按实参位置合并；不同符号基址（`g_one`/`g_two`）只有在布局完全相同时才
  按类型去重，不会因共享前缀拼成一个对象。
- 分配大小：`malloc`/`calloc`/`realloc` 和 C++ `operator new` 的常量参数给出
  对象容量。恢复出的字段跨度短于容量时，布局补全到容量，渲染出尾部
  `pad_<offset>`；容量上限 1 MiB，避免异常参数造出巨大声明。同一布局合并了
  多个分配点时，只有所有分配点的容量一致才补全；`malloc(64)` 与
  `malloc(sizeof(*p) + n)` 混用时不把 64 当成类型大小。动态容量只记录分配点，
  不参与补全：size 操作数的宽度不是对象大小。
- 身份边界：绝对地址、重定位基址和实参位置各自身份不同。只有布局完全相同时
  才按类型去重；共享前缀不会把两个已知的不同对象拼成一个。身份未知的对象
  （堆实例、未映射指针）仍按形状合并，保持原来的类型去重。
- 方法归属：指令 id 由程序级缓存回答，每个函数查同一个 id 都返回同一个值。
  视图的拥有函数必须取 `value.GetFunc()`；取“第一个回答的函数”会把所有视图
  记到同一个函数上。C++ 的 Itanium 修改名给出类作用域（`_ZN4node11Environment`、
  `_ZN2v88internal4Heap`）。两个不同类的参数视图不按形状合并；同类视图仍合并；
  自由函数视图没有类名，继续按形状合并。
- 同一函数的两个参数：`this` 和它的实参是不同对象，即使观测偏移对齐也不合并。
  调用点把同一个指针传给两个参数时，参数来源标识在更早的步骤已经合并，所以
  这条规则只拒绝没有调用点证据的形状匹配。

没有写入证据的标量函数体仍不产生字段，但它的参数视图会参与身份合并。全局
和堆对象经参数转传都已支持；未分类的指针值不参与汇合，避免无关缓冲并入。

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
reify lift --mode ssair ./a.out            # SSAIR + 表格：结构、字段、成员数、置信度
reify lift --mode ssair --json ./a.out     # JSON，含 structs/stack/struct_c_source
reify lift --c ./a.out                     # 只打印 C 声明；--c 隐含 ssair
reify lift --mode ssair --func walk ./a.out
reify lift --mode ssair --func _ZN4node11Environment6GetNowEv --class-scope ./node
reify lift --mode ssair --language cpp ./a.out   # 指定语言提示（c/cpp/golang/rust）
reify lift --mode ssair --no-structs ./a.out     # 不恢复，只输出转换结果
```

`--func` 接受语言写法：C++ 重载可以写 `Pair::sum(int) const`，不必写
`_ZNK4Pair3sumEi`。查找先比原名和 mangled 名，再对 `_Z`/`_R` 开头的符号
demangle 后按忽略空白的形式比较；未知名字仍报 `symbol ... does not exist`。

`--min-fields` 控制最少字段数（默认 2）。`--callees` 显式打开被调函数展开；
在程序模式下使用 `--func` 时，只要没给 `--no-structs`，就会自动打开展开，
与被调函数参数视图汇合。

`--func` 会自动加入两类直接被调函数：

- 接收帧地址的函数体。被调函数通过参数写回调用者栈聚合时，字段 0、4 等偏移
  仍能进入同一程序。
- 通过返回值、出参或全局存储发布指针的函数体。返回值看指针类型，出参看参数
  保存，全局存储看绝对地址写；标量被调函数不加入，避免无关布局污染。
- 绝对全局的读者。只加入读取范围落在“已加入函数写过的符号区间”内的函数，
  这样 `read_c` 的只读字段能补进布局，又不会把所有读全局的函数都拉进来。
- 实参是全局常量的函数体。`set_a(g_one)` 的被调函数自身没有绝对地址写，
  但调用点的常量实参说明它写哪个全局。
- 通过参数寄存器写内存的函数体，前提是调用点交给它一个调用者自有的对象：
  帧地址、全局地址、从内存载入的指针或分配结果。堆指针经寄存器中转、溢出到
  栈槽再取回时仍算自有对象。
- 只转传参数、真正 setter 在下一层的辅助函数。转传目标必须通过同一参数位置
  写内存，才加入该辅助函数，避免把日志和分配器网络整片拉进来。
- 递归跟随被调函数的直接调用，最多 4 层；避免无界展开。寄存器宽度别名
  （`%eax` 写、`%rax` 读）和寄存器溢出槽会先归一，再判断实参来源。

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
保留为同一用例的可读上下文。`symbols` 可选，用来模拟镜像的全局符号表
（`WithAddressBase`）；没有它时走无符号的地址聚类路径。

堆参数汇合用例（原生）：`TestHeapArgumentSettersJoinOneObject`（一个记录经
三个 setter 和一个转传辅助函数写入，动态分配与 64 字节分配混用；要求
`16 [0:4][4:4][8:8]`，不能变成 64 字节）和
`TestDistinctHeapArgumentsStayApart`（两个不同形状的堆对象保持两个布局）。
函数名用例：`TestDemangledFunctionNameResolves`（demangled 签名与 mangled 名
落到同一区域并恢复对象）、`TestUnknownFunctionNameKeepsError`。

有无符号用例：`unsigned-fields.json`（无符号比较、有符号除法、加法）、
`unsigned-widen.json`（只有 64 位比较的 32 位字段保持 `int`）、
`unsigned-chain.json`（10 次寄存器复制后的有符号右移仍识别为无符号）。
归属用例：`cpp-class-views.json`（`Environment::GetNow` 与
`Heap::RecordStats` 观察同一批偏移中的 208，仍保持两个类型；去掉按类拒绝
合并的规则后，用例合成 1 个类型并失败）、`cpp-param-views.json`
（`RecordStats` 的 `this` 与 `HeapStats*` 参数偏移重叠，仍保持两个类型；
去掉同函数参数规则后合成 1 个类型并失败）、`same-argument-two-params.json`
（调用点把同一个实参位置传给两个参数，两个参数合并成 1 个 16 字节布局）。
类成员表用例：`TestAttributeEnvironmentMembers` 验证成员区间替换、宽度、
未观测偏移保留和“非类布局不改动”；`TestNestStructsRejectsFarTail` 验证
224 后面的 1784 不会被当作嵌套。

类层级用例：`derived-class-views.json`（`Derived::setz` 加上 `Base` 的
`setx`/`sety`，`class_bases` 给出 RTTI 继承，得到 40 字节
0:8/16:8/24:8/32:8）、`single-field-class.json`（`Gamma::set` 只观察偏移 8，
类视图保留 16 字节布局）。真实二进制用例：`TestDerivedClassLayoutIncludesBase`
（`g++` 编译、RTTI 基类、派生布局）、`TestClassScopeSplitsWithoutRTTI`
（`-fno-rtti` 加 `--strip-debug`，偏移 24 在 `Alpha` 是 4 字节、在 `Beta`
是 8 字节）、`TestClassScopeOfConstructorsAndDestructors`（构造/析构/常量
方法的类作用域）。

跨函数汇合用例：`global-cross-functions.json`（三个函数写同一全局的不同字段）、
`param-cross-functions.json` 和 `param-cross-spill.json`（一个局部对象经参数
交给三个被调函数；后者取自 clang 的寄存器溢出版本）、
`global-parameter-functions.json`（一个全局经参数交给两个函数，另一个全局
交给第三个函数）、`heap-allocation-size.json`（`malloc(64)` 只访问前 8 字节，
布局补全到 64）、`separate-objects.json`（两个形状部分相同的对象，必须保持
两个布局）。原生对照：`TestCrossFunctionGlobalLayout`、
`TestCrossFunctionParameterLayout`、`TestCrossFunctionGlobalParameterLayout`、
`TestCrossFunctionSeparateObjects`、`TestAllocationSizeCompletesLayout`。

## 已知边界

- 只有地址逃逸或连续访问的栈槽才提升为聚合；单个标量槽仍按标量渲染。
- 只有一个指针成员的容器与其指针表形状相同，可能合并成一个类型；行为仍正确，
  但不会得到两个不同的 `struct`。多字段容器保持独立。
- 指针目标靠“载入值被再次寻址”判定；经过多层复制或跨过程传递时会漏判。
  参数视图的身份按实参位置合并，覆盖帧局部、符号基址和堆分配点；未分类的
  指针值不参与合并。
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
- 堆对象经参数转传依赖调用点把分配结果或载入指针交给被调函数。只把调用者
  自己的参数继续转传时，身份来自上一层；聚焦函数若是整条链的入口（没有调用
  点），它的参数视图只能按形状与其它未识别视图合并。
- 同一个被调函数参数在不同调用点收到不同类型对象时，字段证据无法按调用点
  分开统计；恢复结果把它们看成一个类型。同一分配点在两个调用点传 32 和 64
  时仍是同一个站点，观测跨度不变。
- 同一函数的两个参数在没有任何调用点证据时默认分开；只有调用点把同一指针
  传给两个参数，才会合成一个对象。
- 入口参数没有调用点。两个固定 tag 的调用者分别写 `{0,4}` 和 `{0,12}` 时，
  入口函数自己的视图是并集 `{0,4,12}`；缩小到某个 tag 需要调用点证据，
  入口本身不提供。
- 宽字段拆分依赖更窄访问的偏移对齐；完全没有窄访问时保持宽字段。
  例外是重复的“2 字节 + 1 字节”三字节步长序列（打包 RGB），会按字节拆开。
- 指定 `--func` 时加入接收帧地址、返回指针、写绝对全局、读已写全局区间或
  接收调用者自有对象的直接被调函数。寄存器把帧指针或参数溢出到槽、调用前
  再载入时，仍识别为实参来源；展开最多 64 个函数、4 层。
- 绝对地址视图和普通对象中全字段位于零偏移之后的视图会被丢弃。调用者传入的
  指针参数若只访问内部字段，会保留为 `interior` 视图；这类视图的字段相对参数
  指针，不能当成完整的零偏移对象。方法体内起点未知的视图保留为 `fragment`，
  偏移真实但类型未知；它们会增加布局数量，不参与形状合并。
- 多继承只按 typeinfo 或构造函数调用给出的偏移平移；没有 typeinfo、构造函数
  又被内联或平凡化的基类保持未知。`-fno-rtti` 的多继承是典型失败场景。
- 全二进制扫描（`node-unstripped`，54 MB 代码，192 792 个符号）确认剩余
  13 个偏移在 Environment 方法里有真实访问，例如 `Environment::Environment`
  用 `%r13`（`this`）写 `0x7d8`，析构函数读 `0x7a8`。恢复器没有归属它们：
  访问经过被调用者保存寄存器（`r12`–`r15`、`rbx`）和 16 字节向量写，当前
  的寄存器/栈槽数据流没有把这条链接到 `arg0`。原始扫描本身不可归属：
  同偏移在别的类型上也有 1470 次访问。
- 类作用域在构造函数、析构函数和常量方法上有效；`--class-scope-limit` 默认
  512 个方法，基类链最多 8 层。256 字节以上且字段不超过 3 个的稀疏视图，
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
| /usr/bin/git | parse_commit_buffer | 5 | 1 | 72 字节视图补全为 80 字节 `struct commit`，见下 |
| /usr/bin/git | cmd_cat_file | 11 | 3 | 多个 100–208 字节视图未匹配 |
| /usr/bin/node | `GetNow` | 6 | 未统计 | `Environment` 字段 200/208/1552，见下表 |

“完全一致”只比较字段偏移和宽度，不比较语义名；16 字节 `timespec` 这类常见
形状会带来巧合命中，因此上表不能当成精确率。抽样前先用 `eu-unstrip` 合并
调试文件，否则 stripped 二进制没有函数符号：

```sh
eu-unstrip /bin/ls ls.debug -o ls-unstripped
reify lift --mode ssair --func gobble_file.constprop.0 --json ls-unstripped
reify lift --mode ssair --func lookup_commit --json git-unstripped
reify lift --mode ssair --func main --json /usr/bin/node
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
`lift --mode ssair --func` 的参数必须是 mangled 名，例如
`_ZN4node11Environment6GetNowEv`，不是 `node::Environment::GetNow()`。
`GetNow` 和 `GetNowUint64` 的抽样结果如下：

| 函数 | 恢复字段（offset:size） | DWARF 对照 | offset/width 命中 | 指针类型命中 |
| --- | --- | --- | ---: | ---: |
| `GetNow` | 200:8, 208:8, 1552:8 | `isolate_`, `isolate_data_`, `timer_base_` | 3/3, 3/3 | 2/2 |
| `GetNowUint64` | 208:8, 1552:8 | `isolate_data_`, `timer_base_` | 2/2, 2/2 | 1/1 |

`isolate_` 和 `isolate_data_` 的 load 结果会作为调用实参继续使用。恢复器把
这种 load 标记为指针，所以 200/208 都恢复为指针；`timer_base_` 保持
`uint64_t`。`GetNow` 的访问跨度仍是 1560 字节，但已知
`node::Environment` 的分配大小是 3272 字节，因此布局补全到 3272 字节。
未观测区间在 JSON 中以 `size` 和缺省偏移表示，在 C 声明中渲染为
`pad_0[200]`、`pad_216[1336]`、`pad_1560[1712]`。C 声明中的
`v8::Isolate`/`node::IsolateData` 会净化成合法的 C 标签
`struct v8_Isolate`/`struct node_IsolateData`，JSON 保留原始类型名。
原始 JSON 在 `/mnt/data/scan-outputs/real-sample-20261206/`。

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

## 函数边界、重定位与语义抽样

### stripped 函数边界

`TestStrippedFunctionBoundaries` 编译带 `alpha`/`beta`/`main` 的小程序，执行
`objcopy --strip-all`，然后比较函数地址集合。`crosproc-stripall` 的
`_start`、`register_tm_clones`、`make`、`get`、`main` 等 14 个函数全部
恢复；未 stripped 版本也是 14 个，地址集合一致。边界来源统计为
`symbol:0, eh_frame:7, init_array:2, plt:1, entry:1, call_target:1, scan:3,
duplicates:1`。残留差异是 `sub_0x4010c0` 的 size 为 64，未 stripped 的
`register_tm_clones` 为 57；边界起点一致，尾部多出的 7 字节来自 prologue
扫描的保守结束位置。

```sh
./scripts/ssa-test.sh -count=1 -timeout 5m ./common/yak/reify/test \
  -run TestStrippedFunctionBoundaries -v
```

### 重定位和 GOT 边界

`TestRelocationHintsSplitAdjacentGlobals` 把两个相邻 4 字节全局从 1 个
8 字节对象拆成 2 个 4 字节对象；`TestRelocationTargetFoldsGOTSlot` 验证
两个指向同一目标的重定位槽仍合并为 1 个对象；`TestRelocationSplitRealPIE`
在真实 PIE 上得到至少 2 个 8 字节 pair 视图。示例 `pie2` 的 `make` 在加入
`.rela.dyn` 提示前是 1 个 8 字节对象，加入后变为 2 个 `fixed_base=true`
的 8 字节对象；`pie2-strip` 的 `sub_0x1119` 同样得到 2 个 fixed-base
对象。GOT 槽来自 `Hints.GOTRelocs`，与 `.rela.plt` 共用同一套
`RelocationHint`。

### C++ 类布局

C++ 修改名给出类作用域（`_ZN4node11Environment6GetNowEv` 的类是
`_ZN4node11Environment`）。非静态成员函数的第一个参数是 `this`，所以同一
类的每个方法都从不同角度观察同一个类型。

- `--class-scope` 追加聚焦函数所属类的全部方法，包括构造函数、析构函数和
  常量成员函数：它们属于同一个类作用域（`_ZN` 前缀，`_ZNK` 的 `const` 只
  限定成员函数，不限定类）。`--class-scope-limit` 默认 512，够覆盖一个完整
  类。
- RTTI typeinfo 给出直接基类（`__si_class_type_info` 一个基类，
  `__vmi_class_type_info` 多个基类）。基类方法也在类作用域内追加，基类
  方法的 `arg0` 视图并入派生类视图。多继承的非零基类子对象按 typeinfo
  给出的偏移平移字段：`Combined : First, Second` 的 `Second` 在偏移 24，
  它的 `b0`/`b1` 平移后落在 24/32。两条继承路径给出不同偏移时视为歧义，
  不合并。
- `-fno-rtti` 没有 typeinfo，构造函数调用是替代证据：构造函数体里
  “`this` 来自 `arg0`，加常量偏移后传给另一个类的构造函数”就证明那个
  偏移上有一个子对象。只接受 `this` 沿寄存器复制和栈槽读写传播的形式，
  偏移必须是字宽的倍数。找不到调用（平凡构造函数被内联、或没有构造函数）
  就没有证据：多继承中 `Second` 的平凡构造函数不产生调用，`-fno-rtti`
  时它保持未知。
- 一个“起点早于第一个观测字段”的方法视图（例如 spill 后的 `this` 是不同
  取值的 phi）单独保留为 `fragment`：偏移是真实访问，但不证明完整类型，
  不与 `this` 类视图合并、也不丢弃，字段名保持 `field_<offset>`。
- SIMD 写内存（`movups`/`movdqu`/`movaps`/`movsd_xmm` 等）在通用 lifter 里
  是没有结果的 intrinsic。转换器把它们按 8 字节机器字拆开记成 store：
  `movups %xmm0, 0x7d8(%r13)` 变成 2008/2016 两个写，成员表再把每个 8 字节
  按成员边界拆成 4 字节，得到 `module_id_counter_`、`script_id_counter_`、
  `function_id_counter_`、`trace_promise_id_counter_` 四个成员。
- 看起来“丢”的 callee-saved 基址（`r13 = this`）不是寄存器数据流缺失：
  构造函数里 `lea 0x7a8(%r13)` 这类地址被当作参数传给初始化函数，没有
  store。转换器对所有调用参数做解析：参数是 `对象基址 + 偏移` 且偏移大于
  0 时，记为成员地址被取用。Environment 的成员表把这个证据补成
  `exec_path_`、`thread_name_`、两个 mutex 等真实宽度。
- 调用者证据：`--callers` 用 `.text` 里的直接 `call rel32` 反查调用者
  （54 MB 代码扫描约 1 秒），只展开一层。`mi -fno-rtti` 的 `main` 调用
  `Second::setc(&c + 24)`，参数组按 `(基址, 偏移)` 分组：同一基址偏移 0 的
  参数给出完整类 `Combined`，偏移 24 的参数给出 `Second`，于是得到
  `Combined` 的 24 偏移基类。没有 typeinfo 也能补齐 24/32。
- fragment 的字段全部落在另一个布局里时折叠：不新增字节，去掉重复类型。
  node 上 19 个 fragment 只有 1 个满足这个条件，其余 18 个是 18 个不同的
  union-find 根，没有相同 Phi 集合或相同分配点。153 对里 7 对在相同字节上
  宽度不同（真实的不同访问），不能合并。判据：字段范围有新增才保留独立布局。
- 多级虚继承：`C : virtual B, B : virtual A`。B 没有独立 vtable 时，从
  `_ZTC<derived><offset>_<base>` 构造 vtable 读取同一个虚基偏移；多个构造
  vtable 给出不同偏移时视为歧义。A 在 C 里同时是 B 的基类，`classRoots`
  在“多个派生类”中选更派生的那个：C 从 B 派生，所以 A 并进 C 的 32 偏移，
  不并进 B。
- 虚基类的偏移来自 vtable：`__vmi_class_type_info` 的
  `__virtual_mask` 位表示条目存的是 vtable 偏移。从 `_ZTV` 符号向前扫描
  找到 typeinfo 指针，下一个字是地址点；`地址点 + vtable 偏移` 处的
  `int64` 就是虚基子对象偏移。`VDerived : virtual VBase` 得到 40 字节
  0:8/8:8/16:8/32:8（`d` 在 8，`VBase` 子对象在 16，`v` 在 32）。
- 恢复器把同一类的 `arg0` 视图取并集。字段只来自真实访问，不同实例的字段
  属于同一个类型，所以并集是类布局。一个基类的 this 视图在程序里只有一个
  派生类时并入该派生类；有多个派生类时保持独立，不猜测。
- 已知类成员表（`node::Environment`，来自 `ptype /o`，100 项）把观测偏移
  换成包含它的顶层成员，只在“访问落在成员字节范围内”且“类作用域精确匹配”
  时使用；不在表内的偏移保持 `field_<offset>`。成员表的宽度是类布局的
  宽度，不是单次访问的宽度。超过 3272 字节的访问是通过成员指针折进来的
  嵌套访问，不是成员，直接丢弃。
- 自由函数把类当作对象指针接收时，参数类型在 mangled 名字里：
  `_ZN4node8profiler14StartProfilersEPNS_11EnvironmentE` 的 `arg0` 是
  `node::Environment *`。类作用域把它收进来，参数视图按同一个类合并，
  它的字段访问就是类的真实成员访问。`Obj::init` 调用
  `initObj(Obj*)` 的样本从 1 个字段（24 字节只有 `field_0`）变成
  0/8/16 三个 8 字节成员。引用参数（`T&`）和 builtin 指针（`void*`/`int*`）
  不当作对象指针。方法的 `arg0` 是隐式 `this`，所以只有当 LowIR 参数个数
  等于 demangled 显式参数个数（自由函数）时才用参数类型；方法多一个 `this`，
  不能用第一个显式参数替换 `this` 的类。
- `--callers` 也解析间接和虚调用：目标地址出现在 `_ZTV`/`_ZTC` 表里时，
  它的槽偏移就是调用点的 `call *disp(%reg)` 位移；寄存器调用
  （`call *%rax`）要求前一条 `mov (%object), %reg` 加载 vtable 指针，
  避免把 `_start` 的 `__libc_start_main` 间接调用当成虚调用。PIE 镜像的
  vtable 槽是重定位，按 `RelocationAt` 的加载值比较。仍然只展开一层。
  槽偏移会被无关 vtable 复用，结果是证据不是证明。
- C 结构体赋值会编译成 `movups`。SIMD store 现在对 C 也记录，按 8 字节
  机器字拆开；`memOpFlagVector` 标记这些字段，`splitOverlaps`/
  `foldArrays`/字节拆分都跳过它们，`struct stat` 归一化先丢掉 vector
  字段再匹配。`Pair` 拷贝（`gcc -O2`，4 条 `movups`）得到 32 字节
  0/8/16/24 四个 8 字节成员，208 字节 `struct stat` 布局不变。
- 不同类的视图不合并；同一偏移在两类都有真实访问时各自保留（`Environment`
  的 208 是 `isolate_data_`，Heap 的 208 保持 `field_208`）。
- 类视图不按形状并入其它视图（帧本地、全局、参数）。否则
  `Environment::EnableCompileCache` 的局部对象会并入 Heap 的 this 视图，
  Heap 就只剩一个合并后的 248 字节布局。类视图也不做数组折叠：三个相邻
  成员是三个成员，不是一个数组。
- 类视图只有一个观测字段时保留：类是完整对象，偏移 0 是 this，单个成员
  是真实成员。自由函数的单字段内部视图仍然丢弃。
- 同一函数的两个参数默认分开。调用点把同一个实参位置传给两个参数时，
  参数来源标识在更早的步骤已经合并：`same-argument-two-params.json` 里
  `set_both(&r, &r)` 得到 1 个 16 字节布局、两个成员。

2026-12-08 的实测（`node-unstripped`，`GetNow` 加类作用域）：

| 指标 | 修改前（仅调用图） | 修改后（类作用域 + 基类） |
| --- | ---: | ---: |
| 恢复字段 | 3 | 99 |
| 命名成员 | 3 | 98 |
| 顶层成员覆盖 | 3/103（2.9%） | 98/103（95.1%） |
| 严格精度（偏移+宽度） | 3/3（100%） | 99/99（100%） |

构造函数和常量成员函数是最大的一步：构造函数写 `hash_to_module_map`、
`evp_md_cache`、`env_vars_` 等初始化字段；常量方法（如
`CheckUnsettledTopLevelAwait`）观察 `principal_realm_` 等成员。SIMD 零填充
补上 2008–2023 的四个计数器，参数地址补上 1960/2264/2672。`2444`
（`request_waiting_`）和 `2584`（`extra_linked_bindings_mutex_`）原先只是
成员表缺项，补表后由真实访问命名；`2584` 不是“地址先存栈槽”问题，析构
函数里 `lea 0xa18(%rbx)` 的地址取用已经连上。`1784`/`1864`
（`cpu_prof_interval_`/`heap_prof_interval_`）只在 `StartProfilers`
（自由函数，`Environment*` 参数）和 `GetEcKeyDetail` 里访问；类作用域现在
按参数类型把 `StartProfilers` 收进来，node 复验待跑（本轮受内存约束）。
当前一次 node 运行是 101 字段/100 命名（新增 2444、2584）。
偏移 0 是 `node::MemoryRetainer` 基类子对象，保持 `field_0`。偏移 2020 现在
同时出现在类布局（`trace_promise_id_counter_`）和一个 2648 字节 `fragment`
里；fragment 保留不同取值 `this` 的其它观测偏移。

Heap 的 this 视图独立为 2608 字节：24、208、216、224、240、248、272、
1784、2592:1、2600，全部 `field_<offset>`（没有 Heap 成员表）。偏移 224
是 8 字节 `code_space_`，不是旧的 1560 字节嵌套。

其它真实 C++ 产物：

- `classes`（`g++ -O0`，两个无继承关系的类）：`Alpha` 视图是
  56 字节 0:8/16:8/24:4/40:8/48:8；`Beta` 视图是 80 字节
  24:8/56:8/64:8/72:8。偏移 24 在 `Alpha` 是 4 字节 `a1`，在 `Beta` 是
  8 字节 `b0`，两个视图各自保留自己的宽度。
- `classes -fno-rtti --strip-debug`（没有 DWARF，也没有 typeinfo，只留
  符号表）：同样得到 `Alpha` 56 字节、`Beta` 80 字节，偏移 24 分别是
  4 和 8 字节。类名归属只依赖 Itanium 修改名。
- `inherit`（基类加派生类）：`Derived::setz` 的类视图是 40 字节
  0:8/16:8/24:8/32:8，正好是 `Base` 的 `x`、`y` 和 `Derived` 的 `z`；
  `Base::setx` 单独提是 32 字节 0:8/16:8/24:8。`inherit -fno-rtti` 用
  构造函数调用得到同样的 40 字节 0:8/16:8/24:8/32:8：`Derived` 的构造
  函数用 `arg0` 调 `Base::Base`。
- `mi`（多继承，`struct Combined : First, Second`）：`Combined::setz`
  是 48 字节 0:8/8:8/16:8/24:8/32:8/40:8。`First` 在 0（vptr、a0、a1），
  `Second` 在 24（b0、b1），`Combined::z` 在 40。修改前只得到 32 字节
  0:8/8:8/16:8/24:1：视图被 PHP `zend_string` 归一化误判，且只合并偏移 0
  的基类。
- `mi -fno-rtti`（同一程序去掉 typeinfo）：`First` 仍有构造函数调用，
  得到 48 字节 0:8/8:8/16:8/40:8；`Second` 的平凡构造函数不产生调用，
  24/32 没有证据，保持未知。这是“无证据不猜”的失败样本。反汇编里
  `main` 确实算出 `&c+24` 再调用 `Second::setc/setd`，但这是**调用者**
  证据：`--func Combined::setz` 不展开调用者，`main` 的局部对象也没有
  类型身份。要使用它需要调用者展开和实参-局部对象的类型关联，当前不做。
  其它候选都不成立：`Second` 没有虚函数，没有 vptr 写入；构造函数不写
  这些字节；零初始化跨度是猜测；8 字节对齐同样只是猜测。

### 语义质量抽样

`TestSemanticQualitySamples` 对每个对象分别报告形状、名称、类型、指针和
覆盖率，不把不同对象压成一个分数。2026-12-08 的实测（设置
`REIFY_LS_BINARY`、`REIFY_GIT_BINARY`、`REIFY_NODE_BINARY`）：

| 对象 | 恢复字段 | 匹配 | 覆盖率 | 形状 | 名称 | 类型 | 指针 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `ls` `fileinfo` 208 | 28 | 28 | 28/28 | 100% | 100% | 100% | 3/3 |
| `git` `commit` 80 | 9 | 9 | 9/9 | 100% | 100% | 100% | 2/2 |
| `node` `Environment` | 90 | 89 | 89/103 | 98.9% | 100% | 100% | 11/11 |
| 合计 | 127 | 126 | 126/140 | 99.2% | 100% | 100% | 17/17 |

覆盖率的分母是该类型的 DWARF 字段总数；`node` 的 147 是
`ptype /o node::Environment` 的字段数（含内部成员），顶层成员是 103 个。
形状/名称/类型/指针是“已恢复字段中正确的比例”，不是召回率。`node` 用例
先按类作用域展开全部 `node::Environment` 方法和基类方法，再取并集：90 个
字段全部落在 DWARF 顶层成员的偏移与宽度上，其中 89 个有名字，剩下的偏移 0
是基类子对象 `node::MemoryRetainer`，保持 `field_0`。覆盖率的分母改成 103
个顶层成员：89/103（86.4%）；对 147 个 ptype 条目是 60.5%。名称和类型的
100% 依赖类布局表
（`Environment`）与 ABI 归一化（`fileinfo`、`commit`）；对未知类型仍输出
`field_<offset>` 和保守类型。提升手段按收益排序：

1. 用 load 结果的调用实参、跨过程返回指针和出参别名提升指针字段。
2. 对可识别 ABI 补全名称/宽度/有无符号；其余字段保留 `field_N`，不伪造
   语义名。
3. 动态分配大小（非常量 `malloc(n)`）仍然不补全；动态分配点只参与身份
   合并，容量只用常量。常量算术（`malloc(4 * 8)`）在 LowIR 前已由编译器
   折叠成常量；SSA 层的常量算术由 `EvalConstIntValue` 计算。非常量大小没有
   非猜测证据：调用点常量不能证明所有（包括未抬起的）调用者都传同一大小，
   所以不写容量，只保留观测跨度（实测 `malloc(n)` 的 3 字节访问得到 17）。
   同一分配指令（`0x401159`）在三种真实 ELF 里都得到 17 字节：两个调用点
   都传 32、分别传 32 和 64、以及经函数指针间接调用。写入跨度稳定或调用点
   常量一致都不改变这个结论，因为未抬起的调用者和间接目标仍然未知。
4. 同一类型多个分配点容量不一致时不补全，避免把过大的分配当成类型大小。
5. `node` 的 `RecordStats` `this` 视图独立为 2608 字节，含 24、208、216、
   224、240、248、272、1784、2592、2600。偏移 224 是 **8 字节**，对应
   `v8::internal::Heap::code_space_`；旧实现的 1560 字节嵌套跨度是
   `nestStructs` 把 224..272 之后的下一个观测点 1784 当成嵌套边界造成的。
   现在嵌套跨度有上限：未观测尾部超过观测跨度的 4 倍（且至少 64 字节）时
   不建立嵌套，224 保持 `field_224`。类视图不按形状并入其它视图，所以
   `Environment::EnableCompileCache` 的局部对象不会再并进来；
   `RecordStats` 的第二个参数是 `HeapStats*`，与 `this` 属于同一函数，按
   同函数参数规则保持独立。
6. 1784 在两张类布局里都存在：`node::Environment` 是
   `cpu_prof_interval_`（`uint64_t`），`v8::internal::Heap` 是
   `memory_allocator_`（`unique_ptr`）。这次调用图在 1784 没有访问，
   `Environment` 视图因此没有这个成员。`Environment` 的 216 是 1 字节
   `env_handle_initialized_`，由 `InitializeLibuv` 的真实一字节写证实。

```sh
REIFY_LS_BINARY=/mnt/work/cache/ls-unstripped \
REIFY_GIT_BINARY=/mnt/work/cache/git-unstripped \
REIFY_NODE_BINARY=/mnt/work/cache/node-unstripped \
./scripts/ssa-test.sh -count=1 -timeout 8m ./common/yak/reify/test \
  -run TestSemanticQualitySamples -v
```

### git commit 80 字节

`parse_commit_buffer` 只观察到 72 字节：object 头、date、parents、tree。
恢复器补全已知 `struct commit` ABI：0:44 的 object 头（0:4 parsed/type、
4:4 flags、8:32 hash、40:4 algo）、48:8 date、56:8 parents、64:8
maybe_tree、72:4 index，总大小 80。`TestGitCommitRecovery` 和
`TestGitCommitLayout` 检查偏移/宽度；真实 C 输出通过
`clang -fsyntax-only`。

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
- `TestStrippedFunctionBoundaries` 检查 `.eh_frame` 和 prologue 回退恢复
  stripped 函数边界。
- `TestRelocationSplitRealPIE` 检查 `.rela.dyn` 提示拆分相邻全局。
- `TestSemanticQualitySamples` 分对象统计真实二进制的形状/名称/类型/指针/
  覆盖率。
- `TestNodeEnvironmentRecovery` 检查 3272 字节 `Environment` 视图、指针字段
  和未知区间 padding。
- `TestGitCommitRecovery` 检查 80 字节 `struct commit`。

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
