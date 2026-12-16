# Web Fuzzer MCP 的两种模式

工具集 `web_fuzzer` 在两种模式下都注册 26 个工具，其中 `http_fuzzer` 是独立 HTTP 工具。Headless 可用其中 25 个。`focus_web_fuzzer_sequence` 需要 Interactive 与在线编辑器。

对外提供两个启动入口。传输协议和编辑器连接状态都不会改变服务实例的模式。

- CLI 使用 Headless。`yak mcp` 和独立 MCP 可执行文件共用同一个命令入口。
- gRPC 的 `StartMcpServer` 使用 Interactive。Yakit 和其他调用方都无需传递模式。编辑器尚未连接或不支持工作区同步时，依赖编辑器的操作会被拒绝，查询仍可用。

## 版本和编辑器要求

下表的版本指入参 `expectedRevision`。常规 CLI 对应「Headless 独立运行」。「Headless 共享编辑器」描述直接构造服务时的内部行为，例如测试将 Headless 实例和已订阅工作区同步的编辑器放在同一引擎内。gRPC 不提供切换到 Headless 的选项。

| 操作 | Interactive | Headless 独立运行 | Headless 共享编辑器 |
| --- | --- | --- | --- |
| 7 个工作区查询、任务历史查询、独立 HTTP | 无需编辑器或版本 | 无需版本 | 无需版本，不触发同步 |
| 13 个工作区写入 | 编辑器在线，版本必填 | 版本可选，直接提交 | 版本必填，同步编辑器 |
| 执行单个标签 | 编辑器在线，不接受版本参数 | 版本可选 | 版本必填，同步编辑器 |
| 执行序列 | 编辑器在线，版本必填 | 版本可选 | 版本必填，同步编辑器 |
| 定位序列步骤 | 编辑器在线，版本必填 | 不可用 | 不可用 |

工作区同步只支持一个在线编辑器。若同一引擎有多个编辑器订阅了工作区同步，工作区写入、Headless 单标签执行、两种模式的序列执行以及 Interactive 序列定位都会被拒绝。Interactive 单标签执行通过界面广播触发，跳过这项检查。

## 查询工作区（7 个）

两种模式都读取已保存的项目快照，返回 `workspaceRevision` 和 `changedBy`。即使结果中有 `source=live-cache`，查询也不会触发编辑器回写、编辑锁或焦点切换，可能看不到尚未保存的输入。任务历史单独查询。

| 工具 | Interactive | Headless |
| --- | --- | --- |
| `get_web_fuzzer_workspace` | 读取工作区树，默认含组内标签，不含请求正文和序列步骤 | 相同 |
| `list_web_fuzzer_tabs` | 按全部、未分组或指定组分页，默认省略请求正文 | 相同 |
| `get_web_fuzzer_tab` | 按 ID 读取单个标签，默认含请求正文和已保存的常用配置 | 相同 |
| `list_web_fuzzer_groups` | 分页读取分组和颜色概览 | 相同 |
| `get_web_fuzzer_group` | 读取单个分组和成员数，成员列表由标签查询返回 | 相同 |
| `list_web_fuzzer_sequences` | 列出有已保存步骤的分组，包含每组的步骤总数和草稿数 | 相同 |
| `get_web_fuzzer_sequence` | 按保存顺序分页返回步骤、继承设置和当前页引用的标签摘要 | 相同 |

### 客户端如何读取工具集指南

