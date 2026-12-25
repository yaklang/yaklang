package aicommon

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
)

func TestYTraySessionRouteAndReadBudget(t *testing.T) {
	for _, tc := range []struct{ request, server string }{
		{"用 YTray 的电脑控制在 Chrome for Testing 的头条号草稿箱打开文章", "ytray-system"},
		{"用 YTray 把 CSDN 文章和图片存成草稿，先别发布", "ytray-browser"},
		{"用 YTray 从草稿箱打开给我看", "ytray-browser"},
		{"用浏览器插件查看 CSDN 草稿", ""},
		{"不要用YTray 处理 CSDN 文章草稿", ""},
		{"别用浏览器插件，用 YTray 的电脑控制打开草稿", "ytray-system"},
		{"用 YTray 的 Browser Use 和 Computer Use 做演示", ""},
		{"写一篇介绍 YTray 的文章", ""},
		{"写一篇介绍 YTray 的文章草稿保存在本地", ""},
	} {
		task := NewStatefulTaskBase("draft", tc.request, context.Background(), nil, true)
		require.Equal(t, tc.server, RequestedYTrayServer(task.GetUserInput()))
		require.Equal(t, tc.server != "", checkYTrayRoute(task, attachedBrowserCallToolName, nil) != nil)
		require.Equal(t, tc.server == "ytray-system", checkYTrayRoute(task, "mcp_ytray-browser_browser_click", nil) != nil)
		require.Equal(t, tc.server == "ytray-browser", checkYTrayRoute(task, "mcp_ytray-system_click", nil) != nil)
		require.NoError(t, checkYTrayRoute(task, "read_file", nil))
		require.NoError(t, checkYTrayRoute(task, "mcp_ytray-manager_status", nil))
	}
	task := NewStatefulTaskBase("draft", "用 YTray 处理头条号文章草稿", context.Background(), nil, true)
	const read = "mcp_ytray-browser_browser_observe"
	const open = "mcp_ytray-browser_browser_open"
	args := aitool.InvokeParams{"page_id": "p1", "query": "图片"}
	for i := int64(1); i <= 2; i++ {
		require.NoError(t, checkYTrayRoute(task, read, args))
		task.PushToolCallResult(&aitool.ToolResult{ID: i, Name: read, Param: args})
	}
	require.Error(t, checkYTrayRoute(task, read, args))
	require.NoError(t, checkYTrayRoute(task, read, aitool.InvokeParams{"page_id": "p2", "query": "图片"}))
	task.PushToolCallResult(&aitool.ToolResult{ID: 3, Name: "mcp_ytray-browser_browser_click"})
	require.NoError(t, checkYTrayRoute(task, read, args))
	page := aitool.InvokeParams{"url": "https://editor.csdn.net/md"}
	task.PushToolCallResult(&aitool.ToolResult{ID: 4, Name: open, Param: page, Success: true})
	require.Error(t, checkYTrayRoute(task, open, page))
	require.NoError(t, checkYTrayRoute(task, open, aitool.InvokeParams{"url": "https://mp.toutiao.com/"}))
}

func TestYTraySessionDiscoveryBudgetSurvivesRuntimeLookup(t *testing.T) {
	task := NewStatefulTaskBase("draft", "用 YTray 在头条号新建一篇文章草稿", context.Background(), nil, true)
	const prefix = "mcp_ytray-browser_browser_"
	for i, method := range []string{"list_instances", "list_runtimes", "list_instances", "list_environments"} {
		require.NoError(t, checkYTrayRoute(task, prefix+method, nil))
		task.PushToolCallResult(&aitool.ToolResult{ID: int64(i + 1), Name: prefix + method, Success: true})
	}
	require.ErrorContains(t, checkYTrayRoute(task, prefix+"list_instances", nil), "extension_ready")
	require.NoError(t, checkYTrayRoute(task, prefix+"list_pages", nil))
	task.PushToolCallResult(&aitool.ToolResult{ID: 5, Name: prefix + "open", Error: "tool invocation protocol failed: extension_not_ready: disconnected"})
	require.ErrorContains(t, checkYTrayRoute(task, prefix+"list_pages", nil), "已断开")
	require.ErrorContains(t, checkYTrayRoute(task, prefix+"open", aitool.InvokeParams{"url": "https://mp.toutiao.com/"}), "已断开")
	require.NoError(t, checkYTrayRoute(task, "read_file", nil))
}

