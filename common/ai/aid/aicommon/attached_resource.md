# Attached Resource

Attached Resource 用于把前端或上层任务传入的附加材料转成 ReAct loop 可消费的结构化数据。它分为两层：

- `AttachedResource`：传输壳，只包含 `Type`、`Key`、`Value`。
- `AttachedResourceData`：按 `Type` 反序列化后的结构化资源，负责渲染、可选的 loop 绑定，以及后续被具体 focus loop 消费。

## 文件分工

- `attached_resource.go`：资源 type/key 常量、`AttachedResource` 传输壳。
- `attached_resource_data.go`：`AttachedResourceData` 接口、factory 注册表、统一解析入口。
- `attached_resource_format.go`：跨资源共享的格式化 helper。
- `attached_resource_builtin.go`：轻量内置资源实现，包括 `default`、`file/file_path`、`knowledge_base`。
- `attached_resource_http_flow.go`：`http_flow_id` 资源实现。
- `attached_resource_risk.go`：`risk` 资源实现，承载当前任务可操作的 Risk ID 集合。
- `attached_resource_http_fuzz_request.go`：`http_fuzz_request` 资源实现。
- `attached_resource_selected.go`：`selected` 资源实现。
- `attached_resource_code.go`：`code` 资源实现（可写入的脚本交付目标，与 `file` 参考附加分离）。

新增资源实现按 `attached_resource_xxx.go` 命名，和资源 type 保持可读对应。

## 核心接口

```go
type AttachedResourceData interface {
    ToAttachData(loop ReActLoopIF) string
    Type() string
    BindLoopData(loop ReActLoopIF) error
    Unmarshal(resource *AttachedResource) error
}
```

- `Unmarshal(resource)`：从完整 `AttachedResource` 中同时读取 `Type`、`Key`、`Value`，把传输资源转成结构化字段。只做资源本身解析，不写 loop 状态。
- `Type()`：返回规范 type，作为 timeline 聚合 key 的来源。
- `ToAttachData(loop)`：把结构化资源渲染成给模型看的 Markdown 文本。
- `BindLoopData(loop)`：可选的通用绑定逻辑。只有资源本身天然需要写入通用 loop 状态时才使用。

## 执行流程

1. 前端通过 `AttachedResourceInfo` 传入 `Type/Key/Value`。
2. `re-act_free_input.go` 转成 `aicommon.AttachedResource` 并放入 task。
3. loop 初始化时调用 `reactloops.RunAttachedExtraResourcesInit(...)`。
4. `RunAttachedExtraResourcesInit` 对每个资源调用 `ParseAttachedResourceData`。
5. `ParseAttachedResourceData` 根据 `Type` 查 factory，构造结构体并调用 `Unmarshal`。
6. 通用入口依次调用 `BindLoopData`、`ToAttachData`。
7. 渲染结果按 `resource.Type()` 聚合，写入 timeline：`attached_<type>`。
8. `file` 资源在聚合阶段会额外交给 loop 注册的 file handler。图片等非文本文件可以由 handler 解析，例如写入 `attached_image_vision`。
9. `RunAttachedExtraResourcesInit` 返回已解析的 `[]AttachedResourceData`，具体 focus loop 可以按需做二次转移。

注意：资源结构应保持通用。比如 `http_fuzz_request` 是通用的 HTTP 请求包资源，不是 httpfuzz 专用类型；httpfuzz 只是额外把它转移成 `fuzz_request`、`original_request` 等本 loop 需要的字段。

## 内置兜底与特殊内置类型

- `default`：当 `Type` 没有命中任何注册 factory 时，解析为 `DefaultAttachedResourceData`。它保留原始 `Type/Key/Value`，并把 raw value 渲染为普通附加上下文。
- `file`：`Type=file` 解析为 `AttachedFileResourceData`，并识别 `Kind`。`file_path`、`filepath`、`file-path` 只是兼容别名，也会解析为同一结构。
  - **语义：只读参考附加（`@mention` / 拖入文件）**，各 loop 通用；不应作为可覆写交付目标。
  - 接收用户输入时，每个有效路径只向前端发一次 pin 事件：普通文件发 `filesystem_pin_filename`，目录发 `filesystem_pin_directory`。同一条消息内的重复路径合并；后续消息再次显式附加会重新通知。
  - `text`：`ToAttachData` 直接读取前 1024 字节作为内容预览。
  - `directory`：`ToAttachData` 调用 `filesys.Glance` 生成目录树，并裁剪到 1024 字节。
  - `image` / `binary`：`ToAttachData` 只输出文件元信息，不 dump 内容；通用入口会把 file resources 交给 loop 注册的 file handler 进一步解析。
- `code`：`Type=code` 解析为 `AttachedCodeResourceData`。`Key=file_path` 表示可写入的脚本交付目标（Yak Runner 当前打开的 `.yak`）。
  - **语义：可写交付槽位**，与 `Type=file` 参考附加严格分离。
  - `ToAttachData` 返回空，避免混入 `attached_file`；由 `write_yaklang_code` 写入 `yaklang_editor_context` 并走 `yaklang_code_change`。
  - 旧客户端若仍把打开的 `.yak` 放在 `Type=file Key=file_path`，后端仅在无 `Type=code` 时做兼容回退。
