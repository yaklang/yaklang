package ai

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aispec"
)

func TestBatchChatter(t *testing.T) {
	const response = `data: {"choices":[{"delta":{"reasoning_content":"thinking"}}]}

data: {"choices":[{"delta":{"content":"hello"}}]}

data: [DONE]

`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, response)
	}))
	defer server.Close()

	batch := NewBatchChatter()
	err := batch.AddChatClientWithManyAPIKeys("openai", []string{"first", "second"}, "test-model",
		aispec.WithBaseURL(server.URL+"/v1/chat/completions"), aispec.WithTimeout(3))
	require.NoError(t, err)
	require.Equal(t, 2, batch.Size())

	type chunk struct {
		provider, model, text string
		reason                bool
		err                   error
	}
	stream := make(chan chunk, 2)
	batch.SetCallback(func(provider, model string, reason bool, r io.Reader) {
		data, err := io.ReadAll(r)
		stream <- chunk{provider, model, string(data), reason, err}
	})
	result, err := batch.Chat("hello")
	require.NoError(t, err)
	require.Equal(t, &BatchChatResult{Result: "hello", TypeName: "openai", ModelName: "test-model"}, result)
	var chunks []chunk
	deadline := time.After(3 * time.Second)
	for len(chunks) < 2 {
		select {
		case got := <-stream:
			chunks = append(chunks, got)
		case <-deadline:
			t.Fatalf("missing stream callback, received %v", chunks)
		}
	}
	require.ElementsMatch(t, []chunk{
		{provider: "openai", model: "test-model", text: "hello"},
		{provider: "openai", model: "test-model", text: "thinking", reason: true},
	}, chunks)
}
