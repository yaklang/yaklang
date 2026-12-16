package mcp

import "strings"

type webFuzzerToolExample struct {
	Purpose   string
	Arguments string
}

// These examples are part of tools/list, not merely source-code documentation.
// Tests validate them against the wire schema and replay non-executing examples.
var webFuzzerToolExamples = map[string][]webFuzzerToolExample{
	"execute_web_fuzzer_sequence": {{"Execute the saved ordered steps", `{"groupId":"login-group","timeoutSeconds":60}`}},
	"set_web_fuzzer_sequence": {
		{"Keep both step IDs when binding the only draft in a two-step group", `{"groupId":"login-group","steps":[{"stepId":"step-1","tabId":"tab-login"},{"stepId":"draft-2","tabId":"tab-profile"}]}`},
	},
	"http_fuzzer": {
		{"Send directly without creating a UI tab", `{"request":"GET /status HTTP/1.1\r\nHost: example.test\r\n\r\n","isHttps":false,"fuzzTagMode":"close","concurrent":1}`},
	},
	"get_web_fuzzer_tab": {
		{"Read all editable rules and advanced settings", `{"tabId":"tab-login","includeParams":true,"includeMatchers":true,"includeExtractors":true,"includeSettings":true}`},
		{"Read extraction rules before replacing them", `{"tabId":"tab-login","includeRequest":false,"includeExtractors":true}`},
		{"Read the request and common settings", `{"tabId":"tab-login","includeRequest":true}`},
	},
	"get_web_fuzzer_group": {
		{"Read group metadata and count", `{"groupId":"login-group"}`},
	},
	"list_web_fuzzer_tabs": {
		{"First page of a group's complete requests", `{"scope":"group","groupId":"login-group","includeRequest":true,"limit":50}`},
		{"Find ungrouped tabs by name", `{"scope":"ungrouped","nameContains":"status","limit":20}`},
		{"Read specific tabs across groups", `{"tabIds":["tab-login","tab-profile"],"includeRequest":true}`},
	},
	"list_web_fuzzer_groups": {
		{"Find groups while inspecting global color usage", `{"nameContains":"Login","limit":50}`},
	},
	"edit_web_fuzzer_sequence_draft": {
		{"Add a draft to an empty or populated group", `{"groupId":"login-group","action":"add","name":"Review"}`},
		{"Move a draft before a row", `{"groupId":"login-group","action":"move","stepId":"draft-2","beforeStepId":"step-1"}`},
	},
	"remove_web_fuzzer_sequence_step": {{"Remove one saved row", `{"groupId":"login-group","stepId":"step-1","confirm":true}`}},
	"focus_web_fuzzer_sequence":       {{"Show a saved step in the editor", `{"groupId":"login-group","stepId":"step-1"}`}},
	"list_web_fuzzer_sequences": {
		{"List saved Sequences", `{"limit":20}`},
	},
	"get_web_fuzzer_sequence": {
		{"Inspect step labels and tab references", `{"groupId":"login-group"}`},
		{"Continue only if the previous page returned nextOffset=50", `{"groupId":"login-group","offset":50,"limit":50}`},
	},
	"rename_web_fuzzer_sequence_step": {
		{"Rename a saved step", `{"groupId":"login-group","stepId":"step-1","name":"Review"}`},
	},
	"clear_web_fuzzer_sequence": {
		{"Clear saved steps and retain the tabs", `{"groupId":"login-group","confirm":true}`},
	},
	"get_web_fuzzer_workspace": {
		{"Inspect the tree including group members", `{"depth":2}`},
	},
	"create_web_fuzzer_tabs": {
		{"Create one standalone tab without executing it", `{"tabs":[{"tabName":"01 Status","request":"GET /status HTTP/1.1\r\nHost: example.test\r\n\r\n","isHttps":false}]}`},
		{"Append a new tab to an existing group", `{"targetGroupId":"login-group","tabs":[{"tabName":"03 Confirm","request":"GET /confirm HTTP/1.1\r\nHost: example.test\r\n\r\n","isHttps":false,"proxy":"http://127.0.0.1:8080","concurrent":2,"minDelaySeconds":0.25,"maxDelaySeconds":0.75}]}`},
	},
	"create_web_fuzzer_group": {
		{"Create a named, colored flow with new requests", `{"groupName":"Login flow","color":"#3A7AFE","expand":true,"initialTabs":[{"tabName":"01 Login page","request":"GET /login HTTP/1.1\r\nHost: example.test\r\n\r\n","isHttps":false},{"tabName":"02 Profile","request":"GET /profile HTTP/1.1\r\nHost: example.test\r\n\r\n","isHttps":false}]}`},
		{"Move existing tabs into a new group", `{"groupName":"Review flow","tabIds":["tab-login","tab-profile"],"color":"green"}`},
	},
	"update_web_fuzzer_tab": {
		{"Define a variable and enable the saved hot patch", `{"tabId":"tab-login","params":[{"Key":"who","Value":"local","Type":"raw"}],"settings":{"disableHotPatch":false,"timeout":15,"noFollowRedirect":true}}`},
		{"Mark responses containing a token", `{"tabId":"tab-login","matchers":[{"filterMode":"onlyMatch","HitColor":"red","SubMatchers":[{"MatcherType":"word","Scope":"body","Group":["token"]}]}]}`},
		{"Extract a JSON response field for later steps", `{"tabId":"tab-login","extractors":[{"Name":"token","Type":"json","Scope":"body","Groups":[".token"]}]}`},
		{"Clear all extraction rules", `{"tabId":"tab-login","extractors":[]}`},
		{"Rename and clear a per-tab proxy without changing the request", `{"tabId":"tab-login","tabName":"01 Login baseline","proxy":""}`},
		{"Disable saved random delay", `{"tabId":"tab-login","minDelaySeconds":0,"maxDelaySeconds":0}`},
	},
	"update_web_fuzzer_group": {
		{"Rename, recolor and collapse a group", `{"groupId":"login-group","groupName":"Login retest","color":"#16A085","expand":false}`},
	},
	"set_web_fuzzer_group_tabs": {
		{"Set the complete member order", `{"groupId":"login-group","tabIds":["tab-profile","tab-login"]}`},
		{"Replace membership; omitted former members move to root", `{"groupId":"login-group","tabIds":["tab-login","tab-status"]}`},
	},
	"move_web_fuzzer_tabs": {
		{"Append an existing tab to a group", `{"tabIds":["tab-status"],"targetGroupId":"login-group"}`},
		{"Ungroup an existing tab without closing it", `{"tabIds":["tab-profile"],"targetGroupId":"0"}`},
	},
	"close_web_fuzzer_tabs": {
		{"Close specified tabs and remove their group if it becomes empty", `{"tabIds":["tab-login","tab-profile"]}`},
	},
	"delete_web_fuzzer_group": {
		{"Remove only the container and keep the tabs", `{"groupId":"login-group","tabDisposition":"ungroup"}`},
		{"Remove the container and close its tabs", `{"groupId":"login-group","tabDisposition":"close"}`},
	},
	"execute_web_fuzzer_tab": {
		{"Execute one existing tab", `{"tabId":"tab-login","timeoutSeconds":60}`},
		{"Execute once with delay disabled; saved settings are unchanged", `{"tabId":"tab-login","minDelaySeconds":0,"maxDelaySeconds":0,"timeoutSeconds":60}`},
	},
	"get_web_fuzzer_response": {{"Read a stored response and extracted values", `{"taskId":123,"responseId":456,"packet":"response","limitBytes":16384}`}},
	"query_web_fuzzer_execution_result": {
		{"Read summaries using the returned taskId", `{"taskId":42,"limit":10}`},
	},
}

func webFuzzerExampleDescription(name string, includeRevision bool) string {
	var description strings.Builder
	description.WriteString("\nExamples use placeholder IDs and values.\n")
	for _, example := range webFuzzerToolExamples[name] {
		args := example.Arguments
		if includeRevision {
			args = `{"expectedRevision":"<workspaceRevision>",` + strings.TrimPrefix(args, "{")
		}
		description.WriteString(example.Purpose + "\n" + args + "\n")
	}
	return description.String()
}