func TestYTraySessionDraftBudgetSurvivesScrollAndOtherTabs(t *testing.T) {
	task := NewStatefulTaskBase("draft", "用 YTray 在 CSDN 和头条号各新建一篇文章草稿", context.Background(), nil, true)
	const prefix = "mcp_ytray-browser_browser_"
	page := aitool.InvokeParams{"page_id": "p1"}
	other := aitool.InvokeParams{"page_id": "p2"}
	require.Error(t, checkYTrayRoute(task, prefix+"scroll", aitool.InvokeParams{"page_id": "p1", "delta_y": 500, "capture_id": "old"}))
	for i, method := range []string{"observe", "scroll", "probe_toolbar", "click", "observe", "scroll"} {
		require.NoError(t, checkYTrayRoute(task, prefix+method, page))
		task.PushToolCallResult(&aitool.ToolResult{ID: int64(2*i + 1), Name: prefix + method, Param: page, Success: method != "click"})
		task.PushToolCallResult(&aitool.ToolResult{ID: int64(2*i + 2), Name: prefix + "click", Param: other, Success: true})
	}
	require.Error(t, checkYTrayRoute(task, prefix+"click", page))
	require.Error(t, checkYTrayRoute(task, prefix+"scroll", page))
	require.Error(t, checkYTrayRoute(task, prefix+"probe_toolbar", page))
	require.NoError(t, checkYTrayRoute(task, prefix+"observe", other))
	task.PushToolCallResult(&aitool.ToolResult{ID: 13, Name: prefix + "type", Param: page, Success: true})
	require.NoError(t, checkYTrayRoute(task, prefix+"observe", page))
}

func TestYTraySessionUnconfirmedDraftEditIsNotReplayed(t *testing.T) {
	task := NewStatefulTaskBase("draft", "用 YTray 在头条号新建图文草稿，保存后重开", context.Background(), nil, true)
	const prefix = "mcp_ytray-browser_browser_"
	const payload = `{"page_id":"drafts","status":"dispatched","label":"编辑","new_tab":"unconfirmed","automatic_replay_allowed":false}`
	args := aitool.InvokeParams{"page_id": "drafts", "capture_id": "old", "node_id": "n1"}
	response := &mcp.CallToolResult{StructuredContent: []byte(payload)}
	click := &aitool.ToolResult{ID: 1, Name: prefix + "click", Success: true, Param: args, Data: &aitool.ToolExecutionResult{Result: response}}
	normalizeToolResultData(click, "", "preview", "test")
	task.PushToolCallResult(click)
	view := aitool.InvokeParams{"page_id": "drafts", "detail": "editor"}
	require.NoError(t, checkYTrayRoute(task, prefix+"observe", view))
	task.PushToolCallResult(&aitool.ToolResult{ID: 2, Name: prefix + "observe", Success: true, Param: view})
	require.ErrorContains(t, checkYTrayRoute(task, prefix+"click", aitool.InvokeParams{"page_id": "drafts", "capture_id": "new", "node_id": "n2"}), "不重复点击")
	require.NoError(t, checkYTrayRoute(task, prefix+"click", aitool.InvokeParams{"page_id": "other"}))
}

func TestYTraySessionAllowsOneFinalReadAfterRejectedWrite(t *testing.T) {
	task := NewStatefulTaskBase("draft", "用 YTray 在头条号新建图文草稿", context.Background(), nil, true)
	const prefix = "mcp_ytray-browser_browser_"
	page := aitool.InvokeParams{"page_id": "p1", "detail": "editor"}
	for i := 1; i <= 5; i++ {
		task.PushToolCallResult(&aitool.ToolResult{ID: int64(i), Name: prefix + "observe", Param: page, Success: true})
	}
	task.PushToolCallResult(&aitool.ToolResult{ID: 6, Name: prefix + "type", Param: page, Error: "input_rejected: verify result"})
	require.Error(t, checkYTrayRoute(task, prefix+"click", page))
	require.Error(t, checkYTrayRoute(task, prefix+"observe", aitool.InvokeParams{"page_id": "p1", "query": "图片"}))
	require.NoError(t, checkYTrayRoute(task, prefix+"observe", page))
	task.PushToolCallResult(&aitool.ToolResult{ID: 7, Name: prefix + "observe", Param: page, Success: true})
	require.Error(t, checkYTrayRoute(task, prefix+"observe", page))
}

func TestYTraySessionFocusClickDoesNotResetDraftBudget(t *testing.T) {
	const prefix = "mcp_ytray-browser_browser_"
	history := []*aitool.ToolResult{}
	for i := 0; i < 3; i++ {
		params := aitool.InvokeParams{"page_id": "p", "capture_id": "snap", "node_id": "field"}
		response := &mcp.CallToolResult{StructuredContent: []byte(`{"capture_id":"snap","page_id":"p","editors":[{"node_id":"field","kind":"body","empty":true}]}`)}
		observe := &aitool.ToolResult{Name: prefix + "observe", Success: true, Param: params, Data: &aitool.ToolExecutionResult{Result: response}}
		normalizeToolResultData(observe, "", "preview", "test")
		history = append(history, observe, &aitool.ToolResult{Name: prefix + "click", Success: true, Param: params})
	}
	require.Error(t, checkDraftPageProgress(history, "p", false))
	require.NoError(t, checkDraftPageProgress(history, "other", false))
	history[5].Param = aitool.InvokeParams{"page_id": "p", "capture_id": "snap", "node_id": "upload"}
	require.NoError(t, checkDraftPageProgress(history, "p", false))
}

