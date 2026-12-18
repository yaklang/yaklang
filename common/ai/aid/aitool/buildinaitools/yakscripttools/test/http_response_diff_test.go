package test

import (
	"bytes"
	"context"
	"fmt"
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

const httpResponseDiffToolName = "http_response_diff"

func getHTTPResponseDiffTool(t *testing.T) *aitool.Tool {
	t.Helper()
	content, err := yakscripttools.GetEmbedFS().ReadFile("yakscriptforai/http/http_response_diff.yak")
	assert.NilError(t, err)
	aiTool := yakscripttools.LoadYakScriptToAiTools(httpResponseDiffToolName, string(content))
	assert.Assert(t, aiTool != nil, "failed to parse http_response_diff metadata")
	tools := yakscripttools.ConvertTools([]*schema.AIYakTool{aiTool})
	assert.Equal(t, len(tools), 1)
	return tools[0]
}

func execHTTPDiffTool(t *testing.T, params aitool.InvokeParams) (map[string]any, string) {
	t.Helper()
	stdout, stderr := bytes.NewBuffer(nil), bytes.NewBuffer(nil)
	raw, err := getHTTPResponseDiffTool(t).Callback(context.Background(), params, nil, stdout, stderr)
	assert.NilError(t, err, "stdout:\n%s\nstderr:\n%s", stdout.String(), stderr.String())
	semantic := utils.InterfaceToGeneralMap(raw)
	assert.Assert(t, len(semantic) > 0, "missing semantic RESULT; stdout=%s stderr=%s", stdout.String(), stderr.String())
	return semantic, stdout.String()
}

func firstDiffPair(t *testing.T, semantic map[string]any) map[string]any {
	t.Helper()
	pairs := utils.InterfaceToSliceInterface(semantic["pairs"])
	assert.Assert(t, len(pairs) > 0, "expected at least one compared pair, got %v", semantic["pairs"])
	return utils.InterfaceToGeneralMap(pairs[0])
}

func TestHTTPResponseDiff_IdenticalResponses(t *testing.T) {
	body := "Hello Identical World"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()

	semantic, stdout := execHTTPDiffTool(t, aitool.InvokeParams{
		"url1":    server.URL + "/path1",
		"url2":    server.URL + "/path2",
		"timeout": 10,
	})

	pair := firstDiffPair(t, semantic)
	assert.Equal(t, utils.InterfaceToBoolean(pair["status_same"]), true)
	assert.Equal(t, utils.InterfaceToBoolean(pair["body_identical"]), true)
	assert.Assert(t, strings.Contains(stdout, "IDENTICAL"), "should report identical bodies, got:\n%s", stdout)
	assert.Assert(t, strings.Contains(stdout, "Diff Complete"), "should complete the diff")
}

func TestHTTPResponseDiff_DifferentStatusCodes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ok" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("OK"))
			return
		}
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("Forbidden"))
	}))
	defer server.Close()

	semantic, stdout := execHTTPDiffTool(t, aitool.InvokeParams{
		"url1":    server.URL + "/ok",
		"url2":    server.URL + "/forbidden",
		"timeout": 10,
	})

	pair := firstDiffPair(t, semantic)
	assert.Equal(t, utils.InterfaceToBoolean(pair["status_same"]), false)
	assert.Equal(t, utils.InterfaceToInt(pair["left_status"]), 200)
	assert.Equal(t, utils.InterfaceToInt(pair["right_status"]), 403)
	assert.Assert(t, strings.Contains(stdout, "STATUS CODES DIFFER"), "should report status difference, got:\n%s", stdout)
}

func TestHTTPResponseDiff_DifferentBodies(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/a" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Response A content"))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("Response B content"))
	}))
	defer server.Close()

	semantic, stdout := execHTTPDiffTool(t, aitool.InvokeParams{
		"url1":    server.URL + "/a",
		"url2":    server.URL + "/b",
		"timeout": 10,
	})

	pair := firstDiffPair(t, semantic)
	assert.Equal(t, utils.InterfaceToBoolean(pair["body_identical"]), false)
	differing := utils.InterfaceToSliceInterface(semantic["differing_body_pairs"])
	assert.Equal(t, len(differing), 1)
	assert.Assert(t, strings.Contains(stdout, "Body Diff"), "should show the body diff section, got:\n%s", stdout)
}

