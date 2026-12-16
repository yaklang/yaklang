package mcp

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

// Match restored Yakit tabs and advancedConfigValueToFuzzerRequests. Decode the
// original JSON, since the cache DTO intentionally contains only common fields.
func savedWebFuzzerRequest(s *MCPServer, item *webFuzzerStoredItem) (*ypb.FuzzerRequest, error) {
	var cache struct{ PageParams map[string]json.RawMessage }
	if err := json.Unmarshal([]byte(item.Config.Config), &cache); err != nil {
		return nil, err
	}
	fields := cache.PageParams
	if len(fields) == 0 {
		return nil, fmt.Errorf("tab %q has no saved request settings", item.Config.PageId)
	}
	request := &ypb.FuzzerRequest{
		FuzzTagMode: "standard", Concurrent: 20,
		PerRequestTimeoutSeconds: 30, DialTimeoutSeconds: 10,
		MaxBodySize: 5 * 1024 * 1024, NoFollowRedirect: true, RedirectTimes: 3,
		DisableHotPatch: true, EngineDropPacket: true,
		RandomChunkedMinLength: 10, RandomChunkedMaxLength: 25, RandomChunkedMinDelay: 50, RandomChunkedMaxDelay: 100,
	}
	// These editor fields differ from the protobuf names or units.
	mapped := make(map[string]json.RawMessage, len(fields))
	for key, value := range fields {
		mapped[key] = value
	}
	for from, to := range map[string]string{
		"actualHost": "ActualAddr", "minDelaySeconds": "DelayMinSeconds",
		"maxDelaySeconds": "DelayMaxSeconds", "timeout": "PerRequestTimeoutSeconds",
		"redirectCount": "RedirectTimes",
	} {
		if value, ok := fields[from]; ok {
			mapped[to] = value
			delete(mapped, from)
		}
	}
	for _, key := range []string{"proxy", "maxBodySize", "overwriteSNI"} {
		delete(mapped, key)
	}
	raw, err := json.Marshal(mapped)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, request); err != nil {
		return nil, fmt.Errorf("invalid settings for tab %q: %w", item.Config.PageId, err)
	}
	if strings.TrimSpace(request.Request) == "" {
		return nil, fmt.Errorf("tab %q has an empty request", item.Config.PageId)
	}
	var editor struct {
		MaxBodySize                            *float64
		OverwriteSNI                           *string
		Proxy                                  []string
		MethodGet, MethodPost, Headers, Cookie []*ypb.KVPair
		Matchers                               []struct{ FilterMode string }
		Retry                                  *bool
		NoRetry                                bool
		RetryConfiguration                     struct{ StatusCode string }
		NoRetryConfiguration                   struct{ StatusCode string }
		BrowserTransformSelection              struct {
			DeviceID  string
			ProfileID string
		}
	}
	raw, _ = json.Marshal(fields)
	if err := json.Unmarshal(raw, &editor); err != nil {
		return nil, err
	}
	if editor.MaxBodySize != nil {
		request.MaxBodySize = int64(*editor.MaxBodySize * 1024 * 1024)
	}
	if editor.OverwriteSNI != nil {
		request.OverwriteSNI = *editor.OverwriteSNI != "auto"
	}
	if editor.Retry == nil || *editor.Retry {
		request.RetryInStatusCode = editor.RetryConfiguration.StatusCode
	}
	if editor.NoRetry {
		request.RetryNotInStatusCode = editor.NoRetryConfiguration.StatusCode
	}
	for index, matcher := range editor.Matchers {
		if request.Matchers[index] == nil {
			return nil, fmt.Errorf("invalid null matcher at index %d", index)
		}
		request.Matchers[index].Action = map[string]string{"drop": "discard", "match": "retain", "fail": "fail"}[matcher.FilterMode]
		if request.Matchers[index].Action != "" {
			request.Matchers[index].HitColor = ""
		}
	}
	request.MutateMethods = nil
	for _, entry := range []struct {
		kind   string
		values []*ypb.KVPair
	}{
		{"Get", editor.MethodGet}, {"Post", editor.MethodPost}, {"Headers", editor.Headers}, {"Cookie", editor.Cookie},
	} {
		values := make([]*ypb.KVPair, 0, len(entry.values))
		for _, v := range entry.values {
			if v != nil && (v.Key != "" || v.Value != "") {
				values = append(values, v)
			}
		}
		if len(values) > 0 {
			request.MutateMethods = append(request.MutateMethods, &ypb.MutateMethod{Type: entry.kind, Value: values})
		}
	}

	params := request.Params[:0]
	for _, param := range request.Params {
		if param != nil && (param.Key != "" || param.Value != "") {
			params = append(params, param)
		}
	}
	request.Params = params
	request.BrowserExtensionDeviceId = editor.BrowserTransformSelection.DeviceID
	request.BrowserTransformProfileId = editor.BrowserTransformSelection.ProfileID
	if err := validateWebFuzzerDelay(request.DelayMinSeconds, request.DelayMaxSeconds); err != nil {
		return nil, err
	}
	// Renderer preferences live in the profile, while tab and Sequence state live
	// in the project. Fall back to the engine's profile for directly constructed servers.
	profile := s.getProfileDatabase()
	if profile == nil {
		profile = consts.GetGormProfileDatabase()
	}
	get := func(key string) string { return yakit.GetKey(profile, key) }
	request.HotPatchCodeWithParamGetter = get("WEB_FUZZ_HOTPATCH_WITH_PARAM_CODE")
	if _, saved := fields["noSystemProxy"]; !saved {
		request.NoSystemProxy = get("Fuzzer_NoSystemProxy") == "true"
	}
	if _, saved := fields["disableUseConnPool"]; !saved {
		request.DisableUseConnPool = get("Fuzzer_DisableUseConnPool") == "true"
	}
	for key, target := range map[string]any{
		"WEB_FUZZ_DNS_Server_Config": &request.DNSServers,
		"WEB_FUZZ_DNS_Hosts_Config":  &request.EtcHosts,
	} {
		field := map[string]string{"WEB_FUZZ_DNS_Server_Config": "dnsServers", "WEB_FUZZ_DNS_Hosts_Config": "etcHosts"}[key]
		if _, saved := fields[field]; saved {
			continue
		}
		if value := get(key); value != "" {
			if err := json.Unmarshal([]byte(value), target); err != nil {
				return nil, fmt.Errorf("invalid saved %s: %w", key, err)
			}
		}
	}
	if _, saved := fields["proxy"]; !saved {
		editor.Proxy = strings.Split(get("WEB_FUZZ_PROXY"), ",")
	}
	if err := resolveWebFuzzerProxies(request, editor.Proxy); err != nil {
		return nil, err
	}
	request.RequestRaw = []byte(request.Request)
	request.Request = ""
	request.FuzzerTabIndex = item.Config.PageId
	return request, nil
}

func resolveWebFuzzerProxies(request *ypb.FuzzerRequest, selection []string) error {
	config, err := yakit.GetGlobalProxyRulesConfig()
	if err != nil {
		return err
	}
	var endpoints, routes []string
	for _, value := range selection {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		disabled := false
		if strings.HasPrefix(value, "route") {
			for _, route := range config.Routes {
				if route.Id == value {
					disabled = route.Disabled
					break
				}
			}
			if !disabled {
				routes = append(routes, value)
			}
			continue
		}
		for _, endpoint := range config.Endpoints {
			if endpoint.Id != value {
				continue
			}
			disabled = endpoint.Disabled
			value = endpoint.Url
			if endpoint.UserName != "" {
				parsed, err := url.Parse(value)
				if err != nil {
					return err
				}
				parsed.User = url.UserPassword(endpoint.UserName, endpoint.Password)
				value = parsed.String()
			}
			break
		}
		if !disabled {
			endpoints = append(endpoints, value)
		}
	}
	request.Proxy = strings.Join(endpoints, ",")
	request.ProxyRuleId = strings.Join(routes, ",")
	return nil
}