- `knowledge_base`：解析为 `AttachedKnowledgeBaseResourceData`，但 `ToAttachData` 返回空，不 dump 内容。default loop 只根据返回的资源列表判断是否需要启动 knowledge enhance loop，具体查询仍由 knowledge enhance 内部处理。
- `risk`：`Type=risk, Key=ids, Value=[1,2,3]` 解析为 `AttachedRiskResourceData`。Value 必须是正整数 JSON 数组；多个 risk 资源会由消费方按并集处理。资源只保存 ID，完整 Risk 记录始终从当前项目库读取。`ToAttachData` 只渲染数量和用途，80 个以内附带 ID 预览；查询和处置工具通过任务作用域直接使用完整 ID 集合，不把大列表灌入 prompt。

## 新增资源步骤

1. 在 `attached_resource.go` 增加规范 type 常量。

```go
const AttachedResourceTypeExample = "example"
```

2. 新建 `attached_resource_example.go`。

```go
func init() {
    RegisterAttachedResourceDataFactory(
        AttachedResourceTypeExample,
        func() AttachedResourceData { return &AttachedExampleResourceData{} },
        "example_alias",
    )
}

type AttachedExampleResourceData struct {
    Raw string
}

func (d *AttachedExampleResourceData) Type() string {
    return AttachedResourceTypeExample
}

func (d *AttachedExampleResourceData) Unmarshal(resource *AttachedResource) error {
    d.Raw = strings.TrimSpace(resource.Value)
    if d.Raw == "" {
        return utils.Error("example resource is empty")
    }
    return nil
}

func (d *AttachedExampleResourceData) BindLoopData(loop ReActLoopIF) error {
    return nil
}

func (d *AttachedExampleResourceData) ToAttachData(loop ReActLoopIF) string {
    return "## Attached Example\n\n" + d.Raw
}
```

3. 如果内容可能很大，使用 `inlineOrSpillAttachedText` 做 inline preview 和临时文件落盘。
4. 如果某个 focus loop 需要把该资源转移成自己的字段，不要覆盖全局 factory；在该 loop 初始化中消费 `RunAttachedExtraResourcesInit` 返回的 `[]AttachedResourceData` 并做类型断言处理。
5. 补测试：
   - type/alias 能通过 `ParseAttachedResourceData` 解析到正确结构。
   - `Unmarshal` 覆盖合法/非法 payload。
   - `ToAttachData` 输出包含足够的内容指示。
   - focus loop 的字段转移逻辑单独测试。

## 设计约束

- `AttachedResource` 只做传输，不承载业务解析逻辑。
- `AttachedResourceData` 实现放在 `aicommon`，除非只是某个 loop 的字段转移逻辑。
- 不在通用资源 registry 中注册 focus-loop 专用结构，避免同一个资源 type 在不同 loop 中语义漂移。
- `Type` 是稳定协议字段，新增或改名需要考虑前端和历史 payload。
- `BindLoopData` 应保持轻量、可失败可记录；复杂 loop 状态迁移优先放到对应 loop 包。

## Literal file content

`Type=file, Key=file_content` is parsed as `AttachedFileContentResourceData`,
not as a filesystem path. Small inputs remain inline. Inputs above the existing
8 KiB text budget keep a UTF-8-safe preview and save the exact original bytes
to an AI-space file, referenced for on-demand reading. Write failures are
reported instead of advertising an incomplete file.

`FileContentContextProvider` uses the same renderer and retains its result across
prompt refreshes and inherited task contexts. The existing task-scoped provider
and structured loop timeline remain separate consumers; both use bounded
previews instead of injecting the full large input. Files remain available under
the existing AI-space lifecycle so inherited contexts can still read them after
the parent task returns.

This handles bytes delivered to the engine. It does not change Scan Node's
ordinary-session attachment download cap or the separate read-only workspace
used for Professional Task log attachments.

## Session snapshot attachment statistics

`session_snapshot.attached_resources` reports the resources the user attached to
the session. Files and knowledge bases are derived from the already parsed
`AttachedResourceData` of the running task (the same records rendered into
`attached_<type>` timeline entries); browsers come from the runtime browser
attachment state. An attachment that failed to parse never appears in the
statistics.

```json
{
  "attached_resources": {
    "browsers": [{"device_id": "...", "name": "Chrome", "browser_ref": "br_..."}],
    "files": [{"path": "/tmp/a.txt", "kind": "text", "size": 128}],
    "knowledge_bases": [{"name": "kb-a", "selection": "name"}]
  }
}
```

- `browsers` are browser-bridge devices linked by the user, read only from the
  runtime attachment state (`aireact` `BrowserAttachmentProvider`). The parsed
  `Type=browser` records feed that state, so they are not counted a second time.
  Agent-started Rod browsers stay in `background_processes`.
- `files` are `Type=file` path/directory references. Literal `file_content`
  payloads and writable `Type=code` delivery slots are excluded because they are
  not filesystem references.
- `knowledge_bases` records the attached preference: `selection` is `name`
  (`name` set), `all`, or `auto` (extra instructions kept in `note`).

Each task projection stores the attachments consumed by that task. The session
projection merges every task projection (including retried attempts) and drops
duplicates, so a file pinned in an earlier round remains visible for the whole
session even after its task is pruned. Mounting in `session_snapshot.go`
(`SessionSnapshot`, `SessionSnapshotTaskProjection`) also means the payload is
normalized to non-nil empty lists on every emit.
