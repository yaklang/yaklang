# Web Fuzzer MCP 的两种模式

`web_fuzzer` 在两种模式下都注册 27 个工具。Headless 可用其中 26 个。`focus_web_fuzzer_sequence` 需要 Interactive 与在线编辑器。选择工具集时兼容旧名称 `http_fuzzer`。按工具名称调用 `http_fuzzer` 时，只涉及独立 HTTP 工具。

模式属于每个 MCP 服务实例。CLI 和直接构造的默认服务使用 Headless。gRPC 启动时优先采用显式 `mode`，旧客户端省略此字段时，启动时有编辑器连接就选 Interactive，否则选 Headless。编辑器后来连接或断开不会改变实例的模式。同一引擎可以同时提供这两种服务。

## 逐工具行为

两种模式都从项目读取已保存的工作区快照。读取不触发前端回写、编辑锁或焦点切换，因此可能看不到尚未保存的输入。工作区读取会返回 `workspaceRevision`，历史查询走单独的任务记录。

| 工具 | Interactive | Headless |
| --- | --- | --- |
| `get_web_fuzzer_workspace` | 读取根节点和可选的组内标签 | 相同 |
| `list_web_fuzzer_tabs` | 分页读取标签，可按范围过滤 | 相同 |
| `get_web_fuzzer_tab` | 读取单个标签和配置 | 相同 |
| `list_web_fuzzer_groups` | 分页读取分组和颜色概览 | 相同 |
| `get_web_fuzzer_group` | 读取单个分组和成员数 | 相同 |
| `list_web_fuzzer_sequences` | 列出保存了非空序列的分组 | 相同 |
| `get_web_fuzzer_sequence` | 按保存顺序读取步骤，保留同一标签的多次出现 | 相同 |

以下 15 个工具只修改工作区，不发送 HTTP 请求。Interactive 要求编辑器在线并提供 `expectedRevision`。Headless 使用下文的共享编辑器规则，始终不请求焦点。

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
| `set_web_fuzzer_sequence` | 设置完整有序步骤和继承配置，可重复引用同组标签 | 无 `openFlag` | 无 `openFlag` |
| `create_web_fuzzer_sequence_draft` | 在已有分组新建首个具名空白步骤，已有序列时拒绝覆盖 | 无 `openFlag` | 无 `openFlag` |
| `add_web_fuzzer_sequence_draft_step` | 追加一个具名空白步骤 | 无 `openFlag` | 无 `openFlag` |
| `move_web_fuzzer_sequence_draft_step` | 移动未绑定的草稿，省略 `beforeStepId` 时移至末尾 | 无 `openFlag` | 无 `openFlag` |
| `remove_web_fuzzer_sequence_step` | 确认后仅移除指定步骤，最后一步移除后序列清空 | 无 `openFlag` | 无 `openFlag` |
| `rename_web_fuzzer_sequence_step` | 按 `stepId` 改步骤显示名，保留标签和顺序 | 无 `openFlag` | 无 `openFlag` |
| `clear_web_fuzzer_sequence` | 确认后清空指定组的步骤和设置，保留分组、标签及历史 | 无 `openFlag` | 无 `openFlag` |

`openFlag` 只控制是否请求焦点。关闭聚焦仍会同步已连接的编辑器。若当前选中项已被移除，前端会选择仍然存在的页面。分组成员顺序与序列步骤顺序独立。草稿只保存显示名称，`draft=true` 且 `tabId` 为空。系统自动显示的占位行不落库。草稿工具不能绑定请求、改变已绑定步骤的相对顺序或执行序列。

| 工具 | Interactive | Headless |
| --- | --- | --- |
| `http_fuzzer` | 独立 HTTP 操作，返回逐条响应，无需编辑器，不修改标签 | 相同 |
| `focus_web_fuzzer_sequence` | 需要 `expectedRevision`，选择指定步骤，默认选择首步。界面确认选中后返回 `uiSync=synced`，未确认返回 `SEQUENCE_FOCUS_FAILED`。定位本身不改版本 | `INTERACTIVE_MODE_REQUIRED` |
| `execute_web_fuzzer_tab` | 激活在线编辑器中的标签并执行，等待超时后前端任务可能继续 | 捕获保存配置后由引擎执行，超时或 MCP 取消会取消引擎流，返回已有任务标识 |
| `execute_web_fuzzer_sequence` | 同步在线编辑器并校验版本后捕获序列，由引擎执行，返回各步骤任务 ID | 无编辑器时直接执行保存序列，有编辑器时先同步并校验版本 |
| `query_web_fuzzer_execution_result` | 读取已完成任务的响应摘要，不含响应体，无需编辑器，不改变焦点 | 相同 |

## 写入、冲突与界面同步

| 场景 | 版本要求 | 保存和同步 |
| --- | --- | --- |
| Interactive | 必填 | 编辑器锁定编辑并回写待保存内容，后端校验版本并提交，编辑器重新读取快照后解锁 |
| Headless 独立运行 | 可省略，传入时仍校验 | 直接保存到当前项目，返回 `uiSync=not_attached` |
| Headless 共享已连接的编辑器 | 运行时必填 | 同样经过编辑锁、回写、版本校验和刷新，且不会请求焦点 |
| 同一引擎有需要编辑器的 Interactive 服务，编辑器断开 | 不能绕过编辑器直接写入 | 写入被拒绝，返回 `WORKSPACE_EDITOR_UNAVAILABLE` |

- `expectedRevision` 取自最近一次工作区读取或成功写入返回的 `workspaceRevision`。标签、分组和序列共用一个版本。独立 Headless 省略版本时，无法判断两次调用之间是否发生了变更。
- `WORKSPACE_CHANGED` 表示本次编辑未提交。读取最新状态，核对 `changedBy` 和变更内容后，再决定是否重试。`user` 与 `mcp` 表示最近一次变更来源。
- `persisted=true` 表示提交成功。`uiSync=synced` 表示编辑器已确认刷新。`timeout` 或 `failed` 只表示没有收到成功确认，不能据此重复提交。
- Headless 标签执行以及两种模式的序列执行共用快照交接协议。Interactive 序列执行必填 `expectedRevision`，Headless 无编辑器时可省略。有编辑器时必须传版本。执行阶段已释放界面编辑锁，使用捕获的配置。
- 每次执行生成独立 `executionId`。序列按 `stepId` 返回 `taskIds`，同一标签多次出现和上游多个响应各自保留历史。Cookie 与提取变量按步骤继承，空白草稿或错误引用会在发包前拒绝整个调用。
- 引擎执行返回最多 10 条响应摘要。通过 `query_web_fuzzer_execution_result` 读取每个任务的持久化结果。引擎执行不会向前端响应表推送实时结果，可以从历史查看。
- 引擎执行的 `timeoutSeconds` 控制整个执行期限，MCP 取消也会关闭引擎流。已发出的请求可能已生效，失败返回中保留已有任务 ID。取消后的统计可能只包含收到的部分响应。

## 实现和验证

- [模式说明与焦点参数](web_fuzzer_mode.go)、[工具注册](web_fuzzer_tools.go)
- [工作区写入和同步](web_fuzzer_handoff.go)、[gRPC 启动](../yakgrpc/grpc_mcp.go)、[CLI 启动](command.go)
- [MCP 协议测试](web_fuzzer_tool_documentation_test.go)、[工作区交接测试](web_fuzzer_handoff_test.go)、[CLI 测试](command_stdio_integration_test.go)
