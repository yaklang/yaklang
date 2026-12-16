package mcp

import (
	"context"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

type webFuzzerStoredItem struct {
	Config   *ypb.FuzzerConfig
	Item     *yakit.WebFuzzerPageCacheItem
	ParseErr error
	IsGroup  bool
}

type webFuzzerState struct {
	snapshot    yakit.WebFuzzerSnapshot
	write       *workspaceWrite
	revision    string
	Items       []*webFuzzerStoredItem
	ByID        map[string]*webFuzzerStoredItem
	Errors      []map[string]any
	tabsByGroup map[string][]*webFuzzerStoredItem
}

func loadWebFuzzerState(ctx context.Context, s *MCPServer) (*webFuzzerState, error) {
	return loadWebFuzzerSnapshot(ctx, s, false)
}

func loadWebFuzzerSnapshot(ctx context.Context, s *MCPServer, includeSequence bool) (*webFuzzerState, error) {
	var configs []*ypb.FuzzerConfig
	snapshot, write, err := workspaceSnapshot(ctx, s, includeSequence)
	if err != nil {
		return nil, err
	}
	state := &webFuzzerState{ByID: make(map[string]*webFuzzerStoredItem), snapshot: snapshot, write: write}
	rawCache := strings.TrimSpace(snapshot.Cache)
	if rawCache == "" {
		rawCache = "[]"
	}
	rawCache, _, err = yakit.NormalizeWebFuzzerLiveCache(rawCache)
	if err != nil {
		return nil, err
	}
	configs, err = webFuzzerConfigsFromLiveCache(rawCache)
	if err != nil {
		return nil, err
	}

	indexByID := make(map[string]int, len(configs))
	for _, config := range configs {
		record := &webFuzzerStoredItem{Config: config}
		item, parseErr := yakit.ParseWebFuzzerConfig(config)
		record.Item = item
		record.ParseErr = parseErr
		record.IsGroup = config.GetType() == yakit.WebFuzzerConfigTypePageGroup
		// The cache is normalized above; keep the ordered list and ID index
		// consistent when materializing the workspace.
		if index, exists := indexByID[config.GetPageId()]; exists {
			state.Items[index] = record
		} else {
			indexByID[config.GetPageId()] = len(state.Items)
			state.Items = append(state.Items, record)
		}
		state.ByID[config.GetPageId()] = record
	}
	for _, record := range state.Items {
		if record.ParseErr == nil {
			continue
		}
		state.Errors = append(state.Errors, map[string]any{
			"pageId": record.Config.GetPageId(),
			"type":   record.Config.GetType(),
			"error":  record.ParseErr.Error(),
		})
	}
	return state, nil
}

func (state *webFuzzerState) requireTab(pageID string) (*webFuzzerStoredItem, error) {
	record, err := state.require(pageID)
	if err != nil {
		return nil, err
	}
	if record.IsGroup {
		return nil, utils.Errorf("web fuzzer page id %q is a group; use the group tools", pageID)
	}
	return record, nil
}

func (state *webFuzzerState) requireGroup(groupID string) (*webFuzzerStoredItem, error) {
	record, err := state.require(strings.TrimSpace(groupID))
	if err != nil {
		return nil, err
	}
	if !record.IsGroup {
		return nil, utils.Errorf("web fuzzer page id %q is not a group", groupID)
	}
	return record, nil
}

// resolveGroup checks saved IDs only to reject creation collisions. Saved
// records are not evidence that a group is open, and never rejoin the workspace.
func (state *webFuzzerState) resolveGroup(ctx context.Context, s *MCPServer, groupID string) (*webFuzzerStoredItem, bool, error) {
	if record, ok := state.ByID[groupID]; ok {
		return record, true, nil
	}
	response, err := s.grpcClient.QueryFuzzerConfig(ctx, &ypb.QueryFuzzerConfigRequest{PageId: []string{groupID}, Pagination: &ypb.Paging{Limit: -1}})
	if err != nil {
		return nil, false, err
	}
	return nil, len(response.Data) > 0, nil
}

func (state *webFuzzerState) require(pageID string) (*webFuzzerStoredItem, error) {
	pageID = strings.TrimSpace(pageID)
	if pageID == "" {
		return nil, utils.Error("tabId or groupId is required")
	}
	record, exists := state.ByID[pageID]
	if !exists {
		return nil, utils.Errorf("web fuzzer item %q does not exist; call list_web_fuzzer_tabs/list_web_fuzzer_groups first", pageID)
	}
	if record.ParseErr != nil {
		return nil, utils.Wrapf(record.ParseErr, "web fuzzer item %q is invalid", pageID)
	}
	return record, nil
}

func (state *webFuzzerState) nextTopLevelSort() int64 {
	var maximum int64
	for _, record := range state.Items {
		if record.ParseErr == nil && record.Item.GroupID == "0" && record.Item.SortField > maximum {
			maximum = record.Item.SortField
		}
	}
	return maximum + 1
}

func (state *webFuzzerState) nextGroupSort(groupID string) int64 {
	var maximum int64
	for _, record := range state.Items {
		if record.ParseErr == nil && !record.IsGroup && record.Item.GroupID == groupID && record.Item.SortField > maximum {
			maximum = record.Item.SortField
		}
	}
	return maximum + 1
}

func sortWebFuzzerSiblings(items []*webFuzzerStoredItem) {
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].Item.SortField < items[j].Item.SortField
	})
}

func (state *webFuzzerState) tabsInGroup(groupID string) []*webFuzzerStoredItem {
	if state.tabsByGroup == nil {
		state.tabsByGroup = make(map[string][]*webFuzzerStoredItem)
		for _, record := range state.Items {
			if record.ParseErr == nil && !record.IsGroup {
				state.tabsByGroup[record.Item.GroupID] = append(state.tabsByGroup[record.Item.GroupID], record)
			}
		}
		for _, members := range state.tabsByGroup {
			sortWebFuzzerSiblings(members)
		}
	}
	return state.tabsByGroup[groupID]
}