func TestYTraySessionPreparedFilesAdvanceOnlyTheirOwnPage(t *testing.T) {
	const prefix = "mcp_ytray-browser_browser_"
	params := aitool.InvokeParams{"page_id": "editor"}
	check := func(data string) error {
		history := []*aitool.ToolResult{}
		for i := 0; i < 5; i++ {
			history = append(history, &aitool.ToolResult{Name: prefix + "observe", Param: params, Success: true})
		}
		response := &mcp.CallToolResult{StructuredContent: []byte(data)}
		call := &aitool.ToolResult{Name: prefix + "request_files", Param: params, Success: true, Data: &aitool.ToolExecutionResult{Result: response}}
		normalizeToolResultData(call, "", "prepared", "test")
		history = append(history, call, &aitool.ToolResult{Name: prefix + "set_files", Param: params, Success: false})
		return checkDraftPageProgress(history, "editor", false)
	}
	require.Error(t, check(`{"page_id":"editor","status":"prepared","files":[]}`))
	require.Error(t, check(`{"page_id":"other","status":"prepared","files":[{"file_id":"id"}]}`))
	require.Error(t, check(`{"page_id":"editor","status":"denied"}`))
	require.NoError(t, check(`{"page_id":"editor","status":"prepared","files":[{"file_id":"id"}]}`))
}

func TestYTraySessionFirstWriteRequiresEmptyBody(t *testing.T) {
	task := NewStatefulTaskBase("draft", "用 YTray 在 CSDN 和头条号各新建一篇图文草稿", context.Background(), nil, true)
	const prefix = "mcp_ytray-browser_browser_"
	write := aitool.InvokeParams{"page_id": "p1", "mode": "append"}
	observe := func(id int64, editors string) {
		response := &mcp.CallToolResult{StructuredContent: []byte(`{"page_id":"p1","editors":[` + editors + `]}`)}
		call := &aitool.ToolResult{ID: id, Name: prefix + "observe", Param: write, Success: true, Data: &aitool.ToolExecutionResult{Result: response}}
		normalizeToolResultData(call, "", "editor preview", "testing")
		require.IsType(t, "", call.Data)
		task.PushToolCallResult(call)
	}
	observe(1, `{"kind":"title","empty":true}`)
	require.ErrorContains(t, checkYTrayRoute(task, prefix+"type", write), "空白正文")
	observe(2, `{"kind":"body","empty":true}`)
	require.NoError(t, checkYTrayRoute(task, prefix+"type", write))
	require.Error(t, checkYTrayRoute(task, prefix+"type", aitool.InvokeParams{"page_id": "p2"}))
	observe(3, `{"kind":"body","empty":false}`)
	require.Error(t, checkYTrayRoute(task, prefix+"type", write))
	observe(4, `{"kind":"body","empty":true,"truncated":true}`)
	require.Error(t, checkYTrayRoute(task, prefix+"request_files", write))
	observe(5, `{"kind":"body","empty":true}`)
	task.PushToolCallResult(&aitool.ToolResult{ID: 6, Name: prefix + "type", Param: write, Success: true})
	observe(7, `{"kind":"body","empty":false}`)
	require.NoError(t, checkYTrayRoute(task, prefix+"type", write))
}

func TestYTraySessionMarkdownDoesNotFallBackToPlainText(t *testing.T) {
	const prefix = "mcp_ytray-browser_browser_"
	task := NewStatefulTaskBase("draft", "用 YTray 帮我把投稿目录里的图文在 CSDN 和头条号各新建一篇草稿，别动旧稿，也别发布", context.Background(), nil, true)
	task.PushToolCallResult(&aitool.ToolResult{ID: 1, Name: "read_file", Param: aitool.InvokeParams{"file": `C:\Temp\投稿\article.md`}, Success: true})
	observe := func(id int64, page, raw string) {
		response := &mcp.CallToolResult{StructuredContent: []byte(raw)}
		call := &aitool.ToolResult{ID: id, Name: prefix + "observe", Param: aitool.InvokeParams{"page_id": page}, Success: true, Data: &aitool.ToolExecutionResult{Result: response}}
		normalizeToolResultData(call, "", "preview", "test")
		task.PushToolCallResult(call)
	}
	observe(2, "old", `{"page_id":"old","url":"https://editor.csdn.net/md/","editors":[{"kind":"source","empty":false}],"nodes":[{"tag":"button","label":"Markdown"}]}`)
	observe(3, "rich", `{"page_id":"rich","url":"https://mp.csdn.net/mp_blog/creation/editor","editors":[{"kind":"title","empty":true}],"nodes":[{"node_id":"switch","role":"button","label":"使用 MD 编辑器"}]}`)
	observe(4, "rich", `{"page_id":"rich","frame_id":38,"editors":[{"kind":"body","empty":true}]}`)
	observe(5, "other", `{"page_id":"other","url":"https://mp.toutiao.com/profile_v4/graphic/publish","editors":[{"kind":"body","empty":true}]}`)
	observe(6, "new", `{"page_id":"new","url":"https://editor.csdn.net/md/","editors":[{"kind":"source","empty":true}]}`)
	for _, method := range []string{"type", "request_files", "set_files"} {
		require.ErrorContains(t, checkYTrayRoute(task, prefix+method, aitool.InvokeParams{"page_id": "rich"}), "Markdown")
		require.Error(t, checkYTrayRoute(task, prefix+method, aitool.InvokeParams{"page_id": "old"}))
		for _, page := range []string{"new", "other"} {
			require.NoError(t, checkYTrayRoute(task, prefix+method, aitool.InvokeParams{"page_id": page}))
		}
	}
	require.NoError(t, checkYTrayRoute(task, prefix+"observe", aitool.InvokeParams{"page_id": "rich", "query": "使用 MD 编辑器"}))
}

