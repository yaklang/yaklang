package mcp

import "github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"

const webFuzzerRuleEditNote = "Tab creation and updates accept params, extractors and matchers. Omitted lists are preserved, and [] clears them. " +
	"Advanced settings are patched field by field. Set settings.disableHotPatch=false to enable saved hotPatchCode."

func createWebFuzzerTabsOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Create one or more new tabs in display order. Returns tabIds and, when appending, groupId and " +
				"groupName. Omit targetGroupId for root tabs. A supplied group must exist. New groups are " +
				"created with create_web_fuzzer_group. " + webFuzzerRuleEditNote,
		),
		mcp.WithStructArray("tabs",
			[]mcp.PropertyOption{mcp.Required(), webFuzzerNonEmptyArray, mcp.Description(
				"One or more new request objects, in display order. Each requires request and isHttps; a " +
					"single-tab call uses an array of length one.",
			)},
			webFuzzerNewTabOptions()...),
		mcp.WithString("targetGroupId",
			mcp.Description(
				"Destination existing group ID from list_web_fuzzer_groups. Omit (or use '0') for root tabs. A "+
					"missing group is an error; use create_web_fuzzer_group to create one.",
			)),
	}
}

func createWebFuzzerGroupOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Create one top-level group and return groupId, groupName and tabIds. Supply either tabIds for " +
				"existing tabs or initialTabs for new ones. Moving the last tab out of a group removes that " +
				"group. " + webFuzzerRuleEditNote,
		),
		webFuzzerGroupName(mcp.Required()),
		mcp.WithString("groupId",
			mcp.Description(
				"Optional custom NEW group ID; normally omit to generate one. Must end with the literal suffix "+
					"group, e.g. login-group. IDs present in current or saved configurations are rejected.",
			)),
		webFuzzerGroupColor(),
		mcp.WithBool("expand", mcp.Description("Initial group expansion state. Defaults to true."), mcp.Default(true)),
		mcp.WithStringArray("tabIds",
			mcp.Description(
				"Non-empty, unique existing tab IDs in the desired member order. These tabs are moved, not "+
					"copied. Mutually exclusive with initialTabs.",
			), webFuzzerNonEmptyArray),
		mcp.WithStructArray("initialTabs",
			[]mcp.PropertyOption{mcp.Description(
				"Non-empty new request objects in member order; each requires request and isHttps. Supports " +
					"the same execution settings as create_web_fuzzer_tabs. Mutually exclusive with tabIds.",
			), webFuzzerNonEmptyArray},
			webFuzzerNewTabOptions()...),
		func(tool *mcp.Tool) {
			tool.InputSchema.AllOf = []any{map[string]any{"oneOf": []any{
				map[string]any{"required": []string{"tabIds"}, "not": map[string]any{"required": []string{"initialTabs"}}},
				map[string]any{"required": []string{"initialTabs"}, "not": map[string]any{"required": []string{"tabIds"}}},
			}}}
		},
	}
}

func updateWebFuzzerTabOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		webFuzzerExtractorsOption(),
		webFuzzerParamsOption(), webFuzzerMatchersOption(), webFuzzerSettingsOption(),
		mcp.WithDescription(
			"Partially update an existing tab without executing it. Omitted fields are preserved; send " +
				"only fields you intend to change. Do not use this tool to create a missing tab. Use " +
				"move_web_fuzzer_tabs for membership changes, and set_web_fuzzer_group_tabs to reorder a " +
				"group's members. " + webFuzzerRuleEditNote,
		),
		webFuzzerRequiredTabID(),
		webFuzzerTabName(),
		mcp.WithString("request",
			mcp.Description(
				"Replacement complete HTTP request with CRLF line breaks; must not be empty. Omit to preserve "+
					"the existing request.",
			)),
		mcp.WithBool("isHttps",
			mcp.Description(
				"Set true for HTTPS or false for HTTP; omission preserves the current value.",
			)),
		mcp.WithString("proxy",
			mcp.Description(
				"Replacement comma-separated proxy URLs, e.g. http://127.0.0.1:8080. Empty string clears "+
					"per-tab proxies; omission preserves them.",
			)),
		mcp.WithNumber("concurrent",
			mcp.Description(
				"New positive integer request concurrency; omission preserves the current value.",
			),
			mcp.Min(1)),
		mcp.WithNumber("minDelaySeconds",
			mcp.Description(
				"New minimum random delay in seconds; omitted retains the existing minimum. Must be finite and "+
					"satisfy 0 <= min <= max.",
			),
			mcp.Min(0)),
		mcp.WithNumber("maxDelaySeconds",
			mcp.Description(
				"New maximum random delay in seconds; omitted retains the existing maximum. Must remain >= the "+
					"minimum. Set both bounds to 0 to disable delay.",
			),
			mcp.Min(0)),
		mcp.WithString("hotPatchCode",
			mcp.Description(
				"Replacement Yak source code, not a file path. Empty string clears the hot patch; omission "+
					"preserves it.",
			)),
		mcp.WithString("actualAddr",
			mcp.Description(
				"Replacement connection address, e.g. 127.0.0.1:8080. Empty string clears the override; "+
					"omission preserves it.",
			)),
		mcp.WithNumber("sort",
			mcp.Description(
				"Positive integer sort value within the current parent, not an insertion index and not a "+
					"request to renumber siblings. Omit to preserve order; use set_web_fuzzer_group_tabs for an "+
					"exact member order.",
			),
			mcp.Min(1)),
	}
}

func updateWebFuzzerGroupOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Change group metadata without changing membership. Omitted fields are preserved.",
		),
		webFuzzerRequiredGroupID(),
		webFuzzerGroupName(),
		webFuzzerGroupColor(),
		mcp.WithBool("expand",
			mcp.Description(
				"True expands the group, false collapses it; omission preserves its current state.",
			)),
	}
}

func setWebFuzzerGroupTabsOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Replace a group's ENTIRE membership with the non-empty tabIds list, in exactly that order. " +
				"Omitted former members move to the root; listed tabs move from their previous groups. " +
				"Reordering members does not reorder Sequence steps. Query all current members first. Empty source " +
				"groups are removed. For incremental moves use move_web_fuzzer_tabs.",
		),
		webFuzzerRequiredGroupID(),
		webFuzzerRequiredTabIDs(),
	}
}

func moveWebFuzzerTabsOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Move EXISTING tabs to an existing group, or targetGroupId='0' for the root, without copying " +
				"requests. Append newly moved tabs in the supplied order; tabs already at the destination " +
				"retain their position. Empty source groups are removed. Use set_web_fuzzer_group_tabs for " +
				"replacement or reordering.",
		),
		webFuzzerRequiredTabIDs(),
		mcp.WithString("targetGroupId",
			mcp.Description(
				"Destination existing group ID, or the literal string 0 to ungroup into the root. A missing "+
					"destination never creates a group.",
			),
			mcp.Required()),
	}
}

func closeWebFuzzerTabsOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Close existing tabs and delete their saved configurations. Remove groups left empty and clean " +
				"sequence references. Execution history is retained.",
		),
		webFuzzerRequiredTabIDs(),
	}
}

func deleteWebFuzzerGroupOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Delete a group. Explicitly choose tabDisposition: ungroup keeps members at the root; close " +
				"also closes them and deletes their saved configurations. Execution history is retained.",
		),
		webFuzzerRequiredGroupID(),
		mcp.WithString("tabDisposition",
			mcp.Description(
				"Required with no default: ungroup deletes only the container and keeps members at the root; "+
					"close deletes both the container and member configurations. Both retain execution history.",
			),
			mcp.Required(), mcp.Enum("ungroup", "close")),
	}
}
