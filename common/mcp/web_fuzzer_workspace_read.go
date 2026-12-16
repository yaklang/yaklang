package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/server"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

type webFuzzerReadArgs struct {
	Depth             int
	TabID             string
	GroupID           string
	IncludeRequest    *bool
	IncludeExtractors bool
	IncludeParams     bool
	IncludeMatchers   bool
	IncludeSettings   bool

	Scope        string
	TabIDs       []string
	GroupIDs     []string
	NameContains string
	Limit        int
	Cursor       string
}

type webFuzzerWorkspaceQuery func(*webFuzzerState, webFuzzerReadArgs) (map[string]any, error)

// All workspace reads use the same snapshot, version and cache diagnostics.
func handleReadWebFuzzerWorkspace(query webFuzzerWorkspaceQuery) ToolHandlerWrapperFunc {
	return func(s *MCPServer) server.ToolHandlerFunc {
		return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if err := s.ensureLocalClient(); err != nil {
				return nil, err
			}
			var args webFuzzerReadArgs
			if err := decodeWebFuzzerArguments(req.Params.Arguments, &args); err != nil {
				return nil, err
			}
			args.GroupID = strings.TrimSpace(args.GroupID)
			state, err := loadWebFuzzerState(ctx, s)
			if err != nil {
				return nil, err
			}
			result, err := query(state, args)
			if err != nil {
				return nil, err
			}
			result["source"] = "live-cache"
			result["invalidItems"] = state.Errors
			result["workspaceRevision"] = state.snapshot.Revision
			result["changedBy"] = state.snapshot.ChangedBy
			return NewCommonCallToolResult(result)
		}
	}
}

func getWebFuzzerTab(state *webFuzzerState, args webFuzzerReadArgs) (map[string]any, error) {
	tab, err := state.requireTab(args.TabID)
	if err != nil {
		return nil, err
	}
	includeRequest := boolArgumentDefault(args.IncludeRequest, true)
	node := state.recordSummary(tab, includeRequest)
	tab.addConfigFlags(node)
	if args.IncludeExtractors && tab.Item.PageParams != nil {
		rules := tab.Item.PageParams.Extractors
		if rules == nil {
			rules = []json.RawMessage{}
		}
		node["extractors"] = rules
	}
	if tab.Item.PageParams != nil {
		if args.IncludeParams {
			items := make([]yakit.WebFuzzerParamItem, 0)
			for _, p := range tab.Item.PageParams.Params {
				if p.Key != "" || p.Value != "" {
					items = append(items, p)
				}
			}
			node["params"] = items
		}
		if args.IncludeMatchers {
			items := tab.Item.PageParams.Matchers
			if items == nil {
				items = []json.RawMessage{}
			}
			node["matchers"] = items
		}
		if args.IncludeSettings {
			settings, err := savedWebFuzzerSettings(tab.Config.Config)
			if err != nil {
				return nil, err
			}
			node["settings"] = settings
		}
	}

	return map[string]any{"node": node}, nil
}

// Report saved configuration, never rule contents or evidence of a match.
// Omit counts for a missing configuration so clients can distinguish unknown from zero.
func (tab *webFuzzerStoredItem) addRuleCounts(node map[string]any) {
	config := tab.Item.PageParams
	if config == nil {
		return
	}
	params := 0
	for _, p := range config.Params {
		if p.Key != "" || p.Value != "" {
			params++ // Ignore the empty row added by the editor.
		}
	}
	node["ruleCounts"] = map[string]int{
		"params": params, "extractors": len(config.Extractors), "matchers": len(config.Matchers),
	}
}

func (tab *webFuzzerStoredItem) addConfigFlags(node map[string]any) {
	if config := tab.Item.PageParams; config != nil {
		node["hasHotPatchCode"] = config.HotPatchCode != ""
		node["proxyCount"] = len(config.Proxy)
	}
}

func getWebFuzzerGroup(state *webFuzzerState, args webFuzzerReadArgs) (map[string]any, error) {
	group, err := state.requireGroup(args.GroupID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"node": state.recordSummary(group, false)}, nil
}

