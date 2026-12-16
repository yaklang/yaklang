package yakit

import (
	"encoding/json"
	"reflect"
)

// Match Yakit's defaultAdvancedConfigValue. The editor fills omitted fields on
// restoration; this must not count as a manual change. Only comparison uses
// this normalization: persisted explicit defaults must remain available to reset
// a previous non-default value in the editor.
// Fields inherited from the profile (proxy, DNS, hosts and connection options)
// are intentionally absent. Explicit false/empty values disable inheritance.
var workspaceEditorDefaults = func() map[string]any {
	var defaults map[string]any
	if err := json.Unmarshal([]byte(`{
		"fuzzTagMode":"standard","fuzzTagSyncIndex":false,"isHttps":false,
		"isGmTLS":false,"randomJA3":false,"noFixContentLength":false,
		"disableHotPatch":true,
		"maxBodySize":5,"sNI":"","overwriteSNI":"auto","resNumlimit":2000,
		"actualHost":"","dialTimeoutSeconds":10,"timeout":30,
		"enableRandomChunked":false,"randomChunkedMinLength":10,"randomChunkedMaxLength":25,
		"randomChunkedMinDelay":50,"randomChunkedMaxDelay":100,
		"concurrent":20,"proxyRuleId":"","minDelaySeconds":0,
		"maxDelaySeconds":0,"repeatTimes":0,"maxRetryTimes":0,"retry":true,"noRetry":false,
		"retryConfiguration":{"statusCode":"","keyWord":""},
		"noRetryConfiguration":{"statusCode":"","keyWord":""},
		"retryWaitSeconds":0,"retryMaxWaitSeconds":0,"redirectCount":3,
		"noFollowRedirect":true,"followJSRedirect":false,
		"redirectConfiguration":{"statusCode":"","keyWord":""},
		"noRedirectConfiguration":{"statusCode":"","keyWord":""},
		"params":[],"methodGet":[],"methodPost":[],
		"headers":[],"cookie":[],"matchers":[],"extractors":[],"hotPatchCode":""
	}`), &defaults); err != nil {
		panic(err)
	}
	return defaults
}()

func normalizeWorkspaceEditorDefaults(params map[string]any) {
	// Empty rows are UI placeholders. Preserve nonempty rows, including an empty
	// value with a nonempty key; those can affect requests.
	for _, key := range []string{"params", "methodGet", "methodPost", "headers", "cookie"} {
		if items, ok := params[key].([]any); ok {
			kept := make([]any, 0, len(items))
			for _, item := range items {
				row, ok := item.(map[string]any)
				if ok && row["Key"] == "" && row["Value"] == "" {
					continue
				}
				kept = append(kept, item)
			}
			params[key] = kept
		}
	}
	for key, value := range workspaceEditorDefaults {
		if reflect.DeepEqual(params[key], value) {
			delete(params, key)
		}
	}
}
