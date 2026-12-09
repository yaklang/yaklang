package aicommon

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"

	"mvdan.cc/sh/v3/syntax"

	"github.com/yaklang/yaklang/common/consts"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

const (
	// BashGuardRegexRulesStorageKey is the profile-DB key shared with the GUI
	// settings page. Rows are matched against the command text directly.
	BashGuardRegexRulesStorageKey = "ai-bash-guard-regex-rules"

	bashGuardMatchExact  = "exact"
	bashGuardMatchPrefix = "prefix"
	bashGuardMatchSuffix = "suffix"
	bashGuardMatchRegex  = "regex"
)

// BashGuardRegexRule is one user-authored row from the AI Bash guard page.
// Rows are enabled unless "disabled" is explicitly true.
type BashGuardRegexRule struct {
	Name        string `json:"name,omitempty"`
	Pattern     string `json:"pattern"`
	Action      string `json:"action"`
	Match       string `json:"match,omitempty"`
	Description string `json:"description,omitempty"`
	Disabled    *bool  `json:"disabled,omitempty"`

	action    schema.SyntaxFlowAction
	matchMode string
	re        *regexp.Regexp
}

// ParseBashGuardRegexRules decodes the stored GUI payload. Rows without an
// explicit disabled flag are enabled.
func ParseBashGuardRegexRules(raw string) ([]BashGuardRegexRule, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var rules []BashGuardRegexRule
	if err := json.Unmarshal([]byte(raw), &rules); err != nil {
		return nil, fmt.Errorf("parse ai bash guard regex rules: %w", err)
	}
	return rules, nil
}

// ValidateBashGuardRegexRules rejects payloads that would silently misbehave at
// runtime (unknown match/action, empty pattern, invalid regular expression).
// SetKey calls this so the GUI receives a real error instead of saving a rule
// that never fires.
func ValidateBashGuardRegexRules(raw string) error {
	rules, err := ParseBashGuardRegexRules(raw)
	if err != nil {
		return err
	}
	for i, rule := range rules {
		pattern := strings.TrimSpace(rule.Pattern)
		if pattern == "" {
			return fmt.Errorf("rule row %d: pattern is required", i)
		}
		if _, ok := bashGuardRegexAction(rule.Action); !ok {
			return fmt.Errorf("rule row %d: unsupported action %q (want deny, ask or warn)", i, rule.Action)
		}
		mode, ok := bashGuardRegexMatchMode(rule.Match)
		if !ok {
			return fmt.Errorf("rule row %d: unsupported match mode %q (want exact, prefix, suffix or regex)", i, rule.Match)
		}
		if mode == bashGuardMatchRegex {
			if _, err := regexp.Compile(pattern); err != nil {
				return fmt.Errorf("rule row %d: invalid regular expression: %w", i, err)
			}
		}
	}
	return nil
}

// bashGuardRegexAction maps an action string to a verdict. Unknown values fall
// back to deny so a misspelled action can never silently loosen enforcement.
// ValidateBashGuardRegexRules rejects unknown values before they are stored.
func bashGuardRegexAction(raw string) (schema.SyntaxFlowAction, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "deny":
		return schema.SFR_ACTION_DENY, true
	case "ask":
		return schema.SFR_ACTION_ASK, true
	case "warn":
		return schema.SFR_ACTION_WARN, true
	default:
		return schema.SFR_ACTION_DENY, false
	}
}

// bashGuardRegexMatchMode maps a match mode string. An empty value keeps the
// historical regex default; unknown values are rejected.
func bashGuardRegexMatchMode(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", bashGuardMatchRegex:
		return bashGuardMatchRegex, true
	case bashGuardMatchExact:
		return bashGuardMatchExact, true
	case bashGuardMatchPrefix:
		return bashGuardMatchPrefix, true
	case bashGuardMatchSuffix:
		return bashGuardMatchSuffix, true
	default:
		return "", false
	}
}

func compileBashGuardRegexRules(rules []BashGuardRegexRule) []BashGuardRegexRule {
	compiled := make([]BashGuardRegexRule, 0, len(rules))
	for _, rule := range rules {
		if rule.Disabled != nil && *rule.Disabled {
			continue
		}
		rule.Pattern = strings.TrimSpace(rule.Pattern)
		if rule.Pattern == "" {
			continue
		}
		action, ok := bashGuardRegexAction(rule.Action)
		if !ok {
			log.Warnf("ai bash guard rule %q has unknown action %q, treating it as deny", rule.Name, rule.Action)
		}
		rule.action = action
		mode, ok := bashGuardRegexMatchMode(rule.Match)
		if !ok {
			log.Warnf("ai bash guard skipped rule %q: unknown match mode %q", rule.Name, rule.Match)
			continue
		}
		rule.matchMode = mode
		if rule.matchMode == bashGuardMatchRegex {
			re, err := regexp.Compile(rule.Pattern)
			if err != nil {
				log.Warnf("ai bash guard skipped invalid regex rule %q: %v", rule.Name, err)
				continue
			}
			rule.re = re
		}
		compiled = append(compiled, rule)
	}
	return compiled
}

