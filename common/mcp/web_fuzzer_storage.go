package mcp

import (
	"context"
	"encoding/json"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func webFuzzerConfigsFromLiveCache(rawCache string) ([]*ypb.FuzzerConfig, error) {
	var items []json.RawMessage
	if err := json.Unmarshal([]byte(rawCache), &items); err != nil {
		return nil, utils.Wrap(err, "unmarshal live web fuzzer cache failed")
	}
	configs := make([]*ypb.FuzzerConfig, 0, len(items))
	for index, raw := range items {
		var identity struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &identity); err != nil {
			return nil, utils.Wrapf(err, "unmarshal live web fuzzer cache item %d failed", index)
		}
		identity.ID = strings.TrimSpace(identity.ID)
		if identity.ID == "" {
			return nil, utils.Errorf("live web fuzzer cache item %d has no id", index)
		}
		configType := yakit.WebFuzzerConfigTypeForID(identity.ID)
		configs = append(configs, &ypb.FuzzerConfig{
			PageId: identity.ID,
			Type:   configType,
			Config: string(raw),
		})
	}
	return configs, nil
}

func mutateWebFuzzerConfig(config *ypb.FuzzerConfig, mutate func(map[string]any) error) (*ypb.FuzzerConfig, error) {
	var root map[string]any
	if err := json.Unmarshal([]byte(config.GetConfig()), &root); err != nil {
		return nil, utils.Wrap(err, "unmarshal web fuzzer config failed")
	}
	if err := mutate(root); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(root)
	if err != nil {
		return nil, utils.Wrap(err, "marshal web fuzzer config failed")
	}
	updated := &ypb.FuzzerConfig{PageId: config.GetPageId(), Type: config.GetType(), Config: string(raw)}
	if _, err := yakit.ParseWebFuzzerConfig(updated); err != nil {
		return nil, err
	}
	return updated, nil
}

func ensureWebFuzzerPageParams(root map[string]any) map[string]any {
	if params, ok := root["pageParams"].(map[string]any); ok {
		return params
	}
	params := make(map[string]any)
	root["pageParams"] = params
	return params
}

func saveWebFuzzerState(
	ctx context.Context,
	s *MCPServer,
	state *webFuzzerState,
	changed []*ypb.FuzzerConfig,
	deletedIDs []string,
) error {
	if state == nil {
		return utils.Error("web fuzzer state is required")
	}
	deleted := make(map[string]struct{})
	for _, pageID := range uniqueNonEmptyStrings(deletedIDs) {
		deleted[pageID] = struct{}{}
	}
	changedByID := make(map[string]*ypb.FuzzerConfig)
	for _, config := range changed {
		if config != nil && config.GetPageId() != "" {
			changedByID[config.GetPageId()] = config
		}
	}

	ordered := make([]*ypb.FuzzerConfig, 0, len(state.Items)+len(changedByID))
	seen := make(map[string]struct{})
	for _, record := range state.Items {
		pageID := record.Config.GetPageId()
		if _, removed := deleted[pageID]; removed {
			continue
		}
		if _, duplicate := seen[pageID]; duplicate {
			continue
		}
		seen[pageID] = struct{}{}
		if updated, exists := changedByID[pageID]; exists {
			ordered = append(ordered, updated)
			delete(changedByID, pageID)
		} else {
			ordered = append(ordered, record.Config)
		}
	}
	for _, config := range changed {
		if config == nil {
			continue
		}
		if _, exists := changedByID[config.GetPageId()]; !exists {
			continue
		}
		ordered = append(ordered, config)
		delete(changedByID, config.GetPageId())
	}

	cacheItems := make([]json.RawMessage, 0, len(ordered))
	for _, config := range ordered {
		if !json.Valid([]byte(config.GetConfig())) {
			return utils.Errorf("web fuzzer config %q contains invalid JSON", config.GetPageId())
		}
		cacheItems = append(cacheItems, json.RawMessage(config.GetConfig()))
	}
	rawCache, err := json.Marshal(cacheItems)
	if err != nil {
		return utils.Wrap(err, "marshal live web fuzzer cache failed")
	}
	// Closed configurations are not workspace members. Reject their IDs
	// before saving a newly created tab or group, rather than overwriting them.
	newIDs := []string{}
	for _, config := range changed {
		if config != nil && state.ByID[config.PageId] == nil {
			newIDs = append(newIDs, config.PageId)
		}
	}
	db := s.getProjectDatabase()
	if state.write != nil {
		if err := state.write.checkProject(s); err != nil {
			return err
		}
		db = state.write.db
	}
	state.revision, err = yakit.CommitWebFuzzerWorkspace(ctx, db, yakit.WebFuzzerChange{
		Base: &state.snapshot, Cache: string(rawCache), Changed: changed, Deleted: deletedIDs, NewIDs: newIDs,
	})
	return err
}

func webFuzzerMutationResult(operation string, openFlag bool, changed []*ypb.FuzzerConfig, deletedIDs []string) map[string]any {
	changedTabs, changedGroups, closedTabs, deletedGroups := []string{}, []string{}, []string{}, []string{}
	for _, config := range changed {
		if config.Type == yakit.WebFuzzerConfigTypePageGroup {
			changedGroups = append(changedGroups, config.PageId)
		} else {
			changedTabs = append(changedTabs, config.PageId)
		}
	}
	for _, id := range uniqueNonEmptyStrings(deletedIDs) {
		if yakit.WebFuzzerConfigTypeForID(id) == yakit.WebFuzzerConfigTypePageGroup {
			deletedGroups = append(deletedGroups, id)
		} else {
			closedTabs = append(closedTabs, id)
		}
	}
	return map[string]any{
		"status":          "ok",
		"persisted":       true,
		"operation":       operation,
		"openFlag":        openFlag,
		"changedTabIds":   changedTabs,
		"changedGroupIds": changedGroups,
		"closedTabIds":    closedTabs,
		"deletedGroupIds": deletedGroups,
	}
}

func webFuzzerConfigIDs(configs []*ypb.FuzzerConfig) []string {
	result := make([]string, 0, len(configs))
	for _, config := range configs {
		if config != nil && config.GetPageId() != "" {
			result = append(result, config.GetPageId())
		}
	}
	return result
}

func webFuzzerRecordIDs(records []*webFuzzerStoredItem) []string {
	result := make([]string, 0, len(records))
	for _, record := range records {
		result = append(result, record.Config.GetPageId())
	}
	return result
}

func sortedWebFuzzerConfigValues(configs map[string]*ypb.FuzzerConfig) []*ypb.FuzzerConfig {
	keys := make([]string, 0, len(configs))
	for key := range configs {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]*ypb.FuzzerConfig, 0, len(keys))
	for _, key := range keys {
		result = append(result, configs[key])
	}
	return result
}
