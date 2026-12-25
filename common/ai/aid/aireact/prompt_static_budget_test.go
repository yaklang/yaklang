package aireact

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/ytoken"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

// Static prompt token budgets (measured via ytoken.CalcTokenCount, Qwen BPE).
//
// Two tiers are documented here:
//   - Healthy target budgets: the desired steady-state size after removing
//     cross-section duplications and offloading tool/domain guides into
//     tool schemas or Skills.
//   - Ratchet ceilings (enforced in CI): hard upper bounds pinned closely to
//     the current baseline so neither High Static nor Default Loop static
//     instructions can bloat further. Whenever prompt cleanup lands, tighten
//     these ceilings downward toward the healthy targets.
const (
	// Floor required for DashScope/Qwen explicit prefix cache creation
	// (kept consistent with aiprojection.highStaticRecommendedTokens and
	// TestPromptManager_HighStaticSection_TokenBudget).
	minHighStaticStaticTokens = 1500

	// Healthy target budgets (aspirational steady state).
	targetHighStaticTokens            = 4500
	targetDefaultLoopCoreStaticTokens = 2500
	targetDefaultLoopFullStaticTokens = 3500
	targetCombinedCoreStaticTokens    = 7000
	targetCombinedFullStaticTokens    = 8000
	targetDefaultLoopOutputExTokens   = 1350

	// Enforced CI ratchet ceilings (tight to current baseline; prevent further bloat).
	maxHighStaticFunctionCallTokens      = 4500
	maxHighStaticTextStreamTokens        = 4500
	maxDefaultLoopCoreFunctionCallTokens = 2350
	maxDefaultLoopCoreTextStreamTokens   = 2350
	maxDefaultLoopFullFunctionCallTokens = 3180
	maxDefaultLoopFullTextStreamTokens   = 3185
	maxCombinedCoreFunctionCallTokens    = 6760
	maxCombinedCoreTextStreamTokens      = 6840
	maxCombinedFullFunctionCallTokens    = 7590
	maxCombinedFullTextStreamTokens      = 7670
	maxDefaultLoopOutputExampleTokens    = 1350
)

func renderDefaultLoopStaticInstruction(t *testing.T, functionCallMode bool, includeOptionalBranches bool) string {
	t.Helper()
	tpl := aicommon.AgentPrompts(ypb.AgentModeSecurity).DefaultInstruction

	vars := map[string]any{
		"FunctionCallMode":           functionCallMode,
		"FunctionCallActionVariants": functionCallMode,
	}

	const uiSentinel = "__STATIC_BUDGET_UI_INDEX_PLACEHOLDER__"
	if includeOptionalBranches {
		vars["AllowPlan"] = true
		vars["AllowAskForClarification"] = true
		vars["StructuredQuestions"] = true
		vars["AllowBlockingClarification"] = true
		vars["AskForClarificationCurrentTime"] = 0
		vars["AskForClarificationMaxTimes"] = 3
		vars["UIComponentIndex"] = uiSentinel
		vars["AIForgeList"] = "__STATIC_BUDGET_FORGE_PLACEHOLDER__"
	}

	rendered, err := utils.RenderTemplate(tpl, vars)
	require.NoError(t, err)
	if includeOptionalBranches {
		// Strip the dynamic sentinel so only the static prose of the UI branch is measured.
		rendered = strings.ReplaceAll(rendered, uiSentinel, "")
	}
	return strings.TrimSpace(rendered)
}

