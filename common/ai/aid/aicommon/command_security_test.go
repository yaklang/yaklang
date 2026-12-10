package aicommon

import (
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func TestResolveCommandSecuritySwitches(t *testing.T) {
	master, builtin := ResolveCommandSecuritySwitches(nil, nil)
	require.False(t, master)
	require.False(t, builtin)

	global := &ypb.AIGlobalConfig{
		DisableCommandSecurityRules:   true,
		DisableBuiltinSyntaxFlowRules: true,
	}
	master, builtin = ResolveCommandSecuritySwitches(&ypb.AIStartParams{}, global)
	require.True(t, master)
	require.True(t, builtin)

	// Session values override only when explicitly present.
	master, builtin = ResolveCommandSecuritySwitches(&ypb.AIStartParams{
		DisableCommandSecurityRules:   proto.Bool(false),
		DisableBuiltinSyntaxFlowRules: proto.Bool(false),
	}, global)
	require.False(t, master)
	require.False(t, builtin)

	master, builtin = ResolveCommandSecuritySwitches(&ypb.AIStartParams{
		DisableBuiltinSyntaxFlowRules: proto.Bool(true),
	}, global)
	require.True(t, master)
	require.True(t, builtin)
}

func TestRecordCommandRuleHitToDB(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AICommandRuleHit{}).Error)

	RecordCommandRuleHitToDB(db, "sess-1", "bash", "rm -rf /", BashRuleVerdict{
		Action:          schema.SFR_ACTION_DENY,
		RuleName:        "block-rm-root",
		RuleTitle:       "禁止删根",
		RuleDescription: "测试规则",
		RuleSource:      BashRuleSourceCustom,
	}, schema.SFR_ACTION_DENY)

	var hits []schema.AICommandRuleHit
	require.NoError(t, db.Find(&hits).Error)
	require.Len(t, hits, 1)
	require.Equal(t, "sess-1", hits[0].SessionID)
	require.Equal(t, "deny", hits[0].Action)
	require.Equal(t, "custom", hits[0].Source)
	require.True(t, hits[0].Blocked)
	require.Empty(t, hits[0].Command)

	// Allow verdicts are not audited.
	RecordCommandRuleHitToDB(db, "sess-1", "bash", "echo ok", BashRuleVerdict{
		Action: schema.SFR_ACTION_ALLOW,
	}, schema.SFR_ACTION_ALLOW)
	require.NoError(t, db.Find(&hits).Error)
	require.Len(t, hits, 1)
}

// Audit rows must never retain raw command text: bash commands routinely carry
// credentials, and a length cap is not redaction. The sentinel must not reach
// the audit storage for any verdict strength, including deny.
func TestCommandRuleHitAuditDropsRawCommand(t *testing.T) {
	db, err := utils.CreateTempTestDatabaseInMemory()
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&schema.AICommandRuleHit{}).Error)

	const sentinel = "SENTINEL_SECRET_9f3a7c"
	command := "mysql -u root -p" + sentinel
	for _, action := range []schema.SyntaxFlowAction{schema.SFR_ACTION_WARN, schema.SFR_ACTION_DENY} {
		RecordCommandRuleHitToDB(db, "sess-1", "bash", command, BashRuleVerdict{
			Action:     action,
			RuleName:   "audit-secret",
			RuleTitle:  "凭据命令",
			RuleSource: BashRuleSourceCustom,
		}, action)
	}

	var hits []schema.AICommandRuleHit
	require.NoError(t, db.Find(&hits).Error)
	require.Len(t, hits, 2)
	for _, hit := range hits {
		require.Empty(t, hit.Command)
	}
	require.NotContains(t, utils.Jsonify(hits), sentinel)
}