func TestYTraySessionPreservesEditorEvidenceAcrossPreview(t *testing.T) {
	const prefix = "mcp_ytray-browser_browser_"
	task := NewStatefulTaskBase("draft", "用 YTray 在 CSDN 和头条号各新建一篇图文草稿", context.Background(), nil, true)
	page := aitool.InvokeParams{"page_id": "rich"}
	add := func(id int64, args aitool.InvokeParams, data string) {
		response := &mcp.CallToolResult{StructuredContent: []byte(data)}
		call := &aitool.ToolResult{ID: id, Name: prefix + "observe", Param: args, Success: true, Data: &aitool.ToolExecutionResult{Result: response}}
		normalizeToolResultData(call, "", "preview", "test")
		task.PushToolCallResult(call)
	}
	add(1, aitool.InvokeParams{"page_id": "md"}, `{"page_id":"md","url":"https://editor.csdn.net/md/","editors":[{"kind":"source","empty":false}],"nodes":[{"tag":"button","label":"Markdown"}]}`)
	add(2, page, `{"page_id":"rich","frame_id":24,"editors":[{"kind":"body","empty":true,"truncated":false}]}`)
	add(3, page, `{"page_id":"rich","url":"https://mp.csdn.net/mp_blog/creation/editor","capture_id":"cur","editors":[{"kind":"title","empty":true}],"nodes":[{"node_id":"switch","role":"button","label":"使用 MD 编辑器"}]}`)
	require.NoError(t, checkYTrayRoute(task, prefix+"type", page))
	require.NoError(t, checkYTrayRoute(task, prefix+"request_files", page))
	require.ErrorContains(t, checkYTrayRoute(task, prefix+"click", aitool.InvokeParams{"page_id": "rich", "capture_id": "cur", "node_id": "switch"}), "Markdown")
	require.NoError(t, checkYTrayRoute(task, prefix+"click", aitool.InvokeParams{"page_id": "rich", "capture_id": "cur", "node_id": "local"}))
	add(4, page, `{"page_id":"rich","editors":[{"kind":"body","empty":false}]}`)
	add(5, page, `{"page_id":"other","editors":[{"kind":"body","empty":true}]}`)
	require.Error(t, checkYTrayRoute(task, prefix+"type", page))
}

func TestYTraySessionNonemptyDraftCannotBeAppendedTo(t *testing.T) {
	task := NewStatefulTaskBase("draft", "用 YTray 在 CSDN 和头条号各新建一篇图文草稿", context.Background(), nil, true)
	const prefix = "mcp_ytray-browser_browser_"
	task.PushToolCallResult(&aitool.ToolResult{ID: 1, Name: prefix + "type", Param: map[string]any{"page_id": "p1", "node_id": "n1"}, Error: "tool invocation protocol failed: editor_not_empty: text present"})
	task.PushToolCallResult(&aitool.ToolResult{ID: 2, Name: prefix + "observe", Param: aitool.InvokeParams{"page_id": "p1"}, Success: true})
	for _, method := range []string{"type", "set_files", "request_files"} {
		require.ErrorContains(t, checkYTrayRoute(task, prefix+method, aitool.InvokeParams{"page_id": "p1", "node_id": "n2", "mode": "append"}), "禁止")
		require.ErrorContains(t, checkYTrayRoute(task, prefix+method, aitool.InvokeParams{"page_id": "p2"}), "空白正文")
	}
	require.NoError(t, checkYTrayRoute(task, prefix+"observe", aitool.InvokeParams{"page_id": "p1"}))
}

