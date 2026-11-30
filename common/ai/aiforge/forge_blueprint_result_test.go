package aiforge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aispec"
)

// Exercise the Blueprint result formatter through the same request-to-chat
// adapter used by model callbacks, while keeping the provider fully in process.
func TestForgeResultDefaultPreservesModelBudgetAndStructuredAction(t *testing.T) {
	for _, maxTokens := range []int64{8192, 512} {
		t.Run(fmt.Sprintf("max_tokens_%d", maxTokens), func(t *testing.T) {
			const prompt = "Return only JSON with @action=client_result and a value field."
			const output = `{"@action":"client_result","value":"kept"}`
			builder := NewYakForgeBlueprintConfig("client-result", "Analyze supplied data", "").
				WithResultPrompt(prompt).
				WithActionName("client_result")
			blueprint, err := builder.Build()
			require.NoError(t, err)

			type observedRequest struct {
				prompt    string
				maxTokens int64
			}
			requests := make(chan observedRequest, 4)
			callback := aicommon.AIChatToAICallbackType(func(prompt string, options ...aispec.AIConfigOption) (string, error) {
				// The model's configured budget is the baseline. Request options
				// arrive through the real AIChatToAICallbackType adapter.
				config := &aispec.AIConfig{}
				aispec.WithMaxTokens(maxTokens)(config)
				for _, option := range options {
					option(config)
				}
				requests <- observedRequest{prompt: prompt, maxTokens: *config.MaxTokens}
				return output, nil
			})
			coordinator := newForgeResultTestCoordinator(t, blueprint, callback)
			_, resultErr := coordinator.deliver(coordinator.GetContext(), coordinator.Session, coordinator.Snapshot())
			coordinator.finish(resultErr)

			require.Len(t, requests, 1, "Forge result generation must make one request")
			request := <-requests
			require.Equal(t, maxTokens, request.maxTokens, "result generation must preserve the model budget")
			require.Contains(t, request.prompt, prompt)
			require.Contains(t, request.prompt, "纯文本流协议")
			require.Contains(t, request.prompt, "不使用 Markdown 代码围栏")
			require.Equal(t, output, coordinator.Result().Formated)
			require.NotNil(t, coordinator.Result().Action, "JSON action must remain parseable")
			require.Equal(t, "client_result", coordinator.Result().Action.Name())
			require.Equal(t, "kept", coordinator.Result().Action.GetString("value"))
		})
	}
}

func newForgeResultTestCoordinator(t *testing.T, blueprint *ForgeBlueprint, callback aicommon.AICallbackType) *ForgeExecution {
	t.Helper()
	registerFormattingRuntime(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	coordinator, err := blueprint.CreateCoordinator(ctx, map[string]any{},
		aicommon.WithDisableAutoSkills(true),
		aicommon.WithDisableCreateDBRuntime(true),
		aicommon.WithDisableMemoryTriage(true),
		aicommon.WithAllowRequireForUserInteract(false),
		aicommon.WithAIAutoRetry(1),
		aicommon.WithAITransactionAutoRetry(1),
		aicommon.WithAICallback(callback))
	require.NoError(t, err)
	t.Cleanup(coordinator.Close)
	return coordinator
}

func TestForgeResultPreservesPartialReadFailure(t *testing.T) {
	failure := errors.New("result stream interrupted")
	result, err := readForgeResult(io.MultiReader(strings.NewReader("partial report"), iotest.ErrReader(failure)))
	require.Equal(t, "partial report", result)
	require.ErrorIs(t, err, failure)
	result, err = readForgeResult(strings.NewReader("complete report"))
	require.NoError(t, err)
	require.Equal(t, "complete report", result)
}

func TestForgeResultGeneratorDeliversOnce(t *testing.T) {
	for _, failure := range []error{nil, errors.New("generation failed")} {
		var callbacks, generations int
		blueprint := NewForgeBlueprint("custom-generator", WithResultPrompt("original format"), WithResultHandler(func(value string, err error) {
			callbacks++
			require.Equal(t, "partial or complete", value)
			require.ErrorIs(t, err, failure)
		}))
		blueprint.ResultGenerator = func(_ *ForgeExecution, prompt string) (string, error) {
			generations++
			require.Contains(t, prompt, "original format")
			return "partial or complete", failure
		}
		coordinator := newForgeResultTestCoordinator(t, blueprint, func(aicommon.AICallerConfigIf, *aicommon.AIRequest) (*aicommon.AIResponse, error) {
			t.Fatal("custom generator must replace the default request")
			return nil, nil
		})
		_, resultErr := coordinator.deliver(coordinator.GetContext(), coordinator.Session, coordinator.Snapshot())
		coordinator.finish(resultErr)
		require.Equal(t, 1, generations)
		require.Equal(t, 1, callbacks)
	}
}

func TestForgeReportSchemaRetriesOneInvalidResult(t *testing.T) {
	const prompt = `Return the report.

<!-- yaklang-report-schema:v1
{"version":1,"heading_level":2,"required_headings":["一、结论"],"forbid_extra_sections":true}
-->`
	blueprint := NewForgeBlueprint("validated-report", WithResultPrompt(prompt))
	var prompts []string
	blueprint.ResultGenerator = func(_ *ForgeExecution, prompt string) (string, error) {
		prompts = append(prompts, prompt)
		if len(prompts) == 1 {
			return "missing heading", nil
		}
		return "## 一、结论\n报告完成。", nil
	}
	execution := newForgeResultTestCoordinator(t, blueprint, func(aicommon.AICallerConfigIf, *aicommon.AIRequest) (*aicommon.AIResponse, error) {
		t.Fatal("custom report generator must own result generation")
		return nil, nil
	})
	_, err := execution.deliver(execution.GetContext(), execution.Session, execution.Snapshot())
	require.NoError(t, err)
	require.Len(t, prompts, 2)
	require.NotContains(t, prompts[0], reportSchemaMarker)
	require.Contains(t, prompts[1], "缺少章节 \"一、结论\"")
	require.Equal(t, "## 一、结论\n报告完成。", execution.Result().Formated)
}
