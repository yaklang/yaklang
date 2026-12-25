package aicommon

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"golang.org/x/net/publicsuffix"
)

var localDraftDestination = regexp.MustCompile(`另存为本地|(?:保存|存放|写入|存)(?:在|到)本地|在(?:本地|当前目录|当前文件夹)(?:下|中)?(?:新建|创建|写|保存)`)
var webDraftDestination = regexp.MustCompile(`(?:在|去|到)[^，。！？,!?\n]{1,32}(?:存|新建|排版|处理|上传|创建)`)

// YTrayArticleDraft distinguishes local draft work from asking about a site or
// authoring an article about YTray. It does not grant access to any tool.
func YTrayArticleDraft(input string) bool {
	s := strings.ToLower(input)
	if skipYTray(s) {
		return false
	}
	draft := strings.Contains(s, "草稿") || strings.Contains(s, "别发布") ||
		strings.Contains(s, "不要发布") || strings.Contains(s, "先不发布")
	document := strings.Contains(s, "文章") || strings.Contains(s, ".md") || strings.Contains(s, ".markdown") || strings.Contains(s, "图文")
	if !draft || !document || localDraftDestination.MatchString(s) {
		return false
	}
	if strings.Contains(s, "ytray") {
		return true
	}
	return strings.Contains(s, "登录") || strings.Contains(s, "创作后台") ||
		strings.Contains(s, "浏览器") || strings.Contains(s, "草稿箱") || webDraftDestination.MatchString(s)
}

func skipYTray(s string) bool {
	s = strings.Join(strings.Fields(s), "")
	return strings.Contains(s, "不用ytray") || strings.Contains(s, "不要用ytray") ||
		strings.Contains(s, "别用ytray") || strings.Contains(s, "不使用ytray") ||
		strings.Contains(s, "改用浏览器插件") || strings.Contains(s, "用内置插件")
}

// RequestedYTrayServer is scoped to the current user turn. The same selection
// drives tool discovery and the final call boundary, including generic calls.
func RequestedYTrayServer(input string) string {
	s := strings.ToLower(input)
	if skipYTray(s) {
		return ""
	}
	if !strings.Contains(s, "ytray") || (strings.Contains(s, "草稿") && localDraftDestination.MatchString(s)) {
		return ""
	}
	desktop := strings.Contains(s, "ytray-system") || strings.Contains(s, "电脑控制") || strings.Contains(s, "computer use")
	web := strings.Contains(s, "ytray-browser") || strings.Contains(s, "浏览器页面控制") || strings.Contains(s, "browser use")
	if desktop && web {
		return ""
	}
	if desktop {
		return "ytray-system"
	}
	if web || strings.Contains(s, "草稿") || YTrayArticleDraft(s) {
		return "ytray-browser"
	}
	return ""
}

