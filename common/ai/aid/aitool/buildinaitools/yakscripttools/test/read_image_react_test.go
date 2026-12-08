package test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aireact"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/aispec"
	"github.com/yaklang/yaklang/common/schema"
)

func TestReActReadsImagesFromDirectory(t *testing.T) {
	root := t.TempDir()
	filename := filepath.Join(root, "screenshots", "error dialog.png")
	require.NoError(t, os.MkdirAll(filepath.Dir(filename), 0700))
	var original bytes.Buffer
	require.NoError(t, png.Encode(&original, image.NewRGBA(image.Rect(0, 0, 16, 12))))
	require.NoError(t, os.WriteFile(filename, original.Bytes(), 0600))
	question := fmt.Sprintf("Look at the images in %s and tell me which show an error.", root)
	const observation = "A dialog with the text Connection failed is visible."
	t.Run("read_file hint", func(t *testing.T) {
		stdout, _ := execReadFileTool(t, getReadFileTool(t), aitool.InvokeParams{"file": filename})
		require.Contains(t, stdout, "Use read_image")
	})

	for _, mode := range []string{"native", "describe"} {
		for _, functionCall := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/functioncall=%v", mode, functionCall), func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				var decisions, visionCalls atomic.Int32
				var attachment atomic.Pointer[schema.AiOutputEvent]
				main := func(config aicommon.AICallerConfigIf, req *aicommon.AIRequest) (*aicommon.AIResponse, error) {
					resp := config.NewAIResponse()
					defer resp.Close()
					prompt := req.GetPrompt()
					if aicommon.IsVerifySatisfactionPrompt(prompt) {
						resp.EmitOutputStream(strings.NewReader(`{"@action":"verify-satisfaction","user_satisfied":false,"reasoning":"continue with the image lookup"}`))
						return resp, nil
					}
					if aicommon.IsToolCallReasonLiteForgePrompt(prompt) {
						resp.EmitOutputStream(strings.NewReader(`{"@action":"tool-call-reason","reason":"Locate or read the requested screenshot."}`))
						return resp, nil
					}
					if !aicommon.IsPrimaryDecisionPrompt(prompt) {
						return nil, fmt.Errorf("unexpected auxiliary request during the image lookup")
					}
					step := decisions.Add(1)
					var action string
					args := map[string]any{}
					switch step {
					case 1:
						require.Empty(t, req.GetImageList())
						require.Contains(t, prompt, "read_image")
						action = "require_tool"
						args["require_tool_payload"] = []string{"find_file", "read_image"}
					case 2:
						action = "directly_call_tool"
						args["directly_call_tool_name"] = "find_file"
						args["directly_call_tool_params"] = aitool.InvokeParams{
							"dir": root, "pattern": "*", "type": "f", "include-ext": ".png", "max": 2, "offset": 0,
						}
					case 3:
						require.Contains(t, prompt, filepath.Base(filename))
						require.Empty(t, req.GetImageList())
						action = "directly_call_tool"
						args["directly_call_tool_name"] = "read_image"
						args["directly_call_tool_params"] = aitool.InvokeParams{"file": filename}
					case 4:
						require.Contains(t, prompt, filepath.Base(filename))
						if mode == "native" {
							require.Len(t, req.GetImageList(), 1)
							require.Equal(t, original.Bytes(), req.GetImageList()[0].Data)
						} else {
							require.Empty(t, req.GetImageList())
							require.Contains(t, prompt, observation)
						}
						action = "directly_answer"
						args["answer_payload"] = filepath.Base(filename) + " shows a connection error."
					case 5:
						action = "finish"
					default:
						return nil, fmt.Errorf("unexpected image lookup step %d", step)
					}
					if functionCall {
						raw, err := json.Marshal(args)
						require.NoError(t, err)
						calls := []*aispec.ToolCall{{ID: fmt.Sprintf("step-%d", step), Type: "function", Function: aispec.FuncReturn{Name: action, Arguments: string(raw)}}}
						if action == "directly_answer" {
							calls = append(calls, &aispec.ToolCall{ID: "finish-image-lookup", Type: "function", Function: aispec.FuncReturn{Name: "finish", Arguments: "{}"}})
						}
						options := aispec.NewDefaultAIConfig(req.GetExtraSpecOpts()...)
						options.ToolCallCallback(calls)
						options.FinishReasonCallback("tool_calls", nil)
					} else {
						args["@action"] = action
						raw, err := json.Marshal(args)
						require.NoError(t, err)
						resp.EmitOutputStream(bytes.NewReader(raw))
					}
					return resp, nil
				}
				vision := func(config aicommon.AICallerConfigIf, req *aicommon.AIRequest) (*aicommon.AIResponse, error) {
					visionCalls.Add(1)
					require.Contains(t, req.GetPrompt(), question)
					require.Len(t, req.GetImageList(), 1)
					require.Equal(t, original.Bytes(), req.GetImageList()[0].Data)
					resp := config.NewAIResponse()
					resp.EmitOutputStream(strings.NewReader(observation))
					resp.Close()
					return resp, nil
				}
				react, err := aireact.NewTestReAct(aicommon.WithContext(ctx), aicommon.WithWorkdir(t.TempDir()),
					aicommon.WithTools(getFindFileTool(t)), aicommon.WithEnableFunctionCallMode(functionCall),
					aicommon.WithAICallback(main), aicommon.WithVisionPriorityAICallback(vision), aicommon.WithImageInputMode(mode),
					aicommon.WithEventHandler(func(event *schema.AiOutputEvent) {
						if event.NodeId == "image_context" && event.GetContentJSONPath("$.state") == "attached" {
							attachment.Store(event)
						}
					}),
					aicommon.WithAgreeYOLO(), aicommon.WithDisableToolCallerIntervalReview(true))
				require.NoError(t, err)
				config := react.GetConfig().(*aicommon.Config)
				config.Timeline.SetTimelineBucketByteSize(-1)
				loop, err := reactloops.CreateLoopByName("default", react,
					reactloops.WithDisablePeriodicVerification(true), reactloops.WithDisableLoopPerception(true), reactloops.WithMaxIterations(7))
				require.NoError(t, err)
				require.NoError(t, loop.Execute("read-image-from-folder", ctx, question))
				require.GreaterOrEqual(t, decisions.Load(), int32(4))
				if mode == "native" {
					require.Zero(t, visionCalls.Load())
				} else {
					require.Equal(t, int32(1), visionCalls.Load())
				}
				catalog, err := config.GetImageCatalog()
				require.NoError(t, err)
				images := catalog.Snapshot()
				require.Len(t, images, 1)
				require.Equal(t, filepath.Base(filename), images[0].Image.Source.OriginalName)
				require.Equal(t, "read_image", images[0].Image.Source.ToolName)
				require.Eventually(t, func() bool { return attachment.Load() != nil }, 3*time.Second, 10*time.Millisecond)
				attached := *attachment.Load()
				attached.NormalizeRecoveryBlock()
				require.Equal(t, config.ImageScope(), attached.GetContentJSONPath("$.scope"))
				require.NotEmpty(t, images[0].Image.Source.ToolCallID)
				require.Equal(t, images[0].Image.Source.ToolCallID, attached.RecoveryIndexID)
				require.False(t, attached.IsRecoveryBlock)
			})
		}
	}
}
