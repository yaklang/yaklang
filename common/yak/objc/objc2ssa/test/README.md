# Objective-C 语法语料

`TestAllSyntaxForObjC_G4` 逐个读取 `code/` 下的 `.m`，只检查 `objc2ssa.Frontend` 的错误、AST 和解析耗时，不检查 SSA。每个文件默认限时 5 秒。可用 `YAK_OBJC_FIXTURE_PARSE_BUDGET_SEC` 设置正整数秒数。测试在解析返回后检查耗时，不中断前端。

语料均为本仓库原创，按仓库许可分发。各文件独立解析，不编译、链接或运行。头文件名（包括 `Foo.h`）只用于测试预处理指令，不要求安装 SDK。`blocks.m` 使用 ARC 写法，`rc_and_manual.m` 单独覆盖手动引用计数。

| 文件 | 语法覆盖 |
| --- | --- |
| `basic_literals.m` | C 数值、字符、`@""`、`@YES`、`@NO`、`@1`、装箱、数组、字典、`@selector`、`@encode` |
| `control_flow.m` | 分支、三目、三种循环、`switch`、`break`、`continue`、`return` |
| `functions.m` | C 函数、`static`、结构体、枚举、`typedef`、函数指针、`->` |
| `objc_class.m` | 类声明与实现、实例变量、属性、`@synthesize`、`@dynamic`、类与实例方法、`self`、`super`、点语法 |
| `objc_messaging.m` | 嵌套消息、无参消息、多参数、链式调用、字符串参数 |
| `protocol_category.m` | 协议前向声明、必选与可选方法、`id<Forward>`、分类、类扩展 |
| `blocks.m` | Block 变量、字面量、参数、返回值、捕获和 `__block` |
| `try_catch.m` | `@try`、`@catch`、`@finally`、`@throw`、`@synchronized`、`@autoreleasepool` |
| `rc_and_manual.m` | `retain`、`release`、`autorelease`、`NS_ENUM`、`NS_OPTIONS` |
| `macros_and_import.m` | 两种 `#import`、`#include`、宏、条件编译、相邻字符串拼接 |
| `multi_file_types.m` | `@class`、Cocoa 类型、`id`、`NSError **`，不检查跨文件解析 |
| `edge_cases.m` | 空实现、注释、宏续行、位运算、指针运算、指针数组、函数指针声明与调用 |

## 测试入口

- `TestAllSyntaxForObjC_G4`：语法语料解析与耗时门限。
- `TestAllObjCFixturesLowerToSSA`：语料级 SSA lowering。
- `TestObjCClassMessageAndProperties`、`TestObjCBlocksLiteralsAndExceptionSyntax`、`TestObjCHeaderImportAndMacroProject`：OOP、消息发送、block、异常、导入与宏。
- `TestObjCModernSyntaxLowering`、`TestObjCAttributesBeforeTopLevelDeclarations`：泛型、fast enumeration、`@import`、`@available`、属性空槽、顶层属性。
- `TestObjCAdditionalCompatibilitySyntax`：`$` 标识符、block 类型 fast enumeration、`@defs`、`case ...`、负数字面量装箱与 Quick/Specta 测试宏。
- `TestObjCCheckPrintln*`：控制流 phi、函数调用、消息发送的 SSA 值断言。
- `TestObjCSyntaxFlow*`：参数、返回值、跨函数调用和多文件数据流。

## 已知边界（TODO）

- `.mm`（Objective-C++）未声明为翻译单元，需要 C++ 语法支持后另开改动。
- `@import` 只解析，不建立模块依赖图。
- 系统 SDK 头缺失时依赖 `objcPredefinedMacros`；已内建 Quick/Specta 包装宏，但 GNUstep `ObjectTesting.h` 等未生成测试头中的 DSL 宏仍会残留。
- GNU `case` 范围与 `@defs` 仅支持解析；SSA 暂只建模 `case` 下界并忽略 `@defs` 展开。
- 仅 `.h` 的工程按 header-only 单元编译；含 `.m` 时 `.h` 只作为导入内联，避免与 C/C++ 争抢归属。