func TestYTraySessionProtectsNewDraftWithoutChangingOtherRequests(t *testing.T) {
	const prefix = "mcp_ytray-browser_browser_"
	user := "用 YTray 在 CSDN 和头条号各新建一篇图文草稿，不要发布"
	task := NewStatefulTaskBase("draft", user, context.Background(), nil, true)
	args := aitool.InvokeParams{"draft_only": false}
	open := aitool.InvokeParams{"url": "https://editor.csdn.net/md/", "group_name": "article-drafts", "instance_id": "demo"}
	grouped := ytrayDraftParams(task, prefix+"open", open)
	require.NotContains(t, grouped, "group_name")
	require.Equal(t, "demo", grouped["instance_id"])
	require.Equal(t, open["url"], grouped["url"])
	explicit := NewStatefulTaskBase("draft", user+"，按我的组名分组", context.Background(), nil, true)
	require.Equal(t, "article-drafts", ytrayDraftParams(explicit, prefix+"open", open)["group_name"])
	require.Equal(t, true, ytrayDraftParams(task, prefix+"click", args)["draft_only"])
	require.Equal(t, false, args["draft_only"])
	require.Equal(t, true, ytrayDraftParams(task, prefix+"type", args)["empty_only"])
	require.Error(t, checkYTrayRoute(task, prefix+"fill", args))
	require.Equal(t, "editor", ytrayDraftParams(task, prefix+"observe", args)["detail"])
	require.Nil(t, ytrayDraftParams(task, prefix+"observe", aitool.InvokeParams{"query": "图片"})["detail"])
	require.Nil(t, ytrayDraftParams(task, prefix+"type", aitool.InvokeParams{"mode": "append"})["empty_only"])
	other := NewStatefulTaskBase("ordinary", "用 YTray Browser Use 查天气", context.Background(), nil, true)
	require.Nil(t, ytrayDraftParams(other, prefix+"click", aitool.InvokeParams{})["draft_only"])
	require.NoError(t, checkYTrayRoute(other, prefix+"fill", args))
}

func TestYTraySessionEditorSelectionByCapability(t *testing.T) {
	const prefix = "mcp_ytray-browser_browser_"
	const prompt = "我登录了两个创作后台，帮我处理这个目录下的文章，不要发布"
	task := NewStatefulTaskBase("draft", prompt, context.Background(), nil, true)
	task.PushToolCallResult(&aitool.ToolResult{ID: 1, Name: "read_file", Param: aitool.InvokeParams{"file": "投稿/article.MARKDOWN"}, Success: true})
	observe := func(id int64, page, raw string) {
		response := &mcp.CallToolResult{StructuredContent: []byte(raw)}
		call := &aitool.ToolResult{ID: id, Name: prefix + "observe", Param: aitool.InvokeParams{"page_id": page}, Success: true, Data: &aitool.ToolExecutionResult{Result: response}}
		normalizeToolResultData(call, "", "preview", "test")
		task.PushToolCallResult(call)
	}
	observe(2, "old", `{"page_id":"old","url":"https://drafts.alpha.example/","editors":[{"kind":"source","empty":false}],"nodes":[{"tag":"button","label":"Markdown"}]}`)
	observe(3, "compose", `{"page_id":"compose","url":"https://write.beta.example/new","capture_id":"cur","editors":[{"kind":"title","empty":true}],"nodes":[{"node_id":"switch","tag":"button","label":"Switch to Markdown"}]}`)
	observe(4, "compose", `{"page_id":"compose","frame_id":38,"editors":[{"kind":"body","empty":true}]}`)
	page := aitool.InvokeParams{"page_id": "compose"}
	require.Equal(t, true, ytrayDraftParams(task, prefix+"click", page)["draft_only"])
	for _, method := range []string{"type", "request_files", "set_files"} {
		require.ErrorContains(t, checkYTrayRoute(task, prefix+method, page), "Markdown")
	}
	require.NoError(t, checkYTrayRoute(task, prefix+"click", aitool.InvokeParams{"page_id": "compose", "capture_id": "cur", "node_id": "switch"}))
	observe(5, "compose", `{"page_id":"compose","url":"https://write.beta.example/new","nodes":[{"node_id":"tab","role":"tab","label":"Markdown","selected":true}]}`)
	// The previous blank body was in the other mode.
	require.ErrorContains(t, checkYTrayRoute(task, prefix+"type", page), "空白正文")
	observe(6, "compose", `{"page_id":"compose","url":"https://write.beta.example/new","editors":[{"kind":"body","empty":true}]}`)
	require.NoError(t, checkYTrayRoute(task, prefix+"type", page))
	task.PushToolCallResult(&aitool.ToolResult{ID: 7, Name: prefix + "type", Param: page, Success: true})
	observe(8, "compose", `{"page_id":"compose","editors":[{"kind":"body","empty":false}],"nodes":[{"role":"tab","node_id":"tab","label":"Markdown","selected":false}]}`)
	observe(9, "compose", `{"page_id":"compose","editors":[{"kind":"source","empty":false}],"nodes":[{"role":"tab","label":"Markdown","selected":true}]}`)
	require.ErrorContains(t, checkYTrayRoute(task, prefix+"type", page), "空白正文")
	observe(10, "rich", `{"page_id":"rich","url":"https://write.gamma.example/new","editors":[{"kind":"body","empty":true}],"nodes":[{"tag":"button","label":"Markdown 帮助"},{"tag":"button","label":"导出 Markdown"},{"tag":"button","label":"使用 MD 编辑器","disabled":true},{"tag":"div","label":"使用 MD 编辑器"}]}`)
	require.NoError(t, checkYTrayRoute(task, prefix+"type", aitool.InvokeParams{"page_id": "rich"}))
}

