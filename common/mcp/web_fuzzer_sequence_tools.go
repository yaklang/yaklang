package mcp

import (
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
)

func webFuzzerSequencePage(tool *mcp.Tool) {
	mcp.WithNumber("offset", mcp.Description("Number of saved items to skip. Defaults to zero."), mcp.Min(0))(tool)
	mcp.WithNumber("limit", mcp.Description("Page size from 1 to 500. Defaults to 50."), mcp.Min(1), mcp.Max(500))(tool)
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
			"List saved, nonempty Sequences in open groups. Returns items with groupId, groupName and " +
				"stepCount, total and workspaceRevision. An empty view is not a saved Sequence.",
		),
		webFuzzerSequencePage,
	}
}

func getWebFuzzerSequenceOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Read one group's saved Sequence in display order. Returns stepCount, steps (stepId, name, " +
				"tabId, saved inheritCookies/inheritVariables) and workspaceRevision. Unbound drafts have " +
				"draft=true and an empty tabId. A tab can appear more than once. An existing group with no " +
				"saved steps returns an empty list.",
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
