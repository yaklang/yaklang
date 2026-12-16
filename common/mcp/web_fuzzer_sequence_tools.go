package mcp

import "github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"

func webFuzzerSequencePage(tool *mcp.Tool) {
	mcp.WithNumber("offset", mcp.Description("Start at 0. Copy nextOffset until absent. Restart at 0 if workspaceRevision changes."),
		mcp.Default(0), mcp.Min(0))(tool)
	mcp.WithNumber("limit", mcp.Description("Maximum items on this page, 1 to 500. Defaults to 50."),
		mcp.Default(50), mcp.Min(1), mcp.Max(500))(tool)
}

func webFuzzerRequiredStepID() mcp.ToolOption {
	return mcp.WithString("stepId",
		mcp.Description("Exact stepId from get_web_fuzzer_sequence. Each occurrence has its own ID."), mcp.Required())
}

func webFuzzerStepLabel() mcp.ToolOption {
	return mcp.WithString("name",
		mcp.Description("Single-line display name, 1 to 20 UTF-16 code units."), mcp.MaxLength(20), mcp.Required())
}

func listWebFuzzerSequencesOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Find groups with saved Sequences, including drafts. Empty groups and automatic editor placeholders " +
				"are excluded. Each item has groupId, groupName, stepCount and draftCount. Returns total, " +
				"workspaceRevision and nextOffset when more groups remain.",
		),
		webFuzzerSequencePage,
	}
}

func getWebFuzzerSequenceOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Inspect one group's saved step order. stepCount and draftCount cover all pages. Follow nextOffset " +
				"at one workspaceRevision before reporting the full order. An existing group can have zero steps. " +
				"Each stepId has its own name and saved inheritCookies/inheritVariables. Repeated tabIds share " +
				"one tab. draft=true has an empty tabId. Look up each tabId in this page's tabsById for its current " +
				"tabName or unresolvedTab=true if missing from the group. Optional ruleCounts summarizes saved params, " +
				"extractors and matchers. Missing counts are unknown. Counts cannot establish values or matches.",
		),
		webFuzzerSequencePage,
		webFuzzerRequiredGroupID(),
	}
}

func createWebFuzzerSequenceDraftOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Create the first named, unbound draft in an existing group. Rejects an existing Sequence. " +
				"Returns groupId, stepId and stepCount.",
		),
		webFuzzerRequiredGroupID(),
		webFuzzerStepLabel(),
	}
}

func addWebFuzzerSequenceDraftStepOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Append a named, unbound row to a saved Sequence. Returns groupId, stepId and stepCount.",
		),
		webFuzzerRequiredGroupID(),
		webFuzzerStepLabel(),
	}
}

func moveWebFuzzerSequenceDraftStepOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Move one unbound draft within the group. Bound steps keep their relative order. Returns " +
				"groupId, stepId and stepCount.",
		),
		webFuzzerRequiredGroupID(),
		webFuzzerRequiredStepID(),
		mcp.WithString("beforeStepId",
			mcp.Description(
				"Existing step in this group to place the draft before. Omit to move it to the end.",
			)),
	}
}

func removeWebFuzzerSequenceStepOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Remove one occurrence by stepId. Removing the last step clears the Sequence. Tabs, group and " +
				"history remain. Returns groupId, stepId and stepCount.",
		),
		webFuzzerRequiredGroupID(),
		webFuzzerRequiredStepID(),
		mcp.WithBool("confirm", mcp.Description("Must be true to remove this step."), mcp.Required()),
	}
}

func renameWebFuzzerSequenceStepOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Rename one saved step. Its tab, order and settings stay unchanged. Returns groupId, stepId " +
				"and stepCount.",
		),
		webFuzzerRequiredGroupID(),
		webFuzzerRequiredStepID(),
		webFuzzerStepLabel(),
	}
}

func clearWebFuzzerSequenceOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Remove all saved Sequence steps from one group. This discards step labels and settings. The " +
				"group, tabs and history remain. Returns groupId.",
		),
		webFuzzerRequiredGroupID(),
		mcp.WithBool("confirm",
			mcp.Description("Must be true to confirm removal of every saved step in this group."), mcp.Required()),
	}
}

func setWebFuzzerSequenceOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Create or replace the complete ordered Sequence in an existing group. Repeated tab IDs are " +
				"allowed. Copy an existing stepId to retain its identity and settings, or omit it to create a " +
				"new occurrence. Omitted old steps are removed. Tabs must belong to the group. Returns groupId " +
				"and stepCount. Read get_web_fuzzer_sequence after saving to obtain generated IDs.",
		),
		webFuzzerRequiredGroupID(),
		mcp.WithStructArray("steps",
			[]mcp.PropertyOption{mcp.Description("Nonempty ordered list of step occurrences."), mcp.Required(), webFuzzerNonEmptyArray},
			mcp.WithString("stepId",
				mcp.Description("Optional existing stepId from this group's saved Sequence.")),
			webFuzzerRequiredTabID(),
			mcp.WithString("name",
				mcp.Description(
					"Optional display name, 1-20 UTF-16 code units. Preserves an existing label or defaults to "+
						"Step N.",
				),
				mcp.MaxLength(20)),
			mcp.WithBool("inheritCookies",
				mcp.Description("Inherit the previous response's cookies. Defaults to true for new steps.")),
			mcp.WithBool("inheritVariables",
				mcp.Description(
					"Inherit variables extracted by the previous step. Defaults to true for new steps.",
				))),
	}
}

func focusWebFuzzerSequenceOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Show a saved Sequence and select one step in Yakit. Returns groupId, stepId, " +
				"workspaceRevision and uiSync after the editor confirms selection. No HTTP request is sent.",
		),
		webFuzzerRequiredGroupID(),
		mcp.WithString("stepId", mcp.Description("Saved step to select. Omit for the first step.")),
	}
}