func checkYTrayRoute(task AITask, name string, args aitool.InvokeParams) error {
	current, ok := task.(interface{ GetOriginUserInput() string })
	if !ok {
		return nil
	}
	const browser = "mcp_ytray-browser_browser_"
	request := current.GetOriginUserInput()
	server := RequestedYTrayServer(request)
	// An implicit draft request does not select a server. Apply the same
	// safeguards if the agent actually invokes the connected browser.
	if server == "" {
		if !strings.HasPrefix(name, browser) || !YTrayArticleDraft(request) {
			return nil
		}
		server = "ytray-browser"
	}
	if name == "call_mcp_tool" && (args["server_name"] == "ytray-browser" || args["server_name"] == "ytray-system") {
		return fmt.Errorf("请使用本轮已接入的 %s 工具。连接不可用时报告缺少的服务，不要新建短连接", server)
	}
	if name == "browser.instances.list" || name == attachedBrowserRodToolName || isAttachedBrowserBridgeTool(name) ||
		((strings.HasPrefix(name, "mcp_ytray-system_") || strings.HasPrefix(name, "mcp_ytray-browser_")) &&
			!strings.HasPrefix(name, "mcp_"+server+"_")) {
		return fmt.Errorf("当前任务指定 %s。使用 require_tool 加载 mcp_%s_ 下的工具，无法接入时停止并说明原因", server, server)
	}
	if !strings.HasPrefix(name, browser) {
		return nil
	}
	method := strings.TrimPrefix(name, browser)
	if YTrayArticleDraft(request) {
		if method == "list_pages" && args.GetString("instance_id") != "" {
			known := false
			for _, result := range task.GetAllToolCallResults() {
				if result != nil && result.Success && (result.Name == browser+"list_pages" || result.Name == browser+"list_instances") {
					known = true
					break
				}
			}
			if !known {
				return fmt.Errorf("首次列页请省略 instance_id，按实际返回的实例定位，不要猜测编号")
			}
		}
		if method == "open" || strings.HasPrefix(method, "list_") {
			for _, result := range task.GetAllToolCallResults() {
				if result != nil && result.Name == browser+"open" && !result.Success && strings.Contains(result.Error, "extension_not_ready:") {
					return fmt.Errorf("YTray 浏览器插件已断开。请结束本轮并提示用 YTray 恢复原会话，不重复打开、枚举或切换实例")
				}
			}
		}
		if requestsFreshDraft(request) {
			if method == "click" {
				prepared, imageButton, bodyWritten, unsafeBody := false, false, false, false
				for _, call := range task.GetAllToolCallResults() {
					if call == nil || call.DraftEditor == nil || call.DraftEditor.Page != args.GetString("page_id") {
						continue
					}
					check := call.DraftEditor
					if check.UnconfirmedDraftEdit {
						return fmt.Errorf("此草稿箱的编辑点击已发出，新标签页尚未确认。不重复点击，只查看共享页或本次已经核对的编辑链接")
					}
					prepared = prepared || check.FilesPrepared
					bodyWritten = bodyWritten || check.BodyPresent
					unsafeBody = unsafeBody || check.UnsafeBody
					if check.Capture != "" && check.Capture == args.GetString("capture_id") && slices.Contains(check.ImageButtons, args.GetString("node_id")) {
						imageButton = true
					}
				}
				if imageButton && unsafeBody {
					return fmt.Errorf("正文或选区有变化，不能打开插图入口。请只读核对")
				}
				if imageButton && (!prepared || !bodyWritten) && (strings.Contains(request, "配图") || strings.Contains(request, "本地图片")) {
					if prepared {
						return fmt.Errorf("文件共享已批准，仅表示本页可用。请先写入第一张图片前的正文，用 detail=editor 回读后再打开插图入口")
					}
					return fmt.Errorf("已找到正文插图入口，尚未点击。先用 browser_request_files 申请本页配图，按原稿写到第一张图的位置并回读，再打开插图弹窗")
				}
			}
			if method == "click" && switchesToOccupiedMarkdown(task.GetAllToolCallResults(), args) {
				return fmt.Errorf("本站已观察到非空 Markdown 文档。请核对独立的新建入口，不要切回、覆盖或导入到旧稿")
			}
			if method == "fill" {
				return fmt.Errorf("新建草稿时先用 browser_observe 的 detail=editor 核对空白标题和正文。分别用 browser_type 写入，不批量覆盖已有字段")
			}
			if method == "type" || method == "request_files" || method == "set_files" {
				page := args.GetString("page_id")
				history := task.GetAllToolCallResults()
				markdown, pending := draftMarkdownState(request, history, page)
				if markdown && pending {
					return fmt.Errorf("原稿为 Markdown，本页有切换入口。请先核对独立空白的 Markdown 编辑器，无法确认时保留现场并说明原因")
				}
				if method == "type" && markdown && args.GetString("format") == "" {
					for _, result := range history {
						if result == nil || result.DraftEditor == nil {
							continue
						}
						check := result.DraftEditor
						if check.Page == page && check.Capture != "" && check.Capture == args.GetString("capture_id") &&
							!check.MarkdownActive && slices.Contains(check.RichBodies, args.GetString("node_id")) {
							return fmt.Errorf("Markdown 原稿写入富文本正文时请用 browser_type(format=markdown) 传入原段落，保留标题、加粗、引用、链接和空行。图片单独上传，粘贴后核对 formatting")
						}
					}
				}
				if method == "set_files" && repeatedDraftFile(history, args) {
					return fmt.Errorf("本页已发出同一文件，勿重发或切换文件框。回读上传状态和图片位置，不确定时保留现场")
				}
				if method == "set_files" && len(args.GetStringSlice("file_ids")) > 1 {
					return fmt.Errorf("本次仅授权了文件访问。图文稿每次只交付当前位置的一张图，核对前后文再继续")
				}
				for _, result := range history {
					if result != nil && result.DraftEditor != nil && result.DraftEditor.Page == page && result.DraftEditor.UnsafeBody {
						return fmt.Errorf("正文或选区有变化，本页只读核对，不追加、不传图也不续期。继续处理其他站点")
					}
					if result == nil || (result.Name != browser+"type" && result.Name != browser+"set_files" && result.Name != browser+"request_files") || result.Success {
						continue
					}
					previous, ok := result.Param.(aitool.InvokeParams)
					if !ok {
						previous, _ = result.Param.(map[string]any)
					}
					if page == "" || previous.GetString("page_id") != page {
						continue
					}
					if result.Name == browser+"request_files" && (strings.Contains(result.Error, "file_approval_") || strings.Contains(result.Error, "file_access_denied:")) {
						return fmt.Errorf("本页文件授权未完成，不再申请或写入。请按原回执区分客户端限制、超时和用户拒绝")
					}
					if strings.Contains(result.Error, "editor_selection:") || strings.Contains(result.Error, "editor_changed:") {
						return fmt.Errorf("Memfit 已暂停本页写入。正文或选区有变化，不再追加字符、重传或续期。只读核对并继续其他站点")
					}
					if method == "set_files" && (strings.Contains(result.Error, "input_rejected:") || strings.Contains(result.Error, "action_unconfirmed:")) {
						return fmt.Errorf("本页写入结果未确认，不能确认光标和插图位置。只回读现状，不再传图或重发文字，继续核对其他站点")
					}
					if strings.Contains(result.Error, "editor_not_empty:") {
						return fmt.Errorf("该页已检测到已有内容。禁止换用追加、插入或上传。保留此页，继续处理其他平台")
					}
				}
				if page != "" && !draftStartedOrBlank(history, page) {
					return fmt.Errorf("尚未证实本页有空白正文。用 browser_observe(detail=editor) 检查正文或其 frame_id，未找到空白正文时不要先写标题、追加或申请文件，继续处理其他站点")
				}
			}
		}
		if method == "scroll" && args["delta_y"] != nil && (args["capture_id"] != nil || args["node_id"] != nil) {
			return fmt.Errorf("按像素滚动只传 page_id 和 delta_y。滚动到控件则传 page_id、capture_id、node_id，不传 delta_y")
		}
		if (method == "observe" || method == "scroll" || method == "click" || method == "probe_toolbar" || method == "type" || method == "set_files") && args.GetString("page_id") != "" {
			readback := method == "observe" && args.GetString("detail") == "editor" && args["query"] == nil && args["wait_for"] == nil
			if err := checkDraftPageProgress(task.GetAllToolCallResults(), args.GetString("page_id"), readback); err != nil {
				return err
			}
		}
	}
	discovery := method == "list_pages" || method == "list_instances" || method == "list_runtimes" || method == "list_environments"
	if method != "open" && method != "observe" && !discovery {
		return nil
	}
	history := task.GetAllToolCallResults()
	reads, same := 0, 0
	for i := len(history) - 1; i >= 0; i-- {
		last := history[i]
		if last == nil || !strings.HasPrefix(last.Name, browser) {
			continue
		}
		previous, ok := last.Param.(aitool.InvokeParams)
		if !ok {
			previous, _ = last.Param.(map[string]any)
		}
		if method == "open" {
			if last.Name == name && args.GetString("url") != "" && previous.GetString("url") == args.GetString("url") &&
				previous.GetString("instance_id") == args.GetString("instance_id") && last.Success {
				return fmt.Errorf("本任务已打开该页，请使用已有页面核对。找不到时报告缺项，不要反复新建")
			}
			continue
		}
		switch strings.TrimPrefix(last.Name, browser) {
		case "list_pages", "list_instances", "list_runtimes", "list_environments", "observe":
		default:
			return nil
		}
		if method == "observe" && last.Name == name && previous.GetString("page_id") != args.GetString("page_id") {
			continue
		}
		reads++
		if last.Name == name && previous.GetString("instance_id") == args.GetString("instance_id") &&
			previous.GetString("group_id") == args.GetString("group_id") && previous.GetString("query") == args.GetString("query") &&
			previous.GetString("detail") == args.GetString("detail") && previous.GetString("frame_id") == args.GetString("frame_id") {
			same++
		}
		if reads >= 8 || same >= 2 {
			if discovery {
				return fmt.Errorf("实例与页面已查询。若 extension_ready=false 或无已连接实例，停止本轮并提示用 YTray 恢复原会话，禁止改用其他工具或实例")
			}
			return fmt.Errorf("重复观察没有新的操作依据。使用已有结果，无法继续时报告该站卡点并处理其他站点")
		}
	}
	return nil
}

