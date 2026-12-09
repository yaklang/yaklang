package aicommon

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/schema"
)

func TestParseBashGuardRegexRules(t *testing.T) {
	t.Run("empty-means-unused", func(t *testing.T) {
		rules, err := ParseBashGuardRegexRules("  ")
		require.NoError(t, err)
		require.Empty(t, rules)
	})

	t.Run("decodes-rows-and-defaults-enabled", func(t *testing.T) {
		raw := `[
			{"name":"block-rm-root","pattern":"rm\\s+-rf\\s+/","action":"deny","match":"regex","description":"禁止删根"},
			{"pattern":"curl\\s+http://","action":"ask"},
			{"pattern":"chmod\\s+777","action":"warn","disabled":true}
		]`
		rules, err := ParseBashGuardRegexRules(raw)
		require.NoError(t, err)
		require.Len(t, rules, 3)
		require.Equal(t, "block-rm-root", rules[0].Name)
		require.Equal(t, `rm\s+-rf\s+/`, rules[0].Pattern)
		require.Nil(t, rules[0].Disabled)
		require.NotNil(t, rules[2].Disabled)
		require.True(t, *rules[2].Disabled)
	})

	t.Run("rejects-broken-json", func(t *testing.T) {
		_, err := ParseBashGuardRegexRules("{not an array")
		require.Error(t, err)
	})

	t.Run("validates-strictly", func(t *testing.T) {
		require.NoError(t, ValidateBashGuardRegexRules(`[{"pattern":"ls","match":"suffix"}]`))
		require.Error(t, ValidateBashGuardRegexRules(`[{"pattern":"ls","match":"glob"}]`))
		require.Error(t, ValidateBashGuardRegexRules(`[{"pattern":"ls","action":"allow"}]`))
		require.Error(t, ValidateBashGuardRegexRules(`[{"pattern":""}]`))
		require.Error(t, ValidateBashGuardRegexRules(`[{"pattern":"(unclosed","match":"regex"}]`))
	})
}

func TestCompileBashGuardRegexRules(t *testing.T) {
	enabled := false
	disabled := true
	rules := compileBashGuardRegexRules([]BashGuardRegexRule{
		{Pattern: "ls", Action: "deny", Match: "exact", Disabled: &enabled},
		{Pattern: "git", Action: "ask", Match: "prefix", Disabled: &enabled},
		{Pattern: `rm\s+-rf\s+/`, Action: "warn", Match: "regex", Disabled: &enabled},
		{Pattern: "ignored", Action: "deny", Match: "exact", Disabled: &disabled},
		{Pattern: "(unclosed", Action: "deny", Match: "regex", Disabled: &enabled},
	})
	require.Len(t, rules, 3)
	require.Equal(t, schema.SFR_ACTION_DENY, rules[0].action)
	require.Equal(t, schema.SFR_ACTION_ASK, rules[1].action)
	require.Equal(t, schema.SFR_ACTION_WARN, rules[2].action)

	require.True(t, rules[0].matches("ls"))
	require.False(t, rules[0].matches("ls -la"))

	require.True(t, rules[1].matches("git status"))
	require.True(t, rules[1].matches("git"))
	require.False(t, rules[1].matches("gitlab"))

	texts := bashCommandTexts("echo ok && rm -rf /tmp/x")
	matched := false
	for _, text := range texts {
		if rules[2].matches(text) {
			matched = true
			break
		}
	}
	require.True(t, matched, "regex should match a parsed subcommand: %v", texts)

	suffix := BashGuardRegexRule{Pattern: "ak-guard-canary", matchMode: bashGuardMatchSuffix}
	require.True(t, suffix.matches("ls ak-guard-canary"))
	require.True(t, suffix.matches("ak-guard-canary"))
	require.False(t, suffix.matches("ls fake-ak-guard-canary"))
}

func TestBashGuardRegexRuleVerdictUsesPatternAsName(t *testing.T) {
	enabled := false
	compiled := compileBashGuardRegexRules([]BashGuardRegexRule{{
		Name:     "block-rm-root",
		Pattern:  `rm\s+-rf\s+/`,
		Action:   "deny",
		Match:    "regex",
		Disabled: &enabled,
	}})
	require.Len(t, compiled, 1)

	verdict := compiled[0].verdict()
	require.Equal(t, schema.SFR_ACTION_DENY, verdict.Action)
	require.Equal(t, `rm\s+-rf\s+/`, verdict.RuleName)
	require.Equal(t, `rm\s+-rf\s+/`, verdict.RuleTitle)

	security := verdict.SecurityMap()
	require.Equal(t, `rm\s+-rf\s+/`, security["name"])
	require.NotContains(t, security, "pattern")
	require.NotContains(t, security, "match")

	// The user-authored label never overrides the expression: custom rows are
	// named by what actually matched, so built-in and custom verdicts share the
	// same name field.
	named := compileBashGuardRegexRules([]BashGuardRegexRule{{
		Name:    "用户命名",
		Pattern: "curl-metadata",
		Action:  "warn",
		Match:   "exact",
	}})
	require.Len(t, named, 1)
	require.Equal(t, "curl-metadata", named[0].verdict().RuleName)
}

func TestBashGuardRegexActionAndMatchDefaults(t *testing.T) {
	action, ok := bashGuardRegexAction("")
	require.True(t, ok)
	require.Equal(t, schema.SFR_ACTION_DENY, action)
	action, ok = bashGuardRegexAction("typo")
	require.False(t, ok)
	require.Equal(t, schema.SFR_ACTION_DENY, action)
	action, ok = bashGuardRegexAction("ASK")
	require.True(t, ok)
	require.Equal(t, schema.SFR_ACTION_ASK, action)
	action, ok = bashGuardRegexAction("warn")
	require.True(t, ok)
	require.Equal(t, schema.SFR_ACTION_WARN, action)

	mode, ok := bashGuardRegexMatchMode("exact")
	require.True(t, ok)
	require.Equal(t, bashGuardMatchExact, mode)
	mode, ok = bashGuardRegexMatchMode("prefix")
	require.True(t, ok)
	require.Equal(t, bashGuardMatchPrefix, mode)
	mode, ok = bashGuardRegexMatchMode("suffix")
	require.True(t, ok)
	require.Equal(t, bashGuardMatchSuffix, mode)
	mode, ok = bashGuardRegexMatchMode("")
	require.True(t, ok)
	require.Equal(t, bashGuardMatchRegex, mode)
	_, ok = bashGuardRegexMatchMode("glob")
	require.False(t, ok)
}
