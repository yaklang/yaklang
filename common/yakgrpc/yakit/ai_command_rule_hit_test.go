package yakit

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestQueryAICommandRuleHitPaging(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AICommandRuleHit{}).Error)

	hits := []*schema.AICommandRuleHit{
		{SessionID: "sess-1", ToolName: "bash", Command: "rm -rf /", Action: "deny", EffectiveAction: "deny", RuleName: "rm-root", Source: "custom", Blocked: true},
		{SessionID: "sess-1", ToolName: "bash", Command: "curl http://169.254.169.254", Action: "warn", EffectiveAction: "warn", RuleName: "metadata", Source: "builtin", Blocked: false},
		{SessionID: "sess-2", ToolName: "bash", Command: "chmod 777 x", Action: "deny", EffectiveAction: "deny", RuleName: "chmod", Source: "builtin", Blocked: true},
	}
	for _, hit := range hits {
		require.NoError(t, db.Create(hit).Error)
	}

	pag, records, err := QueryAICommandRuleHitPaging(db, &ypb.QueryAICommandRuleHitRequest{SessionID: "sess-1"}, nil)
	require.NoError(t, err)
	require.EqualValues(t, 2, pag.TotalRecord)
	require.Len(t, records, 2)

	pag, records, err = QueryAICommandRuleHitPaging(db, &ypb.QueryAICommandRuleHitRequest{
		Action: []string{"deny"},
		Source: []string{"builtin"},
	}, nil)
	require.NoError(t, err)
	require.EqualValues(t, 1, pag.TotalRecord)
	require.Len(t, records, 1)
	require.Equal(t, "chmod 777 x", records[0].Command)

	pag, records, err = QueryAICommandRuleHitPaging(db, &ypb.QueryAICommandRuleHitRequest{Keyword: "169.254"}, nil)
	require.NoError(t, err)
	require.EqualValues(t, 1, pag.TotalRecord)
	require.Len(t, records, 1)
	require.Equal(t, "warn", records[0].Action)
}