// Artifact finalization replaces Data with a bounded, untrusted text preview.
// Only the live, structured MCP response can establish a blank editor.
func preserveDraftEditorCheck(call *aitool.ToolResult) {
	const prefix = "mcp_ytray-browser_browser_"
	if !call.Success || (call.Name != prefix+"open" && call.Name != prefix+"observe" && call.Name != prefix+"probe_toolbar" && call.Name != prefix+"request_files" && call.Name != prefix+"click") {
		return
	}
	execution, ok := call.Data.(*aitool.ToolExecutionResult)
	if !ok || execution == nil {
		return
	}
	response, ok := execution.Result.(*mcp.CallToolResult)
	if !ok || response == nil || response.IsError {
		return
	}
	raw := response.StructuredContent
	var openedPage string
	if call.Name == prefix+"open" {
		// An editor switch can return its only full observation with open.
		var opened struct {
			Page        string          `json:"page_id"`
			Observation json.RawMessage `json:"observation"`
		}
		if json.Unmarshal(raw, &opened) != nil || opened.Page == "" {
			return
		}
		raw, openedPage = opened.Observation, opened.Page
	}
	var view struct {
		Mode          string `json:"editor_mode"`
		Page          string `json:"page_id"`
		Capture       string `json:"capture_id"`
		URL           string
		Status        string
		Label         string
		NewTab        string          `json:"new_tab"`
		SwitchTarget  json.RawMessage `json:"switch_target"`
		ReplayAllowed *bool           `json:"automatic_replay_allowed"`
		Files         []struct {
			ID string `json:"file_id"`
		}
		Editors []struct {
			ID               string `json:"node_id"`
			Kind             string
			Empty, Truncated bool
			Text             string
			Selected         bool `json:"selection_active"`
			Changed          bool `json:"changed_since_input"`
			Formatting       map[string]int
		}
		Nodes []struct {
			ID                 string `json:"node_id"`
			Label, Role, Tag   string
			Disabled, Selected bool
		}
	}
	if json.Unmarshal(raw, &view) != nil || view.Page == "" || (openedPage != "" && openedPage != view.Page) {
		return
	}
	check := &aitool.DraftEditorCheck{Page: view.Page, Capture: view.Capture}
	if call.Name == prefix+"click" {
		if view.Status == "dispatched" && view.Label == "编辑" &&
			(view.NewTab == "unconfirmed" || (view.NewTab == "observed" && len(view.SwitchTarget) == 0)) &&
			view.ReplayAllowed != nil && !*view.ReplayAllowed {
			check.UnconfirmedDraftEdit = true
			call.DraftEditor = check
		}
		return
	}
	if call.Name == prefix+"request_files" {
		// Only record the outcome. The file references belong to the MCP session.
		if view.Status == "prepared" && len(view.Files) > 0 && view.Files[0].ID != "" {
			check.FilesPrepared = true
			call.DraftEditor = check
		}
		return
	}
	check.Site = draftSite(view.URL)
	source := false
	for _, editor := range view.Editors {
		source = source || editor.Kind == "source"
		if editor.Kind == "source" || editor.Kind == "body" {
			if editor.Selected || editor.Changed {
				check.UnsafeBody = true
			} else if !editor.Empty && !editor.Truncated && strings.TrimSpace(editor.Text) != "" {
				check.BodyPresent = true
			}
		}
		if editor.ID != "" {
			check.Fields = append(check.Fields, editor.ID)
			if editor.Kind == "body" && editor.Formatting != nil {
				check.RichBodies = append(check.RichBodies, editor.ID)
			}
		}
		if !editor.Empty || editor.Truncated {
			check.Occupied = true
		} else if editor.Kind == "body" || editor.Kind == "source" {
			check.BlankBody = true
		}
	}
	// Only consider interactive mode controls. Help links, import/export,
	// and a preformatted field by itself do not establish an editor mode.
	for _, node := range view.Nodes {
		if node.Disabled || (node.Tag != "button" && node.Tag != "a" && node.Role != "button" && node.Role != "menuitem" && node.Role != "tab") {
			continue
		}
		label := strings.ToLower(strings.Join(strings.Fields(node.Label), ""))
		if node.ID != "" && (node.Tag == "button" || node.Role == "button") && draftImageButton.MatchString(label) {
			check.ImageButtons = append(check.ImageButtons, node.ID)
		}
		mode := markdownMode.MatchString(label)
		if mode && (node.Selected || (source && node.Role != "tab")) {
			check.MarkdownActive = true
		} else if !node.Selected && (markdownSwitch.MatchString(label) || (mode && node.Role == "tab")) {
			check.MarkdownSwitch = node.ID
		}
	}
	check.OccupiedMarkdown = check.Occupied && (check.MarkdownActive || (source && view.Mode == "markdown"))
	if openedPage != "" {
		// Open may veto a return to an occupied document. It cannot grant
		// permission to write, click an upload button or share files.
		if check.OccupiedMarkdown {
			call.DraftEditor = &aitool.DraftEditorCheck{Page: view.Page, Site: check.Site, OccupiedMarkdown: true}
		}
		return
	}
	call.DraftEditor = check
}