当前服务使用带 `initialize` 握手的 MCP 协议。`initialize.instructions` 只提示文档的发现和读取方式。支持 [MCP Resources](https://modelcontextprotocol.io/specification/2025-11-25/server/resources) 的客户端可以通过 `resources/list` 发现指南，按需调用 `resources/read` 获取 Markdown 正文。

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "method": "resources/read",
  "params": {"uri": "yaklang://docs/toolsets/web_fuzzer.md"}
}
```

正文位于 `result.contents[0].text`。CLI 和 gRPC 启动的服务均按当前模式和实际启用的工具生成指南，无需另开资源集。禁用或被同名工具覆盖的项不会出现在指南里。没有任何原工具可用时，指南不会注册，直接访问该 URI 也会失败。

是否把正文交给模型由客户端决定。`tools/list` 保留各工具的用途、模式限制、参数说明和 JSON 示例。当前服务没有声明 [MCP Skills 扩展](https://skills.extensions.modelcontextprotocol.io/specification/beta/skills)。

### 给调用方的序列指引

分组最多保存一条序列。列表和详情的 `structureStatus` 都覆盖整组。它描述已保存的引用关系，不能证明执行结果或业务条件。

| 状态 | 含义 |
| --- | --- |
| `empty` | 分组没有保存步骤，只有详情会返回此状态 |
| `invalid` | 引用失效或步骤 ID 有歧义。优先于草稿状态 |
| `draft` | 引用和 ID 有效，仍有未绑定的草稿 |
| `bound` | 每个步骤都有唯一 ID 并引用同组标签，同一标签可以重复出现 |

`invalidStepIdCount` 统计缺失或重复 ID 涉及的所有行，`unresolvedTabCount` 统计无法关联同组标签的非草稿行。两个计数可能有重叠。

原先创建首条、追加、移动三个草稿工具统一为 `edit_web_fuzzer_sequence_draft`。调用方原来创建或追加草稿的地方改传 `action=add` 和 `name`，移动草稿改传 `action=move` 和 `stepId`。可选的 `beforeStepId` 指定同组锚点，省略时放在末尾。插入和定位在同一笔保存中完成。

| 用户意图 | 调用方应如何判断 |
| --- | --- |
| “解释一下这组序列” | 以 `groupId` 读取保存的步骤。按 `steps` 顺序展示步骤名，用 `tabsById[tabId].tabName` 区分步骤名与标签名。标明草稿和无法解析的引用。 |
| “同一个标签用了两次，只改第二步的名字” | 用第二次出现的 `stepId` 调用 `rename_web_fuzzer_sequence_step`。标签及其他引用的名称保持不变。 |
| “只给我看看这一步” | Interactive 下用 `focus_web_fuzzer_sequence` 定位，以 `uiSync=synced` 为准。Headless 下只能描述已保存的步骤。 |
| “这次每步都完成了吗” | 逐步解释 `status` 和 `reason`。即使 `ok=true` 也可能有步骤被跳过。执行完成不能证明业务条件成立。 |

序列列表和详情默认每页 50 项。将返回的 `nextOffset` 作为下次的 `offset`，直到响应里没有该字段。翻页间 `workspaceRevision` 变化时，从第一页重新读取。`stepCount` 包含草稿，`draftCount` 是整组的草稿数。完整替换只保留提交的步骤，单页数据可能遗漏其他步骤。每行都需要绑定标签，仍要保留未绑定草稿时不能用完整替换。

`tabsById` 只包含当前页引用的标签，每个标签只列一次。草稿没有对应标签。无法从当前组解析的引用标记为 `unresolvedTab=true`。可选的 `ruleCounts` 只统计已保存的参数、提取器和匹配器数量，空白参数行不计。缺少统计表示未知。统计不含规则定义、变量值或匹配结果。继承开关只描述步骤设置。标签详情和序列标签摘要都提供 `proxyCount` 和 `hasHotPatchCode`，分别表示代理条目数量和是否保存了热加载代码。仅检查配置摘要时，可以给标签详情传 `includeRequest=false`。

## 修改工作区（13 个）

这些工具只修改项目数据，不执行请求。Interactive 与共享编辑器的 Headless 都先锁定编辑并回写待保存内容，后端校验版本并提交，编辑器重新读取快照后解锁。独立 Headless 直接保存，返回 `uiSync=not_attached`。

| 工具 | 保存的变化 | Interactive 的焦点行为 | Headless |
| --- | --- | --- | --- |
| `create_web_fuzzer_tabs` | 新建标签 | 默认聚焦首个新标签 | 忽略 `openFlag` |
| `create_web_fuzzer_group` | 新建分组并加入已有或新标签 | 默认聚焦首个成员 | 忽略 `openFlag` |
| `update_web_fuzzer_tab` | 部分更新一个标签 | 默认保留，可聚焦该标签 | 忽略 `openFlag` |
| `update_web_fuzzer_group` | 修改分组属性，保留成员 | 默认保留，可聚焦该组，尽量保持组内当前选择 | 忽略 `openFlag` |
| `set_web_fuzzer_group_tabs` | 替换成员和顺序，移出的标签回到根层 | 默认保留，可聚焦传入的首个成员 | 忽略 `openFlag` |
| `move_web_fuzzer_tabs` | 移动标签并清理空组 | 默认保留，可聚焦首个实际移动的标签 | 忽略 `openFlag` |
| `delete_web_fuzzer_group` | 删除分组，明确保留或关闭成员 | 默认保留，解组时可聚焦首个保留的标签 | 忽略 `openFlag` |
| `close_web_fuzzer_tabs` | 关闭标签并清理配置、空组和序列引用，保留历史 | 无 `openFlag` | 无 `openFlag` |
| `set_web_fuzzer_sequence` | 创建或完整替换有序步骤，可重复引用同组标签。保留已有 `stepId` 可延续步骤身份，省略的旧步骤被移除 | 无 `openFlag` | 无 `openFlag` |
| `edit_web_fuzzer_sequence_draft` | `action=add` 新增具名草稿，`action=move` 移动已有草稿，支持 `beforeStepId` 指定位置 | 无 `openFlag` | 无 `openFlag` |
| `remove_web_fuzzer_sequence_step` | 确认后仅移除指定步骤，最后一步移除后序列清空 | 无 `openFlag` | 无 `openFlag` |
| `rename_web_fuzzer_sequence_step` | 按 `stepId` 改步骤显示名，保留标签和顺序 | 无 `openFlag` | 无 `openFlag` |
| `clear_web_fuzzer_sequence` | 确认后清空指定组的步骤和设置，保留分组、标签及历史 | 无 `openFlag` | 无 `openFlag` |

`openFlag` 只控制是否请求焦点。Interactive 仅两个创建工具默认请求焦点，其他支持该参数的工具默认保留选择。Headless 始终不请求焦点。若当前选中项已被移除，前端会选择仍然存在的页面。

分组成员顺序与序列步骤顺序独立。每个步骤有自己的 `stepId`。未绑定的草稿有 `draft=true` 且 `tabId` 为空，可用 `set_web_fuzzer_sequence` 保留其 ID 并绑定同组标签。新建的已绑定步骤默认开启两个继承开关，MCP 新建的草稿默认关闭。沿用已有 `stepId` 时，省略开关会保留已保存的值。界面自动显示的占位行不落库。

## 执行、定位与任务历史（6 个）

| 工具 | Interactive | Headless |
| --- | --- | --- |
| `http_fuzzer` | 独立 HTTP 操作，返回逐条响应，无需编辑器，不修改标签 | 相同 |
| `focus_web_fuzzer_sequence` | 需要 `expectedRevision`，选择指定步骤，默认选择首步。界面确认选中后返回 `uiSync=synced`，未确认返回 `SEQUENCE_FOCUS_FAILED`。定位本身不改版本 | `INTERACTIVE_MODE_REQUIRED` |
| `execute_web_fuzzer_tab` | 激活 Yakit 标签，使用编辑器当前配置执行，界面显示响应。跳过快照交接和版本校验，超时后界面任务可能继续 | 引擎执行已保存的标签快照，返回任务 ID 和统计，不请求焦点 |
| `execute_web_fuzzer_sequence` | 编辑器同步并确认快照后，由引擎执行已保存的序列，不切换视图 | 引擎执行已保存的序列，共享编辑器时先同步，不请求焦点 |
| `query_web_fuzzer_execution_result` | 按当前项目的 `taskId` 分页读取已保存的响应摘要，不含响应体，不重发请求，不切换焦点 | 相同 |
| `get_web_fuzzer_response` | 按 `taskId` 和 `responseId` 读取实际提取值、匹配结果及分页报文，不重发请求 | 相同 |

## 如何判断调用结果

### 工作区和焦点

- `expectedRevision` 取自最近一次工作区读取或成功写入返回的 `workspaceRevision`。标签、分组和序列共用一个版本。独立 Headless 传入时仍会校验，省略时无法判断两次调用之间的变更。
- `WORKSPACE_CHANGED` 表示版本缺失或不匹配，当前操作被拒绝。重新读取快照并核对变更后再决定是否重试。`changedBy` 为 `user` 或 `mcp` 时只表示最近一次变更来源。
- `WORKSPACE_EDITOR_UNAVAILABLE` 表示操作所需的编辑器不可用。若同一引擎仍有要求编辑器在线的 Interactive 服务，编辑器断开时，Headless 写入也会在提交阶段被拒绝。
- 写入时先看 `persisted`。`persisted=true` 表示提交成功。`uiSync=synced` 表示编辑器已确认刷新。`uiSync=timeout` 或 `failed` 不会撤销提交，不能据此重复写入。
- 定位序列需要编辑器确认选中的 `groupId` 和 `stepId`。仅确认工作区版本仍会返回 `SEQUENCE_FOCUS_FAILED`。

### 标签和序列执行

- Interactive 单标签由 Yakit 执行，读取当前编辑器配置，返回 `executionId`、`taskId` 和统计。超时只结束 MCP 等待，界面任务可能继续。
- Headless 单标签和两种模式的序列都由引擎执行。引擎只使用已保存的配置，编辑器中未持久化的设置不会进入快照。有编辑器时先同步，确认后释放编辑锁，再开始执行。若返回 `WORKSPACE_SYNC_FAILED` 和 `executed=false`，执行尚未开始。
- 序列按步骤设置继承 Cookie 和提取变量。未绑定的草稿或无效的标签引用会让整个调用在执行前失败。每次执行有独立的 `executionId`，同一标签重复出现时按 `stepId` 区分。
- 引擎在执行开始时确定所属项目。执行中切换项目，后续步骤、任务、响应和 HTTP 历史仍写入原项目。MCP 发现切换后会返回 `projectChanged=true`。不同项目可能有相同的 `taskId`，查询历史前应先切回原项目。
- 引擎最多返回 10 条响应摘要，不向 Yakit 响应表实时推送结果。可按各个 `taskId` 调用 `query_web_fuzzer_execution_result` 查询当前项目中已完成任务的摘要。
- `timeoutSeconds` 默认为 60 秒，范围为 1 到 300 秒。引擎在取得快照后开始计时，整段序列共用一个期限。超时会取消引擎流，单独发送 MCP 的 `notifications/cancelled` 通知不会停止执行。已发出的请求可能已生效，失败时的任务 ID 和统计可能不完整。

### 翻阅任务历史

`query_web_fuzzer_execution_result` 按响应 ID 升序返回摘要。每页默认 10 条，`limit` 范围为 1 到 100。保持项目和任务不变，把 `nextAfterResponseId` 传入下一次调用的 `afterResponseId`。没有该字段表示已经读完。`returnedResponses` 是当前页的记录数，任务级计数可能与可查的记录数不同。`storedBytes` 是存储内容的字节数，摘要不含原始报文、变量值或匹配器结果。

### 判断序列是否完整执行

两种模式都按保存顺序返回 `steps`。每步的 `status` 表示结果，`reason` 说明失败或跳过的原因。一个步骤可能产生多个任务，`taskIds` 仅供查询历史。判断所有步骤是否执行成功时，应同时检查 `ok=true` 和 `operation=completed`。

| 步骤状态 | 判定依据 | 对整段序列的影响 |
| --- | --- | --- |
| `completed` | 步骤执行完成，未发现失败 | 所有步骤都完成时返回 `completed` |
| `skipped` | 引擎确认上游正常结束且没有可传递的输出，例如全部响应被过滤 | 无其他错误时返回 `completed_with_skips` 和 `ok=true` |
| `failed` | 步骤报错、响应失败或任务失败。任一分支失败都会保留失败状态 | 返回 `failed` 和 `ok=false` |
| `not_executed` | 上游失败后未到达该步，或没有执行证据且引擎未确认正常跳过 | 没有明确错误时返回 `incomplete` 和 `ok=false`，已有失败时保留 `failed` |

例如两步序列只收到第一步的成功响应，随后流正常结束。若第二步没有任务、响应或状态确认，MCP 会返回 `incomplete`，第二步为 `not_executed`。失败、结果不完整和取消都会设置 MCP 的 `isError=true`，保留已知步骤结果。执行超时或上下文取消时，顶层 `operation=cancelled` 优先。

MCP 会在 gRPC 请求中启用 `ReportStepStatus`。引擎等待所有分支结束后发送每步的最终状态。这些消息不计入响应数，未启用此选项的客户端仍只接收 HTTP 响应。

## 实现和验证

- [工具清单与模式绑定](web_fuzzer_tools.go)、[工具描述与焦点参数](web_fuzzer_mode.go)、[工具集指南注册](server_config_resource.go)、[Web Fuzzer 指南正文](web_fuzzer_instructions.go)
- [通用参数](web_fuzzer_tool_options.go)、[工作区查询](web_fuzzer_read_tools.go)、[工作区编辑](web_fuzzer_edit_tools.go)、[序列](web_fuzzer_sequence_tools.go)、[执行与历史](web_fuzzer_execution_tools.go)
- [工作区状态](web_fuzzer_state.go)、[存储](web_fuzzer_storage.go)、[写入与同步](web_fuzzer_handoff.go)、[序列模型](web_fuzzer_sequence_model.go)
- [执行入口](web_fuzzer_execution.go)、[引擎执行](web_fuzzer_engine.go)、[结果汇总与任务查询](web_fuzzer_result.go)
- [gRPC 启动](../yakgrpc/grpc_mcp.go)、[CLI 启动](command.go)
- [MCP 协议测试](web_fuzzer_tool_documentation_test.go)、[工作区交接测试](web_fuzzer_handoff_test.go)、[CLI 测试](command_stdio_integration_test.go)
- [序列状态测试](web_fuzzer_sequence_result_test.go)、[切换项目测试](web_fuzzer_project_test.go)

## 配置与结果详情

`create_web_fuzzer_tabs`、`create_web_fuzzer_group.initialTabs` 和 `update_web_fuzzer_tab` 均支持 `params`、`extractors`、`matchers`。数组省略时保留，空数组清空；匹配器使用前端的分组结构（`SubMatchers`、`SubMatcherCondition`、`filterMode`）。`get_web_fuzzer_tab` 的 `includeParams`、`includeExtractors`、`includeMatchers` 可按需读取完整定义。

`settings` 部分更新高级配置，字段和单位与前端一致，包括单请求超时、重试、重定向、重复次数、Fuzztag 模式、DNS、连接选项及 GET/POST/Header/Cookie 参数替换。`includeSettings=true` 返回已保存的覆盖值；缺失字段沿用编辑器、引擎或 Profile 默认值。热加载代码与开关独立：`hotPatchCode` 保存代码，`settings.disableHotPatch=false` 启用，`true` 关闭。

前端回写和重新加载会保留这些设置，包括显式恢复默认值。仅补齐默认值不会使工作区版本变化；实际配置变更仍会触发版本校验。上传的批量目标文件 `batchTarget` 不属于持久化配置。

`query_web_fuzzer_execution_result` 保持轻量分页列表。通过返回的 `responseId` 和对应 `taskId` 调用 `get_web_fuzzer_response`，获取实际提取值、匹配标记、失败标记及报文。`packet` 选择 `request`、`response` 或 `none`；报文按字节分页，单页默认 16 KiB、上限 64 KiB，使用 `nextOffset` 继续读取。二进制块返回 Base64。大响应从引擎记录的分片文件按页读取，记录或文件缺失时报错，不重发请求。