func getWebFuzzerWorkspace(state *webFuzzerState, args webFuzzerReadArgs) (map[string]any, error) {
	if args.Depth == 0 {
		args.Depth = 2
	}
	if args.Depth != 1 && args.Depth != 2 {
		return nil, utils.Error("depth must be 1 or 2; nested groups are unsupported")
	}
	if len(state.Items) > 1000 {
		return nil, utils.Error("workspace exceeds 1000 nodes; use paginated list_web_fuzzer_groups/list_web_fuzzer_tabs")
	}

	var roots []*webFuzzerStoredItem
	for _, item := range state.Items {
		if item.ParseErr == nil && item.Item.GroupID == "0" {
			roots = append(roots, item)
		}
	}
	sortWebFuzzerSiblings(roots)
	nodes := make([]map[string]any, 0, len(roots))
	for _, root := range roots {
		node := state.recordSummary(root, false)
		if root.IsGroup && args.Depth == 2 {
			node["tabs"] = state.recordSummaries(state.tabsInGroup(root.Config.PageId), false)
		}
		nodes = append(nodes, node)
	}
	return map[string]any{"nodes": nodes, "colorOverview": state.groupColorOverview()}, nil
}

func (state *webFuzzerState) recordSummary(record *webFuzzerStoredItem, includeRequest bool) map[string]any {
	result := map[string]any{"name": record.Item.Verbose, "sort": record.Item.SortField}
	if record.IsGroup {
		result["kind"] = "group"
		result["tabCount"] = len(state.tabsInGroup(record.Config.PageId))
		result["groupId"] = record.Config.PageId
		result["expand"] = record.Item.Expand
		color := strings.TrimSpace(record.Item.Color)
		if normalized, normalizeErr := yakit.NormalizeWebFuzzerGroupColor(color); normalizeErr == nil {
			color = normalized
		}
		result["color"] = color
		return result
	}
	result["kind"] = "tab"
	result["tabId"] = record.Config.PageId
	result["groupId"] = record.Item.GroupID
	if record.Item.PageParams == nil {
		return result
	}
	record.addRuleCounts(result)
	requestLine := record.Item.PageParams.Request
	if index := strings.IndexAny(requestLine, "\r\n"); index >= 0 {
		requestLine = requestLine[:index]
	}
	result["requestLine"] = requestLine
	result["isHttps"] = record.Item.PageParams.IsHttps
	if includeRequest {
		result["request"] = record.Item.PageParams.Request
		result["actualAddr"] = record.Item.PageParams.ActualHost
		result["proxy"] = record.Item.PageParams.Proxy
		result["concurrent"] = record.Item.PageParams.Concurrent
		result["minDelaySeconds"] = record.Item.PageParams.MinDelaySeconds
		result["maxDelaySeconds"] = record.Item.PageParams.MaxDelaySeconds
		result["hotPatchCode"] = record.Item.PageParams.HotPatchCode
	}
	return result
}

func (state *webFuzzerState) recordSummaries(records []*webFuzzerStoredItem, includeRequest bool) []map[string]any {
	nodes := make([]map[string]any, 0, len(records))
	for _, record := range records {
		nodes = append(nodes, state.recordSummary(record, includeRequest))
	}
	return nodes
}

func listWebFuzzerTabs(state *webFuzzerState, args webFuzzerReadArgs) (map[string]any, error) {
	switch args.Scope {
	case "", "all", "ungrouped":
		if args.GroupID != "" {
			return nil, utils.Error("groupId requires scope=group")
		}
		if args.Scope == "ungrouped" {
			args.GroupID = "0"
		}
	case "group":
		if _, err := state.requireGroup(args.GroupID); err != nil {
			return nil, err
		}
	default:
		return nil, utils.Error("scope must be all, ungrouped, or group")
	}
	return state.listPage(webFuzzerTabListName, args)
}

func listWebFuzzerGroups(state *webFuzzerState, args webFuzzerReadArgs) (map[string]any, error) {
	page, err := state.listPage(webFuzzerGroupListName, args)
	if err != nil {
		return nil, err
	}
	page["colorOverview"] = state.groupColorOverview()
	return page, nil
}

