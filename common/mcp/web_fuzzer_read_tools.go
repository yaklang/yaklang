package mcp

import "github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"

const (
	webFuzzerRuleSummary = "Tab ruleCounts lists the number of saved params, extractors and matchers. " +
		"Missing counts mean unknown. A nonzero count does not confirm variable extraction."
	webFuzzerReadResult = " Returns JSON in content[0].text with source='live-cache' and invalidItems diagnostics; nodes " +
		"have kind='tab' or 'group' and stable IDs."
	webFuzzerColorOverviewDescription = " colorOverview covers ALL current groups, even on a filtered page: groupColorPalette, " +
		"usedGroupColors, availableGroupColors, groupColorUsage (counts and group IDs/names), " +
		"recommendedGroupColor and customGroupColorFormat. The recommendation uses an unused preset " +
		"first, otherwise the least-used preset; a distinct custom color remains possible."
	webFuzzerReadContext = " Reads the current saved workspace and returns workspaceRevision. Closed configurations and " +
		"execution history are excluded." + webFuzzerReadResult
)

func webFuzzerListParams(tool *mcp.Tool) {
	mcp.WithString("nameContains",
		mcp.Description(
			"Optional case-insensitive substring match on display names; combined with ID and scope "+
				"filters using AND",
		))(tool)
	mcp.WithNumber("limit",
		mcp.Description(
			"Maximum items in this page, 1-500; defaults to 100. total is the full filtered count, not "+
				"this page size.",
		),
		mcp.Default(100), mcp.Min(1), mcp.Max(500))(tool)
	mcp.WithString("cursor",
		mcp.Description(
			"Opaque nextCursor from the preceding page. Omit for the first page; copy it without parsing. "+
				"Keep scope, groupId, ID/name filters and includeRequest unchanged. No nextCursor means "+
				"finished. Restart after modifying the workspace.",
		))(tool)
}

func getWebFuzzerWorkspaceOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Read the workspace tree as nodes: root tabs and group summaries, with nested tabs arrays at " +
				"depth=2. Node kinds are explicit; requests are omitted. More than 1000 total nodes is an " +
				"error, not a truncated tree; use paginated lists instead. " +
				webFuzzerRuleSummary + webFuzzerColorOverviewDescription + webFuzzerReadContext,
		),
		mcp.WithNumber("depth",
			mcp.Description(
				"1: root tabs and group summaries only; 2 (default): also include each group's tabs. No deeper "+
					"nesting is supported.",
			),
			mcp.Default(2), mcp.Min(1), mcp.Max(2)),
	}
}

func listWebFuzzerTabsOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"List tabs in display order. Returns items, total and nextCursor when more items remain; an " +
				"unmatched filter returns an empty items array. Follow nextCursor until absent to retrieve all " +
				"matching tabs. Requests are omitted unless includeRequest=true. This is a metadata query, not " +
				"an execution-history query. " + webFuzzerRuleSummary + webFuzzerReadContext,
		),
		webFuzzerListParams,
		mcp.WithStringArray("tabIds",
			mcp.Description(
				"Optional tab ID filter, combined with scope and name filters using AND; omit or pass [] for "+
					"no ID filter. Unknown IDs produce no matching items.",
			)),
		mcp.WithString("scope",
			mcp.Description(
				"all (default): every tab, including grouped tabs; ungrouped: root tabs only; group: members "+
					"of the required groupId. Groups themselves are never included.",
			),
			mcp.Enum("all", "ungrouped", "group"), mcp.Default("all")),
		mcp.WithString("groupId",
			mcp.Description(
				"Existing group ID, required for scope=group. Omit for scope=all/ungrouped; use "+
					"scope=ungrouped rather than groupId=0.",
			)),
		mcp.WithBool("includeRequest",
			mcp.Description(
				"False (default) returns summaries; true also includes raw request, proxy URLs (an array), "+
					"concurrent, delay bounds, hotPatchCode and actualAddr.",
			),
			mcp.Default(false)),
	}
}

func getWebFuzzerTabOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Read one tab and common settings without sending a request. Returns node with tabId, " +
				"name, parent groupId ('0' for root), sort, requestLine and isHttps, plus settings when " +
				"includeRequest=true. includeExtractors=true returns the saved extractor definitions independently of includeRequest. " +
				"Use includeParams/includeMatchers/includeSettings for variable definitions, matcher groups and saved advanced settings. Definitions are omitted by default. A missing ID or a group ID is an error. " + webFuzzerRuleSummary +
				" proxyCount and hasHotPatchCode are also available with includeRequest=false." + webFuzzerReadContext,
		),
		webFuzzerRequiredTabID(),
		mcp.WithBool("includeParams", mcp.Default(false), mcp.Description("Return node.params variable definitions, including values and types. [] means none; omitted if tab configuration is missing.")),
		mcp.WithBool("includeMatchers", mcp.Default(false), mcp.Description("Return node.matchers in the Yakit group/condition format. [] means none; omitted if tab configuration is missing.")),
		mcp.WithBool("includeSettings", mcp.Default(false), mcp.Description("Return node.settings with saved advanced overrides, using the write schema. Missing fields use editor/engine/profile defaults; reading does not execute code.")),
		mcp.WithBool("includeExtractors", mcp.Default(false), mcp.Description("Return node.extractors in the saved Yakit format, including expressions. [] means no saved rules. Absent means tab configuration is missing. Reading rules does not execute them.")),
		mcp.WithBool("includeRequest",
			mcp.Description(
				"True (default) includes the request, proxy URLs, concurrent, delay bounds, hotPatchCode and actualAddr. "+
					"False returns a compact summary.",
			),
			mcp.Default(true)),
	}
}

func listWebFuzzerGroupsOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"List group summaries with groupId, name, color, expand, sort and tabCount. Returns items, " +
				"total and nextCursor when more items remain; an unmatched filter returns an empty items array." +
				webFuzzerColorOverviewDescription + webFuzzerReadContext,
		),
		webFuzzerListParams,
		mcp.WithStringArray("groupIds",
			mcp.Description(
				"Optional group ID filter, combined with nameContains using AND; omit or pass [] for no ID "+
					"filter. Unknown IDs produce no matching items.",
			)),
	}
}

func getWebFuzzerGroupOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Read one group's metadata. Returns node with groupId, name, color, expand, sort and tabCount; " +
				"it does not inline members. Use list_web_fuzzer_tabs with scope=group to page through all " +
				"members. A missing ID or a tab ID is an error." + webFuzzerReadContext,
		),
		webFuzzerRequiredGroupID(),
	}
}
