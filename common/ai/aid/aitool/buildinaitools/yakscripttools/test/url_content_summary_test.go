package test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/aid/aitool/buildinaitools/yakscripttools"
	"github.com/yaklang/yaklang/common/schema"
	_ "github.com/yaklang/yaklang/common/yak"
)

func TestURLContentSummaryLegacyCall(t *testing.T) {
	content, err := yakscripttools.GetEmbedFS().ReadFile("yakscriptforai/http/url_content_summary.yak")
	require.NoError(t, err)
	meta := yakscripttools.LoadYakScriptToAiTools("url_content_summary", string(content))
	require.NotNil(t, meta)
	tools := yakscripttools.ConvertTools([]*schema.AIYakTool{meta})
	require.Len(t, tools, 1)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, "<html><head><title>Book list</title></head><body><p>%s</p><p>Chapter one</p></body></html>", r.Method)
	}))
	defer server.Close()

	var stdout, stderr bytes.Buffer
	_, err = tools[0].Callback(context.Background(), aitool.InvokeParams{"url": server.URL}, nil, &stdout, &stderr)
	require.NoError(t, err, stderr.String())
	require.Contains(t, stdout.String(), "[Title]: Book list")
	require.Contains(t, stdout.String(), "GET Chapter one")
}
