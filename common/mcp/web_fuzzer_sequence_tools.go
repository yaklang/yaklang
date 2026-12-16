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
		mcp.Description("Exact stepId of the saved occurrence in this group. A tabId, name or row number cannot identify it."), mcp.Required())
}

func webFuzzerStepLabel() mcp.ToolOption {
	return mcp.WithString("name",
		mcp.Description("Single-line display name, 1 to 20 UTF-16 code units."), mcp.MaxLength(20), mcp.Required())
}

const webFuzzerSequenceStructure = "structureStatus covers the entire group. empty means no saved steps, " +
	"draft means unbound placeholders, invalid means missing or duplicate IDs (invalidStepIdCount) or " +
	"unresolved references (unresolvedTabCount), and bound means every step references a group tab. " +
	"Invalid references or IDs take priority over drafts. This checks structure only."

func listWebFuzzerSequencesOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Find groups with saved Sequences, including drafts. Empty groups and automatic editor placeholders " +
				"are excluded. Each item has groupId, groupName, stepCount and draftCount. Returns total, " +
				"workspaceRevision and nextOffset when more groups remain. " + webFuzzerSequenceStructure,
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
				"extractors and matchers. proxyCount and hasHotPatchCode summarize other saved settings. " +
				"Missing counts are unknown. Counts cannot establish values or matches. " + webFuzzerSequenceStructure,
		),
		webFuzzerSequencePage,
		webFuzzerRequiredGroupID(),
	}
}

func createWebFuzzerSequenceDraftOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Save a named placeholder only when the group has no saved steps. This creates a draft with no " +
				"tab and both inheritance flags off. Existing steps cause rejection. Returns groupId, stepId and stepCount.",
		),
		webFuzzerRequiredGroupID(),
		webFuzzerStepLabel(),
	}
}

func addWebFuzzerSequenceDraftStepOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Append a named placeholder when at least one step is already saved. The draft has no tab and " +
				"both inheritance flags off. Returns groupId, stepId and stepCount.",
		),
		webFuzzerRequiredGroupID(),
		webFuzzerStepLabel(),
	}
}

func moveWebFuzzerSequenceDraftStepOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Move one draft=true step within the group. A bound stepId is rejected. Bound steps keep their " +
				"relative order. Returns groupId, stepId and stepCount.",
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
			"Remove only the selected draft or bound step by stepId. Other occurrences of the same tab " +
				"remain. Removing the last step clears the Sequence. Tabs, group and history remain. " +
				"Returns groupId, stepId and stepCount.",
		),
		webFuzzerRequiredGroupID(),
		webFuzzerRequiredStepID(),
		mcp.WithBool("confirm", mcp.Description("Must be true to remove this step."), mcp.Required()),
	}
}

func renameWebFuzzerSequenceStepOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Change only the display name of one draft or bound step. The tab name, other occurrences, " +
				"order and settings stay unchanged. Returns groupId, stepId and stepCount.",
		),
		webFuzzerRequiredGroupID(),
		webFuzzerRequiredStepID(),
		webFuzzerStepLabel(),
	}
}

func clearWebFuzzerSequenceOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Remove all saved steps and drafts in one group. This discards step labels and settings. The " +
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
			"Create or replace the entire Sequence. Omitted steps and drafts are deleted. Never submit a " +
				"partial page as the full order. Review every page at one workspaceRevision before replacing. " +
				"Every row requires a tabId in this group. This operation cannot preserve unbound drafts. " +
				"Keep each retained stepId exactly once to preserve its label and flags. Tab order is unchanged. " +
				"Returns groupId and stepCount. Read back the saved steps for generated IDs.",
		),
		webFuzzerRequiredGroupID(),
		mcp.WithStructArray("steps",
			[]mcp.PropertyOption{
				mcp.Description("Complete nonempty order. A tabId may repeat. Keep read-only tabsById outside the edit."),
				mcp.Required(), webFuzzerNonEmptyArray,
			},
			mcp.WithString("stepId",
				mcp.Description("Keep an existing stepId from this group, including when binding a draft. Omit only for a new occurrence.")),
			webFuzzerRequiredTabID(),
			mcp.WithString("name",
				mcp.Description(
					"Optional display name, 1-20 UTF-16 code units. Preserves an existing label or defaults to "+
						"Step N.",
				),
				mcp.MaxLength(20)),
			mcp.WithBool("inheritCookies",
				mcp.Description("Inherit cookies from the previous step. Omission keeps the saved flag, including false on a draft. "+
					"New steps default to true.")),
			mcp.WithBool("inheritVariables",
				mcp.Description(
					"Inherit variables from the previous step. Does not define variables or extractors. "+
						"Omission keeps the saved flag. New steps default to true.",
				))),
	}
}

func focusWebFuzzerSequenceOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Show a saved step in Yakit for user review. Only uiSync=synced confirms selection. Returns " +
				"groupId, stepId, workspaceRevision and uiSync. No steps are edited and no HTTP request is sent.",
		),
		webFuzzerRequiredGroupID(),
		mcp.WithString("stepId", mcp.Description("Saved occurrence to select by stepId. Omit for the first step.")),
	}
}
