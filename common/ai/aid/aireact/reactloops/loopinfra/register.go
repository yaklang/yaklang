package loopinfra

import (
	"github.com/yaklang/yaklang/common/ai/aid/aireact/reactloops"
)

func init() {
	reactloops.RegisterAction(manageWorkspaceAction)
	reactloops.RegisterAction(loadUIComponentsAction)
	reactloops.RegisterAction(searchUIComponentsAction)
	reactloops.RegisterAction(renderUIAction)
	reactloops.RegisterAction(userQuestionsAction(false))
	reactloops.RegisterAction(manageClarificationAction)
	loopAction_AskForClarification.ClientQuestionsAction = userQuestionsAction(true)
	reactloops.RegisterAction(loopAction_toolRequireAndCall)
	reactloops.RegisterAction(loopAction_directlyCallTool)
	reactloops.RegisterAction(loopAction_AskForClarification)
	reactloops.RegisterAction(loopAction_RequestPlanAndExecution)
	reactloops.RegisterAction(loopAction_RequestPlanAlias)
	reactloops.RegisterAction(loopAction_RequireAIBlueprintForge)
	reactloops.RegisterAction(loopAction_LoadingSkills)
	reactloops.RegisterAction(loopAction_ChangeSkillViewOffset)
	reactloops.RegisterAction(loopAction_LoadSkillResources)
	reactloops.RegisterAction(loopAction_SearchCapabilities)
	reactloops.RegisterAction(loopAction_LoadCapability)
	reactloops.RegisterAction(loopAction_ListAsyncTasks)
	reactloops.RegisterAction(loopAction_DispatchSubReactAgents)
	reactloops.RegisterAction(loopAction_InspectSubAgents)
	reactloops.RegisterAction(loopAction_WaitSubAgents)
	reactloops.RegisterAction(loopAction_CancelSubAgents)
}