func TestHTTPResponseDiff_BodyOnlyMode(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/x" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Body X"))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("Body Y"))
	}))
	defer server.Close()

	_, stdout := execHTTPDiffTool(t, aitool.InvokeParams{
		"url1":         server.URL + "/x",
		"url2":         server.URL + "/y",
		"diff-headers": "no",
		"diff-body":    "yes",
		"timeout":      10,
	})

	assert.Assert(t, !strings.Contains(stdout, "Headers Diff"), "should NOT show the headers diff when disabled")
	assert.Assert(t, strings.Contains(stdout, "Body Diff"), "should show the body diff, got:\n%s", stdout)
}

func TestHTTPResponseDiff_ThreeWayIdentityComparison(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("Cookie") {
		case "session=user_a":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("owner private data"))
		case "session=user_b":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("forbidden"))
		default:
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte("unauthorized"))
		}
	}))
	defer server.Close()

	semantic, stdout := execHTTPDiffTool(t, aitool.InvokeParams{
		"url1":     server.URL + "/api/orders/1001",
		"url2":     server.URL + "/api/orders/1001",
		"url3":     server.URL + "/api/orders/1001",
		"headers1": map[string]any{"Cookie": "session=user_a"},
		"headers2": map[string]any{"Cookie": "session=user_b"},
		"labels":   "甲,乙,匿名",
		"timeout":  10,
	})

	assert.Equal(t, utils.InterfaceToInt(semantic["request_count"]), 3)
	pairs := utils.InterfaceToSliceInterface(semantic["pairs"])
	assert.Equal(t, len(pairs), 3, "three requests must produce three pairs")
	differing := utils.InterfaceToSliceInterface(semantic["differing_body_pairs"])
	assert.Equal(t, len(differing), 3)

	requests := utils.InterfaceToSliceInterface(semantic["requests"])
	assert.Equal(t, len(requests), 3)
	statuses := map[int]bool{}
	for _, raw := range requests {
		entry := utils.InterfaceToGeneralMap(raw)
		statuses[utils.InterfaceToInt(entry["status_code"])] = true
	}
	assert.Assert(t, statuses[200] && statuses[403] && statuses[401], "each identity must keep its own session: %v", statuses)
	assert.Assert(t, strings.Contains(stdout, "甲") && strings.Contains(stdout, "匿名"), "labels must be surfaced in the report")
}

func TestHTTPResponseDiff_PacketMode(t *testing.T) {
	host, port := startImmediateHTTPResponse(t, []byte("HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok"))
	packet1 := fmt.Sprintf("GET /a HTTP/1.1\r\nHost: %s:%d\r\nCookie: session=valid\r\n\r\n", host, port)
	packet2 := fmt.Sprintf("GET /a HTTP/1.1\r\nHost: %s:%d\r\n\r\n", host, port)

	semantic, _ := execHTTPDiffTool(t, aitool.InvokeParams{
		"packet1": packet1,
		"packet2": packet2,
		"https":   "no",
		"timeout": 5,
	})

	assert.Equal(t, utils.InterfaceToString(semantic["mode"]), "packet")
	assert.Equal(t, utils.InterfaceToInt(semantic["request_count"]), 2)
	pair := firstDiffPair(t, semantic)
	assert.Equal(t, utils.InterfaceToBoolean(pair["body_identical"]), true)
}

func TestHTTPResponseDiff_MissingParams(t *testing.T) {
	stdout, stderr := bytes.NewBuffer(nil), bytes.NewBuffer(nil)
	_, err := getHTTPResponseDiffTool(t).Callback(context.Background(), aitool.InvokeParams{
		"url1": "http://example.com",
	}, nil, stdout, stderr)

	combined := strings.ToLower(stdout.String() + stderr.String())
	assert.Assert(t, err != nil || strings.Contains(combined, "provide"),
		"missing url2/packet2 must be reported, err=%v output=%s", err, combined)
}
