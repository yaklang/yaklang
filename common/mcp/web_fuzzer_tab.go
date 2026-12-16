package mcp

import (
	"context"
	"math"
	"strings"

	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/server"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

type webFuzzerTabCreateInput struct {
	Request         string  `mapstructure:"request"`
	IsHTTPS         *bool   `mapstructure:"isHttps"`
	TabName         string  `mapstructure:"tabName"`
	TabID           string  `mapstructure:"tabId"`
	Proxy           string  `mapstructure:"proxy"`
	Concurrent      *int64  `mapstructure:"concurrent"`
	MinDelaySeconds float64 `mapstructure:"minDelaySeconds"`
	MaxDelaySeconds float64 `mapstructure:"maxDelaySeconds"`
	HotPatchCode    string  `mapstructure:"hotPatchCode"`
	ActualAddr      string  `mapstructure:"actualAddr"`
	Extractors      any     `mapstructure:"extractors"`
	Params          any     `mapstructure:"params"`
	Matchers        any     `mapstructure:"matchers"`
	Settings        any     `mapstructure:"settings"`
}

func (input webFuzzerTabCreateInput) build(groupID string, sortField int64, fallbackName string) (*ypb.FuzzerConfig, error) {
	pageID := strings.TrimSpace(input.TabID)
	if pageID == "0" || yakit.WebFuzzerConfigTypeForID(pageID) == yakit.WebFuzzerConfigTypePageGroup {
		return nil, utils.Error("tabId cannot be 0 or end in group; omit tabId to generate a valid ID")
	}
	if err := validateWebFuzzerDelay(input.MinDelaySeconds, input.MaxDelaySeconds); err != nil {
		return nil, err
	}
	if input.IsHTTPS == nil {
		return nil, utils.Error("isHttps is required for each new tab; use false for HTTP or true for HTTPS")
	}
	if input.Concurrent != nil && *input.Concurrent < 1 {
		return nil, utils.Error("concurrent must be a positive integer")
	}
	req := &ypb.FuzzerRequest{
		Request:         input.Request,
		IsHTTPS:         *input.IsHTTPS,
		Proxy:           input.Proxy,
		DelayMinSeconds: input.MinDelaySeconds,
		DelayMaxSeconds: input.MaxDelaySeconds,
		HotPatchCode:    input.HotPatchCode,
		ActualAddr:      input.ActualAddr,
	}
	if input.Concurrent != nil {
		req.Concurrent = *input.Concurrent
	}
	config, err := yakit.BuildWebFuzzerConfig(req, func(opts *yakit.WebFuzzerPageBuildOptions) {
		if pageID := strings.TrimSpace(input.TabID); pageID != "" {
			opts.PageID = pageID
		}
		if tabName := strings.TrimSpace(input.TabName); tabName != "" {
			opts.TabName = tabName
		} else if fallbackName != "" {
			opts.TabName = fallbackName
		}
		opts.GroupID = groupID
		opts.SortField = sortField
	})
	if err != nil {
		return nil, err
	}
	return mutateWebFuzzerConfig(config, func(root map[string]any) error {
		values := map[string]any{}
		for key, value := range map[string]any{"extractors": input.Extractors, "params": input.Params, "matchers": input.Matchers, "settings": input.Settings} {
			if value != nil {
				values[key] = value
			}
		}
		return applyWebFuzzerConfiguration(ensureWebFuzzerPageParams(root), values)
	})
}

func validateWebFuzzerDelay(min, max float64) error {
	if math.IsNaN(min) || math.IsInf(min, 0) || math.IsNaN(max) || math.IsInf(max, 0) || min < 0 || max < 0 || min > max {
		return utils.Error("random delay must be finite and satisfy 0 <= minDelaySeconds <= maxDelaySeconds")
	}
	return nil
}

func handleCreateWebFuzzerTabs(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if err := s.ensureLocalClient(); err != nil {
			return nil, err
		}
		var args struct {
			Tabs          []webFuzzerTabCreateInput
			TargetGroupID string
			OpenFlag      *bool
		}
		if err := decodeWebFuzzerArguments(request.Params.Arguments, &args); err != nil {
			return nil, err
		}
		state, err := loadWebFuzzerState(ctx, s)
		if err != nil {
			return nil, err
		}
		groupID := strings.TrimSpace(args.TargetGroupID)
		if groupID == "" {
			groupID = "0"
		}
		if groupID != "0" {
			if _, err := state.requireGroup(groupID); err != nil {
				return nil, err
			}
		}
		return createWebFuzzerTabs(ctx, s, state, args.Tabs, groupID, nil, boolArgumentDefault(args.OpenFlag, true))
	}
}

