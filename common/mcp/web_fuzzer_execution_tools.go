package mcp

import "github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"

func executeWebFuzzerTabOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Runs one existing tab. Each call starts a new execution. Returns taskId, tabId, executionId, " +
				"elapsedMs, ok, reason and response counts. Completion alone does not mean every response " +
				"succeeded. Sent requests may already have taken effect.",
		),
		webFuzzerRequiredTabID(),
		mcp.WithNumber("minDelaySeconds",
			mcp.Description(
				"Override delay for this execution only. Supply both bounds with 0 <= min <= max. Omit both to "+
					"use the tab's settings.",
			),
			mcp.Min(0)),
		mcp.WithNumber("maxDelaySeconds",
			mcp.Description(
				"Maximum random delay for this execution only; must be supplied together with minDelaySeconds. "+
					"Both must be finite and 0 <= min <= max. Set both to 0 to disable delay without changing "+
					"saved settings.",
			),
			mcp.Min(0)),
		mcp.WithNumber("timeoutSeconds",
			mcp.Description(
				"Time limit in seconds, 1-300, default 60. See the tool description for timeout behavior in "+
					"this mode.",
			),
			mcp.Default(60), mcp.Min(1), mcp.Max(300)),
	}
}

func executeWebFuzzerSequenceOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Runs saved steps in order with their cookie and variable inheritance settings. Unbound drafts " +
				"or invalid tab references reject the call before sending. Returns executionId, " +
				"workspaceRevision, counts, up to 10 response summaries and steps with stepId, tabId, taskIds, " +
				"status and reason. One step can have zero or multiple taskIds. Check status by stepId, even " +
				"when ok=true. completed confirms completion only. skipped means no upstream output " +
				"(operation=completed_with_skips). failed or not_executed makes ok=false. Missing results " +
				"alone produce operation=incomplete. Never infer a matcher hit from completion or retry " +
				"automatically after a timeout. Sent requests may already have taken effect.",
		),
		webFuzzerRequiredGroupID(),
		mcp.WithNumber("timeoutSeconds",
			mcp.Description(
				"Time limit for the entire engine run after snapshot capture, 1-300 seconds, default 60.",
			),
			mcp.Min(1), mcp.Max(300), mcp.Default(60)),
	}
}

func queryWebFuzzerExecutionResultOptions() []mcp.ToolOption {
	return []mcp.ToolOption{
		mcp.WithDescription(
			"Read persisted response metadata for a completed task without rerunning requests. Returns " +
				"JSON in content[0].text with taskId, ok, reason, " +
				"totalResponses/successResponses/failedResponses, returnedResponses and responses (responseId, " +
				"ok, statusCode, durationMs, url, storedBytes). Counts cover the task. nextAfterResponseId indicates another page. " +
				"Bodies, extracted values and matcher results are omitted from this list; use get_web_fuzzer_response with a returned responseId for details. One taskId covers only that task. " +
				"A missing task ID is an error.",
		),
		mcp.WithNumber("taskId",
			mcp.Description("Positive numeric ID of a completed task in this project."), mcp.Required(), mcp.Min(1)),
		mcp.WithNumber("limit",
			mcp.Description(
				"Maximum response summaries to return in stored response ID order, 1-100; default 10. "+
					"returnedResponses is the size of this page.",
			),
			mcp.Default(10), mcp.Min(1), mcp.Max(100)),
		mcp.WithNumber("afterResponseId",
			mcp.Description("Start at zero. Copy nextAfterResponseId from this task in this project until absent."),
			mcp.Default(0), mcp.Min(0)),
	}
}
