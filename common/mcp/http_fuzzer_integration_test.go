package mcp_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/mcp"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

func TestHTTPFuzzerLiteralRequestAndRepetition(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	yakit.CallPostInitDatabase()
	srv, err := mcp.NewMCPServer(mcp.WithEnableAllToolSets())
	require.NoError(t, err)
	require.NoError(t, srv.BindLocalGRPCClient())
	received := make(chan string, 10)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received <- r.Method + " " + r.Header.Get("X-QA-Tag")
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(target.Close)
	packet := fmt.Sprintf("GET / HTTP/1.1\r\nHost: %s\r\nX-QA-Tag: {{int(1-2)}}\r\nConnection: close\r\n\r\n", strings.TrimPrefix(target.URL, "http://"))
	for _, tc := range []struct {
		name   string
		mode   string
		repeat int
		count  int
	}{
		{"literal-omitted", "close", 0, 1},
		{"literal-explicit-one", "close", 1, 1},
		{"literal-repetition-rejected", "close", 2, 0},
		{"standard-repeat-and-expand", "standard", 2, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := map[string]any{"request": packet, "isHttps": false, "fuzzTagMode": tc.mode, "noSystemProxy": true, "concurrent": 1}
			if tc.repeat > 0 {
				args["repeatTimes"] = tc.repeat
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			result, err := mcp.InvokeBuiltinTool(ctx, srv, "http_fuzzer", args)
			if tc.count == 0 {
				require.ErrorContains(t, err, "requires fuzzTagMode=standard")
			} else {
				require.NoError(t, err)
				require.Len(t, result.Content, tc.count)
			}
			require.Len(t, received, tc.count, "verify real network traffic, not just tool success")
			for i := 0; i < tc.count; i++ {
				actual := <-received
				if tc.mode == "close" {
					require.Equal(t, "GET {{int(1-2)}}", actual)
				} else {
					require.Contains(t, []string{"GET 1", "GET 2"}, actual)
				}
			}
		})
	}
}
