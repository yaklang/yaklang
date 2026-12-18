package test

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/aid/aitool/buildinaitools/yakscripttools"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	_ "github.com/yaklang/yaklang/common/yak"
	"gotest.tools/v3/assert"
)

const batchDoHTTPRequestToolName = "batch_do_http_request"

func getBatchDoHTTPRequestTool(t *testing.T) *aitool.Tool {
	t.Helper()
	content, err := yakscripttools.GetEmbedFS().ReadFile("yakscriptforai/http/batch_do_http_request.yak")
	assert.NilError(t, err)
	aiTool := yakscripttools.LoadYakScriptToAiTools(batchDoHTTPRequestToolName, string(content))
	assert.Assert(t, aiTool != nil, "failed to parse batch_do_http_request metadata")
	tools := yakscripttools.ConvertTools([]*schema.AIYakTool{aiTool})
	assert.Equal(t, len(tools), 1)
	return tools[0]
}

// The deep-penetration forge declares these exact argument names; a rename here
// would silently reduce the forge toolset to "no such parameter" errors.
func TestBatchDoHTTPRequest_ParamContractMatchesForge(t *testing.T) {
	tool := getBatchDoHTTPRequestTool(t)
	assert.Equal(t, tool.Name, batchDoHTTPRequestToolName)
	assert.Assert(t, tool.InputSchema.Properties != nil)
	for _, name := range []string{"base-url", "paths", "concurrent", "query", "form", "headers"} {
		_, ok := tool.InputSchema.Properties.Get(name)
		assert.Assert(t, ok, "missing parameter %q", name)
	}
	required := map[string]bool{}
	for _, name := range tool.InputSchema.Required {
		required[name] = true
	}
	assert.Assert(t, required["base-url"], "base-url must be required")
	assert.Assert(t, required["paths"], "paths must be required")
}

func runBatchDoHTTPRequest(t *testing.T, params aitool.InvokeParams) (map[string]any, string) {
	t.Helper()
	stdout, stderr := bytes.NewBuffer(nil), bytes.NewBuffer(nil)
	raw, err := getBatchDoHTTPRequestTool(t).Callback(context.Background(), params, nil, stdout, stderr)
	assert.NilError(t, err, "stdout:\n%s\nstderr:\n%s", stdout.String(), stderr.String())
	semantic := utils.InterfaceToGeneralMap(raw)
	assert.Assert(t, len(semantic) > 0, "missing semantic RESULT; stdout=%s stderr=%s", stdout.String(), stderr.String())
	return semantic, stdout.String()
}

func batchItemByPath(t *testing.T, semantic map[string]any, path string) map[string]any {
	t.Helper()
	for _, raw := range utils.InterfaceToSliceInterface(semantic["items"]) {
		item := utils.InterfaceToGeneralMap(raw)
		itemPath := utils.InterfaceToString(item["path"])
		// GetHTTPRequestPath keeps the query string, so match it as a prefix.
		if itemPath == path || strings.HasPrefix(itemPath, path+"?") {
			return item
		}
	}
	t.Fatalf("path %q not found in batch items; result=%v", path, semantic["items"])
	return nil
}

func TestBatchDoHTTPRequest_ProbesPathsAndReportsStatus(t *testing.T) {
	marker := "pent-flag-" + utils.RandStringBytes(8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("User-agent: *\nDisallow: /admin " + marker))
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("not found"))
	}))
	defer server.Close()

	semantic, stdout := runBatchDoHTTPRequest(t, aitool.InvokeParams{
		"base-url": server.URL,
		"paths":    `["/robots.txt","/missing"]`,
		"keyword":  marker,
		"timeout":  5,
	})

	assert.Equal(t, utils.InterfaceToInt(semantic["request_count"]), 2)
	assert.Equal(t, utils.InterfaceToInt(semantic["response_received_count"]), 2)
	assert.Equal(t, utils.InterfaceToInt(semantic["transport_error_count"]), 0)
	distribution := utils.InterfaceToGeneralMap(semantic["status_code_distribution"])
	assert.Equal(t, utils.InterfaceToInt(distribution["200"]), 1)
	assert.Equal(t, utils.InterfaceToInt(distribution["404"]), 1)

	hit := batchItemByPath(t, semantic, "/robots.txt")
	assert.Equal(t, utils.InterfaceToInt(hit["status_code"]), 200)
	assert.Equal(t, utils.InterfaceToBoolean(hit["keyword_found"]), true)
	assert.Assert(t, strings.Contains(utils.InterfaceToString(hit["response_file"]), "batch-http-response-"))
	assert.Assert(t, strings.Contains(utils.InterfaceToString(semantic["output_file"]), "batch-http-results-"))

	miss := batchItemByPath(t, semantic, "/missing")
	assert.Equal(t, utils.InterfaceToInt(miss["status_code"]), 404)
	assert.Equal(t, utils.InterfaceToBoolean(miss["keyword_found"]), false)

	assert.Assert(t, strings.Contains(stdout, "Results Summary Table"))
}

func TestBatchDoHTTPRequest_ClampsConcurrencyAndSendsPostForm(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Method == http.MethodPost && r.FormValue("name") == "a & b" && r.URL.Query().Get("token") == "t-1" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("accepted"))
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte("rejected: " + r.Method + " " + r.URL.RawQuery))
	}))
	defer server.Close()

	semantic, _ := runBatchDoHTTPRequest(t, aitool.InvokeParams{
		"base-url":   server.URL,
		"paths":      "/submit",
		"method":     "POST",
		"form":       map[string]any{"name": "a & b"},
		"query":      map[string]any{"token": "t-1"},
		"concurrent": 99,
		"timeout":    5,
	})

	assert.Equal(t, utils.InterfaceToInt(semantic["concurrent"]), 30, "concurrency must be clamped to the safety cap")
	item := batchItemByPath(t, semantic, "/submit")
	assert.Equal(t, utils.InterfaceToInt(item["status_code"]), 200, "form values must be URL-encoded once: %v", item["response_preview"])
}

func TestBatchDoHTTPRequest_TransportErrorDoesNotAbortBatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	assert.NilError(t, err)
	refusedURL := "http://" + listener.Addr().String() + "/x"
	assert.NilError(t, listener.Close())

	semantic, _ := runBatchDoHTTPRequest(t, aitool.InvokeParams{
		"base-url": server.URL,
		"paths":    "/alive," + refusedURL,
		"timeout":  2,
	})

	assert.Equal(t, utils.InterfaceToInt(semantic["request_count"]), 2)
	assert.Equal(t, utils.InterfaceToInt(semantic["response_received_count"]), 1)
	assert.Equal(t, utils.InterfaceToInt(semantic["transport_error_count"]), 1)
	alive := batchItemByPath(t, semantic, "/alive")
	assert.Equal(t, utils.InterfaceToInt(alive["status_code"]), 200)
}

func TestBatchDoHTTPRequest_EmptyPathsIsAnError(t *testing.T) {
	result, err := getBatchDoHTTPRequestTool(t).InvokeWithParams(aitool.InvokeParams{
		"base-url": "http://127.0.0.1:1",
		"paths":    " , ",
		"timeout":  1,
	})
	assert.Assert(t, err != nil || !result.Success, "empty paths must fail before any request is sent")
	assert.Assert(t, strings.Contains(result.String()+" "+utils.InterfaceToString(err), "no paths"), result.String())
}