// Persist the validated batch before a single existing-protocol UI push.
// newGroup is supplied only by create_web_fuzzer_group.
func createWebFuzzerTabs(ctx context.Context, s *MCPServer, state *webFuzzerState, tabs []webFuzzerTabCreateInput, groupID string, newGroup *ypb.FuzzerConfig, openFlag bool) (*mcp.CallToolResult, error) {
	if len(tabs) == 0 {
		return nil, utils.Error("tabs is required and must not be empty")
	}
	configs := make([]*ypb.FuzzerConfig, 0, len(tabs)+1)
	if newGroup != nil {
		configs = append(configs, newGroup)
	}
	base := state.nextTopLevelSort()
	if groupID != "0" {
		base = state.nextGroupSort(groupID)
	}
	seen := map[string]bool{groupID: true}
	tabIDs := []string{}
	for index, input := range tabs {
		config, err := input.build(groupID, base+int64(index), "MCP Web Fuzzer "+utils.InterfaceToString(index+1))
		if err != nil {
			return nil, utils.Wrapf(err, "invalid tabs[%d]", index)
		}
		id := config.PageId
		if state.ByID[id] != nil {
			return nil, utils.Errorf("web fuzzer tabId %q already exists", id)
		}
		if seen[id] {
			return nil, utils.Errorf("duplicate tabId %q in batch", id)
		}
		seen[id] = true
		configs = append(configs, config)
		tabIDs = append(tabIDs, id)
	}
	if err := saveWebFuzzerState(ctx, s, state, configs, nil); err != nil {
		return nil, err
	}
	operation := "created"
	if newGroup != nil {
		operation = "group-created"
	}
	result := webFuzzerMutationResult(operation, openFlag, configs, nil)
	result["tabIds"] = tabIDs
	if groupID != "0" {
		result["groupId"] = groupID
		if newGroup != nil {
			item, _ := yakit.ParseWebFuzzerConfig(newGroup)
			result["groupName"] = item.Verbose
		} else {
			result["groupName"] = state.ByID[groupID].Item.Verbose
		}
	}
	return state.mutationResult(result)
}

