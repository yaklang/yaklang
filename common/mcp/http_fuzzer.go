package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/go-viper/mapstructure/v2"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/server"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func init() {
	AddGlobalToolSet("http_fuzzer",
		WithTool(mcp.NewTool("http_fuzzer",
			mcp.WithDescription("Send HTTP packet(s) based on the given parameters, allow use fuzztag directly"),
			mcp.WithString("request",
				mcp.Description("The raw HTTP request packet to be fuzzed, allow fuzztag"),
				mcp.Required(),
			),
			mcp.WithNumber("concurrent",
				mcp.Description("Number of concurrent requests to send"),
				mcp.Default(20),
				mcp.Min(1),
			),
			mcp.WithBool("isHttps",
				mcp.Description("Indicates if the request should use HTTPS"),
				mcp.Required(),
			),
			mcp.WithBool("isGmTls",
				mcp.Description("Indicates if the request should use GM TLS (Chinese cryptographic standard)"),
			),
			mcp.WithBool("randomJA3",
				mcp.Description("Randomize the JA3 TLS fingerprint on each request to bypass WAF/bot detection (e.g. Akamai)"),
			),
			mcp.WithString("sni",
				mcp.Description("Override the TLS SNI (Server Name Indication) hostname"),
			),
			mcp.WithBool("overwriteSNI",
				mcp.Description("Force the specified SNI value even when it conflicts with the Host header"),
			),
			mcp.WithString("fuzzTagMode",
				mcp.Description("The fuzztag mode"),
				mcp.Enum("close", "standard"),
				mcp.Required(),
			),
			mcp.WithString("proxy",
				mcp.Description("Proxy for the request. e.g. http://127.0.0.1:1080"),
			),
			mcp.WithNumber("perRequestTimeoutSeconds",
				mcp.Description("Timeout in seconds for each request"),
				mcp.Min(0),
			),
			mcp.WithBool("noSystemProxy",
				mcp.Description("Disables the use of system proxy"),
			),
			mcp.WithString("actualAddr",
				mcp.Description("Actual Address to send, if not set, use Host Header as target"),
			),
			mcp.WithBool("noFollowRedirect",
				mcp.Description("Disables following redirects"),
			),
			mcp.WithNumber("redirectTimes",
				mcp.Description("Maximum number of redirects to follow"),
				mcp.Min(0),
			),
			mcp.WithBool("noFixContentLength",
				mcp.Description("Disables automatic fixing response, such as Content-Length header"),
			),
			mcp.WithString("responseCharset",
				mcp.Description("Charset to use for the response. e.g. gb18030"),
			),
			mcp.WithStringArray("dnsServers",
				mcp.Description("Custom DNS servers to use for the request. e.g. 8.8.8.8"),
			),
			mcp.WithKVPairs("etcHosts",
				mcp.Description("Custom /etc/hosts entries to use for the request"),
			),
			mcp.WithNumber("repeatTimes",
				mcp.Description("Number of times to repeat the request"),
				mcp.Default(1),
				mcp.Min(1),
			),
			mcp.WithStringArray("batchTarget",
				mcp.Description("Batch target to be used for the request, one target per element (e.g. [\"http://example.com\", \"http://test.com\"])"),
			),
			mcp.WithBool("batchTargetFile",
				mcp.Description("Indicates if the batch target is provided as a file"),
			),
			mcp.WithBool("disableUseConnPool",
				mcp.Description("Disables the use of connection pool"),
			),
		), handleHTTPFuzzer),
		WithTool(mcp.NewTool("create_web_fuzzer_tab",
			mcp.WithDescription("Create one standalone Web Fuzzer tab in Yakit. Use create_web_fuzzer_tabs instead when a vulnerability reproduction or exploit workflow has multiple meaningful HTTP steps; do not call this tool repeatedly for a batch"),
			mcp.WithString("request",
				mcp.Description("The raw HTTP request packet to load into the new Web Fuzzer tab"),
				mcp.Required(),
			),
			mcp.WithBool("isHttps",
				mcp.Description("Indicates if the request should use HTTPS"),
				mcp.Required(),
			),
			mcp.WithBool("openFlag",
				mcp.Description("Whether to switch to the newly created Web Fuzzer tab"),
				mcp.Default(true),
			),
			mcp.WithString("tabName",
				mcp.Description("Short display name describing the HTTP step's purpose, e.g. '01 Login' or '02 Fetch profile'"),
			),
			mcp.WithString("pageId",
				mcp.Description("Optional page id. If empty, backend generates one"),
			),
			mcp.WithString("proxy",
				mcp.Description("Proxy for the request. e.g. http://127.0.0.1:1080"),
			),
			mcp.WithNumber("concurrent",
				mcp.Description("Number of concurrent requests"),
				mcp.Min(1),
			),
			mcp.WithNumber("minDelaySeconds", mcp.Description("Minimum random delay in seconds; must not exceed maxDelaySeconds"), mcp.Min(0)),
			mcp.WithNumber("maxDelaySeconds", mcp.Description("Maximum random delay in seconds; both bounds default to 0 (no delay)"), mcp.Min(0)),
			mcp.WithString("hotPatchCode",
				mcp.Description("Hot patch yak code for the tab"),
			),
			mcp.WithString("actualAddr",
				mcp.Description("Actual address to send, if different from Host header"),
			),
		), handleCreateWebFuzzerTab),
		WithTool(mcp.NewTool("execute_web_fuzzer_tab",
			mcp.WithDescription("Activate and execute one existing Web Fuzzer tab through Yakit's normal UI request pipeline, then wait for that exact task to finish. The target tab is always activated so the completed response can be captured by screenshot. This tool never sends a second MCP-side HTTP request."),
			mcp.WithString("pageId", mcp.Description("Stable Web Fuzzer tab id from create_web_fuzzer_tab or query_web_fuzzer_tabs"), mcp.Required()),
			mcp.WithNumber("minDelaySeconds", mcp.Description("Override random delay for this execution only; supply both bounds, with 0 <= min <= max. Omit both to use the tab settings. Requires a Yakit frontend supporting execution delay overrides"), mcp.Min(0)),
			mcp.WithNumber("maxDelaySeconds", mcp.Description("Maximum random delay in seconds for this execution only; supply together with minDelaySeconds. Set both to 0 to disable delay"), mcp.Min(0)),
			mcp.WithNumber("timeoutSeconds", mcp.Description("Maximum seconds to wait for the UI task to finish"), mcp.Default(60), mcp.Min(1), mcp.Max(300)),
		), handleExecuteWebFuzzerTab),
		WithTool(mcp.NewTool("query_web_fuzzer_execution_result",
			mcp.WithDescription("Read the persisted summary for one completed Web Fuzzer task. Returns response metadata only; use the visible Web Fuzzer UI and screenshot for full response bodies."),
			mcp.WithNumber("taskId", mcp.Description("Completed taskId returned by execute_web_fuzzer_tab"), mcp.Required(), mcp.Min(1)),
			mcp.WithNumber("limit", mcp.Description("Maximum response summaries to return"), mcp.Default(10), mcp.Min(1), mcp.Max(100)),
		), handleQueryWebFuzzerExecutionResult),
		WithTool(mcp.NewTool("create_web_fuzzer_tabs",
			mcp.WithDescription("Create one or more NEW Web Fuzzer tabs in one operation and one Yakit push. "+
				"Prefer this tool when users want to reproduce a vulnerability or inspect exploit steps: "+
				"create one clearly named tab per meaningful HTTP step and group the flow for interactive review and reruns. "+
				"Before creating a group, call query_web_fuzzer_tabs with kind=group, inspect usedGroupColors and availableGroupColors, "+
				"then independently choose an unused preset or a distinct custom #RRGGBB color that fits the request context. "+
				"Omit group fields for standalone tabs. Use targetGroupId to append to an EXISTING group (a missing ID is an error). "+
				"Use groupName without any group ID to create a NEW non-empty group. "+
				"Example append: {targetGroupId:'existing-group-id',tabs:[{tabName:'01 Inspect response',request:'GET / HTTP/1.1\\r\\nHost: example.test\\r\\n\\r\\n',isHttps:false}]}. "+
				"To move existing tabs use move_web_fuzzer_tabs. Creation persists data; UI synchronization is asynchronous"),
			mcp.WithStructArray("tabs", []mcp.PropertyOption{
				mcp.Description("Web Fuzzer tabs to create, in display order"),
				mcp.Required(),
			},
				mcp.WithString("request", mcp.Description("Raw HTTP request packet"), mcp.Required()),
				mcp.WithBool("isHttps", mcp.Description("Whether this request uses HTTPS"), mcp.Required()),
				mcp.WithString("tabName", mcp.Description("Short display name describing the HTTP step's purpose; for multi-step flows use ordered names such as '01 Login' and '02 Fetch profile'. Defaults to MCP Web Fuzzer N when omitted")),
				mcp.WithString("pageId", mcp.Description("Optional stable page id; normally omit")),
				mcp.WithString("proxy", mcp.Description("Comma-separated proxy URLs")),
				mcp.WithNumber("concurrent", mcp.Description("Number of concurrent requests"), mcp.Min(1)),
				mcp.WithNumber("minDelaySeconds", mcp.Description("Minimum random delay in seconds; must not exceed maxDelaySeconds"), mcp.Min(0)),
				mcp.WithNumber("maxDelaySeconds", mcp.Description("Maximum random delay in seconds; both bounds default to 0 (no delay)"), mcp.Min(0)),
				mcp.WithString("hotPatchCode", mcp.Description("Hot patch yak code")),
				mcp.WithString("actualAddr", mcp.Description("Actual address if different from Host header")),
			),
			mcp.WithString("groupName",
				mcp.Description("Short purpose-oriented label for a NEW group; prefer 2-12 characters and never use a sentence, e.g. 'Login flow'. Mutually exclusive with targetGroupId/groupId. Names do not identify existing groups"),
				mcp.MaxLength(yakit.WebFuzzerGroupNameMaxLength),
			),
			mcp.WithString("targetGroupId", mcp.Description("Existing current-workspace group ID. Never creates a missing group. Omit groupName when appending")),
			mcp.WithString("groupId", mcp.Description("Legacy alias for targetGroupId; existing groups only")),
			mcp.WithString("groupColor",
				mcp.Description("Recommended for a NEW group: inspect query_web_fuzzer_tabs usedGroupColors and availableGroupColors first, then choose an unused preset or a distinct custom #RRGGBB color that fits the request context. Omitted uses the default. Does not recolor an existing group"),
				mcp.Pattern(yakit.WebFuzzerGroupColorPattern()),
			),
			mcp.WithBool("openFlag", mcp.Description("Switch to Web Fuzzer and focus the newly created batch"), mcp.Default(true)),
		), handleCreateWebFuzzerTabs),
		WithTool(mcp.NewTool("query_web_fuzzer_tabs",
			mcp.WithDescription("Legacy combined query for the persisted current workspace, including groups, tabs, usedGroupColors, availableGroupColors and recommendedGroupColor. "+
				"Call with kind=group before creating or recoloring a group to fit the existing visual organization. "+
				"For other queries prefer get_web_fuzzer_tab/get_web_fuzzer_group/list_web_fuzzer_tabs/list_web_fuzzer_groups/get_web_fuzzer_workspace; query current stable IDs before updating, deleting, moving or regrouping existing items. "+
				"Excludes saved-only configurations and execution history. Unsaved editor drafts and UI synchronization may differ"),
			mcp.WithStringArray("pageIds", mcp.Description("Optional exact page or group ids")),
			mcp.WithString("kind", mcp.Description("Filter result kind"), mcp.Enum("all", "tab", "group"), mcp.Default("all")),
			mcp.WithString("nameContains", mcp.Description("Optional case-insensitive display-name filter")),
			mcp.WithString("groupId", mcp.Description("Optional group id; returns tabs currently in that group")),
			mcp.WithBool("includeRequest", mcp.Description("Include complete request and tab execution settings; false keeps the result compact"), mcp.Default(false)),
		), handleQueryWebFuzzerTabs),
		WithTool(mcp.NewTool("update_web_fuzzer_tab",
			mcp.WithDescription("Partially update one existing Web Fuzzer tab while preserving unspecified settings. Use targetGroupId to move it into a group, or \"0\" to ungroup it"),
			mcp.WithString("pageId", mcp.Description("Stable tab id from query_web_fuzzer_tabs"), mcp.Required()),
			mcp.WithString("tabName", mcp.Description("New short display name describing the HTTP step's purpose; retain meaningful step ordering within a flow")),
			mcp.WithString("request", mcp.Description("New raw HTTP request packet")),
			mcp.WithBool("isHttps", mcp.Description("Whether the request uses HTTPS")),
			mcp.WithString("proxy", mcp.Description("New comma-separated proxy URLs; empty string clears proxies")),
			mcp.WithNumber("concurrent", mcp.Description("New concurrency; must be at least 1"), mcp.Min(1)),
			mcp.WithNumber("minDelaySeconds", mcp.Description("New minimum random delay in seconds; omitted bounds keep their current values, and min must not exceed max"), mcp.Min(0)),
			mcp.WithNumber("maxDelaySeconds", mcp.Description("New maximum random delay in seconds; set both bounds to 0 to disable delay"), mcp.Min(0)),
			mcp.WithString("hotPatchCode", mcp.Description("New hot patch yak code; empty string clears it")),
			mcp.WithString("actualAddr", mcp.Description("New actual address; empty string clears it")),
			mcp.WithString("targetGroupId", mcp.Description("Destination group id, or 0 to remove the tab from its group")),
			mcp.WithNumber("sort", mcp.Description("Optional 1-based display order"), mcp.Min(1)),
			mcp.WithBool("openFlag", mcp.Description("Switch to Web Fuzzer and focus the changed tab"), mcp.Default(false)),
		), handleUpdateWebFuzzerTab),
		WithTool(mcp.NewTool("delete_web_fuzzer_tabs",
			mcp.WithDescription("Delete existing Web Fuzzer tabs by stable pageId. Empty groups left by the deletion are removed automatically. Use manage_web_fuzzer_tab_group to delete a group"),
			mcp.WithStringArray("pageIds", mcp.Description("Tab ids from query_web_fuzzer_tabs"), mcp.Required()),
		), handleDeleteWebFuzzerTabs),
		WithTool(mcp.NewTool("manage_web_fuzzer_tab_group",
			mcp.WithDescription("Legacy group management. Prefer create_web_fuzzer_group, update_web_fuzzer_group, move_web_fuzzer_tabs and delete_web_fuzzer_group. "+
				"Prefer grouped tabs to present multi-step vulnerability reproduction or exploit details; keep group names short and purpose-oriented. "+
				"Call query_web_fuzzer_tabs first to obtain current stable IDs and inspect usedGroupColors; independently choose an unused preset or distinct custom #RRGGBB color that fits the request context. "+
				"A group must contain at least one tab. Removing or moving its last tab deletes the empty group. Create rejects existing IDs; it never appends to an existing group"),
			mcp.WithString("action", mcp.Description("Group operation"), mcp.Enum("create", "update", "delete"), mcp.Required()),
			mcp.WithString("groupId", mcp.Description("Existing group id for update/delete; optional custom id for create")),
			mcp.WithString("groupName",
				mcp.Description("Required for create and optional for rename; prefer 2-12 characters, describe only the request purpose, and never use a sentence"),
				mcp.MaxLength(yakit.WebFuzzerGroupNameMaxLength),
			),
			mcp.WithStringArray("tabIds", mcp.Description("Existing tab ids used by create or update membership")),
			mcp.WithString("mode", mcp.Description("How update applies tabIds"), mcp.Enum("add", "remove", "replace"), mcp.Default("add")),
			mcp.WithString("color",
				mcp.Description("Recommended for create and optional for update. After checking query_web_fuzzer_tabs usedGroupColors and availableGroupColors, choose an unused preset or a distinct custom #RRGGBB color. Creation uses the default when omitted"),
				mcp.Pattern(yakit.WebFuzzerGroupColorPattern()),
			),
			mcp.WithBool("expand", mcp.Description("Whether the group is expanded")),
			mcp.WithBool("deleteTabs", mcp.Description("For delete only: delete child tabs instead of moving them out of the group"), mcp.Default(false)),
			mcp.WithBool("openFlag", mcp.Description("Switch to Web Fuzzer after the operation"), mcp.Default(false)),
		), handleManageWebFuzzerTabGroup),
		webFuzzerWorkspaceTools(),
	)
}

