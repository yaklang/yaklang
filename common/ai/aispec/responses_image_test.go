package aispec

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResponsesImageContentUsesStringImageURL(t *testing.T) {
	item := buildResponsesMessageItem("user", ChatDetail{
		Role: "user",
		Content: []*ChatContent{
			NewUserChatContentText("look"),
			NewUserChatContentImageUrl("data:image/png;base64,AAAA"),
		},
	})
	content, ok := item["content"].([]map[string]any)
	require.True(t, ok)
	require.Len(t, content, 2)
	require.Equal(t, "input_text", content[0]["type"])
	require.Equal(t, "input_image", content[1]["type"])
	require.Equal(t, "data:image/png;base64,AAAA", content[1]["image_url"])
}