const (
	webFuzzerTabListName   = "list_web_fuzzer_tabs"
	webFuzzerGroupListName = "list_web_fuzzer_groups"
)

func (state *webFuzzerState) listPage(name string, args webFuzzerReadArgs) (map[string]any, error) {
	if args.Limit == 0 {
		args.Limit = 100
	}
	if args.Limit < 1 || args.Limit > 500 {
		return nil, utils.Error("limit must be between 1 and 500")
	}

	groups := name == webFuzzerGroupListName
	ids := args.TabIDs
	if groups {
		ids = args.GroupIDs
	}
	ids = uniqueNonEmptyStrings(ids)
	sort.Strings(ids)
	args.NameContains = strings.ToLower(strings.TrimSpace(args.NameContains))
	includeRequest := boolArgumentDefault(args.IncludeRequest, false)

	// Keep the existing cursor format. Page size may change between calls.
	filter, _ := json.Marshal([]any{name, args.GroupID, args.NameContains, ids, includeRequest})
	cursor, err := parseWebFuzzerCursor(args.Cursor, string(filter))
	if err != nil {
		return nil, err
	}
	records := state.filterRecords(args, groups, ids)
	if cursor.Offset > len(records) {
		return nil, utils.Error("invalid cursor offset")
	}
	if groups {
		sortWebFuzzerSiblings(records)
	} else {
		state.sortTabsByDisplayOrder(records)
	}

	end := min(cursor.Offset+args.Limit, len(records))
	page := map[string]any{
		"items": state.recordSummaries(records[cursor.Offset:end], includeRequest),
		"total": len(records),
	}
	if end < len(records) {
		cursor.Offset = end
		page["nextCursor"] = cursor.encode()
	}
	return page, nil
}

func (state *webFuzzerState) filterRecords(args webFuzzerReadArgs, groups bool, ids []string) []*webFuzzerStoredItem {
	idSet := make(map[string]bool, len(ids))
	for _, id := range ids {
		idSet[id] = true
	}
	var matches []*webFuzzerStoredItem
	for _, item := range state.Items {
		if item.ParseErr != nil || item.IsGroup != groups {
			continue
		}
		if len(idSet) > 0 && !idSet[item.Config.PageId] {
			continue
		}
		if !groups && args.GroupID != "" && item.Item.GroupID != args.GroupID {
			continue
		}
		if args.NameContains != "" && !strings.Contains(strings.ToLower(item.Item.Verbose), args.NameContains) {
			continue
		}
		matches = append(matches, item)
	}
	return matches
}

// Keep each group together, using cache order to break ties between roots.
func (state *webFuzzerState) sortTabsByDisplayOrder(tabs []*webFuzzerStoredItem) {
	positions := make(map[*webFuzzerStoredItem]int, len(state.Items))
	for i, item := range state.Items {
		positions[item] = i
	}
	root := func(tab *webFuzzerStoredItem) *webFuzzerStoredItem {
		group := state.ByID[tab.Item.GroupID]
		if group == nil || !group.IsGroup || group.ParseErr != nil {
			return tab
		}
		return group
	}
	sort.SliceStable(tabs, func(i, j int) bool {
		left, right := root(tabs[i]), root(tabs[j])
		if left == right {
			return tabs[i].Item.SortField < tabs[j].Item.SortField
		}
		if left.Item.SortField != right.Item.SortField {
			return left.Item.SortField < right.Item.SortField
		}
		return positions[left] < positions[right]
	})
}

type webFuzzerCursor struct {
	Filter string
	Offset int
}

func parseWebFuzzerCursor(raw, filter string) (webFuzzerCursor, error) {
	if raw == "" {
		return webFuzzerCursor{Filter: filter}, nil
	}
	var cursor webFuzzerCursor
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || json.Unmarshal(data, &cursor) != nil || cursor.Offset < 0 || cursor.Filter != filter {
		return webFuzzerCursor{}, utils.Error("invalid cursor or changed filters")
	}
	return cursor, nil
}

func (c webFuzzerCursor) encode() string {
	data, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(data)
}
