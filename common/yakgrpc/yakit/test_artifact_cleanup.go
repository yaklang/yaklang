package yakit

import (
	"regexp"
	"strings"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
)

// TestArtifactCleanupRule is one explicit, reviewable deletion rule for data
// that automated tests wrote into a real profile database before test
// environments were isolated. Rules only reference tables and columns from a
// fixed allow-list; nothing is derived from user input.
type TestArtifactCleanupRule struct {
	Table    string
	Column   string
	Patterns []string
	Reason   string
}

// TestArtifactCleanupResult is the auditable outcome of one rule.
type TestArtifactCleanupResult struct {
	Table    string   `json:"table"`
	Column   string   `json:"column"`
	Patterns []string `json:"patterns"`
	Matched  int64    `json:"matched"`
	Deleted  int64    `json:"deleted"`
	Samples  []string `json:"samples,omitempty"`
}

var testArtifactIdentifierPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// DefaultTestArtifactCleanupRules lists the artifact signatures observed in
// polluted profile databases: unit-test tools, forges, MCP client histories,
// synthetic stats entities and test session keys.
func DefaultTestArtifactCleanupRules() []TestArtifactCleanupRule {
	return []TestArtifactCleanupRule{
		{
			Table:    "ai_yak_tools",
			Column:   "name",
			Patterns: []string{`test\_sleep\_%`},
			Reason:   "unit-test tools named test_sleep_<ksuid>",
		},
		{
			Table:    "ai_forges",
			Column:   "forge_name",
			Patterns: []string{`test\_forge\_%`},
			Reason:   "unit-test forges named test_forge_*",
		},
		{
			Table:    "ai_stats_entity_hits",
			Column:   "entity_name",
			Patterns: []string{`test\_%`, `mock\_%`, `probe\_%`},
			Reason:   "synthetic test/mock/probe entities in usage statistics",
		},
		{
			Table:    "mcp_tool_call_histories",
			Column:   "client_name",
			Patterns: []string{`test-mcp-%`},
			Reason:   "MCP call history written by test-mcp-* clients",
		},
		{
			Table:    "mcp_tool_call_histories",
			Column:   "client_id",
			Patterns: []string{`test-mcp-%`},
			Reason:   "MCP call history written by test-mcp-* clients",
		},
		{
			Table:    "ai_user_daily_stats",
			Column:   "user_key",
			Patterns: []string{`test-persistent-session-%`, `persistent\_id\_userquery\_%`, `persistent\_session\_%`, `subagent-context-%`},
			Reason:   "daily stats aggregated from synthetic test session keys",
		},
	}
}

func validateTestArtifactCleanupRule(rule TestArtifactCleanupRule) error {
	if !testArtifactIdentifierPattern.MatchString(rule.Table) {
		return utils.Errorf("invalid cleanup table identifier %q", rule.Table)
	}
	if !testArtifactIdentifierPattern.MatchString(rule.Column) {
		return utils.Errorf("invalid cleanup column identifier %q", rule.Column)
	}
	if len(rule.Patterns) == 0 {
		return utils.Errorf("cleanup rule for %s.%s has no patterns", rule.Table, rule.Column)
	}
	return nil
}

func testArtifactMatchExpr(rule TestArtifactCleanupRule) (string, []any) {
	clauses := make([]string, 0, len(rule.Patterns))
	args := make([]any, 0, len(rule.Patterns))
	for _, pattern := range rule.Patterns {
		if strings.TrimSpace(pattern) == "" {
			continue
		}
		// Patterns use `\_` for literal underscores; keep the escape contract
		// explicit so a pattern like `test\_%` never matches `testing`.
		clauses = append(clauses, rule.Column+` LIKE ? ESCAPE '\'`)
		args = append(args, pattern)
	}
	return strings.Join(clauses, " OR "), args
}

// CleanupTestArtifacts removes (or, by default, only reports) artifacts that
// automated tests historically persisted into a real profile database. It is
// idempotent: a second run matches nothing. Callers must pass dryRun=true unless
// they have reviewed the reported matches.
func CleanupTestArtifacts(db *gorm.DB, dryRun bool, rules ...TestArtifactCleanupRule) ([]TestArtifactCleanupResult, error) {
	if db == nil {
		return nil, utils.Errorf("test artifact cleanup requires a database")
	}
	if len(rules) == 0 {
		rules = DefaultTestArtifactCleanupRules()
	}
	results := make([]TestArtifactCleanupResult, 0, len(rules))
	for _, rule := range rules {
		if err := validateTestArtifactCleanupRule(rule); err != nil {
			return nil, err
		}
		result := TestArtifactCleanupResult{
			Table:    rule.Table,
			Column:   rule.Column,
			Patterns: append([]string(nil), rule.Patterns...),
		}
		if !db.HasTable(rule.Table) {
			results = append(results, result)
			continue
		}
		expr, args := testArtifactMatchExpr(rule)
		if expr == "" {
			results = append(results, result)
			continue
		}
		query := db.Table(rule.Table).Where(expr, args...)
		if err := query.Count(&result.Matched).Error; err != nil {
			return nil, err
		}
		if result.Matched == 0 {
			results = append(results, result)
			continue
		}
		if dryRun {
			if err := db.Table(rule.Table).
				Where(expr, args...).
				Order(rule.Column+" ASC").
				Limit(10).
				Pluck(rule.Column, &result.Samples).Error; err != nil {
				return nil, err
			}
			results = append(results, result)
			continue
		}
		deleteResult := db.Table(rule.Table).Where(expr, args...).Delete(nil)
		if deleteResult.Error != nil {
			return nil, deleteResult.Error
		}
		result.Deleted = deleteResult.RowsAffected
		results = append(results, result)
	}
	return results, nil
}

// LogTestArtifactCleanupResults prints an audit line per rule, without dumping
// potentially large sample values in full.
func LogTestArtifactCleanupResults(results []TestArtifactCleanupResult, dryRun bool) {
	for _, result := range results {
		if result.Matched == 0 {
			continue
		}
		if dryRun {
			log.Warnf("[dry-run] %s.%s matches %d rows matching %v; samples: %v",
				result.Table, result.Column, result.Matched, result.Patterns, result.Samples)
			continue
		}
		log.Warnf("%s.%s deleted %d of %d rows matching %v",
			result.Table, result.Column, result.Deleted, result.Matched, result.Patterns)
	}
}