// bashCommandTexts returns the raw command plus each parsed shell call. Custom
// rules are written for command lines, while bash SSA values are individual
// words, so matching must not rely on SSA values.
func bashCommandTexts(command string) []string {
	command = strings.TrimSpace(command)
	if command == "" {
		return nil
	}
	texts := []string{command}
	file, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(command), "")
	if err != nil {
		return texts
	}
	printer := syntax.NewPrinter()
	syntax.Walk(file, func(node syntax.Node) bool {
		call, ok := node.(*syntax.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		var buf strings.Builder
		if err := printer.Print(&buf, call); err == nil {
			if text := strings.TrimSpace(buf.String()); text != "" {
				texts = append(texts, text)
			}
		}
		return true
	})
	return texts
}

func bashGuardPrefixMatch(text, pattern string) bool {
	if !strings.HasPrefix(text, pattern) {
		return false
	}
	if len(text) == len(pattern) {
		return true
	}
	switch text[len(pattern)] {
	case ' ', '\t', '\n', '\r':
		return true
	default:
		return false
	}
}

func bashGuardSuffixMatch(text, pattern string) bool {
	if !strings.HasSuffix(text, pattern) {
		return false
	}
	if len(text) == len(pattern) {
		return true
	}
	// Require a command boundary before the suffix so "ak-guard" does not match
	// "fake-guard".
	switch text[len(text)-len(pattern)-1] {
	case ' ', '\t', '\n', '\r', ';', '&', '|':
		return true
	default:
		return false
	}
}

func (r BashGuardRegexRule) matches(text string) bool {
	switch r.matchMode {
	case bashGuardMatchExact:
		return text == r.Pattern
	case bashGuardMatchPrefix:
		return bashGuardPrefixMatch(text, r.Pattern)
	case bashGuardMatchSuffix:
		return bashGuardSuffixMatch(text, r.Pattern)
	default:
		return r.re != nil && r.re.MatchString(text)
	}
}

func (r BashGuardRegexRule) verdict() BashRuleVerdict {
	// The matched expression is the rule name for custom rows. Built-in rules
	// have their own names, so both sources use the same name field without
	// extra unification logic.
	return BashRuleVerdict{
		Action:          r.action,
		RuleName:        r.Pattern,
		RuleTitle:       r.Pattern,
		RuleDescription: r.Description,
		RuleSource:      BashRuleSourceCustom,
	}
}

func checkBashGuardRegexRules(command string) BashRuleVerdict {
	rules := loadBashGuardRegexRules()
	if len(rules) == 0 {
		return BashRuleVerdict{Action: schema.SFR_ACTION_ALLOW}
	}
	texts := bashCommandTexts(command)
	best := BashRuleVerdict{Action: schema.SFR_ACTION_ALLOW}
	for _, rule := range rules {
		if rule.action.Rank() <= best.Action.Rank() {
			continue
		}
		for _, text := range texts {
			if rule.matches(text) {
				best = rule.verdict()
				break
			}
		}
		if best.Action == schema.SFR_ACTION_DENY {
			break
		}
	}
	return best
}

var bashGuardRegexRulesCache struct {
	mu     sync.Mutex
	raw    string
	rules  []BashGuardRegexRule
	loaded bool
}

func loadBashGuardRegexRules() []BashGuardRegexRule {
	bashGuardRegexRulesCache.mu.Lock()
	defer bashGuardRegexRulesCache.mu.Unlock()

	raw := yakit.GetKey(consts.GetGormProfileDatabase(), BashGuardRegexRulesStorageKey)
	if bashGuardRegexRulesCache.loaded && raw == bashGuardRegexRulesCache.raw {
		return bashGuardRegexRulesCache.rules
	}
	rules, err := ParseBashGuardRegexRules(raw)
	if err != nil {
		log.Warnf("load ai bash guard regex rules failed: %v", err)
		rules = nil
	}
	bashGuardRegexRulesCache.raw = raw
	bashGuardRegexRulesCache.rules = compileBashGuardRegexRules(rules)
	bashGuardRegexRulesCache.loaded = true
	return bashGuardRegexRulesCache.rules
}

// InvalidateBashGuardRegexRulesCache drops the cached GUI rows so a saved rule
// set takes effect on the next command check.
func InvalidateBashGuardRegexRulesCache() {
	bashGuardRegexRulesCache.mu.Lock()
	defer bashGuardRegexRulesCache.mu.Unlock()
	bashGuardRegexRulesCache.loaded = false
	bashGuardRegexRulesCache.raw = ""
	bashGuardRegexRulesCache.rules = nil
}