func handleHTTPFuzzer(s *MCPServer) server.ToolHandlerFunc {
	return func(
		ctx context.Context,
		request mcp.CallToolRequest,
	) (*mcp.CallToolResult, error) {
		var req ypb.FuzzerRequest
		decoder, err := mapstructure.NewDecoder(&mapstructure.DecoderConfig{
			DecodeHook: decodeHook,
			Result:     &req,
		})
		if err != nil {
			return nil, utils.Wrap(err, "BUG: new map structure decoder error")
		}
		err = decoder.Decode(request.Params.Arguments)
		if err != nil {
			return nil, utils.Wrap(err, "invalid argument")
		}
		var progressToken mcp.ProgressToken
		meta := request.Params.Meta
		if meta != nil {
			progressToken = meta.ProgressToken
		}
		stream, err := s.grpcClient.HTTPFuzzer(ctx, &req)
		if err != nil {
			return nil, utils.Wrap(err, "failed to start http fuzzer")
		}
		req.DisableHotPatch = true

		results := make([]any, 0, 4)
		for {
			rsp, err := stream.Recv()
			if err != nil {
				if !errors.Is(err, io.EOF) {
					results = append(results, mcp.TextContent{
						Type: "text",
						Text: fmt.Sprintf("[Error] %v", err),
					})
				}
				break
			}
			m := map[string]any{
				"host":                rsp.Host,
				"request":             string(rsp.RequestRaw),
				"response":            string(rsp.ResponseRaw),
				"durationMs":          rsp.TotalDurationMs,
				"firstByteDurationMs": rsp.FirstByteDurationMs,
			}
			if rsp.Discard {
				m["discard"] = true
			}
			if !rsp.Ok {
				m["ok"] = false
				m["err"] = rsp.Reason
			}
			if len(rsp.Payloads) > 0 {
				m["payloads"] = rsp.Payloads
			}
			if rsp.IsTooLargeResponse {
				m["isTooLargeResponse"] = true
				m["large_response_header_file"] = rsp.TooLargeResponseHeaderFile
				m["large_response_body_file"] = rsp.TooLargeResponseBodyFile
			}
			contentBytes, err := json.Marshal(m)
			content := string(contentBytes)
			if err == nil {
				results = append(results, mcp.TextContent{
					Type: "text",
					Text: content,
				})
				s.notificationServer(ctx).SendNotificationToClient("http_fuzzer/info", map[string]any{
					"content":       content,
					"progressToken": progressToken,
				})
			}

		}
		if len(results) == 0 {
			results = append(results, mcp.TextContent{
				Type: "text",
				Text: "[System] HTTP Fuzzer completed with no output",
			})
		}

		return NewCommonCallToolResult(results)
	}
}
