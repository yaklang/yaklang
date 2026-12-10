package syntaxflow_scan

import (
	"testing"

	"github.com/google/uuid"
	_ "github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"
)

func newStructRuleFilterTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open("sqlite3", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, db.AutoMigrate(&schema.SyntaxFlowRule{}, &schema.SyntaxFlowGroup{}).Error)
	return db
}

func newStructRuleFilterTestRule(name string, mode schema.SyntaxFlowRuleModeType, content string) *schema.SyntaxFlowRule {
	return &schema.SyntaxFlowRule{
		RuleId:   uuid.NewString(),
		Hash:     uuid.NewString(),
		RuleName: name,
		Language: ssaconfig.CSHARP,
		Mode:     mode,
		Content:  content,
	}
}

func structRuleNames(rules []*schema.SyntaxFlowRule) []string {
	names := make([]string, 0, len(rules))
	for _, rule := range rules {
		if rule != nil {
			names = append(names, rule.RuleName)
		}
	}
	return names
}

// Struct rules run inside compile, so structCompileOptions must resolve them
// through the same RuleFilter the source and SSA stages use. Before that, --rk
// and --rg were ignored and every builtin struct rule ran.
func TestLoadStructRulesByFilterSelectsKeywordAndGroup(t *testing.T) {
	db := newStructRuleFilterTestDB(t)

	cors := newStructRuleFilterTestRule(
		"struct-csharp-allow-any-origin",
		schema.SFR_MODE_STRUCT,
		"desc(mode: \"struct\", language: \"csharp\", title: \"C# CORS 允许任意来源\")\nRuntime.getRuntime().exec(* as $cmd)\n",
	)
	source := newStructRuleFilterTestRule(
		"source-csharp-allow-any-origin",
		schema.SFR_MODE_SOURCE,
		"desc(mode: \"source\", language: \"csharp\", title: \"C# CORS 允许任意来源\")\n${*}.pattern_regex(/CORS/)\n",
	)
	other := newStructRuleFilterTestRule(
		"struct-java-sql",
		schema.SFR_MODE_STRUCT,
		"desc(mode: \"struct\", language: \"java\", title: \"SQL\")\n* as $x\n",
	)
	for _, rule := range []*schema.SyntaxFlowRule{cors, source, other} {
		require.NoError(t, db.Create(rule).Error)
	}

	group := &schema.SyntaxFlowGroup{GroupName: "cors-filter-test"}
	require.NoError(t, db.Create(group).Error)
	require.NoError(t, db.Model(cors).Association("Groups").Append(group).Error)

	t.Run("keyword match picks only the struct rule", func(t *testing.T) {
		rules, err := loadStructRulesByFilter(db, &ypb.SyntaxFlowRuleFilter{Keyword: "C# CORS 允许任意来源"})
		require.NoError(t, err)
		require.ElementsMatch(t, []string{"struct-csharp-allow-any-origin"}, structRuleNames(rules),
			"the matching source-mode rule must stay out of the struct stage")
	})

	t.Run("keyword without match picks nothing", func(t *testing.T) {
		rules, err := loadStructRulesByFilter(db, &ypb.SyntaxFlowRuleFilter{Keyword: "NO_SUCH_RULE_a8921e"})
		require.NoError(t, err)
		require.Empty(t, structRuleNames(rules))
	})

	t.Run("group match picks the member struct rule", func(t *testing.T) {
		rules, err := loadStructRulesByFilter(db, &ypb.SyntaxFlowRuleFilter{GroupNames: []string{"cors-filter-test"}})
		require.NoError(t, err)
		require.ElementsMatch(t, []string{"struct-csharp-allow-any-origin"}, structRuleNames(rules))
	})

	t.Run("group without match picks nothing", func(t *testing.T) {
		rules, err := loadStructRulesByFilter(db, &ypb.SyntaxFlowRuleFilter{GroupNames: []string{"NO_SUCH_GROUP_a8921e"}})
		require.NoError(t, err)
		require.Empty(t, structRuleNames(rules))
	})

	t.Run("nil filter keeps every struct rule", func(t *testing.T) {
		rules, err := loadStructRulesByFilter(db, nil)
		require.NoError(t, err)
		require.ElementsMatch(t, []string{"struct-csharp-allow-any-origin", "struct-java-sql"}, structRuleNames(rules))
	})
}
