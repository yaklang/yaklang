package mcp

import (
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

func webFuzzerNonEmptyArray(schema map[string]any) { schema["minItems"] = 1 }

func webFuzzerRequiredTabID() mcp.ToolOption {
	return mcp.WithString("tabId",
		mcp.Description("Existing tab ID returned as tabId by get/list tools or in tabIds by creation; "+
			"copy it exactly. A tab name or group ID is not a tab ID."),
		mcp.Required(),
	)
}

func webFuzzerRequiredGroupID() mcp.ToolOption {
	return mcp.WithString("groupId",
		mcp.Description("Existing group ID returned by create/get/list group tools; copy it exactly. "+
			"Names do not identify groups. '0' denotes the root and is not a group."),
		mcp.Required(),
	)
}

func webFuzzerRequiredTabIDs() mcp.ToolOption {
	return mcp.WithStringArray("tabIds",
		mcp.Description("Non-empty ordered list of existing tab IDs from list_web_fuzzer_tabs. "+
			"IDs must be unique and non-empty; group IDs and missing tabs are errors."),
		mcp.Required(),
		webFuzzerNonEmptyArray,
	)
}

func webFuzzerGroupName(opts ...mcp.PropertyOption) mcp.ToolOption {
	opts = append(opts,
		mcp.Description("Non-empty, purpose-oriented group label; prefer 2-12 characters and never use a sentence, "+
			"e.g. 'Login flow'. The hard limit is 24 characters. Names may repeat; IDs identify groups."),
		mcp.MaxLength(yakit.WebFuzzerGroupNameMaxLength),
	)
	return mcp.WithString("groupName", opts...)
}

func webFuzzerGroupColor() mcp.ToolOption {
	return mcp.WithString("color",
		mcp.Description("Preset name (purple, blue, lakeBlue, green, red, orange, bluePurple, grey) "+
			"or custom #RRGGBB such as #3A7AFE. "+
			"Inspect list_web_fuzzer_groups colorOverview first and independently choose an unused preset "+
			"or distinct custom color suited to the request context. Duplicate colors are allowed. "+
			"Creation defaults to purple when omitted; update preserves the color when omitted. "+
			"Recommendations are advisory, not automatically applied."),
		mcp.Pattern(yakit.WebFuzzerGroupColorPattern()),
	)
}

func webFuzzerTabName() mcp.ToolOption {
	return mcp.WithString("tabName",
		mcp.Description("Short purpose-oriented name for this HTTP step; "+
			"use ordered names such as '01 Login' and '02 Fetch profile' for multi-step flows. "+
			"Creation defaults to 'MCP Web Fuzzer N' when omitted; "+
			"provide a meaningful name for review and reruns."),
	)
}

// Both creation entry points expose the same request settings.
func webFuzzerNewTabOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		webFuzzerExtractorsOption(),
		webFuzzerParamsOption(), webFuzzerMatchersOption(), webFuzzerSettingsOption(),
		mcp.WithString("request",
			mcp.Description(
				"Complete non-empty HTTP request, including request line, Host header and CRLF header/body "+
					"separator. In JSON encode line breaks as \\r\\n. May contain fuzztags; creation stores the "+
					"request without sending it.",
			),
			mcp.Required()),
		mcp.WithBool("isHttps", mcp.Description("Whether the request uses HTTPS"), mcp.Required()),
		webFuzzerTabName(),
		mcp.WithString("tabId",
			mcp.Description(
				"Optional custom NEW tab ID; normally omit to generate one. Must be unused in both current and "+
					"saved configurations, not '0', and not end in 'group'. Never reuse an existing tab ID to "+
					"update it.",
			)),
		mcp.WithString("proxy",
			mcp.Description(
				"Comma-separated proxy URLs, e.g. http://127.0.0.1:8080. Omit for no per-tab proxy override",
			)),
		mcp.WithNumber("concurrent",
			mcp.Description(
				"Positive integer request concurrency. Omit to use Yakit's default, with no per-tab "+
					"concurrency override stored.",
			),
			mcp.Min(1)),
		mcp.WithNumber("minDelaySeconds",
			mcp.Description(
				"Minimum random delay in seconds; 0 <= min <= max. Omitted bounds default to 0.",
			),
			mcp.Min(0)),
		mcp.WithNumber("maxDelaySeconds",
			mcp.Description(
				"Maximum random delay in seconds; omitted defaults to 0 and must be >= minDelaySeconds. Set "+
					"both bounds to 0 for no delay.",
			),
			mcp.Min(0)),
		mcp.WithString("hotPatchCode",
			mcp.Description(
				"Optional Yak source code stored with this tab, not a file path; applied by Yakit when the tab "+
					"executes. Set settings.disableHotPatch=false to enable it",
			)),
		mcp.WithString("actualAddr",
			mcp.Description(
				"Optional connection address override, e.g. 127.0.0.1:8080; does not rewrite the request Host "+
					"header. Omit to use the request target",
			)),
	}
}