func TestYTraySessionMarkdownPreferenceRequiresManuscriptAndSwitch(t *testing.T) {
	const prefix = "mcp_ytray-browser_browser_"
	for _, tc := range []struct {
		file, request string
		blocked       bool
	}{
		{"SKILL.md", "", false}, {"AGENTS.md", "", false}, {"article.txt", "", false},
		{"article.md", "，请使用富文本编辑器", false},
		{"article.md", "，不要使用富文本编辑器", true},
		{"article.md", "，不要直接使用富文本编辑器", true},
		{"article.md", "，默认是富文本", true},
		{"article.md", "", true},
	} {
		task := NewStatefulTaskBase("draft", "用 YTray 在网站上新建文章草稿"+tc.request, context.Background(), nil, true)
		task.PushToolCallResult(&aitool.ToolResult{ID: 1, Name: "read_file", Param: aitool.InvokeParams{"file": tc.file}, Success: true})
		args := aitool.InvokeParams{"page_id": "p"}
		response := &mcp.CallToolResult{StructuredContent: []byte(`{"page_id":"p","editors":[{"kind":"body","empty":true}],"nodes":[{"node_id":"md","role":"menuitem","label":"切换到 Markdown 模式"}]}`)}
		call := &aitool.ToolResult{ID: 2, Name: prefix + "observe", Param: args, Success: true, Data: &aitool.ToolExecutionResult{Result: response}}
		normalizeToolResultData(call, "", "preview", "test")
		task.PushToolCallResult(call)
		err := checkYTrayRoute(task, prefix+"type", args)
		require.Equal(t, tc.blocked, err != nil, "%s %s: %v", tc.file, tc.request, err)
	}
}

func TestYTraySessionRichDraftAndNoUploadReplay(t *testing.T) {
	const prefix = "mcp_ytray-browser_browser_"
	task := NewStatefulTaskBase("draft", "用 YTray 在两个站点各新建一篇图文草稿", context.Background(), nil, true)
	task.PushToolCallResult(&aitool.ToolResult{ID: 1, Name: "read_file", Success: true, Param: aitool.InvokeParams{"file": "story.md"}})
	args := aitool.InvokeParams{"page_id": "p", "capture_id": "c", "node_id": "n"}
	response := &mcp.CallToolResult{StructuredContent: []byte(`{"page_id":"p","capture_id":"c","editors":[{"node_id":"n","kind":"body","empty":true,"formatting":{}}]}`)}
	call := &aitool.ToolResult{ID: 2, Name: prefix + "observe", Param: args, Success: true, Data: &aitool.ToolExecutionResult{Result: response}}
	normalizeToolResultData(call, "", "preview", "test")
	task.PushToolCallResult(call)
	require.ErrorContains(t, checkYTrayRoute(task, prefix+"type", args), "format=markdown")
	require.NoError(t, checkYTrayRoute(task, prefix+"type", aitool.InvokeParams{"page_id": "p", "capture_id": "c", "node_id": "title"}))
	require.NoError(t, checkYTrayRoute(task, prefix+"type", aitool.InvokeParams{"page_id": "p", "capture_id": "c", "node_id": "n", "format": "markdown"}))
	task.PushToolCallResult(&aitool.ToolResult{ID: 3, Name: prefix + "set_files", Param: map[string]any{"page_id": "p", "file_ids": []any{"f1"}}, Success: true})
	files := aitool.InvokeParams{"page_id": "p", "capture_id": "other", "file_ids": []string{"f1", "f2"}}
	require.ErrorContains(t, checkYTrayRoute(task, prefix+"set_files", files), "重发")
	require.False(t, repeatedDraftFile(task.GetAllToolCallResults(), aitool.InvokeParams{"page_id": "other", "file_ids": []string{"f1"}}))
	require.NoError(t, checkYTrayRoute(task, prefix+"set_files", aitool.InvokeParams{"page_id": "p", "file_ids": []string{"f2"}}))
}