func handleUpdateWebFuzzerTab(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if err := s.ensureLocalClient(); err != nil {
			return nil, err
		}
		arguments := request.Params.Arguments
		var args struct {
			TabID           string   `mapstructure:"tabId"`
			TabName         string   `mapstructure:"tabName"`
			Request         string   `mapstructure:"request"`
			IsHTTPS         bool     `mapstructure:"isHttps"`
			Proxy           string   `mapstructure:"proxy"`
			Concurrent      int64    `mapstructure:"concurrent"`
			MinDelaySeconds *float64 `mapstructure:"minDelaySeconds"`
			MaxDelaySeconds *float64 `mapstructure:"maxDelaySeconds"`
			HotPatchCode    string   `mapstructure:"hotPatchCode"`
			ActualAddr      string   `mapstructure:"actualAddr"`
			Sort            int64    `mapstructure:"sort"`
			OpenFlag        *bool    `mapstructure:"openFlag"`
			Extractors      any      `mapstructure:"extractors"`
			Params          any      `mapstructure:"params"`
			Matchers        any      `mapstructure:"matchers"`
			Settings        any      `mapstructure:"settings"`
		}
		if err := decodeWebFuzzerArguments(arguments, &args); err != nil {
			return nil, err
		}
		args.TabID = strings.TrimSpace(args.TabID)
		state, err := loadWebFuzzerState(ctx, s)
		if err != nil {
			return nil, err
		}
		record, err := state.requireTab(args.TabID)
		if err != nil {
			return nil, err
		}

		updated, err := mutateWebFuzzerConfig(record.Config, func(root map[string]any) error {
			if _, exists := arguments["tabName"]; exists {
				name := strings.TrimSpace(args.TabName)
				if name == "" {
					return utils.Error("tabName must not be empty")
				}
				root["verbose"] = name
			}
			if _, exists := arguments["sort"]; exists {
				if args.Sort < 1 {
					return utils.Error("sort must be at least 1")
				}
				root["sortFieId"] = args.Sort
			}

			params := ensureWebFuzzerPageParams(root)
			if err := applyWebFuzzerConfiguration(params, arguments); err != nil {
				return err
			}
			if _, exists := arguments["request"]; exists {
				if args.Request == "" {
					return utils.Error("request must not be empty")
				}
				params["request"] = args.Request
			}
			if _, exists := arguments["isHttps"]; exists {
				params["isHttps"] = args.IsHTTPS
			}
			if _, exists := arguments["proxy"]; exists {
				params["proxy"] = splitWebFuzzerProxy(args.Proxy)
			}
			if _, exists := arguments["concurrent"]; exists {
				if args.Concurrent < 1 {
					return utils.Error("concurrent must be at least 1")
				}
				params["concurrent"] = args.Concurrent
			}
			if _, exists := arguments["hotPatchCode"]; exists {
				params["hotPatchCode"] = args.HotPatchCode
			}
			if _, exists := arguments["actualAddr"]; exists {
				params["actualHost"] = args.ActualAddr
			}
			if args.MinDelaySeconds != nil || args.MaxDelaySeconds != nil {
				var min, max float64
				if current := record.Item.PageParams; current != nil {
					min, max = current.MinDelaySeconds, current.MaxDelaySeconds
				}
				if args.MinDelaySeconds != nil {
					min = *args.MinDelaySeconds
					params["minDelaySeconds"] = min
				}
				if args.MaxDelaySeconds != nil {
					max = *args.MaxDelaySeconds
					params["maxDelaySeconds"] = max
				}
				if err := validateWebFuzzerDelay(min, max); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return nil, err
		}

		if err := saveWebFuzzerState(ctx, s, state, []*ypb.FuzzerConfig{updated}, nil); err != nil {
			return nil, err
		}
		openFlag := boolArgumentDefault(args.OpenFlag, false)
		return state.mutationResult(webFuzzerMutationResult("updated", openFlag, []*ypb.FuzzerConfig{updated}, nil))
	}
}

func handleCloseWebFuzzerTabs(s *MCPServer) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		if err := s.ensureLocalClient(); err != nil {
			return nil, err
		}
		var args struct {
			TabIDs []string `mapstructure:"tabIds"`
		}
		if err := decodeWebFuzzerArguments(request.Params.Arguments, &args); err != nil {
			return nil, err
		}
		pageIDs, err := validateWebFuzzerTabIDs(args.TabIDs)
		if err != nil {
			return nil, err
		}
		state, err := loadWebFuzzerState(ctx, s)
		if err != nil {
			return nil, err
		}
		for _, pageID := range pageIDs {
			if _, err := state.requireTab(pageID); err != nil {
				return nil, err
			}
		}
		deletedSet := make(map[string]struct{}, len(pageIDs))
		for _, pageID := range pageIDs {
			deletedSet[pageID] = struct{}{}
		}
		emptyGroupIDs := state.emptyGroupsAfter(nil, deletedSet)
		allDeleted := uniqueNonEmptyStrings(append(pageIDs, emptyGroupIDs...))
		if err := saveWebFuzzerState(ctx, s, state, nil, allDeleted); err != nil {
			return nil, err
		}
		return state.mutationResult(map[string]any{
			"status":          "ok",
			"persisted":       true,
			"closedTabIds":    pageIDs,
			"deletedGroupIds": emptyGroupIDs,
		})
	}
}

func splitWebFuzzerProxy(proxy string) []string {
	parts := strings.Split(proxy, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			result = append(result, part)
		}
	}
	return result
}