var (
	draftImageButton = regexp.MustCompile(`^(?:(?:添加|插入|上传)图片|(?:add|insert|upload)images?)(?:[（(]?(?:ctrl?|cmd|alt|shift|⌘)[+]?[a-z][）)]?)?$`)
	markdownSwitch   = regexp.MustCompile(`^(?:使用|切换(?:到|至|为)?|启用|use|switchto)(?:markdown|md)(?:编辑器|模式|editor|mode)?$`)
	markdownMode     = regexp.MustCompile(`^(?:markdown|md)(?:编辑器|模式|editor|mode)?$`)
	preferRichText   = regexp.MustCompile(`(?:^|[，。！、,!])请?(?:直接|优先)?(?:使用|用|选择|改用|切换到)富文本`)
)

// A site match is only a reason to stop a potential switch to an old
// document. It never shares tab, origin or file permissions.
func draftSite(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if site, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil && net.ParseIP(host) == nil {
		return site
	}
	return host
}

// A directory in the prompt need not have a file extension. Retain evidence
// from the top toolbar across frame reads until a mode change is observed.
func draftMarkdownState(request string, history []*aitool.ToolResult, page string) (markdown, pending bool) {
	if page == "" {
		return false, false
	}
	for _, call := range history {
		if call == nil || !call.Success {
			continue
		}
		if check := call.DraftEditor; check != nil && check.Page == page {
			if check.MarkdownActive {
				pending = false
			} else if check.MarkdownSwitch != "" {
				pending = true
			}
		}
		if call.Name == "read_file" {
			if status, _ := call.GetExecutionStatus(); status == aitool.ToolExecutionStatusFailed {
				continue
			}
			params, ok := call.Param.(aitool.InvokeParams)
			if !ok {
				params, _ = call.Param.(map[string]any)
			}
			file := strings.ToLower(strings.ReplaceAll(params.GetString("file"), `\`, "/"))
			base := file[strings.LastIndexByte(file, '/')+1:]
			if base == "skill.md" || base == "agents.md" {
				continue
			}
			switch {
			case strings.HasSuffix(base, ".md"), strings.HasSuffix(base, ".markdown"):
				markdown = true
			case strings.HasSuffix(base, ".txt"), strings.HasSuffix(base, ".html"):
				markdown = false
			}
		}
	}
	return markdown, pending && !preferRichText.MatchString(strings.Join(strings.Fields(request), ""))
}

// A dispatch can have side effects even if the page still shows an empty
// chooser. Changing capture or node is not evidence that a resend is safe.
func repeatedDraftFile(history []*aitool.ToolResult, args aitool.InvokeParams) bool {
	ids := args.GetStringSlice("file_ids")
	for _, call := range history {
		if call == nil || !call.Success || call.Name != "mcp_ytray-browser_browser_set_files" {
			continue
		}
		previous, ok := call.Param.(aitool.InvokeParams)
		if !ok {
			previous, _ = call.Param.(map[string]any)
		}
		if previous.GetString("page_id") != args.GetString("page_id") {
			continue
		}
		for _, id := range previous.GetStringSlice("file_ids") {
			if slices.Contains(ids, id) {
				return true
			}
		}
	}
	return false
}

func switchesToOccupiedMarkdown(history []*aitool.ToolResult, args aitool.InvokeParams) bool {
	var site string
	for i := len(history) - 1; i >= 0; i-- {
		call := history[i]
		if call == nil || !call.Success || call.DraftEditor == nil {
			continue
		}
		check := call.DraftEditor
		if site == "" && check.MarkdownSwitch != "" && check.Page == args.GetString("page_id") &&
			check.Capture == args.GetString("capture_id") && check.MarkdownSwitch == args.GetString("node_id") {
			site = check.Site
		}
		if site != "" && check.Site == site && check.OccupiedMarkdown {
			return true
		}
	}
	return false
}

// A platform can autosave the title immediately. A text box for the title
// or summary alone cannot establish that there is a writable blank body.
func draftStartedOrBlank(history []*aitool.ToolResult, page string) bool {
	const prefix = "mcp_ytray-browser_browser_"
	blank, markdown, started := false, false, false
	for _, call := range history {
		if call == nil || !call.Success || (call.Name != prefix+"observe" && call.Name != prefix+"type") {
			continue
		}
		params, ok := call.Param.(aitool.InvokeParams)
		if !ok {
			params, _ = call.Param.(map[string]any)
		}
		if params.GetString("page_id") != page {
			continue
		}
		if call.Name == prefix+"type" {
			started = true
			continue
		}
		check := call.DraftEditor
		if check == nil || check.Page != page {
			continue
		}
		// A tab can replace its editor in place. The old mode's blank
		// body does not prove that the newly selected editor is empty.
		if check.MarkdownActive || check.MarkdownSwitch != "" {
			if markdown != check.MarkdownActive {
				blank, started = false, false
			}
			markdown = check.MarkdownActive
		}
		if check.Occupied {
			blank = false
		} else if check.BlankBody {
			blank = true
		}
	}
	return started || blank
}

func requestsFreshDraft(request string) bool {
	if strings.Contains(request, "新建") || strings.Contains(request, "从头") ||
		strings.Contains(request, "别动旧稿") || strings.Contains(request, "不要修改旧稿") {
		return true
	}
	// A manuscript submitted for review is a new draft by default. Keep
	// explicit edits to an existing document out of the new-draft flow.
	return !strings.Contains(request, "修改") && !strings.Contains(request, "续写") &&
		!strings.Contains(request, "更新") && !strings.Contains(request, "编辑已有") &&
		(strings.Contains(request, "存成草稿") || strings.Contains(request, "存为草稿") ||
			strings.Contains(request, "存图文草稿") || strings.Contains(request, "存文章草稿") ||
			strings.Contains(request, "别发布") || strings.Contains(request, "不要发布") || strings.Contains(request, "先不发布"))
}

// Enforce the draft boundary on the verified node in the extension. A label
// guessed by the model or taken from an earlier observation cannot authorize it.
func ytrayDraftParams(task AITask, name string, params aitool.InvokeParams) aitool.InvokeParams {
	const prefix = "mcp_ytray-browser_browser_"
	if !strings.HasPrefix(name, prefix) {
		return params
	}
	current, ok := task.(interface{ GetOriginUserInput() string })
	if !ok || !YTrayArticleDraft(current.GetOriginUserInput()) || RequestedYTrayServer(current.GetOriginUserInput()) == "ytray-system" {
		return params
	}
	var key string
	var value any = true
	switch strings.TrimPrefix(name, prefix) {
	case "open":
		// Preserve explicit grouping requests. For ordinary article tasks,
		// let YTray choose the group from the task, instance and actual host.
		request := strings.ToLower(current.GetOriginUserInput())
		if params.GetString("switch_action_id") != "" || strings.Contains(request, "组") || strings.Contains(request, "group") {
			return params
		}
		args := make(aitool.InvokeParams, len(params))
		for k, v := range params {
			if k != "group_name" && k != "group_id" {
				args[k] = v
			}
		}
		return args
	case "click":
		key = "draft_only"
	case "type":
		if requestsFreshDraft(current.GetOriginUserInput()) && (params.GetString("mode") == "" || params.GetString("mode") == "replace") {
			key = "empty_only"
		}
	case "observe":
		if params["query"] == nil && params["since_capture"] == nil && (params.GetString("detail") == "" || params.GetString("detail") == "full") {
			key, value = "detail", "editor"
		}
	}
	if key == "" {
		return params
	}
	copy := make(aitool.InvokeParams, len(params)+1)
	for k, v := range params {
		copy[k] = v
	}
	copy[key] = value
	return copy
}

// A dispatched click on an editor field just moves focus. Match the exact
// capture so a reused node ID cannot hide a subsequent upload button.
func draftFieldClick(history []*aitool.ToolResult, params aitool.InvokeParams) bool {
	capture := params.GetString("capture_id")
	if capture == "" {
		return false
	}
	for i := len(history) - 1; i >= 0; i-- {
		if history[i] == nil {
			continue
		}
		check := history[i].DraftEditor
		if check != nil && check.Page == params.GetString("page_id") && check.Capture == capture {
			return slices.Contains(check.Fields, params.GetString("node_id"))
		}
	}
	return false
}

// Keep a page-local budget. Listing or opening another tab, scrolling the
// same editor and failed actions do not make progress on the stuck page.
func checkDraftPageProgress(history []*aitool.ToolResult, page string, readback bool) error {
	const prefix = "mcp_ytray-browser_browser_"
	attempts := 0
	for i := len(history) - 1; i >= 0; i-- {
		item := history[i]
		if item == nil || !strings.HasPrefix(item.Name, prefix) {
			continue
		}
		params, ok := item.Param.(aitool.InvokeParams)
		if !ok {
			params, _ = item.Param.(map[string]any)
		}
		if params.GetString("page_id") != page {
			continue
		}
		switch strings.TrimPrefix(item.Name, prefix) {
		case "request_files":
			if check := item.DraftEditor; item.Success && check != nil && check.Page == page && check.FilesPrepared {
				return nil
			}
			continue
		case "click", "type", "fill", "set_files", "resume":
			// A failed write can still have changed the page. Allow one
			// editor snapshot before stopping, never another write.
			if readback && attempts == 0 && (item.Name == prefix+"type" || item.Name == prefix+"set_files") && !item.Success &&
				(strings.Contains(item.Error, "input_rejected:") || strings.Contains(item.Error, "action_unconfirmed:") || strings.Contains(item.Error, "editor_selection:") || strings.Contains(item.Error, "editor_changed:")) {
				return nil
			}
			if item.Name == prefix+"click" && draftFieldClick(history[:i], params) {
				break
			}
			if status, _ := item.GetExecutionStatus(); item.Success && status != aitool.ToolExecutionStatusFailed {
				return nil
			}
		case "observe", "scroll", "probe_toolbar":
		default:
			continue
		}
		attempts++
		if attempts >= 6 {
			return fmt.Errorf("Memfit 已达到此编辑页的六次无进展操作上限。保留页面，不重复操作此编辑器。仍可独立检查草稿箱并处理其他平台，不要把此限制归因于网站")
		}
	}
	return nil
}

// TaskMCPHints is a discovery hint for the current request, not permission.
func TaskMCPHints(request string) (skill string, tools []string) {
	server := RequestedYTrayServer(request)
	if server == "ytray-system" {
		return "", []string{"mcp_ytray-system_list_windows", "mcp_ytray-system_get_window_state", "mcp_ytray-system_click"}
	}
	if YTrayArticleDraft(request) {
		skill = "ytray-article-drafts"
	}
	if server == "ytray-browser" || skill != "" {
		for _, action := range []string{"list_pages", "observe", "open", "click", "type", "probe_toolbar", "focus", "request_files", "set_files"} {
			tools = append(tools, "mcp_ytray-browser_browser_"+action)
		}
	}
	return
}