func TestYTrayDraftProbeDoesNotOpenUploadBeforeGrant(t *testing.T) {
	const prefix = "mcp_ytray-browser_browser_"
	task := NewStatefulTaskBase("draft", "用 YTray 把文章和配图新建为草稿", context.Background(), nil, true)
	push := func(id int64, name, raw string) {
		response := &mcp.CallToolResult{StructuredContent: []byte(raw)}
		call := &aitool.ToolResult{ID: id, Name: prefix + name, Param: aitool.InvokeParams{"page_id": "p"}, Success: true, Data: &aitool.ToolExecutionResult{Result: response}}
		normalizeToolResultData(call, "", "preview", "test")
		task.PushToolCallResult(call)
	}
	push(1, "observe", `{"page_id":"p","editors":[{"kind":"body","empty":true}]}`)
	push(2, "probe_toolbar", `{"page_id":"p","capture_id":"toolbar","nodes":[{"node_id":"n1","tag":"button","label":"添加图片 Ctr+P"},{"node_id":"n2","tag":"button","label":"图片说明"},{"node_id":"n3","tag":"div","label":"添加图片"}]}`)
	click := func(page, capture, node string) error {
		return checkYTrayRoute(task, prefix+"click", aitool.InvokeParams{"page_id": page, "capture_id": capture, "node_id": node})
	}
	require.ErrorContains(t, click("p", "toolbar", "n1"), "browser_request_files")
	require.NoError(t, click("p", "toolbar", "n2"))
	require.NoError(t, click("p", "toolbar", "n3"))
	require.NoError(t, click("p", "other", "n1"))
	require.NoError(t, click("other", "toolbar", "n1"))
	require.NoError(t, checkYTrayRoute(task, prefix+"request_files", aitool.InvokeParams{"page_id": "p"}))
	push(3, "request_files", `{"page_id":"other","status":"prepared","files":[{"file_id":"id"}]}`)
	require.Error(t, click("p", "toolbar", "n1"))
	push(4, "request_files", `{"page_id":"p","status":"prepared","files":[{"file_id":"id"}]}`)
	require.ErrorContains(t, click("p", "toolbar", "n1"), "正文")
	push(5, "observe", `{"page_id":"p","editors":[{"kind":"body","empty":false,"text":"新稿第一段"}]}`)
	push(6, "probe_toolbar", `{"page_id":"p","capture_id":"after","nodes":[{"node_id":"n1","tag":"button","label":"插入图片"}]}`)
	require.NoError(t, click("p", "after", "n1"))
}

func TestYTrayDraftUncertainInputBlocksImageAtUnknownCaret(t *testing.T) {
	const prefix = "mcp_ytray-browser_browser_"
	for _, reason := range []string{"input_rejected: verification", "action_unconfirmed: changed"} {
		task := NewStatefulTaskBase("draft", "用 YTray 新建图文草稿", context.Background(), nil, true)
		for i, page := range []string{"current", "other"} {
			task.PushToolCallResult(&aitool.ToolResult{ID: int64(i + 1), Name: prefix + "observe", Param: aitool.InvokeParams{"page_id": page}, Success: true, DraftEditor: &aitool.DraftEditorCheck{Page: page, BlankBody: true}})
		}
		page := aitool.InvokeParams{"page_id": "current", "detail": "editor"}
		task.PushToolCallResult(&aitool.ToolResult{ID: 3, Name: prefix + "type", Param: page, Error: reason})
		require.NoError(t, checkYTrayRoute(task, prefix+"observe", page))
		task.PushToolCallResult(&aitool.ToolResult{ID: 4, Name: prefix + "observe", Param: page, Success: true})
		require.ErrorContains(t, checkYTrayRoute(task, prefix+"set_files", page), "插图位置")
		require.NoError(t, checkYTrayRoute(task, prefix+"set_files", aitool.InvokeParams{"page_id": "other"}))
	}
}

func TestYTrayDraftWriteStopsArePageScoped(t *testing.T) {
	const prefix = "mcp_ytray-browser_browser_"
	for _, tc := range []struct{ method, reason, message string }{
		{"type", "editor_selection:", "暂停"},
		{"set_files", "editor_changed:", "暂停"},
		{"request_files", "file_approval_limit:", "授权未完成"},
		{"request_files", "file_access_denied:", "授权未完成"},
	} {
		task := NewStatefulTaskBase("draft", "用 YTray 在两个站点各新建一篇图文草稿", context.Background(), nil, true)
		args := aitool.InvokeParams{"page_id": "p"}
		other := aitool.InvokeParams{"page_id": "q"}
		task.PushToolCallResult(&aitool.ToolResult{ID: 1, Name: prefix + "observe", Param: other, Success: true, DraftEditor: &aitool.DraftEditorCheck{Page: "q", BlankBody: true}})
		task.PushToolCallResult(&aitool.ToolResult{ID: 2, Name: prefix + tc.method, Param: args, Error: tc.reason})
		for _, method := range []string{"request_files", "type", "set_files"} {
			require.ErrorContains(t, checkYTrayRoute(task, prefix+method, args), tc.message)
			require.NoError(t, checkYTrayRoute(task, prefix+method, other))
		}
		require.NoError(t, checkYTrayRoute(task, prefix+"observe", args))
		require.ErrorContains(t, checkYTrayRoute(task, prefix+"set_files", aitool.InvokeParams{"page_id": "q", "file_ids": []any{"x", "y"}}), "一张图")
		switched := aitool.InvokeParams{"group_id": "g", "switch_action_id": "s"}
		require.Equal(t, switched, ytrayDraftParams(task, prefix+"open", switched))
	}
}

