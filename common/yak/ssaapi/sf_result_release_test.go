package ssaapi

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/syntaxflow/sfvm"
	"github.com/yaklang/yaklang/common/utils/orderedmap"
)

func TestReleaseQueryStateKeepsPublishedAlerts(t *testing.T) {
	alerts := []string{"call"}
	result := &SyntaxFlowResult{
		memResult:     &sfvm.SFFrameResult{},
		symbol:        map[string]Values{"call": nil},
		alertVariable: alerts,
		variable:      orderedmap.New(),
		checkMsg:      []string{"check"},
		unName:        Values{},
	}

	result.releaseQueryState()

	require.Nil(t, result.memResult)
	require.Empty(t, result.symbol)
	require.Nil(t, result.variable)
	require.Nil(t, result.checkMsg)
	require.Equal(t, []string{"call"}, result.GetAlertVariables())
}
