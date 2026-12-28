package loopinfra

import (
	"encoding/json"
	"fmt"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/ai/aid/interaction"
	"github.com/yaklang/yaklang/common/schema"
)

func userQuestionsAction(blocking bool) *reactloops.LoopAction {
	name := reactloops.ClarificationAsyncAction
	description := "Ask 1–3 structured questions OR collect a typed parameter form asynchronously (returns accepted immediately without blocking). Use ONLY when you have meaningful independent work to execute in parallel while the user answers, or when blocking clarification is disabled. Do NOT repeat the question in directly_answer prose. Before calling finish, any still-pending async question must be handled via manage_clarification (wait, resolve, or defer)."
	if blocking {
		name = schema.AI_REACT_LOOP_ACTION_ASK_FOR_CLARIFICATION
		description = "Ask 1–3 structured questions OR collect a typed parameter form and WAIT for an answer or explicit cancellation. Use directly whenever the next step depends on the user's choice or confirmation (e.g. selecting a target workspace/file/option or required parameters) and no meaningful independent work can proceed first. Do NOT repeat the question in directly_answer prose."
	}
	return &reactloops.LoopAction{
		ActionType: name, Description: description,
		Options: []aitool.ToolOption{
			aitool.WithRawParam("questions", interaction.QuestionSchema(), aitool.WithParam_Description("Provide either questions or form, never both.")),
			aitool.WithRawParam("form", interaction.FormSchema(), aitool.WithParam_Description("Collect typed parameters instead of questions. Defaults are not consent; requires explicit submission.")),
			aitool.WithIntegerParam("timeoutSeconds", aitool.WithParam_Description("Optional async deadline in seconds, 0 means no deadline. Any user interaction permanently cancels the deadline. Ignored in blocking mode.")),
		},
		ActionVerifier: func(loop *reactloops.ReActLoop, action *aicommon.Action) error {
			cfg, ok := loop.GetConfig().(*aicommon.Config)
			if !ok || !cfg.UIQuestionsEnabled() {
				return fmt.Errorf("structured questions are unavailable")
			}
			return loop.CheckClarificationAllowed(blocking)
		},
		ActionHandler: func(loop *reactloops.ReActLoop, action *aicommon.Action, operator *reactloops.LoopActionHandlerOperator) {
			defer operator.Continue()
			if err := loop.CheckClarificationAllowed(blocking); err != nil {
				operator.Feedback(err.Error())
				return
			}
			cfg := loop.GetConfig().(*aicommon.Config)
			params := action.GetParams()
			if !params.Has("questions") && !params.Has("form") {
				params = action.GetInvokeParams("next_action")
			}
			if params.Has("questions") == params.Has("form") {
				operator.Feedback("provide exactly one of questions or form")
				return
			}
			var questions []interaction.Question
			var form *interaction.QuestionForm
			if params.Has("form") {
				if err := interaction.ValidateSchema(interaction.FormSchema(), params["form"]); err != nil {
					operator.Feedback(err.Error())
					return
				}
				raw, err := json.Marshal(params["form"])
				if err != nil || json.Unmarshal(raw, &form) != nil || form == nil {
					operator.Feedback("invalid form")
					return
				}
			} else {
				if err := interaction.ValidateSchema(interaction.QuestionSchema(), params["questions"]); err != nil {
					operator.Feedback(err.Error())
					return
				}
				raw, _ := json.Marshal(params["questions"])
				if err := json.Unmarshal(raw, &questions); err != nil {
					operator.Feedback(err.Error())
					return
				}
			}
			ctx, taskID := cfg.GetContext(), ""
			if task := loop.GetCurrentTask(); task != nil {
				ctx, taskID = task.GetContext(), task.GetId()
			}
			result, err := cfg.RequestClarification(ctx, taskID, questions, form, blocking, int(params.GetInt("timeoutSeconds")))
			if err != nil {
				operator.Feedback(err.Error())
				return
			}
			operator.Feedback(result)
		},
	}
}
