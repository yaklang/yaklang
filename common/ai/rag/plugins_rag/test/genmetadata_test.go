package test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon/aiconfig"
	"github.com/yaklang/yaklang/common/ai/rag/plugins_rag"
	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestGenerateMetadata(t *testing.T) {
	yakit.GuardConfigurationForTest(t)
	aiconfig.EnsureConfigLoaded()
	const script = "println(42)"
	const answer = `{"@action":"call-tool","tool":"output","params":{"language":"chinese","description":"Prints a number","keywords":["print","number"]}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.Contains(t, string(body), script)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\ndata: [DONE]\n\n", answer)
	}))
	defer server.Close()
	models := []*ypb.AIModelConfig{{
		ModelName: "local-fixture",
		Provider:  &ypb.ThirdPartyApplicationConfig{Type: "openai", APIKey: "fixture", BaseURL: server.URL + "/v1"},
	}}
	consts.SetTieredAIConfig(&consts.TieredAIConfig{Enabled: true, IntelligentConfigs: models, LightweightConfigs: models})

	res, err := plugins_rag.GenerateYakScriptMetadata(script)
	require.NoError(t, err)
	require.Equal(t, &plugins_rag.GenerateResult{Language: "chinese", Description: "Prints a number", Keywords: []string{"print", "number"}}, res)
}