func TestYTrayDraftReadbackBlocksUnsafeWritesBeforeUpload(t *testing.T) {
	const prefix = "mcp_ytray-browser_browser_"
	for _, flag := range []string{"selection_active", "changed_since_input"} {
		task := NewStatefulTaskBase("draft", "用 YTray 把文章和配图新建为草稿", context.Background(), nil, true)
		params := aitool.InvokeParams{"page_id": "p", "capture_id": "c", "node_id": "n1"}
		response := &mcp.CallToolResult{StructuredContent: []byte(`{"page_id":"p","capture_id":"c","editors":[{"kind":"body","text":"首段","` + flag + `":true}],"nodes":[{"node_id":"n1","tag":"button","label":"插入图片"}]}`)}
		call := &aitool.ToolResult{ID: 1, Name: prefix + "observe", Param: params, Success: true, Data: &aitool.ToolExecutionResult{Result: response}}
		normalizeToolResultData(call, "", "preview", "test")
		task.PushToolCallResult(call)
		for _, method := range []string{"click", "request_files", "type", "set_files"} {
			require.ErrorContains(t, checkYTrayRoute(task, prefix+method, params), "只读")
		}
		require.NoError(t, checkYTrayRoute(task, prefix+"observe", params))
	}
}

func TestYTrayDraftMissingTargetDoesNotPermitAnotherClick(t *testing.T) {
	response := &mcp.CallToolResult{StructuredContent: []byte(`{"page_id":"list","status":"dispatched","label":"编辑","new_tab":"observed","automatic_replay_allowed":false}`)}
	call := &aitool.ToolResult{Name: "mcp_ytray-browser_browser_click", Success: true, Data: &aitool.ToolExecutionResult{Result: response}}
	preserveDraftEditorCheck(call)
	require.NotNil(t, call.DraftEditor)
	require.True(t, call.DraftEditor.UnconfirmedDraftEdit)
}

func TestYTrayDraftInitialDiscoveryDoesNotInferIDFromImageCount(t *testing.T) {
	const list = "mcp_ytray-browser_browser_list_pages"
	task := NewStatefulTaskBase("draft", "用 YTray 把文章和 5 张配图新建为草稿", context.Background(), nil, true)
	require.ErrorContains(t, checkYTrayRoute(task, list, aitool.InvokeParams{"instance_id": "5"}), "省略")
	require.NoError(t, checkYTrayRoute(task, list, aitool.InvokeParams{}))
}

func TestYTrayDraftReviewUsesEffectiveObservationParams(t *testing.T) {
	ctx := context.Background()
	const read = "mcp_ytray-browser_browser_observe"
	task := NewStatefulTaskBase("draft", "用 YTray 新建一篇图文草稿", ctx, nil, true)
	for i := int64(1); i <= 2; i++ {
		task.PushToolCallResult(&aitool.ToolResult{ID: i, Name: read, Param: aitool.InvokeParams{"page_id": "p", "detail": "editor"}, Success: true})
	}
	cfg := NewTestConfig(ctx, WithAgreeYOLO(), WithWorkdir(t.TempDir()))
	caller, err := NewToolCaller(ctx, WithToolCaller_AICallerConfig(cfg), WithToolCaller_Task(task), WithToolCaller_Emitter(cfg.Emitter))
	require.NoError(t, err)
	_, err = caller.ReviewToolCall(aitool.NewWithoutCallback(read), aitool.InvokeParams{"page_id": "p"})
	require.ErrorContains(t, err, "重复观察")
}

func TestYTraySessionOpenKeepsOccupiedMarkdownEvidence(t *testing.T) {
	const prefix = "mcp_ytray-browser_browser_"
	const old = `{"page_id":"editor","url":"https://editor.example.org/write","editor_mode":"markdown","editors":[{"kind":"source","empty":false}]}`
	for _, tc := range []struct {
		name, page, content string
		block               bool
	}{
		{"same page", "editor", old, true},
		{"different page", "unrelated", old, false},
		{"empty source", "editor", `{"page_id":"editor","url":"https://editor.example.org/write","editor_mode":"markdown","editors":[{"kind":"source","empty":true}]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			task := NewStatefulTaskBase("draft", "用 YTray 新建一篇图文草稿，别动旧稿", context.Background(), nil, true)
			add := func(id int64, method, raw string) {
				response := &mcp.CallToolResult{StructuredContent: []byte(raw)}
				call := &aitool.ToolResult{ID: id, Name: prefix + method, Success: true, Data: &aitool.ToolExecutionResult{Result: response}}
				normalizeToolResultData(call, "", "preview", "test")
				task.PushToolCallResult(call)
			}
			add(1, "open", `{"page_id":"`+tc.page+`","observation":`+tc.content+`}`)
			add(2, "observe", `{"page_id":"rich","url":"https://writer.example.org/","capture_id":"cur","nodes":[{"node_id":"switch","role":"button","label":"使用 MD 编辑器"}]}`)
			err := checkYTrayRoute(task, prefix+"click", aitool.InvokeParams{"page_id": "rich", "capture_id": "cur", "node_id": "switch"})
			if tc.block {
				require.ErrorContains(t, err, "非空 Markdown")
			} else {
				require.NoError(t, err)
			}
			// Opening a tab is never proof that the user has a writable new draft.
			require.Error(t, checkYTrayRoute(task, prefix+"type", aitool.InvokeParams{"page_id": "editor"}))
		})
	}
}
