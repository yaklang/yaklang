package dashscopebase

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aispec"
)

func TestDashScopeGateway(t *testing.T) {
	node := fmt.Sprintf(`{"nodeId":"reply","nodeResult":%q}`, `{"result":"hello","reasoningContent":"thinking"}`)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"output\":{\"thoughts\":[{\"response\":%q}]}}\n\n", node)
	}))
	defer server.Close()

	gateway := CreateDashScopeGateway("test-app")
	gateway.LoadOption(aispec.WithAPIKey("test-key"), aispec.WithBaseURL(server.URL))
	ch, err := gateway.StructuredStream("hello")
	require.NoError(t, err)
	deadline := time.After(3 * time.Second)
	next := func() (*aispec.StructuredData, bool) {
		t.Helper()
		select {
		case item, ok := <-ch:
			return item, ok
		case <-deadline:
			t.Fatal("timed out waiting for the stream")
			return nil, false
		}
	}
	item, ok := next()
	require.True(t, ok, "expected one parsed event")
	require.NotNil(t, item)
	require.True(t, item.IsParsed)
	require.Equal(t, "reply", item.OutputNodeId)
	require.Equal(t, "thinking", item.OutputReason)
	require.Equal(t, "hello", item.OutputText)
	_, ok = next()
	require.False(t, ok, "stream should close after the response")
}
