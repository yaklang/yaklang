package sessionruntime

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/yaklang/yaklang/common/ai/aid/aicommon"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestStartParamsSyntaxFlowRuleSwitches(t *testing.T) {
	params := &ypb.AIStartParams{
		DisableCommandSecurityRules:   proto.Bool(false),
		DisableBuiltinSyntaxFlowRules: proto.Bool(true),
	}
	c := aicommon.NewConfig(context.Background(), ConvertStartParamsToReActConfig(params)...)
	require.False(t, c.GetDisableCommandSecurityRules())
	require.True(t, c.GetDisableBuiltinSyntaxFlowRules())

	copy := aicommon.NewConfig(context.Background(), aicommon.ConvertConfigToOptions(c)...)
	require.False(t, copy.GetDisableCommandSecurityRules())
	require.True(t, copy.GetDisableBuiltinSyntaxFlowRules())
}

func TestStartParamsClarificationSettings(t *testing.T) {
	params := &ypb.AIStartParams{AllowPlanUserInteract: true, PlanUserInteractMaxCount: 4, UserInteractLimit: 2}
	c := aicommon.NewConfig(context.Background(), ConvertStartParamsToReActConfig(params)...)
	require.True(t, c.AllowPlanUserInteract)
	require.EqualValues(t, 4, c.PlanUserInteractMaxCount)
	require.EqualValues(t, 2, c.GetUserInteractiveLimitedTimes())
	copy := aicommon.NewConfig(context.Background(), aicommon.ConvertConfigToOptions(c)...)
	require.True(t, copy.AllowPlanUserInteract)
	require.EqualValues(t, 4, copy.PlanUserInteractMaxCount)
	require.EqualValues(t, 2, copy.GetUserInteractiveLimitedTimes())
}