func TestPromptStaticTokenBudget_HighStaticAndDefaultLoop(t *testing.T) {
	fcHigh := strings.TrimSpace(aicommon.AgentPrompts(ypb.AgentModeSecurity).HighStatic(aicommon.PromptProtocolFunctionCall))
	tsHigh := strings.TrimSpace(aicommon.AgentPrompts(ypb.AgentModeSecurity).HighStatic(aicommon.PromptProtocolTextStream))

	fcCore := renderDefaultLoopStaticInstruction(t, true, false)
	tsCore := renderDefaultLoopStaticInstruction(t, false, false)
	fcFull := renderDefaultLoopStaticInstruction(t, true, true)
	tsFull := renderDefaultLoopStaticInstruction(t, false, true)

	outExTpl := aicommon.AgentPrompts(ypb.AgentModeSecurity).DefaultOutputExample
	outExFull, err := utils.RenderTemplate(outExTpl, map[string]any{"AllowPlan": true})
	require.NoError(t, err)
	outExFull = strings.TrimSpace(outExFull)

	t.Run("high_static_pure_static_and_bounds", func(t *testing.T) {
		cases := []struct {
			name   string
			text   string
			maxTok int
		}{
			{name: "functioncall", text: fcHigh, maxTok: maxHighStaticFunctionCallTokens},
			{name: "textstream", text: tsHigh, maxTok: maxHighStaticTextStreamTokens},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				require.NotContains(t, tc.text, "{{", "high-static template must remain purely static with no template expressions")
				require.Equal(t, 1, strings.Count(tc.text, "<|TRAITS|>"), "high-static must contain exactly one TRAITS opening tag")
				require.Equal(t, 1, strings.Count(tc.text, "<|TRAITS_END|>"), "high-static must contain exactly one TRAITS closing tag")
				tok := ytoken.CalcTokenCount(tc.text)
				t.Logf("high_static[%s]: tokens=%d (floor=%d, ratchet_max=%d, healthy_target<=%d) bytes=%d runes=%d",
					tc.name, tok, minHighStaticStaticTokens, tc.maxTok, targetHighStaticTokens, len(tc.text), len([]rune(tc.text)))

				require.GreaterOrEqual(t, tok, minHighStaticStaticTokens,
					"high-static[%s] dropped below prefix-cache floor: %d < %d tokens", tc.name, tok, minHighStaticStaticTokens)
				require.LessOrEqual(t, tok, tc.maxTok,
					"high-static[%s] exceeded static token ceiling (%d > %d tokens; healthy target <= %d); deduplicate or move domain/tool rules to Skills/tool schemas instead of expanding High Static",
					tc.name, tok, tc.maxTok, targetHighStaticTokens)
			})
		}
	})

	t.Run("default_loop_instruction_static_bounds", func(t *testing.T) {
		cases := []struct {
			name      string
			text      string
			maxTok    int
			targetTok int
		}{
			{name: "fc_core_unconditional", text: fcCore, maxTok: maxDefaultLoopCoreFunctionCallTokens, targetTok: targetDefaultLoopCoreStaticTokens},
			{name: "ts_core_unconditional", text: tsCore, maxTok: maxDefaultLoopCoreTextStreamTokens, targetTok: targetDefaultLoopCoreStaticTokens},
			{name: "fc_full_static_branches", text: fcFull, maxTok: maxDefaultLoopFullFunctionCallTokens, targetTok: targetDefaultLoopFullStaticTokens},
			{name: "ts_full_static_branches", text: tsFull, maxTok: maxDefaultLoopFullTextStreamTokens, targetTok: targetDefaultLoopFullStaticTokens},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				tok := ytoken.CalcTokenCount(tc.text)
				t.Logf("default_loop_instruction[%s]: tokens=%d (ratchet_max=%d, healthy_target<=%d) bytes=%d runes=%d",
					tc.name, tok, tc.maxTok, tc.targetTok, len(tc.text), len([]rune(tc.text)))

				require.LessOrEqual(t, tok, tc.maxTok,
					"default_loop instruction[%s] exceeded static token ceiling (%d > %d tokens; healthy target <= %d); avoid duplicating High Static rules or adding tool-specific guides here",
					tc.name, tok, tc.maxTok, tc.targetTok)
			})
		}
	})

	t.Run("combined_high_static_plus_default_loop", func(t *testing.T) {
		cases := []struct {
			name      string
			text      string
			maxTok    int
			targetTok int
		}{
			{name: "fc_core", text: fcHigh + "\n" + fcCore, maxTok: maxCombinedCoreFunctionCallTokens, targetTok: targetCombinedCoreStaticTokens},
			{name: "ts_core", text: tsHigh + "\n" + tsCore, maxTok: maxCombinedCoreTextStreamTokens, targetTok: targetCombinedCoreStaticTokens},
			{name: "fc_full", text: fcHigh + "\n" + fcFull, maxTok: maxCombinedFullFunctionCallTokens, targetTok: targetCombinedFullStaticTokens},
			{name: "ts_full", text: tsHigh + "\n" + tsFull, maxTok: maxCombinedFullTextStreamTokens, targetTok: targetCombinedFullStaticTokens},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				tok := ytoken.CalcTokenCount(tc.text)
				t.Logf("combined_static[%s]: tokens=%d (ratchet_max=%d, healthy_target<=%d) bytes=%d runes=%d",
					tc.name, tok, tc.maxTok, tc.targetTok, len(tc.text), len([]rune(tc.text)))

				require.LessOrEqual(t, tok, tc.maxTok,
					"combined static prompt[%s] exceeded token ceiling (%d > %d tokens; healthy target <= %d); shifting text between High Static and Default Loop cannot bypass total static budget",
					tc.name, tok, tc.maxTok, tc.targetTok)
			})
		}
	})

	t.Run("default_loop_output_example_textstream", func(t *testing.T) {
		tok := ytoken.CalcTokenCount(outExFull)
		t.Logf("default_loop_output_example[ts]: tokens=%d (ratchet_max=%d, healthy_target<=%d) bytes=%d runes=%d",
			tok, maxDefaultLoopOutputExampleTokens, targetDefaultLoopOutputExTokens, len(outExFull), len([]rune(outExFull)))

		require.LessOrEqual(t, tok, maxDefaultLoopOutputExampleTokens,
			"default_loop output_example exceeded static token ceiling (%d > %d tokens; healthy target <= %d)",
			tok, maxDefaultLoopOutputExampleTokens, targetDefaultLoopOutputExTokens)
	})
}
